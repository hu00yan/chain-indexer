package metrics

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRegistryHandler(t *testing.T) {
	t.Parallel()
	m := New("test")
	m.BlocksIndexed.WithLabelValues("8453").Inc()
	m.WSConnections.Set(3)

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	m.Handler().ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("status %d", rr.Code)
	}
	body, _ := io.ReadAll(rr.Body)
	s := string(body)
	if !strings.Contains(s, "chain_indexer_blocks_indexed_total") {
		t.Fatalf("missing metric: %s", s)
	}
}
