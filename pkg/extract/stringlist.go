package extract

import (
	"go/ast"
	"go/token"
	"go/types"
	"net/http"

	"golang.org/x/tools/go/packages"
)

// maxStringListLen bounds the expansion of keyed composite literals.
const maxStringListLen = 1024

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
	// Resolve every RHS against the pre-assignment state, then apply all
	// updates: parallel assignment evaluates all operands before writing
	// (a, b = b, a).
	type upd struct {
		lhs, rhs ast.Expr
		multi    bool
	}
	var ups []upd
	for i, lhs := range stmt.Lhs {
		var rhs ast.Expr
		multi := len(stmt.Rhs) == 1 && len(stmt.Lhs) > 1
		if len(stmt.Rhs) == 1 {
			rhs = stmt.Rhs[0]
		} else if i < len(stmt.Rhs) {
			rhs = stmt.Rhs[i]
		} else {
			continue
		}
		ups = append(ups, upd{lhs: lhs, rhs: rhs, multi: multi})
	}
	resolved := make([]stringListValue, len(ups))
	for i, u := range ups {
		if u.multi {
			continue
		}
		resolved[i] = in.evalStringListValue(u.rhs)
	}
	appended := stmt.Tok == token.ASSIGN && appendMayMutateArgs(stmt)
	for i, u := range ups {
		in.applyStringListUpdateResolved(u.lhs, u.rhs, resolved[i], u.multi, appended)
	}
}

func (in *inspector) recordStringListValueSpec(vs *ast.ValueSpec) {
	if vs == nil || len(vs.Values) == 0 {
		return
	}
	type upd struct {
		lhs, rhs ast.Expr
		multi    bool
	}
	var ups []upd
	for i, name := range vs.Names {
		var rhs ast.Expr
		multi := len(vs.Values) == 1 && len(vs.Names) > 1
		if len(vs.Values) == 1 {
			rhs = vs.Values[0]
		} else if i < len(vs.Values) {
			rhs = vs.Values[i]
		} else {
			continue
		}
		ups = append(ups, upd{lhs: name, rhs: rhs, multi: multi})
	}
	resolved := make([]stringListValue, len(ups))
	for i, u := range ups {
		if u.multi {
			continue
		}
		resolved[i] = in.evalStringListValue(u.rhs)
	}
	for i, u := range ups {
		in.applyStringListUpdateResolved(u.lhs, u.rhs, resolved[i], u.multi, false)
	}
}

// stringListValue is a string list resolved from an RHS before assignment.
type stringListValue struct {
	list []string
	ok   bool
	// alias is the slice variable whose storage the RHS shares, if any.
	alias types.Object
	// stores are the possible backing identities of alias before the assignment.
	stores []types.Object
}

func (in *inspector) evalStringListValue(rhs ast.Expr) stringListValue {
	var v stringListValue
	if list, ok := in.compositeStringList(rhs); ok {
		v.list, v.ok = list, true
	} else if list, ok := in.resolveStringList(rhs); ok {
		v.list, v.ok = copyStringList(list), true
	}
	v.alias = in.sliceAliasSource(rhs)
	if v.alias != nil {
		v.stores = storeListOf(in.stringListStores, v.alias)
	}
	return v
}

// appendMayMutateArgs reports whether stmt is an append assignment, which can
// rewrite the backing array shared with aliases of the destination.
func appendMayMutateArgs(stmt *ast.AssignStmt) bool {
	if stmt == nil || len(stmt.Rhs) != 1 {
		return false
	}
	call, ok := unparen(stmt.Rhs[0]).(*ast.CallExpr)
	if !ok {
		return false
	}
	id, ok := unparen(call.Fun).(*ast.Ident)
	return ok && id.Name == "append"
}

func (in *inspector) applyStringListUpdateResolved(lhs, rhs ast.Expr, v stringListValue, multi, appended bool) {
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
		if in.stringLists == nil {
			in.stringLists = map[types.Object][]string{}
		}
		if appended {
			// append may rewrite the backing array shared with aliases.
			for _, o := range in.stringListStoresOf(obj) {
				in.stringLists[o] = nil
			}
		}
		if multi || !v.ok {
			in.stringLists[obj] = nil
		} else {
			in.stringLists[obj] = v.list
		}
		shares := !multi && v.alias != nil && len(v.stores) > 0 && in.isStringSliceObject(obj) && in.isStringSliceObject(v.alias)
		if shares {
			in.setStringListStoreList(obj, v.stores)
			// A slice expression (names[a:b]) shares storage but shifts
			// indexes, so only a plain identifier alias keeps contents
			// that indexed reads can use. Both still share invalidation.
			if _, isSlice := unparen(rhs).(*ast.SliceExpr); isSlice {
				in.stringLists[obj] = nil
			}
		} else {
			// Fresh storage (composite literal, call result, unknown).
			in.setStringListStore(obj, obj)
		}
	case *ast.IndexExpr:
		in.invalidateStringListExpr(e.X)
	case *ast.SliceExpr:
		in.invalidateStringListExpr(e.X)
	}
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
	in.invalidateStringListObject(obj)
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
	byIndex := map[int]string{}
	maxIdx := -1
	idx := 0
	for _, elt := range lit.Elts {
		if kv, ok := elt.(*ast.KeyValueExpr); ok {
			n, iok := in.p.intValue(pkg, kv.Key)
			if !iok || n < 0 {
				return nil, false
			}
			idx = n
			elt = kv.Value
		}
		s, ok := in.p.stringValue(pkg, elt)
		if !ok {
			return nil, false
		}
		byIndex[idx] = s
		if idx > maxIdx {
			maxIdx = idx
		}
		idx++
	}
	if maxIdx >= maxStringListLen {
		return nil, false
	}
	out := make([]string, maxIdx+1)
	for i, s := range byIndex {
		out[i] = s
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
		in.addParams([]Param{
			{Name: key, In: loc, Required: required, Schema: &Schema{Type: "string"}},
		})
	}
	// A range binding is the identifier's current value, so it takes
	// precedence over the scalar initializer recorded by stringValue.
	if keys, ok := in.resolvedStringKeys(expr); ok && in.isRangeBoundIdent(expr) {
		for _, s := range keys {
			emit(s)
		}
		return
	}
	if loc == InHeader && in.bindHeaderStrings {
		// Bound names from HTTP context helpers such as Header(k string).
		if s, ok := in.queryArgString(expr); ok {
			emit(s)
			return
		}
	} else if s, ok := in.p.stringValue(in.pkg, expr); ok {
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

// isRangeBoundIdent reports whether expr is an identifier currently bound by
// a range clause.
func (in *inspector) isRangeBoundIdent(expr ast.Expr) bool {
	id, ok := unparen(expr).(*ast.Ident)
	if !ok || id.Name == "" || id.Name == "_" || in.pkg == nil || in.pkg.TypesInfo == nil || in.rangeLists == nil {
		return false
	}
	obj := in.pkg.TypesInfo.ObjectOf(id)
	if obj == nil {
		return false
	}
	list, present := in.rangeLists[obj]
	return present && list != nil
}

func (in *inspector) emitHeaderKeys(expr ast.Expr) {
	in.emitParamKeys(expr, InHeader, true, false)
}

func (in *inspector) emitQueryKeys(expr ast.Expr) {
	// A range binding is the identifier's current value, so it takes
	// precedence over an earlier scalar initializer.
	if keys, ok := in.resolvedStringKeys(expr); ok && in.isRangeBoundIdent(expr) {
		for _, s := range keys {
			if s != "" {
				in.addQueryParam(s)
			}
		}
		return
	}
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

// stringListStores maps a slice variable to the possible identities of the
// backing storage it may reference. A variable without an entry uses itself.
// Aliases (alias := names) share a store, so a write through one of them
// invalidates the tracked contents of every variable that may share storage.
// After a branch join a variable can retain several possible stores, the
// union of both sides. Parallel assignment (a, b = b, a) moves stores
// according to the pre-assignment state. Arrays are copied on assignment
// and never share.
type stringListStores = map[types.Object][]types.Object

func cloneStringListAliases(m stringListStores) stringListStores {
	if m == nil {
		return nil
	}
	out := make(stringListStores, len(m))
	for k, v := range m {
		out[k] = copyStoreList(v)
	}
	return out
}

func copyStoreList(s []types.Object) []types.Object {
	if s == nil {
		return nil
	}
	return append([]types.Object(nil), s...)
}

func storeListOf(m stringListStores, obj types.Object) []types.Object {
	if obj == nil {
		return nil
	}
	if s, ok := m[obj]; ok && len(s) > 0 {
		return copyStoreList(s)
	}
	return []types.Object{obj}
}

func storeSetOf(m stringListStores, obj types.Object) map[types.Object]bool {
	out := map[types.Object]bool{}
	if obj == nil {
		return out
	}
	if s, ok := m[obj]; ok && len(s) > 0 {
		for _, x := range s {
			if x != nil {
				out[x] = true
			}
		}
	}
	if len(out) == 0 {
		out[obj] = true
	}
	return out
}

func storeSetsEqual(a, b map[types.Object]bool) bool {
	if len(a) != len(b) {
		return false
	}
	for k := range a {
		if !b[k] {
			return false
		}
	}
	return true
}

func unionStoreSets(a, b map[types.Object]bool) map[types.Object]bool {
	out := make(map[types.Object]bool, len(a)+len(b))
	for k := range a {
		out[k] = true
	}
	for k := range b {
		out[k] = true
	}
	return out
}

func storeSetsIntersect(a, b map[types.Object]bool) bool {
	if len(a) > len(b) {
		a, b = b, a
	}
	for k := range a {
		if b[k] {
			return true
		}
	}
	return false
}

func storeSetList(s map[types.Object]bool) []types.Object {
	if len(s) == 0 {
		return nil
	}
	out := make([]types.Object, 0, len(s))
	for o := range s {
		out = append(out, o)
	}
	return out
}

func uniqStoreList(stores []types.Object) []types.Object {
	seen := map[types.Object]bool{}
	var out []types.Object
	for _, s := range stores {
		if s == nil || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}

// joinStringListState joins tracked lists and store identities at a branch
// join. Each variable keeps the union of possible stores from both branches
// so a later write through an alias invalidates every variable that may
// share storage. Conflicting store identities also drop the list binding.
func joinStringListState(la, lb map[types.Object][]string, aa, ab stringListStores) (map[types.Object][]string, stringListStores) {
	lists := joinStringListMap(la, lb)
	stores := stringListStores{}
	seen := map[types.Object]bool{}
	for _, m := range []stringListStores{aa, ab} {
		for obj := range m {
			seen[obj] = true
		}
	}
	for obj := range seen {
		sa, sb := storeSetOf(aa, obj), storeSetOf(ab, obj)
		if !storeSetsEqual(sa, sb) {
			if lists == nil {
				lists = map[types.Object][]string{}
			}
			lists[obj] = nil
		}
		union := storeSetList(unionStoreSets(sa, sb))
		if len(union) == 0 || (len(union) == 1 && union[0] == obj) {
			continue
		}
		stores[obj] = union
	}
	if len(stores) == 0 {
		stores = nil
	}
	return lists, stores
}

func (in *inspector) setStringListStore(obj, store types.Object) {
	if store == nil {
		in.setStringListStoreList(obj, nil)
		return
	}
	in.setStringListStoreList(obj, []types.Object{store})
}

func (in *inspector) setStringListStoreList(obj types.Object, stores []types.Object) {
	if obj == nil {
		return
	}
	cleaned := uniqStoreList(stores)
	if len(cleaned) == 0 || (len(cleaned) == 1 && cleaned[0] == obj) {
		delete(in.stringListStores, obj)
		return
	}
	if in.stringListStores == nil {
		in.stringListStores = stringListStores{}
	}
	in.stringListStores[obj] = cleaned
}

// stringListStoresOf returns the other variables that may share obj's storage.
func (in *inspector) stringListStoresOf(obj types.Object) []types.Object {
	if obj == nil {
		return nil
	}
	want := storeSetOf(in.stringListStores, obj)
	if len(want) == 0 {
		return nil
	}
	seen := map[types.Object]bool{obj: true}
	var out []types.Object
	add := func(o types.Object) {
		if o == nil || seen[o] {
			return
		}
		if !storeSetsIntersect(storeSetOf(in.stringListStores, o), want) {
			return
		}
		seen[o] = true
		out = append(out, o)
	}
	for s := range want {
		add(s)
	}
	for o := range in.stringListStores {
		add(o)
	}
	for o := range in.stringLists {
		add(o)
	}
	return out
}

func (in *inspector) isStringSliceObject(obj types.Object) bool {
	if obj == nil || obj.Type() == nil {
		return false
	}
	sl, ok := obj.Type().Underlying().(*types.Slice)
	return ok && isStringType(sl.Elem())
}

// sliceAliasSource returns the slice variable whose storage rhs shares, for
// rhs forms alias := names and alias := names[low:high] (with optional max).
func (in *inspector) sliceAliasSource(rhs ast.Expr) types.Object {
	if in.pkg == nil || in.pkg.TypesInfo == nil {
		return nil
	}
	rhs = unparen(rhs)
	if sl, ok := rhs.(*ast.SliceExpr); ok {
		rhs = unparen(sl.X)
	}
	id, ok := rhs.(*ast.Ident)
	if !ok {
		return nil
	}
	return in.pkg.TypesInfo.ObjectOf(id)
}

// invalidateStringListObject marks obj and every slice alias of obj as having
// unknown contents.
func (in *inspector) invalidateStringListObject(obj types.Object) {
	if obj == nil {
		return
	}
	if in.stringLists == nil {
		in.stringLists = map[types.Object][]string{}
	}
	in.stringLists[obj] = nil
	for _, o := range in.stringListStoresOf(obj) {
		in.stringLists[o] = nil
	}
}

// invalidateRangeListExpr marks the range binding of an identifier assigned
// by an = range as invalid (nil) rather than leaving an earlier binding.
func (in *inspector) invalidateRangeListExpr(expr ast.Expr) {
	id, ok := unparen(expr).(*ast.Ident)
	if !ok || id.Name == "_" || in.pkg == nil || in.pkg.TypesInfo == nil || in.rangeLists == nil {
		return
	}
	obj := in.pkg.TypesInfo.ObjectOf(id)
	if obj == nil {
		return
	}
	if _, present := in.rangeLists[obj]; !present {
		return
	}
	in.rangeLists[obj] = nil
}
