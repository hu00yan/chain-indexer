package api

import (
	"fmt"
	"testing"

	"github.com/hu00yan/chain-indexer/internal/domain"
	"github.com/shopspring/decimal"
)

type stubOverviewRow struct {
	vals []any
}

func (s stubOverviewRow) Scan(dest ...any) error {
	if len(dest) != len(s.vals) {
		return fmt.Errorf("scan dest len=%d want %d", len(dest), len(s.vals))
	}
	for i := range dest {
		switch d := dest[i].(type) {
		case *string:
			*d = s.vals[i].(string)
		case *uint8:
			*d = s.vals[i].(uint8)
		case *int:
			*d = s.vals[i].(int)
		case *int64:
			*d = s.vals[i].(int64)
		default:
			return fmt.Errorf("unsupported dest %T at %d", dest[i], i)
		}
	}
	return nil
}

func TestScanTokenOverviewUsesStoredTVL(t *testing.T) {
	t.Parallel()
	row := stubOverviewRow{vals: []any{
		"0x4200000000000000000000000000000000000006", // address
		"WETH",                                       // symbol
		"Wrapped Ether",                              // name
		uint8(18),                                    // decimals
		"0xd0b53d9277642d899df5c87a3966a349a798f224", // primary_pool
		"univ3",                                      // pool_style
		5,                                            // pool_fee_bps
		"54321.50",                                   // tvl_usd
		"3000",                                       // price_usd
		"2990",                                       // price_5m_ago
		"2950",                                       // price_1h_ago
		"2900",                                       // price_6h_ago
		"2800",                                       // price_24h_ago
		"1000",                                       // vol24 (would be 3200 under old 3.2x estimate)
		"600",                                        // buy_vol24
		"400",                                        // sell_vol24
		int64(12),                                    // buys24
		int64(8),                                     // sells24
	}}

	ov, err := scanTokenOverview(row, domain.ChainBase)
	if err != nil {
		t.Fatalf("scanTokenOverview: %v", err)
	}
	if !ov.TVLUSD.Equal(decimal.RequireFromString("54321.50")) {
		t.Fatalf("TVLUSD = %s, want 54321.50", ov.TVLUSD)
	}
	if !ov.Volume24hUSD.Equal(decimal.RequireFromString("1000")) {
		t.Fatalf("Volume24hUSD = %s, want 1000", ov.Volume24hUSD)
	}
}
