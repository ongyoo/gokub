// Package projectcontext builds a compact, token-cheap orientation of a GOKUB
// project — its stack plus every domain and its fields — so an AI agent can get
// its bearings in one call instead of reading the whole tree.
package projectcontext

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/ongyoo/gokub/internal/manifest"
)

// Domain is a business module that serves HTTP routes. Route is the shortest
// route path found in the package's own source (never guessed from its name);
// it is empty when no route could be traced.
type Domain struct {
	Name   string   `json:"name"`
	Path   string   `json:"path"`
	Route  string   `json:"route"`
	Entity string   `json:"entity,omitempty"`
	Fields []string `json:"fields,omitempty"`
	// Unmounted is set when the package registers routes but none of them is
	// reachable from a router root (for example Register is never called).
	Unmounted bool `json:"unmounted,omitempty"`
}

// Package is one Go package under internal/ or pkg/, with the first sentence
// of its package doc so an agent can tell what it is for without opening it.
type Package struct {
	Path   string `json:"path"`
	Name   string `json:"name"`
	Doc    string `json:"doc,omitempty"`
	Files  int    `json:"files"`
	Routes int    `json:"routes,omitempty"`
}

// Context is the compact project map.
type Context struct {
	Name         string    `json:"name"`
	Module       string    `json:"module"`
	Framework    string    `json:"framework"`
	Database     string    `json:"database"`
	HandlerStyle string    `json:"handlerStyle"`
	Messaging    string    `json:"messaging,omitempty"`
	Domains      []Domain  `json:"domains"`
	Packages     []Package `json:"packages"`
	Routes       []Route   `json:"routes"`
	Features     []string  `json:"features,omitempty"`
}

var managedFields = map[string]bool{"ID": true, "CreatedAt": true, "UpdatedAt": true}

// Build reads the manifest and scans the source for packages, routes, and
// domain entities. Everything is read from code; nothing is inferred from a
// naming convention.
func Build(root string) (Context, error) {
	m, err := manifest.Read(filepath.Join(root, manifest.FileName))
	if err != nil {
		return Context{}, err
	}
	handlerStyle := m.HandlerStyle
	if handlerStyle == "" {
		handlerStyle = "explicit"
	}
	ctx := Context{
		Name:         m.Name,
		Module:       m.Module,
		Framework:    m.Framework,
		Database:     m.Database,
		HandlerStyle: handlerStyle,
		Features:     m.Features,
		Domains:      []Domain{},
		Packages:     []Package{},
	}
	if m.Messaging != "" && m.Messaging != "none" {
		ctx.Messaging = m.Messaging
	}

	ctx.Routes = ScanRoutes(root, moduleFromGoMod(root, m.Module))
	if ctx.Routes == nil {
		ctx.Routes = []Route{}
	}
	routesByPkg := map[string][]Route{}
	for _, r := range ctx.Routes {
		routesByPkg[r.Package] = append(routesByPkg[r.Package], r)
	}

	for _, top := range []string{"internal", "pkg"} {
		_ = filepath.WalkDir(filepath.Join(root, top), func(p string, entry os.DirEntry, err error) error {
			if err != nil || !entry.IsDir() {
				return nil
			}
			if strings.HasPrefix(entry.Name(), ".") || entry.Name() == "testdata" {
				return filepath.SkipDir
			}
			rel, _ := filepath.Rel(root, p)
			rel = filepath.ToSlash(rel)
			pkg, ok := describePackage(p, rel)
			if !ok {
				return nil
			}
			pkg.Routes = len(routesByPkg[rel])
			ctx.Packages = append(ctx.Packages, pkg)
			if isDomain(rel, p, routesByPkg[rel]) {
				entity, fields := entityOf(p, entry.Name())
				route := baseRoute(routesByPkg[rel])
				ctx.Domains = append(ctx.Domains, Domain{
					Name: entry.Name(), Path: rel, Route: route,
					Entity: entity, Fields: fields,
					Unmounted: route == "" && len(routesByPkg[rel]) > 0,
				})
			}
			return nil
		})
	}
	sort.Slice(ctx.Packages, func(i, j int) bool { return ctx.Packages[i].Path < ctx.Packages[j].Path })
	sort.Slice(ctx.Domains, func(i, j int) bool { return ctx.Domains[i].Path < ctx.Domains[j].Path })
	return ctx, nil
}

// isDomain reports a business module: it registers routes or carries the
// generated handler/router files. The composition root and shared pkg/
// adapters (server, middleware) are infrastructure, not domains.
func isDomain(rel, dir string, routes []Route) bool {
	if rel == "internal/app" || strings.HasPrefix(rel, "internal/app/") || strings.HasPrefix(rel, "pkg/") {
		return false
	}
	return len(routes) > 0 || fileExists(filepath.Join(dir, "router.go")) || fileExists(filepath.Join(dir, "handler.go"))
}

// baseRoute is the shortest fully traced route of a package (its resource
// root, e.g. /api/v1/orders for /api/v1/orders and /api/v1/orders/:id).
func baseRoute(routes []Route) string {
	best := ""
	for _, r := range routes {
		if r.Partial {
			continue
		}
		if best == "" || len(r.Path) < len(best) {
			best = r.Path
		}
	}
	return best
}

// describePackage reads a directory's non-test Go files.
func describePackage(dir, rel string) (Package, bool) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return Package{}, false
	}
	pkg := Package{Path: rel}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), filepath.Join(dir, name), nil, parser.PackageClauseOnly|parser.ParseComments)
		if err != nil {
			continue
		}
		pkg.Files++
		pkg.Name = file.Name.Name
		if pkg.Doc == "" && file.Doc != nil {
			pkg.Doc = firstSentence(file.Doc.Text())
		}
	}
	return pkg, pkg.Files > 0
}

func firstSentence(doc string) string {
	doc = strings.Join(strings.Fields(doc), " ")
	if i := strings.Index(doc, ". "); i >= 0 {
		doc = doc[:i+1]
	}
	if len(doc) > 120 {
		doc = doc[:117] + "..."
	}
	return doc
}

// moduleFromGoMod prefers the real module path from go.mod, falling back to
// the manifest, so import resolution matches the compiler.
func moduleFromGoMod(root, fallback string) string {
	content, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		return fallback
	}
	for _, line := range strings.Split(string(content), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && fields[0] == "module" {
			return strings.Trim(fields[1], `"`)
		}
	}
	return fallback
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

// entityOf finds a domain's entity struct across all non-test files of the
// package: the struct named like the domain (singular or plural, any case), or
// the sole ID-bearing struct when there is exactly one. It returns no fields
// rather than guessing when an aggregate package has several candidates.
func entityOf(dir, domain string) (string, []string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", nil
	}
	want := map[string]bool{normalizeIdent(domain): true}
	want[strings.TrimSuffix(normalizeIdent(domain), "s")] = true
	want[strings.TrimSuffix(normalizeIdent(domain), "es")] = true
	type candidate struct {
		name   string
		fields []string
	}
	var idMatches []candidate
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), filepath.Join(dir, name), nil, 0)
		if err != nil {
			continue
		}
		for _, decl := range file.Decls {
			gen, ok := decl.(*ast.GenDecl)
			if !ok || gen.Tok != token.TYPE {
				continue
			}
			for _, spec := range gen.Specs {
				ts, ok := spec.(*ast.TypeSpec)
				if !ok {
					continue
				}
				st, ok := ts.Type.(*ast.StructType)
				if !ok || !ts.Name.IsExported() || strings.HasSuffix(ts.Name.Name, "Request") ||
					strings.HasSuffix(ts.Name.Name, "Response") || ts.Name.Name == "Query" {
					continue
				}
				if want[normalizeIdent(ts.Name.Name)] {
					return ts.Name.Name, structFields(st)
				}
				if fields := entityFields(st); fields != nil {
					idMatches = append(idMatches, candidate{ts.Name.Name, fields})
				}
			}
		}
	}
	if len(idMatches) == 1 {
		return idMatches[0].name, idMatches[0].fields
	}
	return "", nil
}

// normalizeIdent lowercases an identifier and drops underscores so "SuperAdmin",
// "super_admin", and "superadmin" compare equal.
func normalizeIdent(s string) string {
	return strings.ToLower(strings.ReplaceAll(s, "_", ""))
}

// structFields returns the exported business field names of a struct.
func structFields(st *ast.StructType) []string {
	var fields []string
	for _, field := range st.Fields.List {
		for _, name := range field.Names {
			if name.IsExported() && !managedFields[name.Name] {
				fields = append(fields, name.Name)
			}
		}
	}
	return fields
}

// entityFields returns the business field names of a struct only if it is the
// entity (has an ID field), else nil.
func entityFields(st *ast.StructType) []string {
	hasID := false
	var fields []string
	for _, field := range st.Fields.List {
		for _, name := range field.Names {
			if name.Name == "ID" {
				hasID = true
			}
			if name.IsExported() && !managedFields[name.Name] {
				fields = append(fields, name.Name)
			}
		}
	}
	if !hasID {
		return nil
	}
	return fields
}
