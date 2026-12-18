# 发行包驱动清单与升级说明

## 默认随包驱动（推荐默认发行包）

以下产品在当前默认构建中注册并可用（安装指连接驱动已随 Studio 交付，不包含数据库服务端）：

`mysql`、`postgres`、`sqlite`、`mssql`、`oracle`、`mariadb`、`redis`、`mongodb`、`elasticsearch`、`clickhouse`、`tidb`、`oceanbase`、`starrocks`、`doris`

同时保留当前已有的其他原生 Go 产品与 HTTP 能力：
`cockroachdb`、`yugabytedb`、`singlestore`、`snowflake`、`trino`、`mindsdb`、`couchbase`、`neo4j`、`dgraph`、`arcadedb`、`falkordb`、`cassandra`、`scylladb`、`valkey`、`firebird`、`http`。

实际安装状态由后端动态判定（`sources.IsRegistered(sourceType)`）。在裁剪发行包中移除某个 source 包后，对应产品自动显示“未安装”并在创建、测试、导入、发布、调用时被拒绝；把驱动包加回构建后自动启用，无需修改前端。

## 未安装产品（默认发行包）

| 产品 ID | 名称 | 适配路径 | 默认状态 |
|---|---|---|---|
| `dameng` | 达梦数据库 | 管理员 JDBC 预设 + 厂商 JAR | 未安装（`installed=false`） |
| `kingbase` | 人大金仓 KingbaseES | 管理员 JDBC 预设 + 厂商 JAR | 未安装 |
| `db2` | IBM DB2 | 管理员 JDBC 预设 + 厂商 JAR | 未安装 |

- 这三项显示在“关系型数据库 / 国产数据库”分类与“全部”、搜索结果中，弱化显示“未安装”；点击/键盘激活只显示「当前版本未包含该驱动，请等待后续版本提供。」，不能进入配置或误用上一次选择。
- 不提供安装、上传 JAR、手填 JAR 或下载入口；驱动只能由部署管理员通过 `TOOLBOX_JDBC_DRIVER_DIR`、`<driverDir>/presets.json` / `TOOLBOX_JDBC_PRESETS` 与白名单环境变量交付。
- 对真实达梦、人大金仓、DB2 引擎尚未实测，因此默认不标记为可用；完成实库验证后再在发行预设中启用。

### 目录展示型未安装产品（DBX 风格目录）

为了像 DBX 一样展示完整数据库产品版图，目录还包含以下当前版本未内置驱动的目录项（`installed=false / available=false / selectable=true`）：

- 消息队列：`kafka`、`rabbitmq`、`rocketmq`、`pulsar`、`mqtt`
- 时序数据库：`influxdb`、`tdengine`、`iotdb`、`cnosdb`、`questdb`、`victoriametrics`
- 图谱/向量：`nebula`、`qdrant`、`weaviate`、`chromadb`、`milvus`
- 注册与配置：`etcd`、`zookeeper`、`nacos`、`consul`
- 搜索/文档：`meilisearch`、`solr`、`couchdb`、`manticoresearch`、`easysearch`、`dynamodb`、`hbase`
- 国产数据库：`gaussdb`、`opengauss`、`opentenbase`、`gbase`、`goldendb`、`highgo`、`oscar`、`polardb`、`tdsql`、`vastbase`、`xugu`、`yashandb`、`uxdb`、`sundb`、`transwarp`、`kwdb`、`cloudberry`、`greatsql`、`selectdb`
- 数仓分析：`hive`、`spark`、`impala`、`kyuubi`、`databricks`、`databend`、`bigquery`、`redshift`、`saphana`、`teradata`、`vertica`、`exasol`、`dremio`、`presto`、`kylin`、`ignite`
- 关系型/轻量：`informix`、`iris`、`dolt`、`spanner`、`phoenix`、`duckdb`、`h2`、`access`、`rqlite`、`turso`、`cloudflare-d1`

这些目录项只展示品牌图标、名称和「未安装」徽标；点击时给出统一未安装提示并禁用「下一步」。后续 build 注册同名 source 后会自动切换为已安装，无需修改目录或前端。

## 通用 JDBC（内部可选适配）

- `jdbc` 产品不作为新建连接卡片展示（`legacy=true / selectable=false`）。
- 存量 JDBC 配置与工具引用保留：
  - 旧配置若包含 `java`/`bridgeClasspath`/`driverDir`/`driverJar`，记录保留但标记 `migrationRequired`，测试/保存/导入/发布/调用被拒绝，需管理员显式迁移；
  - 已符合新安全规则（无启动参数覆盖、部署已配置白名单/驱动目录/Java）的连接继续可用。

## 随包驱动清单 API

`GET /api/v1/catalog` 返回：

```json
{
  "products": [ { "id": "mysql", "installed": true, "available": true, "selectable": true } ],
  "categories": [],
  "distribution": {
    "bundled": ["mysql", "postgres", "sqlite", "mssql", "oracle", "mariadb", "redis", "mongodb", "elasticsearch", "clickhouse", "tidb", "oceanbase", "starrocks", "doris"],
    "installed": ["..."],
    "uninstalled": ["dameng", "kingbase", "db2"]
  }
}
```

## 升级说明

1. 数据库迁移 `00007_source_product_policy.sql` 自动新增 `product_id`、`policy_json`，旧数据源按 `productId = type`、空策略解释，无需重建数据源或工具。
2. 存量原生 Go 产品保持可用；新默认清单额外包含 MariaDB、StarRocks、Doris 等产品定义。
3. JDBC：
   - 数据源配置中的 `java`、`bridgeClasspath`、`driverDir`、`driverJar` 不再生效且不会被静默删除；管理员需按 `jdbc-driver-guide.md` 配置部署环境并在 Studio 中显式迁移旧连接；
   - 缺失 Java/白名单/驱动目录时不删除记录，只标记不可用并阻止测试、发布和调用；
   - 旧发布快照含旧启动参数时发布会失败并提示迁移，旧在线运行时不受失败发布影响；部署版本回滚仍使用既有快照机制。
4. YAML 导入：
   - 无 `studio` 元数据且同名同类型重导：保留产品身份与策略；
   - 同名换库（`type` 改变）：重新解析新产品并保留原访问限制；
   - 带 `studio.productId` 与 `type` 不一致：显式拒绝且事务回滚，不产生部分写入；
   - 导出再导入：`studio` 元数据中的 `productId` 与策略完整回写。
5. 操作语义：
   - 未知工具类型不再默认按 query 放行；
   - MongoDB 聚合在只读策略/受限调用下强制 `readOnly=true` 并拒绝 `$out`/`$merge`；
   - Neo4j Cypher、Couchbase N1QL、CQL、DQL/ES|QL 等无法证明只读的查询在受限执行中被拒绝；
   - 预置工具、调试、Agent、发布构建与 MCP 运行时使用同一套语义与策略校验。

## 回滚

- 旧版本二进制可忽略新增列继续读取存量类型数据；如需回退 schema，可在确认无新版本写入后删除新增列。
- 默认 `Dockerfile.studio` 不含 Java；可随时回退到无 JDBC 部署，原生产品不受影响。
