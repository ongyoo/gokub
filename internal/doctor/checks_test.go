package doctor

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ongyoo/gokub/internal/manifest"
)

func writeFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for path, content := range files {
		full := filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDriftWarnsOnDirectDependencyMissingFromManifest(t *testing.T) {
	root := t.TempDir()
	m := manifest.New("svc", "example.com/svc")
	writeFiles(t, root, map[string]string{"go.mod": `module example.com/svc

go 1.26

require github.com/redis/go-redis/v9 v9.7.0

require (
	github.com/jackc/pgx/v5 v5.7.0
	github.com/segmentio/kafka-go v0.4.47 // indirect
)
`})
	result := driftResult(root, m)
	if !result.OK || !result.Warning || !strings.Contains(result.Info, "redis") {
		t.Fatalf("expected redis drift warning: %+v", result)
	}
	if strings.Contains(result.Info, "kafka") {
		t.Fatalf("indirect dependency reported as drift: %+v", result)
	}
	if strings.Contains(result.Info, "postgres") {
		t.Fatalf("database recorded in database: field reported as drift: %+v", result)
	}
	manifest.AddFeature(&m, "redis")
	if result := driftResult(root, m); result.Warning {
		t.Fatalf("recorded feature still flagged: %+v", result)
	}
}

func TestUpToDateMirrorsUpgradeCheck(t *testing.T) {
	m := manifest.New("svc", "example.com/svc")
	if result := upToDateResult(m); result.Warning {
		t.Fatalf("fresh manifest flagged: %+v", result)
	}
	m.Features = append(m.Features, "kafka")
	result := upToDateResult(m)
	if !result.Warning || !strings.Contains(result.Info, "kafka") {
		t.Fatalf("deprecated kafka entry not flagged: %+v", result)
	}
}

func TestContractComparesRoutesWithSpec(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"go.mod": "module example.com/svc\n\ngo 1.26\n",
		"cmd/svc/main.go": `package main

import "github.com/gin-gonic/gin"

func main() {
	r := gin.New()
	r.GET("/health/live", nil)
	api := r.Group("/api")
	api.GET("/orders", nil)
	api.GET("/orders/:id", nil)
	api.POST("/orders/:id/pay", nil)
}
`,
		// swag style: no basePath, paths relative to /api, {param} syntax.
		"docs/swagger.json": `{"swagger":"2.0","paths":{
			"/orders":{"get":{}},
			"/orders/{orderId}":{"get":{},"parameters":[]},
			"/orders/{id}/refund":{"post":{}}}}`,
	})
	result := contractResult(root, "example.com/svc")
	if !result.Warning {
		t.Fatalf("expected drift warning: %+v", result)
	}
	if !strings.Contains(result.Info, "POST /api/orders/:id/pay") || !strings.Contains(result.Info, "POST /api/orders/{id}/refund") {
		t.Fatalf("drift details wrong: %s", result.Info)
	}
	if strings.Contains(result.Info, "GET /api/orders ") || strings.Contains(result.Info, "health") {
		t.Fatalf("matched or infra route reported: %s", result.Info)
	}

	writeFiles(t, root, map[string]string{"docs/swagger.json": `{"swagger":"2.0","basePath":"/api","paths":{
		"/orders":{"get":{}}, "/orders/{id}":{"get":{}}, "/orders/{id}/pay":{"post":{}}}}`})
	if result := contractResult(root, "example.com/svc"); result.Warning {
		t.Fatalf("matching spec flagged: %+v", result)
	}
}

func TestContractReadsYAMLSpec(t *testing.T) {
	base, ops := parseSpecYAML(`openapi: 3.0.0
servers:
  - url: https://pay.example.com/api/v1
paths:
  /orders:
    get:
      summary: list
    parameters: []
  "/orders/{id}":
    delete:
      responses: {}
components: {}
`)
	if base != "/api/v1" || len(ops) != 2 {
		t.Fatalf("base=%q ops=%+v", base, ops)
	}
}

func TestScoreWithTestsFailsOnFailingTests(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the go toolchain")
	}
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"go.mod":            "module example.com/svc\n\ngo 1.22\n",
		"good/good.go":      "package good\n",
		"good/good_test.go": "package good\n\nimport \"testing\"\n\nfunc TestOK(t *testing.T) {}\n",
		"bad/bad.go":        "package bad\n",
		"bad/bad_test.go":   "package bad\n\nimport \"testing\"\n\nfunc TestNull(t *testing.T) { t.Fatal(\"list returned null\") }\n",
	})
	run := RunTests(root, false, time.Minute)
	if run.Passed || len(run.FailedPackages) != 1 || run.FailedPackages[0] != "example.com/svc/bad" {
		t.Fatalf("unexpected run: %+v", run)
	}
	report := Score(root)
	report.AttachTests(run)
	if report.Grade != "Tests failing" {
		t.Fatalf("grade = %q", report.Grade)
	}

	if err := os.Remove(filepath.Join(root, "bad", "bad_test.go")); err != nil {
		t.Fatal(err)
	}
	if run := RunTests(root, false, time.Minute); !run.Passed || run.Packages < 1 {
		t.Fatalf("passing suite reported as failing: %+v", run)
	}

	writeFiles(t, root, map[string]string{"bad/bad.go": "package bad\n\nfunc broken( {\n"})
	if run := RunTests(root, false, time.Minute); run.Passed || (run.Error == "" && len(run.FailedPackages) == 0) {
		t.Fatalf("build failure not reported: %+v", run)
	}
}
