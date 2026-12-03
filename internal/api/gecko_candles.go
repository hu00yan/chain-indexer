package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/hu00yan/chain-indexer/internal/domain"
	"github.com/shopspring/decimal"
)

var geckoHTTPClient = &http.Client{Timeout: 8 * time.Second}

// FetchGeckoCandles pulls OHLCV from GeckoTerminal as a 7d bootstrap when local
// continuous aggregates are still sparse (public RPCs often lack archive eth_call).
// geckoToken is "base" or "quote" (Gecko pool side); empty defaults to quote for WETH charts.
func FetchGeckoCandles(ctx context.Context, pool, interval, geckoToken string, limit int) ([]domain.Candle, error) {
	if geckoToken == "" {
		geckoToken = "quote"
	}
	agg := "hour"
	aggInterval := 1
	defaultLimit := 168
	switch interval {
	case "1m":
		agg = "minute"
		defaultLimit = 60
	case "5m":
		agg = "minute"
		aggInterval = 5
		defaultLimit = 120
	case "1d":
		agg = "day"
		defaultLimit = 30
	}
	if limit <= 0 {
		limit = defaultLimit
	}
	if limit > 1000 {
		limit = 1000
	}
	url := fmt.Sprintf(
		"https://api.geckoterminal.com/api/v2/networks/base/pools/%s/ohlcv/%s?aggregate=%d&limit=%d&currency=usd&token=%s",
		pool, agg, aggInterval, limit, geckoToken,
	)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "chain-indexer/0.1")
	resp, err := geckoHTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("gecko http %d", resp.StatusCode)
	}
	var parsed struct {
		Data struct {
			Attributes struct {
				OHLCVList [][]float64 `json:"ohlcv_list"`
			} `json:"attributes"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, err
	}
	rows := parsed.Data.Attributes.OHLCVList
	out := make([]domain.Candle, 0, len(rows))
	for _, row := range rows {
		// [ts, open, high, low, close, volume]
		if len(row) < 6 {
			continue
		}
		ts := time.Unix(int64(row[0]), 0).UTC()
		out = append(out, domain.Candle{
			Pool:       pool,
			Bucket:     ts,
			Open:       decimal.NewFromFloat(row[1]),
			High:       decimal.NewFromFloat(row[2]),
			Low:        decimal.NewFromFloat(row[3]),
			Close:      decimal.NewFromFloat(row[4]),
			VolumeUSD:  decimal.NewFromFloat(row[5]),
			TradeCount: 0,
		})
	}
	// Gecko returns newest-first; chart expects ascending.
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, nil
}

// geckoSideForPool picks Gecko's base/quote so the charted asset matches our watchlist.
// Empirically Base WETH/USDC 0.05% lists USDC as base (~$1) and WETH as quote (~$1600+).
func geckoSideForPool(pool string) string {
	switch domain.MustNormalizeAddress(pool) {
	case "0xd0b53d9277642d899df5c87a3966a349a798f224",
		"0x6c561b446416e1a00e8e93e221854d6ea4171372":
		return "quote" // WETH
	case "0x9c087eb773291e50cf6c6a90ef0f4500e349b903":
		return "base" // VIRTUAL
	case "0x6eaec4f69c92bd16a4b018ceb6fe7a446a113598",
		"0xc18f50d6a832f12f6dcaaeee8d0c87a65b96787e":
		return "base" // EURC / DAI
	default:
		return "quote"
	}
}
