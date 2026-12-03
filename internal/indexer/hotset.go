package indexer

import (
	"github.com/hu00yan/chain-indexer/internal/domain"
	"github.com/hu00yan/chain-indexer/internal/hotset"
)

// RankHotset scores and ranks pools into TopN hot entries, keeping seedPools pinned.
// It returns both the ranked hotset entries (for Redis persistence) and the matching
// domain.Pool slice (for pipeline watchlist filtering).
func RankHotset(
	pools []domain.Pool,
	seedPools []domain.Pool,
	vol1h map[string]float64,
	vol24h map[string]float64,
	views map[string]float64,
	trials map[string]bool,
	topN int,
) ([]hotset.Entry, []domain.Pool) {
	if len(pools) == 0 {
		return nil, nil
	}
	pinned := make(map[string]bool, len(seedPools))
	for _, s := range seedPools {
		pinned[s.Address] = true
	}
	byAddr := make(map[string]domain.Pool, len(pools))
	entries := make([]hotset.Entry, 0, len(pools))
	for _, p := range pools {
		byAddr[p.Address] = p
		entries = append(entries, hotset.Entry{
			Pool:        p.Address,
			Volume1hUSD: vol1h[p.Address],
			VolumeUSD:   vol24h[p.Address],
			ViewCount:   views[p.Address],
			Pinned:      pinned[p.Address],
			Trial:       trials[p.Address],
		})
	}
	ranked := hotset.Rank(entries, topN)
	hotPools := make([]domain.Pool, 0, len(ranked))
	for _, e := range ranked {
		if p, ok := byAddr[e.Pool]; ok {
			hotPools = append(hotPools, p)
		}
	}
	return ranked, hotPools
}

// FilterHotPools filters pools to those present in hot.
func FilterHotPools(pools []domain.Pool, hot []hotset.Entry) []domain.Pool {
	if len(pools) == 0 || len(hot) == 0 {
		return nil
	}
	set := make(map[string]bool, len(hot))
	for _, e := range hot {
		set[e.Pool] = true
	}
	out := make([]domain.Pool, 0, len(hot))
	for _, p := range pools {
		if set[p.Address] {
			out = append(out, p)
		}
	}
	return out
}
