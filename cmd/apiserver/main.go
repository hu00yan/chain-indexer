package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"time"

	"github.com/hu00yan/chain-indexer/internal/api"
	"github.com/hu00yan/chain-indexer/internal/discovery"
	"github.com/hu00yan/chain-indexer/internal/domain"
	"github.com/hu00yan/chain-indexer/internal/pkg/app"
	"github.com/hu00yan/chain-indexer/internal/rpc"
	"github.com/hu00yan/chain-indexer/internal/store"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/spf13/cobra"
	"go.uber.org/zap"
)

func main() {
	root := app.NewRootCommand("apiserver", "chain-indexer REST + WebSocket API", run)
	root.Flags().Bool("allow-memory-fallback", false, "allow in-memory seed store when postgres is unavailable (dev only)")
	if err := root.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(cmd *cobra.Command, _ []string) error {
	rt, err := app.Bootstrap("apiserver", app.ConfigPath(cmd))
	if err != nil {
		return err
	}
	defer func() { _ = rt.Log.Sync() }()

	ctx := cmd.Context()
	allowMem, _ := cmd.Flags().GetBool("allow-memory-fallback")
	allowMem = allowMem || rt.Config.AllowMemoryFallback

	var redisNotify *store.RedisNotify
	if rn, err := store.NewRedisNotify(rt.Config.RedisURL); err != nil {
		rt.Log.Warn("redis unavailable", zap.Error(err))
	} else {
		redisNotify = rn
		rt.Health.RegisterReady("redis", rn.Ping)
		rt.Lifecycle.OnShutdown(func(context.Context) error { return rn.Close() })
	}

	qs, err := openQueryStore(ctx, rt.Log, rt.Config.DatabaseURL, rt.Config.ChainID, allowMem, func(p *pgxpool.Pool) {
		rt.Health.RegisterReady("postgres", p.Ping)
		rt.Lifecycle.OnShutdown(func(context.Context) error { p.Close(); return nil })
	})
	if err != nil {
		return err
	}

	var tokenLookup func(context.Context, string) (domain.Token, domain.Pool, error)
	if prof, perr := domain.Profile(rt.Config.ChainID); perr == nil && len(rt.Config.RPCEndpoints) > 0 {
		if pgStore, pgErr := store.NewPostgres(ctx, rt.Config.DatabaseURL, redisNotify); pgErr == nil {
			rt.Lifecycle.OnShutdown(func(context.Context) error { pgStore.Close(); return nil })
			rpcClient := rpc.New(prof, rt.Config.RPCEndpoints)
			disc := discovery.New(rpcClient, pgStore, discovery.Config{})
			tokenLookup = disc.LookupToken
		}
	}

	srvAPI := api.NewServer(rt.Log, rt.Metrics, qs, redisNotify, rt.Config.ChainID, rt.Config.RateLimitRPS, api.ServerOptions{
		TrustProxy:  rt.Config.TrustProxy,
		CORSOrigins: rt.Config.CORSOrigins,
		AdminToken:  rt.Config.AdminToken,
		TokenLookup: tokenLookup,
	})
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	srvAPI.StartRedisFanout(runCtx)

	httpSrv := &http.Server{
		Addr:              rt.Config.HTTPAddr,
		Handler:           srvAPI.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}
	rt.Health.RegisterReady("api", func(context.Context) error { return nil })
	if err := rt.StartProbes(); err != nil {
		return err
	}
	rt.Lifecycle.OnShutdown(func(c context.Context) error {
		cancel()
		return httpSrv.Shutdown(c)
	})

	errCh := make(chan error, 1)
	go func() {
		rt.Log.Info("apiserver listening", zap.String("addr", rt.Config.HTTPAddr))
		if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			errCh <- err
		}
	}()

	waitErr := rt.Wait(ctx)
	select {
	case err := <-errCh:
		return err
	default:
	}
	return waitErr
}

func openQueryStore(
	ctx context.Context,
	log *zap.Logger,
	dbURL string,
	chainID int64,
	allowMemoryFallback bool,
	onPG func(*pgxpool.Pool),
) (api.QueryStore, error) {
	return openQueryStoreWith(ctx, log, dbURL, chainID, allowMemoryFallback, func(c context.Context, u string) (*pgxpool.Pool, error) {
		p, err := pgxpool.New(c, u)
		if err != nil {
			return nil, err
		}
		if err := p.Ping(c); err != nil {
			p.Close()
			return nil, err
		}
		return p, nil
	}, onPG)
}

func openQueryStoreWith(
	ctx context.Context,
	log *zap.Logger,
	dbURL string,
	chainID int64,
	allowMemoryFallback bool,
	dial func(context.Context, string) (*pgxpool.Pool, error),
	onPG func(*pgxpool.Pool),
) (api.QueryStore, error) {
	pool, err := dial(ctx, dbURL)
	if err == nil && pool != nil {
		if onPG != nil {
			onPG(pool)
		}
		return api.NewPostgresQuery(pool), nil
	}
	if !allowMemoryFallback {
		return nil, fmt.Errorf("postgres unavailable (set --allow-memory-fallback or allow_memory_fallback=true for dev): %w", err)
	}
	log.Warn("postgres unavailable; using memory query store (allow_memory_fallback=true)", zap.Error(err))
	return &api.MemoryQuery{
		Tokens: domain.BaseMainnetTokens(),
		Status: domain.SyncStatus{ChainID: chainID, RPCHealthy: true, UpdatedAt: time.Now().UTC()},
	}, nil
}
