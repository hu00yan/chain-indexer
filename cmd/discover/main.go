package main

import (
	"fmt"
	"os"

	"github.com/hu00yan/chain-indexer/internal/discovery"
	"github.com/hu00yan/chain-indexer/internal/domain"
	"github.com/hu00yan/chain-indexer/internal/pkg/app"
	"github.com/hu00yan/chain-indexer/internal/rpc"
	"github.com/hu00yan/chain-indexer/internal/store"
	"github.com/spf13/cobra"
	"go.uber.org/zap"
)

func main() {
	root := app.NewRootCommand("discover", "Discover Uniswap V3 pools via Factory PoolCreated and expand watchlist", run)
	root.Flags().Uint64("window", 10000, "lookback block window from tip")
	root.Flags().Uint64("from-block", 0, "optional exact from block")
	root.Flags().Uint64("to-block", 0, "optional exact to block")
	root.Flags().Int("max", 50, "max pools to upsert (0 = unlimited)")
	root.Flags().Bool("no-filter", false, "disable WETH/USDC + liquidity filters")
	if err := root.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(cmd *cobra.Command, _ []string) error {
	rt, err := app.Bootstrap("discover", app.ConfigPath(cmd))
	if err != nil {
		return err
	}
	defer func() { _ = rt.Log.Sync() }()

	profile, err := domain.Profile(rt.Config.ChainID)
	if err != nil {
		return err
	}
	client := rpc.New(profile, rt.Config.RPCEndpoints)
	// Factory PoolCreated is sparse — allow larger eth_getLogs windows than swap indexing.
	client.SetLogWindow(500, 50, 2000)
	ctx := cmd.Context()

	pg, err := store.NewPostgres(ctx, rt.Config.DatabaseURL, nil)
	if err != nil {
		return fmt.Errorf("postgres required for discover: %w", err)
	}
	defer pg.Close()

	window, _ := cmd.Flags().GetUint64("window")
	fromB, _ := cmd.Flags().GetUint64("from-block")
	toB, _ := cmd.Flags().GetUint64("to-block")
	maxN, _ := cmd.Flags().GetInt("max")
	noFilter, _ := cmd.Flags().GetBool("no-filter")

	cfg := discovery.Config{
		WindowBlocks:  window,
		FromBlock:     fromB,
		ToBlock:       toB,
		MaxCandidates: maxN,
		// Default vertical-slice filters: WETH/USDC quote + non-zero liquidity().
		RequireQuote: !noFilter,
		RequireLiq:   !noFilter,
	}
	d := discovery.New(client, pg, cfg)
	res, err := d.Run(ctx)
	if err != nil {
		return err
	}
	rt.Log.Info("discovery complete",
		zap.Uint64("from", res.FromBlock),
		zap.Uint64("to", res.ToBlock),
		zap.Int("raw_events", res.RawEvents),
		zap.Int("pools_upserted", len(res.Candidates)),
		zap.Int("tokens_upserted", len(res.Tokens)),
		zap.Int("skipped_zero_liq", res.SkippedZero),
		zap.Int("skipped_filter", res.SkippedFilt),
	)
	fmt.Printf("discovered_pools=%d tokens=%d raw_events=%d window=[%d,%d]\n",
		len(res.Candidates), len(res.Tokens), res.RawEvents, res.FromBlock, res.ToBlock)
	return nil
}
