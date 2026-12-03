package indexer

import (
	"fmt"
	"testing"

	"github.com/hu00yan/chain-indexer/internal/domain"
	"github.com/hu00yan/chain-indexer/internal/hotset"
)

func TestRankHotsetPinsAndPromotion(t *testing.T) {
	t.Parallel()
	seeds := domain.BaseMainnetPools()
	cold1 := domain.Pool{ChainID: domain.ChainBase, Address: fmt.Sprintf("0x%040x", 101)}
	cold2 := domain.Pool{ChainID: domain.ChainBase, Address: fmt.Sprintf("0x%040x", 102)}
	viral := domain.Pool{ChainID: domain.ChainBase, Address: fmt.Sprintf("0x%040x", 103)}

	all := append(append([]domain.Pool{}, seeds...), cold1, cold2, viral)
	vol1h := map[string]float64{
		viral.Address: 10_000,
	}
	vol24h := map[string]float64{
		cold1.Address: 50,
		cold2.Address: 100,
		viral.Address: 25_000,
	}
	views := map[string]float64{
		viral.Address: 40,
	}

	topN := len(seeds) + 1
	ranked, hotPools := RankHotset(all, seeds, vol1h, vol24h, views, nil, topN)
	if len(ranked) != topN || len(hotPools) != topN {
		t.Fatalf("got ranked=%d hotPools=%d want %d", len(ranked), len(hotPools), topN)
	}
	for _, s := range seeds {
		if !hotset.IsHot(ranked, s.Address) {
			t.Fatalf("seed pool %s evicted", s.Address)
		}
	}
	if !hotset.IsHot(ranked, viral.Address) {
		t.Fatalf("viral pool %s should be promoted", viral.Address)
	}
	if hotset.IsHot(ranked, cold1.Address) || hotset.IsHot(ranked, cold2.Address) {
		t.Fatalf("low-ranked cold pools should be demoted")
	}
}

func TestFilterHotPools(t *testing.T) {
	t.Parallel()
	p1 := domain.Pool{Address: "0x0000000000000000000000000000000000000001"}
	p2 := domain.Pool{Address: "0x0000000000000000000000000000000000000002"}
	filtered := FilterHotPools([]domain.Pool{p1, p2}, []hotset.Entry{{Pool: p2.Address}})
	if len(filtered) != 1 || filtered[0].Address != p2.Address {
		t.Fatalf("got %+v want [%s]", filtered, p2.Address)
	}
	if empty := FilterHotPools([]domain.Pool{p1, p2}, nil); len(empty) != 0 {
		t.Fatalf("expected empty for nil hotset, got %+v", empty)
	}
}
