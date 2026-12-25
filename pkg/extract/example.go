package extract

import (
	"encoding/json"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"math"
	"strconv"
	"strings"

	"golang.org/x/tools/go/packages"
)

func (p *Program) exampleFromExpr(pkg *packages.Package, expr ast.Expr) any {
	return p.exampleFromExprTag(pkg, expr, "json")
}

func (p *Program) exampleFromExprTag(pkg *packages.Package, expr ast.Expr, tag string) any {
	if expr == nil {
		return nil
	}
	if pkg != nil && pkg.TypesInfo != nil {
		if tv, ok := pkg.TypesInfo.Types[expr]; ok && tv.Value != nil {
			if v := typedConstantValue(tv.Value, tv.Type); v != nil {
				return v
			}
		}
	}
	switch e := expr.(type) {
	case *ast.BasicLit:
		return basicLitValue(e)
	case *ast.Ident:
		switch e.Name {
		case "true":
			return true
		case "false":
			return false
		case "nil":
			return nil
		}
		if pkg != nil && pkg.TypesInfo != nil {
			if obj := pkg.TypesInfo.ObjectOf(e); obj != nil {
				if c, ok := obj.(*types.Const); ok && c.Val() != nil {
					return typedConstantValue(c.Val(), c.Type())
				}
			}
		}
		if s, ok := p.stringValue(pkg, e); ok {
			return s
		}
		if n, ok := p.exampleIntValue(pkg, e); ok {
			return n
		}
	case *ast.SelectorExpr:
		// Qualified constants such as http.StatusTooManyRequests. Variables
		// (params.Limit, local vars) are not constant and must stay omitted.
		if pkg != nil && pkg.TypesInfo != nil {
			if obj := pkg.TypesInfo.ObjectOf(e.Sel); obj != nil {
				if c, ok := obj.(*types.Const); ok && c.Val() != nil {
					return typedConstantValue(c.Val(), c.Type())
				}
			}
		}
	case *ast.UnaryExpr:
		if e.Op == token.AND || e.Op == token.ADD {
			return p.exampleFromExprTag(pkg, e.X, tag)
		}
		if e.Op == token.SUB {
			if n, ok := p.exampleIntValue(pkg, e); ok {
				return n
			}
			return negateNumericExample(p.exampleFromExprTag(pkg, e.X, tag))
		}
	case *ast.ParenExpr:
		return p.exampleFromExprTag(pkg, e.X, tag)
	case *ast.CompositeLit:
		return p.exampleFromComposite(pkg, e, tag)
	case *ast.CallExpr:
		// []byte("...")
		if isByteSliceConv(e) && len(e.Args) == 1 {
			return p.exampleFromExprTag(pkg, e.Args[0], tag)
		}
	}
	return nil
}

// exampleIntValue evaluates integers for examples from compile-time constants
// (TypesInfo) and explicit parameter bindings, including width-aware unsigned
// negation (-n for a uint8 param -> 255). It does not use evalInt or
// evalUint64, whose spelling-only httpStatusByName fallback is for response
// status detection: a local StatusOK := 7 must not become 200, and
// -uint8(StatusOK) must not become 56 from -uint8(200).
func (p *Program) exampleIntValue(pkg *packages.Package, expr ast.Expr) (int, bool) {
	if expr == nil || pkg == nil {
		return 0, false
	}
	expr = unparen(expr)
	if pkg.TypesInfo != nil {
		if tv, ok := pkg.TypesInfo.Types[expr]; ok && tv.Value != nil {
			if n, ok := constantToInt(tv.Value); ok {
				return n, true
			}
		}
	}
	if n, ok := p.boundIntValue(pkg, expr); ok {
		return applyExprIntType(pkg, expr, n), true
	}
	if isUnsignedIntExpr(pkg, expr) {
		u, ok := p.exampleUint64(pkg, expr)
		if !ok {
			return 0, false
		}
		return intFromUint64(u), true
	}
	if e, ok := expr.(*ast.UnaryExpr); ok && e.Op == token.SUB {
		n, ok := p.exampleIntValue(pkg, e.X)
		if !ok {
			return 0, false
		}
		return applyExprIntType(pkg, e, -n), true
	}
	return 0, false
}

// exampleUint64 evaluates unsigned integers for examples from compile-time
// constants and explicit parameter bindings, with width-aware conversions and
// negation. Unresolved locals are omitted; evalInt's status-name fallback is
// not used.
func (p *Program) exampleUint64(pkg *packages.Package, expr ast.Expr) (uint64, bool) {
	if expr == nil || pkg == nil {
		return 0, false
	}
	expr = unparen(expr)
	if u, ok := uint64Const(pkg, expr); ok {
		return truncateUint(u, exprIntBits(pkg, expr)), true
	}
	if n, ok := p.boundIntValue(pkg, expr); ok {
		return truncateUint(uint64FromInt(n), exprIntBits(pkg, expr)), true
	}
	switch e := expr.(type) {
	case *ast.BasicLit:
		if e.Kind != token.INT {
			return 0, false
		}
		u, err := strconv.ParseUint(e.Value, 0, 64)
		if err != nil {
			return 0, false
		}
		return truncateUint(u, exprIntBits(pkg, e)), true
	case *ast.UnaryExpr:
		u, ok := p.exampleUint64Operand(pkg, e.X)
		if !ok {
			return 0, false
		}
		switch {
		case e.Op == token.SUB:
			u = 0 - u
		case e.Op == token.XOR:
			u = ^u
		default:
			return 0, false
		}
		return truncateUint(u, exprIntBits(pkg, e)), true
	case *ast.CallExpr:
		if !isTypeConversion(pkg, e) || len(e.Args) != 1 {
			return 0, false
		}
		u, ok := p.exampleUint64Operand(pkg, e.Args[0])
		if !ok {
			return 0, false
		}
		return truncateUint(u, exprIntBits(pkg, e)), true
	}
	return 0, false
}

func (p *Program) exampleUint64Operand(pkg *packages.Package, expr ast.Expr) (uint64, bool) {
	if expr == nil || pkg == nil {
		return 0, false
	}
	expr = unparen(expr)
	if isUnsignedIntExpr(pkg, expr) {
		return p.exampleUint64(pkg, expr)
	}
	if u, ok := uint64Const(pkg, expr); ok {
		return u, true
	}
	if pkg.TypesInfo != nil {
		if tv, ok := pkg.TypesInfo.Types[expr]; ok && tv.Value != nil {
			if n, ok := constantToInt(tv.Value); ok {
				return uint64FromInt(n), true
			}
		}
	}
	if n, ok := p.boundIntValue(pkg, expr); ok {
		return uint64FromInt(n), true
	}
	if e, ok := expr.(*ast.UnaryExpr); ok && e.Op == token.SUB {
		n, ok := p.exampleIntValue(pkg, e.X)
		if !ok {
			return 0, false
		}
		return uint64FromInt(applyExprIntType(pkg, e, -n)), true
	}
	return 0, false
}

func negateNumericExample(v any) any {
	switch n := v.(type) {
	case int:
		return -n
	case int8:
		return -n
	case int16:
		return -n
	case int32:
		return -n
	case int64:
		return -n
	case float32:
		return -n
	case float64:
		return -n
	default:
		return nil
	}
}

func (p *Program) exampleFromComposite(pkg *packages.Package, lit *ast.CompositeLit, tag string) any {
	t := p.typeOf(pkg, lit)
	if t == nil && lit.Type != nil {
		t = p.typeOf(pkg, lit.Type)
	}
	t = deref(types.Unalias(t))

	switch ut := underlying(t).(type) {
	case *types.Map:
		return p.exampleFromMapLit(pkg, lit, tag, ut.Elem())
	case *types.Slice:
		return p.exampleFromListLit(pkg, lit, tag, ut.Elem())
	case *types.Array:
		return p.exampleFromListLit(pkg, lit, tag, ut.Elem())
	case *types.Struct:
		return p.exampleFromStructLit(pkg, lit, ut, tag)
	}
	// Untyped composite: treat keyed elts as object, otherwise as array.
	if len(lit.Elts) > 0 {
		if _, ok := lit.Elts[0].(*ast.KeyValueExpr); ok {
			return p.exampleFromMapLit(pkg, lit, tag, nil)
		}
		return p.exampleFromListLit(pkg, lit, tag, nil)
	}
	return nil
}

func (p *Program) exampleFromMapLit(pkg *packages.Package, lit *ast.CompositeLit, tag string, elem types.Type) any {
	out := map[string]any{}
	for _, elt := range lit.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		key, ok := p.stringValue(pkg, kv.Key)
		if !ok {
			if ident, ok := kv.Key.(*ast.Ident); ok {
				key = ident.Name
			}
		}
		if key == "" {
			continue
		}
		if isNilValue(pkg, kv.Value) {
			if typeAcceptsJSONNull(elem) {
				out[key] = nil
			}
			continue
		}
		if v := p.exampleFromExprTag(pkg, kv.Value, tag); v != nil {
			out[key] = v
		}
	}
	if len(out) == 0 {
		if len(lit.Elts) == 0 {
			return map[string]any{}
		}
		return nil
	}
	return out
}

func (p *Program) exampleFromListLit(pkg *packages.Package, lit *ast.CompositeLit, tag string, elem types.Type) any {
	for _, elt := range lit.Elts {
		if _, ok := elt.(*ast.KeyValueExpr); ok {
			return p.exampleFromKeyedListLit(pkg, lit, tag, elem)
		}
	}
	if len(lit.Elts) == 0 {
		// [4]int{} JSON-encodes as [0,0,0,0]; route positive-length arrays
		// through the zero-fill path (still bounded by maxExampleNodes).
		if n, ok := p.arrayLitLen(pkg, lit); ok && n > 0 {
			return p.exampleFromKeyedListLit(pkg, lit, tag, elem)
		}
		// []int{} and [0]int{} stay example: [].
		return []any{}
	}
	var out []any
	for _, elt := range lit.Elts {
		v, ok := p.listElemExample(pkg, elt, tag, elem)
		if !ok {
			continue
		}
		out = append(out, v)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// maxExampleNodes bounds JSON example size. Sparse literals such as
// []int{1<<30: 1} and zero-filling [1<<20]int or [100][100][100]int must not
// allocate gigabytes; examples that would exceed this node count are omitted.
const maxExampleNodes = 1024

// exampleFromKeyedListLit preserves explicit indexes and implicit zeros, matching
// Go composite-literal index rules. If a key is not a constant int, a slot cannot
// be represented without emitting invalid JSON null, or the length exceeds
// maxExampleNodes, the example is omitted (untyped nil, not a typed-nil slice
// that would serialize as example: []).
func (p *Program) exampleFromKeyedListLit(pkg *packages.Package, lit *ast.CompositeLit, tag string, elem types.Type) any {
	next := 0
	maxIdx := -1
	vals := map[int]any{}
	for _, elt := range lit.Elts {
		idx := next
		val := elt
		if kv, ok := elt.(*ast.KeyValueExpr); ok {
			n, ok := constIntIndex(pkg, kv.Key)
			if !ok || n < 0 {
				return nil
			}
			idx = n
			val = kv.Value
		}
		v, ok := p.listElemExample(pkg, val, tag, elem)
		if !ok {
			return nil
		}
		vals[idx] = v
		if idx > maxIdx {
			maxIdx = idx
		}
		next = idx + 1
	}
	if maxIdx >= maxExampleNodes {
		return nil
	}
	length := maxIdx + 1
	if n, ok := p.arrayLitLen(pkg, lit); ok {
		if maxIdx >= n || n > maxExampleNodes {
			return nil
		}
		length = n
	}
	if length <= 0 {
		return nil
	}
	left := maxExampleNodes
	out := make([]any, length)
	for i := 0; i < length; i++ {
		if v, ok := vals[i]; ok {
			out[i] = v
			continue
		}
		z, ok := zeroJSONExampleN(elem, tag, &left)
		if !ok {
			return nil
		}
		out[i] = z
	}
	return out
}

func (p *Program) listElemExample(pkg *packages.Package, val ast.Expr, tag string, elem types.Type) (any, bool) {
	if isNilValue(pkg, val) {
		if typeAcceptsJSONNull(elem) || elem == nil {
			return nil, true
		}
		return nil, false
	}
	v := p.exampleFromExprTag(pkg, val, tag)
	if v == nil {
		return nil, false
	}
	return v, true
}

func constIntIndex(pkg *packages.Package, expr ast.Expr) (int, bool) {
	if expr == nil {
		return 0, false
	}
	expr = unparen(expr)
	if pkg != nil && pkg.TypesInfo != nil {
		if tv, ok := pkg.TypesInfo.Types[expr]; ok && tv.Value != nil {
			return constantToInt(tv.Value)
		}
	}
	if lit, ok := expr.(*ast.BasicLit); ok && lit.Kind == token.INT {
		n, err := strconv.Atoi(lit.Value)
		return n, err == nil
	}
	return 0, false
}

func (p *Program) arrayLitLen(pkg *packages.Package, lit *ast.CompositeLit) (int, bool) {
	if lit == nil {
		return 0, false
	}
	t := p.typeOf(pkg, lit)
	if t == nil && lit.Type != nil {
		t = p.typeOf(pkg, lit.Type)
	}
	if t == nil {
		return 0, false
	}
	arr, ok := underlying(deref(types.Unalias(t))).(*types.Array)
	if !ok {
		return 0, false
	}
	n := arr.Len()
	if n < 0 || n > math.MaxInt {
		return 0, false
	}
	return int(n), true
}

func zeroJSONExample(t types.Type, tag string) (any, bool) {
	left := maxExampleNodes
	return zeroJSONExampleN(t, tag, &left)
}

func zeroJSONExampleN(t types.Type, tag string, left *int) (any, bool) {
	if left == nil || *left <= 0 {
		return nil, false
	}
	if t == nil {
		*left--
		return nil, true
	}
	if tag == "" {
		tag = "json"
	}
	t = types.Unalias(t)
	if named, ok := t.(*types.Named); ok {
		t = named.Underlying()
	}
	t = types.Unalias(t)
	switch ut := t.(type) {
	case *types.Basic:
		info := ut.Info()
		switch {
		case info&types.IsBoolean != 0:
			*left--
			return false, true
		case info&types.IsString != 0:
			*left--
			return "", true
		case info&types.IsInteger != 0:
			*left--
			return 0, true
		case info&types.IsFloat != 0:
			*left--
			if ut.Kind() == types.Float32 {
				return float32(0), true
			}
			return 0.0, true
		default:
			return nil, false
		}
	case *types.Pointer:
		if typeAcceptsJSONNull(ut) {
			*left--
			return nil, true
		}
		return nil, false
	case *types.Interface:
		if ut.Empty() {
			*left--
			return nil, true
		}
		return nil, false
	case *types.Slice, *types.Map:
		if typeAcceptsJSONNull(ut) {
			*left--
			return nil, true
		}
		return nil, false
	case *types.Array:
		n := ut.Len()
		if n < 0 || n > math.MaxInt || n > int64(*left) {
			*left = 0
			return nil, false
		}
		*left -= int(n)
		out := make([]any, int(n))
		for i := range out {
			z, ok := zeroJSONExampleN(ut.Elem(), tag, left)
			if !ok {
				*left = 0
				return nil, false
			}
			out[i] = z
		}
		return out, true
	case *types.Struct:
		*left--
		return zeroStructExampleN(ut, tag, left)
	default:
		return nil, false
	}
}

func zeroStructExampleN(st *types.Struct, tag string, left *int) (any, bool) {
	out := map[string]any{}
	if st == nil {
		return out, true
	}
	for i := 0; i < st.NumFields(); i++ {
		f := st.Field(i)
		if !f.Exported() || f.Name() == "XMLName" {
			continue
		}
		name, opts := parseFieldTag(st.Tag(i), f.Name(), tag)
		if name == "-" || opts.omitzero {
			continue
		}
		if opts.omitempty && jsonOmitemptyOmitsZero(f.Type()) {
			continue
		}
		z, ok := zeroJSONExampleN(f.Type(), tag, left)
		if !ok {
			if left == nil || *left <= 0 {
				return nil, false
			}
			continue
		}
		out[name] = z
	}
	return out, true
}

// jsonOmitemptyOmitsZero reports whether encoding/json omitempty drops a zero
// value of t. omitempty omits bool, numeric, string, slice, map, pointer,
// interface, and zero-length array zeros. It does not omit zero structs or
// non-zero-length arrays. Named types use their underlying type.
func jsonOmitemptyOmitsZero(t types.Type) bool {
	if t == nil {
		return false
	}
	t = types.Unalias(t)
	if named, ok := t.(*types.Named); ok {
		t = named.Underlying()
	}
	t = types.Unalias(t)
	switch ut := t.(type) {
	case *types.Basic:
		info := ut.Info()
		return info&(types.IsBoolean|types.IsInteger|types.IsFloat|types.IsString) != 0
	case *types.Slice, *types.Map, *types.Pointer, *types.Interface:
		return true
	case *types.Array:
		return ut.Len() == 0
	default:
		return false
	}
}

func (p *Program) exampleFromStructLit(pkg *packages.Package, lit *ast.CompositeLit, st *types.Struct, tag string) any {
	out := map[string]any{}
	exported := exportedFields(st)
	positional := 0
	for _, elt := range lit.Elts {
		var field *types.Var
		var fieldTag string
		var val ast.Expr
		if kv, ok := elt.(*ast.KeyValueExpr); ok {
			val = kv.Value
			name := identName(kv.Key)
			field, fieldTag = fieldByName(st, name)
		} else {
			val = elt
			if positional >= len(exported) {
				continue
			}
			field = exported[positional].field
			fieldTag = exported[positional].tag
			positional++
		}
		if field == nil || field.Name() == "XMLName" {
			continue
		}
		name, opts := parseFieldTag(fieldTag, field.Name(), tag)
		if name == "-" {
			continue
		}
		if isNilValue(pkg, val) {
			if opts.omitempty || opts.omitzero {
				continue
			}
			if typeAcceptsJSONNull(field.Type()) {
				out[name] = nil
			}
			continue
		}
		if v := p.exampleFromExprTag(pkg, val, tag); v != nil {
			out[name] = v
		}
	}
	if len(out) == 0 {
		if len(lit.Elts) == 0 {
			return map[string]any{}
		}
		return nil
	}
	return out
}

type structField struct {
	field *types.Var
	tag   string
}

func exportedFields(st *types.Struct) []structField {
	var out []structField
	for i := 0; i < st.NumFields(); i++ {
		f := st.Field(i)
		if !f.Exported() || f.Name() == "XMLName" {
			continue
		}
		out = append(out, structField{field: f, tag: st.Tag(i)})
	}
	return out
}

func fieldByName(st *types.Struct, name string) (*types.Var, string) {
	for i := 0; i < st.NumFields(); i++ {
		f := st.Field(i)
		if f.Name() == name {
			return f, st.Tag(i)
		}
	}
	return nil, ""
}

func underlying(t types.Type) types.Type {
	if t == nil {
		return nil
	}
	return t.Underlying()
}

func isByteSliceConv(call *ast.CallExpr) bool {
	switch fun := call.Fun.(type) {
	case *ast.ArrayType:
		if ident, ok := fun.Elt.(*ast.Ident); ok && ident.Name == "byte" {
			return true
		}
	case *ast.Ident:
		return fun.Name == "string"
	}
	return false
}

func basicLitValue(lit *ast.BasicLit) any {
	if lit.Kind == token.STRING {
		s, err := strconv.Unquote(lit.Value)
		if err != nil {
			return strings.Trim(lit.Value, "`\"")
		}
		return s
	}
	if lit.Kind == token.INT {
		n, err := strconv.Atoi(lit.Value)
		if err != nil {
			return lit.Value
		}
		return n
	}
	if lit.Kind == token.FLOAT {
		f, err := strconv.ParseFloat(lit.Value, 64)
		if err != nil {
			return lit.Value
		}
		return f
	}
	if lit.Kind == token.CHAR {
		s, err := strconv.Unquote(lit.Value)
		if err == nil && s != "" {
			return s
		}
	}
	return nil
}

func typedConstantValue(v constant.Value, t types.Type) any {
	if v == nil {
		return nil
	}
	if isFloat32Type(t) {
		switch v.Kind() { //nolint:exhaustive // only numeric constants convert to float32
		case constant.Int, constant.Float:
			if f, ok := constant.Float64Val(v); ok {
				return float32(f)
			}
		}
		return nil
	}
	return constantValue(v)
}

func isFloat32Type(t types.Type) bool {
	if t == nil {
		return false
	}
	b, ok := types.Unalias(t).Underlying().(*types.Basic)
	return ok && b.Kind() == types.Float32
}

func constantValue(v constant.Value) any {
	if v == nil {
		return nil
	}
	switch v.Kind() {
	case constant.Bool:
		return constant.BoolVal(v)
	case constant.String:
		return constant.StringVal(v)
	case constant.Int:
		if n, ok := constant.Int64Val(v); ok {
			return int(n)
		}
		if n, ok := constant.Uint64Val(v); ok {
			return n
		}
		return json.Number(v.ExactString())
	case constant.Float:
		if f, ok := constant.Float64Val(v); ok {
			return f
		}
	case constant.Complex, constant.Unknown:
		return nil
	}
	return nil
}

// typeAcceptsJSONNull reports whether a Go type can appear as JSON null in an
// emitted OpenAPI 3.0 example. Empty interfaces (any / interface{}) accept
// null. Pointers accept null when the serialized schema is nullable.
//
// OpenAPI 3.0 writes a bare $ref for named components and drops use-site
// Nullable, so a pointer to a named struct is not treated as nullable unless
// the referenced component itself is (a named empty interface).
func typeAcceptsJSONNull(t types.Type) bool {
	if t == nil {
		return false
	}
	t = types.Unalias(t)
	if named, ok := t.(*types.Named); ok {
		t = named.Underlying()
	}
	if ptr, ok := t.(*types.Pointer); ok {
		return pointerElemAllowsEmittedNull(ptr.Elem())
	}
	return isEmptyInterface(t)
}

// pointerElemAllowsEmittedNull reports whether a nil pointer to elem can
// appear as JSON null in OpenAPI 3.0. Named structs become $ref components
// without use-site nullable; named empty interfaces are nullable components.
// Unnamed pointer wrappers (**Child) are unwrapped so the named-struct rule
// still applies.
func pointerElemAllowsEmittedNull(elem types.Type) bool {
	elem, cyclic := unwrapUnnamedPointers(elem)
	if cyclic || elem == nil {
		return false
	}
	named, ok := elem.(*types.Named)
	if !ok {
		return true
	}
	if named.Obj() != nil {
		pkgPath := ""
		if named.Obj().Pkg() != nil {
			pkgPath = named.Obj().Pkg().Path()
		}
		if wellKnownSchema(pkgPath, named.Obj().Name()) != nil {
			return true
		}
	}
	switch u := named.Underlying().(type) {
	case *types.Struct:
		return false
	case *types.Interface:
		return u.Empty()
	default:
		return true
	}
}

const maxPointerUnwrapDepth = 32

// unwrapUnnamedPointers walks through unnamed pointer types (*T, **T) until
// it reaches a named type or a non-pointer. Named pointer types are left
// intact so their own nullability rules apply. cyclic is true on a type
// cycle or if the walk exceeds maxPointerUnwrapDepth.
func unwrapUnnamedPointers(elem types.Type) (types.Type, bool) {
	seen := map[types.Type]bool{}
	for i := 0; i < maxPointerUnwrapDepth; i++ {
		if elem == nil {
			return nil, false
		}
		elem = types.Unalias(elem)
		if seen[elem] {
			return elem, true
		}
		seen[elem] = true
		if _, ok := elem.(*types.Named); ok {
			return elem, false
		}
		ptr, ok := elem.(*types.Pointer)
		if !ok {
			return elem, false
		}
		elem = ptr.Elem()
	}
	return elem, true
}

// isNilValue reports whether expr is the predeclared nil. TypesInfo.IsNil is
// used when available so a shadowed const nil is not treated as JSON null.
func isNilValue(pkg *packages.Package, expr ast.Expr) bool {
	if expr == nil {
		return false
	}
	if pkg != nil && pkg.TypesInfo != nil {
		if tv, ok := pkg.TypesInfo.Types[expr]; ok {
			return tv.IsNil()
		}
		if u := unparen(expr); u != expr {
			if tv, ok := pkg.TypesInfo.Types[u]; ok {
				return tv.IsNil()
			}
		}
		return false
	}
	return isNilIdent(expr)
}

func guessContentType(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if strings.HasPrefix(s, "{") || strings.HasPrefix(s, "[") {
		return "application/json"
	}
	if strings.HasPrefix(s, "<") && strings.Contains(s, ">") {
		return "application/xml"
	}
	return "text/plain"
}

const maxExampleMatchDepth = 64

// exampleMatches reports whether ex is valid against schema. Partial objects
// that omit required properties are not, because OpenAPI example validation
// rejects them. Type-mismatched examples (a string on an object schema, a
// number on a string schema, and so on) are also rejected.
//
// $refs are resolved through schemas, including chains. An unresolved $ref is
// treated as an object: this extractor only names struct components. A schema
// with no type, ref, properties, or items is unconstrained and accepts any
// example.
func exampleMatches(ex any, schema *Schema, schemas map[string]*Schema) bool {
	if ex == nil || schema == nil {
		return true
	}
	return exampleMatchesRec(ex, schema, schemas, 0)
}

func exampleMatchesRec(ex any, schema *Schema, schemas map[string]*Schema, depth int) bool {
	if schema == nil {
		return true
	}
	if ex == nil {
		return schemaAllowsNull(schema, schemas)
	}
	if depth >= maxExampleMatchDepth {
		return false
	}
	schema = resolveSchemaRef(schema, schemas)
	if schema == nil {
		return true
	}

	kind := schemaKind(schema)
	switch v := ex.(type) {
	case string:
		return kind == "" || kind == "string"
	case bool:
		return kind == "" || kind == "boolean"
	case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
		return kind == "" || kind == "integer" || kind == "number"
	case json.Number:
		return jsonNumberExampleMatches(v, kind)
	case float32:
		return floatExampleMatches(float64(v), kind)
	case float64:
		return floatExampleMatches(v, kind)
	case map[string]any:
		if kind != "" && kind != "object" {
			return false
		}
		present := make(map[string]bool, len(v))
		for k := range v {
			present[k] = true
		}
		for _, req := range schema.Required {
			if !present[req] {
				return false
			}
		}
		props := make(map[string]*Schema, len(schema.Properties))
		for _, p := range schema.Properties {
			props[p.Name] = p.Schema
		}
		for k, child := range v {
			childSchema := props[k]
			if childSchema == nil {
				childSchema = schema.Additional
			}
			if !exampleMatchesRec(child, childSchema, schemas, depth+1) {
				return false
			}
		}
		return true
	case []any:
		if kind != "" && kind != "array" {
			return false
		}
		for _, el := range v {
			if !exampleMatchesRec(el, schema.Items, schemas, depth+1) {
				return false
			}
		}
		return true
	default:
		return kind == ""
	}
}

func schemaAllowsNull(schema *Schema, schemas map[string]*Schema) bool {
	if schema == nil {
		return true
	}
	if schema.Nullable {
		return true
	}
	schema = resolveSchemaRef(schema, schemas)
	if schema == nil {
		return true
	}
	if schema.Nullable {
		return true
	}
	return schemaKind(schema) == ""
}

func jsonNumberExampleMatches(n json.Number, kind string) bool {
	if kind == "" {
		return true
	}
	s := n.String()
	if jsonNumberIsInteger(s) {
		return kind == "integer" || kind == "number"
	}
	f, err := n.Float64()
	if err != nil {
		return false
	}
	return floatExampleMatches(f, kind)
}

func jsonNumberIsInteger(s string) bool {
	if s == "" {
		return false
	}
	i := 0
	if s[0] == '-' {
		if len(s) == 1 {
			return false
		}
		i = 1
	}
	for ; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// floatExampleMatches reports whether a finite float is valid for kind.
// Integer schemas accept whole-valued floats (3.0) and reject fractions.
// NaN and ±Inf are never valid for integer or number schemas.
func floatExampleMatches(f float64, kind string) bool {
	if kind == "" {
		return true
	}
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return false
	}
	switch kind {
	case "integer":
		return math.Trunc(f) == f
	case "number":
		return true
	default:
		return false
	}
}

func resolveSchemaRef(schema *Schema, schemas map[string]*Schema) *Schema {
	seen := map[string]bool{}
	for schema != nil && schema.Ref != "" {
		if seen[schema.Ref] {
			return schema
		}
		seen[schema.Ref] = true
		if schemas == nil {
			return schema
		}
		next, ok := schemas[schema.Ref]
		if !ok || next == nil {
			return schema
		}
		schema = next
	}
	return schema
}

// schemaKind is the JSON Schema type used for example matching. Unresolved
// $refs are objects (named structs). Properties imply object; Items imply array.
// An empty result means the schema does not constrain the example's type.
func schemaKind(schema *Schema) string {
	if schema == nil {
		return ""
	}
	if schema.Type != "" {
		return schema.Type
	}
	if schema.Ref != "" {
		return "object"
	}
	if schema.Items != nil {
		return "array"
	}
	if len(schema.Properties) > 0 || len(schema.Required) > 0 || schema.Additional != nil {
		return "object"
	}
	return ""
}

func normalizeContentType(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.Index(s, ";"); i >= 0 {
		s = strings.TrimSpace(s[:i])
	}
	return strings.ToLower(s)
}
