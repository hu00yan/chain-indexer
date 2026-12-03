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

/** green-up: mint=涨/买 coral=跌/卖 · red-up: coral=涨/买 mint=跌/卖 */
export type SignScheme = "green-up" | "red-up";

const STORAGE_KEY = "chain-indexer-sign";

type Ctx = {
  scheme: SignScheme;
  setScheme: (s: SignScheme) => void;
  toggle: () => void;
};

const SignSchemeContext = createContext<Ctx | null>(null);

export function readStoredSignScheme(): SignScheme {
  if (typeof window === "undefined") return "green-up";
  try {
    const v = localStorage.getItem(STORAGE_KEY);
    if (v === "green-up" || v === "red-up") return v;
  } catch {
    /* ignore */
  }
  return "green-up";
}

export function SignSchemeProvider({ children }: { children: ReactNode }) {
  const [scheme, setSchemeState] = useState<SignScheme>("green-up");

  useEffect(() => {
    const initial = readStoredSignScheme();
    setSchemeState(initial);
    document.documentElement.dataset.sign = initial;
  }, []);

  const setScheme = useCallback((s: SignScheme) => {
    setSchemeState(s);
    document.documentElement.dataset.sign = s;
    try {
      localStorage.setItem(STORAGE_KEY, s);
    } catch {
      /* ignore */
    }
  }, []);

  const toggle = useCallback(() => {
    setScheme(scheme === "green-up" ? "red-up" : "green-up");
  }, [scheme, setScheme]);

  const value = useMemo(
    () => ({ scheme, setScheme, toggle }),
    [scheme, setScheme, toggle],
  );

  return (
    <SignSchemeContext.Provider value={value}>{children}</SignSchemeContext.Provider>
  );
}

export function useSignScheme(): Ctx {
  const ctx = useContext(SignSchemeContext);
  if (!ctx) {
    throw new Error("useSignScheme requires SignSchemeProvider");
  }
  return ctx;
}

/** Signed % / delta with color + arrow + explicit +/- (a11y beyond hue). */
export function SignChange({
  value,
  digits = 2,
  suffix = "%",
  className = "",
}: {
  value: number;
  digits?: number;
  suffix?: string;
  className?: string;
}) {
  const n = Number.isFinite(value) ? value : 0;
  const dir = n > 0 ? "up" : n < 0 ? "down" : "flat";
  const arrow = dir === "up" ? "↑" : dir === "down" ? "↓" : "·";
  const sign = n > 0 ? "+" : "";
  const color =
    dir === "up" ? "text-up" : dir === "down" ? "text-down" : "text-sand-300";
  const label =
    dir === "up" ? "up" : dir === "down" ? "down" : "unchanged";

  return (
    <span
      className={`${color} ${className}`}
      title={label}
      aria-label={`${label} ${sign}${Math.abs(n).toFixed(digits)}${suffix}`}
    >
      <span aria-hidden="true">{arrow} </span>
      {sign}
      {n.toFixed(digits)}
      {suffix}
    </span>
  );
}

export function signToneClass(positive: boolean): string {
  return positive ? "text-up" : "text-down";
}

export function signBgClass(positive: boolean, soft = false): string {
  if (soft) return positive ? "bg-up/20" : "bg-down/20";
  return positive ? "bg-up" : "bg-down";
}
