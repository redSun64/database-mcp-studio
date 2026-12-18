package router

import "github.com/googleapis/mcp-toolbox/internal/studio/sqlguard"

// The SQL read-only guard lives in internal/studio/sqlguard so both the API
// control plane and published runtime validation share one implementation.
func ValidateReadOnlySQL(dialect, statement string) error {
	return sqlguard.ValidateReadOnlySQL(dialect, statement)
}

func validateReadOnlyTemplateParameters(raw any, dialect string) error {
	return sqlguard.ValidateReadOnlyTemplateParameters(raw, dialect)
}

func sqlDialectForToolType(toolType string) string {
	return sqlguard.DialectForToolType(toolType)
}
