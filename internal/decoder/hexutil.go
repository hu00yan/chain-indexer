package decoder

import (
	"encoding/hex"
	"fmt"
	"math/big"
	"strings"

	"github.com/hu00yan/chain-indexer/internal/domain"
)

func strip0x(s string) string {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "0x") || strings.HasPrefix(s, "0X") {
		return s[2:]
	}
	return s
}

func decodeHex(s string) ([]byte, error) {
	b, err := hex.DecodeString(strip0x(s))
	if err != nil {
		return nil, fmt.Errorf("hex decode: %w", err)
	}
	return b, nil
}

// addressFromTopic extracts a 20-byte address from a 32-byte topic word.
func addressFromTopic(topic string) (string, error) {
	b, err := decodeHex(topic)
	if err != nil {
		return "", err
	}
	if len(b) != 32 {
		return "", fmt.Errorf("topic length %d", len(b))
	}
	return domain.NormalizeAddress("0x" + hex.EncodeToString(b[12:]))
}

func uint256Word(data []byte, wordIndex int) (*big.Int, error) {
	start := wordIndex * 32
	end := start + 32
	if end > len(data) {
		return nil, fmt.Errorf("data too short for word %d (len=%d)", wordIndex, len(data))
	}
	return new(big.Int).SetBytes(data[start:end]), nil
}

func int256Word(data []byte, wordIndex int) (*big.Int, error) {
	u, err := uint256Word(data, wordIndex)
	if err != nil {
		return nil, err
	}
	// Two's complement if high bit set.
	if u.Bit(255) == 1 {
		max := new(big.Int).Lsh(big.NewInt(1), 256)
		u.Sub(u, max)
	}
	return u, nil
}

func padData(dataHex string) ([]byte, error) {
	b, err := decodeHex(dataHex)
	if err != nil {
		return nil, err
	}
	return b, nil
}
