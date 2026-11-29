package generator

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ongyoo/gokub/internal/manifest"
)

// The core is stdlib-only, so its shipped tests run offline in a bare module.
func TestResilienceCoreCompilesAndPasses(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go toolchain not on PATH")
	}
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example.com/r\n\ngo 1.22\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := addResilience(root); err != nil {
		t.Fatal(err)
	}
	for _, name := range resilienceCore {
		if _, err := os.Stat(filepath.Join(root, "pkg", "resilience", name)); err != nil {
			t.Fatalf("missing %s: %v", name, err)
		}
	}
	cmd := exec.Command("go", "test", "./...")
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generated resilience tests failed:\n%s", out)
	}
}

func TestResilienceNeverOverwrites(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "pkg", "resilience", "breaker.go")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("package resilience // mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := addResilience(root); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path); !strings.Contains(string(data), "// mine") {
		t.Fatal("existing file overwritten")
	}
}

func TestAddResilienceBuildsPerFramework(t *testing.T) {
	if os.Getenv("GOKUB_E2E") == "" {
		t.Skip("set GOKUB_E2E=1 to run")
	}
	for _, framework := range []string{"gin", "fiber", "fiber-v2", "echo"} {
		t.Run(framework, func(t *testing.T) {
			m := manifest.New("svc", "github.com/example/svc")
			m.Framework = framework
			root := t.TempDir()
			if err := NewProject(root, m); err != nil {
				t.Fatal(err)
			}
			project := filepath.Join(root, "svc")
			if err := AddFeature(project, "resilience", ""); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(filepath.Join(project, "pkg", "middleware", framework, "resilience.go")); err != nil {
				t.Fatalf("framework middleware not generated: %v", err)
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
