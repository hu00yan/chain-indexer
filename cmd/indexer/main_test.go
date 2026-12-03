package main

import (
	"context"
	"testing"

	"github.com/hu00yan/chain-indexer/internal/config"
	"github.com/hu00yan/chain-indexer/internal/pkg/app"
	"github.com/hu00yan/chain-indexer/internal/pkg/graceful"
	"github.com/hu00yan/chain-indexer/internal/pkg/health"
	"go.uber.org/zap"
)

func TestCalcSmokeRange(t *testing.T) {
	t.Parallel()

	from, to, err := calcSmokeRange(1000, 100, 0, 0)
	if err != nil || from != 901 || to != 1000 {
		t.Fatalf("got (%d,%d,%v), want (901,1000,nil)", from, to, err)
	}

	from, to, err = calcSmokeRange(0, 100, 50, 80)
	if err != nil || from != 50 || to != 80 {
		t.Fatalf("explicit range got (%d,%d,%v), want (50,80,nil)", from, to, err)
	}

	if _, _, err := calcSmokeRange(1000, 0, 0, 0); err == nil {
		t.Fatal("expected error for once=0")
	}

	if _, _, err := calcSmokeRange(50, 100, 0, 0); err == nil {
		t.Fatal("expected error when once exceeds tip+1")
	}
}

func TestOpenSinkFailFast(t *testing.T) {
	t.Parallel()

	rt := &app.Runtime{
		Config:    config.Config{DatabaseURL: "postgres://invalid:invalid@127.0.0.1:1/nope?sslmode=disable", RedisURL: "redis://127.0.0.1:1/0"},
		Log:       zap.NewNop(),
		Health:    health.New(),
		Lifecycle: graceful.New(),
	}
	if _, _, _, err := openSink(context.Background(), rt, false); err == nil {
		t.Fatal("expected fail-fast error when postgres is unavailable and allowMemoryFallback=false")
	}
	sink, _, _, err := openSink(context.Background(), rt, true)
	if err != nil || sink == nil {
		t.Fatalf("expected memory fallback when allowMemoryFallback=true, got err=%v", err)
	}
}
