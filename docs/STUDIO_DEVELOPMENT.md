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

## Importing Toolbox YAML

In **Settings**, paste YAML and choose **Preview import**, or choose a YAML file to preview it. Preview (`POST /import-yaml?preview=true` under the tenant API) validates the merge without committing it. For a file-based UI resource (`type: file`, `ui: true`), optionally attach the trusted, self-contained HTML file named by `path`. Without an attachment, Studio reuses the existing app or saves a pending draft. Add missing HTML in **MCP Apps** and replace environment placeholders in **Data sources** before publishing. For example, attach `index.html` for `./ui/dist/index.html`. The server matches filenames only; it never opens a path from YAML. Use unique filenames. The import API accepts raw YAML or multipart fields `yaml` and repeated `html` files (2 MiB each, 10 MiB total including multipart overhead).

Each named `group` becomes a token-protected endpoint at `/mcp/{workspace}/{group}` with its own tool list. Bound UI resources follow their tools. Import merges drafts in one transaction and validates references before commit. Configure actual connection values in Studio (YAML environment placeholders are not shell-expanded), issue endpoint tokens and publish separately.

For MySQL, `includeQueryMeta: true` on `mysql-sql` or `mysql-execute-sql` adds rows, columns, query details and a widget hint to MCP structured content. Only enable it for trusted clients: SQL and non-secure bindings are visible. Use `includeChartParams: true` on `mysql-execute-sql` to require `chart_type` and `title`; specify `x_field` and `y_fields` for bar, line or pie charts, or `y_fields` for metrics. Use read-only database credentials and keep arbitrary SQL out of restricted groups.

## Declarative template apps

Choose **MCP Apps → New MCP App → Template**. Select one or more custom tools in the App configuration to bind them on save. Select a bound tool as the preview source. The App page shows when no debug result is loaded, links to the tool debugger (save the App first), and automatically loads the latest result for the selected tool when returning in the same browser session. Binding never executes SQL. Charts require explicit category and value field bindings; field inference is not used. The visual editor configures page title, subtitle, data path and an ordered list of components. Component fields can be selected from sample JSON keys. The JSON tab edits the same configuration directly. Supported components are `metric_cards`, `bar_chart`, `line_chart`, `pie_chart` and `table`; charts require `xField` and one or more `yFields` (or legacy `yField`); pie charts require exactly one value field. Set `stacked: true` for stacked bars and `width: "half"` to pair components on wide screens. The server validates the template before saving, previewing or publishing. Studio also checks that configured component fields exist in the current preview rows; missing fields block save and preview with a specific message.

Run a tool in **Custom tools → Debug** and then open a template App in the same browser session. Its result becomes the sample JSON for preview and field suggestions. Template edits update the sandbox preview without reloading. The renderer reuses the Studio shadcn/ui components and Recharts chart wrapper, bundled into one self-contained HTML resource with no runtime network requests.

## Running Studio Tests

```bash
CGO_ENABLED=0 go test -count=1 -v ./internal/studio/... ./internal/server/primitives/...
```

> The pure-Go build uses go-ora. The optional godror import requires CGO. For local agent setup, see [Management MCP](management-mcp.md).
