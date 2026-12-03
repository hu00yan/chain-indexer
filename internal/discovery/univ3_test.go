package discovery

import (
	"context"
	"encoding/hex"
	"math/big"
	"strings"
	"testing"

	"github.com/hu00yan/chain-indexer/internal/domain"
)

func TestDecodePoolCreated(t *testing.T) {
	token0 := "0x4200000000000000000000000000000000000006"
	token1 := "0x833589fcd6edb6e08f4c7c32d4f71b54bda02913"
	pool := "0xd0b53d9277642d899df5c87a3966a349a798f224"
	fee := uint64(500) // 0.05% → 5 bps

	lg := domain.RawLog{
		Topic0: TopicPoolCreated,
		Topic1: padAddr(token0),
		Topic2: padAddr(token1),
		Topic3: padUint(fee),
		Data:   "0x" + hex.EncodeToString(padInt24(10)) + hex.EncodeToString(padAddrBytes(pool)),
	}
	got, err := DecodePoolCreated(lg)
	if err != nil {
		t.Fatal(err)
	}
	if got.Address != domain.MustNormalizeAddress(pool) {
		t.Fatalf("pool=%s", got.Address)
	}
	if got.Token0 != domain.MustNormalizeAddress(token0) {
		t.Fatalf("token0=%s", got.Token0)
	}
	if got.Token1 != domain.MustNormalizeAddress(token1) {
		t.Fatalf("token1=%s", got.Token1)
	}
	if got.FeeBps != 5 {
		t.Fatalf("fee_bps=%d", got.FeeBps)
	}
	if got.Style != domain.PoolStyleUniV3 {
		t.Fatalf("style=%s", got.Style)
	}
}

func TestDecodeABIString(t *testing.T) {
	// ABI dynamic "USDC"
	raw := make([]byte, 96)
	raw[31] = 32 // offset
	raw[63] = 4  // length
	copy(raw[64:], []byte("USDC"))
	s, ok := decodeABIString(raw)
	if !ok || s != "USDC" {
		t.Fatalf("got %q ok=%v", s, ok)
	}

	// bytes32 "WETH"
	b32 := make([]byte, 32)
	copy(b32, []byte("WETH"))
	s, ok = decodeABIString(b32)
	if !ok || s != "WETH" {
		t.Fatalf("bytes32 got %q ok=%v", s, ok)
	}
}

func padAddr(a string) string {
	a = strings.TrimPrefix(strings.ToLower(a), "0x")
	return "0x" + strings.Repeat("0", 24) + a
}

func padAddrBytes(a string) []byte {
	a = strings.TrimPrefix(strings.ToLower(a), "0x")
	b, _ := hex.DecodeString(strings.Repeat("0", 24) + a)
	return b
}

func padUint(v uint64) string {
	b := new(big.Int).SetUint64(v).FillBytes(make([]byte, 32))
	return "0x" + hex.EncodeToString(b)
}

func padInt24(v int64) []byte {
	out := make([]byte, 32)
	n := big.NewInt(v)
	if v < 0 {
		// two's complement int256
		max := new(big.Int).Lsh(big.NewInt(1), 256)
		n.Add(n, max)
	}
	raw := n.Bytes()
	copy(out[32-len(raw):], raw)
	return out
}

type fakeLookupRPC struct {
	prof     domain.EvmChainProfile
	poolAddr string
}

func (f *fakeLookupRPC) Profile() domain.EvmChainProfile { return f.prof }
func (f *fakeLookupRPC) BlockNumber(context.Context) (uint64, error) {
	return 1000, nil
}
func (f *fakeLookupRPC) GetLogs(context.Context, uint64, uint64, []string, [][]string) ([]domain.RawLog, error) {
	return nil, nil
}
func (f *fakeLookupRPC) Call(_ context.Context, to string, data []byte, _ *uint64) ([]byte, error) {
	sel := hex.EncodeToString(data[:4])
	switch sel {
	case "95d89b41": // symbol()
		b32 := make([]byte, 32)
		copy(b32, "MEME")
		return b32, nil
	case "313ce567": // decimals()
		return new(big.Int).SetUint64(18).FillBytes(make([]byte, 32)), nil
	case "1698ee82": // getPool(tokenA,tokenB,fee) -> only return pool for fee=3000
		if data[4+64+29] == 0 && data[4+64+30] == 0x0b && data[4+64+31] == 0xb8 {
			return padAddrBytes(f.poolAddr), nil
		}
		return make([]byte, 32), nil
	case "1a686502": // liquidity()
		if strings.EqualFold(to, f.poolAddr) {
			return new(big.Int).SetUint64(500000).FillBytes(make([]byte, 32)), nil
		}
	}
	return make([]byte, 32), nil
}

type fakeLookupStore struct {
	tokens []domain.Token
	pools  []domain.Pool
}

func (s *fakeLookupStore) UpsertTokens(_ context.Context, toks []domain.Token) error {
	s.tokens = append(s.tokens, toks...)
	return nil
}
func (s *fakeLookupStore) UpsertPools(_ context.Context, pools []domain.Pool) error {
	s.pools = append(s.pools, pools...)
	return nil
}

func TestLookupToken(t *testing.T) {
	t.Parallel()
	prof, _ := domain.Profile(domain.ChainBase)
	poolAddr := "0x1111111111111111111111111111111111111111"
	tokAddr := "0x2222222222222222222222222222222222222222"
	st := &fakeLookupStore{}
	d := New(&fakeLookupRPC{prof: prof, poolAddr: poolAddr}, st, Config{})

	tok, pool, err := d.LookupToken(context.Background(), tokAddr)
	if err != nil {
		t.Fatalf("LookupToken err: %v", err)
	}
	if tok.Symbol != "MEME" || pool.Address != poolAddr || pool.FeeBps != 30 {
		t.Fatalf("unexpected result: tok=%+v pool=%+v", tok, pool)
	}
	if len(st.tokens) != 1 || len(st.pools) != 1 {
		t.Fatalf("expected persisted token & pool, got %d/%d", len(st.tokens), len(st.pools))
	}
}
