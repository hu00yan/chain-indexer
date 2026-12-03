package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDefaultsBase(t *testing.T) {
	t.Parallel()
	cfg := Defaults()
	if cfg.ChainID != 8453 {
		t.Fatalf("chain %d", cfg.ChainID)
	}
	if len(cfg.RPCEndpoints) < 3 {
		t.Fatal("need public RPC pool")
	}
	for _, ep := range cfg.RPCEndpoints {
		if ep == "" {
			t.Fatal("empty endpoint")
		}
	}
}

func TestLoadEnvOverrides(t *testing.T) {
	t.Setenv("CHAIN_INDEXER_CHAIN_ID", "42161")
	t.Setenv("CHAIN_INDEXER_LOG_LEVEL", "debug")
	t.Setenv("BACKFILL_BLOCKS", "100")
	cfg, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ChainID != 42161 {
		t.Fatalf("chain %d", cfg.ChainID)
	}
	if cfg.LogLevel != "debug" {
		t.Fatalf("level %s", cfg.LogLevel)
	}
	if cfg.BackfillBlocks != 100 {
		t.Fatalf("backfill %d", cfg.BackfillBlocks)
	}
}

func TestLoadFileThenEnvWins(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "cfg.yaml")
	content := "chain_id: 1\nlog_level: warn\nhttp_addr: \":9090\"\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	// Ensure no chain override from sibling tests / shell env.
	_ = os.Unsetenv("CHAIN_INDEXER_CHAIN_ID")
	_ = os.Unsetenv("CHAIN_ID")
	t.Setenv("CHAIN_INDEXER_LOG_LEVEL", "error")
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ChainID != 1 {
		t.Fatalf("chain %d", cfg.ChainID)
	}
	if cfg.LogLevel != "error" {
		t.Fatalf("env should win: %s", cfg.LogLevel)
	}
	if cfg.HTTPAddr != ":9090" {
		t.Fatalf("http %s", cfg.HTTPAddr)
	}
}
