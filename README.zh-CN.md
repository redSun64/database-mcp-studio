<div align="center">

<h1>Database MCP Studio</h1>

<p><strong>把 SQL 查询做成 AI 助手可以调用的 MCP 工具。</strong></p>

<p>在自托管工作台中调试参数、查看结果，按端点授权工具，无需手写 YAML。</p>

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
  <a href="#核心功能">核心功能</a> ·
  <a href="#工作原理">工作原理</a> ·
  <a href="#文档">文档</a>
</p>

<img src="docs/images/studio-editor.png" alt="Database MCP Studio 参数化 SQL 工具编辑与调试界面" width="100%">

<sub>输入地区 West，调试 top_products，查看销售额排名前五的商品。</sub>

</div>

Database MCP Studio 基于 [MCP Toolbox for Databases](https://github.com/googleapis/mcp-toolbox)。例如，销售助手只需传入地区就能查询热销商品，开发者可以把 SQL 留在服务端，无需向助手开放任意 SQL 执行权限。

界面支持英文和简体中文。首次打开时跟随浏览器语言，之后可从侧栏切换，未保存的草稿会保留。

## 核心功能

| | |
| :--- | :--- |
| **数据源管理** <br> 配置连接、测试连通性、浏览数据库 Schema。 | **可视化工具开发** <br> 编写参数化 SQL、Redis/Valkey 命令或 HTTP 工具。 |
| **调试与 Playground** <br> 输入真实参数调试草稿、查看结果、验证已发布工具。 | **独立 MCP Endpoint** <br> 每个工作区支持多个端点，独立配置工具集合和访问凭据。 |
| **MCP Apps** <br> 管理 UI Resource、绑定工具，在兼容的 MCP Host 中呈现界面。 | **动态发布与回滚** <br> 核对草稿变更、动态发布运行时配置、回滚历史版本。 |
| **工作区与日志** <br> 按工作区管理数据源和工具，查看调用日志及审计记录。 | **私有化部署** <br> Go 单二进制内嵌前端及 App 渲染器，支持 SQLite 或 PostgreSQL 元数据。 |

数据源示例：**PostgreSQL、MySQL、SQLite、Redis/Valkey、HTTP**。更多上游集成可参见 [Toolbox 原始文档](README.upstream.md)。

## 工作原理

在 **MCP 端点** 中创建 `reports`，只勾选 `top_products`。内置的 `list_tables` 和 `execute_sql` 保持关闭。发布后，客户端可以查询排行，但不能通过该端点列出数据库表或执行自定义 SQL。

![reports 端点仅授权 top_products，未勾选列举表和任意 SQL 工具](docs/images/studio-endpoint.png)

调试草稿会访问真实数据源，写入语句可能修改数据。草稿不会改变客户端正在使用的工具。核对变更并发布后，客户端才会看到新版本。详见[开发与架构指南](docs/STUDIO_DEVELOPMENT.md)。

## 快速开始

准备 Go 1.27.4 或更高版本、Node.js 24 和 pnpm。Go 二进制会内嵌工作台与 MCP App 渲染器，先构建两个前端应用。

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

在 Windows PowerShell 中，将最后两行换成以下命令。

```powershell
$env:CGO_ENABLED = "0"
go build -o database-mcp-studio.exe ./cmd/studio
.\database-mcp-studio.exe --address 127.0.0.1 --port 8080
```

打开 [工作台](http://127.0.0.1:8080)，也可检查 [健康状态](http://127.0.0.1:8080/healthz)。默认元数据库为当前目录下的 `toolbox-studio.db`，和工具访问的业务数据库相互独立。可通过 `--db-driver postgres` 和 `--db-dsn` 使用 PostgreSQL 存储元数据。

> [!WARNING]
> 默认配置仅供本机演示，管理 API 默认未认证，且未设置主密钥时使用开发回退值。请勿直接暴露到网络。保存真实凭据前请阅读下方部署注意事项。

## 创建第一个 MCP 工具

1. 创建标识为 `retail` 的工作区。添加 SQLite 数据源 `sales_db`，文件路径填 `./sales.db`。
2. 进入 **自定义工具**，新建参数化 SQL 工具 `top_products`。以下查询自带四条示例订单，无需建表。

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

3. 添加字符串参数 `region`，对应 SQL 中的 `?1`。在 **调试** 面板输入 `West`，点击 **运行调试**。应看到两行：Desk lamp（2 单，销售额 80）和 USB hub（1 单，销售额 25）。
4. 保存工具，创建使用 Bearer Token 的端点 `reports`，仅授权 `top_products` 并签发端点凭据。核对变更后发布。
5. 在 MCP 客户端连接 `http://127.0.0.1:8080/mcp/retail/reports`，使用端点凭据设置 Authorization 请求头。也可在 **在线调试** 中验证已发布版本。

按 Ctrl/Cmd+S 保存草稿。按 Ctrl/Cmd+Enter 打开调试面板，面板已打开时会执行草稿。调试参数值不会随工具保存。输出字段预览最多采样 50 行，仅反映本次结果的 JSON 类型。

## 部署注意事项

默认配置仅供本机演示。未设置管理凭据时，管理 API 允许匿名访问。保存真实连接信息前，设置并单独备份持久化的 `TOOLBOX_STUDIO_MASTER_KEY`。直接换密钥会导致旧连接信息无法解密。

使用强随机的 `TOOLBOX_STUDIO_ADMIN_TOKEN` 保护管理 API。该凭据拥有全局管理权限，请勿分发给工具调用方。使用最小权限的数据库账号和端点凭据。共享部署前检查 TLS、访问控制、CORS 和备份。不要公开数据库文件、密钥、日志或生产快照。

可选的 [管理 MCP](docs/management-mcp.md) 默认关闭，支持编码助手查看资源元数据、校验工具并创建 SQL 草稿。由人工审核后再调试、授权和发布。

## 文档

| 文档 | 内容 |
| --- | --- |
| [Studio 开发指南](docs/STUDIO_DEVELOPMENT.md) | 架构、本地开发及测试 |
| [技术方案](docs/toolbox-studio-design.md) | 设计目标与路线，部分为规划功能 |
| [管理 MCP](docs/management-mcp.md) | 可选的编码助手接入方式 |
| [前端工作区](web/README.md) | 前端构建与开发 |
| [Toolbox 原始文档](README.upstream.md) | 原始执行引擎、CLI 与 SDK |

## 技术栈

**Go** · **React** · **TypeScript** · **Vite** · **shadcn/ui** · **Monaco Editor** · **SQLite / PostgreSQL**

## 参与贡献

欢迎提交 Bug、功能建议和 PR。可在 [Issues](https://github.com/redSun64/database-mcp-studio/issues) 中交流，并参考 [贡献指南](CONTRIBUTING.md)。请使用模拟数据，勿提交真实业务数据或凭据。

## 开发与许可

开发命令及数据库专属行为请参见 [英文 README](README.md) 和 [开发指南](docs/STUDIO_DEVELOPMENT.md)。

本项目基于 [MCP Toolbox for Databases](https://github.com/googleapis/mcp-toolbox/tree/dafefcbc639f5c542e5641d2d37bcacf5e7380fb) 独立开发，**并非 Google 官方发布**。采用 [Apache-2.0](LICENSE) 许可，保留上游署名与版权声明。参见 [变更说明](MODIFICATIONS.md)。部分品牌图标来自 [Simple Icons](https://simpleicons.org/)（CC0），商标归各自所有者。

---

<div align="center">
  <sub>如果这个项目对你有帮助，欢迎点个 Star ⭐</sub>
</div>
