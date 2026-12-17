package apps

import (
	"strings"
	"testing"
)

func TestValidateTemplateConfig(t *testing.T) {
	for _, tc := range []struct {
		name string
		raw  string
		want string
	}{
		{"empty", `{}`, "at least one"},
		{"bad JSON", `{`, "invalid template JSON"},
		{"bad type", `{"components":[{"id":"a","type":"map"}]}`, "unsupported type"},
		{"duplicate id", `{"components":[{"id":"a","type":"table"},{"id":"a","type":"table"}]}`, "duplicate"},
		{"empty id", `{"components":[{"id":"","type":"table"}]}`, "requires an id"},
		{"bad width", `{"components":[{"id":"a","type":"table","width":"third"}]}`, "width"},
		{"empty y field", `{"components":[{"id":"a","type":"bar_chart","xField":"category","yFields":[""]}]}`, "empty yFields"},
		{"missing x", `{"components":[{"id":"a","type":"bar_chart","yFields":["total"]}]}`, "requires xField"},
		{"missing y", `{"components":[{"id":"a","type":"bar_chart","xField":"category"}]}`, "requires a value field"},
		{"pie multiple y", `{"components":[{"id":"a","type":"pie_chart","xField":"category","yFields":["a","b"]}]}`, "exactly one"},
		{"empty metric", `{"components":[{"id":"a","type":"metric_cards","metrics":[{"label":"Total"}]}]}`, "requires a field"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := ValidateTemplateConfig(tc.raw); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want %q", err, tc.want)
			}
		})
	}
	valid := `{"title":"Sales","dataPath":"rows","components":[{"id":"a","type":"pie_chart","xField":"category","yFields":["total"],"width":"half"},{"id":"b","type":"bar_chart","xField":"category","yFields":["sales","cost"],"stacked":true},{"id":"c","type":"metric_cards","metrics":[{"label":"Total","field":"total"}]},{"id":"d","type":"table","columns":["category"]}]}`
	if err := ValidateTemplateConfig(valid); err != nil {
		t.Fatalf("valid template rejected: %v", err)
	}
	if _, err := ComposeTemplateHTML(`{"components":[{"id":"a","type":"pie_chart","xField":"category","yFields":["total"]}]}`); err != nil {
		t.Fatalf("compose valid template: %v", err)
	}
}
