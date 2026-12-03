"use client";

import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useState,
  type ReactNode,
} from "react";

export type Locale = "en" | "zh-CN";

const STORAGE_KEY = "chain-indexer-locale";

const en = {
  // StatusBar
  brandTagline: "Deterministic EVM Indexer · TimescaleDB + Redis Singleflight",
  syncPhase: "Sync Phase",
  indexedBlock: "Indexed Block",
  chainTip: "Chain Tip",
  blockLag: "Block Lag",
  ethUsd: "ETH/USD",
  reorgsHealed: "Reorgs Healed",
  reconciler: "Reconciler",
  reconcilerValue: "Cron · on-demand",
  reconcilerTitle: "Run go run ./cmd/reconciler --gecko for the four on-chain invariants",
  buffer: "Buffer",
  bufferValue: (swaps: number, whales: number) =>
    `${swaps} Swaps · ${whales} Alerts`,
  blk: "blk",
  apiDown: "API Down",
  rpcOk: "RPC OK",
  rpcFailover: "RPC Failover",
  wsLive: "WS Live",
  wsPoll: "WS Poll",
  phaseBootstrapping: "Bootstrapping",
  phaseTipUnknown: "Indexing · tip unknown",
  phaseBackfilling: (lag: number) => `Backfilling · ${lag} behind`,
  phaseCatchingUp: (lag: number) => `Catching up · ${lag} behind`,
  phaseLive: "Live · tip caught up",

  // Theme / Locale toggles
  themeLight: "Light",
  themeDark: "Dark",
  themeToLight: "Theme: Dark (click to switch to Light)",
  themeToDark: "Theme: Light (click to switch to Dark)",
  signGreenUp: "Green↑",
  signRedUp: "Red↑",
  signToRedUp: "Colors: Green Up / Red Down (click to switch)",
  signToGreenUp: "Colors: Red Up / Green Down (click to switch)",
  localeLabel: "EN",
  localeTitle: "Language: EN (click to switch to 中文)",

  // TokenList
  watchlist: "Watchlist",
  tokensCount: (n: number) => `${n}`,
  watchlistHint: "Seeds + discovered UniV3 pools (API watchlist)",
  filterPlaceholder: "Filter symbol or paste 0x address…",
  lookupOnChain: (addr: string) => `Index ${addr.slice(0, 6)}…${addr.slice(-4)} on-chain`,
  lookupLoading: "Looking up UniV3 pool…",
  colPairPool: "Pair / Pool",
  colPrice: "Price",
  col24hVol: "24h / Vol",
  anchorPool: "Anchor Pool",

  // CandleChart
  ohlcBucket: "Bucket",
  ohlcO: "O",
  ohlcH: "H",
  ohlcL: "L",
  ohlcC: "C",
  ohlcVol: "Vol",
  scopePoolOnly: "Scope: this liquidity pool only (not a token-wide index)",
  priceVsTapeHint:
    "OHLC close is the selected bucket; tape prices are per-swap at that block — they can differ",
  sourceLabel: "Source",
  indexerLag: (n: number) => `indexer lag ${n} blocks`,
  timesUTC: "times UTC",
  colAmount: "Sold → Bought",
  syntheticBanner:
    "Chart source: synthetic preview from live spot (not on-chain OHLCV) · indexed candles still warming up",
  chartSourceIndexed: "Chart source: indexed / aggregated OHLCV",
  waitingCandles: "Waiting for indexed candles…",
  tvlUnavailable: "—",
  verifyRunHint: "Run reconciler for live parity",

  // LiveFeed
  tabTape: "Real-Time Tape",
  tabSwaps: "DEX Swaps",
  tabWhales: "Whales (≥$10k)",
  tabMintBurn: "Mint · Burn · WETH",
  onlyPool: (symbol: string) => `Only ${symbol} Pool`,
  colTimeBlock: "Time / Block",
  colType: "Type",
  colPairPoolShort: "Pair / Pool",
  colPriceUsd: "Price USD",
  colNotionalUsd: "Notional USD",
  colMaker: "Maker",
  colTxHash: "TxHash",
  buy: "BUY",
  sell: "SELL",
  whaleSwapTitle: "Whale Swap ≥ $10,000",
  supplyFlowHeader:
    "On-Chain Supply & Whale Flow Events (ERC-20 Mint / Burn / WETH9 Wrap / Whale ≥ $10k)",
  badgeMint: "Mint",
  badgeBurn: "Burn",
  badgeWethWrap: "WETH wrap",
  badgeWethUnwrap: "WETH unwrap",
  badgeWhaleXfer: "Whale",
  badgeTransfer: "Transfer",
  justNow: "just now",

  // PoolInspector
  spotUsd: "Spot USD",
  change24h: "(24h)",
  vol24h: "24H VOLUME",
  estPoolTvl: "EST. POOL TVL",
  buys: (n: number) => `BUYS (${n})`,
  txns: (n: number) => `TXNS (${n})`,
  sells: (n: number) => `SELLS (${n})`,
  buySellVol: "BUY / SELL VOL",
  onChainVerification: "On-Chain Verification",
  pass: "PASS",
  tokenContract: "Token Contract",
  poolContract: "Pool Contract",
  tokenDecimals: "Token Decimals",
  tokenDecimalsValue: (d: number) => `${d} bits (NUMERIC)`,
  pricingFormula: "Pricing Formula",
  pricingFormulaValue: "Pool sqrtPrice + Chainlink ETH/USD",
  slot0Parity: "Slot0 Parity",
  slot0ParityValue: "Checked via reconciler · slot0",
  geckoDiff: "GeckoTerminal Diff",
  geckoDiffValue: "Cross-check only · not chain truth",
};

type Dict = {
  [K in keyof typeof en]: (typeof en)[K] extends (...args: infer A) => string
    ? (...args: A) => string
    : string;
};

const zh: Dict = {
  brandTagline: "确定性 EVM 索引器 · TimescaleDB + Redis Singleflight",
  syncPhase: "同步阶段",
  indexedBlock: "已索引块",
  chainTip: "链尖",
  blockLag: "块延迟",
  ethUsd: "ETH/USD",
  reorgsHealed: "重组修复",
  reconciler: "对账器",
  reconcilerValue: "定时 · 按需",
  reconcilerTitle: "运行 go run ./cmd/reconciler --gecko 校验四项链上不变量",
  buffer: "缓冲",
  bufferValue: (swaps, whales) => `${swaps} 笔交换 · ${whales} 条告警`,
  blk: "块",
  apiDown: "API 离线",
  rpcOk: "RPC 正常",
  rpcFailover: "RPC 故障转移",
  wsLive: "WS 实时",
  wsPoll: "WS 轮询",
  phaseBootstrapping: "启动中",
  phaseTipUnknown: "索引中 · 尖端未知",
  phaseBackfilling: (lag) => `回补中 · 落后 ${lag}`,
  phaseCatchingUp: (lag) => `追赶中 · 落后 ${lag}`,
  phaseLive: "实时 · 已追上尖端",

  themeLight: "亮色",
  themeDark: "暗色",
  themeToLight: "当前：深色主题（点击切换为浅色）",
  themeToDark: "当前：浅色主题（点击切换为深色）",
  signGreenUp: "绿涨",
  signRedUp: "红涨",
  signToRedUp: "当前：绿涨红跌（点击切换为红涨绿跌）",
  signToGreenUp: "当前：红涨绿跌（点击切换为绿涨红跌）",
  localeLabel: "中文",
  localeTitle: "当前：中文（点击切换为 EN）",

  watchlist: "观察列表",
  tokensCount: (n) => `${n}`,
  watchlistHint: "种子池 + 已发现 UniV3（API 观察列表）",
  filterPlaceholder: "筛选符号或粘贴 0x 合约地址…",
  lookupOnChain: (addr) => `链上查找并索引 ${addr.slice(0, 6)}…${addr.slice(-4)}`,
  lookupLoading: "正在链上查找 UniV3 池…",
  colPairPool: "交易对 / 池",
  colPrice: "价格",
  col24hVol: "24h / 成交量",
  anchorPool: "锚定池",

  ohlcBucket: "K线桶",
  ohlcO: "开",
  ohlcH: "高",
  ohlcL: "低",
  ohlcC: "收",
  ohlcVol: "量",
  scopePoolOnly: "口径：仅当前流动性池（非代币全市场综合价）",
  priceVsTapeHint: "K 线收盘价是选中时间桶；成交列表是逐笔成交价，二者可以不同",
  sourceLabel: "来源",
  indexerLag: (n) => `索引落后 ${n} 块`,
  timesUTC: "时间均为 UTC",
  colAmount: "卖出 → 买入",
  syntheticBanner: "图表来源：现货合成预览（非链上 OHLCV）· 索引 K 线仍在预热",
  chartSourceIndexed: "图表来源：已索引 / 聚合 OHLCV",
  waitingCandles: "等待索引 K 线…",
  tvlUnavailable: "—",
  verifyRunHint: "请运行 reconciler 查看实时一致性",

  tabTape: "实时行情带",
  tabSwaps: "DEX 交换",
  tabWhales: "巨鲸（≥$10k）",
  tabMintBurn: "铸造 · 销毁 · WETH",
  onlyPool: (symbol) => `仅 ${symbol} 池`,
  colTimeBlock: "时间 / 块",
  colType: "类型",
  colPairPoolShort: "交易对 / 池",
  colPriceUsd: "价格 USD",
  colNotionalUsd: "名义 USD",
  colMaker: "发起方",
  colTxHash: "交易哈希",
  buy: "买入",
  sell: "卖出",
  whaleSwapTitle: "巨鲸交换 ≥ $10,000",
  supplyFlowHeader:
    "链上供给与巨鲸流向（ERC-20 铸造 / 销毁 / WETH9 包装 / 巨鲸 ≥ $10k）",
  badgeMint: "铸造",
  badgeBurn: "销毁",
  badgeWethWrap: "WETH 包装",
  badgeWethUnwrap: "WETH 解包",
  badgeWhaleXfer: "巨鲸",
  badgeTransfer: "转账",
  justNow: "刚刚",

  spotUsd: "现货 USD",
  change24h: "(24h)",
  vol24h: "24H 成交量",
  estPoolTvl: "预估池 TVL",
  buys: (n) => `买入 (${n})`,
  txns: (n) => `笔数 (${n})`,
  sells: (n) => `卖出 (${n})`,
  buySellVol: "买 / 卖 成交量",
  onChainVerification: "链上校验",
  pass: "通过",
  tokenContract: "代币合约",
  poolContract: "池合约",
  tokenDecimals: "代币精度",
  tokenDecimalsValue: (d) => `${d} 位 (NUMERIC)`,
  pricingFormula: "定价公式",
  pricingFormulaValue: "池内 sqrtPrice + Chainlink ETH/USD",
  slot0Parity: "Slot0 一致性",
  slot0ParityValue: "由 reconciler 校验 slot0",
  geckoDiff: "GeckoTerminal 偏差",
  geckoDiffValue: "仅交叉核对 · 非链上事实",
};

const dictionaries: Record<Locale, Dict> = { en, "zh-CN": zh };

type I18nContextValue = {
  locale: Locale;
  t: Dict;
  setLocale: (locale: Locale) => void;
  toggleLocale: () => void;
};

const I18nContext = createContext<I18nContextValue | null>(null);

export function readStoredLocale(): Locale {
  if (typeof window === "undefined") return "en";
  const v = window.localStorage.getItem(STORAGE_KEY);
  return v === "zh-CN" ? "zh-CN" : "en";
}

export function applyLocale(locale: Locale) {
  document.documentElement.lang = locale === "zh-CN" ? "zh-CN" : "en";
  window.localStorage.setItem(STORAGE_KEY, locale);
}

export function LocaleProvider({ children }: { children: ReactNode }) {
  const [locale, setLocaleState] = useState<Locale>("en");

  useEffect(() => {
    const initial = readStoredLocale();
    setLocaleState(initial);
    applyLocale(initial);
  }, []);

  const setLocale = useCallback((next: Locale) => {
    setLocaleState(next);
    applyLocale(next);
  }, []);

  const toggleLocale = useCallback(() => {
    setLocale(locale === "en" ? "zh-CN" : "en");
  }, [locale, setLocale]);

  const value = useMemo(
    () => ({
      locale,
      t: dictionaries[locale],
      setLocale,
      toggleLocale,
    }),
    [locale, setLocale, toggleLocale],
  );

  return <I18nContext.Provider value={value}>{children}</I18nContext.Provider>;
}

export function useI18n(): I18nContextValue {
  const ctx = useContext(I18nContext);
  if (!ctx) {
    return {
      locale: "en",
      t: dictionaries.en,
      setLocale: () => undefined,
      toggleLocale: () => undefined,
    };
  }
  return ctx;
}

export function LocaleToggle() {
  const { t, toggleLocale } = useI18n();
  return (
    <button
      type="button"
      title={t.localeTitle}
      aria-label={t.localeTitle}
      onClick={toggleLocale}
      className="inline-flex h-8 min-w-8 items-center justify-center rounded-md px-2 text-[13px] font-medium text-sand-300 transition hover:bg-ink-800 hover:text-sand-100"
    >
      {t.localeLabel}
    </button>
  );
}
