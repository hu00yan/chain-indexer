-- Add on-chain pool TVL tracking columns (idempotent).
ALTER TABLE pools
    ADD COLUMN IF NOT EXISTS tvl_usd NUMERIC NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS tvl_updated_at TIMESTAMPTZ;
