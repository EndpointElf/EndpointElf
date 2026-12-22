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

// destKeepsQueryTrack reports whether an assignment destination can still
// be used to read query values. Concrete holders (url.Values, wrappers)
// qualify; so does an interface that net/url.Values implements.
// http.Header and unrelated concrete types do not.
func (p *Program) destKeepsQueryTrack(t types.Type) bool {
	if p.isQueryValueHolderType(t) {
		return true
	}
	return p.interfaceImplementedByURLValues(t)
}

func (p *Program) interfaceImplementedByURLValues(t types.Type) bool {
	if t == nil {
		return false
	}
	t = unaliasType(t)
	iface, ok := t.Underlying().(*types.Interface)
	if !ok {
		return false
	}
	uv := p.netURLValuesType()
	if uv == nil {
		return false
	}
	return types.Implements(uv, iface)
}

func (p *Program) netURLValuesType() types.Type {
	if p == nil {
		return nil
	}
	for _, pkg := range p.pkgs {
		if t := urlValuesTypeIn(pkg); t != nil {
			return t
		}
		if pkg != nil && pkg.Imports != nil {
			if t := urlValuesTypeIn(pkg.Imports[pkgNetURL]); t != nil {
				return t
			}
		}
		if pkg != nil && pkg.TypesInfo != nil {
			for _, tv := range pkg.TypesInfo.Types {
				t := deref(unaliasType(tv.Type))
				if isURLValuesType(t) {
					return t
				}
			}
		}
	}
	return nil
}

func urlValuesTypeIn(pkg *packages.Package) types.Type {
	if pkg == nil || pkg.Types == nil || pkg.PkgPath != pkgNetURL {
		return nil
	}
	obj := pkg.Types.Scope().Lookup("Values")
	if obj == nil {
		return nil
	}
	return obj.Type()
}

func fieldIsEmbeddedURLValues(f *types.Var) bool {
	if f == nil || !f.Embedded() {
		return false
	}
	return isURLValuesType(deref(unaliasType(f.Type())))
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
	st, ok := underlyingStruct(t)
	if !ok {
		return in.definedQueryMapLitHoldsQuery(lit)
	}
	for i, elt := range lit.Elts {
		var field *types.Var
		var val ast.Expr
		if kv, ok := elt.(*ast.KeyValueExpr); ok {
			val = kv.Value
			field = in.structFieldForLitKey(st, kv.Key)
		} else {
			val = elt
			if i < st.NumFields() {
				field = st.Field(i)
			}
		}
		if !fieldIsEmbeddedURLValues(field) {
			continue
		}
		if in.isQueryValues(val) {
			return true
		}
	}
	return false
}

func (in *inspector) definedQueryMapLitHoldsQuery(lit *ast.CompositeLit) bool {
	if lit == nil {
		return false
	}
	for _, elt := range lit.Elts {
		val := elt
		if kv, ok := elt.(*ast.KeyValueExpr); ok {
			val = kv.Value
		}
		if in.isQueryValues(val) {
			return true
		}
	}
	return false
}

func (in *inspector) structFieldForLitKey(st *types.Struct, key ast.Expr) *types.Var {
	if st == nil || key == nil {
		return nil
	}
	ident, ok := unparen(key).(*ast.Ident)
	if !ok {
		return nil
	}
	if in.pkg != nil && in.pkg.TypesInfo != nil {
		if obj := in.pkg.TypesInfo.ObjectOf(ident); obj != nil {
			if f, ok := obj.(*types.Var); ok {
				return f
			}
		}
	}
	for i := 0; i < st.NumFields(); i++ {
		f := st.Field(i)
		if f != nil && f.Name() == ident.Name {
			return f
		}
	}
	return nil
}

const maxQueryCtorDepth = 4

func (in *inspector) isQueryWrapperCtor(expr ast.Expr) bool {
	if in.ctorDepth >= maxQueryCtorDepth {
		return false
	}
	call, ok := unparen(expr).(*ast.CallExpr)
	if !ok || in.isTypeConversion(call) || in.isRequestQuery(call) {
		return false
	}
	if !callReturnsQueryWrapper(in.p, in.p.typeOf(in.pkg, call)) {
		return false
	}
	sc := in.p.resolveCall(in.pkg, call)
	in.ctorDepth++
	defer func() { in.ctorDepth-- }()
	targets := in.queryCtorTargets(call)
	if len(targets) == 0 {
		// Constructor syntax is unavailable (other-module export data, or a
		// missing body). queryCtorTargets already includes function-literal
		// targets from resolveHandler, so inspectable constructors such as
		// api.NewQueryParams never reach this branch. A tracked argument
		// (r.URL) is not proof the result is request-derived: NewFixedX(r.URL)
		// can ignore u and return constant values.
		return false
	}
	for _, h := range targets {
		if h.body == nil {
			continue
		}
		child := in.newQueryChild(h)
		child.ctorDepth = in.ctorDepth
		in.seedQueryTracking(child, h, call, sc)
		child.applyCtorLocalTracking(h.body)
		if child.ctorReturnsRequestQuery(h) {
			return true
		}
	}
	return false
}

func (in *inspector) queryCtorTargets(call *ast.CallExpr) []resolvedHandler {
	if call == nil {
		return nil
	}
	if obj := in.p.objectOf(in.pkg, call.Fun); obj != nil {
		if fn, ok := obj.(*types.Func); ok {
			pkg, decl := in.p.findFuncDecl(fn)
			if decl == nil || decl.Body == nil {
				pkg, decl = in.p.findQueryCtorDecl(fn)
			}
			if decl != nil && decl.Body != nil {
				return []resolvedHandler{{
					pkg:  pkg,
					file: in.p.fileContaining(pkg, decl.Pos()),
					body: decl.Body,
					fn:   decl,
					name: decl.Name.Name,
				}}
			}
		}
	}
	// Function-literal constructors (and vars holding them) are resolved here
	// even when a named *types.Func has no inspectable body.
	var out []resolvedHandler
	for _, h := range in.p.resolveHandler(in.pkg, call.Fun, in.depth+1) {
		if h.body != nil {
			out = append(out, h)
		}
	}
	return out
}

func (in *inspector) applyCtorLocalTracking(body *ast.BlockStmt) {
	if body == nil {
		return
	}
	ast.Inspect(body, func(n ast.Node) bool {
		if n == nil {
			return false
		}
		if _, ok := n.(*ast.FuncLit); ok {
			return false
		}
		switch s := n.(type) {
		case *ast.AssignStmt:
			in.recordQueryAssign(s)
		case *ast.DeclStmt:
			in.recordCtorDeclTracking(s)
		}
		return true
	})
}

func (in *inspector) recordCtorDeclTracking(s *ast.DeclStmt) {
	if s == nil {
		return
	}
	gd, ok := s.Decl.(*ast.GenDecl)
	if !ok || gd.Tok != token.VAR {
		return
	}
	for _, spec := range gd.Specs {
		vs, ok := spec.(*ast.ValueSpec)
		if !ok {
			continue
		}
		in.recordQueryValueSpec(vs)
	}
}

func (in *inspector) ctorReturnsRequestQuery(h resolvedHandler) bool {
	if h.body == nil {
		return false
	}
	sawWrapper := false
	allQuery := true
	ast.Inspect(h.body, func(n ast.Node) bool {
		if _, ok := n.(*ast.FuncLit); ok {
			return false
		}
		ret, ok := n.(*ast.ReturnStmt)
		if !ok {
			return true
		}
		if len(ret.Results) == 0 {
			if tracked, present := in.namedWrapperResultTracked(h); present {
				sawWrapper = true
				if !tracked {
					allQuery = false
				}
			}
			return true
		}
		expr := in.ctorWrapperReturn(ret)
		if expr == nil || isNilIdent(expr) {
			return true
		}
		sawWrapper = true
		if !in.isQueryValues(expr) {
			allQuery = false
		}
		return true
	})
	return sawWrapper && allQuery
}

func (in *inspector) ctorWrapperReturn(ret *ast.ReturnStmt) ast.Expr {
	if ret == nil {
		return nil
	}
	for _, r := range ret.Results {
		if in.p.isQueryWrapperType(in.p.typeOf(in.pkg, r)) {
			return r
		}
	}
	return nil
}

func (in *inspector) namedWrapperResultTracked(h resolvedHandler) (tracked, present bool) {
	sig := funcSignature(h.pkg, h.fn)
	if sig == nil {
		return false, false
	}
	results := sig.Results()
	for i := 0; i < results.Len(); i++ {
		v := results.At(i)
		if v == nil || v.Name() == "" || v.Name() == "_" {
			continue
		}
		if !in.p.isQueryWrapperType(v.Type()) {
			continue
		}
		present = true
		if in.queryVars != nil && in.queryVars[v] {
			tracked = true
		}
	}
	return tracked, present
}

func isNilIdent(expr ast.Expr) bool {
	ident, ok := unparen(expr).(*ast.Ident)
	return ok && ident.Name == "nil"
}

func funcSignature(pkg *packages.Package, fn ast.Node) *types.Signature {
	if pkg == nil || pkg.TypesInfo == nil || fn == nil {
		return nil
	}
	if fd, ok := fn.(*ast.FuncDecl); ok && fd.Name != nil {
		if obj := pkg.TypesInfo.Defs[fd.Name]; obj != nil {
			if f, ok := obj.(*types.Func); ok {
				sig, _ := f.Type().(*types.Signature)
				return sig
			}
		}
	}
	if lit, ok := fn.(*ast.FuncLit); ok {
		if tv, ok := pkg.TypesInfo.Types[lit]; ok {
			sig, _ := tv.Type.(*types.Signature)
			return sig
		}
	}
	return nil
}

func (in *inspector) isEmbeddedValuesField(sel *ast.SelectorExpr) bool {
	if sel == nil || sel.Sel == nil {
		return false
	}
	if !in.p.isQueryWrapperType(in.p.typeOf(in.pkg, sel.X)) {
		return false
	}
	return fieldIsEmbeddedURLValues(in.selectedStructField(sel))
}

func (in *inspector) selectedStructField(sel *ast.SelectorExpr) *types.Var {
	if sel == nil || sel.Sel == nil || in.pkg == nil || in.pkg.TypesInfo == nil {
		return nil
	}
	if seln, ok := in.pkg.TypesInfo.Selections[sel]; ok && seln.Kind() == types.FieldVal {
		if f, ok := seln.Obj().(*types.Var); ok {
			return f
		}
	}
	if obj := in.pkg.TypesInfo.ObjectOf(sel.Sel); obj != nil {
		if f, ok := obj.(*types.Var); ok {
			return f
		}
	}
	return nil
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
		s, ok := in.queryArgString(mapped[i])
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
