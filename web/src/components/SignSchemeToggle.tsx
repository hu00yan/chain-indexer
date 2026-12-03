"use client";

import { useI18n } from "@/lib/i18n";
import { useSignScheme } from "@/lib/signScheme";

export function SignSchemeToggle() {
  const { scheme, toggle } = useSignScheme();
  const { t } = useI18n();
  const greenUp = scheme === "green-up";

  return (
    <button
      type="button"
      onClick={toggle}
      title={greenUp ? t.signToRedUp : t.signToGreenUp}
      aria-label={greenUp ? t.signToRedUp : t.signToGreenUp}
      className="inline-flex h-6 items-center gap-1 rounded-md px-1.5 text-[12px] font-medium text-sand-500 transition hover:bg-ink-800 hover:text-sand-100"
    >
      <span className="inline-flex items-center gap-0.5" aria-hidden="true">
        <span className={greenUp ? "text-up" : "text-down"}>▲</span>
        <span className={greenUp ? "text-down" : "text-up"}>▼</span>
      </span>
      <span className="hidden sm:inline">{greenUp ? t.signGreenUp : t.signRedUp}</span>
    </button>
  );
}
