"use client";

import type { SyncStatus } from "@/lib/api";
import { LocaleToggle, useI18n } from "@/lib/i18n";
import { TimezoneToggle } from "@/lib/timezone";
import { SignSchemeToggle } from "./SignSchemeToggle";
import { ThemeToggle } from "./ThemeToggle";

function syncPhase(
  status: SyncStatus | null,
  t: ReturnType<typeof useI18n>["t"],
): {
  label: string;
  tone: "neutral" | "good" | "warn" | "bad";
} {
  if (!status || status.indexed_height <= 0) {
    return { label: t.phaseBootstrapping, tone: "warn" };
  }
  const tip = status.chain_tip_height;
  const lag = status.lag_blocks;
  if (tip <= 0) {
    return { label: t.phaseTipUnknown, tone: "warn" };
  }
  if (lag > 200) {
    return { label: t.phaseBackfilling(lag), tone: "warn" };
  }
  if (lag > 5) {
    return { label: t.phaseCatchingUp(lag), tone: "warn" };
  }
  return { label: t.phaseLive, tone: "good" };
}

export function StatusBar({
  status,
  wsConnected,
  swapCount,
  whaleCount,
  apiOnline,
}: {
  status: SyncStatus | null;
  wsConnected: boolean;
  swapCount: number;
  whaleCount: number;
  apiOnline: boolean;
}) {
  const { t } = useI18n();
  const healthy = status?.rpc_healthy ?? false;
  const lag = status?.lag_blocks ?? 0;
  const phase = syncPhase(status, t);

  return (
    <header className="sticky top-0 z-30 border-b border-[var(--line)] bg-[var(--bg0)]/90 backdrop-blur-md">
      <div className="mx-auto flex max-w-[1600px] flex-wrap items-center justify-between gap-4 px-6 py-4">
        <div className="flex items-center gap-4">
          <h1 className="text-[18px] font-semibold tracking-tight text-sand-100">
            chain-indexer
          </h1>
          <span className="text-[14px] font-normal text-sand-500">Base</span>
          <div className="flex items-center gap-1">
            <ThemeToggle />
            <SignSchemeToggle />
            <TimezoneToggle />
            <LocaleToggle />
          </div>
        </div>

        <div className="flex flex-wrap items-center gap-x-5 gap-y-2 text-[14px]">
          <Stat label={t.syncPhase} value={phase.label} tone={phase.tone} />
          <Stat
            label={t.indexedBlock}
            value={
              status && status.indexed_height > 0
                ? `#${status.indexed_height.toLocaleString()}`
                : "—"
            }
            href={
              status && status.indexed_height > 0
                ? `https://basescan.org/block/${status.indexed_height}`
                : undefined
            }
          />
          <Stat
            label={t.chainTip}
            value={
              status && status.chain_tip_height > 0
                ? `#${status.chain_tip_height.toLocaleString()}`
                : "—"
            }
          />
          <Stat
            label={t.blockLag}
            value={status ? `${lag} ${t.blk}` : "—"}
            tone={!status ? "neutral" : lag <= 5 ? "good" : lag <= 30 ? "warn" : "bad"}
          />
          <Stat
            label={t.ethUsd}
            value={
              status?.eth_usd
                ? `$${Number(status.eth_usd).toLocaleString("en-US", { maximumFractionDigits: 2 })}`
                : "—"
            }
            title={
              status?.eth_usd_source
                ? `source=${status.eth_usd_source}`
                : "Chainlink AggregatorV3 when RPC available"
            }
            tone={status?.eth_usd_source === "chainlink" ? "good" : "neutral"}
          />
          <Stat
            label={t.reorgsHealed}
            value={status ? String(status.reorg_count) : "0"}
            tone={status && status.reorg_count > 0 ? "warn" : "neutral"}
          />
          <Stat
            label={t.reconciler}
            value={t.reconcilerValue}
            title={t.reconcilerTitle}
          />
          <Stat label={t.buffer} value={t.bufferValue(swapCount, whaleCount)} />

          <div className="flex items-center gap-4 text-[14px]">
            <div className="flex items-center gap-2">
              <span
                className={`live-dot inline-block h-1.5 w-1.5 rounded-full ${
                  apiOnline && healthy ? "bg-mint-400" : "bg-coral-400"
                }`}
              />
              <span className="text-sand-100">
                {!apiOnline ? t.apiDown : healthy ? t.rpcOk : t.rpcFailover}
              </span>
            </div>
            <div className="flex items-center gap-2">
              <span
                className={`inline-block h-1.5 w-1.5 rounded-full ${
                  wsConnected ? "bg-accent-400" : "bg-sand-500"
                }`}
              />
              <span className="text-sand-300">
                {wsConnected ? t.wsLive : t.wsPoll}
              </span>
            </div>
          </div>
        </div>
      </div>
    </header>
  );
}

function Stat({
  label,
  value,
  tone = "neutral",
  href,
  title,
}: {
  label: string;
  value: string;
  tone?: "neutral" | "good" | "warn" | "bad";
  href?: string;
  title?: string;
}) {
  const valueColor =
    tone === "good"
      ? "text-mint-400"
      : tone === "warn"
        ? "text-amber-300"
        : tone === "bad"
          ? "text-coral-400"
          : "text-sand-100";

  const content = (
    <div title={title} className="flex items-baseline gap-2">
      <span className="text-[14px] font-normal text-sand-500">{label}</span>
      <span className={`text-[14px] font-medium ${valueColor}`}>{value}</span>
    </div>
  );

  if (href) {
    return (
      <a href={href} target="_blank" rel="noreferrer" className="hover:opacity-80">
        {content}
      </a>
    );
  }
  return content;
}
