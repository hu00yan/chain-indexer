package graceful

import (
	"context"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"
)

// Lifecycle coordinates SIGINT/SIGTERM graceful shutdown.
type Lifecycle struct {
	mu       sync.Mutex
	hooks    []func(context.Context) error
	stopping bool
}

// New creates an empty lifecycle.
func New() *Lifecycle {
	return &Lifecycle{}
}

// OnShutdown registers a hook invoked during shutdown (LIFO).
func (l *Lifecycle) OnShutdown(fn func(context.Context) error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.hooks = append(l.hooks, fn)
}

// Stopping reports whether shutdown has started.
func (l *Lifecycle) Stopping() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.stopping
}

// Wait blocks until SIGINT/SIGTERM (or ctx cancel), then runs hooks with timeout.
func (l *Lifecycle) Wait(ctx context.Context, shutdownTimeout time.Duration) error {
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(sigCh)

	select {
	case <-ctx.Done():
	case <-sigCh:
	}

	l.mu.Lock()
	l.stopping = true
	hooks := make([]func(context.Context) error, len(l.hooks))
	copy(hooks, l.hooks)
	l.mu.Unlock()

	sctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()

	var firstErr error
	for i := len(hooks) - 1; i >= 0; i-- {
		if err := hooks[i](sctx); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// Run is a convenience: starts work in a goroutine and waits for shutdown.
func (l *Lifecycle) Run(ctx context.Context, shutdownTimeout time.Duration, work func(context.Context) error) error {
	errCh := make(chan error, 1)
	go func() {
		errCh <- work(ctx)
	}()

	waitErr := l.Wait(ctx, shutdownTimeout)
	select {
	case err := <-errCh:
		if err != nil {
			return err
		}
	default:
	}
	return waitErr
}
