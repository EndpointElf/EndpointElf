package extract

import (
	"go/ast"
	"go/token"
	"go/types"

	"golang.org/x/tools/go/packages"
)

func unaliasType(t types.Type) types.Type {
	if t == nil {
		return nil
	}
	return types.Unalias(t)
}

func isURLValuesType(t types.Type) bool {
	return isNamed(unaliasType(t), pkgNetURL, "Values")
}

func isMapStringStringSlice(t types.Type) bool {
	t = unaliasType(t)
	m, ok := t.(*types.Map)
	if !ok {
		return false
	}
	if !types.Identical(m.Key(), types.Typ[types.String]) {
		return false
	}
	sl, ok := m.Elem().(*types.Slice)
	return ok && types.Identical(sl.Elem(), types.Typ[types.String])
}

func underlyingStruct(t types.Type) (*types.Struct, bool) {
	t = deref(unaliasType(t))
	if t == nil {
		return nil, false
	}
	st, ok := t.Underlying().(*types.Struct)
	return st, ok
}

func structEmbedsURLValues(st *types.Struct) bool {
	if st == nil {
		return false
	}
	for i := 0; i < st.NumFields(); i++ {
		f := st.Field(i)
		if f == nil || !f.Embedded() {
			continue
		}
		if isURLValuesType(deref(unaliasType(f.Type()))) {
			return true
		}
	}
	return false
}

// isQueryWrapperType reports whether t is a user wrapper around query values:
// a struct embedding url.Values or *url.Values, or a defined type whose
// declaration is url.Values or map[string][]string. http.Header is excluded.
func isQueryWrapperType(t types.Type) bool {
	return queryWrapperType(nil, t)
}

func (p *Program) isQueryWrapperType(t types.Type) bool {
	return queryWrapperType(p, t)
}

func queryWrapperType(p *Program, t types.Type) bool {
	t = deref(unaliasType(t))
	if t == nil || isURLValuesType(t) {
		return false
	}
	if st, ok := underlyingStruct(t); ok && structEmbedsURLValues(st) {
		return true
	}
	if p != nil {
		return p.namedDefinedAsURLValues(t)
	}
	return namedQueryMapType(t)
}

func (p *Program) isQueryValueHolderType(t types.Type) bool {
	if t == nil {
		return false
	}
	t = deref(unaliasType(t))
	if isURLValuesType(t) || isMapStringStringSlice(t) {
		return true
	}
	if namedQueryMapType(t) {
		return true
	}
	return p.isQueryWrapperType(t)
}

// namedQueryMapType reports whether t is a defined type (other than
// net/http.Header) whose underlying type is url.Values or map[string][]string.
func namedQueryMapType(t types.Type) bool {
	named := namedOf(t)
	if named == nil || isURLValuesType(named) || isNamed(named, pkgNetHTTP, "Header") {
		return false
	}
	return isURLValuesType(named.Underlying()) || isMapStringStringSlice(named.Underlying())
}

func (p *Program) namedDefinedAsURLValues(t types.Type) bool {
	named := namedOf(t)
	if named == nil || isURLValuesType(named) {
		return false
	}
	if isNamed(named, pkgNetHTTP, "Header") {
		return false
	}
	ts, pkg := p.typeSpecOf(named)
	if ts != nil {
		if p.isURLValuesTypeExpr(pkg, ts.Type) || isMapStringStringSliceExpr(ts.Type) {
			return true
		}
	}
	return namedQueryMapType(named)
}

func (p *Program) typeSpecOf(named *types.Named) (*ast.TypeSpec, *packages.Package) {
	if named == nil || named.Obj() == nil {
		return nil, nil
	}
	obj := named.Obj()
	pkg := p.pkgOf(obj)
	if pkg == nil || pkg.TypesInfo == nil {
		return nil, nil
	}
	for _, file := range pkg.Syntax {
		for _, decl := range file.Decls {
			gd, ok := decl.(*ast.GenDecl)
			if !ok || gd.Tok != token.TYPE {
				continue
			}
			for _, spec := range gd.Specs {
				ts, ok := spec.(*ast.TypeSpec)
				if !ok || ts.Name == nil {
					continue
				}
				if pkg.TypesInfo.Defs[ts.Name] == obj {
					return ts, pkg
				}
			}
		}
	}
	return nil, nil
}

func (p *Program) isURLValuesTypeExpr(pkg *packages.Package, expr ast.Expr) bool {
	expr = unparen(expr)
	if star, ok := expr.(*ast.StarExpr); ok {
		expr = unparen(star.X)
	}
	switch e := expr.(type) {
	case *ast.SelectorExpr:
		return e.Sel.Name == "Values" && p.isPkgName(pkg, e.X, pkgNetURL)
	case *ast.Ident:
		if e.Name != "Values" {
			return false
		}
		return pkg != nil && pkg.PkgPath == pkgNetURL
	}
	return false
}

func isMapStringStringSliceExpr(expr ast.Expr) bool {
	expr = unparen(expr)
	mt, ok := expr.(*ast.MapType)
	if !ok {
		return false
	}
	key, ok := unparen(mt.Key).(*ast.Ident)
	if !ok || key.Name != "string" {
		return false
	}
	sl, ok := unparen(mt.Value).(*ast.ArrayType)
	if !ok || sl.Len != nil {
		return false
	}
	elt, ok := unparen(sl.Elt).(*ast.Ident)
	return ok && elt.Name == "string"
}

func callReturnsQueryWrapper(p *Program, t types.Type) bool {
	if t == nil {
		return false
	}
	if tuple, ok := t.(*types.Tuple); ok {
		for i := 0; i < tuple.Len(); i++ {
			if p.isQueryWrapperType(tuple.At(i).Type()) {
				return true
			}
		}
		return false
	}
	return p.isQueryWrapperType(t)
}

func (in *inspector) isQuerySourceExpr(expr ast.Expr) bool {
	return in.isQueryValues(expr) || in.isTrackedURL(expr) || in.isTrackedRequest(expr)
}

func (in *inspector) isTypeConversion(call *ast.CallExpr) bool {
	if call == nil || in.pkg == nil || in.pkg.TypesInfo == nil {
		return false
	}
	if tv, ok := in.pkg.TypesInfo.Types[call.Fun]; ok && tv.IsType() {
		return true
	}
	_, isType := in.p.objectOf(in.pkg, call.Fun).(*types.TypeName)
	return isType
}

func (in *inspector) isQueryTypeConversion(expr ast.Expr) bool {
	call, ok := unparen(expr).(*ast.CallExpr)
	if !ok || len(call.Args) != 1 || !in.isTypeConversion(call) {
		return false
	}
	t := in.p.typeOf(in.pkg, call)
	if !in.p.isQueryValueHolderType(t) {
		return false
	}
	return in.isQueryValues(call.Args[0])
}

func (in *inspector) isQueryWrapperLit(expr ast.Expr) bool {
	expr = unparen(expr)
	if unary, ok := expr.(*ast.UnaryExpr); ok && unary.Op == token.AND {
		expr = unparen(unary.X)
	}
	lit, ok := expr.(*ast.CompositeLit)
	if !ok {
		return false
	}
	t := in.p.typeOf(in.pkg, lit)
	if t == nil && lit.Type != nil {
		t = in.p.typeOf(in.pkg, lit.Type)
	}
	if !in.p.isQueryWrapperType(t) {
		return false
	}
	for _, elt := range lit.Elts {
		val := elt
		if kv, ok := elt.(*ast.KeyValueExpr); ok {
			val = kv.Value
		}
		if in.isQuerySourceExpr(val) {
			return true
		}
	}
	return false
}

func (in *inspector) isQueryWrapperCtor(expr ast.Expr) bool {
	call, ok := unparen(expr).(*ast.CallExpr)
	if !ok || in.isTypeConversion(call) || in.isRequestQuery(call) {
		return false
	}
	if !callReturnsQueryWrapper(in.p, in.p.typeOf(in.pkg, call)) {
		return false
	}
	sc := in.p.resolveCall(in.pkg, call)
	return in.callPassesTrackedQuerySource(sc)
}

func (in *inspector) isEmbeddedValuesField(sel *ast.SelectorExpr) bool {
	if sel == nil || sel.Sel == nil || sel.Sel.Name != "Values" {
		return false
	}
	return in.p.isQueryWrapperType(in.p.typeOf(in.pkg, sel.X))
}

func (in *inspector) queryArgString(expr ast.Expr) (string, bool) {
	if s, ok := in.p.stringValue(in.pkg, expr); ok {
		return s, true
	}
	ident, ok := unparen(expr).(*ast.Ident)
	if !ok || ident.Name == "_" || in.queryStringArgs == nil || in.pkg == nil || in.pkg.TypesInfo == nil {
		return "", false
	}
	obj := in.pkg.TypesInfo.ObjectOf(ident)
	if obj == nil {
		return "", false
	}
	s, ok := in.queryStringArgs[obj]
	return s, ok
}

func (in *inspector) seedQueryReceiver(child *inspector, h resolvedHandler, call *ast.CallExpr, sc staticCall) {
	recv := funcReceiverObject(h.pkg, h.fn)
	if recv == nil {
		return
	}
	recvExpr := sc.RecvExpr
	if offset := in.methodExprArgOffset(call); offset > 0 && len(sc.Args) > 0 {
		recvExpr = sc.Args[0]
	}
	if recvExpr == nil {
		return
	}
	switch {
	case in.isQueryValues(recvExpr):
		child.queryVars[recv] = true
	case in.isTrackedURL(recvExpr):
		child.urlVars[recv] = true
	case in.isTrackedRequest(recvExpr):
		child.reqVars[recv] = true
	}
}

func (in *inspector) seedQueryStringArgs(child *inspector, h resolvedHandler, call *ast.CallExpr, sc staticCall) {
	// Call-site args are in the caller's package (in.pkg). Callee params are
	// from h.pkg. Bind string constants only when the follow is driven by a
	// query wrapper / url.Values (receiver or argument). A string passed
	// beside r or r.URL that is used as a header or path key must not become
	// a query name. queryArgString is consulted only for query-value reads.
	if !in.queryFollowBindsStrings(call, sc) {
		return
	}
	offset := in.methodExprArgOffset(call)
	objs := funcParamObjects(h.pkg, h.fn)
	mapped := sc.Args
	if offset > 0 && offset <= len(sc.Args) {
		mapped = sc.Args[offset:]
	}
	n := len(objs)
	if len(mapped) < n {
		n = len(mapped)
	}
	for i := 0; i < n; i++ {
		if objs[i] == nil || mapped[i] == nil {
			continue
		}
		s, ok := in.p.stringValue(in.pkg, mapped[i])
		if !ok {
			continue
		}
		if child.queryStringArgs == nil {
			child.queryStringArgs = map[types.Object]string{}
		}
		child.queryStringArgs[objs[i]] = s
	}
}

func (in *inspector) queryFollowBindsStrings(call *ast.CallExpr, sc staticCall) bool {
	recvExpr := sc.RecvExpr
	if offset := in.methodExprArgOffset(call); offset > 0 && len(sc.Args) > 0 {
		recvExpr = sc.Args[0]
	}
	if in.isQueryValues(recvExpr) {
		return true
	}
	for _, arg := range sc.Args {
		if in.isQueryValues(arg) {
			return true
		}
	}
	return false
}

func funcReceiverObject(pkg *packages.Package, fn ast.Node) types.Object {
	if pkg == nil || pkg.TypesInfo == nil || fn == nil {
		return nil
	}
	fd, ok := fn.(*ast.FuncDecl)
	if !ok || fd.Name == nil {
		return nil
	}
	obj := pkg.TypesInfo.Defs[fd.Name]
	f, ok := obj.(*types.Func)
	if !ok {
		return nil
	}
	sig, ok := f.Type().(*types.Signature)
	if !ok || sig.Recv() == nil {
		return nil
	}
	return sig.Recv()
}
