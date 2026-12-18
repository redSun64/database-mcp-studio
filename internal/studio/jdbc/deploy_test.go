package jdbc

import "testing"

func TestTargetBoundaries(t *testing.T) {
	for _, tc := range []struct {
		prefix, target string
		ok             bool
	}{
		{"jdbc:pg://db", "jdbc:pg://db/demo", true},
		{"jdbc:pg://db", "jdbc:pg://db2/demo", false},
		{"jdbc:pg://db", "jdbc:pg://db@other/demo", false},
		{"jdbc:pg://db:12/", "jdbc:pg://db:123/demo", false},
		{"jdbc:pg://db:12/", "jdbc:pg://db:12/demo", true},
		{"jdbc:pg://db/a", "jdbc:pg://db/ab", false},
		{"jdbc:pg://db/a", "jdbc:pg://db/a?ssl=true", true},
		{"jdbc:h2:mem:", "jdbc:h2:mem:demo", true},
		{"jdbc:h2:file:", "jdbc:h2:file:./demo", true},
		{"jdbc:h2:mem:demo", "jdbc:h2:mem:demo2", false},
	} {
		d := Deployment{AllowedTargets: []string{tc.prefix}}
		if err := d.validateURLTarget(tc.target); (err == nil) != tc.ok {
			t.Errorf("%s for %s: %v", tc.prefix, tc.target, err)
		}
	}
}
