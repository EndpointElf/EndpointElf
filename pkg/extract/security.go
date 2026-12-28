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

func attachSecurityGate(p *Program, pkg *packages.Package, info *handlerInfo, filterMethod string, bodies ...*ast.BlockStmt) {
	if info == nil {
		return
	}
	for _, body := range bodies {
		if gates := p.sequentialAuthRejectGates(pkg, requestPathBlock(body), filterMethod); len(gates) > 0 {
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

// sequentialAuthRejectGates reports independent early-reject checks on
// different auth headers in one body, each returning 401/403, with no OR
// combining them. Reachable checks are AND gates. A body that OR-combines
// schemes in one condition is left to gateAlternativesFromInfo. Only checks
// reachable for filterMethod that apply on every successful path are
// included, plus unconditional helper calls.
func (p *Program) sequentialAuthRejectGates(pkg *packages.Package, body *ast.BlockStmt, filterMethod string) [][]SecurityRequirement {
	if body == nil {
		return nil
	}
	gates, orAbort := p.collectAuthRejectGates(pkg, body.List, filterMethod, 0, map[token.Pos]bool{})
	if orAbort {
		return nil
	}
	return gates
}

func (p *Program) collectAuthRejectGates(pkg *packages.Package, stmts []ast.Stmt, filterMethod string, depth int, seen map[token.Pos]bool) (gates [][]SecurityRequirement, orAbort bool) {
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
					nested, abort := p.collectAuthRejectGates(pkg, elseStmts(s.Else), filterMethod, depth, seen)
					if abort {
						return nil, true
					}
					gates = append(gates, nested...)
				}
			case triTrue:
				g, ok, abort := p.ifSequentialGate(pkg, s, filterMethod)
				if abort {
					return nil, true
				}
				if ok {
					gates = append(gates, g)
				}
				if s.Body != nil {
					nested, nAbort := p.collectAuthRejectGates(pkg, s.Body.List, filterMethod, depth, seen)
					if nAbort {
						return nil, true
					}
					gates = append(gates, nested...)
				}
			case triUnknown:
				g, ok, abort := p.ifSequentialGate(pkg, s, filterMethod)
				if abort {
					return nil, true
				}
				if ok {
					gates = append(gates, g)
				}
			}
		case *ast.BlockStmt:
			nested, abort := p.collectAuthRejectGates(pkg, s.List, filterMethod, depth, seen)
			if abort {
				return nil, true
			}
			gates = append(gates, nested...)
		case *ast.ExprStmt:
			call, ok := unparen(s.X).(*ast.CallExpr)
			if !ok || p.callWritesAuthReject(pkg, call) {
				continue
			}
			gates = append(gates, p.helperAuthRejectGates(pkg, call, filterMethod, depth, seen)...)
		}
	}
	return gates, false
}

func (p *Program) helperAuthRejectGates(pkg *packages.Package, call *ast.CallExpr, filterMethod string, depth int, seen map[token.Pos]bool) [][]SecurityRequirement {
	if call == nil || seen == nil {
		return nil
	}
	var out [][]SecurityRequirement
	for _, ref := range p.calleeFuncDecls(pkg, call) {
		if ref.decl == nil || ref.decl.Body == nil {
			continue
		}
		pos := ref.decl.Body.Pos()
		if seen[pos] {
			continue
		}
		seen[pos] = true
		body := requestPathBlock(ref.decl.Body)
		nested, abort := p.collectAuthRejectGates(ref.pkg, body.List, filterMethod, depth+1, seen)
		if abort {
			continue
		}
		out = append(out, nested...)
	}
	return out
}

func (p *Program) ifSequentialGate(pkg *packages.Package, ifs *ast.IfStmt, filterMethod string) (gate []SecurityRequirement, ok bool, orAbort bool) {
	if ifs == nil {
		return nil, false, false
	}
	schemes, orCombined := p.ifAuthSchemes(pkg, ifs)
	if orCombined && len(schemes) > 1 {
		return nil, false, true
	}
	if !p.blockWritesAuthReject(pkg, ifs.Body) {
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
			name := callName(call)
			switch name {
			case "HasPrefix", "TrimPrefix", "Cut", "CutPrefix":
				schemes = append(schemes, p.authSchemesFromCall(pkg, call)...)
				return false
			default:
				schemes = append(schemes, p.authSchemesFromCall(pkg, call)...)
			}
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

func (p *Program) blockWritesAuthReject(pkg *packages.Package, body *ast.BlockStmt) bool {
	if body == nil {
		return false
	}
	sawReject := false
	sawReturn := false
	for _, stmt := range body.List {
		if exprStmt, ok := stmt.(*ast.ExprStmt); ok && p.callWritesAuthReject(pkg, callExprOf(exprStmt.X)) {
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

func (p *Program) callWritesAuthReject(pkg *packages.Package, call *ast.CallExpr) bool {
	if call == nil {
		return false
	}
	sc := p.resolveCall(pkg, call)
	if sc.Name == "Error" && sc.PkgPath == pkgNetHTTP && len(call.Args) >= 3 {
		if !p.isResponseWriterExpr(pkg, call.Args[0]) {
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
		if len(call.Args) < 1 || !p.isResponseWriterExpr(pkg, sel.X) {
			return false
		}
		return p.isAuthRejectStatus(pkg, call.Args[0])
	case "AbortWithStatus", "AbortWithStatusJSON", "AbortWithError":
		if len(call.Args) < 1 || !isGinContextType(p.typeOf(pkg, sel.X)) {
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
			name := callName(call)
			switch name {
			case "HasPrefix", "TrimPrefix", "Cut", "CutPrefix":
				names = append(names, p.authSchemesFromCall(pkg, call)...)
				return false
			default:
				names = append(names, p.authSchemesFromCall(pkg, call)...)
			}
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
		if len(call.Args) < 1 || !p.isHTTPHeaderRecv(pkg, call) {
			return nil
		}
		return p.schemeFromHeaderNameArg(call.Args[0])
	case "GetHeader":
		if len(call.Args) < 1 || !isGinContextType(p.typeOf(pkg, recvOf(call))) {
			return nil
		}
		return p.schemeFromHeaderNameArg(call.Args[0])
	case "HasPrefix", "TrimPrefix", "Cut", "CutPrefix":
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
		if !p.isHTTPHeaderRecv(pkg, call) {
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
	return isHTTPHeaderType(p.typeOf(pkg, recvOf(call)))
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
	return len(initSchemes) == 1 && p.isOKAuthCheck(ifs.Cond)
}

func (p *Program) isOKAuthCheck(expr ast.Expr) bool {
	expr = unparen(expr)
	if un, ok := expr.(*ast.UnaryExpr); ok && un.Op == token.NOT {
		id, ok := unparen(un.X).(*ast.Ident)
		return ok && id.Name == "ok"
	}
	bin, ok := expr.(*ast.BinaryExpr)
	if !ok || (bin.Op != token.EQL && bin.Op != token.NEQ) {
		id, isID := expr.(*ast.Ident)
		return isID && id.Name == "ok"
	}
	id, okID := unparen(bin.X).(*ast.Ident)
	if !okID || id.Name != "ok" {
		id, okID = unparen(bin.Y).(*ast.Ident)
		if !okID || id.Name != "ok" {
			return false
		}
	}
	return true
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
	leftCall, leftIsCall := unparen(bin.X).(*ast.CallExpr)
	rightCall, rightIsCall := unparen(bin.Y).(*ast.CallExpr)
	switch {
	case leftIsCall && p.isEmptyStringLit(bin.Y):
		return len(p.authSchemesFromCall(pkg, leftCall)) == 1
	case rightIsCall && p.isEmptyStringLit(bin.X):
		return len(p.authSchemesFromCall(pkg, rightCall)) == 1
	default:
		return false
	}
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
