# Database MCP Studio changes

Database MCP Studio is an independent derivative of [MCP Toolbox for Databases](https://github.com/googleapis/mcp-toolbox/tree/dafefcbc639f5c542e5641d2d37bcacf5e7380fb), based on upstream commit `dafefcbc639f5c542e5641d2d37bcacf5e7380fb` and distributed under the [Apache License 2.0](LICENSE). The original introduction is in [README.upstream.md](README.upstream.md).

The Studio maintainers added the standalone binary, a management API, workspace metadata, migrations, draft validation and publication, MCP endpoint routing, audit logs, a bilingual web console and an embedded MCP App renderer. The fork also changes CLI registration, database connection pool settings, Oracle driver selection, MySQL and PostgreSQL table and view tools, related tests and dependency manifests.

The initial public snapshot omits upstream GitHub automation and repository administration files. Upstream guides and package metadata may still refer to Google projects. Please use [this repository](https://github.com/redSun64/database-mcp-studio) for Studio issues and pull requests. Do not include credentials, customer data or database files in reports.
