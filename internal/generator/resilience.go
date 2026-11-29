package generator

import (
	"embed"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/ongyoo/gokub/internal/manifest"
)

// resilienceFS holds the resilience kit. The sources are real Go (with their
// own tests) kept as .tmpl so they are not compiled into the CLI.
//
//go:embed resilience/*.tmpl
var resilienceFS embed.FS

// resilienceCore are the framework-agnostic files written to pkg/resilience.
var resilienceCore = []string{"doc.go", "breaker.go", "ratelimit.go", "readiness.go", "http.go", "resilience_test.go"}

// addResilience writes pkg/resilience and, when the project has a framework
// middleware package, the matching RateLimit/Shed middleware. Existing files
// are never overwritten.
func addResilience(root string) error {
	for _, name := range resilienceCore {
		content, err := resilienceFS.ReadFile("resilience/" + name + ".tmpl")
		if err != nil {
			return err
		}
		if err := writeNew(filepath.Join(root, "pkg", "resilience", name), string(content)); err != nil {
			return err
		}
	}
	m, err := manifest.Read(filepath.Join(root, manifest.FileName))
	if err != nil {
		return nil // adopted project without a readable manifest: core only
	}
	dir := filepath.Join(root, "pkg", "middleware", m.Framework)
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return nil
	}
	content, err := resilienceFS.ReadFile("resilience/middleware_" + m.Framework + ".go.tmpl")
	if err != nil {
		return nil // framework without a resilience middleware template
	}
	module := m.Module
	if goMod, err := os.ReadFile(filepath.Join(root, "go.mod")); err == nil {
		for _, line := range strings.Split(string(goMod), "\n") {
			if fields := strings.Fields(line); len(fields) >= 2 && fields[0] == "module" {
				module = fields[1]
			}
		}
	}
	if module == "" {
		return fmt.Errorf("resilience middleware: module path unknown")
	}
	return writeNew(filepath.Join(dir, "resilience.go"), strings.ReplaceAll(string(content), "{{MODULE}}", module))
}
