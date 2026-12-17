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

	"github.com/googleapis/mcp-toolbox/internal/tools"
	"github.com/googleapis/mcp-toolbox/internal/util/orderedmap"
	"github.com/googleapis/mcp-toolbox/internal/util/parameters"
)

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

// BuildStructuredResult wraps raw SQL rows in a StructuredToolResult carrying rows,
// inferred column types, and executed SQL metadata (without template statement or UI widgets).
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
	safeArgs := sanitizeArgs(opts.Args, opts.SecureParams)

	safeParams := unwrapNamedParams(opts.Params)
	if safeParams == nil {
		safeParams = []any{}
	}

	executedSQL := strings.TrimSpace(opts.Statement)
	if len(opts.SecureParams) > 0 {
		// Strip bound values and resolved SQL when auth/secure bindings are present.
		safeParams = []any{}
		executedSQL = ""
	} else if executedSQL != "" && len(opts.Params) > 0 {
		executedSQL = formatInlineSQL(opts.Dialect, executedSQL, opts.Params)
	}

	queryMeta := map[string]any{
		"dialect":   opts.Dialect,
		"sql":       executedSQL,
		"params":    safeParams,
		"arguments": safeArgs,
	}
	if opts.ToolName != "" {
		queryMeta["toolName"] = opts.ToolName
	}

	contentItems := make([]any, 0, len(sliceRows)+1)
	contentItems = append(contentItems, sliceRows...)
	contentItems = append(contentItems, map[string]any{
		"__queryMeta__": queryMeta,
		"rowCount":      len(sliceRows),
	})

	return tools.StructuredToolResult{
		Content: contentItems,
		StructuredContent: map[string]any{
			"rows":     sliceRows,
			"rowCount": len(sliceRows),
			"columns":  cols,
			"query":    queryMeta,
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
	pgPlaceholderRe     = regexp.MustCompile(`\$(\d+)\b`)
	sqliteIndexedRe     = regexp.MustCompile(`\?(\d+)\b`)
	mssqlPositionalRe   = regexp.MustCompile(`(?i)@p(\d+)\b`)
	mssqlNamedParamRe   = regexp.MustCompile(`@([A-Za-z_][A-Za-z0-9_]*)\b`)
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

func sanitizeArgs(args map[string]any, secure map[string]bool) map[string]any {
	clean := make(map[string]any, len(args))
	for k, v := range args {
		if secure[k] {
			continue
		}
		clean[k] = v
	}
	return clean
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
