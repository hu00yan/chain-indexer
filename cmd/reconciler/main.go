package main

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/hu00yan/chain-indexer/internal/domain"
	"github.com/hu00yan/chain-indexer/internal/pkg/app"
	"github.com/hu00yan/chain-indexer/internal/reconcile"
	"github.com/hu00yan/chain-indexer/internal/rpc"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/spf13/cobra"
	"go.uber.org/zap"
)

func main() {
	root := app.NewRootCommand("reconciler", "On-chain state reconciler for chain-indexer", run)
	root.Flags().Uint64("from", 0, "start block")
	root.Flags().Uint64("to", 0, "end block (0 = tip)")
	root.Flags().Uint64("window", 100, "if from/to unset, reconcile last N blocks")
	root.Flags().Bool("gecko", false, "compare against GeckoTerminal public API")
	root.Flags().Int("samples", 2, "with --gecko, randomly sample N pools and cross-check spot USD (Go-native)")
	if err := root.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(cmd *cobra.Command, _ []string) error {
	rt, err := app.Bootstrap("reconciler", app.ConfigPath(cmd))
	if err != nil {
		return err
	}
	defer func() { _ = rt.Log.Sync() }()

	profile, err := domain.Profile(rt.Config.ChainID)
	if err != nil {
		return err
	}
	client := rpc.New(profile, rt.Config.RPCEndpoints)
	ctx := cmd.Context()

	var pool *pgxpool.Pool
	if p, err := pgxpool.New(ctx, rt.Config.DatabaseURL); err == nil {
		if err := p.Ping(ctx); err == nil {
			pool = p
			defer p.Close()
		} else {
			p.Close()
			rt.Log.Warn("postgres unavailable", zap.Error(err))
		}
	}

	from, _ := cmd.Flags().GetUint64("from")
	to, _ := cmd.Flags().GetUint64("to")
	window, _ := cmd.Flags().GetUint64("window")
	gecko, _ := cmd.Flags().GetBool("gecko")
	samples, _ := cmd.Flags().GetInt("samples")

	tip, err := client.BlockNumber(ctx)
	if err != nil {
		return err
	}
	// Prefer indexed tip for the default window so balance/slot0 checks hit real DB rows
	// instead of vacuously passing over an empty [chain_tip-N, chain_tip] gap while lagging.
	indexed := tip
	if pool != nil {
		var h uint64
		if err := pool.QueryRow(ctx, `SELECT indexed_height FROM sync_state WHERE chain_id=$1`, rt.Config.ChainID).Scan(&h); err == nil && h > 0 {
			indexed = h
		}
	}
	if to == 0 {
		to = indexed
	}
	if from == 0 {
		if to+1 > window {
			from = to - window + 1
		} else {
			from = 0
		}
	}
	rt.Log.Info("reconcile window",
		zap.Uint64("from", from),
		zap.Uint64("to", to),
		zap.Uint64("chain_tip", tip),
		zap.Uint64("indexed_height", indexed),
	)

	rec := reconcile.New(client, pool, rt.Config.ChainID)
	if !gecko {
		samples = 0
	}
	results, err := rec.Run(ctx, from, to, gecko, samples)
	if err != nil {
		return err
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(map[string]any{
		"chain_id": rt.Config.ChainID,
		"from":     from,
		"to":       to,
		"results":  results,
		"passed":   reconcile.AllPassed(results),
	})
	if !reconcile.AllPassed(results) {
		os.Exit(2)
	}
	return nil
}
