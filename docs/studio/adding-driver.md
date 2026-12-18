# 新增协议驱动指南

目标是新增一种底层数据库协议（不是新增同一协议下的数据库产品）。新增产品请优先看 `adding-product.md`。

## 1. 驱动接口约定

Studio 的驱动适配层围绕上游 `sources.Source` 接口工作，并按产品模型补充能力接口：

- **SQL 协议**：暴露连接池（如 `MySQLPool() *sql.DB`、`PostgresPool() *pgxpool.Pool`、`SQLiteDB() *sql.DB`、`ClickHousePool() *sql.DB`、`MSSQLDB() *sql.DB`、`YugabyteDBPool() *yugabyte/pgxpool.Pool`）和 `RunSQL(ctx, statement, params []any) (any, error)`。
- **文档模型**：`MongoClient() *mongo.Client`，工具通过集合/管道/文档模型操作。
- **键值模型**：`RedisClient() RedisClient` / `ValkeyClient() valkey.Client`。
- **可选 JDBC**：单独 JVM 进程，见 `jdbc-driver-guide.md`。

`internal/studio/router/schema.go` 按能力接口选择结构浏览适配，不按数据库名称分支。新增协议时：

1. 在 `internal/sources/<driver>` 实现 `SourceConfig` 与 `Source`，并在 `init()` 注册 `sources.Register("<type>", ...)`。
2. 实现资源关闭（`Close() error`），确保运行时 retire/发布替换时释放连接池或客户端。
3. 在 `internal/studio/router/schema.go` 中增加协议探测与结构读取函数（返回 `TableSchema`/`ObjectSchema`）。
4. 在 `internal/studio/catalog/products.go` 为新协议下的产品声明 `Protocol`、`Dialect`、`Model`、`Driver`、`Capabilities` 和 `ReadOnlyVerification`。
5. 新协议如果支持执行工具，在 `internal/tools/...` 注册工具；如果协议无法证明只读语义，不要把 `execute` 加入产品能力，并确保受限调用方被拒绝。
   - 每个新工具类型必须在 `internal/studio/catalog/types.go` 的 `ToolPolicy`/`PrebuiltToolPolicy` 显式声明操作能力与只读保证（`guaranteed`/`sql-verified`/`config-enforced`/`unverified`）；未知类型默认拒绝。
   - `config` 不得包含启动程序/类路径/驱动目录/驱动 JAR 等部署管理员控制项。
6. 在 `cmd/internal/imports.go`、`cmd/studio/main.go` 增加 blank import（默认发行包产品应在 `cmd/studio/main.go` 同步注册）。
7. 测试：单元测试覆盖连接/查询/取消/关闭与结构读取；集成测试在临时 Studio 中走「建源 → 测试 → 结构 → 工具 → 调试 → 发布 → MCP 调用」全链路。

## 2. 查询与权限约束

- SQL 工具必须通过驱动参数绑定执行参数值，禁止字符串拼接入 SQL。
- 自由执行工具与参数化查询工具分开声明；只读策略下自由执行被拒绝，参数化查询语句还会受只读 SQL 守卫校验。
- 模板参数在只读策略或无 `execute` 能力产品上需要显式 `allowedValues` 白名单。
- 取消：工具和调试调用携带上下文超时；驱动/NULL 连接需响应 `context.Context` 取消并释放资源。
- 结构浏览返回的列类型、可空、主键与索引信息必须来自数据库元数据，不能执行用户 SQL。

## 3. 现有协议适配示例

| 协议 | 复用产品 | 差异适配位置 |
|---|---|---|
| MySQL | MySQL、TiDB、OceanBase、SingleStore、MindsDB、StarRocks、Doris | `internal/sources/mysql` 及包装源；SQL 工具 `*-sql` / `*-execute-sql` |
| PostgreSQL | PostgreSQL、CockroachDB、YugabyteDB | `internal/sources/postgres`、`cockroachdb`、`yugabytedb`；公共 pg_catalog 查询适配 |
| ClickHouse | ClickHouse | `internal/sources/clickhouse` + `system.tables/system.columns` 适配 |
| SQLite | SQLite | `modernc.org/sqlite` + `PRAGMA table_info/index_list` |
| MongoDB | MongoDB | `mongo-driver/v2` + 集合/索引适配 |
| Redis 协议 | Redis、Valkey、FalkorDB | `internal/sources/redis`（key/type 浏览）及各产品工具 |
| JDBC | JDBC（可选） | `internal/sources/jdbc` + `internal/studio/jdbc` + Java 桥接进程 |
