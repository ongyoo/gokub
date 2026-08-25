package generator

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ongyoo/gokub/internal/manifest"
)

func TestAddEndpoint(t *testing.T) {
	t.Setenv("GOKUB_SKIP_INSTALL", "1")
	root := t.TempDir()
	m := manifest.New("svc", "github.com/example/svc")
	m.Framework = "gin"
	m.Database = "pgx"
	if err := NewProject(root, m); err != nil {
		t.Fatal(err)
	}
	project := filepath.Join(root, "svc")

	if err := AddEndpoint(project, "example", "upsert", "POST", "/upsert"); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(project, "internal", "example")

	epSrc, _ := os.ReadFile(filepath.Join(dir, "upsert.go"))
	for _, want := range []string{"func (h Handler) Upsert(c *gin.Context)", "func (s *service) Upsert(ctx context.Context) (any, error)", "h.service.Upsert("} {
		if !strings.Contains(string(epSrc), want) {
			t.Errorf("upsert.go missing %q", want)
		}
	}
	svcSrc, _ := os.ReadFile(filepath.Join(dir, "service.go"))
	if !strings.Contains(string(svcSrc), "Upsert(ctx context.Context) (any, error)") {
		t.Error("service interface not extended with Upsert")
	}
	routerSrc, _ := os.ReadFile(filepath.Join(dir, "router.go"))
	if !strings.Contains(string(routerSrc), `group.POST("/upsert", h.Upsert)`) {
		t.Errorf("route not registered:\n%s", routerSrc)
	}

	if err := AddEndpoint(project, "missing-domain", "x", "GET", ""); err == nil {
		t.Error("expected error for a nonexistent domain")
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
