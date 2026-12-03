package main

import (
	"context"
	"encoding/hex"
	"fmt"
	"math/big"
	"os"
	"time"

	"github.com/hu00yan/chain-indexer/internal/decoder"
	"github.com/hu00yan/chain-indexer/internal/domain"
	"github.com/hu00yan/chain-indexer/internal/indexer"
	"github.com/hu00yan/chain-indexer/internal/pkg/app"
	"github.com/hu00yan/chain-indexer/internal/rpc"
	"github.com/hu00yan/chain-indexer/internal/store"
	"github.com/shopspring/decimal"
	"github.com/spf13/cobra"
	"go.uber.org/zap"
)

func main() {
	root := app.NewRootCommand("sampler", "Multicall-style historical slot0/reserves sampler for ≥7d candles", run)
	root.Flags().Int("days", 7, "how many days of hourly samples to backfill")
	root.Flags().Uint64("step-blocks", 1800, "block stride (~1h on Base at 2s/block)")
	if err := root.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(cmd *cobra.Command, _ []string) error {
	rt, err := app.Bootstrap("sampler", app.ConfigPath(cmd))
	if err != nil {
		return err
	}
	defer func() { _ = rt.Log.Sync() }()

	days, _ := cmd.Flags().GetInt("days")
	step, _ := cmd.Flags().GetUint64("step-blocks")
	if days < 1 {
		days = 7
	}
	if step == 0 {
		step = 1800
	}

	profile, err := domain.Profile(rt.Config.ChainID)
	if err != nil {
		return err
	}
	client := rpc.New(profile, rt.Config.RPCEndpoints)
	ctx := cmd.Context()
	pg, err := store.NewPostgres(ctx, rt.Config.DatabaseURL, nil)
	if err != nil {
		return err
	}
	defer pg.Close()

	tokens := map[string]domain.Token{}
	tokenList := domain.BaseMainnetTokens()
	if dbTok, err := pg.ListTokens(ctx, rt.Config.ChainID); err == nil && len(dbTok) > 0 {
		tokenList = dbTok
	}
	for _, t := range tokenList {
		tokens[t.Address] = t
	}
	pools := domain.BaseMainnetPools()
	if dbPools, err := pg.ListPools(ctx, rt.Config.ChainID); err == nil && len(dbPools) > 0 {
		pools = dbPools
	}
	if rt.Config.RedisURL != "" {
		if rn, rerr := store.NewRedisNotify(rt.Config.RedisURL); rerr != nil {
			rt.Log.Warn("redis unavailable; sampling all pools", zap.Error(rerr))
		} else {
			defer rn.Close()
			if hs := rn.Hotset(0); hs != nil {
				if hot, herr := hs.ListHot(ctx, rt.Config.ChainID); herr == nil && len(hot) > 0 {
					if filtered := indexer.FilterHotPools(pools, hot); len(filtered) > 0 {
						rt.Log.Info("sampler using hotset pools",
							zap.Int("hot", len(filtered)),
							zap.Int("total", len(pools)),
						)
						pools = filtered
					}
				}
			}
		}
	}

	tip, err := client.BlockNumber(ctx)
	if err != nil {
		return err
	}
	span := uint64(days) * 24 * step
	from := uint64(0)
	if tip > span {
		from = tip - span
	}

	rt.Log.Info("sampling historical prices into price_samples (not dex_swaps)",
		zap.Uint64("from", from),
		zap.Uint64("to", tip),
		zap.Uint64("step", step),
		zap.Int("pools", len(pools)),
	)

	ethUSD := decimal.Zero
	var batch []domain.PriceSample
	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		if err := pg.InsertPriceSamples(ctx, batch); err != nil {
			return err
		}
		rt.Log.Info("flushed price samples", zap.Int("n", len(batch)))
		batch = batch[:0]
		return nil
	}

	for block := from; block <= tip; block += step {
		hdr, err := client.HeaderByNumber(ctx, block)
		if err != nil {
			rt.Log.Warn("header", zap.Uint64("block", block), zap.Error(err))
			continue
		}
		for i, pool := range pools {
			sample, spotEth, err := samplePool(ctx, client, tokens, pool, hdr, i, ethUSD)
			if err != nil {
				rt.Log.Warn("sample skip",
					zap.String("pool", pool.Address),
					zap.Uint64("block", block),
					zap.Error(err),
				)
				continue
			}
			if pool.IsUSDAnchor && !spotEth.IsZero() {
				ethUSD = spotEth
			}
			if sample != nil {
				batch = append(batch, *sample)
			}
		}
		if len(batch) >= 100 {
			if err := flush(); err != nil {
				return err
			}
		}
		time.Sleep(40 * time.Millisecond) // be gentle with public RPCs
	}
	return flush()
}

func samplePool(
	ctx context.Context,
	client *rpc.Client,
	tokens map[string]domain.Token,
	pool domain.Pool,
	hdr *domain.SyncBlock,
	idx int,
	ethUSD decimal.Decimal,
) (*domain.PriceSample, decimal.Decimal, error) {
	t0, ok0 := tokens[pool.Token0]
	t1, ok1 := tokens[pool.Token1]
	if !ok0 || !ok1 {
		return nil, decimal.Zero, fmt.Errorf("missing token meta")
	}
	bn := hdr.BlockNumber

	var (
		priceT1PerT0 decimal.Decimal
		sqrt         *big.Int
		style        = pool.Style
	)

	switch pool.Style {
	case domain.PoolStyleUniV3:
		raw, err := client.Call(ctx, pool.Address, mustDecode("3850c7bd"), &bn)
		if err != nil {
			return nil, decimal.Zero, err
		}
		if len(raw) < 32 {
			return nil, decimal.Zero, fmt.Errorf("short slot0")
		}
		sqrt = new(big.Int).SetBytes(raw[0:32])
		priceT1PerT0, err = domain.PriceFromSqrtPriceX96(sqrt, t0.Decimals, t1.Decimals)
		if err != nil {
			return nil, decimal.Zero, err
		}
	default:
		raw, err := client.Call(ctx, pool.Address, mustDecode("0902f1ac"), &bn)
		if err != nil {
			return nil, decimal.Zero, err
		}
		if len(raw) < 64 {
			return nil, decimal.Zero, fmt.Errorf("short reserves")
		}
		r0 := new(big.Int).SetBytes(raw[0:32])
		r1 := new(big.Int).SetBytes(raw[32:64])
		a0, err := domain.AmountFromRaw(r0, t0.Decimals)
		if err != nil {
			return nil, decimal.Zero, err
		}
		a1, err := domain.AmountFromRaw(r1, t1.Decimals)
		if err != nil {
			return nil, decimal.Zero, err
		}
		if a0.IsZero() {
			return nil, decimal.Zero, fmt.Errorf("zero reserve0")
		}
		priceT1PerT0 = a1.Div(a0)
		style = domain.PoolStyleUniV2
	}

	_, usd0, usd1, _ := decoder.PriceFromSqrtAndAnchor(
		priceT1PerT0, decimal.Zero, decimal.Zero, t0, t1, ethUSD, pool,
	)
	chart := domain.ChartPriceUSD(pool, usd0, usd1)

	// IMPORTANT: do NOT invent a fake tx_hash or write into dex_swaps.
	// Samples are eth_call snapshots only — see domain.PriceSample and price_samples.
	sample := &domain.PriceSample{
		ChainID:         hdr.ChainID,
		BlockNumber:     bn,
		BlockTime:       hdr.BlockTime,
		Pool:            pool.Address,
		Style:           style,
		PriceToken1Per0: priceT1PerT0,
		PriceUSDToken0:  usd0,
		PriceUSDToken1:  usd1,
		PriceUSD:        chart,
		SqrtPriceX96:    sqrt,
		SampleIndex:     idx,
	}
	spotEth := decimal.Zero
	if pool.IsUSDAnchor && t0.IsWETH {
		spotEth = usd0
	}
	return sample, spotEth, nil
}

func mustDecode(h string) []byte {
	b, err := hex.DecodeString(h)
	if err != nil {
		panic(err)
	}
	return b
}
