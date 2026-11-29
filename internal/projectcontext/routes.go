package projectcontext

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// Route is an HTTP route found in the source, with its full path resolved
// through router groups (r.Group("/v1")) across function calls.
type Route struct {
	Method  string `json:"method"`
	Path    string `json:"path"`
	Handler string `json:"handler,omitempty"`
	Package string `json:"package"`
	File    string `json:"file"`
	Line    int    `json:"line"`
	// Partial is set when the route's group prefix could not be traced to the
	// router root; Path then holds only the part known locally.
	Partial bool `json:"partial,omitempty"`
}

// The analysis is static and framework-agnostic: it recognizes the route and
// group methods shared by gin, echo, fiber, chi, and net/http, and follows a
// router value from where it is created, through Group calls and variables,
// into the functions it is passed to. It never runs project code.

// routeMethods maps a registration method name to its HTTP method. Handle,
// HandleFunc, Method, and Add are handled separately (method in an argument).
var routeMethods = map[string]string{
	"GET": "GET", "POST": "POST", "PUT": "PUT", "PATCH": "PATCH", "DELETE": "DELETE",
	"HEAD": "HEAD", "OPTIONS": "OPTIONS", "Any": "ANY",
	"Get": "GET", "Post": "POST", "Put": "PUT", "Patch": "PATCH", "Delete": "DELETE",
	"Head": "HEAD", "Options": "OPTIONS", "All": "ANY",
}

// routerValue is a router or group: rooted (param < 0) with a known absolute
// prefix, or relative to the param-th parameter of the enclosing function.
type routerValue struct {
	param  int
	prefix string
}

var rootRouter = routerValue{param: -1}

type routeRecord struct {
	base    routerValue
	method  string
	path    string
	handler string
	file    string
	line    int
}

type callRecord struct {
	callees []string
	args    []routerValue
}

type funcInfo struct {
	key    string
	pkg    string // slash dir relative to the project root
	routes []routeRecord
	calls  []callRecord
	// returns is the router a zero-parameter function returns (API() style).
	returns *routerValue
	decl    *ast.FuncDecl
	file    *parsedFile
}

type parsedFile struct {
	rel     string
	pkgDir  string
	ast     *ast.File
	fset    *token.FileSet
	imports map[string]string // local name -> package dir (module-internal only)
}

type routeAnalyzer struct {
	funcs   map[string]*funcInfo
	methods map[string][]string // method name -> func keys
	memo    map[string][]routeRecord
	active  map[string]bool
}

// ScanRoutes finds the HTTP routes registered in non-test Go files under root.
func ScanRoutes(root, module string) []Route {
	files, pkgNames := parseProject(root)
	a := &routeAnalyzer{funcs: map[string]*funcInfo{}, methods: map[string][]string{},
		memo: map[string][]routeRecord{}, active: map[string]bool{}}
	for _, f := range files {
		f.imports = resolveImports(f.ast, module, pkgNames)
		for _, decl := range f.ast.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			key := f.pkgDir + "." + fn.Name.Name
			if fn.Recv != nil {
				key = f.pkgDir + ".(" + receiverName(fn.Recv) + ")." + fn.Name.Name
				a.methods[fn.Name.Name] = append(a.methods[fn.Name.Name], key)
			}
			a.funcs[key] = &funcInfo{key: key, pkg: f.pkgDir, decl: fn, file: f}
		}
	}
	// Summaries of zero-parameter router getters first (server.API()), so
	// call sites can use them; then the full walk.
	for _, info := range a.funcs {
		a.summarizeReturn(info)
	}
	for _, info := range a.funcs {
		a.walkFunc(info)
	}

	var rooted []Route
	covered := map[string]bool{}
	seen := map[string]bool{}
	keys := make([]string, 0, len(a.funcs))
	for key := range a.funcs {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		for _, r := range a.resolve(key) {
			if r.base.param >= 0 {
				continue
			}
			full := joinRoute(r.base.prefix, r.path)
			id := r.method + " " + full + " " + r.file + ":" + strconv.Itoa(r.line)
			covered[r.file+":"+strconv.Itoa(r.line)] = true
			if seen[id] {
				continue
			}
			seen[id] = true
			rooted = append(rooted, Route{Method: r.method, Path: full, Handler: r.handler,
				Package: path.Dir(r.file), File: r.file, Line: r.line})
		}
	}
	// Routes whose group never reaches a root are reported as partial rather
	// than dropped or guessed.
	for _, key := range keys {
		for _, r := range a.funcs[key].routes {
			loc := r.file + ":" + strconv.Itoa(r.line)
			if covered[loc] {
				continue
			}
			covered[loc] = true
			rooted = append(rooted, Route{Method: r.method, Path: joinRoute(r.base.prefix, r.path), Handler: r.handler,
				Package: path.Dir(r.file), File: r.file, Line: r.line, Partial: true})
		}
	}
	sort.Slice(rooted, func(i, j int) bool {
		if rooted[i].Path != rooted[j].Path {
			return rooted[i].Path < rooted[j].Path
		}
		return rooted[i].Method < rooted[j].Method
	})
	return rooted
}

func parseProject(root string) ([]*parsedFile, map[string]string) {
	var files []*parsedFile
	pkgNames := map[string]string{} // pkg dir -> declared package name
	_ = filepath.WalkDir(root, func(p string, entry os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		name := entry.Name()
		if entry.IsDir() {
			if p != root && (strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") ||
				name == "vendor" || name == "testdata" || name == "node_modules") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			return nil
		}
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, p, nil, parser.ParseComments)
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		dir := path.Dir(rel)
		pkgNames[dir] = file.Name.Name
		files = append(files, &parsedFile{rel: rel, pkgDir: dir, ast: file, fset: fset})
		return nil
	})
	return files, pkgNames
}

func resolveImports(file *ast.File, module string, pkgNames map[string]string) map[string]string {
	imports := map[string]string{}
	for _, spec := range file.Imports {
		importPath, err := strconv.Unquote(spec.Path.Value)
		if err != nil || module == "" || !(importPath == module || strings.HasPrefix(importPath, module+"/")) {
			continue
		}
		dir := strings.TrimPrefix(strings.TrimPrefix(importPath, module), "/")
		if dir == "" {
			dir = "."
		}
		name := pkgNames[dir]
		if spec.Name != nil {
			name = spec.Name.Name
		}
		if name != "" && name != "_" && name != "." {
			imports[name] = dir
		}
	}
	return imports
}

func receiverName(recv *ast.FieldList) string {
	if recv == nil || len(recv.List) == 0 {
		return ""
	}
	expr := recv.List[0].Type
	if star, ok := expr.(*ast.StarExpr); ok {
		expr = star.X
	}
	if index, ok := expr.(*ast.IndexExpr); ok {
		expr = index.X
	}
	if ident, ok := expr.(*ast.Ident); ok {
		return ident.Name
	}
	return types.ExprString(expr)
}

// paramIndex maps parameter names to their position (receiver excluded).
func paramIndex(fn *ast.FuncType) map[string]int {
	index := map[string]int{}
	i := 0
	if fn.Params == nil {
		return index
	}
	for _, field := range fn.Params.List {
		if len(field.Names) == 0 {
			i++
			continue
		}
		for _, name := range field.Names {
			index[name.Name] = i
			i++
		}
	}
	return index
}

type scope struct {
	vars   map[string]routerValue
	params map[string]int
}

func (s scope) child(name string, value routerValue) scope {
	vars := make(map[string]routerValue, len(s.vars)+1)
	for k, v := range s.vars {
		vars[k] = v
	}
	vars[name] = value
	return scope{vars: vars, params: s.params}
}

func (a *routeAnalyzer) summarizeReturn(info *funcInfo) {
	fn := info.decl
	if fn.Type.Params != nil && len(fn.Type.Params.List) > 0 {
		return
	}
	if len(fn.Body.List) != 1 {
		return
	}
	ret, ok := fn.Body.List[0].(*ast.ReturnStmt)
	if !ok || len(ret.Results) != 1 {
		return
	}
	call, ok := ret.Results[0].(*ast.CallExpr)
	if !ok {
		return
	}
	if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Group" {
		if prefix, ok := stringLit(call, 0); ok {
			value := routerValue{param: -1, prefix: prefix}
			info.returns = &value
		}
	}
}

func (a *routeAnalyzer) walkFunc(info *funcInfo) {
	s := scope{vars: map[string]routerValue{}, params: paramIndex(info.decl.Type)}
	a.walk(info, info.decl.Body, s)
}

func (a *routeAnalyzer) walk(info *funcInfo, node ast.Node, s scope) {
	ast.Inspect(node, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.AssignStmt:
			if len(n.Lhs) == len(n.Rhs) {
				for i, lhs := range n.Lhs {
					if ident, ok := lhs.(*ast.Ident); ok && looksLikeRouter(n.Rhs[i]) {
						s.vars[ident.Name] = a.eval(info, n.Rhs[i], s)
					}
				}
			}
		case *ast.CallExpr:
			return a.visitCall(info, n, s)
		}
		return true
	})
}

// looksLikeRouter limits variable tracking to expressions that can yield a
// router, so unrelated assignments do not shadow router variables.
func looksLikeRouter(expr ast.Expr) bool {
	switch e := expr.(type) {
	case *ast.CallExpr:
		return true
	case *ast.Ident, *ast.SelectorExpr:
		return true
	case *ast.UnaryExpr:
		return looksLikeRouter(e.X)
	}
	return false
}

func (a *routeAnalyzer) visitCall(info *funcInfo, call *ast.CallExpr, s scope) bool {
	sel, isSel := call.Fun.(*ast.SelectorExpr)
	if isSel {
		name := sel.Sel.Name
		// Scoped groups: chi r.Route("/x", func(r chi.Router) {...}),
		// fiber app.Route("/x", func(r fiber.Router) {...}), chi r.Group(func(r) {...}).
		if lit, ok := lastFuncLit(call); ok && (name == "Route" || name == "Group") {
			base := a.eval(info, sel.X, s)
			if prefix, ok := stringLit(call, 0); ok {
				base.prefix = joinRoute(base.prefix, prefix)
			}
			inner := s
			if lit.Type.Params != nil && len(lit.Type.Params.List) > 0 && len(lit.Type.Params.List[0].Names) > 0 {
				inner = s.child(lit.Type.Params.List[0].Names[0].Name, base)
			}
			a.walk(info, lit.Body, inner)
			return false
		}
		if method, routePath, handlerIndex, ok := routeCall(call, name); ok {
			pos := info.file.fset.Position(call.Pos())
			handler := ""
			if handlerIndex < len(call.Args) {
				handler = types.ExprString(call.Args[len(call.Args)-1])
			}
			info.routes = append(info.routes, routeRecord{base: a.eval(info, sel.X, s), method: method,
				path: routePath, handler: handler, file: info.file.rel, line: pos.Line})
			return true
		}
	}
	if callees := a.callees(info, call); len(callees) > 0 {
		args := make([]routerValue, len(call.Args))
		for i, arg := range call.Args {
			args[i] = a.eval(info, arg, s)
		}
		info.calls = append(info.calls, callRecord{callees: callees, args: args})
	}
	return true
}

// routeCall recognizes a route registration and returns its method, path, and
// the index of the first handler argument.
func routeCall(call *ast.CallExpr, name string) (string, string, int, bool) {
	if method, ok := routeMethods[name]; ok {
		p, ok := stringLit(call, 0)
		if !ok || len(call.Args) < 2 || !isRoutePath(p) {
			return "", "", 0, false
		}
		return method, p, 1, true
	}
	switch name {
	case "Handle", "HandleFunc":
		// gin Handle("GET", "/x", h) or net/http/chi Handle("/x", h) and the Go
		// 1.22 pattern form HandleFunc("GET /x", h).
		if m, ok := stringLit(call, 0); ok && len(call.Args) >= 3 && !isRoutePath(m) {
			if p, ok := stringLit(call, 1); ok && isRoutePath(p) {
				return strings.ToUpper(m), p, 2, true
			}
		}
		p, ok := stringLit(call, 0)
		if !ok || len(call.Args) < 2 {
			return "", "", 0, false
		}
		if fields := strings.Fields(p); len(fields) == 2 && isRoutePath(fields[1]) {
			return strings.ToUpper(fields[0]), fields[1], 1, true
		}
		if isRoutePath(p) {
			return "ANY", p, 1, true
		}
	case "Method", "Add", "MethodFunc":
		m, ok1 := stringLit(call, 0)
		p, ok2 := stringLit(call, 1)
		if ok1 && ok2 && len(call.Args) >= 3 && isRoutePath(p) {
			return strings.ToUpper(m), p, 2, true
		}
	}
	return "", "", 0, false
}

func isRoutePath(p string) bool { return p == "" || strings.HasPrefix(p, "/") }

func stringLit(call *ast.CallExpr, index int) (string, bool) {
	if index >= len(call.Args) {
		return "", false
	}
	lit, ok := call.Args[index].(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return "", false
	}
	value, err := strconv.Unquote(lit.Value)
	return value, err == nil
}

func lastFuncLit(call *ast.CallExpr) (*ast.FuncLit, bool) {
	if len(call.Args) == 0 {
		return nil, false
	}
	lit, ok := call.Args[len(call.Args)-1].(*ast.FuncLit)
	return lit, ok
}

// eval resolves an expression to a router value. Anything it cannot trace
// (gin.New(), s.Router, a package variable) is treated as a router root.
func (a *routeAnalyzer) eval(info *funcInfo, expr ast.Expr, s scope) routerValue {
	switch e := expr.(type) {
	case *ast.ParenExpr:
		return a.eval(info, e.X, s)
	case *ast.UnaryExpr:
		return a.eval(info, e.X, s)
	case *ast.Ident:
		if v, ok := s.vars[e.Name]; ok {
			return v
		}
		if i, ok := s.params[e.Name]; ok {
			return routerValue{param: i}
		}
	case *ast.CallExpr:
		if sel, ok := e.Fun.(*ast.SelectorExpr); ok {
			if sel.Sel.Name == "Group" || sel.Sel.Name == "Route" || sel.Sel.Name == "Mount" {
				base := a.eval(info, sel.X, s)
				if prefix, ok := stringLit(e, 0); ok {
					base.prefix = joinRoute(base.prefix, prefix)
				}
				return base
			}
		}
		if len(e.Args) == 0 {
			for _, key := range a.callees(info, e) {
				if f := a.funcs[key]; f != nil && f.returns != nil {
					return *f.returns
				}
			}
		}
	}
	return rootRouter
}

func (a *routeAnalyzer) callees(info *funcInfo, call *ast.CallExpr) []string {
	switch fun := call.Fun.(type) {
	case *ast.Ident:
		key := info.pkg + "." + fun.Name
		if _, ok := a.funcs[key]; ok {
			return []string{key}
		}
	case *ast.SelectorExpr:
		if x, ok := fun.X.(*ast.Ident); ok {
			if dir, ok := info.file.imports[x.Name]; ok {
				key := dir + "." + fun.Sel.Name
				if _, ok := a.funcs[key]; ok {
					return []string{key}
				}
				// Not a package function: the identifier may be a variable
				// that shadows the import (server := server.New()), so fall
				// through to method lookup.
			}
		}
		candidates := a.methods[fun.Sel.Name]
		var local []string
		for _, key := range candidates {
			if a.funcs[key].pkg == info.pkg {
				local = append(local, key)
			}
		}
		if len(local) > 0 {
			return local
		}
		return candidates
	}
	return nil
}

// resolve returns a function's routes, including those registered by its
// callees, expressed relative to its own parameters or the router root.
func (a *routeAnalyzer) resolve(key string) []routeRecord {
	if routes, ok := a.memo[key]; ok {
		return routes
	}
	if a.active[key] {
		return nil
	}
	a.active[key] = true
	info := a.funcs[key]
	routes := append([]routeRecord(nil), info.routes...)
	for _, call := range info.calls {
		for _, callee := range call.callees {
			for _, r := range a.resolve(callee) {
				if r.base.param < 0 {
					continue // already rooted inside the callee; collected there
				}
				if r.base.param >= len(call.args) {
					continue
				}
				arg := call.args[r.base.param]
				r.base = routerValue{param: arg.param, prefix: joinRoute(arg.prefix, joinRoute(r.base.prefix, ""))}
				r.path = joinRoute(r.base.prefix, r.path)
				r.base.prefix = ""
				routes = append(routes, r)
			}
		}
	}
	delete(a.active, key)
	a.memo[key] = routes
	return routes
}

// joinRoute concatenates route segments and normalizes slashes: no doubles,
// no trailing slash, "/" for the root.
func joinRoute(prefix, suffix string) string {
	joined := prefix + "/" + suffix
	for strings.Contains(joined, "//") {
		joined = strings.ReplaceAll(joined, "//", "/")
	}
	if len(joined) > 1 {
		joined = strings.TrimSuffix(joined, "/")
	}
	return joined
}
