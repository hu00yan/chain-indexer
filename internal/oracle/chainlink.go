// Package oracle reads on-chain price feeds (Chainlink AggregatorV3) via eth_call.
// No deployment and no gas — public RPC reads only.
package oracle

import (
	"context"
	"encoding/hex"
	"fmt"
	"math/big"
	"strings"
	"time"

	"github.com/hu00yan/chain-indexer/internal/domain"
	"github.com/shopspring/decimal"
)

// AggregatorV3 latestRoundData() selector.
var selLatestRoundData, _ = hex.DecodeString("feaf968c")

// AggregatorV3 decimals() selector.
var selDecimals, _ = hex.DecodeString("313ce567")

// ChainlinkETHUSD reads ETH/USD (or native/USD) from a Chainlink proxy feed.
type ChainlinkETHUSD struct {
	src    domain.ChainSource
	feed   string
	dec    uint8
	decOK  bool
	source string // label stored in eth_usd_prices.source_pool
}

// NewChainlinkETHUSD returns a reader for profile.ChainlinkETHUSD, or nil if unset.
func NewChainlinkETHUSD(src domain.ChainSource) *ChainlinkETHUSD {
	if src == nil {
		return nil
	}
	feed := strings.TrimSpace(src.Profile().ChainlinkETHUSD)
	if feed == "" {
		return nil
	}
	norm, err := domain.NormalizeAddress(feed)
	if err != nil {
		return nil
	}
	return &ChainlinkETHUSD{
		src:    src,
		feed:   norm,
		dec:    8, // Chainlink USD feeds are typically 8 decimals
		source: "chainlink:" + norm,
	}
}

func (c *ChainlinkETHUSD) Source() string {
	if c == nil {
		return ""
	}
	return c.source
}

func (c *ChainlinkETHUSD) Feed() string {
	if c == nil {
		return ""
	}
	return c.feed
}

// EthUSD implements domain.PriceOracle for ETH (native) USD.
func (c *ChainlinkETHUSD) EthUSD(ctx context.Context, blockNumber uint64) (decimal.Decimal, error) {
	if c == nil || c.feed == "" {
		return decimal.Zero, fmt.Errorf("chainlink: no feed configured")
	}
	var bn *uint64
	if blockNumber > 0 {
		bn = &blockNumber
	}
	if !c.decOK {
		if raw, err := c.src.Call(ctx, c.feed, selDecimals, bn); err == nil && len(raw) >= 32 {
			c.dec = uint8(new(big.Int).SetBytes(raw[31:32]).Uint64())
			if c.dec == 0 {
				c.dec = 8
			}
			c.decOK = true
		}
	}
	raw, err := c.src.Call(ctx, c.feed, selLatestRoundData, bn)
	if err != nil {
		return decimal.Zero, err
	}
	// (uint80 roundId, int256 answer, uint256 startedAt, uint256 updatedAt, uint80 answeredInRound)
	if len(raw) < 128 {
		return decimal.Zero, fmt.Errorf("chainlink: short latestRoundData (%d)", len(raw))
	}
	answer := new(big.Int).SetBytes(raw[32:64])
	// int256: if high bit set, treat as negative (should not happen for ETH/USD)
	if raw[32]&0x80 != 0 {
		return decimal.Zero, fmt.Errorf("chainlink: negative answer")
	}
	if answer.Sign() <= 0 {
		return decimal.Zero, fmt.Errorf("chainlink: zero answer")
	}
	// updatedAt at bytes 96:128 — reject stale (>1h) optionally soft
	updated := new(big.Int).SetBytes(raw[96:128]).Uint64()
	if updated > 0 {
		age := time.Now().UTC().Unix() - int64(updated)
		if age > 3600 {
			return decimal.Zero, fmt.Errorf("chainlink: stale feed age=%ds", age)
		}
	}
	scale := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(c.dec)), nil)
	return decimal.NewFromBigInt(answer, 0).Div(decimal.NewFromBigInt(scale, 0)), nil
}

// TokenUSD only resolves WETH/native via EthUSD; other tokens need pool pricing.
func (c *ChainlinkETHUSD) TokenUSD(ctx context.Context, token string, blockNumber uint64) (decimal.Decimal, error) {
	tok, err := domain.NormalizeAddress(token)
	if err != nil {
		return decimal.Zero, err
	}
	weth := c.src.Profile().WETHAddress
	if tok == weth {
		return c.EthUSD(ctx, blockNumber)
	}
	return decimal.Zero, fmt.Errorf("chainlink: token %s not directly priced", tok)
}
