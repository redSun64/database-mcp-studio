import fs from "node:fs";
import path from "path";
import { createRequire } from "node:module";
import tailwindcss from "@tailwindcss/vite";
import react from "@vitejs/plugin-react";
import { defineConfig, type Plugin } from "vite";

// Serve Monaco's existing peer distribution from the same origin in Vite and Go Embed.
// Resolve from the React wrapper so pnpm's isolated node_modules layout also works.
const resolve = createRequire(import.meta.url).resolve;
const monacoEntry = resolve("monaco-editor", { paths: [resolve("@monaco-editor/react")] });
const monacoMin = path.resolve(path.dirname(monacoEntry), "..");
if (path.basename(monacoMin) !== "min") {
  throw new Error("Unexpected Monaco distribution layout");
}

// Studio only edits SQL, JSON, YAML, HTML and plain text; drop unused heavy Monaco
// workers (ts/css), non-zh-cn locale packs and .d.ts files from the embedded dist/.
function pruneMonacoDist(): Plugin {
  const removeMatching = (dir: string, shouldDelete: (name: string) => boolean) => {
    if (!fs.existsSync(dir)) return;
    for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
      const fullPath = path.join(dir, entry.name);
      if (entry.isDirectory()) {
        removeMatching(fullPath, shouldDelete);
      } else if (shouldDelete(entry.name)) {
        fs.rmSync(fullPath, { force: true });
      }
    }
  };
  return {
    name: "prune-monaco-dist",
    apply: "build",
    closeBundle() {
      const vsDir = path.resolve(__dirname, "dist/vs");
      removeMatching(vsDir, (name) => name.endsWith(".d.ts"));
      for (const dir of [vsDir, path.join(vsDir, "assets")]) {
        removeMatching(dir, (name) => /^(ts|css)\.worker.*\.js$/.test(name));
      }
      const nlsLangDir = path.join(vsDir, "nls/lang");
      if (fs.existsSync(nlsLangDir)) {
        for (const name of fs.readdirSync(nlsLangDir)) {
          if (name !== "zh-cn.js") {
            fs.rmSync(path.join(nlsLangDir, name), { recursive: true, force: true });
          }
        }
      }
    },
  };
}

export default defineConfig({
  publicDir: monacoMin,
  plugins: [react(), tailwindcss(), pruneMonacoDist()],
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
