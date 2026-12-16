<div align="center">

<h1>Database MCP Studio</h1>

<p><strong>Turn SQL queries into MCP tools your AI agents can call.</strong></p>

<p>Test queries with real inputs, inspect results, and choose which tools each endpoint exposes. Self-hosted, no YAML required.</p>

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
  <a href="#features">Features</a> ·
  <a href="#how-it-works">How It Works</a> ·
  <a href="#documentation">Documentation</a>
</p>

<img src="docs/images/studio-editor.png" alt="Database MCP Studio — parameterized SQL tool editor and debugging workspace" width="100%">

<sub>Run top_products with region set to West to see the five highest-grossing products.</sub>

</div>

Database MCP Studio is an open-source workspace built on [MCP Toolbox for Databases](https://github.com/googleapis/mcp-toolbox). For example, a sales assistant can ask for the top products in a region. You define the SQL on the server; the assistant supplies the region without needing permission to run arbitrary SQL.

The interface supports English and Simplified Chinese. Studio detects your browser language on first use. Switch languages in the sidebar without losing unsaved drafts.

## Features

| | |
| :--- | :--- |
| **Data source management** <br> Configure and test connections to databases and browse schema metadata. | **Visual tool editor** <br> Author parameterized SQL, Redis/Valkey commands, or HTTP tools with a built-in editor. |
| **Debug & Playground** <br> Test drafts with real inputs, inspect results, and verify published MCP tools. | **Scoped MCP endpoints** <br> Create multiple endpoints per workspace, select allowed tools, and issue endpoint tokens. |
| **MCP Apps** <br> Manage UI resources and bind tools to apps for compatible MCP hosts. | **Publish & rollback** <br> Review draft changes, publish updated runtime configurations, and roll back versions. |
| **Workspaces & logs** <br> Organize sources and tools by workspace; inspect execution and audit records. | **Self-hosted** <br> Go binary with embedded web UI and app renderer; SQLite or PostgreSQL metadata. |

Supported examples include **PostgreSQL, MySQL, SQLite, Redis/Valkey and HTTP**. Studio builds on the Toolbox execution engine; consult the [upstream README](README.upstream.md) for its broader integrations.

## How it works

Create a `reports` endpoint and select only `top_products` under **Tools**. Leave the built-in `list_tables` and `execute_sql` tools unchecked. Once published, the endpoint lets a client request a ranking without letting it browse tables or submit its own SQL.

![The reports endpoint grants top_products while list_tables and execute_sql remain unchecked](docs/images/studio-endpoint.png)

Debugging a draft runs the statement against the real database and can modify data. Clients keep using the previous tool definition until you review and publish the changes. See the [architecture guide](docs/STUDIO_DEVELOPMENT.md) for details.

## Quick Start

From the repository root, use Go 1.27.4+, Node.js 24, and pnpm. Build both web bundles **before** compiling Go: the binary embeds the Studio and the MCP App renderer.

```sh
git clone https://github.com/redSun64/database-mcp-studio.git
cd database-mcp-studio
cd web
pnpm install --frozen-lockfile
pnpm build
cd ..
CGO_ENABLED=0 go build -o database-mcp-studio ./cmd/studio
./database-mcp-studio --address 127.0.0.1 --port 8080
```

On Windows, replace the last two lines with:

```powershell
$env:CGO_ENABLED = "0"
go build -o database-mcp-studio.exe ./cmd/studio
.\database-mcp-studio.exe --address 127.0.0.1 --port 8080
```

Open [localhost:8080](http://127.0.0.1:8080). Check [health](http://127.0.0.1:8080/healthz) if the page does not load. The default metadata store is `toolbox-studio.db` in the working directory. This is separate from the databases your tools query. To use PostgreSQL metadata, specify `--db-driver postgres` and a suitable `--db-dsn`.

> [!WARNING]
> **Local demo only:** without an admin token the management REST API is unauthenticated, and without an explicit master key the server uses a development fallback. Do not expose this default setup to a network. See [Deployment precautions](#deployment-precautions) before adding real credentials.

## Your first MCP tool

1. Create a workspace with the slug `retail`. Add a SQLite source named `sales_db` pointing to `./sales.db`.
2. In **Custom tools**, create a parameterized SQL tool named `top_products`. This query includes four sample orders, so you do not need to create any tables.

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
- MySQL and PostgreSQL expose optional pool limits in **Connection pool**. Set `maxOpenConns`, `maxLifetimeSeconds`, or `maxIdleSeconds`. MySQL also supports `maxIdleConns`. Unset fields retain driver defaults. Dedicated PostgreSQL settings override matching pgx URI options. Published runtimes reuse pools; draft debugging and schema inspection open temporary sources. Budget separately for tenants and overlapping deployments.
- In endpoint permissions, enable `list_views` for MySQL or PostgreSQL. Filter by `view_name` (and PostgreSQL `schema_name`); the default limit is 50. PostgreSQL includes materialized views. **Compatibility:** PostgreSQL now defaults to compact output. Request `output_format: "detailed"` for columns, definition and PostgreSQL owner. MySQL uses the current database; details require access to view definitions and JSON aggregation (MySQL 5.7.22+). This tool reads metadata, not view contents.
- MySQL and PostgreSQL `list_tables` default to compact output. Pass `output_format: "detailed"` when you need column, constraint, and index metadata.

</details>

## Coding agents (optional)

Business endpoints serve published tools. A separate, **disabled by default** [management MCP endpoint](docs/management-mcp.md) lets a local coding agent list resource metadata, validate a tool definition, and create a new SQL draft for human review. It cannot overwrite, execute, grant, publish, or delete tools.

## Deployment precautions

- Set a persistent, private `TOOLBOX_STUDIO_MASTER_KEY` **before** saving credentials. Back it up separately. Changing it without migrating stored secrets can make existing connections unreadable.
- Set a strong `TOOLBOX_STUDIO_ADMIN_TOKEN` to protect `/api/v1`. This is a **server-wide** administrator credential, not workspace-level RBAC. Do not distribute it to agents or endpoint consumers.
- Use least-privilege database accounts and endpoint tokens. Avoid arbitrary execution tools for untrusted clients. Review agent-created SQL before debugging or publishing. Parameter binding does not make a statement read-only.
- Keep the server on loopback or behind a trusted deployment boundary. Review TLS, CORS, access control and backups before shared use. Treat metadata, exports, logs and snapshots as sensitive. Do not commit live databases, credentials, or private screenshots.

## Documentation

| Guide | Description |
| --- | --- |
| [Studio development](docs/STUDIO_DEVELOPMENT.md) | Architecture, local development and tests |
| [Technical design](docs/toolbox-studio-design.md) | Design goals and roadmap (not all features are implemented) |
| [Management MCP](docs/management-mcp.md) | Optional coding-agent integration |
| [Web workspace](web/README.md) | Frontend builds and development |
| [Upstream Toolbox](README.upstream.md) | Original engine, CLI and SDK documentation |

## Technology

**Go** · **React** · **TypeScript** · **Vite** · **shadcn/ui** · **Monaco Editor** · **SQLite / PostgreSQL**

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
