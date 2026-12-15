# Database MCP Studio

[English](README.md) · 简体中文

在自托管的 Web 工作台中，把数据库查询、Redis 命令或 HTTP 请求做成 MCP 工具。先在开发数据源上调试，再为每个端点选择可调用的工具，核对变更并发布。支持查看调用日志、审计记录和回滚版本。

首次打开时，中文浏览器显示简体中文，其他语言显示英文。点击侧栏底部的 **English** 或 **简体中文** 即可切换。浏览器会记住选择，未保存的草稿会保留。工具名称、SQL、查询结果和服务端返回的错误保留原文。

![用 SQLite 调试参数化查询](docs/images/studio-editor.png)

## 本地运行

准备 Go 1.27.4 或更高版本、Node.js 24 和 pnpm。Go 二进制会内嵌工作台与 MCP App 渲染器，先构建两个前端应用。

```sh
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

## 用 SQLite 试跑第一个工具

1. 创建标识为 `demo` 的工作区。添加 SQLite 数据源 `main_db`，文件路径填 `./demo.db`。
2. 进入 **自定义工具**，新建参数化 SQL 工具 `preview_category`。填入以下查询。

   ```sql
   SELECT ?1 AS category, ?1 AS repeated
   WHERE ?1 <> 'test'
   ```

3. 添加字符串参数 `category`。在 **调试** 面板输入 `Office`，点击 **运行调试**。两个字段应都返回 `Office`。调试会访问真实数据源，可能修改数据。
4. 保存工具，创建使用 Bearer Token 的端点 `reports`，授权该工具并签发端点凭据。核对待发布变更后发布工作区。
5. 在 MCP 客户端连接 `http://127.0.0.1:8080/mcp/demo/reports`，使用端点凭据设置 Authorization 请求头。也可在 **在线调试** 中验证已发布版本。

按 Ctrl/Cmd+S 保存草稿。按 Ctrl/Cmd+Enter 打开调试面板，面板已打开时会执行草稿。调试参数值不会随工具保存。输出字段预览最多采样 50 行，仅反映本次结果的 JSON 类型。

## 部署注意事项

默认配置仅供本机演示。未设置管理凭据时，管理 API 允许匿名访问。保存真实连接信息前，设置并单独备份持久化的 `TOOLBOX_STUDIO_MASTER_KEY`。直接换密钥会导致旧连接信息无法解密。

使用强随机的 `TOOLBOX_STUDIO_ADMIN_TOKEN` 保护管理 API。该凭据拥有全局管理权限，请勿分发给工具调用方。使用最小权限的数据库账号和端点凭据。共享部署前检查 TLS、访问控制、CORS 和备份。不要公开数据库文件、密钥、日志或生产快照。

可选的 [管理 MCP](docs/management-mcp.md) 默认关闭，支持编码助手查看资源元数据、校验工具并创建 SQL 草稿。由人工审核后再调试、授权和发布。

## 开发与许可

详见 [开发指南](docs/STUDIO_DEVELOPMENT.md)、[前端说明](web/README.md) 和 [英文文档](README.md)。本项目基于 [Google MCP Toolbox for Databases](https://github.com/googleapis/mcp-toolbox) 独立开发，采用 [Apache-2.0](LICENSE) 许可，保留上游署名。参见 [变更说明](MODIFICATIONS.md)。部分品牌图标来自 [Simple Icons](https://simpleicons.org/)（CC0），商标归各自所有者。
