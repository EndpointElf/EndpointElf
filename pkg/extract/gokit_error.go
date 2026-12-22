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
	codes    []int
	complete bool
}

type goKitErrorScan struct {
	codes []int
	body  *Body
}

func (s *goKitErrorScan) merge(o goKitErrorScan) {
	s.codes = append(s.codes, o.codes...)
	if preferErrorBody(o.body, s.body) {
		s.body = o.body
	}
}

func preferErrorBody(cand, cur *Body) bool {
	if cand == nil {
		return false
	}
	if cur == nil || isWeakErrorBody(cur) && !isWeakErrorBody(cand) {
		return true
	}
	return false
}

func isWeakErrorBody(b *Body) bool {
	return b == nil || b.Schema == nil || isUntypedObjectSchema(b.Schema)
}

func (p *Program) collectGoKitErrorResponses(srv goKitServer, schemas map[string]*Schema) []Response {
	var scan goKitErrorScan
	for _, opt := range p.expandGoKitOptions(srv.pkg, srv.options, srv.spread, srv.bind, 0) {
		for _, h := range p.serverErrorEncoderFuncs(srv.pkg, opt, srv.bind) {
			scan.merge(p.scanErrorWriter(h.pkg, h.body, h.fn, false, false, false, 0, nil, nil, schemas))
		}
	}
	encPkg, encExpr := p.resolveBound(srv.pkg, srv.encoder, srv.bind, 0)
	for _, h := range p.resolveHandler(encPkg, encExpr, 0) {
		scan.merge(p.scanErrorWriter(h.pkg, h.body, h.fn, true, false, false, 0, nil, nil, schemas))
	}
	codes := uniqueNon200(scan.codes)
	if len(codes) == 0 {
		return nil
	}
	var out []Response
	for _, c := range codes {
		out = append(out, Response{
			Status:      c,
			Description: statusText(c),
			Body:        scan.body,
		})
	}
	return out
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

func (p *Program) expandGoKitOptions(pkg *packages.Package, args []ast.Expr, spread bool, bind map[types.Object]exprBinding, depth int) []ast.Expr {
	if pkg == nil || depth > maxHandlerDepth {
		return nil
	}
	var out []ast.Expr
	for i, a := range args {
		if a == nil {
			continue
		}
		if spread && i == len(args)-1 {
			out = append(out, p.expandGoKitOptionSlice(pkg, a, bind, depth)...)
			continue
		}
		out = append(out, a)
	}
	return out
}

func (p *Program) expandGoKitOptionSlice(pkg *packages.Package, expr ast.Expr, bind map[types.Object]exprBinding, depth int) []ast.Expr {
	if expr == nil || pkg == nil || depth > maxHandlerDepth {
		return nil
	}
	pkg, expr = p.resolveBound(pkg, expr, bind, 0)
	expr = unparen(expr)
	switch e := expr.(type) {
	case *ast.CompositeLit:
		return e.Elts
	case *ast.CallExpr:
		sc := p.resolveCall(pkg, e)
		if sc.Name == "append" && len(e.Args) > 0 {
			var out []ast.Expr
			out = append(out, p.expandGoKitOptionSlice(pkg, e.Args[0], bind, depth+1)...)
			restSpread := e.Ellipsis != token.NoPos
			for i, a := range e.Args[1:] {
				if restSpread && i == len(e.Args[1:])-1 {
					out = append(out, p.expandGoKitOptionSlice(pkg, a, bind, depth+1)...)
					continue
				}
				out = append(out, a)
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
	return p.scanErrorStmts(pkg, body.List, fn, onlyGuarded, inErr, errGuard, depth, seen, facts, schemas)
}

func (p *Program) scanErrorStmts(pkg *packages.Package, stmts []ast.Stmt, fn ast.Node, onlyGuarded, inErr, errGuard bool, depth int, seen map[token.Pos]bool, facts map[types.Object]nilFact, schemas map[string]*Schema) goKitErrorScan {
	var out goKitErrorScan
	for _, stmt := range stmts {
		switch s := stmt.(type) {
		case *ast.IfStmt:
			out.merge(p.scanErrorIf(pkg, s, fn, onlyGuarded, inErr, errGuard, depth, seen, facts, schemas))
		case *ast.BlockStmt:
			out.merge(p.scanErrorStmts(pkg, s.List, fn, onlyGuarded, inErr, errGuard, depth, seen, facts, schemas))
		case *ast.ForStmt:
			if s.Body != nil {
				out.merge(p.scanErrorStmts(pkg, s.Body.List, fn, onlyGuarded, inErr, errGuard, depth, seen, facts, schemas))
			}
		case *ast.RangeStmt:
			if s.Body != nil {
				out.merge(p.scanErrorStmts(pkg, s.Body.List, fn, onlyGuarded, inErr, errGuard, depth, seen, facts, schemas))
			}
		case *ast.SwitchStmt:
			out.merge(p.scanErrorSwitch(pkg, s.Body, fn, onlyGuarded, inErr, errGuard, depth, seen, facts, schemas))
		case *ast.TypeSwitchStmt:
			out.merge(p.scanErrorSwitch(pkg, s.Body, fn, onlyGuarded, inErr, errGuard, depth, seen, facts, schemas))
		default:
			out.merge(p.scanErrorNode(pkg, s, fn, onlyGuarded, inErr, errGuard, depth, seen, facts, schemas))
			if !inErr && p.stmtSetsNon200Status(pkg, stmt, errGuard) {
				inErr = true
			}
		}
	}
	return out
}

func (p *Program) scanErrorIf(pkg *packages.Package, s *ast.IfStmt, fn ast.Node, onlyGuarded, inErr, errGuard bool, depth int, seen map[token.Pos]bool, facts map[types.Object]nilFact, schemas map[string]*Schema) goKitErrorScan {
	if s == nil {
		return goKitErrorScan{}
	}
	var out goKitErrorScan
	if s.Init != nil {
		out.merge(p.scanErrorNode(pkg, s.Init, fn, onlyGuarded, inErr, errGuard, depth, seen, facts, schemas))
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
	if s.Body != nil {
		out.merge(p.scanErrorStmts(pkg, s.Body.List, fn, onlyGuarded, inErr, bodyGuard, depth, seen, facts, schemas))
	}
	switch el := s.Else.(type) {
	case *ast.BlockStmt:
		out.merge(p.scanErrorStmts(pkg, el.List, fn, onlyGuarded, inErr, elseGuard, depth, seen, facts, schemas))
	case *ast.IfStmt:
		out.merge(p.scanErrorIf(pkg, el, fn, onlyGuarded, inErr, elseGuard, depth, seen, facts, schemas))
	}
	return out
}

func (p *Program) scanErrorSwitch(pkg *packages.Package, swBody *ast.BlockStmt, fn ast.Node, onlyGuarded, inErr, errGuard bool, depth int, seen map[token.Pos]bool, facts map[types.Object]nilFact, schemas map[string]*Schema) goKitErrorScan {
	if swBody == nil {
		return goKitErrorScan{}
	}
	var out goKitErrorScan
	for _, stmt := range swBody.List {
		cc, ok := stmt.(*ast.CaseClause)
		if !ok {
			continue
		}
		out.merge(p.scanErrorStmts(pkg, cc.Body, fn, onlyGuarded, inErr, errGuard, depth, seen, facts, schemas))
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
					out.merge(goKitErrorScan{body: body})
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
		return goKitErrorScan{codes: []int{code}}
	}
	res := p.resolveStatusExpr(pkg, status, facts, 0, nil)
	return goKitErrorScan{codes: uniqueNon200(res.codes)}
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
			if s := p.schemaOf(t, schemas); s != nil {
				return s
			}
		}
	}
	if obj := p.identObject(pkg, expr); obj != nil {
		if keys := p.mapAssignedKeys(pkg, body, obj); len(keys) > 0 {
			return objectSchemaWithStringProps(keys)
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
			if s := p.schemaOf(t, schemas); s != nil {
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
		valSch := p.schemaOf(p.typeOf(pkg, kv.Value), schemas)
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

func (p *Program) mapAssignedKeys(pkg *packages.Package, body *ast.BlockStmt, mapObj types.Object) []string {
	if body == nil || mapObj == nil {
		return nil
	}
	var keys []string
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
			keys = append(keys, key)
		}
		return true
	})
	return keys
}

func objectSchemaWithStringProps(keys []string) *Schema {
	props := make([]Prop, 0, len(keys))
	for _, k := range keys {
		props = append(props, Prop{Name: k, Schema: &Schema{Type: "string"}})
	}
	return &Schema{Type: "object", Properties: props}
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
	case *ast.Ident:
		if pkg.TypesInfo == nil {
			return statusResolve{}
		}
		obj := pkg.TypesInfo.ObjectOf(e)
		if obj == nil {
			return statusResolve{}
		}
		if init := p.findObjAssign(pkg, obj, e); init != nil {
			return p.resolveStatusExpr(pkg, init, facts, depth+1, seen)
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
	nextFacts := p.statusFactsForCall(pkg, call, facts)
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
	p.walkStatusStmts(pkg, body.List, facts, depth, seen, col)
	return col.result()
}

type statusCollector struct {
	codes    map[int]bool
	complete bool
	hasRet   bool
}

func (c *statusCollector) add(r statusResolve) {
	c.hasRet = true
	for _, code := range r.codes {
		c.codes[code] = true
	}
	if !r.complete {
		c.complete = false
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
	return statusResolve{codes: codes, complete: c.complete && c.hasRet && len(codes) > 0}
}

func (p *Program) walkStatusStmts(pkg *packages.Package, stmts []ast.Stmt, facts map[types.Object]nilFact, depth int, seen map[token.Pos]bool, col *statusCollector) {
	for _, stmt := range stmts {
		p.walkStatusStmt(pkg, stmt, facts, depth, seen, col)
	}
}

func (p *Program) walkStatusStmt(pkg *packages.Package, stmt ast.Stmt, facts map[types.Object]nilFact, depth int, seen map[token.Pos]bool, col *statusCollector) {
	if stmt == nil {
		return
	}
	switch s := stmt.(type) {
	case *ast.ReturnStmt:
		if len(s.Results) == 0 {
			col.add(statusResolve{})
			return
		}
		col.add(p.resolveStatusExpr(pkg, s.Results[0], facts, depth, seen))
	case *ast.IfStmt:
		p.walkStatusIf(pkg, s, facts, depth, seen, col)
	case *ast.BlockStmt:
		p.walkStatusStmts(pkg, s.List, facts, depth, seen, col)
	case *ast.SwitchStmt:
		if s.Init != nil {
			p.walkStatusStmt(pkg, s.Init, facts, depth, seen, col)
		}
		p.walkStatusSwitch(pkg, s.Body, facts, depth, seen, col)
	case *ast.TypeSwitchStmt:
		if s.Init != nil {
			p.walkStatusStmt(pkg, s.Init, facts, depth, seen, col)
		}
		p.walkStatusSwitch(pkg, s.Body, facts, depth, seen, col)
	case *ast.ForStmt:
		if s.Body != nil {
			p.walkStatusStmts(pkg, s.Body.List, facts, depth, seen, col)
		}
	case *ast.RangeStmt:
		if s.Body != nil {
			p.walkStatusStmts(pkg, s.Body.List, facts, depth, seen, col)
		}
	}
}

func (p *Program) walkStatusIf(pkg *packages.Package, s *ast.IfStmt, facts map[types.Object]nilFact, depth int, seen map[token.Pos]bool, col *statusCollector) {
	if s == nil {
		return
	}
	if s.Init != nil {
		p.walkStatusStmt(pkg, s.Init, facts, depth, seen, col)
	}
	skipBody, skipElse := p.condNilSkip(pkg, s.Cond, facts)
	if !skipBody && s.Body != nil {
		p.walkStatusStmts(pkg, s.Body.List, facts, depth, seen, col)
	}
	if skipElse {
		return
	}
	switch el := s.Else.(type) {
	case *ast.BlockStmt:
		p.walkStatusStmts(pkg, el.List, facts, depth, seen, col)
	case *ast.IfStmt:
		p.walkStatusIf(pkg, el, facts, depth, seen, col)
	}
}

func (p *Program) walkStatusSwitch(pkg *packages.Package, body *ast.BlockStmt, facts map[types.Object]nilFact, depth int, seen map[token.Pos]bool, col *statusCollector) {
	if body == nil {
		return
	}
	for _, stmt := range body.List {
		cc, ok := stmt.(*ast.CaseClause)
		if !ok {
			continue
		}
		p.walkStatusStmts(pkg, cc.Body, facts, depth, seen, col)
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
			}
		case *ast.IfStmt, *ast.ForStmt, *ast.RangeStmt, *ast.SwitchStmt, *ast.TypeSwitchStmt:
			if p.stmtMayAssignObj(pkg, stmt, obj) {
				return false
			}
		}
	}
	return assigned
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
			if _, ok := p.assignRHSForObj(pkg, as, obj); ok {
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
	return p.condNilCmpExprs(pkg, cond, token.NEQ)
}

func (p *Program) condNilExprs(pkg *packages.Package, cond ast.Expr) []ast.Expr {
	return p.condNilCmpExprs(pkg, cond, token.EQL)
}

func (p *Program) condNilCmpExprs(pkg *packages.Package, cond ast.Expr, op token.Token) []ast.Expr {
	cond = unparen(cond)
	if cond == nil {
		return nil
	}
	bin, ok := cond.(*ast.BinaryExpr)
	if !ok {
		return nil
	}
	if bin.Op == token.LAND {
		var out []ast.Expr
		out = append(out, p.condNilCmpExprs(pkg, bin.X, op)...)
		out = append(out, p.condNilCmpExprs(pkg, bin.Y, op)...)
		return out
	}
	if bin.Op != op {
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
			if oa != nil && oa == ob {
				return true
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

func copyPosSet(m map[token.Pos]bool) map[token.Pos]bool {
	out := make(map[token.Pos]bool, len(m)+1)
	for k, v := range m {
		out[k] = v
	}
	return out
}
