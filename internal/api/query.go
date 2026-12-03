package api

import (
	"context"
	"time"

	"github.com/hu00yan/chain-indexer/internal/domain"
	"github.com/shopspring/decimal"
)

// QueryStore is the read model for apiserver.
type QueryStore interface {
	ListTokenOverviews(ctx context.Context, chainID int64) ([]domain.TokenOverview, error)
	Candles(ctx context.Context, chainID int64, pool, interval string, from, to time.Time) ([]domain.Candle, error)
	RecentSwaps(ctx context.Context, chainID int64, limit int) ([]domain.DexSwap, error)
	RecentWhales(ctx context.Context, chainID int64, limit int) ([]domain.TokenTransfer, error)
	SyncStatus(ctx context.Context, chainID int64) (domain.SyncStatus, error)
}

// MemoryQuery adapts MemoryStore-like snapshots for tests.
type MemoryQuery struct {
	Tokens    []domain.Token
	Pools     []domain.Pool
	Swaps     []domain.DexSwap
	Transfers []domain.TokenTransfer
	Status    domain.SyncStatus
	CandleMap map[string][]domain.Candle // key: pool|interval
}

func (m *MemoryQuery) ListTokenOverviews(ctx context.Context, chainID int64) ([]domain.TokenOverview, error) {
	_ = ctx
	out := make([]domain.TokenOverview, 0, len(m.Tokens))
	for _, t := range m.Tokens {
		if t.ChainID != chainID {
			continue
		}
		ov := domain.TokenOverview{
			ChainID: t.ChainID, Address: t.Address, Symbol: t.Symbol, Name: t.Name, Decimals: t.Decimals,
			PriceUSD: decimal.Zero, Change24hPct: decimal.Zero, Volume24hUSD: decimal.Zero, TVLUSD: decimal.Zero,
		}
		for _, s := range m.Swaps {
			if s.IsReorged || s.ChainID != chainID {
				continue
			}
			if s.Pool != "" {
				// attribute volume loosely to token0/token1 of known pools
			}
			ov.Volume24hUSD = ov.Volume24hUSD.Add(s.VolumeUSD)
			if t.IsWETH && !s.PriceUSDToken0.IsZero() {
				ov.PriceUSD = s.PriceUSDToken0
			}
			if t.IsStable {
				ov.PriceUSD = decimal.NewFromInt(1)
			}
		}
		out = append(out, ov)
	}
	return out, nil
}

func (m *MemoryQuery) Candles(_ context.Context, chainID int64, pool, interval string, _, _ time.Time) ([]domain.Candle, error) {
	key := pool + "|" + interval
	return append([]domain.Candle{}, m.CandleMap[key]...), nil
}

func (m *MemoryQuery) RecentSwaps(_ context.Context, chainID int64, limit int) ([]domain.DexSwap, error) {
	var out []domain.DexSwap
	for i := len(m.Swaps) - 1; i >= 0 && len(out) < limit; i-- {
		if m.Swaps[i].ChainID == chainID && !m.Swaps[i].IsReorged {
			out = append(out, m.Swaps[i])
		}
	}
	return out, nil
}

func (m *MemoryQuery) RecentWhales(_ context.Context, chainID int64, limit int) ([]domain.TokenTransfer, error) {
	var out []domain.TokenTransfer
	for i := len(m.Transfers) - 1; i >= 0 && len(out) < limit; i-- {
		tr := m.Transfers[i]
		if tr.ChainID == chainID && !tr.IsReorged && (tr.IsWhale || tr.Kind == domain.TransferKindMint || tr.Kind == domain.TransferKindBurn) {
			out = append(out, tr)
		}
	}
	return out, nil
}

func (m *MemoryQuery) SyncStatus(_ context.Context, chainID int64) (domain.SyncStatus, error) {
	st := m.Status
	st.ChainID = chainID
	return st, nil
}
