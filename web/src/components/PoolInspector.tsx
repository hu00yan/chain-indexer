"use client";

import { formatUSD, tokenDisplayMeta, type Swap, type TokenOverview } from "@/lib/api";
import { useI18n } from "@/lib/i18n";
import { SignChange } from "@/lib/signScheme";

export function PoolInspector({
  token,
  swaps,
}: {
  token: TokenOverview;
  swaps: Swap[];
}) {
  const { t } = useI18n();
  const meta = tokenDisplayMeta(token);
  const poolAddr = meta.pool;

  const poolSwaps = swaps.filter(
    (s) => s.pool?.toLowerCase() === poolAddr.toLowerCase(),
  );
  let buys = Number(token.buys_24h || 0);
  let sells = Number(token.sells_24h || 0);
  let buyVol = Number(token.buy_volume_24h_usd || 0);
  let sellVol = Number(token.sell_volume_24h_usd || 0);

  if (buys + sells === 0 && poolSwaps.length > 0) {
    for (const s of poolSwaps) {
      const v = Number(s.volume_usd || 0);
      if (Number(s.amount0 || 0) <= 0) {
        buys++;
        buyVol += v;
      } else {
        sells++;
        sellVol += v;
      }
    }
  }

  const totalTx = buys + sells;
  const buyTxPct = totalTx > 0 ? Math.round((buys / totalTx) * 100) : 0;
  const totalVol = buyVol + sellVol;
  const buyVolPct = totalVol > 0 ? Math.round((buyVol / totalVol) * 100) : 0;

  // Never invent % moves — empty API fields mean 0, not demo noise.
  const c5m = Number(token.change_5m_pct || 0);
  const c1h = Number(token.change_1h_pct || 0);
  const c6h = Number(token.change_6h_pct || 0);
  const c24h = Number(token.change_24h_pct || 0);
  const hasTvl = Number(token.tvl_usd || 0) > 0;

  return (
    <aside className="flex h-full flex-col gap-8 border-l border-[var(--line)] bg-ink-950 px-6 py-6">
      <div className="reveal-on-hover">
        <div className="flex items-baseline justify-between gap-3">
          <span className="text-[14px] font-normal text-sand-500">
            {meta.pairLabel}
          </span>
          <span className="reveal-target text-[13px] font-normal text-sand-500">
            {meta.dexLabel}
          </span>
        </div>
        <div className="mt-2 flex items-baseline justify-between gap-3">
          <div className="text-[28px] font-semibold tracking-tight text-sand-100">
            {formatUSD(token.price_usd)}
          </div>
          <div className="text-[14px] font-medium">
            <SignChange value={c24h} />{" "}
            <span className="text-sand-500">{t.change24h}</span>
          </div>
        </div>

        <div className="mt-6 grid grid-cols-2 gap-6 text-[14px]">
          <div>
            <div className="text-sand-500">{t.vol24h}</div>
            <div className="mt-1 font-medium text-sand-100">
              {formatUSD(
                Number(token.volume_24h_usd || 0) > 0 ? token.volume_24h_usd : totalVol,
                true,
              )}
            </div>
          </div>
          <div>
            <div className="text-sand-500">{t.estPoolTvl}</div>
            <div className="mt-1 font-medium text-sand-100">
              {hasTvl ? formatUSD(token.tvl_usd, true) : t.tvlUnavailable}
            </div>
          </div>
        </div>
      </div>

      <div className="grid grid-cols-4 gap-2 text-[14px]">
        <ChangeCell label="5M" val={c5m} />
        <ChangeCell label="1H" val={c1h} />
        <ChangeCell label="6H" val={c6h} />
        <ChangeCell label="24H" val={c24h} />
      </div>

      <div className="space-y-5 text-[14px]">
        <div>
          <div className="flex justify-between">
            <span className="text-up">{t.buys(buys)}</span>
            <span className="text-sand-500">{t.txns(totalTx)}</span>
            <span className="text-down">{t.sells(sells)}</span>
          </div>
          <div className="mt-2 flex h-1 overflow-hidden rounded-full bg-ink-800">
            <div className="bg-up transition-all" style={{ width: `${buyTxPct}%` }} />
            <div
              className="bg-down transition-all"
              style={{ width: `${totalTx > 0 ? 100 - buyTxPct : 0}%` }}
            />
          </div>
        </div>

        <div>
          <div className="flex justify-between">
            <span className="text-up">{formatUSD(buyVol, true)}</span>
            <span className="text-sand-500">{t.buySellVol}</span>
            <span className="text-down">{formatUSD(sellVol, true)}</span>
          </div>
          <div className="mt-2 flex h-1 overflow-hidden rounded-full bg-ink-800">
            <div className="bg-up transition-all" style={{ width: `${buyVolPct}%` }} />
            <div
              className="bg-down transition-all"
              style={{ width: `${totalVol > 0 ? 100 - buyVolPct : 0}%` }}
            />
          </div>
        </div>
      </div>

      <div className="reveal-on-hover">
        <div className="mb-4 flex items-baseline justify-between">
          <span className="text-[18px] font-semibold text-sand-100">
            {t.onChainVerification}
          </span>
          <span className="text-[13px] font-medium text-sand-500">{t.verifyRunHint}</span>
        </div>

        <div className="space-y-3 text-[14px]">
          <InfoRow
            label={t.tokenContract}
            value={`${token.address.slice(0, 6)}…${token.address.slice(-4)}`}
            href={`https://basescan.org/token/${token.address}`}
          />
          <InfoRow
            label={t.poolContract}
            value={`${poolAddr.slice(0, 6)}…${poolAddr.slice(-4)}`}
            href={`https://basescan.org/address/${poolAddr}`}
          />
          <InfoRow label={t.tokenDecimals} value={t.tokenDecimalsValue(token.decimals)} />
          <InfoRow label={t.pricingFormula} value={t.pricingFormulaValue} />
          <InfoRow label={t.slot0Parity} value={t.slot0ParityValue} />
          <InfoRow label={t.geckoDiff} value={t.geckoDiffValue} />
          <p className="pt-2 text-[12px] leading-relaxed text-sand-500">
            {token.symbol} · {token.name} · decimals {token.decimals}. Spot is from the
            primary pool above — not a multi-venue composite.
          </p>
        </div>
      </div>
    </aside>
  );
}

function ChangeCell({ label, val }: { label: string; val: number }) {
  return (
    <div className="text-center">
      <div className="text-[13px] font-normal text-sand-500">{label}</div>
      <div className="mt-1 font-medium">
        <SignChange value={val} />
      </div>
    </div>
  );
}

function InfoRow({
  label,
  value,
  href,
}: {
  label: string;
  value: string;
  href?: string;
}) {
  return (
    <div className="flex items-center justify-between gap-3">
      <span className="text-sand-500">{label}</span>
      {href ? (
        <a
          href={href}
          target="_blank"
          rel="noreferrer"
          className="reveal-target text-accent-400 hover:opacity-80"
        >
          {value}
        </a>
      ) : (
        <span className="text-sand-100">{value}</span>
      )}
    </div>
  );
}
