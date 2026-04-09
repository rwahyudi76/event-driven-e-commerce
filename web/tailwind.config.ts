import type { Config } from "tailwindcss";

const config: Config = {
  content: [
    "./src/pages/**/*.{js,ts,jsx,tsx,mdx}",
    "./src/components/**/*.{js,ts,jsx,tsx,mdx}",
    "./src/app/**/*.{js,ts,jsx,tsx,mdx}",
  ],
  theme: {
    extend: {
      colors: {
        surface: {
          DEFAULT: "#101419",
          "container-lowest": "#0a0e13",
          "container-low": "#181c21",
          container: "#1c2025",
          "container-high": "#262a30",
          "container-highest": "#31353b",
          bright: "#36393f",
          dim: "#101419",
          variant: "#31353b",
        },
        background: "#101419",
        primary: {
          DEFAULT: "#adc6ff",
          container: "#4d8eff",
          fixed: "#d8e2ff",
          "fixed-dim": "#adc6ff",
        },
        secondary: {
          DEFAULT: "#4edea3",
          container: "#00a572",
          fixed: "#6ffbbe",
          "fixed-dim": "#4edea3",
        },
        tertiary: {
          DEFAULT: "#ffb3ad",
          container: "#ff5451",
        },
        error: {
          DEFAULT: "#ffb4ab",
          container: "#93000a",
        },
        "on-surface": {
          DEFAULT: "#e0e2ea",
          variant: "#c2c6d6",
        },
        "on-primary": {
          DEFAULT: "#002e6a",
          container: "#00285d",
        },
        "on-secondary": {
          DEFAULT: "#003824",
          container: "#00311f",
        },
        "on-background": "#e0e2ea",
        outline: {
          DEFAULT: "#8c909f",
          variant: "#424754",
        },
      },
      fontFamily: {
        sans: ["var(--font-inter)", "Inter", "system-ui", "sans-serif"],
        mono: [
          "var(--font-jetbrains-mono)",
          "JetBrains Mono",
          "Fira Code",
          "monospace",
        ],
      },
      borderRadius: {
        DEFAULT: "0.125rem",
        sm: "0.125rem",
        md: "0.125rem",
        lg: "0.25rem",
        xl: "0.5rem",
      },
      animation: {
        pulse: "pulse 2s cubic-bezier(0.4, 0, 0.6, 1) infinite",
        "glow-primary":
          "glow-primary 2s ease-in-out infinite alternate",
        "glow-secondary":
          "glow-secondary 2s ease-in-out infinite alternate",
        "glow-error":
          "glow-error 1.5s ease-in-out infinite alternate",
        "fade-in": "fade-in 0.2s ease-out",
        "slide-in-left": "slide-in-left 0.2s ease-out",
        "slide-in-up": "slide-in-up 0.15s ease-out",
      },
      keyframes: {
        "glow-primary": {
          "0%": { boxShadow: "0 0 4px rgba(173, 198, 255, 0.1)" },
          "100%": { boxShadow: "0 0 12px rgba(173, 198, 255, 0.3)" },
        },
        "glow-secondary": {
          "0%": { boxShadow: "0 0 4px rgba(78, 222, 163, 0.1)" },
          "100%": { boxShadow: "0 0 12px rgba(78, 222, 163, 0.3)" },
        },
        "glow-error": {
          "0%": { boxShadow: "0 0 4px rgba(255, 180, 171, 0.1)" },
          "100%": { boxShadow: "0 0 12px rgba(255, 180, 171, 0.4)" },
        },
        "fade-in": {
          "0%": { opacity: "0" },
          "100%": { opacity: "1" },
        },
        "slide-in-left": {
          "0%": { opacity: "0", transform: "translateX(-8px)" },
          "100%": { opacity: "1", transform: "translateX(0)" },
        },
        "slide-in-up": {
          "0%": { opacity: "0", transform: "translateY(4px)" },
          "100%": { opacity: "1", transform: "translateY(0)" },
        },
      },
    },
  },
  plugins: [],
};

export default config;
