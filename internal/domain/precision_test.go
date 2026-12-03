package domain

import (
	"math/big"
	"testing"

	"github.com/shopspring/decimal"
)

func TestAmountFromRawDecimals(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		raw      string
		decimals uint8
		want     string
	}{
		{"USDC_6", "1000000", 6, "1"},
		{"cbBTC_8", "100000000", 8, "1"},
		{"WETH_18", "1000000000000000000", 18, "1"},
		{"AERO_fraction", "1500000000000000000", 18, "1.5"},
		{"USDC_large", "123456789", 6, "123.456789"},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			raw, ok := new(big.Int).SetString(tc.raw, 10)
			if !ok {
				t.Fatal("bad raw")
			}
			got, err := AmountFromRaw(raw, tc.decimals)
			if err != nil {
				t.Fatal(err)
			}
			want := decimal.RequireFromString(tc.want)
			if !got.Equal(want) {
				t.Fatalf("got %s want %s", got, want)
			}
		})
	}
}

func TestAmountFromSignedRawNegative(t *testing.T) {
	t.Parallel()
	raw := big.NewInt(-2_000_000) // -2 USDC raw
	got, err := AmountFromSignedRaw(raw, 6)
	if err != nil {
		t.Fatal(err)
	}
	want := decimal.RequireFromString("-2")
	if !got.Equal(want) {
		t.Fatalf("got %s want %s", got, want)
	}
}

func TestPriceFromSqrtPriceX96KnownVector(t *testing.T) {
	t.Parallel()
	// Precomputed: sqrtPriceX96 such that token1/token0 ≈ 2500 USDC per WETH
	// (decimals0=18, decimals1=6). Built with integer arithmetic offline:
	//   price_raw = 2500 * 10^(6-18) = 25 * 10^-10
	//   sqrtPriceX96 = floor(sqrt(price_raw) * 2^96)
	sqrtX96, ok := new(big.Int).SetString("3961408125713216879677197", 10)
	if !ok {
		t.Fatal("parse sqrt")
	}
	// Sanity: reconstruct roughly via our helper and check magnitude band.
	got, err := PriceFromSqrtPriceX96(sqrtX96, 18, 6)
	if err != nil {
		t.Fatal(err)
	}
	if got.LessThan(decimal.RequireFromString("2000")) || got.GreaterThan(decimal.RequireFromString("3500")) {
		t.Fatalf("unexpected price magnitude: %s", got)
	}

	// Exact round-trip construction without float64:
	// Choose integer ratio R = (sqrtX96)^2 / 2^192, then scale by 10^(d0-d1).
	q192 := new(big.Int).Lsh(big.NewInt(1), 192)
	num := new(big.Int).Mul(sqrtX96, sqrtX96)
	// price = num/q192 * 10^(18-6) = num/q192 * 1e12
	scale := new(big.Int).Exp(big.NewInt(10), big.NewInt(12), nil)
	num.Mul(num, scale)
	// Compare got to num/q192 using decimal
	exact := decimal.NewFromBigInt(num, 0).Div(decimal.NewFromBigInt(q192, 0))
	diff := got.Sub(exact).Abs()
	if diff.GreaterThan(decimal.RequireFromString("0.0000000001")) {
		t.Fatalf("helper drift: got %s exact %s", got, exact)
	}
}

func TestInvertAndMulPrice(t *testing.T) {
	t.Parallel()
	p := decimal.RequireFromString("3000")
	inv, err := InvertPrice(p)
	if err != nil {
		t.Fatal(err)
	}
	back := MulPrice(p, inv)
	if back.Sub(decimal.NewFromInt(1)).Abs().GreaterThan(decimal.RequireFromString("0.000000000001")) {
		t.Fatalf("roundtrip %s", back)
	}
	if _, err := InvertPrice(decimal.Zero); err == nil {
		t.Fatal("expected invert zero error")
	}
}

func TestIsWhaleTransfer(t *testing.T) {
	t.Parallel()
	if !IsWhaleTransfer(decimal.RequireFromString("10000"), decimal.Zero) {
		t.Fatal("10k should be whale")
	}
	if IsWhaleTransfer(decimal.RequireFromString("9999.99"), WhaleThresholdUSD) {
		t.Fatal("under threshold")
	}
}

func TestRawFromAmountRoundTrip(t *testing.T) {
	t.Parallel()
	amt := decimal.RequireFromString("1.5")
	raw, err := RawFromAmount(amt, 18)
	if err != nil {
		t.Fatal(err)
	}
	back, err := AmountFromRaw(raw, 18)
	if err != nil {
		t.Fatal(err)
	}
	if !back.Equal(amt) {
		t.Fatalf("got %s want %s", back, amt)
	}
}

func TestProfileBase(t *testing.T) {
	t.Parallel()
	p, err := Profile(ChainBase)
	if err != nil {
		t.Fatal(err)
	}
	if p.EthUSDAnchorPool != MustNormalizeAddress("0xd0b53d9277642d899DF5c87A3966A349A798F224") {
		t.Fatalf("anchor pool mismatch: %s", p.EthUSDAnchorPool)
	}
	if len(p.PublicRPCEndpoints) < 3 {
		t.Fatal("need failover RPCs")
	}
}
