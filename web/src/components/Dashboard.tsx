"use client";

import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  ANCHOR_POOL,
  fetchCandles,
  fetchStatus,
  fetchSwaps,
  fetchTokens,
  fetchWhales,
  lookupToken,
  warmPool,
  type CandleResponse,
  tokenDisplayMeta,
  TOKEN_POOL_MAP,
  wsURL,
  type Candle,
  type Swap,
  type SyncStatus,
  type TokenOverview,
  type Transfer,
} from "@/lib/api";
import { LocaleProvider } from "@/lib/i18n";
import { SignSchemeProvider } from "@/lib/signScheme";
import { TimezoneProvider } from "@/lib/timezone";
import { StatusBar } from "./StatusBar";
import { TokenList } from "./TokenList";
import { CandleChart } from "./CandleChart";
import { LiveFeed } from "./LiveFeed";
import { PoolInspector } from "./PoolInspector";

/** Address/symbol skeleton only — zeros, never fake volume or % change. */
const TOKEN_SKELETON: TokenOverview[] = Object.entries(TOKEN_POOL_MAP).map(
  ([address, meta]) => ({
    chain_id: 8453,
    address,
    primary_pool: meta.pool,
    pool_style: meta.dexLabel.toLowerCase().includes("v2") ? "univ2" : "univ3",
    pool_fee_bps: Math.round(parseFloat(meta.feeLabel) * 100) || 5,
    symbol: meta.pairLabel.split("/")[0]?.trim() || "TOK",
    name: meta.pairLabel,
    decimals: 18,
    price_usd: "0",
    change_5m_pct: "0",
    change_1h_pct: "0",
    change_6h_pct: "0",
    change_24h_pct: "0",
    volume_24h_usd: "0",
    buy_volume_24h_usd: "0",
    sell_volume_24h_usd: "0",
    buys_24h: 0,
    sells_24h: 0,
    tvl_usd: "0",
  }),
);

/** Build sparse bars from live spot only; marked synthetic in the chart banner. */
function synthesizeCandlesFromSpot(basePrice: number, interval: string): Candle[] {
  const stepSec =
    interval === "1m" ? 60 : interval === "5m" ? 300 : interval === "1h" ? 3600 : 86400;
  const nowSec = Math.floor(Date.now() / 1000);
  const alignedNow = Math.floor(nowSec / stepSec) * stepSec;
  const p = basePrice > 0 ? basePrice : 0;
  if (p <= 0) return [];

  const out: Candle[] = [];
  let prevClose = p;
  for (let i = 11; i >= 0; i--) {
    const bucketSec = alignedNow - i * stepSec;
    const open = prevClose;
    const close = i === 0 ? p : Number((open * (1 + (i % 3 - 1) * 0.0004)).toPrecision(6));
    const high = Math.max(open, close);
    const low = Math.min(open, close);
    prevClose = close;
    out.push({
      bucket: new Date(bucketSec * 1000).toISOString(),
      open: String(open),
      high: String(high),
      low: String(low),
      close: String(close),
      volume_usd: "0",
      trade_count: 0,
    });
  }
  return out;
}

export function Dashboard() {
  const [status, setStatus] = useState<SyncStatus | null>(null);
  const [tokens, setTokens] = useState<TokenOverview[]>(TOKEN_SKELETON);
  const [selected, setSelected] = useState<string>(TOKEN_SKELETON[0]?.address ?? "");
  const [interval, setInterval] = useState("1h");
  const [range, setRange] = useState("7d");
  const [candles, setCandles] = useState<Candle[]>([]);
  const [candlesSynthetic, setCandlesSynthetic] = useState(false);
  const [candleMeta, setCandleMeta] = useState<CandleResponse | null>(null);
  const [swaps, setSwaps] = useState<Swap[]>([]);
  const [whales, setWhales] = useState<Transfer[]>([]);
  const [wsConnected, setWsConnected] = useState(false);
  const [filterBySelectedPool, setFilterBySelectedPool] = useState(true);
  const [apiOnline, setApiOnline] = useState(false);

  const selectedToken = useMemo(
    () =>
      tokens.find((t) => t.address.toLowerCase() === selected.toLowerCase()) ||
      tokens[0] ||
      TOKEN_SKELETON[0],
    [tokens, selected],
  );

  const activePool = useMemo(() => {
    return tokenDisplayMeta(selectedToken).pool || ANCHOR_POOL;
  }, [selectedToken]);

  const spotRef = useRef(0);
  spotRef.current = Number(selectedToken.price_usd || 0);

  const refresh = useCallback(async () => {
    try {
      const [st, tok, sw, wh] = await Promise.all([
        fetchStatus().catch(() => null),
        fetchTokens().catch(() => ({ items: [] as TokenOverview[] })),
        fetchSwaps().catch(() => ({ items: [] as Swap[] })),
        fetchWhales().catch(() => ({ items: [] as Transfer[] })),
      ]);
      setApiOnline(Boolean(st) || Boolean(tok.items?.length));
      if (st) setStatus(st);
      if (tok.items?.length) {
        setTokens(tok.items);
        setSelected((prev) => {
          const still = tok.items.some(
            (x) => x.address.toLowerCase() === prev.toLowerCase(),
          );
          return still ? prev : tok.items[0].address;
        });
      }
      if (sw.items?.length) setSwaps(sw.items);
      if (wh.items?.length) setWhales(wh.items);
    } catch {
      setApiOnline(false);
    }
  }, []);

  useEffect(() => {
    void refresh();
    const id = window.setInterval(() => void refresh(), 6000);
    return () => window.clearInterval(id);
  }, [refresh]);

  useEffect(() => {
    let cancelled = false;
    const load = async () => {
      try {
        // Hot path first: read L1/L2 cached candles immediately.
        let r = await fetchCandles(activePool, interval, range);
        if (cancelled) return;
        if (r.items && r.items.length > 0) {
          setCandles(r.items);
          setCandlesSynthetic(false);
          setCandleMeta(r);
          return;
        }
        // Cold path: only warm/backfill when local + Gecko returned 0 bars.
        r = await warmPool(activePool, interval, range).catch(() => r);
        if (cancelled) return;
        if (r.items && r.items.length > 0) {
          setCandles(r.items);
          setCandlesSynthetic(false);
          setCandleMeta(r);
          return;
        }
        const spot = spotRef.current;
        setCandles(synthesizeCandlesFromSpot(spot, interval));
        setCandlesSynthetic(spot > 0);
        setCandleMeta({
          pool: activePool,
          interval,
          range,
          from: new Date().toISOString(),
          to: new Date().toISOString(),
          timezone: "UTC",
          source: "synthetic",
          price_basis: "live spot only",
          scope_note: "Synthetic preview — not indexed OHLCV",
          items: [],
        });
      } catch {
        if (cancelled) return;
        const spot = spotRef.current;
        setCandles(synthesizeCandlesFromSpot(spot, interval));
        setCandlesSynthetic(spot > 0);
        setCandleMeta(null);
      }
    };
    void load();
    return () => {
      cancelled = true;
    };
  }, [activePool, interval, range]);

  useEffect(() => {
    let ws: WebSocket | null = null;
    try {
      ws = new WebSocket(wsURL());
      ws.onopen = () => setWsConnected(true);
      ws.onclose = () => setWsConnected(false);
      ws.onerror = () => setWsConnected(false);
      ws.onmessage = (ev) => {
        try {
          const msg = JSON.parse(ev.data as string) as {
            channel?: string;
            data?: Swap | Transfer;
          };
          if (msg.channel?.includes("swaps") && msg.data) {
            setSwaps((prev) => [msg.data as Swap, ...prev].slice(0, 60));
          }
          if (msg.channel?.includes("transfers") && msg.data) {
            setWhales((prev) => [msg.data as Transfer, ...prev].slice(0, 60));
          }
        } catch {
          /* ignore malformed */
        }
      };
    } catch {
      setWsConnected(false);
    }
    return () => ws?.close();
  }, []);

  return (
    <LocaleProvider>
      <TimezoneProvider>
        <SignSchemeProvider>
        <div className="flex min-h-screen flex-col bg-ink-950 text-sand-100">
          <StatusBar
            status={status}
            wsConnected={wsConnected}
            swapCount={swaps.length}
            whaleCount={whales.length}
            apiOnline={apiOnline}
          />

          <div className="mx-auto grid w-full max-w-[1600px] flex-1 grid-cols-1 lg:grid-cols-[300px_1fr_320px]">
            <div className="min-h-[280px] lg:min-h-0">
              <TokenList
                tokens={tokens}
                selected={selected}
                onSelect={setSelected}
                onLookup={async (addr) => {
                  const res = await lookupToken(addr);
                  setTokens((prev) => {
                    const exists = prev.some(
                      (x) => x.address.toLowerCase() === res.token.address.toLowerCase(),
                    );
                    return exists ? prev : [res.token, ...prev];
                  });
                  setSelected(res.token.address);
                }}
              />
            </div>

            <main className="flex flex-col gap-8 overflow-hidden p-6">
              <CandleChart
                token={selectedToken}
                poolAddress={activePool}
                candles={candles}
                interval={interval}
                onInterval={setInterval}
                range={range}
                onRange={(nextRange) => {
                  setRange(nextRange);
                  if ((nextRange === "1y" || nextRange === "3y") && interval !== "1d") {
                    setInterval("1d");
                  } else if (nextRange === "30d" && (interval === "1m" || interval === "5m")) {
                    setInterval("1h");
                  }
                }}
                synthetic={candlesSynthetic}
                meta={candleMeta}
                status={status}
              />
              <LiveFeed
                swaps={swaps}
                whales={whales}
                selectedToken={selectedToken}
                filterBySelectedPool={filterBySelectedPool}
                onTogglePoolFilter={() => setFilterBySelectedPool((v) => !v)}
              />
            </main>

            <div className="min-h-[320px] lg:min-h-0">
              <PoolInspector token={selectedToken} swaps={swaps} />
            </div>
          </div>
        </div>
      </SignSchemeProvider>
      </TimezoneProvider>
    </LocaleProvider>
  );
}
