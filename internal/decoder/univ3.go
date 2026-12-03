package decoder

import (
	"fmt"

	"github.com/hu00yan/chain-indexer/internal/domain"
)

// UniV3SwapDecoder decodes Uniswap V3 Swap with sqrtPriceX96 pricing.
// event Swap(
//
//	address indexed sender,
//	address indexed recipient,
//	int256 amount0,
//	int256 amount1,
//	uint160 sqrtPriceX96,
//	uint128 liquidity,
//	int24 tick
//
// )
type UniV3SwapDecoder struct{}

func (UniV3SwapDecoder) Topic0() string { return TopicUniV3Swap }

func (UniV3SwapDecoder) Decode(log domain.RawLog, meta domain.DecodeMeta) (domain.DecodedEvent, error) {
	sender, err := addressFromTopic(log.Topic1)
	if err != nil {
		return domain.DecodedEvent{}, err
	}
	recipient, err := addressFromTopic(log.Topic2)
	if err != nil {
		return domain.DecodedEvent{}, err
	}
	data, err := padData(log.Data)
	if err != nil {
		return domain.DecodedEvent{}, err
	}
	amount0, err := int256Word(data, 0)
	if err != nil {
		return domain.DecodedEvent{}, err
	}
	amount1, err := int256Word(data, 1)
	if err != nil {
		return domain.DecodedEvent{}, err
	}
	sqrtPriceX96, err := uint256Word(data, 2)
	if err != nil {
		return domain.DecodedEvent{}, err
	}
	liquidity, err := uint256Word(data, 3)
	if err != nil {
		return domain.DecodedEvent{}, err
	}
	tickBI, err := int256Word(data, 4)
	if err != nil {
		return domain.DecodedEvent{}, err
	}
	tick := int32(tickBI.Int64())

	poolAddr, err := domain.NormalizeAddress(log.Address)
	if err != nil {
		return domain.DecodedEvent{}, err
	}
	pool, ok := meta.Pools[poolAddr]
	if !ok {
		return domain.DecodedEvent{}, fmt.Errorf("unknown univ3 pool %s", poolAddr)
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

	priceT1PerT0, err := domain.PriceFromSqrtPriceX96(sqrtPriceX96, t0.Decimals, t1.Decimals)
	if err != nil {
		return domain.DecodedEvent{}, err
	}
	_, price0USD, price1USD, vol := PriceFromSqrtAndAnchor(priceT1PerT0, amt0, amt1, t0, t1, meta.EthUSD, pool)

	sw := &domain.DexSwap{
		ChainID:         log.ChainID,
		BlockNumber:     log.BlockNumber,
		BlockTime:       log.BlockTime,
		TxHash:          log.TxHash,
		LogIndex:        log.LogIndex,
		Pool:            poolAddr,
		Style:           domain.PoolStyleUniV3,
		Sender:          sender,
		Recipient:       recipient,
		Amount0Raw:      amount0,
		Amount1Raw:      amount1,
		Amount0:         amt0,
		Amount1:         amt1,
		PriceToken1Per0: priceT1PerT0,
		PriceUSDToken0:  price0USD,
		PriceUSDToken1:  price1USD,
		VolumeUSD:       vol,
		SqrtPriceX96:    sqrtPriceX96,
		Liquidity:       liquidity,
		Tick:            tick,
		IsReorged:       log.IsReorged,
	}
	return domain.DecodedEvent{Swap: sw}, nil
}
