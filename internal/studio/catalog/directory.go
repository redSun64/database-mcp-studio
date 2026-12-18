package catalog

// directoryProducts defines products that are shown in the Studio product
// directory (matching the DBX-style catalog) even though this build does not
// bundle their source adapters or drivers. They are always reported as not
// installed and cannot be selected to create a connection; once a future build
// registers the matching source type, refreshProductStatus will mark the entry
// installed automatically.
func directoryProducts() []Product {
	const missing = "当前版本未内置该产品驱动，仅作目录展示。"
	product := func(id, label, category, protocol, dialect, model string, categories []string, description string) Product {
		if description == "" {
			description = label + " 数据源（" + missing + "）"
		}
		return Product{
			ID:          id,
			Label:       label,
			Category:    category,
			Categories:  categories,
			Protocol:    protocol,
			Dialect:     dialect,
			Driver:      "not-bundled",
			Model:       model,
			Description: description,
		}
	}

	return []Product{
		// Relational / SQL
		product("informix", "Informix", "relational", "informix", "sql", "sql", []string{"relational"}, "IBM Informix 关系型数据库（当前版本未内置驱动）"),
		product("iris", "InterSystems IRIS", "relational", "iris", "sql", "sql", []string{"relational"}, "InterSystems IRIS 多模型数据库（当前版本未内置驱动）"),
		product("dolt", "Dolt", "relational", "mysql", "mysql", "sql", []string{"relational"}, "Dolt 版本化 SQL 数据库（当前版本未内置驱动）"),
		product("spanner", "Cloud Spanner", "relational", "spanner", "sql", "sql", []string{"relational"}, "Google Cloud Spanner（当前版本未内置驱动）"),
		product("phoenix", "Apache Phoenix", "relational", "phoenix", "sql", "sql", []string{"relational", "analytics"}, "Apache Phoenix HBase SQL 层（当前版本未内置驱动）"),

		// Domestic
		product("gaussdb", "GaussDB", "domestic", "postgres", "postgres", "sql", []string{"relational", "domestic"}, "华为 GaussDB（当前版本未内置驱动）"),
		product("opengauss", "openGauss", "domestic", "postgres", "postgres", "sql", []string{"relational", "domestic"}, "openGauss 开源关系型数据库（当前版本未内置驱动）"),
		product("opentenbase", "openTenBase", "domestic", "postgres", "postgres", "sql", []string{"relational", "domestic"}, "openTenBase 分布式数据库（当前版本未内置驱动）"),
		product("gbase", "GBase", "domestic", "mysql", "mysql", "sql", []string{"relational", "domestic"}, "南大通用 GBase 数据库（当前版本未内置驱动）"),
		product("goldendb", "GoldenDB", "domestic", "mysql", "mysql", "sql", []string{"relational", "domestic"}, "中兴 GoldenDB 分布式数据库（当前版本未内置驱动）"),
		product("highgo", "HighGo", "domestic", "postgres", "postgres", "sql", []string{"relational", "domestic"}, "瀚高 HighGo 数据库（当前版本未内置驱动）"),
		product("oscar", "OSCAR", "domestic", "postgres", "postgres", "sql", []string{"relational", "domestic"}, "神通 OSCAR 数据库（当前版本未内置驱动）"),
		product("polardb", "PolarDB", "domestic", "mysql", "mysql", "sql", []string{"relational", "domestic"}, "阿里云 PolarDB（当前版本未内置驱动）"),
		product("tdsql", "TDSQL", "domestic", "mysql", "mysql", "sql", []string{"relational", "domestic"}, "腾讯云 TDSQL（当前版本未内置驱动）"),
		product("vastbase", "Vastbase", "domestic", "postgres", "postgres", "sql", []string{"relational", "domestic"}, "海量数据 Vastbase（当前版本未内置驱动）"),
		product("xugu", "Xugu", "domestic", "xugu", "sql", "sql", []string{"relational", "domestic"}, "虚谷 Xugu 数据库（当前版本未内置驱动）"),
		product("yashandb", "YashanDB", "domestic", "yashandb", "sql", "sql", []string{"relational", "domestic"}, "崖山 YashanDB（当前版本未内置驱动）"),
		product("uxdb", "UXDB", "domestic", "postgres", "postgres", "sql", []string{"relational", "domestic"}, "优炫 UXDB 数据库（当前版本未内置驱动）"),
		product("sundb", "SundDB", "domestic", "sundb", "sql", "sql", []string{"relational", "domestic"}, "SundDB 分布式数据库（当前版本未内置驱动）"),
		product("transwarp", "Transwarp Inceptor", "domestic", "hive", "sql", "sql", []string{"analytics", "domestic"}, "星环 Transwarp Inceptor（当前版本未内置驱动）"),
		product("kwdb", "KWDB", "domestic", "postgres", "postgres", "sql", []string{"relational", "domestic"}, "KWDB 多模数据库（当前版本未内置驱动）"),
		product("cloudberry", "Cloudberry", "domestic", "postgres", "postgres", "sql", []string{"relational", "domestic"}, "Cloudberry 数据库（当前版本未内置驱动）"),
		product("greatsql", "GreatSQL", "domestic", "mysql", "mysql", "sql", []string{"relational", "domestic"}, "GreatSQL MySQL 分支（当前版本未内置驱动）"),
		product("selectdb", "SelectDB", "domestic", "mysql", "mysql", "sql", []string{"analytics", "domestic"}, "SelectDB 分析型数据库（当前版本未内置驱动）"),

		// Lightweight / embedded
		product("duckdb", "DuckDB", "lightweight", "duckdb", "sql", "sql", []string{"lightweight"}, "DuckDB 嵌入式分析数据库（当前版本未内置驱动）"),
		product("h2", "H2", "lightweight", "h2", "sql", "sql", []string{"lightweight", "relational"}, "H2 嵌入式数据库（当前版本未内置驱动）"),
		product("access", "Microsoft Access", "lightweight", "access", "sql", "sql", []string{"lightweight"}, "Microsoft Access 数据库（当前版本未内置驱动）"),
		product("rqlite", "rqlite", "lightweight", "rqlite", "sql", "sql", []string{"lightweight"}, "rqlite SQLite 分布式版本（当前版本未内置驱动）"),
		product("turso", "Turso", "lightweight", "turso", "sql", "sql", []string{"lightweight"}, "Turso 边缘 SQLite 数据库（当前版本未内置驱动）"),
		product("cloudflare-d1", "Cloudflare D1", "lightweight", "cloudflare-d1", "sql", "sql", []string{"lightweight"}, "Cloudflare D1 数据库（当前版本未内置驱动）"),

		// Analytics / warehouse
		product("hive", "Apache Hive", "analytics", "hive", "sql", "sql", []string{"analytics"}, "Apache Hive 数据仓库（当前版本未内置驱动）"),
		product("spark", "Apache Spark", "analytics", "spark", "sql", "sql", []string{"analytics"}, "Apache Spark SQL（当前版本未内置驱动）"),
		product("impala", "Apache Impala", "analytics", "impala", "sql", "sql", []string{"analytics"}, "Apache Impala 分析引擎（当前版本未内置驱动）"),
		product("kyuubi", "Apache Kyuubi", "analytics", "kyuubi", "sql", "sql", []string{"analytics"}, "Apache Kyuubi 分布式 SQL 网关（当前版本未内置驱动）"),
		product("databricks", "Databricks", "analytics", "databricks", "sql", "sql", []string{"analytics"}, "Databricks 数据平台（当前版本未内置驱动）"),
		product("databend", "Databend", "analytics", "databend", "sql", "sql", []string{"analytics"}, "Databend 云原生数仓（当前版本未内置驱动）"),
		product("bigquery", "BigQuery", "analytics", "bigquery", "sql", "sql", []string{"analytics"}, "Google BigQuery（当前版本未内置驱动）"),
		product("redshift", "Amazon Redshift", "analytics", "redshift", "sql", "sql", []string{"analytics"}, "Amazon Redshift 数据仓库（当前版本未内置驱动）"),
		product("saphana", "SAP HANA", "analytics", "saphana", "sql", "sql", []string{"analytics"}, "SAP HANA 内存数据库（当前版本未内置驱动）"),
		product("teradata", "Teradata", "analytics", "teradata", "sql", "sql", []string{"analytics"}, "Teradata 数据仓库（当前版本未内置驱动）"),
		product("vertica", "Vertica", "analytics", "vertica", "sql", "sql", []string{"analytics"}, "Vertica 分析型数据库（当前版本未内置驱动）"),
		product("exasol", "Exasol", "analytics", "exasol", "sql", "sql", []string{"analytics"}, "Exasol 分析型数据库（当前版本未内置驱动）"),
		product("dremio", "Dremio", "analytics", "dremio", "sql", "sql", []string{"analytics"}, "Dremio 数据湖查询引擎（当前版本未内置驱动）"),
		product("presto", "Presto", "analytics", "presto", "sql", "sql", []string{"analytics"}, "Presto 分布式查询引擎（当前版本未内置驱动）"),
		product("kylin", "Apache Kylin", "analytics", "kylin", "sql", "sql", []string{"analytics"}, "Apache Kylin 数据分析引擎（当前版本未内置驱动）"),
		product("ignite", "Apache Ignite", "analytics", "ignite", "sql", "sql", []string{"analytics"}, "Apache Ignite 内存计算平台（当前版本未内置驱动）"),

		// Document / cache / search
		product("meilisearch", "Meilisearch", "document", "meilisearch", "search", "search", []string{"document"}, "Meilisearch 全文搜索（当前版本未内置驱动）"),
		product("solr", "Apache Solr", "document", "solr", "search", "search", []string{"document"}, "Apache Solr 搜索平台（当前版本未内置驱动）"),
		product("couchdb", "CouchDB", "document", "couchdb", "http", "document", []string{"document"}, "Apache CouchDB 文档数据库（当前版本未内置驱动）"),
		product("manticoresearch", "Manticore Search", "document", "manticore", "sql", "search", []string{"document"}, "Manticore Search 搜索引擎（当前版本未内置驱动）"),
		product("easysearch", "Easysearch", "document", "easysearch", "search", "search", []string{"document"}, "Easysearch 搜索平台（当前版本未内置驱动）"),
		product("dynamodb", "Amazon DynamoDB", "document", "dynamodb", "json", "document", []string{"document"}, "Amazon DynamoDB（当前版本未内置驱动）"),
		product("hbase", "Apache HBase", "document", "hbase", "widecolumn", "document", []string{"document"}, "Apache HBase 宽列数据库（当前版本未内置驱动）"),

		// Graph / vector
		product("nebula", "NebulaGraph", "graph", "nebula", "ngql", "graph", []string{"graph"}, "NebulaGraph 分布式图数据库（当前版本未内置驱动）"),
		product("qdrant", "Qdrant", "graph", "qdrant", "vector", "vector", []string{"graph"}, "Qdrant 向量数据库（当前版本未内置驱动）"),
		product("weaviate", "Weaviate", "graph", "weaviate", "vector", "vector", []string{"graph"}, "Weaviate 向量数据库（当前版本未内置驱动）"),
		product("chromadb", "ChromaDB", "graph", "chromadb", "vector", "vector", []string{"graph"}, "ChromaDB 向量数据库（当前版本未内置驱动）"),
		product("milvus", "Milvus", "graph", "milvus", "vector", "vector", []string{"graph"}, "Milvus 向量数据库（当前版本未内置驱动）"),

		// Time series
		product("influxdb", "InfluxDB", "timeseries", "influxdb", "influx", "timeseries", []string{"timeseries"}, "InfluxDB 时序数据库（当前版本未内置驱动）"),
		product("tdengine", "TDengine", "timeseries", "tdengine", "taos", "timeseries", []string{"timeseries"}, "TDengine 时序数据库（当前版本未内置驱动）"),
		product("iotdb", "Apache IoTDB", "timeseries", "iotdb", "iotdb", "timeseries", []string{"timeseries"}, "Apache IoTDB 工业时序数据库（当前版本未内置驱动）"),
		product("cnosdb", "CnosDB", "timeseries", "cnosdb", "sql", "timeseries", []string{"timeseries"}, "CnosDB 时序数据库（当前版本未内置驱动）"),
		product("questdb", "QuestDB", "timeseries", "questdb", "sql", "timeseries", []string{"timeseries"}, "QuestDB 时序数据库（当前版本未内置驱动）"),
		product("victoriametrics", "VictoriaMetrics", "timeseries", "victoriametrics", "promql", "timeseries", []string{"timeseries"}, "VictoriaMetrics 时序数据库（当前版本未内置驱动）"),

		// Message queues
		product("kafka", "Apache Kafka", "mq", "kafka", "kafka", "mq", []string{"mq"}, "Apache Kafka 消息队列（当前版本未内置驱动）"),
		product("rabbitmq", "RabbitMQ", "mq", "rabbitmq", "amqp", "mq", []string{"mq"}, "RabbitMQ 消息队列（当前版本未内置驱动）"),
		product("rocketmq", "Apache RocketMQ", "mq", "rocketmq", "rocketmq", "mq", []string{"mq"}, "Apache RocketMQ 消息队列（当前版本未内置驱动）"),
		product("pulsar", "Apache Pulsar", "mq", "pulsar", "pulsar", "mq", []string{"mq"}, "Apache Pulsar 消息队列（当前版本未内置驱动）"),
		product("mqtt", "MQTT", "mq", "mqtt", "mqtt", "mq", []string{"mq"}, "MQTT 消息代理（当前版本未内置驱动）"),

		// Registry / configuration
		product("etcd", "etcd", "registry_config", "etcd", "http", "registry", []string{"registry_config"}, "etcd 分布式键值存储与配置中心（当前版本未内置驱动）"),
		product("zookeeper", "ZooKeeper", "registry_config", "zookeeper", "binary", "registry", []string{"registry_config"}, "Apache ZooKeeper 协调服务（当前版本未内置驱动）"),
		product("nacos", "Nacos", "registry_config", "nacos", "http", "registry", []string{"registry_config"}, "Nacos 配置与注册中心（当前版本未内置驱动）"),
		product("consul", "Consul", "registry_config", "consul", "http", "registry", []string{"registry_config"}, "Consul 服务发现与配置中心（当前版本未内置驱动）"),
	}
}
