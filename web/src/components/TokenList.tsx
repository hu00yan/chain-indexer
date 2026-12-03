"use client";

import { useState } from "react";
import { formatUSD, tokenDisplayMeta, type TokenOverview } from "@/lib/api";
import { useI18n } from "@/lib/i18n";
import { SignChange } from "@/lib/signScheme";
import { IconSearch } from "./icons";

export function TokenList({
  tokens,
  selected,
  onSelect,
  onLookup,
}: {
  tokens: TokenOverview[];
  selected: string;
  onSelect: (address: string) => void;
  onLookup?: (address: string) => Promise<void>;
}) {
  const [query, setQuery] = useState("");
  const [looking, setLooking] = useState(false);
  const [lookupErr, setLookupErr] = useState<string | null>(null);
  const { t } = useI18n();

  const trimmed = query.trim();
  const isAddr = /^0x[0-9a-fA-F]{40}$/.test(trimmed);

  const runLookup = async () => {
    if (!onLookup || !isAddr || looking) return;
    setLooking(true);
    setLookupErr(null);
    try {
      await onLookup(trimmed);
      setQuery("");
    } catch (e) {
      setLookupErr(e instanceof Error ? e.message : "Lookup failed");
    } finally {
      setLooking(false);
    }
  };

  const filtered = tokens.filter((tok) => {
    if (!query.trim()) return true;
    const q = query.toLowerCase();
    return (
      tok.symbol.toLowerCase().includes(q) ||
      tok.name.toLowerCase().includes(q) ||
      tok.address.toLowerCase().includes(q)
    );
  });

  return (
    <aside className="flex h-full flex-col border-r border-[var(--line)] bg-ink-950">
      <div className="px-6 pb-4 pt-6">
        <div className="flex items-baseline justify-between gap-3">
          <h2 className="text-[18px] font-semibold text-sand-100">{t.watchlist}</h2>
          <span className="text-[14px] font-normal text-sand-500">
            {t.tokensCount(tokens.length)}
          </span>
        </div>
        <div className="relative mt-4">
          <span className="pointer-events-none absolute left-2 top-1/2 -translate-y-1/2 text-sand-500">
            <IconSearch />
          </span>
          <input
            type="text"
            value={query}
            onChange={(e) => {
              setQuery(e.target.value);
              if (lookupErr) setLookupErr(null);
            }}
            onKeyDown={(e) => {
              if (e.key === "Enter" && isAddr && filtered.length === 0) {
                void runLookup();
              }
            }}
            placeholder={t.filterPlaceholder}
            className="w-full rounded-md border-0 bg-ink-800 py-2.5 pl-10 pr-3 text-[14px] font-normal text-sand-100 placeholder:text-sand-500 outline-none ring-1 ring-[var(--line)] transition focus:ring-[var(--accent)]"
          />
        </div>
      </div>

      <div className="grid grid-cols-[1.2fr_1fr_0.8fr] px-6 pb-2 text-[13px] font-medium text-sand-500">
        <span>{t.colPairPool}</span>
        <span className="text-right">{t.colPrice}</span>
        <span className="text-right">{t.col24hVol}</span>
      </div>

      <ul className="flex-1 overflow-y-auto px-2 pb-4">
        {filtered.length === 0 && isAddr && onLookup && (
          <li className="px-2 py-4">
            <button
              type="button"
              disabled={looking}
              onClick={() => void runLookup()}
              className="w-full rounded-lg bg-[var(--accent)] px-3 py-2.5 text-[13px] font-medium text-white transition hover:opacity-90 disabled:opacity-60"
            >
              {looking ? t.lookupLoading : t.lookupOnChain(trimmed)}
            </button>
            {lookupErr && (
              <p className="mt-2 text-[12px] text-coral-400">{lookupErr}</p>
            )}
          </li>
        )}
        {filtered.map((tok) => {
          const active = selected.toLowerCase() === tok.address.toLowerCase();
          const change = Number(tok.change_24h_pct || 0);
          const meta = tokenDisplayMeta(tok);
          const buys = Number(tok.buys_24h || 0);
          const sells = Number(tok.sells_24h || 0);
          const totalTx = buys + sells;
          const buyRatio = totalTx > 0 ? Math.round((buys / totalTx) * 100) : 50;

          return (
            <li key={tok.address} className="reveal-on-hover">
              <button
                type="button"
                onClick={() => onSelect(tok.address)}
                className={`w-full rounded-lg px-4 py-4 text-left transition ${
                  active ? "bg-ink-800" : "hover:bg-ink-900"
                }`}
              >
                <div className="grid grid-cols-[1.2fr_1fr_0.8fr] items-center gap-2">
                  <div>
                    <div className="flex items-center gap-2">
                      <span className="text-[15px] font-semibold text-sand-100">
                        {tok.symbol}
                      </span>
                      <span className="reveal-target text-[12px] font-normal text-sand-500">
                        {meta.feeLabel}
                      </span>
                    </div>
                    <div className="mt-1 truncate text-[13px] font-normal text-sand-500">
                      {meta.pairLabel}
                    </div>
                  </div>

                  <div className="text-right">
                    <div className="text-[14px] font-medium text-sand-100">
                      {formatUSD(tok.price_usd)}
                    </div>
                    <div className="reveal-target mt-1 text-[12px] text-sand-500">
                      {meta.dexLabel}
                    </div>
                  </div>

                  <div className="text-right">
                    <SignChange value={change} className="text-[14px] font-medium" />
                    <div className="mt-1 text-[12px] text-sand-500">
                      {formatUSD(tok.volume_24h_usd, true)}
                    </div>
                  </div>
                </div>

                <div className="mt-3 flex items-center gap-2">
                  <div className="flex h-1 flex-1 overflow-hidden rounded-full bg-ink-700">
                    <div
                      className="bg-up-bar transition-all"
                      style={{ width: `${buyRatio}%` }}
                    />
                    <div
                      className="bg-down-bar transition-all"
                      style={{ width: `${100 - buyRatio}%` }}
                    />
                  </div>
                  <span className="text-[12px] font-normal text-sand-500">
                    {buys}B/{sells}S
                  </span>
                </div>
              </button>
            </li>
          );
        })}
      </ul>

      <div className="reveal-on-hover px-6 py-4">
        <div className="flex items-center justify-between text-[13px] text-sand-500">
          <span>{t.anchorPool}</span>
          <a
            href="https://basescan.org/address/0xd0b53d9277642d899df5c87a3966a349a798f224"
            target="_blank"
            rel="noreferrer"
            className="reveal-target text-accent-400 hover:opacity-80"
          >
            0xd0b5…f224
          </a>
        </div>
      </div>
    </aside>
  );
}
