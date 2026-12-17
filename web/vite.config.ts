import path from "node:path";

import tailwindcss from "@tailwindcss/vite";
import react from "@vitejs/plugin-react";
import { defineConfig } from "vite";

const apiTarget = process.env.RONCE_API_URL ?? "http://localhost:8080";

export default defineConfig({
  plugins: [react(), tailwindcss()],
  build: {
    // Pages are code-split per route; the topology chunk is inherently large
    // (xyflow + elkjs) but lazy — only fetched when visiting /topology.
    chunkSizeWarningLimit: 1800,
    rolldownOptions: {
      onLog(level, log, defaultHandler) {
        // react-compiler-runtime (dep of @xyflow/react) ships a "use no memo"
        // module directive rolldown can't preserve. Harmless: we don't run the
        // React Compiler transform, so the directive has no consumer here.
        if (log.code === "MODULE_LEVEL_DIRECTIVE" && log.id?.includes("react-compiler-runtime")) {
          return;
        }
        defaultHandler(level, log);
      },
    },
  },
  resolve: {
    alias: { "@": path.resolve(import.meta.dirname, "src") },
  },
  server: {
    port: 5173,
    proxy: {
      "/api": { target: apiTarget, changeOrigin: true },
      "/mcp": {
        target: apiTarget,
        changeOrigin: true,
        // SSE/streaming: let the stream flush through.
        configure: (proxy) => {
          proxy.on("proxyRes", (res) => {
            if (res.headers["content-type"]?.includes("text/event-stream")) {
              res.headers["cache-control"] = "no-cache";
            }
          });
        },
      },
      "/healthz": { target: apiTarget, changeOrigin: true },
      "/readyz": { target: apiTarget, changeOrigin: true },
    },
  },
});
