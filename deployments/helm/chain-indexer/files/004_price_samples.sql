-- Synthetic price samples from eth_call(slot0/reserves) backfill.
-- These are NOT chain transactions: never store them in dex_swaps with fake tx hashes.
-- Candles may read price_samples for OHLC bootstrap; volume/trade invariants ignore this table.
CREATE TABLE IF NOT EXISTS price_samples (
    chain_id         BIGINT       NOT NULL,
    block_time       TIMESTAMPTZ  NOT NULL,
    block_number     BIGINT       NOT NULL,
    pool             TEXT         NOT NULL,
    style            TEXT         NOT NULL DEFAULT 'sample',
    price_usd_token0 NUMERIC      NOT NULL DEFAULT 0,
    price_usd_token1 NUMERIC      NOT NULL DEFAULT 0,
    price_usd        NUMERIC      NOT NULL DEFAULT 0,
    price_token1_per_token0 NUMERIC NOT NULL DEFAULT 0,
    sqrt_price_x96   NUMERIC,
    sample_index     INTEGER      NOT NULL DEFAULT 0,
    created_at       TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    PRIMARY KEY (chain_id, pool, block_number, sample_index)
);

CREATE INDEX IF NOT EXISTS idx_price_samples_pool_time
    ON price_samples (chain_id, pool, block_time DESC);
