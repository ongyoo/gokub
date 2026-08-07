package generator

import (
	"fmt"
	"regexp"
	"strings"
)

// createTableRe captures the table name and the parenthesized column body of a
// single CREATE TABLE statement (Postgres/MySQL flavors, case-insensitive).
var createTableRe = regexp.MustCompile(`(?is)create\s+table\s+(?:if\s+not\s+exists\s+)?([^\s(]+)\s*\((.*)\)[^)]*;?\s*$`)

// referencesRe captures the target table of a column-level REFERENCES clause.
var referencesRe = regexp.MustCompile(`(?i)references\s+([^\s(]+)`)

// managedColumns are supplied by GOKUB itself and never become domain fields.
var managedColumns = map[string]bool{
	"id":         true,
	"created_at": true,
	"updated_at": true,
	"deleted_at": true,
}

// sqlColumnLeaders mark lines that are table constraints, not columns.
var sqlColumnLeaders = map[string]bool{
	"primary": true, "foreign": true, "constraint": true,
	"unique": true, "check": true, "index": true, "key": true, "exclude": true,
}

// sqlTypeToField maps a normalized SQL base type to a Go type, canonical SQL
// type, and default validator rule.
var sqlTypeToField = map[string]struct {
	goType   string
	sqlType  string
	validate string
}{
	"text": {"string", "TEXT", ""}, "varchar": {"string", "TEXT", ""},
	"character": {"string", "TEXT", ""}, "char": {"string", "TEXT", ""},
	"bpchar": {"string", "TEXT", ""}, "citext": {"string", "TEXT", ""},
	"name":     {"string", "TEXT", ""},
	"uuid":     {"string", "TEXT", "uuid4"},
	"smallint": {"int", "INTEGER", ""}, "int2": {"int", "INTEGER", ""},
	"integer": {"int", "INTEGER", ""}, "int": {"int", "INTEGER", ""},
	"int4": {"int", "INTEGER", ""}, "serial": {"int", "INTEGER", ""},
	"serial4": {"int", "INTEGER", ""},
	"bigint":  {"int64", "BIGINT", ""}, "int8": {"int64", "BIGINT", ""},
	"bigserial": {"int64", "BIGINT", ""}, "serial8": {"int64", "BIGINT", ""},
	"numeric": {"float64", "DOUBLE PRECISION", ""}, "decimal": {"float64", "DOUBLE PRECISION", ""},
	"real": {"float64", "DOUBLE PRECISION", ""}, "float4": {"float64", "DOUBLE PRECISION", ""},
	"float": {"float64", "DOUBLE PRECISION", ""}, "float8": {"float64", "DOUBLE PRECISION", ""},
	"double": {"float64", "DOUBLE PRECISION", ""}, "money": {"float64", "DOUBLE PRECISION", ""},
	"boolean": {"bool", "BOOLEAN", ""}, "bool": {"bool", "BOOLEAN", ""},
	"timestamp": {"time.Time", "TIMESTAMPTZ", ""}, "timestamptz": {"time.Time", "TIMESTAMPTZ", ""},
	"date": {"time.Time", "TIMESTAMPTZ", ""}, "time": {"time.Time", "TIMESTAMPTZ", ""},
	"timetz": {"time.Time", "TIMESTAMPTZ", ""},
	"json":   {"map[string]any", "JSONB", ""}, "jsonb": {"map[string]any", "JSONB", ""},
}

// parseCreateTable parses a single CREATE TABLE statement into its table name
// and the domain fields (excluding GOKUB-managed id/created_at/updated_at).
func parseCreateTable(sqlText string) (string, []Field, error) {
	sqlText = stripSQLComments(sqlText)
	m := createTableRe.FindStringSubmatch(strings.TrimSpace(sqlText))
	if m == nil {
		return "", nil, fmt.Errorf("no CREATE TABLE statement found")
	}
	table := unquoteIdent(strings.TrimSpace(m[1]))
	if idx := strings.LastIndex(table, "."); idx >= 0 {
		table = table[idx+1:] // drop schema qualifier
	}

	var fields []Field
	for _, col := range splitTopLevel(m[2]) {
		col = strings.TrimSpace(col)
		if col == "" {
			continue
		}
		tokens := strings.Fields(col)
		if len(tokens) < 2 {
			continue
		}
		lead := strings.ToLower(strings.Trim(tokens[0], "\"`"))
		if sqlColumnLeaders[lead] {
			continue
		}
		name := unquoteIdent(tokens[0])
		if managedColumns[strings.ToLower(name)] {
			continue
		}
		def, ok := sqlTypeToField[normalizeSQLType(tokens[1])]
		if !ok {
			continue // skip columns whose type GOKUB cannot map
		}
		upper := strings.ToUpper(col)
		optional := !strings.Contains(upper, "NOT NULL") && !strings.Contains(upper, "PRIMARY KEY")
		validate := def.validate
		if !optional {
			if validate == "" {
				validate = "required"
			} else {
				validate = "required," + validate
			}
		}
		goName := fieldName(name)
		refs := ""
		if rm := referencesRe.FindStringSubmatch(col); rm != nil {
			refs = unquoteIdent(rm[1])
			if idx := strings.LastIndex(refs, "."); idx >= 0 {
				refs = refs[idx+1:]
			}
			refs = strings.ToLower(refs)
		}
		fields = append(fields, Field{
			Name:     goName,
			JSONName: lowerFirst(goName),
			Column:   strings.ToLower(name),
			GoType:   def.goType,
			SQLType:  def.sqlType,
			Optional: optional,
			Validate: validate,
			Refs:     refs,
		})
	}
	if len(fields) == 0 {
		return "", nil, fmt.Errorf("table %q has no mappable columns", table)
	}
	return table, fields, nil
}

// normalizeSQLType lowercases a type token and drops any length/precision, so
// "VARCHAR(255)" and "NUMERIC(10,2)" become "varchar" and "numeric".
func normalizeSQLType(t string) string {
	t = strings.ToLower(strings.Trim(t, "\"`"))
	if i := strings.IndexByte(t, '('); i >= 0 {
		t = t[:i]
	}
	return t
}

func unquoteIdent(s string) string {
	return strings.Trim(strings.TrimSpace(s), "\"`[]")
}

// splitTopLevel splits on commas that are not nested inside parentheses.
func splitTopLevel(body string) []string {
	var parts []string
	depth := 0
	start := 0
	for i, r := range body {
		switch r {
		case '(':
			depth++
		case ')':
			depth--
		case ',':
			if depth == 0 {
				parts = append(parts, body[start:i])
				start = i + 1
			}
		}
	}
	parts = append(parts, body[start:])
	return parts
}

// stripSQLComments removes -- line comments so they cannot confuse the parser.
func stripSQLComments(s string) string {
	var b strings.Builder
	for _, line := range strings.Split(s, "\n") {
		if i := strings.Index(line, "--"); i >= 0 {
			line = line[:i]
		}
		b.WriteString(line)
		b.WriteByte('\n')
	}
	return b.String()
}

// singularize gives a best-effort singular resource name for a table name.
func singularize(table string) string {
	switch {
	case strings.HasSuffix(table, "ies") && len(table) > 3:
		return table[:len(table)-3] + "y"
	case strings.HasSuffix(table, "ses") && len(table) > 3:
		return table[:len(table)-2]
	case strings.HasSuffix(table, "s") && !strings.HasSuffix(table, "ss") && len(table) > 1:
		return table[:len(table)-1]
	}
	return table
}
