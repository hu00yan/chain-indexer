export type TokenOverview = {
  chain_id: number;
  address: string;
  primary_pool?: string;
  pool_style?: string;
  pool_fee_bps?: number;
  symbol: string;
  name: string;
  decimals: number;
  price_usd: string;
  change_5m_pct?: string;
  change_1h_pct?: string;
  change_6h_pct?: string;
  change_24h_pct: string;
  volume_24h_usd: string;
  buy_volume_24h_usd?: string;
  sell_volume_24h_usd?: string;
  buys_24h?: number;
  sells_24h?: number;
  tvl_usd: string;
};

export type SyncStatus = {
  chain_id: number;
  indexed_height: number;
  chain_tip_height: number;
  lag_blocks: number;
  reorg_count: number;
  rpc_healthy: boolean;
  last_block_time: string;
  updated_at: string;
  eth_usd?: string;
  eth_usd_source?: string;
};

export type Candle = {
  bucket: string;
  open: string;
  high: string;
  low: string;
  close: string;
  volume_usd: string;
  trade_count: number;
};

export type CompactBar = [number, number, number, number, number, number];

export type CandleResponse = {
  pool: string;
  interval: string;
  range?: string;
  from: string;
  to: string;
  timezone: string;
  source: "indexed" | "geckoterminal" | "empty" | string;
  price_basis: string;
  scope_note: string;
  cache?: string;
  fields?: string[];
  items: Candle[];
};

type RawCandleResponse = Omit<CandleResponse, "items"> & {
  items: (CompactBar | Candle)[];
};

function unpackCandles(raw: RawCandleResponse): CandleResponse {
  const items: Candle[] = (raw.items || []).map((row) => {
    if (Array.isArray(row)) {
      return {
        bucket: new Date(row[0] * 1000).toISOString(),
        open: String(row[1]),
        high: String(row[2]),
        low: String(row[3]),
        close: String(row[4]),
        volume_usd: String(row[5]),
        trade_count: 0,
      };
    }
    return row;
  });
  return { ...raw, items };
}

export type Swap = {
  block_number: number;
  block_time: string;
  tx_hash: string;
  log_index?: number;
  pool: string;
  style?: string;
  amount0?: string;
  amount1?: string;
  volume_usd: string;
  price_usd_token0: string;
  price_usd_token1?: string;
  sender: string;
  recipient: string;
};

export type Transfer = {
  block_number: number;
  block_time: string;
  tx_hash: string;
  log_index?: number;
  token: string;
  from: string;
  to: string;
  amount: string;
  usd_value: string;
  kind: string;
  is_whale: boolean;
};

const API_BASE = process.env.NEXT_PUBLIC_API_BASE || "http://127.0.0.1:8080";

async function getJSON<T>(path: string): Promise<T> {
  const res = await fetch(`${API_BASE}${path}`, { cache: "no-store" });
  if (!res.ok) {
    throw new Error(`API ${path}: ${res.status}`);
  }
  return res.json() as Promise<T>;
}

export async function fetchTokens() {
  return getJSON<{ items: TokenOverview[] }>("/api/v1/tokens");
}

export async function lookupToken(address: string) {
  const res = await fetch(`${API_BASE}/api/v1/tokens/lookup`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ address }),
    cache: "no-store",
  });
  if (!res.ok) {
    let msg = `Lookup failed (${res.status})`;
    try {
      const err = (await res.json()) as { message?: string };
      if (err.message) msg = err.message;
    } catch {
      // ignore parse errors
    }
    throw new Error(msg);
  }
  return res.json() as Promise<{ token: TokenOverview }>;
}

export async function fetchStatus() {
  return getJSON<SyncStatus>("/api/v1/status");
}

export async function fetchCandles(pool: string, interval: string, range: string = "7d") {
  const raw = await getJSON<RawCandleResponse>(
    `/api/v1/pools/${pool}/candles?interval=${encodeURIComponent(interval)}&range=${encodeURIComponent(range)}`,
  );
  return unpackCandles(raw);
}

/** Cold-path: bypass cache, ping indexer to reload watchlist, return sourced candles. */
export async function warmPool(pool: string, interval: string, range: string = "7d") {
  const path = `/api/v1/pools/${pool}/warm?interval=${encodeURIComponent(interval)}&range=${encodeURIComponent(range)}&refresh=1`;
  const res = await fetch(`${API_BASE}${path}`, { method: "POST", cache: "no-store" });
  if (!res.ok) {
    throw new Error(`API ${path}: ${res.status}`);
  }
  const raw = (await res.json()) as RawCandleResponse;
  return unpackCandles(raw);
}

export async function fetchSwaps() {
  return getJSON<{ items: Swap[] }>("/api/v1/swaps?limit=60");
}

export async function fetchWhales() {
  return getJSON<{ items: Transfer[] }>("/api/v1/whales?limit=60");
}

export function wsURL() {
  const base = process.env.NEXT_PUBLIC_WS_BASE || API_BASE.replace(/^http/, "ws");
  return `${base}/ws`;
}

export const ANCHOR_POOL = "0xd0b53d9277642d899df5c87a3966a349a798f224";

/** Optional enrichment fallback for known seeds — listing prefers API primary_pool / pool_fee_bps / symbol. */
export const TOKEN_POOL_MAP: Record<
  string,
  { pool: string; pairLabel: string; dexLabel: string; feeLabel: string; baseIsToken0: boolean }
> = {
  "0x4200000000000000000000000000000000000006": {
    pool: "0xd0b53d9277642d899df5c87a3966a349a798f224",
    pairLabel: "WETH / USDC",
    dexLabel: "Uniswap V3",
    feeLabel: "0.05%",
    baseIsToken0: true,
  },
  "0x833589fcd6edb6e08f4c7c32d4f71b54bda02913": {
    pool: "0xd0b53d9277642d899df5c87a3966a349a798f224",
    pairLabel: "USDC / WETH",
    dexLabel: "Uniswap V3",
    feeLabel: "0.05%",
    baseIsToken0: false,
  },
  "0xcbb7c0000ab88b473b1f5afd9ef808440eed33bf": {
    pool: "0x7aea2e8a3843516afa07293a10ac8e49906dabd1",
    pairLabel: "cbBTC / WETH",
    dexLabel: "Uniswap V3",
    feeLabel: "0.05%",
    baseIsToken0: false,
  },
  "0x940181a94a35a4569e4529a3cdfb74e38fd98631": {
    pool: "0x3d5d143381916280ff91407febeb52f2b60f33cf",
    pairLabel: "AERO / WETH",
    dexLabel: "Uniswap V3",
    feeLabel: "0.30%",
    baseIsToken0: false,
  },
  "0x532f27101965dd16442e59d40670faf5ebb142e4": {
    pool: "0xba3f945812a83471d709bce9c3ca699a19fb46f7",
    pairLabel: "BRETT / WETH",
    dexLabel: "Uniswap V3",
    feeLabel: "1.00%",
    baseIsToken0: false,
  },
  "0x4ed4e862860bed51a9570b96d89af5e1b0efefed": {
    pool: "0xc9034c3e7f58003e6ae0c8438e7c8f4598d5acaa",
    pairLabel: "DEGEN / WETH",
    dexLabel: "Uniswap V3",
    feeLabel: "0.30%",
    baseIsToken0: false,
  },
  "0x0b3e328455c4059eeb9e3f84b5543f74e24e7e1b": {
    pool: "0x9c087eb773291e50cf6c6a90ef0f4500e349b903",
    pairLabel: "VIRTUAL / WETH",
    dexLabel: "Uniswap V3",
    feeLabel: "0.05%",
    baseIsToken0: true,
  },
  "0xac1bd2486aaf3b5c0fc3fd868558b082a531b2b4": {
    pool: "0x4b0aaf3ebb163dd45f663b38b6d93f6093ebc2d3",
    pairLabel: "TOSHI / WETH",
    dexLabel: "Uniswap V3",
    feeLabel: "1.00%",
    baseIsToken0: false,
  },
  "0xa88594d404727625a9437c3f886c7643872296ae": {
    pool: "0xc3467fbf371ab0c0395c66af634c2921e6de0e60",
    pairLabel: "WELL / WETH",
    dexLabel: "Aerodrome",
    feeLabel: "0.30%",
    baseIsToken0: false,
  },
  "0x60a3e35cc302bfa44cb288bc5a4f316fdb1adb42": {
    pool: "0x6eaec4f69c92bd16a4b018ceb6fe7a446a113598",
    pairLabel: "EURC / USDC",
    dexLabel: "Aerodrome",
    feeLabel: "0.04%",
    baseIsToken0: true,
  },
  "0x50c5725949a6f0c72e6c4a641f24049adb866a7a": {
    pool: "0xc18f50d6a832f12f6dcaaeee8d0c87a65b96787e",
    pairLabel: "DAI / USDC",
    dexLabel: "Uniswap V3",
    feeLabel: "0.01%",
    baseIsToken0: true,
  },
};

export function feeLabelFromBps(bps?: number): string {
  if (bps == null || !Number.isFinite(bps) || bps <= 0) return "";
  if (bps % 100 === 0) return `${bps / 100}%`;
  return `${(bps / 100).toFixed(2)}%`;
}

export function dexLabelFromStyle(style?: string): string {
  switch ((style || "").toLowerCase()) {
    case "univ3":
      return "Uniswap V3";
    case "univ2":
      return "Uniswap V2";
    default:
      return style || "";
  }
}

/** Resolve display meta: API fields first, TOKEN_POOL_MAP only as enrichment fallback. */
export function tokenDisplayMeta(token: TokenOverview) {
  const fallback = TOKEN_POOL_MAP[token.address.toLowerCase()];
  const feeFromApi = feeLabelFromBps(token.pool_fee_bps);
  const dexFromApi = dexLabelFromStyle(token.pool_style);
  return {
    pool: token.primary_pool || fallback?.pool || ANCHOR_POOL,
    pairLabel: fallback?.pairLabel || `${token.symbol} / quote`,
    dexLabel: dexFromApi || fallback?.dexLabel || "Uniswap V3",
    feeLabel: feeFromApi || fallback?.feeLabel || "—",
    baseIsToken0: fallback?.baseIsToken0 ?? true,
  };
}

export function formatUSD(val: string | number | undefined, compact = false): string {
  const n = typeof val === "number" ? val : Number(val || 0);
  if (!Number.isFinite(n) || n === 0) return "$0.00";
  if (compact) {
    if (n >= 1_000_000_000) return `$${(n / 1_000_000_000).toFixed(2)}B`;
    if (n >= 1_000_000) return `$${(n / 1_000_000).toFixed(2)}M`;
    if (n >= 1_000) return `$${(n / 1_000).toFixed(1)}K`;
    return `$${n.toFixed(2)}`;
  }
  if (n >= 1000) return `$${n.toLocaleString("en-US", { minimumFractionDigits: 2, maximumFractionDigits: 2 })}`;
  if (n >= 1) return `$${n.toFixed(4)}`;
  if (n >= 0.01) return `$${n.toFixed(5)}`;
  return `$${n.toPrecision(4)}`;
}
