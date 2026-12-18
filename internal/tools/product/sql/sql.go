// Package sql provides parameterized SQL tool adapters for products that reuse
// the generic RunSQL source contract (StarRocks, Doris and JDBC).
package sql

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	yaml "github.com/goccy/go-yaml"
	"github.com/googleapis/mcp-toolbox/internal/sources"
	"github.com/googleapis/mcp-toolbox/internal/tools"
	"github.com/googleapis/mcp-toolbox/internal/tools/querymeta"
	"github.com/googleapis/mcp-toolbox/internal/util"
	"github.com/googleapis/mcp-toolbox/internal/util/parameters"
)

// Registered tool types by product. Only parameterized query tools are
// registered for products that do not declare free-execute capability.
var toolTypes = []string{
	"mariadb-sql",
	"starrocks-sql",
	"doris-sql",
	"jdbc-sql",
	"dameng-sql",
	"kingbase-sql",
	"db2-sql",
}

func init() {
	for _, resourceType := range toolTypes {
		rt := resourceType
		if !tools.Register(rt, func(ctx context.Context, name string, decoder *yaml.Decoder) (tools.ToolConfig, error) {
			actual := Config{ConfigBase: tools.ConfigBase{Name: name}, resourceType: rt, dialect: dialectFor(rt)}
			if err := decoder.DecodeContext(ctx, &actual); err != nil {
				return nil, err
			}
			return actual, nil
		}) {
			panic(fmt.Sprintf("tool type %q already registered", rt))
		}
	}
}

func dialectFor(toolType string) string {
	return strings.TrimSuffix(toolType, "-sql")
}

type compatibleSource interface {
	RunSQL(context.Context, string, []any) (any, error)
}

type Config struct {
	tools.ConfigBase   `yaml:",inline"`
	Type               string                `yaml:"type" validate:"required"`
	Source             string                `yaml:"source" validate:"required"`
	Statement          string                `yaml:"statement" validate:"required"`
	Parameters         parameters.Parameters `yaml:"parameters"`
	TemplateParameters parameters.Parameters `yaml:"templateParameters"`
	IncludeQueryMeta   bool                  `yaml:"includeQueryMeta,omitempty"`

	resourceType string
	dialect      string
}

var _ tools.ToolConfig = Config{}

func (cfg Config) ToolConfigType() string {
	if cfg.resourceType != "" {
		return cfg.resourceType
	}
	return cfg.Type
}

func (cfg Config) GetSourceName() string { return cfg.Source }

func (cfg Config) Initialize(context.Context) (tools.Tool, error) {
	if cfg.Description == "" {
		return nil, fmt.Errorf("description is required for tool %q", cfg.Name)
	}
	allParameters, paramManifest, err := parameters.ProcessParameters(cfg.TemplateParameters, cfg.Parameters)
	if err != nil {
		return nil, err
	}
	return Tool{
		BaseTool: tools.NewBaseTool(
			cfg,
			tools.GetAnnotationsOrDefault(cfg.Annotations, tools.NewReadOnlyAnnotations),
			tools.Manifest{Description: cfg.Description, Parameters: paramManifest, AuthRequired: cfg.AuthRequired},
			allParameters,
		),
	}, nil
}

var _ tools.Tool = Tool{}

type Tool struct {
	tools.BaseTool[Config]
}

func (t Tool) Invoke(ctx context.Context, s sources.Source, params parameters.ParamValues, accessToken tools.AccessToken) (any, util.ToolboxError) {
	source, ok := s.(compatibleSource)
	if !ok {
		return nil, util.NewClientServerError("source used is not compatible with the tool", http.StatusInternalServerError, nil)
	}
	paramsMap := params.AsMap()
	statement, err := parameters.ResolveTemplateParams(t.Cfg.TemplateParameters, t.Cfg.Statement, paramsMap)
	if err != nil {
		return nil, util.NewAgentError("unable to extract template params", err)
	}
	newParams, err := parameters.GetParams(t.Cfg.Parameters, paramsMap)
	if err != nil {
		return nil, util.NewAgentError("unable to extract standard params", err)
	}
	sliceParams := newParams.AsSlice()
	resp, err := source.RunSQL(ctx, statement, sliceParams)
	if err != nil {
		return nil, util.ProcessGeneralError(err)
	}
	if t.Cfg.IncludeQueryMeta {
		dialect := t.Cfg.dialect
		if dialect == "" {
			dialect = "sql"
		}
		return querymeta.BuildStructuredResult(querymeta.Options{
			ToolName:     t.Cfg.Name,
			Dialect:      dialect,
			Statement:    statement,
			Params:       sliceParams,
			Args:         paramsMap,
			SecureParams: querymeta.SecureParamNames(t.Cfg.Parameters, t.Cfg.TemplateParameters),
			Rows:         resp,
		}), nil
	}
	return resp, nil
}

func (t Tool) ToConfig() tools.ToolConfig { return t.Cfg }

func (t Tool) ValidateSource(source sources.Source) error {
	if _, ok := source.(compatibleSource); !ok {
		return fmt.Errorf("invalid source for %q tool: source %q is not compatible with the generic SQL adapter", t.Cfg.Type, t.Cfg.Source)
	}
	return nil
}
