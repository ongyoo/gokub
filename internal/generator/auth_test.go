package generator

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ongyoo/gokub/internal/manifest"
)

func TestCRUDWiringSnippetAuth(t *testing.T) {
	plain := CRUDWiringSnippet("github.com/example/svc", "order", "postgres", false)
	if strings.Contains(plain, "RequireAuth") {
		t.Errorf("plain snippet should not require auth:\n%s", plain)
	}
	guarded := CRUDWiringSnippet("github.com/example/svc", "order", "postgres", true)
	if !strings.Contains(guarded, "middleware.RequireAuth()") {
		t.Errorf("auth snippet missing RequireAuth:\n%s", guarded)
	}
}

func TestAddCRUDAuthBuilds(t *testing.T) {
	if os.Getenv("GOKUB_E2E") == "" {
		t.Skip("set GOKUB_E2E=1 to run")
	}
	for _, framework := range []string{"gin", "fiber", "fiber-v2", "echo"} {
		t.Run(framework, func(t *testing.T) {
			m := manifest.New("svc", "github.com/example/svc")
			m.Framework = framework
			m.Database = "pgx"
			root := t.TempDir()
			if err := NewProject(root, m); err != nil {
				t.Fatal(err)
			}
			project := filepath.Join(root, "svc")
			if err := AddCRUD(project, "order", "title:string,total:float64", true, false); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(filepath.Join(project, "pkg", "auth", "auth.go")); err != nil {
				t.Fatalf("auth core not generated: %v", err)
			}
			if _, err := os.Stat(filepath.Join(project, "pkg", "middleware", framework, "auth.go")); err != nil {
				t.Fatalf("auth middleware not generated: %v", err)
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
