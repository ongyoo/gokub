package generator

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/ongyoo/gokub/internal/manifest"
)

func TestNoneDatabaseGeneratesNoDB(t *testing.T) {
	if os.Getenv("GOKUB_E2E") == "" {
		t.Skip("set GOKUB_E2E=1 to run")
	}
	for _, framework := range []string{"gin", "fiber", "fiber-v2", "echo"} {
		t.Run(framework, func(t *testing.T) {
			m := manifest.New("svc", "github.com/example/svc")
			m.Framework = framework
			m.Database = "none"
			root := t.TempDir()
			if err := NewProject(root, m); err != nil {
				t.Fatal(err)
			}
			project := filepath.Join(root, "svc")

			// No database artifacts should exist.
			for _, absent := range []string{"pkg/database", "docker-compose.yml", "migrations"} {
				if _, err := os.Stat(filepath.Join(project, filepath.FromSlash(absent))); err == nil {
					t.Errorf("expected %s to be absent for database=none", absent)
				}
			}
			// A CRUD domain added afterwards must also stay database-free.
			if err := AddCRUD(project, "order", "title:string,total:float64", false, false); err != nil {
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
