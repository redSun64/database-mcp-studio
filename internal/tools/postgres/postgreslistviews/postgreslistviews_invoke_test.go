// Copyright 2025 Google LLC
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

package postgreslistviews

import (
	"context"
	"github.com/jackc/pgx/v5/pgxpool"
	"strings"
	"testing"

	"github.com/googleapis/mcp-toolbox/internal/sources"
	"github.com/googleapis/mcp-toolbox/internal/util/parameters"
)

type recordingSource struct {
	query string
	args  []any
}

func (*recordingSource) SourceType() string             { return "postgres" }
func (*recordingSource) ToConfig() sources.SourceConfig { return nil }
func (*recordingSource) IsReadOnly() bool               { return true }
func (*recordingSource) PostgresPool() *pgxpool.Pool    { return nil }
func (s *recordingSource) RunSQL(_ context.Context, q string, a []any) (any, error) {
	s.query, s.args = q, a
	return []any{}, nil
}

func TestViewFormats(t *testing.T) {
	ctx := context.Background()
	tool, err := (Config{Type: resourceType, Source: "db"}).Initialize(ctx)
	if err != nil {
		t.Fatal(err)
	}
	s := &recordingSource{}
	manifest, err := tool.Manifest(s)
	if err != nil {
		t.Fatal(err)
	}
	var args parameters.ParamValues
	for _, param := range manifest.Parameters {
		args = append(args, parameters.ParamValue{Name: param.Name, Value: param.Default})
	}
	args[0].Value = "daily"
	if _, e := tool.Invoke(ctx, s, args, ""); e != nil {
		t.Fatal(e)
	}
	if strings.Contains(s.query, "definition") || strings.Contains(s.query, "daily") || !strings.Contains(s.query, "materialized_view") || len(s.args) != 3 || s.args[0] != "daily" || s.args[len(s.args)-1] != 50 {
		t.Fatalf("invalid simple query %s %v", s.query, s.args)
	}
	args[len(args)-1].Value = "detailed"
	if _, e := tool.Invoke(ctx, s, args, ""); e != nil {
		t.Fatal(e)
	}
	if !strings.Contains(s.query, "definition") || !strings.Contains(s.query, "columns") {
		t.Fatal("missing view metadata")
	}
	s.query = ""
	args[len(args)-1].Value = "invalid"
	if _, e := tool.Invoke(ctx, s, args, ""); e == nil || s.query != "" {
		t.Fatal("accepted invalid format")
	}
}
