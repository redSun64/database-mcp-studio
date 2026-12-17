package router

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

var readOnlyForbiddenTokens = map[string]struct{}{
	"insert": {}, "update": {}, "delete": {}, "replace": {}, "merge": {},
	"create": {}, "alter": {}, "drop": {}, "truncate": {}, "rename": {},
	"grant": {}, "revoke": {}, "call": {}, "execute": {}, "exec": {}, "do": {},
	"copy": {}, "attach": {}, "detach": {}, "pragma": {}, "vacuum": {},
	"analyze": {}, "reindex": {}, "load": {}, "load_extension": {}, "handler": {},
	"lock": {}, "unlock": {}, "set": {}, "reset": {}, "begin": {}, "commit": {},
	"rollback": {}, "savepoint": {}, "release": {}, "into": {}, "outfile": {},
	"dumpfile": {}, "prepare": {}, "deallocate": {}, "listen": {}, "notify": {},
	"raise": {}, "discard": {}, "cluster": {}, "refresh": {}, "comment": {},
	"security": {}, "import": {}, "writefile": {}, "edit": {}, "fts3_tokenizer": {},
	"nextval": {}, "setval": {}, "get_lock": {}, "release_lock": {},
	"lo_import": {}, "lo_export": {}, "lo_unlink": {}, "lo_create": {}, "lo_write": {},
	"pg_terminate_backend": {}, "pg_cancel_backend": {},
}

// ValidateReadOnlySQL is a defense-in-depth check applied to SQL debug/test
// tools before execution. It rejects multiple statements and any write/DDL or
// session-control keyword outside string literals, quoted identifiers and SQL
// comments. Real read-only database enforcement (SQLite query_only / read-only
// accounts / read-only transactions) must still be configured by the operator.
func ValidateReadOnlySQL(dialect, statement string) error {
	if strings.TrimSpace(statement) == "" {
		return errors.New("SQL statement is empty")
	}
	tokens, statements, err := scanSQL(dialect, statement)
	if err != nil {
		return err
	}
	if statements > 1 {
		return errors.New("only a single read-only SQL statement is allowed")
	}
	if len(tokens) == 0 {
		return errors.New("SQL statement is empty")
	}
	first := strings.ToLower(tokens[0])
	switch first {
	case "select", "with", "values":
	default:
		return fmt.Errorf("only read-only SELECT queries are allowed in %s debug/test", dialect)
	}
	for _, tok := range tokens {
		if _, bad := readOnlyForbiddenTokens[strings.ToLower(tok)]; bad {
			return fmt.Errorf("write or unsafe SQL keyword %q is not allowed in read-only debug/test", tok)
		}
	}
	return nil
}

// validateReadOnlyTemplateParameters ensures template parameters cannot inject
// unvalidated SQL fragments into a debug/test statement. Each parameter must
// declare a non-empty allowedValues list and every allowed value must be a safe
// SQL fragment. Whitelist-based template parameters remain supported while the
// raw-statement-only validation bypass is closed.
func validateReadOnlyTemplateParameters(raw any, dialect string) error {
	if raw == nil {
		return nil
	}
	encoded, err := json.Marshal(raw)
	if err != nil {
		return fmt.Errorf("invalid templateParameters: %w", err)
	}
	var params []map[string]any
	if err := json.Unmarshal(encoded, &params); err != nil {
		return errors.New("templateParameters must be a list")
	}
	if len(params) == 0 {
		return nil
	}
	for _, param := range params {
		name, _ := param["name"].(string)
		allowedRaw, ok := param["allowedValues"]
		if !ok || allowedRaw == nil {
			return fmt.Errorf("template parameter %q requires allowedValues in read-only debug/test", name)
		}
		allowedEncoded, err := json.Marshal(allowedRaw)
		if err != nil {
			return fmt.Errorf("template parameter %q allowedValues: %w", name, err)
		}
		var allowed []any
		if err := json.Unmarshal(allowedEncoded, &allowed); err != nil || len(allowed) == 0 {
			return fmt.Errorf("template parameter %q requires a non-empty allowedValues whitelist in read-only debug/test", name)
		}
		for _, value := range allowed {
			switch typed := value.(type) {
			case string:
				if err := validateTemplateSQLValue(dialect, typed); err != nil {
					return fmt.Errorf("template parameter %q allowedValues: %w", name, err)
				}
			case float64, bool, nil:
			default:
				return fmt.Errorf("template parameter %q allowedValues must contain scalar values", name)
			}
		}
		if def, ok := param["default"]; ok {
			if typed, ok := def.(string); ok {
				if err := validateTemplateSQLValue(dialect, typed); err != nil {
					return fmt.Errorf("template parameter %q default: %w", name, err)
				}
			}
		}
	}
	return nil
}

func validateTemplateSQLValue(dialect, value string) error {
	for _, r := range value {
		if r < 0x20 && r != '\t' {
			return errors.New("control characters are not allowed in template values")
		}
	}
	if strings.ContainsAny(value, "'\"`;#") || strings.Contains(value, "--") || strings.Contains(value, "/*") || strings.Contains(value, "*/") {
		return errors.New("quotes, comments and statement separators are not allowed in template values for read-only debug/test")
	}
	tokens, statements, err := scanSQL(dialect, value)
	if err != nil {
		return err
	}
	if statements > 1 {
		return errors.New("template value must not contain multiple SQL statements")
	}
	for _, tok := range tokens {
		if _, bad := readOnlyForbiddenTokens[strings.ToLower(tok)]; bad {
			return fmt.Errorf("write or unsafe SQL keyword %q is not allowed in template values", tok)
		}
	}
	return nil
}

// sqlDialectForToolType extracts the database dialect from SQL tool types
// such as "mysql-sql" and "postgres-execute-sql".
func sqlDialectForToolType(toolType string) string {
	return strings.TrimSuffix(strings.TrimSuffix(toolType, "-execute-sql"), "-sql")
}

// scanSQL returns unquoted word tokens and the number of non-empty statements.
func scanSQL(dialect, input string) ([]string, int, error) {
	var tokens []string
	statements := 0
	hasContent := false
	i := 0
	n := len(input)
	isMySQL := strings.EqualFold(dialect, "mysql")
	for i < n {
		c := input[i]
		// SQL comments.
		if c == '-' && i+1 < n && input[i+1] == '-' {
			// MySQL only treats "--" as a comment when followed by
			// whitespace/control or end-of-input.
			if isMySQL {
				if i+2 < n {
					next := input[i+2]
					if next != ' ' && next != '\t' && next != '\r' && next != '\n' && next >= 0x20 {
						i++
						continue
					}
				}
			}
			i += 2
			for i < n && input[i] != '\n' {
				i++
			}
			continue
		}
		if c == '#' && isMySQL {
			i++
			for i < n && input[i] != '\n' {
				i++
			}
			continue
		}
		if c == '/' && i+1 < n && input[i+1] == '*' {
			// Reject MySQL/MariaDB executable comments such as /*!50000 ... */
			// and /*M!100100 ... */ which can hide executable SQL.
			if i+2 < n && (input[i+2] == '!' || (input[i+2] == 'M' && i+3 < n && input[i+3] == '!')) {
				return nil, 0, errors.New("executable SQL conditional comments are not allowed in read-only debug/test")
			}
			end := strings.Index(input[i+2:], "*/")
			if end < 0 {
				return nil, 0, errors.New("unterminated SQL block comment")
			}
			i += 2 + end + 2
			continue
		}
		if c == ';' {
			if hasContent {
				statements++
				hasContent = false
			}
			i++
			continue
		}
		if c == ' ' || c == '\t' || c == '\r' || c == '\n' {
			i++
			continue
		}
		hasContent = true
		// Quoted strings and identifiers do not contribute keyword tokens.
		if c == '\'' || c == '"' || c == '`' {
			quote := c
			i++
			closed := false
			for i < n {
				if input[i] == '\\' && quote != '`' && i+1 < n {
					i += 2
					continue
				}
				if input[i] == quote {
					if i+1 < n && input[i+1] == quote {
						i += 2
						continue
					}
					i++
					closed = true
					break
				}
				i++
			}
			if !closed {
				return nil, 0, errors.New("unterminated SQL quoted literal")
			}
			continue
		}
		if c == '[' {
			end := strings.IndexByte(input[i+1:], ']')
			if end < 0 {
				return nil, 0, errors.New("unterminated SQL bracket identifier")
			}
			i += 1 + end + 1
			continue
		}
		// PostgreSQL dollar-quoted strings.
		if c == '$' {
			if tag, ok := dollarTag(input[i:]); ok {
				delimiter := "$" + tag + "$"
				end := strings.Index(input[i+len(delimiter):], delimiter)
				if end < 0 {
					return nil, 0, errors.New("unterminated SQL dollar-quoted literal")
				}
				i += len(delimiter) + end + len(delimiter)
				continue
			}
		}
		// Word token including identifiers used by common SQL dialects.
		if isWordStart(c) {
			start := i
			i++
			for i < n && isWordPart(input[i]) {
				i++
			}
			tokens = append(tokens, input[start:i])
			continue
		}
		i++
	}
	if hasContent {
		statements++
	}
	return tokens, statements, nil
}

func isWordStart(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_'
}

func isWordPart(c byte) bool {
	return isWordStart(c) || (c >= '0' && c <= '9') || c == '$'
}

func dollarTag(s string) (string, bool) {
	if len(s) < 2 || s[0] != '$' {
		return "", false
	}
	for i := 1; i < len(s); i++ {
		c := s[i]
		if c == '$' {
			return s[1:i], true
		}
		if !isWordStart(c) && !(c >= '0' && c <= '9') {
			return "", false
		}
	}
	return "", false
}
