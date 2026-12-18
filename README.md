<div align="center">

<h1>Database MCP Studio</h1>

<p><strong>A visual control plane for building governed MCP servers across heterogeneous data sources.</strong></p>

<p>Connect 27 built-in source types, compose custom and prebuilt tools, and publish workspace-scoped MCP endpoints — powered by <a href="https://github.com/googleapis/mcp-toolbox">Google MCP Toolbox</a>.</p>

<p>
  <a href="https://github.com/redSun64/database-mcp-studio/stargazers"><img alt="GitHub stars" src="https://img.shields.io/github/stars/redSun64/database-mcp-studio?style=flat-square&color=6366f1"></a>
  <a href="LICENSE"><img alt="License: Apache-2.0" src="https://img.shields.io/badge/license-Apache--2.0-blue?style=flat-square"></a>
  <a href="https://modelcontextprotocol.io/"><img alt="MCP compatible" src="https://img.shields.io/badge/MCP-compatible-18181b?style=flat-square"></a>
  <a href="https://github.com/googleapis/mcp-toolbox"><img alt="Powered by MCP Toolbox" src="https://img.shields.io/badge/engine-MCP%20Toolbox-4285F4?style=flat-square"></a>
  <a href="docs/STUDIO_DEVELOPMENT.md"><img alt="Self-hosted" src="https://img.shields.io/badge/deployment-self--hosted-0d9488?style=flat-square"></a>
</p>

<p>
  English · <a href="README.zh-CN.md">简体中文</a>
</p>

<p>
  <a href="#quick-start">Quick Start</a> ·
  <a href="#architecture">Architecture</a> ·
  <a href="#core-capabilities">Features</a> ·
  <a href="#screenshots">Screenshots</a> ·
  <a href="#documentation">Documentation</a>
</p>

<img src="docs/images/mcp-studio-architecture.svg" alt="Database MCP Studio architecture: heterogeneous data sources flow into isolated workspaces, tools and scoped MCP endpoints for AI agents" width="100%">

<sub>Connect sources → define tools → scope access → publish MCP endpoints → let agents call only what you expose.</sub>

</div>

## What is Database MCP Studio?

Database MCP Studio is a self-hosted **MCP Server management and orchestration platform** for heterogeneous data sources.

It is built on [MCP Toolbox for Databases](https://github.com/googleapis/mcp-toolbox). Toolbox provides the underlying source and tool execution engine; Studio adds the visual control plane around it: source configuration, tool authoring, workspace isolation, endpoint permissions, MCP Apps, release management and runtime lifecycle.

Instead of giving an AI agent a database credential or unrestricted query access, you define explicit tools with descriptions and parameters, then decide which tools each MCP endpoint is allowed to expose. The agent can call the capabilities you publish — not everything the underlying data source can do.

## Architecture

The platform follows a simple flow:

1. **Connect** heterogeneous sources in a workspace.
2. **Compose** custom tools or select supported Toolbox prebuilt tools.
3. **Govern** access by assigning an explicit tool allowlist to each MCP endpoint.
4. **Publish** a versioned configuration and expose the endpoint to MCP clients.

Each workspace owns its own sources, tools, MCP Apps, endpoints, credentials, deployment history and runtime. One workspace can expose multiple independent endpoints for different agents or use cases.

## Core capabilities

| Capability | What it provides |
| --- | --- |
| **Heterogeneous data sources** | 27 built-in source types across relational, analytics, document/search, key-value, wide-column, graph and HTTP systems. |
| **Visual tool authoring** | Create parameterized or free-form SQL, HTTP, MongoDB, Redis/Valkey, Cypher, CQL, DQL and ES|QL tools through schema-driven forms and an editor. YAML import/export is available when needed; hand-written YAML is not required to get started. |
| **Scoped MCP endpoints** | Create multiple endpoints per workspace. Each endpoint has its own tool allowlist, optional MCP App resources and authentication policy (token or explicitly unauthenticated). |
| **Workspace isolation** | A single Super Admin manages multiple workspaces. Sources, tools, apps, endpoints, API keys, deployments and active runtimes are isolated by workspace. |
| **MCP Apps** | Manage HTML UI resources and bind them to tools for compatible MCP hosts. |
| **Debug, publish and rollback** | Test draft tools against real sources, review pending changes, publish versioned snapshots and roll back to an earlier release. Runtime updates use an atomic switch and drain the previous runtime. |
| **Coding-agent workflow** | Optional Management MCP, embedded Agent Skill and scoped Workspace API Keys help coding agents inspect schemas and prepare drafts without granting publication or credential-management privileges. |
| **Self-hosted deployment** | Go server with the Studio web UI embedded in the binary. SQLite or PostgreSQL can store Studio metadata. |

## Supported source types

The current Studio source picker exposes these 27 built-in types:

| Category | Sources |
| --- | --- |
| **Relational** | PostgreSQL, MySQL, SQLite, SQL Server, Oracle, Firebird, CockroachDB, TiDB, OceanBase, YugabyteDB, SingleStore |
| **Analytics** | ClickHouse, Snowflake, Trino, MindsDB |
| **Document & search** | MongoDB, Elasticsearch, Couchbase |
| **Key-value & wide-column** | Redis, Valkey, Cassandra, ScyllaDB |
| **Graph** | Neo4j, Dgraph, ArcadeDB, FalkorDB |
| **API** | HTTP |

Tool types are connector-specific. Depending on the source, Studio can define SQL, ES|QL, Cypher, CQL, DQL, MongoDB operations, Redis/Valkey commands or HTTP requests.

> **Current UI boundaries:** the built-in table/column schema browser currently supports PostgreSQL, MySQL and SQLite. Toolbox prebuilt tool templates are currently surfaced in Studio for SQLite, PostgreSQL, MySQL, ClickHouse and SQL Server. Other listed connectors can be configured and used through their supported source/tool definitions.

## How it works

### 1. Connect your data

Create a workspace, add one or more sources, configure connection details and test connectivity. Source credentials are encrypted before being stored.

### 2. Define tools

Create a custom tool and specify its source, type, description, parameters and statement or request configuration. For example, a sales tool can accept a `region` parameter and return a ranked product list without exposing arbitrary SQL to the client.

### 3. Create MCP endpoints

Create endpoints such as `reports` and `operations`. Select exactly which custom or prebuilt tools each endpoint can expose, bind any required MCP Apps and choose its authentication policy.

### 4. Test and publish

Use the editor's debug panel or Playground to test inputs and inspect results. Review the draft changes, publish a version, and use deployment history to roll back when needed.

### 5. Connect an MCP client

A published endpoint is available at:

```text
http://127.0.0.1:8080/mcp/<workspace>/<endpoint>
```

For token-protected endpoints, send the endpoint token in the Authorization header:

```http
Authorization: Bearer <endpoint-token>
```

Endpoint tokens, Workspace API Keys and browser admin sessions are separate credential types.

## Screenshots

The architecture diagram above explains the product. These screenshots show the actual Studio interface.

<table>
  <tr>
    <td width="33%">
      <img src="docs/images/studio-workspaces.png" alt="Workspace selection" width="100%">
      <sub><strong>Workspaces</strong><br>Independent spaces and lifecycle controls.</sub>
    </td>
    <td width="33%">
      <img src="docs/images/studio-overview.png" alt="Workspace overview" width="100%">
      <sub><strong>Overview</strong><br>Endpoint health, calls and release history.</sub>
    </td>
    <td width="33%">
      <img src="docs/images/studio-editor.png" alt="Tool editor and debug console" width="100%">
      <sub><strong>Tool editor</strong><br>Author and test parameterized tools.</sub>
    </td>
  </tr>
  <tr>
    <td width="33%">
      <img src="docs/images/studio-endpoint.png" alt="Endpoint tool permissions" width="100%">
      <sub><strong>Endpoint permissions</strong><br>Expose only the tools an endpoint needs.</sub>
    </td>
    <td width="33%">
      <img src="docs/images/studio-ai-guide.png" alt="Coding agent guide" width="100%">
      <sub><strong>AI development guide</strong><br>Copy-ready agent configuration and guidance.</sub>
    </td>
    <td width="33%">
      <img src="docs/images/studio-login.png" alt="Super Admin login" width="100%">
      <sub><strong>Authentication</strong><br>Super Admin sign-in and session protection.</sub>
    </td>
  </tr>
</table>

## Quick Start

### Prerequisites

- Go **1.27.4+**
- Node.js **24**
- pnpm

The Studio web application is embedded into the Go binary, so build the frontend first.

### Build and run

```bash
git clone https://github.com/redSun64/database-mcp-studio.git
cd database-mcp-studio

# Build the Studio web UI
cd web
pnpm install --frozen-lockfile
pnpm build
cd ..

# Build the Go server
CGO_ENABLED=0 go build -o database-mcp-studio ./cmd/studio

# Generate a strong master key once; keep it stable across restarts
export TOOLBOX_STUDIO_MASTER_KEY="$(openssl rand -hex 32)"

# Create the single Super Admin account
./database-mcp-studio admin create

# Start Studio
./database-mcp-studio --address 127.0.0.1 --port 8080
```

On Windows PowerShell:

```powershell
cd web
pnpm install --frozen-lockfile
pnpm build
cd ..

$env:CGO_ENABLED = "0"
go build -o database-mcp-studio.exe ./cmd/studio

# Generate once and keep this value for future starts
$env:TOOLBOX_STUDIO_MASTER_KEY = [guid]::NewGuid().ToString("N") + [guid]::NewGuid().ToString("N")

./database-mcp-studio.exe admin create
./database-mcp-studio.exe --address 127.0.0.1 --port 8080
```

Open [http://127.0.0.1:8080](http://127.0.0.1:8080), sign in, then create or select a workspace.

The default Studio metadata database is `toolbox-studio.db` in the working directory. It stores Studio configuration and is separate from the business data sources queried by your tools. To use PostgreSQL for Studio metadata, configure `--db-driver postgres` and `--db-dsn`; use `--studio-db-driver` and `--studio-db-dsn` for the Admin CLI.

> **Important:** back up `TOOLBOX_STUDIO_MASTER_KEY` securely and reuse the same value after restarts. Losing the key means encrypted source credentials cannot be decrypted. Production mode requires this key; the insecure development fallback is available only when development mode is explicitly enabled.

## Workspaces and security

- **One Super Admin per instance.** There is no public registration. Bootstrap the administrator with `admin create`; reset the password with `admin reset-password`.
- **Workspace-scoped resources.** Each workspace has separate sources, tools, apps, endpoints, keys, audit records, deployments and runtime.
- **Separate credentials.** Browser sessions, endpoint tokens and Coding Agent Workspace API Keys have different scopes and cannot be used interchangeably.
- **Protected management plane.** Browser authentication uses server-side sessions, Argon2id password hashing, CSRF checks and trusted-origin validation.
- **Encrypted secrets.** Sensitive source and tool configuration values are encrypted at rest with AES-256-GCM using `TOOLBOX_STUDIO_MASTER_KEY`.
- **Least privilege still matters.** Tool debugging executes against real data sources. Use least-privilege database accounts, prefer read-only credentials for query tools, and review statements before publishing. Parameter binding alone does not make a statement read-only.
- **Endpoint permissions are explicit.** A client receives only the tools assigned to the endpoint it connects to. Avoid exposing arbitrary execution tools to untrusted clients.

For reverse-proxy, TLS, CORS, key rotation and deployment guidance, see [Deployment precautions](docs/STUDIO_DEVELOPMENT.md).

## Coding agents (optional)

Studio includes an optional coding-agent workflow:

- The **AI Development Guide** provides copy-ready connection configuration and prompts.
- The embedded Agent Skill explains the Studio metadata and draft workflow.
- Management MCP and scoped Workspace API Keys let agents inspect schemas, validate drafts, save draft changes and run controlled tool tests.
- Publishing, deleting resources and changing source credentials remain outside the agent's scoped permissions.

See the [Management MCP guide](docs/management-mcp.md) for setup and permission details.

## Documentation

| Guide | Description |
| --- | --- |
| [Studio development](docs/STUDIO_DEVELOPMENT.md) | Architecture, local development, authentication, workspace APIs and tests |
| [Technical design](docs/toolbox-studio-design.md) | Design goals and roadmap; planned items are identified in the document |
| [Management MCP](docs/management-mcp.md) | Optional coding-agent integration |
| [Web workspace](web/README.md) | Frontend build and development |
| [Upstream Toolbox](README.upstream.md) | Original Toolbox engine, CLI and SDK documentation |

## Technology

**Go** · **React** · **TypeScript** · **Vite** · **shadcn/ui** · **Monaco Editor** · **SQLite / PostgreSQL** · **Argon2id** · **Goose** · **GORM**

## Contributing

Bug reports, ideas and pull requests are welcome. Open an [issue](https://github.com/redSun64/database-mcp-studio/issues) to discuss a change, and see the [contribution guide](CONTRIBUTING.md). Please use synthetic examples rather than production data.

## Development

```bash
# Frontend tests
node --test web/studio/tests/*.test.mjs

# Studio and selected source tests
CGO_ENABLED=0 go test ./internal/studio/... ./internal/sources/mysql ./internal/sources/postgres

# Optional: run the Studio dev server alongside the Go server
cd web && pnpm dev:studio
```

The Vite dev server proxies API requests to port 8080. See the [development guide](docs/STUDIO_DEVELOPMENT.md) and [web workspace](web/README.md).

## License and attribution

Licensed under [Apache-2.0](LICENSE). This is an independent fork, **not an official Google release**. It is based on [googleapis/mcp-toolbox at dafefcb](https://github.com/googleapis/mcp-toolbox/tree/dafefcbc639f5c542e5641d2d37bcacf5e7380fb), retains the upstream module path and copyright notices, and adds the Studio control plane. See [MODIFICATIONS.md](MODIFICATIONS.md) for the changes.

Brand icons in [source-icons.ts](web/studio/src/lib/source-icons.ts) include assets from [Simple Icons](https://simpleicons.org/) under CC0. Brand names and marks belong to their respective owners.

---

<div align="center">
  <sub>If Studio is useful to you, consider giving it a star ⭐</sub>
</div>

## Multi-datasource architecture

Studio now exposes a backend product catalog covering MySQL/PostgreSQL-compatible protocols, ClickHouse, SQLite, MongoDB, Redis and optional JDBC, with one operation-policy model enforced across REST, management agent and published MCP runtime. See [architecture](docs/studio/multi-datasource-architecture.md), [adding a product](docs/studio/adding-product.md), [adding a driver](docs/studio/adding-driver.md), [JDBC driver guide](docs/studio/jdbc-driver-guide.md) and [support matrix](docs/studio/verification-matrix.md).
