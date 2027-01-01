package extract

import (
	"go/ast"
	"go/token"
	"go/types"

	"golang.org/x/tools/go/packages"
)

type payloadResolve struct {
	types    []types.Type
	complete bool
}

func (in *inspector) noteBoundHandlerPayloads(call *ast.CallExpr) {
	if call == nil {
		return
	}
	bind := in.boundHandlerFun(call.Fun)
	if bind.expr == nil {
		return
	}
	pkg := bind.pkg
	if pkg == nil {
		pkg = in.pkg
	}
	res := in.p.handlerReturnPayloads(pkg, bind.expr, in.handlerArgs)
	if !res.complete || len(res.types) == 0 {
		return
	}
	in.lastCallPayloads = res.types
}

func (p *Program) handlerReturnPayloads(pkg *packages.Package, expr ast.Expr, args map[types.Object]handlerArgBind) payloadResolve {
	if pkg == nil || expr == nil {
		return payloadResolve{}
	}
	if len(args) > 0 {
		p.pushStatusHandlerArgs(args)
		defer p.popStatusHandlerArgs()
	}
	return p.collectPayloadTypes(pkg, expr, 0, nil)
}

func (p *Program) collectPayloadTypes(pkg *packages.Package, expr ast.Expr, depth int, seen map[token.Pos]bool) payloadResolve {
	if pkg == nil || expr == nil || depth > maxHandlerDepth {
		return payloadResolve{}
	}
	expr = unparen(expr)
	if lit, ok := expr.(*ast.FuncLit); ok {
		return p.payloadTypesFromFunc(pkg, lit, lit.Body, depth, seen)
	}
	if call, ok := expr.(*ast.CallExpr); ok {
		return p.collectPayloadCall(pkg, call, depth, seen)
	}
	if id, ok := expr.(*ast.Ident); ok {
		return p.collectPayloadIdent(pkg, id, depth, seen)
	}
	if sel, ok := expr.(*ast.SelectorExpr); ok {
		return p.collectPayloadSelector(pkg, sel, depth, seen)
	}
	t := p.concreteTypeOf(pkg, expr)
	if isConcreteResponseType(t) {
		return payloadResolve{types: []types.Type{t}, complete: true}
	}
	return payloadResolve{}
}

func (p *Program) collectPayloadCall(pkg *packages.Package, call *ast.CallExpr, depth int, seen map[token.Pos]bool) payloadResolve {
	if call == nil {
		return payloadResolve{}
	}
	if p.isTypeConversion(pkg, call) && len(call.Args) == 1 {
		return p.collectPayloadTypes(pkg, call.Args[0], depth+1, seen)
	}
	if bind := p.boundStatusHandlerFun(pkg, call.Fun); bind.expr != nil {
		bpkg := bind.pkg
		if bpkg == nil {
			bpkg = pkg
		}
		return p.collectPayloadTypes(bpkg, bind.expr, depth+1, seen)
	}
	if lit, ok := unparen(call.Fun).(*ast.FuncLit); ok {
		return p.payloadTypesFromFunc(pkg, lit, lit.Body, depth, seen)
	}
	obj := p.objectOf(pkg, call.Fun)
	if fn, ok := obj.(*types.Func); ok {
		if isPayloadCallbackType(fn.Type()) || isHandlerLikeType(fn.Type()) {
			pkg2, decl := p.findFuncDecl(fn)
			if decl != nil {
				return p.payloadTypesFromFunc(pkg2, decl, decl.Body, depth, seen)
			}
		}
	}
	t := p.concreteTypeOf(pkg, call)
	if isConcreteResponseType(t) {
		return payloadResolve{types: []types.Type{t}, complete: true}
	}
	return payloadResolve{}
}

func (p *Program) collectPayloadIdent(pkg *packages.Package, id *ast.Ident, depth int, seen map[token.Pos]bool) payloadResolve {
	if id == nil || pkg == nil || pkg.TypesInfo == nil {
		return payloadResolve{}
	}
	if bind := p.boundStatusHandlerFun(pkg, id); bind.expr != nil {
		bpkg := bind.pkg
		if bpkg == nil {
			bpkg = pkg
		}
		return p.collectPayloadTypes(bpkg, bind.expr, depth+1, seen)
	}
	obj := pkg.TypesInfo.ObjectOf(id)
	if obj == nil {
		return payloadResolve{}
	}
	if fn, ok := obj.(*types.Func); ok {
		pkg2, decl := p.findFuncDecl(fn)
		if decl != nil {
			return p.payloadTypesFromFunc(pkg2, decl, decl.Body, depth, seen)
		}
	}
	if lit := p.uniqueLocalFuncLit(pkg, obj); lit != nil {
		return p.payloadTypesFromFunc(pkg, lit, lit.Body, depth, seen)
	}
	if init := p.findObjAssign(pkg, obj, id); init != nil {
		return p.collectPayloadTypes(pkg, init, depth+1, seen)
	}
	t := p.concreteTypeOf(pkg, id)
	if isConcreteResponseType(t) {
		return payloadResolve{types: []types.Type{t}, complete: true}
	}
	return payloadResolve{}
}

func (p *Program) collectPayloadSelector(pkg *packages.Package, sel *ast.SelectorExpr, depth int, seen map[token.Pos]bool) payloadResolve {
	if sel == nil || sel.Sel == nil || pkg == nil || pkg.TypesInfo == nil {
		return payloadResolve{}
	}
	obj := pkg.TypesInfo.ObjectOf(sel.Sel)
	if fn, ok := obj.(*types.Func); ok {
		pkg2, decl := p.findFuncDecl(fn)
		if decl != nil {
			return p.payloadTypesFromFunc(pkg2, decl, decl.Body, depth, seen)
		}
	}
	t := p.concreteTypeOf(pkg, sel)
	if isConcreteResponseType(t) {
		return payloadResolve{types: []types.Type{t}, complete: true}
	}
	return payloadResolve{}
}

func (p *Program) payloadTypesFromFunc(pkg *packages.Package, fn ast.Node, body *ast.BlockStmt, depth int, seen map[token.Pos]bool) payloadResolve {
	if body == nil || pkg == nil {
		return payloadResolve{}
	}
	if seen != nil && seen[body.Pos()] {
		return payloadResolve{}
	}
	if seen == nil {
		seen = map[token.Pos]bool{}
	}
	seen[body.Pos()] = true
	sig := funcSignature(pkg, fn)
	var typesOut []types.Type
	complete := true
	ast.Inspect(body, func(n ast.Node) bool {
		if n == nil {
			return false
		}
		if _, isLit := n.(*ast.FuncLit); isLit {
			return false
		}
		ret, ok := n.(*ast.ReturnStmt)
		if !ok {
			return true
		}
		expr, skip, known := p.payloadReturnExpr(pkg, ret, sig)
		if skip {
			return true
		}
		if !known {
			complete = false
			return true
		}
		got := p.collectPayloadTypes(pkg, expr, depth+1, seen)
		if !got.complete {
			complete = false
		}
		typesOut = append(typesOut, got.types...)
		return true
	})
	return payloadResolve{types: uniqueTypes(typesOut), complete: complete}
}

func (p *Program) payloadReturnExpr(pkg *packages.Package, ret *ast.ReturnStmt, sig *types.Signature) (expr ast.Expr, skip, known bool) {
	if ret == nil || len(ret.Results) == 0 {
		return nil, false, false
	}
	if sig != nil && sig.Results() != nil {
		n := sig.Results().Len()
		if n > len(ret.Results) {
			n = len(ret.Results)
		}
		for i := 0; i < n; i++ {
			if isErrorType(sig.Results().At(i).Type()) && p.errorExprNonNil(pkg, ret.Results[i]) {
				return nil, true, true
			}
		}
	} else {
		for _, r := range ret.Results {
			if p.errorExprNonNil(pkg, r) {
				return nil, true, true
			}
		}
	}
	idx := 0
	if sig != nil {
		if i := payloadResultIndex(sig); i >= 0 {
			idx = i
		}
	}
	if idx >= len(ret.Results) {
		return nil, false, false
	}
	expr = ret.Results[idx]
	if isNilExpr(expr) {
		return nil, true, true
	}
	return expr, false, true
}

func (in *inspector) callPayloadResultIndex(call *ast.CallExpr) int {
	if call == nil {
		return -1
	}
	return payloadResultIndex(signatureOf(in.p.typeOf(in.pkg, call.Fun)))
}

func (in *inspector) setArgPayloads(obj types.Object, ts []types.Type) {
	ts = uniqueTypes(ts)
	if obj == nil || len(ts) == 0 {
		return
	}
	if in.argPayloads == nil {
		in.argPayloads = map[types.Object][]types.Type{}
	}
	in.argPayloads[obj] = ts
	if len(ts) == 1 {
		if in.argTypes == nil {
			in.argTypes = map[types.Object]types.Type{}
		}
		in.argTypes[obj] = ts[0]
	}
}

func (in *inspector) payloadTypesOf(expr ast.Expr) ([]types.Type, bool) {
	if expr == nil || in.pkg == nil || in.pkg.TypesInfo == nil {
		return nil, false
	}
	id, ok := unparen(expr).(*ast.Ident)
	if !ok {
		return nil, false
	}
	obj := in.pkg.TypesInfo.ObjectOf(id)
	if obj == nil || in.argPayloads == nil {
		return nil, false
	}
	ts := in.argPayloads[obj]
	if len(ts) == 0 {
		return nil, false
	}
	return ts, true
}

func (in *inspector) schemaOfEncodedArg(expr ast.Expr) *Schema {
	ts, ok := in.payloadTypesOf(expr)
	if ok && len(ts) > 1 {
		var parts []*Schema
		for _, t := range ts {
			if s := in.schemaOfType(t); s != nil {
				parts = append(parts, s)
			}
		}
		if s := unionGoKitSchemas(parts, in.schemas); s != nil {
			return s
		}
	}
	return in.schemaOfType(in.typeOfArg(expr))
}

func typeSwitchAssertExpr(s *ast.TypeSwitchStmt) ast.Expr {
	if s == nil || s.Assign == nil {
		return nil
	}
	if es, ok := s.Assign.(*ast.ExprStmt); ok {
		ta, ok := unparen(es.X).(*ast.TypeAssertExpr)
		if !ok {
			return nil
		}
		return ta.X
	}
	as, ok := s.Assign.(*ast.AssignStmt)
	if !ok || len(as.Rhs) != 1 {
		return nil
	}
	ta, ok := unparen(as.Rhs[0]).(*ast.TypeAssertExpr)
	if !ok {
		return nil
	}
	return ta.X
}

func typeSwitchCaseTypes(p *Program, pkg *packages.Package, s *ast.TypeSwitchStmt) []types.Type {
	if p == nil || s == nil || s.Body == nil {
		return nil
	}
	var out []types.Type
	for _, stmt := range s.Body.List {
		cc, ok := stmt.(*ast.CaseClause)
		if !ok || cc.List == nil {
			continue
		}
		for _, te := range cc.List {
			if t := p.typeOf(pkg, te); t != nil {
				out = append(out, t)
			}
		}
	}
	return out
}

func typeSwitchCasePayloads(p *Program, pkg *packages.Package, cc *ast.CaseClause, payloads []types.Type, known bool, caseTypes []types.Type) (skip bool, bind []types.Type) {
	if p == nil || !known || len(payloads) == 0 || cc == nil {
		return false, nil
	}
	if cc.List == nil {
		remaining := payloadsNotMatchedByCases(payloads, caseTypes)
		if len(remaining) == 0 {
			return true, nil
		}
		return false, remaining
	}
	var matched []types.Type
	for _, te := range cc.List {
		ct := p.typeOf(pkg, te)
		for _, t := range payloads {
			if t != nil && ct != nil && types.AssignableTo(t, ct) {
				matched = append(matched, t)
			}
		}
	}
	matched = uniqueTypes(matched)
	if len(matched) == 0 {
		return true, nil
	}
	return false, matched
}

func payloadsNotMatchedByCases(payloads, caseTypes []types.Type) []types.Type {
	var out []types.Type
	for _, t := range payloads {
		matched := false
		for _, ct := range caseTypes {
			if t != nil && ct != nil && types.AssignableTo(t, ct) {
				matched = true
				break
			}
		}
		if !matched {
			out = append(out, t)
		}
	}
	return out
}

func (in *inspector) bindTypeSwitchVar(cc *ast.CaseClause, ts []types.Type) {
	if cc == nil || len(ts) == 0 || in.pkg == nil || in.pkg.TypesInfo == nil {
		return
	}
	obj := in.pkg.TypesInfo.Implicits[cc]
	if obj == nil {
		return
	}
	in.setArgPayloads(obj, ts)
}

func payloadTypesIdentical(a, b []types.Type) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] == nil || b[i] == nil || !types.Identical(a[i], b[i]) {
			return false
		}
	}
	return true
}
