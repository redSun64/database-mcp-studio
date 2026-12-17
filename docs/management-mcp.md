# AI Development Skill and Management MCP

Coding agents configure Database MCP Studio through **Management MCP** and an **Agent Skill**. The Skill contains the authoring rules; MCP provides the tools to read workspace metadata and schema, validate YAML and save drafts. Published business tools are still served by `/mcp/{tenant}/{slug}` endpoints.

Open **AI 开发指南** (`/#ai-guide`) in Studio to:

- read/download/copy the Skill (`skills/studio/ai-development/SKILL.md`);
- copy the ready-to-use onboarding prompt;
- create/revoke workspace Agent Keys and copy `mcp.json`;
- see whether the server has enabled fixed-workspace Management MCP.

## Install the Skill

This Skill ships with the Studio repository at `skills/studio/ai-development/SKILL.md`; it is **not** published as an npm package. From **AI 开发指南**, download `SKILL.md` and place it in your project at `.agents/skills/database-mcp-studio-ai-development/SKILL.md` (or install it with the `npx skills` CLI from this GitHub repository after the skill has been pushed: `npx skills add redSun64/database-mcp-studio/skills/studio/ai-development -y`).

The Skill is also served by Studio at `GET /api/v1/skills/ai-development` (and `?download=1` returns `SKILL.md`). MCP tool `get_reference` returns the same Skill content so connected agents can read it directly.

## Two Management MCP modes

### Workspace Agent Key MCP (recommended, configured per workspace)

1. Open **AI 开发指南**, enter a key name, optionally choose a read-only test source under **允许调试的数据源**, and click **生成令牌**.
2. Copy the generated token immediately; it is shown once. Add the `mcp.json` shown on the page to Claude Code / Codex / Cursor or another MCP client. The token is sent through the client's `Authorization: Bearer` header, not embedded in prompts or repositories.
3. The endpoint is `http://127.0.0.1:8080/management/mcp/{tenant}`. Agent Keys are managed by `GET/POST /api/v1/workspaces/{workspace}/agents` and `DELETE /api/v1/workspaces/{workspace}/agents/{id}` (the `/api/v1/tenants/{tenant}/agents` route remains as a compatibility alias). Agent Key tokens use the `agk_` prefix and are accepted only by Management MCP, never by `/api/v1` or business `/mcp` endpoints.

MCP tools available to an Agent Key:

| Tool | Purpose |
| --- | --- |
| `get_workspace` | Workspace summary, draft revision, sources/tools/files/groups, `testSource` grant |
| `get_yaml` | Read Toolbox YAML (optionally filtered by `kind`/`name`); source connection settings are omitted and sensitive tool config values are masked |
| `get_schema` | Read live database tables, columns and primary keys; never executes user SQL |
| `get_reference` | Read the embedded AI development Skill |
| `validate_yaml` | Validate YAML and return changes without saving |
| `update_yaml` | Save draft YAML only; cannot change credentials, delete or publish |
| `prepare_file_upload` | Prepare one 5-minute single-use `PUT` for self-contained HTML |
| `test_tool` | Execute a saved SQL draft on the explicitly granted test source; read-only SQL guard plus SQLite `query_only`/PostgreSQL read-only session defaults, 15s timeout, row cap; returns real data |

### Fixed-workspace Management MCP (server environment, disabled by default)

The server can also expose `POST /management/mcp` bound to one workspace. Configure these values in the **server process environment** and restart Studio:

| Variable | Purpose |
| --- | --- |
| `TOOLBOX_STUDIO_MANAGEMENT_TENANT` | One existing workspace slug, e.g. `demo`. |
| `TOOLBOX_STUDIO_MANAGEMENT_TOKEN` | Separate high-entropy bearer token, at least 32 characters. This is the only credential accepted by `/management/mcp`. |

`TOOLBOX_STUDIO_ADMIN_TOKEN` is a separate, deprecated admin REST API compatibility credential and is **not** required for fixed-workspace Management MCP. Never reuse the admin token as the management token; reusing it (or setting only half of the management configuration) prevents startup. The management token is not accepted by `/api/v1`.

Use a loopback IP such as `127.0.0.1`. Partial configuration, a non-loopback bind, or reusing the admin token prevents startup. Do not proxy this route to a public network; requests with a browser `Origin` header are rejected.

This mode exposes `get_reference`, `list_sources`, `list_tools`, `validate_tool` and `create_tool_draft`. It can create a new SQL tool draft only: it cannot overwrite existing tools, execute SQL, grant endpoint access, change credentials or publish. All draft creation is audited as `management-mcp`.

Unset both fixed-workspace management variables and restart to disable that route. The deprecated admin token is independent and can remain unset when using browser session login or workspace API keys.

## Agent workflow

1. Install/read the Skill and connect the chosen Management MCP server.
2. Call `get_workspace` (or `list_sources`/`list_tools` in fixed-workspace mode) to discover the workspace and current revision.
3. Analyze the business project (`README`, `AGENTS.md`, Entity/DTO/Enum/Service/Repository, migrations, Mapper SQL) and call `get_schema` to verify real tables and fields. Mark rules that cannot be confirmed as `待确认`; never invent business logic.
4. Generate Toolbox YAML following the Skill: match `source` type, tool type and SQL placeholders (MySQL `?`, PostgreSQL `$1`, SQLite `?1`, SQL Server `@p1`/`@name`); prefer `parameters`; restrict `templateParameters` with `allowedValues`.
5. Validate with `validate_yaml` (`update_yaml` for fixed-workspace mode), review changes/errors, reload and reconcile on revision conflicts.
6. Save the Draft. In Studio, a human reviews the change, debugs with a read-only test source, configures endpoint grants and publishes. Deletion, credential changes and publication are never performed by the Agent.
