package extract

import (
	"go/ast"
	"go/token"
	"net/http"
	"strconv"
	"strings"

	"golang.org/x/tools/go/packages"
)

func (p *Program) detectStdlib(schemas map[string]*Schema) []Route {
	var routes []Route
	for _, pkg := range p.userPackages() {
		for _, file := range pkg.Syntax {
			ast.Inspect(file, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				if p.isStdlibRegistration(pkg, call) {
					routes = append(routes, p.routesFromStdlibCall(pkg, file, call, schemas)...)
				}
				return true
			})
		}
	}
	if len(routes) == 0 {
		routes = append(routes, p.detectPathCheckedHandlers(schemas)...)
	}
	return routes
}

func (p *Program) isStdlibRegistration(pkg *packages.Package, call *ast.CallExpr) bool {
	sc := p.resolveCall(pkg, call)
	if sc.Name != "HandleFunc" && sc.Name != "Handle" {
		return false
	}
	if sc.PkgPath == pkgGorillaMux || sc.Recv == "Router" || sc.Recv == "Route" {
		return false
	}
	if t := p.typeOf(pkg, sc.RecvExpr); t != nil {
		if isMuxRouter(t) || isMuxRoute(t) {
			return false
		}
	}
	if sc.PkgPath == pkgNetHTTP {
		return sc.Recv == "" || sc.Recv == "ServeMux"
	}
	if sc.Recv == "ServeMux" {
		return true
	}
	if sc.Recv == "" && sc.RecvExpr != nil && p.isPkgName(pkg, sc.RecvExpr, pkgNetHTTP) {
		return true
	}
	if sc.RecvExpr != nil {
		if t := p.typeOf(pkg, sc.RecvExpr); isServeMux(t) {
			return true
		}
		if st, ok := p.stateFromExpr(pkg, sc.RecvExpr); ok && st.kind == kindServeMux {
			return true
		}
	}
	return false
}

func (p *Program) routesFromStdlibCall(pkg *packages.Package, file *ast.File, call *ast.CallExpr, schemas map[string]*Schema) []Route {
	sc := p.resolveCall(pkg, call)
	if len(sc.Args) < 2 {
		return nil
	}
	pattern, ok := p.stringValue(pkg, sc.Args[0])
	if !ok {
		env := localEnvAround(pkg, file, call.Pos())
		pattern, ok = p.stringValueEnv(pkg, sc.Args[0], env)
		if !ok {
			return nil
		}
	}

	method, path := parsePattern(pattern)
	path, pathParams := openAPIPath(path)

	info := p.inspectHandler(pkg, sc.Args[1], schemas)
	params := mergeParams(pathParams, info.params)

	methods := []string(nil)
	if method != "" {
		methods = []string{method}
	} else if len(info.methods) > 0 {
		methods = info.methods
	}
	defaulted := false
	if len(methods) == 0 {
		methods = []string{http.MethodGet}
		defaulted = true
	}

	summary := commentBefore(file, call.Pos(), p.fset)
	src := p.position(call.Pos())

	var routes []Route
	for _, m := range methods {
		routes = append(routes, Route{
			Method:          m,
			Path:            path,
			Summary:         summary,
			Framework:       FrameworkStdlib,
			Params:          append([]Param(nil), params...),
			RequestBody:     info.body,
			Responses:       append([]Response(nil), info.responses...),
			Source:          src,
			MethodDefaulted: defaulted,
		})
	}
	return routes
}

func localEnvAround(pkg *packages.Package, file *ast.File, pos token.Pos) map[string]string {
	env := map[string]string{}
	if file == nil {
		return env
	}
	ast.Inspect(file, func(n ast.Node) bool {
		switch fn := n.(type) {
		case *ast.FuncDecl:
			if fn.Body != nil && fn.Pos() <= pos && pos <= fn.End() {
				for k, v := range localStringEnv(fn) {
					env[k] = v
				}
			}
		case *ast.FuncLit:
			if fn.Body != nil && fn.Pos() <= pos && pos <= fn.End() {
				for k, v := range localStringEnv(fn) {
					env[k] = v
				}
			}
		}
		return true
	})
	_ = pkg
	return env
}

// detectPathCheckedHandlers finds custom handlers that branch on r.URL.Path
// instead of registering with ServeMux. Used when no mux registrations exist.
func (p *Program) detectPathCheckedHandlers(schemas map[string]*Schema) []Route {
	var routes []Route
	for _, pkg := range p.userPackages() {
		for _, file := range pkg.Syntax {
			ast.Inspect(file, func(n ast.Node) bool {
				var body *ast.BlockStmt
				var fn ast.Node
				switch x := n.(type) {
				case *ast.FuncLit:
					if looksLikeHTTPHandlerType(x.Type) {
						body = x.Body
						fn = x
					}
				case *ast.FuncDecl:
					if looksLikeHTTPHandlerType(x.Type) {
						body = x.Body
						fn = x
					}
				}
				if body == nil {
					return true
				}
				paths := pathEqualities(body)
				if len(paths) == 0 {
					return true
				}
				info := p.inspectResolved(resolvedHandler{
					pkg:  pkg,
					file: file,
					body: body,
					fn:   fn,
					name: "pathcheck",
				}, schemas, make(map[string]bool), 0)
				if len(info.responses) == 0 {
					info.responses = []Response{{Status: http.StatusOK, Description: statusText(http.StatusOK)}}
				}
				for _, path := range paths {
					path, pathParams := openAPIPath(path)
					params := mergeParams(pathParams, info.params)
					methods := info.methods
					defaulted := false
					if len(methods) == 0 {
						methods = []string{http.MethodGet}
						defaulted = true
					}
					for _, m := range methods {
						routes = append(routes, Route{
							Method:          m,
							Path:            path,
							Framework:       FrameworkStdlib,
							Params:          append([]Param(nil), params...),
							RequestBody:     info.body,
							Responses:       append([]Response(nil), info.responses...),
							Source:          p.position(n.Pos()),
							MethodDefaulted: defaulted,
						})
					}
				}
				return true
			})
		}
	}
	return routes
}

func looksLikeHTTPHandlerType(ft *ast.FuncType) bool {
	if ft == nil || ft.Params == nil || len(ft.Params.List) < 2 {
		return false
	}
	return true
}

func pathEqualities(body *ast.BlockStmt) []string {
	var paths []string
	seen := map[string]bool{}
	ast.Inspect(body, func(n ast.Node) bool {
		bin, ok := n.(*ast.BinaryExpr)
		if !ok || (bin.Op != token.EQL && bin.Op != token.NEQ) {
			return true
		}
		pathExpr, lit := pathCompare(bin)
		if pathExpr == nil || lit == nil {
			return true
		}
		s, err := strconv.Unquote(lit.Value)
		if err != nil || s == "" || !strings.HasPrefix(s, "/") {
			return true
		}
		// `r.URL.Path != "/ping"` is the "not this path" check used as a 404 guard
		// for a handler that only serves /ping. Treat both == and != as a route.
		if !seen[s] {
			seen[s] = true
			paths = append(paths, s)
		}
		return true
	})
	return paths
}

func pathCompare(bin *ast.BinaryExpr) (pathExpr *ast.SelectorExpr, lit *ast.BasicLit) {
	match := func(a, b ast.Expr) (*ast.SelectorExpr, *ast.BasicLit) {
		sel, ok := a.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "Path" {
			return nil, nil
		}
		if inner, ok := sel.X.(*ast.SelectorExpr); !ok || inner.Sel.Name != "URL" {
			return nil, nil
		}
		if l, ok := b.(*ast.BasicLit); ok && l.Kind == token.STRING {
			return sel, l
		}
		return nil, nil
	}
	if s, l := match(bin.X, bin.Y); s != nil {
		return s, l
	}
	return match(bin.Y, bin.X)
}
