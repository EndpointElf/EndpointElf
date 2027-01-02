package extract

import (
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"golang.org/x/tools/go/packages"
)

const (
	schemeBearerAuth   = "bearerAuth"
	schemeBasicAuth    = "basicAuth"
	schemeAPIKeyAuth   = "apiKeyAuth"
	schemeAPIKey       = "apiKey"
	schemeXAuthToken   = "xAuthToken"
	schemeCookieAuth   = "cookieAuth"
	cookieSchemePrefix = "cookie:"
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
	info.sequentialAuth = info.sequentialAuth || src.sequentialAuth
}

func finishRoute(r Route, info handlerInfo) Route {
	r.Params = applyFormQueryRequired(r.Params, r.Method)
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
		if !info.sequentialAuth {
			if alts := gateAlternativesFromInfo(info); len(alts) > 0 {
				gates = [][]SecurityRequirement{alts}
			}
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
		gates, skipped, writerSkipped, liveUnsupported := p.sequentialAuthRejectGates(b.pkg, requestPathBlock(b.body), filterMethod)
		// A sequential scan that missed an inspector-observed scheme is
		// incomplete. Keep the inspector's OR alternatives rather than
		// dropping schemes or promoting conditional alternatives to AND.
		// Schemes sequential considered on a reachable if and rejected as
		// not a pure auth gate (unrelated `ok`, writer/local headers) are
		// not misses when sequential also found other gates. An empty
		// sequential result wins only when inspector schemes were skipped
		// because the 401/403 does not hit the live writer: the inspector
		// must not re-introduce that dropped gate. Impure / multi-scheme
		// ifs with no sequential gates still fall through to inspector OR.
		// A private-writer skip must not suppress inspector fallback when
		// the same scheme also has a live but unsupported rejection.
		if sequentialCoversInspector(gates, skipped, writerSkipped, liveUnsupported, *info) {
			info.securityGates = append(append([][]SecurityRequirement(nil), info.securityGates...), gates...)
			if len(gates) > 0 {
				info.sequentialAuth = true
				return
			}
			if sequentialCoversInspector(nil, writerSkipped, writerSkipped, liveUnsupported, *info) && len(schemesFromInfo(*info)) > 0 {
				info.sequentialAuth = true
				return
			}
			continue
		}
	}
	alts := gateAlternativesFromInfo(*info)
	if len(alts) == 0 {
		return
	}
	info.securityGates = append(info.securityGates, alts)
}

func sequentialCoversInspector(gates [][]SecurityRequirement, skipped, writerSkipped, liveUnsupported map[string]bool, info handlerInfo) bool {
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
		if s.Name == "" {
			continue
		}
		if found[s.Name] {
			continue
		}
		// A private-writer skip must not suppress inspector fallback when
		// the same scheme also has a live but unsupported rejection.
		if skipped[s.Name] && !(writerSkipped[s.Name] && liveUnsupported[s.Name]) {
			continue
		}
		return false
	}
	return true
}

// sequentialAuthRejectGates reports independent early-reject checks on
// different auth headers in one body, each returning 401/403, with no OR
// combining them. Reachable checks are AND gates. A body that OR-combines
// schemes in one condition is left to gateAlternativesFromInfo. Only checks
// reachable for filterMethod that apply on every successful path are
// included, plus unconditional helper calls.
func (p *Program) sequentialAuthRejectGates(pkg *packages.Package, body *ast.BlockStmt, filterMethod string) (gates [][]SecurityRequirement, skipped, writerSkipped, liveUnsupported map[string]bool) {
	skipped = map[string]bool{}
	writerSkipped = map[string]bool{}
	liveUnsupported = map[string]bool{}
	if body == nil {
		return nil, skipped, writerSkipped, liveUnsupported
	}
	live := p.liveResponseWriters(pkg, body)
	gates, orAbort := p.collectAuthRejectGates(pkg, body.List, filterMethod, 0, map[token.Pos]bool{}, skipped, writerSkipped, liveUnsupported, live)
	if orAbort {
		return nil, skipped, writerSkipped, liveUnsupported
	}
	return gates, skipped, writerSkipped, liveUnsupported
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

func (p *Program) collectAuthRejectGates(pkg *packages.Package, stmts []ast.Stmt, filterMethod string, depth int, seen map[token.Pos]bool, skipped, writerSkipped, liveUnsupported map[string]bool, live *liveWriters) (gates [][]SecurityRequirement, orAbort bool) {
	if p == nil || depth > maxHandlerDepth {
		return nil, false
	}
	for _, stmt := range stmts {
		switch s := stmt.(type) {
		case *ast.IfStmt:
			if s.Init != nil {
				p.applyLiveWriterStmt(pkg, s.Init, live, depth)
			}
			reach := p.condMethodReachable(pkg, s.Cond, filterMethod)
			switch reach {
			case triFalse:
				if s.Else != nil {
					nested, abort := p.collectAuthRejectGates(pkg, elseStmts(s.Else), filterMethod, depth, seen, skipped, writerSkipped, liveUnsupported, live)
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
					p.noteFailedSequentialGate(pkg, s, skipped, writerSkipped, liveUnsupported, live)
				}
				if s.Body != nil {
					nested, nAbort := p.collectAuthRejectGates(pkg, s.Body.List, filterMethod, depth, seen, skipped, writerSkipped, liveUnsupported, live)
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
					p.noteFailedSequentialGate(pkg, s, skipped, writerSkipped, liveUnsupported, live)
					nested, nAbort, walked := p.cookieFallbackAuthRejectGates(pkg, s, filterMethod, depth, seen, skipped, writerSkipped, liveUnsupported, live)
					if nAbort {
						return nil, true
					}
					if walked {
						gates = append(gates, nested...)
					}
				}
				p.joinLiveWriterIf(pkg, s, live, depth)
			}
		case *ast.BlockStmt:
			nested, abort := p.collectAuthRejectGates(pkg, s.List, filterMethod, depth, seen, skipped, writerSkipped, liveUnsupported, live)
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
			gates = append(gates, p.helperAuthRejectGates(pkg, call, filterMethod, depth, seen, skipped, writerSkipped, liveUnsupported, live)...)
		}
	}
	return gates, false
}

// cookieFallbackAuthRejectGates walks the body of a pure cookie/session
// emptiness check that does not itself 401/403. Nested rejects after a
// missing user value (profile fallback, and similar) still require the
// session cookie; a nested reject that reads a different cookie is an
// alternative. Optional Get/Save error paths have no cookie scheme and
// are not walked.
func (p *Program) cookieFallbackAuthRejectGates(pkg *packages.Package, ifs *ast.IfStmt, filterMethod string, depth int, seen map[token.Pos]bool, skipped, writerSkipped, liveUnsupported map[string]bool, live *liveWriters) (gates [][]SecurityRequirement, orAbort bool, walked bool) {
	if ifs == nil || ifs.Body == nil {
		return nil, false, false
	}
	schemes, _ := p.ifAuthSchemes(pkg, ifs)
	if !hasCookieScheme(schemes) || !p.ifIsPureAuthReject(pkg, ifs, filterMethod) {
		return nil, false, false
	}
	nested, abort := p.collectAuthRejectGates(pkg, ifs.Body.List, filterMethod, depth, seen, skipped, writerSkipped, liveUnsupported, live.clone())
	if abort {
		return nil, true, true
	}
	if len(nested) == 0 {
		return nil, false, true
	}
	outer, ok := p.ifMissingAuthReqs(pkg, ifs, filterMethod)
	if !ok || len(outer) == 0 {
		outer = schemesAsORGate(schemes)
	}
	merged := uniqueSecurityReqs(append(outer, andSecurityGates(nested)...))
	if len(merged) == 0 {
		return nil, false, true
	}
	return [][]SecurityRequirement{merged}, false, true
}

func hasCookieScheme(schemes []string) bool {
	for _, s := range schemes {
		if _, ok := cookieNameFromSchemeKey(s); ok {
			return true
		}
	}
	return false
}

func (p *Program) noteFailedSequentialGate(pkg *packages.Package, ifs *ast.IfStmt, skipped, writerSkipped, liveUnsupported map[string]bool, live *liveWriters) {
	p.noteSkippedAuthSchemes(pkg, ifs, skipped)
	if p.blockRejectsOnlyPrivateWriter(pkg, ifs.Body, live) {
		p.noteSkippedAuthSchemes(pkg, ifs, writerSkipped)
		return
	}
	if p.blockWritesLiveAuthReject(pkg, ifs.Body, live) {
		p.noteSkippedAuthSchemes(pkg, ifs, liveUnsupported)
	}
}

func (p *Program) helperAuthRejectGates(pkg *packages.Package, call *ast.CallExpr, filterMethod string, depth int, seen map[token.Pos]bool, skipped, writerSkipped, liveUnsupported map[string]bool, live *liveWriters) [][]SecurityRequirement {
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
		nested, abort := p.collectAuthRejectGates(bodyPkg, body.List, filterMethod, depth+1, localSeen, skipped, writerSkipped, liveUnsupported, calleeLive)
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

func (p *Program) ifSequentialGate(pkg *packages.Package, ifs *ast.IfStmt, filterMethod string, live *liveWriters) (gate []SecurityRequirement, ok bool, orAbort bool) {
	if ifs == nil {
		return nil, false, false
	}
	schemes, orCombined := p.ifAuthSchemes(pkg, ifs)
	reject := p.blockWritesAuthReject(pkg, ifs.Body, live)
	if !hasCookieScheme(schemes) {
		if orCombined && len(schemes) > 1 {
			if !reject {
				return nil, false, false
			}
			return nil, false, true
		}
		if !reject {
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
	if !reject {
		return nil, false, false
	}
	if !p.ifIsPureAuthReject(pkg, ifs, filterMethod) {
		return nil, false, false
	}
	reqs, ok := p.ifMissingAuthReqs(pkg, ifs, filterMethod)
	if !ok || len(reqs) == 0 {
		return nil, false, false
	}
	return reqs, true, false
}

func (p *Program) ifMissingAuthReqs(pkg *packages.Package, ifs *ast.IfStmt, filterMethod string) ([]SecurityRequirement, bool) {
	if ifs == nil {
		return nil, false
	}
	if reqs, ok := p.exprMissingAuthReqs(pkg, ifs.Cond, filterMethod); ok && len(reqs) > 0 {
		return minimizeSecurityReqs(reqs), true
	}
	if ifs.Init != nil && p.isOKAuthCheck(pkg, ifs.Cond, ifs.Init) {
		schemes, _ := p.stmtAuthSchemes(pkg, ifs.Init)
		reqs, ok := schemesToMissingReqs(schemes)
		if ok {
			return minimizeSecurityReqs(reqs), true
		}
	}
	return nil, false
}

// exprMissingAuthReqs maps a missing-credential condition to OpenAPI
// security: AND of missing checks is alternatives; OR of missing checks
// is one requirement containing every scheme.
func (p *Program) exprMissingAuthReqs(pkg *packages.Package, expr ast.Expr, filterMethod string) ([]SecurityRequirement, bool) {
	if expr == nil {
		return nil, false
	}
	switch e := unparen(expr).(type) {
	case *ast.BinaryExpr:
		switch e.Op { //nolint:exhaustive // other operators are not missing-credential checks
		case token.LAND:
			lTauto := p.condMethodReachable(pkg, e.X, filterMethod)
			rTauto := p.condMethodReachable(pkg, e.Y, filterMethod)
			switch {
			case lTauto == triTrue:
				return p.exprMissingAuthReqs(pkg, e.Y, filterMethod)
			case rTauto == triTrue:
				return p.exprMissingAuthReqs(pkg, e.X, filterMethod)
			}
			l, lok := p.exprMissingAuthReqs(pkg, e.X, filterMethod)
			r, rok := p.exprMissingAuthReqs(pkg, e.Y, filterMethod)
			if !lok || !rok {
				return nil, false
			}
			return uniqueSecurityReqs(append(l, r...)), true
		case token.LOR:
			l, lok := p.exprMissingAuthReqs(pkg, e.X, filterMethod)
			r, rok := p.exprMissingAuthReqs(pkg, e.Y, filterMethod)
			if !lok || !rok {
				return nil, false
			}
			return uniqueSecurityReqs(andTwoGates(l, r)), true
		case token.EQL, token.NEQ:
			if p.isMethodComparison(pkg, e) || !p.isAuthMissingCompare(pkg, e) {
				return nil, false
			}
			return schemesToMissingReqs(p.authSchemesFromValue(pkg, p.authMissingCompareValue(pkg, e)))
		default:
			return nil, false
		}
	case *ast.UnaryExpr:
		if e.Op != token.NOT {
			return nil, false
		}
		inner := unparen(e.X)
		if call, ok := inner.(*ast.CallExpr); ok {
			return schemesToMissingReqs(p.authSchemesFromCall(pkg, call))
		}
		if id, ok := inner.(*ast.Ident); ok {
			return schemesToMissingReqs(p.authSchemesFromIdent(pkg, id))
		}
		return nil, false
	case *ast.CallExpr:
		if p.isErrorsIsNoCookieCall(pkg, e) {
			return schemesToMissingReqs(p.authSchemesFromValue(pkg, e.Args[0]))
		}
		return nil, false
	default:
		return nil, false
	}
}

func schemesToMissingReqs(schemes []string) ([]SecurityRequirement, bool) {
	schemes = uniqueStrings(schemes)
	if len(schemes) == 0 {
		return nil, false
	}
	if len(schemes) == 1 {
		return []SecurityRequirement{{schemes[0]: {}}}, true
	}
	if onlyCookieSchemes(schemes) {
		return schemesAsORGate(schemes), true
	}
	return nil, false
}

func minimizeSecurityReqs(reqs []SecurityRequirement) []SecurityRequirement {
	reqs = uniqueSecurityReqs(reqs)
	var out []SecurityRequirement
	for i, a := range reqs {
		drop := false
		for j, b := range reqs {
			if i == j {
				continue
			}
			if reqSubset(b, a) && len(b) < len(a) {
				drop = true
				break
			}
		}
		if !drop {
			out = append(out, a)
		}
	}
	return uniqueSecurityReqs(out)
}

func reqSubset(a, b SecurityRequirement) bool {
	for k := range a {
		if _, ok := b[k]; !ok {
			return false
		}
	}
	return true
}

func schemesAsORGate(schemes []string) []SecurityRequirement {
	reqs := make([]SecurityRequirement, 0, len(schemes))
	for _, s := range schemes {
		if s == "" {
			continue
		}
		reqs = append(reqs, SecurityRequirement{s: {}})
	}
	return uniqueSecurityReqs(reqs)
}

func distinctAuthSchemes(a, b []string) bool {
	if len(a) == 0 || len(b) == 0 {
		return false
	}
	return !schemeSetSubset(a, b) && !schemeSetSubset(b, a)
}

func schemeSetSubset(a, b []string) bool {
	mb := make(map[string]bool, len(b))
	for _, s := range b {
		mb[s] = true
	}
	for _, s := range a {
		if !mb[s] {
			return false
		}
	}
	return true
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
		if as, ok := n.(*ast.AssignStmt); ok {
			for _, rhs := range as.Rhs {
				s, o := p.exprAuthSchemes(pkg, rhs)
				schemes = append(schemes, s...)
				orCombined = orCombined || o
			}
			return false
		}
		if vs, ok := n.(*ast.ValueSpec); ok {
			for _, v := range vs.Values {
				s, o := p.exprAuthSchemes(pkg, v)
				schemes = append(schemes, s...)
				orCombined = orCombined || o
			}
			return false
		}
		e, ok := n.(ast.Expr)
		if !ok {
			return true
		}
		s, o := p.exprAuthSchemes(pkg, e)
		schemes = append(schemes, s...)
		orCombined = orCombined || o
		return false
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

func (p *Program) blockWritesAuthReject(pkg *packages.Package, body *ast.BlockStmt, live *liveWriters) bool {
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

// blockRejectsOnlyPrivateWriter reports that the body writes an auth reject
// status to a non-live writer and never to a live one. Nested or return-less
// live rejects are unsupported gate structure, not private-writer evidence.
func (p *Program) blockRejectsOnlyPrivateWriter(pkg *packages.Package, body *ast.BlockStmt, live *liveWriters) bool {
	if body == nil {
		return false
	}
	sawLive := false
	sawPrivate := false
	ast.Inspect(body, func(n ast.Node) bool {
		if n == nil {
			return false
		}
		if _, ok := n.(*ast.FuncLit); ok {
			return false
		}
		es, ok := n.(*ast.ExprStmt)
		if !ok {
			return true
		}
		w := p.authRejectWriter(pkg, callExprOf(es.X))
		if w == nil {
			return true
		}
		if p.exprIsLiveWriter(pkg, w, live) {
			sawLive = true
		} else {
			sawPrivate = true
		}
		return true
	})
	return sawPrivate && !sawLive
}

func (p *Program) blockWritesLiveAuthReject(pkg *packages.Package, body *ast.BlockStmt, live *liveWriters) bool {
	if body == nil {
		return false
	}
	sawLive := false
	ast.Inspect(body, func(n ast.Node) bool {
		if n == nil || sawLive {
			return false
		}
		if _, ok := n.(*ast.FuncLit); ok {
			return false
		}
		es, ok := n.(*ast.ExprStmt)
		if !ok {
			return true
		}
		w := p.authRejectWriter(pkg, callExprOf(es.X))
		if w == nil {
			return true
		}
		if p.exprIsLiveWriter(pkg, w, live) {
			sawLive = true
			return false
		}
		return true
	})
	return sawLive
}

func callExprOf(expr ast.Expr) *ast.CallExpr {
	call, _ := unparen(expr).(*ast.CallExpr)
	return call
}

func (p *Program) callWritesAuthReject(pkg *packages.Package, call *ast.CallExpr, live *liveWriters) bool {
	w := p.authRejectWriter(pkg, call)
	if w == nil {
		return false
	}
	return p.exprIsLiveWriter(pkg, w, live)
}

func (p *Program) authRejectWriter(pkg *packages.Package, call *ast.CallExpr) ast.Expr {
	if call == nil {
		return nil
	}
	sc := p.resolveCall(pkg, call)
	if sc.Name == "Error" && sc.PkgPath == pkgNetHTTP && len(call.Args) >= 3 {
		if p.isAuthRejectStatus(pkg, call.Args[2]) {
			return call.Args[0]
		}
		return nil
	}
	sel, ok := unparen(call.Fun).(*ast.SelectorExpr)
	if !ok || sel.Sel == nil {
		return nil
	}
	switch sel.Sel.Name {
	case "WriteHeader":
		if len(call.Args) >= 1 && p.isAuthRejectStatus(pkg, call.Args[0]) {
			return sel.X
		}
	case "AbortWithStatus", "AbortWithStatusJSON", "AbortWithError":
		if len(call.Args) >= 1 && p.isAuthRejectStatus(pkg, call.Args[0]) {
			return sel.X
		}
	}
	return nil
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
	fn := p.stringsFunc(pkg, call)
	if fn == nil {
		return false
	}
	switch fn.Name() {
	case "HasPrefix", "TrimPrefix", "Cut", "CutPrefix":
		return true
	default:
		return false
	}
}

func (p *Program) stringsFunc(pkg *packages.Package, call *ast.CallExpr) *types.Func {
	if call == nil || pkg == nil || pkg.TypesInfo == nil {
		return nil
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
	if !ok || fn == nil || fn.Pkg() == nil || fn.Pkg().Path() != pkgStrings {
		return nil
	}
	return fn
}

func (p *Program) stringNormalizationArg(pkg *packages.Package, call *ast.CallExpr) (ast.Expr, bool) {
	if call == nil || len(call.Args) < 1 {
		return nil, false
	}
	fn := p.stringsFunc(pkg, call)
	if fn == nil {
		return nil, false
	}
	switch fn.Name() {
	case "TrimSpace", "Trim", "TrimLeft", "TrimRight", "TrimPrefix", "TrimSuffix",
		"ToLower", "ToUpper", "ToValidUTF8", "Clone":
		return call.Args[0], true
	default:
		return nil, false
	}
}

func (p *Program) isSelfStringNormalization(pkg *packages.Package, obj types.Object, init ast.Expr) bool {
	if obj == nil || init == nil {
		return false
	}
	arg, ok := p.stringNormalizationArg(pkg, callExprOf(init))
	if !ok {
		return false
	}
	return p.objectOf(pkg, unparen(arg)) == obj
}

type writerField struct {
	root types.Object
	path string
}

// liveWriters tracks which ResponseWriter values still write to the
// client. Object keys are local writer variables. Field keys are
// (instance, field path) so a.W and b.W stay independent. ptrs maps a
// pointer variable to the locations it may alias (root plus field path),
// so p := &a; p.W invalidates a.W and p := &a.H; p.W invalidates a.H.W.
// After a join of distinct targets, ptrs holds every possible location
// and matching live fields are also stored on the pointer itself.
type liveWriters struct {
	objs   map[types.Object]bool
	fields map[writerField]bool
	ptrs   map[types.Object][]writerField
}

func newLiveWriters() *liveWriters {
	return &liveWriters{
		objs:   map[types.Object]bool{},
		fields: map[writerField]bool{},
		ptrs:   map[types.Object][]writerField{},
	}
}

func (s *liveWriters) clone() *liveWriters {
	out := newLiveWriters()
	if s == nil {
		return out
	}
	out.copyFrom(s)
	return out
}

func (s *liveWriters) copyFrom(src *liveWriters) {
	if s == nil || src == nil {
		return
	}
	s.objs = make(map[types.Object]bool, len(src.objs))
	for k, v := range src.objs {
		s.objs[k] = v
	}
	s.fields = make(map[writerField]bool, len(src.fields))
	for k, v := range src.fields {
		s.fields[k] = v
	}
	s.ptrs = make(map[types.Object][]writerField, len(src.ptrs))
	for k, v := range src.ptrs {
		s.ptrs[k] = append([]writerField(nil), v...)
	}
}

func joinLiveWriters(a, b *liveWriters) *liveWriters {
	out := newLiveWriters()
	if a == nil || b == nil {
		return out
	}
	for k, v := range a.objs {
		if v && b.objs[k] {
			out.objs[k] = true
		}
	}
	seen := make(map[writerField]struct{}, len(a.fields)+len(b.fields))
	for k := range a.fields {
		seen[k] = struct{}{}
	}
	for k := range b.fields {
		seen[k] = struct{}{}
	}
	for k := range seen {
		av, aok := a.fields[k]
		bv, bok := b.fields[k]
		if av && bv {
			out.fields[k] = true
			continue
		}
		// Keep explicit false so exprIsLiveWriterAt does not fall back to a
		// live parent wrapper after one branch overwrote the field.
		if (aok && !av) || (bok && !bv) {
			out.fields[k] = false
		}
	}
	seenPtrs := make(map[types.Object]struct{}, len(a.ptrs)+len(b.ptrs))
	for k := range a.ptrs {
		seenPtrs[k] = struct{}{}
	}
	for k := range b.ptrs {
		seenPtrs[k] = struct{}{}
	}
	for k := range seenPtrs {
		av, aok := a.ptrs[k]
		bv, bok := b.ptrs[k]
		if !aok || !bok {
			continue
		}
		merged := mergePtrTargets(av, bv)
		if len(merged) == 0 {
			continue
		}
		out.ptrs[k] = merged
		if len(merged) == 1 {
			continue
		}
		promoteJoinedPtrFields(out, k, av, bv, a, b)
	}
	return out
}

func mergePtrTargets(a, b []writerField) []writerField {
	seen := make(map[writerField]struct{}, len(a)+len(b))
	out := make([]writerField, 0, len(a)+len(b))
	for _, loc := range a {
		if loc.root == nil {
			continue
		}
		if _, ok := seen[loc]; ok {
			continue
		}
		seen[loc] = struct{}{}
		out = append(out, loc)
	}
	for _, loc := range b {
		if loc.root == nil {
			continue
		}
		if _, ok := seen[loc]; ok {
			continue
		}
		seen[loc] = struct{}{}
		out = append(out, loc)
	}
	return out
}

func promoteJoinedPtrFields(out *liveWriters, ptr types.Object, aLocs, bLocs []writerField, a, b *liveWriters) {
	if out == nil || ptr == nil || a == nil || b == nil {
		return
	}
	rels := map[string]struct{}{}
	collectPromotablePtrRels(rels, ptr, aLocs, a)
	collectPromotablePtrRels(rels, ptr, bLocs, b)
	for rel := range rels {
		if ptrFieldLiveOn(a, ptr, aLocs, rel) && ptrFieldLiveOn(b, ptr, bLocs, rel) {
			out.fields[writerField{root: ptr, path: rel}] = true
		}
	}
}

func collectPromotablePtrRels(rels map[string]struct{}, ptr types.Object, locs []writerField, st *liveWriters) {
	if st == nil || rels == nil {
		return
	}
	for k, v := range st.fields {
		if !v {
			continue
		}
		if k.root == ptr && k.path != "" {
			rels[k.path] = struct{}{}
			continue
		}
		for _, loc := range locs {
			if loc.root == nil || k.root != loc.root {
				continue
			}
			rel, ok := fieldPathUnder(k.path, loc.path)
			if ok && rel != "" {
				rels[rel] = struct{}{}
			}
		}
	}
}

func ptrFieldLiveOn(st *liveWriters, ptr types.Object, locs []writerField, rel string) bool {
	if st == nil || rel == "" {
		return false
	}
	if st.fields[writerField{root: ptr, path: rel}] {
		return true
	}
	if len(locs) == 0 {
		return false
	}
	for _, loc := range locs {
		if loc.root == nil || !st.fields[writerField{root: loc.root, path: joinFieldPath(loc.path, rel)}] {
			return false
		}
	}
	return true
}

func joinFieldPath(prefix, rel string) string {
	if rel == "" {
		return prefix
	}
	if prefix == "" {
		return rel
	}
	if strings.HasPrefix(rel, ".") {
		return prefix + rel
	}
	return prefix + "." + rel
}

func (s *liveWriters) empty() bool {
	return s == nil || (len(s.objs) == 0 && len(s.fields) == 0)
}

func isPointerToStruct(t types.Type) bool {
	if t == nil {
		return false
	}
	ptr, ok := types.Unalias(t).(*types.Pointer)
	if !ok {
		return false
	}
	_, ok = deref(ptr.Elem()).Underlying().(*types.Struct)
	return ok
}

func (p *Program) liveResponseWriters(pkg *packages.Package, body *ast.BlockStmt) *liveWriters {
	live := newLiveWriters()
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
		live.objs[obj] = true
	}
	if decl, ok := fn.(*ast.FuncDecl); ok {
		if recv := methodRecvObj(pkg, decl); recv != nil && isLiveWriterType(recv.Type()) {
			live.objs[recv] = true
		}
	}
	p.collectLiveWriterAliases(pkg, fn, body, live)
	return live
}

func (p *Program) calleeLiveWriters(callPkg, bodyPkg *packages.Package, call *ast.CallExpr, fn ast.Node, callerLive *liveWriters) *liveWriters {
	live := callerLive.clone()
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
		p.bindCalleeWriterArg(callPkg, params[idx], arg, callerLive, live)
		if !isLiveWriterType(params[idx].Type()) {
			continue
		}
		if p.exprIsLiveWriter(callPkg, arg, callerLive) {
			live.objs[params[idx]] = true
		}
	}
	if sel, ok := unparen(call.Fun).(*ast.SelectorExpr); ok && p.exprIsLiveWriter(callPkg, sel.X, callerLive) {
		if decl, ok := fn.(*ast.FuncDecl); ok {
			if recv := methodRecvObj(bodyPkg, decl); recv != nil && isLiveWriterType(recv.Type()) {
				live.objs[recv] = true
			}
		}
	}
	p.collectLiveWriterAliases(bodyPkg, fn, funcBodyOf(fn), live)
	return live
}

func (p *Program) collectLiveWriterAliases(pkg *packages.Package, fn ast.Node, body *ast.BlockStmt, live *liveWriters) {
	if body == nil || live == nil {
		return
	}
	mark := func(lhs ast.Expr, rhs ast.Expr) bool {
		p.notePtrAlias(pkg, lhs, rhs, live)
		if !p.exprIsLiveWriter(pkg, rhs, live) {
			return false
		}
		return p.markLiveWriterLoc(pkg, lhs, live)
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

func (p *Program) markLiveWriterLoc(pkg *packages.Package, lhs ast.Expr, live *liveWriters) bool {
	if live == nil {
		return false
	}
	root, path, ok := p.writerLoc(pkg, lhs, live)
	if !ok || root == nil {
		return false
	}
	if path != "" {
		key := writerField{root: root, path: path}
		if live.fields[key] {
			return false
		}
		live.fields[key] = true
		return true
	}
	if !isLiveWriterType(root.Type()) || live.objs[root] {
		return false
	}
	live.objs[root] = true
	return true
}

func (p *Program) exprIsLiveWriter(pkg *packages.Package, expr ast.Expr, live *liveWriters) bool {
	if !p.exprIsLiveWriterAt(pkg, expr, live, 0) {
		return false
	}
	return p.writeHeaderHitsLiveWriter(pkg, p.typeOf(pkg, expr))
}

func (p *Program) applyLiveWriterDecl(pkg *packages.Package, stmt *ast.DeclStmt, live *liveWriters) {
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

func (p *Program) applyLiveWriterAssign(pkg *packages.Package, stmt *ast.AssignStmt, live *liveWriters) {
	if stmt == nil || live == nil {
		return
	}
	if len(stmt.Rhs) == 1 && len(stmt.Lhs) > 1 {
		return
	}
	type pair struct {
		lhs     ast.Expr
		rhs     ast.Expr
		root    types.Object
		path    string
		ok      bool
		rhsLive bool
		rhsPtr  []writerField
	}
	pairs := make([]pair, 0, len(stmt.Rhs))
	for i, rhs := range stmt.Rhs {
		if i >= len(stmt.Lhs) {
			continue
		}
		lhs := stmt.Lhs[i]
		root, path, ok := p.writerLoc(pkg, lhs, live)
		pairs = append(pairs, pair{
			lhs:     lhs,
			rhs:     rhs,
			root:    root,
			path:    path,
			ok:      ok,
			rhsLive: p.exprIsLiveWriter(pkg, rhs, live),
			rhsPtr:  p.ptrAliasTargets(pkg, rhs, live),
		})
	}
	src := live.clone()
	for _, pr := range pairs {
		p.setPtrAlias(pkg, pr.lhs, pr.rhsPtr, live)
		if pr.ok {
			p.setLiveWriterLocLive(pr.root, pr.path, pr.rhsLive, live)
			if pr.path == "" {
				p.copyWriterFieldsTo(pkg, pr.root, pr.rhs, src, live)
				p.syncJoinedPtrFields(pr.root, "", live)
			}
		}
	}
}

func (p *Program) setLiveWriterAlias(pkg *packages.Package, lhs, rhs ast.Expr, live *liveWriters) {
	p.setPtrAlias(pkg, lhs, p.ptrAliasTargets(pkg, rhs, live), live)
	p.setLiveWriterAliasLive(pkg, lhs, p.exprIsLiveWriter(pkg, rhs, live), live)
	root, path, ok := p.writerLoc(pkg, lhs, live)
	if ok && path == "" {
		p.copyWriterFieldsTo(pkg, root, rhs, live, live)
		p.syncJoinedPtrFields(root, "", live)
	}
}

func (p *Program) setLiveWriterAliasLive(pkg *packages.Package, lhs ast.Expr, rhsLive bool, live *liveWriters) {
	if live == nil {
		return
	}
	root, path, ok := p.writerLoc(pkg, lhs, live)
	if !ok {
		return
	}
	p.setLiveWriterLocLive(root, path, rhsLive, live)
}

func (p *Program) setLiveWriterLocLive(root types.Object, path string, rhsLive bool, live *liveWriters) {
	if live == nil || root == nil {
		return
	}
	if path == "" {
		live.clearFieldsUnder(root, "")
	}
	p.storeLiveWriterLoc(root, path, rhsLive, live)
	locs := live.ptrs[root]
	multi := len(locs) > 1
	// A live write through a joined pointer is a weak update: p.W = w
	// does not mean every possible target was written. Conservative
	// kills (rhsLive == false) still invalidate every target.
	if path != "" && (!multi || !rhsLive) {
		for _, loc := range locs {
			if loc.root == nil {
				continue
			}
			tpath := joinFieldPath(loc.path, path)
			p.storeLiveWriterLoc(loc.root, tpath, rhsLive, live)
			p.syncJoinedPtrFields(loc.root, tpath, live)
		}
	}
	if multi && rhsLive && path != "" {
		return
	}
	// Whole-value replacement clears fields first; the caller copies
	// snapshotted RHS fields onto the destination and then syncs.
	if path == "" {
		return
	}
	p.syncJoinedPtrFields(root, path, live)
}

func (s *liveWriters) clearFieldsUnder(root types.Object, prefix string) {
	if s == nil || root == nil {
		return
	}
	for k := range s.fields {
		if k.root != root {
			continue
		}
		if prefix == "" {
			s.fields[k] = false
			continue
		}
		if k.path == prefix {
			s.fields[k] = false
			continue
		}
		if rel, ok := fieldPathUnder(k.path, prefix); ok && rel != "" {
			s.fields[k] = false
		}
	}
}

func ptrTargetsFieldLive(st *liveWriters, locs []writerField, rel string) bool {
	if st == nil || rel == "" || len(locs) == 0 {
		return false
	}
	for _, loc := range locs {
		if loc.root == nil || !st.fields[writerField{root: loc.root, path: joinFieldPath(loc.path, rel)}] {
			return false
		}
	}
	return true
}

func (p *Program) storeLiveWriterLoc(root types.Object, path string, rhsLive bool, live *liveWriters) {
	if live == nil || root == nil {
		return
	}
	if path != "" {
		live.fields[writerField{root: root, path: path}] = rhsLive
		return
	}
	if !isLiveWriterType(root.Type()) {
		return
	}
	live.objs[root] = rhsLive
}

func (p *Program) syncJoinedPtrFields(root types.Object, path string, live *liveWriters) {
	if live == nil || root == nil {
		return
	}
	for ptr, locs := range live.ptrs {
		if len(locs) < 2 {
			continue
		}
		if ptr == root {
			if path != "" {
				live.fields[writerField{root: ptr, path: path}] = ptrTargetsFieldLive(live, locs, path)
			}
			continue
		}
		written := writerField{root: root, path: path}
		if path == "" {
			if !ptrAliasesRoot(locs, root) {
				continue
			}
			for k := range live.fields {
				if k.root != ptr || k.path == "" {
					continue
				}
				storeJoinedPtrField(live, ptr, k.path, locs, written)
			}
			continue
		}
		for _, loc := range locs {
			if loc.root != root {
				continue
			}
			rel, ok := fieldPathUnder(path, loc.path)
			if !ok || rel == "" {
				continue
			}
			storeJoinedPtrField(live, ptr, rel, locs, written)
		}
	}
}

func storeJoinedPtrField(live *liveWriters, ptr types.Object, rel string, locs []writerField, written writerField) {
	if live == nil || ptr == nil || rel == "" {
		return
	}
	key := writerField{root: ptr, path: rel}
	computed := ptrTargetsFieldLive(live, locs, rel)
	if computed {
		live.fields[key] = true
		return
	}
	// A live write to one possible target must not kill an already-live
	// pointer field. A private writer on a possible target still does.
	if live.fields[key] && joinedTargetFieldLive(live, locs, written, rel) {
		return
	}
	live.fields[key] = false
}

// joinedTargetFieldLive reports whether every pointer target affected by
// written still has rel live. Field writes match the complete written
// location so a live sibling under the same root cannot preserve stale
// pointer provenance. Whole-value replacement (written.path == "") checks
// every loc under that root.
func joinedTargetFieldLive(live *liveWriters, locs []writerField, written writerField, rel string) bool {
	if live == nil || written.root == nil || rel == "" {
		return false
	}
	any := false
	for _, loc := range locs {
		if !locAffectedByWrite(loc, rel, written) {
			continue
		}
		any = true
		if !live.fields[writerField{root: loc.root, path: joinFieldPath(loc.path, rel)}] {
			return false
		}
	}
	return any
}

func locAffectedByWrite(loc writerField, rel string, written writerField) bool {
	if loc.root == nil || loc.root != written.root {
		return false
	}
	fieldPath := joinFieldPath(loc.path, rel)
	if written.path == "" {
		return true
	}
	if written.path == fieldPath {
		return true
	}
	_, ok := fieldPathUnder(fieldPath, written.path)
	return ok
}

func ptrAliasesRoot(locs []writerField, root types.Object) bool {
	for _, loc := range locs {
		if loc.root == root {
			return true
		}
	}
	return false
}

func (p *Program) bindCalleeWriterArg(pkg *packages.Package, param types.Object, arg ast.Expr, caller, callee *liveWriters) {
	if param == nil || callee == nil {
		return
	}
	if locs := p.ptrAliasTargets(pkg, arg, caller); len(locs) > 0 {
		callee.ptrs[param] = locs
	}
	p.copyWriterFieldsTo(pkg, param, arg, caller, callee)
}

func (p *Program) copyWriterFieldsTo(pkg *packages.Package, dst types.Object, rhs ast.Expr, srcLive, dstLive *liveWriters) {
	if dst == nil || srcLive == nil || dstLive == nil {
		return
	}
	if lit, ok := unparen(rhs).(*ast.CompositeLit); ok {
		p.copyCompositeWriterFields(pkg, dst, lit, srcLive, dstLive)
		return
	}
	srcRoot, srcPath, ok := p.writerLoc(pkg, rhs, srcLive)
	if !ok || srcRoot == nil {
		return
	}
	srcRoot, srcPath = canonWriterLoc(srcRoot, srcPath, srcLive)
	type hit struct {
		path string
		live bool
	}
	var hits []hit
	for k, v := range srcLive.fields {
		if k.root != srcRoot {
			continue
		}
		rel, ok := fieldPathUnder(k.path, srcPath)
		if !ok {
			continue
		}
		hits = append(hits, hit{path: rel, live: v})
	}
	for _, h := range hits {
		dstLive.fields[writerField{root: dst, path: h.path}] = h.live
	}
}

func (p *Program) copyCompositeWriterFields(pkg *packages.Package, dst types.Object, lit *ast.CompositeLit, srcLive, dstLive *liveWriters) {
	if p == nil || dst == nil || lit == nil || dstLive == nil {
		return
	}
	t := p.typeOf(pkg, lit)
	if t == nil {
		return
	}
	st, ok := deref(types.Unalias(t)).Underlying().(*types.Struct)
	if !ok {
		return
	}
	setField := func(name string, val ast.Expr) {
		if name == "" || val == nil {
			return
		}
		dstLive.fields[writerField{root: dst, path: "." + name}] = p.exprIsLiveWriter(pkg, val, srcLive)
	}
	for i, elt := range lit.Elts {
		if kv, ok := elt.(*ast.KeyValueExpr); ok {
			setField(identName(kv.Key), kv.Value)
			continue
		}
		if i < st.NumFields() {
			f := st.Field(i)
			if f != nil {
				setField(f.Name(), elt)
			}
		}
	}
}

func fieldPathUnder(path, prefix string) (string, bool) {
	if prefix == "" {
		return path, true
	}
	if path == prefix {
		return "", true
	}
	if strings.HasPrefix(path, prefix) && len(path) > len(prefix) && path[len(prefix)] == '.' {
		return path[len(prefix):], true
	}
	return "", false
}

func (p *Program) writerLoc(pkg *packages.Package, expr ast.Expr, live *liveWriters) (root types.Object, path string, ok bool) {
	if expr == nil {
		return nil, "", false
	}
	expr = unparen(expr)
	switch e := expr.(type) {
	case *ast.Ident:
		obj := p.objectOf(pkg, e)
		if obj == nil {
			return nil, "", false
		}
		// Do not canonicalize a pointer ident here. Assignment to p replaces
		// the pointer; p.F and *p follow ptrs via canonWriterLoc.
		return obj, "", true
	case *ast.SelectorExpr:
		root, path, ok = p.writerLoc(pkg, e.X, live)
		if !ok || e.Sel == nil || e.Sel.Name == "" {
			return nil, "", false
		}
		root, path = canonWriterLoc(root, path, live)
		return root, path + "." + e.Sel.Name, true
	case *ast.StarExpr:
		root, path, ok = p.writerLoc(pkg, e.X, live)
		if !ok {
			return nil, "", false
		}
		root, path = canonWriterLoc(root, path, live)
		return root, path, true
	default:
		return nil, "", false
	}
}

func canonWriterLoc(root types.Object, path string, live *liveWriters) (types.Object, string) {
	if live == nil || root == nil || path != "" {
		return root, path
	}
	locs := live.ptrs[root]
	if len(locs) == 1 && locs[0].root != nil {
		return locs[0].root, locs[0].path
	}
	return root, path
}

func (p *Program) ptrAliasTargets(pkg *packages.Package, rhs ast.Expr, live *liveWriters) []writerField {
	if rhs == nil {
		return nil
	}
	rhs = unparen(rhs)
	if u, ok := rhs.(*ast.UnaryExpr); ok && u.Op == token.AND {
		root, path, ok := p.writerLoc(pkg, unparen(u.X), live)
		if !ok || root == nil {
			return nil
		}
		root, path = canonWriterLoc(root, path, live)
		return []writerField{{root: root, path: path}}
	}
	id, ok := rhs.(*ast.Ident)
	if !ok {
		return nil
	}
	obj := p.objectOf(pkg, id)
	if obj == nil {
		return nil
	}
	if live != nil {
		if locs := live.ptrs[obj]; len(locs) > 0 {
			return append([]writerField(nil), locs...)
		}
	}
	if isPointerToStruct(obj.Type()) {
		return []writerField{{root: obj}}
	}
	return nil
}

func (p *Program) notePtrAlias(pkg *packages.Package, lhs, rhs ast.Expr, live *liveWriters) {
	p.setPtrAlias(pkg, lhs, p.ptrAliasTargets(pkg, rhs, live), live)
}

func (p *Program) setPtrAlias(pkg *packages.Package, lhs ast.Expr, targets []writerField, live *liveWriters) {
	if live == nil {
		return
	}
	id, ok := unparen(lhs).(*ast.Ident)
	if !ok {
		return
	}
	obj := p.objectOf(pkg, id)
	if obj == nil {
		return
	}
	clean := make([]writerField, 0, len(targets))
	seen := make(map[writerField]struct{}, len(targets))
	for _, loc := range targets {
		if loc.root == nil {
			continue
		}
		if _, ok := seen[loc]; ok {
			continue
		}
		seen[loc] = struct{}{}
		clean = append(clean, loc)
	}
	if len(clean) == 0 {
		delete(live.ptrs, obj)
		return
	}
	live.ptrs[obj] = clean
}

func (p *Program) applyLiveWriterStmt(pkg *packages.Package, stmt ast.Stmt, live *liveWriters, depth int) {
	if stmt == nil || live == nil || depth > maxHandlerDepth {
		return
	}
	switch s := stmt.(type) {
	case *ast.DeclStmt:
		p.applyLiveWriterDecl(pkg, s, live)
	case *ast.AssignStmt:
		p.applyLiveWriterAssign(pkg, s, live)
	case *ast.BlockStmt:
		p.applyLiveWriterStmts(pkg, s.List, live, depth+1)
	case *ast.IfStmt:
		p.joinLiveWriterIf(pkg, s, live, depth)
	}
}

func (p *Program) applyLiveWriterStmts(pkg *packages.Package, stmts []ast.Stmt, live *liveWriters, depth int) {
	if live == nil || depth > maxHandlerDepth {
		return
	}
	for _, stmt := range stmts {
		p.applyLiveWriterStmt(pkg, stmt, live, depth)
	}
}

func (p *Program) joinLiveWriterIf(pkg *packages.Package, ifs *ast.IfStmt, live *liveWriters, depth int) {
	if ifs == nil || live == nil || depth > maxHandlerDepth {
		return
	}
	if ifs.Init != nil {
		p.applyLiveWriterStmt(pkg, ifs.Init, live, depth+1)
	}
	thenLive := live.clone()
	thenRet := false
	if ifs.Body != nil {
		p.applyLiveWriterStmts(pkg, ifs.Body.List, thenLive, depth+1)
		thenRet = stmtsDefinitelyReturn(ifs.Body.List)
	}
	elseLive := live.clone()
	p.applyLiveWriterStmts(pkg, elseStmts(ifs.Else), elseLive, depth+1)
	elseRet := ifs.Else != nil && stmtDefinitelyReturns(ifs.Else)
	switch {
	case thenRet && elseRet:
		return
	case thenRet:
		live.copyFrom(elseLive)
	case elseRet:
		live.copyFrom(thenLive)
	default:
		live.copyFrom(joinLiveWriters(thenLive, elseLive))
	}
}

// writeHeaderHitsLiveWriter reports whether calling WriteHeader on a value
// of t actually writes through to an embedded live ResponseWriter (or is
// the live writer interface itself). A user override that swallows
// WriteHeader is not live; a promoted method or an override that forwards
// to the embedded field is.
func (p *Program) writeHeaderHitsLiveWriter(pkg *packages.Package, t types.Type) bool {
	return p.writeHeaderHitsLiveWriterAt(pkg, t, nil)
}

func (p *Program) writeHeaderHitsLiveWriterAt(pkg *packages.Package, t types.Type, visiting map[*types.Func]bool) bool {
	return p.namedMethodHitsLiveWriterAt(pkg, t, "WriteHeader", visiting)
}

func (p *Program) writeHitsLiveWriterAt(pkg *packages.Package, t types.Type, visiting map[*types.Func]bool) bool {
	return p.namedMethodHitsLiveWriterAt(pkg, t, "Write", visiting)
}

func (p *Program) namedMethodHitsLiveWriterAt(pkg *packages.Package, t types.Type, name string, visiting map[*types.Func]bool) bool {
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
	fn := methodInSet(t, name)
	if fn == nil {
		return false
	}
	if fn.Pkg() != nil {
		switch fn.Pkg().Path() {
		case pkgNetHTTP, pkgGin:
			return true
		}
	}
	return p.methodForwardsWriteHeaderAt(pkg, fn, visiting)
}

func isWriteDestType(t types.Type) bool {
	return isLiveWriterType(t) || methodInSet(t, "Write") != nil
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

// readerFromMethod returns t's ReadFrom method only when it implements
// io.ReaderFrom: ReadFrom(io.Reader) (int64, error).
func readerFromMethod(t types.Type) *types.Func {
	fn := methodInSet(t, "ReadFrom")
	if fn == nil || !isIOReaderFromSig(fn) {
		return nil
	}
	return fn
}

func isIOReaderFromSig(fn *types.Func) bool {
	if fn == nil {
		return false
	}
	sig, ok := fn.Type().(*types.Signature)
	if !ok || sig.Variadic() || sig.Params().Len() != 1 || sig.Results().Len() != 2 {
		return false
	}
	if !isExactIOReaderType(sig.Params().At(0).Type()) {
		return false
	}
	res0 := types.Unalias(sig.Results().At(0).Type())
	b, ok := res0.(*types.Basic)
	if !ok || b.Kind() != types.Int64 {
		return false
	}
	errObj := types.Universe.Lookup("error")
	if errObj == nil {
		return false
	}
	return types.Identical(types.Unalias(sig.Results().At(1).Type()), errObj.Type())
}

func isExactIOReaderType(t types.Type) bool {
	if t == nil {
		return false
	}
	named, ok := types.Unalias(t).(*types.Named)
	if !ok || named.Obj() == nil || named.Obj().Pkg() == nil {
		return false
	}
	return named.Obj().Name() == "Reader" && named.Obj().Pkg().Path() == pkgIO
}

func (p *Program) methodForwardsWriteHeader(pkg *packages.Package, fn *types.Func) bool {
	return p.methodForwardsWriteHeaderAt(pkg, fn, nil)
}

func (p *Program) methodForwardsWriteHeaderAt(pkg *packages.Package, fn *types.Func, visiting map[*types.Func]bool) bool {
	if fn == nil {
		return false
	}
	if p.writeHeaderFwd != nil {
		if v, ok := p.writeHeaderFwd[fn]; ok {
			return v
		}
	}
	if visiting[fn] {
		p.writeHeaderCycleCut = true
		return false
	}
	top := visiting == nil
	if visiting == nil {
		visiting = map[*types.Func]bool{}
	}
	saved := p.writeHeaderCycleCut
	p.writeHeaderCycleCut = false
	visiting[fn] = true
	v, trunc := p.computeMethodForwardsWriteHeader(pkg, fn, visiting)
	cut := p.writeHeaderCycleCut
	if !trunc && !(cut && !v) {
		if p.writeHeaderFwd == nil {
			p.writeHeaderFwd = map[*types.Func]bool{}
		}
		p.writeHeaderFwd[fn] = v
	}
	if top {
		p.writeHeaderCycleCut = false
	} else {
		p.writeHeaderCycleCut = saved || cut
	}
	return v
}

func (p *Program) computeMethodForwardsWriteHeader(pkg *packages.Package, fn *types.Func, visiting map[*types.Func]bool) (found, trunc bool) {
	bodyPkg, decl := p.findFuncDecl(fn)
	if decl == nil || decl.Body == nil {
		return false, false
	}
	if bodyPkg == nil {
		bodyPkg = pkg
	}
	recv := methodRecvObj(bodyPkg, decl)
	if recv == nil {
		return false, false
	}
	st := newRecvWriteState()
	st.writers[recv] = true
	if p.writeHitsLiveWriterAt(bodyPkg, recv.Type(), visiting) {
		st.writes[recv] = true
	}
	if methodInSet(recv.Type(), "WriteString") != nil {
		st.hasWriteString[recv] = true
	}
	if p.optionalMethodHitsLiveWriterAt(bodyPkg, recv.Type(), "WriteString", visiting) {
		st.writeString[recv] = true
	}
	if writeStringDispatch(st.hasWriteString[recv], st.writeString[recv], st.writes[recv]) {
		st.wsDisp[recv] = true
	}
	if readerFromMethod(recv.Type()) != nil {
		st.hasReadFrom[recv] = true
	}
	if p.readerFromHitsLiveWriterAt(bodyPkg, recv.Type(), visiting) {
		st.readFrom[recv] = true
	}
	return p.stmtsWriteThrough(bodyPkg, decl.Body.List, st, visiting, 0)
}

const maxWriteThruDepth = 16

type recvWriteState struct {
	writers        map[types.Object]bool
	headers        map[types.Object]bool
	writes         map[types.Object]bool
	writeString    map[types.Object]bool
	hasWriteString map[types.Object]bool
	wsDisp         map[types.Object]bool
	readFrom       map[types.Object]bool
	hasReadFrom    map[types.Object]bool
	encoders       map[types.Object]bool
}

func newRecvWriteState() *recvWriteState {
	return &recvWriteState{
		writers:        map[types.Object]bool{},
		headers:        map[types.Object]bool{},
		writes:         map[types.Object]bool{},
		writeString:    map[types.Object]bool{},
		hasWriteString: map[types.Object]bool{},
		wsDisp:         map[types.Object]bool{},
		readFrom:       map[types.Object]bool{},
		hasReadFrom:    map[types.Object]bool{},
		encoders:       map[types.Object]bool{},
	}
}

func writeStringDispatch(hasWriteString, writeStringFwd, writeFwd bool) bool {
	if hasWriteString {
		return writeStringFwd
	}
	return writeFwd
}

func (s *recvWriteState) clone() *recvWriteState {
	out := newRecvWriteState()
	out.copyFrom(s)
	return out
}

func (s *recvWriteState) copyFrom(src *recvWriteState) {
	if s == nil || src == nil {
		return
	}
	s.writers = map[types.Object]bool{}
	s.headers = map[types.Object]bool{}
	s.writes = map[types.Object]bool{}
	s.writeString = map[types.Object]bool{}
	s.hasWriteString = map[types.Object]bool{}
	s.wsDisp = map[types.Object]bool{}
	s.readFrom = map[types.Object]bool{}
	s.hasReadFrom = map[types.Object]bool{}
	s.encoders = map[types.Object]bool{}
	for k, v := range src.writers {
		if v {
			s.writers[k] = true
		}
	}
	for k, v := range src.headers {
		if v {
			s.headers[k] = true
		}
	}
	for k, v := range src.writes {
		if v {
			s.writes[k] = true
		}
	}
	for k, v := range src.writeString {
		if v {
			s.writeString[k] = true
		}
	}
	for k, v := range src.hasWriteString {
		if v {
			s.hasWriteString[k] = true
		}
	}
	for k, v := range src.wsDisp {
		if v {
			s.wsDisp[k] = true
		}
	}
	for k, v := range src.readFrom {
		if v {
			s.readFrom[k] = true
		}
	}
	for k, v := range src.hasReadFrom {
		if v {
			s.hasReadFrom[k] = true
		}
	}
	for k, v := range src.encoders {
		if v {
			s.encoders[k] = true
		}
	}
}

func joinRecvWriteState(a, b *recvWriteState) *recvWriteState {
	out := newRecvWriteState()
	if a == nil || b == nil {
		return out
	}
	for k, v := range a.writers {
		if v && b.writers[k] {
			out.writers[k] = true
		}
	}
	for k, v := range a.headers {
		if v && b.headers[k] {
			out.headers[k] = true
		}
	}
	for k, v := range a.writes {
		if v && b.writes[k] {
			out.writes[k] = true
		}
	}
	for k, v := range a.writeString {
		if v && b.writeString[k] {
			out.writeString[k] = true
		}
	}
	for k, v := range a.hasWriteString {
		if v && b.hasWriteString[k] {
			out.hasWriteString[k] = true
		}
	}
	for k, v := range a.wsDisp {
		if v && b.wsDisp[k] {
			out.wsDisp[k] = true
		}
	}
	for k, v := range a.readFrom {
		if v {
			out.readFrom[k] = true
		}
	}
	for k, v := range b.readFrom {
		if v {
			out.readFrom[k] = true
		}
	}
	for k, v := range a.hasReadFrom {
		if v && b.hasReadFrom[k] {
			out.hasReadFrom[k] = true
		}
	}
	for k, v := range a.encoders {
		if v && b.encoders[k] {
			out.encoders[k] = true
		}
	}
	return out
}

type helperWriteKey struct {
	fn    *types.Func
	wmask uint64
	hmask uint64
	fmask uint64
	smask uint64
	pmask uint64
	dmask uint64
	rmask uint64
	qmask uint64
	emask uint64
}

// helperWriteCache is a completed helperWritesThroughWriter result.
// found is true when the helper writes through. remain is
// maxWriteThruDepth minus the entry depth at which that write was
// observed; a later lookup may reuse a positive result only when its
// remaining budget is at least remain. Completed negatives leave remain
// unused.
type helperWriteCache struct {
	found  bool
	remain int
}

func trackedMask(m map[types.Object]bool, recv types.Object, params []types.Object) uint64 {
	var mask uint64
	if recv != nil && m[recv] {
		mask |= 1
	}
	for i, obj := range params {
		if i >= 62 {
			break
		}
		if obj != nil && m[obj] {
			mask |= uint64(1) << (uint(i) + 1)
		}
	}
	return mask
}

func (p *Program) applyRecvWriteDecl(pkg *packages.Package, stmt *ast.DeclStmt, st *recvWriteState, visiting map[*types.Func]bool) {
	if stmt == nil || st == nil {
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
			p.setRecvWriteAlias(pkg, name, vs.Values[i], st, visiting)
		}
	}
}

func (p *Program) applyRecvWriteAssign(pkg *packages.Package, stmt *ast.AssignStmt, st *recvWriteState, visiting map[*types.Func]bool) {
	if stmt == nil || st == nil {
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
		if i >= len(stmt.Lhs) {
			continue
		}
		pairs = append(pairs, pair{lhs: stmt.Lhs[i], rhs: rhs})
	}
	tracked := make([]bool, len(pairs))
	headers := make([]bool, len(pairs))
	writes := make([]bool, len(pairs))
	writeString := make([]bool, len(pairs))
	hasWriteString := make([]bool, len(pairs))
	wsDisp := make([]bool, len(pairs))
	readFrom := make([]bool, len(pairs))
	hasReadFrom := make([]bool, len(pairs))
	encoded := make([]bool, len(pairs))
	for i, pr := range pairs {
		tracked[i] = p.exprRefersToTrackedWriter(pkg, pr.rhs, st)
		headers[i] = p.headerFwdFrom(pkg, pr.rhs, tracked[i], st, visiting)
		writes[i] = p.writeFwdFrom(pkg, pr.rhs, tracked[i], st, visiting)
		writeString[i] = p.writeStringFwdFrom(pkg, pr.rhs, tracked[i], st, visiting)
		hasWriteString[i] = p.writeStringPresentFrom(pkg, pr.rhs, tracked[i], st)
		wsDisp[i] = p.writeStringDispFrom(pkg, pr.rhs, tracked[i], st, visiting)
		readFrom[i] = p.readFromFwdFrom(pkg, pr.rhs, tracked[i], st, visiting)
		hasReadFrom[i] = p.readFromPresentFrom(pkg, pr.rhs, tracked[i], st)
		encoded[i] = p.exprIsEncoderToTracked(pkg, pr.rhs, st, visiting)
	}
	for i, pr := range pairs {
		p.setRecvWriteAliasLive(pkg, pr.lhs, tracked[i], headers[i], writes[i], writeString[i], hasWriteString[i], wsDisp[i], readFrom[i], hasReadFrom[i], encoded[i], st)
	}
}

func (p *Program) setRecvWriteAlias(pkg *packages.Package, lhs, rhs ast.Expr, st *recvWriteState, visiting map[*types.Func]bool) {
	tracked := p.exprRefersToTrackedWriter(pkg, rhs, st)
	p.setRecvWriteAliasLive(pkg, lhs, tracked, p.headerFwdFrom(pkg, rhs, tracked, st, visiting), p.writeFwdFrom(pkg, rhs, tracked, st, visiting), p.writeStringFwdFrom(pkg, rhs, tracked, st, visiting), p.writeStringPresentFrom(pkg, rhs, tracked, st), p.writeStringDispFrom(pkg, rhs, tracked, st, visiting), p.readFromFwdFrom(pkg, rhs, tracked, st, visiting), p.readFromPresentFrom(pkg, rhs, tracked, st), p.exprIsEncoderToTracked(pkg, rhs, st, visiting), st)
}

func (p *Program) headerFwdFrom(pkg *packages.Package, rhs ast.Expr, tracked bool, st *recvWriteState, visiting map[*types.Func]bool) bool {
	if !tracked || st == nil {
		return false
	}
	if id, ok := unparen(rhs).(*ast.Ident); ok {
		obj := p.objectOf(pkg, id)
		if st.headers[obj] {
			return true
		}
		if st.writers[obj] {
			return false
		}
	}
	return p.writeHeaderHitsLiveWriterAt(pkg, p.typeOf(pkg, rhs), visiting)
}

func (p *Program) writeFwdFrom(pkg *packages.Package, rhs ast.Expr, tracked bool, st *recvWriteState, visiting map[*types.Func]bool) bool {
	if !tracked || st == nil {
		return false
	}
	if id, ok := unparen(rhs).(*ast.Ident); ok {
		obj := p.objectOf(pkg, id)
		if st.writes[obj] {
			return true
		}
		if st.writers[obj] {
			return false
		}
	}
	return p.writeHitsLiveWriterAt(pkg, p.typeOf(pkg, rhs), visiting)
}

func (p *Program) writeStringFwdFrom(pkg *packages.Package, rhs ast.Expr, tracked bool, st *recvWriteState, visiting map[*types.Func]bool) bool {
	if !tracked || st == nil {
		return false
	}
	if id, ok := unparen(rhs).(*ast.Ident); ok {
		obj := p.objectOf(pkg, id)
		if st.writeString[obj] {
			return true
		}
		if st.writers[obj] {
			return false
		}
	}
	return p.optionalMethodHitsLiveWriterAt(pkg, p.typeOf(pkg, rhs), "WriteString", visiting)
}

func (p *Program) writeStringPresentFrom(pkg *packages.Package, rhs ast.Expr, tracked bool, st *recvWriteState) bool {
	if !tracked || st == nil {
		return false
	}
	if id, ok := unparen(rhs).(*ast.Ident); ok {
		obj := p.objectOf(pkg, id)
		if st.hasWriteString[obj] {
			return true
		}
		if st.writers[obj] {
			return false
		}
	}
	return methodInSet(p.typeOf(pkg, rhs), "WriteString") != nil
}

func (p *Program) writeStringDispFrom(pkg *packages.Package, rhs ast.Expr, tracked bool, st *recvWriteState, visiting map[*types.Func]bool) bool {
	if !tracked || st == nil {
		return false
	}
	if id, ok := unparen(rhs).(*ast.Ident); ok {
		obj := p.objectOf(pkg, id)
		if st.wsDisp[obj] {
			return true
		}
		if st.writers[obj] {
			return false
		}
	}
	t := p.typeOf(pkg, rhs)
	if methodInSet(t, "WriteString") != nil {
		return p.optionalMethodHitsLiveWriterAt(pkg, t, "WriteString", visiting)
	}
	return p.writeHitsLiveWriterAt(pkg, t, visiting)
}

func (p *Program) readFromFwdFrom(pkg *packages.Package, rhs ast.Expr, tracked bool, st *recvWriteState, visiting map[*types.Func]bool) bool {
	if !tracked || st == nil {
		return false
	}
	if id, ok := unparen(rhs).(*ast.Ident); ok {
		obj := p.objectOf(pkg, id)
		if st.readFrom[obj] {
			return true
		}
		if st.writers[obj] {
			return false
		}
	}
	return p.readerFromHitsLiveWriterAt(pkg, p.typeOf(pkg, rhs), visiting)
}

func (p *Program) readFromPresentFrom(pkg *packages.Package, rhs ast.Expr, tracked bool, st *recvWriteState) bool {
	if !tracked || st == nil {
		return false
	}
	if id, ok := unparen(rhs).(*ast.Ident); ok {
		obj := p.objectOf(pkg, id)
		if st.hasReadFrom[obj] {
			if p.ifaceAddrTakenBefore(obj, rhs.Pos()) && !st.readFrom[obj] {
				return false
			}
			return true
		}
		if st.writers[obj] {
			return false
		}
	}
	return readerFromMethod(p.typeOf(pkg, rhs)) != nil
}

func (p *Program) readerFromHitsLiveWriterAt(pkg *packages.Package, t types.Type, visiting map[*types.Func]bool) bool {
	if readerFromMethod(t) == nil {
		return false
	}
	return p.namedMethodHitsLiveWriterAt(pkg, t, "ReadFrom", visiting)
}

func (p *Program) optionalMethodHitsLiveWriterAt(pkg *packages.Package, t types.Type, name string, visiting map[*types.Func]bool) bool {
	if methodInSet(t, name) == nil {
		return false
	}
	return p.namedMethodHitsLiveWriterAt(pkg, t, name, visiting)
}

func (p *Program) setRecvWriteAliasLive(pkg *packages.Package, lhs ast.Expr, tracked, headerFwd, writeFwd, writeStringFwd, hasWriteString, wsDisp, readFromFwd, hasReadFrom, encoded bool, st *recvWriteState) {
	id, ok := unparen(lhs).(*ast.Ident)
	if !ok || st == nil {
		return
	}
	obj := p.objectOf(pkg, id)
	if obj == nil {
		return
	}
	if tracked {
		st.writers[obj] = true
	} else {
		delete(st.writers, obj)
	}
	if headerFwd {
		st.headers[obj] = true
	} else {
		delete(st.headers, obj)
	}
	if writeFwd {
		st.writes[obj] = true
	} else {
		delete(st.writes, obj)
	}
	if writeStringFwd {
		st.writeString[obj] = true
	} else {
		delete(st.writeString, obj)
	}
	if hasWriteString {
		st.hasWriteString[obj] = true
	} else {
		delete(st.hasWriteString, obj)
	}
	if wsDisp {
		st.wsDisp[obj] = true
	} else {
		delete(st.wsDisp, obj)
	}
	if readFromFwd {
		st.readFrom[obj] = true
	} else {
		delete(st.readFrom, obj)
	}
	if hasReadFrom {
		st.hasReadFrom[obj] = true
	} else {
		delete(st.hasReadFrom, obj)
	}
	if encoded {
		st.encoders[obj] = true
	} else {
		delete(st.encoders, obj)
	}
}

func (p *Program) exprRefersToTrackedWriter(pkg *packages.Package, expr ast.Expr, st *recvWriteState) bool {
	return p.exprRefersToTrackedWriterAt(pkg, expr, st, 0)
}

func (p *Program) exprRefersToTrackedWriterAt(pkg *packages.Package, expr ast.Expr, st *recvWriteState, depth int) bool {
	if expr == nil || st == nil || depth > maxHandlerDepth {
		return false
	}
	expr = unparen(expr)
	if star, ok := expr.(*ast.StarExpr); ok {
		return p.exprRefersToTrackedWriterAt(pkg, star.X, st, depth+1)
	}
	if unary, ok := expr.(*ast.UnaryExpr); ok && unary.Op == token.AND {
		return p.exprRefersToTrackedWriterAt(pkg, unary.X, st, depth+1)
	}
	if id, ok := expr.(*ast.Ident); ok {
		return st.writers[p.objectOf(pkg, id)]
	}
	sel, ok := expr.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	if !isLiveWriterType(p.typeOf(pkg, expr)) {
		return false
	}
	if p.exprRefersToTrackedWriterAt(pkg, sel.X, st, depth+1) {
		return true
	}
	return st.writers[p.objectOf(pkg, sel.X)]
}

func (p *Program) exprIsEncoderToTracked(pkg *packages.Package, expr ast.Expr, st *recvWriteState, visiting map[*types.Func]bool) bool {
	return p.exprIsEncoderToTrackedAt(pkg, expr, st, nil, visiting, 0)
}

func (p *Program) exprIsEncoderToTrackedAt(pkg *packages.Package, expr ast.Expr, st *recvWriteState, seen map[types.Object]bool, visiting map[*types.Func]bool, depth int) bool {
	if expr == nil || st == nil || depth > maxHandlerDepth {
		return false
	}
	expr = unparen(expr)
	if id, ok := expr.(*ast.Ident); ok {
		obj := p.objectOf(pkg, id)
		if obj != nil && st.encoders[obj] {
			return true
		}
		if obj == nil || seen[obj] {
			return false
		}
		if init := p.uniqueLocalInitExpr(obj); init != nil && init != expr {
			if seen == nil {
				seen = map[types.Object]bool{}
			}
			seen[obj] = true
			return p.exprIsEncoderToTrackedAt(pkg, init, st, seen, visiting, depth+1)
		}
		return false
	}
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return false
	}
	sc := p.resolveCall(pkg, call)
	if sc.Name != "NewEncoder" {
		return false
	}
	if sc.PkgPath != pkgEncodingJSON && sc.PkgPath != pkgEncodingXML {
		return false
	}
	if len(call.Args) == 0 {
		return false
	}
	return p.exprWriteThrough(pkg, call.Args[0], st, visiting)
}

func (p *Program) stmtsWriteThrough(pkg *packages.Package, stmts []ast.Stmt, st *recvWriteState, visiting map[*types.Func]bool, depth int) (found, trunc bool) {
	if depth > maxWriteThruDepth {
		return false, true
	}
	anyTrunc := false
	for _, stmt := range stmts {
		f, t := p.stmtWriteThrough(pkg, stmt, st, visiting, depth)
		if f {
			return true, false
		}
		anyTrunc = anyTrunc || t
	}
	return false, anyTrunc
}

func (p *Program) forStmtMayEnter(pkg *packages.Package, s *ast.ForStmt) bool {
	if s == nil {
		return false
	}
	if s.Cond == nil {
		return true
	}
	if v, ok := p.exprBoolConst(pkg, s.Cond); ok {
		return v
	}
	obj, val, ok := p.forInitConstInt(pkg, s.Init)
	if !ok {
		return true
	}
	if falseKnown, ok := p.identCmpIntIsFalse(pkg, s.Cond, obj, val); ok {
		return !falseKnown
	}
	return true
}

func (p *Program) exprBoolConst(pkg *packages.Package, expr ast.Expr) (bool, bool) {
	if pkg == nil || pkg.TypesInfo == nil || expr == nil {
		return false, false
	}
	tv, ok := pkg.TypesInfo.Types[unparen(expr)]
	if !ok || tv.Value == nil || tv.Value.Kind() != constant.Bool {
		return false, false
	}
	return constant.BoolVal(tv.Value), true
}

func (p *Program) forInitConstInt(pkg *packages.Package, init ast.Stmt) (types.Object, int, bool) {
	as, ok := init.(*ast.AssignStmt)
	if !ok || len(as.Lhs) != 1 || len(as.Rhs) != 1 {
		return nil, 0, false
	}
	id, ok := unparen(as.Lhs[0]).(*ast.Ident)
	if !ok {
		return nil, 0, false
	}
	obj := p.objectOf(pkg, id)
	n, ok := p.constIntValue(pkg, as.Rhs[0])
	if obj == nil || !ok {
		return nil, 0, false
	}
	return obj, n, true
}

func (p *Program) identCmpIntIsFalse(pkg *packages.Package, cond ast.Expr, obj types.Object, val int) (bool, bool) {
	bin, ok := unparen(cond).(*ast.BinaryExpr)
	if !ok {
		return false, false
	}
	var a, b int
	switch {
	case identObject(pkg, bin.X) == obj:
		n, ok := p.constIntValue(pkg, bin.Y)
		if !ok {
			return false, false
		}
		a, b = val, n
	case identObject(pkg, bin.Y) == obj:
		n, ok := p.constIntValue(pkg, bin.X)
		if !ok {
			return false, false
		}
		a, b = n, val
	default:
		return false, false
	}
	res, ok := intCmp(a, bin.Op, b)
	if !ok {
		return false, false
	}
	return !res, true
}

func identObject(pkg *packages.Package, expr ast.Expr) types.Object {
	if pkg == nil || pkg.TypesInfo == nil || expr == nil {
		return nil
	}
	id, ok := unparen(expr).(*ast.Ident)
	if !ok {
		return nil
	}
	return pkg.TypesInfo.ObjectOf(id)
}

func (p *Program) constIntValue(pkg *packages.Package, expr ast.Expr) (int, bool) {
	if pkg == nil || pkg.TypesInfo == nil || expr == nil {
		return 0, false
	}
	expr = unparen(expr)
	if tv, ok := pkg.TypesInfo.Types[expr]; ok && tv.Value != nil {
		return constantToInt(tv.Value)
	}
	if id, ok := expr.(*ast.Ident); ok {
		if obj := pkg.TypesInfo.ObjectOf(id); obj != nil {
			if c, ok := obj.(*types.Const); ok {
				return constantToInt(c.Val())
			}
		}
	}
	if lit, ok := expr.(*ast.BasicLit); ok && lit.Kind == token.INT {
		n, err := strconv.Atoi(lit.Value)
		return n, err == nil
	}
	return 0, false
}

func intCmp(a int, op token.Token, b int) (bool, bool) {
	if op == token.LSS {
		return a < b, true
	}
	if op == token.GTR {
		return a > b, true
	}
	if op == token.LEQ {
		return a <= b, true
	}
	if op == token.GEQ {
		return a >= b, true
	}
	if op == token.EQL {
		return a == b, true
	}
	if op == token.NEQ {
		return a != b, true
	}
	return false, false
}

func (p *Program) stmtWriteThrough(pkg *packages.Package, stmt ast.Stmt, st *recvWriteState, visiting map[*types.Func]bool, depth int) (found, trunc bool) {
	if stmt == nil {
		return false, false
	}
	switch s := stmt.(type) {
	case *ast.BlockStmt:
		return p.stmtsWriteThrough(pkg, s.List, st, visiting, depth)
	case *ast.IfStmt:
		if f, t := p.stmtWriteThrough(pkg, s.Init, st, visiting, depth); f || t {
			if f {
				return true, false
			}
			trunc = t
		}
		thenSt := st.clone()
		thenHit, thenTrunc := false, false
		thenRet := false
		if s.Body != nil {
			thenHit, thenTrunc = p.stmtsWriteThrough(pkg, s.Body.List, thenSt, visiting, depth)
			thenRet = stmtsDefinitelyReturn(s.Body.List)
		}
		elseSt := st.clone()
		elseHit, elseTrunc := p.stmtWriteThrough(pkg, s.Else, elseSt, visiting, depth)
		elseRet := s.Else != nil && stmtDefinitelyReturns(s.Else)
		switch {
		case thenRet && elseRet:
		case thenRet:
			st.copyFrom(elseSt)
		case elseRet:
			st.copyFrom(thenSt)
		default:
			st.copyFrom(joinRecvWriteState(thenSt, elseSt))
		}
		if thenHit || elseHit {
			return true, false
		}
		return false, trunc || thenTrunc || elseTrunc
	case *ast.ForStmt:
		if f, t := p.stmtWriteThrough(pkg, s.Init, st, visiting, depth); f {
			return true, false
		} else if t {
			trunc = true
		}
		if s.Body == nil {
			return false, trunc
		}
		if !p.forStmtMayEnter(pkg, s) {
			return false, trunc
		}
		f, t := p.stmtsWriteThrough(pkg, s.Body.List, st, visiting, depth)
		return f, trunc || t
	case *ast.RangeStmt:
		if s.Body != nil {
			return p.stmtsWriteThrough(pkg, s.Body.List, st, visiting, depth)
		}
		return false, false
	case *ast.SwitchStmt:
		if f, t := p.stmtWriteThrough(pkg, s.Init, st, visiting, depth); f {
			return true, false
		} else if t {
			trunc = true
		}
		if s.Body == nil {
			return false, trunc
		}
		hasDefault := false
		var live []*recvWriteState
		allRet := true
		for _, stmt := range s.Body.List {
			cc, ok := stmt.(*ast.CaseClause)
			if !ok {
				continue
			}
			if cc.List == nil {
				hasDefault = true
			}
			caseSt := st.clone()
			f, t := p.stmtsWriteThrough(pkg, cc.Body, caseSt, visiting, depth)
			if f {
				return true, false
			}
			trunc = trunc || t
			if stmtsDefinitelyReturn(cc.Body) {
				continue
			}
			allRet = false
			live = append(live, caseSt)
		}
		if !hasDefault {
			allRet = false
			live = append(live, st.clone())
		}
		if allRet || len(live) == 0 {
			return false, trunc
		}
		joined := live[0]
		for _, extra := range live[1:] {
			joined = joinRecvWriteState(joined, extra)
		}
		st.copyFrom(joined)
		return false, trunc
	case *ast.DeclStmt:
		p.applyRecvWriteDecl(pkg, s, st, visiting)
		return false, false
	case *ast.ExprStmt:
		return p.callWritesThroughWriter(pkg, callExprOf(s.X), st, visiting, depth)
	case *ast.AssignStmt:
		for _, rhs := range s.Rhs {
			if f, t := p.callWritesThroughWriter(pkg, callExprOf(rhs), st, visiting, depth); f {
				return true, false
			} else if t {
				trunc = true
			}
		}
		p.applyRecvWriteAssign(pkg, s, st, visiting)
		return false, trunc
	case *ast.ReturnStmt:
		for _, r := range s.Results {
			if f, t := p.callWritesThroughWriter(pkg, callExprOf(r), st, visiting, depth); f {
				return true, false
			} else if t {
				trunc = true
			}
		}
		return false, trunc
	case *ast.GoStmt:
		return p.callWritesThroughWriter(pkg, s.Call, st, visiting, depth)
	case *ast.DeferStmt:
		return p.callWritesThroughWriter(pkg, s.Call, st, visiting, depth)
	}
	return false, false
}

func (p *Program) callWritesThroughWriter(pkg *packages.Package, call *ast.CallExpr, st *recvWriteState, visiting map[*types.Func]bool, depth int) (found, trunc bool) {
	if call == nil || st == nil {
		return false, false
	}
	sc := p.resolveCall(pkg, call)
	fun := unparen(call.Fun)
	if sel, ok := fun.(*ast.SelectorExpr); ok && sel.Sel != nil {
		switch sel.Sel.Name {
		case "WriteHeader":
			if p.exprWriteHeaderThrough(pkg, sel.X, st) {
				return true, false
			}
		case "Write":
			if p.exprWriteThrough(pkg, sel.X, st, visiting) {
				return true, false
			}
		case "Encode":
			if p.exprIsEncoderToTracked(pkg, sel.X, st, visiting) {
				return true, false
			}
		case "Header":
			return false, false
		}
	}
	if len(call.Args) > 0 && p.exprRefersToTrackedWriter(pkg, call.Args[0], st) {
		dest := call.Args[0]
		destType := p.typeOf(pkg, dest)
		switch {
		case sc.PkgPath == pkgNetHTTP && (sc.Name == "Error" || sc.Name == "Redirect" || sc.Name == "NotFound"):
			if p.exprWriteThrough(pkg, dest, st, visiting) || p.exprWriteHeaderThrough(pkg, dest, st) {
				return true, false
			}
		case sc.PkgPath == pkgFmt && strings.HasPrefix(sc.Name, "Fprint"):
			if p.exprWriteThrough(pkg, dest, st, visiting) {
				return true, false
			}
		case sc.PkgPath == pkgIO && (sc.Name == "WriteString" || sc.Name == "Copy"):
			if p.ioDestWritesThrough(pkg, call, sc.Name, dest, destType, st, visiting) {
				return true, false
			}
		}
	}
	return p.helperWritesThroughWriter(pkg, call, st, visiting, depth)
}

func (p *Program) exprWriteThrough(pkg *packages.Package, expr ast.Expr, st *recvWriteState, visiting map[*types.Func]bool) bool {
	if expr == nil || st == nil {
		return false
	}
	if id, ok := unparen(expr).(*ast.Ident); ok {
		obj := p.objectOf(pkg, id)
		if st.writes[obj] {
			return true
		}
		if st.writers[obj] {
			return false
		}
	}
	if !p.exprRefersToTrackedWriter(pkg, expr, st) {
		return false
	}
	return p.writeHitsLiveWriterAt(pkg, p.typeOf(pkg, expr), visiting)
}

// ioDestWritesThrough follows stdlib dispatch: io.WriteString uses WriteString
// when present, otherwise Write; io.Copy uses src.WriteTo, else dest.ReadFrom,
// else dest.Write. Optional methods hidden by a narrower alias still count
// when the alias carries that method's forwarding provenance.
func (p *Program) ioDestWritesThrough(pkg *packages.Package, call *ast.CallExpr, name string, dest ast.Expr, destType types.Type, st *recvWriteState, visiting map[*types.Func]bool) bool {
	switch name {
	case "WriteString":
		hits, selected := p.destWriteStringDispatch(pkg, dest, destType, st, visiting)
		if selected {
			return hits
		}
	case "Copy":
		var src ast.Expr
		if call != nil && len(call.Args) > 1 {
			src = call.Args[1]
		}
		hasWT, known := p.sourceHasWriteTo(pkg, src)
		hits, selected := p.destReadFromDispatch(pkg, dest, destType, st, visiting)
		if selected {
			if known && !hasWT {
				return hits
			}
			if !known {
				if hits || p.exprWriteThrough(pkg, dest, st, visiting) {
					return true
				}
				return false
			}
		}
	}
	return p.exprWriteThrough(pkg, dest, st, visiting)
}

func (p *Program) destReadFromDispatch(pkg *packages.Package, dest ast.Expr, destType types.Type, st *recvWriteState, visiting map[*types.Func]bool) (hits, selected bool) {
	if dest != nil && st != nil {
		if id, ok := unparen(dest).(*ast.Ident); ok {
			obj := p.objectOf(pkg, id)
			stale := p.destReadFromStale(pkg, obj, dest.Pos())
			if st.readFrom[obj] {
				return true, true
			}
			if st.hasReadFrom[obj] {
				if stale {
					// Address-taken interface dest may have been replaced;
					// do not treat the original ReadFrom as exclusive.
					return false, false
				}
				return false, true
			}
		}
	}
	if readerFromMethod(destType) != nil {
		return p.namedMethodHitsLiveWriterAt(pkg, destType, "ReadFrom", visiting), true
	}
	return false, false
}

func (p *Program) destReadFromStale(pkg *packages.Package, obj types.Object, use token.Pos) bool {
	if p.ifaceAddrTakenBefore(obj, use) {
		return true
	}
	init := p.uniqueLocalInitExpr(obj)
	if init == nil {
		return false
	}
	id, ok := unparen(init).(*ast.Ident)
	if !ok {
		return false
	}
	// Check the original variable at the alias initialization, not at the
	// later io.Copy. Address-taking after the alias is copied must not
	// invalidate the copy; taking it before the alias still does.
	initPos := init.Pos()
	if in, ok := p.varInitRecordAt(obj, use); ok {
		initPos = in.pos
	}
	return p.ifaceAddrTakenBefore(p.objectOf(pkg, id), initPos)
}

func (p *Program) destWriteStringDispatch(pkg *packages.Package, dest ast.Expr, destType types.Type, st *recvWriteState, visiting map[*types.Func]bool) (hits, selected bool) {
	if dest != nil && st != nil {
		if id, ok := unparen(dest).(*ast.Ident); ok {
			obj := p.objectOf(pkg, id)
			if st.writeString[obj] {
				return true, true
			}
			if st.hasWriteString[obj] {
				return false, true
			}
			if st.wsDisp[obj] {
				return true, true
			}
		}
	}
	if methodInSet(destType, "WriteString") != nil {
		return p.namedMethodHitsLiveWriterAt(pkg, destType, "WriteString", visiting), true
	}
	return false, false
}

func (p *Program) sourceHasWriteTo(pkg *packages.Package, expr ast.Expr) (has, known bool) {
	t := p.exprInitType(pkg, expr, nil, 0)
	if t == nil {
		return false, false
	}
	if methodInSet(t, "WriteTo") != nil {
		return true, true
	}
	if types.IsInterface(types.Unalias(t)) {
		return false, false
	}
	return false, true
}

func (p *Program) sourceInitUnreliable(obj types.Object, use token.Pos) bool {
	if p.aggregateMutated(obj, use) {
		return true
	}
	return p.ifaceAddrTakenBefore(obj, use)
}

func (p *Program) ifaceAddrTakenBefore(obj types.Object, use token.Pos) bool {
	if obj == nil || p == nil || len(p.ifaceAddrTaken[obj]) == 0 {
		return false
	}
	initPos := token.NoPos
	if in, ok := p.varInitRecordAt(obj, use); ok {
		initPos = in.pos
	}
	useFn := p.enclosingFunc(use)
	for _, m := range p.ifaceAddrTaken[obj] {
		if m.fn != useFn {
			return true
		}
		if m.pos <= initPos {
			continue
		}
		if m.pos < use {
			return true
		}
		if p.ifaceAddrTakenSharesLoop(m.pos, use, initPos, useFn) {
			return true
		}
	}
	return false
}

// ifaceAddrTakenSharesLoop reports whether a later address-of is reachable
// through a for/range backedge without the initializer running again.
// A shared loop body whose initializer sits before the use is refreshed
// each iteration, so that backedge does not invalidate. Straight-line
// address-taking after the use is left unchanged.
func (p *Program) ifaceAddrTakenSharesLoop(pos, use, initPos, fn token.Pos) bool {
	if p == nil || !pos.IsValid() || !use.IsValid() {
		return false
	}
	for _, r := range p.loopRanges {
		if r.fn != fn {
			continue
		}
		if pos < r.start || pos > r.end || use < r.start || use > r.end {
			continue
		}
		if initPos.IsValid() && initPos >= r.start && initPos <= r.end && initPos < use {
			continue
		}
		return true
	}
	return false
}

func (p *Program) exprInitType(pkg *packages.Package, expr ast.Expr, seen map[types.Object]bool, depth int) types.Type {
	if expr == nil || depth > maxHandlerDepth {
		return nil
	}
	expr = unparen(expr)
	if id, ok := expr.(*ast.Ident); ok {
		obj := p.objectOf(pkg, id)
		if obj == nil {
			return p.typeOf(pkg, expr)
		}
		if seen[obj] {
			return obj.Type()
		}
		if p.sourceInitUnreliable(obj, expr.Pos()) {
			t := obj.Type()
			if t != nil && !types.IsInterface(types.Unalias(t)) {
				return t
			}
			return nil
		}
		if init := p.uniqueLocalInitExpr(obj); init != nil && init != expr {
			if seen == nil {
				seen = map[types.Object]bool{}
			}
			seen[obj] = true
			return p.exprInitType(pkg, init, seen, depth+1)
		}
		return obj.Type()
	}
	if call, ok := expr.(*ast.CallExpr); ok && pkg != nil && pkg.TypesInfo != nil && len(call.Args) == 1 {
		if tv, ok := pkg.TypesInfo.Types[call.Fun]; ok && tv.IsType() {
			// Interface conversions hide the dynamic method set; unwrap them.
			// Concrete conversions can change the method set, so keep the result type.
			if types.IsInterface(types.Unalias(tv.Type)) {
				return p.exprInitType(pkg, call.Args[0], seen, depth+1)
			}
			return tv.Type
		}
	}
	return p.typeOf(pkg, expr)
}

func (p *Program) exprWriteHeaderThrough(pkg *packages.Package, expr ast.Expr, st *recvWriteState) bool {
	if expr == nil || st == nil {
		return false
	}
	if id, ok := unparen(expr).(*ast.Ident); ok {
		obj := p.objectOf(pkg, id)
		if st.headers[obj] {
			return true
		}
		if st.writers[obj] {
			return false
		}
	}
	return p.exprRefersToTrackedWriter(pkg, expr, st)
}

func (p *Program) helperWritesThroughWriter(pkg *packages.Package, call *ast.CallExpr, st *recvWriteState, visiting map[*types.Func]bool, depth int) (found, trunc bool) {
	if depth >= maxWriteThruDepth {
		return false, true
	}
	if visiting == nil {
		visiting = map[*types.Func]bool{}
	}
	anyTrunc := false
	for _, ref := range p.calleeFuncDecls(pkg, call) {
		if ref.decl == nil || ref.decl.Body == nil {
			continue
		}
		savedCut := p.writeHeaderCycleCut
		p.writeHeaderCycleCut = false
		found, trunc := p.scanHelperWriteThru(pkg, call, ref, st, visiting, depth)
		cut := p.writeHeaderCycleCut
		p.writeHeaderCycleCut = savedCut || cut
		if found {
			return true, false
		}
		anyTrunc = anyTrunc || trunc || cut
	}
	return false, anyTrunc
}

func (p *Program) scanHelperWriteThru(pkg *packages.Package, call *ast.CallExpr, ref funcDeclRef, st *recvWriteState, visiting map[*types.Func]bool, depth int) (found, trunc bool) {
	var fn *types.Func
	if ref.pkg != nil && ref.pkg.TypesInfo != nil && ref.decl.Name != nil {
		fn, _ = ref.pkg.TypesInfo.Defs[ref.decl.Name].(*types.Func)
	}
	if fn != nil && visiting[fn] {
		return false, true
	}
	callee := newRecvWriteState()
	params := astParamObjects(ref.pkg, ref.decl)
	args := call.Args
	offset := methodExprArgOffset(pkg, call)
	if offset > 0 && offset <= len(args) {
		args = args[offset:]
	}
	for i, arg := range args {
		idx := astVariadicParamIndex(ref.decl, i, len(params))
		if idx < 0 || idx >= len(params) || params[idx] == nil {
			continue
		}
		if p.exprRefersToTrackedWriter(pkg, arg, st) && isWriteDestType(params[idx].Type()) {
			callee.writers[params[idx]] = true
			if isLiveWriterType(params[idx].Type()) && p.headerFwdFrom(pkg, arg, true, st, visiting) {
				callee.headers[params[idx]] = true
			}
			if p.writeFwdFrom(pkg, arg, true, st, visiting) {
				callee.writes[params[idx]] = true
			}
			if p.writeStringFwdFrom(pkg, arg, true, st, visiting) {
				callee.writeString[params[idx]] = true
			}
			if p.writeStringPresentFrom(pkg, arg, true, st) {
				callee.hasWriteString[params[idx]] = true
			}
			if p.writeStringDispFrom(pkg, arg, true, st, visiting) {
				callee.wsDisp[params[idx]] = true
			}
			if p.readFromFwdFrom(pkg, arg, true, st, visiting) {
				callee.readFrom[params[idx]] = true
			}
			if p.readFromPresentFrom(pkg, arg, true, st) {
				callee.hasReadFrom[params[idx]] = true
			}
		}
		if p.exprIsEncoderToTracked(pkg, arg, st, visiting) {
			callee.encoders[params[idx]] = true
		}
	}
	var recv types.Object
	if sel, ok := unparen(call.Fun).(*ast.SelectorExpr); ok && p.exprRefersToTrackedWriter(pkg, sel.X, st) {
		recv = methodRecvObj(ref.pkg, ref.decl)
		if recv != nil {
			callee.writers[recv] = true
			if p.headerFwdFrom(pkg, sel.X, true, st, visiting) {
				callee.headers[recv] = true
			}
			if p.writeFwdFrom(pkg, sel.X, true, st, visiting) {
				callee.writes[recv] = true
			}
			if p.writeStringFwdFrom(pkg, sel.X, true, st, visiting) {
				callee.writeString[recv] = true
			}
			if p.writeStringPresentFrom(pkg, sel.X, true, st) {
				callee.hasWriteString[recv] = true
			}
			if p.writeStringDispFrom(pkg, sel.X, true, st, visiting) {
				callee.wsDisp[recv] = true
			}
			if p.readFromFwdFrom(pkg, sel.X, true, st, visiting) {
				callee.readFrom[recv] = true
			}
			if p.readFromPresentFrom(pkg, sel.X, true, st) {
				callee.hasReadFrom[recv] = true
			}
		}
	}
	if len(callee.writers) == 0 && len(callee.encoders) == 0 {
		return false, false
	}
	if fn != nil {
		key := helperWriteKey{
			fn:    fn,
			wmask: trackedMask(callee.writers, recv, params),
			hmask: trackedMask(callee.headers, recv, params),
			fmask: trackedMask(callee.writes, recv, params),
			smask: trackedMask(callee.writeString, recv, params),
			pmask: trackedMask(callee.hasWriteString, recv, params),
			dmask: trackedMask(callee.wsDisp, recv, params),
			rmask: trackedMask(callee.readFrom, recv, params),
			qmask: trackedMask(callee.hasReadFrom, recv, params),
			emask: trackedMask(callee.encoders, nil, params),
		}
		remain := maxWriteThruDepth - depth
		if v, ok := p.helperWriteThru[key]; ok {
			if !v.found {
				return false, false
			}
			if remain >= v.remain {
				return true, false
			}
		}
		visiting[fn] = true
		found, trunc := p.stmtsWriteThrough(ref.pkg, ref.decl.Body.List, callee, visiting, depth+1)
		delete(visiting, fn)
		cut := p.writeHeaderCycleCut
		if found {
			if p.helperWriteThru == nil {
				p.helperWriteThru = map[helperWriteKey]helperWriteCache{}
			}
			if old, ok := p.helperWriteThru[key]; !ok || !old.found || remain < old.remain {
				p.helperWriteThru[key] = helperWriteCache{found: true, remain: remain}
			}
			return true, false
		}
		if !trunc && !cut {
			if p.helperWriteThru == nil {
				p.helperWriteThru = map[helperWriteKey]helperWriteCache{}
			}
			if _, ok := p.helperWriteThru[key]; !ok {
				p.helperWriteThru[key] = helperWriteCache{found: false}
			}
		}
		return false, trunc || cut
	}
	found, trunc = p.stmtsWriteThrough(ref.pkg, ref.decl.Body.List, callee, visiting, depth+1)
	if found {
		return true, false
	}
	return false, trunc
}

func (p *Program) exprIsLiveWriterAt(pkg *packages.Package, expr ast.Expr, live *liveWriters, depth int) bool {
	if expr == nil || live.empty() || depth > maxHandlerDepth {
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
		return live.objs[p.objectOf(pkg, id)]
	}
	if sel, ok := expr.(*ast.SelectorExpr); ok {
		root, path, ok := p.writerLoc(pkg, sel, live)
		if ok && path != "" {
			key := writerField{root: root, path: path}
			if v, set := live.fields[key]; set {
				return v
			}
		}
		if isLiveWriterType(p.typeOf(pkg, sel)) && p.exprIsLiveWriterAt(pkg, sel.X, live, depth+1) {
			return true
		}
		return false
	}
	obj := p.objectOf(pkg, expr)
	return obj != nil && live.objs[obj]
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
	return p.exprAuthSchemes(pkg, expr)
}

// exprAuthSchemes walks expr once in post-order. LOR combination uses
// already-computed child results so a left-associated OR chain stays
// linear.
func (p *Program) exprAuthSchemes(pkg *packages.Package, expr ast.Expr) (schemes []string, orCombined bool) {
	if expr == nil {
		return nil, false
	}
	switch e := unparen(expr).(type) {
	case *ast.BinaryExpr:
		l, lOR := p.exprAuthSchemes(pkg, e.X)
		r, rOR := p.exprAuthSchemes(pkg, e.Y)
		orCombined = lOR || rOR
		if e.Op == token.LOR && distinctAuthSchemes(l, r) {
			orCombined = true
		}
		return uniqueStrings(append(l, r...)), orCombined
	case *ast.UnaryExpr:
		return p.exprAuthSchemes(pkg, e.X)
	case *ast.CallExpr:
		if p.isStringsPrefixFunc(pkg, e) {
			return uniqueStrings(p.authSchemesFromCall(pkg, e)), false
		}
		names := p.authSchemesFromCall(pkg, e)
		fun, funOR := p.exprAuthSchemes(pkg, e.Fun)
		names = append(names, fun...)
		orCombined = funOR
		for _, arg := range e.Args {
			s, o := p.exprAuthSchemes(pkg, arg)
			names = append(names, s...)
			orCombined = orCombined || o
		}
		return uniqueStrings(names), orCombined
	case *ast.IndexExpr:
		names := p.authSchemesFromValue(pkg, e)
		x, xOR := p.exprAuthSchemes(pkg, e.X)
		i, iOR := p.exprAuthSchemes(pkg, e.Index)
		return uniqueStrings(append(append(names, x...), i...)), xOR || iOR
	case *ast.Ident:
		return uniqueStrings(p.authSchemesFromIdent(pkg, e)), false
	case *ast.SelectorExpr:
		return p.exprAuthSchemes(pkg, e.X)
	case *ast.TypeAssertExpr:
		return p.exprAuthSchemes(pkg, e.X)
	case *ast.StarExpr:
		return p.exprAuthSchemes(pkg, e.X)
	case *ast.SliceExpr:
		s, o := p.exprAuthSchemes(pkg, e.X)
		low, lowOR := p.exprAuthSchemes(pkg, e.Low)
		high, highOR := p.exprAuthSchemes(pkg, e.High)
		max, maxOR := p.exprAuthSchemes(pkg, e.Max)
		return uniqueStrings(append(append(append(s, low...), high...), max...)), o || lowOR || highOR || maxOR
	default:
		var names []string
		var or bool
		ast.Inspect(e, func(n ast.Node) bool {
			if n == nil {
				return false
			}
			if n == e {
				return true
			}
			sub, ok := n.(ast.Expr)
			if !ok {
				return true
			}
			s, o := p.exprAuthSchemes(pkg, sub)
			names = append(names, s...)
			or = or || o
			return false
		})
		return uniqueStrings(names), or
	}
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
	case "Cookie":
		if len(call.Args) < 1 || !p.isRequestCookieCall(pkg, call) {
			return nil
		}
		return p.schemeFromCookieNameArg(pkg, call.Args[0])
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

func (p *Program) schemeFromCookieNameArg(pkg *packages.Package, arg ast.Expr) []string {
	name, ok := p.stringValue(pkg, arg)
	if !ok || name == "" {
		return nil
	}
	return []string{cookieSchemeKey(name)}
}

func (p *Program) isRequestCookieCall(pkg *packages.Package, call *ast.CallExpr) bool {
	if call == nil || callName(call) != "Cookie" || len(call.Args) < 1 {
		return false
	}
	if p.isHTTPRequestExpr(pkg, recvOf(call)) {
		return true
	}
	sc := p.resolveCall(pkg, call)
	return sc.PkgPath == pkgNetHTTP && sc.Name == "Cookie" && (sc.Recv == "Request" || sc.Recv == "*Request")
}

func (p *Program) isSessionStoreGet(pkg *packages.Package, call *ast.CallExpr) bool {
	if call == nil || callName(call) != "Get" || len(call.Args) < 2 {
		return false
	}
	if !p.isHTTPRequestExpr(pkg, call.Args[0]) {
		return false
	}
	return p.callReturnsSessionLike(pkg, call)
}

func (p *Program) callReturnsSessionLike(pkg *packages.Package, call *ast.CallExpr) bool {
	if call == nil {
		return false
	}
	t := p.typeOf(pkg, call)
	if t == nil {
		if sig := p.signatureOf(pkg, call); sig != nil && sig.Results().Len() >= 1 {
			t = sig.Results().At(0).Type()
			return isSessionLikeType(t)
		}
		return false
	}
	if tuple, ok := t.(*types.Tuple); ok {
		if tuple.Len() < 1 {
			return false
		}
		return isSessionLikeType(tuple.At(0).Type())
	}
	return isSessionLikeType(t)
}

// Gorilla sessions.Session only. An arbitrary Get(r, name) result with a
// Values map is not session authentication.
func isSessionLikeType(t types.Type) bool {
	return isNamed(t, pkgGorillaSessions, "Session")
}

func (p *Program) sessionValuesIndexSchemes(pkg *packages.Package, idx *ast.IndexExpr, seen map[types.Object]bool, depth int) []string {
	if idx == nil {
		return nil
	}
	sel, ok := unparen(idx.X).(*ast.SelectorExpr)
	if !ok || sel.Sel == nil || sel.Sel.Name != "Values" {
		return nil
	}
	if !isSessionLikeType(p.typeOf(pkg, sel.X)) {
		return nil
	}
	return p.cookieSchemesFromSessionOrigin(pkg, sel.X, seen, depth+1)
}

func (p *Program) cookieSchemesFromSessionOrigin(pkg *packages.Package, expr ast.Expr, seen map[types.Object]bool, depth int) []string {
	if pkg == nil || expr == nil || depth > maxHandlerDepth {
		return nil
	}
	expr = unparen(expr)
	switch e := expr.(type) {
	case *ast.CallExpr:
		if p.isSessionStoreGet(pkg, e) && len(e.Args) >= 2 {
			return p.schemeFromCookieNameArg(pkg, e.Args[1])
		}
		return nil
	case *ast.Ident:
		obj := p.objectOf(pkg, e)
		if obj == nil || seen[obj] {
			return nil
		}
		if seen == nil {
			seen = map[types.Object]bool{}
		}
		seen[obj] = true
		init, ok := p.varInitAt(obj, e.Pos())
		if !ok || init == nil || init == e {
			return nil
		}
		return p.cookieSchemesFromSessionOrigin(pkg, init, seen, depth+1)
	case *ast.TypeAssertExpr:
		return p.cookieSchemesFromSessionOrigin(pkg, e.X, seen, depth+1)
	case *ast.StarExpr:
		return p.cookieSchemesFromSessionOrigin(pkg, e.X, seen, depth+1)
	case *ast.UnaryExpr:
		if e.Op == token.AND || e.Op == token.MUL {
			return p.cookieSchemesFromSessionOrigin(pkg, e.X, seen, depth+1)
		}
	}
	return nil
}

func (p *Program) signatureOf(pkg *packages.Package, call *ast.CallExpr) *types.Signature {
	if pkg == nil || pkg.TypesInfo == nil || call == nil {
		return nil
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
	if !ok || fn == nil {
		if tv, ok := pkg.TypesInfo.Types[unparen(call.Fun)]; ok {
			sig, _ := tv.Type.Underlying().(*types.Signature)
			return sig
		}
		return nil
	}
	sig, _ := fn.Type().(*types.Signature)
	return sig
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
			return p.isAuthMissingCompare(pkg, e)
		}
		return false
	case *ast.UnaryExpr:
		if e.Op != token.NOT {
			return false
		}
		inner := unparen(e.X)
		if call, ok := inner.(*ast.CallExpr); ok {
			if p.isErrorsIsNoCookieCall(pkg, call) {
				return true
			}
			return len(p.authSchemesFromCall(pkg, call)) > 0
		}
		if id, ok := inner.(*ast.Ident); ok {
			return p.authValueIsCredential(pkg, id)
		}
		return false
	case *ast.CallExpr:
		if p.isErrorsIsNoCookieCall(pkg, e) {
			return true
		}
		return len(p.authSchemesFromCall(pkg, e)) > 0
	case *ast.Ident:
		return false
	default:
		return false
	}
}

func (p *Program) isAuthMissingCompare(pkg *packages.Package, bin *ast.BinaryExpr) bool {
	if bin == nil || (bin.Op != token.EQL && bin.Op != token.NEQ) {
		return false
	}
	var val ast.Expr
	switch {
	case p.isEmptyStringLit(bin.Y):
		val = bin.X
	case p.isEmptyStringLit(bin.X):
		val = bin.Y
	}
	if val != nil {
		if !p.authValueIsCredential(pkg, val) {
			return false
		}
		return bin.Op == token.EQL
	}
	switch {
	case p.isNilIdent(bin.Y):
		val = bin.X
	case p.isNilIdent(bin.X):
		val = bin.Y
	default:
		return p.isErrNoCookieCompare(pkg, bin)
	}
	if !p.authValueIsCredential(pkg, val) {
		return false
	}
	if p.exprIsErrorType(pkg, val) {
		return bin.Op == token.NEQ
	}
	return bin.Op == token.EQL
}

func (p *Program) isErrNoCookieCompare(pkg *packages.Package, bin *ast.BinaryExpr) bool {
	if bin == nil || bin.Op != token.EQL {
		return false
	}
	switch {
	case p.isHTTPErrNoCookie(pkg, bin.Y):
		return p.authValueIsCredential(pkg, bin.X)
	case p.isHTTPErrNoCookie(pkg, bin.X):
		return p.authValueIsCredential(pkg, bin.Y)
	}
	return false
}

func (p *Program) authMissingCompareValue(pkg *packages.Package, bin *ast.BinaryExpr) ast.Expr {
	if bin == nil {
		return nil
	}
	switch {
	case p.isEmptyStringLit(bin.Y), p.isNilIdent(bin.Y), p.isHTTPErrNoCookie(pkg, bin.Y):
		return bin.X
	case p.isEmptyStringLit(bin.X), p.isNilIdent(bin.X), p.isHTTPErrNoCookie(pkg, bin.X):
		return bin.Y
	}
	return nil
}

func (p *Program) isHTTPErrNoCookie(pkg *packages.Package, expr ast.Expr) bool {
	sel, ok := unparen(expr).(*ast.SelectorExpr)
	if !ok || sel.Sel == nil || sel.Sel.Name != "ErrNoCookie" {
		return false
	}
	obj := p.objectOf(pkg, sel.Sel)
	if obj == nil || obj.Pkg() == nil {
		return false
	}
	return obj.Pkg().Path() == pkgNetHTTP
}

func (p *Program) isErrorsIsNoCookieCall(pkg *packages.Package, call *ast.CallExpr) bool {
	if call == nil || len(call.Args) < 2 {
		return false
	}
	sc := p.resolveCall(pkg, call)
	if sc.Name != "Is" || sc.PkgPath != pkgErrors {
		return false
	}
	if !p.isHTTPErrNoCookie(pkg, call.Args[1]) {
		return false
	}
	return p.authValueIsCredential(pkg, call.Args[0])
}

func (p *Program) authValueIsCredential(pkg *packages.Package, expr ast.Expr) bool {
	schemes := p.authSchemesFromValue(pkg, expr)
	if len(schemes) == 1 {
		return true
	}
	return onlyCookieSchemes(schemes)
}

func (p *Program) exprIsErrorType(pkg *packages.Package, expr ast.Expr) bool {
	return isErrorType(p.typeOf(pkg, expr))
}

func (p *Program) isAuthEmptinessCompare(pkg *packages.Package, bin *ast.BinaryExpr) bool {
	if bin == nil {
		return false
	}
	switch {
	case p.isEmptyStringLit(bin.Y):
		return p.authValueIsCredential(pkg, bin.X)
	case p.isEmptyStringLit(bin.X):
		return p.authValueIsCredential(pkg, bin.Y)
	default:
		return false
	}
}

func (p *Program) isAuthNilCompare(pkg *packages.Package, bin *ast.BinaryExpr) bool {
	if bin == nil {
		return false
	}
	switch {
	case p.isNilIdent(bin.Y):
		return p.authValueIsCredential(pkg, bin.X)
	case p.isNilIdent(bin.X):
		return p.authValueIsCredential(pkg, bin.Y)
	default:
		return false
	}
}

func (p *Program) isNilIdent(expr ast.Expr) bool {
	id, ok := unparen(expr).(*ast.Ident)
	return ok && id.Name == "nil"
}

func (p *Program) authSchemesFromValue(pkg *packages.Package, expr ast.Expr) []string {
	return p.authSchemesFromValueSeen(pkg, expr, nil, 0)
}

func (p *Program) authSchemesFromValueSeen(pkg *packages.Package, expr ast.Expr, seen map[types.Object]bool, depth int) []string {
	if pkg == nil || expr == nil || depth > maxHandlerDepth {
		return nil
	}
	expr = unparen(expr)
	switch e := expr.(type) {
	case *ast.CallExpr:
		if arg, ok := p.stringNormalizationArg(pkg, e); ok {
			return p.authSchemesFromValueSeen(pkg, arg, seen, depth+1)
		}
		return p.authSchemesFromCall(pkg, e)
	case *ast.Ident:
		return p.authSchemesFromIdentSeen(pkg, e, seen, depth)
	case *ast.SelectorExpr:
		return p.authSchemesFromValueSeen(pkg, e.X, seen, depth+1)
	case *ast.IndexExpr:
		if schemes := p.sessionValuesIndexSchemes(pkg, e, seen, depth); len(schemes) > 0 {
			return schemes
		}
		return p.authSchemesFromValueSeen(pkg, e.X, seen, depth+1)
	case *ast.TypeAssertExpr:
		return p.authSchemesFromValueSeen(pkg, e.X, seen, depth+1)
	case *ast.StarExpr:
		return p.authSchemesFromValueSeen(pkg, e.X, seen, depth+1)
	case *ast.UnaryExpr:
		if e.Op == token.AND || e.Op == token.MUL {
			return p.authSchemesFromValueSeen(pkg, e.X, seen, depth+1)
		}
	}
	return nil
}

func (p *Program) authSchemesFromIdent(pkg *packages.Package, id *ast.Ident) []string {
	return p.authSchemesFromIdentSeen(pkg, id, nil, 0)
}

func (p *Program) authSchemesFromIdentSeen(pkg *packages.Package, id *ast.Ident, seen map[types.Object]bool, depth int) []string {
	if id == nil {
		return nil
	}
	obj := p.objectOf(pkg, id)
	if obj == nil {
		return nil
	}
	if seen[obj] {
		return nil
	}
	if seen == nil {
		seen = map[types.Object]bool{}
	}
	seen[obj] = true
	inits := p.credentialInitsBefore(pkg, obj, id.Pos())
	switch len(inits) {
	case 0:
		return nil
	case 1:
		return p.authSchemesFromValueSeen(pkg, inits[0], seen, depth+1)
	default:
		var cookie []string
		for _, init := range inits {
			if init == nil || init == id {
				return nil
			}
			schemes := p.authSchemesFromValueSeen(pkg, init, cloneObjSeen(seen), depth+1)
			if !onlyCookieSchemes(schemes) {
				return nil
			}
			cookie = append(cookie, schemes...)
		}
		return uniqueStrings(cookie)
	}
}

func (p *Program) credentialInitsBefore(pkg *packages.Package, obj types.Object, at token.Pos) []ast.Expr {
	if p == nil || obj == nil {
		return nil
	}
	inits := p.varInits[obj]
	if len(inits) == 0 {
		return nil
	}
	var live []varInit
	for _, in := range inits {
		if at.IsValid() && in.pos >= at {
			continue
		}
		if in.expr == nil || p.isSelfStringNormalization(pkg, obj, in.expr) {
			continue
		}
		live = append(live, in)
	}
	var out []ast.Expr
	for i, in := range live {
		killed := false
		for _, later := range live[i+1:] {
			if !p.assignIsConditionalForUse(pkg, later.pos, at) {
				killed = true
				break
			}
		}
		if !killed {
			out = append(out, in.expr)
		}
	}
	return out
}

// assignIsConditionalForUse reports whether assignPos is inside a
// conditional body that does not also contain usePos. An assignment in
// the same if/for/switch body as the later check replaces earlier
// definitions for that check; an assignment in a different branch is a
// genuine fallback.
func (p *Program) assignIsConditionalForUse(pkg *packages.Package, assignPos, usePos token.Pos) bool {
	if pkg == nil || !assignPos.IsValid() {
		return false
	}
	body := funcBodyOf(enclosingFunc(pkg, assignPos))
	if body == nil {
		return false
	}
	var cond bool
	ast.Inspect(body, func(n ast.Node) bool {
		if cond || n == nil {
			return false
		}
		if assignPos < n.Pos() || assignPos >= n.End() {
			return false
		}
		var b ast.Node
		switch s := n.(type) {
		case *ast.IfStmt:
			if nodeContainsPos(s.Body, assignPos) {
				b = s.Body
			} else if blk, ok := s.Else.(*ast.BlockStmt); ok && nodeContainsPos(blk, assignPos) {
				b = blk
			}
		case *ast.ForStmt:
			if nodeContainsPos(s.Body, assignPos) {
				b = s.Body
			}
		case *ast.RangeStmt:
			if nodeContainsPos(s.Body, assignPos) {
				b = s.Body
			}
		case *ast.SwitchStmt:
			if nodeContainsPos(s.Body, assignPos) {
				b = s.Body
			}
		case *ast.TypeSwitchStmt:
			if nodeContainsPos(s.Body, assignPos) {
				b = s.Body
			}
		case *ast.SelectStmt:
			if nodeContainsPos(s.Body, assignPos) {
				b = s.Body
			}
		}
		if b != nil && !nodeContainsPos(b, usePos) {
			cond = true
			return false
		}
		return true
	})
	return cond
}

func cloneObjSeen(seen map[types.Object]bool) map[types.Object]bool {
	if seen == nil {
		return nil
	}
	out := make(map[types.Object]bool, len(seen))
	for k, v := range seen {
		out[k] = v
	}
	return out
}

func onlyCookieSchemes(schemes []string) bool {
	if len(schemes) == 0 {
		return false
	}
	for _, s := range schemes {
		if _, ok := cookieNameFromSchemeKey(s); !ok {
			return false
		}
	}
	return true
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
	case *ast.CallExpr:
		return p.boolHelperMethodReachable(pkg, e, filterMethod, 0, nil)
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

func cookieSchemeKey(cookieName string) string {
	return cookieSchemePrefix + cookieName
}

func cookieNameFromSchemeKey(key string) (string, bool) {
	if !strings.HasPrefix(key, cookieSchemePrefix) {
		return "", false
	}
	name := strings.TrimPrefix(key, cookieSchemePrefix)
	if name == "" {
		return "", false
	}
	return name, true
}

func cookieComponentName(index int) string {
	if index <= 0 {
		return schemeCookieAuth
	}
	return schemeCookieAuth + strconv.Itoa(index+1)
}

func cookieAuthScheme(component, cookieName string) SecurityScheme {
	return SecurityScheme{Name: component, Type: "apiKey", In: InCookie, HeaderName: cookieName}
}

func collectSecuritySchemes(routes []Route) []SecurityScheme {
	cookieSet := map[string]struct{}{}
	for _, r := range routes {
		for _, req := range r.Security {
			for name := range req {
				if cookie, ok := cookieNameFromSchemeKey(name); ok {
					cookieSet[cookie] = struct{}{}
				}
			}
		}
	}
	cookieNames := make([]string, 0, len(cookieSet))
	for n := range cookieSet {
		cookieNames = append(cookieNames, n)
	}
	sort.Strings(cookieNames)
	cookieMap := make(map[string]string, len(cookieNames))
	for i, n := range cookieNames {
		cookieMap[cookieSchemeKey(n)] = cookieComponentName(i)
	}
	if len(cookieMap) > 0 {
		for i := range routes {
			routes[i].Security = rewriteCookieSecurity(routes[i].Security, cookieMap)
		}
	}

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
	for i, n := range cookieNames {
		s := cookieAuthScheme(cookieComponentName(i), n)
		seen[s.Name] = s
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

func rewriteCookieSecurity(reqs []SecurityRequirement, cookieMap map[string]string) []SecurityRequirement {
	if len(reqs) == 0 || len(cookieMap) == 0 {
		return reqs
	}
	out := make([]SecurityRequirement, 0, len(reqs))
	for _, req := range reqs {
		nreq := SecurityRequirement{}
		for k, v := range req {
			if mapped, ok := cookieMap[k]; ok {
				nreq[mapped] = v
				continue
			}
			nreq[k] = v
		}
		out = append(out, nreq)
	}
	return uniqueSecurityReqs(out)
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
