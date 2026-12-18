package config

import "testing"

func TestMongoReadOnlyStages(t *testing.T) {
	for _, tc := range []struct {
		pipeline string
		write    bool
	}{
		{`[{"$project":{"value":"$out","name":"$merge"}}]`, false},
		{`[{"$project":{"value":"$out","name":{{.name}}}}]`, false},
		{`[{"$out":"results"}]`, true},
		{`[{"\u0024merge":"results"}]`, true},
		{`[{"$merge":{{.name}}}]`, true},
	} {
		cfg := map[string]any{"pipelinePayload": tc.pipeline, "readOnly": false}
		err := EnforceReadOnlyToolConfig("mongodb-aggregate", cfg)
		if (err != nil) != tc.write || (!tc.write && cfg["readOnly"] != true) {
			t.Errorf("pipeline %s: readOnly=%v, err=%v", tc.pipeline, cfg["readOnly"], err)
		}
	}
	if err := EnforceReadOnlyToolConfig("mongodb-aggregate", nil); err == nil {
		t.Error("missing aggregate config accepted")
	}
}
