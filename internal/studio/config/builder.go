package config

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	yaml "github.com/goccy/go-yaml"
	"github.com/googleapis/mcp-toolbox/internal/group"
	"github.com/googleapis/mcp-toolbox/internal/prebuiltconfigs"
	"github.com/googleapis/mcp-toolbox/internal/resources"
	"github.com/googleapis/mcp-toolbox/internal/resources/text"
	"github.com/googleapis/mcp-toolbox/internal/server"
	"github.com/googleapis/mcp-toolbox/internal/studio/apps"
	"github.com/googleapis/mcp-toolbox/internal/studio/catalog"
	"github.com/googleapis/mcp-toolbox/internal/studio/crypto"
	"github.com/googleapis/mcp-toolbox/internal/studio/store"
)

// EndpointMeta holds Studio-specific authorization & UI binding metadata per Endpoint.
type EndpointMeta struct {
	ID             string
	Slug           string
	Name           string
	AuthMode       string
	AllowedTools   map[string]struct{}
	AllowedUINames map[string]struct{}
	AllowedUIURIs  map[string]struct{}
}

// BuildServerConfig converts a tenant snapshot into an upstream server.ServerConfig
// alongside Studio endpoint metadata for per-endpoint isolation.
func BuildServerConfig(ctx context.Context, snap store.TenantSnapshot, cipher *crypto.Cipher) (server.ServerConfig, map[string]EndpointMeta, error) {
	return buildServerConfig(ctx, snap, cipher, false)
}

var envPlaceholder = regexp.MustCompile(`\$\{[A-Za-z_][A-Za-z_0-9]*(:[^}]*)?\}`)

// HasSourcePlaceholder checks for unexpanded Toolbox variables without reading server environment values.
func HasSourcePlaceholder(value any) bool {
	switch v := value.(type) {
	case string:
		return envPlaceholder.MatchString(v)
	case map[string]any:
		for _, item := range v {
			if HasSourcePlaceholder(item) {
				return true
			}
		}
	case []any:
		for _, item := range v {
			if HasSourcePlaceholder(item) {
				return true
			}
		}
	}
	return false
}

func buildServerConfig(ctx context.Context, snap store.TenantSnapshot, cipher *crypto.Cipher, draft bool) (server.ServerConfig, map[string]EndpointMeta, error) {
	cfg := server.ServerConfig{
		Version: snap.Tenant.Slug,
		// Studio manages telemetry/auth at the Studio server layer; disable strict extension checks only if needed.
		SourceConfigs:           make(server.SourceConfigs),
		AuthServiceConfigs:      make(server.AuthServiceConfigs),
		EmbeddingModelConfigs:   make(server.EmbeddingModelConfigs),
		ToolConfigs:             make(server.ToolConfigs),
		PromptConfigs:           make(server.PromptConfigs),
		ResourceConfigs:         make(server.ResourceConfigs),
		ResourceTemplateConfigs: make(server.ResourceTemplateConfigs),
		GroupConfigs:            make(server.GroupConfigs),
	}

	// 1. Decode enabled sources (decrypting secret fields).
	enabledSources := make(map[string]string)
	for _, src := range snap.Sources {
		if !src.Enabled {
			continue
		}
		rawMap, err := decodeJSONMap(src.ConfigJSON)
		if err != nil {
			return cfg, nil, fmt.Errorf("source %q configJson: %w", src.Name, err)
		}
		if cipher != nil {
			rawMap, err = cipher.DecryptSensitiveMap(rawMap)
			if err != nil {
				return cfg, nil, fmt.Errorf("decrypt source %q secrets: %w", src.Name, err)
			}
		}
		if !draft && HasSourcePlaceholder(rawMap) {
			return cfg, nil, fmt.Errorf("source %q: replace environment placeholders in Data sources before publishing", src.Name)
		}
		if err := ValidateStoredSourceConfig(src, rawMap, true); err != nil {
			return cfg, nil, err
		}
		applyReadOnlySourceConfig(src, rawMap)
		rawMap["name"] = src.Name
		rawMap["type"] = src.Type
		sc, err := server.UnmarshalYAMLSourceConfig(ctx, src.Name, rawMap)
		if err != nil {
			return cfg, nil, fmt.Errorf("validate source %q: %w", src.Name, err)
		}
		cfg.SourceConfigs[src.Name] = sc
		enabledSources[src.Name] = src.Type
	}

	// 2. Decode enabled MCP Apps (UI resources).
	appsByName := make(map[string]store.App)
	for _, app := range snap.Apps {
		if !app.Enabled {
			continue
		}
		if app.Type == "html" && strings.TrimSpace(app.Content) == "" {
			if !draft {
				return cfg, nil, fmt.Errorf("app %q: add HTML in MCP Apps before publishing", app.Name)
			}
			// Validate URI, permissions and tool bindings on a local copy only.
			app.Content = "<!doctype html>"
		}
		rc, err := apps.BuildResourceConfig(app)
		if err != nil {
			return cfg, nil, err
		}
		cfg.ResourceConfigs[app.Name] = rc
		appsByName[app.Name] = app
	}

	// 3. Decode enabled tools.
	toolsByName := make(map[string]store.Tool)
	for _, t := range snap.Tools {
		if !t.Enabled {
			continue
		}
		var boundSource store.Source
		if t.SourceName != "" {
			if _, ok := enabledSources[t.SourceName]; !ok {
				return cfg, nil, fmt.Errorf("tool %q references missing or disabled source %q", t.Name, t.SourceName)
			}
			boundSource, _ = sourceByID(snap, snap.Tenant.ID, t.SourceName)
		}
		rawMap, err := decodeJSONMap(t.ConfigJSON)
		if err != nil {
			return cfg, nil, fmt.Errorf("tool %q configJson: %w", t.Name, err)
		}
		if cipher != nil {
			rawMap, err = cipher.DecryptSensitiveMap(rawMap)
			if err != nil {
				return cfg, nil, fmt.Errorf("decrypt tool %q secrets: %w", t.Name, err)
			}
		}
		rawMap["name"] = t.Name
		rawMap["type"] = t.Type
		rawMap["description"] = t.Description
		if t.SourceName != "" {
			rawMap["source"] = t.SourceName
		}
		if t.AuthRequiredJSON != "" && t.AuthRequiredJSON != "[]" {
			var authReq []string
			if err := json.Unmarshal([]byte(t.AuthRequiredJSON), &authReq); err != nil {
				return cfg, nil, fmt.Errorf("tool %q authRequiredJson: %w", t.Name, err)
			}
			if len(authReq) > 0 {
				rawMap["authRequired"] = authReq
			}
		}
		if t.UIResourceName != "" {
			if _, ok := appsByName[t.UIResourceName]; !ok {
				return cfg, nil, fmt.Errorf("tool %q references missing or disabled app %q", t.Name, t.UIResourceName)
			}
			rawMap["ui"] = ToolUI(rawMap, t.UIResourceName)
		}
		if t.SourceName != "" {
			if err := validateToolOperation(boundSource, t.Type, t.Name, rawMap, false); err != nil {
				return cfg, nil, err
			}
		}

		tc, err := server.UnmarshalYAMLToolConfig(ctx, t.Name, rawMap)
		if err != nil {
			return cfg, nil, fmt.Errorf("validate tool %q: %w", t.Name, err)
		}
		if tc != nil {
			cfg.ToolConfigs[t.Name] = tc
			toolsByName[t.Name] = t
		}
	}

	// 4. Decode enabled endpoints -> upstream Groups + Studio EndpointMeta.
	epMetas := make(map[string]EndpointMeta, len(snap.Endpoints))
	prebuiltOrigins := make(map[string]string) // exposedName -> "sourceName:toolName"
	builtinChartCreated := false
	ensureBuiltinChartResource := func() error {
		if builtinChartCreated {
			return nil
		}
		if _, exists := cfg.ResourceConfigs[BuiltinChartAppName]; exists {
			return fmt.Errorf("workspace defines a custom app named %q which conflicts with the built-in SQL chart resource", BuiltinChartAppName)
		}
		for name, rc := range cfg.ResourceConfigs {
			if rc != nil && rc.GetURI() == BuiltinChartAppURI {
				return fmt.Errorf("workspace app %q already uses reserved URI %q", name, BuiltinChartAppURI)
			}
		}
		asset, err := prebuiltconfigs.GetAsset(BuiltinChartAssetName)
		if err != nil {
			return fmt.Errorf("load built-in SQL chart app: %w", err)
		}
		prefersBorder := true
		clipboardWrite := true
		rc := &text.Config{
			ResourceConfigBase: resources.ResourceConfigBase{
				ConfigBase: resources.ConfigBase{
					Name:          BuiltinChartAppName,
					Type:          "text",
					Title:         "SQL 图表",
					Description:   "Database MCP Studio 内置单组件 ECharts 图表视图",
					MimeType:      resources.UIMimeType,
					UI:            true,
					Permissions:   &resources.PermissionsConfig{ClipboardWrite: &clipboardWrite},
					PrefersBorder: &prefersBorder,
				},
				URI: BuiltinChartAppURI,
			},
			Text: string(asset),
		}
		rc.SetDefaults()
		if err := rc.Validate(); err != nil {
			return fmt.Errorf("validate built-in SQL chart app: %w", err)
		}
		cfg.ResourceConfigs[BuiltinChartAppName] = rc
		builtinChartCreated = true
		return nil
	}
	for _, ep := range snap.Endpoints {
		if !ep.Enabled {
			continue
		}
		toolNames, err := decodeStringSlice(ep.ToolNamesJSON)
		if err != nil {
			return cfg, nil, fmt.Errorf("endpoint %q toolNamesJson: %w", ep.Slug, err)
		}
		prebuiltBindings, err := DecodePrebuiltBindings(ep.PrebuiltToolsJSON)
		if err != nil {
			return cfg, nil, fmt.Errorf("endpoint %q prebuiltToolsJson: %w", ep.Slug, err)
		}
		appNames, err := decodeStringSlice(ep.AppNamesJSON)
		if err != nil {
			return cfg, nil, fmt.Errorf("endpoint %q appNamesJson: %w", ep.Slug, err)
		}

		allowedTools := make(map[string]struct{}, len(toolNames)+len(prebuiltBindings))
		groupTools := slices.Clone(toolNames)
		allowedUINames := make(map[string]struct{}, len(appNames))
		allowedUIURIs := make(map[string]struct{}, len(appNames))

		for _, tn := range toolNames {
			t, ok := toolsByName[tn]
			if !ok {
				return cfg, nil, fmt.Errorf("endpoint %q references missing or disabled tool %q", ep.Slug, tn)
			}
			allowedTools[tn] = struct{}{}
			if t.UIResourceName != "" {
				if rc, ok := cfg.ResourceConfigs[t.UIResourceName]; ok {
					allowedUINames[t.UIResourceName] = struct{}{}
					allowedUIURIs[rc.GetURI()] = struct{}{}
				}
			}
		}

		for _, pb := range prebuiltBindings {
			srcType, ok := enabledSources[pb.SourceName]
			if !ok {
				return cfg, nil, fmt.Errorf("endpoint %q prebuilt tool %q references missing or disabled source %q", ep.Slug, pb.ToolName, pb.SourceName)
			}
			exposedName := pb.EffectiveName()
			if exposedName == "" {
				return cfg, nil, fmt.Errorf("endpoint %q has prebuilt binding with empty toolName", ep.Slug)
			}
			if _, exists := toolsByName[exposedName]; exists {
				return cfg, nil, fmt.Errorf("endpoint %q prebuilt tool %q collides with custom tool of the same name", ep.Slug, exposedName)
			}
			uiResourceName := ""
			if strings.EqualFold(strings.TrimSpace(pb.ToolName), RenderSQLChartToolName) {
				if err := ensureBuiltinChartResource(); err != nil {
					return cfg, nil, fmt.Errorf("endpoint %q: %w", ep.Slug, err)
				}
				uiResourceName = BuiltinChartAppName
			}
			originKey := pb.SourceName + ":" + pb.ToolName
			if prevOrigin, exists := prebuiltOrigins[exposedName]; exists {
				if prevOrigin != originKey {
					return cfg, nil, fmt.Errorf("endpoint %q prebuilt tool %q (%s) collides with %s", ep.Slug, exposedName, originKey, prevOrigin)
				}
			} else {
				tc, rawDoc, err := buildPrebuiltToolConfig(ctx, srcType, pb.SourceName, exposedName, pb.ToolName, uiResourceName)
				if err != nil {
					return cfg, nil, fmt.Errorf("endpoint %q: %w", ep.Slug, err)
				}
				boundSource, _ := sourceByID(snap, snap.Tenant.ID, pb.SourceName)
				toolType, _ := rawDoc["type"].(string)
				if err := validateToolOperation(boundSource, toolType, pb.ToolName, rawDoc, true); err != nil {
					return cfg, nil, fmt.Errorf("endpoint %q: %w", ep.Slug, err)
				}
				cfg.ToolConfigs[exposedName] = tc
				prebuiltOrigins[exposedName] = originKey
			}
			if uiResourceName != "" {
				allowedUINames[uiResourceName] = struct{}{}
				allowedUIURIs[BuiltinChartAppURI] = struct{}{}
			}
			if _, already := allowedTools[exposedName]; !already {
				allowedTools[exposedName] = struct{}{}
				groupTools = append(groupTools, exposedName)
			}
		}

		for _, an := range appNames {
			rc, ok := cfg.ResourceConfigs[an]
			if !ok {
				return cfg, nil, fmt.Errorf("endpoint %q references missing or disabled app %q", ep.Slug, an)
			}
			allowedUINames[an] = struct{}{}
			allowedUIURIs[rc.GetURI()] = struct{}{}
		}

		cfg.GroupConfigs[ep.Slug] = group.GroupConfig{
			Name:        ep.Slug,
			Description: ep.Description,
			ToolNames:   groupTools,
		}
		epMetas[ep.Slug] = EndpointMeta{
			ID:             ep.ID,
			Slug:           ep.Slug,
			Name:           ep.Name,
			AuthMode:       ep.AuthMode,
			AllowedTools:   allowedTools,
			AllowedUINames: allowedUINames,
			AllowedUIURIs:  allowedUIURIs,
		}
	}

	return cfg, epMetas, nil
}

// ExportTenantYAML renders a tenant snapshot as multi-document Toolbox YAML with redacted secrets.
func ExportTenantYAML(snap store.TenantSnapshot) ([]byte, error) {
	docs, err := workspaceDocuments(snap, false)
	if err != nil {
		return nil, err
	}
	return encodeDocuments(docs)
}

type document = map[string]any

func workspaceDocuments(snap store.TenantSnapshot, agent bool) ([]document, error) {
	var docs []document

	sourceTypes := make(map[string]string, len(snap.Sources))
	for _, src := range snap.Sources {
		if !src.Enabled {
			continue
		}
		sourceTypes[src.Name] = src.Type
		m, err := decodeJSONMap(src.ConfigJSON)
		if err != nil {
			return nil, err
		}
		m = crypto.RedactSensitiveMap(m)
		if agent {
			m = document{}
		}
		m["kind"] = "source"
		m["name"] = src.Name
		m["type"] = src.Type
		productID := strings.TrimSpace(src.ProductID)
		if productID == "" {
			productID = src.Type
		}
		policy := catalog.ParsePolicy(src.PolicyJSON)
		if productID != src.Type || policy.ReadOnly || len(policy.AllowedOperations) > 0 || len(policy.DeniedOperations) > 0 {
			m["studio"] = map[string]any{
				"productId": productID,
				"policy":    policy,
			}
		}
		docs = append(docs, m)
	}

	for _, t := range snap.Tools {
		if !t.Enabled {
			continue
		}
		m, err := decodeJSONMap(t.ConfigJSON)
		if err != nil {
			return nil, err
		}
		m = crypto.RedactSensitiveMap(m)
		if t.AuthRequiredJSON != "" && t.AuthRequiredJSON != "[]" {
			var auth []string
			if err := json.Unmarshal([]byte(t.AuthRequiredJSON), &auth); err != nil {
				return nil, err
			}
			m["authRequired"] = auth
		}
		m["kind"] = "tool"
		m["name"] = t.Name
		m["type"] = t.Type
		m["description"] = t.Description
		if t.SourceName != "" {
			m["source"] = t.SourceName
		}
		if t.UIResourceName != "" {
			m["ui"] = ToolUI(m, t.UIResourceName)
		}
		docs = append(docs, m)
	}

	for _, app := range snap.Apps {
		if !app.Enabled {
			continue
		}
		doc := document{"kind": "resource", "name": app.Name, "type": "file", "path": FilePath(app), "ui": true, "uri": app.URI, "mimeType": app.MimeType}
		if app.PrefersBorder != nil {
			doc["prefersBorder"] = *app.PrefersBorder
		}
		if app.Type == "html" {
			opts, err := decodeJSONMap(app.ConfigJSON)
			if err != nil {
				return nil, err
			}
			for _, k := range []string{"permissions", "description"} {
				if v, ok := opts[k]; ok {
					doc[k] = v
				}
			}
			csp, err := decodeJSONMap(app.CSPJSON)
			if err != nil {
				return nil, err
			}
			if len(csp) > 0 {
				doc["csp"] = csp
			}
		}
		docs = append(docs, doc)
	}

	exportedPrebuilt := make(map[string]struct{})
	for _, ep := range snap.Endpoints {
		if !ep.Enabled {
			continue
		}
		toolNames, err := decodeStringSlice(ep.ToolNamesJSON)
		if err != nil {
			return nil, err
		}
		prebuiltBindings, err := DecodePrebuiltBindings(ep.PrebuiltToolsJSON)
		if err != nil {
			return nil, err
		}
		for _, pb := range prebuiltBindings {
			exposed := pb.EffectiveName()
			if exposed == "" {
				continue
			}
			if _, ok := exportedPrebuilt[exposed]; !ok {
				if srcType, ok := sourceTypes[pb.SourceName]; ok {
					if _, rawDoc, err := BuildPrebuiltToolConfig(context.Background(), srcType, pb.SourceName, exposed, pb.ToolName); err == nil {
						// Built-in UI resources (e.g. studio_sql_chart) are auto-mounted at build time
						// and intentionally not exported as a dangling resource reference.
						if uiMap, ok := rawDoc["ui"].(map[string]any); ok && uiMap["resource"] == BuiltinChartAppName {
							delete(rawDoc, "ui")
						}
						rawDoc["kind"] = "tool"
						docs = append(docs, rawDoc)
						exportedPrebuilt[exposed] = struct{}{}
					}
				}
			}
			if !slices.Contains(toolNames, exposed) {
				toolNames = append(toolNames, exposed)
			}
		}
		docs = append(docs, map[string]any{
			"kind":        "group",
			"name":        ep.Slug,
			"description": ep.Description,
			"tools":       toolNames,
		})
	}

	return docs, nil
}

func encodeDocuments(docs []document) ([]byte, error) {
	var out []byte
	for i, d := range docs {
		b, err := yaml.Marshal(d)
		if err != nil {
			return nil, err
		}
		if i > 0 {
			out = append(out, []byte("---\n")...)
		}
		out = append(out, b...)
	}
	return out, nil
}

func decodeJSONMap(raw string) (map[string]any, error) {
	if raw == "" {
		return map[string]any{}, nil
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		return nil, err
	}
	if m == nil {
		return map[string]any{}, nil
	}
	return maps.Clone(m), nil
}

func decodeStringSlice(raw string) ([]string, error) {
	if raw == "" {
		return nil, nil
	}
	var out []string
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil, err
	}
	return out, nil
}

func ToolUI(cfg document, name string) document {
	ui := document{"resource": name}
	if m, ok := cfg["ui"].(document); ok && m["visibility"] != nil {
		ui["visibility"] = m["visibility"]
	}
	return ui
}
