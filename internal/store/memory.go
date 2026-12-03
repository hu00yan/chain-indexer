package store

import (
	"context"
	"fmt"
	"sort"
	"sync"

	"github.com/hu00yan/chain-indexer/internal/domain"
)

// MemoryStore is an in-memory EventSink used for reorg / idempotency unit tests.
type MemoryStore struct {
	mu        sync.Mutex
	Blocks    map[string]domain.SyncBlock // key: chain|number|hash
	RawLogs   []domain.RawLog
	Transfers []domain.TokenTransfer
	Swaps     []domain.DexSwap
	Height    map[int64]uint64
	Published []any
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		Blocks: make(map[string]domain.SyncBlock),
		Height: make(map[int64]uint64),
	}
}

func blockKey(b domain.SyncBlock) string {
	return fmt.Sprintf("%d|%d|%s", b.ChainID, b.BlockNumber, b.BlockHash)
}

func (m *MemoryStore) UpsertSyncBlocks(_ context.Context, blocks []domain.SyncBlock) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, b := range blocks {
		m.Blocks[blockKey(b)] = b
		if !b.IsOrphaned {
			if h, ok := m.Height[b.ChainID]; !ok || b.BlockNumber > h {
				m.Height[b.ChainID] = b.BlockNumber
			}
		}
	}
	return nil
}

func (m *MemoryStore) InsertRawLogs(_ context.Context, logs []domain.RawLog) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, l := range logs {
		replaced := false
		for i, existing := range m.RawLogs {
			if sameLogKey(existing.ChainID, existing.BlockTime, existing.BlockNumber, existing.TxHash, existing.LogIndex,
				l.ChainID, l.BlockTime, l.BlockNumber, l.TxHash, l.LogIndex) {
				m.RawLogs[i] = l
				replaced = true
				break
			}
		}
		if !replaced {
			m.RawLogs = append(m.RawLogs, l)
		}
	}
	return nil
}

func (m *MemoryStore) InsertTransfers(_ context.Context, rows []domain.TokenTransfer) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range rows {
		replaced := false
		for i, existing := range m.Transfers {
			if sameLogKey(existing.ChainID, existing.BlockTime, existing.BlockNumber, existing.TxHash, existing.LogIndex,
				r.ChainID, r.BlockTime, r.BlockNumber, r.TxHash, r.LogIndex) {
				m.Transfers[i] = r
				replaced = true
				break
			}
		}
		if !replaced {
			m.Transfers = append(m.Transfers, r)
		}
	}
	return nil
}

func (m *MemoryStore) InsertSwaps(_ context.Context, rows []domain.DexSwap) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range rows {
		replaced := false
		for i, existing := range m.Swaps {
			if sameLogKey(existing.ChainID, existing.BlockTime, existing.BlockNumber, existing.TxHash, existing.LogIndex,
				r.ChainID, r.BlockTime, r.BlockNumber, r.TxHash, r.LogIndex) {
				m.Swaps[i] = r
				replaced = true
				break
			}
		}
		if !replaced {
			m.Swaps = append(m.Swaps, r)
		}
	}
	return nil
}

func (m *MemoryStore) MarkReorged(_ context.Context, chainID int64, fromBlock, toBlock uint64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for k, b := range m.Blocks {
		if b.ChainID == chainID && b.BlockNumber >= fromBlock && b.BlockNumber <= toBlock {
			b.IsOrphaned = true
			m.Blocks[k] = b
		}
	}
	for i := range m.RawLogs {
		if m.RawLogs[i].ChainID == chainID && m.RawLogs[i].BlockNumber >= fromBlock && m.RawLogs[i].BlockNumber <= toBlock {
			m.RawLogs[i].IsReorged = true
		}
	}
	for i := range m.Transfers {
		if m.Transfers[i].ChainID == chainID && m.Transfers[i].BlockNumber >= fromBlock && m.Transfers[i].BlockNumber <= toBlock {
			m.Transfers[i].IsReorged = true
		}
	}
	for i := range m.Swaps {
		if m.Swaps[i].ChainID == chainID && m.Swaps[i].BlockNumber >= fromBlock && m.Swaps[i].BlockNumber <= toBlock {
			m.Swaps[i].IsReorged = true
		}
	}
	return nil
}

func (m *MemoryStore) PublishSwap(_ context.Context, swap domain.DexSwap) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Published = append(m.Published, swap)
	return nil
}

func (m *MemoryStore) PublishTransfer(_ context.Context, tr domain.TokenTransfer) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Published = append(m.Published, tr)
	return nil
}

// ActiveSwaps returns non-reorged swaps sorted by (block, logIndex).
func (m *MemoryStore) ActiveSwaps(chainID int64) []domain.DexSwap {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []domain.DexSwap
	for _, s := range m.Swaps {
		if s.ChainID == chainID && !s.IsReorged {
			out = append(out, s)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].BlockNumber == out[j].BlockNumber {
			return out[i].LogIndex < out[j].LogIndex
		}
		return out[i].BlockNumber < out[j].BlockNumber
	})
	return out
}

// CanonicalHeight returns max non-orphaned block.
func (m *MemoryStore) CanonicalHeight(chainID int64) uint64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	var max uint64
	for _, b := range m.Blocks {
		if b.ChainID == chainID && !b.IsOrphaned && b.BlockNumber > max {
			max = b.BlockNumber
		}
	}
	return max
}

// LatestCanonical returns the tip sync block for chain.
func (m *MemoryStore) LatestCanonical(chainID int64) (domain.SyncBlock, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var best domain.SyncBlock
	found := false
	for _, b := range m.Blocks {
		if b.ChainID != chainID || b.IsOrphaned {
			continue
		}
		if !found || b.BlockNumber > best.BlockNumber {
			best = b
			found = true
		}
	}
	return best, found
}

func sameLogKey(
	c1 int64, t1 interface{ IsZero() bool }, n1 uint64, tx1 string, i1 uint,
	c2 int64, t2 interface{ IsZero() bool }, n2 uint64, tx2 string, i2 uint,
) bool {
	_ = t1
	_ = t2
	return c1 == c2 && n1 == n2 && tx1 == tx2 && i1 == i2
}

var _ domain.EventSink = (*MemoryStore)(nil)
