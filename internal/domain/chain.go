package domain

import "fmt"

// Supported EVM chain IDs.
const (
	ChainEthereum int64 = 1
	ChainBSC      int64 = 56
	ChainBase     int64 = 8453
	ChainArbitrum int64 = 42161
)

// EvmChainProfile describes chain-specific constants used by adapters and indexers.
type EvmChainProfile struct {
	ChainID          int64
	Name             string
	NativeSymbol     string
	BlockTimeSeconds int
	// PublicRPCEndpoints are key-free failover endpoints (never hardcode private keys).
	PublicRPCEndpoints []string
	WETHAddress        string
	USDCAddress        string
	// EthUSDAnchorPool is the Uniswap V3 WETH/USDC pool used as the USD FX anchor.
	EthUSDAnchorPool string
	// ChainlinkETHUSD is the AggregatorV3Interface proxy for ETH/USD (read-only eth_call).
	// Empty means Chainlink oracle is disabled for this chain.
	ChainlinkETHUSD string
	Multicall3      string
}

// Profiles returns built-in profiles for supported chains.
func Profiles() map[int64]EvmChainProfile {
	return map[int64]EvmChainProfile{
		ChainBase: {
			ChainID:          ChainBase,
			Name:             "base",
			NativeSymbol:     "ETH",
			BlockTimeSeconds: 2,
			PublicRPCEndpoints: []string{
				"https://base-rpc.publicnode.com",
				"https://base.drpc.org",
				"https://mainnet.base.org",
			},
			WETHAddress:      MustNormalizeAddress("0x4200000000000000000000000000000000000006"),
			USDCAddress:      MustNormalizeAddress("0x833589fCD6eDb6E08f4c7C32D4f71b54bdA02913"),
			EthUSDAnchorPool: MustNormalizeAddress("0xd0b53d9277642d899DF5c87A3966A349A798F224"),
			// https://data.chain.link — Base ETH/USD AggregatorProxy
			ChainlinkETHUSD: MustNormalizeAddress("0x71041dddad3595F9CEd3DcCFBe3D1F4b0a16Bb70"),
			Multicall3:      Multicall3,
		},
		ChainEthereum: {
			ChainID:          ChainEthereum,
			Name:             "ethereum",
			NativeSymbol:     "ETH",
			BlockTimeSeconds: 12,
			PublicRPCEndpoints: []string{
				"https://ethereum.publicnode.com",
				"https://1rpc.io/eth",
				"https://rpc.ankr.com/eth",
			},
			WETHAddress:      MustNormalizeAddress("0xC02aaA39b223FE8D0A0e5C4F27eAD9083C756Cc2"),
			USDCAddress:      MustNormalizeAddress("0xA0b86991c6218b36c1d19D4a2e9Eb0cE3606eB48"),
			EthUSDAnchorPool: MustNormalizeAddress("0x88e6A0c2dDD26FEEb64F039a2c41296FcB3f5640"),
			ChainlinkETHUSD:  MustNormalizeAddress("0x5f4eC3Df9cbd43714FE2740f5E3616155c5b8419"),
			Multicall3:       Multicall3,
		},
		ChainArbitrum: {
			ChainID:          ChainArbitrum,
			Name:             "arbitrum",
			NativeSymbol:     "ETH",
			BlockTimeSeconds: 1,
			PublicRPCEndpoints: []string{
				"https://arb1.arbitrum.io/rpc",
				"https://arbitrum-one.publicnode.com",
				"https://1rpc.io/arb",
			},
			WETHAddress:      MustNormalizeAddress("0x82aF49447D8a07e3bd95BD0d56f35241523fBab1"),
			USDCAddress:      MustNormalizeAddress("0xaf88d065e77c8cC2239327C5EDb3A432268e5831"),
			EthUSDAnchorPool: MustNormalizeAddress("0xC6962004f452bE9203591991D15f6b388e09E8D0"),
			ChainlinkETHUSD:  MustNormalizeAddress("0x639Fe6abF860F302B1Fb1Bc0412E3B7eF3B5d5Fd"),
			Multicall3:       Multicall3,
		},
		ChainBSC: {
			ChainID:          ChainBSC,
			Name:             "bsc",
			NativeSymbol:     "BNB",
			BlockTimeSeconds: 3,
			PublicRPCEndpoints: []string{
				"https://bsc-dataseed.binance.org",
				"https://bsc-rpc.publicnode.com",
				"https://1rpc.io/bnb",
			},
			WETHAddress:      MustNormalizeAddress("0xbb4CdB9CBd36B01bD1cBaEBF2De08d9173bc095c"), // WBNB
			USDCAddress:      MustNormalizeAddress("0x8AC76a51cc950d9822D68b83fE1Ad97B32Cd580d"), // USDC (BSC)
			EthUSDAnchorPool: "", // filled per-deployment; BSC uses WBNB/USDT pairs in adapter
			ChainlinkETHUSD:  "", // no default; enable per-deployment if a BNB/USD feed is chosen
			Multicall3:       Multicall3,
		},
	}
}

// Profile returns the profile for chainID or an error.
func Profile(chainID int64) (EvmChainProfile, error) {
	p, ok := Profiles()[chainID]
	if !ok {
		return EvmChainProfile{}, fmt.Errorf("unsupported chain_id=%d", chainID)
	}
	return p, nil
}

// DefaultChainID is Base Mainnet.
const DefaultChainID = ChainBase
