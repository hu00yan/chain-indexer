package api

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/hu00yan/chain-indexer/internal/domain"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"
)

// PostgresQuery implements QueryStore against TimescaleDB.
type PostgresQuery struct {
	pool *pgxpool.Pool
}

func NewPostgresQuery(pool *pgxpool.Pool) *PostgresQuery {
	return &PostgresQuery{pool: pool}
}

func (q *PostgresQuery) ListTokenOverviews(ctx context.Context, chainID int64) ([]domain.TokenOverview, error) {
	// Volume aggregates only count real dex_swaps (sampler writes price_samples, not dex_swaps).
	// TVLUSD comes from the token's primary pool (pools.tvl_usd), updated periodically from on-chain balances.
	const sql = `
WITH recent_swaps_24h AS (
  SELECT
    p.token0, p.token1,
    s.amount0, s.amount1,
    s.volume_usd
  FROM dex_swaps s
  JOIN pools p ON p.chain_id = s.chain_id AND p.address = s.pool
  WHERE s.chain_id = $1
    AND NOT s.is_reorged
    AND s.style <> 'sample'
    AND s.block_time > NOW() - INTERVAL '24 hours'
),
vol24 AS (
  SELECT
    leg.token_address,
    SUM(rs.volume_usd) AS vol24,
    SUM(CASE WHEN leg.amount < 0 THEN rs.volume_usd ELSE 0 END) AS buy_vol24,
    SUM(CASE WHEN leg.amount > 0 THEN rs.volume_usd ELSE 0 END) AS sell_vol24,
    COUNT(*) FILTER (WHERE leg.amount < 0) AS buys24,
    COUNT(*) FILTER (WHERE leg.amount > 0) AS sells24
  FROM recent_swaps_24h rs
  CROSS JOIN LATERAL (
    VALUES (rs.token0, rs.amount0), (rs.token1, rs.amount1)
  ) AS leg(token_address, amount)
  GROUP BY leg.token_address
),
token_pools AS (
  SELECT p.token0 AS token_address, p.address AS pool, 0 AS side
  FROM pools p
  WHERE p.chain_id = $1
  UNION ALL
  SELECT p.token1 AS token_address, p.address AS pool, 1 AS side
  FROM pools p
  WHERE p.chain_id = $1
),
horizons AS (
  SELECT 'now'::text AS h, NOW() AS cutoff
  UNION ALL SELECT '5m',  NOW() - INTERVAL '5 minutes'
  UNION ALL SELECT '1h',  NOW() - INTERVAL '1 hour'
  UNION ALL SELECT '6h',  NOW() - INTERVAL '6 hours'
  UNION ALL SELECT '24h', NOW() - INTERVAL '24 hours'
),
pool_horizon_prices AS (
  SELECT
    tp.token_address,
    hz.h,
    lp.block_time,
    lp.log_index,
    lp.price_usd
  FROM token_pools tp
  CROSS JOIN horizons hz
  CROSS JOIN LATERAL (
    SELECT
      s.block_time,
      s.log_index,
      CASE WHEN tp.side = 0 THEN s.price_usd_token0 ELSE s.price_usd_token1 END AS price_usd
    FROM dex_swaps s
    WHERE s.chain_id = $1
      AND s.pool = tp.pool
      AND NOT s.is_reorged
      AND s.style <> 'sample'
      AND s.block_time <= hz.cutoff
      AND ((tp.side = 0 AND s.price_usd_token0 > 0) OR (tp.side = 1 AND s.price_usd_token1 > 0))
    ORDER BY s.block_time DESC, s.log_index DESC
    LIMIT 1
  ) lp
),
ranked_prices AS (
  SELECT DISTINCT ON (token_address, h)
    token_address,
    h,
    price_usd
  FROM pool_horizon_prices
  ORDER BY token_address, h, block_time DESC, log_index DESC
),
latest_prices AS (
  SELECT
    token_address,
    MAX(CASE WHEN h = 'now' THEN price_usd END)::text AS price_usd,
    MAX(CASE WHEN h = '5m'  THEN price_usd END)::text AS price_5m_ago,
    MAX(CASE WHEN h = '1h'  THEN price_usd END)::text AS price_1h_ago,
    MAX(CASE WHEN h = '6h'  THEN price_usd END)::text AS price_6h_ago,
    MAX(CASE WHEN h = '24h' THEN price_usd END)::text AS price_24h_ago
  FROM ranked_prices
  GROUP BY token_address
)
SELECT
  t.address, t.symbol, t.name, t.decimals,
  COALESCE(pp.address, '') AS primary_pool,
  COALESCE(pp.style, '') AS pool_style,
  COALESCE(pp.fee_bps, 0) AS pool_fee_bps,
  COALESCE(pp.tvl_usd, 0)::text AS tvl_usd,
  CASE WHEN t.is_stable THEN '1' ELSE COALESCE(lp.price_usd, '0') END AS price_usd,
  COALESCE(lp.price_5m_ago, '0') AS price_5m_ago,
  COALESCE(lp.price_1h_ago, '0') AS price_1h_ago,
  COALESCE(lp.price_6h_ago, '0') AS price_6h_ago,
  COALESCE(lp.price_24h_ago, '0') AS price_24h_ago,
  COALESCE(v.vol24::text, '0') AS vol24,
  COALESCE(v.buy_vol24::text, '0') AS buy_vol24,
  COALESCE(v.sell_vol24::text, '0') AS sell_vol24,
  COALESCE(v.buys24, 0) AS buys24,
  COALESCE(v.sells24, 0) AS sells24
FROM tokens t
LEFT JOIN LATERAL (
  SELECT p.address, p.style, p.fee_bps, p.tvl_usd
  FROM pools p
  WHERE p.chain_id = t.chain_id AND (p.token0 = t.address OR p.token1 = t.address)
  ORDER BY p.is_usd_anchor DESC, p.tvl_usd DESC, p.fee_bps ASC, p.address ASC
  LIMIT 1
) pp ON TRUE
LEFT JOIN vol24 v ON v.token_address = t.address
LEFT JOIN latest_prices lp ON lp.token_address = t.address
WHERE t.chain_id = $1
ORDER BY CASE t.symbol
  WHEN 'WETH' THEN 1 WHEN 'cbBTC' THEN 2 WHEN 'VIRTUAL' THEN 3
  WHEN 'AERO' THEN 4 WHEN 'TOSHI' THEN 5 WHEN 'BRETT' THEN 6
  WHEN 'DEGEN' THEN 7 WHEN 'WELL' THEN 8 WHEN 'EURC' THEN 9
  WHEN 'DAI' THEN 10 WHEN 'USDC' THEN 11 ELSE 20
END, t.symbol`

	rows, err := q.pool.Query(ctx, sql, chainID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []domain.TokenOverview
	for rows.Next() {
		ov, err := scanTokenOverview(rows, chainID)
		if err != nil {
			return nil, err
		}
		out = append(out, ov)
	}
	return out, rows.Err()
}

type overviewScanner interface {
	Scan(dest ...any) error
}

func scanTokenOverview(rows overviewScanner, chainID int64) (domain.TokenOverview, error) {
	var ov domain.TokenOverview
	var tvl, price, p5m, p1h, p6h, p24h, vol, buyVol, sellVol string
	if err := rows.Scan(
		&ov.Address, &ov.Symbol, &ov.Name, &ov.Decimals,
		&ov.PrimaryPool, &ov.PoolStyle, &ov.PoolFeeBps, &tvl,
		&price, &p5m, &p1h, &p6h, &p24h,
		&vol, &buyVol, &sellVol, &ov.Buys24h, &ov.Sells24h,
	); err != nil {
		return ov, err
	}
	ov.ChainID = chainID
	if ov.PrimaryPool == "" {
		ov.PrimaryPool = domain.PrimaryPoolForToken(ov.Address)
	}
	ov.TVLUSD = decimal.RequireFromString(tvl)
	ov.PriceUSD = decimal.RequireFromString(price)
	ov.Volume24hUSD = decimal.RequireFromString(vol)
	ov.BuyVolume24h = decimal.RequireFromString(buyVol)
	ov.SellVolume24h = decimal.RequireFromString(sellVol)
	ov.Change5mPct = pctChange(ov.PriceUSD, decimal.RequireFromString(p5m))
	ov.Change1hPct = pctChange(ov.PriceUSD, decimal.RequireFromString(p1h))
	ov.Change6hPct = pctChange(ov.PriceUSD, decimal.RequireFromString(p6h))
	ov.Change24hPct = pctChange(ov.PriceUSD, decimal.RequireFromString(p24h))
	return ov, nil
}

func pctChange(cur, prev decimal.Decimal) decimal.Decimal {
	if cur.IsZero() || prev.IsZero() {
		return decimal.Zero
	}
	return cur.Sub(prev).Div(prev).Mul(decimal.NewFromInt(100))
}

func (q *PostgresQuery) Candles(ctx context.Context, chainID int64, pool, interval string, from, to time.Time) ([]domain.Candle, error) {
	view := map[string]string{
		"1m": "candles_1m", "5m": "candles_5m", "1h": "candles_1h", "1d": "candles_1d",
	}[interval]
	if view == "" {
		return nil, fmt.Errorf("bad interval")
	}
	sql := fmt.Sprintf(`
SELECT bucket, open::text, high::text, low::text, close::text, volume_usd::text, trade_count
FROM %s
WHERE chain_id=$1 AND pool=$2 AND bucket >= $3 AND bucket <= $4
ORDER BY bucket ASC
`, view)
	rows, err := q.pool.Query(ctx, sql, chainID, pool, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Candle
	for rows.Next() {
		var c domain.Candle
		var o, h, l, cl, vol string
		if err := rows.Scan(&c.Bucket, &o, &h, &l, &cl, &vol, &c.TradeCount); err != nil {
			return nil, err
		}
		c.ChainID = chainID
		c.Pool = pool
		c.Open = decimal.RequireFromString(o)
		c.High = decimal.RequireFromString(h)
		c.Low = decimal.RequireFromString(l)
		c.Close = decimal.RequireFromString(cl)
		c.VolumeUSD = decimal.RequireFromString(vol)
		out = append(out, c)
	}
	return out, rows.Err()
}

func (q *PostgresQuery) RecentSwaps(ctx context.Context, chainID int64, limit int) ([]domain.DexSwap, error) {
	rows, err := q.pool.Query(ctx, `
SELECT block_number, block_time, tx_hash, log_index, pool, style, sender, recipient,
       amount0::text, amount1::text, price_usd_token0::text, price_usd_token1::text, volume_usd::text
FROM dex_swaps
WHERE chain_id=$1 AND NOT is_reorged AND style <> 'sample'
ORDER BY block_time DESC, log_index DESC
LIMIT $2
`, chainID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.DexSwap
	for rows.Next() {
		var s domain.DexSwap
		var a0, a1, p0, p1, vol string
		if err := rows.Scan(&s.BlockNumber, &s.BlockTime, &s.TxHash, &s.LogIndex, &s.Pool, &s.Style,
			&s.Sender, &s.Recipient, &a0, &a1, &p0, &p1, &vol); err != nil {
			return nil, err
		}
		s.ChainID = chainID
		s.Amount0 = decimal.RequireFromString(a0)
		s.Amount1 = decimal.RequireFromString(a1)
		s.PriceUSDToken0 = decimal.RequireFromString(p0)
		s.PriceUSDToken1 = decimal.RequireFromString(p1)
		s.VolumeUSD = decimal.RequireFromString(vol)
		out = append(out, s)
	}
	return out, rows.Err()
}

func (q *PostgresQuery) RecentWhales(ctx context.Context, chainID int64, limit int) ([]domain.TokenTransfer, error) {
	rows, err := q.pool.Query(ctx, `
SELECT block_number, block_time, tx_hash, log_index, token, "from", "to",
       amount::text, usd_value::text, kind, is_whale
FROM token_transfers
WHERE chain_id=$1 AND NOT is_reorged AND (is_whale OR kind IN ('mint','burn','weth_deposit','weth_withdrawal'))
ORDER BY block_time DESC, log_index DESC
LIMIT $2
`, chainID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.TokenTransfer
	for rows.Next() {
		var tr domain.TokenTransfer
		var amt, usd string
		if err := rows.Scan(&tr.BlockNumber, &tr.BlockTime, &tr.TxHash, &tr.LogIndex, &tr.Token,
			&tr.From, &tr.To, &amt, &usd, &tr.Kind, &tr.IsWhale); err != nil {
			return nil, err
		}
		tr.ChainID = chainID
		tr.Amount = decimal.RequireFromString(amt)
		tr.USDValue = decimal.RequireFromString(usd)
		out = append(out, tr)
	}
	return out, rows.Err()
}

func (q *PostgresQuery) SyncStatus(ctx context.Context, chainID int64) (domain.SyncStatus, error) {
	var st domain.SyncStatus
	err := q.pool.QueryRow(ctx, `
SELECT chain_id, indexed_height, chain_tip_height, reorg_count, rpc_healthy,
       COALESCE(last_block_time, to_timestamp(0)), updated_at
FROM sync_state WHERE chain_id=$1
`, chainID).Scan(&st.ChainID, &st.IndexedHeight, &st.ChainTipHeight, &st.ReorgCount,
		&st.RPCHealthy, &st.LastBlockTime, &st.UpdatedAt)
	if err != nil {
		return domain.SyncStatus{ChainID: chainID, RPCHealthy: false, UpdatedAt: time.Now().UTC()}, nil
	}
	if st.ChainTipHeight >= st.IndexedHeight && st.ChainTipHeight > 0 {
		st.LagBlocks = int64(st.ChainTipHeight - st.IndexedHeight)
	}
	// Cheap local snapshot only — never eth_call on the status hot path.
	var price, src string
	if err := q.pool.QueryRow(ctx, `
SELECT price_usd::text, COALESCE(source_pool,'')
FROM eth_usd_prices
WHERE chain_id=$1 AND NOT is_reorged
ORDER BY block_time DESC, block_number DESC
LIMIT 1
`, chainID).Scan(&price, &src); err == nil && price != "" {
		st.EthUSD = price
		if strings.HasPrefix(src, "chainlink") {
			st.EthUSDSource = "chainlink"
		} else if src != "" {
			st.EthUSDSource = "db"
		}
	}
	return st, nil
}
