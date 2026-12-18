# 新增产品指南

目标：新增一个可选数据源产品时，只增加产品定义、必要的差异适配和测试；**不要**修改通用前端页面、REST 路由、发布流程或 MCP 运行时逻辑。

## 场景 A：复用已有协议（推荐，如 StarRocks/Doris 复用 MySQL）

以 `StarRocks` 为例（实际实现见 `internal/sources/starrocks`、`internal/studio/catalog/products.go`、`internal/tools/product/sql`）：

1. **注册协议源类型**：在 `internal/sources/<product>` 实现 `sources.SourceConfig`，可包装已有协议 Source（如 `*mysql.Source`），但覆盖：
   - `SourceType()` 返回产品稳定 ID（即数据库 `sources.type` 与目录产品 ID）；
   - `ToConfig()` 返回本产品配置；
   - 默认值（如 StarRocks/Doris 端口 `9030`）放在 Source 初始化与产品字段默认值中。
2. **加入驱动注册**：在 `cmd/internal/imports.go` 和 `cmd/studio/main.go` 增加 blank import。
3. **补充产品定义**：在 `internal/studio/catalog/products.go` 的 `catalog` 列表增加条目，并在 `productMetadata` 中声明 `Aliases`（中英文/缩写别名）与 `Categories`（可同时属于常用、关系型/国产/轻量等分类）：
   ```go
   {
       ID: "starrocks", Label: "StarRocks", Category: "analytics",
       Protocol: "mysql", Dialect: "mysql", Driver: "go-sql-driver/mysql", Model: "sql",
       Description: "StarRocks 实时分析数据库（复用 MySQL 协议，仅参数化查询）", DefaultPort: "9030",
       Capabilities: []Capability{CapProbe, CapSchema, CapQuery},
       ReadOnlyVerification: true,
       ToolTypes: []string{"starrocks-sql"},
   }
   ```
   同时把 Source Config 加入 `sampleByID`，字段名/默认值/占位符通过 `overrides` 声明。目录会自动驱动 `/catalog`、`/meta/schemas`、前端新建连接选择器（分类/搜索/别名/安装状态）、连接表单和可用性提示。
   - 原生 Go 产品是否“已安装”自动由 `sources.IsRegistered(sourceType)` 判定：裁剪发行包去掉 source 包后前端自动显示未安装，后端创建/测试/导入/发布/调用同步拒绝；加回包后自动启用。
   - 若产品走管理员 JDBC 预设（如 `dameng`/`kingbase`/`db2`），设置 `presetProduct: true` 并在 `presets.json`/`TOOLBOX_JDBC_PRESETS` 提供驱动类与目录内 JAR；默认无预设时为未安装。
4. **声明工具适配**：
   - 若产品采用只读参数化查询，可在 `internal/tools/product/sql` 注册新的 SQL 工具类型（仅 `-sql`）；工具默认注解为 `NewReadOnlyAnnotations`，避免只读源在构建时被抑制。
   - 产品能力**不会**从协议自动继承。StarRocks/Doris 只声明 `probe/schema/query`，因此 `mysql-execute-sql` 等自由执行工具既不会出现在产品工具列表，也会在保存/发布时被拒绝。
5. **补齐差异适配**：如果产品元数据与协议略有差异，扩展 `internal/studio/router/schema.go` 的适配分支或 Source 接口；不要在产品目录、路由、页面里写 `switch productID`。
6. **测试**：
   - 目录/策略单测（`internal/studio/catalog/catalog_test.go`）；
   - YAML 预览/保存/发布策略测试（`internal/studio/multidatasource_integration_test.go`）；
   - 有真实或协议兼容实例时在 `internal/studio/external_datasources_test.go` 增加子测试。

## 场景 B：原生独立驱动

1. 实现 `sources.SourceConfig` + `sources.Source`（至少实现 `RunSQL`/专用查询接口、`IsReadOnly`、`ToConfig`）。
2. 如有连接池/客户端，实现 `Close() error`，`runtime.CloseSource` 会通过 `io.Closer` 统一释放。
3. 在 `internal/studio/catalog/products.go` 注册产品能力、字段、默认值、元数据模型 `model`（`sql/document/keyvalue/graph/search/http/custom`）。
4. 在 `internal/studio/router/schema.go` 添加结构浏览适配（表/集合/键）；不支持的返回明确原因。
5. 按需要实现工具包并在 `internal/tools/...` 注册；工具默认注解与产品能力保持一致。
6. 在 `docs/studio/verification-matrix.md` 更新实测状态，区分真实实例、模拟/协议兼容实例与未验证项。

## 检查清单

- [ ] 产品 ID 唯一且等于 `sources.type`，旧数据 `type` 不被改写
- [ ] 配置字段均有标签、必填/敏感标记，默认端口/默认值与 Source 解码器一致
- [ ] 能力准确（未声明 `execute` 的产品不得保存/发布自由执行工具）
- [ ] 只读策略可下推时已下推，否则至少由发布校验/语句守卫拦截
- [ ] 结构浏览可返回真实模型（表/集合/key）或明确 `supported=false` + 原因
- [ ] 目录接口（含新选择器使用的 categories/aliases/installed/available）与工具编辑、调试、发布、MCP 调用可在不改通用页面/路由的情况下工作
- [ ] 只读保证语义正确：无法证明只读的工具在受限执行中被拒绝（参考 `catalog.ToolPolicy`），未知工具不得默认放行
