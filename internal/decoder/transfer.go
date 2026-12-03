package decoder

import (
	"fmt"
	"math/big"

	"github.com/hu00yan/chain-indexer/internal/domain"
	"github.com/shopspring/decimal"
)

// TransferDecoder decodes ERC-20 Transfer and classifies Mint/Burn.
type TransferDecoder struct {
	WhaleUSD decimal.Decimal
}

func (d TransferDecoder) Topic0() string { return TopicTransfer }

func (d TransferDecoder) Decode(log domain.RawLog, meta domain.DecodeMeta) (domain.DecodedEvent, error) {
	from, err := addressFromTopic(log.Topic1)
	if err != nil {
		return domain.DecodedEvent{}, fmt.Errorf("transfer from: %w", err)
	}
	to, err := addressFromTopic(log.Topic2)
	if err != nil {
		return domain.DecodedEvent{}, fmt.Errorf("transfer to: %w", err)
	}
	data, err := padData(log.Data)
	if err != nil {
		return domain.DecodedEvent{}, err
	}
	amountRaw, err := uint256Word(data, 0)
	if err != nil {
		return domain.DecodedEvent{}, err
	}

	tokenAddr, err := domain.NormalizeAddress(log.Address)
	if err != nil {
		return domain.DecodedEvent{}, err
	}
	tok, ok := meta.Tokens[tokenAddr]
	if !ok {
		tok = domain.Token{Address: tokenAddr, Decimals: 18}
	}
	amount, err := domain.AmountFromRaw(amountRaw, tok.Decimals)
	if err != nil {
		return domain.DecodedEvent{}, err
	}

	kind := domain.TransferKindTransfer
	switch {
	case domain.IsZeroAddress(from):
		kind = domain.TransferKindMint
	case domain.IsZeroAddress(to):
		kind = domain.TransferKindBurn
	}

	usd := decimal.Zero
	if !meta.EthUSD.IsZero() && tok.IsStable {
		usd = amount
	} else if !meta.EthUSD.IsZero() && tok.IsWETH {
		usd = amount.Mul(meta.EthUSD)
	}
	// Non-WETH/non-stable priced later by oracle/processor; leave 0 here if unknown.

	whaleThr := d.WhaleUSD
	if whaleThr.IsZero() {
		whaleThr = domain.WhaleThresholdUSD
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
		AmountRaw:   new(big.Int).Set(amountRaw),
		Amount:      amount,
		USDValue:    usd,
		Kind:        kind,
		IsWhale:     domain.IsWhaleTransfer(usd, whaleThr),
		IsReorged:   log.IsReorged,
	}
	return domain.DecodedEvent{Transfer: tr}, nil
}
