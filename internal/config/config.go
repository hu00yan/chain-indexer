package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/hu00yan/chain-indexer/internal/domain"
	"github.com/spf13/viper"
)

// Config is the unified process configuration (env overrides file).
type Config struct {
	Service string `mapstructure:"service"`

	ChainID        int64    `mapstructure:"chain_id"`
	RPCEndpoints   []string `mapstructure:"rpc_endpoints"`
	BackfillBlocks uint64   `mapstructure:"backfill_blocks"`

	DatabaseURL string `mapstructure:"database_url"`
	RedisURL    string `mapstructure:"redis_url"`

	HTTPAddr     string  `mapstructure:"http_addr"`
	ProbeAddr    string  `mapstructure:"probe_addr"`
	LogLevel            string   `mapstructure:"log_level"`
	LogFormat           string   `mapstructure:"log_format"`
	ShutdownSec         int      `mapstructure:"shutdown_timeout_sec"`
	WhaleUSD            string   `mapstructure:"whale_usd_threshold"`
	RateLimitRPS        float64  `mapstructure:"rate_limit_rps"`
	AllowMemoryFallback bool     `mapstructure:"allow_memory_fallback"`
	TrustProxy          bool     `mapstructure:"trust_proxy"`
	CORSOrigins         []string `mapstructure:"cors_origins"`
	AdminToken          string   `mapstructure:"admin_token"`
}

// Defaults returns Base-oriented defaults (public RPC, no private keys).
func Defaults() Config {
	p, _ := domain.Profile(domain.DefaultChainID)
	return Config{
		Service:        "chain-indexer",
		ChainID:        domain.DefaultChainID,
		RPCEndpoints:   append([]string{}, p.PublicRPCEndpoints...),
		BackfillBlocks: 5000,
		// DB credentials keep legacy role name for existing local volumes.
		DatabaseURL:  "postgres://chainscope:chainscope@localhost:5432/chainscope?sslmode=disable",
		RedisURL:     "redis://localhost:6379/0",
		HTTPAddr:     ":8080",
		ProbeAddr:    ":8081",
		LogLevel:     "info",
		LogFormat:    "json",
		ShutdownSec:  20,
		WhaleUSD:     "10000",
		RateLimitRPS: 100,
	}
}

// Load reads config from optional file + environment (CHAIN_INDEXER_*).
// Environment variables take precedence over the file.
func Load(configFile string) (Config, error) {
	v := viper.New()
	cfg := Defaults()

	v.SetDefault("service", cfg.Service)
	v.SetDefault("chain_id", cfg.ChainID)
	v.SetDefault("rpc_endpoints", cfg.RPCEndpoints)
	v.SetDefault("backfill_blocks", cfg.BackfillBlocks)
	v.SetDefault("database_url", cfg.DatabaseURL)
	v.SetDefault("redis_url", cfg.RedisURL)
	v.SetDefault("http_addr", cfg.HTTPAddr)
	v.SetDefault("probe_addr", cfg.ProbeAddr)
	v.SetDefault("log_level", cfg.LogLevel)
	v.SetDefault("log_format", cfg.LogFormat)
	v.SetDefault("shutdown_timeout_sec", cfg.ShutdownSec)
	v.SetDefault("whale_usd_threshold", cfg.WhaleUSD)
	v.SetDefault("rate_limit_rps", cfg.RateLimitRPS)
	v.SetDefault("allow_memory_fallback", cfg.AllowMemoryFallback)
	v.SetDefault("trust_proxy", cfg.TrustProxy)
	v.SetDefault("cors_origins", cfg.CORSOrigins)
	v.SetDefault("admin_token", cfg.AdminToken)

	// CHAIN_INDEXER_* via AutomaticEnv. Do NOT BindEnv multi-aliases here:
	// viper BindEnv with several names can zero-out file values when env is unset.
	v.SetEnvPrefix("CHAIN_INDEXER")
	v.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
	v.AutomaticEnv()
	_ = v.BindEnv("backfill_blocks", "BACKFILL_BLOCKS") // unprefixed ops alias

	if configFile != "" {
		v.SetConfigFile(configFile)
		v.SetConfigType("yaml")
		if err := v.ReadInConfig(); err != nil {
			return Config{}, fmt.Errorf("read config: %w", err)
		}
	}

	var out Config
	if err := v.Unmarshal(&out); err != nil {
		return Config{}, fmt.Errorf("unmarshal config: %w", err)
	}
	applyEnvOverrides(&out)

	// Allow comma-separated RPC list from env when viper leaves a single element.
	if len(out.RPCEndpoints) == 1 && strings.Contains(out.RPCEndpoints[0], ",") {
		parts := strings.Split(out.RPCEndpoints[0], ",")
		out.RPCEndpoints = out.RPCEndpoints[:0]
		for _, p := range parts {
			p = strings.TrimSpace(p)
			if p != "" {
				out.RPCEndpoints = append(out.RPCEndpoints, p)
			}
		}
	}
	if len(out.RPCEndpoints) == 0 {
		p, err := domain.Profile(out.ChainID)
		if err != nil {
			return Config{}, err
		}
		out.RPCEndpoints = append([]string{}, p.PublicRPCEndpoints...)
	}
	if out.ShutdownSec <= 0 {
		out.ShutdownSec = 20
	}
	return out, nil
}

// applyEnvOverrides ensures explicit CHAIN_INDEXER_* and common unprefixed ops env vars win over file values.
func applyEnvOverrides(cfg *Config) {
	if v := firstEnv("CHAIN_INDEXER_CHAIN_ID", "CHAIN_ID"); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			cfg.ChainID = n
		}
	}
	if v := firstEnv("CHAIN_INDEXER_LOG_LEVEL"); v != "" {
		cfg.LogLevel = v
	}
	if v := firstEnv("CHAIN_INDEXER_DATABASE_URL", "DATABASE_URL"); v != "" {
		cfg.DatabaseURL = v
	}
	if v := firstEnv("CHAIN_INDEXER_REDIS_URL", "REDIS_URL"); v != "" {
		cfg.RedisURL = v
	}
	if v := firstEnv("CHAIN_INDEXER_HTTP_ADDR"); v != "" {
		cfg.HTTPAddr = v
	}
	if v := firstEnv("CHAIN_INDEXER_PROBE_ADDR"); v != "" {
		cfg.ProbeAddr = v
	}
	if v := firstEnv("CHAIN_INDEXER_RPC_ENDPOINTS"); v != "" {
		cfg.RPCEndpoints = splitCSV(v)
	}
	if v := firstEnv("CHAIN_INDEXER_BACKFILL_BLOCKS", "BACKFILL_BLOCKS"); v != "" {
		if n, err := strconv.ParseUint(v, 10, 64); err == nil {
			cfg.BackfillBlocks = n
		}
	}
	if v := firstEnv("CHAIN_INDEXER_RATE_LIMIT_RPS"); v != "" {
		if n, err := strconv.ParseFloat(v, 64); err == nil {
			cfg.RateLimitRPS = n
		}
	}
	if v := firstEnv("CHAIN_INDEXER_ALLOW_MEMORY_FALLBACK"); v != "" {
		if b, err := strconv.ParseBool(v); err == nil {
			cfg.AllowMemoryFallback = b
		}
	}
	if v := firstEnv("CHAIN_INDEXER_TRUST_PROXY"); v != "" {
		if b, err := strconv.ParseBool(v); err == nil {
			cfg.TrustProxy = b
		}
	}
	if v := firstEnv("CHAIN_INDEXER_CORS_ORIGINS"); v != "" {
		cfg.CORSOrigins = splitCSV(v)
	}
	if v := firstEnv("CHAIN_INDEXER_ADMIN_TOKEN"); v != "" {
		cfg.AdminToken = v
	}
}

func firstEnv(keys ...string) string {
	for _, k := range keys {
		if v := os.Getenv(k); v != "" {
			return v
		}
	}
	return ""
}

func splitCSV(s string) []string {
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

// ShutdownTimeout returns the graceful stop duration.
func (c Config) ShutdownTimeout() time.Duration {
	return time.Duration(c.ShutdownSec) * time.Second
}
