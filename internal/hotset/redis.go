package hotset

import (
	"context"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

// Store persists the hot ZSET in Redis with binary pool members (20 bytes).
type Store struct {
	rdb *redis.Client
	ttl time.Duration
}

func NewStore(rdb *redis.Client, ttl time.Duration) *Store {
	if ttl <= 0 {
		ttl = 10 * time.Minute
	}
	return &Store{rdb: rdb, ttl: ttl}
}

func zkey(chainID int64) string { return fmt.Sprintf("hs:%d", chainID) }

func poolMember(pool string) (string, error) {
	h := strings.TrimPrefix(strings.ToLower(pool), "0x")
	b, err := hex.DecodeString(h)
	if err != nil || len(b) != 20 {
		return "", fmt.Errorf("hotset: bad pool %q", pool)
	}
	return string(b), nil
}

func memberPool(m string) string {
	return "0x" + hex.EncodeToString([]byte(m))
}

// ReplaceHot writes TopN scores atomically (pipeline: DEL + ZADD + EXPIRE).
func (s *Store) ReplaceHot(ctx context.Context, chainID int64, hot []Entry) error {
	key := zkey(chainID)
	pipe := s.rdb.Pipeline()
	pipe.Del(ctx, key)
	if len(hot) > 0 {
		zs := make([]redis.Z, 0, len(hot))
		for _, e := range hot {
			m, err := poolMember(e.Pool)
			if err != nil {
				return err
			}
			zs = append(zs, redis.Z{Score: e.Score, Member: m})
		}
		pipe.ZAdd(ctx, key, zs...)
	}
	pipe.Expire(ctx, key, s.ttl)
	_, err := pipe.Exec(ctx)
	return err
}

// ListHot returns pools in the ZSET ordered by score descending.
func (s *Store) ListHot(ctx context.Context, chainID int64) ([]Entry, error) {
	vals, err := s.rdb.ZRevRangeWithScores(ctx, zkey(chainID), 0, -1).Result()
	if err != nil {
		return nil, err
	}
	out := make([]Entry, 0, len(vals))
	for _, z := range vals {
		m, _ := z.Member.(string)
		out = append(out, Entry{Pool: memberPool(m), Score: z.Score})
	}
	return out, nil
}

// MarkTrial marks a newly warmed cold pool as eligible for a short trial window.
func (s *Store) MarkTrial(ctx context.Context, chainID int64, pool string, ttl time.Duration) error {
	if s == nil || s.rdb == nil {
		return nil
	}
	if ttl <= 0 {
		ttl = 30 * time.Minute
	}
	m, err := poolMember(pool)
	if err != nil {
		return err
	}
	key := fmt.Sprintf("hs:%d:t:%s", chainID, m)
	return s.rdb.Set(ctx, key, "1", ttl).Err()
}

// GetTrials returns the set of pools currently in an active cold-start trial window.
func (s *Store) GetTrials(ctx context.Context, chainID int64, pools []string) (map[string]bool, error) {
	out := make(map[string]bool, len(pools))
	if s == nil || s.rdb == nil || len(pools) == 0 {
		return out, nil
	}
	pipe := s.rdb.Pipeline()
	cmds := make([]*redis.IntCmd, 0, len(pools))
	addrs := make([]string, 0, len(pools))
	for _, p := range pools {
		m, err := poolMember(p)
		if err != nil {
			continue
		}
		key := fmt.Sprintf("hs:%d:t:%s", chainID, m)
		cmds = append(cmds, pipe.Exists(ctx, key))
		addrs = append(addrs, p)
	}
	if len(cmds) == 0 {
		return out, nil
	}
	if _, err := pipe.Exec(ctx); err != nil {
		return out, err
	}
	for i, cmd := range cmds {
		if n, err := cmd.Result(); err == nil && n > 0 {
			out[addrs[i]] = true
		}
	}
	return out, nil
}

// IncrView bumps a soft view counter (STRING, not in the ZSET payload).
func (s *Store) IncrView(ctx context.Context, chainID int64, pool string) error {
	m, err := poolMember(pool)
	if err != nil {
		return err
	}
	key := fmt.Sprintf("hs:%d:v:%s", chainID, m)
	pipe := s.rdb.Pipeline()
	pipe.Incr(ctx, key)
	pipe.Expire(ctx, key, 24*time.Hour)
	_, err = pipe.Exec(ctx)
	return err
}

// GetViews reads soft view counters for the given pools using a single Redis pipeline.
func (s *Store) GetViews(ctx context.Context, chainID int64, pools []string) (map[string]float64, error) {
	out := make(map[string]float64)
	if s == nil || s.rdb == nil || len(pools) == 0 {
		return out, nil
	}
	type item struct {
		pool string
		cmd  *redis.StringCmd
	}
	pipe := s.rdb.Pipeline()
	items := make([]item, 0, len(pools))
	for _, p := range pools {
		m, err := poolMember(p)
		if err != nil {
			continue
		}
		key := fmt.Sprintf("hs:%d:v:%s", chainID, m)
		items = append(items, item{
			pool: memberPool(m),
			cmd:  pipe.Get(ctx, key),
		})
	}
	if len(items) == 0 {
		return out, nil
	}
	_, err := pipe.Exec(ctx)
	if err != nil && err != redis.Nil {
		return nil, err
	}
	for _, it := range items {
		v, cerr := it.cmd.Float64()
		if cerr == nil && v > 0 {
			out[it.pool] = v
		}
	}
	return out, nil
}
