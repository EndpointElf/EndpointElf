package extract

import (
	"go/ast"
	"go/types"
	"net/http"
	"sort"
	"strings"

	"golang.org/x/tools/go/packages"
)

// chiAllMethods is the set chi registers for Handle/HandleFunc (mALL), in a
// stable order matching gin Any. CONNECT is included because chi registers it;
// pkg/openapi warns and omits CONNECT when writing OpenAPI 3.0.
var chiAllMethods = []string{
	http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch,
	http.MethodHead, http.MethodOptions, http.MethodDelete, http.MethodConnect,
	http.MethodTrace,
}

type chiMount struct {
	parent string
	child  string
	prefix string
}

func (p *Program) detectChi(schemas map[string]*Schema) []Route {
	p.ensureChiWraps()
	p.collectChiUses()
	mounts := p.collectChiMounts()
	byChild := make(map[string][]chiMount, len(mounts))
	for _, m := range mounts {
		if m.child == "" || m.child == m.parent {
			continue
		}
		byChild[m.child] = append(byChild[m.child], m)
	}

	var routes []Route
	for _, pkg := range p.userPackages() {
		for _, file := range pkg.Syntax {
			ast.Inspect(file, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok || !p.isChiRegistration(pkg, call) {
					return true
				}
				if p.isChiWrapInnerReg(pkg, call) {
					return true
				}
				routes = append(routes, p.routesFromChiCall(pkg, file, call, schemas, byChild)...)
				return true
			})
		}
	}
	routes = append(routes, p.wrapperChiRoutes(schemas, byChild)...)
	routes = append(routes, p.chiWrapRoutes(schemas, byChild)...)
	routes = p.dropChiWrapUnprefixed(routes)
	engine := strings.ToLower(strings.TrimSpace(p.opts.Engine))
	if engine == "chi" {
		routes = append(routes, p.stdlibRoutesOnChiMounts(schemas, byChild)...)
	}
	return routes
}

func isChiRouteName(name string) bool {
	switch name {
	case "Get", "Post", "Put", "Patch", "Delete", "Head", "Options",
		"Connect", "Trace", "Method", "MethodFunc", "Handle", "HandleFunc":
		return true
	default:
		return false
	}
}

func isChiStateName(name string) bool {
	switch name {
	case "NewRouter", "NewMux", "With", "Group", "Route", "Use", "Mount":
		return true
	default:
		return false
	}
}

func chiMethodFromName(name string) string {
	switch name {
	case "Get":
		return http.MethodGet
	case "Post":
		return http.MethodPost
	case "Put":
		return http.MethodPut
	case "Patch":
		return http.MethodPatch
	case "Delete":
		return http.MethodDelete
	case "Head":
		return http.MethodHead
	case "Options":
		return http.MethodOptions
	case "Connect":
		return http.MethodConnect
	case "Trace":
		return http.MethodTrace
	default:
		return ""
	}
}

func (p *Program) isChiRegistration(pkg *packages.Package, call *ast.CallExpr) bool {
	sc := p.resolveCall(pkg, call)
	if !isChiRouteName(sc.Name) {
		return false
	}
	return p.isChiCall(pkg, sc)
}

func (p *Program) isChiCall(pkg *packages.Package, sc staticCall) bool {
	if isChiPkgPath(sc.PkgPath) {
		return true
	}
	if t := p.typeOf(pkg, sc.RecvExpr); t != nil {
		if isChiRouter(t) {
			return true
		}
		if typePkgPath(t) != "" {
			return false
		}
	}
	if sc.PkgPath != "" {
		return false
	}
	switch e := unparen(sc.RecvExpr).(type) {
	case *ast.Ident, *ast.SelectorExpr:
		if obj := p.objectOf(pkg, e); obj != nil {
			if st := p.objs[obj]; st != nil && st.kind == kindChi {
				return true
			}
		}
	}
	// Name-based Mux fallback only when the receiver type could not be resolved.
	if p.typeOf(pkg, sc.RecvExpr) == nil && sc.Recv == "Mux" {
		return true
	}
	if (sc.Name == "NewRouter" || sc.Name == "NewMux") && sc.Recv == "" && sc.RecvExpr != nil {
		return p.isChiPkgName(pkg, sc.RecvExpr)
	}
	if call, ok := unparen(sc.RecvExpr).(*ast.CallExpr); ok {
		return p.isChiCall(pkg, p.resolveCall(pkg, call))
	}
	return false
}

func (p *Program) routesFromChiCall(pkg *packages.Package, file *ast.File, call *ast.CallExpr, schemas map[string]*Schema, byChild map[string][]chiMount) []Route {
	var routes []Route
	for _, sub := range p.eachRangeSubst(pkg, file, call) {
		routes = append(routes, p.routesFromChiCallSubst(pkg, file, call, schemas, byChild, sub)...)
	}
	return routes
}

func (p *Program) routesFromChiCallSubst(pkg *packages.Package, file *ast.File, call *ast.CallExpr, schemas map[string]*Schema, byChild map[string][]chiMount, sub rangeSubst) []Route {
	sc := p.resolveCall(pkg, call)
	origArgs := sc.Args
	sc, bad := p.applyRangeSubst(pkg, sc, sub)
	if bad != nil {
		p.warnUnresolvedPath(call.Pos(), bad)
		return nil
	}
	env := localEnvAround(pkg, file, call.Pos())

	strArg := func(i int) (string, bool) {
		if i >= len(sc.Args) {
			return "", false
		}
		return p.stringValueOwned(pkg, sc.Args[i], env)
	}
	pathArg := func(i int) ast.Expr {
		if i >= len(sc.Args) {
			return nil
		}
		return sc.Args[i]
	}

	var (
		methods    []string
		relPath    string
		handler    ast.Expr
		ok         bool
		allMethods bool
	)

	switch sc.Name {
	case "Get", "Post", "Put", "Patch", "Delete", "Head", "Options", "Connect", "Trace":
		relPath, ok = strArg(0)
		if !ok {
			if sub.active() || !p.skipUnresolvedWrapperPath(pkg, call.Pos(), pathArg(0)) {
				p.warnUnresolvedPath(call.Pos(), pathArg(0))
			}
			return nil
		}
		methods = []string{chiMethodFromName(sc.Name)}
		if len(sc.Args) > 1 {
			handler = sc.Args[1]
		}
	case "Method", "MethodFunc":
		if len(sc.Args) < 3 {
			return nil
		}
		method, mok := p.methodValueOwned(pkg, sc.Args[0])
		relPath, ok = strArg(1)
		if !ok {
			if sub.active() || !p.skipUnresolvedWrapperPath(pkg, call.Pos(), pathArg(1)) {
				p.warnUnresolvedPath(call.Pos(), pathArg(1))
			}
			return nil
		}
		if !mok || method == "" {
			if sub.active() {
				p.warnUnresolvedPath(call.Pos(), sc.Args[0])
			}
			return nil
		}
		methods = []string{method}
		handler = sc.Args[2]
	case "Handle", "HandleFunc":
		if len(sc.Args) < 2 {
			return nil
		}
		relPath, ok = strArg(0)
		if !ok {
			if sub.active() || !p.skipUnresolvedWrapperPath(pkg, call.Pos(), pathArg(0)) {
				p.warnUnresolvedPath(call.Pos(), pathArg(0))
			}
			return nil
		}
		if method, path, cut := splitChiHandlePattern(relPath); cut {
			methods = []string{method}
			relPath = path
		} else {
			allMethods = true
		}
		handler = sc.Args[1]
	default:
		return nil
	}

	if handler == nil {
		if sub.active() {
			p.warnUnresolvedPath(call.Pos(), handler)
		}
		return nil
	}
	handlerArg := 1
	switch sc.Name {
	case "Method", "MethodFunc":
		handlerArg = 2
	}
	if p.skipUnknownTableHandlerArg(pkg, origArgs, handlerArg, handler, sub, call.Pos()) {
		return nil
	}

	hPkg := p.exprPkg(pkg, handler)
	info := p.inspectHandler(hPkg, handler, schemas)
	if allMethods {
		if len(info.methods) > 0 {
			methods = info.methods
		} else {
			methods = append([]string(nil), chiAllMethods...)
		}
	}
	if len(methods) == 0 {
		return nil
	}

	summary := commentBefore(file, call.Pos(), p.fset)
	src := p.position(call.Pos())
	methods = sortMethods(methods)

	var routes []Route
	for _, ref := range p.routerRefsOf(pkg, sc.RecvExpr) {
		if ref.unresolved {
			p.warnUnresolvedPath(call.Pos(), sc.RecvExpr)
			continue
		}
		for _, site := range p.chiPublicSites(ref.routerID, byChild) {
			full := joinPaths(site.prefix, joinPaths(templateOfState(ref), relPath))
			path, pathParams := chiOpenAPIPath(full)
			for _, method := range methods {
				scoped := p.infoForMethod(hPkg, handler, schemas, method, info)
				refInfo := p.applyChiMiddleware(site.mwIDs, scoped, schemas, method)
				params := mergeParams(pathParams, refInfo.params)
				routes = append(routes, finishRoute(Route{
					Method:      method,
					Path:        path,
					Summary:     summary,
					Framework:   FrameworkChi,
					Params:      append([]Param(nil), params...),
					RequestBody: refInfo.body,
					Responses:   append([]Response(nil), refInfo.responses...),
					Source:      src,
				}, refInfo))
			}
		}
	}
	return routes
}

// splitChiHandlePattern matches chi v5 Mux.Handle: the method is split on the
// first space or tab, and leading spaces/tabs are trimmed from the rest.
func splitChiHandlePattern(pattern string) (method, path string, ok bool) {
	i := strings.IndexAny(pattern, " \t")
	if i < 0 {
		return "", pattern, false
	}
	method = strings.ToUpper(strings.TrimSpace(pattern[:i]))
	path = strings.TrimLeft(pattern[i+1:], " \t")
	if !isHTTPMethod(method) {
		return "", pattern, false
	}
	return method, path, true
}

type chiSite struct {
	prefix string
	mwIDs  []string // parent-first, includes this router
	// strip is an http.StripPrefix rewrite applied before a mounted ServeMux.
	// raw is true when chi Mounted a ServeMux without StripPrefix: child
	// patterns stay absolute and are filtered by prefix (the chi mount).
	strip string
	raw   bool
}

func (p *Program) chiPublicSites(id string, byChild map[string][]chiMount) []chiSite {
	return p.chiPublicSitesVisit(id, byChild, nil)
}

func (p *Program) chiPublicSitesVisit(id string, byChild map[string][]chiMount, visiting map[string]bool) []chiSite {
	if id == "" {
		return []chiSite{{prefix: ""}}
	}
	if visiting == nil {
		visiting = map[string]bool{}
	}
	if visiting[id] {
		return []chiSite{{prefix: ""}}
	}
	visiting[id] = true
	defer delete(visiting, id)

	extend := func(parent chiSite, prefix string, fromMount bool) chiSite {
		ids := p.chiSiteMWIDs(parent.mwIDs, id, fromMount)
		full := joinPaths(parent.prefix, prefix)
		if full == "/" {
			full = ""
		}
		return chiSite{prefix: full, mwIDs: ids}
	}

	var out []chiSite
	seen := map[string]bool{}
	add := func(s chiSite) {
		key := s.prefix + "\x00" + strings.Join(s.mwIDs, ",")
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, s)
	}

	for _, m := range byChild[id] {
		for _, parent := range p.chiPublicSitesVisit(m.parent, byChild, visiting) {
			add(extend(parent, m.prefix, true))
		}
	}
	// Factory call-site instances inherit routes registered on the prototype.
	for _, inst := range p.chiInstances[id] {
		if visiting[inst] {
			continue
		}
		for _, site := range p.chiPublicSitesVisit(inst, byChild, visiting) {
			add(site)
		}
	}
	if len(out) == 0 {
		if parentID := p.routerParent[id]; parentID != "" && parentID != id {
			for _, parent := range p.chiPublicSitesVisit(parentID, byChild, visiting) {
				add(extend(parent, "", false))
			}
		}
	}
	if len(out) == 0 {
		return []chiSite{{prefix: "", mwIDs: p.chiSiteMWIDs(nil, id, true)}}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].prefix != out[j].prefix {
			return out[i].prefix < out[j].prefix
		}
		return strings.Join(out[i].mwIDs, ",") < strings.Join(out[j].mwIDs, ",")
	})
	return out
}

// chiSiteMWIDs builds parent-first middleware IDs for a router.
//
// Mount edges keep inline parent IDs: r.With(mw).Mount("/a", child) wraps the
// mount handler with mw. Parent-link fallback (With/Group) drops inline
// ancestors because With copies that stack at call time; later Use on the
// inline parent must not apply to the child.
func (p *Program) chiSiteMWIDs(parentIDs []string, id string, fromMount bool) []string {
	seen := map[string]bool{}
	var ids []string
	add := func(x string) {
		if x == "" || seen[x] {
			return
		}
		seen[x] = true
		ids = append(ids, x)
	}
	for _, x := range parentIDs {
		if !fromMount && p.chiInline[x] {
			continue
		}
		add(x)
	}
	for _, proto := range p.chiPrototypeChain(id) {
		add(proto)
	}
	add(id)
	return ids
}

func (p *Program) chiPrototypeChain(id string) []string {
	var chain []string
	seen := map[string]bool{}
	for proto := p.chiPrototype[id]; proto != "" && !seen[proto]; proto = p.chiPrototype[proto] {
		seen[proto] = true
		chain = append(chain, proto)
	}
	for i, j := 0, len(chain)-1; i < j; i, j = i+1, j-1 {
		chain[i], chain[j] = chain[j], chain[i]
	}
	return chain
}

func (p *Program) collectChiUses() {
	if p.chiUsesCollected {
		return
	}
	p.chiUsesCollected = true
	if p.routerUses == nil {
		p.routerUses = make(map[string][]gorillaMW)
	}
	for _, pkg := range p.userPackages() {
		for _, file := range pkg.Syntax {
			ast.Inspect(file, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				sc := p.resolveCall(pkg, call)
				if !p.isChiCall(pkg, sc) {
					return true
				}
				switch sc.Name {
				case "Use":
					if len(sc.Args) == 0 || sc.RecvExpr == nil {
						return true
					}
					for _, id := range p.routerIDsOf(pkg, sc.RecvExpr) {
						for _, a := range sc.Args {
							p.routerUses[id] = append(p.routerUses[id], gorillaMW{pkg: pkg, expr: a, pos: call.Pos()})
						}
					}
				case "With", "Group":
					st, ok := p.stateFromChiCall(pkg, call, sc)
					if !ok || st.routerID == "" {
						return true
					}
					ids := []string{st.routerID}
					if p.extraCallStates != nil {
						for _, extra := range p.extraCallStates[p.posKey(call.Pos())] {
							if extra.routerID != "" {
								ids = append(ids, extra.routerID)
							}
						}
					}
					for _, id := range ids {
						// With/Group on an inline parent copies that parent's
						// stack at this call. Mux-wide Use is not copied; it
						// still wraps the shared tree via the non-inline ancestor.
						if parent := p.routerParent[id]; parent != "" && p.chiInline[parent] {
							src := p.routerUses[parent]
							copied := make([]gorillaMW, len(src))
							copy(copied, src)
							p.routerUses[id] = append(copied, p.routerUses[id]...)
						}
						if sc.Name != "With" {
							continue
						}
						for _, a := range sc.Args {
							p.routerUses[id] = append(p.routerUses[id], gorillaMW{pkg: pkg, expr: a, pos: call.Pos()})
						}
					}
				}
				return true
			})
		}
	}
}

func (p *Program) collectChiMounts() []chiMount {
	var mounts []chiMount
	for _, pkg := range p.userPackages() {
		for _, file := range pkg.Syntax {
			ast.Inspect(file, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				sc := p.resolveCall(pkg, call)
				if (sc.Name != "Mount" && sc.Name != "Route") || !p.isChiCall(pkg, sc) {
					return true
				}
				if p.isChiWrapInnerReg(pkg, call) {
					return true
				}
				if sc.Name == "Mount" && len(sc.Args) < 2 {
					return true
				}
				if sc.Name == "Route" && len(sc.Args) < 1 {
					return true
				}
				env := localEnvAround(pkg, file, call.Pos())
				pattern, ok := p.stringValueEnv(pkg, sc.Args[0], env)
				if !ok {
					p.warnUnresolvedPath(call.Pos(), sc.Args[0])
					return true
				}
				var children []objectState
				if sc.Name == "Route" {
					// Route is Mount of a fresh mux. Keep the prefix on the
					// mount edge so the child can also be mounted elsewhere
					// (sub := r.Route("/v1", ...); r.Mount("/v2", sub)).
					children = p.routerRefsOf(pkg, call)
				} else {
					children = p.chiHandlerRouters(pkg, sc.Args[1])
				}
				if len(children) == 0 {
					return true
				}
				for _, parent := range p.routerRefsOf(pkg, sc.RecvExpr) {
					if parent.unresolved {
						continue
					}
					pref := pattern
					if pref == "/" {
						pref = ""
					}
					for _, child := range children {
						if child.routerID == "" || child.unresolved {
							continue
						}
						if child.routerID == parent.routerID {
							continue
						}
						mounts = append(mounts, chiMount{
							parent: parent.routerID,
							child:  child.routerID,
							prefix: pref,
						})
					}
				}
				return true
			})
		}
	}
	return mounts
}

func (p *Program) chiServeMuxSites() map[string][]chiSite {
	p.collectChiUses()
	mounts := p.collectChiMounts()
	byChild := make(map[string][]chiMount, len(mounts))
	for _, m := range mounts {
		if m.child == "" || m.child == m.parent {
			continue
		}
		byChild[m.child] = append(byChild[m.child], m)
	}
	return p.collectChiServeMuxSites(byChild)
}

func (p *Program) collectChiServeMuxSites(byChild map[string][]chiMount) map[string][]chiSite {
	out := map[string][]chiSite{}
	seen := map[string]map[string]bool{}
	add := func(muxKey string, site chiSite) {
		if muxKey == "" {
			return
		}
		key := site.prefix + "\x00" + strings.Join(site.mwIDs, ",")
		if seen[muxKey][key] {
			return
		}
		if seen[muxKey] == nil {
			seen[muxKey] = map[string]bool{}
		}
		seen[muxKey][key] = true
		out[muxKey] = append(out[muxKey], site)
	}

	for _, pkg := range p.userPackages() {
		for _, file := range pkg.Syntax {
			ast.Inspect(file, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				sc := p.resolveCall(pkg, call)
				if sc.Name != "Mount" || !p.isChiCall(pkg, sc) || len(sc.Args) < 2 {
					return true
				}
				muxKey, strip := p.serveMuxFromHandlerExpr(pkg, sc.Args[1])
				if muxKey == "" {
					return true
				}
				env := localEnvAround(pkg, file, call.Pos())
				pattern, ok := p.stringValueEnv(pkg, sc.Args[0], env)
				if !ok {
					return true
				}
				for _, parent := range p.routerRefsOf(pkg, sc.RecvExpr) {
					if parent.unresolved {
						continue
					}
					pref := pattern
					if pref == "/" {
						pref = ""
					}
					for _, site := range p.chiPublicSites(parent.routerID, byChild) {
						full := joinPaths(site.prefix, pref)
						if full == "/" {
							full = ""
						}
						add(muxKey, chiSite{
							prefix: full,
							mwIDs:  site.mwIDs,
							strip:  strip,
							raw:    strip == "",
						})
					}
				}
				return true
			})
		}
	}
	for muxKey, sites := range out {
		sort.SliceStable(sites, func(i, j int) bool {
			if sites[i].prefix != sites[j].prefix {
				return sites[i].prefix < sites[j].prefix
			}
			return strings.Join(sites[i].mwIDs, ",") < strings.Join(sites[j].mwIDs, ",")
		})
		out[muxKey] = sites
	}
	return out
}

func (p *Program) serveMuxFromHandlerExpr(pkg *packages.Package, expr ast.Expr) (muxKey, strip string) {
	return p.serveMuxFromHandlerExprSeen(pkg, expr, map[types.Object]bool{}, 0)
}

func (p *Program) serveMuxFromHandlerExprSeen(pkg *packages.Package, expr ast.Expr, seenObj map[types.Object]bool, depth int) (string, string) {
	if depth > maxHandlerDepth {
		return "", ""
	}
	expr = unparen(expr)
	if expr == nil {
		return "", ""
	}
	if call, ok := expr.(*ast.CallExpr); ok {
		sc := p.resolveCall(pkg, call)
		if sc.Name == "StripPrefix" && (sc.PkgPath == pkgNetHTTP || sc.PkgPath == "") && len(sc.Args) >= 2 {
			s, _ := p.stringValue(pkg, sc.Args[0])
			key, inner := p.serveMuxFromHandlerExprSeen(pkg, sc.Args[1], seenObj, depth+1)
			if key == "" {
				return "", ""
			}
			if inner != "" {
				s = joinPaths(s, inner)
			}
			return key, s
		}
	}
	if key, s := p.mountedServeMux(pkg, expr); key != "" {
		return key, s
	}
	switch e := unparen(expr).(type) {
	case *ast.Ident, *ast.SelectorExpr:
		if obj := p.objectOf(pkg, expr); obj != nil {
			if seenObj[obj] {
				return "", ""
			}
			seenObj[obj] = true
		}
		if init, initPkg := p.chiHandlerInitExpr(pkg, expr); init != nil && unparen(init) != expr {
			if initPkg == nil {
				initPkg = pkg
			}
			return p.serveMuxFromHandlerExprSeen(initPkg, init, seenObj, depth+1)
		}
	case *ast.CallExpr:
		return p.serveMuxFromHandlerFactory(pkg, e, seenObj, depth)
	}
	return "", ""
}

func (p *Program) serveMuxFromHandlerFactory(pkg *packages.Package, call *ast.CallExpr, seenObj map[types.Object]bool, depth int) (string, string) {
	sc := p.resolveCall(pkg, call)
	if sc.PkgPath == pkgGorillaMux || sc.PkgPath == pkgNetHTTP || sc.PkgPath == pkgGin || sc.PkgPath == pkgHttpRouter || isChiPkgPath(sc.PkgPath) {
		return "", ""
	}
	obj := p.objectOf(pkg, call.Fun)
	fn, ok := obj.(*types.Func)
	if !ok || !(funcReturnsHTTPHandler(fn) || funcReturnsServeMux(fn)) {
		return "", ""
	}
	if p.inspectingFactories[fn] {
		return "", ""
	}
	pkg2, decl := p.findFuncDecl(fn)
	if decl == nil || decl.Body == nil {
		return "", ""
	}
	if pkg2 == nil {
		pkg2 = pkg
	}
	if p.inspectingFactories == nil {
		p.inspectingFactories = make(map[types.Object]bool)
	}
	p.inspectingFactories[fn] = true
	defer delete(p.inspectingFactories, fn)

	var found, strip string
	ast.Inspect(decl.Body, func(node ast.Node) bool {
		if found != "" {
			return false
		}
		ret, ok := node.(*ast.ReturnStmt)
		if !ok {
			return true
		}
		for _, r := range ret.Results {
			if key, s := p.serveMuxFromHandlerExprSeen(pkg2, r, seenObj, depth+1); key != "" {
				found = key
				strip = s
				return false
			}
		}
		return true
	})
	return found, strip
}

func funcReturnsServeMux(fn *types.Func) bool {
	if fn == nil {
		return false
	}
	sig, ok := fn.Type().(*types.Signature)
	if !ok || sig.Results() == nil {
		return false
	}
	for i := 0; i < sig.Results().Len(); i++ {
		if isServeMux(sig.Results().At(i).Type()) {
			return true
		}
	}
	return false
}

func (p *Program) stdlibRoutesOnChiMounts(schemas map[string]*Schema, byChild map[string][]chiMount) []Route {
	sites := p.collectChiServeMuxSites(byChild)
	if len(sites) == 0 {
		return nil
	}
	leaves, mounts := p.collectStdlibLeavesAndMounts()
	sites = expandChiMuxSites(sites, mounts)
	var routes []Route
	for _, l := range leaves {
		for _, site := range sites[l.mux] {
			pub, ok := stdlibPublicPath(l, site)
			if !ok {
				continue
			}
			strip := ""
			if !site.raw {
				strip = site.strip
			}
			routes = append(routes, p.routesFromStdlibLeafPath(l, pub, site.mwIDs, schemas, strip)...)
		}
	}
	return routes
}

func (p *Program) chiHandlerRouters(pkg *packages.Package, expr ast.Expr) []objectState {
	return p.chiHandlerRoutersSeen(pkg, expr, map[types.Object]bool{})
}

func (p *Program) chiHandlerRoutersSeen(pkg *packages.Package, expr ast.Expr, seenObj map[types.Object]bool) []objectState {
	expr = unparen(expr)
	if expr == nil {
		return nil
	}
	if p.chiWrapOf(p.typeOf(pkg, expr)) != nil {
		if st := p.chiWrapInnerMuxStates(pkg, expr, seenObj, 0); len(st) > 0 {
			return st
		}
	}
	if sel, ok := expr.(*ast.SelectorExpr); ok && p.chiWrapFieldSel(pkg, sel) {
		if st := p.chiWrapInnerMuxStates(pkg, sel.X, seenObj, 0); len(st) > 0 {
			return st
		}
	}
	if st, ok := p.stateFromExpr(pkg, expr); ok && st.kind == kindChi && st.routerID != "" {
		return p.routerRefsOf(pkg, expr)
	}
	switch unparen(expr).(type) {
	case *ast.Ident, *ast.SelectorExpr:
		if obj := p.objectOf(pkg, expr); obj != nil {
			if seenObj[obj] {
				return nil
			}
			seenObj[obj] = true
			if init, initPkg := p.chiHandlerInitExpr(pkg, expr); init != nil && unparen(init) != expr {
				if initPkg == nil {
					initPkg = pkg
				}
				return p.chiHandlerRoutersSeen(initPkg, init, seenObj)
			}
		}
	}
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return nil
	}
	if p.isChiFactoryCall(pkg, call) {
		return p.routerRefsOf(pkg, call)
	}
	var out []objectState
	seen := map[string]bool{}
	add := func(st objectState) {
		if st.kind != kindChi || st.routerID == "" {
			return
		}
		if seen[st.routerID] {
			return
		}
		seen[st.routerID] = true
		out = append(out, st)
	}
	for _, sts := range p.returnedRouterStates(pkg, call) {
		for _, st := range sts {
			add(p.chiCallInstance(call, st))
		}
	}
	if len(out) == 0 {
		for _, sts := range p.returnedChiHandlerStates(pkg, call) {
			for _, st := range sts {
				add(p.chiCallInstance(call, st))
			}
		}
	}
	return out
}

func (p *Program) chiHandlerInitExpr(pkg *packages.Package, expr ast.Expr) (ast.Expr, *packages.Package) {
	obj := p.objectOf(pkg, expr)
	if obj == nil || !obj.Pos().IsValid() {
		return nil, nil
	}
	if p.chiHandlerInitCache != nil {
		if hit, ok := p.chiHandlerInitCache[obj]; ok {
			if !hit.ok {
				return nil, nil
			}
			return hit.expr, hit.pkg
		}
	}
	found, usePkg := p.lookupChiHandlerInitExpr(pkg, obj)
	if p.chiHandlerInitCache == nil {
		p.chiHandlerInitCache = map[types.Object]chiHandlerInitHit{}
	}
	if found == nil {
		p.chiHandlerInitCache[obj] = chiHandlerInitHit{}
		return nil, nil
	}
	p.chiHandlerInitCache[obj] = chiHandlerInitHit{expr: found, pkg: usePkg, ok: true}
	return found, usePkg
}

func (p *Program) lookupChiHandlerInitExpr(pkg *packages.Package, obj types.Object) (ast.Expr, *packages.Package) {
	file := p.fileContaining(pkg, obj.Pos())
	usePkg := pkg
	if file == nil {
		for _, pk := range p.userPackages() {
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
	var found ast.Expr
	ast.Inspect(file, func(n ast.Node) bool {
		if found != nil {
			return false
		}
		switch stmt := n.(type) {
		case *ast.AssignStmt:
			for i, lhs := range stmt.Lhs {
				if p.objectOf(usePkg, lhs) == obj {
					if len(stmt.Rhs) == 1 {
						found = stmt.Rhs[0]
					} else if i < len(stmt.Rhs) {
						found = stmt.Rhs[i]
					}
					return false
				}
			}
		case *ast.ValueSpec:
			for i, name := range stmt.Names {
				if name == nil || usePkg.TypesInfo == nil {
					continue
				}
				if usePkg.TypesInfo.ObjectOf(name) == obj && i < len(stmt.Values) {
					found = stmt.Values[i]
					return false
				}
			}
		}
		return true
	})
	return found, usePkg
}

// stateFromChiCall resolves chi.NewRouter/NewMux, With, Group, and Route.
func (p *Program) stateFromChiCall(pkg *packages.Package, call *ast.CallExpr, sc staticCall) (objectState, bool) {
	switch sc.Name {
	case "NewRouter", "NewMux":
		if sc.Recv != "" {
			return objectState{}, false
		}
		if !isChiPkgPath(sc.PkgPath) && !(sc.RecvExpr != nil && p.isChiPkgName(pkg, sc.RecvExpr)) {
			return objectState{}, false
		}
		id := p.posKey(call.Pos())
		if p.chiCtor == nil {
			p.chiCtor = make(map[string]bool)
		}
		p.chiCtor[id] = true
		return objectState{kind: kindChi, routerID: id}, true
	case "With", "Group", "Route":
		if !p.isChiCall(pkg, sc) {
			if _, ok := p.stateFromIdentChi(pkg, sc.RecvExpr); !ok {
				return objectState{}, false
			}
		}
		states := p.chiSubrouterStates(pkg, call, sc)
		if len(states) == 0 {
			return objectState{}, false
		}
		if p.extraCallStates == nil {
			p.extraCallStates = make(map[string][]objectState)
		}
		key := p.posKey(call.Pos())
		if len(states) > 1 {
			p.extraCallStates[key] = states[1:]
		} else {
			delete(p.extraCallStates, key)
		}
		return states[0], true
	default:
		if !isChiStateName(sc.Name) || !p.isChiCall(pkg, sc) {
			return objectState{}, false
		}
		if st, ok := p.stateFromExpr(pkg, sc.RecvExpr); ok {
			return st, true
		}
		return objectState{kind: kindChi}, true
	}
}

func (p *Program) stateFromIdentChi(pkg *packages.Package, expr ast.Expr) (objectState, bool) {
	switch e := unparen(expr).(type) {
	case *ast.Ident, *ast.SelectorExpr:
		if obj := p.objectOf(pkg, e); obj != nil {
			if st := p.objs[obj]; st != nil && st.kind == kindChi {
				return *st, true
			}
		}
	}
	return objectState{}, false
}

func (p *Program) chiSubrouterStates(pkg *packages.Package, call *ast.CallExpr, sc staticCall) []objectState {
	parents := p.routerRefsOf(pkg, sc.RecvExpr)
	if len(parents) == 1 && parents[0].kind == kindUnknown && parents[0].routerID == "" && parents[0].prefix == "" {
		parents = []objectState{{kind: kindChi}}
	}

	var (
		segOK   bool
		segSeen bool
	)
	if sc.Name == "Route" && len(sc.Args) > 0 {
		segSeen = true
		file := p.fileContaining(pkg, call.Pos())
		env := localEnvAround(pkg, file, call.Pos())
		_, segOK = p.stringValueEnv(pkg, sc.Args[0], env)
	}

	var out []objectState
	seen := map[string]bool{}
	for i, parent := range parents {
		id := p.posKey(call.Pos())
		if i > 0 {
			if parent.routerID != "" {
				id = id + "#" + parent.routerID
			} else {
				id = id + "#extra"
			}
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		if parent.routerID != "" && parent.routerID != id {
			p.routerParent[id] = parent.routerID
		}
		if sc.Name == "With" || sc.Name == "Group" {
			if p.chiInline == nil {
				p.chiInline = make(map[string]bool)
			}
			p.chiInline[id] = true
		}
		st := objectState{kind: kindChi, routerID: id}
		if parent.unresolved || (segSeen && !segOK) {
			st.unresolved = true
			out = append(out, st)
			continue
		}
		// Route's prefix lives on a mount edge (collectChiMounts), not on the
		// child. With/Group share the parent's tree and have no extra prefix.
		out = append(out, st)
	}
	return out
}

func (p *Program) isChiFactoryCall(pkg *packages.Package, call *ast.CallExpr) bool {
	sc := p.resolveCall(pkg, call)
	switch sc.Name {
	case "NewRouter", "NewMux":
		return isChiPkgPath(sc.PkgPath) || (sc.Recv == "" && sc.RecvExpr != nil && p.isChiPkgName(pkg, sc.RecvExpr))
	case "With", "Group", "Route":
		return isChiPkgPath(sc.PkgPath) || isChiRouter(p.typeOf(pkg, call)) || p.isChiCall(pkg, sc)
	}
	return false
}

func (p *Program) indexChiCallback(pkg *packages.Package, call *ast.CallExpr, sc staticCall) bool {
	if !p.isChiCall(pkg, sc) {
		return false
	}
	var fnExpr ast.Expr
	switch sc.Name {
	case "Route":
		if len(sc.Args) < 2 {
			return false
		}
		fnExpr = sc.Args[1]
	case "Group":
		if len(sc.Args) < 1 {
			return false
		}
		fnExpr = sc.Args[0]
	default:
		return false
	}
	st, ok := p.stateFromChiCall(pkg, call, sc)
	if !ok {
		return false
	}
	params := p.chiCallbackParamObjs(pkg, fnExpr)
	if len(params) == 0 {
		return false
	}
	changed := false
	states := []objectState{st}
	if p.extraCallStates != nil {
		states = append(states, p.extraCallStates[p.posKey(call.Pos())]...)
	}
	for _, obj := range params {
		for _, s := range states {
			if p.bindRouterState(obj, s) {
				changed = true
			}
		}
	}
	return changed
}

func (p *Program) chiCallbackParamObjs(pkg *packages.Package, expr ast.Expr) []types.Object {
	expr = unparen(expr)
	switch e := expr.(type) {
	case *ast.FuncLit:
		return chiFieldParamObjs(pkg, e.Type)
	case *ast.Ident, *ast.SelectorExpr:
		obj := p.objectOf(pkg, e)
		fn, ok := obj.(*types.Func)
		if !ok {
			return nil
		}
		pkg2, decl := p.findFuncDecl(fn)
		if decl == nil {
			return nil
		}
		if pkg2 == nil {
			pkg2 = pkg
		}
		return chiFieldParamObjs(pkg2, decl.Type)
	}
	return nil
}

func chiFieldParamObjs(pkg *packages.Package, ft *ast.FuncType) []types.Object {
	if ft == nil || ft.Params == nil || pkg == nil || pkg.TypesInfo == nil {
		return nil
	}
	var objs []types.Object
	for _, f := range ft.Params.List {
		for _, n := range f.Names {
			if n == nil || n.Name == "_" {
				continue
			}
			obj := pkg.TypesInfo.Defs[n]
			if obj == nil {
				obj = pkg.TypesInfo.ObjectOf(n)
			}
			if obj != nil {
				objs = append(objs, obj)
			}
		}
	}
	return objs
}

func chiOpenAPIPath(path string) (string, []Param) {
	return openAPIPathNames(convertChiCatchAll(path), false)
}

func convertChiCatchAll(path string) string {
	if path == "" || path[len(path)-1] != '*' {
		return path
	}
	if strings.HasSuffix(path, "{*}") {
		return path
	}
	return path[:len(path)-1] + "{*}"
}

func (p *Program) importsChi() bool {
	for _, pkg := range p.userPackages() {
		for _, file := range pkg.Syntax {
			for _, spec := range file.Imports {
				if isChiPkgPath(strings.Trim(spec.Path.Value, `"`)) {
					return true
				}
			}
		}
		if pkg.Imports != nil {
			for path := range pkg.Imports {
				if isChiPkgPath(path) {
					return true
				}
			}
		}
	}
	return false
}

func (in *inspector) handleChiCall(call *ast.CallExpr, sc staticCall) bool {
	if !isChiPkgPath(sc.PkgPath) {
		return false
	}
	switch sc.Name {
	case "URLParam", "URLParamFromCtx":
		// URLParamFromCtx is absent from some chi v1 releases. Matching the
		// call by name is a no-op when user code never invokes it.
		if len(sc.Args) >= 2 {
			if key, ok := in.p.stringValue(in.pkg, sc.Args[1]); ok && key != "" {
				in.addParams([]Param{{
					Name:     key,
					In:       InPath,
					Required: true,
					Schema:   &Schema{Type: "string"},
				}})
			}
		}
		return true
	}
	return false
}
