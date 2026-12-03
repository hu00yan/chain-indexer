"use client";

import { createContext, useContext, useEffect, useState, type ReactNode } from "react";
import { useI18n } from "./i18n";

export type TimezoneMode = "utc" | "utc8";

const STORAGE_KEY = "chain-indexer-tz";

const TimezoneContext = createContext<{
  tz: TimezoneMode;
  setTz: (m: TimezoneMode) => void;
  toggle: () => void;
}>({
  tz: "utc8",
  setTz: () => {},
  toggle: () => {},
});

export function TimezoneProvider({ children }: { children: ReactNode }) {
  const [tz, setTzState] = useState<TimezoneMode>("utc8");

  useEffect(() => {
    try {
      const saved = window.localStorage.getItem(STORAGE_KEY);
      if (saved === "utc" || saved === "utc8") {
        setTzState(saved);
      }
    } catch {
      // ignore storage errors
    }
  }, []);

  const setTz = (m: TimezoneMode) => {
    setTzState(m);
    try {
      window.localStorage.setItem(STORAGE_KEY, m);
    } catch {
      // ignore storage errors
    }
  };

  const toggle = () => setTz(tz === "utc8" ? "utc" : "utc8");

  return (
    <TimezoneContext.Provider value={{ tz, setTz, toggle }}>
      {children}
    </TimezoneContext.Provider>
  );
}

export function useTimezone() {
  return useContext(TimezoneContext);
}

export function TimezoneToggle() {
  const { tz, toggle } = useTimezone();
  const { locale } = useI18n();
  const title =
    locale === "zh-CN"
      ? tz === "utc8"
        ? "当前：UTC+8（点击切换为 UTC）"
        : "当前：UTC（点击切换为 UTC+8）"
      : tz === "utc8"
        ? "Timezone: UTC+8 (click to switch to UTC)"
        : "Timezone: UTC (click to switch to UTC+8)";
  return (
    <button
      type="button"
      onClick={toggle}
      title={title}
      aria-label={title}
      className="inline-flex h-8 items-center justify-center rounded-md px-2 text-[12px] font-medium text-sand-300 transition hover:bg-ink-800 hover:text-sand-100"
    >
      {tz === "utc8" ? "UTC+8" : "UTC"}
    </button>
  );
}

function shiftedDate(ms: number, tz: TimezoneMode): Date {
  const offsetMs = tz === "utc8" ? 8 * 3600 * 1000 : 0;
  return new Date(ms + offsetMs);
}

export function tzSuffix(tz: TimezoneMode): string {
  return tz === "utc8" ? "UTC+8" : "UTC";
}

export function formatUnixBucket(sec: number, tz: TimezoneMode): string {
  const d = shiftedDate(sec * 1000, tz);
  return d.toISOString().replace("T", " ").slice(0, 16) + " " + tzSuffix(tz);
}

export function formatTickTime(sec: number, tz: TimezoneMode, showDate: boolean): string {
  const d = shiftedDate(sec * 1000, tz);
  const iso = d.toISOString();
  return showDate ? iso.slice(5, 10) : iso.slice(11, 16);
}

export function formatClock(iso: string, tz: TimezoneMode, fallback: string): string {
  if (!iso) return fallback;
  const raw = new Date(iso);
  if (Number.isNaN(raw.getTime())) return fallback;
  const d = shiftedDate(raw.getTime(), tz);
  return d.toISOString().slice(11, 19) + " " + tzSuffix(tz);
}
