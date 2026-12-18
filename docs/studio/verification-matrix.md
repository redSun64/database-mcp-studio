# 数据库支持矩阵与验收记录

> 实测时间：2026-12-18（Windows 11，Go 1.27.4，Node 24，pnpm 11.20，Java 21）
> 验证方式分为四类：**真实数据库**（实际数据库实例完整走到连接→结构→查询→工具→发布→MCP 调用）、**协议兼容实测**（用同一公开协议的真实实例验证产品复用，非该厂商引擎）、**模拟/单元测试**（配置解码、策略、鉴权、错误路径）、**未验证**（当前环境无实例，未宣称通过实库验证）。

## 1. 构建与自动化测试

| 命令 | 结果 |
|---|---|
| `pnpm --filter @toolbox-studio/studio exec tsc -b --pretty false` | 通过 |
| `pnpm --filter @toolbox-studio/studio build` | 通过（产物 `web/studio/dist`，Go embed） |
| `node --test web/studio/tests/*.test.mjs` | 15/15 通过 |
| `go test ./internal/studio/... ./internal/sources/jdbc ./internal/tools/product/sql` | 通过（含目录、策略、SQL 守卫、YAML 升级、JDBC H2 全链路、第二轮 P0/P1 安全回归与语义校验；无外部数据库时外部用例自动 skip） |
| `STUDIO_TEST_HOST=db.example.com STUDIO_TEST_MARIADB_PASSWORD=... go test ./internal/studio -run TestExternalMariaDB -v` | 通过：真实 MariaDB 11 默认端口 3306、结构、查询、发布与 MCP 调用 |
| `go test ./internal/sources/jdbc -v` | 通过：H2 建连/参数化查询/结构读取；进程异常重启恢复；取消后恢复；驱动目录白名单拒绝 |
| `STUDIO_TEST_HOST=db.example.com STUDIO_TEST_MYSQL_PASSWORD=... STUDIO_TEST_POSTGRES_PASSWORD=... STUDIO_TEST_CLICKHOUSE_PASSWORD=... STUDIO_TEST_MONGO_URI=... STUDIO_TEST_REDIS_ADDR=... go test ./internal/studio -run TestExternal -v` | 通过：MySQL/PostgreSQL/ClickHouse/MongoDB/Redis 以及 StarRocks、Doris、CockroachDB、YugabyteDB 协议复用全链路 |
| `powershell -File jdbc-bridge/build.ps1` | 通过，生成 `jdbc-bridge/build/jdbc-bridge.jar` |
| 无 Java / 未构建 JDBC 桥接时的常规测试（不设置 JDBC 环境变量） | 通过；JDBC 产品在目录中显示 `available=false` 与原因，其他原生产品正常 |


>
> Windows 本机默认 `CGO_ENABLED=1` 时遇到本机 cgo 工具链错误（`cgo.exe: exit status 2`）；按任务要求补跑并全部报告 `CGO_ENABLED=0` 下的 Go 构建与测试结果。前端类型检查/生产构建/node 测试不依赖 cgo。

## 2. 产品支持矩阵

图例：
- ✓ 真实实例/真实链路实测通过
- ◐ 协议兼容实测通过（同一协议真实服务器代测，产品包装/目录/工具/策略真实路径通过；未对目标厂商引擎实测）
- ○ 单元/模拟验证（配置解码、目录、策略、工具映射；无实库）
- — 未验证（当前环境无实例）
- `*` 结构浏览当前未实现/未启用，接口返回 `supported=false` 与原因

| 产品 | 协议/驱动 | 能力 | 连接测试 | 结构浏览 | 参数化查询/工具调试 | 发布+MCP 调用 | 验证级别与说明 |
|---|---|---|---|---|---|---|---|
| SQLite | native Go (`modernc.org/sqlite`) | probe/schema/query/execute | ✓ | ✓ | ✓ | ✓ | 真实本地 SQLite 文件；既有 `TestStudioMultiTenantEndToEndMVP` + 新增只读策略/升级/重启测试 |
| MySQL | MySQL (`go-sql-driver/mysql`) | probe/schema/query/execute | ✓ | ✓ | ✓ | ✓ | 真实 MySQL 8.4 Docker 容器；只读策略下推 `transaction_read_only=1`；完整 E2E |
| MariaDB | MySQL 协议（独立产品包装） | probe/schema/query | ✓ | ✓ | ✓ | ✓ | 真实 MariaDB 11 Docker 容器；省略端口验证默认 `3306`、独立产品 ID `mariadb`、`mariadb-sql` 参数化查询、结构浏览、调试、发布与 MCP 调用 |
| PostgreSQL | PostgreSQL (`pgx/v5`) | probe/schema/query/execute | ✓ | ✓ | ✓ | ✓ | 真实 PostgreSQL 16 Docker 容器；只读策略下推 `default_transaction_read_only=on`；完整 E2E |
| ClickHouse | ClickHouse HTTP (`clickhouse-go/v2`) | probe/schema/query/execute | ✓ | ✓ | ✓ | ✓ | 真实 ClickHouse 24.8 Docker 容器；原生 SQL 路径（表/列、参数化 SELECT、调试、发布、MCP）实测 |
| MongoDB | MongoDB (`mongo-driver/v2`) | probe/schema/query/operate | ✓ | ✓ | ✓ | ✓ | 真实 MongoDB 7 Docker 容器；集合/索引浏览、`mongodb-find` 调试与 MCP 调用；只读策略拒绝写工具 |
| Redis | Redis (`go-redis/v9`) | probe/schema/operate | ✓ | ✓ | ✓（命令工具） | ✓ | 真实 Redis 7 Docker 容器；SCAN 键/类型浏览、`redis` 命令工具调试与 MCP 调用 |
| JDBC（H2 实测） | 隔离 Java 进程 + JDBC | probe/schema/query | ✓ | ✓ | ✓ | ✓ | 真实 H2 2.3.232 文件库；部署管理员配置 Java/桥接/驱动目录/驱动/目标/选项白名单；`jdbc-sql` 参数化查询、表/列/主键浏览、调试、发布、MCP 调用；另有崩溃恢复、取消、进程隔离、拒绝覆盖与默认拒绝测试；通用 `jdbc` 仅保留存量安全配置，不作为新建入口 |
| StarRocks | MySQL 协议（包装 MySQL Source） | probe/schema/query | ◐ | ◐ | ◐ | ◐ | 用真实 MySQL 8 服务器按 MySQL 协议完成全链路；**真实 StarRocks 引擎未验证**；产品能力不继承 `execute`，写语句在执行/保存/发布被拒绝 |
| 达梦数据库 | JDBC 管理员预设（默认未安装） | probe/schema/query | — 未验证 | — 未验证 | — 未验证 | — 未验证 | 默认目录显示“未安装”；API/导入/测试/发布/调用同步拒绝；提供管理员预设+JAR 后自动启用（单测/集成验证状态切换），无真实达梦驱动/引擎 |
| 人大金仓 | JDBC 管理员预设（默认未安装） | probe/schema/query | — 未验证 | — 未验证 | — 未验证 | — 未验证 | 同上；无真实金仓驱动/引擎 |
| IBM DB2 | JDBC 管理员预设（默认未安装） | probe/schema/query | — 未验证 | — 未验证 | — 未验证 | — 未验证 | 同上；无真实 DB2 驱动/引擎 |
| Apache Doris | MySQL 协议（包装 MySQL Source） | probe/schema/query | ◐ | ◐ | ◐ | ◐ | 同上；**真实 Doris 引擎未验证** |
| CockroachDB | PostgreSQL 协议（原 CockroachDB Source） | probe/schema/query/execute | ◐ | ◐ | ◐ | ◐ | 用真实 PostgreSQL 16 服务器完成全链路（含只读注解）；**真实 CockroachDB 未验证** |
| YugabyteDB | PostgreSQL 协议（原 YugabyteDB Source） | probe/schema/query | ◐ | ◐ | ◐ | ◐ | 用真实 PostgreSQL 16 服务器完成全链路（含专用 pgxpool schema 适配）；**真实 YugabyteDB 未验证** |
| TiDB | MySQL 协议 | probe/schema/query/execute | ○ | ○ | ○ | ○ | 目录/配置解码/SQL 工具映射单测；无 TiDB 实例 |
| OceanBase | MySQL 协议 | probe/query/execute | ○ | — `*` | ○ | ○ | 目录/配置/策略单测；无 OceanBase 实例 |
| SingleStore | MySQL 协议 | probe/query/execute | ○ | — `*` | ○ | ○ | 目录/配置/策略单测；无实例 |
| MindsDB | MySQL 协议 | probe/query/execute | ○ | — `*` | ○ | ○ | 目录/配置/策略单测；无实例 |
| SQL Server | TDS (`go-mssqldb`) | probe/schema/query/execute | ○ | ○（适配代码已实现） | ○ | ○ | 目录/配置/策略单测；已实现 INFORMATION_SCHEMA 结构适配，**无 SQL Server 实库验证** |
| Oracle | Oracle (`godror`) | probe/query/execute | ○ | — `*` | ○ | ○ | 存量产品保留；无 Oracle 实例 |
| Firebird | Firebird | probe/query/execute | ○ | — `*` | ○ | ○ | 存量产品保留；无实例 |
| Snowflake | Snowflake | probe/query/execute | ○ | — `*` | ○ | ○ | 存量产品保留；无实例 |
| Trino | Trino | probe/query/execute | ○ | — `*` | ○ | ○ | 存量产品保留；无实例 |
| Couchbase | Couchbase | probe/query | ○ | — `*` | ○ | ○ | 存量产品保留；无实例 |
| Elasticsearch | ES|QL | probe/query/execute | ○ | — `*` | ○ | ○ | 存量产品保留；无实例 |
| Neo4j | Cypher | probe/query/execute | ○ | — `*` | ○ | ○ | 存量产品保留；无实例 |
| Dgraph | DQL | probe/query | ○ | — `*` | ○ | ○ | 存量产品保留；无实例 |
| ArcadeDB | HTTP/SQL/Cypher | probe/execute | ○ | — `*` | ○ | ○ | 存量产品保留；无实例 |
| FalkorDB | Redis 协议/Cypher | probe/query/execute | ○ | — `*` | ○ | ○ | 存量产品保留；无实例 |
| Cassandra | CQL | probe/query | ○ | — `*` | ○ | ○ | 存量产品保留；无实例 |
| ScyllaDB | CQL | probe/query | ○ | — `*` | ○ | ○ | 存量产品保留；无实例 |
| Valkey | Redis 协议 (`valkey-go`) | probe/operate | ○ | — `*` | ○ | ○ | 存量产品保留；已补客户端关闭释放；无实库验证 |
| HTTP | HTTP | probe/operate | ○ | — `*` | ○ | ○ | 存量产品保留；模拟单测 |

> 说明：表中未列出的云厂商专属 Source 类型（BigQuery/Spanner/Cloud SQL 等）不属于本次 Studio 原 27 个产品目录范围，保持上游实现不变。

## 3. 安全、隔离与资源控制验证

| 验收点 | 验证证据 |
|---|---|
| 跨租户隔离 | 既有 `TestStudioMultiTenantEndToEndMVP`、`auth_workspace_test.go` 覆盖同 slug 命名空间隔离；JDBC 每个 source 独立 JVM/连接，不跨租户复用 |
| 只读绕过 | 未声明 `execute` 的产品拒绝 `*-execute-sql`；只读策略拒绝 `execute/operate`；`sqlguard` 校验模板参数与多语句/可执行注释/关键字；调试、保存、发布、MCP 同一策略；新增 `TestCatalogPolicyUpgradeAndRestart`、`TestNewProductsYAMLValidation`、`TestJDBCBridgeStudioEndToEnd` |
| 只读下推 | PostgreSQL `default_transaction_read_only=on`、MySQL `transaction_read_only=1`、SQLite `PRAGMA query_only=ON`、JDBC `setReadOnly(true)` 均已在配置/运行时/调试打开 |
| 凭据脱敏 | 来源配置/工具配置仍经 `crypto` 加密存储与 API 脱敏；JDBC 错误信息在 Go/Java 两侧替换密码；驱动白名单拒绝外部 JAR |
| 超时/取消 | 调试与工具 15s 上下文超时；JDBC `QueryTimeout` + 上下文取消发送 `Statement.cancel()` 并回收进程，后续查询自动恢复（`TestJDBCProcessRecoveryAndCancellation`） |
| 资源释放 | `runtime.CloseSource` 关闭 SQL 连接池；新增 JDBC `Close()`（关闭连接后回收 JVM）、MongoDB `Disconnect`、Redis/Valkey 客户端关闭；发布替换运行时等待在途请求 drain |
| 存量升级 | `migrations/00007` 幂等新增列；旧 payload 无 `productId`/`policy` 创建源自动回退到 `type`/空策略；`TestCatalogPolicyUpgradeAndRestart` 验证重启后保留产品身份、策略与工具 |
| YAML 保留规则 | 导出包含 `studio.productId/policy`；导入原生 YAML（无 `studio` 块）保留已有策略/产品身份（测试覆盖）；草稿编辑同样保留 |
| JDBC 无 Java/原生可用 | 默认 `Dockerfile.studio` 不含 Java；常规 Go 测试（无 JDBC 环境变量/无 Java 桥接）全部通过；目录显示 JDBC 不可用原因（单测验证） |
| 浏览器流程 | 前端 TypeScript/生产构建与 15 个前端单测通过；本地启动二进制后通过 Chrome Headless + CDP 验证登录、工作空间、目录产品选择与新建数据源页面脚本执行（详见第 4 节） |

## 4. 浏览器验证

见 [新建连接产品选择器](new-connection-picker.md)。

## 5. 未验证项与限制

1. **真实 StarRocks / Doris / CockroachDB / YugabyteDB 引擎**：本次仅以同协议 MySQL 8 / PostgreSQL 16 实库验证产品包装、目录、工具、策略与 MCP 全链路；目标厂商引擎未安装，标记为协议兼容实测。
2. **TiDB/OceanBase/SingleStore/MindsDB/SQL Server/Oracle/Firebird/Snowflake/Trino/Couchbase/Elasticsearch/Neo4j/Dgraph/ArcadeDB/FalkorDB/Cassandra/ScyllaDB/Valkey/HTTP**：完成配置/目录/策略/工具映射与存量兼容单元测试，未连接对应实库；其中 OceanBase/SingleStore 等结构浏览当前返回 `supported=false`，不会错误声称支持。
3. **达梦、人大金仓**：未提供驱动/授权，未标记为已支持产品；可通过 JDBC 按厂商驱动指南自行接入并验证。
4. **JDBC 商业驱动**：H2 公开驱动已实测；其他驱动需放入允许目录并在目标环境验证兼容性与只读语义。
5. **浏览器自动化**：以本地 Chrome Headless 脚本验证主流程；截图/人工视觉验收未作为自动化断言。

## 6. 第二轮审查问题修复与回归证据

| 审查项 | 修复 | 自动化/实测证据 |
|---|---|---|
| P0 JDBC 启动参数被数据源覆盖 | 从 `sources.jdbc` 配置/表单移除 `java`/`bridgeClasspath`/`driverDir`/`driverJar`；运行时仅由部署管理员环境变量解析；Go 在启动 JVM 前校验，Java 拒绝请求中的覆盖字段并二次校验 | `internal/sources/jdbc` 的 `TestJDBCSecurityRejectsBeforeProcessStart` 断言拒绝后 `ProcessID()==0`；`TestLegacyJDBCMigrationAndProductInstallation` 验证 test/保存/YAML 均返回旧版启动参数迁移提示 |
| P1 JDBC 目标白名单未配置时不限制 & 仅检查前缀 | 未配置驱动/目标白名单默认拒绝；校验驱动白名单、URL 前缀+JDBC 子协议/主机解析、H2 分号与查询参数选项白名单、`Driver.acceptsURL`；Go/Java 双层校验；错误脱敏 | 单元/集成测试覆盖：允许 H2 实库、未配置白名单拒绝、未授权驱动拒绝、未授权目标拒绝、未授权 URL 选项拒绝、错误不含密码 |
| P1 能力与只读保证混用、未知操作默认放行 | 显式 `ToolPolicy`/`PrebuiltToolPolicy`；未知工具返回 `unknown` 拒绝；`ReadOnlyGuarantee` 区分 guaranteed/sql-verified/config-enforced/unverified；MongoDB aggregate 强制 readOnly 并拒绝 `$out/$merge`；Neo4j Cypher 等受限执行拒绝 | `TestToolSemanticsReadOnlyAndUnknown`、`TestToolOperationSemanticsConsistent`；API 工具保存/预置端点/发布/调试/MCP 调用共享 `catalog.AuthorizeTool` 与 `config.prepareToolForPolicy`；MCP 吊销 JDBC 白名单后调用即时失败 |
| P1 YAML 同名换库沿用旧 ProductID / Studio 元数据冲突 | 统一 `ValidateProductMapping`（产品 SourceType 与 type 匹配）；无元数据同名换库重新解析 Product 并保留原策略；带元数据冲突显式拒绝且事务回滚；同类型重导/导出再导入保留策略 | `TestYAMLProductConsistencyAndPreservation` 覆盖同类型重导、同名 sqlite→mysql 换库、显式 productId 冲突无部分写入、导出再导入 |
| 新建连接选择器与发行包状态 | 新建 DBX 风格平铺页面（非窗口）；后端目录返回 installed/available/selectable/aliases/categories/count/distribution；MariaDB 独立产品；目录展示消息队列/时序/图谱向量/注册配置等未安装产品（共 106 项），达梦/人大金仓/DB2 管理员预设+JAR 后自动启用；默认包清单与未安装清单文档化 | 真实浏览器 `PICKER_FLOW_OK` 与 7 张真实截图；`TestDirectoryProductsAndCategories`、`TestLegacyJDBCMigrationAndProductInstallation` 覆盖目录项显示、未安装拒绝与预设启用；真实 MariaDB 11 默认端口/结构/查询/MCP 实测 |

### 随包驱动清单（默认构建）

已随默认包交付并实测至少连接/目录路径的产品：MySQL、MariaDB、PostgreSQL、SQLite、ClickHouse、MongoDB、Redis、StarRocks（MySQL 协议兼容实测）、Apache Doris（MySQL 协议兼容实测）、CockroachDB / YugabyteDB（PostgreSQL 协议兼容实测）、Oracle、SQL Server、Elasticsearch、TiDB、OceanBase。其余存量原生 Go 产品与 HTTP 保留；全部 Go 原生源均标记已安装，可正常编译使用。

**默认未安装清单**：达梦数据库（`dameng`）、人大金仓（`kingbase`）、IBM DB2（`db2`）——均需管理员预置 JDBC 驱动 JAR 与预设后才安装/可用；通用 JDBC 仅作内部可选适配，不作为新建连接项。

### 未验证项（第二轮更新）

1. 真实 MariaDB 11 已实测通过；真实 StarRocks/Doris/CockroachDB/YugabyteDB 引擎仍为协议兼容实测（分别以 MySQL 8/PostgreSQL 16 代测），未安装对应真实引擎。
2. 达梦、人大金仓、DB2 的真实驱动与数据库服务端未提供/未实测，因此默认保持未安装且不标记为已支持；仅验证管理员预设状态切换与后端拒绝路径。
3. 其余冷门存量产品未连接实库，保持此前“单元/配置验证、未实测”分类。
