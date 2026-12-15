import path from "path";
import { createRequire } from "node:module";
import tailwindcss from "@tailwindcss/vite";
import react from "@vitejs/plugin-react";
import { defineConfig } from "vite";

// Serve Monaco's existing peer distribution from the same origin in Vite and Go Embed.
// Resolve from the React wrapper so pnpm's isolated node_modules layout also works.
const resolve = createRequire(import.meta.url).resolve;
const monacoEntry = resolve("monaco-editor", { paths: [resolve("@monaco-editor/react")] });
const monacoMin = path.resolve(path.dirname(monacoEntry), "..");
if (path.basename(monacoMin) !== "min") {
  throw new Error("Unexpected Monaco distribution layout");
}

export default defineConfig({
  publicDir: monacoMin,
  plugins: [react(), tailwindcss()],
  resolve: {
    alias: {
      "@": path.resolve(__dirname, "./src"),
    },
  },
  server: {
    port: 5173,
    proxy: {
      "/api": "http://127.0.0.1:8080",
      "/mcp": "http://127.0.0.1:8080",
      "/healthz": "http://127.0.0.1:8080",
    },
  },
});
