package apps

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/googleapis/mcp-toolbox/internal/resources"
	"github.com/googleapis/mcp-toolbox/internal/resources/text"
	"github.com/googleapis/mcp-toolbox/internal/studio/store"
)

// BuildResourceConfig converts a Studio App record into an upstream Toolbox UI ResourceConfig.
// Supports "html" (business-maintained custom HTML) and "remote" UI resources.
func BuildResourceConfig(app store.App) (resources.ResourceConfig, error) {
	if !app.Enabled {
		return nil, fmt.Errorf("app %q is disabled", app.Name)
	}

	var cspCfg *resources.CSPConfig
	if trimmed := strings.TrimSpace(app.CSPJSON); trimmed != "" && trimmed != "{}" && trimmed != "null" {
		var parsed resources.CSPConfig
		if err := json.Unmarshal([]byte(trimmed), &parsed); err != nil {
			return nil, fmt.Errorf("invalid cspJson for app %q: %w", app.Name, err)
		}
		cspCfg = &parsed
	}

	uri := strings.TrimSpace(app.URI)
	if uri == "" {
		uri = "ui://" + app.Name
	}
	mimeType := strings.TrimSpace(app.MimeType)
	if mimeType == "" {
		mimeType = resources.UIMimeType
	}

	base := resources.ResourceConfigBase{
		ConfigBase: resources.ConfigBase{
			Name:          app.Name,
			Type:          "text",
			MimeType:      mimeType,
			UI:            true,
			CSP:           cspCfg,
			PrefersBorder: app.PrefersBorder,
		},
		URI: uri,
	}

	appType := strings.TrimSpace(app.Type)
	if appType == "" {
		appType = "html"
	}

	switch appType {
	case "html":
		var options struct {
			Permissions json.RawMessage `json:"permissions"`
		}
		if app.ConfigJSON != "" {
			if err := json.Unmarshal([]byte(app.ConfigJSON), &options); err != nil {
				return nil, fmt.Errorf("app %q config: %w", app.Name, err)
			}
		}
		if len(options.Permissions) > 0 {
			var permissions resources.PermissionsConfig
			if err := permissions.UnmarshalYAML(options.Permissions); err != nil {
				return nil, fmt.Errorf("app %q permissions: %w", app.Name, err)
			}
			base.Permissions = &permissions
		}
		if strings.TrimSpace(app.Content) == "" {
			return nil, fmt.Errorf("app %q content must not be empty", app.Name)
		}
		cfg := &text.Config{
			ResourceConfigBase: base,
			Text:               app.Content,
		}
		cfg.SetDefaults()
		if err := cfg.Validate(); err != nil {
			return nil, fmt.Errorf("validate app %q resource: %w", app.Name, err)
		}
		return cfg, nil

	case "remote":
		var spec RemoteSpec
		if err := json.Unmarshal([]byte(app.ConfigJSON), &spec); err != nil {
			return nil, fmt.Errorf("invalid remote configJson for app %q: %w", app.Name, err)
		}
		if allowFlag, ok := readAllowPrivateFlag(app.ConfigJSON); ok {
			spec.AllowPrivate = allowFlag
		}
		base.Type = "remote_ui"
		cfg := &RemoteResourceConfig{
			ResourceConfigBase: base,
			Spec:               spec,
		}
		cfg.SetDefaults()
		if err := cfg.Validate(); err != nil {
			return nil, fmt.Errorf("validate remote app %q resource: %w", app.Name, err)
		}
		return cfg, nil

	default:
		return nil, fmt.Errorf("unsupported app type %q for app %q", app.Type, app.Name)
	}
}

// readAllowPrivateFlag reads a test-only private network opt-in flag.
func readAllowPrivateFlag(raw string) (bool, bool) {
	var m map[string]any
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		return false, false
	}
	v, ok := m["__allowPrivateTest"].(bool)
	return v, ok
}
