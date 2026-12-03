// Package hotset ranks pools for push vs pull (hot vs cold) indexing.
//
// Redis layout (compact):
//
//	ZSET  hs:{chainID}          member = 20-byte pool address, score = RankScore
//	STRING hs:{chainID}:views:{pool20}  view counter (optional, short TTL)
//
// Cap the ZSET with ZREMRANGEBYRANK so only TopN stay hot. No bloom filter:
// at ≤10k members a ZSET + singleflight is enough; bloom is for much larger
// negative-cache / penetration scenarios.
package hotset

import (
	"math"
	"sort"
)

// DefaultTopN is the hard push-budget (hot slots).
const DefaultTopN = 50

// DefaultTrialSlots reserves up to 5 slots for newly warmed cold pools
// so they can be indexed for a short trial window to prove real on-chain volume.
const DefaultTrialSlots = 5

// Weights for RankScore. Short-window (1h) volume reacts quickly to sudden surges.
const (
	Volume1hWeight  = 4.0
	Volume24hWeight = 1.0
	ViewWeight      = 0.20
)

// Entry is one pool's ranking inputs.
type Entry struct {
	Pool        string  // 0x-normalized
	Volume1hUSD float64 // last 1h swap volume (fast reaction to sudden surges)
	VolumeUSD   float64 // recent 24h swap volume
	ViewCount   float64 // API opens in the same window
	Pinned      bool    // never evict (core watchlist)
	Trial       bool    // newly warmed cold pool in short trial window
	Score       float64 // filled by Rank
}

// RankScore computes recency-weighted score:
// vol1h * 4.0 + vol24h * 1.0 + log1p(views) * 200.
func RankScore(volumeUSD, views float64) float64 {
	return RankScoreWithRecency(0, volumeUSD, views)
}

// RankScoreWithRecency weights 1h volume 4x over 24h volume so sudden viral
// surges overtake stale coins, while log1p(views) prevents click-spam takeover.
func RankScoreWithRecency(vol1hUSD, vol24hUSD, views float64) float64 {
	if vol1hUSD < 0 {
		vol1hUSD = 0
	}
	if vol24hUSD < 0 {
		vol24hUSD = 0
	}
	if views < 0 {
		views = 0
	}
	return vol1hUSD*Volume1hWeight + vol24hUSD*Volume24hWeight + math.Log1p(views)*ViewWeight*1000
}

// Rank sorts entries into up to topN hot slots:
// 1) Pinned core pools (always kept)
// 2) Up to DefaultTrialSlots newly-warmed cold pools (cold-start grace)
// 3) Remaining slots filled by highest recency-weighted Score
func Rank(entries []Entry, topN int) []Entry {
	if topN <= 0 {
		topN = DefaultTopN
	}
	out := make([]Entry, len(entries))
	copy(out, entries)
	for i := range out {
		if out[i].Score == 0 {
			out[i].Score = RankScoreWithRecency(out[i].Volume1hUSD, out[i].VolumeUSD, out[i].ViewCount)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Pinned != out[j].Pinned {
			return out[i].Pinned
		}
		return out[i].Score > out[j].Score
	})

	if len(out) <= topN {
		return out
	}

	// Reserve up to DefaultTrialSlots for non-pinned Trial pools that would
	// otherwise fall outside topN due to zero historical volume.
	result := make([]Entry, 0, topN)
	used := make([]bool, len(out))
	for i, e := range out {
		if e.Pinned && len(result) < topN {
			result = append(result, e)
			used[i] = true
		}
	}
	trialAdded := 0
	for i, e := range out {
		if !used[i] && e.Trial && trialAdded < DefaultTrialSlots && len(result) < topN {
			result = append(result, e)
			used[i] = true
			trialAdded++
		}
	}
	for i, e := range out {
		if !used[i] && len(result) < topN {
			result = append(result, e)
			used[i] = true
		}
	}
	return result
}

// IsHot reports whether pool is in the hot set.
func IsHot(hot []Entry, pool string) bool {
	for _, e := range hot {
		if e.Pool == pool {
			return true
		}
	}
	return false
}
