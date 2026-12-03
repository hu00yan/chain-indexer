package domain

import "errors"

var (
	// ErrNoETHUSD indicates the USD anchor could not price WETH.
	ErrNoETHUSD = errors.New("eth usd unavailable")
)
