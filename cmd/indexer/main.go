package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/hu00yan/chain-indexer/internal/discovery"
	"github.com/hu00yan/chain-indexer/internal/domain"
	"github.com/hu00yan/chain-indexer/internal/hotset"
	"github.com/hu00yan/chain-indexer/internal/indexer"
	"github.com/hu00yan/chain-indexer/internal/pkg/app"
	"github.com/hu00yan/chain-indexer/internal/rpc"
	"github.com/hu00yan/chain-indexer/internal/store"
	"github.com/shopspring/decimal"
	"github.com/spf13/cobra"
	"go.uber.org/zap"
)

func main() {
	root := app.NewRootCommand("indexer", "chain-indexer EVM indexer (fetcher → decoder → sink)", run)
	root.Flags().Uint64("once-blocks", 0, "if >0, sync only the last N blocks then exit (smoke mode)")
	root.Flags().Uint64("from-block", 0, "if >0 with --to-block, sync exact block range [from,to] then exit")
	root.Flags().Uint64("to-block", 0, "if >0 with --from-block, sync exact block range [from,to] then exit")
	root.Flags().Uint64("discover-window", 0, "if >0, discover UniV3 PoolCreated over last N blocks and expand DB watchlist before sync")
	root.Flags().Bool("allow-memory-fallback", false, "allow in-memory sink when postgres is unavailable (dev/smoke only)")
	if err := root.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(cmd *cobra.Command, _ []string) error {
	rt, err := app.Bootstrap("indexer", app.ConfigPath(cmd))
	if err != nil {
		return err
	}
	defer func() { _ = rt.Log.Sync() }()

	profile, err := domain.Profile(rt.Config.ChainID)
	if err != nil {
		return err
	}
	client := rpc.New(profile, rt.Config.RPCEndpoints)
	allowMem, _ := cmd.Flags().GetBool("allow-memory-fallback")
	allowMem = allowMem || rt.Config.AllowMemoryFallback
	sink, lock, redisNotify, err := openSink(cmd.Context(), rt, allowMem)
	if err != nil {
		return err
	}
	if pg, ok := sink.(*store.Postgres); ok {
		if err := pg.EnsureTVLSchema(cmd.Context()); err != nil {
			return err
		}
	}

	rt.Health.RegisterReady("rpc", func(c context.Context) error {
		_, err := client.BlockNumber(c)
		return err
	})
	if err := rt.StartProbes(); err != nil {
		return err
	}

	tokens := domain.BaseMainnetTokens()
	pools := domain.BaseMainnetPools()

	discoverWin, _ := cmd.Flags().GetUint64("discover-window")
	if discoverWin > 0 {
		pg, ok := sink.(*store.Postgres)
		if !ok {
			rt.Log.Warn("discover-window requires postgres sink; skipping discovery")
		} else {
			// Temporarily widen getLogs for sparse Factory events, then restore.
			prevWin := client.LogWindow()
			client.SetLogWindow(500, 50, 2000)
			d := discovery.New(client, pg, discovery.Config{
				WindowBlocks:  discoverWin,
				MaxCandidates: 100,
				RequireQuote:  true,
				RequireLiq:    true,
			})
			res, err := d.Run(cmd.Context())
			client.SetLogWindow(prevWin, 1, 50)
			if err != nil {
				rt.Log.Warn("discovery failed; continuing with seeds", zap.Error(err))
			} else {
				rt.Log.Info("discovery expanded watchlist",
					zap.Int("pools", len(res.Candidates)),
					zap.Int("tokens", len(res.Tokens)),
					zap.Int("raw_events", res.RawEvents),
				)
				if dbTok, err := pg.ListTokens(cmd.Context(), rt.Config.ChainID); err == nil && len(dbTok) > 0 {
					tokens = dbTok
				}
				if dbPools, err := pg.ListPools(cmd.Context(), rt.Config.ChainID); err == nil && len(dbPools) > 0 {
					pools = dbPools
				}
			}
		}
	}

	whale, _ := decimal.NewFromString(rt.Config.WhaleUSD)
	pipe := indexer.NewPipeline(client, sink, lock, rt.Log, indexer.Config{
		ChainID:        rt.Config.ChainID,
		BackfillBlocks: rt.Config.BackfillBlocks,
		WhaleUSD:       whale,
	}, tokens, pools)

	once, _ := cmd.Flags().GetUint64("once-blocks")
	fromFlag, _ := cmd.Flags().GetUint64("from-block")
	toFlag, _ := cmd.Flags().GetUint64("to-block")
	if once > 0 || (fromFlag > 0 && toFlag >= fromFlag) {
		return runSmokeSync(cmd.Context(), rt.Log, client, pipe, sink, profile, once, fromFlag, toFlag)
	}

	runCtx, cancel := context.WithCancel(cmd.Context())
	defer cancel()
	rt.Lifecycle.OnShutdown(func(context.Context) error { cancel(); return nil })

	errCh := make(chan error, 1)
	go func() { errCh <- pipe.Run(runCtx) }()

	// Hot-reload watchlist from DB (cold pools warmed via API → Redis ping, or discovery).
	if pg, ok := sink.(*store.Postgres); ok {
		go reloadWatchlistLoop(runCtx, rt, pg, pipe, redisNotify)
	}

	waitErr := rt.Wait(cmd.Context())
	cancel()
	select {
	case err := <-errCh:
		if err != nil && err != context.Canceled {
			return err
		}
	default:
	}
	return waitErr
}

func reloadWatchlistLoop(ctx context.Context, rt *app.Runtime, pg *store.Postgres, pipe *indexer.Pipeline, redis *store.RedisNotify) {
	hs := redis.Hotset(10 * time.Minute)
	var (
		mu       sync.Mutex
		lastRank time.Time
		lastHot  []hotset.Entry
	)
	reload := func(forceRank bool) {
		tok, err1 := pg.ListTokens(ctx, rt.Config.ChainID)
		pools, err2 := pg.ListPools(ctx, rt.Config.ChainID)
		if err1 != nil || err2 != nil || (len(tok) == 0 && len(pools) == 0) {
			return
		}
		if hs != nil && len(pools) > 0 {
			mu.Lock()
			needRank := forceRank || time.Since(lastRank) >= 2*time.Minute || len(lastHot) == 0
			cachedHot := lastHot
			mu.Unlock()

			if needRank {
				addrs := make([]string, len(pools))
				for i, p := range pools {
					addrs[i] = p.Address
				}
				vol1h, vol24h, verr := pg.PoolVolumes(ctx, rt.Config.ChainID)
				if verr != nil {
					rt.Log.Warn("hotset volume query failed", zap.Error(verr))
				}
				views, viewErr := hs.GetViews(ctx, rt.Config.ChainID, addrs)
				if viewErr != nil {
					rt.Log.Warn("hotset view query failed", zap.Error(viewErr))
				}
				trials, trialErr := hs.GetTrials(ctx, rt.Config.ChainID, addrs)
				if trialErr != nil {
					rt.Log.Warn("hotset trial query failed", zap.Error(trialErr))
				}
				ranked, hotPools := indexer.RankHotset(pools, domain.BaseMainnetPools(), vol1h, vol24h, views, trials, hotset.DefaultTopN)
				if len(ranked) > 0 {
					if err := hs.ReplaceHot(ctx, rt.Config.ChainID, ranked); err != nil {
						rt.Log.Warn("hotset replace failed", zap.Error(err))
					} else {
						rt.Log.Info("hotset ranked",
							zap.Int("total_pools", len(pools)),
							zap.Int("hot_pools", len(hotPools)),
						)
					}
					mu.Lock()
					lastHot = ranked
					lastRank = time.Now()
					mu.Unlock()
					pools = hotPools
				}
			} else if filtered := indexer.FilterHotPools(pools, cachedHot); len(filtered) > 0 {
				pools = filtered
			}
		}
		pipe.ReplaceWatchlist(tok, pools)
	}
	reload(true)
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()

	if redis != nil {
		ps := redis.Subscribe(ctx, store.ChannelWatchlist)
		go func() {
			defer ps.Close()
			for {
				select {
				case <-ctx.Done():
					return
				case msg, ok := <-ps.Channel():
					if !ok {
						return
					}
					rt.Log.Info("watchlist ping", zap.String("payload", msg.Payload))
					reload(true)
					// Cold open: short per-pool backfill (~0.5 day on Base) then resume live follow.
					pool := strings.TrimSpace(msg.Payload)
					if strings.HasPrefix(strings.ToLower(pool), "0x") && len(pool) >= 42 {
						go func(addr string) {
							if err := pipe.BackfillPoolRecent(ctx, addr, indexer.DefaultWarmBackfillBlocks); err != nil {
								rt.Log.Warn("warm backfill failed", zap.String("pool", addr), zap.Error(err))
							}
						}(pool)
					}
				}
			}
		}()
	}

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			reload(false)
		}
	}
}

func openSink(ctx context.Context, rt *app.Runtime, allowMemoryFallback bool) (indexer.BlockStore, indexer.AdvisoryLocker, *store.RedisNotify, error) {
	var redisNotify *store.RedisNotify
	if rn, err := store.NewRedisNotify(rt.Config.RedisURL); err != nil {
		rt.Log.Warn("redis unavailable; continuing without pubsub cache", zap.Error(err))
	} else {
		redisNotify = rn
		rt.Lifecycle.OnShutdown(func(context.Context) error { return rn.Close() })
		rt.Health.RegisterReady("redis", rn.Ping)
	}

	pg, err := store.NewPostgres(ctx, rt.Config.DatabaseURL, redisNotify)
	if err != nil {
		if !allowMemoryFallback {
			return nil, nil, nil, fmt.Errorf("postgres unavailable (set --allow-memory-fallback or allow_memory_fallback=true for dev): %w", err)
		}
		rt.Log.Warn("postgres unavailable; using memory sink (allow_memory_fallback=true)", zap.Error(err))
		rt.Health.RegisterReady("sink", func(context.Context) error { return nil })
		return store.NewMemoryStore(), indexer.NopLocker{}, redisNotify, nil
	}
	rt.Health.RegisterReady("postgres", pg.Ping)
	rt.Lifecycle.OnShutdown(func(context.Context) error { pg.Close(); return nil })
	return pg, pg, redisNotify, nil
}

func calcSmokeRange(tip, once, fromFlag, toFlag uint64) (uint64, uint64, error) {
	if fromFlag > 0 && toFlag >= fromFlag {
		return fromFlag, toFlag, nil
	}
	if once == 0 {
		return 0, 0, fmt.Errorf("once-blocks must be > 0 when --from-block/--to-block are unset")
	}
	if once > tip+1 {
		return 0, 0, fmt.Errorf("once-blocks (%d) exceeds chain tip (%d); pass --from-block/--to-block explicitly", once, tip)
	}
	return tip - once + 1, tip, nil
}

func runSmokeSync(
	ctx context.Context,
	log *zap.Logger,
	client *rpc.Client,
	pipe *indexer.Pipeline,
	sink indexer.BlockStore,
	profile domain.EvmChainProfile,
	once, fromFlag, toFlag uint64,
) error {
	var tip uint64
	if !(fromFlag > 0 && toFlag >= fromFlag) {
		var err error
		tip, err = client.BlockNumber(ctx)
		if err != nil {
			return err
		}
	}
	from, to, err := calcSmokeRange(tip, once, fromFlag, toFlag)
	if err != nil {
		return err
	}
	log.Info("smoke sync", zap.Uint64("from", from), zap.Uint64("to", to))
	if err := pipe.SyncRange(ctx, from, to); err != nil {
		return err
	}
	swaps, transfers, anchorSwaps := countSmokeEvents(sink, profile.EthUSDAnchorPool)
	log.Info("smoke sync done",
		zap.Int64("reorgs", pipe.ReorgCount()),
		zap.Int("swaps", swaps),
		zap.Int("anchor_weth_usdc_swaps", anchorSwaps),
		zap.Int("transfers", transfers),
	)
	if swaps == 0 && transfers == 0 {
		log.Warn("no decoded events in window; try a larger --once-blocks value")
	}
	return nil
}

func countSmokeEvents(sink indexer.BlockStore, anchorPool string) (swaps, transfers, anchorSwaps int) {
	ms, ok := sink.(*store.MemoryStore)
	if !ok {
		return 0, 0, 0
	}
	for _, s := range ms.Swaps {
		if s.IsReorged {
			continue
		}
		swaps++
		if s.Pool == anchorPool {
			anchorSwaps++
		}
	}
	for _, tr := range ms.Transfers {
		if !tr.IsReorged {
			transfers++
		}
	}
	return swaps, transfers, anchorSwaps
}
