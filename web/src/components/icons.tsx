/** Reicon-like: 18px stroke 1.5 inside 24px hit area. Inline SVG only. */

type IconProps = {
  className?: string;
  title?: string;
};

const box = "inline-flex h-6 w-6 items-center justify-center";
const stroke = {
  width: 18,
  height: 18,
  viewBox: "0 0 24 24",
  fill: "none",
  stroke: "currentColor",
  strokeWidth: 1.5,
  strokeLinecap: "round" as const,
  strokeLinejoin: "round" as const,
  "aria-hidden": true as const,
};

export function IconSun({ className, title }: IconProps) {
  return (
    <span className={`${box} ${className ?? ""}`} title={title}>
      <svg {...stroke}>
        <circle cx="12" cy="12" r="4" />
        <path d="M12 2v2M12 20v2M4.93 4.93l1.41 1.41M17.66 17.66l1.41 1.41M2 12h2M20 12h2M4.93 19.07l1.41-1.41M17.66 6.34l1.41-1.41" />
      </svg>
    </span>
  );
}

export function IconMoon({ className, title }: IconProps) {
  return (
    <span className={`${box} ${className ?? ""}`} title={title}>
      <svg {...stroke}>
        <path d="M21 14.5A8.5 8.5 0 0 1 9.5 3 7 7 0 1 0 21 14.5z" />
      </svg>
    </span>
  );
}

export function IconSearch({ className, title }: IconProps) {
  return (
    <span className={`${box} ${className ?? ""}`} title={title}>
      <svg {...stroke}>
        <circle cx="11" cy="11" r="6.5" />
        <path d="M16.5 16.5 21 21" />
      </svg>
    </span>
  );
}
