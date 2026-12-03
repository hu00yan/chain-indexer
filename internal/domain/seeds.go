package domain

// BaseMainnetTokens are curated high-liquidity Base assets (not the whole chain).
// Base has tens of thousands of tokens; the product indexes a watchlist with verified pools.
func BaseMainnetTokens() []Token {
	return []Token{
		{
			ChainID: ChainBase, Address: MustNormalizeAddress("0x4200000000000000000000000000000000000006"),
			Symbol: "WETH", Name: "Wrapped Ether", Decimals: 18, IsWETH: true,
		},
		{
			ChainID: ChainBase, Address: MustNormalizeAddress("0x833589fCD6eDb6E08f4c7C32D4f71b54bdA02913"),
			Symbol: "USDC", Name: "USD Coin", Decimals: 6, IsStable: true,
		},
		{
			ChainID: ChainBase, Address: MustNormalizeAddress("0xcbB7C0000aB88B473b1f5aFd9ef808440eed33Bf"),
			Symbol: "cbBTC", Name: "Coinbase Wrapped BTC", Decimals: 8,
		},
		{
			ChainID: ChainBase, Address: MustNormalizeAddress("0x940181a94A35A4569E4529A3CDfB74e38FD98631"),
			Symbol: "AERO", Name: "Aerodrome", Decimals: 18,
		},
		{
			ChainID: ChainBase, Address: MustNormalizeAddress("0x532f27101965dd16442E59d40670FaF5eBB142E4"),
			Symbol: "BRETT", Name: "Brett", Decimals: 18,
		},
		{
			ChainID: ChainBase, Address: MustNormalizeAddress("0x4ed4E862860beD51a9570b96d89aF5E1B0Efefed"),
			Symbol: "DEGEN", Name: "Degen", Decimals: 18,
		},
		{
			ChainID: ChainBase, Address: MustNormalizeAddress("0x0b3e328455c4059EEb9e3f84b5543F74e24e7E1b"),
			Symbol: "VIRTUAL", Name: "Virtual Protocol", Decimals: 18,
		},
		{
			ChainID: ChainBase, Address: MustNormalizeAddress("0xac1Bd2486aAF3B5C0fc3Fd868558b082a531B2B4"),
			Symbol: "TOSHI", Name: "Toshi", Decimals: 18,
		},
		{
			ChainID: ChainBase, Address: MustNormalizeAddress("0xA88594D404727625A9437C3f886c7643872296AE"),
			Symbol: "WELL", Name: "Moonwell", Decimals: 18,
		},
		{
			ChainID: ChainBase, Address: MustNormalizeAddress("0x60a3E35Cc302bFA44Cb288Bc5a4F316Fdb1adb42"),
			Symbol: "EURC", Name: "Euro Coin", Decimals: 6, IsStable: true,
		},
		{
			ChainID: ChainBase, Address: MustNormalizeAddress("0x50c5725949A6F0c72E6C4a641F24049ADb866A7A"),
			Symbol: "DAI", Name: "Dai Stablecoin", Decimals: 18, IsStable: true,
		},
	}
}

// BaseMainnetPools are on-chain verified pools (bytecode + token0/token1 checked).
func BaseMainnetPools() []Pool {
	weth := MustNormalizeAddress("0x4200000000000000000000000000000000000006")
	usdc := MustNormalizeAddress("0x833589fCD6eDb6E08f4c7C32D4f71b54bdA02913")
	cbbtc := MustNormalizeAddress("0xcbB7C0000aB88B473b1f5aFd9ef808440eed33Bf")
	aero := MustNormalizeAddress("0x940181a94A35A4569E4529A3CDfB74e38FD98631")
	brett := MustNormalizeAddress("0x532f27101965dd16442E59d40670FaF5eBB142E4")
	degen := MustNormalizeAddress("0x4ed4E862860beD51a9570b96d89aF5E1B0Efefed")
	virtual := MustNormalizeAddress("0x0b3e328455c4059EEb9e3f84b5543F74e24e7E1b")
	toshi := MustNormalizeAddress("0xac1Bd2486aAF3B5C0fc3Fd868558b082a531B2B4")
	well := MustNormalizeAddress("0xA88594D404727625A9437C3f886c7643872296AE")
	eurc := MustNormalizeAddress("0x60a3E35Cc302bFA44Cb288Bc5a4F316Fdb1adb42")
	dai := MustNormalizeAddress("0x50c5725949A6F0c72E6C4a641F24049ADb866A7A")

	return []Pool{
		{
			ChainID: ChainBase,
			Address: MustNormalizeAddress("0xd0b53d9277642d899DF5c87A3966A349A798F224"),
			Style:   PoolStyleUniV3, Token0: weth, Token1: usdc, FeeBps: 5,
			IsUSDAnchor: true, Label: "Uniswap V3 WETH/USDC 0.05%",
		},
		{
			ChainID: ChainBase,
			Address: MustNormalizeAddress("0x6c561b446416e1a00e8e93e221854d6ea4171372"),
			Style:   PoolStyleUniV3, Token0: weth, Token1: usdc, FeeBps: 30,
			Label: "Uniswap V3 WETH/USDC 0.3%",
		},
		{
			ChainID: ChainBase,
			Address: MustNormalizeAddress("0x7aea2e8a3843516afa07293a10ac8e49906dabd1"),
			Style:   PoolStyleUniV3, Token0: weth, Token1: cbbtc, FeeBps: 5,
			Label: "Uniswap V3 WETH/cbBTC 0.05%",
		},
		{
			ChainID: ChainBase,
			Address: MustNormalizeAddress("0xb94b22332abf5f89877a14cc88f2abc48c34b3df"),
			Style:   PoolStyleUniV3, Token0: usdc, Token1: cbbtc, FeeBps: 1,
			Label: "Uniswap V3 USDC/cbBTC 0.01%",
		},
		{
			ChainID: ChainBase,
			Address: MustNormalizeAddress("0x3d5d143381916280ff91407febeb52f2b60f33cf"),
			Style:   PoolStyleUniV3, Token0: weth, Token1: aero, FeeBps: 30,
			Label: "Uniswap V3 WETH/AERO 0.3%",
		},
		{
			ChainID: ChainBase,
			Address: MustNormalizeAddress("0x6cdcb1c4a4d1c3c6d054b27ac5b77e89eafb971d"),
			Style:   PoolStyleUniV2, Token0: usdc, Token1: aero, FeeBps: 30,
			Label: "Aerodrome V2 USDC/AERO",
		},
		{
			ChainID: ChainBase,
			Address: MustNormalizeAddress("0xba3f945812a83471d709bce9c3ca699a19fb46f7"),
			Style:   PoolStyleUniV3, Token0: weth, Token1: brett, FeeBps: 100,
			Label: "Uniswap V3 WETH/BRETT 1%",
		},
		{
			ChainID: ChainBase,
			Address: MustNormalizeAddress("0xc9034c3e7f58003e6ae0c8438e7c8f4598d5acaa"),
			Style:   PoolStyleUniV3, Token0: weth, Token1: degen, FeeBps: 30,
			Label: "Uniswap V3 WETH/DEGEN 0.3%",
		},
		{
			ChainID: ChainBase,
			Address: MustNormalizeAddress("0x9c087eb773291e50cf6c6a90ef0f4500e349b903"),
			Style:   PoolStyleUniV3, Token0: virtual, Token1: weth, FeeBps: 5,
			Label: "Uniswap V3 VIRTUAL/WETH 0.05%",
		},
		{
			ChainID: ChainBase,
			Address: MustNormalizeAddress("0x4b0Aaf3EBb163dd45F663b38b6d93f6093EBC2d3"),
			Style:   PoolStyleUniV3, Token0: weth, Token1: toshi, FeeBps: 100,
			Label: "Uniswap V3 WETH/TOSHI",
		},
		{
			ChainID: ChainBase,
			Address: MustNormalizeAddress("0xc3467fbf371ab0c0395c66af634c2921e6de0e60"),
			Style:   PoolStyleUniV2, Token0: weth, Token1: well, FeeBps: 30,
			Label: "Aerodrome WELL/WETH",
		},
		{
			ChainID: ChainBase,
			Address: MustNormalizeAddress("0x6eaec4f69c92bd16a4b018ceb6fe7a446a113598"),
			Style:   PoolStyleUniV2, Token0: eurc, Token1: usdc, FeeBps: 4,
			Label: "Aerodrome EURC/USDC",
		},
		{
			ChainID: ChainBase,
			Address: MustNormalizeAddress("0xc18f50d6a832f12f6dcaaeee8d0c87a65b96787e"),
			Style:   PoolStyleUniV3, Token0: dai, Token1: usdc, FeeBps: 1,
			Label: "Uniswap V3 DAI/USDC 0.01%",
		},
	}
}

// PrimaryPoolForToken returns the primary monitored pool address for a Base token.
func PrimaryPoolForToken(tokenAddr string) string {
	n, err := NormalizeAddress(tokenAddr)
	if err != nil {
		return "0xd0b53d9277642d899df5c87a3966a349a798f224"
	}
	switch n {
	case "0xcbb7c0000ab88b473b1f5afd9ef808440eed33bf":
		return "0x7aea2e8a3843516afa07293a10ac8e49906dabd1"
	case "0x940181a94a35a4569e4529a3cdfb74e38fd98631":
		return "0x3d5d143381916280ff91407febeb52f2b60f33cf"
	case "0x532f27101965dd16442e59d40670faf5ebb142e4":
		return "0xba3f945812a83471d709bce9c3ca699a19fb46f7"
	case "0x4ed4e862860bed51a9570b96d89af5e1b0efefed":
		return "0xc9034c3e7f58003e6ae0c8438e7c8f4598d5acaa"
	case "0x0b3e328455c4059eeb9e3f84b5543f74e24e7e1b":
		return "0x9c087eb773291e50cf6c6a90ef0f4500e349b903"
	case "0xac1bd2486aaf3b5c0fc3fd868558b082a531b2b4":
		return "0x4b0aaf3ebb163dd45f663b38b6d93f6093ebc2d3"
	case "0xa88594d404727625a9437c3f886c7643872296ae":
		return "0xc3467fbf371ab0c0395c66af634c2921e6de0e60"
	case "0x60a3e35cc302bfa44cb288bc5a4f316fdb1adb42":
		return "0x6eaec4f69c92bd16a4b018ceb6fe7a446a113598"
	case "0x50c5725949a6f0c72e6c4a641f24049adb866a7a":
		return "0xc18f50d6a832f12f6dcaaeee8d0c87a65b96787e"
	default:
		return "0xd0b53d9277642d899df5c87a3966a349a798f224"
	}
}

// WhitelistAddresses returns the union of token + pool contracts for eth_getLogs filters.
func WhitelistAddresses(tokens []Token, pools []Pool) []string {
	seen := make(map[string]struct{}, len(tokens)+len(pools))
	out := make([]string, 0, len(tokens)+len(pools))
	add := func(a string) {
		n := MustNormalizeAddress(a)
		if _, ok := seen[n]; ok {
			return
		}
		seen[n] = struct{}{}
		out = append(out, n)
	}
	for _, t := range tokens {
		add(t.Address)
	}
	for _, p := range pools {
		add(p.Address)
	}
	return out
}
