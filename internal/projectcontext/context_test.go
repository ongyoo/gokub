package projectcontext

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/ongyoo/gokub/internal/generator"
	"github.com/ongyoo/gokub/internal/manifest"
)

func TestBuildMapsDomainsAndFields(t *testing.T) {
	t.Setenv("GOKUB_SKIP_INSTALL", "1")
	root := t.TempDir()
	m := manifest.New("svc", "github.com/example/svc")
	m.Framework = "gin"
	m.Database = "pgx"
	if err := generator.NewProject(root, m); err != nil {
		t.Fatal(err)
	}
	project := filepath.Join(root, "svc")
	if err := generator.AddCRUD(project, "order", "customer:string,total:float64,paidAt:time", false, false); err != nil {
		t.Fatal(err)
	}

	// Before wiring, the domain's routes are not reachable: context must say
	// so instead of guessing /api/orders from the name.
	ctx, err := Build(project)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range ctx.Domains {
		if d.Name == "order" && (d.Route != "" || !d.Unmounted) {
			t.Fatalf("unwired domain reported as mounted: %+v", d)
		}
	}
	if _, err := generator.AutoWireDomain(project, "order", false); err != nil {
		t.Fatal(err)
	}
	ctx, err = Build(project)
	if err != nil {
		t.Fatal(err)
	}
	if ctx.Framework != "gin" || ctx.Database != "pgx" || ctx.HandlerStyle != "explicit" {
		t.Fatalf("stack wrong: %+v", ctx)
	}
	byName := map[string]Domain{}
	for _, d := range ctx.Domains {
		byName[d.Name] = d
	}
	order, ok := byName["order"]
	if !ok {
		t.Fatalf("order domain missing: %+v", ctx.Domains)
	}
	if order.Route != "/api/orders" {
		t.Errorf("route = %q", order.Route)
	}
	want := []string{"Customer", "Total", "PaidAt"}
	if len(order.Fields) != len(want) {
		t.Fatalf("fields = %v, want %v", order.Fields, want)
	}
	for i, f := range want {
		if order.Fields[i] != f {
			t.Errorf("field %d = %q, want %q", i, order.Fields[i], f)
		}
	}
	// Managed and Query-struct fields must not leak in.
	for _, f := range order.Fields {
		if f == "ID" || f == "CreatedAt" || f == "Page" || f == "Search" {
			t.Errorf("leaked non-entity field %q", f)
		}
	}
}

func TestBuildNoneDatabaseNoDomainsHint(t *testing.T) {
	t.Setenv("GOKUB_SKIP_INSTALL", "1")
	root := t.TempDir()
	m := manifest.New("svc", "github.com/example/svc")
	m.Database = "none"
	if err := generator.NewProject(root, m); err != nil {
		t.Fatal(err)
	}
	ctx, err := Build(filepath.Join(root, "svc"))
	if err != nil {
		t.Fatal(err)
	}
	if ctx.Database != "none" {
		t.Errorf("database = %q", ctx.Database)
	}
	// The example domain ships by default, so there is at least one.
	if len(ctx.Domains) == 0 {
		t.Error("expected the example domain")
	}
	if _, err := os.Stat(filepath.Join(root, "svc", "pkg", "database")); err == nil {
		t.Error("none project should have no pkg/database")
	}
}

// TestBuildTracesVersionedGroupsAndAllPackages covers a hand-grown project: a
// /api/v1 group created in main and passed through two functions, an entity
// declared outside model.go, and support packages without routes.
func TestBuildTracesVersionedGroupsAndAllPackages(t *testing.T) {
	root := t.TempDir()
	m := manifest.New("pay", "example.com/pay")
	if err := manifest.Write(filepath.Join(root, manifest.FileName), m); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"go.mod": "module example.com/pay\n\ngo 1.26\n",
		"cmd/pay/main.go": `package main

import (
	"github.com/gin-gonic/gin"

	"example.com/pay/internal/order"
	"example.com/pay/internal/wallet"
)

func main() {
	r := gin.New()
	r.GET("/health/live", nil)
	v1 := r.Group("/api").Group("/v1")
	order.Register(v1)
	wallet.Mount(v1.Group("/wallets"))
}
`,
		"internal/order/router.go": `package order

import "github.com/gin-gonic/gin"

func Register(api *gin.RouterGroup) {
	routes(api.Group("/orders"), Handler{})
}

func routes(g *gin.RouterGroup, h Handler) {
	g.GET("", h.List)
	g.POST("/:id/pay", h.Pay)
}
`,
		"internal/order/handler.go": "package order\n\ntype Handler struct{}\n",
		"internal/order/model.go":   "package order\n\ntype Order struct {\n\tID string\n\tTotal int64\n}\n",
		"internal/wallet/http.go": `package wallet

import "github.com/gin-gonic/gin"

func Mount(g *gin.RouterGroup) {
	g.GET("/:id", get)
}

func get(c *gin.Context) {}
`,
		"internal/wallet/entity.go":    "package wallet\n\ntype Wallet struct {\n\tID string\n\tBalance int64\n\tCurrency string\n}\n",
		"internal/ratelimit/limit.go":  "// Package ratelimit throttles callers per key. It is used by middleware.\npackage ratelimit\n",
		"pkg/redisx/client.go":         "package redisx\n",
		"internal/order/order_test.go": "package order\n",
	}
	for path, content := range files {
		full := filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ctx, err := Build(root)
	if err != nil {
		t.Fatal(err)
	}
	routes := map[string]bool{}
	for _, r := range ctx.Routes {
		if r.Partial {
			t.Errorf("route not traced to root: %+v", r)
		}
		routes[r.Method+" "+r.Path] = true
	}
	for _, want := range []string{"GET /health/live", "GET /api/v1/orders", "POST /api/v1/orders/:id/pay", "GET /api/v1/wallets/:id"} {
		if !routes[want] {
			t.Errorf("missing route %s in %+v", want, ctx.Routes)
		}
	}
	domains := map[string]Domain{}
	for _, d := range ctx.Domains {
		domains[d.Name] = d
	}
	if d := domains["order"]; d.Route != "/api/v1/orders" {
		t.Errorf("order route = %q", d.Route)
	}
	if d := domains["wallet"]; d.Route != "/api/v1/wallets/:id" || d.Entity != "Wallet" || len(d.Fields) != 2 {
		t.Errorf("wallet domain = %+v", d)
	}
	if _, ok := domains["ratelimit"]; ok {
		t.Error("support package without routes reported as a domain")
	}
	packages := map[string]Package{}
	for _, p := range ctx.Packages {
		packages[p.Path] = p
	}
	for _, want := range []string{"internal/order", "internal/wallet", "internal/ratelimit", "pkg/redisx"} {
		if _, ok := packages[want]; !ok {
			t.Errorf("package %s missing from %+v", want, ctx.Packages)
		}
	}
	if doc := packages["internal/ratelimit"].Doc; doc != "Package ratelimit throttles callers per key." {
		t.Errorf("package doc = %q", doc)
	}
	if packages["internal/order"].Files != 3 {
		t.Errorf("order files = %d (test files must not count)", packages["internal/order"].Files)
	}
}
