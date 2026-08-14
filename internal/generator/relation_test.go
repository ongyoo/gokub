package generator

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ongyoo/gokub/internal/manifest"
)

func TestParseFieldsRelation(t *testing.T) {
	fields, err := parseFields("title:string,customer:belongsTo=customers,category:ref=categories?")
	if err != nil {
		t.Fatal(err)
	}
	if len(fields) != 3 {
		t.Fatalf("got %d fields", len(fields))
	}
	fk := fields[1]
	if fk.Name != "CustomerID" || fk.Column != "customer_id" || fk.JSONName != "customerId" {
		t.Errorf("fk naming: %+v", fk)
	}
	if fk.Refs != "customers" || fk.Optional {
		t.Errorf("fk refs/optional: %+v", fk)
	}
	if fk.Validate != "required" {
		t.Errorf("fk validate: %q", fk.Validate)
	}
	opt := fields[2]
	if opt.Refs != "categories" || !opt.Optional || opt.Column != "category_id" {
		t.Errorf("optional fk: %+v", opt)
	}

	// Search must skip FK columns and pick the free-text title.
	if got := searchColumn(fields); got != "title" {
		t.Errorf("searchColumn = %q, want title", got)
	}

	// Migration DDL must carry the foreign-key constraint.
	ddl := createTableSQL("orders", fields)
	if !strings.Contains(ddl, "customer_id TEXT NOT NULL REFERENCES customers(id)") {
		t.Errorf("missing FK in DDL:\n%s", ddl)
	}
	if !strings.Contains(ddl, "category_id TEXT REFERENCES categories(id)") {
		t.Errorf("missing optional FK in DDL:\n%s", ddl)
	}

	// gorm model tag must index the FK.
	model := modelFieldLines(fields, "postgres")
	if !strings.Contains(model, "CustomerID string") || !strings.Contains(model, "index") {
		t.Errorf("missing gorm index:\n%s", model)
	}
}

func TestAddCRUDRelationBuilds(t *testing.T) {
	if os.Getenv("GOKUB_E2E") == "" {
		t.Skip("set GOKUB_E2E=1 to run")
	}
	for _, framework := range []string{"gin", "fiber", "fiber-v2", "echo"} {
		for _, database := range []string{"postgres", "pgx", "mongodb"} {
			t.Run(framework+"-"+database, func(t *testing.T) {
				m := manifest.New("svc", "github.com/example/svc")
				m.Framework = framework
				m.Database = database
				root := t.TempDir()
				if err := NewProject(root, m); err != nil {
					t.Fatal(err)
				}
				project := filepath.Join(root, "svc")
				if err := AddCRUD(project, "order", "title:string,customer:belongsTo=customers,total:float64", false, false); err != nil {
					t.Fatal(err)
				}
				for _, args := range [][]string{{"mod", "tidy"}, {"build", "./..."}, {"vet", "./..."}, {"test", "./..."}} {
					cmd := exec.Command("go", args...)
					cmd.Dir = project
					if out, err := cmd.CombinedOutput(); err != nil {
						t.Fatalf("go %v:\n%s", args, out)
					}
				}
			})
		}
	}
}

func TestParseCreateTableDetectsFK(t *testing.T) {
	_, fields, err := parseCreateTable(`CREATE TABLE line_items (
		id TEXT PRIMARY KEY,
		order_id TEXT NOT NULL REFERENCES orders(id),
		quantity INTEGER NOT NULL
	)`)
	if err != nil {
		t.Fatal(err)
	}
	if fields[0].Refs != "orders" {
		t.Errorf("expected FK to orders, got %+v", fields[0])
	}
}
