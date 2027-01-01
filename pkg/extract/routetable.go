package extract

import (
	"go/ast"
	"go/token"
	"go/types"

	"golang.org/x/tools/go/packages"
)

// tableEntry is one statically known element of a route table (slice, array,
// or map composite literal of structs or strings).
type tableEntry struct {
	fields map[string]ast.Expr
	value  ast.Expr
	key    ast.Expr
}

// rangeSubst binds a range-loop key/value to one table entry so registration
// arguments such as rt.Path can be replaced with the literal from that entry.
type rangeSubst struct {
	keyObj types.Object
	valObj types.Object
	entry  tableEntry
}

func (s rangeSubst) active() bool {
	return s.valObj != nil || s.keyObj != nil
}

// rangeTableSubsts returns one substitution per statically known table entry
// when call is inside a range over a composite literal (or a simple function
// that returns one) and the registration uses the range variables. ok is true
// even for an empty table, so the original unresolved call is not also emitted.
func (p *Program) rangeTableSubsts(pkg *packages.Package, file *ast.File, call *ast.CallExpr) (substs []rangeSubst, ok bool) {
	if pkg == nil || file == nil || call == nil {
		return nil, false
	}
	for _, rng := range enclosingRangeStmts(file, call.Pos()) {
		keyObj, valObj := p.rangeVars(pkg, rng)
		if keyObj == nil && valObj == nil {
			continue
		}
		if !p.exprUsesRange(pkg, call, rangeSubst{keyObj: keyObj, valObj: valObj}) {
			continue
		}
		if p.rangeLoopInvalidates(pkg, rng, call, keyObj, valObj) {
			warnExpr := rng.X
			if rng.Value != nil {
				warnExpr = rng.Value
			} else if rng.Key != nil {
				warnExpr = rng.Key
			}
			p.warnUnresolvedPath(call.Pos(), warnExpr)
			return nil, true
		}
		lit := p.staticTableLit(pkg, rng.X, rng.Pos())
		if lit == nil {
			return nil, false
		}
		entries := p.tableEntries(pkg, lit)
		out := make([]rangeSubst, 0, len(entries))
		for _, e := range entries {
			out = append(out, rangeSubst{keyObj: keyObj, valObj: valObj, entry: e})
		}
		return out, true
	}
	return nil, false
}

func enclosingRangeStmts(file *ast.File, pos token.Pos) []*ast.RangeStmt {
	var all []*ast.RangeStmt
	if file == nil || !pos.IsValid() {
		return nil
	}
	ast.Inspect(file, func(n ast.Node) bool {
		rng, isRange := n.(*ast.RangeStmt)
		if !isRange {
			return true
		}
		if rng.Pos() <= pos && pos <= rng.End() {
			all = append(all, rng)
		}
		return true
	})
	for i, j := 0, len(all)-1; i < j; i, j = i+1, j-1 {
		all[i], all[j] = all[j], all[i]
	}
	return all
}

func (p *Program) rangeVars(pkg *packages.Package, rng *ast.RangeStmt) (keyObj, valObj types.Object) {
	if rng == nil {
		return nil, nil
	}
	if rng.Key != nil {
		if id, isIdent := unparen(rng.Key).(*ast.Ident); isIdent && id.Name != "_" {
			keyObj = p.objectOf(pkg, id)
		}
	}
	if rng.Value != nil {
		if id, isIdent := unparen(rng.Value).(*ast.Ident); isIdent && id.Name != "_" {
			valObj = p.objectOf(pkg, id)
		}
	}
	return keyObj, valObj
}

func (p *Program) exprUsesRange(pkg *packages.Package, expr ast.Expr, sub rangeSubst) bool {
	if expr == nil || !sub.active() {
		return false
	}
	objs := map[types.Object]bool{}
	if sub.valObj != nil {
		objs[sub.valObj] = true
	}
	if sub.keyObj != nil {
		objs[sub.keyObj] = true
	}
	return p.exprUsesObjects(pkg, expr, objs)
}

func (p *Program) staticTableLit(pkg *packages.Package, expr ast.Expr, use token.Pos) *ast.CompositeLit {
	return p.staticTableLitAt(pkg, expr, use, 0, nil)
}

func (p *Program) staticTableLitAt(pkg *packages.Package, expr ast.Expr, use token.Pos, depth int, visiting map[types.Object]bool) *ast.CompositeLit {
	if pkg == nil || expr == nil || depth > maxStringDepth {
		return nil
	}
	expr = unparen(expr)
	if lit := p.collectionLitAt(pkg, expr, use, 0); lit != nil {
		return lit
	}
	if call, isCall := expr.(*ast.CallExpr); isCall {
		return p.returnedStaticTable(pkg, call, depth, visiting)
	}
	obj := p.objectOf(pkg, expr)
	if obj == nil {
		return nil
	}
	if dp := p.pkgOf(obj); dp != nil {
		pkg = dp
	}
	if p.aggregateMutated(obj, use) {
		return nil
	}
	// uniqueReachingCollectionInit rejects ambiguous/conditional
	// reassignment. varInitAt (latest initializer only) would revive a
	// table that collectionLitAt already refused. A unique initializer
	// that is a call, such as direct := other(), is still followed.
	at := use
	if pos := expr.Pos(); pos.IsValid() {
		at = pos
	}
	in, ok := p.uniqueReachingCollectionInit(obj, at)
	if !ok {
		return nil
	}
	return p.staticTableLitAt(pkg, in.expr, use, depth+1, visiting)
}

func (p *Program) returnedStaticTable(pkg *packages.Package, call *ast.CallExpr, depth int, visiting map[types.Object]bool) *ast.CompositeLit {
	if call == nil {
		return nil
	}
	obj := p.objectOf(pkg, call.Fun)
	fn, isFunc := obj.(*types.Func)
	if !isFunc {
		return nil
	}
	sig, isSig := fn.Type().(*types.Signature)
	if !isSig || sig.Results() == nil || sig.Results().Len() != 1 {
		return nil
	}
	if sig.Params() != nil && sig.Params().Len() > 0 {
		return nil
	}
	if visiting == nil {
		visiting = map[types.Object]bool{}
	}
	if visiting[fn] {
		return nil
	}
	visiting[fn] = true
	defer delete(visiting, fn)

	pkg2, decl := p.findFuncDecl(fn)
	if decl == nil || decl.Body == nil {
		return nil
	}
	if pkg2 == nil {
		pkg2 = pkg
	}
	var found *ast.CompositeLit
	okCount := 0
	forEachTopReturn(decl.Body, func(ret *ast.ReturnStmt) {
		if okCount < 0 {
			return
		}
		if ret == nil || len(ret.Results) != 1 {
			okCount = -1
			return
		}
		lit := p.staticTableLitAt(pkg2, ret.Results[0], ret.Pos(), depth+1, visiting)
		if lit == nil {
			okCount = -1
			return
		}
		if found != nil && found != lit {
			okCount = -1
			return
		}
		found = lit
		okCount++
	})
	if okCount != 1 {
		return nil
	}
	return found
}

func (p *Program) tableEntries(pkg *packages.Package, lit *ast.CompositeLit) []tableEntry {
	if lit == nil {
		return nil
	}
	pkg = p.exprPkg(pkg, lit)
	isMap := p.isMapLit(pkg, lit)
	var out []tableEntry
	for _, elt := range lit.Elts {
		if kv, isKV := elt.(*ast.KeyValueExpr); isKV {
			val := kv.Value
			e := tableEntry{value: val, fields: p.structFieldsOf(pkg, val)}
			if isMap {
				e.key = kv.Key
			}
			out = append(out, e)
			continue
		}
		out = append(out, tableEntry{value: elt, fields: p.structFieldsOf(pkg, elt)})
	}
	return out
}

func (p *Program) structFieldsOf(pkg *packages.Package, expr ast.Expr) map[string]ast.Expr {
	lit := compositeLitOf(expr)
	if lit == nil {
		return nil
	}
	pkg = p.exprPkg(pkg, lit)
	st := structTypeOf(p.typeOf(pkg, lit))
	if st == nil && lit.Type != nil {
		st = structTypeOf(p.typeOf(pkg, lit.Type))
	}
	if st == nil {
		return nil
	}
	return structLitFieldExprs(lit, st)
}

func structTypeOf(t types.Type) *types.Struct {
	if t == nil {
		return nil
	}
	t = types.Unalias(t)
	if ptr, isPtr := t.Underlying().(*types.Pointer); isPtr {
		t = types.Unalias(ptr.Elem())
	}
	st, _ := t.Underlying().(*types.Struct)
	return st
}

func (p *Program) substRangeExpr(pkg *packages.Package, expr ast.Expr, sub rangeSubst) ast.Expr {
	if expr == nil || !sub.active() {
		return expr
	}
	expr = unparen(expr)
	if id, isIdent := expr.(*ast.Ident); isIdent {
		obj := p.objectOf(pkg, id)
		if obj != nil && obj == sub.valObj {
			return sub.entry.value
		}
		if obj != nil && obj == sub.keyObj {
			return sub.entry.key
		}
		return expr
	}
	if sel, isSel := expr.(*ast.SelectorExpr); isSel {
		x := unparen(sel.X)
		id, isIdent := x.(*ast.Ident)
		if !isIdent {
			return expr
		}
		obj := p.objectOf(pkg, id)
		if obj == nil || obj != sub.valObj {
			return expr
		}
		if sub.entry.fields != nil {
			if f, ok := sub.entry.fields[sel.Sel.Name]; ok {
				return f
			}
		}
		return nil
	}
	return expr
}

// substArgs replaces range-variable uses in args. The first argument that
// referred to the range variable but could not be substituted is returned as
// bad so the caller can warn and skip that table entry.
func (p *Program) substArgs(pkg *packages.Package, args []ast.Expr, sub rangeSubst) (out []ast.Expr, bad ast.Expr) {
	if !sub.active() {
		return args, nil
	}
	out = make([]ast.Expr, len(args))
	for i, a := range args {
		if a == nil || !p.exprUsesRange(pkg, a, sub) {
			out[i] = a
			continue
		}
		got := p.substRangeExpr(pkg, a, sub)
		if got == nil {
			return nil, a
		}
		out[i] = got
	}
	return out, nil
}

func (p *Program) applyRangeSubst(pkg *packages.Package, sc staticCall, sub rangeSubst) (staticCall, ast.Expr) {
	if !sub.active() {
		return sc, nil
	}
	args, bad := p.substArgs(pkg, sc.Args, sub)
	if bad != nil {
		return sc, bad
	}
	sc.Args = args
	return sc, nil
}

func (p *Program) eachRangeSubst(pkg *packages.Package, file *ast.File, call *ast.CallExpr) []rangeSubst {
	substs, ok := p.rangeTableSubsts(pkg, file, call)
	if !ok {
		return []rangeSubst{{}}
	}
	return substs
}

func (p *Program) pkgAt(pos token.Pos) *packages.Package {
	if p == nil || !pos.IsValid() {
		return nil
	}
	for _, pkg := range p.pkgs {
		if p.fileContaining(pkg, pos) != nil {
			return pkg
		}
	}
	return nil
}

func (p *Program) exprPkg(pkg *packages.Package, expr ast.Expr) *packages.Package {
	if expr != nil {
		if got := p.pkgAt(expr.Pos()); got != nil {
			return got
		}
	}
	return pkg
}

// stringValueOwned evaluates expr in the package that owns it. Substituted
// table fields may be identifiers from an imported package; a local env
// entry with the same name must not override them.
func (p *Program) stringValueOwned(pkg *packages.Package, expr ast.Expr, env map[string]string) (string, bool) {
	evalPkg := p.exprPkg(pkg, expr)
	if evalPkg != pkg {
		env = nil
	}
	return p.stringValueEnv(evalPkg, expr, env)
}

func (p *Program) methodValueOwned(pkg *packages.Package, expr ast.Expr) (string, bool) {
	return p.methodValue(p.exprPkg(pkg, expr), expr)
}

// rangeLoopInvalidates reports writes that make table expansion unsafe:
// assignments to the range key/value (or their fields) before call,
// address-taking of those variables anywhere in the body, and writes to
// the ranged-over table (including aliases and mutating builtins) inside
// the loop.
func (p *Program) rangeLoopInvalidates(pkg *packages.Package, rng *ast.RangeStmt, call *ast.CallExpr, keyObj, valObj types.Object) bool {
	if pkg == nil || rng == nil || rng.Body == nil || call == nil {
		return false
	}
	rangeObjs := map[types.Object]bool{}
	if keyObj != nil {
		rangeObjs[keyObj] = true
	}
	if valObj != nil {
		rangeObjs[valObj] = true
	}
	tableObjs := p.collectionAliasObjs(pkg, p.objectOf(pkg, rng.X), rng.Pos())
	if len(rangeObjs) == 0 && len(tableObjs) == 0 {
		return false
	}
	if p.objsMutatedIn(tableObjs, rng.Body.Pos(), rng.Body.End()) {
		return true
	}
	if p.objsMutatedIn(rangeObjs, rng.Body.Pos(), call.Pos()) {
		return true
	}
	found := false
	ast.Inspect(rng.Body, func(n ast.Node) bool {
		if found || n == nil {
			return false
		}
		switch s := n.(type) {
		case *ast.AssignStmt:
			for _, lhs := range s.Lhs {
				if len(rangeObjs) > 0 && p.lhsWritesObjects(pkg, lhs, rangeObjs) && s.Pos() < call.Pos() {
					found = true
					return false
				}
				if len(tableObjs) > 0 && p.lhsWritesObjects(pkg, lhs, tableObjs) {
					found = true
					return false
				}
			}
		case *ast.IncDecStmt:
			if len(rangeObjs) > 0 && p.lhsWritesObjects(pkg, s.X, rangeObjs) && s.Pos() < call.Pos() {
				found = true
				return false
			}
			if len(tableObjs) > 0 && p.lhsWritesObjects(pkg, s.X, tableObjs) {
				found = true
				return false
			}
		case *ast.UnaryExpr:
			if s.Op == token.AND && len(rangeObjs) > 0 && p.lhsWritesObjects(pkg, s.X, rangeObjs) {
				found = true
				return false
			}
		}
		return true
	})
	return found
}

func (p *Program) objsMutatedIn(objs map[types.Object]bool, start, end token.Pos) bool {
	if p == nil || len(objs) == 0 {
		return false
	}
	for obj := range objs {
		for _, m := range p.varMuts[obj] {
			if m.pos >= start && m.pos < end {
				return true
			}
		}
	}
	return false
}

// collectionAliasObjs is obj and every slice/map/pointer variable that shares
// storage with it at at, following both alias := tbl and tbl reached through
// an alias used as the range expression.
func (p *Program) collectionAliasObjs(pkg *packages.Package, obj types.Object, at token.Pos) map[types.Object]bool {
	out := map[types.Object]bool{}
	if p == nil || obj == nil {
		return out
	}
	var add func(types.Object)
	add = func(o types.Object) {
		if o == nil || out[o] {
			return
		}
		out[o] = true
		if !isRefAliasType(o.Type()) {
			return
		}
		for _, rhs := range p.varInitExprsBefore(o, at) {
			add(p.collectionAliasRoot(pkg, rhs))
		}
	}
	add(obj)
	if p.varInits == nil {
		return out
	}
	changed := true
	for changed {
		changed = false
		for other, inits := range p.varInits {
			if out[other] || other == nil || !isRefAliasType(other.Type()) {
				continue
			}
			for _, in := range inits {
				if at.IsValid() && in.pos >= at {
					continue
				}
				src := p.collectionAliasRoot(pkg, in.expr)
				if src != nil && out[src] {
					add(other)
					changed = true
					break
				}
			}
		}
	}
	return out
}

func (p *Program) collectionAliasRoot(pkg *packages.Package, expr ast.Expr) types.Object {
	if expr == nil {
		return nil
	}
	expr = unparen(expr)
	if sl, ok := expr.(*ast.SliceExpr); ok {
		return p.collectionAliasRoot(pkg, sl.X)
	}
	return p.objectOf(p.exprPkg(pkg, expr), expr)
}

func (p *Program) lhsWritesObjects(pkg *packages.Package, lhs ast.Expr, objs map[types.Object]bool) bool {
	if pkg == nil || lhs == nil || len(objs) == 0 {
		return false
	}
	lhs = unparen(lhs)
	switch e := lhs.(type) {
	case *ast.Ident:
		obj := p.objectOf(pkg, e)
		return obj != nil && objs[obj]
	case *ast.SelectorExpr:
		return p.lhsWritesObjects(pkg, e.X, objs)
	case *ast.IndexExpr:
		return p.lhsWritesObjects(pkg, e.X, objs)
	case *ast.IndexListExpr:
		return p.lhsWritesObjects(pkg, e.X, objs)
	case *ast.StarExpr:
		return p.lhsWritesObjects(pkg, e.X, objs)
	}
	return false
}

func (p *Program) origArgUsesRange(pkg *packages.Package, orig []ast.Expr, i int, sub rangeSubst) bool {
	return sub.active() && i >= 0 && i < len(orig) && p.exprUsesRange(pkg, orig[i], sub)
}

// skipUnknownTableHandler warns and reports true when a substituted table
// field is used as a handler but that value is nil or otherwise unknown.
func (p *Program) skipUnknownTableHandler(pkg *packages.Package, orig, got ast.Expr, sub rangeSubst, pos token.Pos) bool {
	if !sub.active() || orig == nil || !p.exprUsesRange(pkg, orig, sub) {
		return false
	}
	hPkg := p.exprPkg(pkg, got)
	if p.staticTableHandlerKnown(hPkg, got) {
		return false
	}
	warn := got
	if warn == nil {
		warn = orig
	}
	p.warnUnresolvedPath(pos, warn)
	return true
}

func (p *Program) skipUnknownTableHandlerArg(pkg *packages.Package, orig []ast.Expr, i int, got ast.Expr, sub rangeSubst, pos token.Pos) bool {
	if i < 0 || i >= len(orig) {
		return false
	}
	return p.skipUnknownTableHandler(pkg, orig[i], got, sub, pos)
}

func (p *Program) staticTableHandlerKnown(pkg *packages.Package, expr ast.Expr) bool {
	return p.staticTableHandlerKnownAt(pkg, expr, 0)
}

func (p *Program) staticTableHandlerKnownAt(pkg *packages.Package, expr ast.Expr, depth int) bool {
	if pkg == nil || expr == nil || depth > maxHandlerDepth {
		return false
	}
	pkg = p.exprPkg(pkg, expr)
	expr = unparen(expr)
	if isNilValue(pkg, expr) || isNilIdent(expr) {
		return false
	}
	switch e := expr.(type) {
	case *ast.FuncLit:
		return true
	case *ast.Ident:
		return p.staticTableHandlerObjKnown(pkg, p.objectOf(pkg, e), depth)
	case *ast.SelectorExpr:
		if p.staticTableHandlerObjKnown(pkg, p.objectOf(pkg, e), depth) {
			return true
		}
		if t := p.typeOf(pkg, e.X); t != nil && lookupMethod(t, e.Sel.Name) != nil {
			return true
		}
		return false
	case *ast.CallExpr:
		return p.staticTableHandlerCallKnown(pkg, e, depth)
	case *ast.UnaryExpr:
		return p.staticTableHandlerKnownAt(pkg, e.X, depth+1)
	case *ast.CompositeLit:
		t := p.typeOf(pkg, e)
		if t == nil && e.Type != nil {
			t = p.typeOf(pkg, e.Type)
		}
		if isMuxLikeType(t) {
			return false
		}
		return isHandlerLikeType(t) || lookupMethod(t, "ServeHTTP") != nil
	}
	return false
}

func (p *Program) staticTableHandlerObjKnown(pkg *packages.Package, obj types.Object, depth int) bool {
	if obj == nil {
		return false
	}
	switch obj := obj.(type) {
	case *types.Func:
		return true
	case *types.Var:
		if expr := p.uniqueLocalInitExpr(obj); expr != nil {
			return p.staticTableHandlerKnownAt(p.exprPkg(pkg, expr), expr, depth+1)
		}
		if in, ok := p.uniqueReachingCollectionInit(obj, obj.Pos()+1); ok && in.expr != nil {
			return p.staticTableHandlerKnownAt(p.exprPkg(pkg, in.expr), in.expr, depth+1)
		}
	}
	return false
}

func (p *Program) staticTableHandlerCallKnown(pkg *packages.Package, call *ast.CallExpr, depth int) bool {
	if call == nil {
		return false
	}
	pkg = p.exprPkg(pkg, call)
	if (p.isNetHTTPHandlerFuncConversion(pkg, call) || p.isHandlerTypeConversion(pkg, call)) && len(call.Args) == 1 {
		return p.staticTableHandlerKnownAt(pkg, call.Args[0], depth+1)
	}
	sc := p.resolveCall(pkg, call)
	sawWrapped := false
	for i, a := range sc.Args {
		if !p.shouldFollowHandlerArg(pkg, call, i) {
			continue
		}
		sawWrapped = true
		if p.staticTableHandlerKnownAt(pkg, a, depth+1) {
			return true
		}
	}
	if sawWrapped {
		return false
	}
	bodyPkg, body, _, _ := p.constructorCallBody(pkg, call)
	if body != nil && bodyPkg != nil && p.inRoots(bodyPkg) {
		known := false
		unknown := false
		forEachTopReturn(body, func(ret *ast.ReturnStmt) {
			if ret == nil || len(ret.Results) == 0 {
				unknown = true
				return
			}
			h := p.handlerResultExpr(bodyPkg, ret)
			if p.staticTableHandlerKnownAt(bodyPkg, h, depth+1) {
				known = true
			} else {
				unknown = true
			}
		})
		return known && !unknown
	}
	t := p.typeOf(pkg, call)
	return isHandlerLikeType(t) && !isMuxLikeType(t)
}

func (p *Program) handlerResultExpr(pkg *packages.Package, ret *ast.ReturnStmt) ast.Expr {
	if ret == nil || len(ret.Results) == 0 {
		return nil
	}
	if len(ret.Results) == 1 {
		return ret.Results[0]
	}
	for _, r := range ret.Results {
		if isHandlerLikeType(p.typeOf(pkg, r)) {
			return r
		}
	}
	return ret.Results[0]
}
