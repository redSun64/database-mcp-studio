<div align="center">

<h1>Database MCP Studio</h1>

<p><strong>Build isolated workspaces of MCP tools your AI agents can call.</strong></p>

<p>Turn SQL queries into governed MCP tools with a visual editor, multi-workspace isolation, super-admin authentication and a coding-agent workflow. Self-hosted, no YAML required to start.</p>

<p>
  <a href="https://github.com/redSun64/database-mcp-studio/stargazers"><img alt="GitHub stars" src="https://img.shields.io/github/stars/redSun64/database-mcp-studio?style=flat-square&color=6366f1"></a>
  <a href="LICENSE"><img alt="License: Apache-2.0" src="https://img.shields.io/badge/license-Apache--2.0-blue?style=flat-square"></a>
  <a href="https://modelcontextprotocol.io/"><img alt="Model Context Protocol" src="https://img.shields.io/badge/MCP-compatible-18181b?style=flat-square"></a>
  <a href="docs/STUDIO_DEVELOPMENT.md"><img alt="Self-hosted" src="https://img.shields.io/badge/deployment-self--hosted-0d9488?style=flat-square"></a>
</p>

<p>
  English · <a href="README.zh-CN.md">简体中文</a>
</p>

<p>
  <a href="#quick-start">Quick Start</a> ·
  <a href="#screenshots">Screenshots</a> ·
  <a href="#features">Features</a> ·
  <a href="#authentication--workspaces">Auth & Workspaces</a> ·
  <a href="#documentation">Documentation</a>
</p>

<img src="docs/images/studio-editor.png" alt="Database MCP Studio — parameterized SQL tool editor with the docked debug console" width="100%">

<sub>Edit a parameterized SQL tool, run it against a real source in the docked debug console, and copy the generated YAML.</sub>

</div>

Database MCP Studio is an open-source workspace built on [MCP Toolbox for Databases](https://github.com/googleapis/mcp-toolbox). For example, a sales assistant can ask for the top products in a region. You define the SQL on the server; the assistant supplies the region without needing permission to run arbitrary SQL.

One Studio instance is managed by a single **Super Admin**, who can create multiple fully isolated **Workspaces**. Each workspace owns its own database sources, tools, MCP Apps, endpoints, YAML drafts, deployments and runtime. Browser management is protected by server-side sessions, while Coding Agents use scoped, workspace-bound credentials.

The interface supports English and Simplified Chinese. Studio detects your browser language on first use. Switch languages in the sidebar without losing unsaved drafts.

## Screenshots

<table>
  <tr>
    <td width="50%">
      <img src="docs/images/studio-login.png" alt="Super admin login page">
      <br><sub><strong>Super admin login</strong> — Argon2id password, HttpOnly server-side session, CSRF protection.</sub>
    </td>
    <td width="50%">
      <img src="docs/images/studio-workspaces.png" alt="Workspace selection page with isolated workspaces">
      <br><sub><strong>Workspace selection</strong> — resource counts, status, create/edit/disable/enable and isolated entry points.</sub>
    </td>
  </tr>
  <tr>
    <td width="50%">
      <img src="docs/images/studio-overview.png" alt="Workspace overview dashboard with release history and live MCP endpoints">
      <br><sub><strong>Workspace overview</strong> — live endpoint health, tool call trends, release history and workspace switcher.</sub>
    </td>
    <td width="50%">
      <img src="docs/images/studio-ai-guide.png" alt="AI 开发指南 page with Management MCP configuration and coding-agent prompt">
      <br><sub><strong>AI development guide</strong> — copy-ready MCP configuration and Coding Agent prompt backed by the embedded Skill.</sub>
    </td>
  </tr>
</table>

## Features

| | |
| :--- | :--- |
| **Super admin authentication** <br> Single super-admin bootstrap via CLI, Argon2id password hashing, server-side sessions, CSRF and trusted-origin checks, login throttling, session management and password reset. | **Isolated workspaces** <br> Create, edit, disable, restore and switch workspaces. Each workspace has independent sources, tools, apps, endpoints, YAML, deployments, audit records and runtime. |
| **Data source management** <br> Configure and test connections to databases and browse schema metadata. | **Visual tool editor** <br> Author parameterized SQL, Redis/Valkey commands, or HTTP tools with a built-in editor. |
| **Debug & Playground** <br> Test drafts with real inputs, inspect results, and verify published MCP tools. | **Scoped MCP endpoints** <br> Create multiple endpoints per workspace, select allowed tools, and issue endpoint tokens. |
| **MCP Apps** <br> Manage UI resources and bind tools to apps for compatible MCP hosts. | **Publish & rollback** <br> Review draft changes, publish updated runtime configurations, and roll back versions. |
| **AI development guide** <br> Embedded Agent Skill and Management MCP for metadata, schema introspection, YAML validation and draft saving. | **Coding Agent API keys** <br> Workspace-bound, scoped REST API keys for schema reads, draft preview/write and tool debugging. |
| **Workspace lifecycle controls** <br> Disabling a workspace stops its runtime and MCP endpoints, blocks management writes, and keeps data and history for later restore. | **Self-hosted** <br> Go binary with embedded web UI; SQLite or PostgreSQL metadata. |

Supported examples include **PostgreSQL, MySQL, SQLite, Redis/Valkey and HTTP**. Studio builds on the Toolbox execution engine; consult the [upstream README](README.upstream.md) for its broader integrations.

## How it works

Create a `reports` endpoint and select only `top_products` under **Tools**. Leave the built-in `list_tables` and `execute_sql` tools unchecked. Once published, the endpoint lets a client request a ranking without letting it browse tables or submit its own SQL.

![The reports endpoint grants top_products while list_tables and execute_sql remain unchecked](docs/images/studio-endpoint.png)

Debugging a draft runs the statement against the real database and can modify data. Clients keep using the previous tool definition until you review and publish the changes. See the [architecture guide](docs/STUDIO_DEVELOPMENT.md) for details.

## Quick Start

From the repository root, use Go 1.27.4+, Node.js 24, and pnpm. Build the web bundle **before** compiling Go: the binary embeds the Studio SPA.

```sh
git clone https://github.com/redSun64/database-mcp-studio.git
cd database-mcp-studio
cd web
pnpm install --frozen-lockfile
pnpm build
cd ..
CGO_ENABLED=0 go build -o database-mcp-studio ./cmd/studio

# Create the single super administrator (interactive, hidden password input)
./database-mcp-studio admin create

# Start Studio; default port 8080, metadata database toolbox-studio.db
./database-mcp-studio --address 127.0.0.1 --port 8080
```

On Windows, replace the last lines with:

```powershell
$env:CGO_ENABLED = "0"
go build -o database-mcp-studio.exe ./cmd/studio
.\database-mcp-studio.exe admin create
.\database-mcp-studio.exe --address 127.0.0.1 --port 8080
```

Open [localhost:8080](http://127.0.0.1:8080), sign in with the super administrator account, then select or create a workspace. Check [health](http://127.0.0.1:8080/healthz) if the page does not load.

Reset the administrator password at any time (this also revokes all existing sessions):

```sh
./database-mcp-studio admin reset-password
```

The default metadata store is `toolbox-studio.db` in the working directory, separate from the databases your tools query. To use PostgreSQL metadata, specify `--db-driver postgres` and a suitable `--db-dsn`. For the Admin CLI, use `--studio-db-driver` / `--studio-db-dsn` to target the same database.

> [!WARNING]
> **Local demo only:** without an explicit master key the server uses a development fallback. The management API no longer allows anonymous access—always initialize the super admin and sign in. Keep the server on loopback or behind a trusted deployment boundary until TLS and trusted origins are configured. See [Deployment precautions](#deployment-precautions) before adding real credentials.

## Authentication & Workspaces

- **One Super Admin per instance.** There is no public registration and no HTTP endpoint to create users. Bootstrap with `admin create`; duplicate initialization is rejected by a database constraint and transaction.
- **Browser sessions.** Login creates a random opaque server-side session (only its SHA-256 hash is stored). The browser receives an `HttpOnly`, `SameSite=Lax` cookie (plus `Secure` over HTTPS or via an explicitly trusted proxy). Session expiry has both absolute and idle timeouts; logout, password changes and session revocation invalidate sessions immediately.
- **CSRF & origins.** Session-authenticated write requests require a CSRF token and a trusted `Origin`. CORS never combines wildcard origins with credentials. `X-Forwarded-Proto` is only trusted when `--studio-trust-proxy-headers` or `TOOLBOX_STUDIO_TRUST_PROXY_HEADERS=true` is configured.
- **Auth API.** `POST /api/v1/auth/login`, `POST /api/v1/auth/logout`, `GET /api/v1/auth/me`, `POST /api/v1/auth/change-password`, `GET /api/v1/auth/sessions`, `DELETE /api/v1/auth/sessions/{id}`.
- **Workspace API.** `GET/POST /api/v1/workspaces`, `GET/PATCH /api/v1/workspaces/{workspace}`, `POST /api/v1/workspaces/{workspace}/disable`, `POST /api/v1/workspaces/{workspace}/enable`. Disabling stops the workspace runtime and blocks management writes while preserving all data and deployment history; enabling rebuilds runtime from the latest published deployment.
- **Coding Agent Workspace API Keys.** `GET/POST/DELETE /api/v1/workspaces/{workspace}/api-keys`. Keys are bound to one workspace, shown once, stored as hashes, and limited to `workspace:read`, `schema:read`, `draft:read`, `draft:preview`, `draft:write`, `tool:debug`. They cannot publish, delete, change source credentials, or read endpoint tokens.
- **Business MCP endpoints stay independent.** External MCP clients still connect to `/mcp/{workspace}/{endpoint}` using the endpoint's existing `token` or `none` auth policy. Endpoint tokens, workspace API keys and admin sessions are separate credential types.
- **Compatibility.** Existing data is migrated in place without dropping tables; old deployment snapshots, YAML and endpoint URLs are preserved. `/api/v1/tenants/{tenant}` remains as a deprecated compatibility alias for workspace resource routes. `--studio-admin-token` / `TOOLBOX_STUDIO_ADMIN_TOKEN` is an explicit, default-off deprecated legacy compatibility mode; an empty token never enables anonymous access.

## Your first MCP tool

1. Sign in as the super admin, create a workspace with the slug `retail`, and enter it. Add a SQLite source named `sales_db` pointing to `./sales.db`.
2. In **Tools**, create a parameterized SQL tool named `top_products`. This query includes four sample orders, so you do not need to create any tables.

   ```sql
   WITH orders(region, product, total) AS (
     VALUES ('West', 'Desk lamp', 45),
            ('West', 'Desk lamp', 35),
            ('West', 'USB hub', 25),
            ('East', 'Keyboard', 90)
   )
   SELECT product, COUNT(*) AS orders, SUM(total) AS revenue
   FROM orders
   WHERE region = ?1
   GROUP BY product
   ORDER BY revenue DESC
   LIMIT 5
   ```

3. Add one string parameter named `region` for `?1`. Open **Debug**, enter `West`, and click **Run test**. Expect two rows: Desk lamp (2 orders, 80 in revenue) and USB hub (1 order, 25 in revenue).
4. Save the tool. Create a Bearer-protected endpoint named `reports`, grant it only `top_products`, and issue an endpoint token. Review the changes and publish.
5. Connect your MCP client to `http://127.0.0.1:8080/mcp/retail/reports` with the endpoint token in its Authorization header. Use **Playground** to test what is actually published.

<details>
<summary><strong>Tool editor tips and database-specific behavior</strong></summary>

- SQL and other statements use the same text editor. SQL helpers are optional. Positional binding follows parameter order, not guessed column names.
- Redis and Valkey use JSON arrays of command arguments, e.g. `[["GET", "$key"]]` with a string parameter named `key`. HTTP uses structured configuration fields.
- The read-only output preview samples up to 50 debug rows. It shows observed JSON types, not an MCP `outputSchema` or a database schema. No query runs automatically.
- **Ctrl/Cmd+S** saves a draft. **Ctrl/Cmd+Enter** opens debugging when closed and runs when already open. Closing the panel retains test values in the editor session; they are not part of the saved tool.
- MySQL and PostgreSQL expose optional pool limits in **Connection pool**. Set `maxOpenConns`, `maxLifetimeSeconds`, or `maxIdleSeconds`. MySQL also supports `maxIdleConns`. Unset fields retain driver defaults. Dedicated PostgreSQL settings override matching pgx URI options. Published runtimes reuse pools; draft debugging and schema inspection open temporary sources. Budget separately for workspaces and overlapping deployments.
- In endpoint permissions, enable `list_views` for MySQL or PostgreSQL. Filter by `view_name` (and PostgreSQL `schema_name`); the default limit is 50. PostgreSQL includes materialized views. **Compatibility:** PostgreSQL now defaults to compact output. Request `output_format: "detailed"` for columns, definition and PostgreSQL owner. MySQL uses the current database; details require access to view definitions and JSON aggregation (MySQL 5.7.22+). This tool reads metadata, not view contents.
- MySQL and PostgreSQL `list_tables` default to compact output. Pass `output_format: "detailed"` when you need column, constraint, and index metadata.

</details>

## Coding agents (optional)

Business endpoints serve published tools. Coding agents use the **AI 开发指南** page and the [Management MCP + AI Development Skill guide](docs/management-mcp.md):

- Copy the generated `mcp.json` and Coding Agent prompt from **AI 开发指南**. Tokens are shown once; generate a workspace Agent Key on that page.
- The embedded Agent Skill lives at `skills/studio/ai-development/SKILL.md` and is also returned by Management MCP `get_reference`. Download or copy it into `.agents/skills/database-mcp-studio-ai-development/SKILL.md`, or let an already connected MCP client read `get_reference`.
- Management MCP exposes workspace metadata, schema introspection, YAML validation, draft saving and controlled tool testing. Published tools, deletion, source credential changes and publication remain human-controlled.
- For REST API workflows, create a scoped **Workspace API Key** in **Settings**. API keys cannot publish, delete, modify source credentials or read endpoint tokens.

## Deployment precautions

- Set a persistent, private `TOOLBOX_STUDIO_MASTER_KEY` **before** saving credentials. Startup refuses to run without it unless `TOOLBOX_STUDIO_DEV_MODE=true` (or `--studio-dev-mode`) is explicitly enabled for local development. Back it up separately. To rotate keys, keep old keys in `TOOLBOX_STUDIO_MASTER_KEY_PREVIOUS` (comma-separated) while switching to a new primary key; old ciphertext remains decryptable and is re-encrypted with the new key on the next save.
- Bootstrap the single super administrator with the interactive CLI (`admin create`; password at least 12 characters, hidden input) and reset it with `admin reset-password`. There is no anonymous management mode.
- Configure explicit trusted origins for shared deployments. Do not combine wildcard CORS with credentials. Enable `--studio-trust-proxy-headers` only behind a trusted reverse proxy that sets `X-Forwarded-Proto`.
- Use least-privilege database accounts and endpoint tokens. Avoid arbitrary execution tools for untrusted clients. Debug and Agent `test_tool` reject multi-statement and write/DDL SQL, enable SQLite `query_only` and PostgreSQL read-only transaction defaults; production database accounts must still be read-only. Review agent-created SQL before debugging or publishing. Parameter binding does not make a statement read-only, and MySQL still relies on a read-only account.
- Keep the server on loopback or behind a trusted deployment boundary. Review TLS, CORS, access control and backups before shared use. Treat metadata, exports, logs and snapshots as sensitive. Do not commit live databases, credentials, or private screenshots.

## Documentation

| Guide | Description |
| --- | --- |
| [Studio development](docs/STUDIO_DEVELOPMENT.md) | Architecture, local development, authentication, workspace APIs and tests |
| [Technical design](docs/toolbox-studio-design.md) | Design goals and roadmap (not all features are implemented) |
| [Management MCP](docs/management-mcp.md) | Optional coding-agent integration |
| [Web workspace](web/README.md) | Frontend builds and development |
| [Upstream Toolbox](README.upstream.md) | Original engine, CLI and SDK documentation |

## Technology

**Go** · **React** · **TypeScript** · **Vite** · **shadcn/ui** · **Monaco Editor** · **SQLite / PostgreSQL** · **Argon2id** · **Goose** · **GORM**

## Contributing

Bug reports, ideas and pull requests are welcome. Open an [issue](https://github.com/redSun64/database-mcp-studio/issues) to discuss a change, and see the [contribution guide](CONTRIBUTING.md). Please use synthetic examples rather than production data.

## Development

```sh
# After building the web workspace
node --test web/studio/tests/*.test.mjs
CGO_ENABLED=0 go test ./internal/studio/... ./internal/sources/mysql ./internal/sources/postgres
# Optional: run the Studio dev server alongside the Go server
cd web && pnpm dev:studio
```

The Vite dev server proxies API requests to port 8080. See the [development guide](docs/STUDIO_DEVELOPMENT.md) and [web workspace](web/README.md). Contributions should include reproduction steps, focused tests and synthetic examples only.

## License and attribution

[Apache-2.0](LICENSE). This is an independent fork, not an official Google release. It is based on [googleapis/mcp-toolbox at dafefcb](https://github.com/googleapis/mcp-toolbox/tree/dafefcbc639f5c542e5641d2d37bcacf5e7380fb). It retains the upstream module path and copyright notices. See [MODIFICATIONS.md](MODIFICATIONS.md) for the changes. Brand icons in [source-icons.ts](web/studio/src/lib/source-icons.ts) include assets from [Simple Icons](https://simpleicons.org/) under CC0. Brand names and marks belong to their respective owners.

---

<div align="center">
  <sub>If Studio is useful to you, consider giving it a star ⭐</sub>
</div>
