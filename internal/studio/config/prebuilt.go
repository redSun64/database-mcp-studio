package config

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	yaml "github.com/goccy/go-yaml"
	"github.com/goccy/go-yaml/parser"
	"github.com/googleapis/mcp-toolbox/internal/prebuiltconfigs"
	"github.com/googleapis/mcp-toolbox/internal/server"
	"github.com/googleapis/mcp-toolbox/internal/tools"
)

// PrebuiltToolBinding binds an upstream prebuilt tool template from a specific source to an Endpoint.
type PrebuiltToolBinding struct {
	SourceName string `json:"sourceName"`
	ToolName   string `json:"toolName"`
	Name       string `json:"name,omitempty"`
}

const (
	// BuiltinChartAppName is the reserved internal resource name for the built-in SQL chart UI.
	BuiltinChartAppName = "studio_sql_chart"
	// BuiltinChartAppURI is the UI resource URI for the built-in SQL chart app.
	BuiltinChartAppURI = "ui://studio/sql-chart"
	// BuiltinChartAssetName is the embedded HTML asset file name.
	BuiltinChartAssetName = "sql-chart.html"
	// RenderSQLChartToolName is the preset chart tool template name.
	RenderSQLChartToolName = "render_sql_chart"
	// ExecuteSQLToolName is the preset dynamic read-only SQL tool template name.
	ExecuteSQLToolName = "execute_sql"
)

// IsReadOnlyPrebuiltSQLTool reports whether a prebuilt tool template enforces runtime read-only SQL validation.
func IsReadOnlyPrebuiltSQLTool(toolName string) bool {
	name := strings.ToLower(strings.TrimSpace(toolName))
	return name == RenderSQLChartToolName || name == ExecuteSQLToolName
}

// EffectiveName returns the MCP tool name exposed by this binding.
func (b PrebuiltToolBinding) EffectiveName() string {
	if strings.TrimSpace(b.Name) != "" {
		return strings.TrimSpace(b.Name)
	}
	return strings.TrimSpace(b.ToolName)
}

// PrebuiltToolDescriptor describes an available upstream prebuilt tool for Studio UI display.
type PrebuiltToolDescriptor struct {
	ToolName    string `json:"toolName"`
	Type        string `json:"type"`
	Label       string `json:"label"`
	Category    string `json:"category"` // schema | query | diagnostics
	Description string `json:"description"`
	ReadOnly    bool   `json:"readOnly"`
}

type prebuiltEntry struct {
	Descriptor PrebuiltToolDescriptor
	RawDoc     map[string]any
}

var prebuiltSourceKeys = []string{"sqlite", "postgres", "mysql", "clickhouse", "mssql"}

var prebuiltUIMeta = map[string]struct {
	Label    string
	Category string
	DescZH   string
	ReadOnly bool
}{
	"list_views": {
		Label:    "查看视图 (list_views)",
		Category: "schema",
		DescZH:   "按 view_name 搜索当前数据库的视图。默认仅返回名称和类型，output_format=detailed 可查看字段和定义。",
		ReadOnly: true,
	},
	"list_tables": {
		Label:    "查看表结构 (list_tables)",
		Category: "schema",
		DescZH:   "列出数据库表、字段、主外键与索引信息，帮助模型理解表结构",
		ReadOnly: true,
	},
	"list_databases": {
		Label:    "列出数据库 (list_databases)",
		Category: "schema",
		DescZH:   "列出当前实例中的所有数据库列表",
		ReadOnly: true,
	},
	"execute_sql": {
		Label:    "执行只读 SQL (execute_sql)",
		Category: "query",
		DescZH:   "允许模型按需编写并执行动态只读 SQL 查询（执行前强制只读校验）",
		ReadOnly: true,
	},
	"render_sql_chart": {
		Label:    "SQL 图表渲染 (render_sql_chart)",
		Category: "query",
		DescZH:   "执行前强制只读 SQL 校验，自动挂载内置单组件 ECharts 视图，并返回精简 SQL 与 widget 供业务侧物化。",
		ReadOnly: true,
	},
	"get_query_plan": {
		Label:    "分析执行计划 (get_query_plan)",
		Category: "diagnostics",
		DescZH:   "返回 SQL 的 EXPLAIN 执行计划而不实际执行，用于定位索引与性能问题",
		ReadOnly: true,
	},
	"list_active_queries": {
		Label:    "查询活跃 SQL (list_active_queries)",
		Category: "diagnostics",
		DescZH:   "列出当前正在运行中的数据库查询与事务等待情况",
		ReadOnly: true,
	},
	"list_locks": {
		Label:    "排查锁等待 (list_locks)",
		Category: "diagnostics",
		DescZH:   "查看活跃进程持有的数据库锁与阻塞关系",
		ReadOnly: true,
	},
	"list_all_locks": {
		Label:    "排查锁等待 (list_all_locks)",
		Category: "diagnostics",
		DescZH:   "按执行耗时列出数据库当前持有的锁记录",
		ReadOnly: true,
	},
	"long_running_transactions": {
		Label:    "长事务诊断 (long_running_transactions)",
		Category: "diagnostics",
		DescZH:   "识别运行时间超过阈值的慢事务进程",
		ReadOnly: true,
	},
	"replication_stats": {
		Label:    "主从复制状态 (replication_stats)",
		Category: "diagnostics",
		DescZH:   "查看副本节点复制状态与发送/写入/重放延迟",
		ReadOnly: true,
	},
	"list_table_stats": {
		Label:    "表读写统计 (list_table_stats)",
		Category: "diagnostics",
		DescZH:   "查看表的磁盘体积、读写行数与时延统计",
		ReadOnly: true,
	},
	"list_tables_missing_unique_indexes": {
		Label:    "缺少唯一索引表检查",
		Category: "diagnostics",
		DescZH:   "排查未定义主键或唯一索引的数据表",
		ReadOnly: true,
	},
	"list_table_fragmentation": {
		Label:    "表空间碎片检查",
		Category: "diagnostics",
		DescZH:   "统计数据表空洞碎片率，辅助优化存储空间",
		ReadOnly: true,
	},
	"show_query_stats": {
		Label:    "SQL 性能统计 (show_query_stats)",
		Category: "diagnostics",
		DescZH:   "汇总高频与慢 SQL 的执行次数、平均耗时及全表扫描情况",
		ReadOnly: true,
	},
	"list_available_extensions": {
		Label:    "可用扩展列表",
		Category: "diagnostics",
		DescZH:   "查看 PostgreSQL 实例支持安装的扩展插件",
		ReadOnly: true,
	},
	"list_installed_extensions": {
		Label:    "已安装扩展列表",
		Category: "diagnostics",
		DescZH:   "列出当前 PostgreSQL 数据库已启用的扩展插件",
		ReadOnly: true,
	},
	"list_autovacuum_configurations": {
		Label:    "Autovacuum 配置检查",
		Category: "diagnostics",
		DescZH:   "查看 PostgreSQL 自动清理相关系统参数",
		ReadOnly: true,
	},
	"list_memory_configurations": {
		Label:    "内存参数配置检查",
		Category: "diagnostics",
		DescZH:   "查看 work_mem、shared_buffers 等关键内存配置",
		ReadOnly: true,
	},
	"list_top_bloated_tables": {
		Label:    "膨胀表排行",
		Category: "diagnostics",
		DescZH:   "列出死元组比例最高的表，定位 Vacuum 优化目标",
		ReadOnly: true,
	},
	"list_replication_slots": {
		Label:    "复制槽状态 (list_replication_slots)",
		Category: "diagnostics",
		DescZH:   "查看 PostgreSQL 复制槽及积压 WAL 大小",
		ReadOnly: true,
	},
	"get_database_object_source_code": {
		Label:    "查看存储过程/视图源码",
		Category: "schema",
		DescZH:   "获取 SQL Server 存储过程、视图、函数与触发器的定义源码",
		ReadOnly: true,
	},
}

func loadPrebuiltEntriesBySourceType() map[string][]prebuiltEntry {
	out := make(map[string][]prebuiltEntry, len(prebuiltSourceKeys))
	for _, sourceType := range prebuiltSourceKeys {
		raw, err := prebuiltconfigs.Get(sourceType)
		if err != nil {
			continue
		}
		file, err := parser.ParseBytes(raw, 0)
		if err != nil {
			continue
		}
		dec := yaml.NewDecoder(bytes.NewReader(raw))
		var entries []prebuiltEntry
		for _, doc := range file.Docs {
			if doc == nil || doc.Body == nil {
				continue
			}
			var item map[string]any
			if err := dec.DecodeFromNodeContext(context.Background(), doc.Body, &item); err != nil {
				continue
			}
			kind, _ := item["kind"].(string)
			if kind != "tool" {
				continue
			}
			name, _ := item["name"].(string)
			toolType, _ := item["type"].(string)
			desc, _ := item["description"].(string)
			if name == "" || toolType == "" {
				continue
			}
			delete(item, "kind")
			delete(item, "source")
			delete(item, "name")

			label := name
			category := "diagnostics"
			descZH := strings.TrimSpace(desc)
			readOnly := toolType != sourceType+"-execute-sql"
			if meta, ok := prebuiltUIMeta[name]; ok {
				label = meta.Label
				category = meta.Category
				descZH = meta.DescZH
				if toolType == "mysql-list-tables" || toolType == "postgres-list-tables" {
					descZH = "默认列出表名与注释。指定 table_names 和 output_format=detailed 可查看字段、约束与索引。"
				}
				if toolType == "postgres-list-views" {
					descZH = "按 schema_name 和 view_name 搜索视图与物化视图。默认仅返回名称和类型，output_format=detailed 可查看字段、所有者和定义。"
				}
				readOnly = meta.ReadOnly
			}
			entries = append(entries, prebuiltEntry{
				Descriptor: PrebuiltToolDescriptor{
					ToolName:    name,
					Type:        toolType,
					Label:       label,
					Category:    category,
					Description: descZH,
					ReadOnly:    readOnly,
				},
				RawDoc: item,
			})
		}
		// Put schema & query tools ahead of diagnostics for clearer UI hierarchy.
		slices.SortStableFunc(entries, func(a, b prebuiltEntry) int {
			return categoryRank(a.Descriptor.Category) - categoryRank(b.Descriptor.Category)
		})
		out[sourceType] = entries
	}
	return out
}

func categoryRank(cat string) int {
	switch cat {
	case "schema":
		return 0
	case "query":
		return 1
	default:
		return 2
	}
}

// BuiltinPrebuiltTools returns the map of sourceType -> prebuilt tool descriptors for UI display.
func BuiltinPrebuiltTools() map[string][]PrebuiltToolDescriptor {
	entries := loadPrebuiltEntriesBySourceType()
	out := make(map[string][]PrebuiltToolDescriptor, len(entries))
	for srcType, list := range entries {
		descs := make([]PrebuiltToolDescriptor, 0, len(list))
		for _, item := range list {
			descs = append(descs, item.Descriptor)
		}
		out[srcType] = descs
	}
	return out
}

// BuildPrebuiltToolConfig materializes an upstream tools.ToolConfig and its raw YAML map
// from an embedded prebuilt tool definition bound to a tenant source.
func BuildPrebuiltToolConfig(
	ctx context.Context,
	sourceType string,
	sourceName string,
	exposedName string,
	toolName string,
) (tools.ToolConfig, map[string]any, error) {
	return buildPrebuiltToolConfig(ctx, sourceType, sourceName, exposedName, toolName, "")
}

func buildPrebuiltToolConfig(
	ctx context.Context,
	sourceType string,
	sourceName string,
	exposedName string,
	toolName string,
	uiResourceName string,
) (tools.ToolConfig, map[string]any, error) {
	entries := loadPrebuiltEntriesBySourceType()[sourceType]
	for _, entry := range entries {
		if entry.Descriptor.ToolName != toolName {
			continue
		}
		raw := cloneAnyMap(entry.RawDoc)
		raw["name"] = exposedName
		raw["source"] = sourceName
		if uiResourceName != "" {
			raw["ui"] = map[string]any{"resource": uiResourceName}
		}
		tc, err := server.UnmarshalYAMLToolConfig(ctx, exposedName, raw)
		if err != nil {
			return nil, nil, fmt.Errorf("validate prebuilt tool %q (%s) on source %q: %w", toolName, exposedName, sourceName, err)
		}
		return tc, raw, nil
	}
	return nil, nil, fmt.Errorf("prebuilt tool %q is not available for source type %q", toolName, sourceType)
}

// DecodePrebuiltBindings parses an Endpoint.PrebuiltToolsJSON field.
func DecodePrebuiltBindings(raw string) ([]PrebuiltToolBinding, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	var out []PrebuiltToolBinding
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil, err
	}
	return out, nil
}

func cloneAnyMap(in map[string]any) map[string]any {
	if in == nil {
		return map[string]any{}
	}
	out := maps.Clone(in)
	return out
}
