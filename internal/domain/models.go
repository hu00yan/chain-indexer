package domain

import (
	"math/big"
	"time"

	"github.com/shopspring/decimal"
)

// Token is a tracked ERC-20 (or WETH9) asset.
type Token struct {
	ChainID  int64  `json:"chain_id"`
	Address  string `json:"address"`
	Symbol   string `json:"symbol"`
	Name     string `json:"name"`
	Decimals uint8  `json:"decimals"`
	IsWETH   bool   `json:"is_weth"`
	IsStable bool   `json:"is_stable"`
}

// PoolStyle identifies DEX pool ABI family.
type PoolStyle string

const (
	PoolStyleUniV2 PoolStyle = "univ2"
	PoolStyleUniV3 PoolStyle = "univ3"
)

// Pool is a monitored liquidity pool.
type Pool struct {
	ChainID     int64     `json:"chain_id"`
	Address     string    `json:"address"`
	Style       PoolStyle `json:"style"`
	Token0      string    `json:"token0"`
	Token1      string    `json:"token1"`
	FeeBps      int       `json:"fee_bps"` // e.g. 5 = 0.05%
	IsUSDAnchor bool      `json:"is_usd_anchor"`
	Label       string    `json:"label"`
}

// SyncBlock records a canonical (or orphaned) block for reorg detection.
type SyncBlock struct {
	ChainID     int64     `json:"chain_id"`
	BlockNumber uint64    `json:"block_number"`
	BlockHash   string    `json:"block_hash"`
	ParentHash  string    `json:"parent_hash"`
	BlockTime   time.Time `json:"block_time"`
	IsOrphaned  bool      `json:"is_orphaned"`
}

// RawLog is an immutable filtered eth_getLogs row (hex topics + data preserved).
type RawLog struct {
	ChainID     int64     `json:"chain_id"`
	BlockNumber uint64    `json:"block_number"`
	BlockHash   string    `json:"block_hash"`
	BlockTime   time.Time `json:"block_time"`
	TxHash      string    `json:"tx_hash"`
	LogIndex    uint      `json:"log_index"`
	Address     string    `json:"address"`
	Topic0      string    `json:"topic0"`
	Topic1      string    `json:"topic1,omitempty"`
	Topic2      string    `json:"topic2,omitempty"`
	Topic3      string    `json:"topic3,omitempty"`
	Data        string    `json:"data"` // 0x-hex
	Removed     bool      `json:"removed"`
	IsReorged   bool      `json:"is_reorged"`
}

// TransferKind classifies ERC-20 / WETH flow events.
type TransferKind string

const (
	TransferKindTransfer   TransferKind = "transfer"
	TransferKindMint       TransferKind = "mint"
	TransferKindBurn       TransferKind = "burn"
	TransferKindDeposit    TransferKind = "weth_deposit"
	TransferKindWithdrawal TransferKind = "weth_withdrawal"
)

// TokenTransfer is a derived transfer / mint / burn / WETH deposit|withdrawal.
type TokenTransfer struct {
	ChainID     int64           `json:"chain_id"`
	BlockNumber uint64          `json:"block_number"`
	BlockTime   time.Time       `json:"block_time"`
	TxHash      string          `json:"tx_hash"`
	LogIndex    uint            `json:"log_index"`
	Token       string          `json:"token"`
	From        string          `json:"from"`
	To          string          `json:"to"`
	AmountRaw   *big.Int        `json:"amount_raw"`
	Amount      decimal.Decimal `json:"amount"`
	USDValue    decimal.Decimal `json:"usd_value"`
	Kind        TransferKind    `json:"kind"`
	IsWhale     bool            `json:"is_whale"`
	IsReorged   bool            `json:"is_reorged"`
}

// DexSwap is a derived Uniswap V2/V3 swap with USD notional.
type DexSwap struct {
	ChainID         int64           `json:"chain_id"`
	BlockNumber     uint64          `json:"block_number"`
	BlockTime       time.Time       `json:"block_time"`
	TxHash          string          `json:"tx_hash"`
	LogIndex        uint            `json:"log_index"`
	Pool            string          `json:"pool"`
	Style           PoolStyle       `json:"style"`
	Sender          string          `json:"sender"`
	Recipient       string          `json:"recipient"`
	Amount0Raw      *big.Int        `json:"amount0_raw"`
	Amount1Raw      *big.Int        `json:"amount1_raw"`
	Amount0         decimal.Decimal `json:"amount0"`
	Amount1         decimal.Decimal `json:"amount1"`
	PriceToken1Per0 decimal.Decimal `json:"price_token1_per_token0"`
	PriceUSDToken0  decimal.Decimal `json:"price_usd_token0"`
	PriceUSDToken1  decimal.Decimal `json:"price_usd_token1"`
	// PriceUSD is the pool chart price: token0 on USD-anchor pools, else token1 (featured asset).
	PriceUSD     decimal.Decimal `json:"price_usd"`
	VolumeUSD    decimal.Decimal `json:"volume_usd"`
	SqrtPriceX96 *big.Int        `json:"sqrt_price_x96,omitempty"`
	Liquidity    *big.Int        `json:"liquidity,omitempty"`
	Tick         int32           `json:"tick,omitempty"`
	IsReorged    bool            `json:"is_reorged"`
}

// ChartPriceUSD picks the OHLCV display price for a pool without hardcoding addresses.
func ChartPriceUSD(pool Pool, price0, price1 decimal.Decimal) decimal.Decimal {
	if pool.IsUSDAnchor {
		if !price0.IsZero() {
			return price0
		}
		return price1
	}
	if !price1.IsZero() {
		return price1
	}
	return price0
}

// PoolSync is a Uniswap V2 Sync(reserve0, reserve1) snapshot.
type PoolSync struct {
	ChainID     int64     `json:"chain_id"`
	BlockNumber uint64    `json:"block_number"`
	BlockTime   time.Time `json:"block_time"`
	TxHash      string    `json:"tx_hash"`
	LogIndex    uint      `json:"log_index"`
	Pool        string    `json:"pool"`
	Reserve0    *big.Int  `json:"reserve0"`
	Reserve1    *big.Int  `json:"reserve1"`
	IsReorged   bool      `json:"is_reorged"`
}

// PriceSample is a synthetic eth_call(slot0/reserves) snapshot used for candle
// backfill. It is intentionally NOT a DexSwap: there is no on-chain tx_hash.
// Persisted in price_samples (never dex_swaps) so reconciler volume / tx
// invariants and live swap feeds stay clean.
type PriceSample struct {
	ChainID         int64           `json:"chain_id"`
	BlockNumber     uint64          `json:"block_number"`
	BlockTime       time.Time       `json:"block_time"`
	Pool            string          `json:"pool"`
	Style           PoolStyle       `json:"style"` // underlying pool ABI family (univ2/univ3); row marker is table name
	PriceToken1Per0 decimal.Decimal `json:"price_token1_per_token0"`
	PriceUSDToken0  decimal.Decimal `json:"price_usd_token0"`
	PriceUSDToken1  decimal.Decimal `json:"price_usd_token1"`
	PriceUSD        decimal.Decimal `json:"price_usd"`
	SqrtPriceX96    *big.Int        `json:"sqrt_price_x96,omitempty"`
	SampleIndex     int             `json:"sample_index"`
}

// Candle is an OHLCV bar (from continuous aggregates or sampler).
type Candle struct {
	ChainID    int64           `json:"chain_id"`
	Pool       string          `json:"pool"`
	Bucket     time.Time       `json:"bucket"`
	Open       decimal.Decimal `json:"open"`
	High       decimal.Decimal `json:"high"`
	Low        decimal.Decimal `json:"low"`
	Close      decimal.Decimal `json:"close"`
	VolumeUSD  decimal.Decimal `json:"volume_usd"`
	TradeCount int64           `json:"trade_count"`
}

// TokenOverview is the API list-row aggregate with DEXScreener-style multi-window metrics.
type TokenOverview struct {
	ChainID       int64           `json:"chain_id"`
	Address       string          `json:"address"`
	PrimaryPool   string          `json:"primary_pool"`
	PoolStyle     string          `json:"pool_style"`
	PoolFeeBps    int             `json:"pool_fee_bps"`
	Symbol        string          `json:"symbol"`
	Name          string          `json:"name"`
	Decimals      uint8           `json:"decimals"`
	PriceUSD      decimal.Decimal `json:"price_usd"`
	Change5mPct   decimal.Decimal `json:"change_5m_pct"`
	Change1hPct   decimal.Decimal `json:"change_1h_pct"`
	Change6hPct   decimal.Decimal `json:"change_6h_pct"`
	Change24hPct  decimal.Decimal `json:"change_24h_pct"`
	Volume24hUSD  decimal.Decimal `json:"volume_24h_usd"`
	BuyVolume24h  decimal.Decimal `json:"buy_volume_24h_usd"`
	SellVolume24h decimal.Decimal `json:"sell_volume_24h_usd"`
	Buys24h       int64           `json:"buys_24h"`
	Sells24h      int64           `json:"sells_24h"`
	TVLUSD        decimal.Decimal `json:"tvl_usd"`
}

// SyncStatus is the chain tip / lag / reorg health snapshot.
type SyncStatus struct {
	ChainID        int64     `json:"chain_id"`
	IndexedHeight  uint64    `json:"indexed_height"`
	ChainTipHeight uint64    `json:"chain_tip_height"`
	LagBlocks      int64     `json:"lag_blocks"`
	ReorgCount     int64     `json:"reorg_count"`
	RPCHealthy     bool      `json:"rpc_healthy"`
	LastBlockTime  time.Time `json:"last_block_time"`
	UpdatedAt      time.Time `json:"updated_at"`
	// EthUSD / EthUSDSource come from the latest eth_usd_prices row (indexer-written; not live RPC).
	EthUSD       string `json:"eth_usd,omitempty"`
	EthUSDSource string `json:"eth_usd_source,omitempty"` // chainlink | db
}

// RawBlockBatch is an in-process batch of filtered logs for one block range.
type RawBlockBatch struct {
	ChainID   int64       `json:"chain_id"`
	FromBlock uint64      `json:"from_block"`
	ToBlock   uint64      `json:"to_block"`
	Blocks    []SyncBlock `json:"blocks"`
	Logs      []RawLog    `json:"logs"`
}

// ReorgEvent signals that blocks [from,to] were orphaned and must be replayed.
type ReorgEvent struct {
	ChainID        int64     `json:"chain_id"`
	FromBlock      uint64    `json:"from_block"`
	ToBlock        uint64    `json:"to_block"`
	CommonAncestor uint64    `json:"common_ancestor"`
	DetectedAt     time.Time `json:"detected_at"`
}
