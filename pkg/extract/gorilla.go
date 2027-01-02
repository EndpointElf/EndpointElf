package extract

import (
	"go/ast"
	"go/token"
	"net/http"
	"sort"
	"strings"

	"golang.org/x/tools/go/packages"
)

func (p *Program) detectGorilla(schemas map[string]*Schema) []Route {
	p.collectGorillaUses()

	type site struct {
		pkg  *packages.Package
		file *ast.File
		call *ast.CallExpr
	}
	var calls []site
	// Inner calls are the receiver of another mux chain method. Only the
	// outermost call of a chain is a route, so
	//   r.HandleFunc("/items", h).Methods("POST")
	// keeps POST instead of also recording a default GET.
	inner := map[*ast.CallExpr]bool{}
	for _, pkg := range p.userPackages() {
		for _, file := range pkg.Syntax {
			ast.Inspect(file, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok || !p.isMuxChainMethod(pkg, call) {
					return true
				}
				calls = append(calls, site{pkg: pkg, file: file, call: call})
				if recv := recvCallExpr(call); recv != nil {
					inner[recv] = true
				}
				return true
			})
		}
	}

	var routes []Route
	for _, c := range calls {
		if inner[c.call] || !p.chainHasHandler(c.pkg, c.call) {
			continue
		}
		routes = append(routes, p.routesFromGorillaCall(c.pkg, c.file, c.call, schemas)...)
	}
	routes = append(routes, p.wrapperGorillaRoutes(schemas)...)
	return routes
}

func isMuxChainName(name string) bool {
	switch name {
	case "Handle", "HandleFunc", "Handler", "HandlerFunc",
		"Methods", "Path", "PathPrefix", "Headers", "HeadersRegexp",
		"Queries", "Host", "Schemes", "Name", "Subrouter", "MatcherFunc", "NewRoute":
		return true
	default:
		return false
	}
}

// isMuxChainMethod reports whether call is a gorilla/mux method that returns
// a *Route or *Router and can appear in a registration chain.
func (p *Program) isMuxChainMethod(pkg *packages.Package, call *ast.CallExpr) bool {
	sc := p.resolveCall(pkg, call)
	if !isMuxChainName(sc.Name) {
		return false
	}
	// net/http registrations are not mux chains. HandlerFunc conversions
	// (http.HandlerFunc(fn)) have an empty receiver.
	if sc.PkgPath == pkgNetHTTP {
		switch sc.Name {
		case "Handle", "HandleFunc":
			if sc.Recv == "" || sc.Recv == "ServeMux" {
				return false
			}
		case "Handler", "HandlerFunc":
			if sc.Recv == "" {
				return false
			}
		}
	}
	if isChiPkgPath(sc.PkgPath) {
		return false
	}
	if sc.PkgPath == pkgGorillaMux {
		return true
	}
	if sc.RecvExpr == nil {
		return false
	}
	return p.looksLikeMuxRecv(pkg, sc.RecvExpr)
}

// chainHasHandler reports whether expr or a call it is chained onto sets a handler.
func (p *Program) chainHasHandler(pkg *packages.Package, expr ast.Expr) bool {
	call := unwrapCall(expr)
	if call == nil {
		return false
	}
	sc := p.resolveCall(pkg, call)
	switch sc.Name {
	case "Handle", "HandleFunc", "Handler", "HandlerFunc":
		if len(sc.Args) >= 1 {
			return true
		}
	}
	return p.chainHasHandler(pkg, sc.RecvExpr)
}

func recvCallExpr(call *ast.CallExpr) *ast.CallExpr {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return nil
	}
	return unwrapCall(sel.X)
}

func unwrapCall(expr ast.Expr) *ast.CallExpr {
	for expr != nil {
		switch e := expr.(type) {
		case *ast.CallExpr:
			return e
		case *ast.ParenExpr:
			expr = e.X
		default:
			return nil
		}
	}
	return nil
}

func (p *Program) looksLikeMuxRecv(pkg *packages.Package, expr ast.Expr) bool {
	if expr == nil {
		return false
	}
	if t := p.typeOf(pkg, expr); t != nil {
		if isMuxRouter(t) || isMuxRoute(t) {
			return true
		}
		// If we have a concrete non-mux type, this is not gorilla.
		if typePkgPath(t) != "" && typePkgPath(t) != pkgGorillaMux {
			return false
		}
	}
	if st, ok := p.stateFromExpr(pkg, expr); ok {
		return st.kind == kindRouter || st.kind == kindRoute
	}
	// Chained call that started from mux.NewRouter or a router ident.
	if call, ok := expr.(*ast.CallExpr); ok {
		sc := p.resolveCall(pkg, call)
		if sc.PkgPath == pkgGorillaMux || isMuxChainName(sc.Name) || sc.Name == "NewRouter" {
			return true
		}
		return p.looksLikeMuxRecv(pkg, sc.RecvExpr)
	}
	return false
}

type gorillaChain struct {
	methods          []string
	path             string
	pathOK           bool
	pathExpr         ast.Expr
	methodOK         bool
	methodExpr       ast.Expr
	headers          []Param
	queries          []Param
	name             string
	handler          ast.Expr
	handlerFromTable bool
	isPrefix         bool
	hasPathMatcher   bool
}

func (p *Program) routesFromGorillaCall(pkg *packages.Package, file *ast.File, call *ast.CallExpr, schemas map[string]*Schema) []Route {
	var routes []Route
	for _, sub := range p.eachRangeSubst(pkg, file, call) {
		routes = append(routes, p.routesFromGorillaCallSubst(pkg, file, call, schemas, sub)...)
	}
	return routes
}

func (p *Program) routesFromGorillaCallSubst(pkg *packages.Package, file *ast.File, call *ast.CallExpr, schemas map[string]*Schema, sub rangeSubst) []Route {
	chain := gorillaChain{pathOK: true, methodOK: true}
	p.fillGorillaChain(pkg, call, &chain, sub)
	if chain.handler == nil {
		if sub.active() {
			p.warnUnresolvedPath(call.Pos(), chain.handler)
		}
		return nil
	}
	if chain.handlerFromTable && !p.staticTableHandlerKnown(p.exprPkg(pkg, chain.handler), chain.handler) {
		p.warnUnresolvedPath(call.Pos(), chain.handler)
		return nil
	}
	if sub.active() && !chain.methodOK {
		p.warnUnresolvedPath(call.Pos(), chain.methodExpr)
		return nil
	}
	// Path-less gorilla routes (Methods/Handler without Path, PathPrefix, or
	// Handle(path, ...)) match every path on that router. Emitting them as
	// METHOD / invents a bogus root endpoint. Inherited subrouter prefixes
	// do not count: sub.Methods("OPTIONS").Handler(h) is still a catch-all
	// under /api. A helper parameter bound to a *mux.Route that already has
	// st.path is handled per-ref below. Unresolved Path arguments still warn
	// and skip, including split registrations whose Path is not on this chain.
	if chain.hasPathMatcher && !chain.pathOK {
		if sub.active() || !p.skipUnresolvedWrapperPath(pkg, call.Pos(), chain.pathExpr) {
			p.warnUnresolvedPath(call.Pos(), chain.pathExpr)
		}
		return nil
	}

	hPkg := p.exprPkg(pkg, chain.handler)
	info := p.inspectHandler(hPkg, chain.handler, schemas)
	summary := commentBefore(file, call.Pos(), p.fset)
	src := p.position(call.Pos())

	// When a Path/PathPrefix in this chain mutated the root ident, join the
	// pre-mutation receiver template so that call's segment is not applied
	// both from the stored ident and from the chain.
	recvBefore, hasRecvBefore := p.gorillaRecvBeforeInChainPath(pkg, call)

	var routes []Route
	for _, ref := range p.routerRefsOf(pkg, p.muxChainRoot(pkg, call)) {
		// Helper parameters have no Path/PathPrefix in this chain, but
		// extraRouters may bind several *mux.Route objects, some with their
		// own matcher and some without. Keep a ref only when this chain set a
		// matcher or the tracked *mux.Route already has one (hasPath, a path
		// remainder, or an unresolved Path/PathPrefix, which still warns).
		if !chain.hasPathMatcher && !gorillaRouteHasOwnPath(ref) {
			continue
		}
		if ref.unresolved {
			if !p.skipUnresolvedWrapperPath(pkg, call.Pos(), chain.pathExpr) {
				p.warnUnresolvedPath(call.Pos(), chain.pathExpr)
			}
			continue
		}
		parent := templateOfState(ref)
		if hasRecvBefore {
			parent = templateOfState(recvBefore)
		}
		// Attaching Handler/Methods does not call addRegexpMatcher, so a
		// stored template such as Path("/separate/") keeps its trailing slash.
		// Path("") / Handle("") still join an empty tpl and trim, matching mux.
		full := parent
		if chain.hasPathMatcher {
			full = joinGorillaPaths(parent, chain.path)
		}
		if full == "" {
			full = "/"
		}
		path, pathParams := openAPIPath(full)
		applyMW := func(info handlerInfo, method string) handlerInfo {
			return p.applyRouterMiddlewareAt(ref.routerID, info, schemas, token.NoPos, method)
		}

		if chain.isPrefix {
			if expanded := p.expandDispatchRoutes(hPkg, chain.handler, schemas, expandOpts{
				framework:          FrameworkGorilla,
				summary:            summary,
				regSrc:             src,
				registeredPath:     path,
				registeredTemplate: full,
				allowedMethods:     chain.methods,
				applyMW:            applyMW,
				headers:            append([]Param(nil), chain.headers...),
			}); expanded != nil {
				for i := range expanded {
					expanded[i].Name = chain.name
					if expanded[i].Name != "" && expanded[i].Summary == "" {
						expanded[i].Summary = expanded[i].Name
					}
					expanded[i].Params = mergeParams(expanded[i].Params, chain.queries)
				}
				routes = append(routes, expanded...)
				continue
			}
		}

		methods := chain.methods
		if len(methods) == 0 {
			methods = info.methods
		}
		defaulted := false
		if len(methods) == 0 {
			methods = p.defaultRouteMethods(hPkg, chain.handler)
			defaulted = true
		}

		for _, method := range methods {
			scoped := applyMW(p.infoForMethod(hPkg, chain.handler, schemas, method, info), method)
			params := mergeParams(append([]Param(nil), pathParams...), chain.headers)
			params = mergeParams(params, chain.queries)
			params = mergeParams(params, scoped.params)
			r := finishRoute(Route{
				Method:          method,
				Path:            path,
				Name:            chain.name,
				Summary:         summary,
				Framework:       FrameworkGorilla,
				Params:          params,
				RequestBody:     scoped.body,
				Responses:       append([]Response(nil), scoped.responses...),
				Source:          src,
				MethodDefaulted: defaulted,
				matcherHeaders:  headerParamNames(chain.headers),
			}, scoped)
			if r.Name != "" && r.Summary == "" {
				r.Summary = r.Name
			}
			routes = append(routes, r)
		}
	}
	return routes
}

func (p *Program) fillGorillaChain(pkg *packages.Package, expr ast.Expr, chain *gorillaChain, sub rangeSubst) {
	if expr == nil {
		return
	}
	if paren, ok := expr.(*ast.ParenExpr); ok {
		p.fillGorillaChain(pkg, paren.X, chain, sub)
		return
	}
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		// Inherited prefix/path is applied in routesFromGorillaCall via
		// routerRefsOf so a helper parameter bound to multiple routes can
		// emit each template. A *mux.Route ident with st.path is treated as
		// having a matcher there; do not copy the path onto the chain or it
		// would be joined twice with templateOfState of the ident.
		return
	}
	sc := p.resolveCall(pkg, call)
	if sc.RecvExpr != nil {
		p.fillGorillaChain(pkg, sc.RecvExpr, chain, sub)
	}
	origArgs := sc.Args
	sc, bad := p.applyRangeSubst(pkg, sc, sub)
	if bad != nil {
		if sc.Name == "Methods" {
			chain.methodOK = false
			chain.methodExpr = bad
		} else {
			chain.pathOK = false
			chain.pathExpr = bad
		}
		return
	}

	env := map[string]string{}
	if file := p.fileContaining(pkg, call.Pos()); file != nil {
		// Local strings from the enclosing function, if any.
		ast.Inspect(file, func(n ast.Node) bool {
			var body *ast.BlockStmt
			switch fn := n.(type) {
			case *ast.FuncDecl:
				if fn.Body != nil && fn.Pos() <= call.Pos() && call.Pos() <= fn.End() {
					body = fn.Body
				}
			case *ast.FuncLit:
				if fn.Body != nil && fn.Pos() <= call.Pos() && call.Pos() <= fn.End() {
					body = fn.Body
				}
			}
			if body != nil {
				for k, v := range localStringEnv(n, call.Pos()) {
					env[k] = v
				}
			}
			return true
		})
	}

	strArg := func(i int) (string, bool) {
		if i >= len(sc.Args) {
			return "", false
		}
		return p.stringValueOwned(pkg, sc.Args[i], env)
	}

	switch sc.Name {
	case "Methods":
		for _, a := range sc.Args {
			if m, ok := p.methodValueOwned(pkg, a); ok {
				chain.methods = append(chain.methods, m)
				continue
			}
			if sub.active() && a != nil {
				chain.methodOK = false
				chain.methodExpr = a
			}
		}
	case "Path", "PathPrefix":
		if sc.PkgPath != "" && sc.PkgPath != pkgGorillaMux {
			break
		}
		// Both append. mux.Route.Path/PathPrefix concatenate onto the template
		// already stored on the route (subrouter prefix or an earlier segment).
		chain.hasPathMatcher = true
		if sc.Name == "PathPrefix" {
			chain.isPrefix = true
		}
		if s, ok := strArg(0); ok {
			chain.path = joinGorillaPaths(chain.path, s)
		} else if len(sc.Args) > 0 {
			chain.pathOK = false
			chain.pathExpr = sc.Args[0]
		}
	case "HandleFunc", "Handle":
		if sc.PkgPath != "" && sc.PkgPath != pkgGorillaMux {
			break
		}
		// Router.HandleFunc(path, handler) / Router.Handle(path, handler).
		// The path is appended to any inherited subrouter template.
		if len(sc.Args) >= 2 {
			chain.hasPathMatcher = true
			if s, ok := strArg(0); ok {
				chain.path = joinGorillaPaths(chain.path, s)
			} else {
				chain.pathOK = false
				chain.pathExpr = sc.Args[0]
			}
			chain.handler = sc.Args[1]
			if p.origArgUsesRange(pkg, origArgs, 1, sub) {
				chain.handlerFromTable = true
			}
		} else if len(sc.Args) == 1 && chain.handler == nil {
			chain.handler = sc.Args[0]
			if p.origArgUsesRange(pkg, origArgs, 0, sub) {
				chain.handlerFromTable = true
			}
		}
	case "HandlerFunc", "Handler":
		if len(sc.Args) >= 1 {
			chain.handler = sc.Args[0]
			if p.origArgUsesRange(pkg, origArgs, 0, sub) {
				chain.handlerFromTable = true
			}
		}
	case "Headers":
		for i := 0; i+1 < len(sc.Args); i += 2 {
			k, ok := p.stringValueEnv(pkg, sc.Args[i], env)
			if !ok || k == "" {
				continue
			}
			v, _ := p.stringValueEnv(pkg, sc.Args[i+1], env)
			chain.headers = append(chain.headers, Param{
				Name:     http.CanonicalHeaderKey(k),
				In:       InHeader,
				Required: true,
				Schema:   &Schema{Type: "string"},
				Example:  v,
			})
		}
	case "HeadersRegexp":
		for i := 0; i+1 < len(sc.Args); i += 2 {
			k, ok := p.stringValueEnv(pkg, sc.Args[i], env)
			if !ok || k == "" {
				continue
			}
			v, _ := p.stringValueEnv(pkg, sc.Args[i+1], env)
			sch := &Schema{Type: "string"}
			if v != "" {
				sch.Pattern = v
			}
			chain.headers = append(chain.headers, Param{
				Name:     http.CanonicalHeaderKey(k),
				In:       InHeader,
				Required: true,
				Schema:   sch,
				Pattern:  v,
			})
		}
	case "Queries":
		for i := 0; i+1 < len(sc.Args); i += 2 {
			k, ok := p.stringValueEnv(pkg, sc.Args[i], env)
			if !ok || k == "" {
				continue
			}
			v, _ := p.stringValueEnv(pkg, sc.Args[i+1], env)
			name := k
			pattern := ""
			if strings.HasPrefix(v, "{") && strings.HasSuffix(v, "}") {
				n, pat := splitWildcard(strings.Trim(v, "{}"))
				if n != "" {
					name = n
				}
				pattern = pat
			}
			sch := &Schema{Type: "string"}
			if pattern != "" {
				sch.Pattern = pattern
			}
			chain.queries = append(chain.queries, Param{
				Name:     name,
				In:       InQuery,
				Required: true,
				Schema:   sch,
				Pattern:  pattern,
			})
		}
	case "Name":
		if s, ok := strArg(0); ok {
			chain.name = s
		}
	case "Subrouter":
		// Path/PathPrefix before Subrouter is an inherited prefix on the new
		// router, not a matcher on routes registered on that subrouter.
		chain.hasPathMatcher = false
	case "StrictSlash", "UseEncodedPath", "SkipClean", "Host", "Schemes", "MatcherFunc", "NewRoute":
		// Matchers that do not contribute OpenAPI path/params. Prefix is
		// accumulated from Path/PathPrefix; identity is tracked in objectState.
	}
}

// gorillaRouteHasOwnPath reports whether st is a *mux.Route that itself
// received Path or PathPrefix. Those calls set hasPath and store the
// accumulated template in st.path, or leave path empty when the full
// template equals an inherited prefix (PathPrefix("") under /api). Unresolved
// arguments still count. Subrouter stores an inherited prefix in st.prefix
// and leaves st.path empty; a path-less NewRoute is kindRoute with no matcher.
func gorillaRouteHasOwnPath(st objectState) bool {
	return st.kind == kindRoute && (st.hasPath || st.path != "" || st.unresolved)
}

func (p *Program) muxChainRoot(pkg *packages.Package, expr ast.Expr) ast.Expr {
	expr = unparen(expr)
	for expr != nil {
		call := unwrapCall(expr)
		if call == nil {
			return expr
		}
		sc := p.resolveCall(pkg, call)
		if sc.RecvExpr == nil {
			return expr
		}
		if isMuxChainName(sc.Name) || isMuxRouterOpt(sc.Name) || sc.Name == "NewRouter" {
			expr = unparen(sc.RecvExpr)
			continue
		}
		return expr
	}
	return expr
}

func (p *Program) routerRefsOf(pkg *packages.Package, expr ast.Expr) []objectState {
	if expr != nil {
		if got := p.exprPkg(pkg, expr); got != nil {
			pkg = got
		}
	}
	var out []objectState
	seen := map[string]bool{}
	add := func(st objectState) {
		key := templateOfState(st) + "\x00" + st.routerID
		if st.hasPath {
			key += "\x00p"
		}
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, st)
	}
	if st, ok := p.stateFromExpr(pkg, expr); ok {
		add(st)
	}
	if obj := p.objectOf(pkg, expr); obj != nil {
		for _, st := range p.extraRouters[obj] {
			add(st)
		}
	}
	if call, ok := unparen(expr).(*ast.CallExpr); ok && p.extraCallStates != nil {
		for _, st := range p.extraCallStates[p.posKey(call.Pos())] {
			add(st)
		}
	}
	if len(out) == 0 {
		return []objectState{{}}
	}
	sort.SliceStable(out, func(i, j int) bool {
		ti, tj := templateOfState(out[i]), templateOfState(out[j])
		if ti != tj {
			return ti < tj
		}
		return out[i].routerID < out[j].routerID
	})
	return out
}

func (p *Program) collectGorillaUses() {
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
				if sc.Name != "Use" || len(sc.Args) == 0 {
					return true
				}
				if sc.PkgPath == pkgNetHTTP {
					return true
				}
				if sc.RecvExpr == nil || !p.looksLikeMuxRecv(pkg, sc.RecvExpr) {
					return true
				}
				ids := p.routerIDsOf(pkg, sc.RecvExpr)
				if len(ids) == 0 {
					return true
				}
				for _, id := range ids {
					for _, a := range sc.Args {
						p.routerUses[id] = append(p.routerUses[id], gorillaMW{pkg: pkg, expr: a})
					}
				}
				return true
			})
		}
	}
}

func (p *Program) routerIDsOf(pkg *packages.Package, expr ast.Expr) []string {
	var ids []string
	seen := map[string]bool{}
	add := func(id string) {
		if id == "" || seen[id] {
			return
		}
		seen[id] = true
		ids = append(ids, id)
	}
	if st, ok := p.stateFromExpr(pkg, expr); ok {
		add(st.routerID)
	}
	if obj := p.objectOf(pkg, expr); obj != nil {
		for _, st := range p.extraRouters[obj] {
			add(st.routerID)
		}
	}
	return ids
}

func (p *Program) applyRouterMiddlewareAt(routerID string, info handlerInfo, schemas map[string]*Schema, routePos token.Pos, filterMethod string) handlerInfo {
	mwInfo := p.inspectRouterMiddlewareAt(routerID, schemas, routePos, filterMethod, methodKnow{})
	return overlayHandlerInfo(mwInfo, info, schemas)
}

func (p *Program) overlayRouterOwnUses(ids []string, info handlerInfo, schemas map[string]*Schema, routePos token.Pos, filterMethod string) handlerInfo {
	mwInfo := p.inspectRouterOwnUses(ids, schemas, routePos, filterMethod, methodKnow{})
	return overlayHandlerInfo(mwInfo, info, schemas)
}

func (p *Program) inspectRouterOwnUses(ids []string, schemas map[string]*Schema, routePos token.Pos, filterMethod string, incoming methodKnow) handlerInfo {
	if p.routerUses == nil || len(ids) == 0 {
		var empty handlerInfo
		empty.methodOut = incoming
		return empty
	}
	var chain []gorillaMW
	seen := map[string]bool{}
	for _, id := range ids {
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		chain = append(chain, p.routerUses[id]...)
	}
	return p.inspectMiddlewareChain(chain, schemas, routePos, filterMethod, incoming)
}

func (p *Program) routerMiddlewareChain(routerID string) []gorillaMW {
	if routerID == "" || p.routerUses == nil {
		return nil
	}
	var ids []string
	seenRouter := map[string]bool{}
	for id := routerID; id != "" && !seenRouter[id]; id = p.routerParent[id] {
		seenRouter[id] = true
		ids = append(ids, id)
	}
	var chain []gorillaMW
	for i := len(ids) - 1; i >= 0; i-- {
		chain = append(chain, p.routerUses[ids[i]]...)
	}
	return chain
}

func (p *Program) inspectRouterMiddlewareAt(routerID string, schemas map[string]*Schema, routePos token.Pos, filterMethod string, incoming methodKnow) handlerInfo {
	return p.inspectMiddlewareChain(p.routerMiddlewareChain(routerID), schemas, routePos, filterMethod, incoming)
}

// applyChiMiddleware applies chi mux Use/With middleware. Chi builds
// chain(mx.middlewares, routeHTTP) for the whole mux, so source order of Use
// versus route registration does not matter. ids is parent-first.
func (p *Program) applyChiMiddleware(ids []string, info handlerInfo, schemas map[string]*Schema, filterMethod string) handlerInfo {
	if p.routerUses == nil || len(ids) == 0 {
		return info
	}
	var chain []gorillaMW
	seenRouter := map[string]bool{}
	for _, id := range ids {
		if id == "" || seenRouter[id] {
			continue
		}
		seenRouter[id] = true
		chain = append(chain, p.routerUses[id]...)
	}
	return p.applyMiddlewareChain(chain, info, schemas, token.NoPos, filterMethod)
}

func (p *Program) applyMiddlewareChain(chain []gorillaMW, info handlerInfo, schemas map[string]*Schema, routePos token.Pos, filterMethod string) handlerInfo {
	mwInfo := p.inspectMiddlewareChain(chain, schemas, routePos, filterMethod, methodKnow{})
	return overlayHandlerInfo(mwInfo, info, schemas)
}

func (p *Program) inspectMiddlewareChain(chain []gorillaMW, schemas map[string]*Schema, routePos token.Pos, filterMethod string, incoming methodKnow) handlerInfo {
	var mwInfo handlerInfo
	mwInfo.methodOut = incoming
	if len(chain) == 0 {
		return mwInfo
	}

	seenMW := map[string]bool{}
	method := incoming
	for _, mw := range chain {
		if !p.middlewareAppliesAt(mw, routePos) {
			continue
		}
		key := p.middlewareKey(mw.pkg, mw.expr)
		if seenMW[key] {
			continue
		}
		seenMW[key] = true
		got := p.inspectHandlerRawFilterIn(mw.pkg, mw.expr, schemas, filterMethod, method)
		mwInfo.params = mergeParams(mwInfo.params, got.params)
		mwInfo.responses = mergeResponses(mwInfo.responses, got.responses, schemas)
		mwInfo.auth.merge(got.auth)
		mwInfo.mergeSecurityProvenance(got)
		mwInfo.appendSecurityGates(got)
		if mwInfo.body == nil {
			mwInfo.body = got.body
		}
		if filterMethod != "" {
			method = got.methodOut
			mwInfo.methodOut = method
		}
	}
	return mwInfo
}

func overlayHandlerInfo(mw, info handlerInfo, schemas map[string]*Schema) handlerInfo {
	info.params = mergeParams(mw.params, info.params)
	if len(mw.params) > 0 || len(mw.responses) > 0 {
		info.params = clearInferredQueryRequired(info.params)
	}
	info.responses = mergeResponses(mw.responses, info.responses, schemas)
	info.auth.merge(mw.auth)
	info.mergeSecurityProvenance(mw)
	info.securityGates = append(append([][]SecurityRequirement(nil), mw.securityGates...), info.securityGates...)
	if info.body == nil {
		info.body = mw.body
	}
	return info
}

func (p *Program) middlewareAppliesAt(mw gorillaMW, routePos token.Pos) bool {
	if !routePos.IsValid() || !mw.pos.IsValid() || mw.pos <= routePos {
		return true
	}
	// A later Use in the same function does not apply retroactively.
	return !p.sameEnclosingFunc(mw.pkg, mw.pos, routePos)
}

func (p *Program) sameEnclosingFunc(pkg *packages.Package, pos1, pos2 token.Pos) bool {
	if pkg == nil {
		return false
	}
	file1 := p.fileContaining(pkg, pos1)
	file2 := p.fileContaining(pkg, pos2)
	if file1 == nil || file1 != file2 {
		return false
	}
	fn1 := enclosingFuncPos(file1, pos1)
	fn2 := enclosingFuncPos(file1, pos2)
	return fn1.IsValid() && fn1 == fn2
}

func enclosingFuncPos(file *ast.File, pos token.Pos) token.Pos {
	var found token.Pos
	if file == nil || !pos.IsValid() {
		return found
	}
	ast.Inspect(file, func(n ast.Node) bool {
		switch fn := n.(type) {
		case *ast.FuncDecl:
			if fn.Pos() <= pos && pos <= fn.End() {
				found = fn.Pos()
			}
		case *ast.FuncLit:
			if fn.Pos() <= pos && pos <= fn.End() {
				found = fn.Pos()
			}
		}
		return true
	})
	return found
}

func (p *Program) middlewareKey(pkg *packages.Package, expr ast.Expr) string {
	expr = unparen(expr)
	if ident, ok := expr.(*ast.Ident); ok {
		if obj := pkg.TypesInfo.ObjectOf(ident); obj != nil {
			return p.objectKey(obj)
		}
		return ident.Name
	}
	if sel, ok := expr.(*ast.SelectorExpr); ok {
		if obj := pkg.TypesInfo.ObjectOf(sel.Sel); obj != nil {
			return p.objectKey(obj)
		}
		return sel.Sel.Name
	}
	return p.posKey(expr.Pos())
}
