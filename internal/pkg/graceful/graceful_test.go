package graceful

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

func TestLifecycleHooksLIFO(t *testing.T) {
	t.Parallel()
	l := New()
	var order []int
	l.OnShutdown(func(context.Context) error {
		order = append(order, 1)
		return nil
	})
	l.OnShutdown(func(context.Context) error {
		order = append(order, 2)
		return nil
	})

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- l.Wait(ctx, time.Second) }()
	time.Sleep(20 * time.Millisecond)
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if !l.Stopping() {
		t.Fatal("expected stopping")
	}
	if len(order) != 2 || order[0] != 2 || order[1] != 1 {
		t.Fatalf("order %#v", order)
	}
}

func TestLifecycleRun(t *testing.T) {
	t.Parallel()
	l := New()
	var ran atomic.Bool
	ctx, cancel := context.WithCancel(context.Background())
	errCh := make(chan error, 1)
	go func() {
		errCh <- l.Run(ctx, time.Second, func(c context.Context) error {
			ran.Store(true)
			<-c.Done()
			return nil
		})
	}()
	time.Sleep(20 * time.Millisecond)
	cancel()
	if err := <-errCh; err != nil {
		t.Fatal(err)
	}
	if !ran.Load() {
		t.Fatal("work not run")
	}
}
