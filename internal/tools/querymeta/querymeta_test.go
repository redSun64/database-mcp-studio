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
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/googleapis/mcp-toolbox/internal/util/orderedmap"
)

func TestSecureSQLMetadata(t *testing.T) {
	res := BuildStructuredResult(Options{
		Dialect:      "mysql",
		Statement:    "SELECT * FROM private_tenant WHERE key = ?",
		Params:       []any{"sensitive"},
		Args:         map[string]any{"tenant": "private_tenant", "key": "sensitive"},
		SecureParams: map[string]bool{"tenant": true, "key": true},
	})
	query := res.StructuredContent["query"].(map[string]any)
	if query["sql"] != "" {
		t.Fatalf("secure SQL must be redacted, got %v", query["sql"])
	}
	if _, ok := query["params"]; ok {
		t.Fatal("secure parameters must be omitted")
	}
	for _, forbidden := range []string{"statement", "arguments", "toolName"} {
		if _, has := query[forbidden]; has {
			t.Fatalf("unexpected %q in query metadata: %+v", forbidden, query)
		}
	}
	if _, hasWidget := res.StructuredContent["widget"]; hasWidget {
		t.Fatal("expected widget to be omitted from structuredContent")
	}
	contentSlice := res.Content.([]any)
	if len(contentSlice) != 0 {
		t.Fatalf("redacted SQL must not append query metadata, got %#v", res.Content)
	}
}

func TestBuildStructuredResultSlimMetadata(t *testing.T) {
	var row orderedmap.Row
	row.Add("ticket_count", int64(42))
	row.Add("category", "动火作业")

	res := BuildStructuredResult(Options{
		ToolName:  "count_tickets",
		Dialect:   "mysql",
		Statement: "SELECT COUNT(*) AS ticket_count, category FROM work_ticket WHERE ticket_type = ?",
		Params:    []any{"T2"},
		Args:      map[string]any{"ticket_type": "T2"},
		Rows:      []any{row},
	})

	if _, hasWidget := res.StructuredContent["widget"]; hasWidget {
		t.Fatalf("unexpected widget in structuredContent: %+v", res.StructuredContent)
	}
	if _, hasRowCount := res.StructuredContent["rowCount"]; hasRowCount {
		t.Fatalf("rowCount must not be present in structuredContent: %+v", res.StructuredContent)
	}
	cols := res.StructuredContent["columns"].([]ColumnMeta)
	if len(cols) != 2 || cols[0].Name != "ticket_count" || cols[0].Type != "number" || cols[1].Name != "category" || cols[1].Type != "string" {
		t.Fatalf("unexpected columns: %+v", cols)
	}
	rawCols, _ := json.Marshal(cols)
	if strings.Contains(string(rawCols), "role") {
		t.Fatalf("columns[].role must be removed: %s", rawCols)
	}
	query := res.StructuredContent["query"].(map[string]any)
	if len(query) != 3 || query["dialect"] != "mysql" || query["sql"] != "SELECT COUNT(*) AS ticket_count, category FROM work_ticket WHERE ticket_type = 'T2'" || query["params"] == nil {
		t.Fatalf("unexpected query metadata: %+v", query)
	}
	for _, forbidden := range []string{"statement", "arguments", "toolName"} {
		if _, has := query[forbidden]; has {
			t.Fatalf("unexpected %q in query metadata: %+v", forbidden, query)
		}
	}
	contentSlice, ok := res.Content.([]any)
	if !ok || len(contentSlice) != 2 {
		t.Fatalf("expected row + minimal sql summary in Content, got %#v", res.Content)
	}
	metaItem, ok := contentSlice[1].(map[string]any)
	if !ok || len(metaItem) != 2 || metaItem["sql"] == nil || metaItem["rowCount"] != 1 {
		t.Fatalf("unexpected content metadata entry: %#v", contentSlice[1])
	}
	for _, forbidden := range []string{"__queryMeta__", "widget", "statement", "params", "arguments", "dialect", "toolName"} {
		if _, has := metaItem[forbidden]; has {
			t.Fatalf("content[] metadata must not contain %q: %#v", forbidden, metaItem)
		}
	}
}

func TestMultiDialectInlineSQL(t *testing.T) {
	pg := BuildStructuredResult(Options{
		Dialect:   "postgres",
		Statement: "SELECT * FROM orders WHERE category = $1 AND amount >= $2",
		Params:    []any{"Books", 10},
	})
	if got := pg.StructuredContent["query"].(map[string]any)["sql"]; got != "SELECT * FROM orders WHERE category = 'Books' AND amount >= 10" {
		t.Fatalf("unexpected postgres sql: %v", got)
	}

	sq := BuildStructuredResult(Options{
		Dialect:   "sqlite",
		Statement: "SELECT * FROM orders WHERE category = ?1 LIMIT ?2",
		Params:    []any{"Electronics", 5},
	})
	if got := sq.StructuredContent["query"].(map[string]any)["sql"]; got != "SELECT * FROM orders WHERE category = 'Electronics' LIMIT 5" {
		t.Fatalf("unexpected sqlite sql: %v", got)
	}

	ms := BuildStructuredResult(Options{
		Dialect:   "mssql",
		Statement: "SELECT * FROM orders WHERE category = @cat AND id > @p2",
		Params:    []any{sql.Named("cat", "Tools"), 100},
	})
	if got := ms.StructuredContent["query"].(map[string]any)["sql"]; got != "SELECT * FROM orders WHERE category = 'Tools' AND id > 100" {
		t.Fatalf("unexpected mssql sql: %v", got)
	}
}

func TestValidateChartParams(t *testing.T) {
	valid := []map[string]any{
		{"chart_type": "metric", "title": "总数", "y_fields": []any{"cnt"}},
		{"chart_type": "bar", "title": "柱图", "x_field": "day", "y_fields": []any{"cnt"}},
		{"chart_type": "line", "title": "折线", "x_field": "day", "y_fields": []string{"cnt"}},
		{"chart_type": "pie", "title": "饼图", "x_field": "name", "y_fields": []any{"cnt"}},
		{"chart_type": "table", "title": "表格"},
	}
	for i, args := range valid {
		if err := ValidateChartParams(args); err != nil {
			t.Fatalf("valid case %d rejected: %v", i, err)
		}
	}
	invalid := []map[string]any{
		{"chart_type": "auto", "title": "x", "x_field": "a", "y_fields": []any{"b"}},
		{"chart_type": "bar", "title": "x", "x_field": "a", "y_fields": []any{"b"}},
		{"chart_type": "bar", "title": "", "x_field": "a", "y_fields": []any{"b"}},
		{"chart_type": "bar", "title": "x", "y_fields": []any{"b"}},
		{"chart_type": "line", "title": "x", "x_field": "a"},
		{"chart_type": "pie", "title": "x", "y_fields": []any{"b"}},
		{"chart_type": "metric", "title": "x"},
	}
	// Remove the second (currently valid) entry from invalid list by replacing with missing x.
	invalid[1]["x_field"] = ""
	for i, args := range invalid {
		if err := ValidateChartParams(args); err == nil {
			t.Fatalf("invalid case %d accepted: %+v", i, args)
		}
	}
}

func chartRows(n int) []any {
	rows := make([]any, 0, n)
	for i := 0; i < n; i++ {
		rows = append(rows, map[string]any{"day": fmt.Sprintf("2026-12-%02d", i%28+1), "cnt": i})
	}
	return rows
}

func TestBuildExplicitChartResult(t *testing.T) {
	tests := []struct {
		name     string
		args     map[string]any
		wantType string
		wantUnit bool
	}{
		{name: "metric", args: map[string]any{"chart_type": "metric", "title": "总数", "y_fields": []any{"cnt"}, "unit": "单"}, wantType: "metric", wantUnit: true},
		{name: "bar", args: map[string]any{"chart_type": "bar", "title": "柱图", "x_field": "day", "y_fields": []any{"cnt"}}, wantType: "bar"},
		{name: "line", args: map[string]any{"chart_type": "line", "title": "折线", "x_field": "day", "y_fields": []any{"cnt"}, "unit": "%"}, wantType: "line", wantUnit: true},
		{name: "pie", args: map[string]any{"chart_type": "pie", "title": "饼图", "x_field": "day", "y_fields": []any{"cnt"}}, wantType: "pie"},
		{name: "table", args: map[string]any{"chart_type": "table", "title": "表格"}, wantType: "table"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			res, err := BuildExplicitChartResult(Options{
				Dialect:   "mysql",
				Statement: "SELECT day, cnt FROM stats",
				Args:      tc.args,
				Rows:      chartRows(3),
			})
			if err != nil {
				t.Fatalf("BuildExplicitChartResult: %v", err)
			}
			widget := res.StructuredContent["widget"].(map[string]any)
			if widget["type"] != tc.wantType || widget["title"] != tc.args["title"] {
				t.Fatalf("unexpected widget: %+v", widget)
			}
			if _, ok := widget["unit"]; ok != tc.wantUnit {
				t.Fatalf("unit presence mismatch: %+v", widget)
			}
			if _, ok := res.StructuredContent["rowCount"]; ok {
				t.Fatal("rowCount must be omitted")
			}
			if _, ok := res.StructuredContent["chartSpec"]; ok {
				t.Fatal("chartSpec must not be returned")
			}
			content := res.Content.([]any)
			last := content[len(content)-1].(map[string]any)
			if last["sql"] == nil || last["rowCount"] != 3 || len(last) != 2 {
				t.Fatalf("unexpected content summary: %+v", last)
			}
		})
	}
}

func TestBuildExplicitChartResultValidationAndCaps(t *testing.T) {
	// Missing result column.
	if _, err := BuildExplicitChartResult(Options{
		Dialect:   "sqlite",
		Statement: "SELECT day, cnt FROM stats",
		Args:      map[string]any{"chart_type": "bar", "title": "x", "x_field": "missing", "y_fields": []any{"cnt"}},
		Rows:      chartRows(2),
	}); err == nil || !strings.Contains(err.Error(), "x_field") {
		t.Fatalf("expected missing x_field error, got %v", err)
	}
	if _, err := BuildExplicitChartResult(Options{
		Dialect:   "sqlite",
		Statement: "SELECT day, cnt FROM stats",
		Args:      map[string]any{"chart_type": "bar", "title": "x", "x_field": "day", "y_fields": []any{"missing"}},
		Rows:      chartRows(2),
	}); err == nil || !strings.Contains(err.Error(), "y_fields") {
		t.Fatalf("expected missing y_fields error, got %v", err)
	}

	// Row cap.
	if _, err := BuildExplicitChartResult(Options{
		Dialect:   "sqlite",
		Statement: "SELECT day, cnt FROM stats",
		Args:      map[string]any{"chart_type": "bar", "title": "x", "x_field": "day", "y_fields": []any{"cnt"}},
		Rows:      chartRows(MaxChartRows + 1),
	}); err == nil || !strings.Contains(err.Error(), "LIMIT") {
		t.Fatalf("expected row cap error, got %v", err)
	}

	// Pie slice cap.
	if _, err := BuildExplicitChartResult(Options{
		Dialect:   "sqlite",
		Statement: "SELECT day, cnt FROM stats",
		Args:      map[string]any{"chart_type": "pie", "title": "x", "x_field": "day", "y_fields": []any{"cnt"}},
		Rows:      chartRows(MaxPieSlices + 1),
	}); err == nil || !strings.Contains(err.Error(), "pie") {
		t.Fatalf("expected pie slice cap error, got %v", err)
	}

	// Empty result is valid and keeps the widget.
	res, err := BuildExplicitChartResult(Options{
		Dialect:   "mysql",
		Statement: "SELECT day, cnt FROM stats WHERE 1=0",
		Args:      map[string]any{"chart_type": "line", "title": "空数据", "x_field": "day", "y_fields": []any{"cnt"}, "unit": "单"},
		Rows:      []any{},
	})
	if err != nil {
		t.Fatalf("empty result should succeed: %v", err)
	}
	widget := res.StructuredContent["widget"].(map[string]any)
	if widget["type"] != "line" || widget["title"] != "空数据" || widget["unit"] != "单" {
		t.Fatalf("unexpected empty-result widget: %+v", widget)
	}
	content := res.Content.([]any)
	if len(content) != 1 || content[0].(map[string]any)["rowCount"] != 0 {
		t.Fatalf("unexpected empty-result content: %#v", res.Content)
	}
}

func TestValidateReadOnlyChartSQL(t *testing.T) {
	for _, dialect := range []string{"mysql", "postgres", "sqlite", "mssql"} {
		for _, okSQL := range []string{
			"SELECT day, cnt FROM stats LIMIT 10",
			"WITH t AS (SELECT day, cnt FROM stats) SELECT * FROM t",
		} {
			if err := ValidateReadOnlyChartSQL(dialect, okSQL); err != nil {
				t.Fatalf("%s should allow %q: %v", dialect, okSQL, err)
			}
		}
		for _, badSQL := range []string{
			"INSERT INTO stats(day, cnt) VALUES ('x', 1)",
			"UPDATE stats SET cnt = 1",
			"DELETE FROM stats",
			"DROP TABLE stats",
			"SELECT 1; DELETE FROM stats",
		} {
			if err := ValidateReadOnlyChartSQL(dialect, badSQL); err == nil {
				t.Fatalf("%s should reject %q", dialect, badSQL)
			}
		}
	}
}
