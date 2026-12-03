package domain

import "testing"

func TestNormalizeAddress(t *testing.T) {
	t.Parallel()
	cases := []struct {
		in      string
		want    string
		wantErr bool
	}{
		{"0x4200000000000000000000000000000000000006", "0x4200000000000000000000000000000000000006", false},
		{"0x833589fCD6eDb6E08f4c7C32D4f71b54bdA02913", "0x833589fcd6edb6e08f4c7c32d4f71b54bda02913", false},
		{"833589fCD6eDb6E08f4c7C32D4f71b54bdA02913", "0x833589fcd6edb6e08f4c7c32d4f71b54bda02913", false},
		{"", "", true},
		{"0x1234", "", true},
		{"0xGG00000000000000000000000000000000000000", "", true},
	}
	for _, tc := range cases {
		got, err := NormalizeAddress(tc.in)
		if tc.wantErr {
			if err == nil {
				t.Fatalf("NormalizeAddress(%q) expected error", tc.in)
			}
			continue
		}
		if err != nil {
			t.Fatalf("NormalizeAddress(%q): %v", tc.in, err)
		}
		if got != tc.want {
			t.Fatalf("NormalizeAddress(%q)=%q want %q", tc.in, got, tc.want)
		}
	}
}

func TestNormalizeTxHash(t *testing.T) {
	t.Parallel()
	in := "0xABCDEF0123456789ABCDEF0123456789ABCDEF0123456789ABCDEF0123456789"
	got, err := NormalizeTxHash(in)
	if err != nil {
		t.Fatal(err)
	}
	want := "0xabcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789"
	if got != want {
		t.Fatalf("got %s want %s", got, want)
	}
}

func TestIsZeroAddress(t *testing.T) {
	t.Parallel()
	if !IsZeroAddress(ZeroAddress) {
		t.Fatal("expected zero")
	}
	if !IsZeroAddress("0x0000000000000000000000000000000000000000") {
		t.Fatal("expected zero mixed")
	}
	if IsZeroAddress("0x4200000000000000000000000000000000000006") {
		t.Fatal("WETH is not zero")
	}
}

func TestBaseSeedsNormalized(t *testing.T) {
	t.Parallel()
	for _, tok := range BaseMainnetTokens() {
		n, err := NormalizeAddress(tok.Address)
		if err != nil || n != tok.Address {
			t.Fatalf("token %s not normalized: %v", tok.Symbol, err)
		}
		if tok.ChainID != ChainBase {
			t.Fatalf("token %s wrong chain", tok.Symbol)
		}
	}
	for _, p := range BaseMainnetPools() {
		if p.Address != MustNormalizeAddress(p.Address) {
			t.Fatalf("pool not normalized: %s", p.Address)
		}
	}
	wl := WhitelistAddresses(BaseMainnetTokens(), BaseMainnetPools())
	if len(wl) < 6 {
		t.Fatalf("whitelist too small: %d", len(wl))
	}
}
