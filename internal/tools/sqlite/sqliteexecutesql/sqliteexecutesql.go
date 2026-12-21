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

package sqliteexecutesql

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"

	yaml "github.com/goccy/go-yaml"
	"github.com/googleapis/mcp-toolbox/internal/sources"
	"github.com/googleapis/mcp-toolbox/internal/tools"
	"github.com/googleapis/mcp-toolbox/internal/tools/querymeta"
	"github.com/googleapis/mcp-toolbox/internal/util"
	"github.com/googleapis/mcp-toolbox/internal/util/parameters"
)

const resourceType string = "sqlite-execute-sql"

func init() {
	if !tools.Register(resourceType, newConfig) {
		panic(fmt.Sprintf("tool type %q already registered", resourceType))
	}
}

func newConfig(ctx context.Context, name string, decoder *yaml.Decoder) (tools.ToolConfig, error) {
	actual := Config{ConfigBase: tools.ConfigBase{Name: name}}
	if err := decoder.DecodeContext(ctx, &actual); err != nil {
		return nil, err
	}
	return actual, nil
}

type compatibleSource interface {
	SQLiteDB() *sql.DB
	RunSQL(context.Context, string, []any) (any, error)
}

type Config struct {
	tools.ConfigBase   `yaml:",inline"`
	Type               string `yaml:"type" validate:"required"`
	Source             string `yaml:"source" validate:"required"`
	IncludeQueryMeta   bool   `yaml:"includeQueryMeta,omitempty"`
	IncludeChartParams bool   `yaml:"includeChartParams,omitempty"`
	ReadOnly           bool   `yaml:"readOnly,omitempty"`
}

// validate interface
var _ tools.ToolConfig = Config{}

func (cfg Config) ToolConfigType() string {
	return resourceType
}

func (cfg Config) GetSourceName() string {
	return cfg.Source
}

func (cfg Config) Initialize(context.Context) (tools.Tool, error) {
	if cfg.Description == "" {
		return nil, fmt.Errorf("description is required for tool %q", cfg.Name)
	}

	sqlParameter := parameters.NewStringParameter("sql", "The sql to execute.")
	params := parameters.Parameters{sqlParameter}
	if cfg.IncludeChartParams {
		params = append(params, querymeta.ChartParameters()...)
	}
	defaultAnnotations := tools.NewDestructiveAnnotations
	if cfg.ReadOnly {
		defaultAnnotations = tools.NewReadOnlyAnnotations
	}

	return Tool{
		BaseTool: tools.NewBaseTool(
			cfg,
			tools.GetAnnotationsOrDefault(cfg.Annotations, defaultAnnotations),
			tools.Manifest{Description: cfg.Description, Parameters: params.Manifest(), AuthRequired: cfg.AuthRequired},
			params,
		),
	}, nil
}

// validate interface
var _ tools.Tool = Tool{}

type Tool struct {
	tools.BaseTool[Config]
}

func (t Tool) ToConfig() tools.ToolConfig {
	return t.Cfg
}

func (t Tool) ValidateSource(source sources.Source) error {
	_, ok := source.(compatibleSource)
	if !ok {
		return fmt.Errorf("invalid source for %q tool: source %q is not a compatible type", t.Cfg.Type, t.Cfg.Source)
	}
	return nil
}

func (t Tool) Invoke(ctx context.Context, s sources.Source, params parameters.ParamValues, accessToken tools.AccessToken) (any, util.ToolboxError) {
	source, ok := s.(compatibleSource)
	if !ok {
		return nil, util.NewClientServerError("source used is not compatible with the tool", http.StatusInternalServerError, nil)
	}
	paramsMap := params.AsMap()
	sqlStr, ok := paramsMap["sql"].(string)
	if !ok {
		return nil, util.NewAgentError("missing or invalid 'sql' parameter", nil)
	}
	if sqlStr == "" {
		return nil, util.NewAgentError("sql parameter cannot be empty", nil)
	}
	if t.Cfg.IncludeChartParams {
		if err := querymeta.ValidateChartParams(paramsMap); err != nil {
			return nil, util.NewAgentError(err.Error(), nil)
		}
	}
	if t.Cfg.ReadOnly {
		if err := querymeta.ValidateReadOnlyChartSQL("sqlite", sqlStr); err != nil {
			return nil, util.NewAgentError(err.Error(), nil)
		}
	}

	// Log the query executed for debugging.
	logger, err := util.LoggerFromContext(ctx)
	if err != nil {
		return nil, util.NewClientServerError("error getting logger", http.StatusInternalServerError, err)
	}
	logger.DebugContext(ctx, fmt.Sprintf("executing `%s` tool query: %s", resourceType, sqlStr))

	resp, err := source.RunSQL(ctx, sqlStr, nil)
	if err != nil {
		return nil, util.ProcessGeneralError(err)
	}
	if t.Cfg.IncludeChartParams {
		res, chartErr := querymeta.BuildExplicitChartResult(querymeta.Options{
			ToolName:  t.Cfg.Name,
			Dialect:   "sqlite",
			Statement: sqlStr,
			Args:      paramsMap,
			Rows:      resp,
		})
		if chartErr != nil {
			return nil, util.NewAgentError(chartErr.Error(), nil)
		}
		return res, nil
	}
	if t.Cfg.IncludeQueryMeta {
		return querymeta.BuildStructuredResult(querymeta.Options{
			ToolName:  t.Cfg.Name,
			Dialect:   "sqlite",
			Statement: sqlStr,
			Args:      paramsMap,
			Rows:      resp,
		}), nil
	}
	return resp, nil
}
