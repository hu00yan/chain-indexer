package api

import (
	"bufio"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/hu00yan/chain-indexer/internal/pkg/errcode"
	"github.com/hu00yan/chain-indexer/internal/pkg/metrics"
	"golang.org/x/time/rate"
)

type statusWriter struct {
	http.ResponseWriter
	code int
}

func (w *statusWriter) WriteHeader(code int) {
	w.code = code
	w.ResponseWriter.WriteHeader(code)
}

// Hijack preserves WebSocket upgrades when metrics wrap the ResponseWriter.
func (w *statusWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	h, ok := w.ResponseWriter.(http.Hijacker)
	if !ok {
		return nil, nil, fmt.Errorf("response writer does not support hijacking")
	}
	return h.Hijack()
}

func (w *statusWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func withMetrics(m *metrics.Registry, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sw := &statusWriter{ResponseWriter: w, code: 200}
		next.ServeHTTP(sw, r)
		if m != nil {
			m.HTTPRequests.WithLabelValues(r.Method, r.URL.Path, strconv.Itoa(sw.code)).Inc()
		}
	})
}

func withRateLimit(rps float64, trustProxy bool, next http.Handler) http.Handler {
	if rps <= 0 {
		rps = 100
	}
	const (
		maxVisitors = 10000
		visitorTTL  = 5 * time.Minute
	)
	type visitor struct {
		lim      *rate.Limiter
		lastSeen time.Time
	}
	var mu sync.Mutex
	visitors := map[string]*visitor{}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip := clientIP(r, trustProxy)
		now := time.Now()
		mu.Lock()
		v, ok := visitors[ip]
		if !ok {
			if len(visitors) >= maxVisitors {
				// Evict stale visitors first; if still full, drop a bounded batch instead of wiping all active limiters.
				for k, entry := range visitors {
					if now.Sub(entry.lastSeen) > visitorTTL {
						delete(visitors, k)
					}
				}
				if len(visitors) >= maxVisitors {
					dropped := 0
					for k := range visitors {
						delete(visitors, k)
						dropped++
						if dropped >= 1000 {
							break
						}
					}
				}
			}
			v = &visitor{lim: rate.NewLimiter(rate.Limit(rps), int(rps)+1), lastSeen: now}
			visitors[ip] = v
		} else {
			v.lastSeen = now
		}
		mu.Unlock()
		if !v.lim.Allow() {
			writeErr(w, errcode.RateLimited("too many requests"))
			return
		}
		next.ServeHTTP(w, r)
	})
}

func clientIP(r *http.Request, trustProxy bool) string {
	if trustProxy {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			if ip, _, ok := strings.Cut(xff, ","); ok {
				xff = ip
			}
			if trimmed := strings.TrimSpace(xff); trimmed != "" {
				return trimmed
			}
		}
		if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
			return xri
		}
	}
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		return host
	}
	return r.RemoteAddr
}

var gzipPool = sync.Pool{
	New: func() any {
		w, _ := gzip.NewWriterLevel(io.Discard, gzip.BestSpeed)
		return w
	},
}

type gzipResponseWriter struct {
	http.ResponseWriter
	gw          *gzip.Writer
	decided     bool
	passthrough bool
}

func (g *gzipResponseWriter) WriteHeader(code int) {
	if !g.decided {
		g.decided = true
		if g.ResponseWriter.Header().Get("Content-Encoding") != "" {
			g.passthrough = true
		} else {
			g.ResponseWriter.Header().Add("Vary", "Accept-Encoding")
			g.ResponseWriter.Header().Set("Content-Encoding", "gzip")
			g.ResponseWriter.Header().Del("Content-Length")
			gw := gzipPool.Get().(*gzip.Writer)
			gw.Reset(g.ResponseWriter)
			g.gw = gw
		}
	}
	g.ResponseWriter.WriteHeader(code)
}

func (g *gzipResponseWriter) Write(p []byte) (int, error) {
	if !g.decided {
		g.WriteHeader(http.StatusOK)
	}
	if g.passthrough {
		return g.ResponseWriter.Write(p)
	}
	return g.gw.Write(p)
}

func (g *gzipResponseWriter) Flush() {
	if g.gw != nil {
		_ = g.gw.Flush()
	}
	if f, ok := g.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (g *gzipResponseWriter) close() {
	if g.gw != nil {
		_ = g.gw.Close()
		gzipPool.Put(g.gw)
		g.gw = nil
	}
}

func withGzip(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ws" || !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") || r.Method == http.MethodHead {
			next.ServeHTTP(w, r)
			return
		}
		gw := &gzipResponseWriter{ResponseWriter: w}
		defer gw.close()
		next.ServeHTTP(gw, r)
	})
}

func withCORS(allowedOrigins []string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if len(allowedOrigins) == 0 {
			w.Header().Set("Access-Control-Allow-Origin", "*")
		} else if origin != "" && originMatches(origin, allowedOrigins) {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Add("Vary", "Origin")
		}
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type,Authorization,X-Admin-Token")
		w.Header().Set("Access-Control-Allow-Methods", "GET,POST,OPTIONS")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func originMatches(origin string, allowed []string) bool {
	for _, a := range allowed {
		if a == "*" || strings.EqualFold(strings.TrimSpace(a), origin) {
			return true
		}
	}
	return false
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, err error) {
	code := errcode.HTTPStatus(err)
	msg := err.Error()
	if e, ok := errcode.As(err); ok {
		writeJSON(w, code, map[string]any{"error": e.Code, "message": e.Message})
		return
	}
	writeJSON(w, code, map[string]any{"error": "INTERNAL", "message": msg})
}
