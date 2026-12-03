package decoder

import (
	"fmt"
	"math/big"

	"github.com/hu00yan/chain-indexer/internal/domain"
	"github.com/shopspring/decimal"
)

// UniV2SwapDecoder decodes Uniswap V2 Swap.
// event Swap(address indexed sender, uint amount0In, uint amount1In, uint amount0Out, uint amount1Out, address indexed to)
type UniV2SwapDecoder struct{}

func (UniV2SwapDecoder) Topic0() string { return TopicUniV2Swap }

func (UniV2SwapDecoder) Decode(log domain.RawLog, meta domain.DecodeMeta) (domain.DecodedEvent, error) {
	sender, err := addressFromTopic(log.Topic1)
	if err != nil {
		return domain.DecodedEvent{}, err
	}
	to, err := addressFromTopic(log.Topic2)
	if err != nil {
		return domain.DecodedEvent{}, err
	}
	data, err := padData(log.Data)
	if err != nil {
		return domain.DecodedEvent{}, err
	}
	a0In, err := uint256Word(data, 0)
	if err != nil {
		return domain.DecodedEvent{}, err
	}
	a1In, err := uint256Word(data, 1)
	if err != nil {
		return domain.DecodedEvent{}, err
	}
	a0Out, err := uint256Word(data, 2)
	if err != nil {
		return domain.DecodedEvent{}, err
	}
	a1Out, err := uint256Word(data, 3)
	if err != nil {
		return domain.DecodedEvent{}, err
	}

	// Net signed amounts: positive = pool received (in), negative = pool sent (out) — V3 convention.
	amount0 := new(big.Int).Sub(a0In, a0Out)
	amount1 := new(big.Int).Sub(a1In, a1Out)

	poolAddr, err := domain.NormalizeAddress(log.Address)
	if err != nil {
		return domain.DecodedEvent{}, err
	}
	pool, ok := meta.Pools[poolAddr]
	if !ok {
		return domain.DecodedEvent{}, fmt.Errorf("unknown univ2 pool %s", poolAddr)
	}
	t0, ok0 := meta.Tokens[pool.Token0]
	t1, ok1 := meta.Tokens[pool.Token1]
	if !ok0 || !ok1 {
		return domain.DecodedEvent{}, fmt.Errorf("missing tokens for pool %s", poolAddr)
	}
	amt0, err := domain.AmountFromSignedRaw(amount0, t0.Decimals)
	if err != nil {
		return domain.DecodedEvent{}, err
	}
	amt1, err := domain.AmountFromSignedRaw(amount1, t1.Decimals)
	if err != nil {
		return domain.DecodedEvent{}, err
	}

	price, price0USD, price1USD, vol := PriceSwapUSD(amt0, amt1, t0, t1, meta.EthUSD)

	sw := &domain.DexSwap{
		ChainID:         log.ChainID,
		BlockNumber:     log.BlockNumber,
		BlockTime:       log.BlockTime,
		TxHash:          log.TxHash,
		LogIndex:        log.LogIndex,
		Pool:            poolAddr,
		Style:           domain.PoolStyleUniV2,
		Sender:          sender,
		Recipient:       to,
		Amount0Raw:      amount0,
		Amount1Raw:      amount1,
		Amount0:         amt0,
		Amount1:         amt1,
		PriceToken1Per0: price,
		PriceUSDToken0:  price0USD,
		PriceUSDToken1:  price1USD,
		VolumeUSD:       vol,
		IsReorged:       log.IsReorged,
	}
	return domain.DecodedEvent{Swap: sw}, nil
}

// UniV2SyncDecoder decodes Sync(uint112 reserve0, uint112 reserve1).
type UniV2SyncDecoder struct{}

func (UniV2SyncDecoder) Topic0() string { return TopicUniV2Sync }

func (UniV2SyncDecoder) Decode(log domain.RawLog, meta domain.DecodeMeta) (domain.DecodedEvent, error) {
	data, err := padData(log.Data)
	if err != nil {
		return domain.DecodedEvent{}, err
	}
	r0, err := uint256Word(data, 0)
	if err != nil {
		return domain.DecodedEvent{}, err
	}
	r1, err := uint256Word(data, 1)
	if err != nil {
		return domain.DecodedEvent{}, err
	}
	poolAddr, err := domain.NormalizeAddress(log.Address)
	if err != nil {
		return domain.DecodedEvent{}, err
	}
	_ = meta
	return domain.DecodedEvent{Sync: &domain.PoolSync{
		ChainID:     log.ChainID,
		BlockNumber: log.BlockNumber,
		BlockTime:   log.BlockTime,
		TxHash:      log.TxHash,
		LogIndex:    log.LogIndex,
		Pool:        poolAddr,
		Reserve0:    r0,
		Reserve1:    r1,
		IsReorged:   log.IsReorged,
	}}, nil
}

// PriceFromReserves computes token1 per token0 from V2 reserves (human units).
func PriceFromReserves(reserve0, reserve1 *big.Int, dec0, dec1 uint8) (decimal.Decimal, error) {
	a0, err := domain.AmountFromRaw(reserve0, dec0)
	if err != nil {
		return decimal.Zero, err
	}
	a1, err := domain.AmountFromRaw(reserve1, dec1)
	if err != nil {
		return decimal.Zero, err
	}
	if a0.IsZero() {
		return decimal.Zero, fmt.Errorf("zero reserve0")
	}
	return a1.Div(a0), nil
}
