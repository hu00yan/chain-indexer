package decoder

import (
	"fmt"
	"strings"
	"sync"

	"github.com/hu00yan/chain-indexer/internal/domain"
	"github.com/shopspring/decimal"
)

// Registry is a pluggable topic0 → decoder map.
type Registry struct {
	mu   sync.RWMutex
	byT0 map[string]domain.TopicDecoder
}

// NewRegistry creates an empty registry.
func NewRegistry() *Registry {
	return &Registry{byT0: make(map[string]domain.TopicDecoder)}
}

// DefaultRegistry registers ERC20 / WETH / UniV2 / UniV3 decoders.
func DefaultRegistry(whaleUSD decimal.Decimal) *Registry {
	r := NewRegistry()
	r.Register(TransferDecoder{WhaleUSD: whaleUSD})
	r.Register(DepositDecoder{WhaleUSD: whaleUSD})
	r.Register(WithdrawalDecoder{WhaleUSD: whaleUSD})
	r.Register(UniV2SwapDecoder{})
	r.Register(UniV2SyncDecoder{})
	r.Register(UniV3SwapDecoder{})
	return r
}

func (r *Registry) Register(d domain.TopicDecoder) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.byT0[strings.ToLower(d.Topic0())] = d
}

func (r *Registry) Decode(log domain.RawLog, meta domain.DecodeMeta) (domain.DecodedEvent, bool, error) {
	r.mu.RLock()
	d, ok := r.byT0[strings.ToLower(log.Topic0)]
	r.mu.RUnlock()
	if !ok {
		return domain.DecodedEvent{}, false, nil
	}
	ev, err := d.Decode(log, meta)
	if err != nil {
		return domain.DecodedEvent{}, true, fmt.Errorf("decode %s: %w", log.Topic0, err)
	}
	return ev, true, nil
}

var _ domain.DecoderRegistry = (*Registry)(nil)
