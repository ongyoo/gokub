package doctor

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/ongyoo/gokub/internal/projectcontext"
)

// specCandidates are the usual locations of a project's OpenAPI document,
// in preference order (swag writes docs/swagger.*).
var specCandidates = []string{
	"docs/swagger.json", "docs/swagger.yaml", "docs/openapi.json", "docs/openapi.yaml",
	"api/openapi.yaml", "api/openapi.json", "openapi.yaml", "openapi.json",
}

var httpMethods = map[string]bool{"get": true, "post": true, "put": true, "patch": true, "delete": true, "head": true, "options": true}

// infraRoute reports operational routes that need no API contract entry.
func infraRoute(path string) bool {
	for _, prefix := range []string{"/health", "/healthz", "/healthcheck", "/livez", "/readyz", "/ping", "/swagger", "/metrics", "/debug", "/docs", "/ready", "/live"} {
		if path == prefix || strings.HasPrefix(path, prefix+"/") {
			return true
		}
	}
	return path == "/"
}

var specParam = regexp.MustCompile(`\{[^}/]*\}`)

// routeKey normalizes a route so code and spec compare equal: path params of
// any name (:id, *rest, {id}) become {}.
func routeKey(method, path string) string {
	segments := strings.Split(path, "/")
	for i, segment := range segments {
		if strings.HasPrefix(segment, ":") || strings.HasPrefix(segment, "*") {
			segments[i] = "{}"
		}
	}
	path = specParam.ReplaceAllString(strings.Join(segments, "/"), "{}")
	if len(path) > 1 {
		path = strings.TrimSuffix(path, "/")
	}
	return strings.ToUpper(method) + " " + path
}

type specOperation struct{ method, path string }

// contractResult compares routes registered in code with the OpenAPI document.
// It warns (never fails): the spec may be intentionally partial, but drift is
// how a client ends up calling a route that does not exist.
func contractResult(root, module string) Result {
	const name = "routes match OpenAPI"
	specPath := ""
	for _, candidate := range specCandidates {
		if isFile(filepath.Join(root, candidate)) {
			specPath = candidate
			break
		}
	}
	if specPath == "" {
		return Result{Name: name, OK: true, Info: "no OpenAPI document found; skipped"}
	}
	content, err := os.ReadFile(filepath.Join(root, specPath))
	if err != nil {
		return Result{Name: name, OK: true, Warning: true, Info: err.Error()}
	}
	var base string
	var ops []specOperation
	if strings.HasSuffix(specPath, ".json") {
		base, ops, err = parseSpecJSON(content)
	} else {
		base, ops = parseSpecYAML(string(content))
	}
	if err != nil {
		return Result{Name: name, OK: true, Warning: true, Info: fmt.Sprintf("%s: %v", specPath, err)}
	}

	var routes []projectcontext.Route
	for _, r := range projectcontext.ScanRoutes(root, module) {
		if !r.Partial && r.Method != "ANY" && !infraRoute(r.Path) {
			routes = append(routes, r)
		}
	}
	if len(ops) == 0 {
		// The generated placeholder: nothing to compare until make docs runs.
		return Result{Name: name, OK: true, Info: specPath + " has no operations yet; run make docs to generate it from the handlers"}
	}
	if base == "" {
		base = inferredBase(routes, ops)
	}
	inSpec := map[string]bool{}
	for _, op := range ops {
		inSpec[routeKey(op.method, joinPath(base, op.path))] = true
	}
	inCode := map[string]bool{}
	var undocumented []string
	for _, r := range routes {
		key := routeKey(r.Method, r.Path)
		if inCode[key] {
			continue
		}
		inCode[key] = true
		if !inSpec[key] {
			undocumented = append(undocumented, fmt.Sprintf("%s %s (%s:%d)", r.Method, r.Path, r.File, r.Line))
		}
	}
	var stale []string
	for _, op := range ops {
		full := joinPath(base, op.path)
		if !inCode[routeKey(op.method, full)] {
			stale = append(stale, strings.ToUpper(op.method)+" "+full)
		}
	}
	sort.Strings(undocumented)
	sort.Strings(stale)
	if len(undocumented) == 0 && len(stale) == 0 {
		return Result{Name: name, OK: true, Info: fmt.Sprintf("%d route(s) match %s", len(inCode), specPath)}
	}
	var parts []string
	if len(undocumented) > 0 {
		parts = append(parts, fmt.Sprintf("%d route(s) missing from %s: %s", len(undocumented), specPath, sample(undocumented)))
	}
	if len(stale) > 0 {
		parts = append(parts, fmt.Sprintf("%d spec operation(s) with no route: %s", len(stale), sample(stale)))
	}
	return Result{Name: name, OK: true, Warning: true,
		Info: strings.Join(parts, "; ") + "; regenerate the spec (make docs) or fix the route"}
}

func sample(items []string) string {
	const limit = 5
	if len(items) <= limit {
		return strings.Join(items, ", ")
	}
	return strings.Join(items[:limit], ", ") + fmt.Sprintf(", … %d more", len(items)-limit)
}

func joinPath(base, path string) string {
	joined := "/" + strings.Trim(base, "/") + "/" + strings.TrimPrefix(path, "/")
	for strings.Contains(joined, "//") {
		joined = strings.ReplaceAll(joined, "//", "/")
	}
	if len(joined) > 1 {
		joined = strings.TrimSuffix(joined, "/")
	}
	return joined
}

// inferredBase handles a spec without basePath/servers whose paths may be
// written relative to an API group (swag without @BasePath). It tries each
// static prefix shared by all code routes ("", "/api", "/api/v1", ...) and
// keeps the one under which the most spec operations match a route; ties go
// to the shorter prefix.
func inferredBase(routes []projectcontext.Route, ops []specOperation) string {
	if len(routes) == 0 || len(ops) == 0 {
		return ""
	}
	prefix := strings.Split(strings.Trim(routes[0].Path, "/"), "/")
	for _, r := range routes[1:] {
		segments := strings.Split(strings.Trim(r.Path, "/"), "/")
		n := 0
		for n < len(prefix) && n < len(segments) && prefix[n] == segments[n] {
			n++
		}
		prefix = prefix[:n]
	}
	for i, segment := range prefix {
		if strings.HasPrefix(segment, ":") || strings.HasPrefix(segment, "*") {
			prefix = prefix[:i]
			break
		}
	}
	inCode := map[string]bool{}
	for _, r := range routes {
		inCode[routeKey(r.Method, r.Path)] = true
	}
	best, bestMatches := "", -1
	for n := 0; n <= len(prefix); n++ {
		base := "/" + strings.Join(prefix[:n], "/")
		matches := 0
		for _, op := range ops {
			if inCode[routeKey(op.method, joinPath(base, op.path))] {
				matches++
			}
		}
		if matches > bestMatches {
			best, bestMatches = base, matches
		}
	}
	if best == "/" {
		return ""
	}
	return best
}

func parseSpecJSON(content []byte) (string, []specOperation, error) {
	var doc struct {
		BasePath string `json:"basePath"`
		Servers  []struct {
			URL string `json:"url"`
		} `json:"servers"`
		Paths map[string]map[string]json.RawMessage `json:"paths"`
	}
	if err := json.Unmarshal(content, &doc); err != nil {
		return "", nil, err
	}
	base := doc.BasePath
	if base == "" && len(doc.Servers) > 0 {
		base = serverPath(doc.Servers[0].URL)
	}
	var ops []specOperation
	for path, item := range doc.Paths {
		for method := range item {
			if httpMethods[strings.ToLower(method)] {
				ops = append(ops, specOperation{method: method, path: path})
			}
		}
	}
	return base, ops, nil
}

// parseSpecYAML reads basePath, the first server URL, and the paths/methods of
// an OpenAPI YAML document by indentation. It understands the block style that
// swag and most editors write; it is not a general YAML parser.
func parseSpecYAML(content string) (string, []specOperation) {
	base := ""
	var ops []specOperation
	section := ""
	pathIndent, methodIndent := -1, -1
	current := ""
	for _, raw := range strings.Split(content, "\n") {
		if strings.TrimSpace(raw) == "" || strings.HasPrefix(strings.TrimSpace(raw), "#") {
			continue
		}
		indent := len(raw) - len(strings.TrimLeft(raw, " "))
		line := strings.TrimSpace(raw)
		if indent == 0 {
			key, value, _ := strings.Cut(line, ":")
			section = key
			if key == "basePath" {
				base = unquote(strings.TrimSpace(value))
			}
			continue
		}
		switch section {
		case "servers":
			if base == "" && strings.Contains(line, "url:") {
				_, value, _ := strings.Cut(line, "url:")
				base = serverPath(unquote(strings.TrimSpace(value)))
			}
		case "paths":
			key := unquote(strings.TrimSuffix(line, ":"))
			if pathIndent < 0 {
				pathIndent = indent
			}
			if indent == pathIndent && strings.HasPrefix(key, "/") {
				current, methodIndent = key, -1
				continue
			}
			if current == "" || indent <= pathIndent {
				continue
			}
			if methodIndent < 0 {
				methodIndent = indent
			}
			if indent == methodIndent && strings.HasSuffix(line, ":") && httpMethods[strings.ToLower(key)] {
				ops = append(ops, specOperation{method: key, path: current})
			}
		}
	}
	return base, ops
}

func unquote(value string) string { return strings.Trim(value, `"'`) }

// serverPath returns the path part of an OpenAPI server URL ("/api/v1" for
// "https://host/api/v1"); a server variable makes it unknowable.
func serverPath(raw string) string {
	if strings.Contains(raw, "{") {
		return ""
	}
	if strings.HasPrefix(raw, "/") {
		return raw
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return parsed.Path
}
