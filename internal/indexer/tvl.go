package indexer

import (
	"context"
	"encoding/hex"
	"fmt"
	"math/big"
	"strings"
	"time"

	"github.com/hu00yan/chain-indexer/internal/domain"
	"github.com/shopspring/decimal"
	"go.uber.org/zap"
)

// TVLStore is an optional interface implemented by stores that persist per-pool TVL.
type TVLStore interface {
	UpdatePoolTVL(ctx context.Context, chainID int64, tvlByPool map[string]decimal.Decimal) error
}

// TokenPriceLookup is an optional interface implemented by stores that can supply
// the latest known USD price per token (used to bootstrap TVL before new swaps arrive).
type TokenPriceLookup interface {
	LatestTokenPrices(ctx context.Context, chainID int64) (map[string]decimal.Decimal, error)
}

func (p *Pipeline) runTVLLoop(ctx context.Context) {
	if p.cfg.TVLStartupDelay > 0 {
		t := time.NewTimer(p.cfg.TVLStartupDelay)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		}
	}
	if err := p.RefreshPoolTVL(ctx); err != nil && ctx.Err() == nil {
		p.log.Warn("tvl refresh error", zap.Error(err))
	}

	ticker := time.NewTicker(p.cfg.TVLRefreshInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := p.RefreshPoolTVL(ctx); err != nil && ctx.Err() == nil {
				p.log.Warn("tvl refresh error", zap.Error(err))
			}
		}
	}
}

// RefreshPoolTVL queries on-chain ERC20.balanceOf(pool) for token0 and token1
// on every tracked pool, multiplies by the latest token USD prices, and persists
// pools.tvl_usd. Individual pool RPC failures are skipped without breaking indexing.
func (p *Pipeline) RefreshPoolTVL(ctx context.Context) error {
	if p.src == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	tokens, pools, _ := p.snapshotWatchlist()
	if len(pools) == 0 {
		return nil
	}

	prices := make(map[string]decimal.Decimal)
	if lookup, ok := p.sink.(TokenPriceLookup); ok {
		if dbPrices, err := lookup.LatestTokenPrices(ctx, p.cfg.ChainID); err == nil {
			for addr, px := range dbPrices {
				if !px.IsZero() {
					prices[addr] = px
				}
			}
		} else {
			p.log.Debug("tvl db price lookup failed", zap.Error(err))
		}
	}
	p.mu.Lock()
	for addr, px := range p.tokenPrice {
		if !px.IsZero() {
			prices[addr] = px
		}
	}
	ethUSD := p.ethUSD
	p.mu.Unlock()

	updates := make(map[string]decimal.Decimal, len(pools))
	for _, pool := range pools {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		tok0, ok0 := tokens[pool.Token0]
		tok1, ok1 := tokens[pool.Token1]
		if !ok0 || !ok1 {
			continue
		}
		price0 := resolveTokenPriceUSD(tok0, prices, ethUSD)
		price1 := resolveTokenPriceUSD(tok1, prices, ethUSD)
		if price0.IsZero() && price1.IsZero() {
			continue
		}

		bal0Raw, err0 := erc20BalanceOf(ctx, p.src, pool.Token0, pool.Address)
		if err0 != nil {
			p.log.Debug("tvl balanceOf failed", zap.String("pool", pool.Address), zap.String("token", pool.Token0), zap.Error(err0))
			continue
		}
		bal1Raw, err1 := erc20BalanceOf(ctx, p.src, pool.Token1, pool.Address)
		if err1 != nil {
			p.log.Debug("tvl balanceOf failed", zap.String("pool", pool.Address), zap.String("token", pool.Token1), zap.Error(err1))
			continue
		}

		bal0, err0 := domain.AmountFromRaw(bal0Raw, tok0.Decimals)
		bal1, err1 := domain.AmountFromRaw(bal1Raw, tok1.Decimals)
		if err0 != nil || err1 != nil {
			continue
		}

		updates[pool.Address] = bal0.Mul(price0).Add(bal1.Mul(price1))
	}

	if len(updates) == 0 {
		return nil
	}
	if tvlSink, ok := p.sink.(TVLStore); ok {
		if err := tvlSink.UpdatePoolTVL(ctx, p.cfg.ChainID, updates); err != nil {
			return err
		}
	}
	p.log.Info("refreshed pool tvl", zap.Int("pools", len(updates)))
	return nil
}

func resolveTokenPriceUSD(tok domain.Token, prices map[string]decimal.Decimal, ethUSD decimal.Decimal) decimal.Decimal {
	if tok.IsStable {
		return decimal.NewFromInt(1)
	}
	if px, ok := prices[tok.Address]; ok && !px.IsZero() {
		return px
	}
	if tok.IsWETH && !ethUSD.IsZero() {
		return ethUSD
	}
	return decimal.Zero
}

func erc20BalanceOf(ctx context.Context, src domain.ChainSource, tokenAddr, holderAddr string) (*big.Int, error) {
	// balanceOf(address) selector = 0x70a08231 + 32-byte left-padded address
	cleanHolder := strings.TrimPrefix(strings.ToLower(holderAddr), "0x")
	if len(cleanHolder) > 64 {
		return nil, fmt.Errorf("invalid holder address %q", holderAddr)
	}
	callHex := "70a08231" + strings.Repeat("0", 64-len(cleanHolder)) + cleanHolder
	data, err := hex.DecodeString(callHex)
	if err != nil {
		return nil, err
	}
	raw, err := src.Call(ctx, tokenAddr, data, nil)
	if err != nil {
		return nil, err
	}
	if len(raw) < 32 {
		return nil, fmt.Errorf("short balanceOf response (%d bytes)", len(raw))
	}
	return new(big.Int).SetBytes(raw[:32]), nil
}
