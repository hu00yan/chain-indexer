-- ChainScope initial schema (PostgreSQL 16 + TimescaleDB)
--
-- Design notes:
-- 1) Immutable raw layer (raw_logs) + derived metrics (dex_swaps, token_transfers).
-- 2) All hypertables use create_hypertable(..., partitioning_column => 'chain_id',
--    number_partitions => 4, chunk_time_interval => INTERVAL '1 day') so the same
--    logical tables auto-shard across chains (space) and time (chunks).
-- 3) UNIQUE idempotency keys MUST include the partition time column (block_time).
-- 4) Continuous aggregates maintain 1m / 5m / 1h / 1d OHLCV from non-reorged swaps.

CREATE EXTENSION IF NOT EXISTS timescaledb CASCADE;

-- ---------------------------------------------------------------------------
-- Reference: tokens & pools (seeded for Base Mainnet)
-- ---------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS tokens (
    chain_id    BIGINT       NOT NULL,
    address     TEXT         NOT NULL,
    symbol      TEXT         NOT NULL,
    name        TEXT         NOT NULL,
    decimals    SMALLINT     NOT NULL CHECK (decimals >= 0 AND decimals <= 77),
    is_weth     BOOLEAN      NOT NULL DEFAULT FALSE,
    is_stable   BOOLEAN      NOT NULL DEFAULT FALSE,
    created_at  TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    PRIMARY KEY (chain_id, address)
);

CREATE TABLE IF NOT EXISTS pools (
    chain_id       BIGINT       NOT NULL,
    address        TEXT         NOT NULL,
    style          TEXT         NOT NULL CHECK (style IN ('univ2', 'univ3')),
    token0         TEXT         NOT NULL,
    token1         TEXT         NOT NULL,
    fee_bps        INTEGER      NOT NULL DEFAULT 0,
    is_usd_anchor  BOOLEAN      NOT NULL DEFAULT FALSE,
    label          TEXT         NOT NULL DEFAULT '',
    tvl_usd        NUMERIC      NOT NULL DEFAULT 0,
    tvl_updated_at TIMESTAMPTZ,
    created_at     TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    PRIMARY KEY (chain_id, address)
);

CREATE INDEX IF NOT EXISTS idx_pools_anchor ON pools (chain_id) WHERE is_usd_anchor;

-- ---------------------------------------------------------------------------
-- Sync cursor / reorg detection
-- ---------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS sync_blocks (
    chain_id      BIGINT       NOT NULL,
    block_number  BIGINT       NOT NULL,
    block_hash    TEXT         NOT NULL,
    parent_hash   TEXT         NOT NULL,
    block_time    TIMESTAMPTZ  NOT NULL,
    is_orphaned   BOOLEAN      NOT NULL DEFAULT FALSE,
    created_at    TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    PRIMARY KEY (chain_id, block_number, block_hash)
);

CREATE INDEX IF NOT EXISTS idx_sync_blocks_canonical
    ON sync_blocks (chain_id, block_number DESC)
    WHERE NOT is_orphaned;

CREATE TABLE IF NOT EXISTS sync_state (
    chain_id         BIGINT PRIMARY KEY,
    indexed_height   BIGINT       NOT NULL DEFAULT 0,
    chain_tip_height BIGINT       NOT NULL DEFAULT 0,
    reorg_count      BIGINT       NOT NULL DEFAULT 0,
    rpc_healthy      BOOLEAN      NOT NULL DEFAULT TRUE,
    last_block_time  TIMESTAMPTZ,
    updated_at       TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

-- ---------------------------------------------------------------------------
-- Immutable raw logs (hex preserved for deterministic re-projection)
-- ---------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS raw_logs (
    chain_id      BIGINT       NOT NULL,
    block_time    TIMESTAMPTZ  NOT NULL,
    block_number  BIGINT       NOT NULL,
    block_hash    TEXT         NOT NULL,
    tx_hash       TEXT         NOT NULL,
    log_index     INTEGER      NOT NULL,
    address       TEXT         NOT NULL,
    topic0        TEXT         NOT NULL,
    topic1        TEXT,
    topic2        TEXT,
    topic3        TEXT,
    data          TEXT         NOT NULL,
    removed       BOOLEAN      NOT NULL DEFAULT FALSE,
    is_reorged    BOOLEAN      NOT NULL DEFAULT FALSE,
    ingested_at   TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

SELECT create_hypertable(
    'raw_logs',
    'block_time',
    partitioning_column => 'chain_id',
    number_partitions => 4,
    chunk_time_interval => INTERVAL '1 day',
    if_not_exists => TRUE
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_raw_logs_idem
    ON raw_logs (chain_id, block_time, block_number, tx_hash, log_index);

CREATE INDEX IF NOT EXISTS idx_raw_logs_addr_topic
    ON raw_logs (chain_id, address, topic0, block_number)
    WHERE NOT is_reorged;

-- ---------------------------------------------------------------------------
-- Derived: DEX swaps
-- ---------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS dex_swaps (
    chain_id                BIGINT       NOT NULL,
    block_time              TIMESTAMPTZ  NOT NULL,
    block_number            BIGINT       NOT NULL,
    tx_hash                 TEXT         NOT NULL,
    log_index               INTEGER      NOT NULL,
    pool                    TEXT         NOT NULL,
    style                   TEXT         NOT NULL,
    sender                  TEXT         NOT NULL DEFAULT '',
    recipient               TEXT         NOT NULL DEFAULT '',
    amount0_raw             NUMERIC      NOT NULL,
    amount1_raw             NUMERIC      NOT NULL,
    amount0                 NUMERIC      NOT NULL,
    amount1                 NUMERIC      NOT NULL,
    price_token1_per_token0 NUMERIC      NOT NULL,
    price_usd_token0        NUMERIC      NOT NULL DEFAULT 0,
    price_usd_token1        NUMERIC      NOT NULL DEFAULT 0,
    price_usd               NUMERIC      NOT NULL DEFAULT 0,
    volume_usd              NUMERIC      NOT NULL DEFAULT 0,
    sqrt_price_x96          NUMERIC,
    liquidity               NUMERIC,
    tick                    INTEGER,
    is_reorged              BOOLEAN      NOT NULL DEFAULT FALSE
);

SELECT create_hypertable(
    'dex_swaps',
    'block_time',
    partitioning_column => 'chain_id',
    number_partitions => 4,
    chunk_time_interval => INTERVAL '1 day',
    if_not_exists => TRUE
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_dex_swaps_idem
    ON dex_swaps (chain_id, block_time, block_number, tx_hash, log_index);

CREATE INDEX IF NOT EXISTS idx_dex_swaps_pool_time
    ON dex_swaps (chain_id, pool, block_time DESC)
    WHERE NOT is_reorged;

-- ---------------------------------------------------------------------------
-- Derived: token transfers (+ WETH deposit/withdrawal, mint/burn)
-- ---------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS token_transfers (
    chain_id      BIGINT       NOT NULL,
    block_time    TIMESTAMPTZ  NOT NULL,
    block_number  BIGINT       NOT NULL,
    tx_hash       TEXT         NOT NULL,
    log_index     INTEGER      NOT NULL,
    token         TEXT         NOT NULL,
    "from"        TEXT         NOT NULL,
    "to"          TEXT         NOT NULL,
    amount_raw    NUMERIC      NOT NULL,
    amount        NUMERIC      NOT NULL,
    usd_value     NUMERIC      NOT NULL DEFAULT 0,
    kind          TEXT         NOT NULL CHECK (kind IN (
        'transfer', 'mint', 'burn', 'weth_deposit', 'weth_withdrawal'
    )),
    is_whale      BOOLEAN      NOT NULL DEFAULT FALSE,
    is_reorged    BOOLEAN      NOT NULL DEFAULT FALSE
);

SELECT create_hypertable(
    'token_transfers',
    'block_time',
    partitioning_column => 'chain_id',
    number_partitions => 4,
    chunk_time_interval => INTERVAL '1 day',
    if_not_exists => TRUE
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_token_transfers_idem
    ON token_transfers (chain_id, block_time, block_number, tx_hash, log_index);

CREATE INDEX IF NOT EXISTS idx_token_transfers_whale
    ON token_transfers (chain_id, block_time DESC)
    WHERE is_whale AND NOT is_reorged;

-- ---------------------------------------------------------------------------
-- Optional: per-block ETH/USD anchor snapshots (from Multicall3 sampler / swaps)
-- ---------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS eth_usd_prices (
    chain_id      BIGINT       NOT NULL,
    block_time    TIMESTAMPTZ  NOT NULL,
    block_number  BIGINT       NOT NULL,
    price_usd     NUMERIC      NOT NULL,
    source_pool   TEXT         NOT NULL,
    sqrt_price_x96 NUMERIC,
    is_reorged    BOOLEAN      NOT NULL DEFAULT FALSE
);

SELECT create_hypertable(
    'eth_usd_prices',
    'block_time',
    partitioning_column => 'chain_id',
    number_partitions => 4,
    chunk_time_interval => INTERVAL '1 day',
    if_not_exists => TRUE
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_eth_usd_prices_idem
    ON eth_usd_prices (chain_id, block_time, block_number);

-- ---------------------------------------------------------------------------
-- Continuous aggregates: OHLCV candles
-- price_usd is written by the indexer via ChartPriceUSD (anchor → token0, else token1).
-- ---------------------------------------------------------------------------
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

-- Refresh policies (safe defaults for demo / single-node)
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
    schedule_interval => INTERVAL '15 minutes',
    if_not_exists => TRUE);

SELECT add_continuous_aggregate_policy('candles_1d',
    start_offset => INTERVAL '30 days',
    end_offset   => INTERVAL '1 day',
    schedule_interval => INTERVAL '1 hour',
    if_not_exists => TRUE);

-- ---------------------------------------------------------------------------
-- Base Mainnet seeds (verified live contracts on Base 8453, addresses lower-case)
-- ---------------------------------------------------------------------------
INSERT INTO tokens (chain_id, address, symbol, name, decimals, is_weth, is_stable) VALUES
    (8453, '0x4200000000000000000000000000000000000006', 'WETH',  'Wrapped Ether',           18, TRUE,  FALSE),
    (8453, '0x833589fcd6edb6e08f4c7c32d4f71b54bda02913', 'USDC',  'USD Coin',                 6,  FALSE, TRUE),
    (8453, '0xcbb7c0000ab88b473b1f5afd9ef808440eed33bf', 'cbBTC', 'Coinbase Wrapped BTC',     8,  FALSE, FALSE),
    (8453, '0x940181a94a35a4569e4529a3cdfb74e38fd98631', 'AERO',  'Aerodrome',                18, FALSE, FALSE),
    (8453, '0x532f27101965dd16442e59d40670faf5ebb142e4', 'BRETT', 'Brett',                    18, FALSE, FALSE),
    (8453, '0x4ed4e862860bed51a9570b96d89af5e1b0efefed', 'DEGEN', 'Degen',                    18, FALSE, FALSE)
ON CONFLICT DO NOTHING;

INSERT INTO pools (chain_id, address, style, token0, token1, fee_bps, is_usd_anchor, label) VALUES
    (8453, '0xd0b53d9277642d899df5c87a3966a349a798f224', 'univ3',
        '0x4200000000000000000000000000000000000006',
        '0x833589fcd6edb6e08f4c7c32d4f71b54bda02913',
        5, TRUE, 'Uniswap V3 WETH/USDC 0.05%'),
    (8453, '0x7aea2e8a3843516afa07293a10ac8e49906dabd1', 'univ3',
        '0x4200000000000000000000000000000000000006',
        '0xcbb7c0000ab88b473b1f5afd9ef808440eed33bf',
        5, FALSE, 'Uniswap V3 WETH/cbBTC 0.05%'),
    (8453, '0x3d5d143381916280ff91407febeb52f2b60f33cf', 'univ3',
        '0x4200000000000000000000000000000000000006',
        '0x940181a94a35a4569e4529a3cdfb74e38fd98631',
        30, FALSE, 'Uniswap V3 WETH/AERO 0.3%'),
    (8453, '0x6cdcb1c4a4d1c3c6d054b27ac5b77e89eafb971d', 'univ2',
        '0x833589fcd6edb6e08f4c7c32d4f71b54bda02913',
        '0x940181a94a35a4569e4529a3cdfb74e38fd98631',
        30, FALSE, 'Aerodrome V2 USDC/AERO'),
    (8453, '0xba3f945812a83471d709bce9c3ca699a19fb46f7', 'univ3',
        '0x4200000000000000000000000000000000000006',
        '0x532f27101965dd16442e59d40670faf5ebb142e4',
        100, FALSE, 'Uniswap V3 WETH/BRETT 1%'),
    (8453, '0xc9034c3e7f58003e6ae0c8438e7c8f4598d5acaa', 'univ3',
        '0x4200000000000000000000000000000000000006',
        '0x4ed4e862860bed51a9570b96d89af5e1b0efefed',
        30, FALSE, 'Uniswap V3 WETH/DEGEN 0.3%')
ON CONFLICT DO NOTHING;

INSERT INTO sync_state (chain_id, indexed_height, chain_tip_height)
VALUES (8453, 0, 0)
ON CONFLICT DO NOTHING;
