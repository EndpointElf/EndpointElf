package extract

import (
	"go/ast"
	"go/types"
	"net/http"
	"strings"

	"golang.org/x/tools/go/packages"
)

func (p *Program) detectHttpRouter(schemas map[string]*Schema) []Route {
	var routes []Route
	for _, pkg := range p.userPackages() {
		for _, file := range pkg.Syntax {
			ast.Inspect(file, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok || !p.isHttpRouterRegistration(pkg, call) {
					return true
				}
				routes = append(routes, p.routesFromHttpRouterCall(pkg, file, call, schemas)...)
				return true
			})
		}
	}
	return routes
}

func isHttpRouterRouteName(name string) bool {
	switch name {
	case "GET", "HEAD", "OPTIONS", "POST", "PUT", "PATCH", "DELETE",
		"Handle", "Handler", "HandlerFunc", "ServeFiles":
		return true
	default:
		return false
	}
}

func httpRouterMethodFromName(name string) string {
	switch name {
	case "GET":
		return http.MethodGet
	case "HEAD":
		return http.MethodHead
	case "OPTIONS":
		return http.MethodOptions
	case "POST":
		return http.MethodPost
	case "PUT":
		return http.MethodPut
	case "PATCH":
		return http.MethodPatch
	case "DELETE":
		return http.MethodDelete
	default:
		return ""
	}
}

// httpRouterFunc is the resolved *types.Func for call when it belongs to
// github.com/julienschmidt/httprouter. Identification is by the function's
// package path, never by method name or identifier text alone.
func (p *Program) httpRouterFunc(pkg *packages.Package, call *ast.CallExpr) *types.Func {
	if pkg == nil || pkg.TypesInfo == nil || call == nil {
		return nil
	}
	var obj types.Object
	switch fun := unparen(call.Fun).(type) {
	case *ast.SelectorExpr:
		obj = pkg.TypesInfo.ObjectOf(fun.Sel)
	case *ast.Ident:
		obj = pkg.TypesInfo.ObjectOf(fun)
	}
	fn, _ := obj.(*types.Func)
	if fn == nil || fn.Pkg() == nil || fn.Pkg().Path() != pkgHttpRouter {
		return nil
	}
	return fn
}

func (p *Program) isHttpRouterRegistration(pkg *packages.Package, call *ast.CallExpr) bool {
	fn := p.httpRouterFunc(pkg, call)
	if fn == nil {
		return false
	}
	return isHttpRouterRouteName(fn.Name())
}

func (p *Program) isHttpRouterNew(pkg *packages.Package, call *ast.CallExpr) bool {
	fn := p.httpRouterFunc(pkg, call)
	if fn == nil || fn.Name() != "New" {
		return false
	}
	sig, ok := fn.Type().(*types.Signature)
	return ok && sig.Recv() == nil
}

func (p *Program) routesFromHttpRouterCall(pkg *packages.Package, file *ast.File, call *ast.CallExpr, schemas map[string]*Schema) []Route {
	fn := p.httpRouterFunc(pkg, call)
	if fn == nil {
		return nil
	}
	sc := p.resolveCall(pkg, call)
	sc = shiftHttpRouterMethodExpr(pkg, call, sc)
	env := localEnvAround(pkg, file, call.Pos())

	strArg := func(i int) (string, bool) {
		if i >= len(sc.Args) {
			return "", false
		}
		return p.stringValueEnv(pkg, sc.Args[i], env)
	}
	pathArg := func(i int) ast.Expr {
		if i >= len(sc.Args) {
			return nil
		}
		return sc.Args[i]
	}

	var (
		methods []string
		relPath string
		handler ast.Expr
		ok      bool
	)

	switch fn.Name() {
	case "GET", "HEAD", "OPTIONS", "POST", "PUT", "PATCH", "DELETE":
		relPath, ok = strArg(0)
		if !ok {
			p.warnUnresolvedPath(call.Pos(), pathArg(0))
			return nil
		}
		methods = []string{httpRouterMethodFromName(fn.Name())}
		if len(sc.Args) > 1 {
			handler = sc.Args[1]
		}
	case "Handle", "Handler", "HandlerFunc":
		if len(sc.Args) < 3 {
			return nil
		}
		method, mok := p.methodValue(pkg, sc.Args[0])
		relPath, ok = strArg(1)
		if !ok {
			p.warnUnresolvedPath(call.Pos(), pathArg(1))
			return nil
		}
		if !mok || method == "" {
			return nil
		}
		methods = []string{method}
		handler = sc.Args[2]
	case "ServeFiles":
		relPath, ok = strArg(0)
		if !ok {
			p.warnUnresolvedPath(call.Pos(), pathArg(0))
			return nil
		}
		methods = []string{http.MethodGet}
		return p.httpRouterStaticRoutes(pkg, file, call, sc.RecvExpr, methods, relPath)
	default:
		return nil
	}

	if handler == nil || len(methods) == 0 {
		return nil
	}

	info := p.inspectHandler(pkg, handler, schemas)
	summary := commentBefore(file, call.Pos(), p.fset)
	src := p.position(call.Pos())
	methods = sortMethods(methods)

	var routes []Route
	for _, ref := range p.routerRefsOf(pkg, sc.RecvExpr) {
		if ref.unresolved {
			p.warnUnresolvedPath(call.Pos(), sc.RecvExpr)
			continue
		}
		full := joinPaths(templateOfState(ref), relPath)
		path, pathParams := httpRouterOpenAPIPath(full)
		for _, method := range methods {
			scoped := p.infoForMethod(pkg, handler, schemas, method, info)
			params := mergeHttpRouterParams(pathParams, scoped.params)
			routes = append(routes, finishRoute(Route{
				Method:      method,
				Path:        path,
				Summary:     summary,
				Framework:   FrameworkHttpRouter,
				Params:      append([]Param(nil), params...),
				RequestBody: scoped.body,
				Responses:   append([]Response(nil), scoped.responses...),
				Source:      src,
			}, scoped))
		}
	}
	return routes
}

func (p *Program) httpRouterStaticRoutes(pkg *packages.Package, file *ast.File, call *ast.CallExpr, recv ast.Expr, methods []string, relPath string) []Route {
	summary := commentBefore(file, call.Pos(), p.fset)
	src := p.position(call.Pos())
	info := handlerInfo{
		responses: []Response{{Status: http.StatusOK, Description: statusText(http.StatusOK)}},
	}
	methods = sortMethods(methods)

	var routes []Route
	for _, ref := range p.routerRefsOf(pkg, recv) {
		if ref.unresolved {
			p.warnUnresolvedPath(call.Pos(), recv)
			continue
		}
		full := joinPaths(templateOfState(ref), relPath)
		path, pathParams := httpRouterOpenAPIPath(full)
		params := mergeParams(pathParams, info.params)
		for _, method := range methods {
			routes = append(routes, finishRoute(Route{
				Method:    method,
				Path:      path,
				Summary:   summary,
				Framework: FrameworkHttpRouter,
				Params:    append([]Param(nil), params...),
				Responses: append([]Response(nil), info.responses...),
				Source:    src,
			}, info))
		}
	}
	return routes
}

// stateFromHttpRouterCall resolves httprouter.New(). Composite literals
// (&httprouter.Router{} / httprouter.Router{}) are handled in stateFromExpr.
func (p *Program) stateFromHttpRouterCall(pkg *packages.Package, call *ast.CallExpr) (objectState, bool) {
	if !p.isHttpRouterNew(pkg, call) {
		return objectState{}, false
	}
	return objectState{kind: kindHttpRouter, routerID: p.posKey(call.Pos())}, true
}

func (p *Program) importsHttpRouter() bool {
	for _, pkg := range p.userPackages() {
		for _, file := range pkg.Syntax {
			for _, spec := range file.Imports {
				if strings.Trim(spec.Path.Value, `"`) == pkgHttpRouter {
					return true
				}
			}
		}
		if pkg.Imports != nil {
			if _, ok := pkg.Imports[pkgHttpRouter]; ok {
				return true
			}
		}
	}
	return false
}

// shiftHttpRouterMethodExpr rewrites types.MethodExpr calls such as
// (*httprouter.Router).GET(r, "/ping", ping) so RecvExpr is the explicit
// receiver and Args are the registration arguments. Ordinary method calls
// (r.GET(...)) are left unchanged.
func shiftHttpRouterMethodExpr(pkg *packages.Package, call *ast.CallExpr, sc staticCall) staticCall {
	if pkg == nil || pkg.TypesInfo == nil || call == nil || len(sc.Args) == 0 {
		return sc
	}
	sel, ok := unparen(call.Fun).(*ast.SelectorExpr)
	if !ok {
		return sc
	}
	seln, ok := pkg.TypesInfo.Selections[sel]
	if !ok || seln.Kind() != types.MethodExpr {
		return sc
	}
	sc.RecvExpr = sc.Args[0]
	sc.Args = sc.Args[1:]
	return sc
}

// mergeHttpRouterParams copies handler-derived parameters onto the route.
// Path parameters are kept only when the current route template already
// declares that name, so a handler shared by /users and /users/:id does
// not attach "id" to GET /users. Query and header parameters are unchanged.
func mergeHttpRouterParams(pathParams, handlerParams []Param) []Param {
	declared := make(map[string]struct{}, len(pathParams))
	for _, p := range pathParams {
		if p.In == InPath {
			declared[p.Name] = struct{}{}
		}
	}
	var extra []Param
	for _, p := range handlerParams {
		if p.In == InPath {
			if _, ok := declared[p.Name]; !ok {
				continue
			}
		}
		extra = append(extra, p)
	}
	return mergeParams(pathParams, extra)
}

func httpRouterPathParam(name string) Param {
	return Param{
		Name:     name,
		In:       InPath,
		Required: true,
		Schema:   &Schema{Type: "string"},
	}
}

// httpRouterOpenAPIPath converts an httprouter path to an OpenAPI template.
// A wildcard starts at ':' or '*' and its name runs to the next '/' or end
// of path, including a static prefix in the same segment (/v:version).
// Already-braced {name} segments are passed through with the name verbatim
// so a second conversion is a no-op and ServeMux {$} / {name...} rules are
// not applied.
func httpRouterOpenAPIPath(path string) (string, []Param) {
	if path == "" {
		return "/", nil
	}
	var params []Param
	var b strings.Builder
	b.Grow(len(path) + 4)
	emit := func(name string) {
		if name == "" {
			return
		}
		b.WriteByte('{')
		b.WriteString(name)
		b.WriteByte('}')
		params = append(params, httpRouterPathParam(name))
	}
	i := 0
	for i < len(path) {
		switch path[i] {
		case '{':
			end := scanParamEnd(path, i)
			if end < 0 {
				b.WriteString(path[i:])
				i = len(path)
				continue
			}
			emit(path[i+1 : end])
			i = end + 1
		case ':', '*':
			j := i + 1
			for j < len(path) && path[j] != '/' {
				j++
			}
			emit(path[i+1 : j])
			i = j
		default:
			b.WriteByte(path[i])
			i++
		}
	}
	out := b.String()
	if out == "" {
		out = "/"
	}
	return out, params
}

func (in *inspector) handleHttpRouterCall(call *ast.CallExpr, sc staticCall) bool {
	fn := in.p.httpRouterFunc(in.pkg, call)
	if fn == nil {
		return false
	}
	switch fn.Name() {
	case "ByName":
		if len(sc.Args) >= 1 {
			if key, ok := in.p.stringValue(in.pkg, sc.Args[0]); ok && key != "" {
				in.params = mergeParams(in.params, []Param{{
					Name:     key,
					In:       InPath,
					Required: true,
					Schema:   &Schema{Type: "string"},
				}})
			}
		}
		return true
	case "ParamsFromContext":
		return true
	}
	return false
}
