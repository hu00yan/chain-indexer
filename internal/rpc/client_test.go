package rpc

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/hu00yan/chain-indexer/internal/domain"
)

func TestFailoverAndRangeHalving(t *testing.T) {
	t.Parallel()
	var hits atomic.Int32
	primaryDown := true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		var req struct {
			Method string `json:"method"`
			Params []any  `json:"params"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		switch req.Method {
		case "eth_blockNumber":
			if primaryDown && hits.Load() < 2 {
				w.WriteHeader(http.StatusTooManyRequests)
				return
			}
			_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":"0x64"}`))
		case "eth_getLogs":
			params, _ := json.Marshal(req.Params)
			if primaryDown {
				// first endpoint returns range error once
				primaryDown = false
				_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"error":{"code":-32005,"message":"block range too large"}}`))
				return
			}
			_ = params
			_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":[]}`))
		default:
			_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":null}`))
		}
	}))
	defer srv.Close()

	p, _ := domain.Profile(domain.ChainBase)
	c := New(p, []string{srv.URL, srv.URL})
	c.SetLogWindow(100, 1, 100)

	n, err := c.BlockNumber(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if n != 100 {
		t.Fatalf("block %d", n)
	}

	_, err = c.GetLogs(context.Background(), 1, 50, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if c.LogWindow() >= 100 {
		t.Fatalf("expected window halved after range error, got %d", c.LogWindow())
	}
}

func TestMapHeader(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{
			"number":"0xa",
			"hash":"0xaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
			"parentHash":"0xbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
			"timestamp":"0x66"
		}}`))
	}))
	defer srv.Close()
	p, _ := domain.Profile(domain.ChainBase)
	c := New(p, []string{srv.URL})
	h, err := c.HeaderByNumber(context.Background(), 10)
	if err != nil {
		t.Fatal(err)
	}
	if h.BlockNumber != 10 {
		t.Fatalf("%d", h.BlockNumber)
	}
}
