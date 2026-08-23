package projectcontext

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/ongyoo/gokub/internal/generator"
	"github.com/ongyoo/gokub/internal/manifest"
)

func TestBuildMapsDomainsAndFields(t *testing.T) {
	t.Setenv("GOKUB_SKIP_INSTALL", "1")
	root := t.TempDir()
	m := manifest.New("svc", "github.com/example/svc")
	m.Framework = "gin"
	m.Database = "pgx"
	if err := generator.NewProject(root, m); err != nil {
		t.Fatal(err)
	}
	project := filepath.Join(root, "svc")
	if err := generator.AddCRUD(project, "order", "customer:string,total:float64,paidAt:time", false, false); err != nil {
		t.Fatal(err)
	}

	ctx, err := Build(project)
	if err != nil {
		t.Fatal(err)
	}
	if ctx.Framework != "gin" || ctx.Database != "pgx" || ctx.HandlerStyle != "explicit" {
		t.Fatalf("stack wrong: %+v", ctx)
	}
	byName := map[string]Domain{}
	for _, d := range ctx.Domains {
		byName[d.Name] = d
	}
	order, ok := byName["order"]
	if !ok {
		t.Fatalf("order domain missing: %+v", ctx.Domains)
	}
	if order.Route != "/api/orders" {
		t.Errorf("route = %q", order.Route)
	}
	want := []string{"Customer", "Total", "PaidAt"}
	if len(order.Fields) != len(want) {
		t.Fatalf("fields = %v, want %v", order.Fields, want)
	}
	for i, f := range want {
		if order.Fields[i] != f {
			t.Errorf("field %d = %q, want %q", i, order.Fields[i], f)
		}
	}
	// Managed and Query-struct fields must not leak in.
	for _, f := range order.Fields {
		if f == "ID" || f == "CreatedAt" || f == "Page" || f == "Search" {
			t.Errorf("leaked non-entity field %q", f)
		}
	}
}

func TestBuildNoneDatabaseNoDomainsHint(t *testing.T) {
	t.Setenv("GOKUB_SKIP_INSTALL", "1")
	root := t.TempDir()
	m := manifest.New("svc", "github.com/example/svc")
	m.Database = "none"
	if err := generator.NewProject(root, m); err != nil {
		t.Fatal(err)
	}
	ctx, err := Build(filepath.Join(root, "svc"))
	if err != nil {
		t.Fatal(err)
	}
	if ctx.Database != "none" {
		t.Errorf("database = %q", ctx.Database)
	}
	// The example domain ships by default, so there is at least one.
	if len(ctx.Domains) == 0 {
		t.Error("expected the example domain")
	}
	if _, err := os.Stat(filepath.Join(root, "svc", "pkg", "database")); err == nil {
		t.Error("none project should have no pkg/database")
	}
}
