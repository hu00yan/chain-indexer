import type { Config } from "tailwindcss";

const config: Config = {
  content: ["./src/**/*.{js,ts,jsx,tsx,mdx}"],
  theme: {
    extend: {
      colors: {
        ink: {
          950: "var(--bg0)",
          900: "var(--bg1)",
          800: "var(--bg2)",
          700: "var(--bg3)",
          600: "var(--bg3)",
        },
        mint: {
          400: "var(--mint)",
          500: "var(--mint)",
        },
        coral: {
          400: "var(--coral)",
          500: "var(--coral)",
        },
        // Directional sign colors follow html[data-sign] (green-up | red-up)
        up: {
          DEFAULT: "var(--up)",
          400: "var(--up)",
          500: "var(--up)",
        },
        down: {
          DEFAULT: "var(--down)",
          400: "var(--down)",
          500: "var(--down)",
        },
        sand: {
          100: "var(--text)",
          300: "var(--text-muted)",
          500: "var(--text-faint)",
        },
        accent: {
          400: "var(--accent)",
          500: "var(--accent)",
        },
        amber: {
          200: "var(--warn)",
          300: "var(--warn)",
          400: "var(--warn)",
        },
      },
      fontFamily: {
        sans: ["var(--font-geist-sans)", "system-ui", "sans-serif"],
        mono: ["var(--font-geist-mono)", "ui-monospace", "monospace"],
        display: ["var(--font-geist-sans)", "system-ui", "sans-serif"],
      },
      borderRadius: {
        sm: "8px",
        DEFAULT: "12px",
        md: "12px",
        lg: "20px",
        xl: "28px",
        "2xl": "40px",
      },
      spacing: {
        18: "4.5rem",
      },
    },
  },
  plugins: [],
};

export default config;
