package oracle

import (
	"context"
	"encoding/hex"
	"fmt"
	"math/big"
	"testing"
	"time"

	"github.com/hu00yan/chain-indexer/internal/domain"
	"github.com/shopspring/decimal"
)

type stubSrc struct {
	profile domain.EvmChainProfile
	answer  *big.Int
	updated int64
	dec     uint8
}

func (s *stubSrc) Profile() domain.EvmChainProfile { return s.profile }
func (s *stubSrc) Close() error                    { return nil }
func (s *stubSrc) BlockNumber(context.Context) (uint64, error) {
	return 1, nil
}
func (s *stubSrc) HeaderByNumber(context.Context, uint64) (*domain.SyncBlock, error) {
	return nil, nil
}
func (s *stubSrc) GetLogs(context.Context, uint64, uint64, []string, [][]string) ([]domain.RawLog, error) {
	return nil, nil
}
func (s *stubSrc) Call(_ context.Context, _ string, data []byte, _ *uint64) ([]byte, error) {
	sel := hex.EncodeToString(data)
	word := func(v *big.Int) []byte {
		b := make([]byte, 32)
		raw := v.Bytes()
		copy(b[32-len(raw):], raw)
		return b
	}
	switch sel {
	case "313ce567": // decimals
		return word(big.NewInt(int64(s.dec))), nil
	case "feaf968c": // latestRoundData
		out := append([]byte{}, word(big.NewInt(1))...)
		out = append(out, word(s.answer)...)
		out = append(out, word(big.NewInt(s.updated))...)
		out = append(out, word(big.NewInt(s.updated))...)
		out = append(out, word(big.NewInt(1))...)
		return out, nil
	default:
		return nil, fmt.Errorf("unexpected selector %s", sel)
	}
}

func TestChainlinkEthUSD(t *testing.T) {
	t.Parallel()
	feed := domain.MustNormalizeAddress("0x71041dddad3595F9CEd3DcCFBe3D1F4b0a16Bb70")
	src := &stubSrc{
		profile: domain.EvmChainProfile{
			ChainID:         domain.ChainBase,
			WETHAddress:     domain.MustNormalizeAddress("0x4200000000000000000000000000000000000006"),
			ChainlinkETHUSD: feed,
		},
		answer:  new(big.Int).Mul(big.NewInt(2500), big.NewInt(1e8)),
		updated: time.Now().UTC().Unix(),
		dec:     8,
	}
	orc := NewChainlinkETHUSD(src)
	if orc == nil {
		t.Fatal("expected oracle")
	}
	got, err := orc.EthUSD(context.Background(), 0)
	if err != nil {
		t.Fatal(err)
	}
	want := decimal.RequireFromString("2500")
	if !got.Equal(want) {
		t.Fatalf("got %s want %s", got, want)
	}
}

func TestNewNilWithoutFeed(t *testing.T) {
	t.Parallel()
	src := &stubSrc{profile: domain.EvmChainProfile{ChainID: domain.ChainBSC}}
	if NewChainlinkETHUSD(src) != nil {
		t.Fatal("expected nil oracle")
	}
}
