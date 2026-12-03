package domain

import (
	"fmt"
	"math/big"

	"github.com/shopspring/decimal"
)

// AmountFromRaw converts a raw on-chain integer (uint256) into a human-scale decimal
// by dividing by 10^decimals. Never uses float64.
func AmountFromRaw(raw *big.Int, decimals uint8) (decimal.Decimal, error) {
	if raw == nil {
		return decimal.Zero, fmt.Errorf("nil raw amount")
	}
	if decimals > 77 {
		return decimal.Zero, fmt.Errorf("decimals out of range: %d", decimals)
	}
	scale := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(decimals)), nil)
	return decimal.NewFromBigInt(raw, 0).Div(decimal.NewFromBigInt(scale, 0)), nil
}

// AmountFromSignedRaw converts a signed int256 (e.g. UniV3 amount0/amount1) into decimal.
func AmountFromSignedRaw(raw *big.Int, decimals uint8) (decimal.Decimal, error) {
	return AmountFromRaw(raw, decimals)
}

// RawFromAmount multiplies a human-scale decimal by 10^decimals and returns the truncated integer.
func RawFromAmount(amount decimal.Decimal, decimals uint8) (*big.Int, error) {
	if decimals > 77 {
		return nil, fmt.Errorf("decimals out of range: %d", decimals)
	}
	scale := decimal.New(1, int32(decimals))
	raw := amount.Mul(scale).Truncate(0)
	bi := new(big.Int)
	bi, ok := bi.SetString(raw.String(), 10)
	if !ok {
		return nil, fmt.Errorf("cannot convert amount to big.Int: %s", raw.String())
	}
	return bi, nil
}

// PriceFromSqrtPriceX96 computes token1/token0 price from Uniswap V3 sqrtPriceX96.
// Formula: price = (sqrtPriceX96 / 2^96)^2 * 10^(decimals0 - decimals1)
// Result is token1 per token0 in human units (e.g. USDC per WETH when token0=WETH, token1=USDC).
func PriceFromSqrtPriceX96(sqrtPriceX96 *big.Int, decimals0, decimals1 uint8) (decimal.Decimal, error) {
	if sqrtPriceX96 == nil || sqrtPriceX96.Sign() <= 0 {
		return decimal.Zero, fmt.Errorf("invalid sqrtPriceX96")
	}
	// Use high-precision decimal: (sqrt / 2^96)^2 * 10^(d0-d1)
	q96 := new(big.Int).Lsh(big.NewInt(1), 96) // 2^96
	sqrt := decimal.NewFromBigInt(sqrtPriceX96, 0)
	denom := decimal.NewFromBigInt(q96, 0)
	ratio := sqrt.Div(denom)
	price := ratio.Mul(ratio)

	exp := int32(decimals0) - int32(decimals1)
	scale := decimal.New(1, exp) // 10^exp
	return price.Mul(scale), nil
}

// InvertPrice returns 1/price with shopspring/decimal (no float64).
func InvertPrice(price decimal.Decimal) (decimal.Decimal, error) {
	if price.IsZero() {
		return decimal.Zero, fmt.Errorf("cannot invert zero price")
	}
	return decimal.NewFromInt(1).Div(price), nil
}

// MulPrice multiplies two decimal prices without float64.
func MulPrice(a, b decimal.Decimal) decimal.Decimal {
	return a.Mul(b)
}

// WhaleThresholdUSD is the default USD notional that flags a whale transfer.
var WhaleThresholdUSD = decimal.RequireFromString("10000")

// IsWhaleTransfer reports whether usdNotional >= threshold (default $10,000).
func IsWhaleTransfer(usdNotional, threshold decimal.Decimal) bool {
	if threshold.IsZero() {
		threshold = WhaleThresholdUSD
	}
	return usdNotional.GreaterThanOrEqual(threshold)
}
