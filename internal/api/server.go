package api

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/hu00yan/chain-indexer/internal/domain"
	"github.com/hu00yan/chain-indexer/internal/hotset"
	"github.com/hu00yan/chain-indexer/internal/pkg/errcode"
	"github.com/hu00yan/chain-indexer/internal/pkg/metrics"
	"github.com/hu00yan/chain-indexer/internal/store"
	"go.uber.org/zap"
	"golang.org/x/sync/singleflight"
)

// ServerOptions configures optional security and proxy behavior for Server.
type ServerOptions struct {
	TrustProxy  bool
	CORSOrigins []string
	AdminToken  string
	TokenLookup func(ctx context.Context, addr string) (domain.Token, domain.Pool, error)
}

// Server is the REST + WebSocket apiserver.
type Server struct {
	log      *zap.Logger
	metrics  *metrics.Registry
	store    QueryStore
	redis    *store.RedisNotify
	chainID  int64
	rps      float64
	opts     ServerOptions
	hub      *WSHub
	sf       singleflight.Group
	l1       *ttlBytesCache
	warmMu   sync.Mutex
	warmLast map[string]time.Time
}

func NewServer(log *zap.Logger, m *metrics.Registry, qs QueryStore, redis *store.RedisNotify, chainID int64, rps float64, opts ...ServerOptions) *Server {
	var opt ServerOptions
	if len(opts) > 0 {
		opt = opts[0]
	}
	s := &Server{
		log: log, metrics: m, store: qs, redis: redis, chainID: chainID, rps: rps, opts: opt,
		hub:      NewWSHub(m, opt.CORSOrigins...),
		l1:       newTTLBytesCache(),
		warmLast: map[string]time.Time{},
	}
	return s
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/tokens", s.handleTokens)
	mux.HandleFunc("/api/v1/tokens/lookup", s.handleTokenLookup)
	mux.HandleFunc("/api/v1/pools/", s.handlePools)
	mux.HandleFunc("/api/v1/swaps", s.handleSwaps)
	mux.HandleFunc("/api/v1/whales", s.handleWhales)
	mux.HandleFunc("/api/v1/hotset", s.handleHotset)
	mux.HandleFunc("/api/v1/status", s.handleStatus)
	mux.HandleFunc("/ws", s.hub.HandleWS)

	var h http.Handler = mux
	h = withGzip(h)
	h = withRateLimit(s.rps, s.opts.TrustProxy, h)
	h = withCORS(s.opts.CORSOrigins, h)
	h = withMetrics(s.metrics, h)
	return h
}

func (s *Server) StartRedisFanout(ctx context.Context) {
	if s.redis == nil {
		return
	}
	pubsub := s.redis.Subscribe(ctx, store.ChannelSwaps, store.ChannelTransfers)
	go func() {
		defer pubsub.Close()
		ch := pubsub.Channel()
		for {
			select {
			case <-ctx.Done():
				return
			case msg, ok := <-ch:
				if !ok {
					return
				}
				s.hub.Broadcast(msg.Channel, []byte(msg.Payload))
			}
		}
	}()
}

func (s *Server) handleTokens(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, errcode.InvalidArgument("GET only"))
		return
	}
	chainID := s.chainIDFrom(r)
	key := "tokens:" + strconv.FormatInt(chainID, 10)
	b, err := s.serveCachedJSON(r.Context(), key, 3*time.Second, 5*time.Second, false, func() (any, error) {
		items, err := s.store.ListTokenOverviews(r.Context(), chainID)
		if err != nil {
			return nil, err
		}
		return map[string]any{"items": items}, nil
	})
	if err != nil {
		writeErr(w, errcode.Internal("list tokens", err))
		return
	}
	writeRawJSON(w, http.StatusOK, b)
}

func (s *Server) handleTokenLookup(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, errcode.InvalidArgument("POST only"))
		return
	}
	addr := strings.TrimSpace(r.URL.Query().Get("address"))
	if addr == "" && r.Body != nil {
		var body struct {
			Address string `json:"address"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err == nil {
			addr = strings.TrimSpace(body.Address)
		}
	}
	norm, err := domain.NormalizeAddress(addr)
	if err != nil {
		writeErr(w, errcode.InvalidArgument(err.Error()))
		return
	}
	if s.opts.TokenLookup == nil {
		writeErr(w, errcode.Internal("token lookup unavailable", nil))
		return
	}
	if !s.allowWarm("lookup:"+norm, 15*time.Second) {
		writeErr(w, errcode.RateLimited("token lookup cooldown active"))
		return
	}
	tok, pool, err := s.opts.TokenLookup(r.Context(), norm)
	if err != nil {
		writeErr(w, errcode.NotFound(err.Error()))
		return
	}
	chainID := s.chainIDFrom(r)
	if s.redis != nil {
		if hs := s.redis.Hotset(10 * time.Minute); hs != nil {
			_ = hs.MarkTrial(r.Context(), chainID, pool.Address, 30*time.Minute)
		}
		_ = s.redis.PublishWatchlistPing(r.Context(), pool.Address)
	}
	s.l1.del("tokens:" + strconv.FormatInt(chainID, 10))
	ov := domain.TokenOverview{
		ChainID:     tok.ChainID,
		Address:     tok.Address,
		PrimaryPool: pool.Address,
		PoolStyle:   string(pool.Style),
		PoolFeeBps:  pool.FeeBps,
		Symbol:      tok.Symbol,
		Name:        tok.Name,
		Decimals:    tok.Decimals,
	}
	writeJSON(w, http.StatusOK, map[string]any{"token": ov, "pool": pool})
}

func (s *Server) handlePools(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	const prefix = "/api/v1/pools/"
	rest := path[len(prefix):]
	addr, suffix, ok := splitOnce(rest, "/")
	if !ok {
		writeErr(w, errcode.InvalidArgument("path must be /api/v1/pools/{addr}/candles|warm"))
		return
	}
	switch suffix {
	case "candles":
		s.handlePoolCandles(w, r, addr)
	case "warm":
		s.handlePoolWarm(w, r, addr)
	default:
		writeErr(w, errcode.InvalidArgument("path must be /api/v1/pools/{addr}/candles|warm"))
	}
}

func (s *Server) handlePoolWarm(w http.ResponseWriter, r *http.Request, addr string) {
	if r.Method != http.MethodPost {
		writeErr(w, errcode.InvalidArgument("POST only"))
		return
	}
	if !s.authorizedAdmin(r) {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "UNAUTHORIZED", "message": "admin token required"})
		return
	}
	pool, err := domain.NormalizeAddress(addr)
	if err != nil {
		writeErr(w, errcode.InvalidArgument(err.Error()))
		return
	}
	if !s.allowWarm(pool, 30*time.Second) {
		writeErr(w, errcode.RateLimited("pool warm cooldown active"))
		return
	}
	// Ask indexer to reload watchlist + run short per-pool RPC backfill (~20k Base blocks),
	// and grant a 30m cold-start trial slot so the newly warmed pool can prove real volume.
	if s.redis != nil {
		if hs := s.redis.Hotset(10 * time.Minute); hs != nil {
			_ = hs.MarkTrial(r.Context(), s.chainIDFrom(r), pool, 30*time.Minute)
		}
		_ = s.redis.PublishWatchlistPing(r.Context(), pool)
	}
	// Force candle refresh (bypass cache). Local bars may still be sparse until backfill lands;
	// response source field stays honest (indexed vs geckoterminal).
	q := r.URL.Query()
	q.Set("refresh", "1")
	r.URL.RawQuery = q.Encode()
	s.handlePoolCandles(w, r, addr)
}

func (s *Server) authorizedAdmin(r *http.Request) bool {
	if s.opts.AdminToken == "" {
		return true
	}
	tok := strings.TrimSpace(r.Header.Get("X-Admin-Token"))
	if tok == "" {
		if auth := r.Header.Get("Authorization"); strings.HasPrefix(auth, "Bearer ") {
			tok = strings.TrimSpace(strings.TrimPrefix(auth, "Bearer "))
		}
	}
	if len(tok) != len(s.opts.AdminToken) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(tok), []byte(s.opts.AdminToken)) == 1
}

func (s *Server) allowWarm(pool string, cooldown time.Duration) bool {
	now := time.Now()
	s.warmMu.Lock()
	defer s.warmMu.Unlock()
	if last, ok := s.warmLast[pool]; ok && now.Sub(last) < cooldown {
		return false
	}
	if len(s.warmLast) > 1000 {
		for k, t := range s.warmLast {
			if now.Sub(t) >= cooldown {
				delete(s.warmLast, k)
			}
		}
	}
	s.warmLast[pool] = now
	return true
}

func (s *Server) handlePoolCandles(w http.ResponseWriter, r *http.Request, addr string) {
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		writeErr(w, errcode.InvalidArgument("GET only"))
		return
	}
	pool, err := domain.NormalizeAddress(addr)
	if err != nil {
		writeErr(w, errcode.InvalidArgument(err.Error()))
		return
	}
	interval := r.URL.Query().Get("interval")
	if interval == "" {
		interval = "1h"
	}
	switch interval {
	case "1m", "5m", "1h", "1d":
	default:
		writeErr(w, errcode.InvalidArgument("interval must be 1m|5m|1h|1d"))
		return
	}
	to := time.Now().UTC()
	from := to.Add(-24 * time.Hour)
	switch interval {
	case "1h", "1d":
		from = to.Add(-7 * 24 * time.Hour)
	}
	rangeKey := r.URL.Query().Get("range")
	if rangeKey != "" {
		switch rangeKey {
		case "24h", "1d":
			from = to.Add(-24 * time.Hour)
		case "7d":
			from = to.Add(-7 * 24 * time.Hour)
		case "30d":
			from = to.Add(-30 * 24 * time.Hour)
		case "1y":
			from = to.Add(-365 * 24 * time.Hour)
		case "3y":
			from = to.Add(-3 * 365 * 24 * time.Hour)
		}
	}
	if v := r.URL.Query().Get("from"); v != "" {
		if t, err := time.Parse(time.RFC3339, v); err == nil {
			from = t
		}
	}
	if v := r.URL.Query().Get("to"); v != "" {
		if t, err := time.Parse(time.RFC3339, v); err == nil {
			to = t
		}
	}
	chainID := s.chainIDFrom(r)
	if hs := s.redis.Hotset(0); hs != nil {
		go func(chainID int64, pool string) {
			ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
			defer cancel()
			_ = hs.IncrView(ctx, chainID, pool)
		}(chainID, pool)
	}
	refresh := r.URL.Query().Get("refresh") == "1"
	key := "candles:" + strconv.FormatInt(chainID, 10) + ":" + pool + ":" + interval + ":" + rangeKey

	if !refresh {
		if b, ok := s.l1.get(key); ok {
			writeRawJSON(w, http.StatusOK, b)
			return
		}
		if s.redis != nil {
			if b, ok, err := s.redis.GetBytes(r.Context(), "api:"+key); err == nil && ok {
				s.l1.set(key, b, 5*time.Second)
				writeRawJSON(w, http.StatusOK, b)
				return
			}
		}
	}

	v, err, _ := s.sf.Do(key, func() (any, error) {
		if !refresh {
			if b, ok := s.l1.get(key); ok {
				return b, nil
			}
			if s.redis != nil {
				if b, ok, err := s.redis.GetBytes(r.Context(), "api:"+key); err == nil && ok {
					s.l1.set(key, b, 5*time.Second)
					return b, nil
				}
			}
		}
		items, err := s.store.Candles(r.Context(), chainID, pool, interval, from, to)
		if err != nil {
			return nil, err
		}
		source := SourceIndexed
		need := 12
		if interval == "1d" {
			switch rangeKey {
			case "30d":
				need = 20
			case "1y":
				need = 180
			case "3y":
				need = 400
			default:
				need = 5
			}
		}
		if len(items) < need {
			side := geckoSideForPool(pool)
			gecko, gerr := FetchGeckoCandles(r.Context(), pool, interval, side, geckoLimitForRange(interval, rangeKey))
			if gerr == nil && len(gecko) > 0 {
				for i := range gecko {
					gecko[i].ChainID = chainID
				}
				items = gecko
				source = SourceGecko
			}
		}
		if len(items) == 0 {
			source = SourceEmpty
		}
		resp := CandleResponse{
			Pool: pool, Interval: interval, Range: rangeKey, From: from, To: to,
			Timezone: "UTC", Source: source, PriceBasis: PriceBasisNote, ScopeNote: ScopeNotePool,
			Cache: "miss", Fields: compactCandleFields, Items: compactCandles(items),
		}
		b, merr := json.Marshal(resp)
		if merr != nil {
			return nil, merr
		}
		if len(items) > 0 {
			s.l1.set(key, b, 5*time.Second)
			if s.redis != nil {
				ttl := candleTTLForInterval(interval)
				if source == SourceGecko {
					ttl = geckoCandleTTLForInterval(interval)
				}
				resp.Cache = "hit"
				if hb, herr := json.Marshal(resp); herr == nil {
					_ = s.redis.SetBytes(r.Context(), "api:"+key, hb, ttl)
				}
			}
		}
		return b, nil
	})
	if err != nil {
		writeErr(w, errcode.Internal("candles", err))
		return
	}
	writeRawJSON(w, http.StatusOK, v.([]byte))
}

func geckoCandleTTLForInterval(interval string) time.Duration {
	switch interval {
	case "1m", "5m":
		return 60 * time.Second
	default:
		return 3 * time.Minute
	}
}

func candleTTLForInterval(interval string) time.Duration {
	switch interval {
	case "1m":
		return 60 * time.Second
	case "5m":
		return 2 * time.Minute
	case "1h":
		return 5 * time.Minute
	case "1d":
		return 15 * time.Minute
	default:
		return store.CandleCacheTTL
	}
}

func geckoLimitForRange(interval, rangeKey string) int {
	if interval == "1d" {
		switch rangeKey {
		case "30d":
			return 30
		case "1y":
			return 365
		case "3y":
			return 1000
		default:
			return 30
		}
	}
	switch rangeKey {
	case "24h", "1d":
		switch interval {
		case "1m":
			return 1000
		case "5m":
			return 288
		default:
			return 24
		}
	case "30d":
		return 720
	default:
		return 200
	}
}

func (s *Server) handleSwaps(w http.ResponseWriter, r *http.Request) {
	limit := queryInt(r, "limit", 50)
	chainID := s.chainIDFrom(r)
	key := "swaps:" + strconv.FormatInt(chainID, 10) + ":" + strconv.Itoa(limit)
	b, err := s.serveCachedJSON(r.Context(), key, 2*time.Second, 3*time.Second, false, func() (any, error) {
		items, err := s.store.RecentSwaps(r.Context(), chainID, limit)
		if err != nil {
			return nil, err
		}
		return map[string]any{"items": items}, nil
	})
	if err != nil {
		writeErr(w, errcode.Internal("swaps", err))
		return
	}
	writeRawJSON(w, http.StatusOK, b)
}

func (s *Server) handleWhales(w http.ResponseWriter, r *http.Request) {
	limit := queryInt(r, "limit", 50)
	chainID := s.chainIDFrom(r)
	key := "whales:" + strconv.FormatInt(chainID, 10) + ":" + strconv.Itoa(limit)
	b, err := s.serveCachedJSON(r.Context(), key, 2*time.Second, 3*time.Second, false, func() (any, error) {
		items, err := s.store.RecentWhales(r.Context(), chainID, limit)
		if err != nil {
			return nil, err
		}
		return map[string]any{"items": items}, nil
	})
	if err != nil {
		writeErr(w, errcode.Internal("whales", err))
		return
	}
	writeRawJSON(w, http.StatusOK, b)
}

func (s *Server) handleHotset(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, errcode.InvalidArgument("GET only"))
		return
	}
	chainID := s.chainIDFrom(r)
	items := []hotset.Entry{}
	if hs := s.redis.Hotset(0); hs != nil {
		listed, err := hs.ListHot(r.Context(), chainID)
		if err != nil {
			writeErr(w, errcode.Internal("hotset", err))
			return
		}
		if len(listed) > 0 {
			items = listed
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"chain_id": chainID,
		"count":    len(items),
		"items":    items,
	})
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	chainID := s.chainIDFrom(r)
	key := "status:" + strconv.FormatInt(chainID, 10)
	b, err := s.serveCachedJSON(r.Context(), key, 2*time.Second, 2*time.Second, false, func() (any, error) {
		// Local DB only: liveness + lag (+ last eth_usd snapshot). Never block on RPC.
		return s.store.SyncStatus(r.Context(), chainID)
	})
	if err != nil {
		writeErr(w, errcode.Internal("status", err))
		return
	}
	writeRawJSON(w, http.StatusOK, b)
}

func (s *Server) chainIDFrom(r *http.Request) int64 {
	if v := r.URL.Query().Get("chain_id"); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			return n
		}
	}
	return s.chainID
}

func queryInt(r *http.Request, key string, def int) int {
	v := r.URL.Query().Get(key)
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil || n <= 0 {
		return def
	}
	if n > 500 {
		return 500
	}
	return n
}

func splitOnce(s, sep string) (head, tail string, ok bool) {
	for i := 0; i+len(sep) <= len(s); i++ {
		if s[i:i+len(sep)] == sep {
			return s[:i], s[i+len(sep):], true
		}
	}
	return "", "", false
}
