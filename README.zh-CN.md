<div align="center">

<h1>Database MCP Studio</h1>

<p><strong>构建相互隔离的工作空间，把 SQL 查询变成 AI 助手可以安全调用的 MCP 工具。</strong></p>

<p>可视化编辑参数化 SQL 工具，在调试台查看真实结果，按端点授权工具，并支持超级管理员登录、多工作空间隔离与 Coding Agent 接入流程。</p>

<p>
  <a href="https://github.com/redSun64/database-mcp-studio/stargazers"><img alt="GitHub stars" src="https://img.shields.io/github/stars/redSun64/database-mcp-studio?style=flat-square&color=6366f1"></a>
  <a href="LICENSE"><img alt="License: Apache-2.0" src="https://img.shields.io/badge/license-Apache--2.0-blue?style=flat-square"></a>
  <a href="https://modelcontextprotocol.io/"><img alt="Model Context Protocol" src="https://img.shields.io/badge/MCP-compatible-18181b?style=flat-square"></a>
  <a href="docs/STUDIO_DEVELOPMENT.md"><img alt="Self-hosted" src="https://img.shields.io/badge/deployment-self--hosted-0d9488?style=flat-square"></a>
</p>

<p>
  简体中文 · <a href="README.md">English</a>
</p>

<p>
  <a href="#快速开始">快速开始</a> ·
  <a href="#界面截图">界面截图</a> ·
  <a href="#核心功能">核心功能</a> ·
  <a href="#认证与工作空间">认证与工作空间</a> ·
  <a href="#文档">文档</a>
</p>

<img src="docs/images/studio-editor.png" alt="Database MCP Studio 参数化 SQL 工具编辑与右侧实时调试台" width="100%">

<sub>编辑参数化 SQL 工具，在右侧实时调试台输入参数并查看结果，同时可复制生成的 YAML 片段。</sub>

</div>

Database MCP Studio 基于 [MCP Toolbox for Databases](https://github.com/googleapis/mcp-toolbox)。例如，销售助手只需传入地区就能查询热销商品；开发者可以把 SQL 留在服务端，无需向助手开放任意 SQL 执行权限。

一个 Studio 实例由一个 **超级管理员（Super Admin）** 管理，可以创建多个完全隔离的 **工作空间（Workspace）**。每个工作空间独立拥有数据源、工具、MCP App 资源、MCP 端点、YAML 草稿、发布历史和运行时。浏览器管理操作使用服务端 Session，Coding Agent 使用绑定工作空间、限制权限范围的独立凭据。

界面支持英文和简体中文。首次打开时跟随浏览器语言，之后可从侧栏切换，未保存的草稿会保留。

## 界面截图

<table>
  <tr>
    <td width="50%">
      <img src="docs/images/studio-login.png" alt="超级管理员登录页面">
      <br><sub><strong>超级管理员登录</strong> — Argon2id 密码哈希、HttpOnly 服务端 Session、CSRF 与可信 Origin 校验。</sub>
    </td>
    <td width="50%">
      <img src="docs/images/studio-workspaces.png" alt="工作空间选择页面">
      <br><sub><strong>工作空间选择</strong> — 展示资源数量、状态，支持创建、编辑、禁用、恢复和进入工作空间。</sub>
    </td>
  </tr>
  <tr>
    <td width="50%">
      <img src="docs/images/studio-overview.png" alt="工作空间总览仪表盘">
      <br><sub><strong>工作空间总览</strong> — 在线 MCP 端点状态、调用趋势、发布历史与左上角工作空间切换器。</sub>
    </td>
    <td width="50%">
      <img src="docs/images/studio-ai-guide.png" alt="AI 开发指南页面">
      <br><sub><strong>AI 开发指南</strong> — 复制 Management MCP 配置与 Coding Agent 提示词，内置 AI Development Skill。</sub>
    </td>
  </tr>
</table>

## 核心功能

| | |
| :--- | :--- |
| **超级管理员认证** <br> CLI 交互式初始化唯一管理员、Argon2id 密码哈希、服务端 Session、CSRF 与可信 Origin 校验、登录限流、Session 管理与密码重置。 | **多工作空间隔离** <br> 支持创建、编辑、禁用、恢复与切换工作空间；每个空间拥有独立的数据源、工具、App、端点、YAML、发布记录、审计日志和运行时。 |
| **数据源管理** <br> 配置连接、测试连通性、浏览数据库 Schema。 | **可视化工具开发** <br> 编写参数化 SQL、Redis/Valkey 命令或 HTTP 工具。 |
| **调试与 Playground** <br> 输入真实参数调试草稿、查看结果、验证已发布工具。 | **独立 MCP Endpoint** <br> 每个工作区支持多个端点，独立配置工具集合并签发端点凭据。 |
| **MCP Apps** <br> 管理 UI Resource、绑定工具，在兼容的 MCP Host 中呈现界面。 | **动态发布与回滚** <br> 核对草稿变更、动态发布运行时配置、回滚历史版本。 |
| **AI 开发指南** <br> 内置 Agent Skill 与 Management MCP，支持读取元数据、Schema、校验 YAML 并保存草稿。 | **Coding Agent Workspace API Key** <br> 绑定工作空间的受限 REST API Key，按 scope 开放 Schema 读取、草稿预览/写入和工具调试。 |
| **工作空间禁用策略** <br> 禁用后停止对应 Runtime 和 MCP 端点、禁止管理写操作，同时保留数据和发布历史，可随时恢复。 | **私有化部署** <br> Go 单二进制内嵌前端，支持 SQLite 或 PostgreSQL 元数据。 |

数据源示例：**PostgreSQL、MySQL、SQLite、Redis/Valkey、HTTP**。更多上游集成可参见 [Toolbox 原始文档](README.upstream.md)。

## 工作原理

在 **MCP 端点** 中创建 `reports`，只勾选 `top_products`。内置的 `list_tables` 和 `execute_sql` 保持关闭。发布后，客户端可以查询排行，但不能通过该端点列出数据库表或执行自定义 SQL。

![reports 端点仅授权 top_products，未勾选列举表和任意 SQL 工具](docs/images/studio-endpoint.png)

调试草稿会访问真实数据源，写入语句可能修改数据。草稿不会改变客户端正在使用的工具。核对变更并发布后，客户端才会看到新版本。详见[开发与架构指南](docs/STUDIO_DEVELOPMENT.md)。

## 快速开始

准备 Go 1.27.4 或更高版本、Node.js 24 和 pnpm。Go 二进制会内嵌工作台前端，请先构建前端应用。

```sh
git clone https://github.com/redSun64/database-mcp-studio.git
cd database-mcp-studio
cd web
pnpm install --frozen-lockfile
pnpm build
cd ..
CGO_ENABLED=0 go build -o database-mcp-studio ./cmd/studio

# 交互式创建唯一的超级管理员（密码至少 12 位，输入不回显）
./database-mcp-studio admin create

# 启动 Studio；默认端口 8080，默认元数据库 toolbox-studio.db
./database-mcp-studio --address 127.0.0.1 --port 8080
```

在 Windows PowerShell 中，将最后几行换成以下命令：

```powershell
$env:CGO_ENABLED = "0"
go build -o database-mcp-studio.exe ./cmd/studio
.\database-mcp-studio.exe admin create
.\database-mcp-studio.exe --address 127.0.0.1 --port 8080
```

打开 [工作台](http://127.0.0.1:8080)，使用超级管理员账号登录，然后选择或创建工作空间。也可检查 [健康状态](http://127.0.0.1:8080/healthz)。

需要重置管理员密码时执行以下命令（会同时撤销全部现有 Session）：

```sh
./database-mcp-studio admin reset-password
```

默认元数据库为当前目录下的 `toolbox-studio.db`，与工具访问的业务数据库相互独立。可通过 `--db-driver postgres` 和 `--db-dsn` 使用 PostgreSQL 存储元数据；Admin CLI 使用 `--studio-db-driver` / `--studio-db-dsn` 指向同一个数据库。

> [!WARNING]
> **默认配置仅供显式本机开发：** 未设置 `TOOLBOX_STUDIO_MASTER_KEY` 时服务会拒绝启动；只有显式开启 `TOOLBOX_STUDIO_DEV_MODE=true` 或 `--studio-dev-mode` 才会使用开发回退密钥。管理 API 不再允许匿名访问，必须先初始化超级管理员并登录。配置好 TLS 和可信 Origin 之前，请将服务保持在回环地址或可信网络边界内。保存真实凭据前请阅读下方部署注意事项。

## 认证与工作空间

- **每个实例只有一个超级管理员。** 不开放公开注册，也不提供创建用户的普通 HTTP API。使用 `admin create` 初始化，重复初始化会被数据库约束和事务拦截。
- **浏览器 Session。** 登录后生成高熵随机 Session，数据库只保存 Hash；浏览器收到 `HttpOnly`、`SameSite=Lax` Cookie（HTTPS 或显式信任反向代理时带 `Secure`）。同时具备绝对过期和空闲过期；注销、修改密码和主动撤销立即生效。
- **CSRF 与可信 Origin。** 基于 Session 的写操作要求 CSRF Token 和可信 `Origin`；CORS 不会将 `*` 与 Credentials 同时使用。只有显式配置 `--studio-trust-proxy-headers` 或 `TOOLBOX_STUDIO_TRUST_PROXY_HEADERS=true` 时才信任 `X-Forwarded-Proto`。
- **认证 API。** `POST /api/v1/auth/login`、`POST /api/v1/auth/logout`、`GET /api/v1/auth/me`、`POST /api/v1/auth/change-password`、`GET /api/v1/auth/sessions`、`DELETE /api/v1/auth/sessions/{id}`。
- **工作空间 API。** `GET/POST /api/v1/workspaces`、`GET/PATCH /api/v1/workspaces/{workspace}`、`POST /api/v1/workspaces/{workspace}/disable`、`POST /api/v1/workspaces/{workspace}/enable`。禁用会停止该空间 Runtime 和 MCP 端点并禁止管理写操作，但保留数据与发布历史；恢复时会从最近一次已发布版本重建 Runtime。
- **Coding Agent Workspace API Key。** `GET/POST/DELETE /api/v1/workspaces/{workspace}/api-keys`。Key 仅属于一个工作空间，明文只展示一次、数据库只存 Hash，权限范围仅包含 `workspace:read`、`schema:read`、`draft:read`、`draft:preview`、`draft:write`、`tool:debug`，不能发布、删除、修改数据源凭据或读取端点 Token。
- **业务 MCP 端点保持独立。** 外部 MCP 客户端仍通过 `/mcp/{workspace}/{endpoint}` 使用端点原有的 `token` 或 `none` 鉴权策略；Endpoint Token、Workspace API Key 与管理员 Session 完全分离。
- **兼容与迁移。** 新迁移原位升级现有数据库，不删除旧表，保留已有 Source、Tool、App、Endpoint、Deployment、YAML 和端点 URL。`/api/v1/tenants/{tenant}` 保留为已弃用的工作空间资源兼容别名；`--studio-admin-token` / `TOOLBOX_STUDIO_ADMIN_TOKEN` 仅作为默认关闭的 Deprecated 兼容模式，空 Token 绝不会放行匿名访问。

## 创建第一个 MCP 工具

1. 使用超级管理员登录后创建标识为 `retail` 的工作空间并进入。添加 SQLite 数据源 `sales_db`，文件路径填 `./sales.db`。
2. 在 **工具** 中新建参数化 SQL 工具 `top_products`。以下查询自带四条示例订单，无需建表。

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

3. 添加字符串参数 `region`，对应 SQL 中的 `?1`。打开 **调试** 面板输入 `West`，点击 **运行测试**。应看到两行：Desk lamp（2 单，销售额 80）和 USB hub（1 单，销售额 25）。
4. 保存工具，创建使用 Bearer Token 的端点 `reports`，仅授权 `top_products` 并签发端点凭据。核对变更后发布。
5. 在 MCP 客户端连接 `http://127.0.0.1:8080/mcp/retail/reports`，使用端点凭据设置 Authorization 请求头。也可在 **端点调试** 中验证已发布版本。

按 Ctrl/Cmd+S 保存草稿。按 Ctrl/Cmd+Enter 打开调试面板，面板已打开时会执行草稿。调试参数值不会随工具保存。输出字段预览最多采样 50 行，仅反映本次结果的 JSON 类型。

<details>
<summary><strong>工具编辑与数据库特定能力</strong></summary>

- SQL 和其他语句使用同一文本编辑器，SQL 辅助功能可选。位置参数绑定按参数顺序，不猜测列名。
- Redis / Valkey 使用 JSON 数组形式的命令参数，例如 `[["GET", "$key"]]`；HTTP 工具使用结构化配置字段。
- 输出预览最多采样 50 行，只展示观察到的 JSON 类型，不是 MCP `outputSchema` 或数据库 Schema，也不会自动执行查询。
- MySQL 和 PostgreSQL 在 **连接池** 中支持可选配置：`maxOpenConns`、`maxLifetimeSeconds`、`maxIdleSeconds`；MySQL 还支持 `maxIdleConns`。发布后的 Runtime 复用连接池，草稿调试和 Schema 检查会打开临时连接。
- 端点权限中可为 MySQL / PostgreSQL 启用 `list_views`，按 `view_name`（PostgreSQL 还支持 `schema_name`）过滤，默认最多返回 50 条；PostgreSQL 包含物化视图。默认输出为紧凑模式，需要定义和属主等详细信息时传入 `output_format: "detailed"`。
- MySQL / PostgreSQL 的 `list_tables` 默认使用紧凑输出，需要列、约束和索引信息时传入 `output_format: "detailed"`。

</details>

## Coding Agent 接入（可选）

业务 MCP 端点服务于已发布工具。Coding Agent 使用 **AI 开发指南** 页面和 [Management MCP + AI Development Skill 文档](docs/management-mcp.md)：

- 在 **AI 开发指南** 页面复制 `mcp.json` 和 Coding Agent 提示词；页面可生成工作空间 Agent Key，令牌只展示一次。
- Agent Skill 源文件位于 `skills/studio/ai-development/SKILL.md`，Management MCP 的 `get_reference` 也会返回同一份内容。可将下载或复制的 `SKILL.md` 放到项目的 `.agents/skills/database-mcp-studio-ai-development/SKILL.md`，或已连接 MCP 的 Agent 直接调用 `get_reference` 读取。
- Management MCP 提供工作空间元数据、Schema 读取、YAML 校验、保存草稿和受限工具调试；发布、删除、数据源凭据修改和正式发布仍由管理员人工确认。
- 如需通过普通 REST API 自动化读取 Schema、预览和保存 Draft，可在 **设置** 中创建带权限范围的 **Workspace API Key**；API Key 不能发布、删除、修改数据源凭据或读取端点 Token。

## 部署注意事项

- 保存真实连接信息前，设置并单独备份持久化的 `TOOLBOX_STUDIO_MASTER_KEY`。未配置或使用内置开发密钥时生产模式会拒绝启动。轮换密钥时先把旧密钥放入 `TOOLBOX_STUDIO_MASTER_KEY_PREVIOUS`（逗号分隔）再设置新主密钥，旧密文可继续解密并在下次保存时改用新主密钥重新加密；不要直接丢弃旧密钥。
- 仅本机开发可显式使用 `TOOLBOX_STUDIO_DEV_MODE=true`（或 `--studio-dev-mode`）启用不安全回退密钥，禁止用于生产。
- Studio 管理 API 不再允许匿名访问。首次使用前通过 CLI 交互式初始化唯一的超级管理员（`admin create`，密码至少 12 位且不回显），重置密码使用 `admin reset-password`。
- 共享部署时配置明确的可信 Origin，不要将通配符 CORS 与 Credentials 同时使用；仅在可信反向代理后启用 `--studio-trust-proxy-headers`。
- 使用最小权限的数据库账号和端点凭据，谨慎向不可信客户端开放任意 SQL 工具。调试和 Agent `test_tool` 会拒绝多语句及写/DDL SQL，并对 SQLite 启用 `query_only`、PostgreSQL 启用只读事务默认值；业务库仍必须配置只读账号。调试或发布 Agent 生成的 SQL 前请人工审查；参数绑定不等于只读语句，MySQL 等驱动仍需依赖只读账号保障。
- 将服务保持在回环地址或可信部署边界内，共享使用前检查 TLS、CORS、访问控制和备份。元数据、导出文件、日志和快照均视为敏感数据，不要提交真实数据库、凭据或私有截图。

## 文档

| 文档 | 内容 |
| --- | --- |
| [Studio 开发指南](docs/STUDIO_DEVELOPMENT.md) | 架构、本地开发、认证、工作空间 API 及测试 |
| [技术方案](docs/toolbox-studio-design.md) | 设计目标与路线，部分为规划功能 |
| [管理 MCP](docs/management-mcp.md) | 可选的编码助手接入方式 |
| [前端工作区](web/README.md) | 前端构建与开发 |
| [Toolbox 原始文档](README.upstream.md) | 原始执行引擎、CLI 与 SDK |

## 技术栈

**Go** · **React** · **TypeScript** · **Vite** · **shadcn/ui** · **Monaco Editor** · **SQLite / PostgreSQL** · **Argon2id** · **Goose** · **GORM**

## 参与贡献

欢迎提交 Bug、功能建议和 PR。可在 [Issues](https://github.com/redSun64/database-mcp-studio/issues) 中交流，并参考 [贡献指南](CONTRIBUTING.md)。请使用模拟数据，勿提交真实业务数据或凭据。

## 开发与许可

```sh
# 构建完后端和前端的测试
node --test web/studio/tests/*.test.mjs
CGO_ENABLED=0 go test ./internal/studio/... ./internal/sources/mysql ./internal/sources/postgres
# 可选：在 Go 服务旁启动 Studio 前端开发服务器
cd web && pnpm dev:studio
```

Vite 开发服务器会将 API 请求代理到 8080 端口。更多命令请参见 [开发指南](docs/STUDIO_DEVELOPMENT.md) 和 [前端工作区](web/README.md)。

本项目基于 [MCP Toolbox for Databases](https://github.com/googleapis/mcp-toolbox/tree/dafefcbc639f5c542e5641d2d37bcacf5e7380fb) 独立开发，**并非 Google 官方发布**。采用 [Apache-2.0](LICENSE) 许可，保留上游署名与版权声明。参见 [变更说明](MODIFICATIONS.md)。部分品牌图标来自 [Simple Icons](https://simpleicons.org/)（CC0），商标归各自所有者。

---

<div align="center">
  <sub>如果这个项目对你有帮助，欢迎点个 Star ⭐</sub>
</div>
