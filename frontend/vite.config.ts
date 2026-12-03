import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";
import path from "node:path";
import { fileURLToPath } from "node:url";

const rootDir = path.dirname(fileURLToPath(import.meta.url));

export default defineConfig({
  plugins: [react(), tailwindcss()],
  resolve: {
    alias: {
      "monaco-codicon.css": path.resolve(
        rootDir,
        "node_modules/monaco-editor/esm/vs/base/browser/ui/codicons/codicon/codicon.css",
      ),
      "monaco-codicon-modifiers.css": path.resolve(
        rootDir,
        "node_modules/monaco-editor/esm/vs/base/browser/ui/codicons/codicon/codicon-modifiers.css",
      ),
    },
  },
  server: {
    port: 5173,
    strictPort: true,
    proxy: {
      "/api": {
        target: "http://127.0.0.1:8787",
        changeOrigin: true,
        configure(proxy) {
          proxy.on("proxyReq", (request, incoming) => {
            // Preserve rejection of foreign origins at the application boundary.
            if (incoming.headers.origin === "http://127.0.0.1:5173")
              request.setHeader("Origin", "http://127.0.0.1:8787");
          });
        },
      },
    },
  },
  build: { target: "safari17", chunkSizeWarningLimit: 1400 },
  worker: { format: "es" },
});
