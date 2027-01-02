package extract

import (
	"go/ast"
	"go/token"
	"go/types"

	"golang.org/x/tools/go/packages"
)

type funcDeclRef struct {
	pkg  *packages.Package
	decl *ast.FuncDecl
}

// calleeFuncDecls returns the function declarations that implement call.
// A concrete method or package function is returned as-is. An interface
// method is resolved only through the concrete types that flow into this
// call's receiver, not every type that implements the interface.
func (p *Program) calleeFuncDecls(pkg *packages.Package, call *ast.CallExpr) []funcDeclRef {
	if call == nil {
		return nil
	}
	obj := p.objectOf(pkg, call.Fun)
	if fn, ok := obj.(*types.Func); ok {
		if pkg2, decl := p.findFuncDecl(fn); decl != nil {
			return []funcDeclRef{{pkg: pkg2, decl: decl}}
		}
	}
	sc := p.resolveCall(pkg, call)
	name := sc.Name
	recv := sc.RecvExpr
	if recv == nil {
		if sel, ok := unparen(call.Fun).(*ast.SelectorExpr); ok {
			recv = sel.X
			if name == "" {
				name = sel.Sel.Name
			}
		}
	}
	if recv == nil || name == "" {
		return nil
	}
	var out []funcDeclRef
	seen := map[token.Pos]bool{}
	for _, t := range p.concreteRecvTypes(pkg, recv, 0) {
		fn := lookupMethod(t, name)
		if fn == nil {
			continue
		}
		pkg2, decl := p.findFuncDecl(fn)
		if decl == nil || seen[decl.Pos()] {
			continue
		}
		seen[decl.Pos()] = true
		out = append(out, funcDeclRef{pkg: pkg2, decl: decl})
	}
	return out
}

func (p *Program) concreteRecvTypes(pkg *packages.Package, expr ast.Expr, depth int) []types.Type {
	return p.concreteRecvTypesSeen(pkg, expr, depth, nil)
}

func (p *Program) concreteRecvTypesSeen(pkg *packages.Package, expr ast.Expr, depth int, seen map[types.Object]bool) []types.Type {
	if pkg == nil || expr == nil || depth > maxHandlerDepth {
		return nil
	}
	if seen == nil {
		seen = map[types.Object]bool{}
	}
	expr = unparen(expr)
	var out []types.Type
	add := func(t types.Type) {
		if t == nil || !isConcreteStructType(t) {
			return
		}
		for _, e := range out {
			if types.Identical(deref(types.Unalias(e)), deref(types.Unalias(t))) {
				return
			}
		}
		out = append(out, t)
	}

	switch e := expr.(type) {
	case *ast.UnaryExpr:
		if e.Op == token.AND {
			return p.concreteRecvTypesSeen(pkg, e.X, depth+1, seen)
		}
	case *ast.CompositeLit:
		add(p.typeOf(pkg, e))
		return out
	case *ast.Ident:
		obj := p.objectOf(pkg, e)
		if obj == nil {
			return nil
		}
		if seen[obj] {
			return nil
		}
		seen[obj] = true
		if isConcreteStructType(obj.Type()) {
			add(obj.Type())
			return out
		}
		for _, init := range p.varInits[obj] {
			for _, t := range p.concreteRecvTypesSeen(pkg, init.expr, depth+1, seen) {
				add(t)
			}
		}
		return out
	case *ast.CallExpr:
		obj := p.objectOf(pkg, e.Fun)
		fn, _ := obj.(*types.Func)
		pkg2, decl := p.findFuncDecl(fn)
		if decl == nil || decl.Body == nil {
			return nil
		}
		if pkg2 == nil {
			pkg2 = pkg
		}
		ast.Inspect(decl.Body, func(n ast.Node) bool {
			if _, ok := n.(*ast.FuncLit); ok {
				return false
			}
			ret, ok := n.(*ast.ReturnStmt)
			if !ok {
				return true
			}
			for _, r := range ret.Results {
				for _, t := range p.concreteRecvTypesSeen(pkg2, r, depth+1, seen) {
					add(t)
				}
			}
			return true
		})
		return out
	case *ast.SelectorExpr:
		if t := p.typeOf(pkg, e); isConcreteStructType(t) {
			add(t)
			return out
		}
		obj := p.objectOf(pkg, e)
		if obj == nil || seen[obj] {
			return nil
		}
		seen[obj] = true
		for _, init := range p.varInits[obj] {
			for _, t := range p.concreteRecvTypesSeen(pkg, init.expr, depth+1, seen) {
				add(t)
			}
		}
		return out
	case *ast.ParenExpr:
		return p.concreteRecvTypesSeen(pkg, e.X, depth, seen)
	}
	return out
}

func isConcreteStructType(t types.Type) bool {
	if t == nil {
		return false
	}
	t = deref(types.Unalias(t))
	_, ok := t.Underlying().(*types.Struct)
	return ok
}

func isHandlerMiddlewareType(t types.Type) bool {
	if t == nil {
		return false
	}
	sig, ok := types.Unalias(t).Underlying().(*types.Signature)
	if !ok || sig.Params().Len() != 1 || sig.Results().Len() != 1 {
		return false
	}
	return isHTTPHandlerType(sig.Params().At(0).Type()) && isHTTPHandlerType(sig.Results().At(0).Type())
}

type fieldInit struct {
	pkg  *packages.Package
	expr ast.Expr
	// inst is the variable assigned into for x.field = rhs. Nil for
	// composite-literal keys, which are type-wide.
	inst types.Object
	// field is the *types.Var of the struct field, used to resolve by
	// typed identity rather than field name alone.
	field types.Object
}

type fieldInitKey struct {
	obj   types.Object
	field string
}

func fieldInitKeyOf(t types.Type, field string) (fieldInitKey, bool) {
	n := namedOf(t)
	if n == nil || n.Obj() == nil || field == "" {
		return fieldInitKey{}, false
	}
	return fieldInitKey{obj: n.Obj(), field: field}, true
}

func fieldVarKey(field types.Object) (fieldInitKey, bool) {
	v, ok := field.(*types.Var)
	if !ok || v == nil || !v.IsField() || v.Name() == "" {
		return fieldInitKey{}, false
	}
	return fieldInitKey{obj: v, field: v.Name()}, true
}

// resolveFuncFieldInit follows a func(http.Handler) http.Handler struct
// field to the factory that initialized it (composite-lit key or assignment)
// and returns that factory's FuncDecl, not an unwrapped inner handler.
func (p *Program) resolveFuncFieldInit(pkg *packages.Package, sel *ast.SelectorExpr) []resolvedHandler {
	return p.resolveFuncFieldInitAt(pkg, sel, 0, nil)
}

func (p *Program) resolveFuncFieldInitAt(pkg *packages.Package, sel *ast.SelectorExpr, depth int, seen map[fieldInitKey]bool) []resolvedHandler {
	if sel == nil || sel.Sel == nil || depth > maxHandlerDepth {
		return nil
	}
	if !isHandlerMiddlewareType(p.typeOf(pkg, sel)) {
		return nil
	}
	if seen == nil {
		seen = map[fieldInitKey]bool{}
	}
	field := sel.Sel.Name
	var out []resolvedHandler
	seenBody := map[token.Pos]bool{}
	add := func(hs []resolvedHandler) {
		for _, h := range hs {
			if h.body == nil || seenBody[h.body.Pos()] {
				continue
			}
			seenBody[h.body.Pos()] = true
			out = append(out, h)
		}
	}
	markSeen := func(t types.Type) bool {
		fkey, ok := fieldInitKeyOf(t, field)
		if !ok {
			return false
		}
		if seen[fkey] {
			return true
		}
		seen[fkey] = true
		return false
	}
	if inits, ok := p.instanceFieldInits(pkg, sel); ok {
		if t := p.typeOf(pkg, sel.X); markSeen(t) {
			return nil
		}
		for _, init := range inits {
			add(p.resolveMiddlewareFactoryAt(init.pkg, init.expr, depth+1, seen))
		}
		return out
	}
	var typesToScan []types.Type
	if t := p.typeOf(pkg, sel.X); t != nil {
		typesToScan = append(typesToScan, t)
	}
	typesToScan = append(typesToScan, p.concreteRecvTypes(pkg, sel.X, 0)...)
	seenType := map[string]bool{}
	for _, t := range typesToScan {
		if t == nil {
			continue
		}
		u := deref(types.Unalias(t))
		if u == nil {
			continue
		}
		typeKey := u.String()
		if seenType[typeKey] {
			continue
		}
		seenType[typeKey] = true
		if markSeen(t) {
			continue
		}
		for _, init := range p.fieldInitsOf(t, field) {
			add(p.resolveMiddlewareFactoryAt(init.pkg, init.expr, depth+1, seen))
		}
	}
	return out
}

func (p *Program) instanceFieldInits(pkg *packages.Package, sel *ast.SelectorExpr) ([]fieldInit, bool) {
	if sel == nil || sel.Sel == nil {
		return nil, false
	}
	field := sel.Sel.Name
	x := unparen(sel.X)
	if lit := compositeLitOf(x); lit != nil {
		var out []fieldInit
		if v := kvField(lit, field); v != nil {
			out = append(out, fieldInit{pkg: pkg, expr: v})
		}
		return out, true
	}
	if call, ok := x.(*ast.CallExpr); ok {
		return p.constructorReturnedFieldInits(pkg, call, field)
	}
	id, ok := x.(*ast.Ident)
	if !ok {
		return nil, false
	}
	obj := p.objectOf(pkg, id)
	if obj == nil {
		return nil, false
	}
	found := false
	var out []fieldInit
	if inits := p.varInits[obj]; len(inits) > 0 {
		for _, init := range inits {
			if lit := compositeLitOf(init.expr); lit != nil {
				found = true
				if v := kvField(lit, field); v != nil {
					out = append(out, fieldInit{pkg: pkg, expr: v})
				}
			}
			if call, ok := unparen(init.expr).(*ast.CallExpr); ok {
				if cinits, cok := p.constructorReturnedFieldInits(pkg, call, field); cok {
					found = true
					out = append(out, cinits...)
				}
			}
		}
	}
	if t := p.typeOf(pkg, x); t != nil {
		for _, init := range p.fieldInitsOf(t, field) {
			if init.inst == obj {
				found = true
				out = append(out, init)
			}
		}
	}
	if !found {
		return nil, false
	}
	return out, true
}

func kvField(lit *ast.CompositeLit, field string) ast.Expr {
	if lit == nil || field == "" {
		return nil
	}
	for _, elt := range lit.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		id, ok := kv.Key.(*ast.Ident)
		if ok && id.Name == field {
			return kv.Value
		}
	}
	return nil
}

func fieldValueInExpr(expr ast.Expr, field string) ast.Expr {
	return kvField(compositeLitOf(expr), field)
}

func (p *Program) constructorReturnedFieldInits(pkg *packages.Package, call *ast.CallExpr, field string) ([]fieldInit, bool) {
	if call == nil || field == "" {
		return nil, false
	}
	obj := p.objectOf(pkg, call.Fun)
	fn, _ := obj.(*types.Func)
	pkg2, decl := p.findFuncDecl(fn)
	if decl == nil || decl.Body == nil {
		return nil, false
	}
	if pkg2 == nil {
		pkg2 = pkg
	}
	var out []fieldInit
	determined := false
	seenObj := map[types.Object]bool{}
	ast.Inspect(decl.Body, func(n ast.Node) bool {
		if _, ok := n.(*ast.FuncLit); ok {
			return false
		}
		ret, ok := n.(*ast.ReturnStmt)
		if !ok {
			return true
		}
		for _, r := range ret.Results {
			inits, ok := p.fieldInitsFromReturnExpr(pkg2, r, field, seenObj)
			if !ok {
				continue
			}
			determined = true
			out = append(out, inits...)
		}
		return true
	})
	if !determined {
		return nil, false
	}
	return out, true
}

func (p *Program) fieldInitsFromReturnExpr(pkg *packages.Package, expr ast.Expr, field string, seen map[types.Object]bool) ([]fieldInit, bool) {
	if lit := compositeLitOf(expr); lit != nil {
		if v := kvField(lit, field); v != nil {
			return []fieldInit{{pkg: pkg, expr: v}}, true
		}
		return nil, true
	}
	id, ok := unparen(expr).(*ast.Ident)
	if !ok {
		return nil, false
	}
	obj := p.objectOf(pkg, id)
	if obj == nil || seen[obj] {
		return nil, false
	}
	seen[obj] = true
	var out []fieldInit
	determined := false
	if t := obj.Type(); t != nil {
		for _, init := range p.fieldInitsOf(t, field) {
			if init.inst == obj {
				out = append(out, init)
				determined = true
			}
		}
	}
	if !determined {
		for _, rhs := range p.identFieldAssignRHSs(pkg, obj, field) {
			out = append(out, fieldInit{pkg: pkg, expr: rhs, inst: obj})
			determined = true
		}
	}
	// Keep the composite-literal initializer alongside instance-specific
	// assignments (a := &API{mw: bearer}; if cond { a.mw = pass }). Drop it
	// when an assignment overwrites the field on every path that returns
	// (a := &API{mw: bearer}; a.mw = pass; return a). An early return can
	// skip a later assignment, so that overwrite must not drop the
	// initializer.
	if !p.fieldAssignedUnconditionally(pkg, obj, field) {
		for _, init := range p.varInits[obj] {
			if v := fieldValueInExpr(init.expr, field); v != nil {
				out = append(out, fieldInit{pkg: pkg, expr: v})
				determined = true
			}
		}
	}
	return out, determined
}

func (p *Program) identFieldAssignRHSs(pkg *packages.Package, obj types.Object, field string) []ast.Expr {
	if pkg == nil || obj == nil || field == "" {
		return nil
	}
	fn := enclosingFunc(pkg, obj.Pos())
	var body *ast.BlockStmt
	switch n := fn.(type) {
	case *ast.FuncDecl:
		body = n.Body
	case *ast.FuncLit:
		body = n.Body
	}
	if body == nil {
		return nil
	}
	var out []ast.Expr
	ast.Inspect(body, func(n ast.Node) bool {
		if n == nil {
			return false
		}
		if _, ok := n.(*ast.FuncLit); ok {
			return false
		}
		as, ok := n.(*ast.AssignStmt)
		if !ok {
			return true
		}
		for i, lhs := range as.Lhs {
			sel, ok := unparen(lhs).(*ast.SelectorExpr)
			if !ok || sel.Sel == nil || sel.Sel.Name != field {
				continue
			}
			if p.objectOf(pkg, sel.X) != obj {
				continue
			}
			rhs := as.Rhs[0]
			if len(as.Rhs) > 1 && i < len(as.Rhs) {
				rhs = as.Rhs[i]
			}
			if rhs != nil {
				out = append(out, rhs)
			}
		}
		return true
	})
	return out
}

func (p *Program) fieldAssignedUnconditionally(pkg *packages.Package, obj types.Object, field string) bool {
	if pkg == nil || obj == nil || field == "" {
		return false
	}
	fn := enclosingFunc(pkg, obj.Pos())
	var body *ast.BlockStmt
	switch n := fn.(type) {
	case *ast.FuncDecl:
		body = n.Body
	case *ast.FuncLit:
		body = n.Body
	default:
		return false
	}
	if body == nil {
		return false
	}
	got := p.stmtsFieldOverwriteDominates(pkg, body.List, obj, field, false)
	return got.ok && got.assigned
}

type fieldOverwriteDom struct {
	ok       bool
	assigned bool
	unreach  bool
}

func (p *Program) stmtsFieldOverwriteDominates(pkg *packages.Package, stmts []ast.Stmt, obj types.Object, field string, assigned bool) fieldOverwriteDom {
	for _, stmt := range stmts {
		got := p.stmtFieldOverwriteDominates(pkg, stmt, obj, field, assigned)
		if !got.ok {
			return got
		}
		assigned = got.assigned
		if got.unreach {
			return fieldOverwriteDom{ok: true, assigned: true, unreach: true}
		}
	}
	return fieldOverwriteDom{ok: true, assigned: assigned}
}

func (p *Program) stmtFieldOverwriteDominates(pkg *packages.Package, stmt ast.Stmt, obj types.Object, field string, assigned bool) fieldOverwriteDom {
	if stmt == nil {
		return fieldOverwriteDom{ok: true, assigned: assigned}
	}
	switch s := stmt.(type) {
	case *ast.AssignStmt:
		if p.assignStmtReplacesObject(pkg, s, obj) {
			assigned = false
		}
		if p.assignStmtWritesField(pkg, s, obj, field) {
			assigned = true
		}
		return fieldOverwriteDom{ok: true, assigned: assigned}
	case *ast.ReturnStmt:
		if !p.returnIncludesObject(pkg, s, obj) {
			return fieldOverwriteDom{ok: true, assigned: assigned, unreach: true}
		}
		if !assigned {
			return fieldOverwriteDom{ok: false}
		}
		return fieldOverwriteDom{ok: true, assigned: true, unreach: true}
	case *ast.BlockStmt:
		return p.stmtsFieldOverwriteDominates(pkg, s.List, obj, field, assigned)
	case *ast.LabeledStmt:
		return p.stmtFieldOverwriteDominates(pkg, s.Stmt, obj, field, assigned)
	case *ast.IfStmt:
		thenDom := p.stmtsFieldOverwriteDominates(pkg, s.Body.List, obj, field, assigned)
		if !thenDom.ok {
			return thenDom
		}
		elseDom := fieldOverwriteDom{ok: true, assigned: assigned}
		if s.Else != nil {
			elseDom = p.stmtFieldOverwriteDominates(pkg, s.Else, obj, field, assigned)
			if !elseDom.ok {
				return elseDom
			}
		}
		if thenDom.unreach && elseDom.unreach {
			return fieldOverwriteDom{ok: true, assigned: true, unreach: true}
		}
		switch {
		case thenDom.unreach:
			assigned = elseDom.assigned
		case elseDom.unreach:
			assigned = thenDom.assigned
		default:
			assigned = thenDom.assigned && elseDom.assigned
		}
		return fieldOverwriteDom{ok: true, assigned: assigned}
	case *ast.SwitchStmt:
		return p.switchFieldOverwriteDominates(pkg, s, obj, field, assigned)
	case *ast.TypeSwitchStmt:
		return p.typeSwitchFieldOverwriteDominates(pkg, s, obj, field, assigned)
	case *ast.ForStmt:
		if s.Init != nil {
			initDom := p.stmtFieldOverwriteDominates(pkg, s.Init, obj, field, assigned)
			if !initDom.ok {
				return initDom
			}
			assigned = initDom.assigned
		}
		bodyDom := p.stmtsFieldOverwriteDominates(pkg, s.Body.List, obj, field, assigned)
		if !bodyDom.ok {
			return bodyDom
		}
		return fieldOverwriteDom{ok: true, assigned: assigned}
	case *ast.RangeStmt:
		bodyDom := p.stmtsFieldOverwriteDominates(pkg, s.Body.List, obj, field, assigned)
		if !bodyDom.ok {
			return bodyDom
		}
		return fieldOverwriteDom{ok: true, assigned: assigned}
	case *ast.SelectStmt:
		return p.selectFieldOverwriteDominates(pkg, s, obj, field, assigned)
	case *ast.BranchStmt:
		if s.Tok == token.GOTO {
			return fieldOverwriteDom{ok: false}
		}
		return fieldOverwriteDom{ok: true, assigned: assigned}
	default:
		return fieldOverwriteDom{ok: true, assigned: assigned}
	}
}

func (p *Program) selectFieldOverwriteDominates(pkg *packages.Package, s *ast.SelectStmt, obj types.Object, field string, assigned bool) fieldOverwriteDom {
	if s == nil || s.Body == nil {
		return fieldOverwriteDom{ok: true, assigned: assigned}
	}
	for _, stmt := range s.Body.List {
		cc, ok := stmt.(*ast.CommClause)
		if !ok {
			continue
		}
		got := p.stmtsFieldOverwriteDominates(pkg, cc.Body, obj, field, assigned)
		if !got.ok {
			return got
		}
	}
	return fieldOverwriteDom{ok: true, assigned: assigned}
}

func (p *Program) switchFieldOverwriteDominates(pkg *packages.Package, s *ast.SwitchStmt, obj types.Object, field string, assigned bool) fieldOverwriteDom {
	if s == nil {
		return fieldOverwriteDom{ok: true, assigned: assigned}
	}
	if s.Init != nil {
		initDom := p.stmtFieldOverwriteDominates(pkg, s.Init, obj, field, assigned)
		if !initDom.ok {
			return initDom
		}
		assigned = initDom.assigned
	}
	if s.Body == nil {
		return fieldOverwriteDom{ok: true, assigned: assigned}
	}
	for _, stmt := range s.Body.List {
		cc, ok := stmt.(*ast.CaseClause)
		if !ok {
			continue
		}
		got := p.stmtsFieldOverwriteDominates(pkg, cc.Body, obj, field, assigned)
		if !got.ok {
			return got
		}
	}
	return fieldOverwriteDom{ok: true, assigned: assigned}
}

func (p *Program) typeSwitchFieldOverwriteDominates(pkg *packages.Package, s *ast.TypeSwitchStmt, obj types.Object, field string, assigned bool) fieldOverwriteDom {
	if s == nil {
		return fieldOverwriteDom{ok: true, assigned: assigned}
	}
	if s.Init != nil {
		initDom := p.stmtFieldOverwriteDominates(pkg, s.Init, obj, field, assigned)
		if !initDom.ok {
			return initDom
		}
		assigned = initDom.assigned
	}
	if s.Body == nil {
		return fieldOverwriteDom{ok: true, assigned: assigned}
	}
	for _, stmt := range s.Body.List {
		cc, ok := stmt.(*ast.CaseClause)
		if !ok {
			continue
		}
		got := p.stmtsFieldOverwriteDominates(pkg, cc.Body, obj, field, assigned)
		if !got.ok {
			return got
		}
	}
	return fieldOverwriteDom{ok: true, assigned: assigned}
}

func (p *Program) returnIncludesObject(pkg *packages.Package, ret *ast.ReturnStmt, obj types.Object) bool {
	if ret == nil || obj == nil {
		return false
	}
	if len(ret.Results) == 0 {
		return true
	}
	aliases := p.localInstanceAliases(pkg, obj)
	for _, r := range ret.Results {
		if p.exprRefersToObject(pkg, r, obj) {
			return true
		}
		for alias := range aliases {
			if alias == obj {
				continue
			}
			if p.exprIsObjectIdent(pkg, r, alias) {
				return true
			}
		}
	}
	return false
}

func (p *Program) exprIsObjectIdent(pkg *packages.Package, expr ast.Expr, obj types.Object) bool {
	if expr == nil || obj == nil {
		return false
	}
	id, ok := unparen(expr).(*ast.Ident)
	if !ok {
		return false
	}
	return p.objectOf(pkg, id) == obj
}

// localInstanceAliases returns obj plus locals uniquely initialized from it
// (b := a). Reassigned variables are excluded so unrelated returns stay
// unrelated.
func (p *Program) localInstanceAliases(pkg *packages.Package, obj types.Object) map[types.Object]bool {
	aliases := map[types.Object]bool{}
	if obj != nil {
		aliases[obj] = true
	}
	if pkg == nil || obj == nil {
		return aliases
	}
	fn := enclosingFunc(pkg, obj.Pos())
	body := funcBodyOf(fn)
	if body == nil {
		return aliases
	}
	ast.Inspect(body, func(n ast.Node) bool {
		as, ok := n.(*ast.AssignStmt)
		if !ok {
			return true
		}
		for i, lhs := range as.Lhs {
			id, ok := unparen(lhs).(*ast.Ident)
			if !ok || id.Name == "_" {
				continue
			}
			lhsObj := p.objectOf(pkg, id)
			if lhsObj == nil || lhsObj == obj || aliases[lhsObj] {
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
			if !p.exprIsObjectIdent(pkg, rhs, obj) {
				continue
			}
			if p.uniqueLocalInitExpr(lhsObj) == nil {
				continue
			}
			aliases[lhsObj] = true
		}
		return true
	})
	return aliases
}

func (p *Program) assignStmtReplacesObject(pkg *packages.Package, s *ast.AssignStmt, obj types.Object) bool {
	if s == nil || obj == nil {
		return false
	}
	for _, lhs := range s.Lhs {
		id, ok := unparen(lhs).(*ast.Ident)
		if !ok {
			continue
		}
		if p.objectOf(pkg, id) == obj {
			return true
		}
	}
	return false
}

func (p *Program) assignStmtWritesField(pkg *packages.Package, s *ast.AssignStmt, obj types.Object, field string) bool {
	if s == nil || obj == nil || field == "" {
		return false
	}
	for _, lhs := range s.Lhs {
		sel, ok := unparen(lhs).(*ast.SelectorExpr)
		if !ok || sel.Sel == nil || sel.Sel.Name != field {
			continue
		}
		id, ok := unparen(sel.X).(*ast.Ident)
		if !ok {
			continue
		}
		if p.objectOf(pkg, id) == obj {
			return true
		}
	}
	return false
}

func (p *Program) fieldInitsOf(t types.Type, field string) []fieldInit {
	key, ok := fieldInitKeyOf(t, field)
	if !ok {
		return nil
	}
	p.ensureFieldInits()
	return p.fieldInits[key]
}

func (p *Program) fieldInitsOfVar(field types.Object) []fieldInit {
	key, ok := fieldVarKey(field)
	if !ok {
		return nil
	}
	p.ensureFieldInits()
	return p.fieldInits[key]
}

func (p *Program) addFieldInit(t types.Type, fieldName string, field types.Object, init fieldInit) {
	p.addNamedTypeFieldInit(t, fieldName, field, init)
	p.addFieldInitByVar(field, init)
}

func (p *Program) addNamedTypeFieldInit(t types.Type, fieldName string, field types.Object, init fieldInit) {
	init.field = field
	key, ok := fieldInitKeyOf(t, fieldName)
	if !ok {
		return
	}
	p.fieldInits[key] = append(p.fieldInits[key], init)
}

func (p *Program) addFieldInitByVar(field types.Object, init fieldInit) {
	init.field = field
	key, ok := fieldVarKey(field)
	if !ok {
		return
	}
	p.fieldInits[key] = append(p.fieldInits[key], init)
}

func (p *Program) selectorFieldVar(pkg *packages.Package, expr ast.Expr) *types.Var {
	sel, ok := unparen(expr).(*ast.SelectorExpr)
	if !ok || pkg == nil || pkg.TypesInfo == nil || sel == nil || sel.Sel == nil {
		return nil
	}
	if seln, ok := pkg.TypesInfo.Selections[sel]; ok && seln.Kind() == types.FieldVal {
		if f, ok := seln.Obj().(*types.Var); ok {
			return f
		}
	}
	obj := pkg.TypesInfo.ObjectOf(sel.Sel)
	f, _ := obj.(*types.Var)
	if f == nil || !f.IsField() {
		return nil
	}
	return f
}

func (p *Program) markSelectorFieldUnknown(pkg *packages.Package, expr ast.Expr) {
	field := p.selectorFieldVar(pkg, expr)
	if field == nil || !isSignatureType(field.Type()) {
		return
	}
	p.addFieldInitByVar(field, fieldInit{field: field})
}

func (p *Program) markWholeStructReplaceUnknown(pkg *packages.Package, lhs ast.Expr) {
	if pkg == nil || lhs == nil {
		return
	}
	lhs = unparen(lhs)
	var t types.Type
	if star, ok := lhs.(*ast.StarExpr); ok {
		t = p.typeOf(pkg, star)
	} else {
		t = p.typeOf(pkg, lhs)
	}
	if t == nil {
		return
	}
	if _, isPtr := types.Unalias(t).(*types.Pointer); isPtr {
		return
	}
	st := structOf(t)
	if st == nil {
		return
	}
	for i := 0; i < st.NumFields(); i++ {
		f := st.Field(i)
		if f == nil || !isSignatureType(f.Type()) {
			continue
		}
		p.addFieldInitByVar(f, fieldInit{field: f})
	}
}

func (p *Program) addPositionalStructFieldInits(pkg *packages.Package, t types.Type, lit *ast.CompositeLit) {
	st := structOf(t)
	if st == nil || lit == nil {
		return
	}
	n := st.NumFields()
	for i, elt := range lit.Elts {
		if i >= n {
			return
		}
		field := st.Field(i)
		if field == nil || !isSignatureType(field.Type()) {
			continue
		}
		p.addFieldInitByVar(field, fieldInit{pkg: pkg, expr: elt, field: field})
	}
}

func (p *Program) ensureFieldInits() {
	if p.fieldInits != nil {
		return
	}
	p.fieldInits = map[fieldInitKey][]fieldInit{}
	for _, pkg := range p.pkgs {
		if pkg == nil || pkg.TypesInfo == nil {
			continue
		}
		for _, file := range pkg.Syntax {
			ast.Inspect(file, func(n ast.Node) bool {
				if lit, ok := n.(*ast.CompositeLit); ok {
					t := p.typeOf(pkg, lit)
					keyed := false
					for _, elt := range lit.Elts {
						kv, ok := elt.(*ast.KeyValueExpr)
						if !ok {
							continue
						}
						keyed = true
						ident, ok := kv.Key.(*ast.Ident)
						if !ok {
							continue
						}
						p.addFieldInit(t, ident.Name, pkg.TypesInfo.ObjectOf(ident), fieldInit{pkg: pkg, expr: kv.Value})
					}
					if !keyed {
						p.addPositionalStructFieldInits(pkg, t, lit)
					}
					return true
				}
				if as, ok := n.(*ast.AssignStmt); ok {
					tuple := len(as.Lhs) > 1 && len(as.Rhs) == 1
					for i, lhs := range as.Lhs {
						sel, ok := unparen(lhs).(*ast.SelectorExpr)
						if !ok || sel.Sel == nil {
							if tuple {
								p.markSelectorFieldUnknown(pkg, lhs)
							}
							continue
						}
						rhs := as.Rhs[0]
						if len(as.Rhs) > 1 && i < len(as.Rhs) {
							rhs = as.Rhs[i]
						}
						var inst types.Object
						if id, ok := unparen(sel.X).(*ast.Ident); ok {
							inst = p.objectOf(pkg, id)
						}
						t := p.typeOf(pkg, sel.X)
						field := pkg.TypesInfo.ObjectOf(sel.Sel)
						init := fieldInit{pkg: pkg, expr: rhs, inst: inst}
						if tuple {
							p.addNamedTypeFieldInit(t, sel.Sel.Name, field, init)
							p.markSelectorFieldUnknown(pkg, lhs)
							continue
						}
						p.addFieldInit(t, sel.Sel.Name, field, init)
					}
					if as.Tok == token.ASSIGN {
						for _, lhs := range as.Lhs {
							p.markWholeStructReplaceUnknown(pkg, lhs)
						}
					}
					return true
				}
				if rng, ok := n.(*ast.RangeStmt); ok {
					p.markSelectorFieldUnknown(pkg, rng.Key)
					p.markSelectorFieldUnknown(pkg, rng.Value)
					return true
				}
				if un, ok := n.(*ast.UnaryExpr); ok && un.Op == token.AND {
					p.markSelectorFieldUnknown(pkg, un.X)
				}
				return true
			})
		}
	}
}

// resolveMiddlewareFactory returns the factory FuncDecl for a
// func(http.Handler) http.Handler expression. Returned inner handlers are
// not unwrapped so constructor callbacks (WithErrorHandler) stay visible.
func (p *Program) resolveMiddlewareFactory(pkg *packages.Package, expr ast.Expr) []resolvedHandler {
	return p.resolveMiddlewareFactoryAt(pkg, expr, 0, nil)
}

func (p *Program) resolveMiddlewareFactoryAt(pkg *packages.Package, expr ast.Expr, depth int, seen map[fieldInitKey]bool) []resolvedHandler {
	if expr == nil || depth > maxHandlerDepth {
		return nil
	}
	if seen == nil {
		seen = map[fieldInitKey]bool{}
	}
	expr = unparen(expr)
	if ident, ok := expr.(*ast.Ident); ok {
		obj := p.objectOf(pkg, ident)
		if fn, ok := obj.(*types.Func); ok {
			if pkg2, decl := p.findFuncDecl(fn); decl != nil && decl.Body != nil {
				return []resolvedHandler{{
					pkg:  pkg2,
					file: p.fileContaining(pkg2, decl.Pos()),
					body: decl.Body,
					fn:   decl,
					name: decl.Name.Name,
				}}
			}
		}
		for _, init := range p.varInits[obj] {
			if hs := p.resolveMiddlewareFactoryAt(pkg, init.expr, depth+1, seen); len(hs) > 0 {
				return hs
			}
		}
		return nil
	}
	if sel, ok := expr.(*ast.SelectorExpr); ok {
		if hs := p.resolveFuncFieldInitAt(pkg, sel, depth+1, seen); len(hs) > 0 {
			return hs
		}
		obj := p.objectOf(pkg, sel)
		if fn, ok := obj.(*types.Func); ok {
			if pkg2, decl := p.findFuncDecl(fn); decl != nil && decl.Body != nil {
				return []resolvedHandler{{
					pkg:  pkg2,
					file: p.fileContaining(pkg2, decl.Pos()),
					body: decl.Body,
					fn:   decl,
					name: decl.Name.Name,
				}}
			}
		}
	}
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return nil
	}
	obj := p.objectOf(pkg, call.Fun)
	if fn, ok := obj.(*types.Func); ok {
		if pkg2, decl := p.findFuncDecl(fn); decl != nil && decl.Body != nil {
			return []resolvedHandler{{
				pkg:  pkg2,
				file: p.fileContaining(pkg2, decl.Pos()),
				body: decl.Body,
				fn:   decl,
				name: decl.Name.Name,
			}}
		}
	}
	if sel, ok := unparen(call.Fun).(*ast.SelectorExpr); ok {
		return p.resolveFuncFieldInitAt(pkg, sel, depth+1, seen)
	}
	return nil
}

func (p *Program) middlewareRecvTargets(pkg *packages.Package, recv ast.Expr, depth int) []resolvedHandler {
	if recv == nil || depth > maxHandlerDepth {
		return nil
	}
	recv = unparen(recv)
	if id, ok := recv.(*ast.Ident); ok {
		obj := p.objectOf(pkg, id)
		if init := p.uniqueLocalInitExpr(obj); init != nil && init != recv {
			return p.middlewareRecvTargets(pkg, init, depth+1)
		}
		return nil
	}
	call, ok := recv.(*ast.CallExpr)
	if !ok {
		if sel, ok := recv.(*ast.SelectorExpr); ok {
			return p.resolveFuncFieldInitAt(pkg, sel, depth, nil)
		}
		return nil
	}
	sc := p.resolveCall(pkg, call)
	if p.isNetHTTPHandlerFuncConversion(pkg, call) && len(sc.Args) >= 1 {
		return p.resolveHandler(pkg, sc.Args[0], depth+1)
	}
	fun := unparen(call.Fun)
	var out []resolvedHandler
	if sel, ok := fun.(*ast.SelectorExpr); ok {
		out = p.resolveFuncFieldInitAt(pkg, sel, depth, nil)
	}
	if len(out) == 0 {
		out = p.resolveMiddlewareFactoryAt(pkg, fun, depth, nil)
	}
	// ServeHTTP on a factory call executes the returned wrapper and any
	// handler arguments the callee actually invokes (or a typed conversion
	// / known wrapper).
	out = append(out, p.constructorReturnedHandlers(pkg, call, depth+1)...)
	for i, a := range call.Args {
		if !p.shouldFollowHandlerArg(pkg, call, i) {
			continue
		}
		out = append(out, p.resolveHandler(pkg, a, depth+1)...)
	}
	return out
}

func (p *Program) constructorReturnedHandlers(pkg *packages.Package, call *ast.CallExpr, depth int) []resolvedHandler {
	bodyPkg, body, _, fn := p.constructorCallBody(pkg, call)
	if body == nil {
		return nil
	}
	var out []resolvedHandler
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
		out = append(out, p.resolveFactoryReturn(bodyPkg, ret, depth, -1)...)
		return true
	})
	if len(out) == 0 {
		unwrapped := requestPathBlock(body)
		if unwrapped != nil && unwrapped != body {
			name := "funcLit"
			if decl, ok := fn.(*ast.FuncDecl); ok && decl.Name != nil {
				name = decl.Name.Name
			}
			out = append(out, resolvedHandler{
				pkg:  bodyPkg,
				file: p.fileContaining(bodyPkg, unwrapped.Pos()),
				body: unwrapped,
				fn:   fn,
				name: name,
			})
		}
	}
	return out
}
