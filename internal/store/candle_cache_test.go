package store

import (
	"testing"
	"time"

	"github.com/hu00yan/chain-indexer/internal/domain"
	"github.com/shopspring/decimal"
)

func TestEncodeDecodeCandlesRoundTrip(t *testing.T) {
	t.Parallel()
	pool := domain.MustNormalizeAddress("0xd0b53d9277642d899DF5c87A3966A349A798F224")
	in := []domain.Candle{{
		ChainID: domain.ChainBase, Pool: pool,
		Bucket:    time.Unix(1_700_000_000, 0).UTC(),
		Open:      decimal.RequireFromString("100.5"),
		High:      decimal.RequireFromString("110"),
		Low:       decimal.RequireFromString("90"),
		Close:     decimal.RequireFromString("105.25"),
		VolumeUSD: decimal.RequireFromString("1234.56"),
	}}
	b, err := EncodeCandles(in)
	if err != nil {
		t.Fatal(err)
	}
	// Compact form must not include field names.
	if contains := string(b); containsField(contains, "volume_usd") || containsField(contains, "bucket") {
		t.Fatalf("not compact: %s", b)
	}
	out, err := DecodeCandles(b, domain.ChainBase, pool)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 1 || out[0].Bucket.Unix() != 1_700_000_000 {
		t.Fatalf("bad decode %+v", out)
	}
	if out[0].Close.Sub(in[0].Close).Abs().GreaterThan(decimal.RequireFromString("0.01")) {
		t.Fatalf("close drift %s vs %s", out[0].Close, in[0].Close)
	}
}

func containsField(s, f string) bool {
	return len(s) >= len(f) && (s == f || len(s) > 0 && (func() bool {
		for i := 0; i+len(f) <= len(s); i++ {
			if s[i:i+len(f)] == f {
				return true
			}
		}
		return false
	})())
}

func TestCandleCacheKeyStrips0x(t *testing.T) {
	t.Parallel()
	a := candleCacheKey(8453, "0xAbC", "1h", "7d")
	b := candleCacheKey(8453, "AbC", "1h", "7d")
	if a != b {
		t.Fatalf("%s vs %s", a, b)
	}
}

func TestGeckoVsIndexedCacheKeySeparation(t *testing.T) {
	t.Parallel()
	cKey := candleCacheKey(8453, "0xAbC", "1h", "7d")
	cgKey := geckoCandleCacheKey(8453, "0xAbC", "1h", "7d")
	if cKey == cgKey {
		t.Fatalf("indexed key %q and gecko key %q must not collide", cKey, cgKey)
	}
	if cKey != "c:8453:AbC:1h:7d" {
		t.Fatalf("unexpected indexed key: %q", cKey)
	}
	if cgKey != "cg:8453:AbC:1h:7d" {
		t.Fatalf("unexpected gecko key: %q", cgKey)
	}
}
