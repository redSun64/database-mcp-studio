# Database MCP Studio Development Guide

## Overview

Database MCP Studio forks `googleapis/mcp-toolbox` (`main` baseline: `dafefcb`) and adds a multi-tenant management plane, dynamic runtime manager, metadata persistence, and scoped MCP endpoint routing under `internal/studio/`.

See `docs/toolbox-studio-design.md` for the full technical design.

## Layout Added for Studio

- `cmd/internal/studio/`: `studio` subcommand and shared flags (also exposed via `serve --studio`)
- `migrations/`: Goose SQL migrations embedded via `migrations/embed.go` (compatible with SQLite and PostgreSQL)
- `internal/studio/crypto/`: AES-256-GCM credential encryption and API response redaction
- `internal/studio/store/`: GORM models, pure-Go `modernc.org/sqlite` dialector, PostgreSQL support, token hashing, deployments, and audit logs
- `internal/studio/apps/`: MCP Apps UI resource builder (`ui://...`, `text/html;profile=mcp-app`)
- `internal/studio/config/`: Tenant snapshot to upstream `server.ServerConfig` compiler and YAML exporter
- `internal/studio/runtime/`: `TenantRuntimeManager`, reference-counted hot-swap, and connection pool closer
- `internal/studio/router/`: `/mcp/{tenant}/{endpoint}` MCP HTTP/SSE handler and `/api/v1` control-plane API
- `internal/studio/server.go`: `StudioServer` lifecycle and startup hydration
- `web/`: Phase 2 frontend workspace (`studio/`, `packages/`)

## Verified Prototype Boundaries (Phase 1)

1. **Global MCP Protocol Init**: `mcp.InitializeProtocols` is initialized once at `StudioServer` startup and shared across tenants.
2. **Connection Pool Drain & Close**: Upstream `sources.Source` has no `Close()`. `internal/studio/runtime/closer.go` closes underlying pools (`io.Closer`, `PostgresPool()`, `SQLiteDB()`, `MySQLPool()`, etc.) only after all in-flight requests on a retired `TenantRuntime` release their reference count.
3. **UI Resource & Group Isolation**: Upstream `PrimitiveManager` treats UI resources as globally readable across groups and exposes `groups/list` & `groups/get`. `internal/studio/router/mcp.go` enforces endpoint-level authorization before delegating to `mcp.ProcessMethod`, blocking unauthorized UI resource reads and sibling-endpoint enumeration.

## Running Locally

```bash
# Build Studio SPA (embedded into Go binary)
cd web && pnpm install && pnpm build && cd ..

# Initialize the single super administrator interactively (password >= 12 chars, hidden input)
go run . admin create --studio-db-dsn toolbox-studio.db

# Start Studio mode (default port 8080, SQLite metadata at toolbox-studio.db)
# Set a real master key in production (required):
TOOLBOX_STUDIO_MASTER_KEY='replace-with-a-long-random-secret' CGO_ENABLED=0 go run ./cmd/studio --port 8080
# Explicit local development fallback only:
CGO_ENABLED=0 go run ./cmd/studio --port 8080 --dev-mode

# Or via serve --studio
TOOLBOX_STUDIO_MASTER_KEY='replace-with-a-long-random-secret' go run . serve --studio --port 8080
```

Reset the administrator password with `go run . admin reset-password --studio-db-dsn toolbox-studio.db` (revokes all sessions).

Environment variables / flags:

- `TOOLBOX_STUDIO_MASTER_KEY`: Master key for encrypting source/tool secrets at rest. Required unless `TOOLBOX_STUDIO_DEV_MODE=true` / `--studio-dev-mode` is explicitly enabled for local development.
- `TOOLBOX_STUDIO_MASTER_KEY_PREVIOUS`: Optional comma-separated previous master keys used to decrypt historical ciphertext during rotation.
- `TOOLBOX_STUDIO_TRUST_PROXY_HEADERS=true` or `--studio-trust-proxy-headers`: Trust `X-Forwarded-Proto` / `X-Forwarded-Host` from a configured reverse proxy
- `--studio-admin-token` / `TOOLBOX_STUDIO_ADMIN_TOKEN`: **Deprecated** optional explicit legacy admin bearer token; disabled by default and anonymous mode is not allowed

Authentication and workspace APIs:

- Browser sessions use `POST /api/v1/auth/login` with an HttpOnly, SameSite=Lax session cookie and CSRF token (`X-CSRF-Token` + trusted `Origin` on writes)
- Workspace management: `GET/POST /api/v1/workspaces`, `GET/PATCH /api/v1/workspaces/{workspace}`, `POST .../disable`, `POST .../enable`
- Workspace REST API keys for Coding Agents: `GET/POST/DELETE /api/v1/workspaces/{workspace}/api-keys` (scopes: `workspace:read`, `schema:read`, `draft:read`, `draft:preview`, `draft:write`, `tool:debug`). Omitting scopes creates a minimal `workspace:read` key; GET route access is an explicit allowlist and admin-only routes are denied.
- Workspace Agent Keys (Management MCP): `GET/POST/DELETE /api/v1/workspaces/{workspace}/agents` (`agk_` tokens, distinct from `wak_` workspace API keys and `tbs_` endpoint tokens).
- Management debug/test (`POST .../tools/debug`, Agent `test_tool`) enforces read-only SQL validation, SQLite `query_only`, PostgreSQL read-only session defaults, 15s timeouts, row truncation and response-size limits.
- `/api/v1/tenants/{tenant}` remains as a deprecated compatibility alias for workspace resource routes; business MCP endpoints remain at `/mcp/{workspace}/{endpoint}` with their existing `token`/`none` auth

## Importing Toolbox YAML

In **Settings**, paste YAML and choose **Preview import**, or choose a YAML file to preview it. Preview (`POST /import-yaml?preview=true` under the tenant API) validates the merge without committing it. For a file-based UI resource (`type: file`, `ui: true`), optionally attach the trusted, self-contained HTML file named by `path`. Without an attachment, Studio reuses the existing app or saves a pending draft. Add missing HTML in **MCP Apps** and replace environment placeholders in **Data sources** before publishing. For example, attach `index.html` for `./ui/dist/index.html`. The server matches filenames only; it never opens a path from YAML. Use unique filenames. The import API accepts raw YAML or multipart fields `yaml` and repeated `html` files (2 MiB each, 10 MiB total including multipart overhead).

Each named `group` becomes a token-protected endpoint at `/mcp/{workspace}/{group}` with its own tool list. Bound UI resources follow their tools. Import merges drafts in one transaction and validates references before commit. Configure actual connection values in Studio (YAML environment placeholders are not shell-expanded), issue endpoint tokens and publish separately.

For MySQL, `includeQueryMeta: true` on `mysql-sql` or `mysql-execute-sql` adds rows, columns, query details and a widget hint to MCP structured content. Only enable it for trusted clients: SQL and non-secure bindings are visible. Use `includeChartParams: true` on `mysql-execute-sql` to require `chart_type` and `title`; specify `x_field` and `y_fields` for bar, line or pie charts, or `y_fields` for metrics. Use read-only database credentials and keep arbitrary SQL out of restricted groups.

## Running Studio Tests

```bash
CGO_ENABLED=0 go test -count=1 -v ./internal/studio/... ./internal/server/primitives/...
```

> The pure-Go build uses go-ora. The optional godror import requires CGO. For local agent setup, see [Management MCP](management-mcp.md).

## Multi-datasource architecture (2026-12)

- [Architecture, policy, upgrade/rollback and YAML metadata](studio/multi-datasource-architecture.md)
- [Adding a product](studio/adding-product.md)
- [Adding a protocol driver](studio/adding-driver.md)
- [JDBC vendor driver guide (H2 verified)](studio/jdbc-driver-guide.md)
- [Support matrix and verification record](studio/verification-matrix.md)
- [New connection product picker](studio/new-connection-picker.md)
- [Distribution manifest and upgrade notes](studio/distribution-manifest.md)
- [New connection product picker (with screenshots)](studio/new-connection-picker.md)
- [Distribution manifest, bundled/uninstalled drivers and upgrade notes](studio/distribution-manifest.md)
