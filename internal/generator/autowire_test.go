package generator

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ongyoo/gokub/internal/manifest"
)

func TestAutoWireDomain(t *testing.T) {
	t.Setenv("GOKUB_SKIP_INSTALL", "1")
	root := t.TempDir()
	m := manifest.New("svc", "github.com/example/svc")
	m.Framework = "gin"
	m.Database = "pgx"
	if err := NewProject(root, m); err != nil {
		t.Fatal(err)
	}
	project := filepath.Join(root, "svc")
	mainPath := filepath.Join(project, "cmd", "svc-service", "main.go")

	if err := AddCRUD(project, "order", "customer:string,total:float64", false, false); err != nil {
		t.Fatal(err)
	}
	wired, err := AutoWireDomain(project, "order", false)
	if err != nil {
		t.Fatal(err)
	}
	if wired == "" {
		t.Fatal("expected the domain to be wired")
	}
	// Idempotent: a second call must not add a duplicate Register.
	if _, err := AutoWireDomain(project, "order", false); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(mainPath)
	src := string(data)
	if n := strings.Count(src, "order.Register(server.API(), deps)"); n != 1 {
		t.Fatalf("expected exactly one order.Register call, got %d:\n%s", n, src)
	}
	if !strings.Contains(src, `"github.com/example/svc/internal/order"`) {
		t.Error("main.go missing the order import")
	}
	if !strings.Contains(src, "// gokub:register") {
		t.Error("marker must survive for the next domain")
	}

	// An auth domain wires the middleware and its import too.
	if err := AddCRUD(project, "invoice", "amount:float64", true, false); err != nil {
		t.Fatal(err)
	}
	if _, err := AutoWireDomain(project, "invoice", true); err != nil {
		t.Fatal(err)
	}
	data, _ = os.ReadFile(mainPath)
	src = string(data)
	if !strings.Contains(src, "invoice.Register(server.API(), deps, middleware.RequireAuth())") {
		t.Errorf("auth domain not wired with middleware:\n%s", src)
	}

	if os.Getenv("GOKUB_E2E") != "" {
		for _, args := range [][]string{{"mod", "tidy"}, {"build", "./..."}, {"vet", "./..."}} {
			cmd := exec.Command("go", args...)
			cmd.Dir = project
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("go %v:\n%s", args, out)
			}
		}
	}
}

func TestAutoWireDomainNoMarkerFallback(t *testing.T) {
	t.Setenv("GOKUB_SKIP_INSTALL", "1")
	root := t.TempDir()
	m := manifest.New("svc", "github.com/example/svc")
	if err := NewProject(root, m); err != nil {
		t.Fatal(err)
	}
	project := filepath.Join(root, "svc")
	mainPath := filepath.Join(project, "cmd", "svc-service", "main.go")
	// Simulate a hand-edited main without the marker.
	data, _ := os.ReadFile(mainPath)
	stripped := strings.Replace(string(data), "// gokub:register", "", 1)
	if err := os.WriteFile(mainPath, []byte(stripped), 0o644); err != nil {
		t.Fatal(err)
	}
	wired, err := AutoWireDomain(project, "order", false)
	if err != nil {
		t.Fatal(err)
	}
	if wired != "" {
		t.Fatal("expected fallback (no wiring) when the marker is absent")
	}
}
