"use client";

import { useEffect, useRef, useState } from "react";
import {
  ColorType,
  TickMarkType,
  createChart,
  type IChartApi,
  type ISeriesApi,
  type CandlestickData,
  type HistogramData,
  type Time,
} from "lightweight-charts";
import {
  formatUSD,
  tokenDisplayMeta,
  type Candle,
  type CandleResponse,
  type SyncStatus,
  type TokenOverview,
} from "@/lib/api";
import { useI18n } from "@/lib/i18n";
import { useSignScheme } from "@/lib/signScheme";
import { formatTickTime, formatUnixBucket, tzSuffix, useTimezone } from "@/lib/timezone";

function readSignColors() {
  const styles = getComputedStyle(document.documentElement);
  return {
    muted: styles.getPropertyValue("--text-muted").trim() || "#a1a1a6",
    panel: styles.getPropertyValue("--bg3").trim() || "#1a1a1a",
    up: styles.getPropertyValue("--up").trim() || "#30d158",
    down: styles.getPropertyValue("--down").trim() || "#ff453a",
    upSoft: styles.getPropertyValue("--up-soft").trim() || "rgba(48, 209, 88, 0.22)",
    downSoft: styles.getPropertyValue("--down-soft").trim() || "rgba(255, 69, 58, 0.22)",
    accent: styles.getPropertyValue("--accent").trim() || "#0a84ff",
  };
}

export function CandleChart({
  token,
  poolAddress,
  candles,
  interval,
  onInterval,
  range = "7d",
  onRange,
  synthetic = false,
  meta = null,
  status = null,
}: {
  token: TokenOverview;
  poolAddress: string;
  candles: Candle[];
  interval: string;
  onInterval: (v: string) => void;
  range?: string;
  onRange?: (v: string) => void;
  synthetic?: boolean;
  meta?: CandleResponse | null;
  status?: SyncStatus | null;
}) {
  const ref = useRef<HTMLDivElement>(null);
  const chartRef = useRef<IChartApi | null>(null);
  const candleSeriesRef = useRef<ISeriesApi<"Candlestick"> | null>(null);
  const volSeriesRef = useRef<ISeriesApi<"Histogram"> | null>(null);
  const { scheme } = useSignScheme();
  const { tz } = useTimezone();

  const [hovered, setHovered] = useState<{
    time?: string;
    bucketISO?: string;
    open: number;
    high: number;
    low: number;
    close: number;
    vol: number;
  } | null>(null);

  useEffect(() => {
    if (!ref.current) return;
    const colors = readSignColors();
    const chart = createChart(ref.current, {
      layout: {
        background: { type: ColorType.Solid, color: "transparent" },
        textColor: colors.muted,
        fontFamily: "var(--font-geist-sans), system-ui, sans-serif",
        fontSize: 12,
      },
      grid: {
        vertLines: { color: "rgba(128,128,128,0.06)" },
        horzLines: { color: "rgba(128,128,128,0.06)" },
      },
      crosshair: {
        vertLine: { color: colors.accent, labelBackgroundColor: colors.panel },
        horzLine: { color: colors.accent, labelBackgroundColor: colors.panel },
      },
      rightPriceScale: {
        borderVisible: false,
        scaleMargins: { top: 0.08, bottom: 0.24 },
      },
      timeScale: {
        borderVisible: false,
        timeVisible: true,
        secondsVisible: false,
      },
      height: 380,
    });

    const candleSeries = chart.addCandlestickSeries({
      upColor: colors.up,
      downColor: colors.down,
      borderVisible: false,
      wickUpColor: colors.up,
      wickDownColor: colors.down,
    });

    const volSeries = chart.addHistogramSeries({
      priceFormat: { type: "volume" },
      priceScaleId: "",
    });
    volSeries.priceScale().applyOptions({
      scaleMargins: { top: 0.78, bottom: 0 },
    });

    chartRef.current = chart;
    candleSeriesRef.current = candleSeries;
    volSeriesRef.current = volSeries;

    chart.subscribeCrosshairMove((param) => {
      if (!param.time || !param.seriesData) {
        setHovered(null);
        return;
      }
      const c = param.seriesData.get(candleSeries) as CandlestickData | undefined;
      const v = param.seriesData.get(volSeries) as HistogramData | undefined;
      if (c) {
        const sec = param.time as number;
        setHovered({
          bucketISO: new Date(sec * 1000).toISOString(),
          open: c.open,
          high: c.high,
          low: c.low,
          close: c.close,
          vol: v?.value ?? 0,
        });
      }
    });

    const ro = new ResizeObserver(() => {
      if (ref.current) chart.applyOptions({ width: ref.current.clientWidth });
    });
    ro.observe(ref.current);
    return () => {
      ro.disconnect();
      chart.remove();
      chartRef.current = null;
      candleSeriesRef.current = null;
      volSeriesRef.current = null;
    };
  }, [scheme]);

  useEffect(() => {
    if (!candleSeriesRef.current || !volSeriesRef.current) return;
    const colors = readSignColors();

    const cData: CandlestickData[] = [];
    const vData: HistogramData[] = [];

    for (const c of candles) {
      const t = Math.floor(new Date(c.bucket).getTime() / 1000) as Time;
      const open = Number(c.open);
      const high = Number(c.high);
      const low = Number(c.low);
      const close = Number(c.close);
      const vol = Number(c.volume_usd || 0);
      if (!Number.isFinite(open) || open <= 0) continue;
      cData.push({ time: t, open, high, low, close });
      vData.push({
        time: t,
        value: vol,
        color: close >= open ? colors.upSoft : colors.downSoft,
      });
    }

    candleSeriesRef.current.setData(cData);
    volSeriesRef.current.setData(vData);
    chartRef.current?.timeScale().fitContent();
  }, [candles, scheme]);

  useEffect(() => {
    chartRef.current?.applyOptions({
      localization: {
        timeFormatter: (time: Time) =>
          typeof time === "number" ? formatUnixBucket(time, tz) : String(time),
      },
      timeScale: {
        tickMarkFormatter: (time: Time, tickMarkType: TickMarkType) => {
          if (typeof time !== "number") return String(time);
          const showDate =
            tickMarkType === TickMarkType.Year ||
            tickMarkType === TickMarkType.Month ||
            tickMarkType === TickMarkType.DayOfMonth;
          return formatTickTime(time, tz, showDate);
        },
      },
    });
  }, [tz, scheme]);

  const { t } = useI18n();
  const intervals = ["1m", "5m", "1h", "1d"];
  const ranges = ["24h", "7d", "30d", "1y", "3y"];
  const displayMeta = tokenDisplayMeta(token);
  const lastCandle = candles.length > 0 ? candles[candles.length - 1] : null;
  const displayOHLC = hovered || (lastCandle
    ? {
        bucketISO: lastCandle.bucket,
        open: Number(lastCandle.open),
        high: Number(lastCandle.high),
        low: Number(lastCandle.low),
        close: Number(lastCandle.close),
        vol: Number(lastCandle.volume_usd),
      }
    : null);
  const displayOHLCTime =
    displayOHLC?.bucketISO
      ? formatUnixBucket(Math.floor(new Date(displayOHLC.bucketISO).getTime() / 1000), tz)
      : "—";
  const source = synthetic ? "synthetic" : meta?.source || "indexed";
  const lag = status?.lag_blocks ?? 0;

  return (
    <section className="reveal-on-hover px-2 py-2">
      <div className="flex flex-wrap items-start justify-between gap-4">
        <div>
          <div className="flex flex-wrap items-baseline gap-3">
            <h2 className="text-[18px] font-semibold text-sand-100">
              {displayMeta.pairLabel}
            </h2>
            <span className="text-[14px] font-normal text-sand-500">
              {displayMeta.dexLabel} · {displayMeta.feeLabel}
            </span>
            <a
              href={`https://basescan.org/address/${poolAddress}`}
              target="_blank"
              rel="noreferrer"
              className="reveal-target text-[13px] font-normal text-accent-400 hover:opacity-80"
            >
              {poolAddress.slice(0, 6)}…{poolAddress.slice(-4)}
            </a>
          </div>
          {displayOHLC && (
            <div className="mt-3 flex flex-wrap items-center gap-x-4 gap-y-1 text-[14px]">
              <span className="text-sand-500">
                {t.ohlcBucket}{" "}
                <span className="font-medium text-sand-100">
                  {displayOHLCTime}
                </span>
              </span>
              <span className="text-sand-500">
                {t.ohlcO}{" "}
                <span className="font-medium text-sand-100">{formatUSD(displayOHLC.open)}</span>
              </span>
              <span className="text-sand-500">
                {t.ohlcH}{" "}
                <span className="font-medium text-up">{formatUSD(displayOHLC.high)}</span>
              </span>
              <span className="text-sand-500">
                {t.ohlcL}{" "}
                <span className="font-medium text-down">{formatUSD(displayOHLC.low)}</span>
              </span>
              <span className="text-sand-500">
                {t.ohlcC}{" "}
                <span className="font-medium text-sand-100">{formatUSD(displayOHLC.close)}</span>
              </span>
              <span className="text-sand-500">
                {t.ohlcVol}{" "}
                <span className="font-medium text-accent-400">
                  {formatUSD(displayOHLC.vol, true)}
                </span>
              </span>
            </div>
          )}
          <p className="mt-3 max-w-3xl text-[12px] leading-relaxed text-sand-500">
            {t.scopePoolOnly} · {t.priceVsTapeHint} · {t.sourceLabel}:{" "}
            <span className="text-sand-300">{source}</span>
            {meta?.cache ? ` · cache=${meta.cache}` : ""}
            {lag > 0 ? ` · ${t.indexerLag(lag)}` : ""}
            {" · "}
            {tzSuffix(tz)}
          </p>
        </div>

        <div className="flex flex-wrap items-center gap-4">
          <Segmented options={ranges} value={range} onChange={(v) => onRange?.(v)} />
          <Segmented options={intervals} value={interval} onChange={onInterval} accent />
        </div>
      </div>

      <div className="mt-4">
        {synthetic && (
          <p className="mb-3 text-[13px] font-normal text-amber-300">{t.syntheticBanner}</p>
        )}
        {!synthetic && candles.length > 0 && (
          <p className="mb-3 text-[12px] font-normal text-sand-500">{t.chartSourceIndexed}</p>
        )}
        {!synthetic && candles.length === 0 && (
          <p className="mb-3 text-[13px] font-normal text-sand-500">{t.waitingCandles}</p>
        )}
        <div ref={ref} className="w-full" />
      </div>
    </section>
  );
}

function Segmented({
  options,
  value,
  onChange,
  accent = false,
}: {
  options: string[];
  value: string;
  onChange: (v: string) => void;
  accent?: boolean;
}) {
  return (
    <div className="flex items-center gap-1">
      {options.map((opt) => {
        const active = value === opt;
        return (
          <button
            key={opt}
            type="button"
            onClick={() => onChange(opt)}
            className={`rounded-md px-3 py-1.5 text-[13px] font-medium transition ${
              active
                ? accent
                  ? "bg-[var(--accent-soft)] text-accent-400"
                  : "bg-ink-800 text-sand-100"
                : "text-sand-500 hover:text-sand-100"
            }`}
          >
            {opt.toUpperCase()}
          </button>
        );
      })}
    </div>
  );
}
