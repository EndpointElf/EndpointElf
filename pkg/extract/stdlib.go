package extract

import (
	"go/ast"
	"go/token"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"golang.org/x/tools/go/packages"
)

type stdlibLeaf struct {
	pkg     *packages.Package
	file    *ast.File
	call    *ast.CallExpr
	mux     string
	pattern string
	handler ast.Expr
}

type stdlibMount struct {
	parent string
	child  string
	prefix string
}

func (p *Program) detectStdlib(schemas map[string]*Schema) []Route {
	leaves, mounts := p.collectStdlibLeavesAndMounts()

	byChild := make(map[string][]stdlibMount, len(mounts))
	for _, m := range mounts {
		if m.child == "" || m.child == m.parent {
			continue
		}
		byChild[m.child] = append(byChild[m.child], m)
	}

	chiSites := p.chiServeMuxSites()

	var routes []Route
	for _, l := range leaves {
		sites := chiSites[l.mux]
		if len(sites) > 0 {
			seen := map[string]bool{}
			for _, s := range sites {
				seen[s.prefix] = true
				routes = append(routes, p.routesFromStdlibLeafWithMW(l, s.prefix, s.mwIDs, schemas)...)
			}
			for _, prefix := range muxPublicPrefixes(l.mux, byChild) {
				if prefix == "" || seen[prefix] {
					continue
				}
				routes = append(routes, p.routesFromStdlibLeaf(l, prefix, schemas)...)
			}
			continue
		}
		for _, prefix := range muxPublicPrefixes(l.mux, byChild) {
			routes = append(routes, p.routesFromStdlibLeaf(l, prefix, schemas)...)
		}
	}
	if len(routes) == 0 {
		routes = append(routes, p.detectPathCheckedHandlers(schemas)...)
	}
	return routes
}

func (p *Program) collectStdlibLeavesAndMounts() ([]stdlibLeaf, []stdlibMount) {
	var leaves []stdlibLeaf
	var mounts []stdlibMount
	for _, pkg := range p.userPackages() {
		for _, file := range pkg.Syntax {
			ast.Inspect(file, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok || !p.isStdlibRegistration(pkg, call) {
					return true
				}
				sc := p.resolveCall(pkg, call)
				if len(sc.Args) < 2 {
					return true
				}
				pattern, ok := p.resolveRoutePath(pkg, file, sc.Args[0], call.Pos())
				if !ok {
					p.warnUnresolvedPath(call.Pos(), sc.Args[0])
					return true
				}
				mux := p.stdlibMuxKey(pkg, call)
				handler := sc.Args[1]
				if child, strip := p.mountedServeMux(pkg, handler); child != "" {
					mounts = append(mounts, stdlibMount{
						parent: mux,
						child:  child,
						prefix: stdlibMountPrefix(pattern, strip),
					})
					return true
				}
				leaves = append(leaves, stdlibLeaf{
					pkg:     pkg,
					file:    file,
					call:    call,
					mux:     mux,
					pattern: pattern,
					handler: handler,
				})
				return true
			})
		}
	}
	return leaves, mounts
}

func (p *Program) isStdlibRegistration(pkg *packages.Package, call *ast.CallExpr) bool {
	sc := p.resolveCall(pkg, call)
	if sc.Name != "HandleFunc" && sc.Name != "Handle" {
		return false
	}
	if sc.PkgPath == pkgGorillaMux || sc.PkgPath == pkgGin || isChiPkgPath(sc.PkgPath) || sc.Recv == "Router" || sc.Recv == "Route" || sc.Recv == "Engine" || sc.Recv == "RouterGroup" {
		return false
	}
	if t := p.typeOf(pkg, sc.RecvExpr); t != nil {
		if isMuxRouter(t) || isMuxRoute(t) || isGinRouter(t) || isChiRouter(t) {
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

func (p *Program) routesFromStdlibLeaf(l stdlibLeaf, prefix string, schemas map[string]*Schema) []Route {
	return p.routesFromStdlibLeafWithMW(l, prefix, nil, schemas)
}

func (p *Program) routesFromStdlibLeafWithMW(l stdlibLeaf, prefix string, mwIDs []string, schemas map[string]*Schema) []Route {
	method, path := parsePattern(l.pattern)
	if prefix != "" {
		path = joinPaths(prefix, path)
	}
	path, pathParams := openAPIPath(path)

	info := p.inspectHandler(l.pkg, l.handler, schemas)
	if len(mwIDs) > 0 {
		info = p.applyChiMiddleware(mwIDs, info, schemas)
	}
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
	methods = sortMethods(methods)

	summary := commentBefore(l.file, l.call.Pos(), p.fset)
	src := p.position(l.call.Pos())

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

func (p *Program) stdlibMuxKey(pkg *packages.Package, call *ast.CallExpr) string {
	sc := p.resolveCall(pkg, call)
	if sc.PkgPath == pkgNetHTTP && sc.Recv == "" {
		return defaultServeMuxKey
	}
	if sc.RecvExpr != nil && p.isPkgName(pkg, sc.RecvExpr, pkgNetHTTP) {
		return defaultServeMuxKey
	}
	if key := p.serveMuxKey(pkg, sc.RecvExpr); key != "" {
		return key
	}
	if sc.Recv == "ServeMux" && sc.RecvExpr != nil {
		return p.posKey(sc.RecvExpr.Pos())
	}
	return p.posKey(call.Pos())
}

func (p *Program) mountedServeMux(pkg *packages.Package, expr ast.Expr) (muxKey, strip string) {
	return p.mountedServeMuxDepth(pkg, expr, 0)
}

func (p *Program) mountedServeMuxDepth(pkg *packages.Package, expr ast.Expr, depth int) (string, string) {
	expr = unparen(expr)
	if expr == nil || depth > maxHandlerDepth {
		return "", ""
	}
	if key := p.serveMuxKey(pkg, expr); key != "" {
		return key, ""
	}
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return "", ""
	}
	sc := p.resolveCall(pkg, call)
	if sc.Name == "HandlerFunc" && (sc.PkgPath == pkgNetHTTP || sc.PkgPath == "") {
		return "", ""
	}
	if sc.Name == "NewServeMux" && (sc.PkgPath == pkgNetHTTP || sc.PkgPath == "") {
		if key := p.serveMuxKey(pkg, call); key != "" {
			return key, ""
		}
		return p.posKey(call.Pos()), ""
	}
	strip := ""
	start := 0
	if sc.Name == "StripPrefix" && (sc.PkgPath == pkgNetHTTP || sc.PkgPath == "") && len(sc.Args) >= 2 {
		strip, _ = p.stringValue(pkg, sc.Args[0])
		start = 1
	}
	for i := start; i < len(sc.Args); i++ {
		key, inner := p.mountedServeMuxDepth(pkg, sc.Args[i], depth+1)
		if key == "" {
			continue
		}
		if strip == "" {
			strip = inner
		} else if inner != "" {
			strip = joinPaths(strip, inner)
		}
		return key, strip
	}
	return "", ""
}

func stdlibMountPrefix(pattern, strip string) string {
	if strip != "" {
		return trimMountPrefix(strip)
	}
	_, path := parsePattern(pattern)
	return trimMountPrefix(path)
}

func trimMountPrefix(path string) string {
	path = strings.TrimSpace(path)
	if path == "" || path == "/" {
		return ""
	}
	path = strings.TrimSuffix(path, "/")
	for path != "" {
		i := strings.LastIndex(path, "/")
		var last string
		if i < 0 {
			last = path
		} else {
			last = path[i+1:]
		}
		if last == "{$}" || last == "$" || (strings.HasPrefix(last, "{") && strings.HasSuffix(last, "...}")) {
			if i < 0 {
				return ""
			}
			path = path[:i]
			continue
		}
		break
	}
	if path == "" {
		return ""
	}
	if !strings.HasPrefix(path, "/") {
		if i := strings.Index(path, "/"); i >= 0 {
			path = path[i:]
		} else {
			path = "/" + path
		}
	}
	return path
}

func muxPublicPrefixes(key string, byChild map[string][]stdlibMount) []string {
	return muxPublicPrefixesVisit(key, byChild, nil)
}

func muxPublicPrefixesVisit(key string, byChild map[string][]stdlibMount, visiting map[string]bool) []string {
	if key == "" {
		return []string{""}
	}
	parents := byChild[key]
	if len(parents) == 0 {
		return []string{""}
	}
	if visiting == nil {
		visiting = map[string]bool{}
	}
	if visiting[key] {
		return []string{""}
	}
	visiting[key] = true
	var out []string
	seen := map[string]bool{}
	for _, m := range parents {
		for _, parentPrefix := range muxPublicPrefixesVisit(m.parent, byChild, visiting) {
			full := joinPaths(parentPrefix, m.prefix)
			if full == "/" {
				full = ""
			}
			if seen[full] {
				continue
			}
			seen[full] = true
			out = append(out, full)
		}
	}
	delete(visiting, key)
	if len(out) == 0 {
		return []string{""}
	}
	sort.Strings(out)
	return out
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
				for k, v := range localStringEnv(fn, pos) {
					env[k] = v
				}
			}
		case *ast.FuncLit:
			if fn.Body != nil && fn.Pos() <= pos && pos <= fn.End() {
				for k, v := range localStringEnv(fn, pos) {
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
