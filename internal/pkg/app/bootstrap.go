package app

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/hu00yan/chain-indexer/internal/config"
	"github.com/hu00yan/chain-indexer/internal/pkg/graceful"
	"github.com/hu00yan/chain-indexer/internal/pkg/health"
	"github.com/hu00yan/chain-indexer/internal/pkg/logger"
	"github.com/hu00yan/chain-indexer/internal/pkg/metrics"
	"go.uber.org/zap"
)

// Runtime bundles shared process infrastructure.
type Runtime struct {
	Config    config.Config
	Log       *zap.Logger
	Metrics   *metrics.Registry
	Health    *health.Server
	Lifecycle *graceful.Lifecycle
	probeSrv  *http.Server
}

// Bootstrap loads config and wires logger/metrics/probes/lifecycle.
func Bootstrap(service, configFile string) (*Runtime, error) {
	cfg, err := config.Load(configFile)
	if err != nil {
		return nil, err
	}
	if service != "" {
		cfg.Service = service
	}
	log, err := logger.New(cfg.LogLevel, cfg.LogFormat)
	if err != nil {
		return nil, err
	}
	m := metrics.New(cfg.Service)
	h := health.New()
	h.SetMetricsHandler(m.Handler())
	lc := graceful.New()
	h.SetLiveness(func() bool { return !lc.Stopping() })

	rt := &Runtime{
		Config:    cfg,
		Log:       log,
		Metrics:   m,
		Health:    h,
		Lifecycle: lc,
	}
	return rt, nil
}

// StartProbes starts the /healthz /readyz /metrics HTTP server.
func (rt *Runtime) StartProbes() error {
	rt.probeSrv = &http.Server{
		Addr:              rt.Config.ProbeAddr,
		Handler:           rt.Health.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}
	errCh := make(chan error, 1)
	go func() {
		rt.Log.Info("probes listening", zap.String("addr", rt.Config.ProbeAddr))
		if err := rt.probeSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			errCh <- err
		}
	}()
	rt.Lifecycle.OnShutdown(func(ctx context.Context) error {
		return rt.probeSrv.Shutdown(ctx)
	})
	select {
	case err := <-errCh:
		return fmt.Errorf("probes: %w", err)
	case <-time.After(50 * time.Millisecond):
		return nil
	}
}

// Wait blocks until signal then shuts down.
func (rt *Runtime) Wait(ctx context.Context) error {
	err := rt.Lifecycle.Wait(ctx, rt.Config.ShutdownTimeout())
	_ = rt.Log.Sync()
	return err
}
