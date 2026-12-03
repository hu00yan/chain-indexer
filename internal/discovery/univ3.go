// Package discovery finds new Uniswap V3 pools via Factory PoolCreated logs
// and upserts them (plus token metadata) into the watchlist tables.
package discovery

import (
	"context"
	"encoding/hex"
	"fmt"
	"math/big"
	"strings"
	"unicode/utf8"

	"github.com/hu00yan/chain-indexer/internal/domain"
)

// Base Uniswap V3 Factory (canonical deployment on Base Mainnet).
const BaseUniV3Factory = "0x33128a8fc17869897dce68ed026d694621f6fdfd"

// TopicPoolCreated = keccak256("PoolCreated(address,address,uint24,int24,address)")
const TopicPoolCreated = "0x783cca1c0412dd0d695e784568c96da2e9c22ff989357a2e8b1d9b2b4e6b7118"

var (
	selLiquidity = mustSel("1a686502") // liquidity()
	selSymbol    = mustSel("95d89b41") // symbol()
	selDecimals  = mustSel("313ce567") // decimals()
	selName      = mustSel("06fdde03") // name()
	selGetPool   = mustSel("1698ee82") // getPool(address,address,uint24)
)

func mustSel(h string) []byte {
	b, err := hex.DecodeString(h)
	if err != nil {
		panic(err)
	}
	return b
}

// ChainRPC is the minimal RPC surface discovery needs.
type ChainRPC interface {
	Profile() domain.EvmChainProfile
	BlockNumber(ctx context.Context) (uint64, error)
	GetLogs(ctx context.Context, from, to uint64, addresses []string, topics [][]string) ([]domain.RawLog, error)
	Call(ctx context.Context, to string, data []byte, blockNumber *uint64) ([]byte, error)
}

// Store persists discovered tokens and pools.
type Store interface {
	UpsertTokens(ctx context.Context, tokens []domain.Token) error
	UpsertPools(ctx context.Context, pools []domain.Pool) error
}

// Config controls a discovery pass.
type Config struct {
	Factory       string // defaults to BaseUniV3Factory
	WindowBlocks  uint64 // lookback from tip (or From/To if set)
	FromBlock     uint64
	ToBlock       uint64
	RequireQuote  bool // if true, keep only pools with WETH or USDC
	RequireLiq    bool // if true, skip pools with liquidity()==0
	MaxCandidates int  // soft cap after filters (0 = unlimited)
}

// Result summarizes one discovery run.
type Result struct {
	FromBlock   uint64
	ToBlock     uint64
	RawEvents   int
	Candidates  []domain.Pool
	Tokens      []domain.Token
	SkippedZero int
	SkippedFilt int
}

// Discoverer ingests PoolCreated events and expands the DB watchlist.
type Discoverer struct {
	rpc   ChainRPC
	store Store
	cfg   Config
}

func New(rpc ChainRPC, store Store, cfg Config) *Discoverer {
	if cfg.Factory == "" {
		cfg.Factory = BaseUniV3Factory
	}
	cfg.Factory = domain.MustNormalizeAddress(cfg.Factory)
	if cfg.WindowBlocks == 0 && cfg.FromBlock == 0 {
		cfg.WindowBlocks = 5000
	}
	return &Discoverer{rpc: rpc, store: store, cfg: cfg}
}

// Run scans Factory PoolCreated logs, filters, fetches ERC-20 metadata, upserts.
func (d *Discoverer) Run(ctx context.Context) (Result, error) {
	profile := d.rpc.Profile()
	from, to, err := d.resolveWindow(ctx)
	if err != nil {
		return Result{}, err
	}
	res := Result{FromBlock: from, ToBlock: to}

	logs, err := d.rpc.GetLogs(ctx, from, to, []string{d.cfg.Factory}, [][]string{{TopicPoolCreated}})
	if err != nil {
		return res, err
	}
	res.RawEvents = len(logs)

	weth := profile.WETHAddress
	usdc := profile.USDCAddress
	seenTok := map[string]domain.Token{}
	seenPool := map[string]domain.Pool{}

	for _, lg := range logs {
		cand, err := DecodePoolCreated(lg)
		if err != nil {
			res.SkippedFilt++
			continue
		}
		cand.ChainID = profile.ChainID
		cand.Style = domain.PoolStyleUniV3

		if d.cfg.RequireQuote {
			if cand.Token0 != weth && cand.Token1 != weth && cand.Token0 != usdc && cand.Token1 != usdc {
				res.SkippedFilt++
				continue
			}
		}
		if d.cfg.RequireLiq {
			liq, err := d.poolLiquidity(ctx, cand.Address)
			if err != nil || liq.Sign() == 0 {
				res.SkippedZero++
				continue
			}
		}

		if _, ok := seenPool[cand.Address]; ok {
			continue
		}
		seenPool[cand.Address] = cand
		res.Candidates = append(res.Candidates, cand)

		for _, addr := range []string{cand.Token0, cand.Token1} {
			if _, ok := seenTok[addr]; ok {
				continue
			}
			tok, err := d.fetchToken(ctx, profile.ChainID, addr, weth, usdc)
			if err != nil {
				// Still register a stub so the pool FK side can be listed.
				tok = domain.Token{
					ChainID: profile.ChainID, Address: addr,
					Symbol: shortSym(addr), Name: "Unknown", Decimals: 18,
					IsWETH: addr == weth, IsStable: addr == usdc,
				}
			}
			seenTok[addr] = tok
		}

		if d.cfg.MaxCandidates > 0 && len(res.Candidates) >= d.cfg.MaxCandidates {
			break
		}
	}

	for _, t := range seenTok {
		res.Tokens = append(res.Tokens, t)
	}
	// Refresh labels with fetched symbols where available.
	for i := range res.Candidates {
		p := &res.Candidates[i]
		s0, s1 := shortSym(p.Token0), shortSym(p.Token1)
		if t, ok := seenTok[p.Token0]; ok && t.Symbol != "" {
			s0 = t.Symbol
		}
		if t, ok := seenTok[p.Token1]; ok && t.Symbol != "" {
			s1 = t.Symbol
		}
		p.Label = fmt.Sprintf("Uniswap V3 %s/%s %s", s0, s1, feeLabel(p.FeeBps))
	}

	if d.store != nil {
		if err := d.store.UpsertTokens(ctx, res.Tokens); err != nil {
			return res, fmt.Errorf("upsert tokens: %w", err)
		}
		if err := d.store.UpsertPools(ctx, res.Candidates); err != nil {
			return res, fmt.Errorf("upsert pools: %w", err)
		}
	}
	return res, nil
}

func (d *Discoverer) resolveWindow(ctx context.Context) (uint64, uint64, error) {
	if d.cfg.FromBlock > 0 && d.cfg.ToBlock >= d.cfg.FromBlock {
		return d.cfg.FromBlock, d.cfg.ToBlock, nil
	}
	tip, err := d.rpc.BlockNumber(ctx)
	if err != nil {
		return 0, 0, err
	}
	from := uint64(0)
	if tip > d.cfg.WindowBlocks {
		from = tip - d.cfg.WindowBlocks + 1
	}
	return from, tip, nil
}

func (d *Discoverer) poolLiquidity(ctx context.Context, pool string) (*big.Int, error) {
	raw, err := d.rpc.Call(ctx, pool, selLiquidity, nil)
	if err != nil {
		return nil, err
	}
	if len(raw) < 32 {
		return big.NewInt(0), nil
	}
	return new(big.Int).SetBytes(raw[len(raw)-32:]), nil
}

func (d *Discoverer) fetchToken(ctx context.Context, chainID int64, addr, weth, usdc string) (domain.Token, error) {
	tok := domain.Token{
		ChainID: chainID, Address: addr,
		IsWETH: addr == weth, IsStable: addr == usdc,
		Decimals: 18, Symbol: shortSym(addr), Name: shortSym(addr),
	}
	if raw, err := d.rpc.Call(ctx, addr, selDecimals, nil); err == nil && len(raw) >= 32 {
		dec := new(big.Int).SetBytes(raw[len(raw)-32:]).Uint64()
		if dec <= 77 {
			tok.Decimals = uint8(dec)
		}
	}
	if raw, err := d.rpc.Call(ctx, addr, selSymbol, nil); err == nil {
		if s, ok := decodeABIString(raw); ok && s != "" {
			tok.Symbol = sanitizeMeta(s, 32)
		}
	}
	if raw, err := d.rpc.Call(ctx, addr, selName, nil); err == nil {
		if s, ok := decodeABIString(raw); ok && s != "" {
			tok.Name = sanitizeMeta(s, 64)
		}
	}
	return tok, nil
}

// LookupToken resolves an arbitrary ERC-20 address on-chain, picks the most liquid
// Uniswap V3 WETH/USDC pool via Factory.getPool, and persists both into the watchlist.
func (d *Discoverer) LookupToken(ctx context.Context, tokenAddr string) (domain.Token, domain.Pool, error) {
	normToken, err := domain.NormalizeAddress(tokenAddr)
	if err != nil {
		return domain.Token{}, domain.Pool{}, err
	}
	prof := d.rpc.Profile()
	weth := strings.ToLower(prof.WETHAddress)
	usdc := strings.ToLower(prof.USDCAddress)
	if normToken == weth || normToken == usdc {
		return domain.Token{}, domain.Pool{}, fmt.Errorf("base quote token %s is already in core watchlist", normToken)
	}

	tok, err := d.fetchToken(ctx, prof.ChainID, normToken, weth, usdc)
	if err != nil {
		return domain.Token{}, domain.Pool{}, err
	}

	quotes := []struct {
		addr string
		sym  string
	}{
		{weth, "WETH"},
		{usdc, "USDC"},
	}
	fees := []uint32{500, 3000, 10000, 100}

	var bestPool domain.Pool
	bestLiq := big.NewInt(0)
	for _, q := range quotes {
		if q.addr == "" {
			continue
		}
		for _, fee := range fees {
			poolAddr, err := d.getUniV3Pool(ctx, normToken, q.addr, fee)
			if err != nil || poolAddr == "" {
				continue
			}
			liq, err := d.poolLiquidity(ctx, poolAddr)
			if err != nil || liq == nil || liq.Sign() <= 0 {
				continue
			}
			if liq.Cmp(bestLiq) > 0 {
				bestLiq = liq
				t0, t1 := normToken, q.addr
				l0, l1 := tok.Symbol, q.sym
				if t1 < t0 {
					t0, t1 = t1, t0
					l0, l1 = l1, l0
				}
				feeBps := int(fee / 100)
				if feeBps <= 0 {
					feeBps = 1
				}
				bestPool = domain.Pool{
					ChainID: prof.ChainID,
					Address: poolAddr,
					Style:   domain.PoolStyleUniV3,
					Token0:  t0,
					Token1:  t1,
					FeeBps:  feeBps,
					Label:   fmt.Sprintf("Uniswap V3 %s/%s %s", l0, l1, feeLabel(feeBps)),
				}
			}
		}
	}
	if bestPool.Address == "" {
		return domain.Token{}, domain.Pool{}, fmt.Errorf("no active UniV3 WETH/USDC pool found for %s", normToken)
	}

	if d.store != nil {
		if err := d.store.UpsertTokens(ctx, []domain.Token{tok}); err != nil {
			return domain.Token{}, domain.Pool{}, fmt.Errorf("upsert token: %w", err)
		}
		if err := d.store.UpsertPools(ctx, []domain.Pool{bestPool}); err != nil {
			return domain.Token{}, domain.Pool{}, fmt.Errorf("upsert pool: %w", err)
		}
	}
	return tok, bestPool, nil
}

func (d *Discoverer) getUniV3Pool(ctx context.Context, tokenA, tokenB string, fee uint32) (string, error) {
	aBytes, err := hex.DecodeString(strings.TrimPrefix(tokenA, "0x"))
	if err != nil || len(aBytes) != 20 {
		return "", fmt.Errorf("bad tokenA")
	}
	bBytes, err := hex.DecodeString(strings.TrimPrefix(tokenB, "0x"))
	if err != nil || len(bBytes) != 20 {
		return "", fmt.Errorf("bad tokenB")
	}
	calldata := make([]byte, 4+32*3)
	copy(calldata[0:4], selGetPool)
	copy(calldata[4+12:4+32], aBytes)
	copy(calldata[4+32+12:4+64], bBytes)
	calldata[4+64+29] = byte(fee >> 16)
	calldata[4+64+30] = byte(fee >> 8)
	calldata[4+64+31] = byte(fee)

	raw, err := d.rpc.Call(ctx, d.cfg.Factory, calldata, nil)
	if err != nil || len(raw) < 32 {
		return "", err
	}
	addrHex := "0x" + hex.EncodeToString(raw[len(raw)-20:])
	if addrHex == "0x0000000000000000000000000000000000000000" {
		return "", nil
	}
	return domain.NormalizeAddress(addrHex)
}

// DecodePoolCreated parses a Uniswap V3 Factory PoolCreated log into a Pool.
// topics: [topic0, token0, token1, fee]; data: tickSpacing (int24) + pool (address).
func DecodePoolCreated(lg domain.RawLog) (domain.Pool, error) {
	if !strings.EqualFold(lg.Topic0, TopicPoolCreated) {
		return domain.Pool{}, fmt.Errorf("unexpected topic0")
	}
	if lg.Topic1 == "" || lg.Topic2 == "" || lg.Topic3 == "" {
		return domain.Pool{}, fmt.Errorf("missing indexed topics")
	}
	token0, err := addressFromTopic(lg.Topic1)
	if err != nil {
		return domain.Pool{}, err
	}
	token1, err := addressFromTopic(lg.Topic2)
	if err != nil {
		return domain.Pool{}, err
	}
	feeRaw, err := uintFromTopic(lg.Topic3)
	if err != nil {
		return domain.Pool{}, err
	}
	data, err := hex.DecodeString(strings.TrimPrefix(strings.ToLower(lg.Data), "0x"))
	if err != nil || len(data) < 64 {
		return domain.Pool{}, fmt.Errorf("short PoolCreated data")
	}
	pool, err := domain.NormalizeAddress("0x" + hex.EncodeToString(data[44:64]))
	if err != nil {
		return domain.Pool{}, err
	}
	// Uniswap fee is hundredths of a bip (1e-6). fee_bps = fee / 100.
	feeBps := int(feeRaw / 100)
	label := fmt.Sprintf("Uniswap V3 %s/%s %s", shortSym(token0), shortSym(token1), feeLabel(feeBps))
	return domain.Pool{
		Address: pool,
		Token0:  token0,
		Token1:  token1,
		FeeBps:  feeBps,
		Style:   domain.PoolStyleUniV3,
		Label:   label,
	}, nil
}

func addressFromTopic(topic string) (string, error) {
	b, err := hex.DecodeString(strings.TrimPrefix(strings.ToLower(topic), "0x"))
	if err != nil {
		return "", err
	}
	if len(b) != 32 {
		return "", fmt.Errorf("topic len %d", len(b))
	}
	return domain.NormalizeAddress("0x" + hex.EncodeToString(b[12:]))
}

func uintFromTopic(topic string) (uint64, error) {
	b, err := hex.DecodeString(strings.TrimPrefix(strings.ToLower(topic), "0x"))
	if err != nil {
		return 0, err
	}
	if len(b) != 32 {
		return 0, fmt.Errorf("topic len %d", len(b))
	}
	return new(big.Int).SetBytes(b).Uint64(), nil
}

// decodeABIString handles dynamic ABI string and legacy bytes32 symbol encodings.
func decodeABIString(raw []byte) (string, bool) {
	if len(raw) == 0 {
		return "", false
	}
	// Dynamic string: offset(32) + length(32) + bytes
	if len(raw) >= 64 {
		offset := new(big.Int).SetBytes(raw[0:32]).Uint64()
		if offset == 32 && len(raw) >= 64 {
			n := new(big.Int).SetBytes(raw[32:64]).Uint64()
			if n > 0 && 64+int(n) <= len(raw) {
				s := string(raw[64 : 64+n])
				if utf8.ValidString(s) {
					return strings.TrimRight(s, "\x00"), true
				}
			}
		}
	}
	// bytes32 fallback (older ERC-20)
	if len(raw) >= 32 {
		s := strings.TrimRight(string(raw[:32]), "\x00")
		if s != "" && utf8.ValidString(s) {
			return s, true
		}
	}
	return "", false
}

func sanitizeMeta(s string, max int) string {
	s = strings.TrimSpace(s)
	s = strings.Map(func(r rune) rune {
		if r < 32 || r == 127 {
			return -1
		}
		return r
	}, s)
	if max > 0 && len(s) > max {
		s = s[:max]
	}
	if s == "" {
		return "?"
	}
	return s
}

func shortSym(addr string) string {
	a := strings.TrimPrefix(strings.ToLower(addr), "0x")
	if len(a) < 6 {
		return "TOK"
	}
	return strings.ToUpper(a[:4])
}

func feeLabel(bps int) string {
	if bps%100 == 0 {
		return fmt.Sprintf("%d%%", bps/100)
	}
	return fmt.Sprintf("%.2f%%", float64(bps)/100.0)
}
