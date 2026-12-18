# 新建连接产品选择器（DBX 风格）

实现位置：`web/studio/src/components/SourcePicker.tsx`、`web/studio/src/pages/ConnectionsPage.tsx`、`web/studio/src/studio.css`。

## 交互规格

- 平铺页面：标题「新建连接」与「返回」位于页面标题栏；选择器直接铺平在页面上，不使用弹窗/窗口容器、遮罩或关闭叉号。
- 工具栏左侧网格/列表视图切换，右侧搜索框。
- 左侧分类：常用、关系型数据库、数仓分析、国产数据库、轻量数据库、文档/缓存/检索、图谱/向量、时序数据库、消息队列、注册与配置、其他、全部；只展示有内容的分类并保留“全部”。分类与计数由后端 `/api/v1/catalog` 返回。
- 右侧网格随页面宽度自适应列数（桌面 1440px 可见 7 列；窄屏折叠分类为横向滚动标签并自适应列数）；列表视图共享同一选择、搜索和安装状态。
- 卡片只显示居中品牌图标与产品名称（优先使用 DBX 品牌图标，缺省回退 Simple Icons / Lucide）；缺少品牌图标时使用清晰的替代图标；未安装/不可用状态弱化显示对应徽标；不显示协议、能力标签，不显示通用 JDBC/JDBCX。
- 默认打开「常用」，展示 14 个默认随包产品：MySQL、MariaDB、PostgreSQL、SQLite、SQL Server、Oracle、Redis、MongoDB、Elasticsearch、ClickHouse、TiDB、OceanBase、StarRocks、Apache Doris。
- 目录同时展示 DBX 风格但当前包未内置驱动的产品（共 106 项目录项），包括消息队列（Kafka、RabbitMQ、RocketMQ、Pulsar、MQTT）、时序数据库（InfluxDB、TDengine、IoTDB、CnosDB、QuestDB、VictoriaMetrics）、图谱/向量（NebulaGraph、Qdrant、Weaviate、ChromaDB、Milvus）、注册与配置（etcd、ZooKeeper、Nacos、Consul）以及更多国产/分析/搜索/轻量产品；这些目录项标记为“未安装”，不进入配置表单。
- 搜索覆盖所有分类，大小写不敏感，支持中文/英文名称与别名（如 `PG`、`MSSQL`、`达梦`、`金仓`）；清空搜索恢复原分类。搜索或切换分类导致已选产品不可见时禁用「下一步」。
- 单击选中，底栏同步显示「已选择 <产品名>」，「下一步」进入既有连接配置表单。
- 返回：页面标题栏「返回」按钮在来自表单的「更换类型」时保留表单草稿；新开连接返回前如有未保存内容会确认；编辑存量连接直接进入配置表单。
- 键盘：卡片与分类可 Tab 聚焦，Enter/Space 触发选中；方向键在卡片间移动焦点。
- 未安装/不可用产品仍显示在对应分类、全部与搜索结果中；点击或键盘激活只显示原因（未安装：`当前版本未包含该驱动，请等待后续版本提供。`），同时清空之前选择并禁用「下一步」，不能进入配置。
