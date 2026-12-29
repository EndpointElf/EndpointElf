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

const (
	schemeBearerAuth = "bearerAuth"
	schemeBasicAuth  = "basicAuth"
	schemeAPIKeyAuth = "apiKeyAuth"
	schemeAPIKey     = "apiKey"
	schemeXAuthToken = "xAuthToken"
)

// authObs records auth-scheme signals observed while walking a handler or
// middleware body. Header names themselves come from params; this tracks
// Bearer/Basic prefix checks and r.BasicAuth().
type authObs struct {
	bearerPrefix bool
	basicPrefix  bool
	basicAuth    bool
}

func (a *authObs) merge(b authObs) {
	a.bearerPrefix = a.bearerPrefix || b.bearerPrefix
	a.basicPrefix = a.basicPrefix || b.basicPrefix
	a.basicAuth = a.basicAuth || b.basicAuth
}

func (info *handlerInfo) mergeSecurityProvenance(src handlerInfo) {
	if info == nil {
		return
	}
	info.onPathHeaders = mergeHeaderNames(info.onPathHeaders, src.onPathHeaders)
	info.onPathAuthGate = info.onPathAuthGate || src.onPathAuthGate
}

func finishRoute(r Route, info handlerInfo) Route {
	applyAuthSecurity(&r, info)
	return r
}

func applyAuthSecurity(r *Route, info handlerInfo) {
	if r == nil {
		return
	}
	// Security schemes come only from request-path evidence. Documented
	// params and responses still include uncalled nested literals.
	gates := info.securityGates
	if len(gates) == 0 {
		if !info.onPathAuthGate {
			return
		}
		if alts := gateAlternativesFromInfo(info); len(alts) > 0 {
			gates = [][]SecurityRequirement{alts}
		}
	}
	if m := matcherGate(*r); len(m) > 0 {
		gates = append(append([][]SecurityRequirement(nil), gates...), m)
	}
	reqs := andSecurityGates(gates)
	if len(reqs) == 0 {
		return
	}
	r.Security = reqs
	stripSecurityHeaders(r)
}

// gateAlternativesFromInfo builds one gate's OR alternatives from a single
// handler or middleware's request-path auth observations. Schemes accepted
// within one check (Bearer prefix || X-API-Key) remain alternatives.
func gateAlternativesFromInfo(info handlerInfo) []SecurityRequirement {
	if !info.onPathAuthGate {
		return nil
	}
	schemes := schemesFromInfo(info)
	if len(schemes) == 0 {
		return nil
	}
	reqs := make([]SecurityRequirement, 0, len(schemes))
	for _, s := range schemes {
		reqs = append(reqs, SecurityRequirement{s.Name: {}})
	}
	return reqs
}

// authBody is a handler or helper body together with the package that
// type-checks it. Sequential gate analysis must use that package: a
// registration-site package does not have TypesInfo for a foreign body.
type authBody struct {
	pkg  *packages.Package
	body *ast.BlockStmt
}

func attachSecurityGate(p *Program, info *handlerInfo, filterMethod string, bodies ...authBody) {
	if info == nil {
		return
	}
	for _, b := range bodies {
		if b.body == nil {
			continue
		}
		gates, skipped := p.sequentialAuthRejectGates(b.pkg, requestPathBlock(b.body), filterMethod)
		if len(gates) == 0 {
			continue
		}
		// A sequential scan that missed an inspector-observed scheme is
		// incomplete. Keep the inspector's OR alternatives rather than
		// dropping schemes or promoting conditional alternatives to AND.
		// Schemes sequential considered on a reachable if and rejected as
		// not a pure auth gate (unrelated `ok`, writer/local headers) are
		// not misses.
		if sequentialCoversInspector(gates, skipped, *info) {
			info.securityGates = append(append([][]SecurityRequirement(nil), info.securityGates...), gates...)
			return
		}
	}
	alts := gateAlternativesFromInfo(*info)
	if len(alts) == 0 {
		return
	}
	info.securityGates = append(info.securityGates, alts)
}

func sequentialCoversInspector(gates [][]SecurityRequirement, skipped map[string]bool, info handlerInfo) bool {
	schemes := schemesFromInfo(info)
	if len(schemes) == 0 {
		return true
	}
	found := map[string]bool{}
	for _, g := range gates {
		for _, req := range g {
			for name := range req {
				found[name] = true
			}
		}
	}
	for _, s := range schemes {
		if s.Name != "" && !found[s.Name] && !skipped[s.Name] {
			return false
		}
	}
	return true
}

// sequentialAuthRejectGates reports independent early-reject checks on
// different auth headers in one body, each returning 401/403, with no OR
// combining them. Reachable checks are AND gates. A body that OR-combines
// schemes in one condition is left to gateAlternativesFromInfo. Only checks
// reachable for filterMethod that apply on every successful path are
// included, plus unconditional helper calls.
func (p *Program) sequentialAuthRejectGates(pkg *packages.Package, body *ast.BlockStmt, filterMethod string) (gates [][]SecurityRequirement, skipped map[string]bool) {
	skipped = map[string]bool{}
	if body == nil {
		return nil, skipped
	}
	live := p.liveResponseWriters(pkg, body)
	gates, orAbort := p.collectAuthRejectGates(pkg, body.List, filterMethod, 0, map[token.Pos]bool{}, skipped, live)
	if orAbort {
		return nil, skipped
	}
	return gates, skipped
}

func (p *Program) noteSkippedAuthSchemes(pkg *packages.Package, ifs *ast.IfStmt, skipped map[string]bool) {
	if skipped == nil {
		return
	}
	schemes, _ := p.ifAuthSchemes(pkg, ifs)
	for _, s := range schemes {
		if s != "" {
			skipped[s] = true
		}
	}
}

func (p *Program) collectAuthRejectGates(pkg *packages.Package, stmts []ast.Stmt, filterMethod string, depth int, seen map[token.Pos]bool, skipped map[string]bool, live map[types.Object]bool) (gates [][]SecurityRequirement, orAbort bool) {
	if p == nil || depth > maxHandlerDepth {
		return nil, false
	}
	for _, stmt := range stmts {
		switch s := stmt.(type) {
		case *ast.IfStmt:
			reach := p.condMethodReachable(pkg, s.Cond, filterMethod)
			switch reach {
			case triFalse:
				if s.Else != nil {
					nested, abort := p.collectAuthRejectGates(pkg, elseStmts(s.Else), filterMethod, depth, seen, skipped, live)
					if abort {
						return nil, true
					}
					gates = append(gates, nested...)
					if stmtDefinitelyReturns(s.Else) {
						return gates, false
					}
				}
			case triTrue:
				g, ok, abort := p.ifSequentialGate(pkg, s, filterMethod, live)
				if abort {
					return nil, true
				}
				if ok {
					gates = append(gates, g)
				} else {
					p.noteSkippedAuthSchemes(pkg, s, skipped)
				}
				if s.Body != nil {
					nested, nAbort := p.collectAuthRejectGates(pkg, s.Body.List, filterMethod, depth, seen, skipped, live)
					if nAbort {
						return nil, true
					}
					gates = append(gates, nested...)
					if stmtsDefinitelyReturn(s.Body.List) {
						return gates, false
					}
				}
			case triUnknown:
				g, ok, abort := p.ifSequentialGate(pkg, s, filterMethod, live)
				if abort {
					return nil, true
				}
				if ok {
					gates = append(gates, g)
				} else {
					p.noteSkippedAuthSchemes(pkg, s, skipped)
				}
			}
		case *ast.BlockStmt:
			nested, abort := p.collectAuthRejectGates(pkg, s.List, filterMethod, depth, seen, skipped, live)
			if abort {
				return nil, true
			}
			gates = append(gates, nested...)
		case *ast.DeclStmt:
			p.applyLiveWriterDecl(pkg, s, live)
		case *ast.AssignStmt:
			if m, known, isMethod := p.assignedRequestMethod(pkg, s); isMethod {
				if known {
					filterMethod = m
				} else {
					filterMethod = ""
				}
			}
			p.applyLiveWriterAssign(pkg, s, live)
		case *ast.ExprStmt:
			call, ok := unparen(s.X).(*ast.CallExpr)
			if !ok || p.callWritesAuthReject(pkg, call, live) {
				continue
			}
			gates = append(gates, p.helperAuthRejectGates(pkg, call, filterMethod, depth, seen, skipped, live)...)
		}
	}
	return gates, false
}

func (p *Program) helperAuthRejectGates(pkg *packages.Package, call *ast.CallExpr, filterMethod string, depth int, seen map[token.Pos]bool, skipped map[string]bool, live map[types.Object]bool) [][]SecurityRequirement {
	if call == nil || seen == nil {
		return nil
	}
	var impls [][][]SecurityRequirement
	addBody := func(bodyPkg *packages.Package, fn ast.Node, body *ast.BlockStmt) {
		if body == nil {
			return
		}
		pos := body.Pos()
		localSeen := clonePosSet(seen)
		if localSeen[pos] {
			return
		}
		localSeen[pos] = true
		calleeLive := p.calleeLiveWriters(pkg, bodyPkg, call, fn, live)
		nested, abort := p.collectAuthRejectGates(bodyPkg, body.List, filterMethod, depth+1, localSeen, skipped, calleeLive)
		if abort {
			return
		}
		impls = append(impls, nested)
	}
	factoryAlts := false
	if recv, ok := p.serveHTTPRecv(pkg, call); ok {
		if recvCall, ok := unparen(recv).(*ast.CallExpr); ok {
			hs := p.constructorReturnedHandlers(pkg, recvCall, depth+1)
			if len(hs) > 1 {
				factoryAlts = true
				for _, h := range hs {
					addBody(h.pkg, h.fn, h.body)
				}
			}
		}
	}
	if !factoryAlts {
		for _, ref := range p.calleeFuncDecls(pkg, call) {
			if ref.decl == nil || ref.decl.Body == nil {
				continue
			}
			// Scan the callee as invoked. Do not unwrap a returned handler
			// closure: constructing factory(inner) as a statement must not
			// import that closure's gates as if the result ran.
			addBody(ref.pkg, ref.decl, ref.decl.Body)
		}
	}
	if len(impls) == 0 {
		return nil
	}
	if len(impls) == 1 {
		return impls[0]
	}
	// Several concrete implementations of one interface call, or several
	// handlers returned by a factory used as factory().ServeHTTP, are
	// alternatives: AND within each body, then OR the results. An empty
	// implementation is a public alternative.
	var alts []SecurityRequirement
	for _, nested := range impls {
		combined := andSecurityGates(nested)
		if len(combined) == 0 {
			alts = append(alts, SecurityRequirement{})
			continue
		}
		alts = append(alts, combined...)
	}
	alts = uniqueSecurityReqs(alts)
	if len(alts) == 0 {
		return nil
	}
	return [][]SecurityRequirement{alts}
}

func (p *Program) ifSequentialGate(pkg *packages.Package, ifs *ast.IfStmt, filterMethod string, live map[types.Object]bool) (gate []SecurityRequirement, ok bool, orAbort bool) {
	if ifs == nil {
		return nil, false, false
	}
	schemes, orCombined := p.ifAuthSchemes(pkg, ifs)
	if orCombined && len(schemes) > 1 {
		return nil, false, true
	}
	if !p.blockWritesAuthReject(pkg, ifs.Body, live) {
		return nil, false, false
	}
	if len(schemes) != 1 {
		return nil, false, false
	}
	if !p.ifIsPureAuthReject(pkg, ifs, filterMethod) {
		return nil, false, false
	}
	return []SecurityRequirement{{schemes[0]: {}}}, true, false
}

func (p *Program) ifAuthSchemes(pkg *packages.Package, ifs *ast.IfStmt) (schemes []string, orCombined bool) {
	if ifs == nil {
		return nil, false
	}
	schemes, orCombined = p.condAuthSchemes(pkg, ifs.Cond)
	if ifs.Init != nil {
		initSchemes, initOR := p.stmtAuthSchemes(pkg, ifs.Init)
		schemes = uniqueStrings(append(schemes, initSchemes...))
		orCombined = orCombined || initOR
	}
	return schemes, orCombined
}

func (p *Program) stmtAuthSchemes(pkg *packages.Package, stmt ast.Stmt) (schemes []string, orCombined bool) {
	if stmt == nil {
		return nil, false
	}
	ast.Inspect(stmt, func(n ast.Node) bool {
		if n == nil {
			return false
		}
		if bin, ok := n.(*ast.BinaryExpr); ok && bin.Op == token.LOR {
			orCombined = true
		}
		if call, ok := n.(*ast.CallExpr); ok {
			if p.isStringsPrefixFunc(pkg, call) {
				schemes = append(schemes, p.authSchemesFromCall(pkg, call)...)
				return false
			}
			schemes = append(schemes, p.authSchemesFromCall(pkg, call)...)
		}
		return true
	})
	return uniqueStrings(schemes), orCombined
}

func requestPathBlock(body *ast.BlockStmt) *ast.BlockStmt {
	if body == nil || len(body.List) != 1 {
		return body
	}
	ret, ok := body.List[0].(*ast.ReturnStmt)
	if !ok || len(ret.Results) != 1 {
		return body
	}
	if lit := handlerFuncLit(ret.Results[0]); lit != nil && lit.Body != nil {
		return lit.Body
	}
	return body
}

func handlerFuncLit(expr ast.Expr) *ast.FuncLit {
	expr = unparen(expr)
	if lit, ok := expr.(*ast.FuncLit); ok {
		return lit
	}
	call, ok := expr.(*ast.CallExpr)
	if !ok || len(call.Args) < 1 {
		return nil
	}
	lit, _ := unparen(call.Args[0]).(*ast.FuncLit)
	return lit
}

func (p *Program) blockWritesAuthReject(pkg *packages.Package, body *ast.BlockStmt, live map[types.Object]bool) bool {
	if body == nil {
		return false
	}
	sawReject := false
	sawReturn := false
	for _, stmt := range body.List {
		if exprStmt, ok := stmt.(*ast.ExprStmt); ok && p.callWritesAuthReject(pkg, callExprOf(exprStmt.X), live) {
			sawReject = true
		}
		if _, ok := stmt.(*ast.ReturnStmt); ok {
			sawReturn = true
		}
	}
	return sawReject && sawReturn
}

func callExprOf(expr ast.Expr) *ast.CallExpr {
	call, _ := unparen(expr).(*ast.CallExpr)
	return call
}

func (p *Program) callWritesAuthReject(pkg *packages.Package, call *ast.CallExpr, live map[types.Object]bool) bool {
	if call == nil {
		return false
	}
	sc := p.resolveCall(pkg, call)
	if sc.Name == "Error" && sc.PkgPath == pkgNetHTTP && len(call.Args) >= 3 {
		if !p.exprIsLiveWriter(pkg, call.Args[0], live) {
			return false
		}
		return p.isAuthRejectStatus(pkg, call.Args[2])
	}
	sel, ok := unparen(call.Fun).(*ast.SelectorExpr)
	if !ok || sel.Sel == nil {
		return false
	}
	switch sel.Sel.Name {
	case "WriteHeader":
		if len(call.Args) < 1 || !p.exprIsLiveWriter(pkg, sel.X, live) {
			return false
		}
		return p.isAuthRejectStatus(pkg, call.Args[0])
	case "AbortWithStatus", "AbortWithStatusJSON", "AbortWithError":
		if len(call.Args) < 1 || !p.exprIsLiveWriter(pkg, sel.X, live) {
			return false
		}
		return p.isAuthRejectStatus(pkg, call.Args[0])
	default:
		return false
	}
}

func callName(call *ast.CallExpr) string {
	if call == nil {
		return ""
	}
	fun := unparen(call.Fun)
	if id, ok := fun.(*ast.Ident); ok {
		return id.Name
	}
	if sel, ok := fun.(*ast.SelectorExpr); ok && sel.Sel != nil {
		return sel.Sel.Name
	}
	return ""
}

func (p *Program) isAuthRejectStatus(pkg *packages.Package, expr ast.Expr) bool {
	if expr == nil {
		return false
	}
	if n, ok := p.intValue(pkg, expr); ok {
		return n == http.StatusUnauthorized || n == http.StatusForbidden
	}
	return false
}

func (p *Program) isResponseWriterExpr(pkg *packages.Package, expr ast.Expr) bool {
	return implementsHTTPResponseWriter(p.typeOf(pkg, expr))
}

func implementsHTTPResponseWriter(t types.Type) bool {
	if t == nil {
		return false
	}
	t = types.Unalias(t)
	if isHTTPResponseWriterType(t) {
		return true
	}
	if lookupMethod(t, "WriteHeader") == nil {
		return false
	}
	if lookupMethod(t, "Header") == nil {
		return false
	}
	if lookupMethod(t, "Write") == nil {
		return false
	}
	return true
}

func (p *Program) isStringsPrefixFunc(pkg *packages.Package, call *ast.CallExpr) bool {
	if call == nil || pkg == nil || pkg.TypesInfo == nil {
		return false
	}
	fun := unwrapGenericInstantiation(pkg, call.Fun)
	var obj types.Object
	switch f := fun.(type) {
	case *ast.SelectorExpr:
		if f.Sel != nil {
			obj = pkg.TypesInfo.ObjectOf(f.Sel)
		}
	case *ast.Ident:
		obj = pkg.TypesInfo.ObjectOf(f)
	}
	fn, ok := obj.(*types.Func)
	if !ok || fn == nil || fn.Pkg() == nil {
		return false
	}
	if fn.Pkg().Path() != pkgStrings {
		return false
	}
	switch fn.Name() {
	case "HasPrefix", "TrimPrefix", "Cut", "CutPrefix":
		return true
	default:
		return false
	}
}

func (p *Program) liveResponseWriters(pkg *packages.Package, body *ast.BlockStmt) map[types.Object]bool {
	live := map[types.Object]bool{}
	if pkg == nil || body == nil {
		return live
	}
	pos := body.Pos()
	if !pos.IsValid() {
		for _, stmt := range body.List {
			if stmt != nil && stmt.Pos().IsValid() {
				pos = stmt.Pos()
				break
			}
		}
	}
	fn := enclosingFunc(pkg, pos)
	for _, obj := range astParamObjects(pkg, fn) {
		if obj == nil || !isLiveWriterType(obj.Type()) {
			continue
		}
		live[obj] = true
	}
	if decl, ok := fn.(*ast.FuncDecl); ok {
		if recv := methodRecvObj(pkg, decl); recv != nil && isLiveWriterType(recv.Type()) {
			live[recv] = true
		}
	}
	p.collectLiveWriterAliases(pkg, fn, body, live)
	return live
}

func (p *Program) calleeLiveWriters(callPkg, bodyPkg *packages.Package, call *ast.CallExpr, fn ast.Node, callerLive map[types.Object]bool) map[types.Object]bool {
	live := map[types.Object]bool{}
	for obj, ok := range callerLive {
		if ok {
			live[obj] = true
		}
	}
	if call == nil {
		p.collectLiveWriterAliases(bodyPkg, fn, funcBodyOf(fn), live)
		return live
	}
	params := astParamObjects(bodyPkg, fn)
	args := call.Args
	offset := methodExprArgOffset(callPkg, call)
	if offset > 0 && offset <= len(args) {
		args = args[offset:]
	}
	for i, arg := range args {
		idx := astVariadicParamIndex(fn, i, len(params))
		if idx < 0 || idx >= len(params) || params[idx] == nil {
			continue
		}
		if !isLiveWriterType(params[idx].Type()) {
			continue
		}
		if p.exprIsLiveWriter(callPkg, arg, callerLive) {
			live[params[idx]] = true
		}
	}
	if sel, ok := unparen(call.Fun).(*ast.SelectorExpr); ok && p.exprIsLiveWriter(callPkg, sel.X, callerLive) {
		if decl, ok := fn.(*ast.FuncDecl); ok {
			if recv := methodRecvObj(bodyPkg, decl); recv != nil && isLiveWriterType(recv.Type()) {
				live[recv] = true
			}
		}
	}
	p.collectLiveWriterAliases(bodyPkg, fn, funcBodyOf(fn), live)
	return live
}

func (p *Program) collectLiveWriterAliases(pkg *packages.Package, fn ast.Node, body *ast.BlockStmt, live map[types.Object]bool) {
	if body == nil || live == nil {
		return
	}
	mark := func(lhs ast.Expr, rhs ast.Expr) bool {
		if !p.exprIsLiveWriter(pkg, rhs, live) {
			return false
		}
		obj := p.objectOf(pkg, unparen(lhs))
		if obj == nil || live[obj] {
			return false
		}
		live[obj] = true
		return true
	}
	for {
		changed := false
		ast.Inspect(body, func(n ast.Node) bool {
			if n == nil {
				return false
			}
			if lit, ok := n.(*ast.FuncLit); ok && lit != fn {
				return false
			}
			switch n := n.(type) {
			case *ast.AssignStmt:
				for i, rhs := range n.Rhs {
					var lhs ast.Expr
					if len(n.Lhs) == 1 {
						lhs = n.Lhs[0]
					} else if i < len(n.Lhs) {
						lhs = n.Lhs[i]
					} else {
						continue
					}
					if mark(lhs, rhs) {
						changed = true
					}
				}
			case *ast.ValueSpec:
				for i, name := range n.Names {
					if i >= len(n.Values) {
						continue
					}
					if mark(name, n.Values[i]) {
						changed = true
					}
				}
			}
			return true
		})
		if !changed {
			break
		}
	}
}

func (p *Program) exprIsLiveWriter(pkg *packages.Package, expr ast.Expr, live map[types.Object]bool) bool {
	if !p.exprIsLiveWriterAt(pkg, expr, live, 0) {
		return false
	}
	return p.writeHeaderHitsLiveWriter(pkg, p.typeOf(pkg, expr))
}

func (p *Program) applyLiveWriterDecl(pkg *packages.Package, stmt *ast.DeclStmt, live map[types.Object]bool) {
	if stmt == nil || live == nil {
		return
	}
	gen, ok := stmt.Decl.(*ast.GenDecl)
	if !ok || gen.Tok != token.VAR {
		return
	}
	for _, spec := range gen.Specs {
		vs, ok := spec.(*ast.ValueSpec)
		if !ok {
			continue
		}
		for i, name := range vs.Names {
			if i >= len(vs.Values) {
				continue
			}
			p.setLiveWriterAlias(pkg, name, vs.Values[i], live)
		}
	}
}

func (p *Program) applyLiveWriterAssign(pkg *packages.Package, stmt *ast.AssignStmt, live map[types.Object]bool) {
	if stmt == nil || live == nil {
		return
	}
	if len(stmt.Rhs) == 1 && len(stmt.Lhs) > 1 {
		return
	}
	type pair struct {
		lhs ast.Expr
		rhs ast.Expr
	}
	pairs := make([]pair, 0, len(stmt.Rhs))
	for i, rhs := range stmt.Rhs {
		var lhs ast.Expr
		if i < len(stmt.Lhs) {
			lhs = stmt.Lhs[i]
		} else {
			continue
		}
		pairs = append(pairs, pair{lhs: lhs, rhs: rhs})
	}
	rhsLive := make([]bool, len(pairs))
	for i, pr := range pairs {
		rhsLive[i] = p.exprIsLiveWriter(pkg, pr.rhs, live)
	}
	for i, pr := range pairs {
		p.setLiveWriterAliasLive(pkg, pr.lhs, rhsLive[i], live)
	}
}

func (p *Program) setLiveWriterAlias(pkg *packages.Package, lhs, rhs ast.Expr, live map[types.Object]bool) {
	p.setLiveWriterAliasLive(pkg, lhs, p.exprIsLiveWriter(pkg, rhs, live), live)
}

func (p *Program) setLiveWriterAliasLive(pkg *packages.Package, lhs ast.Expr, rhsLive bool, live map[types.Object]bool) {
	if live == nil {
		return
	}
	obj := p.objectOf(pkg, unparen(lhs))
	if obj == nil || !isLiveWriterType(obj.Type()) {
		return
	}
	if rhsLive {
		live[obj] = true
		return
	}
	if live[obj] {
		live[obj] = false
	}
}

// writeHeaderHitsLiveWriter reports whether calling WriteHeader on a value
// of t actually writes through to an embedded live ResponseWriter (or is
// the live writer interface itself). A user override that swallows
// WriteHeader is not live; a promoted method or an override that forwards
// to the embedded field is.
func (p *Program) writeHeaderHitsLiveWriter(pkg *packages.Package, t types.Type) bool {
	if t == nil {
		return true
	}
	t = types.Unalias(t)
	if isHTTPResponseWriterType(t) || isGinContextType(t) {
		return true
	}
	if types.IsInterface(t) {
		return isLiveWriterType(t)
	}
	fn := methodInSet(t, "WriteHeader")
	if fn == nil {
		return false
	}
	if fn.Pkg() != nil {
		switch fn.Pkg().Path() {
		case pkgNetHTTP, pkgGin:
			return true
		}
	}
	return p.methodForwardsWriteHeader(pkg, fn)
}

func methodInSet(t types.Type, name string) *types.Func {
	if t == nil || name == "" {
		return nil
	}
	sel := types.NewMethodSet(types.Unalias(t)).Lookup(nil, name)
	if sel == nil {
		return nil
	}
	fn, _ := sel.Obj().(*types.Func)
	return fn
}

func (p *Program) methodForwardsWriteHeader(pkg *packages.Package, fn *types.Func) bool {
	bodyPkg, decl := p.findFuncDecl(fn)
	if decl == nil || decl.Body == nil {
		return false
	}
	if bodyPkg == nil {
		bodyPkg = pkg
	}
	recv := methodRecvObj(bodyPkg, decl)
	if recv == nil {
		return false
	}
	found := false
	ast.Inspect(decl.Body, func(n ast.Node) bool {
		if found || n == nil {
			return false
		}
		if _, ok := n.(*ast.FuncLit); ok {
			return false
		}
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := unparen(call.Fun).(*ast.SelectorExpr)
		if !ok || sel.Sel == nil || sel.Sel.Name != "WriteHeader" {
			return true
		}
		x := unparen(sel.X)
		if !isLiveWriterType(p.typeOf(bodyPkg, x)) {
			return true
		}
		if !p.exprRootIsRecv(bodyPkg, x, recv) {
			return true
		}
		found = true
		return false
	})
	return found
}

func (p *Program) exprRootIsRecv(pkg *packages.Package, expr ast.Expr, recv types.Object) bool {
	if recv == nil {
		return false
	}
	for expr != nil {
		expr = unparen(expr)
		switch e := expr.(type) {
		case *ast.SelectorExpr:
			expr = e.X
		case *ast.StarExpr:
			expr = e.X
		case *ast.Ident:
			if p.objectOf(pkg, e) == recv {
				return true
			}
			return recv.Name() != "" && e.Name == recv.Name()
		default:
			return false
		}
	}
	return false
}

func (p *Program) exprIsLiveWriterAt(pkg *packages.Package, expr ast.Expr, live map[types.Object]bool, depth int) bool {
	if expr == nil || len(live) == 0 || depth > maxHandlerDepth {
		return false
	}
	expr = unparen(expr)
	if star, ok := expr.(*ast.StarExpr); ok {
		return p.exprIsLiveWriterAt(pkg, star.X, live, depth+1)
	}
	if unary, ok := expr.(*ast.UnaryExpr); ok && unary.Op == token.AND {
		return p.exprIsLiveWriterAt(pkg, unary.X, live, depth+1)
	}
	if lit, ok := expr.(*ast.CompositeLit); ok {
		return p.compositeLitHasLiveEmbeddedWriter(pkg, lit, func(e ast.Expr) bool {
			return p.exprIsLiveWriterAt(pkg, e, live, depth+1)
		})
	}
	if id, ok := expr.(*ast.Ident); ok {
		return live[p.objectOf(pkg, id)]
	}
	obj := p.objectOf(pkg, expr)
	return obj != nil && live[obj]
}

// compositeLitHasLiveEmbeddedWriter reports whether lit is a struct
// composite whose embedded ResponseWriter (or gin.Context) field is a
// live writer according to live. Keyed elements use the promoted field
// name (ResponseWriter for an embedded http.ResponseWriter).
func (p *Program) compositeLitHasLiveEmbeddedWriter(pkg *packages.Package, lit *ast.CompositeLit, live func(ast.Expr) bool) bool {
	if p == nil || lit == nil || live == nil {
		return false
	}
	t := p.typeOf(pkg, lit)
	if t == nil {
		return false
	}
	st, ok := deref(types.Unalias(t)).Underlying().(*types.Struct)
	if !ok {
		return false
	}
	embedIdx := map[int]bool{}
	embedName := map[string]bool{}
	for i := 0; i < st.NumFields(); i++ {
		f := st.Field(i)
		if f == nil || !f.Embedded() || !isLiveWriterType(f.Type()) {
			continue
		}
		embedIdx[i] = true
		embedName[f.Name()] = true
	}
	if len(embedIdx) == 0 {
		return false
	}
	for i, elt := range lit.Elts {
		if kv, ok := elt.(*ast.KeyValueExpr); ok {
			if embedName[identName(kv.Key)] && live(kv.Value) {
				return true
			}
			continue
		}
		if embedIdx[i] && live(elt) {
			return true
		}
	}
	return false
}

func clonePosSet(seen map[token.Pos]bool) map[token.Pos]bool {
	out := make(map[token.Pos]bool, len(seen)+1)
	for k, v := range seen {
		if v {
			out[k] = true
		}
	}
	return out
}

func (p *Program) condAuthSchemes(pkg *packages.Package, expr ast.Expr) (schemes []string, orCombined bool) {
	if expr == nil {
		return nil, false
	}
	var names []string
	ast.Inspect(expr, func(n ast.Node) bool {
		if n == nil {
			return false
		}
		if bin, ok := n.(*ast.BinaryExpr); ok && bin.Op == token.LOR {
			orCombined = true
		}
		if call, ok := n.(*ast.CallExpr); ok {
			if p.isStringsPrefixFunc(pkg, call) {
				names = append(names, p.authSchemesFromCall(pkg, call)...)
				return false
			}
			names = append(names, p.authSchemesFromCall(pkg, call)...)
		}
		if id, ok := n.(*ast.Ident); ok {
			names = append(names, p.authSchemesFromIdent(pkg, id)...)
		}
		return true
	})
	return uniqueStrings(names), orCombined
}

func (p *Program) authSchemesFromCall(pkg *packages.Package, call *ast.CallExpr) []string {
	if call == nil {
		return nil
	}
	name := callName(call)
	switch name {
	case "BasicAuth":
		if !p.isHTTPRequestExpr(pkg, recvOf(call)) {
			return nil
		}
		return []string{schemeBasicAuth}
	case "Get", "Values":
		if len(call.Args) < 1 || !p.isRequestHeaderRecv(pkg, call) {
			return nil
		}
		return p.schemeFromHeaderNameArg(call.Args[0])
	case "GetHeader":
		if len(call.Args) < 1 || !isGinContextType(p.typeOf(pkg, recvOf(call))) {
			return nil
		}
		return p.schemeFromHeaderNameArg(call.Args[0])
	case "HasPrefix", "TrimPrefix", "Cut", "CutPrefix":
		if !p.isStringsPrefixFunc(pkg, call) {
			return nil
		}
		if len(call.Args) < 2 || !p.prefixArgIsAuthorizationHeader(pkg, call.Args[0]) {
			return nil
		}
		s, ok := stringLit(call.Args[1])
		if !ok {
			return nil
		}
		bearer, basic := isAuthPrefixLiteral(s)
		var out []string
		if basic {
			out = append(out, schemeBasicAuth)
		}
		if bearer {
			out = append(out, schemeBearerAuth)
		}
		return out
	default:
		return nil
	}
}

func (p *Program) prefixArgIsAuthorizationHeader(pkg *packages.Package, expr ast.Expr) bool {
	call, ok := unparen(expr).(*ast.CallExpr)
	if !ok || len(call.Args) < 1 {
		return false
	}
	switch callName(call) {
	case "Get", "Values":
		if !p.isRequestHeaderRecv(pkg, call) {
			return false
		}
	case "GetHeader":
		if !isGinContextType(p.typeOf(pkg, recvOf(call))) {
			return false
		}
	default:
		return false
	}
	schemes := p.schemeFromHeaderNameArg(call.Args[0])
	return len(schemes) == 1 && schemes[0] == schemeBearerAuth
}

func (p *Program) schemeFromHeaderNameArg(arg ast.Expr) []string {
	hdr := headerNameLit(arg)
	if hdr == "" {
		return nil
	}
	if http.CanonicalHeaderKey(hdr) == "Authorization" {
		return []string{schemeBearerAuth}
	}
	if s, ok := apiKeySchemeForHeader(hdr); ok {
		return []string{s.Name}
	}
	return nil
}

func recvOf(call *ast.CallExpr) ast.Expr {
	if call == nil {
		return nil
	}
	sel, ok := unparen(call.Fun).(*ast.SelectorExpr)
	if !ok {
		return nil
	}
	return sel.X
}

func (p *Program) isHTTPHeaderRecv(pkg *packages.Package, call *ast.CallExpr) bool {
	return p.isRequestHeaderRecv(pkg, call)
}

func (p *Program) isRequestHeaderRecv(pkg *packages.Package, call *ast.CallExpr) bool {
	return p.isRequestHeaderExpr(pkg, recvOf(call), 0)
}

// isRequestHeaderExpr reports whether expr is the incoming request's Header
// (r.Header, a gin context's Request.Header, or a local alias of those).
// w.Header() and a local http.Header map do not count.
func (p *Program) isRequestHeaderExpr(pkg *packages.Package, expr ast.Expr, depth int) bool {
	if pkg == nil || expr == nil || depth > maxHandlerDepth {
		return false
	}
	expr = unparen(expr)
	if sel, ok := expr.(*ast.SelectorExpr); ok && sel.Sel != nil && sel.Sel.Name == "Header" {
		if p.isHTTPRequestExpr(pkg, sel.X) {
			return true
		}
		reqSel, ok := unparen(sel.X).(*ast.SelectorExpr)
		if ok && reqSel.Sel != nil && reqSel.Sel.Name == "Request" && isGinContextType(p.typeOf(pkg, reqSel.X)) {
			return true
		}
		if id, ok := unparen(sel.X).(*ast.Ident); ok {
			if init := p.uniqueLocalInitExpr(p.objectOf(pkg, id)); init != nil {
				return p.isHTTPRequestExpr(pkg, init)
			}
		}
		return false
	}
	id, ok := expr.(*ast.Ident)
	if !ok {
		return false
	}
	init := p.uniqueLocalInitExpr(p.objectOf(pkg, id))
	if init == nil || init == expr {
		return false
	}
	return p.isRequestHeaderExpr(pkg, init, depth+1)
}

func isHTTPHeaderType(t types.Type) bool {
	if t == nil {
		return false
	}
	t = types.Unalias(t)
	return isNamed(t, pkgNetHTTP, "Header") || isNamed(t, "net/textproto", "MIMEHeader")
}

func (p *Program) isHTTPRequestExpr(pkg *packages.Package, expr ast.Expr) bool {
	t := p.typeOf(pkg, expr)
	if t == nil {
		return false
	}
	return isHTTPRequestType(deref(types.Unalias(t)))
}

func (p *Program) ifIsPureAuthReject(pkg *packages.Package, ifs *ast.IfStmt, filterMethod string) bool {
	if ifs == nil {
		return false
	}
	if p.isPureAuthCondition(pkg, ifs.Cond, filterMethod) {
		return true
	}
	if ifs.Init == nil {
		return false
	}
	initSchemes, _ := p.stmtAuthSchemes(pkg, ifs.Init)
	return len(initSchemes) == 1 && p.isOKAuthCheck(pkg, ifs.Cond, ifs.Init)
}

func (p *Program) isOKAuthCheck(pkg *packages.Package, expr ast.Expr, init ast.Stmt) bool {
	id := okIdent(expr)
	if id == nil {
		return false
	}
	obj := p.objectOf(pkg, id)
	if obj == nil {
		return false
	}
	return p.stmtDefinesObj(pkg, init, obj)
}

func okIdent(expr ast.Expr) *ast.Ident {
	expr = unparen(expr)
	if un, ok := expr.(*ast.UnaryExpr); ok && un.Op == token.NOT {
		id, ok := unparen(un.X).(*ast.Ident)
		if !ok || id.Name != "ok" {
			return nil
		}
		return id
	}
	bin, ok := expr.(*ast.BinaryExpr)
	if !ok || (bin.Op != token.EQL && bin.Op != token.NEQ) {
		id, isID := expr.(*ast.Ident)
		if !isID || id.Name != "ok" {
			return nil
		}
		return id
	}
	id, okID := unparen(bin.X).(*ast.Ident)
	if okID && id.Name == "ok" {
		return id
	}
	id, okID = unparen(bin.Y).(*ast.Ident)
	if !okID || id.Name != "ok" {
		return nil
	}
	return id
}

func (p *Program) stmtDefinesObj(pkg *packages.Package, stmt ast.Stmt, obj types.Object) bool {
	if p == nil || pkg == nil || stmt == nil || obj == nil {
		return false
	}
	as, ok := stmt.(*ast.AssignStmt)
	if !ok {
		return false
	}
	for _, lhs := range as.Lhs {
		if p.objectOf(pkg, unparen(lhs)) == obj {
			return true
		}
	}
	return false
}

func (p *Program) isPureAuthCondition(pkg *packages.Package, expr ast.Expr, filterMethod string) bool {
	if expr == nil {
		return false
	}
	expr = unparen(expr)
	switch e := expr.(type) {
	case *ast.BinaryExpr:
		if e.Op == token.LAND {
			lTauto := p.condMethodReachable(pkg, e.X, filterMethod)
			rTauto := p.condMethodReachable(pkg, e.Y, filterMethod)
			switch {
			case lTauto == triTrue:
				return p.isPureAuthCondition(pkg, e.Y, filterMethod)
			case rTauto == triTrue:
				return p.isPureAuthCondition(pkg, e.X, filterMethod)
			default:
				return p.isPureAuthCondition(pkg, e.X, filterMethod) && p.isPureAuthCondition(pkg, e.Y, filterMethod)
			}
		}
		if e.Op == token.LOR {
			return p.isPureAuthCondition(pkg, e.X, filterMethod) && p.isPureAuthCondition(pkg, e.Y, filterMethod)
		}
		if e.Op == token.EQL || e.Op == token.NEQ {
			if p.isMethodComparison(pkg, e) {
				return false
			}
			return p.isAuthEmptinessCompare(pkg, e)
		}
		return false
	case *ast.UnaryExpr:
		if e.Op != token.NOT {
			return false
		}
		if call, ok := unparen(e.X).(*ast.CallExpr); ok {
			return len(p.authSchemesFromCall(pkg, call)) > 0
		}
		return p.isPureAuthCondition(pkg, e.X, filterMethod)
	case *ast.CallExpr:
		return len(p.authSchemesFromCall(pkg, e)) > 0
	default:
		return false
	}
}

func (p *Program) isAuthEmptinessCompare(pkg *packages.Package, bin *ast.BinaryExpr) bool {
	if bin == nil {
		return false
	}
	switch {
	case p.isEmptyStringLit(bin.Y):
		return len(p.authSchemesFromValue(pkg, bin.X)) == 1
	case p.isEmptyStringLit(bin.X):
		return len(p.authSchemesFromValue(pkg, bin.Y)) == 1
	default:
		return false
	}
}

func (p *Program) authSchemesFromValue(pkg *packages.Package, expr ast.Expr) []string {
	expr = unparen(expr)
	if expr == nil {
		return nil
	}
	if call, ok := expr.(*ast.CallExpr); ok {
		return p.authSchemesFromCall(pkg, call)
	}
	id, ok := expr.(*ast.Ident)
	if !ok {
		return nil
	}
	return p.authSchemesFromIdent(pkg, id)
}

func (p *Program) authSchemesFromIdent(pkg *packages.Package, id *ast.Ident) []string {
	if id == nil {
		return nil
	}
	init := p.uniqueLocalInitExpr(p.objectOf(pkg, id))
	if init == nil {
		return nil
	}
	call, ok := unparen(init).(*ast.CallExpr)
	if !ok {
		return nil
	}
	return p.authSchemesFromCall(pkg, call)
}

func (p *Program) assignedRequestMethod(pkg *packages.Package, s *ast.AssignStmt) (method string, known bool, isAssign bool) {
	if s == nil {
		return "", false, false
	}
	for i, lhs := range s.Lhs {
		if !p.isRequestMethodExpr(pkg, lhs) {
			continue
		}
		var rhs ast.Expr
		if len(s.Rhs) == 1 {
			rhs = s.Rhs[0]
		} else if i < len(s.Rhs) {
			rhs = s.Rhs[i]
		} else {
			return "", false, true
		}
		if s.Tok != token.ASSIGN && s.Tok != token.DEFINE {
			return "", false, true
		}
		m, ok := p.assignedMethodString(pkg, rhs)
		if !ok || m == "" || !isHTTPMethod(m) {
			return "", false, true
		}
		return m, true, true
	}
	return "", false, false
}

func (p *Program) isEmptyStringLit(expr ast.Expr) bool {
	s, ok := stringLit(expr)
	return ok && s == ""
}

func (p *Program) isMethodComparison(pkg *packages.Package, bin *ast.BinaryExpr) bool {
	if bin == nil || (bin.Op != token.EQL && bin.Op != token.NEQ) {
		return false
	}
	return p.isRequestMethodExpr(pkg, bin.X) || p.isRequestMethodExpr(pkg, bin.Y)
}

func (p *Program) isRequestMethodExpr(pkg *packages.Package, expr ast.Expr) bool {
	sel, ok := unparen(expr).(*ast.SelectorExpr)
	if !ok || sel.Sel == nil || sel.Sel.Name != "Method" {
		return false
	}
	t := p.typeOf(pkg, sel.X)
	if t == nil {
		return false
	}
	return isHTTPRequestType(deref(types.Unalias(t)))
}

func (p *Program) condMethodReachable(pkg *packages.Package, expr ast.Expr, filterMethod string) tribool {
	if expr == nil || filterMethod == "" {
		return triUnknown
	}
	expr = unparen(expr)
	switch e := expr.(type) {
	case *ast.BinaryExpr:
		if e.Op == token.LAND {
			return triAnd(p.condMethodReachable(pkg, e.X, filterMethod), p.condMethodReachable(pkg, e.Y, filterMethod))
		}
		if e.Op == token.LOR {
			return triOr(p.condMethodReachable(pkg, e.X, filterMethod), p.condMethodReachable(pkg, e.Y, filterMethod))
		}
		if e.Op == token.EQL || e.Op == token.NEQ {
			m, eq, ok := p.methodEqualityOf(pkg, e)
			if !ok {
				return triUnknown
			}
			if methodBranchTaken(m, eq, filterMethod) {
				return triTrue
			}
			return triFalse
		}
		return triUnknown
	case *ast.UnaryExpr:
		if e.Op == token.NOT {
			return triNot(p.condMethodReachable(pkg, e.X, filterMethod))
		}
		return triUnknown
	default:
		return triUnknown
	}
}

func (p *Program) methodEqualityOf(pkg *packages.Package, bin *ast.BinaryExpr) (method string, eq bool, ok bool) {
	if bin == nil || (bin.Op != token.EQL && bin.Op != token.NEQ) {
		return "", false, false
	}
	var methodExpr ast.Expr
	switch {
	case p.isRequestMethodExpr(pkg, bin.X):
		methodExpr = bin.Y
	case p.isRequestMethodExpr(pkg, bin.Y):
		methodExpr = bin.X
	default:
		return "", false, false
	}
	m, mok := p.assignedMethodString(pkg, methodExpr)
	if !mok || m == "" || !isHTTPMethod(m) {
		return "", false, false
	}
	return m, bin.Op == token.EQL, true
}

func headerNameLit(expr ast.Expr) string {
	s, ok := stringLit(expr)
	if !ok {
		return ""
	}
	return s
}

func stringLit(expr ast.Expr) (string, bool) {
	expr = unparen(expr)
	lit, ok := expr.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return "", false
	}
	s, err := strconv.Unquote(lit.Value)
	if err != nil {
		return "", false
	}
	return s, true
}

func uniqueStrings(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}

func (info *handlerInfo) appendSecurityGates(src handlerInfo) {
	if info == nil || len(src.securityGates) == 0 {
		return
	}
	info.securityGates = append(info.securityGates, src.securityGates...)
}

func schemesFromInfo(info handlerInfo) []SecurityScheme {
	var schemes []SecurityScheme
	add := func(s SecurityScheme) {
		if s.Name == "" {
			return
		}
		for _, e := range schemes {
			if e.Name == s.Name {
				return
			}
		}
		schemes = append(schemes, s)
	}

	obs := info.auth
	hasAuthz := false
	for _, n := range info.onPathHeaders {
		if n == http.CanonicalHeaderKey("Authorization") {
			hasAuthz = true
			break
		}
	}
	// r.BasicAuth() reads Authorization internally, so basicAuth does not
	// require a recorded header param. Prefix checks do: an unrelated
	// strings.HasPrefix(other, "Bearer ") on a 401/403 route must not
	// invent bearerAuth/basicAuth.
	hasBasic := obs.basicAuth || (obs.basicPrefix && hasAuthz)
	if hasBasic {
		add(basicAuthScheme())
	}
	if (obs.bearerPrefix && hasAuthz) || (hasAuthz && !hasBasic) {
		add(bearerAuthScheme())
	}
	for _, name := range info.onPathHeaders {
		if s, ok := apiKeySchemeForHeader(name); ok {
			add(s)
		}
	}
	sort.Slice(schemes, func(i, j int) bool {
		return schemes[i].Name < schemes[j].Name
	})
	return schemes
}

// matcherGate builds one gate's OR alternatives from gorilla Headers/HeadersRegexp
// matchers. API-key matcher headers are required together. An Authorization
// matcher uses the scheme selected by the regexp (Bearer / Basic). When the
// pattern does not name a scheme, the matcher adds no Authorization gate;
// handler/middleware evidence already selected the scheme.
func matcherGate(r Route) []SecurityRequirement {
	apiKeys := SecurityRequirement{}
	hasAuthz := false
	for _, h := range r.matcherHeaders {
		if s, ok := apiKeySchemeForHeader(h); ok {
			apiKeys[s.Name] = []string{}
		}
		if http.CanonicalHeaderKey(h) == "Authorization" {
			hasAuthz = true
		}
	}
	var authzAlts []SecurityRequirement
	if hasAuthz {
		authzAlts = authorizationMatcherAlts(r)
	}
	if len(apiKeys) == 0 && len(authzAlts) == 0 {
		return nil
	}
	if len(authzAlts) == 0 {
		return []SecurityRequirement{apiKeys}
	}
	if len(apiKeys) == 0 {
		return authzAlts
	}
	return uniqueSecurityReqs(andTwoGates([]SecurityRequirement{apiKeys}, authzAlts))
}

func authorizationMatcherAlts(r Route) []SecurityRequirement {
	pat := authorizationMatcherPattern(r)
	if bearer, basic := patternSelectsAuthScheme(pat); bearer || basic {
		var alts []SecurityRequirement
		if basic {
			alts = append(alts, SecurityRequirement{schemeBasicAuth: {}})
		}
		if bearer {
			alts = append(alts, SecurityRequirement{schemeBearerAuth: {}})
		}
		return alts
	}
	// Pattern does not name a scheme: omit the matcher gate so handler
	// evidence (including OR alternatives) is used unchanged.
	return nil
}

func authorizationMatcherPattern(r Route) string {
	for _, p := range r.Params {
		if p.In != InHeader || http.CanonicalHeaderKey(p.Name) != "Authorization" {
			continue
		}
		if p.Pattern != "" {
			return p.Pattern
		}
		if p.Schema != nil && p.Schema.Pattern != "" {
			return p.Schema.Pattern
		}
	}
	return ""
}

func patternSelectsAuthScheme(pattern string) (bearer, basic bool) {
	if pattern == "" {
		return false, false
	}
	s := strings.TrimSpace(pattern)
	s = strings.TrimPrefix(s, "^")
	s = strings.TrimSuffix(s, "$")
	return isAuthPrefixLiteral(s)
}

// andSecurityGates combines independent gates with AND: the cross product of
// each gate's OR alternatives. A single gate keeps OR behavior. Empty gates
// are skipped (middleware that does not authenticate).
func andSecurityGates(gates [][]SecurityRequirement) []SecurityRequirement {
	var acc []SecurityRequirement
	first := true
	for _, g := range gates {
		if len(g) == 0 {
			continue
		}
		if first {
			acc = uniqueSecurityReqs(append([]SecurityRequirement(nil), g...))
			first = false
			continue
		}
		acc = uniqueSecurityReqs(andTwoGates(acc, g))
	}
	if first {
		return nil
	}
	return acc
}

func andTwoGates(a, b []SecurityRequirement) []SecurityRequirement {
	out := make([]SecurityRequirement, 0, len(a)*len(b))
	for _, ra := range a {
		for _, rb := range b {
			out = append(out, unionSecurityReq(ra, rb))
		}
	}
	return out
}

func unionSecurityReq(a, b SecurityRequirement) SecurityRequirement {
	out := SecurityRequirement{}
	for k, v := range a {
		out[k] = v
	}
	for k, v := range b {
		out[k] = v
	}
	return out
}

func stripSecurityHeaders(r *Route) {
	if r == nil {
		return
	}
	strip := map[string]bool{}
	for _, req := range r.Security {
		for name := range req {
			s, ok := schemeByName(name)
			if !ok {
				continue
			}
			switch s.Type {
			case "http":
				strip[http.CanonicalHeaderKey("Authorization")] = true
			case "apiKey":
				if s.HeaderName != "" {
					strip[http.CanonicalHeaderKey(s.HeaderName)] = true
				}
			}
		}
	}
	if len(strip) == 0 {
		return
	}
	kept := r.Params[:0]
	for _, p := range r.Params {
		if p.In == InHeader && strip[http.CanonicalHeaderKey(p.Name)] {
			continue
		}
		kept = append(kept, p)
	}
	r.Params = kept
}

func headerParamNames(params []Param) []string {
	if len(params) == 0 {
		return nil
	}
	seen := map[string]bool{}
	var names []string
	for _, p := range params {
		if p.In != InHeader || p.Name == "" {
			continue
		}
		n := http.CanonicalHeaderKey(p.Name)
		if seen[n] {
			continue
		}
		seen[n] = true
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

func mergeHeaderNames(a, b []string) []string {
	if len(b) == 0 {
		return a
	}
	seen := map[string]bool{}
	var out []string
	for _, n := range a {
		n = http.CanonicalHeaderKey(n)
		if n == "" || seen[n] {
			continue
		}
		seen[n] = true
		out = append(out, n)
	}
	for _, n := range b {
		n = http.CanonicalHeaderKey(n)
		if n == "" || seen[n] {
			continue
		}
		seen[n] = true
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

func bearerAuthScheme() SecurityScheme {
	return SecurityScheme{Name: schemeBearerAuth, Type: "http", Scheme: "bearer"}
}

func basicAuthScheme() SecurityScheme {
	return SecurityScheme{Name: schemeBasicAuth, Type: "http", Scheme: "basic"}
}

func apiKeySchemeForHeader(name string) (SecurityScheme, bool) {
	switch http.CanonicalHeaderKey(name) {
	case "X-Api-Key":
		return SecurityScheme{Name: schemeAPIKeyAuth, Type: "apiKey", In: InHeader, HeaderName: "X-Api-Key"}, true
	case "Api-Key":
		return SecurityScheme{Name: schemeAPIKey, Type: "apiKey", In: InHeader, HeaderName: "Api-Key"}, true
	case "X-Auth-Token":
		return SecurityScheme{Name: schemeXAuthToken, Type: "apiKey", In: InHeader, HeaderName: "X-Auth-Token"}, true
	default:
		return SecurityScheme{}, false
	}
}

func schemeByName(name string) (SecurityScheme, bool) {
	switch name {
	case schemeBearerAuth:
		return bearerAuthScheme(), true
	case schemeBasicAuth:
		return basicAuthScheme(), true
	case schemeAPIKeyAuth:
		s, _ := apiKeySchemeForHeader("X-Api-Key")
		return s, true
	case schemeAPIKey:
		s, _ := apiKeySchemeForHeader("Api-Key")
		return s, true
	case schemeXAuthToken:
		s, _ := apiKeySchemeForHeader("X-Auth-Token")
		return s, true
	default:
		return SecurityScheme{}, false
	}
}

func collectSecuritySchemes(routes []Route) []SecurityScheme {
	seen := map[string]SecurityScheme{}
	for _, r := range routes {
		for _, req := range r.Security {
			for name := range req {
				if s, ok := schemeByName(name); ok {
					seen[name] = s
				}
			}
		}
	}
	if len(seen) == 0 {
		return nil
	}
	names := make([]string, 0, len(seen))
	for n := range seen {
		names = append(names, n)
	}
	sort.Strings(names)
	out := make([]SecurityScheme, 0, len(names))
	for _, n := range names {
		out = append(out, seen[n])
	}
	return out
}

func mergeSecurity(a, b []SecurityRequirement) []SecurityRequirement {
	aEmpty, bEmpty := len(a) == 0, len(b) == 0
	if aEmpty && bEmpty {
		return nil
	}
	var reqs []SecurityRequirement
	if aEmpty || bEmpty {
		// Public (no security) OR a protected registration of the same
		// method+path: keep an empty requirement object as an alternative.
		reqs = append(reqs, SecurityRequirement{})
		if aEmpty {
			reqs = append(reqs, b...)
		} else {
			reqs = append(reqs, a...)
		}
	} else {
		reqs = append(reqs, a...)
		reqs = append(reqs, b...)
	}
	return uniqueSecurityReqs(reqs)
}

func uniqueSecurityReqs(reqs []SecurityRequirement) []SecurityRequirement {
	seen := map[string]SecurityRequirement{}
	for _, req := range reqs {
		keys := make([]string, 0, len(req))
		for k := range req {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		id := strings.Join(keys, "\x00")
		if _, ok := seen[id]; ok {
			continue
		}
		if len(req) == 0 {
			seen[id] = SecurityRequirement{}
			continue
		}
		seen[id] = req
	}
	ids := make([]string, 0, len(seen))
	for id := range seen {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	out := make([]SecurityRequirement, 0, len(ids))
	for _, id := range ids {
		out = append(out, seen[id])
	}
	return out
}

func isAuthPrefixLiteral(s string) (bearer, basic bool) {
	s = strings.TrimSpace(s)
	low := strings.ToLower(s)
	switch {
	case low == "bearer" || strings.HasPrefix(low, "bearer"):
		return true, false
	case low == "basic" || strings.HasPrefix(low, "basic"):
		return false, true
	default:
		return false, false
	}
}
