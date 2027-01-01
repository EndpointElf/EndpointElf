package extract

import (
	"go/ast"
	"go/token"
	"go/types"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/tools/go/packages"
)

// typeSubst maps a generic helper's type parameters to the concrete types
// observed at a call site (jsonResponse[Status] → T=Status).
type typeSubst struct {
	m map[*types.TypeParam]types.Type
}

func (s *typeSubst) empty() bool {
	return s == nil || len(s.m) == 0
}

func (s *typeSubst) lookup(tp *types.TypeParam) (types.Type, bool) {
	if s.empty() || tp == nil {
		return nil, false
	}
	t, ok := s.m[tp]
	return t, ok
}

// unwrapInstantiation peels f[T] / f[A, B] so the underlying ident or selector
// can be resolved. jsonResponse[Status](w, x) has Fun as an IndexExpr.
func unwrapInstantiation(expr ast.Expr) ast.Expr {
	expr = unparen(expr)
	for {
		switch e := expr.(type) {
		case *ast.IndexExpr:
			expr = unparen(e.X)
		case *ast.IndexListExpr:
			expr = unparen(e.X)
		default:
			return expr
		}
	}
}

// unwrapGenericInstantiation is unwrapInstantiation restricted to index
// expressions that types.Info records as generic instantiations. A runtime
// index such as fns[0] (calling a function stored in a slice) is left intact so
// it is not mistaken for the indexed function itself.
func unwrapGenericInstantiation(pkg *packages.Package, expr ast.Expr) ast.Expr {
	expr = unparen(expr)
	for {
		var x ast.Expr
		switch e := expr.(type) {
		case *ast.IndexExpr:
			x = e.X
		case *ast.IndexListExpr:
			x = e.X
		default:
			return expr
		}
		if !isGenericInstantiation(pkg, x) {
			return expr
		}
		expr = unparen(x)
	}
}

// isGenericInstantiation reports whether x (the indexed operand of an index
// expression) names a generic function or type recorded in TypesInfo.Instances.
func isGenericInstantiation(pkg *packages.Package, x ast.Expr) bool {
	if pkg == nil || pkg.TypesInfo == nil || pkg.TypesInfo.Instances == nil {
		return false
	}
	var id *ast.Ident
	switch b := unparen(x).(type) {
	case *ast.Ident:
		id = b
	case *ast.SelectorExpr:
		id = b.Sel
	case *ast.IndexExpr, *ast.IndexListExpr:
		return isGenericInstantiation(pkg, indexOperand(b))
	}
	if id == nil {
		return false
	}
	_, ok := pkg.TypesInfo.Instances[id]
	return ok
}

func indexOperand(e ast.Expr) ast.Expr {
	switch x := e.(type) {
	case *ast.IndexExpr:
		return x.X
	case *ast.IndexListExpr:
		return x.X
	}
	return e
}

// substForInstantiation builds the substitution for an instantiated generic
// function reference such as handler[Item] used as a value (a registered
// handler), which never passes through substForCall.
func substForInstantiation(pkg *packages.Package, expr ast.Expr) *typeSubst {
	e := unparen(expr)
	switch e.(type) {
	case *ast.IndexExpr, *ast.IndexListExpr:
	default:
		return nil
	}
	base := unwrapGenericInstantiation(pkg, e)
	if base == e {
		return nil
	}
	args := instanceTypeArgs(pkg, base)
	if len(args) == 0 {
		return nil
	}
	fn := calleeFunc(pkg, base)
	sig := originSignature(fn)
	if sig == nil || sig.TypeParams() == nil || sig.TypeParams().Len() == 0 {
		return nil
	}
	tparams := sig.TypeParams()
	subst := &typeSubst{m: map[*types.TypeParam]types.Type{}}
	for i := 0; i < tparams.Len() && i < len(args); i++ {
		if args[i] != nil {
			subst.m[tparams.At(i)] = args[i]
		}
	}
	if len(subst.m) == 0 {
		return nil
	}
	return subst
}

func inspectKeySuffix(h resolvedHandler) string {
	var b strings.Builder
	if sk := substKey(h.subst); sk != "" {
		b.WriteByte(':')
		b.WriteString(sk)
	}
	if h.inheritedStatus != 0 {
		b.WriteString(":s")
		b.WriteString(strconv.Itoa(h.inheritedStatus))
	}
	if len(h.inheritedStatuses) > 0 {
		codes := cloneInts(h.inheritedStatuses)
		sort.Ints(codes)
		// ":S" is distinct from inheritedStatus's ":s" so a single committed
		// code and a one-element choices set cannot collide.
		b.WriteString(":S")
		for i, c := range codes {
			if i > 0 {
				b.WriteByte(',')
			}
			b.WriteString(strconv.Itoa(c))
		}
	}
	if h.inheritedBody {
		b.WriteString(":b")
	}
	if fp := wrapFieldsKey(h.writerWrapFields); fp != "" {
		b.WriteString(":ww")
		b.WriteString(fp)
	}
	if fp := wrapFieldsKey(h.readerWrapFields); fp != "" {
		b.WriteString(":rw")
		b.WriteString(fp)
	}
	if h.inheritedContentType != "" {
		b.WriteString(":ct")
		b.WriteString(h.inheritedContentType)
	}
	if fp := handlerArgsFingerprint(h.handlerArgs); fp != "" {
		b.WriteString(":h")
		b.WriteString(fp)
	}
	return b.String()
}

func handlerArgsFingerprint(m map[types.Object]handlerArgBind) string {
	if len(m) == 0 {
		return ""
	}
	type pair struct {
		param token.Pos
		arg   token.Pos
	}
	pairs := make([]pair, 0, len(m))
	for obj, b := range m {
		var param token.Pos
		if obj != nil {
			param = obj.Pos()
		}
		var arg token.Pos
		if b.expr != nil {
			arg = b.expr.Pos()
		}
		pairs = append(pairs, pair{param: param, arg: arg})
	}
	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i].param != pairs[j].param {
			return pairs[i].param < pairs[j].param
		}
		return pairs[i].arg < pairs[j].arg
	})
	var b strings.Builder
	for i, p := range pairs {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.Itoa(int(p.param)))
		b.WriteByte('=')
		b.WriteString(strconv.Itoa(int(p.arg)))
	}
	return b.String()
}

func substKey(s *typeSubst) string {
	if s.empty() {
		return ""
	}
	type pair struct {
		k string
		v string
	}
	pairs := make([]pair, 0, len(s.m))
	for tp, t := range s.m {
		pairs = append(pairs, pair{k: typeParamKey(tp), v: typeKey(t)})
	}
	sort.Slice(pairs, func(i, j int) bool { return pairs[i].k < pairs[j].k })
	var b strings.Builder
	for i, p := range pairs {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(p.k)
		b.WriteByte('=')
		b.WriteString(p.v)
	}
	return b.String()
}

func typeParamKey(tp *types.TypeParam) string {
	if tp == nil {
		return "?"
	}
	obj := tp.Obj()
	pkg := ""
	name := ""
	if obj != nil {
		name = obj.Name()
		if obj.Pkg() != nil {
			pkg = obj.Pkg().Path()
		}
	}
	return pkg + "." + name + "#" + strconv.Itoa(tp.Index())
}

func typeKey(t types.Type) string {
	if t == nil {
		return ""
	}
	return types.TypeString(normalizeTypeForKey(t), func(p *types.Package) string {
		if p == nil {
			return ""
		}
		return p.Path()
	})
}

// universeAnyType is the predeclared `any` type. TypeString of this value is
// "any" on both go1.26 (plain empty interface) and go1.27 (alias).
func universeAnyType() types.Type {
	if obj := types.Universe.Lookup("any"); obj != nil && obj.Type() != nil {
		return obj.Type()
	}
	iface := types.NewInterfaceType(nil, nil)
	iface.Complete()
	return iface
}

func isUnnamedEmptyInterface(t types.Type) bool {
	if t == nil {
		return false
	}
	iface, ok := types.Unalias(t).(*types.Interface)
	return ok && iface.Empty()
}

// normalizeTypeForKey rewrites unnamed empty interfaces (and aliases of them,
// including predeclared `any` after Unalias on go1.27) to universe `any` so
// TypeString is stable across Go versions. Named empty interfaces are left
// intact so SourceData stays distinct from any.
func normalizeTypeForKey(t types.Type) types.Type {
	if t == nil {
		return nil
	}
	switch t := t.(type) {
	case *types.Alias:
		if isUnnamedEmptyInterface(t) {
			return universeAnyType()
		}
		return t
	case *types.Interface:
		if t.Empty() {
			return universeAnyType()
		}
		return t
	case *types.Pointer:
		elem := normalizeTypeForKey(t.Elem())
		if elem == t.Elem() {
			return t
		}
		return types.NewPointer(elem)
	case *types.Slice:
		elem := normalizeTypeForKey(t.Elem())
		if elem == t.Elem() {
			return t
		}
		return types.NewSlice(elem)
	case *types.Array:
		elem := normalizeTypeForKey(t.Elem())
		if elem == t.Elem() {
			return t
		}
		return types.NewArray(elem, t.Len())
	case *types.Map:
		k := normalizeTypeForKey(t.Key())
		v := normalizeTypeForKey(t.Elem())
		if k == t.Key() && v == t.Elem() {
			return t
		}
		return types.NewMap(k, v)
	case *types.Named:
		targs := t.TypeArgs()
		if targs == nil || targs.Len() == 0 {
			return t
		}
		args := make([]types.Type, targs.Len())
		changed := false
		for i := 0; i < targs.Len(); i++ {
			args[i] = normalizeTypeForKey(targs.At(i))
			if args[i] != targs.At(i) {
				changed = true
			}
		}
		if !changed {
			return t
		}
		inst, err := types.Instantiate(nil, t.Origin(), args, false)
		if err != nil || inst == nil {
			return t
		}
		return inst
	default:
		return t
	}
}

func typeListSlice(list *types.TypeList) []types.Type {
	if list == nil {
		return nil
	}
	out := make([]types.Type, list.Len())
	for i := 0; i < list.Len(); i++ {
		out[i] = list.At(i)
	}
	return out
}

func namedTypeArgs(t types.Type) []types.Type {
	t = deref(types.Unalias(t))
	named, ok := t.(*types.Named)
	if !ok {
		return nil
	}
	return typeListSlice(named.TypeArgs())
}

func instanceTypeArgs(pkg *packages.Package, expr ast.Expr) []types.Type {
	if pkg == nil || pkg.TypesInfo == nil || pkg.TypesInfo.Instances == nil || expr == nil {
		return nil
	}
	expr = unwrapInstantiation(expr)
	var id *ast.Ident
	switch e := expr.(type) {
	case *ast.Ident:
		id = e
	case *ast.SelectorExpr:
		id = e.Sel
	}
	if id == nil {
		return nil
	}
	inst, ok := pkg.TypesInfo.Instances[id]
	if !ok {
		return nil
	}
	return typeListSlice(inst.TypeArgs)
}

func explicitTypeArgs(pkg *packages.Package, call *ast.CallExpr) []types.Type {
	if pkg == nil || pkg.TypesInfo == nil || call == nil {
		return nil
	}
	switch f := unparen(call.Fun).(type) {
	case *ast.IndexExpr:
		if t := pkg.TypesInfo.TypeOf(f.Index); t != nil {
			return []types.Type{t}
		}
	case *ast.IndexListExpr:
		out := make([]types.Type, 0, len(f.Indices))
		for _, ix := range f.Indices {
			if t := pkg.TypesInfo.TypeOf(ix); t != nil {
				out = append(out, t)
			} else {
				out = append(out, nil)
			}
		}
		return out
	}
	return nil
}

func calleeSignature(pkg *packages.Package, fun ast.Expr) *types.Signature {
	if fn := calleeFunc(pkg, fun); fn != nil {
		if sig, ok := fn.Type().(*types.Signature); ok {
			return sig
		}
	}
	if pkg == nil || pkg.TypesInfo == nil || fun == nil {
		return nil
	}
	fun = unwrapInstantiation(fun)
	if tv, ok := pkg.TypesInfo.Types[fun]; ok {
		if sig, ok := tv.Type.(*types.Signature); ok {
			return sig
		}
	}
	return nil
}

func calleeFunc(pkg *packages.Package, fun ast.Expr) *types.Func {
	if pkg == nil || pkg.TypesInfo == nil || fun == nil {
		return nil
	}
	fun = unwrapInstantiation(fun)
	if obj := pkg.TypesInfo.ObjectOf(identOf(fun)); obj != nil {
		if fn, ok := obj.(*types.Func); ok {
			return fn
		}
	}
	if sel, ok := fun.(*ast.SelectorExpr); ok {
		if fn := lookupMethod(typeOfPkg(pkg, sel.X), sel.Sel.Name); fn != nil {
			return fn
		}
	}
	return nil
}

// originSignature returns the declared (uninstantiated) signature of fn.
// Go 1.27's expandMethod nils RecvTypeParams on methods selected on an
// instantiated receiver; the origin still has the declared receiver type
// params referenced in the method body.
func originSignature(fn *types.Func) *types.Signature {
	if fn == nil {
		return nil
	}
	orig := fn.Origin()
	if orig == nil {
		orig = fn
	}
	sig, _ := orig.Type().(*types.Signature)
	return sig
}

func identOf(expr ast.Expr) *ast.Ident {
	switch e := unwrapInstantiation(expr).(type) {
	case *ast.Ident:
		return e
	case *ast.SelectorExpr:
		return e.Sel
	}
	return nil
}

// substForCall builds the type-parameter substitution for inspecting a callee
// against this call site. parent carries substitutions from an outer generic
// helper (wrap[T] → jsonResponse[T] with T already bound to Status).
func (p *Program) substForCall(pkg *packages.Package, call *ast.CallExpr, parent *typeSubst) *typeSubst {
	if call == nil || pkg == nil {
		return nil
	}
	fun := unwrapInstantiation(call.Fun)
	fn := calleeFunc(pkg, fun)
	instSig := calleeSignature(pkg, fun)
	bindSig := originSignature(fn)
	if bindSig == nil {
		bindSig = instSig
	}
	if bindSig == nil {
		return nil
	}

	subst := &typeSubst{m: map[*types.TypeParam]types.Type{}}

	if tparams := bindSig.TypeParams(); tparams != nil && tparams.Len() > 0 {
		args := instanceTypeArgs(pkg, fun)
		if len(args) == 0 {
			args = explicitTypeArgs(pkg, call)
		}
		if len(args) == 0 {
			// Infer from the selected signature so receiver type params
			// already substituted into params are not mistaken for the
			// method's own type params (they share Index() spaces).
			inferSig := instSig
			if inferSig == nil {
				inferSig = bindSig
			}
			args = inferTypeArgsFromCall(pkg, inferSig, call)
		}
		args = substTypes(args, parent)
		for i := 0; i < tparams.Len() && i < len(args); i++ {
			if args[i] != nil {
				subst.m[tparams.At(i)] = args[i]
			}
		}
	}

	if rparams := bindSig.RecvTypeParams(); rparams != nil && rparams.Len() > 0 {
		recvArgs := p.recvTypeArgs(pkg, fun, instSig, parent)
		for i := 0; i < rparams.Len() && i < len(recvArgs); i++ {
			if recvArgs[i] != nil {
				subst.m[rparams.At(i)] = recvArgs[i]
			}
		}
	}

	if len(subst.m) == 0 {
		return nil
	}
	return subst
}

// recvTypeArgs collects the receiver's type arguments at a method call.
// Prefer the receiver expression (h in h.JSON) so parent substitutions apply
// to helper[T] inside a generic method; fall back to the selected method's
// Recv().Type() (helper[Status] on 1.26 and 1.27, including embedded
// receivers). Do not use TypesInfo.Instances: that holds a generic
// function's type args, not the receiver's.
func (p *Program) recvTypeArgs(pkg *packages.Package, fun ast.Expr, instSig *types.Signature, parent *typeSubst) []types.Type {
	fun = unwrapInstantiation(fun)
	if sel, ok := fun.(*ast.SelectorExpr); ok {
		// Promoted method: the receiver expression is the outer type
		// (outer[Status, Item] embedding helper[B]); the selected method's
		// own receiver (helper[Item]) carries the right type arguments.
		if pkg != nil && pkg.TypesInfo != nil {
			if seln := pkg.TypesInfo.Selections[sel]; seln != nil && len(seln.Index()) > 1 {
				if fn, ok := seln.Obj().(*types.Func); ok {
					if sig, ok := fn.Type().(*types.Signature); ok && sig.Recv() != nil {
						return namedTypeArgs(substType(sig.Recv().Type(), parent))
					}
				}
			}
		}
		if args := namedTypeArgs(substType(p.typeOf(pkg, sel.X), parent)); len(args) > 0 {
			return args
		}
	}
	if instSig != nil && instSig.Recv() != nil {
		if args := namedTypeArgs(substType(instSig.Recv().Type(), parent)); len(args) > 0 {
			return args
		}
	}
	return nil
}

func inferTypeArgsFromCall(pkg *packages.Package, sig *types.Signature, call *ast.CallExpr) []types.Type {
	tparams := sig.TypeParams()
	if tparams == nil || tparams.Len() == 0 || call == nil {
		return nil
	}
	inferred := make([]types.Type, tparams.Len())
	params := sig.Params()
	args := call.Args
	n := params.Len()
	if len(args) < n {
		n = len(args)
	}
	for i := 0; i < n; i++ {
		bindTypeParam(params.At(i).Type(), typeOfPkg(pkg, args[i]), inferred)
	}
	return inferred
}

func typeOfPkg(pkg *packages.Package, expr ast.Expr) types.Type {
	if pkg == nil || pkg.TypesInfo == nil || expr == nil {
		return nil
	}
	if tv, ok := pkg.TypesInfo.Types[expr]; ok {
		return tv.Type
	}
	return nil
}

func bindTypeParam(param, arg types.Type, inferred []types.Type) {
	if param == nil || arg == nil {
		return
	}
	param = types.Unalias(param)
	arg = types.Unalias(arg)
	switch p := param.(type) {
	case *types.TypeParam:
		idx := p.Index()
		if idx >= 0 && idx < len(inferred) && inferred[idx] == nil {
			inferred[idx] = arg
		}
	case *types.Pointer:
		if a, ok := arg.(*types.Pointer); ok {
			bindTypeParam(p.Elem(), a.Elem(), inferred)
		} else {
			bindTypeParam(p.Elem(), arg, inferred)
		}
	case *types.Slice:
		if a, ok := arg.(*types.Slice); ok {
			bindTypeParam(p.Elem(), a.Elem(), inferred)
		}
	case *types.Array:
		if a, ok := arg.(*types.Array); ok {
			bindTypeParam(p.Elem(), a.Elem(), inferred)
		}
	case *types.Map:
		if a, ok := arg.(*types.Map); ok {
			bindTypeParam(p.Key(), a.Key(), inferred)
			bindTypeParam(p.Elem(), a.Elem(), inferred)
		}
	case *types.Named:
		a, ok := arg.(*types.Named)
		if !ok {
			return
		}
		if p.Origin() != a.Origin() {
			return
		}
		pa, aa := p.TypeArgs(), a.TypeArgs()
		if pa == nil || aa == nil {
			return
		}
		n := pa.Len()
		if aa.Len() < n {
			n = aa.Len()
		}
		for i := 0; i < n; i++ {
			bindTypeParam(pa.At(i), aa.At(i), inferred)
		}
	}
}

func substTypes(ts []types.Type, subst *typeSubst) []types.Type {
	if len(ts) == 0 || subst.empty() {
		return ts
	}
	out := make([]types.Type, len(ts))
	for i, t := range ts {
		out[i] = substType(t, subst)
	}
	return out
}

func substType(t types.Type, subst *typeSubst) types.Type {
	if t == nil || subst.empty() {
		return t
	}
	t = types.Unalias(t)
	switch t := t.(type) {
	case *types.TypeParam:
		if repl, ok := subst.lookup(t); ok && repl != nil {
			return repl
		}
		return t
	case *types.Pointer:
		elem := substType(t.Elem(), subst)
		if elem == t.Elem() {
			return t
		}
		return types.NewPointer(elem)
	case *types.Slice:
		elem := substType(t.Elem(), subst)
		if elem == t.Elem() {
			return t
		}
		return types.NewSlice(elem)
	case *types.Array:
		elem := substType(t.Elem(), subst)
		if elem == t.Elem() {
			return t
		}
		return types.NewArray(elem, t.Len())
	case *types.Map:
		k := substType(t.Key(), subst)
		v := substType(t.Elem(), subst)
		if k == t.Key() && v == t.Elem() {
			return t
		}
		return types.NewMap(k, v)
	case *types.Named:
		targs := t.TypeArgs()
		if targs == nil || targs.Len() == 0 {
			return t
		}
		args := make([]types.Type, targs.Len())
		changed := false
		for i := 0; i < targs.Len(); i++ {
			args[i] = substType(targs.At(i), subst)
			if args[i] != targs.At(i) {
				changed = true
			}
		}
		if !changed {
			return t
		}
		inst, err := types.Instantiate(nil, t.Origin(), args, false)
		if err != nil || inst == nil {
			return t
		}
		return inst
	case *types.Struct:
		// Anonymous struct such as struct{ Data T }{item} inside a generic helper.
		n := t.NumFields()
		fields := make([]*types.Var, n)
		tags := make([]string, n)
		changed := false
		for i := 0; i < n; i++ {
			f := t.Field(i)
			ft := substType(f.Type(), subst)
			if ft != f.Type() {
				changed = true
				f = types.NewField(f.Pos(), f.Pkg(), f.Name(), ft, f.Embedded())
			}
			fields[i] = f
			tags[i] = t.Tag(i)
		}
		if !changed {
			return t
		}
		return types.NewStruct(fields, tags)
	case *types.Chan:
		elem := substType(t.Elem(), subst)
		if elem == t.Elem() {
			return t
		}
		return types.NewChan(t.Dir(), elem)
	default:
		return t
	}
}

func namedSchemaIdentity(named *types.Named) (key, display string) {
	if named == nil || named.Obj() == nil {
		return "", ""
	}
	pkgPath := ""
	if named.Obj().Pkg() != nil {
		pkgPath = named.Obj().Pkg().Path()
	}
	name := named.Obj().Name()
	key = pkgPath + "." + name
	display = name
	targs := named.TypeArgs()
	if targs == nil || targs.Len() == 0 {
		return key, display
	}
	var b strings.Builder
	b.WriteByte('[')
	distinguishing := false
	for i := 0; i < targs.Len(); i++ {
		if i > 0 {
			b.WriteByte(',')
		}
		arg := targs.At(i)
		b.WriteString(typeKey(arg))
		if typeArgAffectsSchema(arg) {
			distinguishing = true
			display += "_" + typeArgComponentSuffix(arg)
		}
	}
	b.WriteByte(']')
	if distinguishing {
		// Envelope[Item] vs Envelope[Other] would collide on "Envelope".
		key += b.String()
	}
	// Interface/constraint args (Entity[Value] where Value is interface{})
	// do not change the emitted JSON schema vs a type parameter; keep the
	// declared name so we do not rename Entity → Entity_Value.
	return key, display
}

// typeArgAffectsSchema reports whether instantiating with t would produce a
// different JSON schema than a type-parameter placeholder (bare object).
func typeArgAffectsSchema(t types.Type) bool {
	if t == nil {
		return false
	}
	t = types.Unalias(t)
	switch t := t.(type) {
	case *types.TypeParam, *types.Interface:
		return false
	case *types.Named:
		if _, ok := t.Underlying().(*types.Interface); ok {
			return false
		}
		return true
	case *types.Pointer, *types.Slice, *types.Array, *types.Map:
		// The container shape itself changes the schema ([]any and [2]any are
		// arrays, *any is nullable) even when the element is an interface.
		return true
	default:
		return true
	}
}

func typeArgComponentSuffix(t types.Type) string {
	if t == nil {
		return "T"
	}
	t = types.Unalias(t)
	switch t := t.(type) {
	case *types.Named:
		name := t.Obj().Name()
		if targs := t.TypeArgs(); targs != nil && targs.Len() > 0 {
			for i := 0; i < targs.Len(); i++ {
				name += "_" + typeArgComponentSuffix(targs.At(i))
			}
		}
		return name
	case *types.Pointer:
		return "Ptr" + typeArgComponentSuffix(t.Elem())
	case *types.Slice:
		return typeArgComponentSuffix(t.Elem()) + "List"
	case *types.Array:
		return typeArgComponentSuffix(t.Elem()) + "Array"
	case *types.Map:
		return "Map" + typeArgComponentSuffix(t.Key()) + typeArgComponentSuffix(t.Elem())
	case *types.Basic:
		return exportIdent(t.Name())
	case *types.TypeParam:
		if t.Obj() != nil {
			return t.Obj().Name()
		}
		return "T"
	case *types.Interface:
		return interfaceTypeArgSuffix(t)
	default:
		s := types.TypeString(t, func(*types.Package) string { return "" })
		if s == "any" || s == "interface{}" {
			return "Any"
		}
		return sanitizeIdent(s)
	}
}

// interfaceTypeArgSuffix is stable across Go versions: after Unalias, go1.26
// TypeString of the predeclared any interface is "any" while go1.27 prints
// "interface{}". Empty interfaces always become "Any"; non-empty interfaces
// use method/embed names so they do not inherit that spelling difference.
func interfaceTypeArgSuffix(t *types.Interface) string {
	if t == nil || t.Empty() {
		return "Any"
	}
	var parts []string
	for i := 0; i < t.NumExplicitMethods(); i++ {
		parts = append(parts, t.ExplicitMethod(i).Name())
	}
	for i := 0; i < t.NumEmbeddeds(); i++ {
		parts = append(parts, typeArgComponentSuffix(t.EmbeddedType(i)))
	}
	sort.Strings(parts)
	if len(parts) == 0 {
		return "Iface"
	}
	return "Iface" + strings.Join(parts, "")
}

func exportIdent(s string) string {
	if s == "" {
		return s
	}
	r, size := utf8.DecodeRuneInString(s)
	return string(unicode.ToUpper(r)) + s[size:]
}

func sanitizeIdent(s string) string {
	if s == "" {
		return "T"
	}
	var b strings.Builder
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	out := b.String()
	if out == "" {
		return "T"
	}
	return exportIdent(out)
}

func (in *inspector) schemaOfType(t types.Type) *Schema {
	return in.p.schemaOf(substType(t, in.subst), in.schemas)
}

func (in *inspector) schemaOfEncodedType(t types.Type, ct string) *Schema {
	t = substType(t, in.subst)
	if isJSONContentType(ct) {
		return in.p.schemaOfEncode(t, in.schemas)
	}
	return in.p.schemaOf(t, in.schemas)
}

// statusUnknownCommitted is stored in activeStatus when WriteHeader's code
// could not be resolved. Same-function Encode/Write still attaches to 200
// (master). Child helpers inherit this via inspectResolved so they do not
// invent a 200 that mergeBody would prefer over a later success body.
const statusUnknownCommitted = -1

func (in *inspector) inheritedWriteStatus() int {
	if len(in.statusChoices) > 0 {
		// Differing committed statuses across branches; see inheritedStatuses.
		return 0
	}
	if !in.sawWrite {
		return 0
	}
	if in.activeStatus != 0 && !isInformationalStatus(in.activeStatus) {
		return in.activeStatus
	}
	return 0
}

func (in *inspector) inheritedStatusChoices() []int {
	return cloneInts(in.statusChoices)
}

// isInformationalStatus reports a 1xx status other than 101. net/http sends
// those without committing the final status, so a later body write still
// establishes the final status (implicit 200).
func isInformationalStatus(code int) bool {
	return code >= 100 && code <= 199 && code != 101
}

// statusState is the committed-status state of one control-flow path.
type statusState struct {
	status  int
	choices []int
}

func (in *inspector) statusState() statusState {
	return statusState{status: in.activeStatus, choices: in.statusChoices}
}

func (in *inspector) setStatusState(st statusState) {
	in.activeStatus = st.status
	in.statusChoices = cloneInts(st.choices)
}

func cloneInts(s []int) []int {
	if len(s) == 0 {
		return nil
	}
	return append([]int(nil), s...)
}

// committedCodes returns the final statuses committed on a path and whether
// the path committed a final status at all.
func committedCodes(st statusState) ([]int, bool) {
	if len(st.choices) > 0 {
		return st.choices, true
	}
	if st.status == statusUnknownCommitted {
		return nil, true
	}
	if st.status > 0 && !isInformationalStatus(st.status) {
		return []int{st.status}, true
	}
	return nil, false
}

// joinStatusStates joins the committed status of continuing paths. When every
// path committed a final status but they differ, the result keeps the set of
// committed codes so a later body write attaches to each of them instead of
// inventing a 200. When any path has no committed status, the joined status is
// 0 (a later body write may still be an implicit 200 on that path).
func joinStatusStates(states ...statusState) statusState {
	if len(states) == 0 {
		return statusState{}
	}
	same := true
	for _, st := range states[1:] {
		if st.status != states[0].status || !intsEqual(st.choices, states[0].choices) {
			same = false
			break
		}
	}
	if same {
		return statusState{status: states[0].status, choices: cloneInts(states[0].choices)}
	}
	var union []int
	unknown := false
	for _, st := range states {
		codes, committed := committedCodes(st)
		if !committed {
			return statusState{}
		}
		if len(st.choices) == 0 && st.status == statusUnknownCommitted {
			unknown = true
		}
		for _, c := range codes {
			if !containsInt(union, c) {
				union = append(union, c)
			}
		}
	}
	if unknown || len(union) == 0 {
		return statusState{status: statusUnknownCommitted}
	}
	sort.Ints(union)
	if len(union) == 1 {
		return statusState{status: union[0]}
	}
	return statusState{choices: union}
}

func intsEqual(a, b []int) bool {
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

func containsInt(s []int, v int) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}
