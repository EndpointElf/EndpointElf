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

// wrapSelfField marks a local (bufio.Scanner, bufio.Reader) that is itself
// the wrapped I/O object rather than a struct field holding it.
const wrapSelfField = "."

func (in *inspector) isWrappedLiveWriter(expr ast.Expr) bool {
	if in.wrapFieldMatch(expr, in.writerWrapFields, in.writerWrapVars) {
		return true
	}
	return in.bufioWrapsTracked(expr, in.isWrappedLiveWriter)
}

func (in *inspector) isWrappedBodyReader(expr ast.Expr) bool {
	if in.wrapFieldMatch(expr, in.readerWrapFields, in.readerWrapVars) {
		return true
	}
	return in.bufioWrapsTracked(expr, in.isWrappedBodyReader)
}

func (in *inspector) bufioWrapsTracked(expr ast.Expr, inner func(ast.Expr) bool) bool {
	call, ok := unparen(expr).(*ast.CallExpr)
	if !ok || !in.isBufioWrapCall(call) || len(call.Args) == 0 || inner == nil {
		return false
	}
	return inner(call.Args[0])
}

func (in *inspector) wrapFieldMatch(expr ast.Expr, fields map[string]bool, vars map[types.Object][]string) bool {
	if expr == nil || len(fields)+len(vars) == 0 {
		return false
	}
	expr = unparen(expr)
	if star, ok := expr.(*ast.StarExpr); ok {
		return in.wrapFieldMatch(star.X, fields, vars)
	}
	if _, ok := expr.(*ast.Ident); ok {
		return in.wrapVarHasField(expr, wrapSelfField, vars)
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
	return in.wrapCtorStoredFieldsIn(in.pkg, call, pred, depth)
}

func (in *inspector) wrapCtorStoredFields(call *ast.CallExpr, pred func(ast.Expr) bool) []string {
	return in.wrapCtorStoredFieldsIn(in.pkg, call, pred, 0)
}

func (in *inspector) wrapCtorStoredFieldsDepth(call *ast.CallExpr, pred func(ast.Expr) bool, depth int) []string {
	return in.wrapCtorStoredFieldsIn(in.pkg, call, pred, depth)
}

func (in *inspector) wrapCtorStoredFieldsIn(pkg *packages.Package, call *ast.CallExpr, pred func(ast.Expr) bool, depth int) []string {
	if call == nil || pred == nil || pkg == nil || depth > maxWrapCtorDepth {
		return nil
	}
	var fields []string
	for _, h := range in.wrapCtorTargetsIn(pkg, call) {
		if h.body == nil {
			continue
		}
		got := in.ctorWrapFieldsFromBody(h, pkg, call, pred, depth)
		fields = mergeWrapFieldNames(fields, got)
	}
	return fields
}

func (in *inspector) wrapCtorTargets(call *ast.CallExpr) []resolvedHandler {
	return in.wrapCtorTargetsIn(in.pkg, call)
}

func (in *inspector) wrapCtorTargetsIn(pkg *packages.Package, call *ast.CallExpr) []resolvedHandler {
	if call == nil || pkg == nil {
		return nil
	}
	if obj := in.p.objectOf(pkg, call.Fun); obj != nil {
		if fn, ok := obj.(*types.Func); ok {
			fnPkg, decl := in.p.findFuncDecl(fn)
			if decl != nil && decl.Body != nil {
				return []resolvedHandler{{
					pkg:  fnPkg,
					file: in.p.fileContaining(fnPkg, decl.Pos()),
					body: decl.Body,
					fn:   decl,
					name: decl.Name.Name,
				}}
			}
		}
	}
	var out []resolvedHandler
	for _, h := range in.p.resolveHandler(pkg, call.Fun, in.depth+1) {
		if h.body != nil {
			out = append(out, h)
		}
	}
	return out
}

func (in *inspector) ctorWrapFieldsFromBody(h resolvedHandler, callPkg *packages.Package, call *ast.CallExpr, pred func(ast.Expr) bool, depth int) []string {
	if h.body == nil || h.pkg == nil || h.pkg.TypesInfo == nil {
		return nil
	}
	st := &wrapCtorState{
		in:      in,
		pkg:     h.pkg,
		callPkg: callPkg,
		wrap:    map[types.Object]bool{},
		alias:   map[types.Object]bool{},
		local:   map[types.Object][]string{},
		depth:   depth,
		pred:    pred,
	}
	st.seedParams(h, call)
	if len(st.wrap) == 0 {
		return nil
	}
	st.walk(h.body)
	return uniqueWrapFields(st.fields)
}

type wrapCtorState struct {
	in      *inspector
	pkg     *packages.Package
	callPkg *packages.Package
	wrap    map[types.Object]bool
	alias   map[types.Object]bool
	local   map[types.Object][]string
	fields  []string
	depth   int
	// pred matches call-site arguments in seedParams only. Constructor-local
	// identifiers are tracked through wrap/alias object identities.
	pred func(ast.Expr) bool
}

func (st *wrapCtorState) seedParams(h resolvedHandler, call *ast.CallExpr) {
	if call == nil {
		return
	}
	args := call.Args
	offset := methodExprArgOffset(st.callPkg, call)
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
	// pred is the caller's writer/reader test and applies only to the
	// constructor's actual arguments, not to locals inside the body.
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
	if st.in.isWrapPreserveCallIn(st.pkg, call) && len(call.Args) > 0 {
		return st.holds(call.Args[0])
	}
	return false
}

type wrapCtorSnap struct {
	wrap  map[types.Object]bool
	alias map[types.Object]bool
	local map[types.Object][]string
}

func (st *wrapCtorState) snapshot() wrapCtorSnap {
	return wrapCtorSnap{
		wrap:  cloneObjBoolMap(st.wrap),
		alias: cloneObjBoolMap(st.alias),
		local: cloneObjStrSliceMap(st.local),
	}
}

func (st *wrapCtorState) restore(s wrapCtorSnap) {
	st.wrap = cloneObjBoolMap(s.wrap)
	st.alias = cloneObjBoolMap(s.alias)
	st.local = cloneObjStrSliceMap(s.local)
}

func joinWrapCtorSnap(a, b wrapCtorSnap) wrapCtorSnap {
	return wrapCtorSnap{
		wrap:  unionObjBoolMap(a.wrap, b.wrap),
		alias: unionObjBoolMap(a.alias, b.alias),
		local: unionObjStrSliceMap(a.local, b.local),
	}
}

func (st *wrapCtorState) walk(body *ast.BlockStmt) {
	if body == nil {
		return
	}
	st.walkStmts(body.List)
}

func (st *wrapCtorState) walkStmts(stmts []ast.Stmt) {
	for _, stmt := range stmts {
		st.walkStmt(stmt)
	}
}

func (st *wrapCtorState) walkStmt(stmt ast.Stmt) {
	if stmt == nil {
		return
	}
	switch s := stmt.(type) {
	case *ast.AssignStmt:
		st.noteAssign(s)
	case *ast.DeclStmt:
		st.walkDecl(s)
	case *ast.ReturnStmt:
		st.noteReturn(s)
	case *ast.BlockStmt:
		st.walkStmts(s.List)
	case *ast.IfStmt:
		st.walkIf(s)
	case *ast.LabeledStmt:
		st.walkStmt(s.Stmt)
	case *ast.ForStmt:
		if s.Init != nil {
			st.walkStmt(s.Init)
		}
		st.walkSoft(s.Body, s.Post)
	case *ast.RangeStmt:
		st.walkSoft(s.Body)
	case *ast.SwitchStmt:
		if s.Init != nil {
			st.walkStmt(s.Init)
		}
		st.walkSwitchBody(s.Body)
	case *ast.TypeSwitchStmt:
		if s.Init != nil {
			st.walkStmt(s.Init)
		}
		st.walkSwitchBody(s.Body)
	case *ast.SelectStmt:
		st.walkSelect(s)
	}
}

func (st *wrapCtorState) walkDecl(s *ast.DeclStmt) {
	if s == nil || s.Decl == nil {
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
		st.noteValueSpec(vs)
	}
}

func (st *wrapCtorState) walkIf(s *ast.IfStmt) {
	if s == nil {
		return
	}
	if s.Init != nil {
		st.walkStmt(s.Init)
	}
	snap := st.snapshot()
	if s.Body != nil {
		st.walkStmts(s.Body.List)
	}
	thenSnap := st.snapshot()
	st.restore(snap)
	if s.Else != nil {
		st.walkStmt(s.Else)
	}
	st.restore(joinWrapCtorSnap(thenSnap, st.snapshot()))
}

// walkSoft walks a loop/switch-like body and joins with the pre-body
// snapshot so an assignment inside does not unconditionally drop a live
// wrap that the skipped path still holds.
func (st *wrapCtorState) walkSoft(body *ast.BlockStmt, extra ...ast.Stmt) {
	snap := st.snapshot()
	if body != nil {
		st.walkStmts(body.List)
	}
	for _, s := range extra {
		st.walkStmt(s)
	}
	st.restore(joinWrapCtorSnap(snap, st.snapshot()))
}

func (st *wrapCtorState) walkSwitchBody(body *ast.BlockStmt) {
	snap := st.snapshot()
	var joined wrapCtorSnap
	any := false
	hasDefault := false
	var fallthroughState wrapCtorSnap
	fallthroughPending := false
	if body != nil {
		for _, stmt := range body.List {
			cc, ok := stmt.(*ast.CaseClause)
			if !ok {
				continue
			}
			if cc.List == nil {
				hasDefault = true
			}
			start := snap
			if fallthroughPending {
				start = joinWrapCtorSnap(snap, fallthroughState)
			}
			st.restore(start)
			st.walkStmts(cc.Body)
			result := st.snapshot()
			if clauseFallsThrough(cc) {
				fallthroughPending = true
				fallthroughState = result
				continue
			}
			fallthroughPending = false
			if !any {
				joined = result
				any = true
			} else {
				joined = joinWrapCtorSnap(joined, result)
			}
		}
	}
	if !any {
		return
	}
	// A default clause always runs some case. Entry is a possible path
	// only when the tag can match none of the cases.
	if !hasDefault {
		joined = joinWrapCtorSnap(joined, snap)
	}
	st.restore(joined)
}

func clauseFallsThrough(cc *ast.CaseClause) bool {
	if cc == nil || len(cc.Body) == 0 {
		return false
	}
	stmt := cc.Body[len(cc.Body)-1]
	for {
		ls, ok := stmt.(*ast.LabeledStmt)
		if !ok || ls.Stmt == nil {
			break
		}
		stmt = ls.Stmt
	}
	br, ok := stmt.(*ast.BranchStmt)
	return ok && br.Tok == token.FALLTHROUGH
}

func (st *wrapCtorState) walkSelect(s *ast.SelectStmt) {
	if s == nil || s.Body == nil {
		return
	}
	snap := st.snapshot()
	var joined wrapCtorSnap
	any := false
	for _, stmt := range s.Body.List {
		cc, ok := stmt.(*ast.CommClause)
		if !ok {
			continue
		}
		st.restore(snap)
		if as, ok := cc.Comm.(*ast.AssignStmt); ok {
			st.noteAssign(as)
		}
		st.walkStmts(cc.Body)
		if !any {
			joined = st.snapshot()
			any = true
		} else {
			joined = joinWrapCtorSnap(joined, st.snapshot())
		}
	}
	if !any {
		// Empty select blocks; do not treat entry as a continuing path.
		return
	}
	st.restore(joined)
}

func (st *wrapCtorState) noteAssign(as *ast.AssignStmt) {
	if as == nil {
		return
	}
	type pending struct {
		lhs    ast.Expr
		hold   bool
		stores bool
		fields []string
	}
	items := make([]pending, 0, len(as.Lhs))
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
		items = append(items, pending{
			lhs:    lhs,
			hold:   st.holds(rhs),
			stores: st.storesWrap(rhs),
			fields: st.fieldsFromExpr(rhs),
		})
	}
	for _, it := range items {
		if sel, ok := unparen(it.lhs).(*ast.SelectorExpr); ok && sel.Sel != nil {
			if it.hold || it.stores {
				st.recordLocalSel(sel)
			} else {
				st.removeLocalSel(sel)
			}
			continue
		}
		ident, ok := unparen(it.lhs).(*ast.Ident)
		if !ok || ident.Name == "_" {
			continue
		}
		obj := st.pkg.TypesInfo.ObjectOf(ident)
		if obj == nil {
			continue
		}
		if it.hold {
			st.alias[obj] = true
		} else {
			delete(st.alias, obj)
			delete(st.wrap, obj)
		}
		if len(it.fields) > 0 {
			st.local[obj] = it.fields
		} else {
			delete(st.local, obj)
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

func (st *wrapCtorState) removeLocalSel(sel *ast.SelectorExpr) {
	if sel == nil || sel.Sel == nil {
		return
	}
	root := st.pkg.TypesInfo.ObjectOf(unparenIdent(sel.X))
	if root == nil {
		return
	}
	st.local[root] = removeWrapFieldName(st.local[root], sel.Sel.Name)
	if len(st.local[root]) == 0 {
		delete(st.local, root)
	}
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
	return st.in.wrapCtorStoredFieldsIn(st.pkg, call, st.holds, st.depth+1)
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
		return st.holds(call.Args[0])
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
		if sc.PkgPath == pkgBufio {
			return true
		}
		if sel, ok := unparen(call.Fun).(*ast.SelectorExpr); ok {
			return in.p.isPkgName(pkg, sel.X, pkgBufio)
		}
	}
	return false
}

func (in *inspector) isWrapPreserveCallIn(pkg *packages.Package, call *ast.CallExpr) bool {
	if call == nil || pkg == nil {
		return false
	}
	sc := in.p.resolveCall(pkg, call)
	switch sc.Name {
	case "ReadAll", "LimitReader", "NopCloser":
		if sc.PkgPath == pkgIO || sc.PkgPath == pkgIOUtil {
			return true
		}
	case "NewReader", "NewBuffer", "NewBufferString":
		if sc.PkgPath == pkgBytes || sc.PkgPath == pkgStrings {
			return true
		}
	case "NewScanner", "NewWriter", "NewReadWriter":
		if sc.PkgPath == pkgBufio {
			return true
		}
	}
	sel, ok := unparen(call.Fun).(*ast.SelectorExpr)
	if !ok {
		return false
	}
	switch sc.Name {
	case "ReadAll", "LimitReader", "NopCloser":
		return in.p.isPkgName(pkg, sel.X, pkgIO) || in.p.isPkgName(pkg, sel.X, pkgIOUtil)
	case "NewReader", "NewBuffer", "NewBufferString":
		return in.p.isPkgName(pkg, sel.X, pkgBytes) || in.p.isPkgName(pkg, sel.X, pkgStrings)
	case "NewScanner", "NewWriter", "NewReadWriter":
		return in.p.isPkgName(pkg, sel.X, pkgBufio)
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
	type pending struct {
		lhs     ast.Expr
		wFields []string
		rFields []string
	}
	n := len(stmt.Lhs)
	if len(stmt.Rhs) == 1 {
		wFields, rFields := in.wrapFieldsOf(stmt.Rhs[0])
		in.applyWrapLHS(stmt.Lhs, wFields, rFields)
		return
	}
	if len(stmt.Rhs) < n {
		n = len(stmt.Rhs)
	}
	items := make([]pending, n)
	for i := 0; i < n; i++ {
		wFields, rFields := in.wrapFieldsOf(stmt.Rhs[i])
		items[i] = pending{lhs: stmt.Lhs[i], wFields: wFields, rFields: rFields}
	}
	for _, it := range items {
		in.applyWrapLHS([]ast.Expr{it.lhs}, it.wFields, it.rFields)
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
		wFields, rFields := in.wrapFieldsOf(vs.Values[0])
		in.applyWrapLHS(lhs, wFields, rFields)
		return
	}
	n := len(lhs)
	if len(vs.Values) < n {
		n = len(vs.Values)
	}
	type pending struct {
		lhs     ast.Expr
		wFields []string
		rFields []string
	}
	items := make([]pending, n)
	for i := 0; i < n; i++ {
		wFields, rFields := in.wrapFieldsOf(vs.Values[i])
		items[i] = pending{lhs: lhs[i], wFields: wFields, rFields: rFields}
	}
	for _, it := range items {
		in.applyWrapLHS([]ast.Expr{it.lhs}, it.wFields, it.rFields)
	}
}

func (in *inspector) wrapFieldsOf(rhs ast.Expr) (wFields, rFields []string) {
	wFields = in.liveWriterWrapFields(rhs)
	rFields = in.bodyReaderWrapFields(rhs)
	call, ok := unparen(rhs).(*ast.CallExpr)
	if !ok || !in.isBufioWrapCall(call) || len(call.Args) == 0 {
		return wFields, rFields
	}
	arg := call.Args[0]
	if in.isWrappedLiveWriter(arg) || in.isWriterRecv(arg) {
		wFields = mergeWrapFieldNames(wFields, []string{wrapSelfField})
	}
	if in.isWrappedBodyReader(arg) {
		rFields = mergeWrapFieldNames(rFields, []string{wrapSelfField})
	}
	return wFields, rFields
}

func (in *inspector) applyWrapLHS(lhs []ast.Expr, wFields, rFields []string) {
	if len(lhs) == 0 || in.pkg == nil || in.pkg.TypesInfo == nil {
		return
	}
	expr := unparen(lhs[0])
	if sel, ok := expr.(*ast.SelectorExpr); ok && sel.Sel != nil {
		in.applyWrapFieldAssign(sel, wFields, rFields)
		return
	}
	ident, ok := expr.(*ast.Ident)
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

func (in *inspector) applyWrapFieldAssign(sel *ast.SelectorExpr, wFields, rFields []string) {
	if sel == nil || sel.Sel == nil {
		return
	}
	name := sel.Sel.Name
	if name == "" {
		return
	}
	if in.isRecvExpr(sel.X) {
		if len(wFields) > 0 {
			if in.writerWrapFields == nil {
				in.writerWrapFields = map[string]bool{}
			}
			in.writerWrapFields[name] = true
		} else {
			delete(in.writerWrapFields, name)
		}
		if len(rFields) > 0 {
			if in.readerWrapFields == nil {
				in.readerWrapFields = map[string]bool{}
			}
			in.readerWrapFields[name] = true
		} else {
			delete(in.readerWrapFields, name)
		}
		return
	}
	obj := in.p.objectOf(in.pkg, unparen(sel.X))
	if obj == nil {
		return
	}
	if len(wFields) > 0 {
		if in.writerWrapVars == nil {
			in.writerWrapVars = map[types.Object][]string{}
		}
		in.writerWrapVars[obj] = mergeWrapFieldNames(in.writerWrapVars[obj], []string{name})
	} else if in.writerWrapVars != nil {
		in.writerWrapVars[obj] = removeWrapFieldName(in.writerWrapVars[obj], name)
		if len(in.writerWrapVars[obj]) == 0 {
			delete(in.writerWrapVars, obj)
		}
	}
	if len(rFields) > 0 {
		if in.readerWrapVars == nil {
			in.readerWrapVars = map[types.Object][]string{}
		}
		in.readerWrapVars[obj] = mergeWrapFieldNames(in.readerWrapVars[obj], []string{name})
	} else if in.readerWrapVars != nil {
		in.readerWrapVars[obj] = removeWrapFieldName(in.readerWrapVars[obj], name)
		if len(in.readerWrapVars[obj]) == 0 {
			delete(in.readerWrapVars, obj)
		}
	}
}

func (in *inspector) applyBufioWrapReset(sc staticCall) {
	if sc.Name != "Reset" || sc.PkgPath != pkgBufio || sc.RecvExpr == nil {
		return
	}
	if sc.Recv != "Writer" && sc.Recv != "Reader" {
		return
	}
	ident, ok := unparen(sc.RecvExpr).(*ast.Ident)
	if !ok || ident.Name == "_" || in.pkg == nil || in.pkg.TypesInfo == nil {
		return
	}
	obj := in.pkg.TypesInfo.ObjectOf(ident)
	if obj == nil {
		return
	}
	var dest ast.Expr
	if len(sc.Args) > 0 {
		dest = sc.Args[0]
	}
	switch sc.Recv {
	case "Writer":
		live := dest != nil && (in.isWriterRecv(dest) || in.isWrappedLiveWriter(dest))
		tracked := in.wrapVarHasField(ident, wrapSelfField, in.writerWrapVars)
		if live || tracked {
			in.setWrapSelfField(obj, true, live)
		}
	case "Reader":
		live := dest != nil && (in.isBodyReaderExpr(dest) || in.isBodyBytesExpr(dest) || in.isWrappedBodyReader(dest))
		tracked := in.wrapVarHasField(ident, wrapSelfField, in.readerWrapVars)
		if live || tracked {
			in.setWrapSelfField(obj, false, live)
		}
	}
}

func (in *inspector) setWrapSelfField(obj types.Object, writer, live bool) {
	if obj == nil {
		return
	}
	vars := &in.writerWrapVars
	if !writer {
		vars = &in.readerWrapVars
	}
	if live {
		if *vars == nil {
			*vars = map[types.Object][]string{}
		}
		(*vars)[obj] = mergeWrapFieldNames((*vars)[obj], []string{wrapSelfField})
		return
	}
	if *vars == nil {
		return
	}
	(*vars)[obj] = removeWrapFieldName((*vars)[obj], wrapSelfField)
	if len((*vars)[obj]) == 0 {
		delete(*vars, obj)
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
	// Prefetch (ReadAll then bytes.NewReader) still stores the request
	// through wrap-preserving calls; only skip when a reader field is
	// independent of that argument.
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

func removeWrapFieldName(fields []string, name string) []string {
	if name == "" || len(fields) == 0 {
		return fields
	}
	var out []string
	for _, f := range fields {
		if f != name {
			out = append(out, f)
		}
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
