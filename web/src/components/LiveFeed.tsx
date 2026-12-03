"use client";

import { useState } from "react";
import {
  formatUSD,
  tokenDisplayMeta,
  TOKEN_POOL_MAP,
  type Swap,
  type TokenOverview,
  type Transfer,
} from "@/lib/api";
import { useI18n } from "@/lib/i18n";
import { formatClock, useTimezone } from "@/lib/timezone";

type TabMode = "all" | "swaps" | "whales" | "mint_burn";

export function LiveFeed({
  swaps,
  whales,
  selectedToken,
  filterBySelectedPool,
  onTogglePoolFilter,
}: {
  swaps: Swap[];
  whales: Transfer[];
  selectedToken: TokenOverview;
  filterBySelectedPool: boolean;
  onTogglePoolFilter: () => void;
}) {
  const [tab, setTab] = useState<TabMode>("all");
  const { t } = useI18n();
  const { tz } = useTimezone();

  const selectedPool = tokenDisplayMeta(selectedToken).pool;

  const visibleSwaps = filterBySelectedPool
    ? swaps.filter((s) => s.pool?.toLowerCase() === selectedPool.toLowerCase())
    : swaps;

  const visibleWhales = whales.filter((w) => {
    if (tab === "mint_burn") {
      return (
        w.kind === "mint" ||
        w.kind === "burn" ||
        w.kind === "weth_deposit" ||
        w.kind === "weth_withdrawal"
      );
    }
    return true;
  });

  const maxSwapUSD = Math.max(
    1000,
    ...visibleSwaps.map((s) => Number(s.volume_usd || 0)),
  );

  return (
    <section className="overflow-hidden px-2 py-2">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex flex-wrap items-center gap-1">
          <TabButton
            active={tab === "all"}
            onClick={() => setTab("all")}
            label={t.tabTape}
            count={visibleSwaps.length + visibleWhales.length}
          />
          <TabButton
            active={tab === "swaps"}
            onClick={() => setTab("swaps")}
            label={t.tabSwaps}
            count={visibleSwaps.length}
          />
          <TabButton
            active={tab === "whales"}
            onClick={() => setTab("whales")}
            label={t.tabWhales}
            count={whales.filter((w) => w.is_whale).length}
          />
          <TabButton
            active={tab === "mint_burn"}
            onClick={() => setTab("mint_burn")}
            label={t.tabMintBurn}
            count={whales.filter((w) => w.kind !== "transfer").length}
          />
        </div>

        <label className="flex cursor-pointer items-center gap-2 text-[14px] text-sand-300">
          <input
            type="checkbox"
            checked={filterBySelectedPool}
            onChange={onTogglePoolFilter}
            className="h-3.5 w-3.5 rounded border-[var(--line)] accent-[var(--accent)]"
          />
          <span>{t.onlyPool(selectedToken.symbol)}</span>
        </label>
      </div>

      {(tab === "all" || tab === "swaps") && (
        <div className="mt-4 overflow-x-auto">
          <table className="w-full border-collapse text-left text-[14px]">
            <thead>
              <tr className="text-[13px] font-medium text-sand-500">
                <th className="px-3 py-3 font-medium">{t.colTimeBlock}</th>
                <th className="px-3 py-3 font-medium">{t.colType}</th>
                <th className="px-3 py-3 font-medium">{t.colPairPoolShort}</th>
                <th className="px-3 py-3 font-medium">{t.colAmount}</th>
                <th className="px-3 py-3 text-right font-medium">{t.colPriceUsd}</th>
                <th className="px-3 py-3 text-right font-medium">{t.colNotionalUsd}</th>
                <th className="px-3 py-3 font-medium">{t.colMaker}</th>
                <th className="px-3 py-3 text-right font-medium">{t.colTxHash}</th>
              </tr>
            </thead>
            <tbody>
              {visibleSwaps.slice(0, tab === "all" ? 12 : 30).map((s, idx) => {
                const vol = Number(s.volume_usd || 0);
                const isWhaleSwap = vol >= 10000;
                const amt0 = Number(s.amount0 || 0);
                const amt1 = Number(s.amount1 || 0);
                const isBuy = amt0 <= 0;
                const pctWidth = Math.min(100, Math.max(4, Math.round((vol / maxSwapUSD) * 100)));
                // Prefer charted-side USD for the selected token's primary pool; else token0.
                const samePool =
                  s.pool?.toLowerCase() === selectedPool.toLowerCase();
                const priceDisplay =
                  samePool && Number(selectedToken.price_usd || 0) > 0
                    ? // Still show swap-local price, not spot — clarity over matching chart.
                      Number(s.price_usd_token0 || 0) > 0
                      ? s.price_usd_token0
                      : s.price_usd_token1
                    : Number(s.price_usd_token0 || 0) > 0
                      ? s.price_usd_token0
                      : s.price_usd_token1;
                const legs = formatSwapLegs(amt0, amt1, s.pool);

                return (
                  <tr
                    key={`${s.tx_hash}-${s.log_index ?? idx}`}
                    className="flash-row reveal-on-hover relative transition hover:bg-ink-900"
                  >
                    <td className="whitespace-nowrap px-3 py-3 text-sand-300">
                      <div title={s.block_time}>
                        {formatClock(s.block_time, tz, t.justNow)}
                      </div>
                      <a
                        href={`https://basescan.org/block/${s.block_number}`}
                        target="_blank"
                        rel="noreferrer"
                        className="reveal-target text-[12px] text-sand-500 hover:text-accent-400"
                      >
                        #{s.block_number}
                      </a>
                    </td>
                    <td className="whitespace-nowrap px-3 py-3">
                      <span
                        className={`text-[13px] font-medium ${
                          isBuy ? "text-up" : "text-down"
                        }`}
                      >
                        {isBuy ? `↑ ${t.buy}` : `↓ ${t.sell}`}
                        {isWhaleSwap ? " · W" : ""}
                      </span>
                    </td>
                    <td className="whitespace-nowrap px-3 py-3 text-sand-300">
                      {poolLabel(s.pool)}
                    </td>
                    <td className="whitespace-nowrap px-3 py-3 text-[13px] text-sand-300">
                      {legs}
                    </td>
                    <td
                      className={`whitespace-nowrap px-3 py-3 text-right font-medium ${
                        isBuy ? "text-up" : "text-down"
                      }`}
                      title="Per-swap execution price (USD) at this block — may differ from OHLC bucket close"
                    >
                      {formatUSD(priceDisplay)}
                    </td>
                    <td className="relative whitespace-nowrap px-3 py-3 text-right">
                      <div
                        className={`pointer-events-none absolute inset-y-2 right-2 rounded-md ${
                          isBuy ? "bg-up-soft" : "bg-down-soft"
                        }`}
                        style={{ width: `${pctWidth}%` }}
                      />
                      <span className="relative z-10 font-medium text-sand-100">
                        {formatUSD(vol)}
                      </span>
                    </td>
                    <td className="whitespace-nowrap px-3 py-3 text-sand-300">
                      {s.recipient ? (
                        <a
                          href={`https://basescan.org/address/${s.recipient}`}
                          target="_blank"
                          rel="noreferrer"
                          className="hover:text-accent-400"
                        >
                          {short(s.recipient)}
                        </a>
                      ) : (
                        "—"
                      )}
                    </td>
                    <td className="whitespace-nowrap px-3 py-3 text-right">
                      <a
                        href={`https://basescan.org/tx/${s.tx_hash}`}
                        target="_blank"
                        rel="noreferrer"
                        className="reveal-target text-accent-400 hover:opacity-80"
                      >
                        {short(s.tx_hash)}
                      </a>
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      )}

      {(tab === "all" || tab === "whales" || tab === "mint_burn") && (
        <div className="mt-6">
          {tab === "all" && (
            <div className="px-3 pb-2 text-[13px] font-medium text-sand-500">
              {t.supplyFlowHeader}
            </div>
          )}
          <div className="max-h-64 overflow-y-auto">
            <table className="w-full border-collapse text-left text-[14px]">
              <tbody>
                {visibleWhales.slice(0, tab === "all" ? 8 : 30).map((w, idx) => (
                  <tr
                    key={`${w.tx_hash}-${w.log_index ?? idx}`}
                    className="flash-row reveal-on-hover transition hover:bg-ink-900"
                  >
                    <td className="whitespace-nowrap px-3 py-3 text-sand-500">
                      #{w.block_number}
                    </td>
                    <td className="whitespace-nowrap px-3 py-3">
                      <EventBadge kind={w.kind} whale={w.is_whale} />
                    </td>
                    <td className="whitespace-nowrap px-3 py-3 font-medium text-sand-100">
                      {Number(w.amount || 0).toLocaleString(undefined, {
                        maximumFractionDigits: 4,
                      })}{" "}
                      <span className="font-normal text-sand-300">{tokenSymbol(w.token)}</span>
                    </td>
                    <td className="whitespace-nowrap px-3 py-3 text-sand-300">
                      <a
                        href={`https://basescan.org/address/${w.from}`}
                        target="_blank"
                        rel="noreferrer"
                        className="hover:text-accent-400"
                      >
                        {short(w.from)}
                      </a>
                      <span className="mx-2 text-sand-500">→</span>
                      <a
                        href={`https://basescan.org/address/${w.to}`}
                        target="_blank"
                        rel="noreferrer"
                        className="hover:text-accent-400"
                      >
                        {short(w.to)}
                      </a>
                    </td>
                    <td className="whitespace-nowrap px-3 py-3 text-right font-medium text-sand-100">
                      {Number(w.usd_value || 0) > 0 ? formatUSD(w.usd_value) : "—"}
                    </td>
                    <td className="whitespace-nowrap px-3 py-3 text-right">
                      <a
                        href={`https://basescan.org/tx/${w.tx_hash}`}
                        target="_blank"
                        rel="noreferrer"
                        className="reveal-target text-accent-400 hover:opacity-80"
                      >
                        {short(w.tx_hash)}
                      </a>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </div>
      )}
    </section>
  );
}

function TabButton({
  active,
  onClick,
  label,
  count,
}: {
  active: boolean;
  onClick: () => void;
  label: string;
  count: number;
}) {
  return (
    <button
      type="button"
      onClick={onClick}
      className={`flex items-center gap-2 rounded-md px-3 py-1.5 text-[14px] font-medium transition ${
        active
          ? "bg-[var(--accent-soft)] text-accent-400"
          : "text-sand-500 hover:text-sand-100"
      }`}
    >
      <span>{label}</span>
      <span className="text-[13px] font-normal text-sand-500">{count}</span>
    </button>
  );
}

function EventBadge({ kind, whale }: { kind: string; whale: boolean }) {
  const { t } = useI18n();
  const base = "text-[13px] font-medium";
  if (kind === "mint") {
    return <span className={`${base} text-up`}>↑ {t.badgeMint}</span>;
  }
  if (kind === "burn") {
    return <span className={`${base} text-down`}>↓ {t.badgeBurn}</span>;
  }
  if (kind === "weth_deposit") {
    return <span className={`${base} text-accent-400`}>{t.badgeWethWrap}</span>;
  }
  if (kind === "weth_withdrawal") {
    return <span className={`${base} text-amber-300`}>{t.badgeWethUnwrap}</span>;
  }
  return (
    <span className={`${base} text-sand-300`}>
      {whale ? t.badgeWhaleXfer : t.badgeTransfer}
    </span>
  );
}

function poolLabel(addr: string) {
  const a = (addr || "").toLowerCase();
  for (const meta of Object.values(TOKEN_POOL_MAP)) {
    if (meta.pool.toLowerCase() === a) return meta.pairLabel;
  }
  if (a === "0x6cdcb1c4a4d1c3c6d054b27ac5b77e89eafb971d") return "AERO / USDC (V2)";
  return short(addr);
}

function tokenSymbol(addr: string) {
  const a = (addr || "").toLowerCase();
  const map: Record<string, string> = {
    "0x4200000000000000000000000000000000000006": "WETH",
    "0x833589fcd6edb6e08f4c7c32d4f71b54bda02913": "USDC",
    "0xcbb7c0000ab88b473b1f5afd9ef808440eed33bf": "cbBTC",
    "0x940181a94a35a4569e4529a3cdfb74e38fd98631": "AERO",
    "0x532f27101965dd16442e59d40670faf5ebb142e4": "BRETT",
    "0x4ed4e862860bed51a9570b96d89af5e1b0efefed": "DEGEN",
  };
  return map[a] || short(addr);
}

function short(h: string) {
  if (!h) return "—";
  return `${h.slice(0, 6)}…${h.slice(-4)}`;
}

/** Human legs: sold X → bought Y using signed Uni amounts (token0/token1). */
function formatSwapLegs(amount0: number, amount1: number, pool: string) {
  const label = poolLabel(pool);
  const [a, b] = label.includes("/")
    ? label.split("/").map((s) => s.trim())
    : ["t0", "t1"];
  const sold0 = amount0 > 0;
  const qty0 = Math.abs(amount0);
  const qty1 = Math.abs(amount1);
  const fmt = (n: number) =>
    n >= 1000 ? n.toLocaleString("en-US", { maximumFractionDigits: 2 }) : n.toPrecision(4);
  if (sold0) {
    return `${fmt(qty0)} ${a} → ${fmt(qty1)} ${b}`;
  }
  return `${fmt(qty1)} ${b} → ${fmt(qty0)} ${a}`;
}
