package domain

import (
	"context"
	"time"

	"github.com/shopspring/decimal"
)

// ChainSource is the transparent EVM chain adapter (RPC + profile).
type ChainSource interface {
	Profile() EvmChainProfile
	BlockNumber(ctx context.Context) (uint64, error)
	HeaderByNumber(ctx context.Context, number uint64) (*SyncBlock, error)
	GetLogs(ctx context.Context, from, to uint64, addresses []string, topics [][]string) ([]RawLog, error)
	Call(ctx context.Context, to string, data []byte, blockNumber *uint64) ([]byte, error)
	Close() error
}

// TopicDecoder decodes a single log for a registered topic0 signature.
type TopicDecoder interface {
	Topic0() string
	Decode(log RawLog, meta DecodeMeta) (DecodedEvent, error)
}

// DecodeMeta supplies token/pool metadata needed for amount scaling & USD.
type DecodeMeta struct {
	Tokens map[string]Token // address -> token
	Pools  map[string]Pool  // address -> pool
	// EthUSD is WETH price in USD at this block (from anchor pool).
	EthUSD decimal.Decimal
}

// DecodedEvent is a tagged union of derived domain events.
type DecodedEvent struct {
	Transfer *TokenTransfer
	Swap     *DexSwap
	Sync     *PoolSync
}

// DecoderRegistry maps topic0 -> TopicDecoder.
type DecoderRegistry interface {
	Register(d TopicDecoder)
	Decode(log RawLog, meta DecodeMeta) (DecodedEvent, bool, error)
}

// RawArchiveSink archives immutable raw logs for cold storage / replay.
// Local JSONL+Zstd is the default; S3/Parquet is an extension point.
type RawArchiveSink interface {
	Write(ctx context.Context, batch RawBlockBatch) error
	Close() error
}

// EventSink persists derived rows and publishes realtime notifications.
type EventSink interface {
	UpsertSyncBlocks(ctx context.Context, blocks []SyncBlock) error
	InsertRawLogs(ctx context.Context, logs []RawLog) error
	InsertTransfers(ctx context.Context, rows []TokenTransfer) error
	InsertSwaps(ctx context.Context, rows []DexSwap) error
	MarkReorged(ctx context.Context, chainID int64, fromBlock, toBlock uint64) error
	PublishSwap(ctx context.Context, swap DexSwap) error
	PublishTransfer(ctx context.Context, tr TokenTransfer) error
}

// PriceOracle provides USD pricing for tokens at a block.
type PriceOracle interface {
	EthUSD(ctx context.Context, blockNumber uint64) (decimal.Decimal, error)
	TokenUSD(ctx context.Context, token string, blockNumber uint64) (decimal.Decimal, error)
}

// Clock abstracts time for tests.
type Clock interface {
	Now() time.Time
}
