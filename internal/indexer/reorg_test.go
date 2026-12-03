package indexer

import (
	"context"
	"testing"

	"github.com/hu00yan/chain-indexer/internal/domain"
	"github.com/hu00yan/chain-indexer/internal/store"
	"github.com/shopspring/decimal"
	"go.uber.org/zap"
)

// TestReorgReplayMatchesDirectScan proves that indexing a fork then healing
// yields the same active swaps as a single straight scan of the final canonical chain.
func TestReorgReplayMatchesDirectScan(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	chainID := domain.ChainBase
	token := domain.MustNormalizeAddress("0x4200000000000000000000000000000000000006")

	genesis := HashFor("genesis")
	h1 := HashFor("b1-canon")
	h2fork := HashFor("b2-fork")
	h2canon := HashFor("b2-canon")
	h3 := HashFor("b3-canon")

	tokens := []domain.Token{{
		ChainID: chainID, Address: token, Symbol: "WETH", Name: "WETH", Decimals: 18, IsWETH: true,
	}}
	pools := []domain.Pool{} // transfers only

	amount1 := "0x0000000000000000000000000000000000000000000000000de0b6b3a7640000" // 1e18
	amount2 := "0x0000000000000000000000000000000000000000000000001bc16d674ec80000" // 2e18
	amount3 := "0x00000000000000000000000000000000000000000000000029a2241af62c0000" // 3e18

	buildCanon := func(m *MockChain) {
		m.PutBlock(Block(chainID, 1, h1, genesis), []domain.RawLog{
			MakeTransferLog(chainID, 1, h1, token, 0, amount1),
		})
		m.PutBlock(Block(chainID, 2, h2canon, h1), []domain.RawLog{
			MakeTransferLog(chainID, 2, h2canon, token, 0, amount2),
		})
		m.PutBlock(Block(chainID, 3, h3, h2canon), []domain.RawLog{
			MakeTransferLog(chainID, 3, h3, token, 0, amount3),
		})
	}

	// --- Path A: direct scan of final canonical chain ---
	directSrc := NewMockChain(chainID)
	buildCanon(directSrc)
	directSink := store.NewMemoryStore()
	directPipe := NewPipeline(directSrc, directSink, NopLocker{}, zap.NewNop(), Config{
		ChainID: chainID, BackfillBlocks: 10, BatchBlocks: 10, WhaleUSD: decimal.RequireFromString("10000"),
	}, tokens, pools)
	if err := directPipe.SyncRange(ctx, 1, 3); err != nil {
		t.Fatal(err)
	}

	// --- Path B: index fork then reorg to canonical ---
	forkSrc := NewMockChain(chainID)
	forkSrc.PutBlock(Block(chainID, 1, h1, genesis), []domain.RawLog{
		MakeTransferLog(chainID, 1, h1, token, 0, amount1),
	})
	forkSrc.PutBlock(Block(chainID, 2, h2fork, h1), []domain.RawLog{
		MakeTransferLog(chainID, 2, h2fork, token, 0, amount2), // same amount, different hash/tx
	})
	forkSink := store.NewMemoryStore()
	forkPipe := NewPipeline(forkSrc, forkSink, NopLocker{}, zap.NewNop(), Config{
		ChainID: chainID, BackfillBlocks: 10, BatchBlocks: 10, WhaleUSD: decimal.RequireFromString("10000"),
	}, tokens, pools)
	if err := forkPipe.SyncRange(ctx, 1, 2); err != nil {
		t.Fatal(err)
	}

	// Switch mock to canonical tip (reorg at block 2) and continue to 3.
	forkSrc.PutBlock(Block(chainID, 2, h2canon, h1), []domain.RawLog{
		MakeTransferLog(chainID, 2, h2canon, token, 0, amount2),
	})
	forkSrc.PutBlock(Block(chainID, 3, h3, h2canon), []domain.RawLog{
		MakeTransferLog(chainID, 3, h3, token, 0, amount3),
	})
	forkSrc.SetTip(3)

	if err := forkPipe.SyncRange(ctx, 3, 3); err != nil {
		// SyncRange(3,3) should detect parent mismatch vs local tip block2-fork
		t.Fatalf("expected reorg healing path, got: %v", err)
	}

	if forkPipe.ReorgCount() < 1 {
		t.Fatalf("expected reorg count >= 1, got %d", forkPipe.ReorgCount())
	}

	// Compare active (non-reorged) transfers by (block, amount)
	type row struct {
		block  uint64
		amount string
		tx     string
	}
	collect := func(s *store.MemoryStore) []row {
		var out []row
		for _, tr := range s.Transfers {
			if tr.IsReorged {
				continue
			}
			out = append(out, row{tr.BlockNumber, tr.Amount.String(), tr.TxHash})
		}
		for i := 0; i < len(out); i++ {
			for j := i + 1; j < len(out); j++ {
				if out[j].block < out[i].block {
					out[i], out[j] = out[j], out[i]
				}
			}
		}
		return out
	}
	a := collect(directSink)
	b := collect(forkSink)
	if len(a) != len(b) {
		t.Fatalf("active transfer count direct=%d fork=%d", len(a), len(b))
	}
	for i := range a {
		if a[i].block != b[i].block || a[i].amount != b[i].amount || a[i].tx != b[i].tx {
			t.Fatalf("mismatch at %d: direct=%+v fork=%+v", i, a[i], b[i])
		}
	}

	// Forked block-2 transfer must be marked reorged.
	foundOrphan := false
	for _, tr := range forkSink.Transfers {
		if tr.BlockNumber == 2 && tr.IsReorged {
			foundOrphan = true
		}
	}
	if !foundOrphan {
		t.Fatal("expected reorged transfer for forked block 2")
	}
}

func TestAdvisoryLockStandby(t *testing.T) {
	t.Parallel()
	lock := &failLocker{}
	p := NewPipeline(NewMockChain(domain.ChainBase), store.NewMemoryStore(), lock, zap.NewNop(), Config{
		ChainID: domain.ChainBase,
	}, nil, nil)
	err := p.Run(context.Background())
	if err == nil {
		t.Fatal("expected standby error")
	}
}

type failLocker struct{}

func (*failLocker) TryLock(context.Context, int64) (bool, error) { return false, nil }
func (*failLocker) Unlock(context.Context, int64) error          { return nil }
