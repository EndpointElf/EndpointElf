package extract

import (
	"go/ast"
	"go/token"
	"go/types"
	"sort"
	"strconv"
	"strings"

	"golang.org/x/tools/go/packages"
)

func (p *Program) pushStatusBinds(binds map[types.Object]int) {
	p.statusBindStack = append(p.statusBindStack, binds)
}

func (p *Program) popStatusBinds() {
	if len(p.statusBindStack) == 0 {
		return
	}
	p.statusBindStack = p.statusBindStack[:len(p.statusBindStack)-1]
}

func (p *Program) currentStatusBinds() map[types.Object]int {
	n := len(p.statusBindStack)
	if n == 0 {
		return nil
	}
	return p.statusBindStack[n-1]
}

func (p *Program) boundIntValue(pkg *packages.Package, expr ast.Expr) (int, bool) {
	binds := p.currentStatusBinds()
	if len(binds) == 0 || pkg == nil || pkg.TypesInfo == nil || expr == nil {
		return 0, false
	}
	ident, ok := unparen(expr).(*ast.Ident)
	if !ok {
		return 0, false
	}
	obj := pkg.TypesInfo.ObjectOf(ident)
	if obj == nil {
		return 0, false
	}
	n, ok := binds[obj]
	return n, ok
}

func (in *inspector) bindStatusArgs(h resolvedHandler, call *ast.CallExpr) map[types.Object]int {
	if call == nil || h.fn == nil {
		return nil
	}
	objs := funcParamObjects(h.pkg, h.fn)
	if len(objs) == 0 {
		return nil
	}
	offset := in.methodExprArgOffset(call)
	n := len(objs)
	if sig := funcSignature(h.pkg, h.fn); sig != nil && sig.Variadic() {
		n--
	}
	avail := len(call.Args) - offset
	if avail < 0 {
		avail = 0
	}
	if n > avail {
		n = avail
	}
	var binds map[types.Object]int
	for i := 0; i < n; i++ {
		obj := objs[i]
		if obj == nil || !isIntLikeType(obj.Type()) {
			continue
		}
		code, ok := in.p.intValue(in.pkg, call.Args[i+offset])
		if !ok {
			continue
		}
		if binds == nil {
			binds = map[types.Object]int{}
		}
		binds[obj] = code
	}
	return binds
}

func funcSignature(pkg *packages.Package, fn ast.Node) *types.Signature {
	if pkg == nil || pkg.TypesInfo == nil || fn == nil {
		return nil
	}
	if fd, ok := fn.(*ast.FuncDecl); ok && fd.Name != nil {
		if obj := pkg.TypesInfo.Defs[fd.Name]; obj != nil {
			if f, ok := obj.(*types.Func); ok {
				if sig, ok := f.Type().(*types.Signature); ok {
					return sig
				}
			}
		}
	}
	if lit, ok := fn.(*ast.FuncLit); ok {
		if tv, ok := pkg.TypesInfo.Types[lit]; ok {
			if sig, ok := tv.Type.(*types.Signature); ok {
				return sig
			}
		}
	}
	return nil
}

func isIntLikeType(t types.Type) bool {
	if t == nil {
		return false
	}
	t = types.Unalias(t)
	u := t.Underlying()
	b, ok := u.(*types.Basic)
	return ok && b.Info()&types.IsInteger != 0
}

func statusBindFingerprint(binds map[types.Object]int) string {
	if len(binds) == 0 {
		return ""
	}
	type pair struct {
		pos token.Pos
		val int
	}
	pairs := make([]pair, 0, len(binds))
	for obj, val := range binds {
		var pos token.Pos
		if obj != nil {
			pos = obj.Pos()
		}
		pairs = append(pairs, pair{pos: pos, val: val})
	}
	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i].pos != pairs[j].pos {
			return pairs[i].pos < pairs[j].pos
		}
		return pairs[i].val < pairs[j].val
	})
	var b strings.Builder
	for i, p := range pairs {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.Itoa(int(p.pos)))
		b.WriteByte('=')
		b.WriteString(strconv.Itoa(p.val))
	}
	return b.String()
}

func cloneStatusBinds(m map[types.Object]int) map[types.Object]int {
	if len(m) == 0 {
		return nil
	}
	out := make(map[types.Object]int, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func joinStatusBinds(a, b map[types.Object]int) map[types.Object]int {
	if len(a) == 0 || len(b) == 0 {
		return nil
	}
	var out map[types.Object]int
	for k, va := range a {
		vb, ok := b[k]
		if !ok || va != vb {
			continue
		}
		if out == nil {
			out = map[types.Object]int{}
		}
		out[k] = va
	}
	return out
}

func (in *inspector) restoreStatusBinds(src map[types.Object]int) {
	if in.statusBinds == nil {
		return
	}
	for k := range in.statusBinds {
		delete(in.statusBinds, k)
	}
	for k, v := range src {
		in.statusBinds[k] = v
	}
}

func (in *inspector) invalidateStatusExpr(expr ast.Expr) {
	if in.statusBinds == nil || in.pkg == nil || in.pkg.TypesInfo == nil || expr == nil {
		return
	}
	ident, ok := unparen(expr).(*ast.Ident)
	if !ok {
		return
	}
	obj := in.pkg.TypesInfo.ObjectOf(ident)
	if obj == nil {
		return
	}
	delete(in.statusBinds, obj)
}

// invalidateAddrTaken drops binds for identifiers whose address is taken in
// expr. Arbitrary sub-expressions (nested calls, composite literals) are
// scanned without handleCall so Write/Set/etc. early returns still see &code.
// Nested FuncLits are scanned for assignments to captured error variables.
func (in *inspector) invalidateAddrTaken(expr ast.Expr) {
	if expr == nil {
		return
	}
	ast.Inspect(expr, func(n ast.Node) bool {
		switch e := n.(type) {
		case *ast.FuncLit:
			in.invalidateCapturedErrNil(e)
			in.invalidateCapturedQueryValues(e)
			return false
		case *ast.UnaryExpr:
			if e.Op == token.AND {
				in.invalidateStatusExpr(e.X)
				in.invalidateErrNilExpr(e.X)
				in.invalidateQueryValueVar(e.X)
			}
		}
		return true
	})
}

func (in *inspector) invalidateErrNilExpr(expr ast.Expr) {
	if in.errAlwaysNil == nil || in.pkg == nil || in.pkg.TypesInfo == nil || expr == nil {
		return
	}
	ident, ok := unparen(expr).(*ast.Ident)
	if !ok {
		return
	}
	obj := in.pkg.TypesInfo.ObjectOf(ident)
	if obj == nil {
		return
	}
	delete(in.errAlwaysNil, obj)
}

func (in *inspector) invalidateCapturedErrNil(lit *ast.FuncLit) {
	if lit == nil || lit.Body == nil {
		return
	}
	ast.Inspect(lit.Body, func(n ast.Node) bool {
		if n == nil {
			return false
		}
		as, ok := n.(*ast.AssignStmt)
		if !ok {
			return true
		}
		for _, lhs := range as.Lhs {
			in.invalidateErrNilExpr(lhs)
		}
		return true
	})
}

// invalidateArgIntExpr drops PR #67 call-site integer bindings for the
// identifier in expr, mirroring invalidateStatusExpr for statusBinds, so an
// address-taken, incremented, or ranged-over bound parameter is not resolved
// from a stale argInts entry.
func (in *inspector) invalidateArgIntExpr(expr ast.Expr) {
	if in.pkg == nil || in.pkg.TypesInfo == nil || expr == nil {
		return
	}
	ident, ok := unparen(expr).(*ast.Ident)
	if !ok {
		return
	}
	obj := in.pkg.TypesInfo.ObjectOf(ident)
	if obj == nil {
		return
	}
	delete(in.argInts, obj)
	delete(in.argIntChoices, obj)
}

// invalidateArgIntAddrTaken drops PR #67 integer bindings for identifiers whose
// address is taken anywhere in expr (including composite literals), mirroring
// invalidateAddrTaken.
func (in *inspector) invalidateArgIntAddrTaken(expr ast.Expr) {
	if expr == nil {
		return
	}
	ast.Inspect(expr, func(n ast.Node) bool {
		switch e := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.UnaryExpr:
			if e.Op == token.AND {
				in.invalidateArgIntExpr(e.X)
			}
		}
		return true
	})
}

// dropArgIntsInvalidatedIn removes PR #67 integer bindings for objects that
// were bound in the shared status-bind map before a directly invoked closure
// ran and are no longer bound afterwards (the closure assigned or took the
// address of a captured helper parameter).
func (in *inspector) dropArgIntsInvalidatedIn(before map[types.Object]int) {
	for obj := range before {
		if _, ok := in.statusBinds[obj]; ok {
			continue
		}
		delete(in.argInts, obj)
		delete(in.argIntChoices, obj)
	}
}
