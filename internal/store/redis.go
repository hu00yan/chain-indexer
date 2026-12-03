package store

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/hu00yan/chain-indexer/internal/domain"
	"github.com/hu00yan/chain-indexer/internal/hotset"
	"github.com/redis/go-redis/v9"
)

const (
	ChannelSwaps     = "chain-indexer:swaps"
	ChannelTransfers = "chain-indexer:transfers"
	ChannelWatchlist = "chain-indexer:watchlist"
	KeyTokenMetaPref = "chain-indexer:token:"
)

// RedisNotify caches token metadata and publishes realtime events.
type RedisNotify struct {
	rdb *redis.Client
}

func NewRedisNotify(url string) (*RedisNotify, error) {
	opt, err := redis.ParseURL(url)
	if err != nil {
		return nil, err
	}
	rdb := redis.NewClient(opt)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := rdb.Ping(ctx).Err(); err != nil {
		_ = rdb.Close()
		return nil, err
	}
	return &RedisNotify{rdb: rdb}, nil
}

func (r *RedisNotify) Close() error { return r.rdb.Close() }

func (r *RedisNotify) Ping(ctx context.Context) error { return r.rdb.Ping(ctx).Err() }

// Client returns the underlying Redis client, or nil if uninitialized.
func (r *RedisNotify) Client() *redis.Client {
	if r == nil {
		return nil
	}
	return r.rdb
}

// Hotset returns a hotset.Store backed by this Redis connection, or nil if uninitialized.
func (r *RedisNotify) Hotset(ttl time.Duration) *hotset.Store {
	if r == nil || r.rdb == nil {
		return nil
	}
	return hotset.NewStore(r.rdb, ttl)
}

func (r *RedisNotify) CacheToken(ctx context.Context, t domain.Token, ttl time.Duration) error {
	b, err := json.Marshal(t)
	if err != nil {
		return err
	}
	key := fmt.Sprintf("%s%d:%s", KeyTokenMetaPref, t.ChainID, t.Address)
	return r.rdb.Set(ctx, key, b, ttl).Err()
}

func (r *RedisNotify) GetToken(ctx context.Context, chainID int64, addr string) (domain.Token, bool, error) {
	key := fmt.Sprintf("%s%d:%s", KeyTokenMetaPref, chainID, addr)
	b, err := r.rdb.Get(ctx, key).Bytes()
	if err == redis.Nil {
		return domain.Token{}, false, nil
	}
	if err != nil {
		return domain.Token{}, false, err
	}
	var t domain.Token
	if err := json.Unmarshal(b, &t); err != nil {
		return domain.Token{}, false, err
	}
	return t, true, nil
}

func (r *RedisNotify) PublishSwap(ctx context.Context, swap domain.DexSwap) error {
	b, err := json.Marshal(swap)
	if err != nil {
		return err
	}
	return r.rdb.Publish(ctx, ChannelSwaps, b).Err()
}

func (r *RedisNotify) PublishTransfer(ctx context.Context, tr domain.TokenTransfer) error {
	b, err := json.Marshal(tr)
	if err != nil {
		return err
	}
	return r.rdb.Publish(ctx, ChannelTransfers, b).Err()
}

func (r *RedisNotify) Subscribe(ctx context.Context, channels ...string) *redis.PubSub {
	return r.rdb.Subscribe(ctx, channels...)
}

// PublishWatchlistPing asks indexers to reload DB watchlist (cold pool warmed).
func (r *RedisNotify) PublishWatchlistPing(ctx context.Context, pool string) error {
	if r == nil || r.rdb == nil {
		return nil
	}
	return r.rdb.Publish(ctx, ChannelWatchlist, pool).Err()
}

// GetBytes reads a raw cached payload from Redis; returns (nil, false, nil) on miss.
func (r *RedisNotify) GetBytes(ctx context.Context, key string) ([]byte, bool, error) {
	if r == nil || r.rdb == nil {
		return nil, false, nil
	}
	b, err := r.rdb.Get(ctx, key).Bytes()
	if err == redis.Nil {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return b, true, nil
}

// SetBytes stores a raw cached payload in Redis with the given TTL.
func (r *RedisNotify) SetBytes(ctx context.Context, key string, val []byte, ttl time.Duration) error {
	if r == nil || r.rdb == nil || ttl <= 0 {
		return nil
	}
	return r.rdb.Set(ctx, key, val, ttl).Err()
}
