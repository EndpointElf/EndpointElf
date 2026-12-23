package extract

import (
	"go/ast"
	"go/types"
	"net/http"

	"golang.org/x/tools/go/packages"
)

func cloneStringListMap(m map[types.Object][]string) map[types.Object][]string {
	if m == nil {
		return nil
	}
	out := make(map[types.Object][]string, len(m))
	for k, v := range m {
		out[k] = copyStringList(v)
	}
	return out
}

func copyStringList(s []string) []string {
	if s == nil {
		return nil
	}
	return append([]string(nil), s...)
}

func equalStringList(a, b []string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// joinStringListMap keeps a binding when either side still has it. Conflicting
// concrete lists or an invalidation (nil) on either side drop the binding.
func joinStringListMap(a, b map[types.Object][]string) map[types.Object][]string {
	if a == nil && b == nil {
		return nil
	}
	if a == nil {
		return cloneStringListMap(b)
	}
	if b == nil {
		return cloneStringListMap(a)
	}
	out := cloneStringListMap(a)
	for k, vb := range b {
		va, ok := out[k]
		if !ok {
			out[k] = copyStringList(vb)
			continue
		}
		if va == nil || vb == nil || !equalStringList(va, vb) {
			out[k] = nil
			continue
		}
	}
	return out
}

func (in *inspector) recordStringListAssign(stmt *ast.AssignStmt) {
	if stmt == nil || len(stmt.Lhs) == 0 || len(stmt.Rhs) == 0 {
		return
	}
	for i, lhs := range stmt.Lhs {
		var rhs ast.Expr
		if len(stmt.Rhs) == 1 {
			rhs = stmt.Rhs[0]
		} else if i < len(stmt.Rhs) {
			rhs = stmt.Rhs[i]
		} else {
			continue
		}
		in.applyStringListUpdate(lhs, rhs)
	}
}

func (in *inspector) recordStringListValueSpec(vs *ast.ValueSpec) {
	if vs == nil || len(vs.Values) == 0 {
		return
	}
	for i, name := range vs.Names {
		var rhs ast.Expr
		if len(vs.Values) == 1 {
			rhs = vs.Values[0]
		} else if i < len(vs.Values) {
			rhs = vs.Values[i]
		} else {
			continue
		}
		in.applyStringListUpdate(name, rhs)
	}
}

func (in *inspector) applyStringListUpdate(lhs, rhs ast.Expr) {
	lhs = unparen(lhs)
	switch e := lhs.(type) {
	case *ast.Ident:
		if e.Name == "" || e.Name == "_" || in.pkg == nil || in.pkg.TypesInfo == nil {
			return
		}
		obj := in.pkg.TypesInfo.ObjectOf(e)
		if obj == nil {
			return
		}
		if in.rangeLists != nil {
			delete(in.rangeLists, obj)
		}
		in.setStringList(obj, rhs)
	case *ast.IndexExpr:
		in.invalidateStringListExpr(e.X)
	}
}

func (in *inspector) setStringList(obj types.Object, rhs ast.Expr) {
	if obj == nil {
		return
	}
	if in.stringLists == nil {
		in.stringLists = map[types.Object][]string{}
	}
	if list, ok := in.compositeStringList(rhs); ok {
		in.stringLists[obj] = list
		return
	}
	if list, ok := in.resolveStringList(rhs); ok {
		in.stringLists[obj] = copyStringList(list)
		return
	}
	in.stringLists[obj] = nil
}

func (in *inspector) invalidateStringListExpr(expr ast.Expr) {
	ident, ok := unparen(expr).(*ast.Ident)
	if !ok || ident.Name == "_" || in.pkg == nil || in.pkg.TypesInfo == nil {
		return
	}
	obj := in.pkg.TypesInfo.ObjectOf(ident)
	if obj == nil {
		return
	}
	if in.stringLists == nil {
		in.stringLists = map[types.Object][]string{}
	}
	in.stringLists[obj] = nil
}

func (in *inspector) bindRangeStringList(s *ast.RangeStmt) types.Object {
	if s == nil || s.Value == nil || in.pkg == nil || in.pkg.TypesInfo == nil {
		return nil
	}
	id, ok := unparen(s.Value).(*ast.Ident)
	if !ok || id.Name == "" || id.Name == "_" {
		return nil
	}
	list, ok := in.resolveStringList(s.X)
	if !ok || list == nil {
		return nil
	}
	obj := in.pkg.TypesInfo.ObjectOf(id)
	if obj == nil {
		return nil
	}
	if in.rangeLists == nil {
		in.rangeLists = map[types.Object][]string{}
	}
	in.rangeLists[obj] = copyStringList(list)
	return obj
}

func (in *inspector) unbindRangeStringList(obj types.Object) {
	if obj == nil || in.rangeLists == nil {
		return
	}
	delete(in.rangeLists, obj)
}

func (in *inspector) compositeStringList(expr ast.Expr) ([]string, bool) {
	return in.compositeStringListIn(in.pkg, expr)
}

func (in *inspector) compositeStringListIn(pkg *packages.Package, expr ast.Expr) ([]string, bool) {
	if expr == nil {
		return nil, false
	}
	lit, ok := unparen(expr).(*ast.CompositeLit)
	if !ok {
		return nil, false
	}
	if !isStringListComposite(pkg, lit) {
		return nil, false
	}
	out := make([]string, 0, len(lit.Elts))
	for _, elt := range lit.Elts {
		if kv, ok := elt.(*ast.KeyValueExpr); ok {
			elt = kv.Value
		}
		s, ok := in.p.stringValue(pkg, elt)
		if !ok {
			return nil, false
		}
		out = append(out, s)
	}
	return out, true
}

func isStringListComposite(pkg *packages.Package, lit *ast.CompositeLit) bool {
	if pkg != nil && pkg.TypesInfo != nil {
		return isStringSliceOrArray(typeOfLit(pkg, lit))
	}
	return lit.Type == nil
}

func typeOfLit(pkg *packages.Package, lit *ast.CompositeLit) types.Type {
	if pkg == nil || pkg.TypesInfo == nil || lit == nil {
		return nil
	}
	if tv, ok := pkg.TypesInfo.Types[lit]; ok {
		return tv.Type
	}
	return nil
}

func isStringSliceOrArray(t types.Type) bool {
	if t == nil {
		return false
	}
	switch ut := t.Underlying().(type) {
	case *types.Slice:
		return isStringType(ut.Elem())
	case *types.Array:
		return isStringType(ut.Elem())
	}
	return false
}

func (in *inspector) resolveStringList(expr ast.Expr) ([]string, bool) {
	if expr == nil {
		return nil, false
	}
	expr = unparen(expr)
	if list, ok := in.compositeStringListIn(in.pkg, expr); ok {
		return list, true
	}
	if in.pkg == nil || in.pkg.TypesInfo == nil {
		return nil, false
	}
	obj := in.p.objectOf(in.pkg, expr)
	if obj == nil {
		return nil, false
	}
	if in.stringLists != nil {
		if list, present := in.stringLists[obj]; present {
			if list == nil {
				return nil, false
			}
			return list, true
		}
	}
	if !isPackageLevel(obj) {
		return nil, false
	}
	inits := in.p.varInits[obj]
	if len(inits) != 1 {
		return nil, false
	}
	initPkg := in.p.pkgOf(obj)
	if initPkg == nil {
		initPkg = in.pkg
	}
	return in.compositeStringListIn(initPkg, inits[0].expr)
}

func (in *inspector) resolvedStringKeys(expr ast.Expr) ([]string, bool) {
	if expr == nil {
		return nil, false
	}
	expr = unparen(expr)
	if id, ok := expr.(*ast.Ident); ok && id.Name != "" && id.Name != "_" && in.pkg != nil && in.pkg.TypesInfo != nil {
		if obj := in.pkg.TypesInfo.ObjectOf(id); obj != nil && in.rangeLists != nil {
			if list, ok := in.rangeLists[obj]; ok && list != nil {
				return list, true
			}
		}
	}
	if idx, ok := expr.(*ast.IndexExpr); ok {
		list, ok := in.resolveStringList(idx.X)
		if !ok || list == nil {
			return nil, false
		}
		if n, iok := in.p.intValue(in.pkg, idx.Index); iok {
			if n < 0 || n >= len(list) {
				return nil, false
			}
			return []string{list[n]}, true
		}
		return list, true
	}
	return nil, false
}

func (in *inspector) emitParamKeys(expr ast.Expr, loc string, canonicalize, required bool) {
	emit := func(key string) {
		if key == "" {
			return
		}
		if canonicalize {
			key = http.CanonicalHeaderKey(key)
		}
		if loc == InQuery {
			in.addQueryParam(key)
			return
		}
		in.params = mergeParams(in.params, []Param{
			{Name: key, In: loc, Required: required, Schema: &Schema{Type: "string"}},
		})
	}
	if s, ok := in.p.stringValue(in.pkg, expr); ok {
		emit(s)
		return
	}
	keys, ok := in.resolvedStringKeys(expr)
	if !ok {
		return
	}
	for _, s := range keys {
		emit(s)
	}
}

func (in *inspector) emitHeaderKeys(expr ast.Expr) {
	in.emitParamKeys(expr, InHeader, true, false)
}

func (in *inspector) emitQueryKeys(expr ast.Expr) {
	// queryArgString resolves literals/constants and string names bound from
	// the call site inside url.Values wrapper helpers (PR #68).
	if s, ok := in.queryArgString(expr); ok {
		if s != "" {
			in.addQueryParam(s)
		}
		return
	}
	in.emitParamKeys(expr, InQuery, false, false)
}

func (in *inspector) emitPathKeys(expr ast.Expr) {
	in.emitParamKeys(expr, InPath, false, true)
}
