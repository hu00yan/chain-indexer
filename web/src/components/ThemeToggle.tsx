"use client";

import { useEffect, useState } from "react";
import { useI18n } from "@/lib/i18n";
import { IconMoon, IconSun } from "./icons";

export type ThemeMode = "dark" | "light";

const STORAGE_KEY = "chain-indexer-theme";

export function readStoredTheme(): ThemeMode {
  if (typeof window === "undefined") return "dark";
  const v = window.localStorage.getItem(STORAGE_KEY);
  return v === "light" ? "light" : "dark";
}

export function applyTheme(mode: ThemeMode) {
  document.documentElement.dataset.theme = mode;
  window.localStorage.setItem(STORAGE_KEY, mode);
}

export function ThemeToggle() {
  const [theme, setTheme] = useState<ThemeMode>("dark");
  const { t } = useI18n();

  useEffect(() => {
    const initial = readStoredTheme();
    setTheme(initial);
    applyTheme(initial);
  }, []);

  return (
    <button
      type="button"
      title={theme === "dark" ? t.themeToLight : t.themeToDark}
      aria-label={theme === "dark" ? t.themeToLight : t.themeToDark}
      onClick={() => {
        const next: ThemeMode = theme === "dark" ? "light" : "dark";
        setTheme(next);
        applyTheme(next);
      }}
      className="inline-flex h-8 w-8 items-center justify-center rounded-md text-sand-300 transition hover:bg-ink-800 hover:text-sand-100"
    >
      {theme === "dark" ? <IconMoon /> : <IconSun />}
    </button>
  );
}
