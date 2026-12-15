# Toolbox Studio 技术方案

## 1. 项目定位

Toolbox Studio 是基于 Google MCP Toolbox for Databases 的多租户可视化管理平台，面向企业内部及私有化部署场景。

通过 Web 管理后台，实现数据源连接、Tool 开发与调试、MCP Apps 配置、MCP Endpoint 发布以及运行时动态更新。复用 Toolbox 原有数据库驱动、工具执行、MCP 协议及 MCP Apps 能力，避免重复开发执行引擎。

核心目标：**无需手写 YAML、无需重启服务，即可完成从数据库连接到 MCP 服务发布的完整流程。**

## 2. 核心功能

| 模块 | 功能 |
| --- | --- |
| 租户管理 | 租户创建、切换、成员管理及权限隔离 |
| Connections | 数据源连接配置、连接测试、数据库 Schema 浏览 |
| Tools | 自定义 SQL Tool、参数配置、描述编辑、在线调试 |
| Endpoints | 自由组合 Tools，创建多个独立 MCP Endpoint，管理访问凭据 |
| Playground | 在线测试 MCP 服务、查看工具清单及执行结果 |
| Deployments | 配置草稿、动态发布、版本管理及回滚 |
| MCP Apps | UI Resource 管理、HTML 上传/编辑、模板配置、工具绑定及交互预览 |
| Logs | 操作审计、工具调用记录、执行耗时及异常监控 |

## 3. 整体架构

采用 **直接 Fork Google MCP Toolbox + 模块化单体 + 前后端一体部署** 的技术路线。

```mermaid
flowchart TD
    UI[React + shadcn/ui 管理后台] --> API[Go / Chi 管理 API]
    API --> DB[(SQLite / PostgreSQL)]
    API --> APPS[App Registry / Renderer]
    APPS --> RM
    API --> RM[租户 Runtime Manager]
    AGENT[Agent / MCP Client] --> ROUTE[MCP 租户及 Endpoint 路由]
    ROUTE --> RM
    RM --> A[租户 A Runtime]
    RM --> B[租户 B Runtime]
    A --> PA[独立 PrimitiveManager]
    B --> PB[独立 PrimitiveManager]
    PA --> ENGINE[原生 Toolbox 执行逻辑]
    PB --> ENGINE
    ENGINE --> SOURCES[(业务数据源)]
    ROUTE --> HOST[支持 MCP Apps 的 Host]
    HOST --> VIEW[沙箱内交互式 App]
```

- 保留上游 Toolbox 的 Sources、Tools、Groups、Resources、Auth 及 MCP 协议实现。
- 新增租户运行时管理器，每个租户拥有独立的运行时资源及数据源连接。
- 新增数据库配置存储、管理 API、配置发布和权限管理模块。
- 管理后台和通用 MCP App Renderer 分别构建，通过 Go Embed 内嵌，最终统一由 Go 服务对外提供。
- 第一版不引入独立 MCP Gateway、微服务、Redis 或 Kubernetes 等强制依赖。

## 4. 技术选型

| 层级 | 技术 |
| --- | --- |
| 执行引擎 | [Google MCP Toolbox](https://github.com/googleapis/mcp-toolbox) Fork |
| 后端 | Go + Chi（沿用上游） |
| 数据持久化 | GORM + SQLite，兼容 PostgreSQL |
| 数据库迁移 | Goose |
| 前端 | React + TypeScript + Vite + pnpm |
| UI 组件 | [shadcn/ui](https://github.com/shadcn-ui/ui) + Tailwind CSS |
| 路由与请求 | TanStack Router + TanStack Query |
| 表格 | TanStack Table |
| 表单与校验 | React Hook Form + Zod |
| SQL / YAML 编辑器 | Monaco Editor |
| 动态表单 | JSON Schema + shadcn/ui |
| 图标与图表 | Lucide React + Recharts |
| MCP Apps 协议与 SDK | 复用 Toolbox 原生能力 + [@modelcontextprotocol/ext-apps](https://github.com/modelcontextprotocol/ext-apps) |
| App 渲染 | React + shadcn/ui + Recharts + JSON Schema / Component Registry |
| App 打包 | Vite + vite-plugin-singlefile（自包含 HTML） |
| 可观测性 | OpenTelemetry，复用上游能力 |
| 部署 | Go Embed + 单二进制 / Docker |

前端优先复用 [shadcn/ui Blocks](https://ui.shadcn.com/blocks) 和现有组件，保持简洁、现代的开发者工具风格。

## 5. 核心设计

### 5.1 多租户运行时

在现有 `PrimitiveManager` 上层增加 `TenantRuntimeManager`，为每个租户管理独立的 Sources、Tools、Groups、Resources 和认证配置。同一租户可以拥有多个 Endpoint，不同租户可以使用相同名称的 Tool。

尽量将新增功能集中在 `internal/studio` 模块，仅修改必要的上游初始化、配置加载和 MCP 路由扩展点，降低后续同步上游代码的维护成本。

### 5.2 动态配置与发布

平台数据库作为管理模式下的配置事实来源，保存租户、数据源、工具、Apps、Endpoint 及发布版本。复用 Toolbox 原生配置解析及校验逻辑，并保留 YAML 导入导出能力。

发布流程：

```text
在线编辑 → 保存草稿 → 配置校验 → 构建新运行时
         → 原子切换 → 旧请求完成后释放资源
```

发布失败时保留原有可用版本。支持历史版本查询与回滚，避免影响正在执行的请求。连接池生命周期、并发切换和发布恢复机制需在原型阶段验证。

### 5.3 MCP Endpoint

Endpoint 映射到 Toolbox 原生 Group，通过租户路由暴露多个独立的 MCP 服务。例如：

```text
/mcp/ecommerce/sales
/mcp/ecommerce/finance
/mcp/ecommerce/warehouse
/mcp/research/analysis
```

每个 Endpoint 独立配置工具集合、关联 UI Resources 及访问权限。客户端通过标准 MCP Streamable HTTP 接入，无需了解底层数据库配置。

### 5.4 动态表单

使用 JSON Schema 描述不同 Source 和 Tool 类型的配置结构，统一由 shadcn/ui 渲染表单。优先支持常见 SQL 数据源，其余类型逐步适配，避免为每种数据源单独维护页面。

### 5.5 MCP Apps 配置与渲染

MCP Apps 作为租户内独立管理的 UI Resource，与 Tool 解耦。同一个 App 可以被多个 Tool 复用，通过 Toolbox 原生 UI 绑定机制随 Endpoint 发布。支持三种配置模式：

| 模式 | 说明 |
| --- | --- |
| 自定义 HTML（MVP） | 上传或在线编辑自包含 HTML，支持 MCP Apps SDK、Tool 绑定和沙箱预览 |
| 内置可视化模板 | 选择表格、指标卡、折线图、柱状图等组件，配置数据字段、布局和筛选参数 |
| 远程 UI Resource | 配置受信任的远程 HTML 资源，服务端按安全策略获取，优先采用固定版本或内容哈希 |

模板模式采用通用 **MCP App Renderer**：通过 JSON 配置描述组件、数据字段映射及交互动作，使用 React + shadcn/ui + Recharts 动态渲染。Renderer 预先构建为自包含 HTML，服务端将经过安全序列化的 App 配置与渲染器组合成 UI Resource；新增或修改模板 App 无需重新编译前端。管理后台与 Renderer 共享基础 UI 组件及配置协议。

```mermaid
flowchart LR
    A[App Studio] --> B[App Registry / 版本配置]
    B --> C[HTML / JSON Renderer / 远程资源]
    C --> D[Toolbox UI Resource]
    T[SQL Tool] --> D
    D --> E[MCP Endpoint]
    E --> F[MCP Host 沙箱]
    F -->|交互调用 Tool| E
```

- App 注册表保存租户、名称、类型、内容或模板配置、资源 URI、版本、Tool 绑定及安全策略。
- 复用 Toolbox 原生 MCP Apps 协议与 Resource 机制，使用官方 SDK 接收工具结果、调用其他已授权 Tool，优先以 `structuredContent` 传递图表数据；必要时增加结果适配层。
- App 内日期筛选、分页、明细查询等交互通过 Host 调用 Tool，不直接访问数据库或持有数据库凭据。对仅供 App 使用的工具，按协议支持情况配置可见性。
- App 发布、回滚与 Tool/Endpoint 配置版本协调，确保资源 URI、绑定关系与运行时版本一致；远程资源支持需封装适配，不假设上游 YAML 已直接支持任意 URL。
- 后台提供 App 列表、HTML 编辑/上传、工具绑定、示例数据或真实授权结果预览、模板配置和发布功能。MVP 优先实现 HTML 上传、绑定、预览和发布，随后增加 JSON 模板及远程资源模式；暂不开发复杂拖拽式低代码编辑器。

### 5.6 安全与隔离

- 管理 API 和 MCP Endpoint 均进行身份认证与权限校验。
- 元数据、运行时资源、数据源连接和凭据按租户隔离。
- Endpoint 的工具调用及资源读取均需检查授权，不能仅依赖 Group 或工具列表过滤。
- 数据库凭据加密存储，优先使用最小权限或只读数据库账号。
- 限制连接目标、查询超时、并发及返回数据量，防范 SSRF 和资源滥用。
- MCP Apps 使用隔离 iframe 和最小 CSP 权限，不在服务端执行租户上传的 JavaScript；远程资源限制协议、目标地址、重定向及内容大小。UI Resource 读取和 App 发起的 Tool 调用均须校验租户与 Endpoint 权限。

单进程模式属于逻辑隔离，适合可信企业内部租户；面向不可信外部租户时，需要进一步引入独立进程或容器及网络隔离。

## 6. UI 产品形态

整体参考 Supabase Studio、PocketBase，采用 shadcn/ui 的 Sidebar + Dashboard 布局，提供租户切换、深浅色主题和统一的交互风格。

```text
Toolbox Studio
├── Overview      工作空间概览
├── Connections   数据源连接管理
├── Tools         SQL Studio / 工具开发
├── Endpoints     MCP 服务发布及凭据
├── Playground    工具调用与调试
├── Deployments   配置版本及回滚
├── MCP Apps      App Studio / HTML 编辑、模板、绑定及预览
├── Logs          调用日志与审计
└── Settings      租户成员与权限
```

核心 SQL Studio 采用 IDE 风格布局：左侧数据库 Schema 树，中间 Monaco SQL 编辑器，右侧工具参数与元数据配置，下方显示调试结果及错误信息。Endpoint 页面支持选择工具、关联 Apps、复制 MCP URL、配置访问凭据和在线测试。App Studio 提供 HTML 编辑器、模板配置表单和沙箱预览。

## 7. 项目组织与部署

```text
toolbox-studio/
├── cmd/                 # 沿用 CLI，增加 Studio 模式
├── internal/
│   ├── sources/         # 上游数据源
│   ├── tools/           # 上游工具执行
│   ├── server/          # 上游 MCP Server
│   └── studio/          # 新增管理、租户、运行时、配置等模块
│       └── apps/        # App Registry、资源提供与发布
├── web/
│   ├── studio/          # React + shadcn/ui 管理后台
│   ├── app-renderer/    # 通用 MCP App Renderer
│   └── packages/        # 共享 UI、图表与 App Schema
├── migrations/          # 元数据库迁移
├── Dockerfile
└── go.mod
```

最终提供单二进制和 Docker 镜像，管理后台、管理 API 与 MCP Endpoint 统一端口。以下为目标启动方式（待实现）：

```bash
toolbox-studio serve --port 8080
```

## 8. 开发路线

| 阶段 | 目标 |
| --- | --- |
| Phase 1：运行时 | 完成多租户、独立数据源、多个 Endpoint、动态配置发布与基础安全隔离 |
| Phase 2：管理后台 | 完成 shadcn/ui 管理界面、连接管理、SQL Tool 编辑调试、Endpoint 发布、MCP Apps HTML 上传/绑定/预览/发布 |
| Phase 3：管理闭环 | 完成版本回滚、权限增强、调用日志、Playground 和部署体验 |
| Phase 4：能力扩展 | 完成 JSON 驱动的 MCP Apps 模板、远程 UI Resource、更多数据源适配及可选容器隔离 |

MVP 验收标准：两个租户可独立配置数据源和同名工具；每个租户可发布多个 MCP Endpoint；工具可在线修改并生效；未授权请求无法跨租户或跨 Endpoint 调用；无须重启服务即可发布配置；可上传一个自定义 HTML App，绑定 SQL Tool 并发布到指定 Endpoint，在兼容 MCP Apps 的 Host 中渲染和交互调用，未授权 Endpoint 无法读取资源。

## 9. 方案边界

本方案默认直接 Fork 上游、单进程运行、优先私有化部署。具体上游版本应在开发启动时固定，并通过原型验证全局协议初始化、认证上下文、资源访问边界、连接池释放及并发热更新，同时验证 MCP Apps Host 兼容性、结构化结果大小、资源缓存和沙箱隔离。以上为目标架构，并非已经完成或经过压力测试的实现。
