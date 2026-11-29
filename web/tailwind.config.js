/** @type {import('tailwindcss').Config} */
export default {
  content: ["./index.html", "./src/**/*.{ts,tsx}"],
  theme: {
    extend: {
      colors: {
        canvas: "#06090f",
        panel: "#0b1920",
        panel2: "#0f1e24",
        line: "#1a3a40",
        ink: "#e0eded",
        muted: "#6a9e9e",
        faint: "#3d6262",
        accent: "#1da27e",
        accent2: "#1c8585",
        danger: "#e05252",
        warn: "#eab308",
      },
      fontFamily: {
        sans: ["Inter", "system-ui", "-apple-system", "Segoe UI", "sans-serif"],
        mono: ["JetBrains Mono", "ui-monospace", "SFMono-Regular", "Menlo", "monospace"],
      },
    },
  },
  plugins: [],
};
