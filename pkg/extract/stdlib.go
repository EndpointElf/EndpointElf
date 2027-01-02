package extract

import (
	"go/ast"
	"go/token"
	"go/types"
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
	// methods, when non-empty, are HTTP methods taken from a wrapper call
	// site (variadic ...string, []string, or http.Method* constants). They
	// override parsePattern and handler-body method detection.
	methods []string
	// fromWrapper is true when the leaf was produced by expanding a
	// user-defined registration helper rather than a direct mux.Handle.
	fromWrapper bool
}

type stdlibMount struct {
	parent string
	child  string
	prefix string
	// strip is the http.StripPrefix value when the child is wrapped; empty
	// means a raw mount that leaves URL.Path unchanged.
	strip string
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

	chiSites := expandChiMuxSites(p.chiServeMuxSites(), mounts)
	served := p.independentlyServedMuxes()

	var routes []Route
	hasDirect := false
	for _, l := range leaves {
		n := len(routes)
		seenPublic := map[string]bool{}
		for _, s := range chiSites[l.mux] {
			pub, ok := stdlibPublicPath(l, s)
			if !ok {
				continue
			}
			seenPublic[pub] = true
			strip := ""
			if !s.raw {
				strip = s.strip
			}
			routes = append(routes, p.routesFromStdlibLeafPath(l, pub, s.mwIDs, schemas, strip)...)
		}
		// Muxes with no chi involvement keep stdlib mount composition.
		// A mux reachable through chi mounts only emits stdlib-composed
		// prefixes whose ancestor chain reaches an independently served mux
		// (the empty prefix when the leaf itself is served, or a parent
		// chain that is). Otherwise a raw nested stdlib mount's prefix is
		// composed with the leaf's already-absolute pattern and produces
		// unreachable paths such as /rawapi/sub/rawapi/sub/raw.
		pubs := muxPublicSites(l.mux, byChild)
		if len(chiSites[l.mux]) > 0 {
			pubs = muxServedPublicSites(l.mux, byChild, served)
		}
		for _, pub := range pubs {
			_, path := parsePattern(l.pattern)
			if pub.prefix != "" {
				path = joinPaths(pub.prefix, path)
			}
			if seenPublic[path] {
				continue
			}
			routes = append(routes, p.routesFromStdlibLeafPath(l, path, nil, schemas, pub.strip)...)
		}
		if len(routes) > n && !l.fromWrapper {
			hasDirect = true
		}
	}
	// Path-checked custom handlers are a fallback for trees with no direct
	// ServeMux leaves. Wrapper expansion must not suppress that scan.
	if !hasDirect {
		routes = append(routes, p.detectPathCheckedHandlers(schemas)...)
	}
	return routes
}

func (p *Program) collectStdlibLeavesAndMounts() ([]stdlibLeaf, []stdlibMount) {
	p.ensureWrappers()
	var leaves []stdlibLeaf
	var mounts []stdlibMount
	for _, pkg := range p.userPackages() {
		for _, file := range pkg.Syntax {
			ast.Inspect(file, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok || !p.isStdlibRegistration(pkg, call) {
					return true
				}
				base := p.resolveCall(pkg, call)
				if len(base.Args) < 2 {
					return true
				}
				mux := p.stdlibMuxKey(pkg, call)
				for _, sub := range p.eachRangeSubst(pkg, file, call) {
					sc, bad := p.applyRangeSubst(pkg, base, sub)
					if bad != nil {
						p.warnUnresolvedPath(call.Pos(), bad)
						continue
					}
					if len(sc.Args) < 2 {
						continue
					}
					pattern, ok := p.stringValueOwned(pkg, sc.Args[0], localEnvAround(pkg, file, call.Pos()))
					if !ok {
						if sub.active() || !p.skipUnresolvedWrapperPath(pkg, call.Pos(), sc.Args[0]) {
							p.warnUnresolvedPath(call.Pos(), sc.Args[0])
						}
						continue
					}
					handler := sc.Args[1]
					if child, strip := p.mountedServeMux(pkg, handler); child != "" {
						mounts = append(mounts, stdlibMount{
							parent: mux,
							child:  child,
							prefix: stdlibMountPrefix(pattern, strip),
							strip:  strip,
						})
						continue
					}
					if p.skipUnknownTableHandlerArg(pkg, base.Args, 1, handler, sub, call.Pos()) {
						continue
					}
					leaves = append(leaves, stdlibLeaf{
						pkg:     pkg,
						file:    file,
						call:    call,
						mux:     mux,
						pattern: pattern,
						handler: handler,
					})
				}
				return true
			})
		}
	}
	wLeaves, wMounts := p.wrapperStdlibLeavesAndMounts()
	leaves = append(leaves, wLeaves...)
	mounts = append(mounts, wMounts...)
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
		if path, ok := namedTypePkgPath(t); ok && path != pkgNetHTTP {
			// Promoted net/http.ServeMux methods on an embedding type still
			// register; methods declared by the outer type do not.
			if sc.PkgPath == pkgNetHTTP && (sc.Recv == "" || sc.Recv == "ServeMux") {
				return true
			}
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
	_, path := parsePattern(l.pattern)
	if prefix != "" {
		path = joinPaths(prefix, path)
	}
	return p.routesFromStdlibLeafPath(l, path, mwIDs, schemas, "")
}

func (p *Program) routesFromStdlibLeafPath(l stdlibLeaf, path string, mwIDs []string, schemas map[string]*Schema, stripPrefix string) []Route {
	method, _ := parsePattern(l.pattern)
	path, pathParams := openAPIPath(path)

	hPkg := p.exprPkg(l.pkg, l.handler)
	info := p.inspectHandler(hPkg, l.handler, schemas)
	applyMW := func(info handlerInfo, method string) handlerInfo {
		if len(mwIDs) == 0 {
			return info
		}
		return p.applyChiMiddleware(mwIDs, info, schemas, method)
	}

	summary := commentBefore(l.file, l.call.Pos(), p.fset)
	src := p.position(l.call.Pos())

	allowed := methodList(method)
	if len(l.methods) > 0 {
		allowed = append([]string(nil), l.methods...)
	}
	if isCatchAllOrPrefix(path) {
		if expanded := p.expandDispatchRoutes(hPkg, l.handler, schemas, expandOpts{
			framework:      FrameworkStdlib,
			summary:        summary,
			regSrc:         src,
			registeredPath: path,
			allowedMethods: allowed,
			stripPrefix:    stripPrefix,
			applyMW:        applyMW,
		}); expanded != nil {
			return expanded
		}
	}

	methods := []string(nil)
	if len(l.methods) > 0 {
		methods = append([]string(nil), l.methods...)
	} else if method != "" {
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

	var routes []Route
	for _, m := range methods {
		scoped := applyMW(p.infoForMethod(hPkg, l.handler, schemas, m, info), m)
		params := mergeParams(append([]Param(nil), pathParams...), scoped.params)
		routes = append(routes, finishRoute(Route{
			Method:          m,
			Path:            path,
			Summary:         summary,
			Framework:       FrameworkStdlib,
			Params:          params,
			RequestBody:     scoped.body,
			Responses:       append([]Response(nil), scoped.responses...),
			Source:          src,
			MethodDefaulted: defaulted,
		}, scoped))
	}
	return routes
}

// isNetHTTPServeCall reports whether sc starts a net/http server
// (ListenAndServe, ListenAndServeTLS, Serve, ServeTLS on Server or as
// package functions). Outbound clients (Get, Do, Post) are not matches.
func (p *Program) isNetHTTPServeCall(pkg *packages.Package, sc staticCall) bool {
	switch sc.Name {
	case "ListenAndServe", "ListenAndServeTLS", "Serve", "ServeTLS":
	default:
		return false
	}
	if t := p.typeOf(pkg, sc.RecvExpr); t != nil {
		if path, ok := namedTypePkgPath(t); ok && path != pkgNetHTTP {
			// Promoted net/http.Server methods on an embedding type still
			// start a server; methods declared by the outer type do not.
			if sc.PkgPath == pkgNetHTTP && (sc.Recv == "" || sc.Recv == "Server") {
				return true
			}
			if sc.RecvExpr != nil && p.isPkgName(pkg, sc.RecvExpr, pkgNetHTTP) {
				return true
			}
			return false
		}
		if isHTTPServer(t) {
			return true
		}
	}
	if sc.Recv == "Server" {
		return true
	}
	if sc.PkgPath == pkgNetHTTP && sc.Recv == "" {
		return true
	}
	if sc.RecvExpr != nil && p.isPkgName(pkg, sc.RecvExpr, pkgNetHTTP) {
		return true
	}
	return false
}

func (p *Program) isHTTPServerLit(pkg *packages.Package, lit *ast.CompositeLit) bool {
	if lit == nil {
		return false
	}
	if isHTTPServer(p.typeOf(pkg, lit)) {
		return true
	}
	typ := unparen(lit.Type)
	if star, ok := typ.(*ast.StarExpr); ok {
		typ = unparen(star.X)
	}
	sel, ok := typ.(*ast.SelectorExpr)
	return ok && sel.Sel != nil && sel.Sel.Name == "Server" && p.isPkgName(pkg, sel.X, pkgNetHTTP)
}

func (p *Program) independentlyServedMuxes() map[string]bool {
	out := map[string]bool{}
	mark := func(pkg *packages.Package, expr ast.Expr) {
		if expr == nil {
			out[defaultServeMuxKey] = true
			return
		}
		if ident, ok := unparen(expr).(*ast.Ident); ok && ident.Name == "nil" {
			out[defaultServeMuxKey] = true
			return
		}
		if key, _ := p.serveMuxFromHandlerExpr(pkg, expr); key != "" {
			out[key] = true
			return
		}
		if key := p.serveMuxKey(pkg, expr); key != "" {
			out[key] = true
		}
	}
	for _, pkg := range p.userPackages() {
		for _, file := range pkg.Syntax {
			ast.Inspect(file, func(n ast.Node) bool {
				switch node := n.(type) {
				case *ast.CallExpr:
					sc := p.resolveCall(pkg, node)
					switch sc.Name {
					case "ListenAndServe", "ListenAndServeTLS", "Serve", "ServeTLS":
						// Server methods take no handler argument; the Handler
						// field is marked via CompositeLit / assignment.
						if sc.Recv == "Server" || !p.isNetHTTPServeCall(pkg, sc) {
							return true
						}
						if h := netHTTPServeHandlerArg(sc); h != nil {
							mark(pkg, h)
						}
					case "Handle", "HandleFunc":
						if len(sc.Args) < 2 || sc.Recv == "ServeMux" {
							return true
						}
						if sc.PkgPath != pkgNetHTTP && !(sc.Recv == "" && sc.RecvExpr != nil && p.isPkgName(pkg, sc.RecvExpr, pkgNetHTTP)) {
							return true
						}
						pat, ok := p.stringValue(pkg, sc.Args[0])
						if !ok {
							return true
						}
						_, path := parsePattern(pat)
						if path != "/" && path != "/{$}" {
							return true
						}
						if key, _ := p.serveMuxFromHandlerExpr(pkg, sc.Args[1]); key != "" {
							out[key] = true
						}
					}
				case *ast.CompositeLit:
					if !isHTTPServer(p.typeOf(pkg, node)) {
						return true
					}
					for _, elt := range node.Elts {
						kv, ok := elt.(*ast.KeyValueExpr)
						if !ok {
							continue
						}
						key, ok := kv.Key.(*ast.Ident)
						if !ok || key.Name != "Handler" {
							continue
						}
						mark(pkg, kv.Value)
					}
				case *ast.AssignStmt:
					for i, lhs := range node.Lhs {
						sel, ok := unparen(lhs).(*ast.SelectorExpr)
						if !ok || sel.Sel == nil || sel.Sel.Name != "Handler" {
							continue
						}
						if !p.isHTTPServerHandlerSel(pkg, sel) {
							continue
						}
						var rhs ast.Expr
						if len(node.Rhs) == 1 {
							rhs = node.Rhs[0]
						} else if i < len(node.Rhs) {
							rhs = node.Rhs[i]
						} else {
							continue
						}
						mark(pkg, rhs)
					}
				}
				return true
			})
		}
	}
	return out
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
	if p.isNetHTTPHandlerFuncConversion(pkg, call) {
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

// expandChiMuxSites walks stdlib ServeMux mounts hanging off a chi-mounted
// mux so descendant leaves get the chi prefix, rewrite, and middleware.
func expandChiMuxSites(base map[string][]chiSite, mounts []stdlibMount) map[string][]chiSite {
	if len(base) == 0 {
		return base
	}
	byParent := map[string][]stdlibMount{}
	for _, m := range mounts {
		if m.child == "" || m.child == m.parent {
			continue
		}
		byParent[m.parent] = append(byParent[m.parent], m)
	}
	out := make(map[string][]chiSite, len(base))
	seen := map[string]map[string]bool{}
	add := func(mux string, site chiSite) bool {
		key := site.prefix + "\x00" + site.strip + "\x00" + strings.Join(site.mwIDs, ",") + "\x00" + fmtRaw(site.raw)
		if seen[mux][key] {
			return false
		}
		if seen[mux] == nil {
			seen[mux] = map[string]bool{}
		}
		seen[mux][key] = true
		out[mux] = append(out[mux], site)
		return true
	}
	type item struct {
		mux  string
		site chiSite
	}
	var queue []item
	for mux, sites := range base {
		for _, s := range sites {
			if add(mux, s) {
				queue = append(queue, item{mux, s})
			}
		}
	}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, m := range byParent[cur.mux] {
			child := propagateChiMuxSite(cur.site, m)
			if add(m.child, child) {
				queue = append(queue, item{m.child, child})
			}
		}
	}
	for mux, sites := range out {
		sort.SliceStable(sites, func(i, j int) bool {
			if sites[i].prefix != sites[j].prefix {
				return sites[i].prefix < sites[j].prefix
			}
			if sites[i].strip != sites[j].strip {
				return sites[i].strip < sites[j].strip
			}
			return strings.Join(sites[i].mwIDs, ",") < strings.Join(sites[j].mwIDs, ",")
		})
		out[mux] = sites
	}
	return out
}

func fmtRaw(raw bool) string {
	if raw {
		return "1"
	}
	return "0"
}

func propagateChiMuxSite(parent chiSite, m stdlibMount) chiSite {
	child := chiSite{prefix: parent.prefix, mwIDs: parent.mwIDs}
	if m.strip != "" {
		child.raw = false
		if parent.raw {
			child.strip = m.strip
		} else {
			child.strip = joinPaths(parent.strip, m.strip)
		}
		return child
	}
	// Raw nested mount: the child mux sees the same URL.Path the parent saw.
	child.raw = parent.raw
	child.strip = parent.strip
	return child
}

// stdlibPublicPath is the URL a chi-mounted ServeMux leaf actually serves.
// Chi Mount leaves r.URL.Path unchanged. A raw child keeps its absolute
// pattern (reachable only under the chi mount). StripPrefix rewrites:
// public path = strip prefix + child path.
func stdlibPublicPath(l stdlibLeaf, site chiSite) (string, bool) {
	_, path := parsePattern(l.pattern)
	if site.raw {
		if stdlibCatchAll(l.pattern, path) {
			if site.prefix == "" {
				return "/", true
			}
			return site.prefix, true
		}
		if !pathReachableUnderMount(path, site.prefix) {
			return "", false
		}
		return path, true
	}
	pub := joinPaths(site.strip, path)
	if !pathReachableUnderMount(pub, site.prefix) {
		return "", false
	}
	return pub, true
}

func stdlibCatchAll(pattern, path string) bool {
	if path != "/" {
		return false
	}
	return !strings.Contains(pattern, "{$}")
}

func pathReachableUnderMount(path, mount string) bool {
	if mount == "" || mount == "/" {
		return true
	}
	if path == mount {
		return true
	}
	return strings.HasPrefix(path, strings.TrimSuffix(mount, "/")+"/")
}

func muxPublicPrefixes(key string, byChild map[string][]stdlibMount) []string {
	return muxPublicPrefixesVisit(key, byChild, nil)
}

// muxServedPublicPrefixes is muxPublicPrefixes restricted to chains that
// reach an independently served mux. A chi-mounted-only mux has no such
// chain and yields no prefixes.
type stdlibPub struct {
	prefix string
	strip  string
}

func muxServedPublicPrefixes(key string, byChild map[string][]stdlibMount, served map[string]bool) []string {
	return prefixesOfSites(muxServedPublicSites(key, byChild, served))
}

func muxServedPublicSites(key string, byChild map[string][]stdlibMount, served map[string]bool) []stdlibPub {
	return muxServedPublicSitesVisit(key, byChild, served, nil)
}

func muxServedPublicSitesVisit(key string, byChild map[string][]stdlibMount, served map[string]bool, visiting map[string]bool) []stdlibPub {
	if visiting == nil {
		visiting = map[string]bool{}
	}
	if visiting[key] {
		return nil
	}
	var out []stdlibPub
	seen := map[string]bool{}
	add := func(s stdlibPub) {
		id := s.prefix + "\x00" + s.strip
		if seen[id] {
			return
		}
		seen[id] = true
		out = append(out, s)
	}
	if served[key] {
		add(stdlibPub{})
	}
	parents := byChild[key]
	if len(parents) == 0 {
		sortStdlibPubs(out)
		return out
	}
	visiting[key] = true
	for _, m := range parents {
		for _, parent := range muxServedPublicSitesVisit(m.parent, byChild, served, visiting) {
			add(composeStdlibPub(parent, m))
		}
	}
	delete(visiting, key)
	sortStdlibPubs(out)
	return out
}

func muxPublicPrefixesVisit(key string, byChild map[string][]stdlibMount, visiting map[string]bool) []string {
	return prefixesOfSites(muxPublicSitesVisit(key, byChild, visiting))
}

func muxPublicSites(key string, byChild map[string][]stdlibMount) []stdlibPub {
	return muxPublicSitesVisit(key, byChild, nil)
}

func muxPublicSitesVisit(key string, byChild map[string][]stdlibMount, visiting map[string]bool) []stdlibPub {
	if key == "" {
		return []stdlibPub{{}}
	}
	parents := byChild[key]
	if len(parents) == 0 {
		return []stdlibPub{{}}
	}
	if visiting == nil {
		visiting = map[string]bool{}
	}
	if visiting[key] {
		return []stdlibPub{{}}
	}
	visiting[key] = true
	var out []stdlibPub
	seen := map[string]bool{}
	for _, m := range parents {
		for _, parent := range muxPublicSitesVisit(m.parent, byChild, visiting) {
			pub := composeStdlibPub(parent, m)
			id := pub.prefix + "\x00" + pub.strip
			if seen[id] {
				continue
			}
			seen[id] = true
			out = append(out, pub)
		}
	}
	delete(visiting, key)
	if len(out) == 0 {
		return []stdlibPub{{}}
	}
	sortStdlibPubs(out)
	return out
}

func composeStdlibPub(parent stdlibPub, m stdlibMount) stdlibPub {
	pub := stdlibPub{
		prefix: joinPaths(parent.prefix, m.prefix),
		strip:  parent.strip,
	}
	if pub.prefix == "/" {
		pub.prefix = ""
	}
	if m.strip != "" {
		pub.strip = joinPaths(parent.strip, m.strip)
	}
	return pub
}

func prefixesOfSites(sites []stdlibPub) []string {
	out := make([]string, 0, len(sites))
	seen := map[string]bool{}
	for _, s := range sites {
		if seen[s.prefix] {
			continue
		}
		seen[s.prefix] = true
		out = append(out, s.prefix)
	}
	return out
}

func sortStdlibPubs(out []stdlibPub) {
	sort.Slice(out, func(i, j int) bool {
		if out[i].prefix != out[j].prefix {
			return out[i].prefix < out[j].prefix
		}
		return out[i].strip < out[j].strip
	})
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
// Only functions installed as a server/root handler are treated as mounted at
// "/"; middleware and handlers registered elsewhere must not invent GET /.
func (p *Program) detectPathCheckedHandlers(schemas map[string]*Schema) []Route {
	rootBodies := p.rootInstalledHandlerBodies()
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
				if p.funcIsMiddleware(pkg, fn, body) {
					return true
				}
				if !rootBodies[body.Pos()] {
					return true
				}
				h := resolvedHandler{
					pkg:  pkg,
					file: file,
					body: body,
					fn:   fn,
					name: "pathcheck",
				}
				in := p.newInspector(h, schemas, newVisitSet(), 0, "")
				in.seedIncomingRequest(h.fn)
				if got := in.collectDispatch(body.List); len(got.arms) > 0 {
					opts := expandOpts{
						framework:      FrameworkStdlib,
						regSrc:         p.position(n.Pos()),
						registeredPath: "/",
					}
					for _, arm := range got.arms {
						routes = append(routes, p.routesFromDispatchArm(h, arm, schemas, opts)...)
					}
					routes = append(routes, p.fallbackDispatchRoutes(h, got.fallback, schemas, opts)...)
					return true
				}
				paths := pathEqualities(body)
				if len(paths) == 0 {
					return true
				}
				info := p.inspectResolved(h, schemas, newVisitSet(), 0, "")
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
						routes = append(routes, finishRoute(Route{
							Method:          m,
							Path:            path,
							Framework:       FrameworkStdlib,
							Params:          append([]Param(nil), params...),
							RequestBody:     info.body,
							Responses:       append([]Response(nil), info.responses...),
							Source:          p.position(n.Pos()),
							MethodDefaulted: defaulted,
						}, info))
					}
				}
				return true
			})
		}
	}
	return routes
}

// rootInstalledHandlerBodies is the set of function bodies installed as a
// server/root handler: assigned to http.Server.Handler, passed to
// ListenAndServe/ListenAndServeTLS/Serve/ServeTLS, or registered on the
// default mux at "/".
func (p *Program) rootInstalledHandlerBodies() map[token.Pos]bool {
	out := map[token.Pos]bool{}
	mark := func(pkg *packages.Package, expr ast.Expr) {
		p.markRootHandlerExpr(pkg, expr, out, newRootHandlerSeen(), 0)
	}
	for _, pkg := range p.userPackages() {
		for _, file := range pkg.Syntax {
			ast.Inspect(file, func(n ast.Node) bool {
				switch node := n.(type) {
				case *ast.CallExpr:
					sc := p.resolveCall(pkg, node)
					switch sc.Name {
					case "ListenAndServe", "ListenAndServeTLS", "Serve", "ServeTLS":
						if sc.Recv == "Server" || !p.isNetHTTPServeCall(pkg, sc) {
							return true
						}
						if h := netHTTPServeHandlerArg(sc); h != nil {
							mark(pkg, h)
						}
					case "Handle", "HandleFunc":
						if !p.isDefaultMuxRootRegistration(pkg, node, sc) {
							return true
						}
						if len(sc.Args) >= 2 {
							mark(pkg, sc.Args[1])
						}
					}
				case *ast.CompositeLit:
					if !p.isHTTPServerLit(pkg, node) {
						return true
					}
					for _, elt := range node.Elts {
						kv, ok := elt.(*ast.KeyValueExpr)
						if !ok {
							continue
						}
						key, ok := kv.Key.(*ast.Ident)
						if !ok || key.Name != "Handler" {
							continue
						}
						mark(pkg, kv.Value)
					}
				case *ast.AssignStmt:
					for i, lhs := range node.Lhs {
						sel, ok := unparen(lhs).(*ast.SelectorExpr)
						if !ok || sel.Sel == nil || sel.Sel.Name != "Handler" {
							continue
						}
						if !p.isHTTPServerHandlerSel(pkg, sel) {
							continue
						}
						var rhs ast.Expr
						if len(node.Rhs) == 1 {
							rhs = node.Rhs[0]
						} else if i < len(node.Rhs) {
							rhs = node.Rhs[i]
						} else {
							continue
						}
						mark(pkg, rhs)
					}
				}
				return true
			})
		}
	}
	return out
}

// rootHandlerVisit is one step in root-handler marking. elemIdx is part of
// the identity so hs[0] and hs[1] are not treated as the same visit.
type rootHandlerVisit struct {
	pos     token.Pos
	elemIdx int
}

// rootHandlerSeen tracks visit depth and the merged constructor environment
// already processed at each visit key so a later, strictly larger env can
// revisit the same position.
type rootHandlerSeen struct {
	depth map[rootHandlerVisit]int
	env   map[rootHandlerVisit]*constructorEnvSnap
	snaps *envSnapCache
}

func newRootHandlerSeen() *rootHandlerSeen {
	return &rootHandlerSeen{
		depth: map[rootHandlerVisit]int{},
		env:   map[rootHandlerVisit]*constructorEnvSnap{},
		snaps: newEnvSnapCache(),
	}
}

func skipRootHandlerVisit(seen *rootHandlerSeen, pos token.Pos, elemIdx, depth int, env constructorEnv) bool {
	if seen == nil || !pos.IsValid() {
		return false
	}
	if seen.depth == nil {
		seen.depth = map[rootHandlerVisit]int{}
	}
	if seen.env == nil {
		seen.env = map[rootHandlerVisit]*constructorEnvSnap{}
	}
	if seen.snaps == nil {
		seen.snaps = newEnvSnapCache()
	}
	key := rootHandlerVisit{pos: pos, elemIdx: elemIdx}
	incoming := snapshotEnv(env)
	prev, ok := seen.depth[key]
	if !ok || prev > depth {
		seen.depth[key] = depth
		seen.env[key] = incoming
		return false
	}
	if incoming == nil || envSnapSubsumes(seen.snaps, seen.env[key], incoming) {
		return true
	}
	seen.env[key] = unionEnvSnap(seen.snaps, seen.env[key], incoming)
	return false
}

func (p *Program) markRootHandlerExpr(pkg *packages.Package, expr ast.Expr, out map[token.Pos]bool, seen *rootHandlerSeen, depth int) {
	p.markRootHandlerExprAt(pkg, expr, out, seen, depth, -1)
}

func (p *Program) markRootHandlerExprAt(pkg *packages.Package, expr ast.Expr, out map[token.Pos]bool, seen *rootHandlerSeen, depth int, elemIdx int) {
	p.markRootHandlerExprAtEnv(pkg, expr, out, seen, depth, elemIdx, nil)
}

func (p *Program) markRootHandlerExprAtEnv(pkg *packages.Package, expr ast.Expr, out map[token.Pos]bool, seen *rootHandlerSeen, depth int, elemIdx int, env constructorEnv) {
	if pkg == nil || expr == nil || depth > maxHandlerDepth {
		return
	}
	expr = unparen(expr)
	// IndexExpr.Pos is X.Pos, so record-and-skip would hide hs in hs[0].
	if ix, ok := expr.(*ast.IndexExpr); ok {
		idx := -1
		if n, ok := p.intValue(pkg, ix.Index); ok && n >= 0 {
			idx = n
		}
		p.markRootHandlerExprAtEnv(pkg, ix.X, out, seen, depth+1, idx, env)
		return
	}
	if skipRootHandlerVisit(seen, expr.Pos(), elemIdx, depth, env) {
		return
	}
	if lit, ok := expr.(*ast.FuncLit); ok && lit.Body != nil && lit.Body.Pos().IsValid() {
		out[lit.Body.Pos()] = true
	}
	var hs []resolvedHandler
	if call, ok := expr.(*ast.CallExpr); ok {
		hs = p.resolveCallHandlerAt(pkg, call, 0, elemIdx)
	} else {
		hs = p.resolveHandler(pkg, expr, 0)
	}
	for _, h := range hs {
		if h.body != nil && h.body.Pos().IsValid() {
			out[h.body.Pos()] = true
		}
	}
	if lit := p.sliceOrArrayLit(pkg, expr); lit != nil {
		p.markRootHandlerSliceLit(pkg, lit, out, seen, depth, elemIdx)
	}
	sel, isSel := expr.(*ast.SelectorExpr)
	pkgSel := isSel && p.selectorBaseIsPkgName(pkg, sel)
	if !isSel || pkgSel {
		if init, initPkg := p.chiHandlerInitExpr(pkg, expr); init != nil && unparen(init) != expr {
			if initPkg == nil {
				initPkg = pkg
			}
			nextDepth := depth + 1
			if _, fromID := expr.(*ast.Ident); fromID {
				if _, toID := unparen(init).(*ast.Ident); toID {
					nextDepth = depth
				}
			}
			p.markRootHandlerExprAtEnv(initPkg, init, out, seen, nextDepth, elemIdx, env)
		}
	}
	if ident, ok := expr.(*ast.Ident); ok {
		p.markRootHandlerParam(pkg, ident, out, seen, depth, elemIdx)
	}
	if isSel && !pkgSel {
		p.markRootHandlerField(pkg, sel, out, seen, depth)
	}
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return
	}
	sc := p.resolveCall(pkg, call)
	if p.isNetHTTPHandlerFuncConversion(pkg, call) && len(sc.Args) > 0 {
		p.markRootHandlerExprAtEnv(pkg, sc.Args[0], out, seen, depth+1, -1, env)
	}
	for i, a := range sc.Args {
		if !p.shouldFollowHandlerArg(pkg, call, i) {
			continue
		}
		p.markRootHandlerExprAtEnv(pkg, a, out, seen, depth+1, -1, env)
	}
	p.markRootHandlerConstructorReturns(pkg, call, out, seen, depth, elemIdx, env)
}

// netHTTPServeHandlerArg is the handler argument of a net/http serve
// package function. ServeTLS takes (Listener, Handler, certFile, keyFile);
// ListenAndServe, ListenAndServeTLS, and Serve take the handler last.
func netHTTPServeHandlerArg(sc staticCall) ast.Expr {
	switch sc.Name {
	case "ServeTLS":
		if len(sc.Args) >= 2 {
			return sc.Args[1]
		}
	case "ListenAndServe", "ListenAndServeTLS", "Serve":
		if len(sc.Args) >= 2 {
			return sc.Args[len(sc.Args)-1]
		}
	}
	return nil
}

// markRootHandlerConstructorReturns follows return expressions of a
// constructor used as a root handler, so a local `h := HandlerFunc(...)`
// returned as `return h` is marked. Middleware constructors that take an
// http.Handler are left to argument unwrapping plus funcIsMiddleware.
func (p *Program) markRootHandlerConstructorReturns(pkg *packages.Package, call *ast.CallExpr, out map[token.Pos]bool, seen *rootHandlerSeen, depth int, elemIdx int, seed constructorEnv) {
	if call == nil {
		return
	}
	fnPkg, body, ft, _ := p.constructorCallBody(pkg, call)
	if body == nil {
		return
	}
	if p.funcTypeTakesHTTPHandler(fnPkg, ft) {
		return
	}
	visitEnv := constructorEnv(nil)
	if _, ok := unparen(call.Fun).(*ast.FuncLit); ok {
		visitEnv = seed
	}
	if skipRootHandlerVisit(seen, body.Pos(), elemIdx, depth, visitEnv) {
		return
	}
	var snaps *envSnapCache
	if seen != nil && seen.snaps != nil {
		snaps = seen.snaps
	} else {
		snaps = newEnvSnapCache()
	}
	w := &constructorWalker{
		p:              p,
		pkg:            fnPkg,
		named:          namedResultVars(fnPkg, ft),
		out:            out,
		seen:           seen,
		snaps:          snaps,
		depth:          depth,
		elemIdx:        elemIdx,
		labelBreaks:    map[string]*[]constructorEnv{},
		labelContinues: map[string]*[]constructorEnv{},
		gotoEnvs:       map[string][]constructorEnv{},
		gotoRepass:     map[string]int{},
	}
	w.walkStmts(body.List, constructorSeedEnv(call, seed), nil, nil)
}

// constructorSeedEnv is a clone of enclosing when call is an immediately
// invoked function literal, so captured locals keep their reaching values.
// Named functions start from an empty env.
func constructorSeedEnv(call *ast.CallExpr, enclosing constructorEnv) constructorEnv {
	env := constructorEnv{}
	if call == nil {
		return env
	}
	if _, ok := unparen(call.Fun).(*ast.FuncLit); !ok {
		return env
	}
	if cloned := cloneConstructorEnv(enclosing); cloned != nil {
		return cloned
	}
	return env
}

// constructorCallBody returns the body of a named function or an immediately
// invoked function literal at call. Non-invoked nested FuncLits are not
// constructors and are left to Inspect skip in resolveCallHandlerAt.
func (p *Program) constructorCallBody(pkg *packages.Package, call *ast.CallExpr) (bodyPkg *packages.Package, body *ast.BlockStmt, ft *ast.FuncType, fn ast.Node) {
	if call == nil {
		return nil, nil, nil, nil
	}
	if lit, ok := unparen(call.Fun).(*ast.FuncLit); ok && lit.Body != nil {
		if pkg == nil {
			return nil, nil, nil, nil
		}
		return pkg, lit.Body, lit.Type, lit
	}
	fnObj, ok := p.objectOf(pkg, call.Fun).(*types.Func)
	if ok {
		fnPkg, decl := p.findFuncDecl(fnObj)
		if decl != nil && decl.Body != nil {
			if fnPkg == nil {
				fnPkg = pkg
			}
			return fnPkg, decl.Body, decl.Type, decl
		}
	}
	// Local closure assigned once, e.g. monkey := func(fn, prefix) { return handle(fn, prefix, ...) }.
	if lit := p.calleeLocalFuncLit(pkg, call); lit != nil && lit.Body != nil && isHandlerLikeType(p.typeOf(pkg, call)) {
		return pkg, lit.Body, lit.Type, lit
	}
	return nil, nil, nil, nil
}

// constructorReach is one assignment RHS that reaches a local, with an
// optional tuple slot (resultIdx < 0 means the whole/single result).
type constructorReach struct {
	expr      ast.Expr
	resultIdx int
	// snap is the call-time constructorEnv when expr is an IIFE; nil means
	// no snapshot was saved and the later mark-site env should be used.
	// emptyEnvSnap (non-nil, empty) is a saved empty call-time env.
	snap *constructorEnvSnap
}

// constructorEnvSnap is an immutable snapshot of a constructorEnv. IIFE
// call-time environments share these by pointer so identical snapshots
// union and subsume in O(1).
type constructorEnvSnap struct {
	env constructorEnv
}

type snapPair struct {
	a, b *constructorEnvSnap
}

// emptyEnvSnap is a shared empty call-time snapshot. nil on constructorReach.snap
// means no snapshot was saved; emptyEnvSnap means a saved empty call-time env.
var emptyEnvSnap = &constructorEnvSnap{}

type envSnapCache struct {
	pairs    map[snapPair]*constructorEnvSnap
	subsumes map[snapPair]bool
}

func newEnvSnapCache() *envSnapCache {
	return &envSnapCache{
		pairs:    map[snapPair]*constructorEnvSnap{},
		subsumes: map[snapPair]bool{},
	}
}

func snapshotEnv(env constructorEnv) *constructorEnvSnap {
	if len(env) == 0 {
		return emptyEnvSnap
	}
	return &constructorEnvSnap{env: cloneConstructorEnv(env)}
}

func internEnvSnap(env constructorEnv) *constructorEnvSnap {
	if len(env) == 0 {
		return emptyEnvSnap
	}
	return &constructorEnvSnap{env: env}
}

func unionEnvSnap(c *envSnapCache, a, b *constructorEnvSnap) *constructorEnvSnap {
	if a == b || b == nil {
		return a
	}
	if a == nil {
		return b
	}
	if c != nil && c.pairs != nil {
		if merged, ok := c.pairs[snapPair{a: a, b: b}]; ok {
			return merged
		}
		if merged, ok := c.pairs[snapPair{a: b, b: a}]; ok {
			return merged
		}
	}
	if envSnapSubsumes(c, a, b) {
		return a
	}
	if envSnapSubsumes(c, b, a) {
		return b
	}
	merged := internEnvSnap(mergeConstructorEnv(c, a.env, b.env))
	if c != nil {
		if c.pairs == nil {
			c.pairs = map[snapPair]*constructorEnvSnap{}
		}
		c.pairs[snapPair{a: a, b: b}] = merged
	}
	return merged
}

func envSnapSubsumes(c *envSnapCache, have, add *constructorEnvSnap) bool {
	if have == add || add == nil || len(add.env) == 0 {
		return true
	}
	if have == nil {
		return false
	}
	key := snapPair{a: have, b: add}
	if c != nil && c.subsumes != nil {
		if v, ok := c.subsumes[key]; ok {
			return v
		}
	}
	ok := constructorEnvSubsumesWithCache(c, have.env, add.env)
	if c != nil {
		if c.subsumes == nil {
			c.subsumes = map[snapPair]bool{}
		}
		c.subsumes[key] = ok
	}
	return ok
}

// constructorEnv maps local variables onto the assignment RHS expressions
// that reach the current program point. Sequential overwrites replace the
// slice; branches union the arms that continue.
type constructorEnv map[types.Object][]constructorReach

const constructorGotoRepassBudget = 16

// constructorLoopSummaryPasses is the shared extra-pass budget for one
// summarizeSuppressedLoop tree. Nested loops consume this budget together so
// work stays linear in AST size times P, not P^D.
const constructorLoopSummaryPasses = 8

type constructorWalker struct {
	p                *Program
	pkg              *packages.Package
	named            []types.Object
	out              map[token.Pos]bool
	seen             *rootHandlerSeen
	snaps            *envSnapCache
	depth            int
	elemIdx          int
	labelBreaks      map[string]*[]constructorEnv
	labelContinues   map[string]*[]constructorEnv
	gotoEnvs         map[string][]constructorEnv
	gotoRepass       map[string]int
	inLoopRepass     bool
	summaryExtraLeft int
}

func (w *constructorWalker) takeSummaryExtraPass() bool {
	if w == nil || w.summaryExtraLeft <= 0 {
		return false
	}
	w.summaryExtraLeft--
	return true
}

func (w *constructorWalker) mergeGotoEnvs(extra map[string][]constructorEnv) {
	if w == nil || len(extra) == 0 {
		return
	}
	if w.gotoEnvs == nil {
		w.gotoEnvs = extra
		return
	}
	for name, envs := range extra {
		if len(envs) == 0 {
			continue
		}
		w.gotoEnvs[name] = append(w.gotoEnvs[name], envs...)
	}
}

func (w *constructorWalker) takeGotoRepass(name string) bool {
	if w == nil {
		return false
	}
	if w.gotoRepass == nil {
		w.gotoRepass = map[string]int{}
	}
	if w.gotoRepass[name] >= constructorGotoRepassBudget {
		return false
	}
	w.gotoRepass[name]++
	return true
}

func (w *constructorWalker) envSubsumes(have, add constructorEnv) bool {
	var c *envSnapCache
	if w != nil {
		c = w.snaps
	}
	return constructorEnvSubsumesWithCache(c, have, add)
}

func (w *constructorWalker) mergeEnv(a, b constructorEnv) constructorEnv {
	var c *envSnapCache
	if w != nil {
		c = w.snaps
	}
	return mergeConstructorEnv(c, a, b)
}

func (w *constructorWalker) mergeEnvs(envs ...constructorEnv) constructorEnv {
	var joined constructorEnv
	for _, e := range envs {
		joined = w.mergeEnv(joined, e)
	}
	return joined
}

func (w *constructorWalker) unique(rs []constructorReach) []constructorReach {
	var c *envSnapCache
	if w != nil {
		c = w.snaps
	}
	return uniqueReaches(c, rs)
}

func cloneConstructorEnv(env constructorEnv) constructorEnv {
	if env == nil {
		return nil
	}
	out := make(constructorEnv, len(env))
	for k, v := range env {
		out[k] = append([]constructorReach(nil), v...)
	}
	return out
}

func unionConstructorEnv(a, b constructorEnv) constructorEnv {
	return mergeConstructorEnv(nil, a, b)
}

func mergeConstructorEnv(c *envSnapCache, a, b constructorEnv) constructorEnv {
	if a == nil {
		return cloneConstructorEnv(b)
	}
	if b == nil {
		return cloneConstructorEnv(a)
	}
	out := cloneConstructorEnv(a)
	for k, vb := range b {
		out[k] = uniqueReaches(c, append(append([]constructorReach(nil), out[k]...), vb...))
	}
	return out
}

func replaceConstructorEnv(dst, src constructorEnv) {
	if dst == nil {
		return
	}
	for k := range dst {
		delete(dst, k)
	}
	for k, v := range src {
		dst[k] = v
	}
}

func uniqueReaches(c *envSnapCache, rs []constructorReach) []constructorReach {
	if len(rs) == 0 {
		return nil
	}
	type key struct {
		e ast.Expr
		i int
	}
	seen := make(map[key]int, len(rs))
	out := make([]constructorReach, 0, len(rs))
	for _, r := range rs {
		if r.expr == nil {
			continue
		}
		k := key{e: r.expr, i: r.resultIdx}
		if idx, ok := seen[k]; ok {
			out[idx].snap = unionEnvSnap(c, out[idx].snap, r.snap)
			continue
		}
		seen[k] = len(out)
		out = append(out, r)
	}
	return out
}

// constructorEnvSubsumesWithCache reports whether every reaching value in add is
// already present in have, including saved IIFE snapshot environments.
func constructorEnvSubsumesWithCache(c *envSnapCache, have, add constructorEnv) bool {
	if len(add) == 0 {
		return true
	}
	if have == nil {
		return false
	}
	for obj, rs := range add {
		hrs := have[obj]
		for _, r := range rs {
			if !reachSubsumed(c, hrs, r) {
				return false
			}
		}
	}
	return true
}

func reachSubsumed(c *envSnapCache, have []constructorReach, r constructorReach) bool {
	for _, h := range have {
		if h.expr == r.expr && h.resultIdx == r.resultIdx {
			return envSnapSubsumes(c, h.snap, r.snap)
		}
	}
	return false
}

func unionConstructorEnvs(envs ...constructorEnv) constructorEnv {
	var joined constructorEnv
	for _, e := range envs {
		joined = unionConstructorEnv(joined, e)
	}
	return joined
}

func namedResultVars(pkg *packages.Package, ft *ast.FuncType) []types.Object {
	if pkg == nil || pkg.TypesInfo == nil || ft == nil || ft.Results == nil {
		return nil
	}
	var out []types.Object
	for _, field := range ft.Results.List {
		if len(field.Names) == 0 {
			out = append(out, nil)
			continue
		}
		for _, name := range field.Names {
			if name == nil {
				out = append(out, nil)
				continue
			}
			out = append(out, pkg.TypesInfo.ObjectOf(name))
		}
	}
	return out
}

type stmtLabelEntry struct {
	index int
	env   constructorEnv
}

func (w *constructorWalker) walkStmts(stmts []ast.Stmt, env constructorEnv, breaks, continues *[]constructorEnv) bool {
	labels := map[string]stmtLabelEntry{}
	i := 0
	terminated := false
	for {
		if i < len(stmts) {
			if ls, ok := stmts[i].(*ast.LabeledStmt); ok && ls.Label != nil {
				name := ls.Label.Name
				if _, ok := labels[name]; !ok {
					labels[name] = stmtLabelEntry{index: i, env: cloneConstructorEnv(env)}
				}
			}
			if !w.walkStmt(stmts[i], env, breaks, continues) {
				i++
				terminated = false
				continue
			}
			terminated = true
			if j, gotoEnv := w.nextGotoTarget(stmts[i+1:]); j >= 0 {
				replaceConstructorEnv(env, gotoEnv)
				i = i + 1 + j
				terminated = false
				continue
			}
		}
		name, ent, merged := w.earliestBackwardGoto(labels)
		if name == "" || !w.takeGotoRepass(name) {
			if i >= len(stmts) {
				return false
			}
			return terminated
		}
		delete(w.gotoEnvs, name)
		labels[name] = stmtLabelEntry{index: ent.index, env: cloneConstructorEnv(merged)}
		replaceConstructorEnv(env, merged)
		i = ent.index
		terminated = false
	}
}

func (w *constructorWalker) earliestBackwardGoto(labels map[string]stmtLabelEntry) (string, stmtLabelEntry, constructorEnv) {
	if w == nil || w.gotoEnvs == nil || len(labels) == 0 {
		return "", stmtLabelEntry{}, nil
	}
	bestName := ""
	var best stmtLabelEntry
	var bestMerged constructorEnv
	for name, ent := range labels {
		gotos := w.gotoEnvs[name]
		if len(gotos) == 0 {
			continue
		}
		if w.gotoRepass[name] >= constructorGotoRepassBudget {
			delete(w.gotoEnvs, name)
			continue
		}
		merged := w.mergeEnv(ent.env, w.mergeEnvs(gotos...))
		if w.envSubsumes(ent.env, merged) {
			delete(w.gotoEnvs, name)
			continue
		}
		if bestName == "" || ent.index < best.index {
			bestName = name
			best = ent
			bestMerged = merged
		}
	}
	return bestName, best, bestMerged
}

func (w *constructorWalker) nextGotoTarget(stmts []ast.Stmt) (int, constructorEnv) {
	if w == nil || w.gotoEnvs == nil {
		return -1, nil
	}
	for i, stmt := range stmts {
		ls, ok := stmt.(*ast.LabeledStmt)
		if !ok || ls.Label == nil {
			continue
		}
		name := ls.Label.Name
		gotos := w.gotoEnvs[name]
		if len(gotos) == 0 {
			continue
		}
		delete(w.gotoEnvs, name)
		return i, w.mergeEnvs(gotos...)
	}
	return -1, nil
}

func (w *constructorWalker) walkStmt(stmt ast.Stmt, env constructorEnv, breaks, continues *[]constructorEnv) bool {
	if stmt == nil {
		return false
	}
	switch s := stmt.(type) {
	case *ast.AssignStmt:
		w.recordAssign(s, env)
		return false
	case *ast.DeclStmt:
		w.recordDecl(s, env)
		return false
	case *ast.ReturnStmt:
		w.markReturn(s, env)
		return true
	case *ast.BlockStmt:
		return w.walkStmts(s.List, env, breaks, continues)
	case *ast.LabeledStmt:
		return w.walkLabeledStmt(s, env, breaks, continues)
	case *ast.BranchStmt:
		if s.Label != nil {
			return w.walkLabeledBranch(s, env)
		}
		if s.Tok == token.BREAK && breaks != nil {
			*breaks = append(*breaks, cloneConstructorEnv(env))
			return true
		}
		if s.Tok == token.CONTINUE && continues != nil {
			*continues = append(*continues, cloneConstructorEnv(env))
			return true
		}
		return false
	case *ast.IfStmt:
		if s.Init != nil {
			if w.walkStmt(s.Init, env, breaks, continues) {
				return true
			}
		}
		thenEnv := cloneConstructorEnv(env)
		thenRet := false
		if s.Body != nil {
			thenRet = w.walkStmts(s.Body.List, thenEnv, breaks, continues)
		}
		elseEnv := cloneConstructorEnv(env)
		elseRet := false
		if s.Else != nil {
			elseRet = w.walkStmt(s.Else, elseEnv, breaks, continues)
		}
		if thenRet && elseRet {
			return true
		}
		switch {
		case thenRet:
			replaceConstructorEnv(env, elseEnv)
		case elseRet:
			replaceConstructorEnv(env, thenEnv)
		default:
			replaceConstructorEnv(env, w.mergeEnv(thenEnv, elseEnv))
		}
		return false
	case *ast.SwitchStmt:
		if s.Init != nil {
			if w.walkStmt(s.Init, env, breaks, continues) {
				return true
			}
		}
		return w.walkBreakTarget(env, func(inner *[]constructorEnv) bool {
			return w.walkCases(s.Body, env, inner, continues)
		})
	case *ast.TypeSwitchStmt:
		if s.Init != nil {
			if w.walkStmt(s.Init, env, breaks, continues) {
				return true
			}
		}
		return w.walkBreakTarget(env, func(inner *[]constructorEnv) bool {
			return w.walkCases(s.Body, env, inner, continues)
		})
	case *ast.SelectStmt:
		return w.walkBreakTarget(env, func(inner *[]constructorEnv) bool {
			return w.walkSelect(s, env, inner, continues)
		})
	case *ast.ForStmt:
		if s.Init != nil {
			if w.walkStmt(s.Init, env, breaks, continues) {
				return true
			}
		}
		w.walkLoopBody(s.Body, env, s.Cond != nil, s.Post, nil)
		return false
	case *ast.RangeStmt:
		w.walkLoopBody(s.Body, env, true, nil, nil)
		return false
	}
	return false
}

func labeledStmtTarget(stmt ast.Stmt) (loop, breakable bool) {
	for stmt != nil {
		switch s := stmt.(type) {
		case *ast.LabeledStmt:
			stmt = s.Stmt
			continue
		case *ast.ForStmt, *ast.RangeStmt:
			return true, true
		case *ast.SwitchStmt, *ast.TypeSwitchStmt, *ast.SelectStmt:
			return false, true
		default:
			return false, false
		}
	}
	return false, false
}

func (w *constructorWalker) walkLabeledStmt(s *ast.LabeledStmt, env constructorEnv, breaks, continues *[]constructorEnv) bool {
	if s == nil {
		return false
	}
	if s.Label != nil {
		if gotos := w.gotoEnvs[s.Label.Name]; len(gotos) > 0 {
			replaceConstructorEnv(env, w.mergeEnv(env, w.mergeEnvs(gotos...)))
			delete(w.gotoEnvs, s.Label.Name)
		}
	}
	if s.Label == nil {
		return w.walkStmt(s.Stmt, env, breaks, continues)
	}
	loop, breakable := labeledStmtTarget(s.Stmt)
	if !breakable {
		return w.walkStmt(s.Stmt, env, breaks, continues)
	}
	name := s.Label.Name
	if w.labelBreaks == nil {
		w.labelBreaks = map[string]*[]constructorEnv{}
	}
	if w.labelContinues == nil {
		w.labelContinues = map[string]*[]constructorEnv{}
	}
	var br []constructorEnv
	var cont []constructorEnv
	prevBr := w.labelBreaks[name]
	prevCont := w.labelContinues[name]
	w.labelBreaks[name] = &br
	if loop {
		w.labelContinues[name] = &cont
	} else {
		delete(w.labelContinues, name)
	}
	defer func() {
		if prevBr != nil {
			w.labelBreaks[name] = prevBr
		} else {
			delete(w.labelBreaks, name)
		}
		if prevCont != nil {
			w.labelContinues[name] = prevCont
		} else {
			delete(w.labelContinues, name)
		}
	}()
	var ret bool
	if loop {
		if handled, loopRet := w.walkLabeledLoop(s.Stmt, env, breaks, continues, &cont); handled {
			ret = loopRet
		} else {
			ret = w.walkStmt(s.Stmt, env, breaks, continues)
		}
	} else {
		ret = w.walkStmt(s.Stmt, env, breaks, continues)
	}
	if len(br) == 0 && (!loop || len(cont) == 0) {
		return ret
	}
	var joined constructorEnv
	if !ret {
		joined = cloneConstructorEnv(env)
	}
	joined = w.mergeEnv(joined, w.mergeEnvs(br...))
	if loop {
		joined = w.mergeEnv(joined, w.mergeEnvs(cont...))
	}
	replaceConstructorEnv(env, joined)
	return false
}

func (w *constructorWalker) walkLabeledLoop(stmt ast.Stmt, env constructorEnv, breaks, continues *[]constructorEnv, labeledCont *[]constructorEnv) (handled, ret bool) {
	switch s := stmt.(type) {
	case *ast.ForStmt:
		if s.Init != nil {
			if w.walkStmt(s.Init, env, breaks, continues) {
				return true, true
			}
		}
		w.walkLoopBody(s.Body, env, s.Cond != nil, s.Post, labeledCont)
		return true, false
	case *ast.RangeStmt:
		w.walkLoopBody(s.Body, env, true, nil, labeledCont)
		return true, false
	default:
		return false, false
	}
}

func (w *constructorWalker) walkLabeledBranch(s *ast.BranchStmt, env constructorEnv) bool {
	if s == nil || s.Label == nil {
		return false
	}
	name := s.Label.Name
	if s.Tok == token.BREAK {
		if dst := w.labelBreaks[name]; dst != nil {
			*dst = append(*dst, cloneConstructorEnv(env))
			return true
		}
		return false
	}
	if s.Tok == token.CONTINUE {
		if dst := w.labelContinues[name]; dst != nil {
			*dst = append(*dst, cloneConstructorEnv(env))
			return true
		}
		return false
	}
	if s.Tok == token.GOTO {
		if w.gotoEnvs == nil {
			w.gotoEnvs = map[string][]constructorEnv{}
		}
		w.gotoEnvs[name] = append(w.gotoEnvs[name], cloneConstructorEnv(env))
		return true
	}
	return false
}

func (w *constructorWalker) walkBreakTarget(env constructorEnv, walk func(*[]constructorEnv) bool) bool {
	var inner []constructorEnv
	ret := walk(&inner)
	if len(inner) == 0 {
		return ret
	}
	replaceConstructorEnv(env, w.mergeEnv(env, w.mergeEnvs(inner...)))
	return false
}

func (w *constructorWalker) walkSelect(s *ast.SelectStmt, env constructorEnv, breaks, continues *[]constructorEnv) bool {
	if s == nil || s.Body == nil {
		return false
	}
	var continuing []constructorEnv
	anyClause := false
	allRet := true
	for _, clause := range s.Body.List {
		cc, ok := clause.(*ast.CommClause)
		if !ok {
			continue
		}
		anyClause = true
		clauseEnv := cloneConstructorEnv(env)
		if cc.Comm != nil {
			w.walkStmt(cc.Comm, clauseEnv, breaks, continues)
		}
		if !w.walkStmts(cc.Body, clauseEnv, breaks, continues) {
			allRet = false
			continuing = append(continuing, clauseEnv)
		}
	}
	if !anyClause {
		return false
	}
	if allRet && (breaks == nil || len(*breaks) == 0) {
		return true
	}
	replaceConstructorEnv(env, w.mergeEnvs(append(continuing, derefBreaks(breaks)...)...))
	return false
}

func (w *constructorWalker) walkCases(body *ast.BlockStmt, env constructorEnv, breaks, continues *[]constructorEnv) bool {
	if body == nil {
		return false
	}
	var continuing []constructorEnv
	hasDefault := false
	anyCase := false
	allRet := true
	var fallthroughEnv constructorEnv
	hadFallthrough := false
	for _, stmt := range body.List {
		cc, ok := stmt.(*ast.CaseClause)
		if !ok {
			continue
		}
		anyCase = true
		if cc.List == nil {
			hasDefault = true
		}
		caseEnv := cloneConstructorEnv(env)
		if hadFallthrough {
			caseEnv = w.mergeEnv(caseEnv, fallthroughEnv)
		}
		if !w.walkStmts(cc.Body, caseEnv, breaks, continues) {
			if caseEndsWithFallthrough(cc.Body) {
				fallthroughEnv = caseEnv
				hadFallthrough = true
				continue
			}
			allRet = false
			continuing = append(continuing, caseEnv)
		}
		hadFallthrough = false
		fallthroughEnv = nil
	}
	if !anyCase {
		return false
	}
	if !hasDefault {
		allRet = false
		continuing = append(continuing, cloneConstructorEnv(env))
	}
	if allRet && (breaks == nil || len(*breaks) == 0) {
		return true
	}
	replaceConstructorEnv(env, w.mergeEnvs(append(continuing, derefBreaks(breaks)...)...))
	return false
}

func derefBreaks(breaks *[]constructorEnv) []constructorEnv {
	if breaks == nil {
		return nil
	}
	return *breaks
}

func (w *constructorWalker) walkLoopBody(body *ast.BlockStmt, env constructorEnv, mayNotRun bool, post ast.Stmt, labeledCont *[]constructorEnv) {
	entryEnv := cloneConstructorEnv(env)
	bodyEnv := cloneConstructorEnv(env)
	var loopBreaks []constructorEnv
	var loopContinues []constructorEnv
	bodyRet := false
	if body != nil {
		bodyRet = w.walkStmts(body.List, bodyEnv, &loopBreaks, &loopContinues)
	}
	var nextIter constructorEnv
	if !bodyRet {
		nextIter = w.mergeEnv(nextIter, bodyEnv)
	}
	nextIter = w.mergeEnv(nextIter, w.mergeEnvs(loopContinues...))
	nextIter = w.mergeEnv(nextIter, w.mergeEnvs(derefBreaks(labeledCont)...))
	var postEnv constructorEnv
	var postExit constructorEnv
	if nextIter != nil {
		postEnv = cloneConstructorEnv(nextIter)
		if post != nil {
			w.walkStmt(post, postEnv, nil, nil)
			postExit = postEnv
		}
	}
	var secondBody constructorEnv
	secondRet := true
	if postEnv != nil && !w.envSubsumes(entryEnv, postEnv) {
		if !w.inLoopRepass {
			w.inLoopRepass = true
			secondBody = cloneConstructorEnv(postEnv)
			var secondBreaks, secondContinues []constructorEnv
			if body != nil {
				secondRet = w.walkStmts(body.List, secondBody, &secondBreaks, &secondContinues)
			} else {
				secondRet = false
			}
			w.inLoopRepass = false
			loopBreaks = append(loopBreaks, secondBreaks...)
			loopContinues = append(loopContinues, secondContinues...)
		} else {
			summary := w.summarizeSuppressedLoop(body, entryEnv, postEnv, post, labeledCont)
			secondBody = w.mergeEnv(secondBody, summary)
			if !bodyRet {
				secondRet = false
			}
		}
	}
	if bodyRet && secondRet && !containsLoopExitBranch(body) && len(loopBreaks) == 0 && len(loopContinues) == 0 && (labeledCont == nil || len(*labeledCont) == 0) {
		return
	}
	var joined constructorEnv
	if mayNotRun {
		joined = cloneConstructorEnv(env)
	}
	joined = w.mergeEnv(joined, w.mergeEnvs(loopBreaks...))
	joined = w.mergeEnv(joined, w.mergeEnvs(loopContinues...))
	if !bodyRet {
		joined = w.mergeEnv(joined, bodyEnv)
	}
	if !secondRet {
		joined = w.mergeEnv(joined, secondBody)
	}
	if mayNotRun && postExit != nil {
		joined = w.mergeEnv(joined, postExit)
	}
	replaceConstructorEnv(env, joined)
}

// summarizeSuppressedLoop is a linear, non-recursing over-approximation of a
// nested loop whose full revisit was skipped because an outer loop is already
// in a repass. Extra loop-carried passes share one budget for the whole tree
// so nested loops stay O(nP), not O(P^D). When that budget is exhausted, a
// linear fallback marks returns with the continuing environment so later
// sibling loops still see loop-carried values. Terminating-path assignments
// are not unioned into that environment or the loop-exit. Goto maps used
// while summarizing are isolated from the main walker and leftover gotos are
// merged back afterward. The caller's labeled-continue collector is retained
// so the main labeled-loop walker still sees those environments after
// walkLoopBody returns.
func (w *constructorWalker) summarizeSuppressedLoop(body *ast.BlockStmt, entryEnv, postEnv constructorEnv, post ast.Stmt, labeledCont *[]constructorEnv) constructorEnv {
	summary := w.mergeEnv(entryEnv, postEnv)
	if w == nil || body == nil {
		return summary
	}
	prevExtra := w.summaryExtraLeft
	prevGotos := w.gotoEnvs
	prevRepass := w.gotoRepass
	w.summaryExtraLeft = constructorLoopSummaryPasses
	w.gotoEnvs = nil
	w.gotoRepass = nil
	defer func() {
		leftover := w.gotoEnvs
		w.summaryExtraLeft = prevExtra
		w.gotoEnvs = prevGotos
		w.gotoRepass = prevRepass
		w.mergeGotoEnvs(leftover)
	}()
	return w.summarizeLoopPasses(body, summary, post, labeledCont, true)
}

func (w *constructorWalker) summarizeLoopPasses(body *ast.BlockStmt, start constructorEnv, post ast.Stmt, labeledCont *[]constructorEnv, retainLabeledCont bool) constructorEnv {
	if body == nil {
		return start
	}
	env := cloneConstructorEnv(start)
	if env == nil {
		env = constructorEnv{}
	}
	var exit constructorEnv
	keepLen := 0
	if retainLabeledCont && labeledCont != nil {
		keepLen = len(*labeledCont)
	}
	for pass := 0; pass < constructorLoopSummaryPasses; pass++ {
		if pass > 0 && !w.takeSummaryExtraPass() {
			w.markReturnsWithEnv(body, env)
			break
		}
		passLen := 0
		if labeledCont != nil {
			passLen = len(*labeledCont)
		}
		cur := cloneConstructorEnv(env)
		if cur == nil {
			cur = constructorEnv{}
		}
		var breaks, continues []constructorEnv
		allRet := w.summarizeLoopStmts(body.List, cur, &breaks, &continues)
		cont := w.mergeEnvs(continues...)
		if !allRet {
			cont = w.mergeEnv(cont, cur)
		}
		cont = w.mergeEnv(cont, w.mergeEnvs(w.takeLabeledContinues(labeledCont, retainLabeledCont, pass, passLen, &keepLen)...))
		if post != nil && cont != nil {
			postEnv := cloneConstructorEnv(cont)
			w.summarizeLoopStmt(post, postEnv, nil, nil)
			cont = postEnv
		}
		exit = w.mergeEnv(exit, w.mergeEnvs(breaks...))
		exit = w.mergeEnv(exit, cont)
		next := w.mergeEnv(env, cont)
		if w.envSubsumes(env, next) {
			break
		}
		env = next
	}
	return exit
}

func (w *constructorWalker) takeLabeledContinues(labeledCont *[]constructorEnv, retain bool, pass, passLen int, keepLen *int) []constructorEnv {
	if labeledCont == nil || len(*labeledCont) == 0 {
		return nil
	}
	if !retain {
		return takeConstructorEnvs(labeledCont)
	}
	if pass == 0 {
		if keepLen != nil {
			*keepLen = len(*labeledCont)
		}
		return append([]constructorEnv(nil), *labeledCont...)
	}
	out := append([]constructorEnv(nil), (*labeledCont)[passLen:]...)
	if keepLen != nil && *keepLen <= len(*labeledCont) {
		*labeledCont = (*labeledCont)[:*keepLen]
	} else {
		*labeledCont = (*labeledCont)[:passLen]
	}
	return out
}

func takeConstructorEnvs(dst *[]constructorEnv) []constructorEnv {
	if dst == nil || len(*dst) == 0 {
		return nil
	}
	out := *dst
	*dst = nil
	return out
}

// markReturnsWithEnv re-marks returns using a continuing/back-edge start
// env, then applying branch-local assignments so a return after `h = a`
// is not marked with a later continuing `h = b`. Nested loops are skipped.
func (w *constructorWalker) markReturnsWithEnv(body *ast.BlockStmt, env constructorEnv) {
	if w == nil || body == nil || env == nil {
		return
	}
	cur := cloneConstructorEnv(env)
	if cur == nil {
		cur = constructorEnv{}
	}
	w.markReturnsWithEnvStmts(body.List, cur, nil, nil)
}

func (w *constructorWalker) markReturnsWithEnvStmts(stmts []ast.Stmt, env constructorEnv, breaks, continues *[]constructorEnv) bool {
	for _, stmt := range stmts {
		if w.markReturnsWithEnvStmt(stmt, env, breaks, continues) {
			return true
		}
	}
	return false
}

func (w *constructorWalker) markReturnsWithEnvStmt(stmt ast.Stmt, env constructorEnv, breaks, continues *[]constructorEnv) bool {
	if stmt == nil {
		return false
	}
	switch s := stmt.(type) {
	case *ast.AssignStmt:
		w.applyAssign(s, env, false)
	case *ast.DeclStmt:
		w.applyDecl(s, env, false)
	case *ast.ReturnStmt:
		w.markReturn(s, env)
		return true
	case *ast.BlockStmt:
		return w.markReturnsWithEnvStmts(s.List, env, breaks, continues)
	case *ast.LabeledStmt:
		return w.markReturnsWithEnvStmt(s.Stmt, env, breaks, continues)
	case *ast.BranchStmt:
		if s.Label != nil {
			// Terminate this path; do not record into the main walker's
			// labeled-break/continue maps (those belong to summarizeLoopStmt).
			return true
		}
		if s.Tok == token.BREAK {
			if breaks != nil {
				*breaks = append(*breaks, cloneConstructorEnv(env))
			}
			return true
		}
		if s.Tok == token.CONTINUE {
			if continues != nil {
				*continues = append(*continues, cloneConstructorEnv(env))
			}
			return true
		}
		if s.Tok == token.GOTO {
			return true
		}
		// fallthrough: keep walking so caseEndsWithFallthrough can fire.
	case *ast.IfStmt:
		if s.Init != nil && w.markReturnsWithEnvStmt(s.Init, env, breaks, continues) {
			return true
		}
		thenEnv := cloneConstructorEnv(env)
		thenRet := false
		if s.Body != nil {
			thenRet = w.markReturnsWithEnvStmts(s.Body.List, thenEnv, breaks, continues)
		}
		elseEnv := cloneConstructorEnv(env)
		elseRet := false
		if s.Else != nil {
			elseRet = w.markReturnsWithEnvStmt(s.Else, elseEnv, breaks, continues)
		}
		if thenRet && elseRet {
			return true
		}
		switch {
		case thenRet:
			replaceConstructorEnv(env, elseEnv)
		case elseRet:
			replaceConstructorEnv(env, thenEnv)
		default:
			replaceConstructorEnv(env, w.mergeEnv(thenEnv, elseEnv))
		}
	case *ast.ForStmt, *ast.RangeStmt:
		// Nested loops already summarized; do not re-walk them.
	case *ast.SwitchStmt:
		if s.Init != nil && w.markReturnsWithEnvStmt(s.Init, env, breaks, continues) {
			return true
		}
		return w.walkBreakTarget(env, func(inner *[]constructorEnv) bool {
			return w.markReturnsWithEnvCases(s.Body, env, inner, continues)
		})
	case *ast.TypeSwitchStmt:
		if s.Init != nil && w.markReturnsWithEnvStmt(s.Init, env, breaks, continues) {
			return true
		}
		if s.Assign != nil {
			w.markReturnsWithEnvStmt(s.Assign, env, breaks, continues)
		}
		return w.walkBreakTarget(env, func(inner *[]constructorEnv) bool {
			return w.markReturnsWithEnvCases(s.Body, env, inner, continues)
		})
	case *ast.SelectStmt:
		return w.walkBreakTarget(env, func(inner *[]constructorEnv) bool {
			return w.markReturnsWithEnvSelect(s, env, inner, continues)
		})
	}
	return false
}

func (w *constructorWalker) markReturnsWithEnvCases(body *ast.BlockStmt, env constructorEnv, breaks, continues *[]constructorEnv) bool {
	if body == nil {
		return false
	}
	var continuing []constructorEnv
	hasDefault := false
	anyCase := false
	allRet := true
	var fallthroughEnv constructorEnv
	hadFallthrough := false
	for _, stmt := range body.List {
		cc, ok := stmt.(*ast.CaseClause)
		if !ok {
			continue
		}
		anyCase = true
		if cc.List == nil {
			hasDefault = true
		}
		caseEnv := cloneConstructorEnv(env)
		if hadFallthrough {
			caseEnv = w.mergeEnv(caseEnv, fallthroughEnv)
		}
		if !w.markReturnsWithEnvStmts(cc.Body, caseEnv, breaks, continues) {
			if caseEndsWithFallthrough(cc.Body) {
				fallthroughEnv = caseEnv
				hadFallthrough = true
				continue
			}
			allRet = false
			continuing = append(continuing, caseEnv)
		}
		hadFallthrough = false
		fallthroughEnv = nil
	}
	if !anyCase {
		return false
	}
	if !hasDefault {
		allRet = false
		continuing = append(continuing, cloneConstructorEnv(env))
	}
	if allRet && (breaks == nil || len(*breaks) == 0) {
		return true
	}
	replaceConstructorEnv(env, w.mergeEnvs(append(continuing, derefBreaks(breaks)...)...))
	return false
}

func (w *constructorWalker) markReturnsWithEnvSelect(s *ast.SelectStmt, env constructorEnv, breaks, continues *[]constructorEnv) bool {
	if s == nil || s.Body == nil {
		return false
	}
	var continuing []constructorEnv
	anyClause := false
	allRet := true
	for _, clause := range s.Body.List {
		cc, ok := clause.(*ast.CommClause)
		if !ok {
			continue
		}
		anyClause = true
		clauseEnv := cloneConstructorEnv(env)
		if cc.Comm != nil {
			w.markReturnsWithEnvStmt(cc.Comm, clauseEnv, breaks, continues)
		}
		if !w.markReturnsWithEnvStmts(cc.Body, clauseEnv, breaks, continues) {
			allRet = false
			continuing = append(continuing, clauseEnv)
		}
	}
	if !anyClause {
		return false
	}
	if allRet && (breaks == nil || len(*breaks) == 0) {
		return true
	}
	replaceConstructorEnv(env, w.mergeEnvs(append(continuing, derefBreaks(breaks)...)...))
	return false
}

func stmtListHasLabel(stmts []ast.Stmt) bool {
	for _, s := range stmts {
		if ls, ok := s.(*ast.LabeledStmt); ok && ls != nil && ls.Label != nil {
			return true
		}
	}
	return false
}

func (w *constructorWalker) summarizeLoopStmts(stmts []ast.Stmt, env constructorEnv, breaks, continues *[]constructorEnv) bool {
	if !stmtListHasLabel(stmts) {
		for _, stmt := range stmts {
			if w.summarizeLoopStmt(stmt, env, breaks, continues) {
				return true
			}
		}
		return false
	}
	labels := map[string]stmtLabelEntry{}
	i := 0
	terminated := false
	for {
		if i < len(stmts) {
			if ls, ok := stmts[i].(*ast.LabeledStmt); ok && ls.Label != nil {
				name := ls.Label.Name
				if _, ok := labels[name]; !ok {
					labels[name] = stmtLabelEntry{index: i, env: cloneConstructorEnv(env)}
				}
			}
			if !w.summarizeLoopStmt(stmts[i], env, breaks, continues) {
				i++
				terminated = false
				continue
			}
			terminated = true
			if j, gotoEnv := w.nextGotoTarget(stmts[i+1:]); j >= 0 {
				replaceConstructorEnv(env, gotoEnv)
				i = i + 1 + j
				terminated = false
				continue
			}
		}
		name, ent, merged := w.earliestBackwardGoto(labels)
		if name == "" || !w.takeGotoRepass(name) {
			if i >= len(stmts) {
				return false
			}
			return terminated
		}
		delete(w.gotoEnvs, name)
		labels[name] = stmtLabelEntry{index: ent.index, env: cloneConstructorEnv(merged)}
		replaceConstructorEnv(env, merged)
		i = ent.index
		terminated = false
	}
}

func (w *constructorWalker) summarizeLoopStmt(stmt ast.Stmt, env constructorEnv, breaks, continues *[]constructorEnv) bool {
	if stmt == nil {
		return false
	}
	switch s := stmt.(type) {
	case *ast.AssignStmt:
		w.applyAssign(s, env, false)
	case *ast.DeclStmt:
		w.applyDecl(s, env, false)
	case *ast.ReturnStmt:
		w.markReturn(s, env)
		return true
	case *ast.BlockStmt:
		return w.summarizeLoopStmts(s.List, env, breaks, continues)
	case *ast.LabeledStmt:
		return w.summarizeLabeledStmt(s, env, breaks, continues)
	case *ast.BranchStmt:
		if s.Label != nil {
			return w.walkLabeledBranch(s, env)
		}
		if s.Tok == token.BREAK && breaks != nil {
			*breaks = append(*breaks, cloneConstructorEnv(env))
			return true
		}
		if s.Tok == token.CONTINUE && continues != nil {
			*continues = append(*continues, cloneConstructorEnv(env))
			return true
		}
	case *ast.IfStmt:
		if s.Init != nil && w.summarizeLoopStmt(s.Init, env, breaks, continues) {
			return true
		}
		thenEnv := cloneConstructorEnv(env)
		thenRet := false
		if s.Body != nil {
			thenRet = w.summarizeLoopStmts(s.Body.List, thenEnv, breaks, continues)
		}
		elseEnv := cloneConstructorEnv(env)
		elseRet := false
		if s.Else != nil {
			elseRet = w.summarizeLoopStmt(s.Else, elseEnv, breaks, continues)
		}
		if thenRet && elseRet {
			return true
		}
		switch {
		case thenRet:
			replaceConstructorEnv(env, elseEnv)
		case elseRet:
			replaceConstructorEnv(env, thenEnv)
		default:
			replaceConstructorEnv(env, w.mergeEnv(thenEnv, elseEnv))
		}
	case *ast.ForStmt:
		if s.Init != nil && w.summarizeLoopStmt(s.Init, env, breaks, continues) {
			return true
		}
		w.summarizeNestedLoop(s.Body, env, s.Post, nil)
	case *ast.RangeStmt:
		w.summarizeNestedLoop(s.Body, env, nil, nil)
	case *ast.SwitchStmt:
		if s.Init != nil && w.summarizeLoopStmt(s.Init, env, breaks, continues) {
			return true
		}
		return w.walkBreakTarget(env, func(inner *[]constructorEnv) bool {
			return w.summarizeLoopCases(s.Body, env, inner, continues)
		})
	case *ast.TypeSwitchStmt:
		if s.Init != nil && w.summarizeLoopStmt(s.Init, env, breaks, continues) {
			return true
		}
		if s.Assign != nil {
			w.summarizeLoopStmt(s.Assign, env, breaks, continues)
		}
		return w.walkBreakTarget(env, func(inner *[]constructorEnv) bool {
			return w.summarizeLoopCases(s.Body, env, inner, continues)
		})
	case *ast.SelectStmt:
		return w.walkBreakTarget(env, func(inner *[]constructorEnv) bool {
			return w.summarizeLoopSelect(s, env, inner, continues)
		})
	default:
		w.summarizeLoopFallback(s, env)
	}
	return false
}

func (w *constructorWalker) summarizeLabeledStmt(s *ast.LabeledStmt, env constructorEnv, breaks, continues *[]constructorEnv) bool {
	if s == nil {
		return false
	}
	if s.Label != nil {
		if gotos := w.gotoEnvs[s.Label.Name]; len(gotos) > 0 {
			replaceConstructorEnv(env, w.mergeEnv(env, w.mergeEnvs(gotos...)))
			delete(w.gotoEnvs, s.Label.Name)
		}
	}
	if s.Label == nil {
		return w.summarizeLoopStmt(s.Stmt, env, breaks, continues)
	}
	loop, breakable := labeledStmtTarget(s.Stmt)
	if !breakable {
		return w.summarizeLoopStmt(s.Stmt, env, breaks, continues)
	}
	name := s.Label.Name
	if w.labelBreaks == nil {
		w.labelBreaks = map[string]*[]constructorEnv{}
	}
	if w.labelContinues == nil {
		w.labelContinues = map[string]*[]constructorEnv{}
	}
	var br []constructorEnv
	var cont []constructorEnv
	prevBr := w.labelBreaks[name]
	prevCont := w.labelContinues[name]
	w.labelBreaks[name] = &br
	if loop {
		w.labelContinues[name] = &cont
	} else {
		delete(w.labelContinues, name)
	}
	defer func() {
		if prevBr != nil {
			w.labelBreaks[name] = prevBr
		} else {
			delete(w.labelBreaks, name)
		}
		if prevCont != nil {
			w.labelContinues[name] = prevCont
		} else {
			delete(w.labelContinues, name)
		}
	}()
	var ret bool
	if loop {
		if handled, loopRet := w.summarizeLabeledLoop(s.Stmt, env, breaks, continues, &cont); handled {
			ret = loopRet
		} else {
			ret = w.summarizeLoopStmt(s.Stmt, env, breaks, continues)
		}
	} else {
		ret = w.summarizeLoopStmt(s.Stmt, env, breaks, continues)
	}
	if len(br) == 0 && (!loop || len(cont) == 0) {
		return ret
	}
	var joined constructorEnv
	if !ret {
		joined = cloneConstructorEnv(env)
	}
	joined = w.mergeEnv(joined, w.mergeEnvs(br...))
	if loop {
		joined = w.mergeEnv(joined, w.mergeEnvs(cont...))
	}
	replaceConstructorEnv(env, joined)
	return false
}

func (w *constructorWalker) summarizeLabeledLoop(stmt ast.Stmt, env constructorEnv, breaks, continues *[]constructorEnv, labeledCont *[]constructorEnv) (handled, ret bool) {
	switch s := stmt.(type) {
	case *ast.ForStmt:
		if s.Init != nil {
			if w.summarizeLoopStmt(s.Init, env, breaks, continues) {
				return true, true
			}
		}
		w.summarizeNestedLoop(s.Body, env, s.Post, labeledCont)
		return true, false
	case *ast.RangeStmt:
		w.summarizeNestedLoop(s.Body, env, nil, labeledCont)
		return true, false
	default:
		return false, false
	}
}

func (w *constructorWalker) summarizeNestedLoop(body *ast.BlockStmt, env constructorEnv, post ast.Stmt, labeledCont *[]constructorEnv) {
	start := cloneConstructorEnv(env)
	if start == nil {
		start = constructorEnv{}
	}
	got := w.summarizeLoopPasses(body, start, post, labeledCont, false)
	joined := cloneConstructorEnv(env)
	replaceConstructorEnv(env, w.mergeEnv(joined, got))
}

func (w *constructorWalker) summarizeLoopCases(body *ast.BlockStmt, env constructorEnv, breaks, continues *[]constructorEnv) bool {
	if body == nil {
		return false
	}
	var continuing []constructorEnv
	hasDefault := false
	anyCase := false
	allRet := true
	var fallthroughEnv constructorEnv
	hadFallthrough := false
	for _, stmt := range body.List {
		cc, ok := stmt.(*ast.CaseClause)
		if !ok {
			continue
		}
		anyCase = true
		if cc.List == nil {
			hasDefault = true
		}
		caseEnv := cloneConstructorEnv(env)
		if hadFallthrough {
			caseEnv = w.mergeEnv(caseEnv, fallthroughEnv)
		}
		if !w.summarizeLoopStmts(cc.Body, caseEnv, breaks, continues) {
			if caseEndsWithFallthrough(cc.Body) {
				fallthroughEnv = caseEnv
				hadFallthrough = true
				continue
			}
			allRet = false
			continuing = append(continuing, caseEnv)
		}
		hadFallthrough = false
		fallthroughEnv = nil
	}
	if !anyCase {
		return false
	}
	if !hasDefault {
		allRet = false
		continuing = append(continuing, cloneConstructorEnv(env))
	}
	if allRet && (breaks == nil || len(*breaks) == 0) {
		return true
	}
	replaceConstructorEnv(env, w.mergeEnvs(append(continuing, derefBreaks(breaks)...)...))
	return false
}

func (w *constructorWalker) summarizeLoopSelect(s *ast.SelectStmt, env constructorEnv, breaks, continues *[]constructorEnv) bool {
	if s == nil || s.Body == nil {
		return false
	}
	var continuing []constructorEnv
	anyClause := false
	allRet := true
	for _, clause := range s.Body.List {
		cc, ok := clause.(*ast.CommClause)
		if !ok {
			continue
		}
		anyClause = true
		clauseEnv := cloneConstructorEnv(env)
		if cc.Comm != nil {
			w.summarizeLoopStmt(cc.Comm, clauseEnv, breaks, continues)
		}
		if !w.summarizeLoopStmts(cc.Body, clauseEnv, breaks, continues) {
			allRet = false
			continuing = append(continuing, clauseEnv)
		}
	}
	if !anyClause {
		return false
	}
	if allRet && (breaks == nil || len(*breaks) == 0) {
		return true
	}
	replaceConstructorEnv(env, w.mergeEnvs(append(continuing, derefBreaks(breaks)...)...))
	return false
}

func (w *constructorWalker) summarizeLoopFallback(n ast.Node, env constructorEnv) {
	ast.Inspect(n, func(x ast.Node) bool {
		if x == nil {
			return false
		}
		if _, ok := x.(*ast.FuncLit); ok {
			return false
		}
		switch s := x.(type) {
		case *ast.AssignStmt:
			w.applyAssign(s, env, true)
		case *ast.DeclStmt:
			w.applyDecl(s, env, true)
		case *ast.ReturnStmt:
			w.markReturn(s, env)
		}
		return true
	})
}

func containsLoopExitBranch(node ast.Node) bool {
	return stmtHasLoopExit(node, 0, 0)
}

func stmtHasLoopExit(n ast.Node, breakDepth, loopDepth int) bool {
	if n == nil {
		return false
	}
	switch s := n.(type) {
	case *ast.FuncLit:
		return false
	case *ast.BlockStmt:
		for _, st := range s.List {
			if stmtHasLoopExit(st, breakDepth, loopDepth) {
				return true
			}
		}
	case *ast.LabeledStmt:
		return stmtHasLoopExit(s.Stmt, breakDepth, loopDepth)
	case *ast.IfStmt:
		return stmtHasLoopExit(s.Init, breakDepth, loopDepth) ||
			stmtHasLoopExit(s.Body, breakDepth, loopDepth) ||
			stmtHasLoopExit(s.Else, breakDepth, loopDepth)
	case *ast.ForStmt:
		return stmtHasLoopExit(s.Init, breakDepth, loopDepth) ||
			stmtHasLoopExit(s.Body, breakDepth+1, loopDepth+1)
	case *ast.RangeStmt:
		return stmtHasLoopExit(s.Body, breakDepth+1, loopDepth+1)
	case *ast.SwitchStmt:
		return stmtHasLoopExit(s.Init, breakDepth, loopDepth) ||
			stmtHasLoopExit(s.Body, breakDepth+1, loopDepth)
	case *ast.TypeSwitchStmt:
		return stmtHasLoopExit(s.Init, breakDepth, loopDepth) ||
			stmtHasLoopExit(s.Assign, breakDepth, loopDepth) ||
			stmtHasLoopExit(s.Body, breakDepth+1, loopDepth)
	case *ast.SelectStmt:
		return stmtHasLoopExit(s.Body, breakDepth+1, loopDepth)
	case *ast.CaseClause:
		for _, st := range s.Body {
			if stmtHasLoopExit(st, breakDepth, loopDepth) {
				return true
			}
		}
	case *ast.CommClause:
		if stmtHasLoopExit(s.Comm, breakDepth, loopDepth) {
			return true
		}
		for _, st := range s.Body {
			if stmtHasLoopExit(st, breakDepth, loopDepth) {
				return true
			}
		}
	case *ast.BranchStmt:
		if s.Tok == token.GOTO {
			return true
		}
		if s.Tok == token.BREAK {
			return s.Label != nil || breakDepth == 0
		}
		if s.Tok == token.CONTINUE {
			return s.Label != nil || loopDepth == 0
		}
	}
	return false
}

func (w *constructorWalker) recordAssign(stmt *ast.AssignStmt, env constructorEnv) {
	w.applyAssign(stmt, env, false)
}

func (w *constructorWalker) applyAssign(stmt *ast.AssignStmt, env constructorEnv, union bool) {
	if stmt == nil || env == nil || w.pkg == nil {
		return
	}
	if stmt.Tok != token.ASSIGN && stmt.Tok != token.DEFINE {
		return
	}
	snap := cloneConstructorEnv(env)
	tuple := len(stmt.Rhs) == 1 && len(stmt.Lhs) > 1
	for i, lhs := range stmt.Lhs {
		ident, ok := unparen(lhs).(*ast.Ident)
		if !ok || ident.Name == "_" {
			continue
		}
		obj := w.p.objectOf(w.pkg, ident)
		if obj == nil {
			continue
		}
		var rhs ast.Expr
		if len(stmt.Rhs) == 1 {
			rhs = stmt.Rhs[0]
		} else if i < len(stmt.Rhs) {
			rhs = stmt.Rhs[i]
		} else {
			continue
		}
		reaches := w.reachingExprs(rhs, snap)
		if tuple {
			reaches = withResultIdx(reaches, i)
		}
		w.bindReaches(env, obj, reaches, union)
	}
}

func (w *constructorWalker) recordDecl(stmt *ast.DeclStmt, env constructorEnv) {
	w.applyDecl(stmt, env, false)
}

func (w *constructorWalker) applyDecl(stmt *ast.DeclStmt, env constructorEnv, union bool) {
	if stmt == nil || env == nil || w.pkg == nil || w.pkg.TypesInfo == nil {
		return
	}
	gd, ok := stmt.Decl.(*ast.GenDecl)
	if !ok || gd.Tok != token.VAR {
		return
	}
	for _, spec := range gd.Specs {
		vs, ok := spec.(*ast.ValueSpec)
		if !ok {
			continue
		}
		snap := cloneConstructorEnv(env)
		tuple := len(vs.Values) == 1 && len(vs.Names) > 1
		for i, name := range vs.Names {
			if name == nil || name.Name == "_" {
				continue
			}
			obj := w.pkg.TypesInfo.ObjectOf(name)
			if obj == nil {
				continue
			}
			var rhs ast.Expr
			if len(vs.Values) == 1 {
				rhs = vs.Values[0]
			} else if i < len(vs.Values) {
				rhs = vs.Values[i]
			} else {
				continue
			}
			reaches := w.reachingExprs(rhs, snap)
			if tuple {
				reaches = withResultIdx(reaches, i)
			}
			w.bindReaches(env, obj, reaches, union)
		}
	}
}

func (w *constructorWalker) bindReaches(env constructorEnv, obj types.Object, reaches []constructorReach, union bool) {
	if env == nil || obj == nil {
		return
	}
	if union {
		env[obj] = w.unique(append(append([]constructorReach(nil), env[obj]...), reaches...))
		return
	}
	env[obj] = reaches
}

func withResultIdx(rs []constructorReach, idx int) []constructorReach {
	out := append([]constructorReach(nil), rs...)
	for i := range out {
		if out[i].resultIdx < 0 {
			out[i].resultIdx = idx
		}
	}
	return out
}

func (w *constructorWalker) reachingExprs(rhs ast.Expr, snap constructorEnv) []constructorReach {
	rhs = unparen(rhs)
	if rhs == nil {
		return nil
	}
	ident, ok := rhs.(*ast.Ident)
	if !ok {
		r := constructorReach{expr: rhs, resultIdx: -1}
		if call, ok := rhs.(*ast.CallExpr); ok {
			if _, ok := unparen(call.Fun).(*ast.FuncLit); ok {
				r.snap = snapshotEnv(snap)
			}
		}
		return []constructorReach{r}
	}
	obj := w.p.objectOf(w.pkg, ident)
	if _, ok := obj.(*types.Var); ok {
		if rhss := w.unique(snap[obj]); len(rhss) > 0 {
			return append([]constructorReach(nil), rhss...)
		}
	}
	return []constructorReach{{expr: rhs, resultIdx: -1}}
}

func (w *constructorWalker) markReturn(s *ast.ReturnStmt, env constructorEnv) {
	if s == nil {
		return
	}
	if len(s.Results) == 0 {
		w.markNamedResults(env)
		return
	}
	if w.elemIdx >= 0 {
		if len(s.Results) == 1 {
			// return pair() forwards the selected tuple slot.
			w.markReturnExpr(s.Results[0], env, w.elemIdx)
			return
		}
		if w.elemIdx < len(s.Results) {
			w.markReturnExpr(s.Results[w.elemIdx], env, -1)
			return
		}
		return
	}
	for _, r := range s.Results {
		w.markReturnExpr(r, env, -1)
	}
}

func (w *constructorWalker) markNamedResults(env constructorEnv) {
	if w.elemIdx >= 0 {
		if w.elemIdx < len(w.named) {
			w.markObj(w.named[w.elemIdx], env)
		}
		return
	}
	for _, obj := range w.named {
		w.markObj(obj, env)
	}
}

func (w *constructorWalker) markObj(obj types.Object, env constructorEnv) {
	if obj == nil {
		return
	}
	if rhss := w.unique(env[obj]); len(rhss) > 0 {
		for _, r := range rhss {
			w.p.markRootHandlerExprAtEnv(w.pkg, r.expr, w.out, w.seen, w.depth+1, r.resultIdx, reachMarkEnv(r, env))
		}
	}
}

func reachMarkEnv(r constructorReach, env constructorEnv) constructorEnv {
	if r.snap != nil {
		return r.snap.env
	}
	return env
}

func (w *constructorWalker) markReturnExpr(expr ast.Expr, env constructorEnv, fallbackIdx int) {
	expr = unparen(expr)
	if ident, ok := expr.(*ast.Ident); ok {
		obj := w.p.objectOf(w.pkg, ident)
		if obj != nil {
			if rhss := w.unique(env[obj]); len(rhss) > 0 {
				for _, r := range rhss {
					idx := r.resultIdx
					if idx < 0 {
						idx = fallbackIdx
					}
					w.p.markRootHandlerExprAtEnv(w.pkg, r.expr, w.out, w.seen, w.depth+1, idx, reachMarkEnv(r, env))
				}
				return
			}
		}
	}
	w.p.markRootHandlerExprAtEnv(w.pkg, expr, w.out, w.seen, w.depth+1, fallbackIdx, env)
}

func (p *Program) selectorBaseIsPkgName(pkg *packages.Package, sel *ast.SelectorExpr) bool {
	if sel == nil || pkg == nil || pkg.TypesInfo == nil {
		return false
	}
	ident, ok := unparen(sel.X).(*ast.Ident)
	if !ok {
		return false
	}
	_, isPkg := pkg.TypesInfo.ObjectOf(ident).(*types.PkgName)
	return isPkg
}

func (p *Program) markRootHandlerParam(pkg *packages.Package, ident *ast.Ident, out map[token.Pos]bool, seen *rootHandlerSeen, depth int, elemIdx int) {
	obj := p.objectOf(pkg, ident)
	if _, ok := obj.(*types.Var); !ok || obj == nil || !obj.Pos().IsValid() {
		return
	}
	if skipRootHandlerVisit(seen, obj.Pos(), elemIdx, depth, nil) {
		return
	}
	fnPkg, fn := p.enclosingFuncOfParam(pkg, obj)
	if fn == nil {
		return
	}
	params := astParamObjects(fnPkg, fn)
	idx := -1
	for i, o := range params {
		if o == obj {
			idx = i
			break
		}
	}
	if idx < 0 {
		return
	}
	variadic := lastParamIsVariadic(fn) && idx == len(params)-1
	fnObj := p.funcObject(fnPkg, fn)
	for _, pk := range p.pkgs {
		if pk == nil {
			continue
		}
		for _, file := range pk.Syntax {
			ast.Inspect(file, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				if !p.callTargetsFunc(pk, call, fn, fnObj) {
					return true
				}
				p.markRootHandlerCallArgs(pk, call, idx, variadic, elemIdx, out, seen, depth+1)
				return true
			})
		}
	}
}

func (p *Program) markRootHandlerCallArgs(pkg *packages.Package, call *ast.CallExpr, idx int, variadic bool, elemIdx int, out map[token.Pos]bool, seen *rootHandlerSeen, depth int) {
	if call == nil || idx < 0 {
		return
	}
	if variadic {
		if idx >= len(call.Args) {
			return
		}
		if call.Ellipsis != token.NoPos {
			p.markRootHandlerExprAt(pkg, call.Args[idx], out, seen, depth, elemIdx)
			return
		}
		if elemIdx >= 0 {
			i := idx + elemIdx
			if i < len(call.Args) {
				p.markRootHandlerExpr(pkg, call.Args[i], out, seen, depth)
			}
			return
		}
		for i := idx; i < len(call.Args); i++ {
			p.markRootHandlerExpr(pkg, call.Args[i], out, seen, depth)
		}
		return
	}
	if idx < len(call.Args) {
		p.markRootHandlerExprAt(pkg, call.Args[idx], out, seen, depth, elemIdx)
	}
}

func (p *Program) sliceOrArrayLit(pkg *packages.Package, expr ast.Expr) *ast.CompositeLit {
	lit := compositeLitOf(expr)
	if lit == nil {
		return nil
	}
	if _, ok := unparen(lit.Type).(*ast.ArrayType); ok {
		return lit
	}
	t := p.typeOf(pkg, lit)
	if t == nil {
		return nil
	}
	switch types.Unalias(t).(type) {
	case *types.Slice, *types.Array:
		return lit
	}
	return nil
}

func (p *Program) markRootHandlerSliceLit(pkg *packages.Package, lit *ast.CompositeLit, out map[token.Pos]bool, seen *rootHandlerSeen, depth int, elemIdx int) {
	if lit == nil {
		return
	}
	if elemIdx >= 0 {
		if elt := p.compositeLitElem(pkg, lit, elemIdx); elt != nil {
			p.markRootHandlerExpr(pkg, elt, out, seen, depth+1)
		}
		return
	}
	for _, elt := range lit.Elts {
		if kv, ok := elt.(*ast.KeyValueExpr); ok {
			elt = kv.Value
		}
		p.markRootHandlerExpr(pkg, elt, out, seen, depth+1)
	}
}

func (p *Program) compositeLitElem(pkg *packages.Package, lit *ast.CompositeLit, idx int) ast.Expr {
	if lit == nil || idx < 0 {
		return nil
	}
	next := 0
	for _, elt := range lit.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			if next == idx {
				return elt
			}
			next++
			continue
		}
		n, ok := p.intValue(pkg, kv.Key)
		if !ok {
			continue
		}
		if n == idx {
			return kv.Value
		}
		next = n + 1
	}
	return nil
}

func lastParamIsVariadic(fn ast.Node) bool {
	ft := funcTypeOf(fn)
	if ft == nil || ft.Params == nil || len(ft.Params.List) == 0 {
		return false
	}
	_, ok := unparen(ft.Params.List[len(ft.Params.List)-1].Type).(*ast.Ellipsis)
	return ok
}

func (p *Program) markRootHandlerField(pkg *packages.Package, sel *ast.SelectorExpr, out map[token.Pos]bool, seen *rootHandlerSeen, depth int) {
	if sel == nil || sel.Sel == nil {
		return
	}
	field := sel.Sel.Name
	base := unparen(sel.X)
	if star, ok := base.(*ast.StarExpr); ok {
		base = unparen(star.X)
	}
	baseObj := p.objectOf(pkg, base)
	init, initPkg := p.chiHandlerInitExpr(pkg, base)
	if initPkg == nil {
		initPkg = pkg
	}
	if lit := compositeLitOf(init); lit != nil {
		for _, elt := range lit.Elts {
			kv, ok := elt.(*ast.KeyValueExpr)
			if !ok {
				continue
			}
			key, ok := kv.Key.(*ast.Ident)
			if !ok || key.Name != field {
				continue
			}
			p.markRootHandlerExpr(initPkg, kv.Value, out, seen, depth+1)
		}
	}
	if baseObj == nil {
		return
	}
	for _, pk := range p.pkgs {
		if pk == nil {
			continue
		}
		for _, file := range pk.Syntax {
			ast.Inspect(file, func(n ast.Node) bool {
				stmt, ok := n.(*ast.AssignStmt)
				if !ok {
					return true
				}
				for i, lhs := range stmt.Lhs {
					lhsSel, ok := unparen(lhs).(*ast.SelectorExpr)
					if !ok || lhsSel.Sel == nil || lhsSel.Sel.Name != field {
						continue
					}
					lhsBase := unparen(lhsSel.X)
					if star, ok := lhsBase.(*ast.StarExpr); ok {
						lhsBase = unparen(star.X)
					}
					if p.objectOf(pk, lhsBase) != baseObj {
						continue
					}
					var rhs ast.Expr
					if len(stmt.Rhs) == 1 {
						rhs = stmt.Rhs[0]
					} else if i < len(stmt.Rhs) {
						rhs = stmt.Rhs[i]
					} else {
						continue
					}
					p.markRootHandlerExpr(pk, rhs, out, seen, depth+1)
				}
				return true
			})
		}
	}
}

func (p *Program) enclosingFuncOfParam(pkg *packages.Package, obj types.Object) (*packages.Package, ast.Node) {
	if obj == nil || !obj.Pos().IsValid() {
		return nil, nil
	}
	file := p.fileContaining(pkg, obj.Pos())
	usePkg := pkg
	if file == nil {
		for _, pk := range p.pkgs {
			if f := p.fileContaining(pk, obj.Pos()); f != nil {
				file = f
				usePkg = pk
				break
			}
		}
	}
	if file == nil {
		return nil, nil
	}
	var best ast.Node
	ast.Inspect(file, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.FuncDecl:
			if x.Type != nil && x.Type.Params != nil && x.Type.Params.Pos() <= obj.Pos() && obj.Pos() <= x.Type.Params.End() {
				best = x
			}
		case *ast.FuncLit:
			if x.Type != nil && x.Type.Params != nil && x.Type.Params.Pos() <= obj.Pos() && obj.Pos() <= x.Type.Params.End() {
				best = x
			}
		}
		return true
	})
	return usePkg, best
}

func (p *Program) funcObject(pkg *packages.Package, fn ast.Node) types.Object {
	if pkg == nil || pkg.TypesInfo == nil || fn == nil {
		return nil
	}
	if fd, ok := fn.(*ast.FuncDecl); ok && fd.Name != nil {
		return pkg.TypesInfo.Defs[fd.Name]
	}
	return nil
}

func (p *Program) callTargetsFunc(pkg *packages.Package, call *ast.CallExpr, fn ast.Node, fnObj types.Object) bool {
	if call == nil {
		return false
	}
	if lit, ok := unparen(call.Fun).(*ast.FuncLit); ok {
		return ast.Node(lit) == fn
	}
	if lit := p.funcLitOfExpr(pkg, call.Fun); lit != nil && ast.Node(lit) == fn {
		return true
	}
	if fnObj == nil {
		return false
	}
	return p.objectOf(pkg, call.Fun) == fnObj
}

func (p *Program) funcLitOfExpr(pkg *packages.Package, expr ast.Expr) *ast.FuncLit {
	if lit, ok := unparen(expr).(*ast.FuncLit); ok {
		return lit
	}
	init, _ := p.chiHandlerInitExpr(pkg, expr)
	if init == nil {
		return nil
	}
	lit, _ := unparen(init).(*ast.FuncLit)
	return lit
}

// isHTTPServerHandlerSel reports whether sel selects the Handler field of
// net/http.Server, including a field promoted through embedding.
func (p *Program) isHTTPServerHandlerSel(pkg *packages.Package, sel *ast.SelectorExpr) bool {
	if sel == nil || sel.Sel == nil || sel.Sel.Name != "Handler" {
		return false
	}
	if isHTTPServer(p.typeOf(pkg, sel.X)) {
		return true
	}
	if pkg == nil || pkg.TypesInfo == nil {
		return false
	}
	selection, ok := pkg.TypesInfo.Selections[sel]
	if !ok || selection == nil || selection.Kind() != types.FieldVal {
		return false
	}
	t := deref(types.Unalias(selection.Recv()))
	index := selection.Index()
	for i, idx := range index {
		t = deref(types.Unalias(t))
		st, ok := t.Underlying().(*types.Struct)
		if !ok || idx < 0 || idx >= st.NumFields() {
			return false
		}
		field := st.Field(idx)
		if i == len(index)-1 {
			return field.Name() == "Handler" && isHTTPServer(t)
		}
		t = field.Type()
	}
	return false
}

func (p *Program) isDefaultMuxRootRegistration(pkg *packages.Package, call *ast.CallExpr, sc staticCall) bool {
	if !p.isStdlibRegistration(pkg, call) || len(sc.Args) < 2 {
		return false
	}
	if sc.Recv == "ServeMux" {
		return false
	}
	if sc.PkgPath != pkgNetHTTP && !(sc.Recv == "" && sc.RecvExpr != nil && p.isPkgName(pkg, sc.RecvExpr, pkgNetHTTP)) {
		return false
	}
	pat, ok := p.stringValue(pkg, sc.Args[0])
	if !ok {
		return false
	}
	_, path := parsePattern(pat)
	return path == "/" || path == "/{$}"
}

func (p *Program) funcIsMiddleware(pkg *packages.Package, fn ast.Node, body *ast.BlockStmt) bool {
	if p.funcTypeTakesHTTPHandler(pkg, funcTypeOf(fn)) {
		return true
	}
	if lit, ok := fn.(*ast.FuncLit); ok {
		if enclosing := p.enclosingFuncType(pkg, lit); enclosing != nil && p.funcTypeTakesHTTPHandler(pkg, enclosing) {
			return true
		}
	}
	return p.bodyCallsServeHTTP(pkg, fn, body)
}

func (p *Program) funcTypeTakesHTTPHandler(pkg *packages.Package, ft *ast.FuncType) bool {
	if ft == nil || ft.Params == nil {
		return false
	}
	for _, f := range ft.Params.List {
		if p.exprIsHTTPHandler(pkg, f.Type) {
			return true
		}
	}
	return false
}

func funcTypeOf(fn ast.Node) *ast.FuncType {
	switch n := fn.(type) {
	case *ast.FuncDecl:
		return n.Type
	case *ast.FuncLit:
		return n.Type
	}
	return nil
}

func (p *Program) enclosingFuncType(pkg *packages.Package, inner ast.Node) *ast.FuncType {
	if pkg == nil || inner == nil {
		return nil
	}
	file := p.fileContaining(pkg, inner.Pos())
	if file == nil {
		return nil
	}
	var found *ast.FuncType
	ast.Inspect(file, func(n ast.Node) bool {
		if n == nil || found != nil {
			return false
		}
		switch x := n.(type) {
		case *ast.FuncDecl:
			if x.Body != nil && x.Pos() <= inner.Pos() && inner.End() <= x.End() && ast.Node(x) != inner {
				found = x.Type
			}
		case *ast.FuncLit:
			if x.Body != nil && x.Pos() <= inner.Pos() && inner.End() <= x.End() && ast.Node(x) != inner {
				found = x.Type
			}
		}
		return true
	})
	return found
}

func (p *Program) funcTypeTakesOrReturnsHTTPHandler(pkg *packages.Package, ft *ast.FuncType) bool {
	if ft == nil {
		return false
	}
	check := func(fl *ast.FieldList) bool {
		if fl == nil {
			return false
		}
		for _, f := range fl.List {
			if p.exprIsHTTPHandler(pkg, f.Type) {
				return true
			}
		}
		return false
	}
	return check(ft.Params) || check(ft.Results)
}

func (p *Program) exprIsHTTPHandler(pkg *packages.Package, expr ast.Expr) bool {
	if expr == nil {
		return false
	}
	if t := p.typeOf(pkg, expr); t != nil && isHTTPHandlerType(types.Unalias(t)) {
		return true
	}
	switch t := unparen(expr).(type) {
	case *ast.SelectorExpr:
		if t.Sel == nil {
			return false
		}
		switch t.Sel.Name {
		case "Handler", "HandlerFunc":
			return p.isPkgName(pkg, t.X, pkgNetHTTP)
		}
	case *ast.Ident:
		if pkg != nil && pkg.TypesInfo != nil && pkg.TypesInfo.ObjectOf(t) != nil {
			return false
		}
		return t.Name == "Handler" || t.Name == "HandlerFunc"
	case *ast.FuncType:
		return p.funcTypeTakesOrReturnsHTTPHandler(pkg, t)
	}
	return false
}

func (p *Program) bodyCallsServeHTTP(pkg *packages.Package, fn ast.Node, body *ast.BlockStmt) bool {
	if body == nil {
		return false
	}
	params := p.funcAndEnclosingParamObjs(pkg, fn)
	if len(params) == 0 {
		return false
	}
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		if found {
			return false
		}
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		recv, ok := p.serveHTTPRecv(pkg, call)
		if !ok {
			return true
		}
		recv = unparen(recv)
		if star, ok := recv.(*ast.StarExpr); ok {
			recv = unparen(star.X)
		}
		if obj := p.objectOf(pkg, recv); obj != nil && params[obj] {
			found = true
			return false
		}
		return true
	})
	return found
}

func (p *Program) serveHTTPRecv(pkg *packages.Package, call *ast.CallExpr) (ast.Expr, bool) {
	if call == nil {
		return nil, false
	}
	sel, ok := unparen(call.Fun).(*ast.SelectorExpr)
	if !ok || sel.Sel == nil {
		return nil, false
	}
	if pkg != nil && pkg.TypesInfo != nil {
		if obj := pkg.TypesInfo.ObjectOf(sel.Sel); obj != nil {
			if fn, ok := obj.(*types.Func); ok {
				if fn.Name() == "ServeHTTP" {
					return sel.X, true
				}
				return nil, false
			}
		}
		if selinfo := pkg.TypesInfo.Selections[sel]; selinfo != nil && selinfo.Obj() != nil {
			if selinfo.Obj().Name() == "ServeHTTP" {
				return sel.X, true
			}
			return nil, false
		}
	}
	if sel.Sel.Name == "ServeHTTP" {
		return sel.X, true
	}
	return nil, false
}

func (p *Program) funcAndEnclosingParamObjs(pkg *packages.Package, fn ast.Node) map[types.Object]bool {
	out := map[types.Object]bool{}
	if fn == nil {
		return out
	}
	add := func(n ast.Node, usePkg *packages.Package) {
		for _, obj := range astParamObjects(usePkg, n) {
			if obj != nil {
				out[obj] = true
			}
		}
	}
	add(fn, pkg)
	pos := fn.Pos()
	file := p.fileContaining(pkg, pos)
	usePkg := pkg
	if file == nil && pos.IsValid() {
		for _, pk := range p.pkgs {
			if f := p.fileContaining(pk, pos); f != nil {
				file = f
				usePkg = pk
				break
			}
		}
	}
	if file == nil {
		return out
	}
	ast.Inspect(file, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.FuncDecl:
			if x.Body != nil && x.Pos() <= pos && fn.End() <= x.End() && ast.Node(x) != fn {
				add(x, usePkg)
			}
		case *ast.FuncLit:
			if x.Body != nil && x.Pos() <= pos && fn.End() <= x.End() && ast.Node(x) != fn {
				add(x, usePkg)
			}
		}
		return true
	})
	return out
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
