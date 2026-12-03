package indexer

import (
	"context"

	"github.com/hu00yan/chain-indexer/internal/domain"
	"github.com/hu00yan/chain-indexer/internal/pkg/errcode"
	"go.uber.org/zap"
)

// handleReorg rolls back local canonical blocks until ParentHash continuity is restored.
// Algorithm:
//  1. localPrev is the tip we already wrote; newBlock.ParentHash != localPrev.BlockHash
//  2. Mark localPrev (and ancestors as needed) is_reorged / is_orphaned
//  3. Stop at common ancestor where stored hash == remote header hash
func (p *Pipeline) handleReorg(ctx context.Context, localPrev domain.SyncBlock, newBlock *domain.SyncBlock) error {
	p.mu.Lock()
	p.reorgCount++
	count := p.reorgCount
	p.mu.Unlock()

	p.log.Warn("reorg detected",
		zap.Int64("count", count),
		zap.Uint64("local_block", localPrev.BlockNumber),
		zap.String("local_hash", localPrev.BlockHash),
		zap.String("expected_parent", newBlock.ParentHash),
	)

	cursor := localPrev
	for depth := 0; depth < 128; depth++ {
		if err := p.sink.MarkReorged(ctx, p.cfg.ChainID, cursor.BlockNumber, cursor.BlockNumber); err != nil {
			return err
		}
		orph := cursor
		orph.IsOrphaned = true
		if err := p.sink.UpsertSyncBlocks(ctx, []domain.SyncBlock{orph}); err != nil {
			return err
		}

		if cursor.BlockNumber == 0 {
			return nil
		}

		parentNum := cursor.BlockNumber - 1
		remoteParent, err := p.src.HeaderByNumber(ctx, parentNum)
		if err != nil {
			return err
		}

		// Common ancestor: the parent hash recorded on the orphaned child matches remote.
		if remoteParent.BlockHash == cursor.ParentHash {
			// Ensure parent remains canonical (re-upsert non-orphaned).
			remoteParent.IsOrphaned = false
			return p.sink.UpsertSyncBlocks(ctx, []domain.SyncBlock{*remoteParent})
		}

		// Parent also diverged — continue walking back using local parent hash as next cursor hash.
		cursor = domain.SyncBlock{
			ChainID:     p.cfg.ChainID,
			BlockNumber: parentNum,
			BlockHash:   cursor.ParentHash,
			ParentHash:  remoteParent.ParentHash, // best effort; next loop loads remote
			BlockTime:   remoteParent.BlockTime,
		}
		// Prefer walking the previously stored local block if we can identify it by hash.
		_ = newBlock
	}
	return errcode.ReorgDetected("reorg depth exceeded 128 blocks")
}
