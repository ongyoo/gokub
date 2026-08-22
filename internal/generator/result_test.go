package generator

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ongyoo/gokub/internal/manifest"
)

func TestResultStyleHandlerShape(t *testing.T) {
	fields, _ := parseFields("title:string,total:float64")
	src := kitResultHandler("github.com/example/svc", "fiber-v2", "order", "Order", fieldAssignments(fields))
	for _, want := range []string{
		`"github.com/example/svc/pkg/result"`,
		"result.FlatMap(parseOrderBody(c)",
		"func respond[T any](c *fiber.Ctx",
		"result.BadRequest(",
		"errors.Is(err, ErrNotFound)",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("result handler missing %q", want)
		}
	}
	// The old explicit-only FlatMap3 arity smell must not appear.
	if strings.Contains(src, "FlatMap3") {
		t.Error("result handler should not use FlatMap3")
	}
}

func TestResultStyleBuilds(t *testing.T) {
	if os.Getenv("GOKUB_E2E") == "" {
		t.Skip("set GOKUB_E2E=1 to run")
	}
	for _, framework := range []string{"gin", "fiber", "fiber-v2", "echo"} {
		t.Run(framework, func(t *testing.T) {
			m := manifest.New("svc", "github.com/example/svc")
			m.Framework = framework
			m.Database = "pgx"
			m.HandlerStyle = "result"
			root := t.TempDir()
			if err := NewProject(root, m); err != nil {
				t.Fatal(err)
			}
			project := filepath.Join(root, "svc")
			if _, err := os.Stat(filepath.Join(project, "pkg", "result", "result.go")); err != nil {
				t.Fatalf("pkg/result not generated: %v", err)
			}
			// A domain added afterwards must also use the result style.
			if err := AddCRUD(project, "order", "title:string,total:float64", false, false); err != nil {
				t.Fatal(err)
			}
			handler, _ := os.ReadFile(filepath.Join(project, "internal", "order", "handler.go"))
			if !strings.Contains(string(handler), "result.FlatMap") {
				t.Error("added domain did not use the result style")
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
