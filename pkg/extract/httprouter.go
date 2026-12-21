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
		params := mergeParams(pathParams, info.params)
		for _, method := range methods {
			routes = append(routes, Route{
				Method:      method,
				Path:        path,
				Summary:     summary,
				Framework:   FrameworkHttpRouter,
				Params:      append([]Param(nil), params...),
				RequestBody: info.body,
				Responses:   append([]Response(nil), info.responses...),
				Source:      src,
			})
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
			routes = append(routes, Route{
				Method:    method,
				Path:      path,
				Summary:   summary,
				Framework: FrameworkHttpRouter,
				Params:    append([]Param(nil), params...),
				Responses: append([]Response(nil), info.responses...),
				Source:    src,
			})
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

func httpRouterOpenAPIPath(path string) (string, []Param) {
	return openAPIPathNames(convertGinWildcards(path), false)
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
