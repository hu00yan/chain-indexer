package api

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"sync"
	"time"
)

type cacheEntry struct {
	data      []byte
	expiresAt time.Time
}

// ttlBytesCache is a lightweight L1 in-memory cache for JSON payloads.
type ttlBytesCache struct {
	disabled bool
	mu       sync.RWMutex
	items    map[string]cacheEntry
}

func newTTLBytesCache() *ttlBytesCache {
	return &ttlBytesCache{
		disabled: os.Getenv("CHAIN_INDEXER_DISABLE_L1_CACHE") == "1",
		items:    make(map[string]cacheEntry, 64),
	}
}

func (c *ttlBytesCache) get(key string) ([]byte, bool) {
	if c.disabled {
		return nil, false
	}
	now := time.Now()
	c.mu.RLock()
	e, ok := c.items[key]
	c.mu.RUnlock()
	if !ok || now.After(e.expiresAt) {
		return nil, false
	}
	return e.data, true
}

func (c *ttlBytesCache) del(key string) {
	c.mu.Lock()
	delete(c.items, key)
	c.mu.Unlock()
}

func (c *ttlBytesCache) set(key string, data []byte, ttl time.Duration) {
	if c.disabled || ttl <= 0 {
		return
	}
	c.mu.Lock()
	if len(c.items) > 1024 {
		now := time.Now()
		for k, v := range c.items {
			if now.After(v.expiresAt) {
				delete(c.items, k)
			}
		}
	}
	c.items[key] = cacheEntry{data: data, expiresAt: time.Now().Add(ttl)}
	c.mu.Unlock()
}

// serveCachedJSON serves plain JSON from L1 -> L2 Redis -> singleflight loader.
// HTTP response compression is handled uniformly by the outer withGzip middleware.
func (s *Server) serveCachedJSON(
	ctx context.Context,
	key string,
	l1TTL, l2TTL time.Duration,
	bypass bool,
	load func() (any, error),
) ([]byte, error) {
	if !bypass {
		if b, ok := s.l1.get(key); ok {
			return b, nil
		}
		if s.redis != nil && l2TTL > 0 {
			if b, ok, err := s.redis.GetBytes(ctx, "api:"+key); err == nil && ok {
				s.l1.set(key, b, l1TTL)
				return b, nil
			}
		}
	}

	v, err, _ := s.sf.Do(key, func() (any, error) {
		if !bypass {
			if b, ok := s.l1.get(key); ok {
				return b, nil
			}
			if s.redis != nil && l2TTL > 0 {
				if b, ok, err := s.redis.GetBytes(ctx, "api:"+key); err == nil && ok {
					s.l1.set(key, b, l1TTL)
					return b, nil
				}
			}
		}
		payload, err := load()
		if err != nil {
			return nil, err
		}
		b, err := json.Marshal(payload)
		if err != nil {
			return nil, err
		}
		s.l1.set(key, b, l1TTL)
		if s.redis != nil && l2TTL > 0 {
			_ = s.redis.SetBytes(ctx, "api:"+key, b, l2TTL)
		}
		return b, nil
	})
	if err != nil {
		return nil, err
	}
	return v.([]byte), nil
}

func writeRawJSON(w http.ResponseWriter, code int, b []byte) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_, _ = w.Write(b)
}
