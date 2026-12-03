package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/hu00yan/chain-indexer/internal/domain"
	"github.com/hu00yan/chain-indexer/internal/indexer"
	"github.com/spf13/cobra"
)

// mockrpc serves a fast in-memory eth JSON-RPC with optional fork injection.
func main() {
	var (
		addr    string
		forkAt  uint64
		chainID int64
		blocks  uint64
	)
	root := &cobra.Command{
		Use:   "mockrpc",
		Short: "High-speed block replay + fork injector for chain-indexer tests",
		RunE: func(cmd *cobra.Command, args []string) error {
			return serve(addr, chainID, blocks, forkAt)
		},
	}
	root.Flags().StringVar(&addr, "addr", ":8545", "listen address")
	root.Flags().Int64Var(&chainID, "chain-id", domain.ChainBase, "chain id")
	root.Flags().Uint64Var(&blocks, "blocks", 200, "canonical blocks to seed")
	root.Flags().Uint64Var(&forkAt, "fork-at", 0, "if >0, flip block hash at this height after 3s")
	if err := root.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

type state struct {
	mu   sync.RWMutex
	tip  uint64
	hdrs map[uint64]domain.SyncBlock
}

func serve(addr string, chainID int64, blocks, forkAt uint64) error {
	st := &state{hdrs: map[uint64]domain.SyncBlock{}}
	parent := indexer.HashFor("genesis")
	for i := uint64(1); i <= blocks; i++ {
		h := indexer.HashFor(fmt.Sprintf("b-%d", i))
		st.hdrs[i] = indexer.Block(chainID, i, h, parent)
		parent = h
		st.tip = i
	}

	if forkAt > 0 && forkAt <= blocks {
		go func() {
			time.Sleep(3 * time.Second)
			st.mu.Lock()
			defer st.mu.Unlock()
			prev := st.hdrs[forkAt-1]
			st.hdrs[forkAt] = indexer.Block(chainID, forkAt, indexer.HashFor(fmt.Sprintf("fork-%d", forkAt)), prev.BlockHash)
			// rebuild children
			p := st.hdrs[forkAt].BlockHash
			for i := forkAt + 1; i <= st.tip; i++ {
				st.hdrs[i] = indexer.Block(chainID, i, indexer.HashFor(fmt.Sprintf("b-%d-post", i)), p)
				p = st.hdrs[i].BlockHash
			}
			fmt.Fprintf(os.Stderr, "injected fork at block %d\n", forkAt)
		}()
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Method string            `json:"method"`
			Params []json.RawMessage `json:"params"`
			ID     any               `json:"id"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		st.mu.RLock()
		defer st.mu.RUnlock()
		var result any
		switch req.Method {
		case "eth_blockNumber":
			result = fmt.Sprintf("0x%x", st.tip)
		case "eth_getBlockByNumber":
			var tag string
			_ = json.Unmarshal(req.Params[0], &tag)
			n := parseTag(tag, st.tip)
			h := st.hdrs[n]
			result = map[string]any{
				"number":     fmt.Sprintf("0x%x", h.BlockNumber),
				"hash":       h.BlockHash,
				"parentHash": h.ParentHash,
				"timestamp":  fmt.Sprintf("0x%x", h.BlockTime.Unix()),
			}
		case "eth_getLogs":
			result = []any{}
		default:
			result = nil
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"jsonrpc": "2.0", "id": req.ID, "result": result,
		})
	})
	fmt.Fprintf(os.Stderr, "mockrpc listening on %s tip=%d\n", addr, st.tip)
	return http.ListenAndServe(addr, mux)
}

func parseTag(tag string, tip uint64) uint64 {
	if tag == "latest" || tag == "" {
		return tip
	}
	var n uint64
	_, _ = fmt.Sscanf(tag, "0x%x", &n)
	return n
}
