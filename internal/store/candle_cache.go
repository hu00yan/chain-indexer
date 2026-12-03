package store

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/hu00yan/chain-indexer/internal/domain"
	"github.com/redis/go-redis/v9"
	"github.com/shopspring/decimal"
)

// Compact candle wire format: [unix_sec, o, h, l, c, vol] — no field names.
// ~6 numbers vs full Candle JSON (saves ~70% for API cache payloads).
type compactBar [6]float64

const (
	candleKeyPref       = "c:"  // c:{chain}:{pool20hex}:{interval}:{range}
	geckoCandleKeyPref  = "cg:" // cg:{chain}:{pool20hex}:{interval}:{range}
	CandleCacheTTL      = 90 * time.Second
	GeckoCandleCacheTTL = 60 * time.Second
)

func candleCacheKeyWithPrefix(prefix string, chainID int64, pool, interval, rangeKey string) string {
	p := pool
	if len(p) > 2 && (p[0] == '0' && (p[1] == 'x' || p[1] == 'X')) {
		p = p[2:]
	}
	if rangeKey == "" {
		rangeKey = "def"
	}
	return fmt.Sprintf("%s%d:%s:%s:%s", prefix, chainID, p, interval, rangeKey)
}

func candleCacheKey(chainID int64, pool, interval, rangeKey string) string {
	return candleCacheKeyWithPrefix(candleKeyPref, chainID, pool, interval, rangeKey)
}

func geckoCandleCacheKey(chainID int64, pool, interval, rangeKey string) string {
	return candleCacheKeyWithPrefix(geckoCandleKeyPref, chainID, pool, interval, rangeKey)
}

// EncodeCandles packs OHLCV into a compact JSON array-of-arrays.
func EncodeCandles(items []domain.Candle) ([]byte, error) {
	bars := make([]compactBar, len(items))
	for i, c := range items {
		bars[i] = compactBar{
			float64(c.Bucket.UTC().Unix()),
			c.Open.InexactFloat64(),
			c.High.InexactFloat64(),
			c.Low.InexactFloat64(),
			c.Close.InexactFloat64(),
			c.VolumeUSD.InexactFloat64(),
		}
	}
	return json.Marshal(bars)
}

// DecodeCandles unpacks compact bars; pool/chain/interval filled by caller context.
func DecodeCandles(b []byte, chainID int64, pool string) ([]domain.Candle, error) {
	var bars []compactBar
	if err := json.Unmarshal(b, &bars); err != nil {
		return nil, err
	}
	out := make([]domain.Candle, len(bars))
	for i, bar := range bars {
		out[i] = domain.Candle{
			ChainID:   chainID,
			Pool:      pool,
			Bucket:    time.Unix(int64(bar[0]), 0).UTC(),
			Open:      decimal.NewFromFloat(bar[1]),
			High:      decimal.NewFromFloat(bar[2]),
			Low:       decimal.NewFromFloat(bar[3]),
			Close:     decimal.NewFromFloat(bar[4]),
			VolumeUSD: decimal.NewFromFloat(bar[5]),
		}
	}
	return out, nil
}

func (r *RedisNotify) getCandlesCacheByKey(ctx context.Context, key string, chainID int64, pool string) ([]domain.Candle, bool, error) {
	if r == nil || r.rdb == nil {
		return nil, false, nil
	}
	b, err := r.rdb.Get(ctx, key).Bytes()
	if err == redis.Nil {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	items, err := DecodeCandles(b, chainID, pool)
	if err != nil {
		return nil, false, err
	}
	return items, true, nil
}

func (r *RedisNotify) setCandlesCacheByKey(ctx context.Context, key string, items []domain.Candle, ttl, defaultTTL time.Duration) error {
	if r == nil || r.rdb == nil {
		return nil
	}
	if ttl <= 0 {
		ttl = defaultTTL
	}
	b, err := EncodeCandles(items)
	if err != nil {
		return err
	}
	return r.rdb.Set(ctx, key, b, ttl).Err()
}

// GetCandlesCache returns cached compact authoritative indexed candles if present.
func (r *RedisNotify) GetCandlesCache(ctx context.Context, chainID int64, pool, interval, rangeKey string) ([]domain.Candle, bool, error) {
	return r.getCandlesCacheByKey(ctx, candleCacheKey(chainID, pool, interval, rangeKey), chainID, pool)
}

// SetCandlesCache stores compact authoritative indexed candles with a short TTL (LRU still applies).
func (r *RedisNotify) SetCandlesCache(ctx context.Context, chainID int64, pool, interval, rangeKey string, items []domain.Candle, ttl time.Duration) error {
	return r.setCandlesCacheByKey(ctx, candleCacheKey(chainID, pool, interval, rangeKey), items, ttl, CandleCacheTTL)
}

// GetGeckoCandlesCache returns cached compact GeckoTerminal fallback candles if present.
func (r *RedisNotify) GetGeckoCandlesCache(ctx context.Context, chainID int64, pool, interval, rangeKey string) ([]domain.Candle, bool, error) {
	return r.getCandlesCacheByKey(ctx, geckoCandleCacheKey(chainID, pool, interval, rangeKey), chainID, pool)
}

// SetGeckoCandlesCache stores compact GeckoTerminal fallback candles under cg: with a short TTL.
func (r *RedisNotify) SetGeckoCandlesCache(ctx context.Context, chainID int64, pool, interval, rangeKey string, items []domain.Candle, ttl time.Duration) error {
	return r.setCandlesCacheByKey(ctx, geckoCandleCacheKey(chainID, pool, interval, rangeKey), items, ttl, GeckoCandleCacheTTL)
}
