package decoder

import (
	"fmt"
	"math/big"

	"github.com/hu00yan/chain-indexer/internal/domain"
	"github.com/shopspring/decimal"
)

// DepositDecoder decodes WETH9 Deposit(address indexed dst, uint256 wad).
type DepositDecoder struct {
	WhaleUSD decimal.Decimal
}

func (d DepositDecoder) Topic0() string { return TopicDeposit }

func (d DepositDecoder) Decode(log domain.RawLog, meta domain.DecodeMeta) (domain.DecodedEvent, error) {
	dst, err := addressFromTopic(log.Topic1)
	if err != nil {
		return domain.DecodedEvent{}, fmt.Errorf("deposit dst: %w", err)
	}
	data, err := padData(log.Data)
	if err != nil {
		return domain.DecodedEvent{}, err
	}
	wad, err := uint256Word(data, 0)
	if err != nil {
		return domain.DecodedEvent{}, err
	}
	return wethFlow(log, meta, domain.ZeroAddress, dst, wad, domain.TransferKindDeposit, d.WhaleUSD)
}

// WithdrawalDecoder decodes WETH9 Withdrawal(address indexed src, uint256 wad).
type WithdrawalDecoder struct {
	WhaleUSD decimal.Decimal
}

func (d WithdrawalDecoder) Topic0() string { return TopicWithdrawal }

func (d WithdrawalDecoder) Decode(log domain.RawLog, meta domain.DecodeMeta) (domain.DecodedEvent, error) {
	src, err := addressFromTopic(log.Topic1)
	if err != nil {
		return domain.DecodedEvent{}, fmt.Errorf("withdrawal src: %w", err)
	}
	data, err := padData(log.Data)
	if err != nil {
		return domain.DecodedEvent{}, err
	}
	wad, err := uint256Word(data, 0)
	if err != nil {
		return domain.DecodedEvent{}, err
	}
	return wethFlow(log, meta, src, domain.ZeroAddress, wad, domain.TransferKindWithdrawal, d.WhaleUSD)
}

func wethFlow(
	log domain.RawLog,
	meta domain.DecodeMeta,
	from, to string,
	wad *big.Int,
	kind domain.TransferKind,
	whaleUSD decimal.Decimal,
) (domain.DecodedEvent, error) {
	tokenAddr, err := domain.NormalizeAddress(log.Address)
	if err != nil {
		return domain.DecodedEvent{}, err
	}
	tok, ok := meta.Tokens[tokenAddr]
	if !ok {
		tok = domain.Token{Address: tokenAddr, Decimals: 18, IsWETH: true}
	}
	amount, err := domain.AmountFromRaw(wad, tok.Decimals)
	if err != nil {
		return domain.DecodedEvent{}, err
	}
	usd := amount.Mul(meta.EthUSD)
	thr := whaleUSD
	if thr.IsZero() {
		thr = domain.WhaleThresholdUSD
	}
	tr := &domain.TokenTransfer{
		ChainID:     log.ChainID,
		BlockNumber: log.BlockNumber,
		BlockTime:   log.BlockTime,
		TxHash:      log.TxHash,
		LogIndex:    log.LogIndex,
		Token:       tokenAddr,
		From:        from,
		To:          to,
		AmountRaw:   new(big.Int).Set(wad),
		Amount:      amount,
		USDValue:    usd,
		Kind:        kind,
		IsWhale:     domain.IsWhaleTransfer(usd, thr),
		IsReorged:   log.IsReorged,
	}
	return domain.DecodedEvent{Transfer: tr}, nil
}
