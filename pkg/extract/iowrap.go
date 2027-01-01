package extract

import (
	"go/ast"
	"go/token"
	"go/types"
	"sort"
	"strings"

	"golang.org/x/tools/go/packages"
)

const maxWrapCtorDepth = 4

func (in *inspector) isWrappedLiveWriter(expr ast.Expr) bool {
	return in.wrapFieldMatch(expr, in.writerWrapFields, in.writerWrapVars)
}

func (in *inspector) isWrappedBodyReader(expr ast.Expr) bool {
	return in.wrapFieldMatch(expr, in.readerWrapFields, in.readerWrapVars)
}

func (in *inspector) wrapFieldMatch(expr ast.Expr, fields map[string]bool, vars map[types.Object][]string) bool {
	if expr == nil || len(fields)+len(vars) == 0 {
		return false
	}
	expr = unparen(expr)
	if star, ok := expr.(*ast.StarExpr); ok {
		return in.wrapFieldMatch(star.X, fields, vars)
	}
	sel, ok := expr.(*ast.SelectorExpr)
	if !ok || sel.Sel == nil {
		return false
	}
	name := sel.Sel.Name
	if name == "" {
		return false
	}
	if fields[name] && in.isRecvExpr(sel.X) {
		return true
	}
	return in.wrapVarHasField(sel.X, name, vars)
}

func (in *inspector) wrapVarHasField(expr ast.Expr, field string, vars map[types.Object][]string) bool {
	if vars == nil || field == "" {
		return false
	}
	obj := in.p.objectOf(in.pkg, unparen(expr))
	if obj == nil {
		return false
	}
	for _, f := range vars[obj] {
		if f == field {
			return true
		}
	}
	return false
}

func (in *inspector) isRecvExpr(expr ast.Expr) bool {
	if expr == nil || in.bodyHelperFn == nil {
		return false
	}
	expr = unparen(expr)
	if star, ok := expr.(*ast.StarExpr); ok {
		return in.isRecvExpr(star.X)
	}
	obj := in.p.objectOf(in.pkg, expr)
	if obj == nil {
		return false
	}
	recv := funcReceiverObject(in.pkg, in.bodyHelperFn)
	return recv != nil && obj == recv
}

func (in *inspector) liveWriterWrapFields(expr ast.Expr) []string {
	if fields := in.wrapVarFields(expr, in.writerWrapVars); len(fields) > 0 {
		return fields
	}
	return in.wrapStoredFields(expr, func(e ast.Expr) bool {
		return in.isWriterRecv(e)
	}, 0)
}

func (in *inspector) bodyReaderWrapFields(expr ast.Expr) []string {
	if fields := in.wrapVarFields(expr, in.readerWrapVars); len(fields) > 0 {
		return fields
	}
	return in.wrapStoredFields(expr, func(e ast.Expr) bool {
		return in.isBodyReaderExpr(e) || in.isBodyBytesExpr(e)
	}, 0)
}

func (in *inspector) wrapVarFields(expr ast.Expr, vars map[types.Object][]string) []string {
	if vars == nil {
		return nil
	}
	obj := in.p.objectOf(in.pkg, unparen(expr))
	if obj == nil {
		return nil
	}
	fields := vars[obj]
	if len(fields) == 0 {
		return nil
	}
	return append([]string(nil), fields...)
}

func (in *inspector) wrapStoredFields(expr ast.Expr, pred func(ast.Expr) bool, depth int) []string {
	if expr == nil || pred == nil || depth > maxWrapCtorDepth {
		return nil
	}
	expr = unparen(expr)
	if unary, ok := expr.(*ast.UnaryExpr); ok && unary.Op == token.AND {
		expr = unparen(unary.X)
	}
	if lit, ok := expr.(*ast.CompositeLit); ok {
		return in.litWrapFields(in.pkg, lit, pred)
	}
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return nil
	}
	if in.isBufioWrapCallIn(in.pkg, call) && len(call.Args) > 0 && pred(call.Args[0]) {
		return nil
	}
	return in.wrapCtorStoredFieldsDepth(call, pred, depth)
}

func (in *inspector) wrapCtorStoredFields(call *ast.CallExpr, pred func(ast.Expr) bool) []string {
	return in.wrapCtorStoredFieldsDepth(call, pred, 0)
}

func (in *inspector) wrapCtorStoredFieldsDepth(call *ast.CallExpr, pred func(ast.Expr) bool, depth int) []string {
	if call == nil || pred == nil || depth > maxWrapCtorDepth {
		return nil
	}
	var fields []string
	for _, h := range in.wrapCtorTargets(call) {
		if h.body == nil {
			continue
		}
		got := in.ctorWrapFieldsFromBody(h, call, pred, depth)
		fields = mergeWrapFieldNames(fields, got)
	}
	return fields
}

func (in *inspector) wrapCtorTargets(call *ast.CallExpr) []resolvedHandler {
	if call == nil {
		return nil
	}
	if obj := in.p.objectOf(in.pkg, call.Fun); obj != nil {
		if fn, ok := obj.(*types.Func); ok {
			pkg, decl := in.p.findFuncDecl(fn)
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
	var out []resolvedHandler
	for _, h := range in.p.resolveHandler(in.pkg, call.Fun, in.depth+1) {
		if h.body != nil {
			out = append(out, h)
		}
	}
	return out
}

func (in *inspector) ctorWrapFieldsFromBody(h resolvedHandler, call *ast.CallExpr, pred func(ast.Expr) bool, depth int) []string {
	if h.body == nil || h.pkg == nil || h.pkg.TypesInfo == nil {
		return nil
	}
	st := &wrapCtorState{
		in:    in,
		pkg:   h.pkg,
		wrap:  map[types.Object]bool{},
		alias: map[types.Object]bool{},
		local: map[types.Object][]string{},
		depth: depth,
		pred:  pred,
	}
	st.seedParams(h, call)
	if len(st.wrap) == 0 {
		return nil
	}
	st.walk(h.body)
	return uniqueWrapFields(st.fields)
}

type wrapCtorState struct {
	in     *inspector
	pkg    *packages.Package
	wrap   map[types.Object]bool
	alias  map[types.Object]bool
	local  map[types.Object][]string
	fields []string
	depth  int
	pred   func(ast.Expr) bool
}

func (st *wrapCtorState) seedParams(h resolvedHandler, call *ast.CallExpr) {
	if call == nil {
		return
	}
	args := call.Args
	offset := methodExprArgOffset(st.in.pkg, call)
	if offset > 0 && offset <= len(args) {
		args = args[offset:]
	}
	objs := funcParamObjects(h.pkg, h.fn)
	n := len(objs)
	if len(args) < n {
		n = len(args)
	}
	for i := 0; i < n; i++ {
		obj := objs[i]
		if obj == nil || i >= len(args) {
			continue
		}
		if st.inWrapArg(args[i]) {
			st.wrap[obj] = true
		}
	}
}

func (st *wrapCtorState) inWrapArg(expr ast.Expr) bool {
	if st.pred != nil && st.pred(expr) {
		return true
	}
	return st.holds(expr)
}

func (st *wrapCtorState) holds(expr ast.Expr) bool {
	if expr == nil {
		return false
	}
	expr = unparen(expr)
	if star, ok := expr.(*ast.StarExpr); ok {
		return st.holds(star.X)
	}
	if unary, ok := expr.(*ast.UnaryExpr); ok && unary.Op == token.AND {
		return st.holds(unary.X)
	}
	if ident, ok := expr.(*ast.Ident); ok {
		obj := st.pkg.TypesInfo.ObjectOf(ident)
		return obj != nil && (st.wrap[obj] || st.alias[obj])
	}
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return false
	}
	if st.in.isBufioWrapCallIn(st.pkg, call) && len(call.Args) > 0 {
		return st.holds(call.Args[0])
	}
	if st.in.isTypeConversionIn(st.pkg, call) && len(call.Args) == 1 {
		return st.holds(call.Args[0])
	}
	return false
}

func (st *wrapCtorState) walk(body *ast.BlockStmt) {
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
		if as, ok := n.(*ast.AssignStmt); ok {
			st.noteAssign(as)
			return true
		}
		if vs, ok := n.(*ast.ValueSpec); ok {
			st.noteValueSpec(vs)
			return true
		}
		if ret, ok := n.(*ast.ReturnStmt); ok {
			st.noteReturn(ret)
			return true
		}
		return true
	})
}

func (st *wrapCtorState) noteAssign(as *ast.AssignStmt) {
	if as == nil {
		return
	}
	for i, lhs := range as.Lhs {
		var rhs ast.Expr
		if len(as.Rhs) == 1 {
			rhs = as.Rhs[0]
		} else if i < len(as.Rhs) {
			rhs = as.Rhs[i]
		}
		if rhs == nil {
			continue
		}
		if sel, ok := unparen(lhs).(*ast.SelectorExpr); ok && sel.Sel != nil {
			if st.holds(rhs) || st.storesWrap(rhs) {
				st.recordLocalSel(sel)
			}
			continue
		}
		ident, ok := unparen(lhs).(*ast.Ident)
		if !ok || ident.Name == "_" {
			continue
		}
		obj := st.pkg.TypesInfo.ObjectOf(ident)
		if obj == nil {
			continue
		}
		if st.holds(rhs) {
			st.alias[obj] = true
		}
		if fields := st.fieldsFromExpr(rhs); len(fields) > 0 {
			st.local[obj] = mergeWrapFieldNames(st.local[obj], fields)
		}
	}
}

func (st *wrapCtorState) noteValueSpec(vs *ast.ValueSpec) {
	if vs == nil || len(vs.Values) == 0 {
		return
	}
	for i, name := range vs.Names {
		if name == nil || name.Name == "_" {
			continue
		}
		var rhs ast.Expr
		if len(vs.Values) == 1 {
			rhs = vs.Values[0]
		} else if i < len(vs.Values) {
			rhs = vs.Values[i]
		}
		if rhs == nil {
			continue
		}
		obj := st.pkg.TypesInfo.ObjectOf(name)
		if obj == nil {
			continue
		}
		if st.holds(rhs) {
			st.alias[obj] = true
		}
		if fields := st.fieldsFromExpr(rhs); len(fields) > 0 {
			st.local[obj] = mergeWrapFieldNames(st.local[obj], fields)
		}
	}
}

func (st *wrapCtorState) noteReturn(ret *ast.ReturnStmt) {
	if ret == nil {
		return
	}
	for _, r := range ret.Results {
		st.fields = mergeWrapFieldNames(st.fields, st.fieldsFromExpr(r))
	}
}

func (st *wrapCtorState) recordLocalSel(sel *ast.SelectorExpr) {
	if sel == nil || sel.Sel == nil {
		return
	}
	root := st.pkg.TypesInfo.ObjectOf(unparenIdent(sel.X))
	if root == nil {
		return
	}
	st.local[root] = mergeWrapFieldNames(st.local[root], []string{sel.Sel.Name})
}

func unparenIdent(expr ast.Expr) *ast.Ident {
	expr = unparen(expr)
	if star, ok := expr.(*ast.StarExpr); ok {
		expr = unparen(star.X)
	}
	id, _ := expr.(*ast.Ident)
	return id
}

func (st *wrapCtorState) fieldsFromExpr(expr ast.Expr) []string {
	if expr == nil {
		return nil
	}
	expr = unparen(expr)
	if unary, ok := expr.(*ast.UnaryExpr); ok && unary.Op == token.AND {
		expr = unparen(unary.X)
	}
	if ident, ok := expr.(*ast.Ident); ok {
		obj := st.pkg.TypesInfo.ObjectOf(ident)
		if obj == nil {
			return nil
		}
		if fields := st.local[obj]; len(fields) > 0 {
			return append([]string(nil), fields...)
		}
		return nil
	}
	if lit, ok := expr.(*ast.CompositeLit); ok {
		return st.litFields(lit)
	}
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return nil
	}
	if st.in.isTypeConversionIn(st.pkg, call) && len(call.Args) == 1 {
		return st.fieldsFromExpr(call.Args[0])
	}
	nestedPred := func(e ast.Expr) bool {
		return st.holds(e) || (st.pred != nil && st.pred(e))
	}
	return st.in.wrapCtorStoredFieldsDepth(call, nestedPred, st.depth+1)
}

func (st *wrapCtorState) litFields(lit *ast.CompositeLit) []string {
	return st.in.litWrapFieldsAt(st.pkg, lit, func(e ast.Expr) bool {
		return st.holds(e) || st.storesWrap(e)
	})
}

func (st *wrapCtorState) storesWrap(expr ast.Expr) bool {
	if st.holds(expr) {
		return true
	}
	expr = unparen(expr)
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return false
	}
	if st.in.isBufioWrapCallIn(st.pkg, call) && len(call.Args) > 0 {
		return st.holds(call.Args[0]) || (st.pred != nil && st.pred(call.Args[0]))
	}
	return false
}

func (in *inspector) litWrapFields(pkg *packages.Package, lit *ast.CompositeLit, pred func(ast.Expr) bool) []string {
	return in.litWrapFieldsAt(pkg, lit, pred)
}

func (in *inspector) litWrapFieldsAt(pkg *packages.Package, lit *ast.CompositeLit, pred func(ast.Expr) bool) []string {
	if lit == nil || pred == nil || pkg == nil {
		return nil
	}
	t := in.p.typeOf(pkg, lit)
	if t == nil && lit.Type != nil {
		t = in.p.typeOf(pkg, lit.Type)
	}
	st, ok := underlyingStruct(t)
	if !ok {
		return nil
	}
	var fields []string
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
		if field == nil || val == nil || !pred(val) && !in.storesWrapPred(pkg, val, pred) {
			continue
		}
		if name := field.Name(); name != "" {
			fields = append(fields, name)
		}
	}
	return uniqueWrapFields(fields)
}

func (in *inspector) storesWrapPred(pkg *packages.Package, expr ast.Expr, pred func(ast.Expr) bool) bool {
	if pred != nil && pred(expr) {
		return true
	}
	expr = unparen(expr)
	call, ok := expr.(*ast.CallExpr)
	if !ok || len(call.Args) == 0 {
		return false
	}
	if in.isTypeConversionIn(pkg, call) {
		return pred != nil && pred(call.Args[0])
	}
	return in.isBufioWrapCallIn(pkg, call) && pred != nil && pred(call.Args[0])
}

func (in *inspector) isBufioWrapCall(call *ast.CallExpr) bool {
	return in.isBufioWrapCallIn(in.pkg, call)
}

func (in *inspector) isBufioWrapCallIn(pkg *packages.Package, call *ast.CallExpr) bool {
	if call == nil || pkg == nil {
		return false
	}
	sc := in.p.resolveCall(pkg, call)
	switch sc.Name {
	case "NewWriter", "NewReader", "NewScanner", "NewReadWriter":
		if sc.PkgPath == pkgBufio || sc.PkgPath == "" {
			return true
		}
		if sel, ok := unparen(call.Fun).(*ast.SelectorExpr); ok {
			return in.p.isPkgName(pkg, sel.X, pkgBufio)
		}
	}
	return false
}

func (in *inspector) isTypeConversionIn(pkg *packages.Package, call *ast.CallExpr) bool {
	if call == nil || pkg == nil || pkg.TypesInfo == nil {
		return false
	}
	if tv, ok := pkg.TypesInfo.Types[call.Fun]; ok && tv.IsType() {
		return true
	}
	_, isType := in.p.objectOf(pkg, call.Fun).(*types.TypeName)
	return isType
}

func (in *inspector) seedIOWrapForCallee(h *resolvedHandler, call *ast.CallExpr, sc staticCall) {
	if h == nil {
		return
	}
	recv := sc.RecvExpr
	if offset := in.methodExprArgOffset(call); offset > 0 && len(sc.Args) > 0 {
		recv = sc.Args[0]
	}
	if recv == nil {
		return
	}
	if fields := in.liveWriterWrapFields(recv); len(fields) > 0 {
		h.writerWrapFields = fields
		h.inheritedContentType = in.headerContentType()
	} else if in.isRecvExpr(recv) && len(in.writerWrapFields) > 0 {
		h.writerWrapFields = fieldNameList(in.writerWrapFields)
		h.inheritedContentType = in.headerContentType()
	}
	if fields := in.bodyReaderWrapFields(recv); len(fields) > 0 {
		h.readerWrapFields = fields
	} else if in.isRecvExpr(recv) && len(in.readerWrapFields) > 0 {
		h.readerWrapFields = fieldNameList(in.readerWrapFields)
	}
}

func (in *inspector) applyIOWrap(h resolvedHandler) {
	in.writerWrapFields = fieldNameSet(h.writerWrapFields)
	in.readerWrapFields = fieldNameSet(h.readerWrapFields)
	if h.inheritedContentType != "" {
		in.addHeader("Content-Type", h.inheritedContentType)
	}
}

func (in *inspector) recordWrapAssign(stmt *ast.AssignStmt) {
	if stmt == nil || len(stmt.Lhs) == 0 || len(stmt.Rhs) == 0 {
		return
	}
	if len(stmt.Rhs) == 1 {
		in.bindWrapLHS(stmt.Lhs, stmt.Rhs[0])
		return
	}
	n := len(stmt.Lhs)
	if len(stmt.Rhs) < n {
		n = len(stmt.Rhs)
	}
	for i := 0; i < n; i++ {
		in.bindWrapLHS([]ast.Expr{stmt.Lhs[i]}, stmt.Rhs[i])
	}
}

func (in *inspector) recordWrapValueSpec(vs *ast.ValueSpec) {
	if vs == nil || len(vs.Values) == 0 {
		return
	}
	lhs := make([]ast.Expr, len(vs.Names))
	for i, n := range vs.Names {
		lhs[i] = n
	}
	if len(vs.Values) == 1 {
		in.bindWrapLHS(lhs, vs.Values[0])
		return
	}
	n := len(lhs)
	if len(vs.Values) < n {
		n = len(vs.Values)
	}
	for i := 0; i < n; i++ {
		in.bindWrapLHS([]ast.Expr{lhs[i]}, vs.Values[i])
	}
}

func (in *inspector) bindWrapLHS(lhs []ast.Expr, rhs ast.Expr) {
	if len(lhs) == 0 || rhs == nil || in.pkg == nil || in.pkg.TypesInfo == nil {
		return
	}
	wFields := in.liveWriterWrapFields(rhs)
	rFields := in.bodyReaderWrapFields(rhs)
	ident, ok := unparen(lhs[0]).(*ast.Ident)
	if !ok || ident.Name == "_" {
		return
	}
	obj := in.pkg.TypesInfo.ObjectOf(ident)
	if obj == nil {
		return
	}
	if in.writerWrapVars == nil {
		in.writerWrapVars = map[types.Object][]string{}
	}
	if in.readerWrapVars == nil {
		in.readerWrapVars = map[types.Object][]string{}
	}
	if len(wFields) > 0 {
		in.writerWrapVars[obj] = wFields
	} else {
		delete(in.writerWrapVars, obj)
	}
	if len(rFields) > 0 {
		in.readerWrapVars[obj] = rFields
	} else {
		delete(in.readerWrapVars, obj)
	}
}

func (in *inspector) noteWrappedIOUse(call *ast.CallExpr, sc staticCall) {
	if in.isReadAllCall(sc, call) && len(call.Args) > 0 && in.isWrappedBodyReader(call.Args[0]) {
		in.bodyRawParser = true
		in.bodyRawReader = true
		return
	}
	if sc.RecvExpr == nil || !in.isWrappedBodyReader(sc.RecvExpr) {
		return
	}
	switch sc.Name {
	case "Read", "ReadAt", "ReadString", "Scan", "Bytes", "Text", "WriteTo":
		in.bodyRawParser = true
		in.bodyRawReader = true
	}
}

func (in *inspector) ctorStoresForeignReader(call *ast.CallExpr) bool {
	if call == nil || len(call.Args) == 0 {
		return false
	}
	arg := call.Args[0]
	storedArg := len(in.wrapCtorStoredFields(call, func(e ast.Expr) bool {
		return in.sameWrapRoot(e, arg)
	})) > 0
	if storedArg {
		return false
	}
	return in.ctorStoresAnyReaderField(call)
}

func (in *inspector) sameWrapRoot(expr, root ast.Expr) bool {
	if expr == nil || root == nil {
		return false
	}
	expr = unparen(expr)
	if call, ok := expr.(*ast.CallExpr); ok && in.isBufioWrapCall(call) && len(call.Args) > 0 {
		return in.sameWrapRoot(call.Args[0], root)
	}
	return in.exprSameObject(expr, root)
}

func (in *inspector) exprSameObject(a, b ast.Expr) bool {
	oa := in.p.objectOf(in.pkg, unparen(a))
	ob := in.p.objectOf(in.pkg, unparen(b))
	if oa != nil && ob != nil {
		return oa == ob
	}
	return identName(a) != "" && identName(a) == identName(b)
}

func (in *inspector) ctorStoresAnyReaderField(call *ast.CallExpr) bool {
	for _, h := range in.wrapCtorTargets(call) {
		if h.body == nil || h.pkg == nil {
			continue
		}
		found := false
		ast.Inspect(h.body, func(n ast.Node) bool {
			if found || n == nil {
				return false
			}
			if _, ok := n.(*ast.FuncLit); ok {
				return false
			}
			lit, ok := n.(*ast.CompositeLit)
			if !ok {
				return true
			}
			st, ok := underlyingStruct(in.p.typeOf(h.pkg, lit))
			if !ok && lit.Type != nil {
				st, ok = underlyingStruct(in.p.typeOf(h.pkg, lit.Type))
			}
			if !ok {
				return true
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
				if field == nil || val == nil || isNilIdent(val) {
					continue
				}
				if isReaderLikeType(field.Type()) || isReaderLikeType(in.p.typeOf(h.pkg, val)) {
					found = true
					return false
				}
			}
			return true
		})
		if found {
			return true
		}
	}
	return false
}

func fieldNameSet(names []string) map[string]bool {
	if len(names) == 0 {
		return nil
	}
	m := make(map[string]bool, len(names))
	for _, n := range names {
		if n != "" {
			m[n] = true
		}
	}
	return m
}

func fieldNameList(m map[string]bool) []string {
	if len(m) == 0 {
		return nil
	}
	names := make([]string, 0, len(m))
	for n, ok := range m {
		if ok && n != "" {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	return names
}

func mergeWrapFieldNames(dst, src []string) []string {
	if len(src) == 0 {
		return dst
	}
	seen := make(map[string]bool, len(dst)+len(src))
	for _, n := range dst {
		if n != "" {
			seen[n] = true
		}
	}
	out := append([]string(nil), dst...)
	for _, n := range src {
		if n == "" || seen[n] {
			continue
		}
		seen[n] = true
		out = append(out, n)
	}
	return out
}

func uniqueWrapFields(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, n := range in {
		if n == "" || seen[n] {
			continue
		}
		seen[n] = true
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

func cloneObjStrSliceMap(m map[types.Object][]string) map[types.Object][]string {
	if m == nil {
		return nil
	}
	out := make(map[types.Object][]string, len(m))
	for k, v := range m {
		out[k] = append([]string(nil), v...)
	}
	return out
}

func unionObjStrSliceMap(a, b map[types.Object][]string) map[types.Object][]string {
	if a == nil && b == nil {
		return nil
	}
	out := cloneObjStrSliceMap(a)
	for k, v := range b {
		if out == nil {
			out = map[types.Object][]string{}
		}
		out[k] = uniqueWrapFields(append(append([]string(nil), out[k]...), v...))
	}
	return out
}

func wrapFieldsKey(names []string) string {
	if len(names) == 0 {
		return ""
	}
	cp := append([]string(nil), names...)
	sort.Strings(cp)
	return strings.Join(cp, ",")
}
