# 多数据源架构（Studio）

本文记录 Database MCP Studio 的多数据源架构、权限模型、升级/回滚方式、YAML 元数据保留规则，以及构建与部署说明。

## 1. 分层与职责

```text
  数据源管理            工具编辑与调试            MCP 服务
       │                       │                    │
       └───────────────────────┼────────────────────┘
                         数据源服务
             ┌─────────────────┼─────────────────┐
          产品目录          连接管理          操作与权限
       配置、默认值       探测、复用、释放     元数据、查询、执行
             └─────────────────┼─────────────────┘
                           驱动适配层
             ┌─────────────────┼─────────────────┐
        兼容协议驱动        原生专用驱动       可选 JDBC 进程
        MySQL / PG       SQL 与非 SQL        受控加载厂商驱动
```

- **产品目录**：`internal/studio/catalog` 是唯一的产品定义来源。每个产品声明稳定 ID、展示名称、协议、方言、驱动、配置字段/默认值、支持能力、工具类型、可选组件与可用性原因。后端 `GET /api/v1/catalog`（及工作空间下的 `/api/v1/workspaces/{workspace}/catalog`）返回目录；`/api/v1/meta/schemas` 由同一目录派生，保持旧客户端兼容。
- **连接管理**：沿用上游 Source 注册与初始化、`internal/studio/runtime` 的租户运行时隔离和原子热切换。配置/凭据或策略变化通过发布事务生效，旧运行时会 drain 后释放。MongoDB、Redis、Valkey、SQLite、SQL/HTTP/JDBC 连接都会在 `runtime.CloseSource` 中关闭。
- **操作与权限**：`internal/studio/catalog` 定义五类能力 `probe`、`schema`、`query`、`execute`、`operate`，以及 `Policy`/`Permissions` 交集规则。最终允许操作 = 产品能力 ∩ 数据源策略 ∩ 调用者权限（工作空间 API Key 作用域、管理代理只读上下文、发布运行时端点工具列表）。
- **驱动适配层**：
  - 兼容协议：`internal/sources/starrocks`、`doris` 复用 MySQL Go 驱动/连接池和公共查询逻辑；CockroachDB、YugabyteDB 等复用 PostgreSQL 协议。
  - 原生专用驱动：保留现有 SQL/图/搜索/键值驱动和专属工具；新增统一结构浏览适配（SQL 表/视图/列/索引，MongoDB 集合/索引/字段，Redis key/type）。
  - 新通用工具：`starrocks-sql`、`doris-sql`、`jdbc-sql` 仅提供参数化查询，复用 `RunSQL` 接口，不继承自由执行权限。

## 2. 产品目录与能力模型

| 能力 | 含义 |
|---|---|
| `probe` | 连接测试/建连探测 |
| `schema` | 结构浏览（表/集合/键/字段/索引） |
| `query` | 参数化查询（绑定参数或模板参数白名单） |
| `execute` | 自由 SQL / 自由查询语句 |
| `operate` | 非 SQL 写操作或任意命令（如 Redis 命令、MongoDB 写入、HTTP 请求） |

产品定义示例（新增产品不需要修改通用页面、路由或 MCP 发布逻辑）：

- `starrocks` / `doris`：`protocol=mysql`，能力为 `probe+schema+query`，工具 `starrocks-sql` / `doris-sql`。
- `jdbc`：`protocol=jdbc`，能力为 `probe+schema+query`，工具 `jdbc-sql`，可选组件 `jdbc-bridge`。
- `cockroachdb` / `yugabytedb`：复用 PostgreSQL 协议；前者兼容原有 `execute`，后者只有 `query`。

### 数据源策略

策略保存在 `sources.policy_json`，API/UI 字段：

```json
{
  "readOnly": true,
  "allowedOperations": ["probe", "schema", "query"],
  "deniedOperations": []
}
```

- 空策略 `{}`：允许产品声明的全部能力（存量数据源默认行为，升级后无需重建）。
- `readOnly=true`：只保留 `probe/schema/query`，拒绝 `execute/operate`。发布构建时还会校验只读 SQL 工具语句与模板参数白名单，并在支持的驱动层下推只读设置：
  - PostgreSQL：启动参数 `default_transaction_read_only=on`
  - MySQL：`queryParams.transaction_read_only=1`
  - SQLite：运行时 `PRAGMA query_only=ON`
  - JDBC：连接 `setReadOnly(true)` 且工具语句按只读校验
- `allowedOperations` / `deniedOperations`：在能力与只读限制之上进一步求交集/差集。
- 产品没有 `execute` 能力时（StarRocks/Doris/JDBC 等），其参数化 SQL 工具保存和发布时都会拒绝非只读语句与未声明白名单的模板参数。
- 所有入口共享校验：
  - UI 产品选择、连接表单、策略开关、结构浏览；
  - REST `sources`/`tools`/`debug`/`schema`；
  - 管理代理 `get_schema`/`test_tool`；
  - 发布构建与 MCP 运行时工具调用。

## 3. 结构浏览

`GET /api/v1/workspaces/{workspace}/sources/{name}/schema` 返回统一结构：

```json
{
  "source": "db",
  "productId": "mysql",
  "protocol": "mysql",
  "model": "sql",
  "supported": true,
  "tables": [{"name": "orders", "type": "table", "columns": [], "indexes": []}],
  "objects": [{"name": "orders", "type": "table", "columns": [], "indexes": []}]
}
```

- SQL 产品：MySQL 协议、PostgreSQL 协议（含 CockroachDB/YugabyteDB）、SQLite、ClickHouse、SQL Server、JDBC。
- 非 SQL：MongoDB 返回集合、索引与索引字段；Redis 返回扫描到的 key 与类型。
- 不支持的产品返回 `supported=false` 与原因，不伪装成功。
- 结构浏览同样受产品能力、策略与调用者权限校验。

## 4. JDBC 可选扩展

- Java 源码：`jdbc-bridge/src/main/java/studio/jdbc/JdbcBridge.java`。
- 一行一 JSON 的 stdio 协议：`open` / `query` / `schema` / `cancel` / `close`。每个 Go `Client` 独占一个 JVM 进程与一个 JDBC 连接，实现租户会话隔离；上下文取消会向桥接发送 `Statement.cancel()` 并回收进程，后续查询自动重启桥接；进程异常退出时在途请求失败并可由下一次请求恢复。
- 驱动来源限制：仅允许加载配置的 `driverDir`（或 `TOOLBOX_JDBC_DRIVER_DIR`）目录内 `.jar`；驱动类名白名单正则校验；URL 必须为 `jdbc:` 前缀，可选 `TOOLBOX_JDBC_ALLOWED_URL_PREFIXES` 限制目标前缀。
- 错误脱敏：Go/Java 两侧屏蔽密码；不向前端暴露驱动内部堆栈。
- 默认部署（`Dockerfile.studio`）不包含 Java，原生 Go 产品全部可用；JDBC 产品会出现在目录中并明确显示不可用原因。启用方式见 `jdbc-driver-guide.md` 与 `Dockerfile.studio-jdbc`。

## 5. 存量升级、迁移与回滚

### 自动迁移

- 新增 Goose 迁移 `migrations/00007_source_product_policy.sql`：
  - `sources.product_id TEXT NOT NULL DEFAULT ''`
  - `sources.policy_json TEXT NOT NULL DEFAULT '{}'`
- 升级后已有行无需回填：
  - `product_id` 为空时回退使用原有 `type`；
  - `policy_json` 为空/`{}` 时按旧行为允许产品支持的全部操作；
  - 原 `type`、`configJson`（密文凭据）、工具配置、端点与部署快照保持不变。
- 回滚：旧版本二进制会忽略新增列（可保留列不回滚 schema），也能继续读取旧类型数据源；若必须回退数据库 schema，可执行 `ALTER TABLE sources DROP COLUMN product_id; ALTER TABLE sources DROP COLUMN policy_json;`（仅在确认无新版本写入后）。部署版本回滚使用 Studio 既有 `/rollback` 能力，发布快照包含策略与产品身份，回滚后会按旧快照重建运行时。
- 旧部署快照没有 `productId`/`policyJson` 字段时按旧类型和空策略解释，不会阻断回滚。

### 原生 YAML 无法表达的信息如何保留

工具原生 YAML 只表达 `type/config/source` 等字段，无法表达 Studio 的产品身份与操作策略。规则如下：

1. 产品身份就是数据源 `type`（稳定标识）；已有原生 YAML 导入后 `productId` 自动取 `type`，默认策略为空。
2. 仅当 `productId != type` 或策略非默认（`readOnly` 或允许/禁止列表非空）时，Studio 导出的 YAML 在 source 文档中附加：
   ```yaml
   studio:
     productId: sqlite
     policy:
       readOnly: true
   ```
3. 导入时 `studio` 块被剥离后交给上游严格解码器；若导入的原生 YAML 没有 `studio` 块且同名数据源已存在，则**保留原行的 `product_id`/`policy_json`**，不会被清空。新数据源缺省 `product_id=type`、`policy_json={}`。
4. 草稿 YAML 编辑路径（`ApplyDraft`）遵循同样的元数据保留规则。

## 6. 构建与部署

```powershell
# 前端（产物位于 web/studio/dist，由 web/embed.go 嵌入 Go 二进制）
Push-Location web
pnpm install --frozen-lockfile
pnpm build

# 后端（Windows 本机建议显式关闭 cgo）
Pop-Location
$env:CGO_ENABLED = '0'
go build -o toolbox.exe .

# 本地启动
./toolbox.exe studio --address 127.0.0.1 --port 8080 --studio-master-key <32+字节密钥>
```

- 可选 JDBC 桥接构建：`jdbc-bridge/build.ps1` 或 `jdbc-bridge/build.sh`，产物 `jdbc-bridge/build/jdbc-bridge.jar`；需要 Java 21+。
- 容器：`Dockerfile.studio` 默认不含 Java；`Dockerfile.studio-jdbc` 内置 JRE 与桥接 JAR，启动时将驱动目录挂载到 `/app/jdbc-drivers`。
- 环境变量：`TOOLBOX_JDBC_JAVA`、`TOOLBOX_JDBC_BRIDGE_JAR` 或 `TOOLBOX_JDBC_BRIDGE_CLASSPATH`、`TOOLBOX_JDBC_DRIVER_DIR`、可选 `TOOLBOX_JDBC_ALLOWED_URL_PREFIXES`。

## 7. 第二轮改造：产品选择器、发行包与操作语义

### 7.1 新建连接产品选择器

- 新建连接采用 DBX 风格平铺页面（`docs/studio/new-connection-picker.md`，截图位于 `docs/studio/screenshots/`），不使用窗口/弹窗容器。
- 目录按 DBX 分类展示（关系型、数仓分析、国产、轻量、文档/缓存/检索、图谱/向量、时序、消息队列、注册与配置等），未内置驱动但需要展示的产品以「未安装」目录项呈现；支持网格/列表切换、搜索中文/英文/别名、键盘导航、返回更换类型、草稿保护、窄屏分类折叠与自适应列数。
- 卡片只显示品牌图标和名称；未安装显示「未安装」，已安装但依赖缺失显示「不可用」及原因；通用 `jdbc` 不再作为新建卡片展示。
- 选择器完全由后端目录 `GET /api/v1/catalog` 驱动；分类计数、安装状态、可用性、别名均来自后端。

### 7.2 产品安装状态与发行包

- 产品目录区分：
  - 产品定义：ID、名称、别名、分类、字段、能力、工具、协议；
  - 当前发行包安装状态：`installed`；
  - 运行环境依赖状态：`available` + `unavailableReason`；
  - 是否可作为新建入口：`selectable`（旧通用 `jdbc` 为 `false` / `legacy=true`）。
- 原生 Go 产品以 `sources.IsRegistered(sourceType)` 判定是否随当前包交付；移除源包自动显示未安装，加入源包自动启用。
- 默认随包清单与未安装清单见 `docs/studio/distribution-manifest.md`。
- 达梦、人大金仓、DB2 为未随包产品：只有部署管理员同时提供 `TOOLBOX_JDBC_DRIVER_DIR` 内对应 JAR 与 `presets.json` / `TOOLBOX_JDBC_PRESETS` 预设后才变为已安装并可用；不提供前端安装/上传/下载入口。
- 后端在创建、连接测试、YAML 导入、发布构建、调试、MCP 调用与管理代理入口统一校验 `installed`/`available`/策略，不仅依赖页面禁用。

### 7.3 JDBC 安全加固（P0/P1）

- `sources.jdbc` 配置不再包含 `java`、`bridgeClasspath`、`driverDir`、`driverJar`；Java/桥接/驱动目录/驱动 JAR/白名单均由部署管理员环境变量控制。
- `internal/studio/jdbc` 在启动 JVM 前完成部署配置、驱动白名单、目标白名单、URL 结构与选项白名单校验；Java 桥接二次校验并拒绝请求中的启动覆盖字段。
- 默认拒绝：未配置驱动白名单或目标白名单、URL 未授权选项均拒绝；目标校验不再只是 URL 前缀匹配，还校验子协议、主机/嵌入目标与驱动 `acceptsURL`。
- 旧 JDBC 记录带旧启动参数时保留，标记 `migrationRequired`；测试/保存/导入/发布/调用被拒绝，管理员显式确认迁移（API `migrateLegacyJdbc: true` / UI「迁移旧配置」）后才更新记录。缺失依赖同样保留记录并阻止执行。
- 已发布 MCP 调用时重新校验产品安装/依赖/策略；吊销白名单可即时阻断调用。
- 详细接入与环境变量见 `docs/studio/jdbc-driver-guide.md`。

### 7.4 操作能力与只读保证分离

- 工具类型使用显式语义表 `ToolPolicy` / `PrebuiltToolPolicy`：未知工具类型返回 `unknown` 并一律拒绝，不再默认按 query 放行。
- 只读保证分为：`guaranteed`（如 MongoDB find）、`sql-verified`（SQL 工具需通过只读 SQL 守卫与模板白名单）、`config-enforced`（MongoDB aggregate 强制 `readOnly=true` 并拒绝 `$out/$merge`）、`unverified`（Neo4j Cypher、Couchbase N1QL、CQL、DQL/ES|QL 等）。
- 受限执行（只读源策略或受限工作空间/Agent 调用者）下，`unverified` 查询工具直接拒绝；MongoDB aggregate 强制只读配置并在静态/运行时拒绝写入阶段；调试、预置工具、Agent、发布构建与 MCP 调用共享同一规则。
- 任务策略下推继续覆盖 PostgreSQL/MySQL/MariaDB/SQLite/JDBC。

### 7.5 YAML 导入一致性与部分写入防护

- 导入统一校验 `productId` 与底层 `type` 映射，冲突显式拒绝并随导入事务回滚，不产生部分写入。
- 无 `studio` 元数据且同名同类型重导：保留原产品身份与策略。
- 无 `studio` 元数据且同名换库（`type` 改变）：重新解析新产品，同时保留原访问限制策略。
- 导出再导入：保留并校验 `studio.productId` 与策略；旧配置回显不丢字段。
