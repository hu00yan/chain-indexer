package indexer

import (
	"context"
	"encoding/hex"
	"errors"
	"math/big"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hu00yan/chain-indexer/internal/domain"
	"github.com/hu00yan/chain-indexer/internal/store"
	"github.com/shopspring/decimal"
	"go.uber.org/zap"
)

type tvlMockChain struct {
	*MockChain
	mu       sync.Mutex
	balances map[string]*big.Int // key: token|holder
	errFor   map[string]error    // key: token|holder
	calls    []string
}

func newTVLMockChain(chainID int64) *tvlMockChain {
	return &tvlMockChain{
		MockChain: NewMockChain(chainID),
		balances:  make(map[string]*big.Int),
		errFor:    make(map[string]error),
	}
}

func (m *tvlMockChain) setBalance(token, holder string, bal *big.Int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.balances[token+"|"+holder] = new(big.Int).Set(bal)
}

func (m *tvlMockChain) setErr(token, holder string, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.errFor[token+"|"+holder] = err
}

func (m *tvlMockChain) Call(_ context.Context, to string, data []byte, _ *uint64) ([]byte, error) {
	if len(data) != 36 || hex.EncodeToString(data[:4]) != "70a08231" {
		return nil, errors.New("unexpected calldata")
	}
	holder := domain.MustNormalizeAddress("0x" + hex.EncodeToString(data[16:36]))
	key := strings.ToLower(to) + "|" + holder

	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls = append(m.calls, key)
	if err, ok := m.errFor[key]; ok {
		return nil, err
	}
	bal, ok := m.balances[key]
	if !ok {
		return make([]byte, 32), nil
	}
	out := make([]byte, 32)
	b := bal.Bytes()
	copy(out[32-len(b):], b)
	return out, nil
}

type tvlMemorySink struct {
	*store.MemoryStore
	mu       sync.Mutex
	tvl      map[string]decimal.Decimal
	dbPrices map[string]decimal.Decimal
	updates  int
}

func newTVLMemorySink() *tvlMemorySink {
	return &tvlMemorySink{
		MemoryStore: store.NewMemoryStore(),
		tvl:         make(map[string]decimal.Decimal),
		dbPrices:    make(map[string]decimal.Decimal),
	}
}

func (s *tvlMemorySink) UpdatePoolTVL(_ context.Context, _ int64, tvlByPool map[string]decimal.Decimal) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, v := range tvlByPool {
		s.tvl[k] = v
	}
	s.updates++
	return nil
}

func (s *tvlMemorySink) LatestTokenPrices(_ context.Context, _ int64) (map[string]decimal.Decimal, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[string]decimal.Decimal, len(s.dbPrices))
	for k, v := range s.dbPrices {
		out[k] = v
	}
	return out, nil
}

func TestRefreshPoolTVL_DecimalsPricesAndErrors(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	chainID := domain.ChainBase

	wethAddr := AddrFor(0x01)
	usdcAddr := AddrFor(0x02)
	cbbtcAddr := AddrFor(0x03)
	badTokAddr := AddrFor(0x04)

	poolWethUsdc := AddrFor(0xa1)
	poolCbbtcWeth := AddrFor(0xa2)
	poolFailing := AddrFor(0xa3)

	tokens := []domain.Token{
		{ChainID: chainID, Address: wethAddr, Symbol: "WETH", Decimals: 18, IsWETH: true},
		{ChainID: chainID, Address: usdcAddr, Symbol: "USDC", Decimals: 6, IsStable: true},
		{ChainID: chainID, Address: cbbtcAddr, Symbol: "cbBTC", Decimals: 8},
		{ChainID: chainID, Address: badTokAddr, Symbol: "BAD", Decimals: 18},
	}
	pools := []domain.Pool{
		{ChainID: chainID, Address: poolWethUsdc, Style: domain.PoolStyleUniV3, Token0: wethAddr, Token1: usdcAddr},
		{ChainID: chainID, Address: poolCbbtcWeth, Style: domain.PoolStyleUniV3, Token0: cbbtcAddr, Token1: wethAddr},
		{ChainID: chainID, Address: poolFailing, Style: domain.PoolStyleUniV2, Token0: badTokAddr, Token1: usdcAddr},
	}

	src := newTVLMockChain(chainID)
	// Pool 1: 10 WETH (1e19) @ $3000 ethUSD + 20,000 USDC (20000e6) @ $1 = $50,000
	weth10, _ := new(big.Int).SetString("10000000000000000000", 10)
	usdc20k := big.NewInt(20_000_000_000)
	src.setBalance(wethAddr, poolWethUsdc, weth10)
	src.setBalance(usdcAddr, poolWethUsdc, usdc20k)

	// Pool 2: 1.5 cbBTC (1.5e8) @ $90,000 (from DB) + 2 WETH (2e18) @ $3000 ethUSD = $141,000
	cbbtc15 := big.NewInt(150_000_000)
	weth2, _ := new(big.Int).SetString("2000000000000000000", 10)
	src.setBalance(cbbtcAddr, poolCbbtcWeth, cbbtc15)
	src.setBalance(wethAddr, poolCbbtcWeth, weth2)

	// Pool 3: RPC fails on badTokAddr -> should be skipped without breaking others
	src.setErr(badTokAddr, poolFailing, errors.New("rpc timeout"))

	sink := newTVLMemorySink()
	sink.dbPrices[cbbtcAddr] = decimal.RequireFromString("90000")

	pipe := NewPipeline(src, sink, NopLocker{}, zap.NewNop(), Config{ChainID: chainID}, tokens, pools)
	pipe.mu.Lock()
	pipe.ethUSD = decimal.RequireFromString("3000")
	pipe.ethUSDSource = "chainlink"
	pipe.mu.Unlock()

	if err := pipe.RefreshPoolTVL(ctx); err != nil {
		t.Fatalf("RefreshPoolTVL failed: %v", err)
	}

	sink.mu.Lock()
	defer sink.mu.Unlock()
	if got := sink.tvl[poolWethUsdc]; !got.Equal(decimal.RequireFromString("50000")) {
		t.Fatalf("poolWethUsdc TVL = %s, want 50000", got)
	}
	if got := sink.tvl[poolCbbtcWeth]; !got.Equal(decimal.RequireFromString("141000")) {
		t.Fatalf("poolCbbtcWeth TVL = %s, want 141000", got)
	}
	if _, ok := sink.tvl[poolFailing]; ok {
		t.Fatalf("expected failing pool to be skipped, got %s", sink.tvl[poolFailing])
	}
}

func TestRefreshPoolTVL_NilSource(t *testing.T) {
	t.Parallel()
	pipe := NewPipeline(nil, newTVLMemorySink(), NopLocker{}, zap.NewNop(), Config{ChainID: domain.ChainBase}, nil, nil)
	if err := pipe.RefreshPoolTVL(context.Background()); err != nil {
		t.Fatalf("expected nil error for nil ChainSource, got %v", err)
	}
}

func TestRunTVLLoop_StartupAndPeriodic(t *testing.T) {
	t.Parallel()
	chainID := domain.ChainBase
	wethAddr := AddrFor(0x01)
	usdcAddr := AddrFor(0x02)
	poolAddr := AddrFor(0xa1)

	src := newTVLMockChain(chainID)
	usdc1k := big.NewInt(1_000_000_000)
	src.setBalance(wethAddr, poolAddr, big.NewInt(0))
	src.setBalance(usdcAddr, poolAddr, usdc1k)

	sink := newTVLMemorySink()
	pipe := NewPipeline(src, sink, NopLocker{}, zap.NewNop(), Config{
		ChainID:            chainID,
		TVLStartupDelay:    5 * time.Millisecond,
		TVLRefreshInterval: 15 * time.Millisecond,
	}, []domain.Token{
		{ChainID: chainID, Address: wethAddr, Symbol: "WETH", Decimals: 18, IsWETH: true},
		{ChainID: chainID, Address: usdcAddr, Symbol: "USDC", Decimals: 6, IsStable: true},
	}, []domain.Pool{
		{ChainID: chainID, Address: poolAddr, Style: domain.PoolStyleUniV3, Token0: wethAddr, Token1: usdcAddr},
	})

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		pipe.runTVLLoop(ctx)
		close(done)
	}()

	deadline := time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(deadline) {
		sink.mu.Lock()
		n := sink.updates
		sink.mu.Unlock()
		if n >= 2 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	<-done

	sink.mu.Lock()
	defer sink.mu.Unlock()
	if sink.updates < 2 {
		t.Fatalf("expected >=2 TVL updates (startup + periodic), got %d", sink.updates)
	}
	if got := sink.tvl[poolAddr]; !got.Equal(decimal.RequireFromString("1000")) {
		t.Fatalf("pool TVL = %s, want 1000", got)
	}
}
