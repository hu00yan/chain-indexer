package main

import (
	"context"
	"errors"
	"testing"

	"github.com/hu00yan/chain-indexer/internal/api"
	"github.com/hu00yan/chain-indexer/internal/domain"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/zap"
)

func TestOpenQueryStoreWith(t *testing.T) {
	t.Parallel()

	failDial := func(context.Context, string) (*pgxpool.Pool, error) {
		return nil, errors.New("db down")
	}

	if _, err := openQueryStoreWith(context.Background(), zap.NewNop(), "postgres://unused", domain.ChainBase, false, failDial, nil); err == nil {
		t.Fatal("expected error when postgres is unavailable and allowMemoryFallback=false")
	}

	qs, err := openQueryStoreWith(context.Background(), zap.NewNop(), "postgres://unused", domain.ChainBase, true, failDial, nil)
	if err != nil {
		t.Fatalf("expected memory fallback, got err=%v", err)
	}
	if _, ok := qs.(*api.MemoryQuery); !ok {
		t.Fatalf("expected *api.MemoryQuery, got %T", qs)
	}
}
