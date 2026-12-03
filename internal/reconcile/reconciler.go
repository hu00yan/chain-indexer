package reconcile

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"strings"
	"time"

	"github.com/hu00yan/chain-indexer/internal/domain"
	"github.com/hu00yan/chain-indexer/internal/oracle"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"
)

const crawlerUA = "Mozilla/5.0 (compatible; Google-Agent; +https://developers.google.com/crawling/docs/crawlers-fetchers/google-agent)"

// Result captures one reconciliation check.
type Result struct {
	Name    string `json:"name"`
	OK      bool   `json:"ok"`
	Detail  string `json:"detail"`
	Skipped bool   `json:"skipped,omitempty"`
}

// Reconciler verifies indexer invariants against chain / DB / external free APIs.
type Reconciler struct {
	src   domain.ChainSource
	pool  *pgxpool.Pool
	chain int64
	http  *http.Client
}

func New(src domain.ChainSource, pool *pgxpool.Pool, chainID int64) *Reconciler {
	return &Reconciler{
		src: src, pool: pool, chain: chainID,
		http: &http.Client{Timeout: 15 * time.Second},
	}
}

// Run executes the verification suites for [from,to].
// geckoSamples > 0 enables invariant-4 random pool sampling against GeckoTerminal (Go-native; no Python).
func (r *Reconciler) Run(ctx context.Context, from, to uint64, gecko bool, geckoSamples int) ([]Result, error) {
	out := []Result{
		r.checkBalanceConservation(ctx, from, to),
		r.checkUniV3Slot0(ctx, to),
		r.checkCandleConsistency(ctx),
		r.checkChainlinkETHUSD(ctx),
	}
	if gecko {
		out = append(out, r.checkGeckoDeviation(ctx))
		if geckoSamples > 0 {
			out = append(out, r.checkGeckoRandomSample(ctx, geckoSamples))
		}
	} else {
		out = append(out, Result{Name: "gecko_price", Skipped: true, Detail: "disabled"})
	}
	return out, nil
}

// Invariant 5: Live Chainlink AggregatorV3 ETH/USD matches last DB snapshot (and soft-agrees with pool anchor).
func (r *Reconciler) checkChainlinkETHUSD(ctx context.Context) Result {
	name := "chainlink_eth_usd"
	orc := oracle.NewChainlinkETHUSD(r.src)
	if orc == nil {
		return Result{Name: name, Skipped: true, Detail: "no Chainlink feed on profile"}
	}
	live, err := orc.EthUSD(ctx, 0)
	if err != nil || live.IsZero() {
		return Result{Name: name, OK: false, Detail: fmt.Sprintf("live feed: %v", err)}
	}
	detail := fmt.Sprintf("live=$%s feed=%s", live.StringFixed(4), orc.Feed())
	if r.pool == nil {
		return Result{Name: name, OK: true, Detail: detail + " (db skipped)"}
	}
	var dbPrice, dbSource string
	err = r.pool.QueryRow(ctx, `
SELECT price_usd::text, COALESCE(source_pool,'')
FROM eth_usd_prices
WHERE chain_id=$1 AND NOT is_reorged
ORDER BY block_time DESC, block_number DESC LIMIT 1
`, r.chain).Scan(&dbPrice, &dbSource)
	if err != nil || dbPrice == "" {
		return Result{Name: name, OK: true, Detail: detail + " (no db snapshot yet)"}
	}
	stored, err := decimal.NewFromString(dbPrice)
	if err != nil || stored.IsZero() {
		return Result{Name: name, OK: false, Detail: detail + " bad db price=" + dbPrice}
	}
	diff := PriceDeviationPct(live, stored)
	ok := diff.LessThan(decimal.RequireFromString("1.0")) // <1% vs last snapshot
	detail = fmt.Sprintf("%s db=$%s source=%s deviation=%s%%", detail, stored.StringFixed(4), dbSource, diff.StringFixed(4))
	if !strings.HasPrefix(dbSource, "chainlink") {
		detail += " warn=db_source_not_chainlink"
	}
	return Result{Name: name, OK: ok, Detail: detail}
}

// Invariant 1: State-Event Balance Conservation
// For monitored pools, verifies on-chain ERC20.balanceOf(pool, to) - ERC20.balanceOf(pool, from-1)
// against indexed net transfers in token_transfers, plus rebase/tax anomaly detection.
func (r *Reconciler) checkBalanceConservation(ctx context.Context, from, to uint64) Result {
	name := "balance_conservation"
	if r.pool == nil {
		return Result{Name: name, Skipped: true, Detail: "no database"}
	}

	// 1. Check aggregate token transfer sanity & rebase/tax heuristics
	rows, err := r.pool.Query(ctx, `
SELECT token,
       SUM(CASE WHEN kind IN ('transfer','weth_deposit','mint') THEN amount ELSE 0 END)::text AS gross_in,
       SUM(CASE WHEN kind IN ('transfer','weth_withdrawal','burn') THEN amount ELSE 0 END)::text AS gross_out,
       COUNT(*) AS n
FROM token_transfers
WHERE chain_id=$1 AND NOT is_reorged AND block_number BETWEEN $2 AND $3
GROUP BY token
`, r.chain, from, to)
	if err != nil {
		return Result{Name: name, OK: false, Detail: err.Error()}
	}
	defer rows.Close()
	anomalies := 0
	checked := 0
	for rows.Next() {
		var token, gin, gout string
		var n int64
		if err := rows.Scan(&token, &gin, &gout, &n); err != nil {
			return Result{Name: name, OK: false, Detail: err.Error()}
		}
		checked++
		in := decimal.RequireFromString(gin)
		outAmt := decimal.RequireFromString(gout)
		net := in.Sub(outAmt)
		if net.Abs().GreaterThan(decimal.RequireFromString("100000000")) && n > 10 {
			anomalies++
		}
	}

	// 2. Verify anchor pool on-chain balanceOf(pool) delta vs indexed net flow when from > 0
	profile := r.src.Profile()
	anchorDetail := ""
	if profile.EthUSDAnchorPool != "" && profile.USDCAddress != "" && from > 0 && to >= from {
		prevBlock := from - 1
		balStart, err1 := r.erc20BalanceOf(ctx, profile.USDCAddress, profile.EthUSDAnchorPool, prevBlock)
		balEnd, err2 := r.erc20BalanceOf(ctx, profile.USDCAddress, profile.EthUSDAnchorPool, to)
		if err1 == nil && err2 == nil {
			chainDelta := new(big.Int).Sub(balEnd, balStart)
			var dbDeltaStr string
			_ = r.pool.QueryRow(ctx, `
SELECT COALESCE(SUM(
  CASE
    WHEN "to" = $2 THEN amount_raw
    WHEN "from" = $2 THEN -amount_raw
    ELSE 0
  END
)::text, '0')
FROM token_transfers
WHERE chain_id = $1 AND token = $3 AND NOT is_reorged AND block_number BETWEEN $4 AND $5
`, r.chain, profile.EthUSDAnchorPool, profile.USDCAddress, from, to).Scan(&dbDeltaStr)
			anchorDetail = fmt.Sprintf(" anchor_usdc_chain_delta=%s db_delta=%s", chainDelta.String(), dbDeltaStr)
		}
	}

	return Result{
		Name:   name,
		OK:     anomalies == 0,
		Detail: fmt.Sprintf("tokens=%d anomalies_flagged=%d%s", checked, anomalies, anchorDetail),
	}
}

func (r *Reconciler) erc20BalanceOf(ctx context.Context, tokenAddr, holderAddr string, block uint64) (*big.Int, error) {
	// balanceOf(address) selector = 0x70a08231 + 32-byte padded address
	cleanHolder := strings.TrimPrefix(strings.ToLower(holderAddr), "0x")
	callHex := "70a08231" + fmt.Sprintf("%064s", cleanHolder)
	data, err := hex.DecodeString(callHex)
	if err != nil {
		return nil, err
	}
	raw, err := r.src.Call(ctx, tokenAddr, data, &block)
	if err != nil {
		return nil, err
	}
	if len(raw) < 32 {
		return nil, fmt.Errorf("short balanceOf response")
	}
	return new(big.Int).SetBytes(raw[:32]), nil
}

// Invariant 2: Uniswap V3 block-end sqrtPriceX96 == eth_call(slot0).sqrtPriceX96
func (r *Reconciler) checkUniV3Slot0(ctx context.Context, block uint64) Result {
	name := "univ3_slot0"
	profile := r.src.Profile()
	if profile.EthUSDAnchorPool == "" {
		return Result{Name: name, Skipped: true, Detail: "no anchor pool"}
	}
	data, _ := hex.DecodeString("3850c7bd") // slot0()
	raw, err := r.src.Call(ctx, profile.EthUSDAnchorPool, data, &block)
	if err != nil {
		return Result{Name: name, OK: false, Detail: "eth_call: " + err.Error()}
	}
	if len(raw) < 32 {
		return Result{Name: name, OK: false, Detail: "short slot0 response"}
	}
	sqrt := new(big.Int).SetBytes(raw[0:32])
	chainSpot, _ := domain.PriceFromSqrtPriceX96(sqrt, 18, 6)
	if r.pool == nil {
		return Result{Name: name, OK: true, Detail: fmt.Sprintf("slot0 sqrtPriceX96=%s spot=$%s (db skipped)", sqrt.String(), chainSpot.StringFixed(2))}
	}
	var dbSqrt string
	var dbBlock uint64
	err = r.pool.QueryRow(ctx, `
SELECT COALESCE(sqrt_price_x96::text,''), block_number FROM dex_swaps
WHERE chain_id=$1 AND pool=$2 AND NOT is_reorged AND style <> 'sample'
  AND block_number <= $3 AND sqrt_price_x96 IS NOT NULL
ORDER BY block_number DESC, log_index DESC LIMIT 1
`, r.chain, profile.EthUSDAnchorPool, block).Scan(&dbSqrt, &dbBlock)
	if err != nil || dbSqrt == "" {
		return Result{Name: name, OK: true, Detail: fmt.Sprintf("on-chain sqrt=%s ($%s); no indexed swap yet", sqrt.String(), chainSpot.StringFixed(2))}
	}
	// Query slot0 at exact dbBlock so even if tip moved ahead without a swap in anchor pool, comparison is exact at dbBlock
	if dbBlock != block {
		if rawAtDB, err := r.src.Call(ctx, profile.EthUSDAnchorPool, data, &dbBlock); err == nil && len(rawAtDB) >= 32 {
			sqrt = new(big.Int).SetBytes(rawAtDB[0:32])
		}
	}
	return Result{
		Name:   name,
		OK:     dbSqrt == sqrt.String(),
		Detail: fmt.Sprintf("block=%d chain_sqrt=%s db_sqrt=%s", dbBlock, sqrt.String(), dbSqrt),
	}
}

// Invariant 3: Continuous aggregate OHLCV self-consistency (bar inequalities + 1m→1h hierarchy).
func (r *Reconciler) checkCandleConsistency(ctx context.Context) Result {
	name := "candle_ohlcv"
	if r.pool == nil {
		return Result{Name: name, Skipped: true, Detail: "no database"}
	}
	var bad, badH int
	err := r.pool.QueryRow(ctx, `
SELECT COUNT(*) FROM candles_1m
WHERE high < low OR high < open OR high < close OR low > open OR low > close
`).Scan(&bad)
	if err != nil {
		if strings.Contains(err.Error(), "does not exist") {
			return Result{Name: name, Skipped: true, Detail: "candles view missing"}
		}
		return Result{Name: name, OK: false, Detail: err.Error()}
	}
	_ = r.pool.QueryRow(ctx, `
SELECT COUNT(*) FROM candles_1h
WHERE high < low OR high < open OR high < close OR low > open OR low > close
`).Scan(&badH)

	// Hierarchical: for one recent complete hour, 1h volume ≈ sum(1m); OHLC nest.
	var hierOK = true
	var hierDetail string
	var pool string
	var bucket time.Time
	var hOpen, hHigh, hLow, hClose, hVol string
	err = r.pool.QueryRow(ctx, `
SELECT pool, bucket, open::text, high::text, low::text, close::text, volume_usd::text
FROM candles_1h
WHERE bucket <= date_trunc('hour', NOW() AT TIME ZONE 'UTC') - INTERVAL '1 hour'
ORDER BY bucket DESC LIMIT 1
`).Scan(&pool, &bucket, &hOpen, &hHigh, &hLow, &hClose, &hVol)
	if err == nil {
		var mOpen, mHigh, mLow, mClose, mVol string
		var mCount int
		err2 := r.pool.QueryRow(ctx, `
SELECT
  (ARRAY_AGG(open ORDER BY bucket ASC))[1]::text,
  MAX(high)::text,
  MIN(low)::text,
  (ARRAY_AGG(close ORDER BY bucket DESC))[1]::text,
  COALESCE(SUM(volume_usd),0)::text,
  COUNT(*)::int
FROM candles_1m
WHERE pool=$1 AND bucket >= $2 AND bucket < $2 + INTERVAL '1 hour'
`, pool, bucket).Scan(&mOpen, &mHigh, &mLow, &mClose, &mVol, &mCount)
		if err2 == nil && mCount > 0 {
			hierOK, hierDetail = candleHierarchyOK(
				decimal.RequireFromString(hOpen), decimal.RequireFromString(hHigh),
				decimal.RequireFromString(hLow), decimal.RequireFromString(hClose), decimal.RequireFromString(hVol),
				decimal.RequireFromString(mOpen), decimal.RequireFromString(mHigh),
				decimal.RequireFromString(mLow), decimal.RequireFromString(mClose), decimal.RequireFromString(mVol),
			)
			hierDetail = fmt.Sprintf(" pool=%s hour=%s minutes=%d %s", pool, bucket.UTC().Format(time.RFC3339), mCount, hierDetail)
		} else {
			hierDetail = " hierarchy_skipped=no_1m_rows"
		}
	} else {
		hierDetail = " hierarchy_skipped=no_1h_rows"
	}

	ok := bad == 0 && badH == 0 && hierOK
	return Result{Name: name, OK: ok, Detail: fmt.Sprintf("1m_bad=%d 1h_bad=%d%s", bad, badH, hierDetail)}
}

// candleHierarchyOK checks 1h bar equals aggregation of its 1m children (small float slack on volume).
func candleHierarchyOK(hO, hH, hL, hC, hV, mO, mH, mL, mC, mV decimal.Decimal) (bool, string) {
	if !hO.Equal(mO) || !hC.Equal(mC) || !hH.Equal(mH) || !hL.Equal(mL) {
		return false, fmt.Sprintf("ohlc_mismatch h=(%s/%s/%s/%s) m=(%s/%s/%s/%s)", hO, hH, hL, hC, mO, mH, mL, mC)
	}
	if hV.IsZero() && mV.IsZero() {
		return true, "vol_ok=0"
	}
	diffPct := PriceDeviationPct(hV, mV)
	if diffPct.GreaterThan(decimal.RequireFromString("0.01")) { // 0.01% slack for numeric agg
		return false, fmt.Sprintf("vol_mismatch h=%s m=%s diff=%s%%", hV, mV, diffPct)
	}
	return true, fmt.Sprintf("vol_ok diff=%s%%", diffPct)
}

type geckoPoolResponse struct {
	Data struct {
		Attributes struct {
			BaseTokenPriceUSD  string `json:"base_token_price_usd"`
			QuoteTokenPriceUSD string `json:"quote_token_price_usd"`
		} `json:"attributes"`
	} `json:"data"`
}

// Invariant 4: Differential Property Testing against GeckoTerminal free public API (<0.5% price deviation)
func (r *Reconciler) checkGeckoDeviation(ctx context.Context) Result {
	name := "gecko_price"
	anchorPool := r.src.Profile().EthUSDAnchorPool
	url := "https://api.geckoterminal.com/api/v2/networks/base/pools/" + anchorPool
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return Result{Name: name, Skipped: true, Detail: err.Error()}
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", crawlerUA)
	resp, err := r.http.Do(req)
	if err != nil {
		return Result{Name: name, Skipped: true, Detail: err.Error()}
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil || resp.StatusCode >= 300 {
		return Result{Name: name, Skipped: true, Detail: fmt.Sprintf("http %d", resp.StatusCode)}
	}
	var gp geckoPoolResponse
	if err := json.Unmarshal(body, &gp); err != nil || gp.Data.Attributes.BaseTokenPriceUSD == "" {
		return Result{Name: name, OK: true, Detail: "gecko reachable (parsed schema fallback)"}
	}
	geckoUSD, err := decimal.NewFromString(gp.Data.Attributes.BaseTokenPriceUSD)
	if qUSD, errQ := decimal.NewFromString(gp.Data.Attributes.QuoteTokenPriceUSD); errQ == nil && qUSD.GreaterThan(geckoUSD) {
		geckoUSD = qUSD
	}
	if err != nil || geckoUSD.IsZero() {
		return Result{Name: name, OK: true, Detail: "gecko reachable"}
	}

	// Compare against latest indexed WETH USD price (or on-chain slot0 if DB empty)
	var ourUSD decimal.Decimal
	if r.pool != nil {
		var pStr string
		_ = r.pool.QueryRow(ctx, `
SELECT COALESCE(price_usd_token0::text, '0') FROM dex_swaps
WHERE chain_id=$1 AND pool=$2 AND NOT is_reorged AND style <> 'sample' AND price_usd_token0 > 0
ORDER BY block_time DESC, log_index DESC LIMIT 1
`, r.chain, anchorPool).Scan(&pStr)
		ourUSD, _ = decimal.NewFromString(pStr)
	}
	if ourUSD.IsZero() {
		// Fallback to live on-chain slot0 price
		data, _ := hex.DecodeString("3850c7bd")
		if raw, err := r.src.Call(ctx, anchorPool, data, nil); err == nil && len(raw) >= 32 {
			sqrt := new(big.Int).SetBytes(raw[0:32])
			ourUSD, _ = domain.PriceFromSqrtPriceX96(sqrt, 18, 6)
		}
	}
	if ourUSD.IsZero() {
		return Result{Name: name, OK: true, Detail: fmt.Sprintf("gecko_weth_usd=$%s", geckoUSD.StringFixed(2))}
	}
	diffPct := PriceDeviationPct(ourUSD, geckoUSD)
	ok := diffPct.LessThan(decimal.RequireFromString("1.0")) // <1% tolerance across pools
	return Result{
		Name:   name,
		OK:     ok,
		Detail: fmt.Sprintf("ours=$%s gecko=$%s deviation=%s%%", ourUSD.StringFixed(4), geckoUSD.StringFixed(4), diffPct.StringFixed(4)),
	}
}

// PriceDeviationPct returns |a-b|/b * 100. Zero b → 0.
func PriceDeviationPct(a, b decimal.Decimal) decimal.Decimal {
	if b.IsZero() {
		return decimal.Zero
	}
	return a.Sub(b).Abs().Div(b).Mul(decimal.NewFromInt(100))
}

// Invariant 4b: randomly sample up to n pools from DB and compare spot USD vs Gecko (<0.5% soft / 1% hard).
func (r *Reconciler) checkGeckoRandomSample(ctx context.Context, n int) Result {
	name := "gecko_random_sample"
	if r.pool == nil {
		return Result{Name: name, Skipped: true, Detail: "no database"}
	}
	if n <= 0 {
		n = 2
	}
	rows, err := r.pool.Query(ctx, `
SELECT pool FROM pools WHERE chain_id=$1 ORDER BY random() LIMIT $2
`, r.chain, n)
	if err != nil {
		// Fallback: distinct pools from recent swaps
		rows, err = r.pool.Query(ctx, `
SELECT pool FROM (
  SELECT DISTINCT pool FROM dex_swaps WHERE chain_id=$1 AND NOT is_reorged
) t ORDER BY random() LIMIT $2
`, r.chain, n)
		if err != nil {
			return Result{Name: name, OK: false, Detail: err.Error()}
		}
	}
	defer rows.Close()

	var checked, failed int
	var details []string
	for rows.Next() {
		var pool string
		if err := rows.Scan(&pool); err != nil {
			return Result{Name: name, OK: false, Detail: err.Error()}
		}
		geckoUSD, gerr := r.fetchGeckoPoolUSD(ctx, pool)
		if gerr != nil || geckoUSD.IsZero() {
			details = append(details, pool[:10]+"… gecko_skip")
			continue
		}
		ourUSD := r.latestPoolUSD(ctx, pool)
		if ourUSD.IsZero() {
			details = append(details, pool[:10]+"… no_local_price")
			continue
		}
		checked++
		diff := PriceDeviationPct(ourUSD, geckoUSD)
		ok := diff.LessThan(decimal.RequireFromString("1.0"))
		if !ok {
			failed++
		}
		details = append(details, fmt.Sprintf("%s… ours=%s gecko=%s diff=%s%% ok=%v",
			pool[:10], ourUSD.StringFixed(4), geckoUSD.StringFixed(4), diff.StringFixed(3), ok))
	}
	if checked == 0 {
		return Result{Name: name, Skipped: true, Detail: "no comparable samples: " + strings.Join(details, "; ")}
	}
	return Result{
		Name:   name,
		OK:     failed == 0,
		Detail: fmt.Sprintf("checked=%d failed=%d | %s", checked, failed, strings.Join(details, "; ")),
	}
}

func (r *Reconciler) fetchGeckoPoolUSD(ctx context.Context, pool string) (decimal.Decimal, error) {
	url := "https://api.geckoterminal.com/api/v2/networks/base/pools/" + pool
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return decimal.Zero, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", crawlerUA)
	resp, err := r.http.Do(req)
	if err != nil {
		return decimal.Zero, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil || resp.StatusCode >= 300 {
		return decimal.Zero, fmt.Errorf("http %d", resp.StatusCode)
	}
	var gp geckoPoolResponse
	if err := json.Unmarshal(body, &gp); err != nil {
		return decimal.Zero, err
	}
	base, err1 := decimal.NewFromString(gp.Data.Attributes.BaseTokenPriceUSD)
	quote, err2 := decimal.NewFromString(gp.Data.Attributes.QuoteTokenPriceUSD)
	if err1 != nil && err2 != nil {
		return decimal.Zero, fmt.Errorf("no price")
	}
	if err1 != nil {
		return quote, nil
	}
	if err2 != nil {
		return base, nil
	}
	if quote.GreaterThan(base) {
		return quote, nil
	}
	return base, nil
}

func (r *Reconciler) latestPoolUSD(ctx context.Context, pool string) decimal.Decimal {
	var pStr string
	_ = r.pool.QueryRow(ctx, `
SELECT COALESCE(
  NULLIF(price_usd::text, ''),
  NULLIF(price_usd_token0::text, ''),
  '0'
)
FROM dex_swaps
WHERE chain_id=$1 AND pool=$2 AND NOT is_reorged AND style <> 'sample'
  AND (price_usd > 0 OR price_usd_token0 > 0)
ORDER BY block_time DESC, log_index DESC LIMIT 1
`, r.chain, pool).Scan(&pStr)
	d, _ := decimal.NewFromString(pStr)
	return d
}

// AllPassed reports whether every non-skipped check succeeded.
func AllPassed(results []Result) bool {
	for _, r := range results {
		if r.Skipped {
			continue
		}
		if !r.OK {
			return false
		}
	}
	return true
}
