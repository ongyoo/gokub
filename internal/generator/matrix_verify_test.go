package generator

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/ongyoo/gokub/internal/manifest"
)

// TestMatrixBuilds generates every framework x database combination and compiles
// it. Network-heavy (go mod tidy); run explicitly with GOKUB_E2E=1.
func TestMatrixBuilds(t *testing.T) {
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
