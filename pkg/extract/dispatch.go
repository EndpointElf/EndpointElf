package extract

import (
	"go/ast"
	"go/token"
	"go/types"
	"net/http"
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
	allowedMethods []string
	stripPrefix    string
	applyMW        func(handlerInfo) handlerInfo
}

func methodList(method string) []string {
	if method == "" {
		return nil
	}
	return []string{method}
}

func isCatchAllOrPrefix(path string) bool {
	if path == "" || path == "/" {
		return true
	}
	return strings.HasSuffix(path, "/")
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
	visited := make(map[string]bool)
	for _, h := range p.resolveHandler(pkg, handler, 0) {
		if h.body == nil {
			continue
		}
		got, found := p.collectDispatchDeep(h, schemas, visited, 0)
		if !found {
			continue
		}
		all.arms = append(all.arms, got.arms...)
		all.fallback = append(all.fallback, got.fallback...)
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
				routes[i] = mergeRoute(routes[i], r)
				continue
			}
			seen[key] = len(routes)
			routes = append(routes, r)
		}
	}
	for _, arm := range all.arms {
		add(p.routesFromDispatchArm(host, arm, schemas, opts))
	}
	if fb := p.fallbackDispatchRoutes(host, all.fallback, schemas, opts); len(fb) > 0 {
		add(fb)
	}
	return routes
}

func (p *Program) collectDispatchDeep(h resolvedHandler, schemas map[string]*Schema, visited map[string]bool, depth int) (dispatchResult, bool) {
	if h.body == nil || depth > maxHandlerDepth {
		return dispatchResult{}, false
	}
	key := h.pkg.PkgPath + ":" + h.name + ":" + strconv.Itoa(int(h.body.Pos()))
	if visited[key] {
		return dispatchResult{}, false
	}
	visited[key] = true

	in := p.newInspector(h, schemas, visited, depth, "")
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
	for _, callee := range in.dispatchFollowTargets(h.body) {
		nested, ok := p.collectDispatchDeep(callee, schemas, visited, depth+1)
		if !ok {
			continue
		}
		acc.arms = append(acc.arms, nested.arms...)
		acc.fallback = append(acc.fallback, nested.fallback...)
		if acc.host.body == nil {
			acc.host = nested.host
		}
		foundNested = true
	}
	if foundNested {
		return acc, true
	}
	return dispatchResult{}, false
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
			if len(methods) == 0 {
				return nil
			}
		}
	} else if len(methods) == 0 {
		if len(info.methods) > 0 {
			methods = append([]string(nil), info.methods...)
		} else {
			methods = []string{http.MethodGet}
			defaulted = true
		}
	}
	methods = subtractMethods(methods, arm.neq)
	if len(methods) == 0 {
		return nil
	}
	methods = sortMethods(methods)
	path := arm.path
	if path == "" {
		path = opts.registeredPath
	} else if opts.stripPrefix != "" {
		path = joinPaths(opts.stripPrefix, path)
	}
	path, pathParams := openAPIPath(path)
	src := p.position(arm.pos)
	if src.File == "" {
		src = opts.regSrc
	}

	apply := opts.applyMW
	if apply == nil {
		apply = func(info handlerInfo) handlerInfo { return info }
	}

	needSplit := len(info.methods) > 0
	var routes []Route
	for _, m := range methods {
		scoped := info
		if needSplit {
			scoped = finalizeHandlerInfo(p.inspectStmts(h, arm.stmts, schemas, m))
		}
		scoped = apply(scoped)
		routes = append(routes, Route{
			Method:          m,
			Path:            path,
			Summary:         opts.summary,
			Framework:       opts.framework,
			Params:          mergeParams(append([]Param(nil), pathParams...), scoped.params),
			RequestBody:     scoped.body,
			Responses:       append([]Response(nil), scoped.responses...),
			Source:          src,
			MethodDefaulted: defaulted,
		})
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
		apply = func(info handlerInfo) handlerInfo { return info }
	}
	needSplit := len(info.methods) > 0 && len(opts.allowedMethods) != 1
	var routes []Route
	for _, m := range methods {
		scoped := info
		if needSplit {
			scoped = finalizeHandlerInfo(p.inspectStmts(h, stmts, schemas, m))
		}
		scoped = apply(scoped)
		routes = append(routes, Route{
			Method:          m,
			Path:            path,
			Summary:         opts.summary,
			Framework:       opts.framework,
			Params:          mergeParams(append([]Param(nil), pathParams...), scoped.params),
			RequestBody:     scoped.body,
			Responses:       append([]Response(nil), scoped.responses...),
			Source:          opts.regSrc,
			MethodDefaulted: defaulted,
		})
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
	visited := map[string]bool{}
	key := h.pkg.PkgPath + ":" + h.name + ":" + strconv.Itoa(int(h.body.Pos()))
	visited[key] = true
	in := p.newInspector(h, schemas, visited, 0, filterMethod)
	in.seedIncomingRequest(h.fn)
	in.walkStmtList(stmts)
	info.params = in.params
	info.body = in.reqBody
	info.responses = in.responses
	info.methods = sortMethods(in.methods)
	info.unknownStatus = in.unknownStatus
	return info
}

func (in *inspector) dispatchFollowTargets(body *ast.BlockStmt) []resolvedHandler {
	if body == nil {
		return nil
	}
	var calls []*ast.CallExpr
	ast.Inspect(body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		if in.callPassesHTTPRequest(call) {
			calls = append(calls, call)
		}
		return true
	})
	var out []resolvedHandler
	seen := map[token.Pos]bool{}
	for _, call := range calls {
		for _, h := range in.resolveDispatchFollow(call) {
			if h.body == nil || seen[h.body.Pos()] {
				continue
			}
			seen[h.body.Pos()] = true
			out = append(out, h)
		}
	}
	return out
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
	case pkgNetHTTP, pkgNetURL, pkgEncodingJSON, pkgEncodingXML, pkgFmt, pkgIO, pkgGin, pkgGorillaMux, pkgHttpRouter, pkgStrings:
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
	for _, a := range call.Args {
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
	var res dispatchResult
	var prelude []ast.Stmt
	var continuation []ast.Stmt
	found := false
	for i, stmt := range stmts {
		if found {
			if s, ok := stmt.(*ast.IfStmt); ok {
				if neq, ok := in.singlePathNeqIf(s); ok {
					res.fallback = append(res.fallback, elseStmts(s.Body)...)
					res.arms = append(res.arms, dispatchArm{
						path:    neq,
						methods: append([]string(nil), inherited...),
						stmts:   append([]ast.Stmt(nil), stmts[i+1:]...),
						pos:     s.Pos(),
					})
					finishDispatchResult(&res, prelude, nil)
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
		if !stmtsDefinitelyReturn(stmts) {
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
	if len(pathAlts) > 0 {
		var arms []dispatchArm
		for _, alt := range pathAlts {
			path := dispatchPath(alt)
			if path == "" {
				continue
			}
			methods := mergeMethodLists(alt.methods, inherited)
			arms = append(arms, dispatchArm{
				path:    path,
				methods: methods,
				neq:     append([]string(nil), alt.neq...),
				stmts:   s.Body.List,
				pos:     s.Pos(),
			})
		}
		elseArms, fb := in.dispatchFromElse(s.Else, inherited)
		if len(arms)+len(elseArms) == 0 {
			return nil, nil, false
		}
		return append(arms, elseArms...), fb, true
	}
	if neq, ok := singlePathNeq(alts); ok {
		elseArms, elseFb := in.dispatchFromElse(s.Else, inherited)
		if s.Else != nil && len(elseArms) == 0 && len(elseFb) > 0 {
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

	methods := methodsFromAlts(alts)
	if len(methods) == 0 {
		methods = inherited
	}
	nested, fb, ok := in.collectDispatchFromBody(s.Body, methods)
	elseArms, elseFb := in.dispatchFromElse(s.Else, inherited)
	if !ok && len(elseArms) == 0 {
		return nil, nil, false
	}
	if !ok && len(methods) > 0 {
		nested = []dispatchArm{{
			methods: append([]string(nil), methods...),
			stmts:   s.Body.List,
			pos:     s.Pos(),
		}}
	}
	return append(nested, elseArms...), append(fb, elseFb...), true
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
			if len(methods) > 0 {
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
	methods []string
	neq     []string
	pathEq  string
	pathNeq string
	prefix  string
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
			return condAnd(in.parseCond(e.X), in.parseCond(e.Y))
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
			return condNegate(in.parseCond(e.X))
		}
	case *ast.CallExpr:
		if pfx, ok := in.pathHasPrefix(e); ok {
			return []condAlt{{prefix: pfx}}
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

func condAnd(a, b []condAlt) []condAlt {
	if len(a) == 0 {
		return b
	}
	if len(b) == 0 {
		return a
	}
	out := make([]condAlt, 0, len(a)*len(b))
	for _, x := range a {
		for _, y := range b {
			m, ok := mergeAlt(x, y)
			if ok {
				out = append(out, m)
			}
		}
	}
	return out
}

func mergeAlt(a, b condAlt) (condAlt, bool) {
	out := a
	if len(a.methods) > 0 && len(b.methods) > 0 {
		out.methods = intersectMethods(a.methods, b.methods)
		if len(out.methods) == 0 {
			return condAlt{}, false
		}
	} else if len(b.methods) > 0 {
		out.methods = append([]string(nil), b.methods...)
	}
	out.neq = append(append([]string(nil), a.neq...), b.neq...)
	if a.pathEq != "" && b.pathEq != "" && a.pathEq != b.pathEq {
		return condAlt{}, false
	}
	if b.pathEq != "" {
		out.pathEq = b.pathEq
	}
	if a.pathNeq != "" && b.pathNeq != "" && a.pathNeq != b.pathNeq {
		out.pathNeq = a.pathNeq
	} else if b.pathNeq != "" {
		out.pathNeq = b.pathNeq
	}
	if a.prefix != "" && b.prefix != "" && a.prefix != b.prefix {
		return condAlt{}, false
	}
	if b.prefix != "" {
		out.prefix = b.prefix
	}
	return out, true
}

func condNegate(alts []condAlt) []condAlt {
	if len(alts) != 1 {
		return []condAlt{{}}
	}
	a := alts[0]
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
		return alt.pathEq
	}
	if alt.prefix != "" {
		return prefixToOpenAPI(alt.prefix)
	}
	return ""
}

func methodsFromAlts(alts []condAlt) []string {
	var methods []string
	for _, a := range alts {
		methods = append(methods, a.methods...)
	}
	return sortMethods(methods)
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

func mergeMethodLists(a, b []string) []string {
	if len(a) == 0 {
		return append([]string(nil), b...)
	}
	if len(b) == 0 {
		return append([]string(nil), a...)
	}
	return intersectMethods(a, b)
}

func intersectMethods(a, b []string) []string {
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
