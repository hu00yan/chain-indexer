package api

import (
	"net/http"
	"net/url"
	"strings"
	"sync"

	"github.com/hu00yan/chain-indexer/internal/pkg/metrics"
	"github.com/gorilla/websocket"
)

// WSHub fans out Redis Pub/Sub (or local publishes) to websocket clients.
type WSHub struct {
	mu             sync.Mutex
	clients        map[*websocket.Conn]struct{}
	metrics        *metrics.Registry
	allowedOrigins []string
	upgrader       websocket.Upgrader
}

func NewWSHub(m *metrics.Registry, allowedOrigins ...string) *WSHub {
	h := &WSHub{
		clients:        map[*websocket.Conn]struct{}{},
		metrics:        m,
		allowedOrigins: allowedOrigins,
	}
	h.upgrader = websocket.Upgrader{
		CheckOrigin: func(r *http.Request) bool {
			return isAllowedWSOrigin(r, h.allowedOrigins)
		},
	}
	return h
}

func isAllowedWSOrigin(r *http.Request, allowed []string) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	if len(allowed) > 0 {
		return originMatches(origin, allowed)
	}
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	if strings.EqualFold(u.Host, r.Host) {
		return true
	}
	host := u.Hostname()
	return host == "localhost" || host == "127.0.0.1"
}

func (h *WSHub) HandleWS(w http.ResponseWriter, r *http.Request) {
	conn, err := h.upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	h.mu.Lock()
	h.clients[conn] = struct{}{}
	n := len(h.clients)
	h.mu.Unlock()
	if h.metrics != nil {
		h.metrics.WSConnections.Set(float64(n))
	}

	defer func() {
		h.mu.Lock()
		delete(h.clients, conn)
		n := len(h.clients)
		h.mu.Unlock()
		_ = conn.Close()
		if h.metrics != nil {
			h.metrics.WSConnections.Set(float64(n))
		}
	}()

	for {
		if _, _, err := conn.ReadMessage(); err != nil {
			return
		}
	}
}

func (h *WSHub) Broadcast(channel string, payload []byte) {
	type envelope struct {
		Channel string `json:"channel"`
		Data    any    `json:"data"`
	}
	// Send raw JSON payload nested under channel.
	msg := []byte(`{"channel":"` + channel + `","data":` + string(payload) + `}`)
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.clients {
		if err := c.WriteMessage(websocket.TextMessage, msg); err != nil {
			_ = c.Close()
			delete(h.clients, c)
		}
	}
}

func (h *WSHub) ClientCount() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.clients)
}
