import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import pxScale from "./src/pxscale.ts";

// `npm run dev` serves the UI on :5173 and proxies the API to a local
// `rackward serve` (make dev). The production build is embedded in the binary.
const backend = process.env.RACKWARD_DEV_BACKEND ?? "http://127.0.0.1:8080";

export default defineConfig({
  plugins: [react()],
  // Lengths follow the UI size (src/pxscale.ts).
  css: { postcss: { plugins: [pxScale()] } },
  build: { outDir: "dist", emptyOutDir: true, sourcemap: false, chunkSizeWarningLimit: 1000 },
  server: {
    port: 5173,
    proxy: {
      "/api": { target: backend, changeOrigin: false },
      "/healthz": { target: backend },
    },
  },
});
