import { defineConfig } from "vitest/config";
import react from "@vitejs/plugin-react";
import path from "node:path";
import { fileURLToPath } from "node:url";

const rootDir = path.dirname(fileURLToPath(import.meta.url));

export default defineConfig({
  plugins: [react()],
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
  test: {
    environment: "jsdom",
    include: ["tests/ui/**/*.test.tsx", "tests/ui/**/*.test.ts"],
    setupFiles: ["./tests/ui/setup.ts"],
    restoreMocks: true,
  },
});
