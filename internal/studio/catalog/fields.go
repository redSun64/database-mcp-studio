package catalog

import (
	"reflect"
	"slices"
	"strings"

	"github.com/googleapis/mcp-toolbox/internal/studio/crypto"
)

var fieldLabels = map[string]string{
	"host":               "主机地址",
	"port":               "端口",
	"maxOpenConns":       "最大连接数",
	"maxIdleConns":       "最大空闲连接数",
	"maxLifetimeSeconds": "连接最大生命周期（秒）",
	"maxIdleSeconds":     "最大空闲时间（秒）",
	"connectTimeout":     "连接超时（秒）",
	"queryParams":        "连接参数（JSON）",
	"user":               "用户名",
	"username":           "用户名",
	"database":           "数据库",
	"password":           "密码",
	"uri":                "连接 URI",
	"baseUrl":            "基础 URL",
	"timeout":            "超时时间",
	"addresses":          "服务地址",
	"address":            "节点地址",
	"hosts":              "主机列表",
	"connectionString":   "连接字符串",
	"bucket":             "存储桶",
	"scope":              "作用域",
	"keyspace":           "键空间",
	"graph":              "图名称",
	"account":            "账户",
	"warehouse":          "计算仓库",
	"path":               "请求路径",
	"method":             "请求方法",
	"headers":            "请求头",
	"requestBody":        "请求体",
	"commands":           "命令列表",
	"collection":         "集合",
	"filterPayload":      "查询条件",
	"limit":              "返回上限",
	"readOnly":           "只读模式",
	"query":              "查询语句",
	"statement":          "查询语句",
	"parameters":         "输入参数",
	"includeQueryMeta":   "返回查询元数据",
	"includeChartParams": "启用显式图表参数",
	"databasePort":       "端口",
	"queryTimeout":       "查询超时",
	"sqlCommenter":       "SQL 注释",
	"url":                "JDBC 连接 URL",
	"driverClass":        "JDBC 驱动类",
	"driverJar":          "驱动 JAR 路径",
	"driverDir":          "驱动允许目录",
	"maxRows":            "返回行上限",
	"loginTimeoutSeconds": "登录超时（秒）",
	"java":               "Java 可执行文件",
	"bridgeClasspath":    "JDBC 桥接 classpath",
	"protocol":           "协议",
	"secure":             "使用 TLS",
	"encrypt":            "加密方式",
	"clusterEnabled":     "集群模式",
	"tls":                "TLS 配置",
	"authMechanism":      "认证方式",
	"queryTimeoutSec":    "查询超时（秒）",
	"maxRowLimit":        "返回行上限",
	"readOnlyMode":       "只读模式",
	"enableWriteMode":    "允许写入模式",
	"enableTelemetry":    "启用遥测",
	"telemetryVerbose":   "详细遥测",
	"clusterID":          "集群 ID",
	"maxRetries":         "最大重试次数",
	"retryBaseDelay":     "重试间隔",
	"namespace":          "命名空间",
	"tenant":             "租户",
	"serviceName":        "服务名",
	"dataset":            "数据集",
	"project":            "项目",
	"region":             "区域",
	"instance":           "实例",
	"cluster":            "集群",
	"endpoint":           "端点",
	"workgroup":          "工作组",
	"roleArn":            "角色 ARN",
}

func fieldsFromSample(sample any) []Field {
	t := reflect.TypeOf(sample)
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	fields := make([]Field, 0, t.NumField())
	for i := 0; i < t.NumField(); i++ {
		sf := t.Field(i)
		key := strings.Split(sf.Tag.Get("yaml"), ",")[0]
		switch key {
		case "", "-", "name", "type", "source", "useGCPIAM", "tnsAdmin", "useOCI":
			continue
		}
		f := Field{
			Name:     key,
			Title:    fieldLabels[key],
			Required: strings.Contains(sf.Tag.Get("validate"), "required"),
			Secret:   crypto.IsSensitiveKey(key),
		}
		if f.Title == "" {
			f.Title = key
		}
		ft := sf.Type
		if ft.Kind() == reflect.Pointer {
			ft = ft.Elem()
		}
		switch ft.Kind() {
		case reflect.Bool:
			f.Type = "boolean"
		case reflect.String:
			f.Type = "string"
		case reflect.Array, reflect.Slice:
			f.Type = "array"
		case reflect.Map, reflect.Struct, reflect.Interface:
			f.Type = "json"
		default:
			f.Type = "integer"
		}
		fields = append(fields, f)
	}
	return fields
}

func applyFieldOverrides(fields []Field, overrides map[string]func(*Field)) []Field {
	for i := range fields {
		if fn, ok := overrides[fields[i].Name]; ok {
			fn(&fields[i])
		}
	}
	return fields
}

func hasCapability(caps []Capability, c Capability) bool {
	return slices.Contains(caps, c)
}
