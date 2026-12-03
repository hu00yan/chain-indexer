-- Native TimescaleDB compression (7-day chunks) and raw_logs retention (30 days).
-- All statements are idempotent so re-running this migration never fails.

-- ---------------------------------------------------------------------------
-- raw_logs: compress after 7 days, retain 30 days
-- ---------------------------------------------------------------------------
DO $$
BEGIN
    ALTER TABLE raw_logs SET (
        timescaledb.compress = true,
        timescaledb.compress_segmentby = 'chain_id, address',
        timescaledb.compress_orderby = 'block_time DESC'
    );
EXCEPTION WHEN duplicate_object THEN NULL;
END $$;

SELECT add_compression_policy('raw_logs', INTERVAL '7 days', if_not_exists => TRUE);
SELECT add_retention_policy('raw_logs', INTERVAL '30 days', if_not_exists => TRUE);

-- ---------------------------------------------------------------------------
-- dex_swaps: compress after 7 days
-- ---------------------------------------------------------------------------
DO $$
BEGIN
    ALTER TABLE dex_swaps SET (
        timescaledb.compress = true,
        timescaledb.compress_segmentby = 'chain_id, pool',
        timescaledb.compress_orderby = 'block_time DESC'
    );
EXCEPTION WHEN duplicate_object THEN NULL;
END $$;

SELECT add_compression_policy('dex_swaps', INTERVAL '7 days', if_not_exists => TRUE);

-- ---------------------------------------------------------------------------
-- token_transfers: compress after 7 days
-- ---------------------------------------------------------------------------
DO $$
BEGIN
    ALTER TABLE token_transfers SET (
        timescaledb.compress = true,
        timescaledb.compress_segmentby = 'chain_id, token',
        timescaledb.compress_orderby = 'block_time DESC'
    );
EXCEPTION WHEN duplicate_object THEN NULL;
END $$;

SELECT add_compression_policy('token_transfers', INTERVAL '7 days', if_not_exists => TRUE);

-- ---------------------------------------------------------------------------
-- eth_usd_prices: compress after 7 days
-- ---------------------------------------------------------------------------
DO $$
BEGIN
    ALTER TABLE eth_usd_prices SET (
        timescaledb.compress = true,
        timescaledb.compress_segmentby = 'chain_id',
        timescaledb.compress_orderby = 'block_time DESC'
    );
EXCEPTION WHEN duplicate_object THEN NULL;
END $$;

SELECT add_compression_policy('eth_usd_prices', INTERVAL '7 days', if_not_exists => TRUE);

-- ---------------------------------------------------------------------------
-- price_samples: compress after 7 days (when hypertable is present)
-- ---------------------------------------------------------------------------
DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM timescaledb_information.hypertables
        WHERE hypertable_name = 'price_samples'
    ) THEN
        ALTER TABLE price_samples SET (
            timescaledb.compress = true,
            timescaledb.compress_segmentby = 'chain_id, pool',
            timescaledb.compress_orderby = 'block_time DESC'
        );
        PERFORM add_compression_policy('price_samples', INTERVAL '7 days', if_not_exists => TRUE);
    END IF;
EXCEPTION WHEN duplicate_object THEN NULL;
END $$;
