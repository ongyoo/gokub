package generator

import (
	"fmt"
	"go/format"
	"os"
	"path/filepath"
	"strings"

	"github.com/ongyoo/gokub/internal/manifest"
)

var endpointMethods = map[string]bool{"GET": true, "POST": true, "PUT": true, "PATCH": true, "DELETE": true}

// reservedEndpointNames clash with the generated CRUD handler/service methods.
var reservedEndpointNames = map[string]bool{
	"list": true, "create": true, "get": true, "update": true, "delete": true, "automigrate": true,
}

// AddEndpoint scaffolds a non-CRUD endpoint on an existing domain: a handler
// method, a service method stub, and the route registration — the user writes
// only the business logic. method defaults to POST, path to "/<name>".
func AddEndpoint(root, domain, name, method, path string) error {
	pkg := featureName(domain)
	dir := filepath.Join(root, "internal", pkg)
	if _, err := os.Stat(dir); err != nil {
		return fmt.Errorf("domain %q not found (internal/%s); create it with `gokub add crud %s` first", domain, pkg, domain)
	}
	if !resourceNamePattern.MatchString(name) {
		return fmt.Errorf("endpoint name %q must be a valid identifier", name)
	}
	if reservedEndpointNames[strings.ToLower(name)] {
		return fmt.Errorf("endpoint name %q clashes with a generated CRUD method; choose another", name)
	}
	method = strings.ToUpper(strings.TrimSpace(method))
	if method == "" {
		method = "POST"
	}
	if !endpointMethods[method] {
		return fmt.Errorf("method %q must be one of GET, POST, PUT, PATCH, DELETE", method)
	}
	if path == "" {
		path = "/" + strings.ToLower(name)
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}

	file := filepath.Join(dir, snakeCase(name)+".go")
	if _, err := os.Stat(file); err == nil {
		return fmt.Errorf("endpoint %q already exists (internal/%s/%s.go)", name, pkg, snakeCase(name))
	}
	m, err := manifest.Read(filepath.Join(root, manifest.FileName))
	if err != nil {
		return fmt.Errorf("read project manifest: %w", err)
	}
	framework := m.Framework
	title := exported(name)

	// Add the method to the Service interface, just after the CRUD Delete entry,
	// so the handler can call it. The anchor exists in every generated version.
	sig := fmt.Sprintf("%s(ctx context.Context) (any, error)", title)
	if !insertAfterAnchor(filepath.Join(dir, "service.go"), "\tDelete(ctx context.Context, id string) error\n", "\t"+sig+"\n") {
		return fmt.Errorf("could not extend the Service interface in internal/%s/service.go; add %q there and retry", pkg, sig)
	}
	// Register the route in SetRoutes, after the Delete route.
	addRoute := endpointRoute(framework, method, path, title)
	hasRoute := insertAfterAnchor(filepath.Join(dir, "router.go"), endpointRouteAnchor(framework), "\t"+addRoute+"\n")

	if err := writeNew(file, endpointFile(m.Module, framework, pkg, title, name, method, path)); err != nil {
		return err
	}
	if !hasRoute {
		return fmt.Errorf("wrote handler but could not register the route automatically; add %q to SetRoutes in internal/%s/router.go", addRoute, pkg)
	}
	return nil
}

// insertAfterAnchor inserts text immediately after the anchor line in a Go file,
// gofmt-ing the result. Returns whether the anchor was found.
func insertAfterAnchor(path, anchor, text string) bool {
	data, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(data), anchor) {
		return false
	}
	updated := strings.Replace(string(data), anchor, anchor+text, 1)
	formatted, err := format.Source([]byte(updated))
	if err != nil {
		return false
	}
	return os.WriteFile(path, formatted, 0o644) == nil
}

// endpointRouteAnchor is the Delete route line the new route is inserted after.
func endpointRouteAnchor(framework string) string {
	switch framework {
	case "fiber", "fiber-v2":
		return "\trouter.Delete(\"/:id\", h.Delete)\n"
	default:
		return "\tgroup.DELETE(\"/:id\", h.Delete)\n"
	}
}

// endpointRoute renders the route registration line for SetRoutes.
func endpointRoute(framework, method, path, title string) string {
	switch framework {
	case "fiber", "fiber-v2":
		fn := strings.ToUpper(method[:1]) + strings.ToLower(method[1:]) // Post, Get, ...
		return fmt.Sprintf("router.%s(%q, h.%s)", fn, path, title)
	default: // gin, echo
		return fmt.Sprintf("group.%s(%q, h.%s)", method, path, title)
	}
}

// endpointFile renders the new <name>.go: a handler method plus, when the
// service interface was extended, a stub service method.
func endpointFile(module, framework, pkg, title, name, method, path string) string {
	t := resultFramework(framework)
	route := "/" + pkg + "s" + path

	var handler, svc, imports string
	switch framework {
	case "gin":
		imports = "\t\"net/http\"\n\n\t\"github.com/gin-gonic/gin\"\n"
		handler = fmt.Sprintf(`func (h Handler) %[1]s(c *gin.Context) {
	res, err := h.service.%[1]s(c.Request.Context())
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, api.APIResponse[any]{Success: true, Result: res})
}`, title)
	case "echo":
		imports = "\t\"net/http\"\n\n\t\"github.com/labstack/echo/v4\"\n"
		handler = fmt.Sprintf(`func (h Handler) %[1]s(c echo.Context) error {
	res, err := h.service.%[1]s(c.Request().Context())
	if err != nil {
		return respondError(c, err)
	}
	return c.JSON(http.StatusOK, api.APIResponse[any]{Success: true, Result: res})
}`, title)
	default: // fiber v3 / v2
		imports = "\t\"net/http\"\n\n\t\"" + t.fwImport + "\"\n"
		handler = fmt.Sprintf(`func (h Handler) %[1]s(c %[2]s) error {
	res, err := h.service.%[1]s(%[3]s)
	if err != nil {
		return respondError(c, err)
	}
	return %[4]s
}`, title, t.ctxType, t.reqCtx, t.json("http.StatusOK", "api.APIResponse[any]{Success: true, Result: res}"))
	}

	svc = fmt.Sprintf(`

// %[1]s implements the %[2]s endpoint. TODO: replace the stub with real logic.
func (s *service) %[1]s(ctx context.Context) (any, error) {
	return nil, errors.New(%[3]q)
}`, title, name, pkg+"."+name+": not implemented")

	head := fmt.Sprintf(`package %[1]s

import (
	"context"
	"errors"

%[2]s
	"%[3]s/pkg/api"
)

// %[4]s handles %[5]s %[6]s (%[7]s).
%[8]s`, pkg, imports, module, title, method, route, name, handler)

	return head + svc + "\n"
}
