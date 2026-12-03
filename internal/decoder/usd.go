package decoder

import (
	"github.com/hu00yan/chain-indexer/internal/domain"
	"github.com/shopspring/decimal"
)

// PriceSwapUSD prices a V2-style swap using absolute notional and EthUSD anchor.
// Returns (token1_per_token0, usd_token0, usd_token1, volume_usd).
func PriceSwapUSD(
	amt0, amt1 decimal.Decimal,
	t0, t1 domain.Token,
	ethUSD decimal.Decimal,
) (price, usd0, usd1, vol decimal.Decimal) {
	abs0 := amt0.Abs()
	abs1 := amt1.Abs()
	if !abs0.IsZero() {
		price = abs1.Div(abs0)
	}
	usd0, usd1 = TokenUSDPair(t0, t1, price, ethUSD)
	vol = volumeUSD(abs0, abs1, usd0, usd1)
	return
}

// PriceFromSqrtAndAnchor combines sqrtPrice spot with EthUSD / stable routing.
func PriceFromSqrtAndAnchor(
	priceT1PerT0 decimal.Decimal,
	amt0, amt1 decimal.Decimal,
	t0, t1 domain.Token,
	ethUSD decimal.Decimal,
	pool domain.Pool,
) (price, usd0, usd1, vol decimal.Decimal) {
	price = priceT1PerT0
	if pool.IsUSDAnchor {
		// Anchor pool: prefer direct stable pricing from spot.
		usd0, usd1 = AnchorUSD(t0, t1, price)
		if !ethUSD.IsZero() {
			// Prefer live ethUSD if caller already resolved it for the block.
			if t0.IsWETH {
				usd0 = ethUSD
				if !price.IsZero() {
					usd1 = ethUSD.Div(price) // if price is USDC per WETH, usd1 should be ~1
					if t1.IsStable {
						usd1 = decimal.NewFromInt(1)
					}
				}
			} else if t1.IsWETH {
				usd1 = ethUSD
				if t0.IsStable {
					usd0 = decimal.NewFromInt(1)
				}
			}
		}
	} else {
		usd0, usd1 = TokenUSDPair(t0, t1, price, ethUSD)
	}
	vol = volumeUSD(amt0.Abs(), amt1.Abs(), usd0, usd1)
	return price, usd0, usd1, vol
}

// AnchorUSD derives USD prices for the WETH/USDC (or similar) anchor pool spot.
func AnchorUSD(t0, t1 domain.Token, priceT1PerT0 decimal.Decimal) (usd0, usd1 decimal.Decimal) {
	switch {
	case t0.IsWETH && t1.IsStable:
		usd0 = priceT1PerT0 // USDC per WETH
		usd1 = decimal.NewFromInt(1)
	case t1.IsWETH && t0.IsStable:
		usd1 = decimal.NewFromInt(1).Div(priceT1PerT0) // if price is WETH per USDC
		usd0 = decimal.NewFromInt(1)
		if !priceT1PerT0.IsZero() {
			usd1 = decimal.NewFromInt(1).Div(priceT1PerT0)
		}
	case t0.IsStable && t1.IsStable:
		usd0 = decimal.NewFromInt(1)
		usd1 = decimal.NewFromInt(1)
	default:
		usd0 = decimal.Zero
		usd1 = decimal.Zero
	}
	return
}

// EthUSDFromAnchor returns WETH USD price from an anchor pool spot (token1 per token0).
func EthUSDFromAnchor(t0, t1 domain.Token, priceT1PerT0 decimal.Decimal) (decimal.Decimal, error) {
	usd0, usd1 := AnchorUSD(t0, t1, priceT1PerT0)
	if t0.IsWETH && !usd0.IsZero() {
		return usd0, nil
	}
	if t1.IsWETH && !usd1.IsZero() {
		return usd1, nil
	}
	return decimal.Zero, domain.ErrNoETHUSD
}

// TokenUSDPair routes USD via WETH or stables using spot token1/token0.
func TokenUSDPair(t0, t1 domain.Token, priceT1PerT0, ethUSD decimal.Decimal) (usd0, usd1 decimal.Decimal) {
	switch {
	case t0.IsStable:
		usd0 = decimal.NewFromInt(1)
	case t0.IsWETH:
		usd0 = ethUSD
	}
	switch {
	case t1.IsStable:
		usd1 = decimal.NewFromInt(1)
	case t1.IsWETH:
		usd1 = ethUSD
	}

	// Derive the unknown side via spot.
	if usd0.IsZero() && !usd1.IsZero() && !priceT1PerT0.IsZero() {
		// price = t1/t0 => t0_usd = t1_usd * (t1/t0)? No:
		// 1 t0 = price t1 => usd0 = price * usd1
		usd0 = priceT1PerT0.Mul(usd1)
	}
	if usd1.IsZero() && !usd0.IsZero() && !priceT1PerT0.IsZero() {
		// 1 t0 = price t1 => usd1 = usd0 / price
		usd1 = usd0.Div(priceT1PerT0)
	}
	return
}

func volumeUSD(abs0, abs1, usd0, usd1 decimal.Decimal) decimal.Decimal {
	v0 := abs0.Mul(usd0)
	v1 := abs1.Mul(usd1)
	// Prefer the stable/WETH side when available; else average of both notionals.
	switch {
	case !v0.IsZero() && v1.IsZero():
		return v0
	case !v1.IsZero() && v0.IsZero():
		return v1
	case !v0.IsZero() && !v1.IsZero():
		return v0.Add(v1).Div(decimal.NewFromInt(2))
	default:
		return decimal.Zero
	}
}
