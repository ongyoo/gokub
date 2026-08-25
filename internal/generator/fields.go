package generator

import (
	"fmt"
	"strings"
)

// Field describes one column/attribute of a generated domain model.
type Field struct {
	Name     string // exported Go field name, e.g. Customer
	JSONName string // json/bson key, e.g. customer
	Column   string // snake_case DB column, e.g. customer
	GoType   string // Go type, e.g. string, int64, float64, bool, time.Time
	SQLType  string // SQL column type, e.g. TEXT, BIGINT
	Optional bool   // omitempty / nullable
	Validate string // go-playground/validator rule for the request DTO
	Refs     string // referenced table for a belongs-to foreign key, else ""
}

// fieldTypes maps a spec type keyword to Go/SQL types and a default validator.
var fieldTypes = map[string]struct {
	goType   string
	sqlType  string
	validate string
}{
	"string":  {"string", "TEXT", ""},
	"text":    {"string", "TEXT", ""},
	"int":     {"int", "INTEGER", ""},
	"int64":   {"int64", "BIGINT", ""},
	"float":   {"float64", "DOUBLE PRECISION", ""},
	"float64": {"float64", "DOUBLE PRECISION", ""},
	"bool":    {"bool", "BOOLEAN", ""},
	"time":    {"time.Time", "TIMESTAMPTZ", ""},
	"uuid":    {"string", "TEXT", "uuid4"},
	"json":    {"map[string]any", "JSONB", ""},
}

// defaultFields is used when the user does not pass --fields.
func defaultFields() []Field {
	return []Field{
		{Name: "Name", JSONName: "name", Column: "name", GoType: "string", SQLType: "TEXT", Validate: "required,min=2,max=120"},
		{Name: "Price", JSONName: "price", Column: "price", GoType: "float64", SQLType: "DOUBLE PRECISION", Validate: "gte=0"},
	}
}

// parseFields parses a spec like "customer:string,total:float64,note:string?,email:string:email".
func parseFields(spec string) ([]Field, error) {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return defaultFields(), nil
	}
	var fields []Field
	for _, raw := range strings.Split(spec, ",") {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		parts := strings.Split(raw, ":")
		if len(parts) < 2 {
			return nil, fmt.Errorf("field %q must be name:type[:validate]", raw)
		}
		name := strings.TrimSpace(parts[0])
		typeName := strings.TrimSpace(parts[1])
		optional := strings.HasSuffix(typeName, "?")
		typeName = strings.TrimSuffix(typeName, "?")
		if !resourceNamePattern.MatchString(name) {
			return nil, fmt.Errorf("field name %q must be a valid identifier", name)
		}
		if table, ok := relationTable(typeName); ok {
			fields = append(fields, relationField(name, table, optional))
			continue
		}
		def, ok := fieldTypes[typeName]
		if !ok {
			return nil, fmt.Errorf("field %q has unknown type %q", name, typeName)
		}
		validate := def.validate
		if len(parts) >= 3 && strings.TrimSpace(parts[2]) != "" {
			validate = strings.TrimSpace(parts[2])
		}
		// Booleans are never "required": go-playground/validator treats a false
		// bool as the zero value and rejects it, so a valid false would 400.
		if !optional && def.goType != "bool" {
			if validate == "" {
				validate = "required"
			} else if !strings.Contains(validate, "required") {
				validate = "required," + validate
			}
		}
		goName := fieldName(name)
		fields = append(fields, Field{
			Name:     goName,
			JSONName: lowerFirst(goName),
			Column:   snakeCase(name),
			GoType:   def.goType,
			SQLType:  def.sqlType,
			Optional: optional,
			Validate: validate,
		})
	}
	if len(fields) == 0 {
		return defaultFields(), nil
	}
	return fields, nil
}

// relationTable reports whether a spec type declares a belongs-to relation
// ("belongsTo=table" or "ref=table") and returns the referenced table. An empty
// table defaults later to the pluralized field name.
func relationTable(typeName string) (string, bool) {
	for _, prefix := range []string{"belongsTo=", "belongsto=", "ref=", "references="} {
		if strings.HasPrefix(typeName, prefix) {
			return strings.TrimSpace(strings.TrimPrefix(typeName, prefix)), true
		}
	}
	return "", false
}

// relationField builds a foreign-key field for a belongs-to relation: a
// <name>_id TEXT column referencing table(id).
func relationField(name, table string, optional bool) Field {
	base := exported(name)
	if table == "" {
		table = featureName(name) + "s"
	}
	validate := ""
	if !optional {
		validate = "required"
	}
	return Field{
		Name:     base + "ID",
		JSONName: lowerFirst(base) + "Id",
		Column:   snakeCase(name) + "_id",
		GoType:   "string",
		SQLType:  "TEXT",
		Optional: optional,
		Validate: validate,
		Refs:     table,
	}
}

// fieldName converts a spec name to an exported Go identifier, preserving
// camelCase (paidAt -> PaidAt) and title-casing snake/kebab (paid_at -> PaidAt).
func fieldName(name string) string {
	if strings.ContainsAny(name, "_-") {
		return exported(name)
	}
	return strings.ToUpper(name[:1]) + name[1:]
}

func lowerFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToLower(s[:1]) + s[1:]
}

func snakeCase(s string) string {
	var b strings.Builder
	for i, r := range s {
		if r >= 'A' && r <= 'Z' {
			if i > 0 {
				b.WriteByte('_')
			}
			b.WriteRune(r - 'A' + 'a')
		} else if r == '-' || r == ' ' {
			b.WriteByte('_')
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// modelFieldLines renders the entity struct fields (excluding ID and timestamps)
// with the tag style for the given database.
func modelFieldLines(fields []Field, database string) string {
	var b strings.Builder
	for _, f := range fields {
		tag := fmt.Sprintf("json:%q", f.JSONName+optionalOmit(f))
		switch database {
		case "mongodb":
			tag += fmt.Sprintf(" bson:%q", f.Column)
		case "postgres": // gorm
			gormTag := ""
			if !f.Optional {
				gormTag = "not null"
			}
			if f.Refs != "" {
				if gormTag != "" {
					gormTag += ";"
				}
				gormTag += "index"
			}
			if gormTag != "" {
				tag += fmt.Sprintf(" gorm:%q", gormTag)
			}
		}
		fmt.Fprintf(&b, "\t%s %s `%s`\n", f.Name, f.GoType, tag)
	}
	return strings.TrimRight(b.String(), "\n")
}

// requestFieldLines renders the request DTO fields with validate tags.
func requestFieldLines(fields []Field) string {
	var b strings.Builder
	for _, f := range fields {
		tag := fmt.Sprintf("json:%q", f.JSONName+optionalOmit(f))
		if f.Validate != "" {
			tag += fmt.Sprintf(" validate:%q", f.Validate)
		}
		fmt.Fprintf(&b, "\t%s %s `%s`\n", f.Name, f.GoType, tag)
	}
	return strings.TrimRight(b.String(), "\n")
}

// fieldAssignments renders "Field: req.Field," entries for building an entity
// from a request in the handler.
func fieldAssignments(fields []Field) string {
	parts := make([]string, 0, len(fields))
	for _, f := range fields {
		parts = append(parts, fmt.Sprintf("%s: req.%s", f.Name, f.Name))
	}
	return strings.Join(parts, ", ")
}

func optionalOmit(f Field) string {
	if f.Optional {
		return ",omitempty"
	}
	return ""
}

// searchColumn returns the first free-text string column to power List search,
// or "". Foreign-key columns are skipped — they hold identifiers, not text.
func searchColumn(fields []Field) string {
	for _, f := range fields {
		if f.GoType == "string" && f.Refs == "" {
			return f.Column
		}
	}
	return ""
}

// pgxColumnList: "id, customer, total, created_at, updated_at".
func pgxColumnList(fields []Field) string {
	cols := []string{"id"}
	for _, f := range fields {
		cols = append(cols, f.Column)
	}
	cols = append(cols, "created_at", "updated_at")
	return strings.Join(cols, ", ")
}

// pgxPlaceholders: "$1, $2, ..." for id + fields + created_at + updated_at.
func pgxPlaceholders(fields []Field) string {
	n := len(fields) + 3
	parts := make([]string, n)
	for i := 0; i < n; i++ {
		parts[i] = fmt.Sprintf("$%d", i+1)
	}
	return strings.Join(parts, ", ")
}

// pgxInsertArgs: "item.ID, item.Customer, ..., item.CreatedAt, item.UpdatedAt".
func pgxInsertArgs(fields []Field) string {
	parts := []string{"item.ID"}
	for _, f := range fields {
		parts = append(parts, "item."+f.Name)
	}
	parts = append(parts, "item.CreatedAt", "item.UpdatedAt")
	return strings.Join(parts, ", ")
}

// pgxScanTargets: "&item.ID, &item.Customer, ..., &item.CreatedAt, &item.UpdatedAt".
func pgxScanTargets(fields []Field) string {
	parts := []string{"&item.ID"}
	for _, f := range fields {
		parts = append(parts, "&item."+f.Name)
	}
	parts = append(parts, "&item.CreatedAt", "&item.UpdatedAt")
	return strings.Join(parts, ", ")
}

// pgxUpdateSet: "customer = $2, total = $3, ..., updated_at = $N" (id is $1).
func pgxUpdateSet(fields []Field) string {
	parts := []string{}
	i := 2
	for _, f := range fields {
		parts = append(parts, fmt.Sprintf("%s = $%d", f.Column, i))
		i++
	}
	parts = append(parts, fmt.Sprintf("updated_at = $%d", i))
	return strings.Join(parts, ", ")
}

// pgxUpdateArgs: "id, item.Customer, ..., item.UpdatedAt".
func pgxUpdateArgs(fields []Field) string {
	parts := []string{"id"}
	for _, f := range fields {
		parts = append(parts, "item."+f.Name)
	}
	parts = append(parts, "item.UpdatedAt")
	return strings.Join(parts, ", ")
}

// pgxApplyMap renders the map-to-entity assignment block for Update.
func pgxApplyMap(fields []Field) string {
	var b strings.Builder
	for _, f := range fields {
		switch f.GoType {
		case "int":
			fmt.Fprintf(&b, "\tif v, ok := updates[%q].(float64); ok {\n\t\titem.%s = int(v)\n\t}\n", f.JSONName, f.Name)
		case "int64":
			fmt.Fprintf(&b, "\tif v, ok := updates[%q].(float64); ok {\n\t\titem.%s = int64(v)\n\t}\n", f.JSONName, f.Name)
		case "float64":
			fmt.Fprintf(&b, "\tif v, ok := updates[%q].(float64); ok {\n\t\titem.%s = v\n\t}\n", f.JSONName, f.Name)
		case "bool":
			fmt.Fprintf(&b, "\tif v, ok := updates[%q].(bool); ok {\n\t\titem.%s = v\n\t}\n", f.JSONName, f.Name)
		case "time.Time":
			fmt.Fprintf(&b, "\tif v, ok := updates[%q].(string); ok {\n\t\tif t, perr := time.Parse(time.RFC3339, v); perr == nil {\n\t\t\titem.%s = t\n\t\t}\n\t}\n", f.JSONName, f.Name)
		case "map[string]any":
			fmt.Fprintf(&b, "\tif v, ok := updates[%q].(map[string]any); ok {\n\t\titem.%s = v\n\t}\n", f.JSONName, f.Name)
		default:
			fmt.Fprintf(&b, "\tif v, ok := updates[%q].(string); ok {\n\t\titem.%s = v\n\t}\n", f.JSONName, f.Name)
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

// sqlColumnDefs renders CREATE TABLE column definitions for the fields.
func sqlColumnDefs(fields []Field) string {
	parts := []string{}
	for _, f := range fields {
		def := f.Column + " " + f.SQLType
		if !f.Optional {
			def += " NOT NULL"
		}
		if f.Refs != "" {
			def += " REFERENCES " + f.Refs + "(id)"
		}
		parts = append(parts, def)
	}
	return strings.Join(parts, ", ")
}

// hasRequired reports whether any field is required (used to decide if an empty
// create body should be rejected with 400).
func hasRequired(fields []Field) bool {
	for _, f := range fields {
		// Match the validator: only fields carrying "required" reject an empty
		// body, so a bool-only domain does not emit a bogus 400 test.
		if strings.Contains(f.Validate, "required") {
			return true
		}
	}
	return false
}

// sampleJSONValue returns a JSON literal that satisfies the field's validator.
func sampleJSONValue(f Field) string {
	switch f.GoType {
	case "int", "int64":
		return "1"
	case "float64":
		return "1.5"
	case "bool":
		return "true"
	case "time.Time":
		return `"2024-01-01T00:00:00Z"`
	case "map[string]any":
		return "{}"
	default: // string / uuid
		// oneof=a b c → the first allowed value, so the fixture passes validation.
		if idx := strings.Index(f.Validate, "oneof="); idx >= 0 {
			opts := strings.Fields(f.Validate[idx+len("oneof="):])
			if len(opts) > 0 {
				first := strings.TrimRight(opts[0], ",") // stop at the next rule
				return `"` + first + `"`
			}
		}
		if strings.Contains(f.Validate, "email") {
			return `"user@example.com"`
		}
		if strings.Contains(f.Validate, "uuid") {
			return `"550e8400-e29b-41d4-a716-446655440000"`
		}
		return `"example"`
	}
}

// sampleJSONBody builds a valid create request body from the required fields.
func sampleJSONBody(fields []Field) string {
	parts := []string{}
	for _, f := range fields {
		if f.Optional {
			continue
		}
		parts = append(parts, fmt.Sprintf("%q:%s", f.JSONName, sampleJSONValue(f)))
	}
	return "{" + strings.Join(parts, ",") + "}"
}
