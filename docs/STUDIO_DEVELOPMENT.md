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
- `web/`: Phase 2 frontend workspace (`studio/`, `app-renderer/`, `packages/`)

## Verified Prototype Boundaries (Phase 1)

1. **Global MCP Protocol Init**: `mcp.InitializeProtocols` is initialized once at `StudioServer` startup and shared across tenants.
2. **Connection Pool Drain & Close**: Upstream `sources.Source` has no `Close()`. `internal/studio/runtime/closer.go` closes underlying pools (`io.Closer`, `PostgresPool()`, `SQLiteDB()`, `MySQLPool()`, etc.) only after all in-flight requests on a retired `TenantRuntime` release their reference count.
3. **UI Resource & Group Isolation**: Upstream `PrimitiveManager` treats UI resources as globally readable across groups and exposes `groups/list` & `groups/get`. `internal/studio/router/mcp.go` enforces endpoint-level authorization before delegating to `mcp.ProcessMethod`, blocking unauthorized UI resource reads and sibling-endpoint enumeration.

## Running Locally

```bash
# Build Studio SPA + MCP App Renderer (embedded into Go binary)
cd web && pnpm install && pnpm build && cd ..

# Start Studio mode (default port 8080, SQLite metadata at toolbox-studio.db)
CGO_ENABLED=0 go run ./cmd/studio --port 8080

# Or via serve --studio
go run . serve --studio --port 8080
```

Environment variables:

- `TOOLBOX_STUDIO_MASTER_KEY`: Master key for encrypting source secrets at rest
- `TOOLBOX_STUDIO_ADMIN_TOKEN`: Optional bearer token protecting `/api/v1/*`

## Running Studio Tests

```bash
CGO_ENABLED=0 go test -count=1 -v ./internal/studio/... ./internal/server/primitives/...
```

> The pure-Go build uses go-ora. The optional godror import requires CGO. For local agent setup, see [Management MCP](management-mcp.md).
