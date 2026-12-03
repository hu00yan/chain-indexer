package indexer

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/hu00yan/chain-indexer/internal/decoder"
	"github.com/hu00yan/chain-indexer/internal/domain"
	"github.com/hu00yan/chain-indexer/internal/oracle"
	"github.com/hu00yan/chain-indexer/internal/pkg/errcode"
	"github.com/shopspring/decimal"
	"go.uber.org/zap"
)

// BlockStore is the minimal persistence surface the pipeline needs beyond EventSink.
type BlockStore interface {
	domain.EventSink
	LatestCanonical(chainID int64) (domain.SyncBlock, bool)
}

// TipUpdater is an optional interface implemented by stores that persist chain_tip_height.
type TipUpdater interface {
	UpdateChainTip(ctx context.Context, chainID int64, tip uint64, healthy bool) error
}

// AdvisoryLocker provides single-writer HA per chain_id (pg_try_advisory_lock).
type AdvisoryLocker interface {
	TryLock(ctx context.Context, chainID int64) (bool, error)
	Unlock(ctx context.Context, chainID int64) error
}

// NopLocker always acquires the lock (unit tests / single process).
type NopLocker struct{}

func (NopLocker) TryLock(context.Context, int64) (bool, error) { return true, nil }
func (NopLocker) Unlock(context.Context, int64) error          { return nil }

// Config controls backfill / live follow.
type Config struct {
	ChainID            int64
	BackfillBlocks     uint64
	PollInterval       time.Duration
	BatchBlocks        uint64
	WhaleUSD           decimal.Decimal
	TVLRefreshInterval time.Duration
	TVLStartupDelay    time.Duration
}

// Pipeline is fetcher → decoder → sink with ParentHash reorg healing.
type Pipeline struct {
	src        domain.ChainSource
	reg        domain.DecoderRegistry
	sink       BlockStore
	lock       AdvisoryLocker
	log        *zap.Logger
	cfg        Config
	tokens     map[string]domain.Token
	pools      map[string]domain.Pool
	addrs      []string
	topics     [][]string
	ethUSD       decimal.Decimal
	ethUSDSource string // chainlink | pool_anchor | ""
	oracle       *oracle.ChainlinkETHUSD
	tokenPrice   map[string]decimal.Decimal

	mu         sync.Mutex
	reorgCount int64
}

// EthUSDSnapshot exposes the current FX used for USD conversion (for status/API).
func (p *Pipeline) EthUSDSnapshot() (decimal.Decimal, string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.ethUSD, p.ethUSDSource
}

// NewPipeline wires a reorg-aware indexer pipeline.
func NewPipeline(
	src domain.ChainSource,
	sink BlockStore,
	lock AdvisoryLocker,
	log *zap.Logger,
	cfg Config,
	tokens []domain.Token,
	pools []domain.Pool,
) *Pipeline {
	if lock == nil {
		lock = NopLocker{}
	}
	if log == nil {
		log = zap.NewNop()
	}
	if cfg.BatchBlocks == 0 {
		cfg.BatchBlocks = 50 // align with public eth_getLogs caps
	}
	if cfg.PollInterval == 0 {
		cfg.PollInterval = 2 * time.Second
	}
	if cfg.WhaleUSD.IsZero() {
		cfg.WhaleUSD = domain.WhaleThresholdUSD
	}
	if cfg.TVLRefreshInterval <= 0 {
		cfg.TVLRefreshInterval = 3 * time.Minute
	}
	if cfg.TVLStartupDelay == 0 {
		cfg.TVLStartupDelay = 5 * time.Second
	}
	tokMap := map[string]domain.Token{}
	for _, t := range tokens {
		tokMap[t.Address] = t
	}
	poolMap := map[string]domain.Pool{}
	for _, p := range pools {
		poolMap[p.Address] = p
	}
	return &Pipeline{
		src:        src,
		reg:        decoder.DefaultRegistry(cfg.WhaleUSD),
		sink:       sink,
		lock:       lock,
		log:        log,
		cfg:        cfg,
		tokens:     tokMap,
		pools:      poolMap,
		addrs:      domain.WhitelistAddresses(tokens, pools),
		oracle:     oracle.NewChainlinkETHUSD(src),
		tokenPrice: make(map[string]decimal.Decimal),
		topics: [][]string{{
			decoder.TopicTransfer,
			decoder.TopicDeposit,
			decoder.TopicWithdrawal,
			decoder.TopicUniV2Swap,
			decoder.TopicUniV2Sync,
			decoder.TopicUniV3Swap,
		}},
	}
}

// refreshEthUSD prefers Chainlink AggregatorV3; falls back to last pool-implied value.
func (p *Pipeline) refreshEthUSD(ctx context.Context, blockNumber uint64) {
	if p.oracle == nil {
		return
	}
	px, err := p.oracle.EthUSD(ctx, blockNumber)
	if err != nil || px.IsZero() {
		p.log.Debug("chainlink eth/usd unavailable; keeping prior anchor", zap.Error(err))
		return
	}
	p.mu.Lock()
	p.ethUSD = px
	p.ethUSDSource = "chainlink"
	p.mu.Unlock()
	if tipSaver, ok := p.sink.(interface {
		InsertEthUSDPrice(context.Context, int64, uint64, time.Time, decimal.Decimal, string) error
	}); ok {
		_ = tipSaver.InsertEthUSDPrice(ctx, p.cfg.ChainID, blockNumber, time.Now().UTC(), px, p.oracle.Source())
	}
}

// ReplaceWatchlist hot-swaps token/pool maps used for eth_getLogs filtering and decode meta.
// Called when the API warms a cold pool or discovery expands the DB watchlist.
func (p *Pipeline) ReplaceWatchlist(tokens []domain.Token, pools []domain.Pool) {
	tokMap := map[string]domain.Token{}
	for _, t := range tokens {
		tokMap[t.Address] = t
	}
	poolMap := map[string]domain.Pool{}
	for _, paddr := range pools {
		poolMap[paddr.Address] = paddr
	}
	addrs := domain.WhitelistAddresses(tokens, pools)
	p.mu.Lock()
	p.tokens = tokMap
	p.pools = poolMap
	p.addrs = addrs
	p.mu.Unlock()
	p.log.Info("watchlist replaced",
		zap.Int("tokens", len(tokMap)),
		zap.Int("pools", len(poolMap)),
		zap.Int("addrs", len(addrs)),
	)
}

func (p *Pipeline) snapshotWatchlist() (map[string]domain.Token, map[string]domain.Pool, []string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.tokens, p.pools, append([]string(nil), p.addrs...)
}

// ReorgCount returns detected reorgs.
func (p *Pipeline) ReorgCount() int64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.reorgCount
}

// Run acquires the advisory lock and indexes until ctx cancel.
func (p *Pipeline) Run(ctx context.Context) error {
	ok, err := p.lock.TryLock(ctx, p.cfg.ChainID)
	if err != nil {
		return err
	}
	if !ok {
		return errcode.FailedPrecondition("advisory lock not acquired; standby mode")
	}
	defer func() { _ = p.lock.Unlock(context.Background(), p.cfg.ChainID) }()

	tip, err := p.src.BlockNumber(ctx)
	if err != nil {
		return err
	}
	if tu, ok := p.sink.(TipUpdater); ok {
		_ = tu.UpdateChainTip(ctx, p.cfg.ChainID, tip, true)
	}
	start := uint64(0)
	if tip > p.cfg.BackfillBlocks {
		start = tip - p.cfg.BackfillBlocks + 1
	}
	if latest, ok := p.sink.LatestCanonical(p.cfg.ChainID); ok {
		start = latest.BlockNumber + 1
	}
	p.refreshEthUSD(ctx, tip)
	go p.runTVLLoop(ctx)
	p.log.Info("indexer start",
		zap.Int64("chain_id", p.cfg.ChainID),
		zap.Uint64("from", start),
		zap.Uint64("tip", tip),
		zap.String("eth_usd", p.ethUSD.String()),
		zap.String("eth_usd_source", p.ethUSDSource),
	)

	for {
		if err := p.syncOnce(ctx); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			// Keep last known tip; only flip rpc_healthy so the UI can show backfill lag.
			if tu, ok := p.sink.(TipUpdater); ok {
				if tip, tipErr := p.src.BlockNumber(ctx); tipErr == nil {
					_ = tu.UpdateChainTip(ctx, p.cfg.ChainID, tip, false)
				} else {
					_ = tu.UpdateChainTip(ctx, p.cfg.ChainID, 0, false)
				}
			}
			p.log.Warn("sync error", zap.Error(err))
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(p.cfg.PollInterval):
		}
	}
}

// SyncRange indexes [from,to] inclusive once (used by tests and CLI smoke).
func (p *Pipeline) SyncRange(ctx context.Context, from, to uint64) error {
	if tu, ok := p.sink.(TipUpdater); ok {
		_ = tu.UpdateChainTip(ctx, p.cfg.ChainID, to, true)
	}
	for cur := from; cur <= to; {
		end := cur + p.cfg.BatchBlocks - 1
		if end > to {
			end = to
		}
		if err := p.indexRange(ctx, cur, end); err != nil {
			return err
		}
		cur = end + 1
	}
	return nil
}

func (p *Pipeline) syncOnce(ctx context.Context) error {
	tip, err := p.src.BlockNumber(ctx)
	if err != nil {
		return err
	}
	p.refreshEthUSD(ctx, tip)
	if tu, ok := p.sink.(TipUpdater); ok {
		_ = tu.UpdateChainTip(ctx, p.cfg.ChainID, tip, true)
	}
	from := uint64(0)
	if latest, ok := p.sink.LatestCanonical(p.cfg.ChainID); ok {
		from = latest.BlockNumber + 1
	} else if tip > p.cfg.BackfillBlocks {
		from = tip - p.cfg.BackfillBlocks + 1
	}
	if from > tip {
		return nil
	}
	return p.SyncRange(ctx, from, tip)
}

// DefaultWarmBackfillBlocks ≈ half day on Base (~2s/block). Used when a user opens a cold pool.
const DefaultWarmBackfillBlocks uint64 = 20_000

// BackfillPoolRecent lazily indexes recent Swap/Transfer logs for one pool (cold-path warm).
// Does not change live follow cursor semantics beyond GREATEST(indexed_height); safe while tip-following.
func (p *Pipeline) BackfillPoolRecent(ctx context.Context, pool string, window uint64) error {
	pool, err := domain.NormalizeAddress(pool)
	if err != nil {
		return err
	}
	if window == 0 {
		window = DefaultWarmBackfillBlocks
	}
	tip, err := p.src.BlockNumber(ctx)
	if err != nil {
		return err
	}
	from := uint64(0)
	if tip+1 > window {
		from = tip - window + 1
	}
	p.log.Info("warm backfill start",
		zap.String("pool", pool),
		zap.Uint64("from", from),
		zap.Uint64("to", tip),
		zap.Uint64("window", window),
	)
	batch := p.cfg.BatchBlocks
	if batch == 0 {
		batch = 50
	}
	for cur := from; cur <= tip; {
		end := cur + batch - 1
		if end > tip {
			end = tip
		}
		if err := p.indexPoolRange(ctx, pool, cur, end); err != nil {
			return err
		}
		cur = end + 1
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
	}
	p.log.Info("warm backfill done", zap.String("pool", pool), zap.Uint64("tip", tip))
	return nil
}

// indexPoolRange eth_getLogs for one pool only.
// Intentionally does NOT UpsertSyncBlocks/sync_state — warm fill must not jump indexed_height
// over unindexed gaps on the live cursor.
func (p *Pipeline) indexPoolRange(ctx context.Context, pool string, from, to uint64) error {
	logs, err := p.src.GetLogs(ctx, from, to, []string{pool}, p.topics)
	if err != nil {
		return err
	}
	if len(logs) == 0 {
		return nil
	}
	seen := map[uint64]time.Time{}
	for i := range logs {
		bn := logs[i].BlockNumber
		if t, ok := seen[bn]; ok {
			logs[i].BlockTime = t
			continue
		}
		hdr, err := p.src.HeaderByNumber(ctx, bn)
		if err != nil {
			return err
		}
		seen[bn] = hdr.BlockTime
		logs[i].BlockTime = hdr.BlockTime
		logs[i].BlockHash = hdr.BlockHash
	}
	if err := p.sink.InsertRawLogs(ctx, logs); err != nil {
		return err
	}
	transfers, swaps := p.decodeLogs(logs)
	p.enrichTransferUSD(transfers)
	if err := p.sink.InsertTransfers(ctx, transfers); err != nil {
		return err
	}
	if err := p.sink.InsertSwaps(ctx, swaps); err != nil {
		return err
	}
	for _, s := range swaps {
		_ = p.sink.PublishSwap(ctx, s)
	}
	return nil
}

func (p *Pipeline) indexRange(ctx context.Context, from, to uint64) error {
	done, err := p.ensureParentContinuity(ctx, from, to)
	if err != nil || done {
		return err
	}

	_, _, addrs := p.snapshotWatchlist()
	logs, err := p.src.GetLogs(ctx, from, to, addrs, p.topics)
	if err != nil {
		return err
	}

	blocks, blockTime, done, err := p.fetchRangeHeaders(ctx, from, to, logs)
	if err != nil || done {
		return err
	}
	for i := range logs {
		if t, ok := blockTime[logs[i].BlockNumber]; ok {
			logs[i].BlockTime = t
		} else if len(blocks) > 0 {
			logs[i].BlockTime = blocks[len(blocks)-1].BlockTime
		}
	}
	p.log.Info("indexed range",
		zap.Uint64("from", from),
		zap.Uint64("to", to),
		zap.Int("logs", len(logs)),
		zap.Int("headers", len(blocks)),
	)

	if err := p.sink.UpsertSyncBlocks(ctx, blocks); err != nil {
		return err
	}
	if err := p.sink.InsertRawLogs(ctx, logs); err != nil {
		return err
	}

	transfers, swaps := p.decodeLogs(logs)
	p.enrichTransferUSD(transfers)

	if err := p.sink.InsertTransfers(ctx, transfers); err != nil {
		return err
	}
	if err := p.sink.InsertSwaps(ctx, swaps); err != nil {
		return err
	}
	for _, s := range swaps {
		_ = p.sink.PublishSwap(ctx, s)
	}
	for _, tr := range transfers {
		if tr.IsWhale || tr.Kind == domain.TransferKindMint || tr.Kind == domain.TransferKindBurn {
			_ = p.sink.PublishTransfer(ctx, tr)
		}
	}
	return nil
}

func (p *Pipeline) ensureParentContinuity(ctx context.Context, from, to uint64) (bool, error) {
	latest, ok := p.sink.LatestCanonical(p.cfg.ChainID)
	if !ok || from != latest.BlockNumber+1 {
		return false, nil
	}
	hdr, err := p.src.HeaderByNumber(ctx, from)
	if err != nil {
		return false, err
	}
	if hdr.ParentHash == latest.BlockHash {
		return false, nil
	}
	if err := p.handleReorg(ctx, latest, hdr); err != nil {
		return false, err
	}
	anc, ok := p.sink.LatestCanonical(p.cfg.ChainID)
	if !ok {
		return true, p.SyncRange(ctx, from, to)
	}
	return true, p.SyncRange(ctx, anc.BlockNumber+1, to)
}

func (p *Pipeline) fetchRangeHeaders(
	ctx context.Context,
	from, to uint64,
	logs []domain.RawLog,
) ([]domain.SyncBlock, map[uint64]time.Time, bool, error) {
	need := map[uint64]struct{}{from: {}, to: {}}
	for _, l := range logs {
		need[l.BlockNumber] = struct{}{}
	}
	nums := make([]uint64, 0, len(need))
	for n := range need {
		nums = append(nums, n)
	}
	sort.Slice(nums, func(i, j int) bool { return nums[i] < nums[j] })

	blocks := make([]domain.SyncBlock, 0, len(nums))
	blockTime := make(map[uint64]time.Time, len(nums))
	var prev *domain.SyncBlock
	for _, n := range nums {
		hdr, err := p.src.HeaderByNumber(ctx, n)
		if err != nil {
			return nil, nil, false, err
		}
		if prev != nil && n == prev.BlockNumber+1 && hdr.ParentHash != prev.BlockHash {
			if err := p.handleReorg(ctx, *prev, hdr); err != nil {
				return nil, nil, false, err
			}
			anc, ok := p.sink.LatestCanonical(p.cfg.ChainID)
			if !ok {
				return nil, nil, false, fmt.Errorf("no canonical after reorg")
			}
			return nil, nil, true, p.SyncRange(ctx, anc.BlockNumber+1, to)
		}
		blocks = append(blocks, *hdr)
		blockTime[n] = hdr.BlockTime
		cp := *hdr
		prev = &cp
	}
	return blocks, blockTime, false, nil
}

func (p *Pipeline) decodeLogs(logs []domain.RawLog) ([]domain.TokenTransfer, []domain.DexSwap) {
	tokens, pools, _ := p.snapshotWatchlist()
	p.mu.Lock()
	ethUSD := p.ethUSD
	src := p.ethUSDSource
	p.mu.Unlock()
	meta := domain.DecodeMeta{Tokens: tokens, Pools: pools, EthUSD: ethUSD}
	for _, l := range logs {
		pool, ok := pools[l.Address]
		if !ok || !pool.IsUSDAnchor || l.Topic0 != decoder.TopicUniV3Swap {
			continue
		}
		ev, hit, err := p.reg.Decode(l, meta)
		if err != nil || !hit || ev.Swap == nil {
			continue
		}
		// Pool-implied ETH/USD only fills the gap when Chainlink is unavailable.
		if !ev.Swap.PriceUSDToken0.IsZero() && src != "chainlink" {
			p.mu.Lock()
			if p.ethUSDSource != "chainlink" {
				p.ethUSD = ev.Swap.PriceUSDToken0
				p.ethUSDSource = "pool_anchor"
				ethUSD = p.ethUSD
			}
			p.mu.Unlock()
			meta.EthUSD = ethUSD
		}
	}

	transfers := make([]domain.TokenTransfer, 0, len(logs)/4)
	swaps := make([]domain.DexSwap, 0, len(logs)/8)
	for _, l := range logs {
		ev, hit, err := p.reg.Decode(l, meta)
		if err != nil {
			p.log.Debug("decode skip", zap.Error(err))
			continue
		}
		if !hit {
			continue
		}
		if ev.Swap != nil {
			sw := *ev.Swap
			if pool, ok := pools[sw.Pool]; ok {
				p.mu.Lock()
				if !sw.PriceUSDToken0.IsZero() {
					p.tokenPrice[pool.Token0] = sw.PriceUSDToken0
				}
				if !sw.PriceUSDToken1.IsZero() {
					p.tokenPrice[pool.Token1] = sw.PriceUSDToken1
				}
				p.mu.Unlock()
				sw.PriceUSD = domain.ChartPriceUSD(pool, sw.PriceUSDToken0, sw.PriceUSDToken1)
			}
			swaps = append(swaps, sw)
		}
		if ev.Transfer != nil {
			transfers = append(transfers, *ev.Transfer)
		}
	}
	return transfers, swaps
}

func (p *Pipeline) enrichTransferUSD(transfers []domain.TokenTransfer) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for i := range transfers {
		if !transfers[i].USDValue.IsZero() {
			continue
		}
		px, ok := p.tokenPrice[transfers[i].Token]
		if !ok || px.IsZero() {
			continue
		}
		transfers[i].USDValue = transfers[i].Amount.Mul(px)
		transfers[i].IsWhale = domain.IsWhaleTransfer(transfers[i].USDValue, p.cfg.WhaleUSD)
	}
}
