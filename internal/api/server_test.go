package api

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hu00yan/chain-indexer/internal/domain"
	"github.com/hu00yan/chain-indexer/internal/pkg/metrics"
	"github.com/shopspring/decimal"
	"go.uber.org/zap"
)

type countingQuery struct {
	hits  atomic.Int64
	delay time.Duration
}

func (c *countingQuery) ListTokenOverviews(ctx context.Context, chainID int64) ([]domain.TokenOverview, error) {
	_ = ctx
	c.hits.Add(1)
	time.Sleep(c.delay)
	return []domain.TokenOverview{{
		ChainID:  chainID,
		Symbol:   "WETH",
		Address:  domain.MustNormalizeAddress("0x4200000000000000000000000000000000000006"),
		PriceUSD: decimal.NewFromInt(3000),
	}}, nil
}

func (c *countingQuery) Candles(context.Context, int64, string, string, time.Time, time.Time) ([]domain.Candle, error) {
	return nil, nil
}
func (c *countingQuery) RecentSwaps(context.Context, int64, int) ([]domain.DexSwap, error) {
	return nil, nil
}
func (c *countingQuery) RecentWhales(context.Context, int64, int) ([]domain.TokenTransfer, error) {
	return nil, nil
}
func (c *countingQuery) SyncStatus(context.Context, int64) (domain.SyncStatus, error) {
	return domain.SyncStatus{ChainID: domain.ChainBase, IndexedHeight: 100, ChainTipHeight: 105, LagBlocks: 5, RPCHealthy: true}, nil
}

func TestTokensSingleflight(t *testing.T) {
	t.Parallel()
	cs := &countingQuery{delay: 40 * time.Millisecond}
	s := NewServer(zap.NewNop(), metrics.New("test"), cs, nil, domain.ChainBase, 1000)
	h := s.Handler()

	var wg sync.WaitGroup
	for i := 0; i < 25; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rr := httptest.NewRecorder()
			h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/api/v1/tokens", nil))
			if rr.Code != http.StatusOK {
				t.Errorf("status %d", rr.Code)
			}
			var body map[string]any
			_ = json.NewDecoder(rr.Body).Decode(&body)
		}()
	}
	wg.Wait()
	if cs.hits.Load() != 1 {
		t.Fatalf("singleflight failed: hits=%d want 1", cs.hits.Load())
	}
}

func TestStatusAndCandlesValidation(t *testing.T) {
	t.Parallel()
	cs := &countingQuery{}
	s := NewServer(zap.NewNop(), metrics.New("test"), cs, nil, domain.ChainBase, 1000)
	h := s.Handler()

	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/api/v1/status", nil))
	if rr.Code != http.StatusOK {
		t.Fatalf("status %d", rr.Code)
	}

	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/api/v1/pools/0x123/candles", nil))
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("bad addr want 400 got %d", rr.Code)
	}

	pool := domain.MustNormalizeAddress("0xd0b53d9277642d899DF5c87A3966A349A798F224")
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/api/v1/pools/"+pool+"/candles?interval=1h", nil))
	if rr.Code != http.StatusOK {
		t.Fatalf("candles %d body=%s", rr.Code, rr.Body.String())
	}

	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/api/v1/pools/"+pool+"/candles?interval=1d&range=1y", nil))
	if rr.Code != http.StatusOK {
		t.Fatalf("candles 1y %d body=%s", rr.Code, rr.Body.String())
	}
	var cr CandleResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &cr); err != nil {
		t.Fatalf("decode 1y: %v", err)
	}
	if cr.To.Sub(cr.From) < 360*24*time.Hour {
		t.Fatalf("expected >=360d span for 1y, got from=%s to=%s", cr.From, cr.To)
	}
	if len(cr.Fields) != 6 || cr.Fields[0] != "t" {
		t.Fatalf("expected compact candle fields, got %v", cr.Fields)
	}

	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/api/v1/hotset", nil))
	if rr.Code != http.StatusOK {
		t.Fatalf("hotset %d body=%s", rr.Code, rr.Body.String())
	}
	var hsResp struct {
		ChainID int64 `json:"chain_id"`
		Count   int   `json:"count"`
		Items   []any `json:"items"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &hsResp); err != nil {
		t.Fatalf("decode hotset: %v", err)
	}
	if hsResp.ChainID != domain.ChainBase || hsResp.Count != 0 || hsResp.Items == nil {
		t.Fatalf("unexpected hotset response: %+v", hsResp)
	}

	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodPost, "/api/v1/hotset", nil))
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("POST /hotset want 400 got %d", rr.Code)
	}
}

func TestPrecompressedGzipCache(t *testing.T) {
	t.Parallel()
	cs := &countingQuery{}
	s := NewServer(zap.NewNop(), metrics.New("test"), cs, nil, domain.ChainBase, 1000)
	h := s.Handler()

	// 1. Cold fill with Accept-Encoding: gzip -> single-gzipped JSON, not double-gzipped.
	req := httptest.NewRequest(http.MethodGet, "/api/v1/tokens", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("status %d", rr.Code)
	}
	if got := rr.Header().Get("Content-Encoding"); got != "gzip" {
		t.Fatalf("Content-Encoding=%q want gzip", got)
	}
	if !strings.Contains(rr.Header().Get("Vary"), "Accept-Encoding") {
		t.Fatalf("Vary=%q want Accept-Encoding", rr.Header().Get("Vary"))
	}
	gr, err := gzip.NewReader(bytes.NewReader(rr.Body.Bytes()))
	if err != nil {
		t.Fatalf("gzip.NewReader: %v", err)
	}
	plain, err := io.ReadAll(gr)
	_ = gr.Close()
	if err != nil {
		t.Fatalf("gunzip: %v", err)
	}
	if len(plain) >= 2 && plain[0] == 0x1f && plain[1] == 0x8b {
		t.Fatalf("payload was double-gzipped")
	}
	var body struct {
		Items []domain.TokenOverview `json:"items"`
	}
	if err := json.Unmarshal(plain, &body); err != nil {
		t.Fatalf("unmarshal gunzipped json: %v (body=%q)", err, string(plain))
	}
	if len(body.Items) != 1 || body.Items[0].Symbol != "WETH" {
		t.Fatalf("unexpected items: %+v", body.Items)
	}

	// 2. L1 hit with Accept-Encoding: gzip -> still served from L1, valid single gzip.
	req2 := httptest.NewRequest(http.MethodGet, "/api/v1/tokens", nil)
	req2.Header.Set("Accept-Encoding", "gzip")
	rr2 := httptest.NewRecorder()
	h.ServeHTTP(rr2, req2)
	if rr2.Code != http.StatusOK || rr2.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("l1 gzip hit failed: code=%d enc=%q", rr2.Code, rr2.Header().Get("Content-Encoding"))
	}
	if cs.hits.Load() != 1 {
		t.Fatalf("expected L1 hit, store hits=%d", cs.hits.Load())
	}
	gr2, err := gzip.NewReader(bytes.NewReader(rr2.Body.Bytes()))
	if err != nil {
		t.Fatalf("l1 gzip.NewReader: %v", err)
	}
	plain2, err := io.ReadAll(gr2)
	_ = gr2.Close()
	if err != nil || !bytes.Equal(plain, plain2) {
		t.Fatalf("l1 gzip mismatch: err=%v", err)
	}

	// 3. L1 hit WITHOUT Accept-Encoding: gzip -> decompressed plain JSON.
	req3 := httptest.NewRequest(http.MethodGet, "/api/v1/tokens", nil)
	rr3 := httptest.NewRecorder()
	h.ServeHTTP(rr3, req3)
	if rr3.Code != http.StatusOK {
		t.Fatalf("plain status %d", rr3.Code)
	}
	if got := rr3.Header().Get("Content-Encoding"); got != "" {
		t.Fatalf("expected empty Content-Encoding for non-gzip client, got %q", got)
	}
	if cs.hits.Load() != 1 {
		t.Fatalf("expected L1 hit for plain client, store hits=%d", cs.hits.Load())
	}
	var body3 struct {
		Items []domain.TokenOverview `json:"items"`
	}
	if err := json.Unmarshal(rr3.Body.Bytes(), &body3); err != nil {
		t.Fatalf("unmarshal plain json: %v", err)
	}
	if len(body3.Items) != 1 || body3.Items[0].Symbol != "WETH" {
		t.Fatalf("unexpected plain items: %+v", body3.Items)
	}

	// 4. Lazy withGzip still compresses non-cached handlers when Accept-Encoding: gzip.
	req4 := httptest.NewRequest(http.MethodGet, "/api/v1/hotset", nil)
	req4.Header.Set("Accept-Encoding", "gzip")
	rr4 := httptest.NewRecorder()
	h.ServeHTTP(rr4, req4)
	if rr4.Code != http.StatusOK || rr4.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("hotset gzip failed: code=%d enc=%q", rr4.Code, rr4.Header().Get("Content-Encoding"))
	}
	gr4, err := gzip.NewReader(bytes.NewReader(rr4.Body.Bytes()))
	if err != nil {
		t.Fatalf("hotset gzip.NewReader: %v", err)
	}
	plain4, err := io.ReadAll(gr4)
	_ = gr4.Close()
	if err != nil {
		t.Fatalf("hotset gunzip: %v", err)
	}
	var hs map[string]any
	if err := json.Unmarshal(plain4, &hs); err != nil {
		t.Fatalf("hotset unmarshal: %v", err)
	}
}

func TestL1CacheStoresPlainJSON(t *testing.T) {
	t.Parallel()
	cs := &countingQuery{}
	s := NewServer(zap.NewNop(), metrics.New("test"), cs, nil, domain.ChainBase, 1000)
	h := s.Handler()

	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/api/v1/status", nil))
	if rr.Code != http.StatusOK {
		t.Fatalf("status=%d", rr.Code)
	}
	cached, ok := s.l1.get("status:8453")
	if !ok {
		t.Fatal("expected L1 cache entry")
	}
	if len(cached) >= 2 && cached[0] == 0x1f && cached[1] == 0x8b {
		t.Fatal("expected plain JSON in L1 cache, got gzip bytes")
	}
	if !json.Valid(cached) {
		t.Fatalf("expected valid JSON in L1 cache, got %q", string(cached))
	}
}

func TestRateLimitSetsCORSHeadersAndIgnoresSpoofedXFF(t *testing.T) {
	t.Parallel()
	cs := &countingQuery{}
	s := NewServer(zap.NewNop(), metrics.New("test"), cs, nil, domain.ChainBase, 1)
	h := s.Handler()

	// Burst is int(1)+1 = 2; third request from same RemoteAddr must return 429 with CORS header,
	// even if X-Forwarded-For changes.
	for i := 0; i < 2; i++ {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/status", nil)
		req.RemoteAddr = "10.0.0.1:1234"
		req.Header.Set("X-Forwarded-For", "1.1.1."+string(rune('1'+i)))
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("req %d status=%d", i, rr.Code)
		}
	}

	req := httptest.NewRequest(http.MethodGet, "/api/v1/status", nil)
	req.RemoteAddr = "10.0.0.1:1234"
	req.Header.Set("X-Forwarded-For", "9.9.9.9")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429, got %d", rr.Code)
	}
	if rr.Header().Get("Access-Control-Allow-Origin") == "" {
		t.Fatal("429 response missing Access-Control-Allow-Origin")
	}
}

func TestPoolWarmRequiresPostAuthAndCooldown(t *testing.T) {
	t.Parallel()
	cs := &countingQuery{}
	s := NewServer(zap.NewNop(), metrics.New("test"), cs, nil, domain.ChainBase, 1000, ServerOptions{
		AdminToken: "secret-tok",
	})
	h := s.Handler()
	pool := domain.MustNormalizeAddress("0xd0b53d9277642d899DF5c87A3966A349A798F224")

	// GET must be rejected.
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/api/v1/pools/"+pool+"/warm", nil))
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("GET /warm want 400 got %d", rr.Code)
	}

	// POST without token must be rejected.
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodPost, "/api/v1/pools/"+pool+"/warm", nil))
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("POST /warm without token want 401 got %d", rr.Code)
	}

	// POST with valid token succeeds once, second hits cooldown.
	req := httptest.NewRequest(http.MethodPost, "/api/v1/pools/"+pool+"/warm", nil)
	req.Header.Set("Authorization", "Bearer secret-tok")
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("POST /warm with token want 200 got %d", rr.Code)
	}

	req2 := httptest.NewRequest(http.MethodPost, "/api/v1/pools/"+pool+"/warm", nil)
	req2.Header.Set("X-Admin-Token", "secret-tok")
	rr2 := httptest.NewRecorder()
	h.ServeHTTP(rr2, req2)
	if rr2.Code != http.StatusTooManyRequests {
		t.Fatalf("second POST /warm want 429 cooldown got %d", rr2.Code)
	}
}

func TestWSOriginCheck(t *testing.T) {
	t.Parallel()
	req := httptest.NewRequest(http.MethodGet, "http://api.example.com/ws", nil)
	req.Host = "api.example.com"
	req.Header.Set("Origin", "https://evil.example.net")
	if isAllowedWSOrigin(req, nil) {
		t.Fatal("expected cross-origin request to be rejected when allowlist is unset")
	}

	reqSame := httptest.NewRequest(http.MethodGet, "http://api.example.com/ws", nil)
	reqSame.Host = "api.example.com"
	reqSame.Header.Set("Origin", "http://api.example.com")
	if !isAllowedWSOrigin(reqSame, nil) {
		t.Fatal("expected same-origin request to be allowed")
	}

	if !isAllowedWSOrigin(req, []string{"https://evil.example.net"}) {
		t.Fatal("expected explicit allowlist origin to be allowed")
	}
}

func TestTokenLookupEndpoint(t *testing.T) {
	t.Parallel()
	cs := &countingQuery{}
	tokAddr := "0x2222222222222222222222222222222222222222"
	poolAddr := "0x1111111111111111111111111111111111111111"
	s := NewServer(zap.NewNop(), metrics.New("test"), cs, nil, domain.ChainBase, 1000, ServerOptions{
		TokenLookup: func(_ context.Context, addr string) (domain.Token, domain.Pool, error) {
			return domain.Token{ChainID: domain.ChainBase, Address: addr, Symbol: "MEME", Name: "Meme", Decimals: 18},
				domain.Pool{ChainID: domain.ChainBase, Address: poolAddr, Style: domain.PoolStyleUniV3, FeeBps: 30},
				nil
		},
	})
	h := s.Handler()

	req := httptest.NewRequest(http.MethodPost, "/api/v1/tokens/lookup", strings.NewReader(`{"address":"`+tokAddr+`"}`))
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("POST /tokens/lookup want 200 got %d: %s", rr.Code, rr.Body.String())
	}
	var resp struct {
		Token domain.TokenOverview `json:"token"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp.Token.Symbol != "MEME" || resp.Token.PrimaryPool != poolAddr {
		t.Fatalf("unexpected token response: %+v", resp.Token)
	}
}
