package generator

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ongyoo/gokub/internal/manifest"
)

func TestSeedFileSampleData(t *testing.T) {
	fields, _ := parseFields("title:string,qty:int,price:float64,active:bool,paidAt:time,meta:json")
	src := kitSeedFile("order", "Order", fields)
	for _, want := range []string{
		"func SampleData(n int) []Order",
		"func Seed(ctx context.Context, s Service, n int) error",
		`Title: fmt.Sprintf("title %d", i)`,
		"Qty: i,",
		"Price: float64(i),",
		"Active: i%2 == 0,",
		"PaidAt: time.Now().UTC(),",
		"Meta: map[string]any{},",
		"\"fmt\"",
		"\"time\"",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("seed source missing %q:\n%s", want, src)
		}
	}
}

func TestAddCRUDSeedBuilds(t *testing.T) {
	if os.Getenv("GOKUB_E2E") == "" {
		t.Skip("set GOKUB_E2E=1 to run")
	}
	for _, database := range []string{"postgres", "pgx", "mongodb"} {
		t.Run(database, func(t *testing.T) {
			m := manifest.New("svc", "github.com/example/svc")
			m.Framework = "gin"
			m.Database = database
			root := t.TempDir()
			if err := NewProject(root, m); err != nil {
				t.Fatal(err)
			}
			project := filepath.Join(root, "svc")
			if err := AddCRUD(project, "order", "title:string,qty:int,price:float64", false, true); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(filepath.Join(project, "internal", "order", "seed.go")); err != nil {
				t.Fatalf("seed.go not generated: %v", err)
			}
			if _, err := os.Stat(filepath.Join(project, "cmd", "seed-order", "main.go")); err != nil {
				t.Fatalf("seed cmd not generated: %v", err)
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
