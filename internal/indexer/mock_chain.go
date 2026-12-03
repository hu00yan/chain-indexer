package indexer

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/hu00yan/chain-indexer/internal/decoder"
	"github.com/hu00yan/chain-indexer/internal/domain"
)

// MockChain is an in-memory ChainSource that can inject forks for reorg tests.
type MockChain struct {
	mu      sync.Mutex
	chainID int64
	// canonical[number] = SyncBlock
	canonical map[uint64]domain.SyncBlock
	// logs keyed by block number
	logs map[uint64][]domain.RawLog
	tip  uint64
}

func NewMockChain(chainID int64) *MockChain {
	return &MockChain{
		chainID:   chainID,
		canonical: map[uint64]domain.SyncBlock{},
		logs:      map[uint64][]domain.RawLog{},
	}
}

func (m *MockChain) Profile() domain.EvmChainProfile {
	p, _ := domain.Profile(m.chainID)
	return p
}

func (m *MockChain) Close() error { return nil }

func (m *MockChain) SetTip(tip uint64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.tip = tip
}

func (m *MockChain) PutBlock(b domain.SyncBlock, logs []domain.RawLog) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.canonical[b.BlockNumber] = b
	m.logs[b.BlockNumber] = logs
	if b.BlockNumber > m.tip {
		m.tip = b.BlockNumber
	}
}

func (m *MockChain) BlockNumber(context.Context) (uint64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.tip, nil
}

func (m *MockChain) HeaderByNumber(_ context.Context, number uint64) (*domain.SyncBlock, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, ok := m.canonical[number]
	if !ok {
		return nil, fmt.Errorf("unknown block %d", number)
	}
	cp := b
	return &cp, nil
}

func (m *MockChain) GetLogs(_ context.Context, from, to uint64, _ []string, _ [][]string) ([]domain.RawLog, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []domain.RawLog
	for n := from; n <= to; n++ {
		out = append(out, m.logs[n]...)
	}
	return out, nil
}

func (m *MockChain) Call(context.Context, string, []byte, *uint64) ([]byte, error) {
	return nil, fmt.Errorf("not implemented")
}

// HashFor builds a deterministic 32-byte hash for tests.
func HashFor(label string) string {
	// pad label into 32 bytes hex
	b := make([]byte, 32)
	copy(b, []byte(label))
	return domain.MustNormalizeTxHash(fmt.Sprintf("0x%x", b))
}

func AddrFor(label byte) string {
	b := make([]byte, 20)
	for i := range b {
		b[i] = label
	}
	return domain.MustNormalizeAddress(fmt.Sprintf("0x%x", b))
}

// MakeTransferLog builds a simple Transfer raw log for reorg tests.
// TxHash incorporates block hash so forked vs canonical rows remain distinct under idempotent keys.
func MakeTransferLog(chainID int64, block uint64, hash, token string, logIndex uint, amountHex string) domain.RawLog {
	return domain.RawLog{
		ChainID:     chainID,
		BlockNumber: block,
		BlockHash:   hash,
		BlockTime:   time.Unix(int64(1_700_000_000+block), 0).UTC(),
		TxHash:      HashFor(fmt.Sprintf("tx-%d-%d-%s", block, logIndex, hash[2:10])),
		LogIndex:    logIndex,
		Address:     token,
		Topic0:      decoder.TopicTransfer,
		Topic1:      topicPad(AddrFor(0x11)),
		Topic2:      topicPad(AddrFor(0x22)),
		Data:        amountHex,
	}
}

func topicPad(addr string) string {
	// 32-byte topic with address in last 20 bytes
	return "0x000000000000000000000000" + addr[2:]
}

func Block(chainID int64, num uint64, hash, parent string) domain.SyncBlock {
	return domain.SyncBlock{
		ChainID:     chainID,
		BlockNumber: num,
		BlockHash:   hash,
		ParentHash:  parent,
		BlockTime:   time.Unix(int64(1_700_000_000+num), 0).UTC(),
	}
}

var _ domain.ChainSource = (*MockChain)(nil)
