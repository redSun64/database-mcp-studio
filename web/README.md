# Database MCP Studio web workspace

From this directory run `pnpm install --frozen-lockfile` and `pnpm build`. Both the Studio SPA and MCP App renderer must exist before Go compiles [embed.go](embed.go). Generated bundles are not committed.

- `studio/`: React, TypeScript, Vite, shadcn/ui and Monaco.
- `app-renderer/`: self-contained MCP App renderer.
- `packages/`: shared types and utilities.

Run `pnpm dev:studio` for development with the server on port 8080. Rebuild the web bundles and Go binary to update the embedded UI. See the [root README](../README.md).
