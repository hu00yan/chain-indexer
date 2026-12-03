-- Expand Base watchlist with verified high-liquidity tokens/pools.
INSERT INTO tokens (chain_id, address, symbol, name, decimals, is_weth, is_stable) VALUES
  (8453, '0x0b3e328455c4059eeb9e3f84b5543f74e24e7e1b', 'VIRTUAL', 'Virtual Protocol', 18, FALSE, FALSE),
  (8453, '0xac1bd2486aaf3b5c0fc3fd868558b082a531b2b4', 'TOSHI', 'Toshi', 18, FALSE, FALSE),
  (8453, '0xa88594d404727625a9437c3f886c7643872296ae', 'WELL', 'Moonwell', 18, FALSE, FALSE),
  (8453, '0x60a3e35cc302bfa44cb288bc5a4f316fdb1adb42', 'EURC', 'Euro Coin', 6, FALSE, TRUE),
  (8453, '0x50c5725949a6f0c72e6c4a641f24049adb866a7a', 'DAI', 'Dai Stablecoin', 18, FALSE, TRUE)
ON CONFLICT (chain_id, address) DO UPDATE
SET symbol = EXCLUDED.symbol, name = EXCLUDED.name, decimals = EXCLUDED.decimals,
    is_weth = EXCLUDED.is_weth, is_stable = EXCLUDED.is_stable;

INSERT INTO pools (
  chain_id, address, style, token0, token1, fee_bps, is_usd_anchor, label
) VALUES
  (8453, '0x6c561b446416e1a00e8e93e221854d6ea4171372', 'univ3',
   '0x4200000000000000000000000000000000000006', '0x833589fcd6edb6e08f4c7c32d4f71b54bda02913',
   30, FALSE, 'Uniswap V3 WETH/USDC 0.3%'),
  (8453, '0xb94b22332abf5f89877a14cc88f2abc48c34b3df', 'univ3',
   '0x833589fcd6edb6e08f4c7c32d4f71b54bda02913', '0xcbb7c0000ab88b473b1f5afd9ef808440eed33bf',
   1, FALSE, 'Uniswap V3 USDC/cbBTC 0.01%'),
  (8453, '0x9c087eb773291e50cf6c6a90ef0f4500e349b903', 'univ3',
   '0x0b3e328455c4059eeb9e3f84b5543f74e24e7e1b', '0x4200000000000000000000000000000000000006',
   5, FALSE, 'Uniswap V3 VIRTUAL/WETH 0.05%'),
  (8453, '0x4b0aaf3ebb163dd45f663b38b6d93f6093ebc2d3', 'univ3',
   '0x4200000000000000000000000000000000000006', '0xac1bd2486aaf3b5c0fc3fd868558b082a531b2b4',
   100, FALSE, 'Uniswap V3 WETH/TOSHI'),
  (8453, '0xc3467fbf371ab0c0395c66af634c2921e6de0e60', 'univ2',
   '0x4200000000000000000000000000000000000006', '0xa88594d404727625a9437c3f886c7643872296ae',
   30, FALSE, 'Aerodrome WELL/WETH'),
  (8453, '0x6eaec4f69c92bd16a4b018ceb6fe7a446a113598', 'univ2',
   '0x60a3e35cc302bfa44cb288bc5a4f316fdb1adb42', '0x833589fcd6edb6e08f4c7c32d4f71b54bda02913',
   4, FALSE, 'Aerodrome EURC/USDC'),
  (8453, '0xc18f50d6a832f12f6dcaaeee8d0c87a65b96787e', 'univ3',
   '0x50c5725949a6f0c72e6c4a641f24049adb866a7a', '0x833589fcd6edb6e08f4c7c32d4f71b54bda02913',
   1, FALSE, 'Uniswap V3 DAI/USDC 0.01%')
ON CONFLICT (chain_id, address) DO UPDATE
SET style = EXCLUDED.style, token0 = EXCLUDED.token0, token1 = EXCLUDED.token1,
    fee_bps = EXCLUDED.fee_bps, is_usd_anchor = EXCLUDED.is_usd_anchor, label = EXCLUDED.label;
