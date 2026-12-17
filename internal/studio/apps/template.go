package apps

import (
	"encoding/json"
	"fmt"
	"strings"
)

type templateSpec struct {
	Title      string              `json:"title"`
	Subtitle   string              `json:"subtitle"`
	DataPath   string              `json:"dataPath"`
	Components []templateComponent `json:"components"`
}

type templateComponent struct {
	ID       string   `json:"id"`
	Type     string   `json:"type"`
	Title    string   `json:"title"`
	DataPath string   `json:"dataPath"`
	XField   string   `json:"xField"`
	YField   string   `json:"yField"`
	YFields  []string `json:"yFields"`
	Stacked  bool     `json:"stacked"`
	Width    string   `json:"width"`
	Columns  []string `json:"columns"`
	Metrics  []struct {
		Label  string `json:"label"`
		Field  string `json:"field"`
		Prefix string `json:"prefix"`
		Suffix string `json:"suffix"`
	} `json:"metrics"`
}

// ValidateTemplateConfig validates the declarative contract used by both the
// Studio builder and the embedded renderer. It never executes user content.
func ValidateTemplateConfig(configJSON string) error {
	var spec templateSpec
	if err := json.Unmarshal([]byte(configJSON), &spec); err != nil {
		return fmt.Errorf("invalid template JSON: %w", err)
	}
	if len(spec.Components) == 0 {
		return fmt.Errorf("template requires at least one component")
	}
	if len(spec.Components) > 30 {
		return fmt.Errorf("template supports at most 30 components")
	}
	seen := make(map[string]bool, len(spec.Components))
	for index, component := range spec.Components {
		label := fmt.Sprintf("component %d", index+1)
		if strings.TrimSpace(component.ID) == "" {
			return fmt.Errorf("%s requires an id", label)
		}
		if seen[component.ID] {
			return fmt.Errorf("duplicate component id %q", component.ID)
		}
		seen[component.ID] = true
		switch component.Type {
		case "metric_cards", "bar_chart", "line_chart", "pie_chart", "table":
		default:
			return fmt.Errorf("component %q has unsupported type %q", component.ID, component.Type)
		}
		if component.Width != "" && component.Width != "full" && component.Width != "half" {
			return fmt.Errorf("component %q width must be full or half", component.ID)
		}
		if component.Type == "table" {
			for _, column := range component.Columns {
				if strings.TrimSpace(column) == "" {
					return fmt.Errorf("component %q has an empty column name", component.ID)
				}
			}
		}
		if component.Type == "metric_cards" {
			for _, metric := range component.Metrics {
				if strings.TrimSpace(metric.Field) == "" {
					return fmt.Errorf("component %q metric requires a field", component.ID)
				}
			}
		}
		if component.Type == "bar_chart" || component.Type == "line_chart" || component.Type == "pie_chart" {
			if strings.TrimSpace(component.XField) == "" {
				return fmt.Errorf("component %q requires xField", component.ID)
			}
			for _, field := range component.YFields {
				if strings.TrimSpace(field) == "" {
					return fmt.Errorf("component %q has an empty yFields entry", component.ID)
				}
			}
			yCount := len(component.YFields)
			if yCount == 0 && strings.TrimSpace(component.YField) != "" {
				yCount = 1
			}
			if yCount == 0 {
				return fmt.Errorf("component %q requires a value field", component.ID)
			}
			if component.Type == "pie_chart" && yCount != 1 {
				return fmt.Errorf("component %q pie chart requires exactly one value field", component.ID)
			}
		}
	}
	return nil
}
