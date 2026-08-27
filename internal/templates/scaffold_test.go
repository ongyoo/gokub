package templates

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestScaffoldPlaceholderizes(t *testing.T) {
	src := t.TempDir()
	writeFile(t, filepath.Join(src, "go.mod"), "module github.com/example/starter\n\ngo 1.26\n")
	writeFile(t, filepath.Join(src, "cmd", "starter-service", "main.go"),
		"package main\n\nimport _ \"github.com/example/starter/internal/x\"\n")
	writeFile(t, filepath.Join(src, ".gokub.yaml"), "project:\n  name: starter\n")
	writeFile(t, filepath.Join(src, ".env"), "SECRET=1\n")

	out := filepath.Join(t.TempDir(), "tmpl")
	module, name, err := Scaffold(src, out)
	if err != nil {
		t.Fatal(err)
	}
	if module != "github.com/example/starter" || name != "starter" {
		t.Fatalf("module/name = %q %q", module, name)
	}
	gomod, _ := os.ReadFile(filepath.Join(out, "go.mod"))
	if !strings.Contains(string(gomod), "module {{module}}") {
		t.Errorf("go.mod not rewritten:\n%s", gomod)
	}
	main, _ := os.ReadFile(filepath.Join(out, "cmd", "{{project_name}}-service", "main.go"))
	if main == nil || !strings.Contains(string(main), "{{module}}/internal/x") {
		t.Errorf("import path or cmd dir not rewritten: %s", main)
	}
	if _, err := os.Stat(filepath.Join(out, ".gokub.yaml")); err == nil {
		t.Error(".gokub.yaml should be excluded")
	}
	if _, err := os.Stat(filepath.Join(out, ".env")); err == nil {
		t.Error(".env should be excluded")
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestScaffoldCapturesConventions(t *testing.T) {
	src := t.TempDir()
	writeFile(t, filepath.Join(src, "go.mod"), "module github.com/example/svc\n\ngo 1.26\n\nrequire github.com/gofiber/fiber/v2 v2.0.0\nrequire github.com/jackc/pgx/v5 v5.0.0\n")
	writeFile(t, filepath.Join(src, "cmd", "svc-service", "main.go"), "package main\nfunc main() {}\n")
	out := filepath.Join(t.TempDir(), "tmpl")
	if _, _, err := Scaffold(src, out); err != nil {
		t.Fatal(err)
	}
	meta, ok := Conventions(out)
	if !ok {
		t.Fatal("expected conventions to be recorded")
	}
	if meta.Framework != "fiber-v2" || meta.Database != "pgx" {
		t.Errorf("detected %+v, want fiber-v2/pgx", meta)
	}
}
