package domain

import (
	"fmt"
	"strings"
)

const (
	// ZeroAddress is the EVM zero address used for Mint (from) / Burn (to).
	ZeroAddress = "0x0000000000000000000000000000000000000000"
	// Multicall3 is the canonical Multicall3 deployment shared across EVM L2s.
	Multicall3 = "0xca11bde05977b3631167028862be2a173976ca11"
)

// NormalizeAddress lowercases and validates a 20-byte EVM address (0x + 40 hex).
// All addresses entering domain models, SQL, or Redis MUST pass through this helper.
func NormalizeAddress(addr string) (string, error) {
	a := strings.TrimSpace(addr)
	if a == "" {
		return "", fmt.Errorf("empty address")
	}
	if !strings.HasPrefix(a, "0x") && !strings.HasPrefix(a, "0X") {
		a = "0x" + a
	}
	a = strings.ToLower(a)
	if len(a) != 42 {
		return "", fmt.Errorf("invalid address length: %q", addr)
	}
	for _, c := range a[2:] {
		if !isHex(c) {
			return "", fmt.Errorf("invalid address hex: %q", addr)
		}
	}
	return a, nil
}

// MustNormalizeAddress panics on invalid input; for compile-time seed constants only.
func MustNormalizeAddress(addr string) string {
	out, err := NormalizeAddress(addr)
	if err != nil {
		panic(err)
	}
	return out
}

// NormalizeTxHash lowercases and validates a 32-byte transaction / block hash.
func NormalizeTxHash(hash string) (string, error) {
	h := strings.TrimSpace(hash)
	if h == "" {
		return "", fmt.Errorf("empty hash")
	}
	if !strings.HasPrefix(h, "0x") && !strings.HasPrefix(h, "0X") {
		h = "0x" + h
	}
	h = strings.ToLower(h)
	if len(h) != 66 {
		return "", fmt.Errorf("invalid hash length: %q", hash)
	}
	for _, c := range h[2:] {
		if !isHex(c) {
			return "", fmt.Errorf("invalid hash hex: %q", hash)
		}
	}
	return h, nil
}

// MustNormalizeTxHash panics on invalid input; for tests and seed fixtures.
func MustNormalizeTxHash(hash string) string {
	out, err := NormalizeTxHash(hash)
	if err != nil {
		panic(err)
	}
	return out
}

// IsZeroAddress reports whether addr is the zero address (after normalization).
func IsZeroAddress(addr string) bool {
	n, err := NormalizeAddress(addr)
	if err != nil {
		return false
	}
	return n == ZeroAddress
}

func isHex(c rune) bool {
	return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')
}
