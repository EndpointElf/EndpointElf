package extract

import (
	"go/ast"
	"go/token"
	"go/types"
	"net/http"
	"strings"

	"golang.org/x/tools/go/packages"
)

const (
	mcpJSONRPCRequestName  = "JSONRPCRequest"
	mcpJSONRPCResponseName = "JSONRPCResponse"
	mcpJSONRPCVersion      = "2.0"
	maxMCPDepth            = 16
)

func (p *Program) applyMCPStreamableHTTP(pkg *packages.Package, expr ast.Expr, info *handlerInfo, filterMethod string, schemas map[string]*Schema) {
	if info == nil || !p.usesMCPSDK() || !p.reachesMCPStreamableHTTP(pkg, expr, 0, nil, mcpReachCtx{filterMethod: filterMethod}) {
		return
	}
	if filterMethod == http.MethodPost {
		info.body = mcpJSONRPCRequestBody(schemas)
		applyMCPJSONRPCSuccess(info, schemas)
		return
	}
	if filterMethod == http.MethodDelete {
		applyMCPDeleteSuccess(info)
	}
}

func mcpJSONRPCRequestBody(schemas map[string]*Schema) *Body {
	return &Body{
		ContentType: "application/json",
		Schema:      mcpNamedSchema(schemas, mcpJSONRPCRequestName, mcpJSONRPCRequestSchema()),
		Required:    true,
	}
}

func mcpJSONRPCResponseBody(schemas map[string]*Schema) *Body {
	sch := mcpNamedSchema(schemas, mcpJSONRPCResponseName, mcpJSONRPCResponseSchema())
	return &Body{
		ContentType: "application/json",
		Schema:      sch,
		Required:    true,
		Alternates: []*Body{{
			ContentType: "text/event-stream",
			Schema:      sch,
			Required:    true,
		}},
	}
}

func mcpJSONRPCRequestSchema() *Schema {
	return &Schema{
		Name: mcpJSONRPCRequestName,
		Type: "object",
		Properties: []Prop{
			{Name: "jsonrpc", Schema: &Schema{Type: "string", Example: mcpJSONRPCVersion}},
			{Name: "method", Schema: &Schema{Type: "string"}},
			{Name: "id", Schema: mcpJSONRPCIDSchema()},
			{Name: "params", Schema: &Schema{Type: "object"}},
		},
		Required: []string{"jsonrpc", "method"},
	}
}

func mcpJSONRPCResponseSchema() *Schema {
	return &Schema{
		Name: mcpJSONRPCResponseName,
		Type: "object",
		Properties: []Prop{
			{Name: "jsonrpc", Schema: &Schema{Type: "string", Example: mcpJSONRPCVersion}},
			{Name: "id", Schema: mcpJSONRPCIDSchema()},
			{Name: "result", Schema: &Schema{Type: "object"}},
			{Name: "error", Schema: &Schema{Type: "object"}},
		},
	}
}

func mcpJSONRPCIDSchema() *Schema {
	// OpenAPI 3.0 oneOf does not admit null when paired with nullable: true,
	// so null is a sibling alternative via anyOf of nullable string/number.
	return &Schema{
		AnyOf: []*Schema{
			{Type: "string", Nullable: true},
			{Type: "number", Nullable: true},
		},
	}
}

func mcpNamedSchema(schemas map[string]*Schema, name string, def *Schema) *Schema {
	if schemas == nil {
		return def
	}
	if existing, ok := schemas[name]; ok && existing != nil {
		if schemasStructurallyEqual(existing, def, schemas, nil) {
			return &Schema{Ref: name}
		}
		return def
	}
	if def != nil {
		def.Name = name
	}
	schemas[name] = def
	return &Schema{Ref: name}
}

func applyMCPJSONRPCSuccess(info *handlerInfo, schemas map[string]*Schema) {
	body := mcpJSONRPCResponseBody(schemas)
	for i := range info.responses {
		if info.responses[i].Status != http.StatusOK {
			continue
		}
		info.responses[i].Body = body
		info.responses[i].Headers = dropHTMLContentTypeHeaders(info.responses[i].Headers)
		return
	}
	info.responses = append(info.responses, Response{
		Status:      http.StatusOK,
		Description: statusText(http.StatusOK),
		Body:        body,
	})
}

func applyMCPDeleteSuccess(info *handlerInfo) {
	for i := range info.responses {
		if info.responses[i].Status != http.StatusOK {
			continue
		}
		info.responses[i].Headers = dropHTMLContentTypeHeaders(info.responses[i].Headers)
		info.responses[i].Body = dropHTMLBody(info.responses[i].Body)
		return
	}
	info.responses = append(info.responses, Response{
		Status:      http.StatusOK,
		Description: statusText(http.StatusOK),
	})
}

func dropHTMLContentTypeHeaders(hs []Header) []Header {
	if len(hs) == 0 {
		return hs
	}
	out := hs[:0]
	for _, h := range hs {
		if strings.EqualFold(h.Name, "Content-Type") && strings.Contains(strings.ToLower(h.Description), "text/html") {
			continue
		}
		out = append(out, h)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func dropHTMLBody(b *Body) *Body {
	if b == nil {
		return nil
	}
	if htmlContentType(b.ContentType) {
		return nil
	}
	var alts []*Body
	for _, a := range b.Alternates {
		if a == nil || htmlContentType(a.ContentType) {
			continue
		}
		alts = append(alts, a)
	}
	if len(alts) == len(b.Alternates) {
		return b
	}
	out := *b
	out.Alternates = alts
	return &out
}

func htmlContentType(ct string) bool {
	return strings.Contains(strings.ToLower(ct), "text/html")
}

func (p *Program) usesMCPSDK() bool {
	if p == nil {
		return false
	}
	if p.mcpSDKChecked {
		return p.mcpSDK
	}
	p.mcpSDKChecked = true
	for _, pkg := range p.pkgs {
		if pkg == nil {
			continue
		}
		if pkg.PkgPath == pkgMCP {
			p.mcpSDK = true
			return true
		}
		for path := range pkg.Imports {
			if path == pkgMCP {
				p.mcpSDK = true
				return true
			}
		}
	}
	return false
}

func (p *Program) isMCPStreamableHTTPCall(pkg *packages.Package, call *ast.CallExpr) bool {
	if call == nil {
		return false
	}
	sc := p.resolveCall(pkg, call)
	if sc.Name != "NewStreamableHTTPHandler" {
		return false
	}
	if sc.PkgPath == pkgMCP {
		return true
	}
	sel, ok := unparen(call.Fun).(*ast.SelectorExpr)
	return ok && p.isPkgName(pkg, sel.X, pkgMCP)
}

type mcpRecvBind struct {
	expr  ast.Expr
	pkg   *packages.Package
	param types.Object
}

type mcpReachCtx struct {
	filterMethod string
	recvExpr     ast.Expr
	recvPkg      *packages.Package
	recvParam    types.Object
	liveReq      types.Object
	outer        []mcpRecvBind
}

func (ctx mcpReachCtx) withRecv(expr ast.Expr, pkg *packages.Package, param types.Object) mcpReachCtx {
	sub := ctx
	if ctx.recvExpr != nil || ctx.recvParam != nil {
		outer := make([]mcpRecvBind, len(ctx.outer)+1)
		copy(outer, ctx.outer)
		outer[len(ctx.outer)] = mcpRecvBind{expr: ctx.recvExpr, pkg: ctx.recvPkg, param: ctx.recvParam}
		sub.outer = outer
	}
	sub.recvExpr = expr
	sub.recvPkg = pkg
	sub.recvParam = param
	return sub
}

func (p *Program) defaultRouteMethods(pkg *packages.Package, handler ast.Expr) []string {
	if p.usesMCPSDK() && p.reachesMCPStreamableHTTP(pkg, handler, 0, nil, mcpReachCtx{}) {
		return []string{http.MethodGet, http.MethodPost, http.MethodDelete}
	}
	return []string{http.MethodGet}
}

func (p *Program) reachesMCPStreamableHTTP(pkg *packages.Package, expr ast.Expr, depth int, seen map[token.Pos]bool, ctx mcpReachCtx) bool {
	if pkg == nil || expr == nil || depth > maxMCPDepth || !p.usesMCPSDK() {
		return false
	}
	if seen == nil {
		seen = map[token.Pos]bool{}
	}
	expr = unparen(expr)
	if pos := expr.Pos(); pos.IsValid() {
		if seen[pos] {
			return false
		}
		seen[pos] = true
		defer delete(seen, pos)
	}
	switch e := expr.(type) {
	case *ast.CallExpr:
		if p.isMCPStreamableHTTPCall(pkg, e) {
			return true
		}
		if bodyPkg, body, _, fn := p.constructorCallBody(pkg, e); body != nil {
			var recvExpr ast.Expr
			var recvPkg *packages.Package
			if sel, ok := unparen(e.Fun).(*ast.SelectorExpr); ok {
				recvExpr = sel.X
				recvPkg = pkg
			}
			var recvParam types.Object
			if decl, ok := fn.(*ast.FuncDecl); ok {
				recvParam = methodRecvObj(bodyPkg, decl)
			}
			sub := ctx.withRecv(recvExpr, recvPkg, recvParam)
			if live := p.funcRequestParam(bodyPkg, fn); live != nil {
				sub.liveReq = live
			}
			if p.bodyReachesMCPStreamableHTTP(bodyPkg, body, depth+1, seen, sub) {
				return true
			}
		}
		if p.isHTTPHelperCall(pkg, e) && p.helperCallReachesMCP(pkg, e, depth, seen, ctx) {
			return true
		}
		for i, a := range e.Args {
			if !p.shouldFollowHandlerArg(pkg, e, i) {
				continue
			}
			if p.reachesMCPStreamableHTTP(pkg, a, depth+1, seen, ctx) {
				return true
			}
		}
		if p.reachesMCPStreamableHTTP(pkg, e.Fun, depth+1, seen, ctx) {
			return true
		}
	case *ast.Ident:
		if assigns := p.identMCPAssigns(pkg, e); len(assigns) > 0 {
			return p.exprsAllReachMCP(pkg, assigns, depth, seen, ctx)
		}
	case *ast.SelectorExpr:
		if inits := p.handlerFieldInits(pkg, e, ctx); len(inits) > 0 {
			return p.fieldInitsAllReachMCP(pkg, inits, depth, seen, ctx)
		}
		if !p.selectorIsMethodValue(pkg, e) {
			return false
		}
	case *ast.FuncLit:
		sub := ctx
		if live := p.funcRequestParam(pkg, e); live != nil {
			sub.liveReq = live
		}
		return p.bodyReachesMCPStreamableHTTP(pkg, e.Body, depth+1, seen, sub)
	case *ast.UnaryExpr:
		return p.reachesMCPStreamableHTTP(pkg, e.X, depth+1, seen, ctx)
	case *ast.ParenExpr:
		return p.reachesMCPStreamableHTTP(pkg, e.X, depth, seen, ctx)
	}
	for _, h := range p.resolveHandler(pkg, expr, depth) {
		if h.body == nil {
			continue
		}
		hPkg := h.pkg
		if hPkg == nil {
			hPkg = pkg
		}
		var recvParam types.Object
		if decl, ok := h.fn.(*ast.FuncDecl); ok {
			recvParam = methodRecvObj(hPkg, decl)
		}
		sub := ctx.withRecv(nestedHandlerRecvExpr(expr), pkg, recvParam)
		if live := p.funcRequestParam(hPkg, h.fn); live != nil {
			sub.liveReq = live
		}
		if p.bodyReachesMCPStreamableHTTP(hPkg, h.body, depth+1, seen, sub) {
			return true
		}
	}
	return false
}

func nestedHandlerRecvExpr(expr ast.Expr) ast.Expr {
	expr = unparen(expr)
	switch x := expr.(type) {
	case *ast.SelectorExpr:
		return x.X
	case *ast.CompositeLit, *ast.Ident, *ast.UnaryExpr, *ast.CallExpr:
		return x
	}
	return nil
}

func (p *Program) selectorIsMethodValue(pkg *packages.Package, sel *ast.SelectorExpr) bool {
	if sel == nil || sel.Sel == nil {
		return false
	}
	if obj := p.objectOf(pkg, sel); obj != nil {
		_, ok := obj.(*types.Func)
		return ok
	}
	return lookupMethod(p.typeOf(pkg, sel.X), sel.Sel.Name) != nil
}

func (p *Program) identMCPAssigns(pkg *packages.Package, e *ast.Ident) []ast.Expr {
	obj := p.objectOf(pkg, e)
	same, pkgLevel := p.collectObjAssigns(pkg, obj, e)
	chosen := same
	if len(chosen) == 0 {
		chosen = pkgLevel
	}
	var uncond []objAssign
	for _, c := range chosen {
		if c.fn != nil && assignIsConditional(c.fn, c.pos) {
			continue
		}
		uncond = append(uncond, c)
	}
	if len(uncond) > 0 {
		if rhs := latestObjAssign(uncond).rhs; rhs != nil {
			return []ast.Expr{rhs}
		}
		return nil
	}
	if defs := p.identDefineInits(obj); len(defs) > 0 {
		return defs
	}
	if len(chosen) > 0 {
		var out []ast.Expr
		for _, c := range chosen {
			if c.rhs != nil {
				out = append(out, c.rhs)
			}
		}
		return out
	}
	var out []ast.Expr
	for _, init := range p.varInits[obj] {
		if init.expr != nil {
			out = append(out, init.expr)
		}
	}
	return out
}

func (p *Program) identDefineInits(obj types.Object) []ast.Expr {
	if p == nil || obj == nil {
		return nil
	}
	var out []ast.Expr
	for _, init := range p.varInits[obj] {
		if init.tok == token.DEFINE && init.expr != nil {
			out = append(out, init.expr)
		}
	}
	return out
}

func assignIsConditional(fn ast.Node, pos token.Pos) bool {
	if fn == nil || !pos.IsValid() {
		return false
	}
	var body *ast.BlockStmt
	switch n := fn.(type) {
	case *ast.FuncDecl:
		body = n.Body
	case *ast.FuncLit:
		body = n.Body
	}
	if body == nil {
		return false
	}
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		if found || n == nil {
			return false
		}
		switch n.(type) {
		case *ast.IfStmt, *ast.ForStmt, *ast.RangeStmt, *ast.SwitchStmt, *ast.TypeSwitchStmt, *ast.SelectStmt:
			if n.Pos() <= pos && pos < n.End() {
				found = true
			}
			return false
		}
		return true
	})
	return found
}

func (p *Program) exprsAllReachMCP(pkg *packages.Package, exprs []ast.Expr, depth int, seen map[token.Pos]bool, ctx mcpReachCtx) bool {
	all := true
	any := false
	for _, a := range exprs {
		if p.reachesMCPStreamableHTTP(pkg, a, depth+1, seen, ctx) {
			any = true
		} else {
			all = false
		}
	}
	return all && any
}

func (p *Program) fieldInitsAllReachMCP(pkg *packages.Package, inits []fieldInit, depth int, seen map[token.Pos]bool, ctx mcpReachCtx) bool {
	all := true
	any := false
	for _, init := range inits {
		initPkg := init.pkg
		if initPkg == nil {
			initPkg = pkg
		}
		if p.reachesMCPStreamableHTTP(initPkg, init.expr, depth+1, seen, ctx) {
			any = true
		} else {
			all = false
		}
	}
	return all && any
}

type mcpFlow struct {
	mcp    bool
	stop   bool
	brk    bool
	mayBrk bool
}

func (p *Program) bodyReachesMCPStreamableHTTP(pkg *packages.Package, body *ast.BlockStmt, depth int, seen map[token.Pos]bool, ctx mcpReachCtx) bool {
	if pkg == nil || body == nil || depth > maxMCPDepth {
		return false
	}
	return p.stmtsReachMCPFlow(pkg, body.List, depth, seen, ctx).mcp
}

func (p *Program) stmtsReachMCPFlow(pkg *packages.Package, stmts []ast.Stmt, depth int, seen map[token.Pos]bool, ctx mcpReachCtx) mcpFlow {
	mayBrk := false
	for _, st := range stmts {
		got := p.stmtReachMCPFlow(pkg, st, depth, seen, ctx)
		if got.mcp {
			return mcpFlow{mcp: true, stop: got.stop, brk: got.brk, mayBrk: mayBrk || got.mayBrk || got.brk}
		}
		if got.brk {
			return mcpFlow{brk: true, mayBrk: true}
		}
		if got.stop {
			return mcpFlow{stop: true, mayBrk: mayBrk || got.mayBrk}
		}
		if got.mayBrk {
			mayBrk = true
		}
	}
	return mcpFlow{mayBrk: mayBrk}
}

func (p *Program) stmtReachMCPFlow(pkg *packages.Package, stmt ast.Stmt, depth int, seen map[token.Pos]bool, ctx mcpReachCtx) mcpFlow {
	switch s := stmt.(type) {
	case *ast.BlockStmt:
		return p.stmtsReachMCPFlow(pkg, s.List, depth, seen, ctx)
	case *ast.IfStmt:
		return p.ifReachMCPFlow(pkg, s, depth, seen, ctx)
	case *ast.SwitchStmt:
		return p.switchReachMCPFlow(pkg, s, depth, seen, ctx)
	case *ast.ReturnStmt:
		mcp := false
		for _, r := range s.Results {
			if p.reachesMCPStreamableHTTP(pkg, r, depth+1, seen, ctx) {
				mcp = true
				break
			}
		}
		return mcpFlow{mcp: mcp, stop: true}
	case *ast.BranchStmt:
		if s.Tok == token.BREAK {
			return mcpFlow{brk: true}
		}
		return mcpFlow{}
	case *ast.ExprStmt:
		return mcpFlow{mcp: p.invokedExprReachesMCP(pkg, s.X, depth, seen, ctx)}
	}
	return mcpFlow{}
}

func (p *Program) ifReachMCPFlow(pkg *packages.Package, s *ast.IfStmt, depth int, seen map[token.Pos]bool, ctx mcpReachCtx) mcpFlow {
	reach := triUnknown
	if ctx.filterMethod != "" {
		reach = p.evalMethodGuardCond(pkg, s.Cond, ctx.filterMethod, depth, seen, ctx.liveReq)
	}
	if reach == triTrue {
		return p.stmtReachMCPFlow(pkg, s.Body, depth, seen, ctx)
	}
	if reach == triFalse {
		if s.Else != nil {
			return p.stmtReachMCPFlow(pkg, s.Else, depth, seen, ctx)
		}
		return mcpFlow{}
	}
	body := p.stmtReachMCPFlow(pkg, s.Body, depth, seen, ctx)
	if body.mcp {
		return body
	}
	if s.Else == nil {
		return mcpFlow{mayBrk: body.brk || body.mayBrk}
	}
	els := p.stmtReachMCPFlow(pkg, s.Else, depth, seen, ctx)
	if els.mcp {
		return els
	}
	return mcpFlow{
		stop:   body.stop && els.stop,
		brk:    body.brk && els.brk,
		mayBrk: body.brk || body.mayBrk || els.brk || els.mayBrk,
	}
}

func (p *Program) switchReachMCPFlow(pkg *packages.Package, s *ast.SwitchStmt, depth int, seen map[token.Pos]bool, ctx mcpReachCtx) mcpFlow {
	if s == nil || s.Body == nil {
		return mcpFlow{}
	}
	type swCase struct {
		body  []ast.Stmt
		reach tribool
	}
	var cases []swCase
	defaultIdx := -1
	anyTrue := false
	allNonDefaultFalse := true
	for _, stmt := range s.Body.List {
		cc, ok := stmt.(*ast.CaseClause)
		if !ok {
			continue
		}
		if cc.List == nil {
			defaultIdx = len(cases)
			cases = append(cases, swCase{body: cc.Body, reach: triUnknown})
			continue
		}
		reach := triUnknown
		if ctx.filterMethod != "" {
			reach = p.evalSwitchCaseList(pkg, s, cc, ctx.filterMethod, depth, seen, ctx)
		}
		if reach == triTrue {
			anyTrue = true
			allNonDefaultFalse = false
		} else if reach != triFalse {
			allNonDefaultFalse = false
		}
		cases = append(cases, swCase{body: cc.Body, reach: reach})
	}
	if defaultIdx >= 0 && ctx.filterMethod != "" {
		switch {
		case anyTrue:
			cases[defaultIdx].reach = triFalse
		case allNonDefaultFalse:
			cases[defaultIdx].reach = triTrue
		}
	}
	chosen := make([]bool, len(cases))
	guaranteed := defaultIdx >= 0
	for i, c := range cases {
		if c.reach == triFalse {
			continue
		}
		for j := i; j < len(cases); j++ {
			chosen[j] = true
			if !caseEndsWithFallthrough(cases[j].body) {
				break
			}
		}
		if c.reach == triTrue {
			guaranteed = true
			break
		}
	}
	mcp := false
	allStop := true
	n := 0
	seenCase := make([]bool, len(cases))
	for i := range cases {
		if !chosen[i] || seenCase[i] {
			continue
		}
		n++
		chainStop := false
		chainBrk := false
		chainMayBrk := false
		for j := i; j < len(cases); j++ {
			seenCase[j] = true
			got := p.stmtsReachMCPFlow(pkg, cases[j].body, depth, seen, ctx)
			if got.mcp {
				mcp = true
			}
			if got.brk {
				chainBrk = true
				chainMayBrk = true
			}
			if got.mayBrk {
				chainMayBrk = true
			}
			if !caseEndsWithFallthrough(cases[j].body) {
				chainStop = got.stop && !got.brk
				break
			}
		}
		if chainBrk || chainMayBrk || !chainStop {
			allStop = false
		}
	}
	if n == 0 {
		return mcpFlow{}
	}
	return mcpFlow{mcp: mcp, stop: guaranteed && allStop}
}

func (p *Program) evalSwitchCaseList(pkg *packages.Package, s *ast.SwitchStmt, cc *ast.CaseClause, filterMethod string, depth int, seen map[token.Pos]bool, ctx mcpReachCtx) tribool {
	if cc == nil || len(cc.List) == 0 {
		return triUnknown
	}
	anyTrue := false
	allFalse := true
	for _, e := range cc.List {
		var got tribool
		if s.Tag == nil {
			got = p.evalMethodGuardCond(pkg, e, filterMethod, depth, seen, ctx.liveReq)
		} else {
			got = p.evalSwitchTagCase(pkg, s.Tag, e, filterMethod, ctx.liveReq)
		}
		switch got {
		case triTrue:
			anyTrue = true
			allFalse = false
		case triUnknown:
			allFalse = false
		case triFalse:
		}
	}
	if anyTrue {
		return triTrue
	}
	if allFalse {
		return triFalse
	}
	return triUnknown
}

func (p *Program) evalSwitchTagCase(pkg *packages.Package, tag, caseExpr ast.Expr, filterMethod string, liveReq types.Object) tribool {
	if filterMethod == "" || !p.isRequestMethodExpr(pkg, tag) {
		return triUnknown
	}
	sel, ok := unparen(tag).(*ast.SelectorExpr)
	if !ok || liveReq == nil || p.objectOf(pkg, sel.X) != liveReq {
		return triUnknown
	}
	m, ok := p.methodValue(pkg, caseExpr)
	if !ok || !isHTTPMethod(m) {
		return triUnknown
	}
	if methodBranchTaken(m, true, filterMethod) {
		return triTrue
	}
	return triFalse
}

func (p *Program) invokedExprReachesMCP(pkg *packages.Package, expr ast.Expr, depth int, seen map[token.Pos]bool, ctx mcpReachCtx) bool {
	call, ok := unparen(expr).(*ast.CallExpr)
	if !ok {
		return false
	}
	if sel, ok := unparen(call.Fun).(*ast.SelectorExpr); ok && sel.Sel != nil && sel.Sel.Name == "ServeHTTP" {
		if p.reachesMCPStreamableHTTP(pkg, sel.X, depth+1, seen, ctx) {
			return true
		}
	}
	sc := p.resolveCall(pkg, call)
	if sc.Name == "ServeHTTP" && sc.RecvExpr != nil {
		if p.reachesMCPStreamableHTTP(pkg, sc.RecvExpr, depth+1, seen, ctx) {
			return true
		}
	}
	for i, a := range call.Args {
		if !p.shouldFollowHandlerArg(pkg, call, i) {
			continue
		}
		if p.reachesMCPStreamableHTTP(pkg, a, depth+1, seen, ctx) {
			return true
		}
	}
	if p.isHTTPHelperCall(pkg, call) {
		return p.helperCallReachesMCP(pkg, call, depth, seen, ctx)
	}
	return false
}

func (p *Program) isHTTPHelperCall(pkg *packages.Package, call *ast.CallExpr) bool {
	if call == nil || p.isMCPStreamableHTTPCall(pkg, call) {
		return false
	}
	if sel, ok := unparen(call.Fun).(*ast.SelectorExpr); ok && sel.Sel != nil && sel.Sel.Name == "ServeHTTP" {
		return false
	}
	if isHTTPHandlerFuncType(p.typeOf(pkg, call.Fun)) {
		return true
	}
	if lit := p.calleeLocalFuncLit(pkg, call); lit != nil && p.funcTypeIsHTTPHelper(pkg, lit.Type) {
		return true
	}
	for _, ref := range p.calleeFuncDecls(pkg, call) {
		if ref.decl == nil {
			continue
		}
		refPkg := ref.pkg
		if refPkg == nil {
			refPkg = pkg
		}
		if p.funcTypeIsHTTPHelper(refPkg, ref.decl.Type) {
			return true
		}
	}
	return false
}

func (p *Program) funcTypeIsHTTPHelper(pkg *packages.Package, ft *ast.FuncType) bool {
	if ft == nil || ft.Params == nil || (ft.Results != nil && len(ft.Results.List) > 0) {
		return false
	}
	n := 0
	var paramTypes []ast.Expr
	for _, field := range ft.Params.List {
		c := len(field.Names)
		if c == 0 {
			c = 1
		}
		for i := 0; i < c; i++ {
			paramTypes = append(paramTypes, field.Type)
			n++
		}
	}
	if n != 2 {
		return false
	}
	return isHTTPResponseWriterType(p.typeOf(pkg, paramTypes[0])) && isHTTPRequestType(deref(types.Unalias(p.typeOf(pkg, paramTypes[1]))))
}

func (p *Program) helperCallReachesMCP(pkg *packages.Package, call *ast.CallExpr, depth int, seen map[token.Pos]bool, ctx mcpReachCtx) bool {
	if lit := p.calleeLocalFuncLit(pkg, call); lit != nil && lit.Body != nil {
		sub := ctx
		if live := p.funcRequestParam(pkg, lit); live != nil {
			sub.liveReq = live
		}
		if p.bodyReachesMCPStreamableHTTP(pkg, lit.Body, depth+1, seen, sub) {
			return true
		}
	}
	for _, ref := range p.calleeFuncDecls(pkg, call) {
		if ref.decl == nil || ref.decl.Body == nil {
			continue
		}
		refPkg := ref.pkg
		if refPkg == nil {
			refPkg = pkg
		}
		sub := ctx
		if live := p.funcRequestParam(refPkg, ref.decl); live != nil {
			sub.liveReq = live
		}
		if p.bodyReachesMCPStreamableHTTP(refPkg, ref.decl.Body, depth+1, seen, sub) {
			return true
		}
	}
	return false
}

func (p *Program) handlerFieldInits(pkg *packages.Package, sel *ast.SelectorExpr, ctx mcpReachCtx) []fieldInit {
	if sel == nil || sel.Sel == nil {
		return nil
	}
	if inits, ok := p.instanceFieldInits(pkg, sel); ok && len(inits) > 0 {
		return inits
	}
	if inits := p.recvBindFieldInits(pkg, sel, ctx.recvExpr, ctx.recvPkg, ctx.recvParam); len(inits) > 0 {
		return inits
	}
	for i := len(ctx.outer) - 1; i >= 0; i-- {
		b := ctx.outer[i]
		if inits := p.recvBindFieldInits(pkg, sel, b.expr, b.pkg, b.param); len(inits) > 0 {
			return inits
		}
	}
	if t := p.typeOf(pkg, sel.X); t != nil && sel.Sel != nil {
		return p.fieldInitsOf(t, sel.Sel.Name)
	}
	return nil
}

func (p *Program) recvBindFieldInits(pkg *packages.Package, sel *ast.SelectorExpr, recvExpr ast.Expr, recvPkg *packages.Package, recvParam types.Object) []fieldInit {
	if sel == nil || sel.Sel == nil || recvExpr == nil || recvParam == nil {
		return nil
	}
	if p.objectOf(pkg, sel.X) != recvParam {
		return nil
	}
	lookupPkg := recvPkg
	if lookupPkg == nil {
		lookupPkg = pkg
	}
	fake := &ast.SelectorExpr{X: recvExpr, Sel: sel.Sel}
	if inits, ok := p.instanceFieldInits(lookupPkg, fake); ok && len(inits) > 0 {
		return inits
	}
	return p.recvExprFieldInits(lookupPkg, recvExpr, sel.Sel.Name)
}

func (p *Program) recvExprFieldInits(pkg *packages.Package, recv ast.Expr, field string) []fieldInit {
	if pkg == nil || recv == nil || field == "" {
		return nil
	}
	recv = unparen(recv)
	if lit := compositeLitOf(recv); lit != nil {
		if v := kvField(lit, field); v != nil {
			return []fieldInit{{pkg: pkg, expr: v}}
		}
		return nil
	}
	if call, ok := recv.(*ast.CallExpr); ok {
		if inits, ok := p.constructorReturnedFieldInits(pkg, call, field); ok {
			return inits
		}
		return nil
	}
	id, ok := recv.(*ast.Ident)
	if !ok {
		return nil
	}
	obj := p.objectOf(pkg, id)
	var out []fieldInit
	for _, a := range p.findObjAssigns(pkg, obj, recv) {
		out = append(out, p.fieldInitsFromValue(pkg, a, field)...)
	}
	if len(out) > 0 {
		return out
	}
	for _, init := range p.varInits[obj] {
		out = append(out, p.fieldInitsFromValue(pkg, init.expr, field)...)
	}
	return out
}

func (p *Program) fieldInitsFromValue(pkg *packages.Package, expr ast.Expr, field string) []fieldInit {
	if expr == nil {
		return nil
	}
	if lit := compositeLitOf(expr); lit != nil {
		if v := kvField(lit, field); v != nil {
			return []fieldInit{{pkg: pkg, expr: v}}
		}
		return nil
	}
	if call, ok := unparen(expr).(*ast.CallExpr); ok {
		if inits, ok := p.constructorReturnedFieldInits(pkg, call, field); ok {
			return inits
		}
	}
	return nil
}
