---
name: database-mcp-studio-ai-development
description: Use Database MCP Studio's Management MCP tools to analyze business code and database schema, author Toolbox YAML for parameterized SQL tools, validate changes and save drafts. Use when a Coding Agent needs to configure Database MCP Studio tools, resources or endpoint groups.
---

# Database MCP Studio — AI Development Guide

本 Skill 指导 Coding Agent 通过 **Management MCP** 读取工作区元数据、分析业务代码与数据库 Schema、生成 Toolbox YAML、校验并保存草稿。AI 不能直接发布、删除或修改数据库凭据；这些操作由人工在 Studio 中确认。

## 1. 开始前

先调用 MCP 工具 `get_workspace`。它返回当前工作区、draft `revision`、可用 sources/tools/files/groups 以及 `testSource` 授权范围。

调用 `get_reference` 可读取本 Skill 的完整规则。需要具体配置时：

- `get_yaml({kind, name})`：读取当前 YAML（可只读取指定对象）。
- `get_schema({source})`：读取数据库实时表、视图、字段、主键和可空信息，不执行用户 SQL。
- `validate_yaml({baseRevision, yaml, mode})`：调用真实后端校验 YAML，只返回 changes，不写入草稿。
- `update_yaml({baseRevision, yaml, mode})`：保存草稿（默认 merge），返回新的 revision。
- `prepare_file_upload({name, path, baseRevision})`：为自包含 HTML resource 准备一次性上传地址。
- `test_tool({name, baseRevision, arguments})`：在已授权的 `testSource` 上执行已保存的 SQL 草稿，会真实查询数据。服务端会拒绝多语句和非只读 SQL，并对 SQLite 启用 `query_only`；业务库仍应使用只读账号。

## 2. 业务代码分析规范（生成 Tool 前必须完成）

在创建或修改 Tool 之前，必须先分析用户的业务项目，不得只凭表名、字段名猜测业务逻辑：

1. 阅读 `README`、`AGENTS.md`、项目架构文档与业务需求文档，确认业务域、模块边界和术语。
2. 查找业务 `Entity`、`DTO`、`Enum`、`Service`、`Repository`、Controller/Handler，理解真实业务规则。
3. 分析业务代码中的实际查询条件、过滤规则、排序、分页、聚合方式和权限/状态流转。
4. 阅读 SQL、数据库迁移脚本（Flyway/Liquibase/Alembic/Goose 等）和已有 Mapper/DAO 查询，寻找权威 SQL 口径。
5. 分析数据库表、字段、主外键及逻辑关联；对含义不明的字段读取注释、迁移或代码引用。
6. 提取状态枚举、金额/数量计算方式、时间范围与时区口径、软删除/租户隔离/审核状态等业务口径。
7. 将业务需求映射到真实数据库表和字段，并调用 `get_schema` 交叉验证表与字段。
8. 无法从业务代码、业务文档或数据库确认的业务规则，必须明确标记为 `待确认: ...`，先向用户确认；禁止编造表、字段、枚举、状态码或业务口径。

## 3. Toolbox YAML 开发规范

优先使用多文档 YAML（文档间用 `---` 分隔），一次提交完整的变更文档；merge 模式下只需包含新增或修改的对象。不要编辑 `kind: source` 文档中的凭据，也不要修改 `authRequired`、删除对象或发布。

### Tool 基础模板

将 `<source_name>` 替换为 `get_workspace` 返回的实际数据源名；Tool 的 `type` 必须与 source 驱动匹配，SQL 占位符也必须匹配驱动：

```yaml
kind: tool
name: order_category_summary
type: <source_type>-sql          # mysql-sql | postgres-sql | sqlite-sql
source: <source_name>
description: 按业务分类统计订单数量；用户询问某分类订单概况时调用，返回 category 与 order_count。
statement: SELECT ? AS category  # MySQL 用 ?；PostgreSQL 用 $1；SQLite 用 ?1
parameters:
  - name: category
    type: string
    description: 业务分类名称，必须来自业务枚举或数据库实际取值
    required: true
includeQueryMeta: true
ui:
  resource: <existing_mcp_app_name>
```

规则：

- `name` 匹配 `^[a-zA-Z_][a-zA-Z0-9_]{0,63}$`，同工作区唯一；建议小写下划线业务名。
- `description` 说明何时调用、查询什么、返回什么、关键业务口径与限制，不要只写“查询订单”。
- 外部输入值必须通过 `parameters` + SQL 绑定占位符传入，禁止拼接用户输入。
- 驱动占位符：MySQL `?`；PostgreSQL `$1`, `$2`；SQLite `?1`, `?2`；SQL Server `@p1` 或 `@name`。
- 参数类型：`string`、`integer`、`float`、`boolean`、`array`（array 需 `items`）；必填字段为 `name`、`type`、`description`。可选 `required`、`default`、`allowedValues`。
- `templateParameters` 用于 Go 模板表达式 `{{ .var }}` 的结构化片段（如白名单列名/聚合表达式），必须配置 `allowedValues` 白名单；普通值使用 `parameters`，禁止用模板参数插入未受信任用户文本。
- `ui.resource` 只能绑定已存在的 MCP-App 资源；没有资源时先不要写 `ui`。

### Resource（业务侧维护的 HTML）

```yaml
kind: resource
name: sales_dashboard
type: file
path: ./ui/sales_dashboard.html
ui: true
```

HTML 文件由业务侧维护。YAML 中只声明 resource；创建或更新 HTML 使用 `prepare_file_upload`，然后按返回的 URL 上传本地自包含 HTML（UTF-8，≤2 MiB，单文件）。使用返回的临时 Bearer，仅用于该次 PUT，不要写入日志或仓库。已有 resource 且不更换 HTML 时无需上传。

### Group / Toolset（Endpoint）

```yaml
kind: group
name: sales-analytics
description: 销售分析只读工具集
tools:
  - order_category_summary
```

`group` 的 `name` 是端点 slug（小写字母/数字/`-`/`_`，1-63 字符），`tools` 为对外暴露的工具名列表。`kind: toolset` 是兼容别名，Studio 会归一化为 `group`；推荐使用 `group` 并总是填写 `name`。已有端点的 `authMode` 和 App 绑定在 YAML 更新 group 时保留；新 group 默认 token 鉴权。修改端点鉴权/绑定 App 或发布由人工在 Studio 完成。

## 4. 标准工作流

1. 调用 `get_workspace` 获取当前工作区、revision、sources/tools/files/groups 与 `testSource`。
2. 调用 `get_yaml` 获取当前 YAML（针对修改对象可传 `kind`、`name` 过滤）。
3. 调用 `get_schema` 获取相关数据源真实表结构；结合业务代码、业务文档和迁移/Mapper 分析业务口径。
4. 将需求拆解为职责清晰的 Tool；确认 source 类型、Tool 类型、SQL 占位符和业务规则；无法确认的内容标记 `待确认`。
5. 生成多文档 YAML（tool/resource/group 等），只引用现有 source，不修改凭据或工具鉴权。
6. 调用 `validate_yaml({baseRevision, yaml, mode: "merge"})` 做 Preview；检查返回的 `changes` 和错误。
7. 如果返回 revision 冲突（stale/409），重新调用 `get_yaml` / `get_workspace` 获取最新 revision，核对他人修改后再重新校验；禁止盲目覆盖或重试旧 revision。
8. 校验通过后调用 `update_yaml` 保存草稿，记录新 revision；它只写草稿，不会发布线上版本。
9. 如需更新 HTML，调用 `prepare_file_upload` 并使用返回的一次性 Bearer PUT 上传；成功后记录新 revision（上传会保存草稿）。
10. 如需验证查询结果，只有存在 `testSource` 授权时才调用 `test_tool`；它执行真实 SQL，可能返回业务数据，结果不要写入公开日志。
11. 向用户汇报 add/update 的对象、关键 SQL/参数/业务口径和所有 `待确认` 项。
12. 发布、删除、端点授权和数据库凭据变更必须由用户在 Studio 中明确确认操作；AI 不得调用或绕过限制自动完成。

## 5. 安全约束

- 不输出、不记录、不写入数据库密码、API Token、连接串、完整业务数据或其他敏感信息。
- `get_yaml` 返回的凭据为掩码或省略；更新 YAML 时保留 `********` 掩码即可沿用原凭据，服务端不会覆盖真实 Secret。
- 不编辑 source 连接配置，不修改 `authRequired`，不更改已有工具的数据源绑定。
- 不删除已有对象，不覆盖其他 Agent 的修改；写操作始终基于最新 revision。
- 禁止凭空猜测业务规则；确认不了就标记 `待确认` 并向用户提问。
- Preview 不产生写入；只有 `update_yaml`（或上传 HTML）会保存草稿。发布和回滚永远留给人工。
