<div align="center">

<h1>Database MCP Studio</h1>

<p><strong>面向异构数据源的 MCP Server 可视化管理与编排平台。</strong></p>

<p>连接 27 种内置数据源，编排自定义工具与预置工具，并将受控的 MCP Endpoint 发布给 AI Agent。底层基于 <a href="https://github.com/googleapis/mcp-toolbox">Google MCP Toolbox</a>。</p>

<p>
  <a href="https://github.com/redSun64/database-mcp-studio/stargazers"><img alt="GitHub stars" src="https://img.shields.io/github/stars/redSun64/database-mcp-studio?style=flat-square&color=6366f1"></a>
  <a href="LICENSE"><img alt="License: Apache-2.0" src="https://img.shields.io/badge/license-Apache--2.0-blue?style=flat-square"></a>
  <a href="https://modelcontextprotocol.io/"><img alt="MCP compatible" src="https://img.shields.io/badge/MCP-compatible-18181b?style=flat-square"></a>
  <a href="https://github.com/googleapis/mcp-toolbox"><img alt="Powered by MCP Toolbox" src="https://img.shields.io/badge/engine-MCP%20Toolbox-4285F4?style=flat-square"></a>
  <a href="docs/STUDIO_DEVELOPMENT.md"><img alt="Self-hosted" src="https://img.shields.io/badge/deployment-self--hosted-0d9488?style=flat-square"></a>
</p>

<p>
  简体中文 · <a href="README.md">English</a>
</p>

<p>
  <a href="#快速开始">快速开始</a> ·
  <a href="#架构总览">架构总览</a> ·
  <a href="#核心能力">核心能力</a> ·
  <a href="#界面截图">界面截图</a> ·
  <a href="#文档">文档</a>
</p>

<img src="docs/images/mcp-studio-architecture.svg" alt="Database MCP Studio 架构图：异构数据源经过隔离工作空间、工具编排和 MCP Endpoint，最终提供给 AI Agent 调用" width="100%">

<sub>连接数据源 → 定义工具 → 控制授权范围 → 发布 MCP Endpoint → 让 Agent 只调用被授权的能力。</sub>

</div>

## 项目简介

Database MCP Studio 是一个面向异构数据源的、自托管的 **MCP Server 管理与编排平台**。

项目基于 [MCP Toolbox for Databases](https://github.com/googleapis/mcp-toolbox) 构建：Toolbox 提供底层数据源与工具执行引擎，Studio 在其上增加可视化控制面，包括数据源配置、工具开发、工作空间隔离、Endpoint 权限管理、MCP Apps、版本发布和运行时生命周期管理。

它解决的不是“让 AI 直接连数据库”，而是把不同系统的能力封装成有名称、有描述、有参数约束的 MCP Tools，再由 Endpoint 决定具体向哪个 Agent 暴露哪些工具。Agent 只能调用你发布和授权的能力，而不是直接获得底层数据源的全部访问权限。

## 架构总览

整个流程可以概括为四步：

1. **连接数据源：** 在工作空间中配置不同类型的数据源。
2. **编排工具：** 创建自定义工具，或选择受支持的 Toolbox 预置工具。
3. **控制权限：** 为每个 MCP Endpoint 单独配置允许暴露的工具集合。
4. **发布服务：** 发布版本化配置，并将 Endpoint 提供给 MCP 客户端。

每个工作空间独立拥有自己的数据源、工具、MCP Apps、Endpoint、凭据、发布历史和运行时。一个工作空间也可以创建多个相互独立的 Endpoint，分别服务不同 Agent 或业务场景。

## 核心能力

| 能力 | 说明 |
| --- | --- |
| **异构数据源** | 内置 27 种数据源类型，覆盖关系型、分析型、文档与搜索、键值、宽列、图数据库及 HTTP API。 |
| **可视化工具开发** | 通过动态表单和编辑器创建参数化/自由 SQL、HTTP、MongoDB、Redis/Valkey、Cypher、CQL、DQL、ES|QL 等工具。支持按需导入和导出 YAML，入门不需要手写 YAML。 |
| **独立 MCP Endpoint** | 一个工作空间可以创建多个 Endpoint；每个 Endpoint 独立配置工具白名单、MCP App 资源和认证策略（Token 或显式关闭认证）。 |
| **工作空间隔离** | 一个超级管理员管理多个工作空间；数据源、工具、App、Endpoint、API Key、发布记录和运行时均按工作空间隔离。 |
| **MCP Apps** | 管理 HTML UI Resource，并将界面资源绑定到工具，在兼容的 MCP Host 中呈现。 |
| **调试、发布与回滚** | 使用真实数据源调试工具草稿，检查待发布变更，发布版本化快照，并在需要时回滚。运行时通过原子切换更新，旧运行时会等待在途请求释放后再关闭。 |
| **Coding Agent 工作流** | 可选 Management MCP、内置 Agent Skill 和受限 Workspace API Key，帮助编码 Agent 读取 Schema、校验和保存草稿，而不直接授予发布或修改数据源凭据的权限。 |
| **私有化部署** | Go 服务端内嵌 Studio Web 前端；Studio 元数据支持 SQLite 或 PostgreSQL。 |

## 支持的数据源

当前 Studio 数据源选择器内置以下 27 种类型：

| 分类 | 数据源 |
| --- | --- |
| **关系型** | PostgreSQL、MySQL、SQLite、SQL Server、Oracle、Firebird、CockroachDB、TiDB、OceanBase、YugabyteDB、SingleStore |
| **分析型** | ClickHouse、Snowflake、Trino、MindsDB |
| **文档与搜索** | MongoDB、Elasticsearch、Couchbase |
| **键值与宽列** | Redis、Valkey、Cassandra、ScyllaDB |
| **图数据库** | Neo4j、Dgraph、ArcadeDB、FalkorDB |
| **接口** | HTTP |

具体工具类型取决于数据源。根据连接器能力，可以定义 SQL、ES|QL、Cypher、CQL、DQL、MongoDB 操作、Redis/Valkey 命令或 HTTP 请求。

> **当前界面能力边界：** 内置的表/字段 Schema 浏览目前支持 PostgreSQL、MySQL 和 SQLite。Toolbox 预置工具模板目前在 Studio 中开放给 SQLite、PostgreSQL、MySQL、ClickHouse 和 SQL Server。其他已列出的连接器可通过其支持的数据源和工具定义进行配置与调用。

## 工作流程

### 1. 配置数据源

创建工作空间，添加一个或多个数据源，填写连接信息并测试连通性。数据源凭据在保存时会加密。

### 2. 定义工具

创建自定义工具，配置数据源、工具类型、描述、输入参数以及 SQL 或请求内容。例如，可以创建一个接收 `region` 参数的销售查询工具，只允许 Agent 查询指定区域的商品排行，而不必向它开放任意 SQL。

### 3. 创建 MCP Endpoint

创建 `reports`、`operations` 等 Endpoint，分别选择允许暴露的自定义工具或预置工具，绑定需要的 MCP Apps，并设置认证方式。

### 4. 调试并发布

在工具编辑器的调试面板或 Playground 中输入参数、查看结果。确认草稿变更后发布新版本；出现问题时，可以从发布历史回滚。

### 5. 连接 MCP 客户端

发布后的 Endpoint 地址：

```text
http://127.0.0.1:8080/mcp/<workspace>/<endpoint>
```

启用 Token 认证的 Endpoint，需要在请求头中携带对应凭据：

```http
Authorization: Bearer <endpoint-token>
```

Endpoint Token、Workspace API Key 和浏览器管理员 Session 是三种独立凭据。

## 界面截图

上方架构图用于快速理解产品定位，下面是 Studio 的实际界面。

<table>
  <tr>
    <td width="33%">
      <img src="docs/images/studio-workspaces.png" alt="工作空间选择" width="100%">
      <sub><strong>工作空间</strong><br>独立空间与生命周期管理。</sub>
    </td>
    <td width="33%">
      <img src="docs/images/studio-overview.png" alt="工作空间总览" width="100%">
      <sub><strong>工作空间总览</strong><br>Endpoint 状态、调用情况和发布历史。</sub>
    </td>
    <td width="33%">
      <img src="docs/images/studio-editor.png" alt="工具编辑器与调试台" width="100%">
      <sub><strong>工具编辑器</strong><br>创建和调试参数化工具。</sub>
    </td>
  </tr>
  <tr>
    <td width="33%">
      <img src="docs/images/studio-endpoint.png" alt="Endpoint 工具权限" width="100%">
      <sub><strong>Endpoint 权限</strong><br>只暴露当前 Endpoint 需要的工具。</sub>
    </td>
    <td width="33%">
      <img src="docs/images/studio-ai-guide.png" alt="Coding Agent 开发指南" width="100%">
      <sub><strong>AI 开发指南</strong><br>可复制的 Agent 配置和接入说明。</sub>
    </td>
    <td width="33%">
      <img src="docs/images/studio-login.png" alt="超级管理员登录" width="100%">
      <sub><strong>身份认证</strong><br>超级管理员登录与 Session 保护。</sub>
    </td>
  </tr>
</table>

## 快速开始

### 环境要求

- Go **1.27.4+**
- Node.js **24**
- pnpm

Studio 前端会被嵌入 Go 二进制，因此需要先构建 Web 前端。

### 构建并启动

```bash
git clone https://github.com/redSun64/database-mcp-studio.git
cd database-mcp-studio

# 构建 Studio Web 前端
cd web
pnpm install --frozen-lockfile
pnpm build
cd ..

# 构建 Go 服务端
CGO_ENABLED=0 go build -o database-mcp-studio ./cmd/studio

# 生成强随机主密钥；只生成一次，后续启动保持不变
export TOOLBOX_STUDIO_MASTER_KEY="$(openssl rand -hex 32)"

# 交互式创建唯一的超级管理员
./database-mcp-studio admin create

# 启动 Studio
./database-mcp-studio --address 127.0.0.1 --port 8080
```

Windows PowerShell：

```powershell
cd web
pnpm install --frozen-lockfile
pnpm build
cd ..

$env:CGO_ENABLED = "0"
go build -o database-mcp-studio.exe ./cmd/studio

# 只生成一次，并在之后的启动中继续使用这个值
$env:TOOLBOX_STUDIO_MASTER_KEY = [guid]::NewGuid().ToString("N") + [guid]::NewGuid().ToString("N")

./database-mcp-studio.exe admin create
./database-mcp-studio.exe --address 127.0.0.1 --port 8080
```

打开 [http://127.0.0.1:8080](http://127.0.0.1:8080)，使用超级管理员账号登录，然后创建或选择工作空间。

默认 Studio 元数据库为当前工作目录下的 `toolbox-studio.db`，它保存 Studio 配置，与工具访问的业务数据源相互独立。如需使用 PostgreSQL 存储 Studio 元数据，可配置 `--db-driver postgres` 和 `--db-dsn`；Admin CLI 使用 `--studio-db-driver` 和 `--studio-db-dsn` 指向同一个元数据库。

> **重要：** 请妥善备份 `TOOLBOX_STUDIO_MASTER_KEY`，并在服务重启后继续使用相同的值。丢失主密钥后，已加密的数据源凭据将无法解密。生产模式要求配置主密钥；不安全的开发回退密钥仅能在显式开启开发模式时使用。

## 工作空间与安全

- **每个实例一个超级管理员。** 不开放公开注册。通过 `admin create` 初始化管理员，通过 `admin reset-password` 重置密码。
- **工作空间级资源隔离。** 每个工作空间独立管理数据源、工具、App、Endpoint、Key、审计记录、发布版本和运行时。
- **凭据相互隔离。** 浏览器 Session、Endpoint Token 和 Coding Agent Workspace API Key 的权限范围不同，不能混用。
- **管理面保护。** 浏览器认证使用服务端 Session、Argon2id 密码哈希、CSRF 校验和可信 Origin 校验。
- **敏感配置加密。** 数据源和工具配置中的敏感字段使用 AES-256-GCM 加密存储，密钥由 `TOOLBOX_STUDIO_MASTER_KEY` 提供。
- **仍需遵循最小权限原则。** 工具调试会访问真实数据源。建议使用最小权限数据库账号，查询类工具优先使用只读凭据，并在发布前检查 SQL 或其他执行内容。参数绑定本身不代表语句只读。
- **Endpoint 权限显式配置。** MCP 客户端只能调用其连接的 Endpoint 被授权的工具，不要向不可信客户端开放任意执行工具。

反向代理、TLS、CORS、密钥轮换和部署细节请参考 [Studio 开发指南](docs/STUDIO_DEVELOPMENT.md)。

## Coding Agent 接入（可选）

Studio 提供可选的 Coding Agent 工作流：

- **AI 开发指南** 页面提供可复制的连接配置和提示词。
- 内置 Agent Skill 描述 Studio 元数据与草稿操作方式。
- Management MCP 和受限 Workspace API Key 支持 Agent 读取 Schema、校验草稿、保存草稿及受控调试。
- 发布、删除资源和修改数据源凭据不属于 Agent 的默认授权范围。

接入方式和权限说明见 [Management MCP 文档](docs/management-mcp.md)。

## 文档

| 文档 | 内容 |
| --- | --- |
| [Studio 开发指南](docs/STUDIO_DEVELOPMENT.md) | 架构、本地开发、认证、工作空间 API 和测试 |
| [技术方案](docs/toolbox-studio-design.md) | 设计目标与路线，规划中的功能会在文档中标识 |
| [Management MCP](docs/management-mcp.md) | 可选的 Coding Agent 接入方式 |
| [前端工作区](web/README.md) | 前端构建与开发 |
| [Toolbox 原始文档](README.upstream.md) | 上游 Toolbox 执行引擎、CLI 与 SDK 文档 |

## 技术栈

**Go** · **React** · **TypeScript** · **Vite** · **shadcn/ui** · **Monaco Editor** · **SQLite / PostgreSQL** · **Argon2id** · **Goose** · **GORM**

## 参与贡献

欢迎提交 Bug、功能建议和 PR。可以在 [Issues](https://github.com/redSun64/database-mcp-studio/issues) 中交流，并参考 [贡献指南](CONTRIBUTING.md)。请使用模拟数据，不要提交真实业务数据或凭据。

## 开发

```bash
# 前端测试
node --test web/studio/tests/*.test.mjs

# Studio 与部分数据源测试
CGO_ENABLED=0 go test ./internal/studio/... ./internal/sources/mysql ./internal/sources/postgres

# 可选：在 Go 服务旁启动 Studio 前端开发服务器
cd web && pnpm dev:studio
```

Vite 开发服务器会将 API 请求代理到 8080 端口。更多内容请参考 [开发指南](docs/STUDIO_DEVELOPMENT.md) 和 [前端工作区](web/README.md)。

## 许可与致谢

本项目采用 [Apache-2.0](LICENSE) 许可，是基于 [googleapis/mcp-toolbox at dafefcb](https://github.com/googleapis/mcp-toolbox/tree/dafefcbc639f5c542e5641d2d37bcacf5e7380fb) 独立开发的分支，**并非 Google 官方发布**。项目保留上游模块路径和版权声明，并在其基础上增加 Studio 控制面。具体修改见 [MODIFICATIONS.md](MODIFICATIONS.md)。

[source-icons.ts](web/studio/src/lib/source-icons.ts) 中的部分品牌图标来自 [Simple Icons](https://simpleicons.org/)（CC0），品牌名称和商标归各自所有者。

---

<div align="center">
  <sub>如果这个项目对你有帮助，欢迎点个 Star ⭐</sub>
</div>

## 多数据源架构

Studio 现已通过统一产品目录接入 MySQL/PostgreSQL 兼容协议、ClickHouse、SQLite、MongoDB、Redis、可选 JDBC 等产品，并在 API、管理代理与已发布 MCP 中统一执行操作策略。详见 [架构说明](docs/studio/multi-datasource-architecture.md)、[新增产品指南](docs/studio/adding-product.md)、[新增驱动指南](docs/studio/adding-driver.md)、[JDBC 驱动接入](docs/studio/jdbc-driver-guide.md) 与 [支持矩阵](docs/studio/verification-matrix.md)。
