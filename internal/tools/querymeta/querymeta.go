// Copyright 2026 Google LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package querymeta

import (
	"database/sql"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/googleapis/mcp-toolbox/internal/studio/sqlguard"
	"github.com/googleapis/mcp-toolbox/internal/tools"
	"github.com/googleapis/mcp-toolbox/internal/util/orderedmap"
	"github.com/googleapis/mcp-toolbox/internal/util/parameters"
)

const (
	// MaxChartRows is the hard cap on rows returned by render_sql_chart.
	MaxChartRows = 500
	// MaxPieSlices is the hard cap on pie slices returned by render_sql_chart.
	MaxPieSlices = 30
)

var allowedChartTypes = map[string]bool{
	"metric": true,
	"bar":    true,
	"line":   true,
	"pie":    true,
	"table":  true,
}

// ChartParameters returns explicit chart mapping parameters appended to SQL execute tools.
func ChartParameters() parameters.Parameters {
	return parameters.Parameters{
		parameters.NewStringParameter(
			"chart_type",
			"必填：明确指定单组件类型（metric 指标卡 / bar 柱状图 / line 折线图 / pie 饼图 / table 表格），禁止自动推断",
			parameters.WithStringAllowedValues([]any{"metric", "bar", "line", "pie", "table"}),
		),
		parameters.NewStringParameter(
			"title",
			"必填：图表或指标卡的简洁标题",
		),
		parameters.NewStringParameter(
			"x_field",
			"X 轴或分类维度列名（chart_type 为 bar/line/pie 时必填，且必须精确匹配 SQL 结果列名；metric/table 时可留空）",
			parameters.WithStringDefault(""),
		),
		parameters.NewArrayParameter(
			"y_fields",
			"Y 轴或数值指标列名数组（chart_type 为 metric/bar/line/pie 时必填，且每项必须精确匹配 SQL 结果列名；table 时可留空）",
			parameters.NewStringParameter("field", "列名"),
			parameters.WithArrayDefault([]any{}),
		),
		parameters.NewStringParameter(
			"unit",
			"可选：简短单位字符串（如 单、%、元）",
			parameters.WithStringDefault(""),
		),
	}
}

// ValidateChartParams verifies explicit chart_type, title and required x/y field mapping.
func ValidateChartParams(args map[string]any) error {
	chartType := strings.ToLower(stringArg(args["chart_type"]))
	if !allowedChartTypes[chartType] {
		return fmt.Errorf("chart_type is required and must be one of metric, bar, line, pie, table (got %q)", chartType)
	}
	if stringArg(args["title"]) == "" {
		return fmt.Errorf("title is required for chart rendering")
	}
	xField := stringArg(args["x_field"])
	yFields := stringSliceArg(args["y_fields"])
	switch chartType {
	case "bar", "line", "pie":
		if xField == "" {
			return fmt.Errorf("chart_type=%q requires explicit non-empty x_field matching a SQL result column", chartType)
		}
		if len(yFields) == 0 {
			return fmt.Errorf("chart_type=%q requires explicit non-empty y_fields matching SQL result column(s)", chartType)
		}
	case "metric":
		if len(yFields) == 0 {
			return fmt.Errorf("chart_type=\"metric\" requires explicit non-empty y_fields matching SQL result column(s)")
		}
	}
	return nil
}

// ValidateReadOnlyChartSQL applies the shared read-only SQL guard before chart SQL execution.
func ValidateReadOnlyChartSQL(dialect, sqlText string) error {
	return sqlguard.ValidateReadOnlySQL(dialect, sqlText)
}

// ColumnMeta describes the inferred basic schema of a result column.
type ColumnMeta struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

// Options configures how StructuredToolResult metadata is assembled for a SQL tool execution.
type Options struct {
	ToolName     string
	Dialect      string
	Statement    string
	Params       []any
	Args         map[string]any
	SecureParams map[string]bool
	Rows         any
}

// SecureParamNames returns the set of parameters backed by sensitive/auth claim bindings.
func SecureParamNames(groups ...parameters.Parameters) map[string]bool {
	out := make(map[string]bool)
	for _, g := range groups {
		for _, p := range g {
			if m := p.Manifest(); len(m.AuthServices) > 0 {
				out[p.GetName()] = true
			}
		}
	}
	return out
}

// BuildExplicitChartResult validates explicit chart parameters and result columns,
// enforces result caps, and attaches the widget mapping to structuredContent.
func BuildExplicitChartResult(opts Options) (tools.StructuredToolResult, error) {
	if err := ValidateChartParams(opts.Args); err != nil {
		return tools.StructuredToolResult{}, err
	}
	res := BuildStructuredResult(opts)
	sliceRows, _ := res.StructuredContent["rows"].([]any)
	if len(sliceRows) > MaxChartRows {
		return tools.StructuredToolResult{}, fmt.Errorf("render_sql_chart supports at most %d rows (got %d); add LIMIT or aggregate in SQL", MaxChartRows, len(sliceRows))
	}
	chartType := strings.ToLower(stringArg(opts.Args["chart_type"]))
	if chartType == "pie" && len(sliceRows) > MaxPieSlices {
		return tools.StructuredToolResult{}, fmt.Errorf("pie chart supports at most %d slices (got %d); aggregate or use LIMIT in SQL", MaxPieSlices, len(sliceRows))
	}
	cols, _ := res.StructuredContent["columns"].([]ColumnMeta)
	if len(sliceRows) > 0 {
		colSet := make(map[string]bool, len(cols))
		colNames := make([]string, 0, len(cols))
		for _, c := range cols {
			colSet[c.Name] = true
			colNames = append(colNames, c.Name)
		}
		if xField := stringArg(opts.Args["x_field"]); xField != "" && !colSet[xField] {
			return tools.StructuredToolResult{}, fmt.Errorf("x_field %q not found in SQL result columns %v", xField, colNames)
		}
		for _, yField := range stringSliceArg(opts.Args["y_fields"]) {
			if !colSet[yField] {
				return tools.StructuredToolResult{}, fmt.Errorf("y_fields entry %q not found in SQL result columns %v", yField, colNames)
			}
		}
	}

	yFields := stringSliceArg(opts.Args["y_fields"])
	if yFields == nil {
		yFields = []string{}
	}
	widget := map[string]any{
		"type":    chartType,
		"title":   stringArg(opts.Args["title"]),
		"xField":  stringArg(opts.Args["x_field"]),
		"yFields": yFields,
	}
	if unit := stringArg(opts.Args["unit"]); unit != "" {
		widget["unit"] = unit
	}
	res.StructuredContent["widget"] = widget
	return res, nil
}

// BuildStructuredResult wraps raw SQL rows in a StructuredToolResult carrying rows,
// inferred column types, and minimal executed SQL metadata.
func BuildStructuredResult(opts Options) tools.StructuredToolResult {
	sliceRows, ok := opts.Rows.([]any)
	if !ok {
		if opts.Rows == nil {
			sliceRows = []any{}
		} else {
			sliceRows = []any{opts.Rows}
		}
	}

	cols := inferColumns(sliceRows)
	safeParams := unwrapNamedParams(opts.Params)
	if safeParams == nil {
		safeParams = []any{}
	}

	executedSQL := strings.TrimSpace(opts.Statement)
	if len(opts.SecureParams) > 0 {
		// Strip resolved SQL and all bound parameter values when secure bindings are present.
		safeParams = []any{}
		executedSQL = ""
	} else if executedSQL != "" && len(opts.Params) > 0 {
		executedSQL = formatInlineSQL(opts.Dialect, executedSQL, opts.Params)
	}

	queryMeta := map[string]any{
		"dialect": opts.Dialect,
		"sql":     executedSQL,
	}
	if len(opts.SecureParams) == 0 && len(safeParams) > 0 {
		queryMeta["params"] = safeParams
	}

	contentItems := make([]any, 0, len(sliceRows)+1)
	contentItems = append(contentItems, sliceRows...)
	if executedSQL != "" {
		contentItems = append(contentItems, map[string]any{
			"sql":      executedSQL,
			"rowCount": len(sliceRows),
		})
	}

	return tools.StructuredToolResult{
		Content: contentItems,
		StructuredContent: map[string]any{
			"rows":    sliceRows,
			"columns": cols,
			"query":   queryMeta,
		},
	}
}

func unwrapNamedParams(params []any) []any {
	if len(params) == 0 {
		return nil
	}
	out := make([]any, len(params))
	for i, p := range params {
		if named, ok := p.(sql.NamedArg); ok {
			out[i] = named.Value
		} else {
			out[i] = p
		}
	}
	return out
}

var (
	pgPlaceholderRe   = regexp.MustCompile(`\$(\d+)\b`)
	sqliteIndexedRe   = regexp.MustCompile(`\?(\d+)\b`)
	mssqlPositionalRe = regexp.MustCompile(`(?i)@p(\d+)\b`)
	mssqlNamedParamRe = regexp.MustCompile(`@([A-Za-z_][A-Za-z0-9_]*)\b`)
)

func formatInlineSQL(dialect, sqlText string, params []any) string {
	switch dialect {
	case "postgres":
		return pgPlaceholderRe.ReplaceAllStringFunc(sqlText, func(match string) string {
			idx, err := strconv.Atoi(match[1:])
			if err != nil || idx < 1 || idx > len(params) {
				return match
			}
			return formatSQLLiteral(params[idx-1])
		})
	case "sqlite":
		if sqliteIndexedRe.MatchString(sqlText) {
			return sqliteIndexedRe.ReplaceAllStringFunc(sqlText, func(match string) string {
				idx, err := strconv.Atoi(match[1:])
				if err != nil || idx < 1 || idx > len(params) {
					return match
				}
				return formatSQLLiteral(params[idx-1])
			})
		}
		return replaceQuestionMarks(sqlText, params)
	case "mssql":
		namedValues := map[string]any{}
		for _, p := range params {
			if named, ok := p.(sql.NamedArg); ok && named.Name != "" {
				namedValues[named.Name] = named.Value
			}
		}
		out := mssqlPositionalRe.ReplaceAllStringFunc(sqlText, func(match string) string {
			idx, err := strconv.Atoi(match[2:])
			if err != nil || idx < 1 || idx > len(params) {
				return match
			}
			val := params[idx-1]
			if named, ok := val.(sql.NamedArg); ok {
				val = named.Value
			}
			return formatSQLLiteral(val)
		})
		if len(namedValues) > 0 {
			out = mssqlNamedParamRe.ReplaceAllStringFunc(out, func(match string) string {
				if val, ok := namedValues[match[1:]]; ok {
					return formatSQLLiteral(val)
				}
				return match
			})
		}
		return out
	default:
		return replaceQuestionMarks(sqlText, params)
	}
}

func replaceQuestionMarks(sqlText string, params []any) string {
	// Count '?' placeholders naively only when matching param count cleanly.
	if strings.Count(sqlText, "?") != len(params) {
		return sqlText
	}
	idx := 0
	var b strings.Builder
	b.Grow(len(sqlText) + len(params)*8)
	for i := 0; i < len(sqlText); i++ {
		if sqlText[i] == '?' && idx < len(params) {
			b.WriteString(formatSQLLiteral(params[idx]))
			idx++
			continue
		}
		b.WriteByte(sqlText[i])
	}
	return b.String()
}

func formatSQLLiteral(v any) string {
	if v == nil {
		return "NULL"
	}
	switch val := v.(type) {
	case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64, float32, float64, bool:
		return fmt.Sprint(val)
	default:
		escaped := strings.NewReplacer("\\", "\\\\", "'", "''").Replace(fmt.Sprint(val))
		return "'" + escaped + "'"
	}
}

func inferColumns(rows []any) []ColumnMeta {
	if len(rows) == 0 {
		return []ColumnMeta{}
	}

	var order []string
	seen := make(map[string]bool)
	colTypes := make(map[string]string)

	for _, raw := range rows {
		switch row := raw.(type) {
		case orderedmap.Row:
			for _, col := range row.Columns {
				if !seen[col.Name] {
					seen[col.Name] = true
					order = append(order, col.Name)
				}
				if colTypes[col.Name] == "" && col.Value != nil {
					colTypes[col.Name] = classifyValue(col.Value)
				}
			}
		case *orderedmap.Row:
			if row == nil {
				continue
			}
			for _, col := range row.Columns {
				if !seen[col.Name] {
					seen[col.Name] = true
					order = append(order, col.Name)
				}
				if colTypes[col.Name] == "" && col.Value != nil {
					colTypes[col.Name] = classifyValue(col.Value)
				}
			}
		case map[string]any:
			for k, v := range row {
				if !seen[k] {
					seen[k] = true
					order = append(order, k)
				}
				if colTypes[k] == "" && v != nil {
					colTypes[k] = classifyValue(v)
				}
			}
		}
	}

	cols := make([]ColumnMeta, 0, len(order))
	for _, name := range order {
		typ := colTypes[name]
		if typ == "" {
			typ = "string"
		}
		cols = append(cols, ColumnMeta{
			Name: name,
			Type: typ,
		})
	}
	return cols
}

func classifyValue(v any) string {
	switch val := v.(type) {
	case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64, float32, float64:
		return "number"
	case bool:
		return "boolean"
	case time.Time:
		return "date"
	case string:
		if looksLikeNumericString(val) {
			return "number"
		}
		return "string"
	default:
		return "string"
	}
}

func looksLikeNumericString(val string) bool {
	s := strings.TrimSpace(val)
	if s == "" {
		return false
	}
	if len(s) > 1 && s[0] == '0' && s[1] >= '0' && s[1] <= '9' {
		return false
	}
	f, err := strconv.ParseFloat(s, 64)
	return err == nil && !math.IsNaN(f) && !math.IsInf(f, 0)
}

func stringArg(v any) string {
	if s, ok := v.(string); ok {
		return strings.TrimSpace(s)
	}
	return ""
}

func stringSliceArg(v any) []string {
	var out []string
	seen := make(map[string]bool)
	add := func(raw string) {
		s := strings.TrimSpace(raw)
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	switch items := v.(type) {
	case []string:
		for _, s := range items {
			add(s)
		}
	case []any:
		for _, item := range items {
			if s, ok := item.(string); ok {
				add(s)
			}
		}
	case string:
		for _, part := range strings.Split(items, ",") {
			add(part)
		}
	}
	return out
}
