package extract

import (
	"go/ast"
	"go/token"
	"go/types"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/tools/go/packages"
)

type dispatchArm struct {
	path    string
	methods []string
	neq     []string
	stmts   []ast.Stmt
	pos     token.Pos
	host    resolvedHandler
	// gotCont means continuation was already spliced into stmts (before
	// post-guard statements of a path-neq arm).
	gotCont bool
}

type dispatchResult struct {
	arms     []dispatchArm
	fallback []ast.Stmt
	host     resolvedHandler
}

type expandOpts struct {
	framework      string
	summary        string
	regSrc         Source
	registeredPath string
	// registeredTemplate is the original registration path before openAPIPath
	// strips gorilla {name:regex} constraints. Matching uses this when set.
	registeredTemplate string
	allowedMethods     []string
	stripPrefix        string
	applyMW            func(handlerInfo, string) handlerInfo
	headers            []Param
}

func methodList(method string) []string {
	if method == "" {
		return nil
	}
	return []string{method}
}

// standardHTTPMethods is the net/http method set used when a dispatch arm has
// exclusions but no positive methods. CONNECT is included because net/http
// recognizes it; pkg/openapi warns and omits CONNECT when writing OpenAPI 3.0.
var standardHTTPMethods = []string{
	http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut,
	http.MethodPatch, http.MethodDelete, http.MethodOptions, http.MethodTrace,
	http.MethodConnect,
}

func isCatchAllOrPrefix(path string) bool {
	if path == "" || path == "/" {
		return true
	}
	return strings.HasSuffix(path, "/")
}

// applyDispatchPath reports whether a reconstructed public arm path can
// actually be received by the enclosing registration (HandleFunc prefix,
// gorilla PathPrefix, or raw mount). Absolute request paths are not rewritten
// by prepending the registration path. Parameterized gorilla PathPrefix
// templates rewrite matched variable segments back onto the template so joined
// prefixes and path parameters are preserved.
func applyDispatchPath(publicPath string, opts expandOpts) (string, bool) {
	registeredPath := opts.registeredPath
	if publicPath == "" || registeredPath == "" || registeredPath == "/" {
		return publicPath, true
	}
	if opts.framework == FrameworkGorilla {
		tmpl := opts.registeredTemplate
		if tmpl == "" {
			tmpl = registeredPath
		}
		// The empty-arm fallback uses the OpenAPI registration path, which
		// is reachable by construction and must not be checked as a public
		// request path against {name:regex} constraints.
		if publicPath == registeredPath || publicPath == tmpl {
			return registeredPath, true
		}
		return gorillaPrefixMatch(publicPath, tmpl)
	}
	if pathReachableUnderMount(publicPath, registeredPath) {
		return publicPath, true
	}
	return "", false
}

// gorillaPrefixMatch implements gorilla mux PathPrefix reachability.
// A literal prefix is strings.HasPrefix with no slash boundary, so
// PathPrefix("/api") matches "/apix". A template treats {name} and
// {name:regex} as one path segment; the unmatched suffix is joined back
// onto the template.
func gorillaPrefixMatch(publicPath, tmpl string) (string, bool) {
	if !strings.Contains(tmpl, "{") {
		if strings.HasPrefix(publicPath, tmpl) {
			return publicPath, true
		}
		return "", false
	}
	rest, ok := consumeGorillaPrefixTemplate(publicPath, tmpl)
	if !ok {
		return "", false
	}
	if rest == "" {
		return tmpl, true
	}
	return joinPaths(tmpl, rest), true
}

func consumeGorillaPrefixTemplate(public, tmpl string) (rest string, ok bool) {
	i, j := 0, 0
	for j < len(tmpl) {
		if tmpl[j] == '{' {
			end := scanParamEnd(tmpl, j)
			if end < 0 {
				return "", false
			}
			if i >= len(public) || public[i] == '/' {
				return "", false
			}
			start := i
			for i < len(public) && public[i] != '/' {
				i++
			}
			_, pattern := splitWildcardRaw(tmpl[j+1 : end])
			if !gorillaSegmentMatches(pattern, public[start:i]) {
				return "", false
			}
			j = end + 1
			continue
		}
		if i >= len(public) || public[i] != tmpl[j] {
			return "", false
		}
		i++
		j++
	}
	return public[i:], true
}

func gorillaSegmentMatches(pattern, seg string) bool {
	if pattern == "" {
		return true
	}
	re, err := regexp.Compile("^(?:" + pattern + ")$")
	if err != nil {
		return true
	}
	return re.MatchString(seg)
}

// gorillaSegmentMatchesKnown reports whether pattern matches the whole
// segment. known is false when the pattern cannot be compiled, even after
// rewriting ECMAScript \uXXXX escapes to Go syntax.
func gorillaSegmentMatchesKnown(pattern, seg string) (matches, known bool) {
	if pattern == "" {
		return true, true
	}
	re, err := regexp.Compile(ecmaUnicodeEscapesToGo("^(?:" + pattern + ")$"))
	if err != nil {
		return false, false
	}
	return re.MatchString(seg), true
}

func prefixToOpenAPI(prefix string) string {
	prefix = strings.TrimSpace(prefix)
	if prefix == "" {
		return "/{path}"
	}
	if strings.HasSuffix(prefix, "/") {
		return prefix + "{path}"
	}
	return strings.TrimSuffix(prefix, "/") + "/{path}"
}

func (p *Program) expandDispatchRoutes(pkg *packages.Package, handler ast.Expr, schemas map[string]*Schema, opts expandOpts) []Route {
	var (
		all  dispatchResult
		host resolvedHandler
		ok   bool
	)
	stack := make(map[string]bool)
	for _, h := range p.resolveHandler(pkg, handler, 0) {
		if h.body == nil {
			continue
		}
		got, found := p.collectDispatchDeep(h, schemas, stack, 0, nil, nil)
		if !found {
			continue
		}
		all.arms = append(all.arms, got.arms...)
		if fb, hasFB := p.dispatchFallbackArm(got.host, got.fallback, opts.allowedMethods, nil, schemas); hasFB {
			all.arms = append(all.arms, fb)
		}
		host = got.host
		if host.body == nil {
			host = h
		}
		ok = true
	}
	if !ok {
		return nil
	}

	var routes []Route
	seen := map[string]int{}
	add := func(rs []Route) {
		for _, r := range rs {
			key := r.Method + "\x00" + r.Path
			if i, ok := seen[key]; ok {
				merged, warn := mergeRoute(routes[i], r, schemas)
				routes[i] = merged
				if warn != "" {
					p.warnings = append(p.warnings, warn)
				}
				continue
			}
			seen[key] = len(routes)
			routes = append(routes, r)
		}
	}
	for _, arm := range all.arms {
		add(p.routesFromDispatchArm(host, arm, schemas, opts))
	}
	return reconcileSiblingPathParams(routes)
}

func dispatchVisitKey(h resolvedHandler, methods, neq []string) string {
	pkgPath := ""
	if h.pkg != nil {
		pkgPath = h.pkg.PkgPath
	}
	pos := 0
	if h.body != nil {
		pos = int(h.body.Pos())
	}
	return pkgPath + ":" + h.name + ":" + strconv.Itoa(pos) + "\x00" + strings.Join(methods, ",") + "\x00" + strings.Join(neq, ",")
}

func (p *Program) collectDispatchDeep(h resolvedHandler, schemas map[string]*Schema, stack map[string]bool, depth int, methods, neq []string) (dispatchResult, bool) {
	if h.body == nil || depth > maxHandlerDepth {
		return dispatchResult{}, false
	}
	key := dispatchVisitKey(h, methods, neq)
	if stack[key] {
		return dispatchResult{}, false
	}
	stack[key] = true
	defer delete(stack, key)

	inspVisited := newVisitSet()
	if h.pkg != nil && h.body != nil {
		inspVisited.markInProgress(inspectVisitKey(h, nil, methodKnow{}, ""))
	}
	in := p.newInspector(h, schemas, inspVisited, depth, "")
	in.seedIncomingRequest(h.fn)
	got := in.collectDispatch(h.body.List)
	if len(got.arms) > 0 {
		for i := range got.arms {
			if got.arms[i].host.body == nil {
				got.arms[i].host = h
			}
		}
		got.host = h
		return got, true
	}

	var acc dispatchResult
	foundNested := false
	type nestedCache struct {
		got dispatchResult
		ok  bool
	}
	cache := map[string]nestedCache{}
	for _, follow := range in.dispatchFollowTargets(h.body) {
		if follow.handler.body == nil || isImpossibleMethods(follow.methods) {
			continue
		}
		ck := dispatchFollowKey(follow.handler.body.Pos(), follow.methods, follow.neq)
		c, hit := cache[ck]
		if !hit {
			nestedM := mergeMethodLists(methods, follow.methods)
			nestedN := concatNeq(neq, follow.neq)
			got, ok := p.collectDispatchDeep(follow.handler, schemas, stack, depth+1, nestedM, nestedN)
			c = nestedCache{got: got, ok: ok}
			cache[ck] = c
		}
		if !c.ok {
			continue
		}
		acc.arms = append(acc.arms, constrainDispatchArms(c.got.arms, follow.methods, follow.neq)...)
		fbHost := c.got.host
		if fbHost.body == nil {
			fbHost = follow.handler
		}
		if fb, hasFB := p.dispatchFallbackArm(fbHost, c.got.fallback, follow.methods, follow.neq, schemas); hasFB {
			acc.arms = append(acc.arms, fb)
		}
		if acc.host.body == nil {
			acc.host = c.got.host
		}
		foundNested = true
	}
	if foundNested {
		return acc, true
	}
	return dispatchResult{}, false
}

func (p *Program) dispatchFallbackArm(host resolvedHandler, stmts []ast.Stmt, methods, neq []string, schemas map[string]*Schema) (dispatchArm, bool) {
	if len(stmts) == 0 || host.body == nil {
		return dispatchArm{}, false
	}
	if isImpossibleMethods(methods) {
		return dispatchArm{}, false
	}
	effective := subtractMethods(append([]string(nil), methods...), neq)
	if isImpossibleMethods(effective) {
		return dispatchArm{}, false
	}
	if len(effective) > 0 {
		var kept []string
		for _, m := range effective {
			if isImpossibleMethod(m) {
				continue
			}
			if !isErrorOnlyInfo(p.inspectStmts(host, stmts, schemas, m)) {
				kept = append(kept, m)
			}
		}
		if len(kept) == 0 {
			return dispatchArm{}, false
		}
		methods = kept
		neq = nil
	} else if isErrorOnlyInfo(p.inspectStmts(host, stmts, schemas, "")) {
		return dispatchArm{}, false
	}
	pos := host.body.Pos()
	if stmts[0] != nil {
		pos = stmts[0].Pos()
	}
	return dispatchArm{
		path:    "",
		methods: append([]string(nil), methods...),
		neq:     append([]string(nil), neq...),
		stmts:   stmts,
		pos:     pos,
		host:    host,
	}, true
}

func (p *Program) routesFromDispatchArm(h resolvedHandler, arm dispatchArm, schemas map[string]*Schema, opts expandOpts) []Route {
	if arm.host.body != nil {
		h = arm.host
	}
	info := finalizeHandlerInfo(p.inspectStmts(h, arm.stmts, schemas, ""))
	methods := append([]string(nil), arm.methods...)
	defaulted := false
	if len(opts.allowedMethods) > 0 {
		if len(methods) == 0 {
			methods = append([]string(nil), opts.allowedMethods...)
		} else {
			methods = intersectMethods(methods, opts.allowedMethods)
			if len(methods) == 0 || isImpossibleMethods(methods) {
				return nil
			}
		}
	} else if len(methods) == 0 {
		if len(info.methods) > 0 {
			methods = append([]string(nil), info.methods...)
		} else if len(arm.neq) > 0 {
			methods = append([]string(nil), standardHTTPMethods...)
		} else {
			methods = []string{http.MethodGet}
			defaulted = true
		}
	}
	if isImpossibleMethods(methods) {
		return nil
	}
	methods = subtractMethods(methods, arm.neq)
	if len(methods) == 0 || isImpossibleMethods(methods) {
		return nil
	}
	methods = sortMethods(methods)
	path := arm.path
	if path == "" {
		path = opts.registeredPath
	} else if opts.stripPrefix != "" {
		path = joinPaths(opts.stripPrefix, path)
	}
	var ok bool
	path, ok = applyDispatchPath(path, opts)
	if !ok {
		return nil
	}
	path, pathParams := openAPIPath(path)
	src := p.position(arm.pos)
	if src.File == "" {
		src = opts.regSrc
	}

	apply := opts.applyMW
	if apply == nil {
		apply = func(info handlerInfo, _ string) handlerInfo { return info }
	}

	needSplit := len(info.methods) > 0
	var routes []Route
	for _, m := range methods {
		if isImpossibleMethod(m) {
			continue
		}
		raw := info
		if needSplit {
			raw = p.inspectStmts(h, arm.stmts, schemas, m)
			raw = finalizeHandlerInfo(raw)
		}
		scoped := apply(raw, m)
		params := mergeParams(append([]Param(nil), pathParams...), opts.headers)
		params = mergeParams(params, scoped.params)
		routes = append(routes, finishRoute(Route{
			Method:          m,
			Path:            path,
			Summary:         opts.summary,
			Framework:       opts.framework,
			Params:          params,
			RequestBody:     scoped.body,
			Responses:       append([]Response(nil), scoped.responses...),
			Source:          src,
			MethodDefaulted: defaulted,
			matcherHeaders:  headerParamNames(opts.headers),
		}, scoped))
	}
	return routes
}

func (p *Program) fallbackDispatchRoutes(h resolvedHandler, stmts []ast.Stmt, schemas map[string]*Schema, opts expandOpts) []Route {
	if len(stmts) == 0 || h.body == nil {
		return nil
	}
	filter := ""
	if len(opts.allowedMethods) == 1 {
		filter = opts.allowedMethods[0]
	}
	info := p.inspectStmts(h, stmts, schemas, filter)
	if isErrorOnlyInfo(info) {
		return nil
	}
	info = finalizeHandlerInfo(info)
	var methods []string
	defaulted := false
	if len(opts.allowedMethods) > 0 {
		methods = append([]string(nil), opts.allowedMethods...)
	} else if len(info.methods) > 0 {
		methods = append([]string(nil), info.methods...)
	} else {
		methods = []string{http.MethodGet}
		defaulted = true
	}
	methods = sortMethods(methods)
	path, pathParams := openAPIPath(opts.registeredPath)
	apply := opts.applyMW
	if apply == nil {
		apply = func(info handlerInfo, _ string) handlerInfo { return info }
	}
	needSplit := len(info.methods) > 0 && len(opts.allowedMethods) != 1
	var routes []Route
	for _, m := range methods {
		if isImpossibleMethod(m) {
			continue
		}
		raw := p.inspectStmts(h, stmts, schemas, m)
		if isErrorOnlyInfo(raw) {
			continue
		}
		scoped := info
		if needSplit || len(opts.allowedMethods) == 1 {
			scoped = finalizeHandlerInfo(raw)
		}
		scoped = apply(scoped, m)
		params := mergeParams(append([]Param(nil), pathParams...), opts.headers)
		params = mergeParams(params, scoped.params)
		routes = append(routes, finishRoute(Route{
			Method:          m,
			Path:            path,
			Summary:         opts.summary,
			Framework:       opts.framework,
			Params:          params,
			RequestBody:     scoped.body,
			Responses:       append([]Response(nil), scoped.responses...),
			Source:          opts.regSrc,
			MethodDefaulted: defaulted,
			matcherHeaders:  headerParamNames(opts.headers),
		}, scoped))
	}
	return routes
}

func isErrorOnlyInfo(info handlerInfo) bool {
	if info.unknownStatus {
		return false
	}
	if len(info.responses) == 0 {
		return true
	}
	for _, r := range info.responses {
		if r.Status < 400 {
			return false
		}
	}
	return true
}

func (p *Program) inspectStmts(h resolvedHandler, stmts []ast.Stmt, schemas map[string]*Schema, filterMethod string) handlerInfo {
	var info handlerInfo
	if len(stmts) == 0 || h.body == nil {
		return info
	}
	visited := newVisitSet()
	visited.markInProgress(inspectVisitKey(h, nil, methodKnow{}, filterMethod))
	in := p.newInspector(h, schemas, visited, 0, filterMethod)
	in.seedIncomingRequest(h.fn)
	in.walkStmtList(stmts)
	info.params = in.params
	info.body = in.reqBody
	info.responses = in.responses
	info.methods = sortMethods(in.methods)
	info.unknownStatus = in.unknownStatus
	info.auth = in.auth
	info.onPathHeaders = in.onPathHeaders
	info.onPathAuthGate = in.onPathAuthGate
	attachSecurityGate(p, &info, filterMethod, authBody{pkg: h.pkg, body: &ast.BlockStmt{List: stmts}})
	return info
}

type dispatchFollow struct {
	handler resolvedHandler
	methods []string
	neq     []string
}

// dispatchFollowState separates the incoming request method (used to attribute
// recovered routes) from the live value of r.Method after a write.
type dispatchFollowState struct {
	incoming    []string
	incomingNeq []string
	live        []string
	liveNeq     []string
	rewritten   bool
}

func (s dispatchFollowState) constrain(methods, neq []string) dispatchFollowState {
	if s.rewritten {
		s.live = mergeMethodLists(s.live, methods)
		s.liveNeq = concatNeq(s.liveNeq, neq)
		return s
	}
	s.incoming = mergeMethodLists(s.incoming, methods)
	s.incomingNeq = concatNeq(s.incomingNeq, neq)
	s.live = s.incoming
	s.liveNeq = s.incomingNeq
	return s
}

func (s dispatchFollowState) withMethodWrite(assigned string, known bool) dispatchFollowState {
	s.rewritten = true
	if known {
		s.live = []string{assigned}
		s.liveNeq = nil
		return s
	}
	s.live = nil
	s.liveNeq = nil
	return s
}

func (in *inspector) dispatchFollowTargets(body *ast.BlockStmt) []dispatchFollow {
	if body == nil {
		return nil
	}
	var out []dispatchFollow
	seen := map[string]bool{}
	in.collectDispatchFollowsBlock(body, dispatchFollowState{}, &out, seen)
	return out
}

func (in *inspector) collectDispatchFollowsBlock(body *ast.BlockStmt, st dispatchFollowState, out *[]dispatchFollow, seen map[string]bool) {
	if body == nil {
		return
	}
	for _, stmt := range body.List {
		in.collectDispatchFollowsStmt(stmt, st, out, seen)
		st = in.applyFollowMethodWrite(stmt, st)
		if m, n, ok := in.methodGuardRemainder(stmt); ok {
			st = st.constrain(m, n)
		}
	}
}

func (in *inspector) applyFollowMethodWrite(stmt ast.Stmt, st dispatchFollowState) dispatchFollowState {
	assigned, known, wrote := in.stmtMethodFieldWrite(stmt)
	if !wrote {
		return st
	}
	return st.withMethodWrite(assigned, known)
}

func (in *inspector) stmtMethodFieldWrite(stmt ast.Stmt) (assigned string, known, wrote bool) {
	as, ok := stmt.(*ast.AssignStmt)
	if !ok {
		return "", false, false
	}
	wroteAny := false
	knownVal := ""
	allKnown := true
	sawVal := false
	for i, lhs := range as.Lhs {
		sel, isSel := unparen(lhs).(*ast.SelectorExpr)
		if !isSel || sel.Sel.Name != "Method" || !in.isTrackedRequest(sel.X) {
			continue
		}
		wroteAny = true
		if as.Tok != token.ASSIGN {
			allKnown = false
			continue
		}
		var rhs ast.Expr
		if len(as.Rhs) == 1 {
			rhs = as.Rhs[0]
		} else if i < len(as.Rhs) {
			rhs = as.Rhs[i]
		} else {
			allKnown = false
			continue
		}
		m, aok := in.p.assignedMethodString(in.pkg, rhs)
		if !aok || m == "" || !isHTTPMethod(m) {
			allKnown = false
			continue
		}
		if sawVal && knownVal != m {
			allKnown = false
			continue
		}
		knownVal = m
		sawVal = true
	}
	if !wroteAny {
		return "", false, false
	}
	if allKnown && sawVal {
		return knownVal, true, true
	}
	return "", false, true
}

func (in *inspector) methodGuardRemainder(stmt ast.Stmt) (methods, neq []string, ok bool) {
	s, isIf := stmt.(*ast.IfStmt)
	if !isIf || !in.isPureMethodCond(s.Cond) {
		return nil, nil, false
	}
	bm, bn := followConstraintsFromAlts(in.parseCond(s.Cond))
	thenRet := s.Body != nil && stmtsDefinitelyReturn(s.Body.List)
	elseRet := s.Else != nil && stmtDefinitelyReturns(s.Else)
	switch {
	case thenRet && s.Else == nil:
		im, ineq := invertFollowConstraints(bm, bn)
		if len(im) == 0 && len(ineq) == 0 {
			return nil, nil, false
		}
		return im, ineq, true
	case elseRet && !thenRet:
		if len(bm) == 0 && len(bn) == 0 {
			return nil, nil, false
		}
		return bm, bn, true
	case thenRet && s.Else != nil && !elseRet:
		im, ineq := invertFollowConstraints(bm, bn)
		if len(im) == 0 && len(ineq) == 0 {
			return nil, nil, false
		}
		return im, ineq, true
	}
	return nil, nil, false
}

func (in *inspector) collectDispatchFollowsStmt(stmt ast.Stmt, st dispatchFollowState, out *[]dispatchFollow, seen map[string]bool) {
	if stmt == nil {
		return
	}
	switch s := stmt.(type) {
	case *ast.IfStmt:
		if s.Init != nil {
			in.collectDispatchFollowsStmt(s.Init, st, out, seen)
			st = in.applyFollowMethodWrite(s.Init, st)
		}
		in.collectDispatchFollowsExpr(s.Cond, st, out, seen)
		bm, bn := followConstraintsFromAlts(in.parseCond(s.Cond))
		in.collectDispatchFollowsBlock(s.Body, st.constrain(bm, bn), out, seen)
		elseState := st
		if in.isPureMethodCond(s.Cond) {
			im, ineq := invertFollowConstraints(bm, bn)
			elseState = st.constrain(im, ineq)
		}
		in.collectDispatchFollowsStmt(s.Else, elseState, out, seen)
	case *ast.SwitchStmt:
		in.collectDispatchFollowsSwitch(s, st, out, seen)
	case *ast.BlockStmt:
		in.collectDispatchFollowsBlock(s, st, out, seen)
	case *ast.RangeStmt:
		in.collectDispatchFollowsExpr(s.X, st, out, seen)
		in.collectDispatchFollowsBlock(s.Body, st, out, seen)
	case *ast.ForStmt:
		if s.Init != nil {
			in.collectDispatchFollowsStmt(s.Init, st, out, seen)
			st = in.applyFollowMethodWrite(s.Init, st)
		}
		in.collectDispatchFollowsExpr(s.Cond, st, out, seen)
		if s.Post != nil {
			in.collectDispatchFollowsStmt(s.Post, st, out, seen)
		}
		in.collectDispatchFollowsBlock(s.Body, st, out, seen)
	case *ast.TypeSwitchStmt:
		if s.Init != nil {
			in.collectDispatchFollowsStmt(s.Init, st, out, seen)
			st = in.applyFollowMethodWrite(s.Init, st)
		}
		if s.Assign != nil {
			in.collectDispatchFollowsStmt(s.Assign, st, out, seen)
			st = in.applyFollowMethodWrite(s.Assign, st)
		}
		in.collectDispatchFollowsBlock(s.Body, st, out, seen)
	case *ast.SelectStmt:
		in.collectDispatchFollowsBlock(s.Body, st, out, seen)
	case *ast.CommClause:
		if s.Comm != nil {
			in.collectDispatchFollowsStmt(s.Comm, st, out, seen)
			st = in.applyFollowMethodWrite(s.Comm, st)
		}
		in.collectDispatchFollowsBlock(&ast.BlockStmt{List: s.Body}, st, out, seen)
	case *ast.CaseClause:
		for _, e := range s.List {
			in.collectDispatchFollowsExpr(e, st, out, seen)
		}
		in.collectDispatchFollowsBlock(&ast.BlockStmt{List: s.Body}, st, out, seen)
	default:
		ast.Inspect(stmt, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if ok {
				in.recordDispatchFollow(call, st, out, seen)
			}
			return true
		})
	}
}

func (in *inspector) collectDispatchFollowsSwitch(s *ast.SwitchStmt, st dispatchFollowState, out *[]dispatchFollow, seen map[string]bool) {
	if s == nil {
		return
	}
	if s.Init != nil {
		in.collectDispatchFollowsStmt(s.Init, st, out, seen)
		st = in.applyFollowMethodWrite(s.Init, st)
	}
	in.collectDispatchFollowsExpr(s.Tag, st, out, seen)
	if s.Body == nil {
		return
	}
	methodSwitch := in.isMethodSwitch(s)
	tagless := s.Tag == nil
	var defaultNeq []string
	if methodSwitch {
		if listed, ok := in.methodSwitchListedMethods(s); ok {
			defaultNeq = listed
		}
	}
	for _, stmt := range s.Body.List {
		cc, ok := stmt.(*ast.CaseClause)
		if !ok {
			in.collectDispatchFollowsStmt(stmt, st, out, seen)
			continue
		}
		caseState := st
		if cc.List != nil {
			switch {
			case methodSwitch:
				if ms := in.caseMethods(cc); len(ms) > 0 {
					caseState = st.constrain(ms, nil)
				}
			case tagless:
				var alts []condAlt
				for _, e := range cc.List {
					alts = append(alts, in.parseCond(e)...)
				}
				bm, bn := followConstraintsFromAlts(alts)
				caseState = st.constrain(bm, bn)
			}
		} else if len(defaultNeq) > 0 {
			caseState = st.constrain(nil, defaultNeq)
		}
		for _, e := range cc.List {
			in.collectDispatchFollowsExpr(e, st, out, seen)
		}
		in.collectDispatchFollowsBlock(&ast.BlockStmt{List: cc.Body}, caseState, out, seen)
	}
}

func (in *inspector) collectDispatchFollowsExpr(expr ast.Expr, st dispatchFollowState, out *[]dispatchFollow, seen map[string]bool) {
	if expr == nil {
		return
	}
	ast.Inspect(expr, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if ok {
			in.recordDispatchFollow(call, st, out, seen)
		}
		return true
	})
}

func (in *inspector) recordDispatchFollow(call *ast.CallExpr, st dispatchFollowState, out *[]dispatchFollow, seen map[string]bool) {
	if call == nil || !in.callPassesHTTPRequest(call) || isImpossibleMethods(st.live) {
		return
	}
	methods := st.incoming
	neq := st.incomingNeq
	for _, h := range in.resolveDispatchFollow(call) {
		if h.body == nil {
			continue
		}
		key := dispatchFollowKey(h.body.Pos(), methods, neq)
		if seen[key] {
			continue
		}
		seen[key] = true
		*out = append(*out, dispatchFollow{
			handler: h,
			methods: append([]string(nil), methods...),
			neq:     append([]string(nil), neq...),
		})
	}
}

func dispatchFollowKey(pos token.Pos, methods, neq []string) string {
	return strconv.Itoa(int(pos)) + "\x00" + strings.Join(methods, ",") + "\x00" + strings.Join(neq, ",")
}

func constrainDispatchArms(arms []dispatchArm, methods, neq []string) []dispatchArm {
	if len(methods) == 0 && len(neq) == 0 {
		return arms
	}
	out := make([]dispatchArm, 0, len(arms))
	for _, arm := range arms {
		a := arm
		if isImpossibleMethods(methods) {
			continue
		}
		if len(methods) > 0 {
			if len(a.methods) == 0 {
				a.methods = append([]string(nil), methods...)
			} else {
				merged := intersectMethods(a.methods, methods)
				if len(merged) == 0 || isImpossibleMethods(merged) {
					continue
				}
				a.methods = merged
			}
		}
		if len(neq) > 0 {
			a.neq = append(append([]string(nil), a.neq...), neq...)
		}
		out = append(out, a)
	}
	return out
}

func followConstraintsFromAlts(alts []condAlt) (methods, neq []string) {
	if len(alts) == 0 {
		return nil, nil
	}
	var (
		unionPos      []string
		hasPos        bool
		unionNeg      []string
		hasComplement bool
		anyImpossible bool
	)
	for _, a := range alts {
		pos, complement, unconstrained := altPermittedMethods(a)
		if unconstrained {
			return nil, nil
		}
		if isImpossibleMethods(pos) && !complement {
			anyImpossible = true
			continue
		}
		if complement {
			if !hasComplement {
				unionNeg = append([]string(nil), pos...)
				hasComplement = true
			} else {
				unionNeg = intersectMethods(unionNeg, pos)
			}
			continue
		}
		unionPos = sortMethods(append(unionPos, pos...))
		hasPos = true
	}
	switch {
	case hasPos && hasComplement:
		// Union of a positive set P and complement of C excludes only
		// methods in C that P does not allow.
		remaining := subtractMethods(unionNeg, unionPos)
		if len(remaining) == 0 {
			return append([]string(nil), standardHTTPMethods...), nil
		}
		return nil, remaining
	case hasComplement:
		if len(unionNeg) == 0 {
			// Tautology such as != GET || != POST: every method is permitted.
			return append([]string(nil), standardHTTPMethods...), nil
		}
		return nil, unionNeg
	case hasPos:
		return unionPos, nil
	}
	if anyImpossible {
		return impossibleMethodSet(), nil
	}
	return nil, nil
}

func altPermittedMethods(a condAlt) (methods []string, complement, unconstrained bool) {
	if len(a.methods) > 0 {
		got := subtractMethods(append([]string(nil), a.methods...), a.neq)
		if len(got) == 0 {
			return impossibleMethodSet(), false, false
		}
		return got, false, false
	}
	if len(a.neq) > 0 {
		return append([]string(nil), a.neq...), true, false
	}
	return nil, false, true
}

func invertFollowConstraints(methods, neq []string) (invMethods, invNeq []string) {
	if isImpossibleMethods(methods) {
		return nil, nil
	}
	if len(methods) > 0 && len(neq) == 0 {
		return nil, append([]string(nil), methods...)
	}
	if len(methods) == 0 && len(neq) > 0 {
		return append([]string(nil), neq...), nil
	}
	return nil, nil
}

func (in *inspector) isPureMethodCond(expr ast.Expr) bool {
	if expr == nil {
		return false
	}
	expr = unparen(expr)
	switch e := expr.(type) {
	case *ast.BinaryExpr:
		switch {
		case e.Op == token.LAND || e.Op == token.LOR:
			return in.isPureMethodCond(e.X) && in.isPureMethodCond(e.Y)
		case e.Op == token.EQL || e.Op == token.NEQ:
			_, _, ok := in.methodEquality(e)
			return ok
		}
	case *ast.UnaryExpr:
		if e.Op == token.NOT {
			return in.isPureMethodCond(e.X)
		}
	}
	return false
}

func (in *inspector) methodSwitchListedMethods(s *ast.SwitchStmt) ([]string, bool) {
	if s == nil || s.Body == nil {
		return nil, false
	}
	var listed []string
	hasCase := false
	for _, stmt := range s.Body.List {
		cc, ok := stmt.(*ast.CaseClause)
		if !ok || cc.List == nil {
			continue
		}
		ms := in.caseMethods(cc)
		if len(ms) == 0 {
			return nil, false
		}
		listed = append(listed, ms...)
		hasCase = true
	}
	if !hasCase {
		return nil, false
	}
	return sortMethods(listed), true
}

func concatNeq(a, b []string) []string {
	if len(a) == 0 && len(b) == 0 {
		return nil
	}
	if len(b) == 0 {
		return append([]string(nil), a...)
	}
	if len(a) == 0 {
		return append([]string(nil), b...)
	}
	return sortMethods(append(append([]string(nil), a...), b...))
}

func (in *inspector) callPassesHTTPRequest(call *ast.CallExpr) bool {
	if call == nil {
		return false
	}
	for _, a := range call.Args {
		if in.isTrackedRequest(a) || in.isHTTPRequestValue(a) {
			return true
		}
	}
	return false
}

func (in *inspector) isHTTPRequestValue(expr ast.Expr) bool {
	if expr == nil || in.pkg == nil || in.pkg.TypesInfo == nil {
		return false
	}
	tv, ok := in.pkg.TypesInfo.Types[expr]
	if !ok {
		return false
	}
	return isHTTPRequestType(tv.Type)
}

func (in *inspector) resolveDispatchFollow(call *ast.CallExpr) []resolvedHandler {
	if call == nil {
		return nil
	}
	// factory(inner)(w, r, …) is a leaf handler invocation, not a dispatcher.
	if _, ok := unparen(call.Fun).(*ast.CallExpr); ok {
		return nil
	}
	sc := in.p.resolveCall(in.pkg, call)
	if in.skipDispatchFollow(sc) {
		return nil
	}
	var targets []resolvedHandler
	if obj := in.p.objectOf(in.pkg, call.Fun); obj != nil {
		if fn, ok := obj.(*types.Func); ok {
			if pkg2, decl := in.p.findFuncDecl(fn); decl != nil && decl.Body != nil && in.p.isExtractedPkg(pkg2) {
				targets = append(targets, resolvedHandler{
					pkg:  pkg2,
					file: in.p.fileContaining(pkg2, decl.Pos()),
					body: decl.Body,
					fn:   decl,
					name: decl.Name.Name,
				})
			}
		}
	}
	if len(targets) == 0 {
		for _, h := range in.p.resolveHandler(in.pkg, call.Fun, in.depth+1) {
			if h.body == nil || !in.p.isExtractedPkg(h.pkg) {
				continue
			}
			targets = append(targets, h)
		}
	}
	return targets
}

func (in *inspector) skipDispatchFollow(sc staticCall) bool {
	switch sc.PkgPath {
	case pkgNetHTTP, pkgNetURL, pkgEncodingJSON, pkgEncodingXML, pkgFmt, pkgIO, pkgGin, pkgGorillaMux, pkgHttpRouter, pkgStrings, pkgRegexp:
		return true
	}
	return isChiPkgPath(sc.PkgPath)
}

func (p *Program) isExtractedPkg(pkg *packages.Package) bool {
	if pkg == nil {
		return false
	}
	return !p.skipped[pkg]
}

// unwrapHandlerFactories walks factory(inner) / factory(factory(inner)) chains
// and returns the innermost user handler(s).
func (p *Program) unwrapHandlerFactories(pkg *packages.Package, expr ast.Expr, depth int) []resolvedHandler {
	if expr == nil || depth > maxHandlerDepth {
		return nil
	}
	expr = unparen(expr)
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return p.resolveHandler(pkg, expr, depth)
	}
	var out []resolvedHandler
	seen := map[token.Pos]bool{}
	add := func(hs []resolvedHandler) {
		for _, h := range hs {
			if h.body == nil || seen[h.body.Pos()] {
				continue
			}
			seen[h.body.Pos()] = true
			out = append(out, h)
		}
	}
	for i, a := range call.Args {
		if !p.shouldFollowHandlerArg(pkg, call, i) {
			continue
		}
		add(p.unwrapHandlerFactories(pkg, a, depth+1))
	}
	if len(out) > 0 {
		return out
	}
	return p.resolveHandler(pkg, expr, depth)
}

func (in *inspector) collectDispatch(stmts []ast.Stmt) dispatchResult {
	return in.collectDispatchStmts(stmts, nil)
}

func (in *inspector) collectDispatchStmts(stmts []ast.Stmt, inherited []string) dispatchResult {
	if isImpossibleMethods(inherited) {
		return dispatchResult{}
	}
	var res dispatchResult
	var prelude []ast.Stmt
	var continuation []ast.Stmt
	found := false
	for i, stmt := range stmts {
		if found {
			if s, ok := stmt.(*ast.IfStmt); ok {
				if neq, ok := in.singlePathNeqIf(s); ok {
					// Continuation before this guard ran on every path.
					// Apply it to the fallback before the returning body so
					// stmtsDefinitelyReturn cannot drop it.
					if !stmtsDefinitelyReturn(res.fallback) {
						res.fallback = concatStmts(res.fallback, continuation)
					}
					res.fallback = append(res.fallback, elseStmts(s.Body)...)
					// Same for the matching path: continuation ran before
					// post-guard statements, which may themselves return.
					if !isImpossibleMethods(inherited) {
						res.arms = append(res.arms, dispatchArm{
							path:    neq,
							methods: append([]string(nil), inherited...),
							stmts:   concatStmts(continuation, stmts[i+1:]),
							pos:     s.Pos(),
							gotCont: true,
						})
					}
					finishDispatchResult(&res, prelude, continuation)
					return res
				}
			}
			if arms, fb, ok := in.dispatchFromStmt(stmt, inherited); ok {
				res.arms = append(res.arms, arms...)
				res.fallback = append(res.fallback, fb...)
				continue
			}
			continuation = append(continuation, stmt)
			continue
		}
		switch s := stmt.(type) {
		case *ast.AssignStmt:
			in.recordAssign(s)
		case *ast.DeclStmt:
			in.walkDeclStmt(s)
		}
		if arms, fb, ok := in.dispatchFromStmt(stmt, inherited); ok {
			found = true
			res.arms = append(res.arms, arms...)
			res.fallback = append(res.fallback, fb...)
			continue
		}
		prelude = append(prelude, stmt)
	}
	finishDispatchResult(&res, prelude, continuation)
	return res
}

func finishDispatchResult(res *dispatchResult, prelude, continuation []ast.Stmt) {
	if res == nil {
		return
	}
	for i := range res.arms {
		stmts := res.arms[i].stmts
		if !res.arms[i].gotCont && !stmtsDefinitelyReturn(stmts) {
			stmts = concatStmts(stmts, continuation)
		}
		res.arms[i].stmts = concatStmts(prelude, stmts)
	}
	fb := res.fallback
	if !stmtsDefinitelyReturn(fb) {
		fb = concatStmts(fb, continuation)
	}
	res.fallback = concatStmts(prelude, fb)
}

func concatStmts(a, b []ast.Stmt) []ast.Stmt {
	if len(a) == 0 {
		return append([]ast.Stmt(nil), b...)
	}
	if len(b) == 0 {
		return append([]ast.Stmt(nil), a...)
	}
	out := make([]ast.Stmt, 0, len(a)+len(b))
	out = append(out, a...)
	out = append(out, b...)
	return out
}

func stmtsDefinitelyReturn(stmts []ast.Stmt) bool {
	for _, stmt := range stmts {
		if stmtDefinitelyReturns(stmt) {
			return true
		}
	}
	return false
}

func stmtDefinitelyReturns(stmt ast.Stmt) bool {
	switch s := stmt.(type) {
	case *ast.ReturnStmt:
		return true
	case *ast.BlockStmt:
		return stmtsDefinitelyReturn(s.List)
	case *ast.IfStmt:
		if s == nil || s.Else == nil {
			return false
		}
		return stmtsDefinitelyReturn(s.Body.List) && stmtDefinitelyReturns(s.Else)
	case *ast.SwitchStmt:
		return switchDefinitelyReturns(s)
	case *ast.TypeSwitchStmt:
		return typeSwitchDefinitelyReturns(s)
	}
	return false
}

func switchDefinitelyReturns(s *ast.SwitchStmt) bool {
	if s == nil || s.Body == nil {
		return false
	}
	hasDefault := false
	for _, stmt := range s.Body.List {
		cc, ok := stmt.(*ast.CaseClause)
		if !ok {
			continue
		}
		if cc.List == nil {
			hasDefault = true
		}
		if !stmtsDefinitelyReturn(cc.Body) {
			return false
		}
	}
	return hasDefault
}

func typeSwitchDefinitelyReturns(s *ast.TypeSwitchStmt) bool {
	if s == nil || s.Body == nil {
		return false
	}
	hasDefault := false
	for _, stmt := range s.Body.List {
		cc, ok := stmt.(*ast.CaseClause)
		if !ok {
			continue
		}
		if cc.List == nil {
			hasDefault = true
		}
		if !stmtsDefinitelyReturn(cc.Body) {
			return false
		}
	}
	return hasDefault
}

func (in *inspector) dispatchFromStmt(stmt ast.Stmt, inherited []string) ([]dispatchArm, []ast.Stmt, bool) {
	switch s := stmt.(type) {
	case *ast.IfStmt:
		return in.dispatchFromIf(s, inherited)
	case *ast.SwitchStmt:
		return in.dispatchFromSwitch(s, inherited)
	case *ast.BlockStmt:
		got := in.collectDispatchStmts(s.List, inherited)
		if len(got.arms) == 0 {
			return nil, nil, false
		}
		return got.arms, got.fallback, true
	}
	return nil, nil, false
}

func (in *inspector) dispatchFromIf(s *ast.IfStmt, inherited []string) ([]dispatchArm, []ast.Stmt, bool) {
	if s == nil {
		return nil, nil, false
	}
	if s.Init != nil {
		in.walkStmt(s.Init)
	}
	alts := in.parseCond(s.Cond)
	pathAlts := filterPathAlts(alts)
	if hasUnconvertedRegex(alts) && len(pathAlts) == 0 {
		methods := mergeMethodLists(methodsFromAlts(alts), inherited)
		var nested []dispatchArm
		var bodyFb []ast.Stmt
		if s.Body != nil {
			got := in.collectDispatchStmts(s.Body.List, methods)
			nested, bodyFb = got.arms, got.fallback
		}
		elseArms, fb := in.dispatchFromElse(s.Else, inherited)
		arms := append(nested, elseArms...)
		if len(arms) == 0 && len(bodyFb) > 0 && !isImpossibleMethods(methods) {
			// No nested dispatch: keep the body as a catch-all so a
			// fallback-only result is not dropped by collectDispatchDeep.
			return []dispatchArm{{
				methods: append([]string(nil), methods...),
				stmts:   s.Body.List,
				pos:     s.Pos(),
			}}, fb, true
		}
		if len(arms) == 0 && len(bodyFb)+len(fb) == 0 {
			return nil, nil, false
		}
		return arms, append(bodyFb, fb...), true
	}
	if len(pathAlts) > 0 {
		extraMethods := methodsFromMethodOnlyAlts(alts)
		arms := pathDispatchArms(s, pathAlts, extraMethods, inherited)
		elseArms, fb := in.dispatchFromElse(s.Else, inherited)
		if len(arms)+len(elseArms) == 0 {
			return nil, nil, false
		}
		return append(arms, elseArms...), fb, true
	}
	if neq, ok := singlePathNeq(alts); ok {
		elseArms, elseFb := in.dispatchFromElse(s.Else, inherited)
		if s.Else != nil && len(elseArms) == 0 && len(elseFb) > 0 && !isImpossibleMethods(inherited) {
			elseArms = []dispatchArm{{
				path:    neq,
				methods: append([]string(nil), inherited...),
				stmts:   elseFb,
				pos:     s.Pos(),
			}}
			elseFb = elseStmts(s.Body)
		}
		if len(elseArms) > 0 {
			return elseArms, elseFb, true
		}
		return nil, nil, false
	}

	methods := mergeMethodLists(methodsFromAlts(alts), inherited)
	nested, fb, ok := in.collectDispatchFromBody(s.Body, methods)
	elseArms, elseFb := in.dispatchFromElse(s.Else, inherited)
	if !ok && len(elseArms) == 0 {
		return nil, nil, false
	}
	if !ok && len(methods) > 0 && !isImpossibleMethods(methods) {
		nested = []dispatchArm{{
			methods: append([]string(nil), methods...),
			stmts:   s.Body.List,
			pos:     s.Pos(),
		}}
	}
	return append(nested, elseArms...), append(fb, elseFb...), true
}

func pathDispatchArms(s *ast.IfStmt, pathAlts []condAlt, extraMethods, inherited []string) []dispatchArm {
	var arms []dispatchArm
	extra := extraMethods
	if len(extra) > 0 {
		extra = mergeMethodLists(extra, inherited)
	}
	hasExtra := len(extra) > 0 && !isImpossibleMethods(extra)
	seenExtra := map[string]bool{}
	for _, alt := range pathAlts {
		path := dispatchPath(alt)
		if path == "" {
			continue
		}
		pathMethods := mergeMethodLists(alt.methods, inherited)
		if hasExtra && !seenExtra[path] {
			// Method-only disjuncts are a separate arm so their methods are
			// combined after default-method resolution. Do not carry this
			// path disjunct's exclusions onto that union. Keep this arm even
			// when the path-specific methods are impossible.
			seenExtra[path] = true
			arms = append(arms, dispatchArm{
				path:    path,
				methods: extra,
				stmts:   s.Body.List,
				pos:     s.Pos(),
			})
		}
		if isImpossibleMethods(pathMethods) {
			continue
		}
		arms = append(arms, dispatchArm{
			path:    path,
			methods: pathMethods,
			neq:     append([]string(nil), alt.neq...),
			stmts:   s.Body.List,
			pos:     s.Pos(),
		})
	}
	return arms
}

func (in *inspector) collectDispatchFromBody(body *ast.BlockStmt, inherited []string) ([]dispatchArm, []ast.Stmt, bool) {
	if body == nil {
		return nil, nil, false
	}
	got := in.collectDispatchStmts(body.List, inherited)
	if len(got.arms) == 0 {
		return nil, nil, false
	}
	return got.arms, got.fallback, true
}

func (in *inspector) dispatchFromElse(elseStmt ast.Stmt, inherited []string) ([]dispatchArm, []ast.Stmt) {
	if elseStmt == nil {
		return nil, nil
	}
	switch s := elseStmt.(type) {
	case *ast.IfStmt:
		arms, fb, ok := in.dispatchFromIf(s, inherited)
		if ok {
			return arms, fb
		}
		// Regex / unrecognized conditions: skip this arm and keep walking
		// the else-if chain so it cannot pollute the catch-all fallback.
		return in.dispatchFromElse(s.Else, inherited)
	case *ast.BlockStmt:
		got := in.collectDispatchStmts(s.List, inherited)
		if len(got.arms) > 0 {
			return got.arms, got.fallback
		}
		return nil, s.List
	default:
		arms, fb, ok := in.dispatchFromStmt(s, inherited)
		if ok {
			return arms, fb
		}
		return nil, []ast.Stmt{s}
	}
}

func (in *inspector) dispatchFromSwitch(s *ast.SwitchStmt, inherited []string) ([]dispatchArm, []ast.Stmt, bool) {
	if s == nil || s.Body == nil {
		return nil, nil, false
	}
	if s.Init != nil {
		in.walkStmt(s.Init)
	}
	if in.isPathSwitch(s) {
		var arms []dispatchArm
		var fb []ast.Stmt
		for _, stmt := range s.Body.List {
			cc, ok := stmt.(*ast.CaseClause)
			if !ok {
				continue
			}
			if cc.List == nil {
				fb = cc.Body
				continue
			}
			for _, e := range cc.List {
				path, ok := in.p.stringValue(in.pkg, e)
				if !ok || path == "" || !strings.HasPrefix(path, "/") {
					continue
				}
				if isImpossibleMethods(inherited) {
					continue
				}
				arms = append(arms, dispatchArm{
					path:    path,
					methods: append([]string(nil), inherited...),
					stmts:   cc.Body,
					pos:     cc.Pos(),
				})
			}
		}
		return arms, fb, len(arms) > 0
	}
	if in.isMethodSwitch(s) {
		var arms []dispatchArm
		var methodArms []dispatchArm
		var fb []ast.Stmt
		found := false
		for _, stmt := range s.Body.List {
			cc, ok := stmt.(*ast.CaseClause)
			if !ok {
				continue
			}
			if cc.List == nil {
				nested, nfb, ok := in.collectDispatchFromBody(&ast.BlockStmt{List: cc.Body}, inherited)
				if ok {
					arms = append(arms, nested...)
					fb = append(fb, nfb...)
					found = true
				} else {
					fb = append(fb, cc.Body...)
				}
				continue
			}
			methods := in.caseMethods(cc)
			if len(methods) == 0 {
				methods = inherited
			}
			nested, nfb, ok := in.collectDispatchFromBody(&ast.BlockStmt{List: cc.Body}, methods)
			if ok {
				arms = append(arms, nested...)
				fb = append(fb, nfb...)
				found = true
				continue
			}
			if len(methods) > 0 && !isImpossibleMethods(methods) {
				methodArms = append(methodArms, dispatchArm{
					methods: append([]string(nil), methods...),
					stmts:   cc.Body,
					pos:     cc.Pos(),
				})
			}
		}
		if found {
			arms = append(arms, methodArms...)
		}
		return arms, fb, found
	}
	if s.Tag == nil {
		var arms []dispatchArm
		var fb []ast.Stmt
		for _, stmt := range s.Body.List {
			cc, ok := stmt.(*ast.CaseClause)
			if !ok {
				continue
			}
			if cc.List == nil {
				fb = cc.Body
				continue
			}
			for _, e := range cc.List {
				for _, alt := range filterPathAlts(in.parseCond(e)) {
					path := dispatchPath(alt)
					if path == "" {
						continue
					}
					methods := mergeMethodLists(alt.methods, inherited)
					if isImpossibleMethods(methods) {
						continue
					}
					arms = append(arms, dispatchArm{
						path:    path,
						methods: methods,
						neq:     append([]string(nil), alt.neq...),
						stmts:   cc.Body,
						pos:     cc.Pos(),
					})
				}
			}
		}
		return arms, fb, len(arms) > 0
	}
	return nil, nil, false
}

func (in *inspector) isPathSwitch(s *ast.SwitchStmt) bool {
	if s == nil {
		return false
	}
	if in.isRequestPath(s.Tag) {
		return true
	}
	if s.Init == nil || s.Tag == nil {
		return false
	}
	as, ok := s.Init.(*ast.AssignStmt)
	if !ok {
		return false
	}
	tagName := identName(s.Tag)
	if tagName == "" {
		return false
	}
	for i, lhs := range as.Lhs {
		if identName(lhs) != tagName {
			continue
		}
		var rhs ast.Expr
		if len(as.Rhs) == 1 {
			rhs = as.Rhs[0]
		} else if i < len(as.Rhs) {
			rhs = as.Rhs[i]
		} else {
			continue
		}
		if in.isRequestPath(rhs) {
			return true
		}
	}
	return false
}

func (in *inspector) caseMethods(cc *ast.CaseClause) []string {
	if cc == nil {
		return nil
	}
	var methods []string
	for _, e := range cc.List {
		if m, ok := in.p.methodValue(in.pkg, e); ok && isHTTPMethod(m) {
			methods = append(methods, m)
			continue
		}
		if m, eq, ok := in.methodEquality(e); ok && eq {
			methods = append(methods, m)
		}
	}
	return sortMethods(methods)
}

func (in *inspector) singlePathNeqIf(s *ast.IfStmt) (string, bool) {
	if s == nil || s.Else != nil {
		return "", false
	}
	return singlePathNeq(in.parseCond(s.Cond))
}

type condAlt struct {
	methods   []string
	neq       []string
	pathEq    string
	pathNeq   string
	prefix    string
	regexFail bool
	fromRegex bool
}

func (in *inspector) parseCond(expr ast.Expr) []condAlt {
	if expr == nil {
		return []condAlt{{}}
	}
	expr = unparen(expr)
	switch e := expr.(type) {
	case *ast.BinaryExpr:
		switch {
		case e.Op == token.LAND:
			return in.condAnd(in.parseCond(e.X), in.parseCond(e.Y), e)
		case e.Op == token.LOR:
			return append(in.parseCond(e.X), in.parseCond(e.Y)...)
		case e.Op == token.EQL || e.Op == token.NEQ:
			if m, eq, ok := in.methodEquality(e); ok {
				if eq {
					return []condAlt{{methods: []string{m}}}
				}
				return []condAlt{{neq: []string{m}}}
			}
			if path, eq, ok := in.pathEquality(e); ok {
				if eq {
					return []condAlt{{pathEq: path}}
				}
				return []condAlt{{pathNeq: path}}
			}
		}
	case *ast.UnaryExpr:
		if e.Op == token.NOT {
			inner := in.parseCond(e.X)
			if regexMultiPath(inner) {
				in.warnRegexDispatch(e, "negated regex expands to several paths")
				return []condAlt{{regexFail: true}}
			}
			if regexNegationUnsupported(inner) {
				in.warnRegexDispatch(e, "could not negate compound regex condition")
				return []condAlt{{regexFail: true}}
			}
			return condNegate(inner)
		}
	case *ast.CallExpr:
		if pfx, ok := in.pathHasPrefix(e); ok {
			return []condAlt{{prefix: pfx}}
		}
		if res := in.pathMatchString(e); res.found {
			if !res.ok {
				in.warnRegexDispatch(e, res.reason)
				return []condAlt{{regexFail: true}}
			}
			if res.warn != "" {
				in.warnRegexDispatch(e, res.warn)
			}
			out := make([]condAlt, 0, len(res.paths))
			for _, path := range res.paths {
				if path == "" {
					continue
				}
				out = append(out, condAlt{pathEq: path, fromRegex: true})
			}
			if len(out) == 0 {
				in.warnRegexDispatch(e, "unsupported regex")
				return []condAlt{{regexFail: true}}
			}
			return out
		}
	}
	return []condAlt{{}}
}

func (in *inspector) pathEquality(expr ast.Expr) (path string, eq bool, ok bool) {
	bin, isBin := unparen(expr).(*ast.BinaryExpr)
	if !isBin || (bin.Op != token.EQL && bin.Op != token.NEQ) {
		return "", false, false
	}
	var val ast.Expr
	switch {
	case in.isRequestPath(bin.X):
		val = bin.Y
	case in.isRequestPath(bin.Y):
		val = bin.X
	default:
		return "", false, false
	}
	s, sok := in.p.stringValue(in.pkg, val)
	if !sok || s == "" || !strings.HasPrefix(s, "/") {
		return "", false, false
	}
	return s, bin.Op == token.EQL, true
}

func (in *inspector) pathHasPrefix(expr ast.Expr) (string, bool) {
	call, ok := unparen(expr).(*ast.CallExpr)
	if !ok || len(call.Args) < 2 {
		return "", false
	}
	sc := in.p.resolveCall(in.pkg, call)
	if sc.Name != "HasPrefix" {
		return "", false
	}
	if sc.PkgPath != pkgStrings && sc.PkgPath != "" {
		return "", false
	}
	if sc.PkgPath == "" && !in.p.callIs(in.pkg, call, sc, pkgStrings, "HasPrefix") {
		return "", false
	}
	if !in.isRequestPath(call.Args[0]) {
		return "", false
	}
	s, ok := in.p.stringValue(in.pkg, call.Args[1])
	if !ok || s == "" || !strings.HasPrefix(s, "/") {
		return "", false
	}
	return s, true
}

func (in *inspector) condAnd(a, b []condAlt, expr ast.Expr) []condAlt {
	if len(a) == 0 {
		return a
	}
	if len(b) == 0 {
		return b
	}
	out := make([]condAlt, 0, len(a)*len(b))
	for _, x := range a {
		for _, y := range b {
			m, ok, warn := mergeAlt(x, y)
			if warn != "" {
				in.warnRegexDispatch(expr, warn)
			}
			if ok {
				out = append(out, m)
			}
		}
	}
	return out
}

func mergeAlt(a, b condAlt) (condAlt, bool, string) {
	out := a
	if len(a.methods) > 0 && len(b.methods) > 0 {
		out.methods = intersectMethods(a.methods, b.methods)
		if len(out.methods) == 0 || isImpossibleMethods(out.methods) {
			out.methods = impossibleMethodSet()
		}
	} else if len(b.methods) > 0 {
		out.methods = append([]string(nil), b.methods...)
	}
	out.neq = append(append([]string(nil), a.neq...), b.neq...)
	fromRegex := a.fromRegex || b.fromRegex
	if a.pathEq != "" && b.pathEq != "" && a.pathEq != b.pathEq {
		kept, warn, ok, unconverted := intersectPathEq(a, b)
		if unconverted {
			out.pathEq = ""
			out.fromRegex = true
			out.regexFail = true
			if a.prefix != "" && b.prefix != "" && a.prefix != b.prefix {
				return condAlt{}, false, warn
			}
			if b.prefix != "" {
				out.prefix = b.prefix
			}
			return out, true, warn
		}
		if !ok {
			return condAlt{}, false, warn
		}
		out.pathEq = kept
		fromRegex = false
	} else if b.pathEq != "" {
		out.pathEq = b.pathEq
	}
	if a.pathNeq != "" && b.pathNeq != "" && a.pathNeq != b.pathNeq {
		out.pathNeq = a.pathNeq
	} else if b.pathNeq != "" {
		out.pathNeq = b.pathNeq
	}
	if a.prefix != "" && b.prefix != "" && a.prefix != b.prefix {
		return condAlt{}, false, ""
	}
	if b.prefix != "" {
		out.prefix = b.prefix
	}
	out.regexFail = a.regexFail || b.regexFail
	out.fromRegex = fromRegex
	if out.prefix != "" && out.pathEq != "" {
		kept, warn, ok := intersectPrefixAndPathEq(out.prefix, out.pathEq)
		if !ok {
			return condAlt{}, false, warn
		}
		if warn == "" {
			out.pathEq = kept
			out.prefix = ""
		}
		return out, true, warn
	}
	return out, true, ""
}

func intersectPathEq(a, b condAlt) (kept string, warn string, ok bool, unconverted bool) {
	aTmpl := isPathTemplate(a.pathEq)
	bTmpl := isPathTemplate(b.pathEq)
	switch {
	case aTmpl && bTmpl:
		return "", "could not represent regex conjunction", false, true
	case aTmpl && !bTmpl:
		matches, known := gorillaTemplateMatchesPath(a.pathEq, b.pathEq)
		if !known {
			return b.pathEq, "", true, false
		}
		if matches {
			return b.pathEq, "", true, false
		}
		return "", "unsatisfiable path and regex conjunction", false, false
	case !aTmpl && bTmpl:
		matches, known := gorillaTemplateMatchesPath(b.pathEq, a.pathEq)
		if !known {
			return a.pathEq, "", true, false
		}
		if matches {
			return a.pathEq, "", true, false
		}
		return "", "unsatisfiable path and regex conjunction", false, false
	default:
		return "", "", false, false
	}
}

func isPathTemplate(path string) bool {
	return strings.Contains(path, "{")
}

func intersectPrefixAndPathEq(prefix, pathEq string) (path string, warn string, ok bool) {
	if prefix == "" {
		return pathEq, "", true
	}
	if pathEq == "" {
		return prefixToOpenAPI(prefix), "", true
	}
	if !isPathTemplate(pathEq) {
		if strings.HasPrefix(pathEq, prefix) {
			return pathEq, "", true
		}
		return "", "unsatisfiable path and prefix conjunction", false
	}
	narrowed, status := specializeTemplateWithPrefix(pathEq, prefix)
	switch status {
	case specPrefixUnsat:
		return "", "unsatisfiable path and prefix conjunction", false
	case specPrefixBroader:
		return pathEq, "route is broader than the prefix guard", true
	case specPrefixOK:
		if narrowed == "" {
			return pathEq, "", true
		}
		return narrowed, "", true
	default:
		return pathEq, "", true
	}
}

type specPrefixStatus int

const (
	specPrefixOK specPrefixStatus = iota
	specPrefixUnsat
	specPrefixBroader
)

func specializeTemplateWithPrefix(tmpl, prefix string) (string, specPrefixStatus) {
	if tmpl == "" || prefix == "" {
		return tmpl, specPrefixOK
	}
	var b strings.Builder
	ti, pi := 0, 0
	for ti < len(tmpl) && pi < len(prefix) {
		if tmpl[ti] == '{' {
			end := scanParamEnd(tmpl, ti)
			if end < 0 {
				return "", specPrefixBroader
			}
			_, pat := splitWildcardRaw(tmpl[ti+1 : end])
			if paramMatchesAcrossSlashes(pat) {
				if end+1 != len(tmpl) {
					return "", specPrefixBroader
				}
				// Restricted slash-spanning patterns (a.+, a.b.*, …)
				// cannot be specialised by prepending the remaining
				// prefix: the leftover suffix may fail the original
				// pattern, and the specialised template may advertise
				// suffixes the original rejects.
				if !coversTrailingPathSegments(pat) {
					return "", specPrefixBroader
				}
				rest := prefix[pi:]
				if rest == "" {
					b.WriteString(tmpl[ti:])
					return b.String(), specPrefixOK
				}
				if strings.HasSuffix(prefix, "/") {
					name, _ := splitWildcardRaw(tmpl[ti+1 : end])
					if name == "" {
						return "", specPrefixBroader
					}
					// Non-empty remaining prefix already satisfies a
					// .+ tail, so the leftover suffix may be empty.
					b.WriteString(rest)
					b.WriteByte('{')
					b.WriteString(name)
					b.WriteByte(':')
					b.WriteString(relaxPlusTailAfterPrefix(pat))
					b.WriteByte('}')
					return b.String(), specPrefixOK
				}
				return "", specPrefixBroader
			}
			if strings.Contains(pat, "/") {
				return "", specPrefixBroader
			}
			if prefix[pi] == '/' {
				return "", specPrefixUnsat
			}
			start := pi
			for pi < len(prefix) && prefix[pi] != '/' {
				pi++
			}
			seg := prefix[start:pi]
			if pi >= len(prefix) {
				return "", specPrefixBroader
			}
			matches, known := gorillaSegmentMatchesKnown(pat, seg)
			if !known {
				return "", specPrefixBroader
			}
			if !matches {
				return "", specPrefixUnsat
			}
			b.WriteString(seg)
			ti = end + 1
			continue
		}
		if prefix[pi] != tmpl[ti] {
			return "", specPrefixUnsat
		}
		b.WriteByte(tmpl[ti])
		ti++
		pi++
	}
	if pi < len(prefix) {
		return "", specPrefixUnsat
	}
	b.WriteString(tmpl[ti:])
	return b.String(), specPrefixOK
}

func paramMatchesAcrossSlashes(pat string) bool {
	if coversTrailingPathSegments(pat) {
		return true
	}
	if pat == "" {
		return false
	}
	matches, known := patternCanMatchSlash(pat)
	if !known {
		// Unknown patterns are treated as slash-spanning so we keep
		// the original template instead of dropping reachable paths.
		return true
	}
	return matches
}

// relaxPlusTailAfterPrefix widens a .+ unrestricted tail to .* after a
// non-empty remaining prefix has already consumed at least one character.
func relaxPlusTailAfterPrefix(pat string) string {
	switch pat {
	case ".+":
		return ".*"
	case "(?:.)+":
		return "(?:.)*"
	default:
		return pat
	}
}

func gorillaTemplateMatchesPath(tmpl, lit string) (matches, known bool) {
	if tmpl == "" || lit == "" {
		return false, true
	}
	var b strings.Builder
	b.WriteByte('^')
	i := 0
	for i < len(tmpl) {
		if tmpl[i] == '{' {
			end := scanParamEnd(tmpl, i)
			if end < 0 {
				return false, true
			}
			_, pat := splitWildcardRaw(tmpl[i+1 : end])
			if pat == "" {
				pat = "[^/]+"
			}
			b.WriteString("(?:")
			b.WriteString(pat)
			b.WriteString(")")
			i = end + 1
			continue
		}
		if strings.ContainsRune(`\.+*?()|[]{}^$`, rune(tmpl[i])) {
			b.WriteByte('\\')
		}
		b.WriteByte(tmpl[i])
		i++
	}
	b.WriteByte('$')
	re, err := regexp.Compile(ecmaUnicodeEscapesToGo(b.String()))
	if err != nil {
		return false, false
	}
	return re.MatchString(lit), true
}

// ecmaUnicodeEscapesToGo rewrites ECMAScript \uXXXX escapes to Go \x{XXXX}.
// A backslash that is itself escaped is left unchanged.
func ecmaUnicodeEscapesToGo(s string) string {
	if !strings.Contains(s, `\u`) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s) + 8)
	for i := 0; i < len(s); {
		if s[i] != '\\' {
			b.WriteByte(s[i])
			i++
			continue
		}
		if i+1 < len(s) && s[i+1] == '\\' {
			b.WriteString(`\\`)
			i += 2
			continue
		}
		if i+5 < len(s) && s[i+1] == 'u' && isHex4(s[i+2:i+6]) {
			b.WriteString(`\x{`)
			b.WriteString(s[i+2 : i+6])
			b.WriteByte('}')
			i += 6
			continue
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

func isHex4(s string) bool {
	if len(s) != 4 {
		return false
	}
	for i := 0; i < 4; i++ {
		c := s[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') && (c < 'A' || c > 'F') {
			return false
		}
	}
	return true
}

func regexMultiPath(alts []condAlt) bool {
	if len(alts) <= 1 {
		return false
	}
	for _, a := range alts {
		if a.fromRegex && a.pathEq != "" {
			return true
		}
	}
	return false
}

func condNegate(alts []condAlt) []condAlt {
	if len(alts) != 1 {
		return []condAlt{{}}
	}
	a := alts[0]
	if isImpossibleMethods(a.methods) {
		return []condAlt{{}}
	}
	switch {
	case len(a.methods) == 1 && a.pathEq == "" && a.pathNeq == "" && a.prefix == "" && len(a.neq) == 0:
		return []condAlt{{neq: []string{a.methods[0]}}}
	case len(a.neq) == 1 && len(a.methods) == 0 && a.pathEq == "" && a.pathNeq == "" && a.prefix == "":
		return []condAlt{{methods: []string{a.neq[0]}}}
	case a.pathEq != "" && len(a.methods) == 0 && len(a.neq) == 0 && a.prefix == "" && a.pathNeq == "":
		return []condAlt{{pathNeq: a.pathEq}}
	case a.pathNeq != "" && len(a.methods) == 0 && len(a.neq) == 0 && a.prefix == "" && a.pathEq == "":
		return []condAlt{{pathEq: a.pathNeq}}
	default:
		return []condAlt{{}}
	}
}

func filterPathAlts(alts []condAlt) []condAlt {
	var out []condAlt
	for _, a := range alts {
		if a.pathEq != "" || a.prefix != "" {
			out = append(out, a)
		}
	}
	return out
}

func dispatchPath(alt condAlt) string {
	if alt.pathEq != "" {
		if alt.prefix != "" {
			path, _, ok := intersectPrefixAndPathEq(alt.prefix, alt.pathEq)
			if !ok {
				return ""
			}
			return path
		}
		return alt.pathEq
	}
	if alt.prefix != "" {
		return prefixToOpenAPI(alt.prefix)
	}
	return ""
}

func regexNegationUnsupported(alts []condAlt) bool {
	hasRegex := false
	for _, a := range alts {
		if a.fromRegex {
			hasRegex = true
			break
		}
	}
	if !hasRegex {
		return false
	}
	if len(alts) != 1 {
		return true
	}
	a := alts[0]
	simplePath := a.pathEq != "" && len(a.methods) == 0 && len(a.neq) == 0 && a.prefix == "" && a.pathNeq == ""
	return !simplePath
}

func methodsFromMethodOnlyAlts(alts []condAlt) []string {
	var methods []string
	for _, a := range alts {
		if a.pathEq != "" || a.prefix != "" || a.pathNeq != "" || a.regexFail {
			continue
		}
		if len(a.methods) == 0 || isImpossibleMethods(a.methods) {
			continue
		}
		kept := subtractMethods(a.methods, a.neq)
		if len(kept) == 0 || isImpossibleMethods(kept) {
			continue
		}
		methods = append(methods, kept...)
	}
	return sortMethods(methods)
}

func methodsFromAlts(alts []condAlt) []string {
	if len(alts) == 0 {
		return nil
	}
	methods, neq := followConstraintsFromAlts(alts)
	if isImpossibleMethods(methods) {
		return methods
	}
	if len(neq) > 0 {
		base := methods
		if len(base) == 0 {
			base = append([]string(nil), standardHTTPMethods...)
		}
		out := subtractMethods(base, neq)
		if len(out) == 0 {
			return impossibleMethodSet()
		}
		return out
	}
	if len(methods) == 0 || isFullStandardMethodSet(methods) {
		return nil
	}
	return sortMethods(methods)
}

func isFullStandardMethodSet(methods []string) bool {
	if len(methods) != len(standardHTTPMethods) {
		return false
	}
	seen := map[string]bool{}
	for _, m := range methods {
		seen[m] = true
	}
	for _, m := range standardHTTPMethods {
		if !seen[m] {
			return false
		}
	}
	return true
}

func singlePathNeq(alts []condAlt) (string, bool) {
	if len(alts) != 1 {
		return "", false
	}
	a := alts[0]
	if a.pathNeq != "" && a.pathEq == "" && a.prefix == "" {
		return a.pathNeq, true
	}
	return "", false
}

// methodSetImpossible is a sentinel method list meaning no request method
// can satisfy the constraint. It is distinct from nil, which is unconstrained.
const methodSetImpossible = "\x00impossible"

func impossibleMethodSet() []string {
	return []string{methodSetImpossible}
}

func isImpossibleMethod(m string) bool {
	return m == methodSetImpossible
}

func isImpossibleMethods(methods []string) bool {
	for _, m := range methods {
		if isImpossibleMethod(m) {
			return true
		}
	}
	return false
}

func mergeMethodLists(a, b []string) []string {
	if isImpossibleMethods(a) || isImpossibleMethods(b) {
		return impossibleMethodSet()
	}
	if len(a) == 0 {
		return append([]string(nil), b...)
	}
	if len(b) == 0 {
		return append([]string(nil), a...)
	}
	out := intersectMethods(a, b)
	if len(out) == 0 || isImpossibleMethods(out) {
		return impossibleMethodSet()
	}
	return out
}

func intersectMethods(a, b []string) []string {
	if isImpossibleMethods(a) || isImpossibleMethods(b) {
		return impossibleMethodSet()
	}
	seen := map[string]bool{}
	for _, m := range b {
		seen[m] = true
	}
	var out []string
	for _, m := range a {
		if seen[m] {
			out = append(out, m)
		}
	}
	return sortMethods(out)
}

func subtractMethods(methods, neq []string) []string {
	if len(methods) == 0 || len(neq) == 0 {
		return methods
	}
	drop := map[string]bool{}
	for _, m := range neq {
		drop[m] = true
	}
	var out []string
	for _, m := range methods {
		if !drop[m] {
			out = append(out, m)
		}
	}
	return sortMethods(out)
}
