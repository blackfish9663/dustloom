import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";

// In development, run `dustloom ui <root>` (port 7749) and `npm run dev`;
// API calls are proxied to it.
export default defineConfig({
  plugins: [react()],
  build: { outDir: "dist", emptyOutDir: true, chunkSizeWarningLimit: 1600, sourcemap: false },
  server: { proxy: { "/api": "http://127.0.0.1:7749" } },
});
