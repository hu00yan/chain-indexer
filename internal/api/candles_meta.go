package api

import (
	"time"

	"github.com/hu00yan/chain-indexer/internal/domain"
)

// CompactBar packs one OHLCV candle as [unix_sec, open, high, low, close, volume_usd].
type CompactBar = [6]float64

// CandleResponse is the trust-oriented candles payload (pool-scoped, UTC, compact bars).
type CandleResponse struct {
	Pool       string       `json:"pool"`
	Interval   string       `json:"interval"`
	Range      string       `json:"range,omitempty"`
	From       time.Time    `json:"from"`
	To         time.Time    `json:"to"`
	Timezone   string       `json:"timezone"`
	Source     string       `json:"source"` // indexed | geckoterminal | synthetic | empty
	PriceBasis string       `json:"price_basis"`
	ScopeNote  string       `json:"scope_note"`
	Cache      string       `json:"cache,omitempty"` // hit | miss
	Fields     []string     `json:"fields"`
	Items      []CompactBar `json:"items"`
}

var compactCandleFields = []string{"t", "o", "h", "l", "c", "v"}

func compactCandles(items []domain.Candle) []CompactBar {
	out := make([]CompactBar, len(items))
	for i, c := range items {
		out[i] = CompactBar{
			float64(c.Bucket.UTC().Unix()),
			c.Open.InexactFloat64(),
			c.High.InexactFloat64(),
			c.Low.InexactFloat64(),
			c.Close.InexactFloat64(),
			c.VolumeUSD.InexactFloat64(),
		}
	}
	return out
}

const (
	SourceIndexed  = "indexed"
	SourceGecko    = "geckoterminal"
	SourceEmpty    = "empty"
	PriceBasisNote = "USD: pool chart uses pool-implied display price; WETH conversion prefers Chainlink ETH/USD when available"
	ScopeNotePool  = "Prices and candles are for this liquidity pool only — not a token-wide composite index"
)
