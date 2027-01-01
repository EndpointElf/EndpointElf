package extract

import (
	"go/ast"
	"go/token"
	"go/types"
	"net/http"
	"sort"

	"golang.org/x/tools/go/packages"
)

type nilFact int

const (
	nilUnknown nilFact = iota
	nilIsNil
	nilNonNil
)

type statusResolve struct {
	codes        []int
	complete     bool
	errSeen      bool
	errAlwaysNil bool
}

type goKitStatusBody struct {
	codes   []int
	bodies  []*Body
	returns bool // path ends before later sequential stmts (return / all-paths return)
	// group is a non-zero id shared by items unioned from one if/switch.
	// Sequential WriteHeader/Encode items stay 0.
	group int
}

type goKitErrorScan struct {
	items   []goKitStatusBody
	returns bool // every path through this scan returns
}

func (s *goKitErrorScan) union(o goKitErrorScan) {
	s.items = append(s.items, o.items...)
}

func (s *goKitErrorScan) stampGroup(id int) {
	if id == 0 {
		return
	}
	for i := range s.items {
		s.items[i].group = id
	}
}

func (s *goKitErrorScan) markReturns() {
	s.returns = true
	for i := range s.items {
		s.items[i].returns = true
	}
}

func (s *goKitErrorScan) clearReturns() {
	s.returns = false
	for i := range s.items {
		s.items[i].returns = false
	}
}

type goKitItemKind int

const (
	goKitItemEmpty goKitItemKind = iota
	goKitItemBodyOnly
	goKitItemStatusOnly
	goKitItemAssociated
)

func (it goKitStatusBody) kind() goKitItemKind {
	hasC := len(it.codes) > 0
	hasB := len(it.bodies) > 0
	switch {
	case hasC && hasB:
		return goKitItemAssociated
	case hasC:
		return goKitItemStatusOnly
	case hasB:
		return goKitItemBodyOnly
	default:
		return goKitItemEmpty
	}
}

// merge associates sequential status and body groups. A body-only run that
// directly precedes a status run attaches to every status in that run; a
// status run directly followed by a body run attaches every body alternative
// to every status. Associated items (status plus body already paired inside a
// branch) stay closed across later status-only items so sibling-branch bodies
// are not mixed. Extra sequential bodies after an associated item still join
// that item (WriteHeader; Encode(a); Encode(b) → oneOf).
//
// A later sequential body attaches only to items whose path can reach it.
// Items from branches that return are skipped so a fall-through Encode after
// `if { WriteHeader(404) } else { WriteHeader(500); Encode(err); return }`
// pairs with 404, not 500. Continuing statuses in the same trailing branch
// group all receive that body, even when a returning case sits between
// them. When every branch falls through, the later body still attaches to
// all of them.
func (s *goKitErrorScan) merge(o goKitErrorScan) {
	if len(o.items) == 0 {
		if s.returns || o.returns {
			s.markReturns()
		}
		return
	}
	if len(s.items) == 0 {
		s.items = append(s.items, o.items...)
		if s.returns || o.returns {
			s.markReturns()
		}
		return
	}
	tStart, tEnd, tKind := trailingContinuingOpenRun(s.items)
	lEnd, lKind := leadingOpenRun(o.items)
	switch {
	case tEnd > tStart && tKind == goKitItemBodyOnly && (lKind == goKitItemStatusOnly || lKind == goKitItemAssociated):
		bodies := collectItemBodies(s.items[tStart:tEnd])
		rest := append([]goKitStatusBody(nil), o.items...)
		attachBodies(rest[:lEnd], bodies)
		tail := append([]goKitStatusBody(nil), s.items[tEnd:]...)
		s.items = append(s.items[:tStart], rest...)
		s.items = append(s.items, tail...)
	case tEnd > tStart && (tKind == goKitItemStatusOnly || tKind == goKitItemAssociated) && lKind == goKitItemBodyOnly:
		attachLaterBodyToTrailingOpen(s.items, collectItemBodies(o.items[:lEnd]))
		s.items = append(s.items, o.items[lEnd:]...)
	default:
		s.items = append(s.items, o.items...)
	}
	if s.returns || o.returns {
		s.markReturns()
	}
}

// trailingContinuingOpenRun is the trailing open run among items that can
// still fall through to a later sequential statement. Returning items at the
// end are skipped; a returning item of the same kind earlier stops the run.
// Status-then-later-body pairing uses attachLaterBodyToTrailingOpen instead,
// which walks past returning items so continuing switch cases still pair.
func trailingContinuingOpenRun(items []goKitStatusBody) (int, int, goKitItemKind) {
	end := len(items)
	for end > 0 && items[end-1].returns {
		end--
	}
	if end == 0 {
		return 0, 0, goKitItemEmpty
	}
	kind := items[end-1].kind()
	if kind == goKitItemAssociated || kind == goKitItemEmpty {
		return end - 1, end, kind
	}
	start := end - 1
	for start > 0 && !items[start-1].returns && items[start-1].kind() == kind {
		start--
	}
	return start, end, kind
}

// attachLaterBodyToTrailingOpen attaches a later sequential body to
// continuing items that can reach it.
//
// The body joins every continuing status-only or associated item in the
// trailing branch group (same group id), skipping returning items, so a
// 500 case that Encodes and returns keeps only its own body while
// continuing 404 and 502 cases — including an associated 502+other —
// both receive the fall-through Encode. A body-only item stops the walk.
// Associated items from an earlier group stay closed (WriteHeader;
// Encode(a); later switch; Encode(x) does not join x onto a). Sequential
// status-only items that precede the group and can reach the Encode still
// receive it. Extra sequential Encode after a lone associated item
// (WriteHeader; Encode(a); Encode(b)) still joins that item.
func attachLaterBodyToTrailingOpen(items []goKitStatusBody, bodies []*Body) {
	if len(bodies) == 0 {
		return
	}
	end := len(items)
	for end > 0 && items[end-1].returns {
		end--
	}
	if end == 0 {
		return
	}
	kind := items[end-1].kind()
	if kind != goKitItemStatusOnly && kind != goKitItemAssociated {
		return
	}
	g := items[end-1].group
	for i := end - 1; i >= 0; i-- {
		it := &items[i]
		if it.returns {
			continue
		}
		k := it.kind()
		if k == goKitItemBodyOnly || k == goKitItemEmpty {
			return
		}
		if g != 0 {
			if it.group == g {
				joinItemBodies(it, bodies)
				continue
			}
			if k == goKitItemAssociated {
				return
			}
			joinItemBodies(it, bodies)
			continue
		}
		if k == goKitItemAssociated {
			if i == end-1 {
				joinItemBodies(it, bodies)
			}
			return
		}
		joinItemBodies(it, bodies)
	}
}

func joinItemBodies(it *goKitStatusBody, bodies []*Body) {
	if it == nil || len(bodies) == 0 {
		return
	}
	it.bodies = append(append([]*Body(nil), it.bodies...), bodies...)
}

func leadingOpenRun(items []goKitStatusBody) (int, goKitItemKind) {
	if len(items) == 0 {
		return 0, goKitItemEmpty
	}
	kind := items[0].kind()
	end := 1
	if kind == goKitItemAssociated || kind == goKitItemEmpty {
		return end, kind
	}
	for end < len(items) && items[end].kind() == kind {
		end++
	}
	return end, kind
}

func collectItemBodies(items []goKitStatusBody) []*Body {
	var out []*Body
	for _, it := range items {
		out = append(out, it.bodies...)
	}
	return out
}

func attachBodies(items []goKitStatusBody, bodies []*Body) {
	if len(bodies) == 0 {
		return
	}
	for i := range items {
		items[i].bodies = append(append([]*Body(nil), items[i].bodies...), bodies...)
	}
}

func goKitCodesScan(codes []int) goKitErrorScan {
	codes = uniqueNon200(codes)
	if len(codes) == 0 {
		return goKitErrorScan{}
	}
	return goKitErrorScan{items: []goKitStatusBody{{codes: codes}}}
}

func goKitBodyScan(body *Body) goKitErrorScan {
	if body == nil {
		return goKitErrorScan{}
	}
	return goKitErrorScan{items: []goKitStatusBody{{bodies: []*Body{body}}}}
}

func isWeakErrorBody(b *Body) bool {
	return b == nil || b.Schema == nil || isUntypedObjectSchema(b.Schema)
}

func (p *Program) collectGoKitErrorResponses(srv goKitServer, schemas map[string]*Schema) []Response {
	var scan goKitErrorScan
	for _, opt := range p.expandGoKitOptions(srv.pkg, srv.options, srv.spread, srv.bind, 0) {
		optPkg := opt.pkg
		if optPkg == nil {
			optPkg = srv.pkg
		}
		for _, h := range p.serverErrorEncoderFuncs(optPkg, opt.expr, srv.bind) {
			scan.union(p.scanErrorWriter(h.pkg, h.body, h.fn, false, false, false, 0, nil, nil, schemas))
		}
	}
	encPkg, encExpr := p.resolveBound(srv.pkg, srv.encoder, srv.bind, 0)
	for _, h := range p.resolveHandler(encPkg, encExpr, 0) {
		scan.union(p.scanErrorWriter(h.pkg, h.body, h.fn, true, false, false, 0, nil, nil, schemas))
	}
	return scan.responses(schemas)
}

func (s goKitErrorScan) responses(schemas map[string]*Schema) []Response {
	byStatus := map[int][]*Body{}
	for _, it := range s.items {
		body := combineErrorBodyList(it.bodies, schemas)
		for _, c := range uniqueNon200(it.codes) {
			byStatus[c] = append(byStatus[c], body)
		}
	}
	if len(byStatus) == 0 {
		return nil
	}
	codes := make([]int, 0, len(byStatus))
	for c := range byStatus {
		codes = append(codes, c)
	}
	sort.Ints(codes)
	var out []Response
	for _, c := range codes {
		out = append(out, Response{
			Status:      c,
			Description: statusText(c),
			Body:        combineErrorBodyList(byStatus[c], schemas),
		})
	}
	return out
}

func combineErrorBodyList(bodies []*Body, schemas map[string]*Schema) *Body {
	var out *Body
	for _, b := range bodies {
		out = combineErrorBodies(out, b, schemas)
	}
	return out
}

func combineErrorBodies(a, b *Body, schemas map[string]*Schema) *Body {
	if b == nil {
		return a
	}
	if a == nil {
		return b
	}
	if isWeakErrorBody(a) && !isWeakErrorBody(b) {
		return b
	}
	if isWeakErrorBody(b) {
		return a
	}
	if errorBodiesEqual(a, b, schemas) {
		return a
	}
	ct := a.ContentType
	if ct == "" {
		ct = b.ContentType
	}
	parts := flattenSchemaParts(a.Schema)
	parts = append(parts, flattenSchemaParts(b.Schema)...)
	parts = coalesceEquivalentSchemas(parts, schemas)
	if len(parts) == 0 {
		return a
	}
	if len(parts) == 1 {
		return &Body{ContentType: ct, Schema: parts[0]}
	}
	return &Body{ContentType: ct, Schema: &Schema{OneOf: parts}}
}

func errorBodiesEqual(a, b *Body, schemas map[string]*Schema) bool {
	if a == nil || b == nil {
		return a == b
	}
	if a.ContentType != b.ContentType && a.ContentType != "" && b.ContentType != "" {
		return false
	}
	return schemasStructurallyEqual(a.Schema, b.Schema, schemas, nil)
}

func attachGoKitErrorResponses(info *handlerInfo, resps []Response) {
	if info == nil || len(resps) == 0 {
		return
	}
	// finalizeHandlerInfo only defaults 200 when responses is empty.
	// If the handler already recorded only non-200 statuses (201, 404, …),
	// do not invent a 200 here.
	wasEmpty := len(info.responses) == 0
	byStatus := make(map[int]int, len(info.responses)+len(resps)+1)
	for i, r := range info.responses {
		byStatus[r.Status] = i
	}
	if wasEmpty {
		info.responses = append(info.responses, Response{
			Status:      http.StatusOK,
			Description: statusText(http.StatusOK),
		})
		byStatus[http.StatusOK] = len(info.responses) - 1
	}
	for _, r := range resps {
		if r.Status == http.StatusOK {
			continue
		}
		if i, ok := byStatus[r.Status]; ok {
			existing := &info.responses[i]
			// Keep a more specific body already recorded for this status.
			if isWeakErrorBody(existing.Body) && r.Body != nil {
				existing.Body = r.Body
			}
			if existing.Description == "" {
				existing.Description = r.Description
			}
			continue
		}
		byStatus[r.Status] = len(info.responses)
		info.responses = append(info.responses, r)
	}
}

func uniqueNon200(codes []int) []int {
	seen := map[int]bool{}
	var out []int
	for _, c := range codes {
		if c <= 0 || c == http.StatusOK || seen[c] {
			continue
		}
		seen[c] = true
		out = append(out, c)
	}
	sort.Ints(out)
	return out
}

func (p *Program) expandGoKitOptions(pkg *packages.Package, args []ast.Expr, spread bool, bind map[types.Object]exprBinding, depth int) []exprBinding {
	if pkg == nil || depth > maxHandlerDepth {
		return nil
	}
	var out []exprBinding
	for i, a := range args {
		if a == nil {
			continue
		}
		if spread && i == len(args)-1 {
			out = append(out, p.expandGoKitOptionSlice(pkg, a, bind, depth)...)
			continue
		}
		out = append(out, exprBinding{pkg: pkg, expr: a})
	}
	return out
}

func (p *Program) expandGoKitOptionSlice(pkg *packages.Package, expr ast.Expr, bind map[types.Object]exprBinding, depth int) []exprBinding {
	if expr == nil || pkg == nil || depth > maxHandlerDepth {
		return nil
	}
	pkg, expr = p.resolveBound(pkg, expr, bind, 0)
	expr = unparen(expr)
	switch e := expr.(type) {
	case *ast.CompositeLit:
		out := make([]exprBinding, 0, len(e.Elts))
		for _, elt := range e.Elts {
			if elt == nil {
				continue
			}
			out = append(out, exprBinding{pkg: pkg, expr: elt})
		}
		return out
	case *ast.CallExpr:
		if p.isBuiltinAppend(pkg, e) && len(e.Args) > 0 {
			var out []exprBinding
			out = append(out, p.expandGoKitOptionSlice(pkg, e.Args[0], bind, depth+1)...)
			restSpread := e.Ellipsis != token.NoPos
			for i, a := range e.Args[1:] {
				if restSpread && i == len(e.Args[1:])-1 {
					out = append(out, p.expandGoKitOptionSlice(pkg, a, bind, depth+1)...)
					continue
				}
				if a != nil {
					out = append(out, exprBinding{pkg: pkg, expr: a})
				}
			}
			return out
		}
	case *ast.Ident:
		if pkg.TypesInfo == nil {
			return nil
		}
		if init := p.findObjAssign(pkg, pkg.TypesInfo.ObjectOf(e), e); init != nil {
			return p.expandGoKitOptionSlice(pkg, init, bind, depth+1)
		}
	case *ast.SelectorExpr:
		if pkg.TypesInfo == nil {
			return nil
		}
		if init := p.findObjAssign(pkg, pkg.TypesInfo.ObjectOf(e.Sel), e); init != nil {
			return p.expandGoKitOptionSlice(pkg, init, bind, depth+1)
		}
	}
	return nil
}

func (p *Program) serverErrorEncoderFuncs(pkg *packages.Package, opt ast.Expr, bind map[types.Object]exprBinding) []resolvedHandler {
	if opt == nil || pkg == nil {
		return nil
	}
	pkg, opt = p.resolveBound(pkg, opt, bind, 0)
	opt = unparen(opt)
	if id, ok := opt.(*ast.Ident); ok && pkg.TypesInfo != nil {
		if init := p.findObjAssign(pkg, pkg.TypesInfo.ObjectOf(id), id); init != nil {
			opt = unparen(init)
		}
	}
	call, ok := opt.(*ast.CallExpr)
	if !ok || !p.isGoKitServerErrorEncoder(pkg, call) || len(call.Args) < 1 {
		return nil
	}
	fnPkg, fnExpr := p.resolveBound(pkg, call.Args[0], bind, 0)
	return p.resolveHandler(fnPkg, fnExpr, 0)
}

func (p *Program) isGoKitServerErrorEncoder(pkg *packages.Package, call *ast.CallExpr) bool {
	if call == nil {
		return false
	}
	sc := p.resolveCall(pkg, call)
	if sc.Name != "ServerErrorEncoder" {
		return false
	}
	if isGoKitTransportHTTP(sc.PkgPath) {
		return true
	}
	if sel, ok := call.Fun.(*ast.SelectorExpr); ok && p.isPkgName(pkg, sel.X, pkgGoKitHTTP) {
		return true
	}
	return false
}

func (p *Program) scanErrorWriter(pkg *packages.Package, body *ast.BlockStmt, fn ast.Node, onlyGuarded, inErr, errGuard bool, depth int, seen map[token.Pos]bool, facts map[types.Object]nilFact, schemas map[string]*Schema) goKitErrorScan {
	if body == nil || pkg == nil || depth > maxHandlerDepth {
		return goKitErrorScan{}
	}
	if fn != nil && fn.Pos().IsValid() {
		if seen[fn.Pos()] {
			return goKitErrorScan{}
		}
		seen = copyPosSet(seen)
		seen[fn.Pos()] = true
	} else if seen == nil {
		seen = map[token.Pos]bool{}
	}
	if facts == nil {
		facts = map[types.Object]nilFact{}
	}
	out := p.scanErrorStmts(pkg, body.List, fn, onlyGuarded, inErr, errGuard, depth, seen, facts, schemas)
	// A return inside this function does not stop the caller; helper and
	// encoder scans are merged into the caller's sequential stream.
	out.clearReturns()
	return out
}

func (p *Program) scanErrorStmts(pkg *packages.Package, stmts []ast.Stmt, fn ast.Node, onlyGuarded, inErr, errGuard bool, depth int, seen map[token.Pos]bool, facts map[types.Object]nilFact, schemas map[string]*Schema) goKitErrorScan {
	var out goKitErrorScan
	for _, stmt := range stmts {
		inner, labels := unwrapLabeledStmt(stmt)
		switch s := inner.(type) {
		case *ast.IfStmt:
			out.merge(p.scanErrorIf(pkg, s, fn, onlyGuarded, inErr, errGuard, depth, seen, facts, schemas))
		case *ast.BlockStmt:
			out.merge(p.scanErrorStmts(pkg, s.List, fn, onlyGuarded, inErr, errGuard, depth, seen, facts, schemas))
		case *ast.ForStmt:
			if s.Body != nil {
				br := p.scanErrorStmts(pkg, s.Body.List, fn, onlyGuarded, inErr, errGuard, depth, seen, facts, schemas)
				br.returns = false
				out.merge(br)
			}
		case *ast.RangeStmt:
			if s.Body != nil {
				br := p.scanErrorStmts(pkg, s.Body.List, fn, onlyGuarded, inErr, errGuard, depth, seen, facts, schemas)
				br.returns = false
				out.merge(br)
			}
		case *ast.SwitchStmt:
			out.merge(p.scanErrorSwitch(pkg, s.Body, fn, onlyGuarded, inErr, errGuard, depth, seen, facts, schemas, labels))
		case *ast.TypeSwitchStmt:
			out.merge(p.scanErrorSwitch(pkg, s.Body, fn, onlyGuarded, inErr, errGuard, depth, seen, facts, schemas, labels))
		default:
			out.merge(p.scanErrorNode(pkg, s, fn, onlyGuarded, inErr, errGuard, depth, seen, facts, schemas))
			if !inErr && p.stmtSetsNon200Status(pkg, inner, errGuard) {
				inErr = true
			}
		}
		if stmtAlwaysReturns(inner, labels, switchBreak{}) {
			out.markReturns()
		}
	}
	return out
}

func (p *Program) scanErrorIf(pkg *packages.Package, s *ast.IfStmt, fn ast.Node, onlyGuarded, inErr, errGuard bool, depth int, seen map[token.Pos]bool, facts map[types.Object]nilFact, schemas map[string]*Schema) goKitErrorScan {
	if s == nil {
		return goKitErrorScan{}
	}
	var init goKitErrorScan
	if s.Init != nil {
		init.merge(p.scanErrorNode(pkg, s.Init, fn, onlyGuarded, inErr, errGuard, depth, seen, facts, schemas))
		if !inErr && p.stmtSetsNon200Status(pkg, s.Init, errGuard) {
			inErr = true
		}
	}
	bodyGuard, elseGuard := errGuard, errGuard
	kind := p.encoderIfErrorKind(pkg, s)
	if kind > 0 {
		bodyGuard = true
	} else if kind < 0 {
		elseGuard = true
	}
	var branches goKitErrorScan
	if s.Body != nil {
		body := p.scanErrorStmts(pkg, s.Body.List, fn, onlyGuarded, inErr, bodyGuard, depth, seen, facts, schemas)
		branches.union(body)
		branches.returns = body.returns
	}
	switch el := s.Else.(type) {
	case *ast.BlockStmt:
		els := p.scanErrorStmts(pkg, el.List, fn, onlyGuarded, inErr, elseGuard, depth, seen, facts, schemas)
		branches.union(els)
		branches.returns = branches.returns && els.returns
	case *ast.IfStmt:
		els := p.scanErrorIf(pkg, el, fn, onlyGuarded, inErr, elseGuard, depth, seen, facts, schemas)
		branches.union(els)
		branches.returns = branches.returns && els.returns
	default:
		// No else: the false path continues even if the body returns.
		branches.returns = false
	}
	// Init is sequential with the union of branches so
	// `if w.WriteHeader(x); cond { encode ... }` pairs the init status
	// with every branch body. Branches stay unioned with each other.
	init.merge(branches)
	init.stampGroup(int(s.Pos()))
	return init
}

func (p *Program) scanErrorSwitch(pkg *packages.Package, swBody *ast.BlockStmt, fn ast.Node, onlyGuarded, inErr, errGuard bool, depth int, seen map[token.Pos]bool, facts map[types.Object]nilFact, schemas map[string]*Schema, labels []string) goKitErrorScan {
	if swBody == nil {
		return goKitErrorScan{}
	}
	var out goKitErrorScan
	for _, stmt := range swBody.List {
		cc, ok := stmt.(*ast.CaseClause)
		if !ok {
			continue
		}
		out.union(p.scanErrorStmts(pkg, cc.Body, fn, onlyGuarded, inErr, errGuard, depth, seen, facts, schemas))
	}
	out.stampGroup(int(swBody.Pos()))
	if switchAlwaysReturnIn(swBody, labels) {
		out.markReturns()
	}
	return out
}

func (p *Program) scanErrorNode(pkg *packages.Package, n ast.Node, fn ast.Node, onlyGuarded, inErr, errGuard bool, depth int, seen map[token.Pos]bool, facts map[types.Object]nilFact, schemas map[string]*Schema) goKitErrorScan {
	if n == nil {
		return goKitErrorScan{}
	}
	collect := !onlyGuarded || errGuard || inErr
	var out goKitErrorScan
	ast.Inspect(n, func(node ast.Node) bool {
		if node == nil {
			return false
		}
		if _, isLit := node.(*ast.FuncLit); isLit && node != fn {
			return false
		}
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		if status, ok := p.encoderStatusArg(pkg, call); ok {
			if collect {
				out.merge(p.codesFromStatusArg(pkg, status, facts))
			}
			return true
		}
		if p.isJSONEncodeCall(pkg, call) && len(call.Args) > 0 {
			if collect {
				if body := p.errorBodyFromEncode(pkg, call.Args[0], fn, schemas); body != nil {
					out.merge(goKitBodyScan(body))
				}
			}
			return true
		}
		if collect {
			out.merge(p.scanErrorHelperCall(pkg, call, fn, onlyGuarded, collect, errGuard, depth, seen, facts, schemas))
		}
		return true
	})
	return out
}

func (p *Program) scanErrorHelperCall(pkg *packages.Package, call *ast.CallExpr, fn ast.Node, onlyGuarded, onErrorPath, errGuard bool, depth int, seen map[token.Pos]bool, facts map[types.Object]nilFact, schemas map[string]*Schema) goKitErrorScan {
	if call == nil || depth >= maxHandlerDepth {
		return goKitErrorScan{}
	}
	sc := p.resolveCall(pkg, call)
	switch sc.PkgPath {
	case pkgNetHTTP, pkgEncodingJSON, pkgFmt, pkgIO, pkgReflect, pkgErrors:
		return goKitErrorScan{}
	}
	obj := p.objectOf(pkg, call.Fun)
	fnObj, ok := obj.(*types.Func)
	if !ok {
		return goKitErrorScan{}
	}
	pkg2, decl := p.findFuncDecl(fnObj)
	if decl == nil || decl.Body == nil || decl == fn {
		return goKitErrorScan{}
	}
	nextFacts := copyNilFacts(facts)
	if sig, ok := fnObj.Type().(*types.Signature); ok {
		for i, arg := range call.Args {
			if i >= sig.Params().Len() {
				break
			}
			if p.argIsNonNilError(pkg, arg, facts) {
				nextFacts[sig.Params().At(i)] = nilNonNil
			}
		}
	}
	nextInErr := onErrorPath
	nextGuard := errGuard
	if onErrorPath {
		nextGuard = true
	}
	return p.scanErrorWriter(pkg2, decl.Body, decl, onlyGuarded, nextInErr, nextGuard, depth+1, seen, nextFacts, schemas)
}

func (p *Program) codesFromStatusArg(pkg *packages.Package, status ast.Expr, facts map[types.Object]nilFact) goKitErrorScan {
	if code, ok := p.intValue(pkg, status); ok {
		if code == http.StatusOK {
			return goKitErrorScan{}
		}
		return goKitCodesScan([]int{code})
	}
	res := p.resolveStatusExpr(pkg, status, facts, 0, nil)
	return goKitCodesScan(res.codes)
}

func (p *Program) errorBodyFromEncode(pkg *packages.Package, arg ast.Expr, fn ast.Node, schemas map[string]*Schema) *Body {
	sch := p.schemaFromEncodedExpr(pkg, arg, funcBodyOf(fn), schemas)
	if sch == nil {
		return nil
	}
	return &Body{ContentType: "application/json", Schema: sch}
}

func funcBodyOf(fn ast.Node) *ast.BlockStmt {
	switch n := fn.(type) {
	case *ast.FuncDecl:
		return n.Body
	case *ast.FuncLit:
		return n.Body
	}
	return nil
}

func (p *Program) schemaFromEncodedExpr(pkg *packages.Package, expr ast.Expr, body *ast.BlockStmt, schemas map[string]*Schema) *Schema {
	if expr == nil || pkg == nil {
		return nil
	}
	expr = unparen(expr)
	if lit, ok := expr.(*ast.CompositeLit); ok {
		if sch := p.schemaFromMapComposite(pkg, lit, schemas); sch != nil {
			return sch
		}
		if t := p.typeOf(pkg, lit); t != nil && !isEmptyInterface(t) {
			if s := p.schemaOfEncode(t, schemas); s != nil {
				return s
			}
		}
	}
	if obj := p.identObject(pkg, expr); obj != nil {
		if props := p.mapAssignedProps(pkg, body, obj, schemas); len(props) > 0 {
			return &Schema{Type: "object", Properties: props}
		}
		if init := p.findObjAssign(pkg, obj, expr); init != nil && unparen(init) != expr {
			if sch := p.schemaFromEncodedExpr(pkg, init, body, schemas); sch != nil {
				return sch
			}
		}
	}
	if t := p.typeOf(pkg, expr); t != nil {
		if isMapType(t) {
			return &Schema{Type: "object"}
		}
		if !isEmptyInterface(t) {
			if s := p.schemaOfEncode(t, schemas); s != nil {
				return s
			}
		}
	}
	return &Schema{Type: "object"}
}

func (p *Program) schemaFromMapComposite(pkg *packages.Package, lit *ast.CompositeLit, schemas map[string]*Schema) *Schema {
	if lit == nil {
		return nil
	}
	var props []Prop
	seen := map[string]bool{}
	for _, elt := range lit.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		key, ok := p.stringValue(pkg, kv.Key)
		if !ok || seen[key] {
			continue
		}
		seen[key] = true
		valSch := p.schemaOfEncode(p.typeOf(pkg, kv.Value), schemas)
		if valSch == nil {
			valSch = &Schema{Type: "string"}
		}
		props = append(props, Prop{Name: key, Schema: valSch})
	}
	if len(props) == 0 {
		return nil
	}
	return &Schema{Type: "object", Properties: props}
}

func (p *Program) mapAssignedProps(pkg *packages.Package, body *ast.BlockStmt, mapObj types.Object, schemas map[string]*Schema) []Prop {
	if body == nil || mapObj == nil {
		return nil
	}
	var props []Prop
	seen := map[string]bool{}
	ast.Inspect(body, func(n ast.Node) bool {
		as, ok := n.(*ast.AssignStmt)
		if !ok {
			return true
		}
		for i, lhs := range as.Lhs {
			idx, ok := unparen(lhs).(*ast.IndexExpr)
			if !ok || i >= len(as.Rhs) {
				continue
			}
			if p.identObject(pkg, idx.X) != mapObj {
				continue
			}
			key, ok := p.stringValue(pkg, idx.Index)
			if !ok || seen[key] {
				continue
			}
			seen[key] = true
			valSch := p.schemaOfEncode(p.typeOf(pkg, as.Rhs[i]), schemas)
			if valSch == nil {
				valSch = &Schema{Type: "string"}
			}
			props = append(props, Prop{Name: key, Schema: valSch})
		}
		return true
	})
	return props
}

func isMapType(t types.Type) bool {
	if t == nil {
		return false
	}
	_, ok := types.Unalias(t).Underlying().(*types.Map)
	return ok
}

func (p *Program) resolveStatusExpr(pkg *packages.Package, expr ast.Expr, facts map[types.Object]nilFact, depth int, seen map[token.Pos]bool) statusResolve {
	if expr == nil || pkg == nil || depth > maxHandlerDepth {
		return statusResolve{}
	}
	if code, ok := p.intValue(pkg, expr); ok {
		return statusResolve{codes: []int{code}, complete: true}
	}
	expr = unparen(expr)
	switch e := expr.(type) {
	case *ast.CallExpr:
		return p.resolveStatusCall(pkg, e, facts, depth, seen)
	case *ast.FuncLit:
		return p.walkStatusFunc(pkg, e, e.Body, facts, depth+1, seen)
	case *ast.Ident:
		if pkg.TypesInfo == nil {
			return statusResolve{}
		}
		obj := pkg.TypesInfo.ObjectOf(e)
		if obj == nil {
			return statusResolve{}
		}
		if bind := p.boundStatusHandlerFun(pkg, e); bind.expr != nil {
			bpkg := bind.pkg
			if bpkg == nil {
				bpkg = pkg
			}
			return p.resolveStatusExpr(bpkg, bind.expr, facts, depth+1, seen)
		}
		if init := p.findObjAssign(pkg, obj, e); init != nil {
			return p.resolveStatusExpr(pkg, init, facts, depth+1, seen)
		}
		if fn, ok := obj.(*types.Func); ok {
			if sig, _ := fn.Type().(*types.Signature); sig != nil && signatureHasHTTPIO(sig) {
				pkg2, decl := p.findFuncDecl(fn)
				if decl != nil {
					return p.walkStatusFunc(pkg2, decl, decl.Body, facts, depth+1, seen)
				}
			}
		}
		if init := findVarAssign(pkg, obj); init != nil {
			return p.resolveStatusExpr(pkg, init, facts, depth+1, seen)
		}
		if lit := p.uniqueLocalFuncLit(pkg, obj); lit != nil {
			return p.walkStatusFunc(pkg, lit, lit.Body, facts, depth+1, seen)
		}
	case *ast.SelectorExpr:
		if pkg.TypesInfo == nil {
			return statusResolve{}
		}
		if init := p.findObjAssign(pkg, pkg.TypesInfo.ObjectOf(e.Sel), e); init != nil {
			return p.resolveStatusExpr(pkg, init, facts, depth+1, seen)
		}
	}
	return statusResolve{}
}

func (p *Program) resolveStatusCall(pkg *packages.Package, call *ast.CallExpr, facts map[types.Object]nilFact, depth int, seen map[token.Pos]bool) statusResolve {
	if call == nil || depth > maxHandlerDepth {
		return statusResolve{}
	}
	if p.isTypeConversion(pkg, call) && len(call.Args) == 1 {
		return p.resolveStatusExpr(pkg, call.Args[0], facts, depth+1, seen)
	}
	if binds := p.callHandlerArgMap(pkg, call); len(binds) > 0 {
		p.pushStatusHandlerArgs(binds)
		defer p.popStatusHandlerArgs()
	}
	nextFacts := p.statusFactsForCall(pkg, call, facts)
	if bind := p.boundStatusHandlerFun(pkg, call.Fun); bind.expr != nil {
		bpkg := bind.pkg
		if bpkg == nil {
			bpkg = pkg
		}
		return p.resolveStatusExpr(bpkg, bind.expr, nextFacts, depth+1, seen)
	}
	if lit, ok := unparen(call.Fun).(*ast.FuncLit); ok {
		return p.walkStatusFunc(pkg, lit, lit.Body, nextFacts, depth+1, seen)
	}
	obj := p.objectOf(pkg, call.Fun)
	if fn, ok := obj.(*types.Func); ok {
		pkg2, decl := p.findFuncDecl(fn)
		if decl != nil {
			return p.walkStatusFunc(pkg2, decl, decl.Body, nextFacts, depth+1, seen)
		}
	}
	if obj != nil {
		if init := p.findObjAssign(pkg, obj, call.Fun); init != nil {
			if lit, ok := unparen(init).(*ast.FuncLit); ok {
				return p.walkStatusFunc(pkg, lit, lit.Body, nextFacts, depth+1, seen)
			}
		}
	}
	for _, h := range p.resolveHandler(pkg, call.Fun, 0) {
		return p.walkStatusFunc(h.pkg, h.fn, h.body, nextFacts, depth+1, seen)
	}
	return statusResolve{}
}

func (p *Program) handlerReturnStatus(pkg *packages.Package, expr ast.Expr, args map[types.Object]handlerArgBind) statusResolve {
	if pkg == nil || expr == nil {
		return statusResolve{}
	}
	if len(args) > 0 {
		p.pushStatusHandlerArgs(args)
		defer p.popStatusHandlerArgs()
	}
	return p.resolveStatusExpr(pkg, expr, nil, 0, nil)
}

func (p *Program) pushStatusHandlerArgs(m map[types.Object]handlerArgBind) {
	p.statusHandlerArgStack = append(p.statusHandlerArgStack, mergeHandlerArgBinds(p.currentStatusHandlerArgs(), m))
}

func (p *Program) popStatusHandlerArgs() {
	n := len(p.statusHandlerArgStack)
	if n == 0 {
		return
	}
	p.statusHandlerArgStack = p.statusHandlerArgStack[:n-1]
}

func (p *Program) currentStatusHandlerArgs() map[types.Object]handlerArgBind {
	n := len(p.statusHandlerArgStack)
	if n == 0 {
		return nil
	}
	return p.statusHandlerArgStack[n-1]
}

func (p *Program) boundStatusHandlerFun(pkg *packages.Package, fun ast.Expr) handlerArgBind {
	return chaseHandlerArgBind(pkg, p.currentStatusHandlerArgs(), fun, 0)
}

func chaseHandlerArgBind(pkg *packages.Package, args map[types.Object]handlerArgBind, fun ast.Expr, depth int) handlerArgBind {
	if len(args) == 0 || pkg == nil || pkg.TypesInfo == nil || fun == nil || depth > maxHandlerDepth {
		return handlerArgBind{}
	}
	id, ok := unparen(fun).(*ast.Ident)
	if !ok {
		return handlerArgBind{}
	}
	obj := pkg.TypesInfo.ObjectOf(id)
	if obj == nil {
		return handlerArgBind{}
	}
	bind, ok := args[obj]
	if !ok || bind.expr == nil {
		return handlerArgBind{}
	}
	if _, isID := unparen(bind.expr).(*ast.Ident); isID {
		npkg := bind.pkg
		if npkg == nil {
			npkg = pkg
		}
		if next := chaseHandlerArgBind(npkg, args, bind.expr, depth+1); next.expr != nil {
			return next
		}
	}
	return bind
}

func (p *Program) noteBareReturnErr(col *statusCollector, facts map[types.Object]nilFact) {
	if col == nil {
		return
	}
	for _, obj := range col.namedErrs {
		if obj == nil {
			continue
		}
		fact, ok := facts[obj]
		if !ok || fact == nilIsNil {
			col.addErr(true)
			continue
		}
		col.addErr(false)
	}
}

func (p *Program) noteStatusReturnErr(pkg *packages.Package, s *ast.ReturnStmt, col *statusCollector) {
	if s == nil || col == nil || len(s.Results) == 0 {
		return
	}
	if len(s.Results) == 1 {
		expr := unparen(s.Results[0])
		if _, isCall := expr.(*ast.CallExpr); isCall {
			return
		}
		if isNilIdent(expr) || isErrorType(p.typeOf(pkg, expr)) {
			col.addErr(isNilIdent(expr))
		}
		return
	}
	for _, r := range s.Results {
		if isNilIdent(r) || isErrorType(p.typeOf(pkg, r)) {
			col.addErr(isNilIdent(r))
			return
		}
	}
}

func (p *Program) returnForwardsError(pkg *packages.Package, s *ast.ReturnStmt) bool {
	if s == nil || len(s.Results) != 1 {
		return false
	}
	expr := unparen(s.Results[0])
	call, isCall := expr.(*ast.CallExpr)
	if !isCall {
		return false
	}
	if p.isTypeConversion(pkg, call) {
		return false
	}
	t := p.typeOf(pkg, expr)
	if t == nil {
		return true
	}
	if isErrorType(t) {
		return true
	}
	tup, ok := t.(*types.Tuple)
	if !ok {
		return false
	}
	for i := 0; i < tup.Len(); i++ {
		if isErrorType(tup.At(i).Type()) {
			return true
		}
	}
	return false
}

func (p *Program) statusFactsForCall(pkg *packages.Package, call *ast.CallExpr, facts map[types.Object]nilFact) map[types.Object]nilFact {
	next := copyNilFacts(facts)
	if call == nil {
		return next
	}
	obj := p.objectOf(pkg, call.Fun)
	fn, _ := obj.(*types.Func)
	var params *types.Tuple
	if fn != nil {
		if sig, ok := fn.Type().(*types.Signature); ok {
			params = sig.Params()
		}
	}
	if params == nil {
		if lit, ok := unparen(call.Fun).(*ast.FuncLit); ok && lit.Type != nil && pkg.TypesInfo != nil {
			if tv, ok := pkg.TypesInfo.Types[lit.Type]; ok {
				if sig, ok := tv.Type.(*types.Signature); ok {
					params = sig.Params()
				}
			}
		}
	}
	if params == nil {
		return next
	}
	for i, arg := range call.Args {
		if i >= params.Len() {
			break
		}
		param := params.At(i)
		if p.argIsNonNilError(pkg, arg, facts) {
			next[param] = nilNonNil
		}
	}
	return next
}

func (p *Program) walkStatusFunc(pkg *packages.Package, fn ast.Node, body *ast.BlockStmt, facts map[types.Object]nilFact, depth int, seen map[token.Pos]bool) statusResolve {
	if body == nil || pkg == nil || depth > maxHandlerDepth {
		return statusResolve{}
	}
	if facts == nil {
		facts = map[types.Object]nilFact{}
	}
	if fn != nil && fn.Pos().IsValid() {
		if seen[fn.Pos()] {
			return statusResolve{}
		}
		seen = copyPosSet(seen)
		seen[fn.Pos()] = true
	} else if seen == nil {
		seen = map[token.Pos]bool{}
	}
	col := &statusCollector{codes: map[int]bool{}, complete: true}
	for _, obj := range namedResultVars(pkg, funcTypeOf(fn)) {
		if obj != nil && isErrorType(obj.Type()) {
			col.namedErrs = append(col.namedErrs, obj)
		}
	}
	if len(col.namedErrs) > 0 && bodyHasDefer(body) {
		col.addErr(false)
	}
	p.walkStatusStmts(pkg, body.List, facts, depth, seen, col, switchBreak{})
	return col.result()
}

func bodyHasDefer(body *ast.BlockStmt) bool {
	if body == nil {
		return false
	}
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		if found || n == nil {
			return false
		}
		if _, isLit := n.(*ast.FuncLit); isLit {
			return false
		}
		if _, ok := n.(*ast.DeferStmt); ok {
			found = true
			return false
		}
		return true
	})
	return found
}

type statusCollector struct {
	codes     map[int]bool
	complete  bool
	hasRet    bool
	errSeen   bool
	errMaybe  bool
	namedErrs []types.Object
}

func (c *statusCollector) add(r statusResolve) {
	c.hasRet = true
	for _, code := range r.codes {
		c.codes[code] = true
	}
	if !r.complete {
		c.complete = false
	}
	if r.errSeen {
		c.errSeen = true
		if !r.errAlwaysNil {
			c.errMaybe = true
		}
	}
}

func (c *statusCollector) addErr(alwaysNil bool) {
	c.errSeen = true
	if !alwaysNil {
		c.errMaybe = true
	}
}

func (c *statusCollector) result() statusResolve {
	if c == nil {
		return statusResolve{}
	}
	var codes []int
	for code := range c.codes {
		codes = append(codes, code)
	}
	sort.Ints(codes)
	errAlwaysNil := c.errSeen && !c.errMaybe
	return statusResolve{
		codes:        codes,
		complete:     c.complete && c.hasRet && len(codes) > 0,
		errSeen:      c.errSeen,
		errAlwaysNil: errAlwaysNil,
	}
}

func (p *Program) walkStatusStmts(pkg *packages.Package, stmts []ast.Stmt, facts map[types.Object]nilFact, depth int, seen map[token.Pos]bool, col *statusCollector, br switchBreak) {
	for _, stmt := range stmts {
		p.walkStatusStmt(pkg, stmt, facts, depth, seen, col, br)
	}
}

func (p *Program) walkStatusStmt(pkg *packages.Package, stmt ast.Stmt, facts map[types.Object]nilFact, depth int, seen map[token.Pos]bool, col *statusCollector, br switchBreak) {
	stmt, labels := unwrapLabeledStmt(stmt)
	if stmt == nil {
		return
	}
	switch s := stmt.(type) {
	case *ast.ReturnStmt:
		if len(s.Results) == 0 {
			col.add(statusResolve{})
			p.noteBareReturnErr(col, facts)
			return
		}
		res := p.resolveStatusExpr(pkg, s.Results[0], facts, depth, seen)
		col.add(res)
		p.noteStatusReturnErr(pkg, s, col)
		if !res.errSeen && p.returnForwardsError(pkg, s) {
			col.addErr(false)
		}
	case *ast.AssignStmt:
		p.clearAssignedNilFacts(pkg, s, facts)
	case *ast.IfStmt:
		p.walkStatusIf(pkg, s, facts, depth, seen, col, br)
	case *ast.BlockStmt:
		p.walkStatusStmts(pkg, s.List, facts, depth, seen, col, br)
	case *ast.SwitchStmt:
		if s.Init != nil {
			p.walkStatusStmt(pkg, s.Init, facts, depth, seen, col, br)
		}
		p.walkStatusSwitch(pkg, s.Body, facts, depth, seen, col, labels, br)
	case *ast.TypeSwitchStmt:
		if s.Init != nil {
			p.walkStatusStmt(pkg, s.Init, facts, depth, seen, col, br)
		}
		p.walkStatusSwitch(pkg, s.Body, facts, depth, seen, col, labels, br)
	case *ast.ForStmt:
		if s.Body != nil {
			p.walkStatusStmts(pkg, s.Body.List, facts, depth, seen, col, br.shadowUnlabeled())
		}
	case *ast.RangeStmt:
		if s.Body != nil {
			p.walkStatusStmts(pkg, s.Body.List, facts, depth, seen, col, br.shadowUnlabeled())
		}
	}
}

func (p *Program) clearAssignedNilFacts(pkg *packages.Package, as *ast.AssignStmt, facts map[types.Object]nilFact) {
	if as == nil || facts == nil || pkg == nil || pkg.TypesInfo == nil {
		return
	}
	for _, lhs := range as.Lhs {
		p.clearLHSNilFact(pkg, lhs, facts)
	}
}

func (p *Program) clearLHSNilFact(pkg *packages.Package, lhs ast.Expr, facts map[types.Object]nilFact) {
	lhs = unparen(lhs)
	switch e := lhs.(type) {
	case *ast.Ident:
		if obj := pkg.TypesInfo.ObjectOf(e); obj != nil {
			facts[obj] = nilUnknown
		}
	case *ast.StarExpr:
		p.clearLHSNilFact(pkg, e.X, facts)
	}
}

func (p *Program) walkStatusIf(pkg *packages.Package, s *ast.IfStmt, facts map[types.Object]nilFact, depth int, seen map[token.Pos]bool, col *statusCollector, br switchBreak) {
	if s == nil {
		return
	}
	if s.Init != nil {
		p.walkStatusStmt(pkg, s.Init, facts, depth, seen, col, br)
	}
	skipBody, skipElse := p.condNilSkip(pkg, s.Cond, facts)
	if !skipBody && s.Body != nil {
		p.walkStatusStmts(pkg, s.Body.List, copyNilFacts(facts), depth, seen, col, br)
	}
	if !skipElse {
		switch el := s.Else.(type) {
		case *ast.BlockStmt:
			p.walkStatusStmts(pkg, el.List, copyNilFacts(facts), depth, seen, col, br)
		case *ast.IfStmt:
			p.walkStatusIf(pkg, el, copyNilFacts(facts), depth, seen, col, br)
		}
	}
	// After a continuing branch, assignments on that path (and nested
	// statements that can fall through) make prior nil facts stale.
	// Returning branches do not affect the fall-through; unchanged facts
	// still prune later conditions.
	if !skipBody && s.Body != nil && !stmtAlwaysReturn(s.Body, br) {
		p.invalidateContinuingAssigns(pkg, s.Body.List, facts, br)
	}
	if !skipElse && s.Else != nil && !stmtAlwaysReturn(s.Else, br) {
		p.invalidateContinuingAssignsNode(pkg, s.Else, facts, br)
	}
}

func (p *Program) walkStatusSwitch(pkg *packages.Package, body *ast.BlockStmt, facts map[types.Object]nilFact, depth int, seen map[token.Pos]bool, col *statusCollector, labels []string, outer switchBreak) {
	if body == nil {
		return
	}
	cases := caseClauses(body)
	br := enterSwitchBreak(outer, labels)
	for i, cc := range cases {
		p.walkStatusStmts(pkg, cc.Body, copyNilFacts(facts), depth, seen, col, br)
		if !switchCaseSkipsInvalidation(cases, i, labels, outer) {
			p.invalidateContinuingAssigns(pkg, cc.Body, facts, br)
		}
	}
}

func (p *Program) condNilSkip(pkg *packages.Package, cond ast.Expr, facts map[types.Object]nilFact) (skipBody, skipElse bool) {
	cond = unparen(cond)
	bin, ok := cond.(*ast.BinaryExpr)
	if !ok || (bin.Op != token.EQL && bin.Op != token.NEQ) {
		return false, false
	}
	var other ast.Expr
	switch {
	case isNilExpr(bin.X):
		other = bin.Y
	case isNilExpr(bin.Y):
		other = bin.X
	default:
		return false, false
	}
	id, ok := unparen(other).(*ast.Ident)
	if !ok || pkg == nil || pkg.TypesInfo == nil {
		return false, false
	}
	obj := pkg.TypesInfo.ObjectOf(id)
	if obj == nil {
		return false, false
	}
	fact := facts[obj]
	if fact == nilUnknown {
		return false, false
	}
	eqNil := bin.Op == token.EQL
	nonNil := fact == nilNonNil
	if nonNil {
		if eqNil {
			return true, false
		}
		return false, true
	}
	if fact == nilIsNil {
		if eqNil {
			return false, true
		}
		return true, false
	}
	return false, false
}

func (p *Program) argIsNonNilError(pkg *packages.Package, arg ast.Expr, facts map[types.Object]nilFact) bool {
	if arg == nil {
		return false
	}
	if p.argProvenNonNilError(pkg, arg) {
		return true
	}
	id, ok := unparen(arg).(*ast.Ident)
	if !ok || pkg == nil || pkg.TypesInfo == nil {
		return false
	}
	obj := pkg.TypesInfo.ObjectOf(id)
	return obj != nil && facts[obj] == nilNonNil
}

func (p *Program) argProvenNonNilError(pkg *packages.Package, arg ast.Expr) bool {
	if arg == nil || pkg == nil {
		return false
	}
	arg = unparen(arg)
	if p.identAssignedNonNilError(pkg, arg) {
		return true
	}
	return p.insideNonNilGuard(pkg, arg)
}

func (p *Program) identAssignedNonNilError(pkg *packages.Package, expr ast.Expr) bool {
	id, ok := unparen(expr).(*ast.Ident)
	if !ok || pkg == nil || pkg.TypesInfo == nil {
		return false
	}
	obj := pkg.TypesInfo.ObjectOf(id)
	if obj == nil {
		return false
	}
	if isPkgLevelVar(obj) {
		init := p.findObjAssign(pkg, obj, id)
		return p.exprIsNonNilErrorValue(pkg, init, 0)
	}
	fn := enclosingFunc(pkg, id.Pos())
	body := funcBodyOf(fn)
	if body == nil {
		return false
	}
	return p.stmtsProveNonNil(pkg, body.List, obj, id.Pos(), false)
}

func (p *Program) exprIsNonNilErrorValue(pkg *packages.Package, expr ast.Expr, depth int) bool {
	if expr == nil || depth > maxHandlerDepth {
		return false
	}
	expr = unparen(expr)
	if isNilExpr(expr) {
		return false
	}
	if p.errorExprNonNil(pkg, expr) {
		return true
	}
	id, ok := expr.(*ast.Ident)
	if !ok || pkg == nil || pkg.TypesInfo == nil {
		return false
	}
	obj := pkg.TypesInfo.ObjectOf(id)
	if obj == nil {
		return false
	}
	if !isPkgLevelVar(obj) {
		return false
	}
	init := p.findObjAssign(pkg, obj, id)
	if init == nil || unparen(init) == expr {
		return false
	}
	return p.exprIsNonNilErrorValue(pkg, init, depth+1)
}

// stmtsProveNonNil reports whether obj is proven non-nil at usePos after
// walking stmts. proven is the fact on entry to this list.
//
// An assignment proves non-nil only if it dominates the use:
//   - a direct assignment in this block before the use, or
//   - if obj == nil { obj = nonNil } as a prior sibling (after that if,
//     obj is non-nil on every path when the assigned value is non-nil).
//
// A conditional assignment that is not a nil-repair (if cond { obj = x }
// without covering the other path) clears the proof.
func (p *Program) stmtsProveNonNil(pkg *packages.Package, stmts []ast.Stmt, obj types.Object, usePos token.Pos, proven bool) bool {
	if !usePos.IsValid() {
		return false
	}
	for _, stmt := range stmts {
		if stmt == nil {
			continue
		}
		if nodeContainsPos(stmt, usePos) {
			switch s := stmt.(type) {
			case *ast.BlockStmt:
				return p.stmtsProveNonNil(pkg, s.List, obj, usePos, proven)
			case *ast.IfStmt:
				if s.Init != nil && nodeContainsPos(s.Init, usePos) {
					return p.stmtsProveNonNil(pkg, []ast.Stmt{s.Init}, obj, usePos, proven)
				}
				if s.Body != nil && nodeContainsPos(s.Body, usePos) {
					return p.stmtsProveNonNil(pkg, s.Body.List, obj, usePos, proven)
				}
				if s.Else != nil && nodeContainsPos(s.Else, usePos) {
					switch el := s.Else.(type) {
					case *ast.BlockStmt:
						return p.stmtsProveNonNil(pkg, el.List, obj, usePos, proven)
					case *ast.IfStmt:
						return p.stmtsProveNonNil(pkg, []ast.Stmt{el}, obj, usePos, proven)
					}
				}
				return proven
			default:
				return proven
			}
		}
		if stmt.End().IsValid() && stmt.End() <= usePos {
			proven = p.afterStmtNonNil(pkg, stmt, obj, proven)
		}
	}
	return proven
}

func (p *Program) afterStmtNonNil(pkg *packages.Package, stmt ast.Stmt, obj types.Object, proven bool) bool {
	switch s := stmt.(type) {
	case *ast.AssignStmt:
		if rhs, ok := p.assignRHSForObj(pkg, s, obj); ok {
			return p.exprIsNonNilErrorValue(pkg, rhs, 0)
		}
		if p.stmtMayAssignObj(pkg, s, obj) {
			return false
		}
	case *ast.DeclStmt:
		if rhs, ok := p.declRHSForObj(pkg, s, obj); ok {
			return p.exprIsNonNilErrorValue(pkg, rhs, 0)
		}
	case *ast.IfStmt:
		if p.isNilRepairIf(pkg, s, obj) {
			return true
		}
		if p.stmtMayAssignObj(pkg, s, obj) {
			return false
		}
	case *ast.ForStmt, *ast.RangeStmt, *ast.SwitchStmt, *ast.TypeSwitchStmt:
		if p.stmtMayAssignObj(pkg, s, obj) {
			return false
		}
	case *ast.BlockStmt:
		return p.stmtsProveNonNil(pkg, s.List, obj, s.End(), proven)
	}
	return proven
}

func (p *Program) isNilRepairIf(pkg *packages.Package, s *ast.IfStmt, obj types.Object) bool {
	if s == nil || s.Body == nil || s.Else != nil {
		return false
	}
	if !p.condIsObjEqNil(pkg, s.Cond, obj) {
		return false
	}
	return p.blockAlwaysAssignsNonNil(pkg, s.Body, obj)
}

func (p *Program) condIsObjEqNil(pkg *packages.Package, cond ast.Expr, obj types.Object) bool {
	cond = unparen(cond)
	bin, ok := cond.(*ast.BinaryExpr)
	if !ok || bin.Op != token.EQL || pkg == nil || pkg.TypesInfo == nil || obj == nil {
		return false
	}
	var other ast.Expr
	switch {
	case isNilExpr(bin.X):
		other = bin.Y
	case isNilExpr(bin.Y):
		other = bin.X
	default:
		return false
	}
	id, ok := unparen(other).(*ast.Ident)
	if !ok {
		return false
	}
	return pkg.TypesInfo.ObjectOf(id) == obj
}

func (p *Program) blockAlwaysAssignsNonNil(pkg *packages.Package, body *ast.BlockStmt, obj types.Object) bool {
	if body == nil {
		return false
	}
	assigned := false
	for _, stmt := range body.List {
		switch s := stmt.(type) {
		case *ast.AssignStmt:
			if rhs, ok := p.assignRHSForObj(pkg, s, obj); ok {
				assigned = p.exprIsNonNilErrorValue(pkg, rhs, 0)
			} else if p.assignStmtWritesObj(pkg, s, obj) {
				// Unpaired write (`_, err = f()`) may assign nil.
				assigned = false
			}
		case *ast.IfStmt, *ast.ForStmt, *ast.RangeStmt, *ast.SwitchStmt, *ast.TypeSwitchStmt:
			if p.stmtMayAssignObj(pkg, stmt, obj) {
				return false
			}
		}
	}
	return assigned
}

func (p *Program) assignStmtWritesObj(pkg *packages.Package, s *ast.AssignStmt, obj types.Object) bool {
	if s == nil || obj == nil || pkg == nil || pkg.TypesInfo == nil {
		return false
	}
	for _, lhs := range s.Lhs {
		id, ok := unparen(lhs).(*ast.Ident)
		if !ok {
			continue
		}
		if pkg.TypesInfo.ObjectOf(id) == obj {
			return true
		}
	}
	return false
}

func (p *Program) assignRHSForObj(pkg *packages.Package, s *ast.AssignStmt, obj types.Object) (ast.Expr, bool) {
	if s == nil || obj == nil || pkg == nil || pkg.TypesInfo == nil {
		return nil, false
	}
	if len(s.Lhs) != len(s.Rhs) {
		return nil, false
	}
	for i, lhs := range s.Lhs {
		id, ok := unparen(lhs).(*ast.Ident)
		if !ok {
			continue
		}
		if pkg.TypesInfo.ObjectOf(id) == obj {
			return s.Rhs[i], true
		}
	}
	return nil, false
}

func (p *Program) declRHSForObj(pkg *packages.Package, s *ast.DeclStmt, obj types.Object) (ast.Expr, bool) {
	if s == nil || obj == nil || pkg == nil || pkg.TypesInfo == nil {
		return nil, false
	}
	gd, ok := s.Decl.(*ast.GenDecl)
	if !ok {
		return nil, false
	}
	for _, spec := range gd.Specs {
		vs, ok := spec.(*ast.ValueSpec)
		if !ok {
			continue
		}
		for i, name := range vs.Names {
			if pkg.TypesInfo.ObjectOf(name) != obj || i >= len(vs.Values) {
				continue
			}
			return vs.Values[i], true
		}
	}
	return nil, false
}

func (p *Program) stmtMayAssignObj(pkg *packages.Package, stmt ast.Stmt, obj types.Object) bool {
	if stmt == nil || obj == nil || pkg == nil || pkg.TypesInfo == nil {
		return false
	}
	found := false
	ast.Inspect(stmt, func(n ast.Node) bool {
		if found || n == nil {
			return false
		}
		if as, ok := n.(*ast.AssignStmt); ok {
			if p.assignStmtWritesObj(pkg, as, obj) {
				found = true
				return false
			}
		}
		return true
	})
	return found
}

func isPkgLevelVar(obj types.Object) bool {
	if obj == nil || obj.Pkg() == nil {
		return false
	}
	return obj.Parent() == obj.Pkg().Scope()
}

func (p *Program) insideNonNilGuard(pkg *packages.Package, expr ast.Expr) bool {
	if expr == nil || pkg == nil || !expr.Pos().IsValid() {
		return false
	}
	fn := enclosingFunc(pkg, expr.Pos())
	if fn == nil {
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
		ifs, ok := n.(*ast.IfStmt)
		if !ok {
			return true
		}
		if ifs.Body != nil && nodeContainsPos(ifs.Body, expr.Pos()) {
			for _, e := range p.condNonNilExprs(pkg, ifs.Cond) {
				if p.sameErrorExpr(pkg, e, expr) {
					found = true
					return false
				}
			}
		}
		if ifs.Else != nil && nodeContainsPos(ifs.Else, expr.Pos()) {
			for _, e := range p.condNilExprs(pkg, ifs.Cond) {
				if p.sameErrorExpr(pkg, e, expr) {
					found = true
					return false
				}
			}
		}
		return true
	})
	return found
}

func (p *Program) condNonNilExprs(pkg *packages.Package, cond ast.Expr) []ast.Expr {
	return p.condNilCmpExprs(pkg, cond, token.NEQ, token.LAND)
}

func (p *Program) condNilExprs(pkg *packages.Package, cond ast.Expr) []ast.Expr {
	return p.condNilCmpExprs(pkg, cond, token.EQL, token.LOR)
}

func (p *Program) condNilCmpExprs(pkg *packages.Package, cond ast.Expr, cmp, conj token.Token) []ast.Expr {
	cond = unparen(cond)
	if cond == nil {
		return nil
	}
	bin, ok := cond.(*ast.BinaryExpr)
	if !ok {
		return nil
	}
	if bin.Op == conj {
		var out []ast.Expr
		out = append(out, p.condNilCmpExprs(pkg, bin.X, cmp, conj)...)
		out = append(out, p.condNilCmpExprs(pkg, bin.Y, cmp, conj)...)
		return out
	}
	if bin.Op != cmp {
		return nil
	}
	var other ast.Expr
	switch {
	case isNilExpr(bin.X):
		other = bin.Y
	case isNilExpr(bin.Y):
		other = bin.X
	default:
		return nil
	}
	if !isErrorType(p.typeOf(pkg, other)) {
		return nil
	}
	return []ast.Expr{other}
}

func (p *Program) sameErrorExpr(pkg *packages.Package, a, b ast.Expr) bool {
	if a == nil || b == nil {
		return false
	}
	a, b = unparen(a), unparen(b)
	if a == b {
		return true
	}
	switch x := a.(type) {
	case *ast.Ident:
		y, ok := b.(*ast.Ident)
		if !ok {
			return false
		}
		if pkg != nil && pkg.TypesInfo != nil {
			oa, ob := pkg.TypesInfo.ObjectOf(x), pkg.TypesInfo.ObjectOf(y)
			if oa != nil && ob != nil {
				return oa == ob
			}
		}
		return x.Name == y.Name && x.Name != "_"
	case *ast.SelectorExpr:
		y, ok := b.(*ast.SelectorExpr)
		if !ok || x.Sel == nil || y.Sel == nil || x.Sel.Name != y.Sel.Name {
			return false
		}
		return p.sameErrorExpr(pkg, x.X, y.X)
	case *ast.CallExpr:
		// Repeated calls are treated as the same error value. This is
		// required for guards like e.error() != nil that use the same
		// accessor in the condition and later as a WriteHeader argument.
		// Accessors are assumed to return a stable result; impure getters
		// are not distinguished.
		y, ok := b.(*ast.CallExpr)
		if !ok || len(x.Args) != len(y.Args) {
			return false
		}
		if !p.sameErrorExpr(pkg, x.Fun, y.Fun) {
			return false
		}
		for i := range x.Args {
			if !p.sameErrorExpr(pkg, x.Args[i], y.Args[i]) {
				return false
			}
		}
		return true
	}
	return false
}

func nodeContainsPos(n ast.Node, pos token.Pos) bool {
	return n != nil && pos.IsValid() && n.Pos().IsValid() && n.Pos() <= pos && pos <= n.End()
}

func copyNilFacts(m map[types.Object]nilFact) map[types.Object]nilFact {
	out := make(map[types.Object]nilFact, len(m)+2)
	for k, v := range m {
		out[k] = v
	}
	return out
}

// switchBreak is the switch whose cases are being classified as always
// returning. An unlabeled break leaves that switch when it appears in the
// case itself or in if/blocks; a labeled break leaves it only when the
// label is on that switch. Nested for/range/switch/select/type-switch
// consume unlabeled break.
type switchBreak struct {
	unlabeled bool
	labels    []string
}

func (br switchBreak) shadowUnlabeled() switchBreak {
	return switchBreak{unlabeled: false, labels: br.labels}
}

// enterSwitchBreak is the break context inside cases of a switch labeled
// with labels. Unlabeled break leaves that switch. Labeled breaks that
// name an enclosing watched switch still leave the outer switch.
func enterSwitchBreak(outer switchBreak, labels []string) switchBreak {
	if len(labels) == 0 {
		return switchBreak{unlabeled: true, labels: outer.labels}
	}
	if len(outer.labels) == 0 {
		return switchBreak{unlabeled: true, labels: labels}
	}
	merged := make([]string, 0, len(labels)+len(outer.labels))
	merged = append(merged, labels...)
	merged = append(merged, outer.labels...)
	return switchBreak{unlabeled: true, labels: merged}
}

func unwrapLabeledStmt(stmt ast.Stmt) (ast.Stmt, []string) {
	var labels []string
	for {
		ls, ok := stmt.(*ast.LabeledStmt)
		if !ok || ls == nil {
			return stmt, labels
		}
		if ls.Label != nil {
			labels = append(labels, ls.Label.Name)
		}
		stmt = ls.Stmt
	}
}

func caseClauses(body *ast.BlockStmt) []*ast.CaseClause {
	if body == nil {
		return nil
	}
	var out []*ast.CaseClause
	for _, stmt := range body.List {
		if cc, ok := stmt.(*ast.CaseClause); ok {
			out = append(out, cc)
		}
	}
	return out
}

func stmtAlwaysReturn(stmt ast.Stmt, br switchBreak) bool {
	inner, labels := unwrapLabeledStmt(stmt)
	return stmtAlwaysReturns(inner, labels, br)
}

// stmtsAlwaysReturnIn reports whether every path through stmts returns from
// the enclosing function. A later return is not reached when an earlier
// statement can break out of the watched switch.
func stmtsAlwaysReturnIn(stmts []ast.Stmt, br switchBreak) bool {
	for _, stmt := range stmts {
		inner, labels := unwrapLabeledStmt(stmt)
		if stmtAlwaysReturns(inner, labels, br) {
			return true
		}
		if stmtCanBreakSwitch(inner, br) || stmtContainsGoto(inner) {
			return false
		}
	}
	return false
}

func stmtAlwaysReturns(stmt ast.Stmt, labels []string, br switchBreak) bool {
	if stmt == nil {
		return false
	}
	stmt, extra := unwrapLabeledStmt(stmt)
	if len(extra) > 0 {
		labels = extra
	}
	switch s := stmt.(type) {
	case *ast.ReturnStmt:
		return true
	case *ast.BlockStmt:
		return stmtsAlwaysReturnIn(s.List, br)
	case *ast.IfStmt:
		if s.Else == nil {
			return false
		}
		return stmtAlwaysReturns(s.Body, nil, br) && stmtAlwaysReturns(s.Else, nil, br)
	case *ast.SwitchStmt:
		return switchAlwaysReturnIn(s.Body, labels) && !stmtCanBreakSwitch(s, br)
	case *ast.TypeSwitchStmt:
		return switchAlwaysReturnIn(s.Body, labels) && !stmtCanBreakSwitch(s, br)
	}
	return false
}

func switchAlwaysReturnIn(body *ast.BlockStmt, labels []string) bool {
	cases := caseClauses(body)
	if len(cases) == 0 {
		return false
	}
	hasDefault := false
	for i, cc := range cases {
		if len(cc.List) == 0 {
			hasDefault = true
		}
		if !switchCaseAlwaysReturn(cases, i, labels) {
			return false
		}
	}
	return hasDefault
}

// switchCaseAlwaysReturn reports whether case i returns from the function
// on every path. A case that ends in fallthrough returns only when the
// following case does, and only if this case cannot break or goto out
// before the fallthrough. A break that leaves this switch (unlabeled in
// the case/if/blocks, or labeled to labels) continues after the switch.
func switchCaseAlwaysReturn(cases []*ast.CaseClause, i int, labels []string) bool {
	if i < 0 || i >= len(cases) {
		return false
	}
	body := cases[i].Body
	br := switchBreak{unlabeled: true, labels: labels}
	if stmtsCanBreakSwitch(body, br) || stmtsContainGoto(body) {
		return false
	}
	if caseEndsWithFallthrough(body) {
		return switchCaseAlwaysReturn(cases, i+1, labels)
	}
	return stmtsAlwaysReturnIn(body, br)
}

// switchCaseSkipsInvalidation reports whether case i's assignments cannot
// continue after the watched switch. A case that always returns under this
// switch's own labels is skipped unless it (or a fallthrough target) can
// labeled-break to an enclosing watched switch. Unlabeled break is
// classified only for this switch.
func switchCaseSkipsInvalidation(cases []*ast.CaseClause, i int, labels []string, outer switchBreak) bool {
	if !switchCaseAlwaysReturn(cases, i, labels) {
		return false
	}
	enclosing := outer.shadowUnlabeled()
	for j := i; j < len(cases); j++ {
		if stmtsCanBreakSwitch(cases[j].Body, enclosing) {
			return false
		}
		if !caseEndsWithFallthrough(cases[j].Body) {
			return true
		}
	}
	return true
}

func stmtsContainGoto(stmts []ast.Stmt) bool {
	for _, stmt := range stmts {
		if stmtContainsGoto(stmt) {
			return true
		}
	}
	return false
}

func stmtContainsGoto(stmt ast.Stmt) bool {
	if stmt == nil {
		return false
	}
	found := false
	ast.Inspect(stmt, func(n ast.Node) bool {
		if found || n == nil {
			return false
		}
		if _, isLit := n.(*ast.FuncLit); isLit {
			return false
		}
		br, ok := n.(*ast.BranchStmt)
		if ok && br.Tok == token.GOTO {
			found = true
			return false
		}
		return true
	})
	return found
}

func stmtCanBreakSwitch(stmt ast.Stmt, br switchBreak) bool {
	if stmt == nil || (!br.unlabeled && len(br.labels) == 0) {
		return false
	}
	stmt, _ = unwrapLabeledStmt(stmt)
	switch s := stmt.(type) {
	case *ast.BranchStmt:
		if s.Tok != token.BREAK {
			return false
		}
		if s.Label == nil {
			return br.unlabeled
		}
		for _, name := range br.labels {
			if s.Label.Name == name {
				return true
			}
		}
		return false
	case *ast.BlockStmt:
		return stmtsCanBreakSwitch(s.List, br)
	case *ast.IfStmt:
		return stmtCanBreakSwitch(s.Init, br) || stmtCanBreakSwitch(s.Body, br) || stmtCanBreakSwitch(s.Else, br)
	case *ast.ForStmt:
		br.unlabeled = false
		return stmtCanBreakSwitch(s.Body, br)
	case *ast.RangeStmt:
		br.unlabeled = false
		return stmtCanBreakSwitch(s.Body, br)
	case *ast.SwitchStmt:
		br.unlabeled = false
		return breakableClausesCanBreak(s.Body, br)
	case *ast.TypeSwitchStmt:
		br.unlabeled = false
		return breakableClausesCanBreak(s.Body, br)
	case *ast.SelectStmt:
		br.unlabeled = false
		return breakableClausesCanBreak(s.Body, br)
	}
	return false
}

func stmtsCanBreakSwitch(stmts []ast.Stmt, br switchBreak) bool {
	for _, stmt := range stmts {
		if stmtCanBreakSwitch(stmt, br) {
			return true
		}
	}
	return false
}

func breakableClausesCanBreak(body *ast.BlockStmt, br switchBreak) bool {
	if body == nil {
		return false
	}
	for _, stmt := range body.List {
		switch c := stmt.(type) {
		case *ast.CaseClause:
			if stmtsCanBreakSwitch(c.Body, br) {
				return true
			}
		case *ast.CommClause:
			if stmtsCanBreakSwitch(c.Body, br) {
				return true
			}
		default:
			if stmtCanBreakSwitch(stmt, br) {
				return true
			}
		}
	}
	return false
}

func (p *Program) invalidateContinuingAssignsNode(pkg *packages.Package, n ast.Node, facts map[types.Object]nilFact, br switchBreak) {
	if n == nil {
		return
	}
	switch s := n.(type) {
	case *ast.BlockStmt:
		p.invalidateContinuingAssigns(pkg, s.List, facts, br)
	case *ast.IfStmt:
		p.invalidateContinuingAssignsIf(pkg, s, facts, br)
	case ast.Stmt:
		p.invalidateContinuingAssigns(pkg, []ast.Stmt{s}, facts, br)
	}
}

func (p *Program) invalidateContinuingAssignsIf(pkg *packages.Package, s *ast.IfStmt, facts map[types.Object]nilFact, br switchBreak) {
	if s == nil {
		return
	}
	if s.Init != nil {
		p.invalidateContinuingAssigns(pkg, []ast.Stmt{s.Init}, facts, br)
	}
	if s.Body != nil && !stmtAlwaysReturn(s.Body, br) {
		p.invalidateContinuingAssigns(pkg, s.Body.List, facts, br)
	}
	if s.Else != nil && !stmtAlwaysReturn(s.Else, br) {
		p.invalidateContinuingAssignsNode(pkg, s.Else, facts, br)
	}
}

func (p *Program) invalidateContinuingAssigns(pkg *packages.Package, stmts []ast.Stmt, facts map[types.Object]nilFact, br switchBreak) {
	for _, stmt := range stmts {
		if stmt == nil {
			continue
		}
		inner, labels := unwrapLabeledStmt(stmt)
		if stmtAlwaysReturns(inner, labels, br) {
			return
		}
		switch s := inner.(type) {
		case *ast.AssignStmt:
			p.clearAssignedNilFacts(pkg, s, facts)
		case *ast.BlockStmt:
			p.invalidateContinuingAssigns(pkg, s.List, facts, br)
		case *ast.IfStmt:
			p.invalidateContinuingAssignsIf(pkg, s, facts, br)
		case *ast.SwitchStmt:
			if s.Init != nil {
				p.invalidateContinuingAssigns(pkg, []ast.Stmt{s.Init}, facts, br)
			}
			p.invalidateContinuingAssignsSwitch(pkg, s.Body, facts, labels, br)
		case *ast.TypeSwitchStmt:
			if s.Init != nil {
				p.invalidateContinuingAssigns(pkg, []ast.Stmt{s.Init}, facts, br)
			}
			p.invalidateContinuingAssignsSwitch(pkg, s.Body, facts, labels, br)
		case *ast.ForStmt:
			if s.Body != nil {
				p.invalidateContinuingAssigns(pkg, s.Body.List, facts, br.shadowUnlabeled())
			}
		case *ast.RangeStmt:
			if s.Body != nil {
				p.invalidateContinuingAssigns(pkg, s.Body.List, facts, br.shadowUnlabeled())
			}
		case *ast.SelectStmt:
			if s.Body != nil {
				p.invalidateContinuingAssigns(pkg, s.Body.List, facts, br.shadowUnlabeled())
			}
		case *ast.CommClause:
			p.invalidateContinuingAssigns(pkg, s.Body, facts, br)
		}
	}
}

func (p *Program) invalidateContinuingAssignsSwitch(pkg *packages.Package, body *ast.BlockStmt, facts map[types.Object]nilFact, labels []string, outer switchBreak) {
	if body == nil {
		return
	}
	cases := caseClauses(body)
	br := enterSwitchBreak(outer, labels)
	for i, cc := range cases {
		if switchCaseSkipsInvalidation(cases, i, labels, outer) {
			continue
		}
		p.invalidateContinuingAssigns(pkg, cc.Body, facts, br)
	}
}

func copyPosSet(m map[token.Pos]bool) map[token.Pos]bool {
	out := make(map[token.Pos]bool, len(m)+1)
	for k, v := range m {
		out[k] = v
	}
	return out
}
