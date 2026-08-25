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

	"github.com/ongyoo/gokub/internal/generator"
	"github.com/ongyoo/gokub/internal/manifest"
)

// Domain is a generated business module and its HTTP route.
type Domain struct {
	Name   string   `json:"name"`
	Route  string   `json:"route"`
	Fields []string `json:"fields,omitempty"`
}

// Context is the compact project map.
type Context struct {
	Name         string   `json:"name"`
	Module       string   `json:"module"`
	Framework    string   `json:"framework"`
	Database     string   `json:"database"`
	HandlerStyle string   `json:"handlerStyle"`
	Messaging    string   `json:"messaging,omitempty"`
	Domains      []Domain `json:"domains"`
	Features     []string `json:"features,omitempty"`
}

var managedFields = map[string]bool{"ID": true, "CreatedAt": true, "UpdatedAt": true}

// Build reads the manifest and scans internal/<domain> packages for the map.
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
	}
	if m.Messaging != "" && m.Messaging != "none" {
		ctx.Messaging = m.Messaging
	}

	entries, _ := os.ReadDir(filepath.Join(root, "internal"))
	for _, entry := range entries {
		if !entry.IsDir() || entry.Name() == "app" {
			continue
		}
		dir := filepath.Join(root, "internal", entry.Name())
		if !fileExists(filepath.Join(dir, "router.go")) && !fileExists(filepath.Join(dir, "handler.go")) {
			continue
		}
		ctx.Domains = append(ctx.Domains, Domain{
			Name:   entry.Name(),
			Route:  "/api/" + generator.Pluralize(entry.Name()),
			Fields: modelFields(filepath.Join(dir, "model.go"), entry.Name()),
		})
	}
	sort.Slice(ctx.Domains, func(i, j int) bool { return ctx.Domains[i].Name < ctx.Domains[j].Name })
	return ctx, nil
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

// modelFields parses model.go and returns the field names of the entity struct
// — the one whose name matches the domain (e.g. "superadmin" -> Superadmin), or
// the sole ID-bearing struct when there is exactly one. It deliberately returns
// nil rather than guessing when a domain has many unrelated structs (an
// aggregate/dashboard package), so the AI map never reports the wrong entity.
func modelFields(path, domain string) []string {
	src, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	file, err := parser.ParseFile(token.NewFileSet(), path, src, 0)
	if err != nil {
		return nil
	}
	want := normalizeIdent(domain)
	var idMatches [][]string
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
			if !ok || strings.HasSuffix(ts.Name.Name, "Request") || ts.Name.Name == "Query" {
				continue
			}
			// A struct named like the domain is unambiguously the entity.
			if normalizeIdent(ts.Name.Name) == want {
				return structFields(st)
			}
			if names := entityFields(st); names != nil {
				idMatches = append(idMatches, names)
			}
		}
	}
	// Fall back to an ID-bearing struct only when there is exactly one, so an
	// aggregate package with several row structs reports no fields, not wrong ones.
	if len(idMatches) == 1 {
		return idMatches[0]
	}
	return nil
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
