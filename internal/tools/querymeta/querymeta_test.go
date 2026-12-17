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
	if query["sql"] != "" || len(query["params"].([]any)) != 0 || len(query["arguments"].(map[string]any)) != 0 {
		t.Fatal("secure arguments or resolved SQL exposed in metadata")
	}
	if _, hasStmt := query["statement"]; hasStmt {
		t.Fatal("expected statement to be omitted from query metadata")
	}
	if _, hasWidget := res.StructuredContent["widget"]; hasWidget {
		t.Fatal("expected widget to be omitted from structuredContent")
	}
}

func TestBuildStructuredResultGenericMetadata(t *testing.T) {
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
	cols := res.StructuredContent["columns"].([]ColumnMeta)
	if len(cols) != 2 || cols[0].Name != "ticket_count" || cols[0].Type != "number" || cols[1].Name != "category" || cols[1].Type != "string" {
		t.Fatalf("unexpected columns: %+v", cols)
	}
	query := res.StructuredContent["query"].(map[string]any)
	if _, hasStmt := query["statement"]; hasStmt {
		t.Fatalf("unexpected statement key in query metadata: %+v", query)
	}
	if query["dialect"] != "mysql" || query["toolName"] != "count_tickets" {
		t.Fatalf("unexpected query metadata: %+v", query)
	}
	if query["sql"] != "SELECT COUNT(*) AS ticket_count, category FROM work_ticket WHERE ticket_type = 'T2'" {
		t.Fatalf("unexpected inlined sql: %v", query["sql"])
	}
	contentSlice, ok := res.Content.([]any)
	if !ok || len(contentSlice) != 2 {
		t.Fatalf("expected row + __queryMeta__ in Content, got %#v", res.Content)
	}
	metaItem, ok := contentSlice[1].(map[string]any)
	if !ok || metaItem["__queryMeta__"] == nil || metaItem["widget"] != nil {
		t.Fatalf("unexpected __queryMeta__ entry in Content: %#v", contentSlice[1])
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
