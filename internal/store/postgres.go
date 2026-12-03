package store

import (
	"context"
	"fmt"
	"time"

	"github.com/hu00yan/chain-indexer/internal/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"
)

// Postgres is the production EventSink + BlockStore + advisory lock.
type Postgres struct {
	pool *pgxpool.Pool
	pub  *RedisNotify // optional realtime fan-out
}

func NewPostgres(ctx context.Context, databaseURL string, pub *RedisNotify) (*Postgres, error) {
	cfg, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, err
	}
	cfg.MaxConns = 8
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, err
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	return &Postgres{pool: pool, pub: pub}, nil
}

func (p *Postgres) Close() { p.pool.Close() }

func (p *Postgres) Ping(ctx context.Context) error { return p.pool.Ping(ctx) }

// EnsureTVLSchema idempotently adds TVL columns to pools for existing databases.
func (p *Postgres) EnsureTVLSchema(ctx context.Context) error {
	_, err := p.pool.Exec(ctx, `
ALTER TABLE pools
    ADD COLUMN IF NOT EXISTS tvl_usd NUMERIC NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS tvl_updated_at TIMESTAMPTZ
`)
	return err
}

// UpdatePoolTVL persists computed on-chain TVL (in USD) for a batch of pools.
func (p *Postgres) UpdatePoolTVL(ctx context.Context, chainID int64, tvlByPool map[string]decimal.Decimal) error {
	if len(tvlByPool) == 0 {
		return nil
	}
	batch := &pgx.Batch{}
	for addr, tvl := range tvlByPool {
		batch.Queue(`
UPDATE pools
SET tvl_usd = $3, tvl_updated_at = NOW()
WHERE chain_id = $1 AND address = $2
`, chainID, addr, tvl.String())
	}
	return p.execBatch(ctx, batch)
}

// LatestTokenPrices returns the latest non-reorged swap USD price per token on chainID.
func (p *Postgres) LatestTokenPrices(ctx context.Context, chainID int64) (map[string]decimal.Decimal, error) {
	rows, err := p.pool.Query(ctx, `
SELECT t.address, COALESCE((
  SELECT CASE WHEN p.token0 = t.address THEN s.price_usd_token0::text ELSE s.price_usd_token1::text END
  FROM dex_swaps s
  JOIN pools p ON p.chain_id = s.chain_id AND p.address = s.pool
  WHERE s.chain_id = $1 AND NOT s.is_reorged AND s.style <> 'sample'
    AND (p.token0 = t.address OR p.token1 = t.address)
    AND ((p.token0 = t.address AND s.price_usd_token0 > 0) OR (p.token1 = t.address AND s.price_usd_token1 > 0))
  ORDER BY s.block_time DESC, s.log_index DESC
  LIMIT 1
), '0') AS price_usd
FROM tokens t
WHERE t.chain_id = $1
`, chainID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]decimal.Decimal)
	for rows.Next() {
		var addr, pxStr string
		if err := rows.Scan(&addr, &pxStr); err != nil {
			return nil, err
		}
		if px, err := decimal.NewFromString(pxStr); err == nil && !px.IsZero() {
			out[addr] = px
		}
	}
	return out, rows.Err()
}

func (p *Postgres) TryLock(ctx context.Context, chainID int64) (bool, error) {
	var ok bool
	err := p.pool.QueryRow(ctx, `SELECT pg_try_advisory_lock($1)`, chainID).Scan(&ok)
	return ok, err
}

func (p *Postgres) Unlock(ctx context.Context, chainID int64) error {
	var ok bool
	return p.pool.QueryRow(ctx, `SELECT pg_advisory_unlock($1)`, chainID).Scan(&ok)
}

func (p *Postgres) UpdateChainTip(ctx context.Context, chainID int64, tip uint64, healthy bool) error {
	if tip > 0 {
		_, err := p.pool.Exec(ctx, `
INSERT INTO sync_state (chain_id, chain_tip_height, rpc_healthy, updated_at)
VALUES ($1, $2, $3, NOW())
ON CONFLICT (chain_id) DO UPDATE
SET chain_tip_height = GREATEST(sync_state.chain_tip_height, EXCLUDED.chain_tip_height),
    rpc_healthy = EXCLUDED.rpc_healthy,
    updated_at = NOW()
`, chainID, tip, healthy)
		return err
	}
	_, err := p.pool.Exec(ctx, `
UPDATE sync_state SET rpc_healthy = $2, updated_at = NOW() WHERE chain_id = $1
`, chainID, healthy)
	return err
}

func (p *Postgres) UpsertSyncBlocks(ctx context.Context, blocks []domain.SyncBlock) error {
	batch := &pgx.Batch{}
	for _, b := range blocks {
		batch.Queue(`
INSERT INTO sync_blocks (chain_id, block_number, block_hash, parent_hash, block_time, is_orphaned)
VALUES ($1,$2,$3,$4,$5,$6)
ON CONFLICT (chain_id, block_number, block_hash) DO UPDATE
SET is_orphaned = EXCLUDED.is_orphaned, parent_hash = EXCLUDED.parent_hash, block_time = EXCLUDED.block_time
`, b.ChainID, b.BlockNumber, b.BlockHash, b.ParentHash, b.BlockTime, b.IsOrphaned)
		if !b.IsOrphaned {
			batch.Queue(`
INSERT INTO sync_state (chain_id, indexed_height, chain_tip_height, rpc_healthy, last_block_time, updated_at)
VALUES ($1,$2,$2,TRUE,$3,NOW())
ON CONFLICT (chain_id) DO UPDATE
SET indexed_height = GREATEST(sync_state.indexed_height, EXCLUDED.indexed_height),
    chain_tip_height = GREATEST(sync_state.chain_tip_height, EXCLUDED.indexed_height),
    rpc_healthy = TRUE,
    last_block_time = EXCLUDED.last_block_time,
    updated_at = NOW()
`, b.ChainID, b.BlockNumber, b.BlockTime)
		}
	}
	br := p.pool.SendBatch(ctx, batch)
	defer br.Close()
	for i := 0; i < batch.Len(); i++ {
		if _, err := br.Exec(); err != nil {
			return err
		}
	}
	return nil
}

func (p *Postgres) InsertRawLogs(ctx context.Context, logs []domain.RawLog) error {
	batch := &pgx.Batch{}
	for _, l := range logs {
		batch.Queue(`
INSERT INTO raw_logs (
  chain_id, block_time, block_number, block_hash, tx_hash, log_index,
  address, topic0, topic1, topic2, topic3, data, removed, is_reorged
) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)
ON CONFLICT (chain_id, block_time, block_number, tx_hash, log_index) DO UPDATE
SET is_reorged = EXCLUDED.is_reorged, removed = EXCLUDED.removed
`, l.ChainID, l.BlockTime, l.BlockNumber, l.BlockHash, l.TxHash, l.LogIndex,
			l.Address, l.Topic0, nullStr(l.Topic1), nullStr(l.Topic2), nullStr(l.Topic3),
			l.Data, l.Removed, l.IsReorged)
	}
	return p.execBatch(ctx, batch)
}

func (p *Postgres) InsertTransfers(ctx context.Context, rows []domain.TokenTransfer) error {
	batch := &pgx.Batch{}
	for _, r := range rows {
		batch.Queue(`
INSERT INTO token_transfers (
  chain_id, block_time, block_number, tx_hash, log_index, token,
  "from", "to", amount_raw, amount, usd_value, kind, is_whale, is_reorged
) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)
ON CONFLICT (chain_id, block_time, block_number, tx_hash, log_index) DO UPDATE
SET is_reorged = EXCLUDED.is_reorged, usd_value = EXCLUDED.usd_value, is_whale = EXCLUDED.is_whale
`, r.ChainID, r.BlockTime, r.BlockNumber, r.TxHash, r.LogIndex, r.Token,
			r.From, r.To, r.AmountRaw.String(), r.Amount.String(), r.USDValue.String(),
			string(r.Kind), r.IsWhale, r.IsReorged)
	}
	return p.execBatch(ctx, batch)
}

// UpsertTokens inserts or updates token metadata (discovery + seeds).
func (p *Postgres) UpsertTokens(ctx context.Context, tokens []domain.Token) error {
	batch := &pgx.Batch{}
	for _, t := range tokens {
		batch.Queue(`
INSERT INTO tokens (chain_id, address, symbol, name, decimals, is_weth, is_stable)
VALUES ($1,$2,$3,$4,$5,$6,$7)
ON CONFLICT (chain_id, address) DO UPDATE
SET symbol = EXCLUDED.symbol, name = EXCLUDED.name, decimals = EXCLUDED.decimals,
    is_weth = EXCLUDED.is_weth, is_stable = EXCLUDED.is_stable
`, t.ChainID, t.Address, t.Symbol, t.Name, t.Decimals, t.IsWETH, t.IsStable)
	}
	return p.execBatch(ctx, batch)
}

// UpsertPools inserts or updates pool metadata (discovery + seeds).
func (p *Postgres) UpsertPools(ctx context.Context, pools []domain.Pool) error {
	batch := &pgx.Batch{}
	for _, r := range pools {
		batch.Queue(`
INSERT INTO pools (chain_id, address, style, token0, token1, fee_bps, is_usd_anchor, label)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
ON CONFLICT (chain_id, address) DO UPDATE
SET style = EXCLUDED.style, token0 = EXCLUDED.token0, token1 = EXCLUDED.token1,
    fee_bps = EXCLUDED.fee_bps,
    is_usd_anchor = pools.is_usd_anchor OR EXCLUDED.is_usd_anchor,
    label = EXCLUDED.label
`, r.ChainID, r.Address, string(r.Style), r.Token0, r.Token1, r.FeeBps, r.IsUSDAnchor, r.Label)
	}
	return p.execBatch(ctx, batch)
}

// ListTokens returns all tokens for a chain (seeds + discovered).
func (p *Postgres) ListTokens(ctx context.Context, chainID int64) ([]domain.Token, error) {
	rows, err := p.pool.Query(ctx, `
SELECT address, symbol, name, decimals, is_weth, is_stable
FROM tokens WHERE chain_id=$1 ORDER BY symbol
`, chainID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Token
	for rows.Next() {
		var t domain.Token
		if err := rows.Scan(&t.Address, &t.Symbol, &t.Name, &t.Decimals, &t.IsWETH, &t.IsStable); err != nil {
			return nil, err
		}
		t.ChainID = chainID
		out = append(out, t)
	}
	return out, rows.Err()
}

// ListPools returns all pools for a chain (seeds + discovered).
func (p *Postgres) ListPools(ctx context.Context, chainID int64) ([]domain.Pool, error) {
	rows, err := p.pool.Query(ctx, `
SELECT address, style, token0, token1, fee_bps, is_usd_anchor, label
FROM pools WHERE chain_id=$1 ORDER BY address
`, chainID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Pool
	for rows.Next() {
		var r domain.Pool
		var style string
		if err := rows.Scan(&r.Address, &style, &r.Token0, &r.Token1, &r.FeeBps, &r.IsUSDAnchor, &r.Label); err != nil {
			return nil, err
		}
		r.ChainID = chainID
		r.Style = domain.PoolStyle(style)
		out = append(out, r)
	}
	return out, rows.Err()
}

// PoolVolumes returns both 1h and 24h non-reorged swap USD volume grouped by pool address.
func (p *Postgres) PoolVolumes(ctx context.Context, chainID int64) (vol1h, vol24h map[string]float64, err error) {
	rows, err := p.pool.Query(ctx, `
SELECT pool,
       COALESCE(SUM(volume_usd) FILTER (WHERE block_time >= NOW() - INTERVAL '1 hour'), 0)::float8 AS vol1h,
       COALESCE(SUM(volume_usd), 0)::float8 AS vol24h
FROM dex_swaps
WHERE chain_id = $1
  AND NOT is_reorged
  AND style <> 'sample'
  AND block_time >= NOW() - INTERVAL '24 hours'
GROUP BY pool
`, chainID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	vol1h = make(map[string]float64)
	vol24h = make(map[string]float64)
	for rows.Next() {
		var pool string
		var v1, v24 float64
		if err := rows.Scan(&pool, &v1, &v24); err != nil {
			return nil, nil, err
		}
		if v1 > 0 {
			vol1h[pool] = v1
		}
		if v24 > 0 {
			vol24h[pool] = v24
		}
	}
	return vol1h, vol24h, rows.Err()
}

// Pool24hVolumes returns 24h non-reorged swap USD volume grouped by pool address.
func (p *Postgres) Pool24hVolumes(ctx context.Context, chainID int64) (map[string]float64, error) {
	_, vol24h, err := p.PoolVolumes(ctx, chainID)
	return vol24h, err
}

// InsertEthUSDPrice records an ETH/USD oracle snapshot (Chainlink or pool anchor).
func (p *Postgres) InsertEthUSDPrice(ctx context.Context, chainID int64, blockNumber uint64, blockTime time.Time, priceUSD decimal.Decimal, source string) error {
	_, err := p.pool.Exec(ctx, `
INSERT INTO eth_usd_prices (chain_id, block_time, block_number, price_usd, source_pool, is_reorged)
VALUES ($1,$2,$3,$4,$5,FALSE)
ON CONFLICT (chain_id, block_time, block_number) DO UPDATE
SET price_usd = EXCLUDED.price_usd, source_pool = EXCLUDED.source_pool
`, chainID, blockTime.UTC(), blockNumber, priceUSD.String(), source)
	return err
}

// InsertPriceSamples upserts synthetic eth_call price snapshots.
// Intentionally separate from dex_swaps — samples have no real tx_hash.
func (p *Postgres) InsertPriceSamples(ctx context.Context, rows []domain.PriceSample) error {
	batch := &pgx.Batch{}
	for _, r := range rows {
		var sqrt any
		if r.SqrtPriceX96 != nil {
			sqrt = r.SqrtPriceX96.String()
		}
		batch.Queue(`
INSERT INTO price_samples (
  chain_id, block_time, block_number, pool, style,
  price_usd_token0, price_usd_token1, price_usd, price_token1_per_token0,
  sqrt_price_x96, sample_index
) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)
ON CONFLICT (chain_id, pool, block_number, sample_index) DO UPDATE
SET block_time = EXCLUDED.block_time,
    price_usd_token0 = EXCLUDED.price_usd_token0,
    price_usd_token1 = EXCLUDED.price_usd_token1,
    price_usd = EXCLUDED.price_usd,
    price_token1_per_token0 = EXCLUDED.price_token1_per_token0,
    sqrt_price_x96 = EXCLUDED.sqrt_price_x96
`, r.ChainID, r.BlockTime, r.BlockNumber, r.Pool, string(r.Style),
			r.PriceUSDToken0.String(), r.PriceUSDToken1.String(), r.PriceUSD.String(),
			r.PriceToken1Per0.String(), sqrt, r.SampleIndex)
	}
	return p.execBatch(ctx, batch)
}

func (p *Postgres) InsertSwaps(ctx context.Context, rows []domain.DexSwap) error {
	batch := &pgx.Batch{}
	for _, r := range rows {
		var sqrt, liq any
		if r.SqrtPriceX96 != nil {
			sqrt = r.SqrtPriceX96.String()
		}
		if r.Liquidity != nil {
			liq = r.Liquidity.String()
		}
		batch.Queue(`
INSERT INTO dex_swaps (
  chain_id, block_time, block_number, tx_hash, log_index, pool, style,
  sender, recipient, amount0_raw, amount1_raw, amount0, amount1,
  price_token1_per_token0, price_usd_token0, price_usd_token1, price_usd, volume_usd,
  sqrt_price_x96, liquidity, tick, is_reorged
) VALUES (
  $1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22
)
ON CONFLICT (chain_id, block_time, block_number, tx_hash, log_index) DO UPDATE
SET is_reorged = EXCLUDED.is_reorged, volume_usd = EXCLUDED.volume_usd,
    price_usd_token0 = EXCLUDED.price_usd_token0, price_usd_token1 = EXCLUDED.price_usd_token1,
    price_usd = EXCLUDED.price_usd
`, r.ChainID, r.BlockTime, r.BlockNumber, r.TxHash, r.LogIndex, r.Pool, string(r.Style),
			r.Sender, r.Recipient, r.Amount0Raw.String(), r.Amount1Raw.String(),
			r.Amount0.String(), r.Amount1.String(), r.PriceToken1Per0.String(),
			r.PriceUSDToken0.String(), r.PriceUSDToken1.String(), r.PriceUSD.String(), r.VolumeUSD.String(),
			sqrt, liq, r.Tick, r.IsReorged)
	}
	return p.execBatch(ctx, batch)
}

func (p *Postgres) MarkReorged(ctx context.Context, chainID int64, fromBlock, toBlock uint64) error {
	batch := &pgx.Batch{}
	batch.Queue(`UPDATE sync_blocks SET is_orphaned = TRUE WHERE chain_id=$1 AND block_number BETWEEN $2 AND $3`, chainID, fromBlock, toBlock)
	batch.Queue(`UPDATE raw_logs SET is_reorged = TRUE WHERE chain_id=$1 AND block_number BETWEEN $2 AND $3`, chainID, fromBlock, toBlock)
	batch.Queue(`UPDATE dex_swaps SET is_reorged = TRUE WHERE chain_id=$1 AND block_number BETWEEN $2 AND $3`, chainID, fromBlock, toBlock)
	batch.Queue(`UPDATE token_transfers SET is_reorged = TRUE WHERE chain_id=$1 AND block_number BETWEEN $2 AND $3`, chainID, fromBlock, toBlock)
	batch.Queue(`UPDATE sync_state SET reorg_count = reorg_count + 1, updated_at = NOW() WHERE chain_id=$1`, chainID)
	return p.execBatch(ctx, batch)
}

func (p *Postgres) PublishSwap(ctx context.Context, swap domain.DexSwap) error {
	if p.pub == nil {
		return nil
	}
	return p.pub.PublishSwap(ctx, swap)
}

func (p *Postgres) PublishTransfer(ctx context.Context, tr domain.TokenTransfer) error {
	if p.pub == nil {
		return nil
	}
	return p.pub.PublishTransfer(ctx, tr)
}

func (p *Postgres) LatestCanonical(chainID int64) (domain.SyncBlock, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var b domain.SyncBlock
	err := p.pool.QueryRow(ctx, `
SELECT chain_id, block_number, block_hash, parent_hash, block_time, is_orphaned
FROM sync_blocks
WHERE chain_id=$1 AND NOT is_orphaned
ORDER BY block_number DESC
LIMIT 1
`, chainID).Scan(&b.ChainID, &b.BlockNumber, &b.BlockHash, &b.ParentHash, &b.BlockTime, &b.IsOrphaned)
	if err != nil {
		return domain.SyncBlock{}, false
	}
	return b, true
}

func (p *Postgres) execBatch(ctx context.Context, batch *pgx.Batch) error {
	if batch.Len() == 0 {
		return nil
	}
	br := p.pool.SendBatch(ctx, batch)
	defer br.Close()
	for i := 0; i < batch.Len(); i++ {
		if _, err := br.Exec(); err != nil {
			return fmt.Errorf("batch item %d: %w", i, err)
		}
	}
	return nil
}

func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

var _ domain.EventSink = (*Postgres)(nil)
