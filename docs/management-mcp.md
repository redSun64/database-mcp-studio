# Management MCP for local coding agents

Coding agents use this endpoint to define Studio tool and visualization metadata by creating SQL tool and template App drafts. To call published business tools, use the URL and credentials under **MCP endpoints** (`/#endpoints`) instead. It runs on the **same Studio process**, at `POST /management/mcp` (stateless Streamable HTTP with JSON responses, not SSE). Without configuration the route returns 404.

Open **Administration → Coding Agent** (`/#coding-agent`) to check whether the server has enabled management MCP, verify its bound workspace and copy an `mcpServers` JSON configuration without credentials. The example uses `${STUDIO_AGENT_TOKEN}` as a client-side placeholder. If the client does not expand environment variables, use its secure header settings instead. Switching workspaces in Studio does not change the binding. The status describes server configuration, not whether an agent is currently connected.

## Enable it

First create the target workspace in Studio. Configure these values in the **server process environment** using a secret manager, then restart Studio:

| Variable | Purpose |
| --- | --- |
| `TOOLBOX_STUDIO_ADMIN_TOKEN` | Admin API credential. Never give this to the agent. |
| `TOOLBOX_STUDIO_MANAGEMENT_TENANT` | One existing workspace slug, e.g. `demo`. |
| `TOOLBOX_STUDIO_MANAGEMENT_TOKEN` | Separate high-entropy bearer token, at least 32 characters. |

Use a loopback IP such as `127.0.0.1`. Partial configuration, a non-loopback bind, a missing admin token, or reusing the admin token prevents startup. Do not proxy this route to a public network. The service rejects requests carrying a browser Origin header.

In the client, select Streamable HTTP and set the server URL to `http://127.0.0.1:8080/management/mcp`. Configure `Authorization: Bearer <management token>` using the client's secret storage. Do not put the token in prompts, URLs or tracked configuration files. Do not share the server's admin environment with the agent.

## Workflow

1. Use `list_sources` and `list_tools` with empty arguments. They return names and types, not credentials, SQL or configuration bodies.
2. Call `validate_tool` with the example arguments below. It checks the source and tool configuration, **not** SQL syntax, safety or results.
3. To propose a visualization, call `create_template_app_draft` with `name`, `title` and declarative `components` (metric_cards, bar_chart, line_chart, pie_chart or table). This creates an unbound App draft; binding tools, changing existing Apps and publishing remain manual.
4. After review, call `create_tool_draft` with the same arguments. It uses the selected source's driver (SQLite, MySQL or PostgreSQL), rejects duplicates and records a `tool.create_draft` audit entry. The agent cannot change existing tools or grant endpoint access.
5. Refresh Studio, inspect the SQL, test it on a suitable development database and review endpoint grants before publishing. Draft creation does not execute SQL. A tool name may already be referenced by a draft endpoint; check pending changes.

```json
{
  "name": "preview_category",
  "sourceName": "main_db",
  "description": "Return the supplied category",
  "statement": "SELECT ?1 AS category",
  "parameters": [
    { "name": "category", "type": "string", "description": "Category label" }
  ]
}
```

Use `?` for MySQL and `$1` for PostgreSQL. Tool and parameter names start with an ASCII letter or underscore, followed by letters, digits or underscores (64 characters maximum). Parameter types: string, integer, float, boolean. The request size limit is 1 MiB.

Unset **both** management variables and restart to disable agent access. Keep the administrator credential configured.
