-- Add canonical chart price per swap and rebuild candle continuous aggregates
-- without hardcoding Base WETH/USDC pool addresses.

ALTER TABLE dex_swaps
    ADD COLUMN IF NOT EXISTS price_usd NUMERIC NOT NULL DEFAULT 0;

UPDATE dex_swaps s
SET price_usd = CASE
    WHEN EXISTS (
        SELECT 1 FROM pools p
        WHERE p.chain_id = s.chain_id AND p.address = s.pool AND p.is_usd_anchor
    ) THEN CASE WHEN s.price_usd_token0 > 0 THEN s.price_usd_token0 ELSE s.price_usd_token1 END
    ELSE CASE WHEN s.price_usd_token1 > 0 THEN s.price_usd_token1 ELSE s.price_usd_token0 END
END
WHERE price_usd = 0 AND (price_usd_token0 > 0 OR price_usd_token1 > 0);

DO $$
DECLARE
    v text;
BEGIN
    FOREACH v IN ARRAY ARRAY['candles_1m', 'candles_5m', 'candles_1h', 'candles_1d']
    LOOP
        BEGIN
            EXECUTE format('SELECT remove_continuous_aggregate_policy(%L, if_exists => TRUE)', v);
        EXCEPTION WHEN OTHERS THEN
            NULL;
        END;
        EXECUTE format('DROP MATERIALIZED VIEW IF EXISTS %I CASCADE', v);
    END LOOP;
END $$;

CREATE MATERIALIZED VIEW IF NOT EXISTS candles_1m
WITH (timescaledb.continuous) AS
SELECT
    chain_id,
    pool,
    time_bucket(INTERVAL '1 minute', block_time) AS bucket,
    first(price_usd, block_time) AS open,
    max(price_usd) AS high,
    min(price_usd) AS low,
    last(price_usd, block_time) AS close,
    sum(volume_usd) AS volume_usd,
    count(*) AS trade_count
FROM dex_swaps
WHERE NOT is_reorged AND price_usd > 0
GROUP BY chain_id, pool, bucket
WITH NO DATA;

CREATE MATERIALIZED VIEW IF NOT EXISTS candles_5m
WITH (timescaledb.continuous) AS
SELECT
    chain_id,
    pool,
    time_bucket(INTERVAL '5 minutes', block_time) AS bucket,
    first(price_usd, block_time) AS open,
    max(price_usd) AS high,
    min(price_usd) AS low,
    last(price_usd, block_time) AS close,
    sum(volume_usd) AS volume_usd,
    count(*) AS trade_count
FROM dex_swaps
WHERE NOT is_reorged AND price_usd > 0
GROUP BY chain_id, pool, bucket
WITH NO DATA;

CREATE MATERIALIZED VIEW IF NOT EXISTS candles_1h
WITH (timescaledb.continuous) AS
SELECT
    chain_id,
    pool,
    time_bucket(INTERVAL '1 hour', block_time) AS bucket,
    first(price_usd, block_time) AS open,
    max(price_usd) AS high,
    min(price_usd) AS low,
    last(price_usd, block_time) AS close,
    sum(volume_usd) AS volume_usd,
    count(*) AS trade_count
FROM dex_swaps
WHERE NOT is_reorged AND price_usd > 0
GROUP BY chain_id, pool, bucket
WITH NO DATA;

CREATE MATERIALIZED VIEW IF NOT EXISTS candles_1d
WITH (timescaledb.continuous) AS
SELECT
    chain_id,
    pool,
    time_bucket(INTERVAL '1 day', block_time) AS bucket,
    first(price_usd, block_time) AS open,
    max(price_usd) AS high,
    min(price_usd) AS low,
    last(price_usd, block_time) AS close,
    sum(volume_usd) AS volume_usd,
    count(*) AS trade_count
FROM dex_swaps
WHERE NOT is_reorged AND price_usd > 0
GROUP BY chain_id, pool, bucket
WITH NO DATA;

SELECT add_continuous_aggregate_policy('candles_1m',
    start_offset => INTERVAL '1 hour',
    end_offset   => INTERVAL '1 minute',
    schedule_interval => INTERVAL '1 minute',
    if_not_exists => TRUE);

SELECT add_continuous_aggregate_policy('candles_5m',
    start_offset => INTERVAL '6 hours',
    end_offset   => INTERVAL '5 minutes',
    schedule_interval => INTERVAL '5 minutes',
    if_not_exists => TRUE);

SELECT add_continuous_aggregate_policy('candles_1h',
    start_offset => INTERVAL '3 days',
    end_offset   => INTERVAL '1 hour',
    schedule_interval => INTERVAL '1 hour',
    if_not_exists => TRUE);

SELECT add_continuous_aggregate_policy('candles_1d',
    start_offset => INTERVAL '90 days',
    end_offset   => INTERVAL '1 day',
    schedule_interval => INTERVAL '1 day',
    if_not_exists => TRUE);

CALL refresh_continuous_aggregate('candles_1m', NULL, NULL);
CALL refresh_continuous_aggregate('candles_5m', NULL, NULL);
CALL refresh_continuous_aggregate('candles_1h', NULL, NULL);
CALL refresh_continuous_aggregate('candles_1d', NULL, NULL);
