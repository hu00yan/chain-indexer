package app

import (
	"net/http"
	"testing"
	"time"
)

func TestBootstrapAndProbes(t *testing.T) {
	t.Setenv("CHAIN_INDEXER_PROBE_ADDR", "127.0.0.1:18081")
	rt, err := Bootstrap("test", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := rt.StartProbes(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	var last error
	for time.Now().Before(deadline) {
		resp, err := http.Get("http://127.0.0.1:18081/healthz")
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return
			}
			last = err
		} else {
			last = err
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("probes not up: %v", last)
}
