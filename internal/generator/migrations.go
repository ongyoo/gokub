package generator

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// migrationTool returns "goose" when the project depends on pressly/goose,
// otherwise "migrate" (golang-migrate).
func migrationTool(root string) string {
	if content, err := os.ReadFile(filepath.Join(root, "go.mod")); err == nil {
		if strings.Contains(string(content), "github.com/pressly/goose") {
			return "goose"
		}
	}
	return "migrate"
}

// nextMigrationVersion returns a zero-padded sequence number one past the highest
// existing migration in dir.
func nextMigrationVersion(dir string) string {
	max := 0
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		name := e.Name()
		if i := strings.IndexAny(name, "_."); i > 0 {
			n := 0
			if _, err := fmt.Sscanf(name[:i], "%d", &n); err == nil && n > max {
				max = n
			}
		}
	}
	return fmt.Sprintf("%06d", max+1)
}

// createTableSQL renders a CREATE TABLE statement for a domain.
func createTableSQL(table string, fields []Field) string {
	var b strings.Builder
	fmt.Fprintf(&b, "CREATE TABLE IF NOT EXISTS %s (\n", table)
	b.WriteString("    id TEXT PRIMARY KEY,\n")
	for _, f := range fields {
		def := "    " + f.Column + " " + f.SQLType
		if !f.Optional {
			def += " NOT NULL"
		}
		if f.Refs != "" {
			def += " REFERENCES " + f.Refs + "(id)"
		}
		b.WriteString(def + ",\n")
	}
	b.WriteString("    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),\n")
	b.WriteString("    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()\n")
	b.WriteString(");")
	return b.String()
}

// writeCRUDMigration writes SQL migration files for a domain table when the
// database is SQL (postgres/pgx). MongoDB is skipped. golang-migrate uses split
// up/down files; goose uses a single annotated file.
func writeCRUDMigration(root, database, name string, fields []Field) error {
	if database != "postgres" && database != "pgx" {
		return nil
	}
	dir := filepath.Join(root, "migrations")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	table := featureName(name) + "s"
	version := nextMigrationVersion(dir)
	up := createTableSQL(table, fields)
	down := "DROP TABLE IF EXISTS " + table + ";"

	if migrationTool(root) == "goose" {
		content := "-- +goose Up\n" + up + "\n\n-- +goose Down\n" + down + "\n"
		return writeNew(filepath.Join(dir, version+"_create_"+table+".sql"), content)
	}
	base := version + "_create_" + table
	if err := writeNew(filepath.Join(dir, base+".up.sql"), up+"\n"); err != nil {
		return err
	}
	return writeNew(filepath.Join(dir, base+".down.sql"), down+"\n")
}
