package hotset

import (
	"context"
	"testing"
)

func TestRankScoreVolumeDominatesViews(t *testing.T) {
	t.Parallel()
	lowVolViral := RankScore(100, 1_000_000)
	highVolQuiet := RankScore(50_000, 0)
	if highVolQuiet <= lowVolViral {
		t.Fatalf("volume should dominate: quiet=%f viral=%f", highVolQuiet, lowVolViral)
	}
}

func TestRankPinsAndTopN(t *testing.T) {
	t.Parallel()
	in := []Entry{
		{Pool: "0xaaa", VolumeUSD: 10},
		{Pool: "0xbbb", VolumeUSD: 1_000_000},
		{Pool: "0xccc", VolumeUSD: 5, Pinned: true},
		{Pool: "0xddd", VolumeUSD: 100},
	}
	got := Rank(in, 2)
	if len(got) != 2 {
		t.Fatalf("len=%d", len(got))
	}
	if got[0].Pool != "0xccc" {
		t.Fatalf("pin first got %s", got[0].Pool)
	}
	if got[1].Pool != "0xbbb" {
		t.Fatalf("top volume second got %s", got[1].Pool)
	}
	if !IsHot(got, "0xccc") || IsHot(got, "0xaaa") {
		t.Fatal("IsHot mismatch")
	}
}

func TestRankPinnedSeedsAndColdPromotion(t *testing.T) {
	t.Parallel()
	in := []Entry{
		{Pool: "0xseed1", VolumeUSD: 0, ViewCount: 0, Pinned: true},
		{Pool: "0xseed2", VolumeUSD: 10, ViewCount: 0, Pinned: true},
		{Pool: "0xcold1", VolumeUSD: 500, ViewCount: 2},
		{Pool: "0xcold2", VolumeUSD: 100, ViewCount: 1},
		{Pool: "0xviral", VolumeUSD: 15_000, ViewCount: 250},
	}
	got := Rank(in, 3)
	if len(got) != 3 {
		t.Fatalf("len=%d want 3", len(got))
	}
	if !IsHot(got, "0xseed1") || !IsHot(got, "0xseed2") {
		t.Fatalf("pinned seeds must never be evicted: %+v", got)
	}
	if !IsHot(got, "0xviral") {
		t.Fatalf("viral cold pool should be promoted: %+v", got)
	}
	if IsHot(got, "0xcold1") || IsHot(got, "0xcold2") {
		t.Fatalf("lower-ranked cold pools should be demoted: %+v", got)
	}
}

func TestGetViewsNilStore(t *testing.T) {
	t.Parallel()
	var s *Store
	views, err := s.GetViews(context.Background(), 8453, []string{"0xd0b53d9277642d899df5c87a3966a349a798f224"})
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if len(views) != 0 {
		t.Fatalf("expected empty map, got %v", views)
	}
}

func TestRank1hSurgeOvertakesStale24hAndTrialSlots(t *testing.T) {
	t.Parallel()
	in := []Entry{
		{Pool: "0xseed", Pinned: true},
		{Pool: "0xstale", Volume1hUSD: 0, VolumeUSD: 100_000},
		{Pool: "0xsurging", Volume1hUSD: 30_000, VolumeUSD: 30_000}, // 30k*4 + 30k = 150k > 100k
		{Pool: "0xtrial", Volume1hUSD: 0, VolumeUSD: 0, ViewCount: 1, Trial: true},
	}
	got := Rank(in, 3)
	if len(got) != 3 {
		t.Fatalf("len=%d want 3", len(got))
	}
	if !IsHot(got, "0xseed") || !IsHot(got, "0xtrial") || !IsHot(got, "0xsurging") {
		t.Fatalf("expected seed + trial + surging in top 3, got %+v", got)
	}
	if IsHot(got, "0xstale") {
		t.Fatalf("stale coin should be displaced by surging + trial, got %+v", got)
	}
}
