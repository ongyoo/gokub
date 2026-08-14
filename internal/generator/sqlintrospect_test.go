package generator

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/ongyoo/gokub/internal/manifest"
)

func TestParseCreateTable(t *testing.T) {
	sql := `
-- payment table
CREATE TABLE IF NOT EXISTS public.payments (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    customer_name VARCHAR(255) NOT NULL,
    amount NUMERIC(12,2) NOT NULL,
    currency CHAR(3) NOT NULL,
    reference TEXT,
    paid_at TIMESTAMPTZ,
    metadata JSONB,
    is_refunded BOOLEAN NOT NULL DEFAULT false,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT uq_ref UNIQUE (reference)
);`
	table, fields, err := parseCreateTable(sql)
	if err != nil {
		t.Fatal(err)
	}
	if table != "payments" {
		t.Fatalf("table = %q", table)
	}
	if singularize(table) != "payment" {
		t.Fatalf("singularize = %q", singularize(table))
	}
	want := []struct {
		name     string
		goType   string
		optional bool
	}{
		{"CustomerName", "string", false},
		{"Amount", "float64", false},
		{"Currency", "string", false},
		{"Reference", "string", true},
		{"PaidAt", "time.Time", true},
		{"Metadata", "map[string]any", true},
		{"IsRefunded", "bool", false},
	}
	if len(fields) != len(want) {
		t.Fatalf("got %d fields, want %d: %+v", len(fields), len(want), fields)
	}
	for i, w := range want {
		f := fields[i]
		if f.Name != w.name || f.GoType != w.goType || f.Optional != w.optional {
			t.Errorf("field %d = {%s %s optional=%v}, want {%s %s optional=%v}", i, f.Name, f.GoType, f.Optional, w.name, w.goType, w.optional)
		}
	}
}

func TestParseCreateTableErrors(t *testing.T) {
	if _, _, err := parseCreateTable("SELECT 1"); err == nil {
		t.Fatal("expected error for non-DDL")
	}
	if _, _, err := parseCreateTable("CREATE TABLE t (id UUID PRIMARY KEY, created_at TIMESTAMPTZ)"); err == nil {
		t.Fatal("expected error when only managed columns present")
	}
}

func TestAddCRUDFromSQLBuilds(t *testing.T) {
	if os.Getenv("GOKUB_E2E") == "" {
		t.Skip("set GOKUB_E2E=1 to run")
	}
	m := manifest.New("svc", "github.com/example/svc")
	m.Framework = "fiber-v2"
	m.Database = "pgx"
	root := t.TempDir()
	if err := NewProject(root, m); err != nil {
		t.Fatal(err)
	}
	project := filepath.Join(root, "svc")
	sql := `CREATE TABLE invoices (
		id UUID PRIMARY KEY,
		customer_name TEXT NOT NULL,
		total NUMERIC(10,2) NOT NULL,
		note TEXT,
		created_at TIMESTAMPTZ,
		updated_at TIMESTAMPTZ
	);`
	name, err := AddCRUDFromSQL(project, "", sql, false, false)
	if err != nil {
		t.Fatal(err)
	}
	if name != "invoice" {
		t.Fatalf("resolved name = %q", name)
	}
	if _, err := os.Stat(filepath.Join(project, "internal", "invoice", "model.go")); err != nil {
		t.Fatalf("model not generated: %v", err)
	}
	for _, args := range [][]string{{"mod", "tidy"}, {"build", "./..."}, {"vet", "./..."}, {"test", "./..."}} {
		cmd := exec.Command("go", args...)
		cmd.Dir = project
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("go %v:\n%s", args, out)
		}
	}
}
