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
	return p.exampleFromExprTagN(pkg, expr, tag, newExampleBudget())
}

func (p *Program) exampleFromExprTagN(pkg *packages.Package, expr ast.Expr, tag string, b *exampleBudget) any {
	if expr == nil {
		return nil
	}
	if pkg != nil && pkg.TypesInfo != nil {
		if tv, ok := pkg.TypesInfo.Types[expr]; ok && tv.Value != nil {
			if v := typedConstantValue(tv.Value, tv.Type); v != nil {
				return chargeExampleNode(b, v)
			}
		}
	}
	switch e := expr.(type) {
	case *ast.BasicLit:
		if v := basicLitValue(e); v != nil {
			return chargeExampleNode(b, v)
		}
		return nil
	case *ast.Ident:
		switch e.Name {
		case "true":
			return chargeExampleNode(b, true)
		case "false":
			return chargeExampleNode(b, false)
		case "nil":
			return chargeExampleNode(b, nil)
		}
		if pkg != nil && pkg.TypesInfo != nil {
			if obj := pkg.TypesInfo.ObjectOf(e); obj != nil {
				if c, ok := obj.(*types.Const); ok && c.Val() != nil {
					if v := typedConstantValue(c.Val(), c.Type()); v != nil {
						return chargeExampleNode(b, v)
					}
				}
			}
		}
		if s, ok := p.stringValue(pkg, e); ok {
			return chargeExampleNode(b, s)
		}
		if n, ok := p.exampleIntValue(pkg, e); ok {
			return chargeExampleNode(b, n)
		}
	case *ast.SelectorExpr:
		// Qualified constants such as http.StatusTooManyRequests. Variables
		// (params.Limit, local vars) are not constant and must stay omitted.
		if pkg != nil && pkg.TypesInfo != nil {
			if obj := pkg.TypesInfo.ObjectOf(e.Sel); obj != nil {
				if c, ok := obj.(*types.Const); ok && c.Val() != nil {
					if v := typedConstantValue(c.Val(), c.Type()); v != nil {
						return chargeExampleNode(b, v)
					}
				}
			}
		}
	case *ast.UnaryExpr:
		if e.Op == token.AND || e.Op == token.ADD {
			return p.exampleFromExprTagN(pkg, e.X, tag, b)
		}
		if e.Op == token.SUB {
			if n, ok := p.exampleIntValue(pkg, e); ok {
				return chargeExampleNode(b, n)
			}
			return negateNumericExample(p.exampleFromExprTagN(pkg, e.X, tag, b))
		}
	case *ast.ParenExpr:
		return p.exampleFromExprTagN(pkg, e.X, tag, b)
	case *ast.CompositeLit:
		return p.exampleFromCompositeN(pkg, e, tag, b)
	case *ast.CallExpr:
		// []byte("...")
		if isByteSliceConv(e) && len(e.Args) == 1 {
			return p.exampleFromExprTagN(pkg, e.Args[0], tag, b)
		}
	}
	return nil
}

// exampleBudget is the shared JSON example node budget for one top-level
// example. exhausted is set only when a charge fails, not when left reaches 0
// after the last successful node. A nil budget is treated as exhausted so
// callers cannot bypass the cap. embeds counts untagged embedded-struct
// walks, which can explode on diamond embeddings without charging JSON nodes.
type exampleBudget struct {
	left      int
	exhausted bool
	embeds    int
}

func newExampleBudget() *exampleBudget {
	return &exampleBudget{left: maxExampleNodes}
}

func (b *exampleBudget) failed() bool {
	return b == nil || b.exhausted
}

func (b *exampleBudget) fail() {
	if b != nil {
		b.exhausted = true
		b.left = 0
	}
}

// chargeExampleNode spends one node from the shared example budget.
// v is returned unchanged, including 0, false, "", and JSON null.
func chargeExampleNode(b *exampleBudget, v any) any {
	if !takeExampleNode(b) {
		return nil
	}
	return v
}

func takeExampleNode(b *exampleBudget) bool {
	if b == nil || b.left <= 0 {
		if b != nil {
			b.exhausted = true
		}
		return false
	}
	b.left--
	return true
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

func (p *Program) exampleFromCompositeN(pkg *packages.Package, lit *ast.CompositeLit, tag string, b *exampleBudget) any {
	t := p.typeOf(pkg, lit)
	if t == nil && lit.Type != nil {
		t = p.typeOf(pkg, lit.Type)
	}
	t = deref(types.Unalias(t))

	switch ut := underlying(t).(type) {
	case *types.Map:
		return p.exampleFromMapLitN(pkg, lit, tag, ut.Elem(), b)
	case *types.Slice:
		return p.exampleFromListLitN(pkg, lit, tag, ut.Elem(), b)
	case *types.Array:
		return p.exampleFromListLitN(pkg, lit, tag, ut.Elem(), b)
	case *types.Struct:
		return p.exampleFromStructLitN(pkg, lit, ut, tag, b)
	}
	// Untyped composite: treat keyed elts as object, otherwise as array.
	if len(lit.Elts) > 0 {
		if _, ok := lit.Elts[0].(*ast.KeyValueExpr); ok {
			return p.exampleFromMapLitN(pkg, lit, tag, nil, b)
		}
		return p.exampleFromListLitN(pkg, lit, tag, nil, b)
	}
	return nil
}

func (p *Program) exampleFromMapLitN(pkg *packages.Package, lit *ast.CompositeLit, tag string, elem types.Type, b *exampleBudget) any {
	if !takeExampleNode(b) {
		return nil
	}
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
				if !takeExampleNode(b) {
					return nil
				}
				out[key] = nil
			}
			continue
		}
		v := p.exampleFromExprTagN(pkg, kv.Value, tag, b)
		if v != nil {
			out[key] = v
			continue
		}
		if b.failed() {
			// Budget exhaustion omits the enclosing example. An unresolved
			// variable is still dropped as an ordinary unknown value.
			return nil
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

func (p *Program) exampleFromListLitN(pkg *packages.Package, lit *ast.CompositeLit, tag string, elem types.Type, b *exampleBudget) any {
	for _, elt := range lit.Elts {
		if _, ok := elt.(*ast.KeyValueExpr); ok {
			return p.exampleFromKeyedListLitN(pkg, lit, tag, elem, b)
		}
	}
	// [4]int{1, 2} JSON-encodes as [1,2,0,0]. Route fixed arrays shorter than
	// their declared length through the keyed zero-fill path before charging
	// the unkeyed list container. []int{1, 2} and [0]int{} stay as written.
	if n, ok := p.arrayLitLen(pkg, lit); ok && n > 0 && len(lit.Elts) < n {
		return p.exampleFromKeyedListLitN(pkg, lit, tag, elem, b)
	}
	if len(lit.Elts) == 0 {
		// []int{} and [0]int{} stay example: [].
		if !takeExampleNode(b) {
			return nil
		}
		return []any{}
	}
	if !takeExampleNode(b) {
		return nil
	}
	var out []any
	for _, elt := range lit.Elts {
		v, ok := p.listElemExampleN(pkg, elt, tag, elem, b)
		if !ok {
			// An unrepresentable element would shift later positions if
			// skipped. Drop the enclosing list, matching the keyed path.
			return nil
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
//
// One budget is shared across a top-level example and every nested literal.
// Each JSON node costs 1: scalars, null, empty lists/maps, struct/map/array
// containers, and each array/list element. A standalone [N]int{} therefore
// costs N+1. Nested empty arrays such as [][600]int{{}, {}} share the same
// 1024-node budget rather than resetting per literal.
const maxExampleNodes = 1024

// maxEmbedDepth bounds untagged embedded-struct recursion. Diamond embeddings
// grow visits as O(2^levels) without creating JSON field nodes, so the example
// node budget does not stop them; maxExampleNodes also caps embed walks.
const maxEmbedDepth = 32

// exampleFromKeyedListLitN preserves explicit indexes and implicit zeros, matching
// Go composite-literal index rules. If a key is not a constant int, a slot cannot
// be represented without emitting invalid JSON null, the example is omitted as an
// ordinary unknown value. If the length exceeds maxExampleNodes, b.fail() omits
// the enclosing example so map/struct callers do not emit a partial object.
// Explicit and zero-filled elements share the budget; the array/slice container
// itself costs one node.
func (p *Program) exampleFromKeyedListLitN(pkg *packages.Package, lit *ast.CompositeLit, tag string, elem types.Type, b *exampleBudget) any {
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
		v, ok := p.listElemExampleN(pkg, val, tag, elem, b)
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
		b.fail()
		return nil
	}
	length := maxIdx + 1
	if n, ok := p.arrayLitLen(pkg, lit); ok {
		if maxIdx >= n {
			return nil
		}
		if n > maxExampleNodes {
			b.fail()
			return nil
		}
		length = n
	}
	if length <= 0 {
		return nil
	}
	if !takeExampleNode(b) {
		return nil
	}
	out := make([]any, length)
	for i := 0; i < length; i++ {
		if v, ok := vals[i]; ok {
			out[i] = v
			continue
		}
		z, ok := zeroJSONExampleN(elem, tag, b)
		if !ok {
			return nil
		}
		out[i] = z
	}
	return out
}

func (p *Program) listElemExampleN(pkg *packages.Package, val ast.Expr, tag string, elem types.Type, b *exampleBudget) (any, bool) {
	if isNilValue(pkg, val) {
		if typeAcceptsJSONNull(elem) || elem == nil {
			if !takeExampleNode(b) {
				return nil, false
			}
			return nil, true
		}
		return nil, false
	}
	v := p.exampleFromExprTagN(pkg, val, tag, b)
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
	return zeroJSONExampleN(t, tag, newExampleBudget())
}

func zeroJSONExampleN(t types.Type, tag string, b *exampleBudget) (any, bool) {
	if b == nil || b.left <= 0 {
		if b != nil {
			b.exhausted = true
		}
		return nil, false
	}
	if t == nil {
		if !takeExampleNode(b) {
			return nil, false
		}
		return nil, true
	}
	if tag == "" {
		tag = "json"
	}
	t = types.Unalias(t)
	if named, ok := t.(*types.Named); ok {
		// time.Time JSON-encodes as RFC 3339, not as its unexported struct.
		// Check the named type before unwrapping. time.Duration is int64 and
		// already yields 0 via the basic-integer path.
		if isNamedTimeTime(named) {
			if !takeExampleNode(b) {
				return nil, false
			}
			return zeroTimeJSON, true
		}
		t = named.Underlying()
	}
	t = types.Unalias(t)
	switch ut := t.(type) {
	case *types.Basic:
		info := ut.Info()
		switch {
		case info&types.IsBoolean != 0:
			if !takeExampleNode(b) {
				return nil, false
			}
			return false, true
		case info&types.IsString != 0:
			if !takeExampleNode(b) {
				return nil, false
			}
			return "", true
		case info&types.IsInteger != 0:
			if !takeExampleNode(b) {
				return nil, false
			}
			return 0, true
		case info&types.IsFloat != 0:
			if !takeExampleNode(b) {
				return nil, false
			}
			if ut.Kind() == types.Float32 {
				return float32(0), true
			}
			return 0.0, true
		default:
			return nil, false
		}
	case *types.Pointer:
		if typeAcceptsJSONNull(ut) {
			if !takeExampleNode(b) {
				return nil, false
			}
			return nil, true
		}
		return nil, false
	case *types.Interface:
		if ut.Empty() {
			if !takeExampleNode(b) {
				return nil, false
			}
			return nil, true
		}
		return nil, false
	case *types.Slice, *types.Map:
		if typeAcceptsJSONNull(ut) {
			if !takeExampleNode(b) {
				return nil, false
			}
			return nil, true
		}
		return nil, false
	case *types.Array:
		n := ut.Len()
		// n > b.left rejects allocation before make. The container then costs
		// one node; each element charges itself. [N]int is N+1, not 2N.
		// Nested [16][16][16][16]struct{} still exhausts the budget:
		// [16]Empty=17, [16]^2=273, [16]^3=4369 > 1024.
		if n < 0 || n > math.MaxInt || n > int64(b.left) {
			b.fail()
			return nil, false
		}
		if !takeExampleNode(b) {
			return nil, false
		}
		out := make([]any, int(n))
		for i := range out {
			z, ok := zeroJSONExampleN(ut.Elem(), tag, b)
			if !ok {
				return nil, false
			}
			out[i] = z
		}
		return out, true
	case *types.Struct:
		if !takeExampleNode(b) {
			return nil, false
		}
		return zeroStructExampleN(ut, tag, b)
	default:
		return nil, false
	}
}

// zeroTimeJSON is encoding/json's encoding of time.Time{}.
const zeroTimeJSON = "0001-01-01T00:00:00Z"

func isNamedTimeTime(named *types.Named) bool {
	if named == nil || named.Obj() == nil || named.Obj().Name() != "Time" {
		return false
	}
	pkg := named.Obj().Pkg()
	return pkg != nil && pkg.Path() == "time"
}

// fieldNameForExampleTag returns the example field name and omit options
// for tagKey. XML and form use only that mode's own tag (or the Go field
// name with no options), matching fieldNameForSchemaTag. JSON ("" or
// "json") keeps parseFieldTag, including its xml fallback. A skipped
// field ("-") returns name "-" so callers keep the existing name == "-"
// check.
func fieldNameForExampleTag(tag, fieldName, tagKey string) (string, jsonOpts) {
	name, opts, skip := fieldNameForSchemaTag(tag, fieldName, tagKey)
	if skip {
		return "-", opts
	}
	return name, opts
}

func zeroStructExampleN(st *types.Struct, tag string, b *exampleBudget) (any, bool) {
	out := map[string]any{}
	if st == nil {
		return out, true
	}
	seen := map[string]int{}
	if !zeroStructFieldsN(st, tag, b, out, seen, nil, 0, nil, true) {
		return nil, false
	}
	return out, true
}

// zeroStructFieldsN writes JSON zeros for st into out, flattening embeddings
// with encoding/json dominance. JSON (tag "" or "json") nests an embedded
// struct that has an explicit tag name, even when that name equals the Go
// field name. Non-JSON modes such as XML flatten when the mode's own tag
// name (or the Go field name if that tag is absent or empty) equals the
// field name, matching schema.go; json tags are not consulted for that
// decision. present names Go fields already set in a composite literal.
// A nil present map claims this struct's own JSON names at depth before
// walking embeddings, so an unset outer field dominates same-depth
// promoted conflicts. A non-nil present map means those names were
// already claimed.
// omitempty skips only kinds jsonOmitemptyOmitsZero reports as empty, so
// zero structs and non-zero-length arrays are still filled, but those
// omitted named fields still join dominance: a winner suppresses later
// deeper writes and deletes an earlier value without writing its own.
// A field whose mode tag is "-" is ignored entirely. JSON uses
// parseFieldTag (json:"-", or xml:"-" when json is absent). XML and form
// use only their own tag, so json:"-" does not skip a field in those
// modes. emit is false when walking a nil embedded pointer: promoted
// names still join conflict detection, but values are not written and
// nil pointers are never expanded into zeros. visiting stops recursive
// nil-pointer type walks; value embeddings still use embed visit/depth
// limits.
func zeroStructFieldsN(st *types.Struct, tag string, b *exampleBudget, out map[string]any, seen map[string]int, present map[string]bool, depth int, visiting map[*types.Struct]bool, emit bool) bool {
	if st == nil {
		return true
	}
	if !emit && visiting[st] {
		return true
	}
	if !takeEmbedVisit(b, depth) {
		return false
	}
	if !emit {
		if visiting == nil {
			visiting = map[*types.Struct]bool{}
		}
		visiting[st] = true
		defer delete(visiting, st)
	}
	if tag == "" {
		tag = "json"
	}
	// present == nil means this walk owns claiming: zero values and
	// unresolved/nil embeddings. A non-nil present map means
	// fillStructLitFields or notePresentJSONNames already claimed this
	// struct's own names, including unset fields that dominate promoted
	// same-depth conflicts.
	if present == nil {
		if !noteOwnJSONNames(st, tag, seen, depth) {
			return false
		}
	}
	for i := 0; i < st.NumFields(); i++ {
		f := st.Field(i)
		if f.Name() == "XMLName" {
			continue
		}
		if !f.Exported() && !f.Embedded() {
			continue
		}
		if present[f.Name()] {
			// Explicit Go field, including when the JSON name differs, and
			// an explicitly set embedded struct (promoted fields already
			// represented by that value, with names in seen). Skip filling.
			continue
		}
		name, opts := fieldNameForExampleTag(st.Tag(i), f.Name(), tag)
		if name == "-" {
			continue
		}
		required := !opts.omitempty && !opts.omitzero && f.Exported()
		// Embedded structs flatten when the tag has no explicit name,
		// matching encoding/json. json:"TaggedInner" stays nested even
		// though the name equals the Go field name. json:",omitempty" has
		// no name and still flattens. XML and form look up only their own
		// tag (or the Go field name), matching schema.go, so a json-only
		// rename does not block XML flattening. xml:"Inner" on Inner
		// still inlines. omitempty/omitzero are applied after this
		// decision so they do not change which embeddings flatten.
		// Same-depth name conflicts omit the example rather than
		// publishing the wrong shape.
		if embedFlattens(f, st.Tag(i), tag) {
			// A flattening embedding has no JSON name of its own, even
			// when tagged omitempty/omitzero (a nil embedded pointer
			// with json:",omitempty"). Inner exported fields still walk
			// and apply dominance; the wrapper does not register.
			inner := structOf(f.Type())
			if inner == nil {
				if required || b.failed() {
					return false
				}
				continue
			}
			childEmit := emit && !isEmbeddedStructPointer(f.Type())
			if !zeroStructFieldsN(inner, tag, b, out, seen, nil, depth+1, visiting, childEmit) {
				return false
			}
			continue
		}
		if !f.Exported() {
			continue
		}
		if !jsonNameWrite(seen, name, depth) {
			continue
		}
		omitted := opts.omitzero || (opts.omitempty && jsonOmitemptyOmitsZero(f.Type()))
		if !emit || omitted {
			// A nil embedded pointer or an omitted (omitempty-zero /
			// omitzero) named field wins this name at a shallower depth
			// than an earlier promoted field. encoding/json omits the
			// name; drop any value already written. The omitted field
			// does not write a value of its own. Present composite-
			// literal fields are skipped via present, so this delete
			// does not run for them.
			delete(out, name)
			continue
		}
		z, ok := zeroJSONExampleN(f.Type(), tag, b)
		if !ok {
			if b.failed() || required {
				return false
			}
			continue
		}
		out[name] = z
	}
	return true
}

func takeEmbedVisit(b *exampleBudget, depth int) bool {
	if b == nil {
		return false
	}
	if b.exhausted || depth > maxEmbedDepth || b.embeds >= maxExampleNodes {
		b.fail()
		return false
	}
	b.embeds++
	return true
}

// noteOwnJSONNames records JSON names of st's non-flattening exported fields
// at depth. Names are claimed whether or not a composite-literal key is
// present, so an unset outer field still dominates same-depth promoted
// conflicts (encoding/json zero-fills it). json:"-" is ignored. Two fields
// that share a name at this depth omit the example unless a shallower field
// already owns the name. Callers must invoke this once per struct per walk
// (fillStructLitFields, notePresentJSONNames, or zeroStructFieldsN when
// present is nil) so a second claim at the same depth is a sibling conflict.
func noteOwnJSONNames(st *types.Struct, tag string, seen map[string]int, depth int) bool {
	if st == nil {
		return true
	}
	if tag == "" {
		tag = "json"
	}
	claimed := map[string]struct{}{}
	for i := 0; i < st.NumFields(); i++ {
		f := st.Field(i)
		if f.Name() == "XMLName" {
			continue
		}
		if embedFlattens(f, st.Tag(i), tag) {
			continue
		}
		if !f.Exported() {
			continue
		}
		name, _ := fieldNameForExampleTag(st.Tag(i), f.Name(), tag)
		if name == "-" {
			continue
		}
		if _, dup := claimed[name]; dup {
			if prev, exists := seen[name]; exists && prev < depth {
				continue
			}
			return false
		}
		claimed[name] = struct{}{}
		if prev, exists := seen[name]; exists {
			if prev < depth {
				continue
			}
			if prev == depth {
				return false
			}
		}
		seen[name] = depth
	}
	return true
}

// jsonNameWrite reports whether a field at depth should write name. A
// shallower claim wins and is left untouched. The name should already have
// been claimed by noteOwnJSONNames at this depth; a missing entry is claimed
// here so a write still records dominance.
func jsonNameWrite(seen map[string]int, name string, depth int) bool {
	prev, exists := seen[name]
	if exists && prev < depth {
		return false
	}
	if !exists || prev > depth {
		seen[name] = depth
	}
	return true
}

func structOf(t types.Type) *types.Struct {
	if t == nil {
		return nil
	}
	t = deref(types.Unalias(t))
	if named, ok := t.(*types.Named); ok {
		t = named.Underlying()
	}
	st, _ := types.Unalias(t).(*types.Struct)
	return st
}

// embedFlattens reports whether an embedded struct (or pointer to struct)
// is inlined into the enclosing object. JSON (tag "" or "json") uses
// jsonEmbedFlattens; XML and form use nonJSONEmbedFlattens.
func embedFlattens(f *types.Var, fieldTag, tag string) bool {
	if f == nil || !f.Embedded() || !isStructLike(f.Type()) {
		return false
	}
	if tag == "" || tag == "json" {
		return jsonEmbedFlattens(fieldTag, tag)
	}
	return nonJSONEmbedFlattens(fieldTag, f.Name(), tag)
}

// jsonEmbedFlattens reports whether an embedded field is inlined by
// encoding/json. An explicit tag name stays nested even when it equals the
// Go field name. json:",omitempty" has no name and still flattens.
// Callers must apply this only for JSON (tagKey "" or "json"); XML and
// form use nonJSONEmbedFlattens.
func jsonEmbedFlattens(tag, tagKey string) bool {
	if tagKey == "" {
		tagKey = "json"
	}
	name, _, ok := lookupStructTag(tag, tagKey)
	return !ok || name == ""
}

// nonJSONEmbedFlattens reports whether an embedded struct is inlined in XML
// or form mode. Only the mode's own tag is consulted; if it is absent or its
// name is empty, the Go field name is used, matching fieldNameForSchemaTag.
// json:"renamed" on Inner therefore does not block XML flattening.
func nonJSONEmbedFlattens(tag, fieldName, tagKey string) bool {
	if tagKey == "" {
		tagKey = "json"
	}
	name, _, ok := lookupStructTag(tag, tagKey)
	if !ok || name == "" {
		name = fieldName
	}
	return name == fieldName
}

// isEmbeddedStructPointer reports whether t is a pointer to a struct (possibly
// named). A zero value of that field is a nil pointer, so encoding/json does
// not emit the child's field values; the names still participate in dominance.
func isEmbeddedStructPointer(t types.Type) bool {
	if t == nil {
		return false
	}
	t = types.Unalias(t)
	if named, ok := t.(*types.Named); ok {
		t = named.Underlying()
	}
	ptr, ok := types.Unalias(t).(*types.Pointer)
	if !ok {
		return false
	}
	return isStructLike(ptr.Elem())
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

// explicitJSONOmits reports whether encoding/json would drop this field
// value for omitempty or omitzero. The options combine with OR: omit if
// either predicate succeeds. Interface and pointer omitempty follows
// nilness only (already handled by isNilValue), so a populated interface
// holding 0 or a non-nil pointer to an empty struct is kept. Struct
// omitzero uses the AST so a non-nil empty slice or map inside the
// struct is not treated as a Go zero value. p may be nil; scalar identifier
// resolution then falls back to constants and literals.
func explicitJSONOmits(p *Program, pkg *packages.Package, expr ast.Expr, v any, t types.Type, opts jsonOpts) bool {
	if opts.omitzero && jsonFieldIsZero(p, pkg, expr, v, t) {
		return true
	}
	if opts.omitempty && jsonOmitemptyOmitsValue(v, t) {
		return true
	}
	return false
}

// jsonOmitemptyOmitsValue reports whether encoding/json omitempty drops v
// for a field of type t. Interface and pointer fields are omitted only
// when nil; that case is handled before evaluation, so a populated
// interface or pointer is kept even if the inner JSON looks empty.
func jsonOmitemptyOmitsValue(v any, t types.Type) bool {
	switch jsonUnderlying(t).(type) {
	case *types.Pointer, *types.Interface:
		return false
	}
	return jsonOmitemptyOmitsZero(t) && isJSONEmptyValue(v)
}

func jsonUnderlying(t types.Type) types.Type {
	if t == nil {
		return nil
	}
	t = types.Unalias(t)
	if named, ok := t.(*types.Named); ok {
		t = named.Underlying()
	}
	return types.Unalias(t)
}

func jsonFieldIsZero(p *Program, pkg *packages.Package, expr ast.Expr, v any, t types.Type) bool {
	// encoding/json consults IsZero only on the field whose tag has
	// omitzero, not on nested members. A custom IsZero cannot be executed
	// here, so the field follows the unresolved-value policy: omit it
	// rather than publish a structurally inferred result. That can also
	// exclude a field whose IsZero() would return false. time.Time and
	// *time.Time keep their existing known zero handling.
	if jsonOmitZeroUsesCustomIsZero(t) {
		return true
	}
	switch jsonUnderlying(t).(type) {
	case *types.Struct, *types.Array:
		return jsonExprIsZero(p, pkg, expr, t)
	}
	return jsonExampleIsZero(v, t)
}

// jsonOmitZeroUsesCustomIsZero reports whether encoding/json would consult
// an IsZero() bool method on a field of type t tagged omitzero.
// See encoding/json encode.go: interface implementing isZeroer; pointer
// implementing isZeroer; value implementing isZeroer; or pointer-to-value
// implementing isZeroer (pointer-receiver methods count).
func jsonOmitZeroUsesCustomIsZero(t types.Type) bool {
	if t == nil {
		return false
	}
	t = types.Unalias(t)
	if isJSONTimeTimeField(t) {
		return false
	}
	return jsonTypeImplementsIsZeroer(t)
}

func isJSONTimeTimeField(t types.Type) bool {
	t = types.Unalias(t)
	if named, ok := t.(*types.Named); ok {
		return isNamedTimeTime(named)
	}
	ptr, ok := t.(*types.Pointer)
	if !ok {
		return false
	}
	named, ok := types.Unalias(ptr.Elem()).(*types.Named)
	return ok && isNamedTimeTime(named)
}

func jsonTypeImplementsIsZeroer(t types.Type) bool {
	if t == nil {
		return false
	}
	t = types.Unalias(t)
	if jsonMethodSetHasIsZero(t) {
		return true
	}
	return jsonMethodSetHasIsZero(types.NewPointer(t))
}

func jsonMethodSetHasIsZero(t types.Type) bool {
	return jsonMethodSetHasResults(t, "IsZero", types.Typ[types.Bool])
}

// jsonMethodSetHasResults reports whether t's method set has a zero-argument
// method named name whose result types are identical to results after Unalias.
// Defined types (type Flag bool) are not identical to the predeclared type
// they wrap; aliases (type AliasBool = bool) are.
func jsonMethodSetHasResults(t types.Type, name string, results ...types.Type) bool {
	if t == nil {
		return false
	}
	sel := types.NewMethodSet(t).Lookup(nil, name)
	if sel == nil {
		return false
	}
	sig, ok := sel.Type().(*types.Signature)
	if !ok || sig.Params().Len() != 0 || sig.Results().Len() != len(results) {
		return false
	}
	for i, want := range results {
		if !types.Identical(types.Unalias(sig.Results().At(i).Type()), types.Unalias(want)) {
			return false
		}
	}
	return true
}

func jsonByteSliceAndErrorResults() []types.Type {
	return []types.Type{
		types.NewSlice(types.Typ[types.Byte]),
		types.Universe.Lookup("error").Type(),
	}
}

// jsonTypeHasValueMarshaler reports whether t's value method set implements
// json.Marshaler or encoding.TextMarshaler. Pointer-receiver methods are not
// included; encoding/json does not call them for a value boxed in an
// interface (interface.Elem is not addressable).
func jsonTypeHasValueMarshaler(t types.Type) bool {
	if t == nil {
		return false
	}
	t = types.Unalias(t)
	results := jsonByteSliceAndErrorResults()
	return jsonMethodSetHasResults(t, "MarshalJSON", results...) ||
		jsonMethodSetHasResults(t, "MarshalText", results...)
}

// jsonExprIsZero reports whether expr is the Go zero value of t, or cannot
// be decided. omitzero omits unless the value is proven non-zero: unknown
// members (unresolved identifiers, calls, and other forms the AST check
// cannot evaluate) are treated as zero so the enclosing omitzero field is
// omitted rather than published from a partial inference.
//
// Composite-literal slices and maps are non-nil even when empty, so they
// are not zero. Unspecified struct fields are zero. Nil is zero. Identifiers
// are resolved through var initializers when p is non-nil so xs := []int{}
// and p := (*int)(nil) can be decided. Unresolved scalars follow the same
// unknown rule as unresolved nillable members.
func jsonExprIsZero(p *Program, pkg *packages.Package, expr ast.Expr, t types.Type) bool {
	return jsonExprIsZeroN(p, pkg, expr, t, nil, 0)
}

const maxJSONZeroResolveDepth = 16

func jsonExprIsZeroN(p *Program, pkg *packages.Package, expr ast.Expr, t types.Type, visiting map[types.Object]bool, depth int) bool {
	if expr == nil {
		return true
	}
	expr = unparen(expr)
	if depth > maxJSONZeroResolveDepth {
		return true
	}
	if obj, rhs, ok := jsonVarInit(p, pkg, expr); ok {
		if visiting[obj] {
			return true
		}
		if visiting == nil {
			visiting = map[types.Object]bool{}
		}
		visiting[obj] = true
		if isInterfaceType(t) && (isNilValue(pkg, rhs) || isNilOrNilConv(pkg, rhs)) {
			// Following a nil initializer must keep the variable's declared
			// type: boxing a concrete nil (nil slice, map, pointer) yields a
			// non-nil interface. A nil interface variable is still zero.
			if ot := obj.Type(); ot != nil && !isInterfaceType(ot) {
				delete(visiting, obj)
				return false
			}
		}
		z := jsonExprIsZeroN(p, pkg, rhs, t, visiting, depth+1)
		delete(visiting, obj)
		return z
	}
	if jsonExprIsNil(pkg, expr, t) {
		return true
	}
	if t == nil {
		return true
	}
	t = types.Unalias(t)
	if named, ok := t.(*types.Named); ok {
		t = named.Underlying()
		t = types.Unalias(t)
	}
	switch ut := t.(type) {
	case *types.Basic:
		return basicExprIsZero(p, pkg, expr)
	case *types.Pointer, *types.Interface, *types.Slice, *types.Map, *types.Chan, *types.Signature:
		return !jsonExprProvenNonNil(pkg, expr, ut)
	case *types.Array:
		return arrayExprIsZero(p, pkg, expr, ut)
	case *types.Struct:
		return structExprIsZero(p, pkg, expr, ut)
	default:
		return true
	}
}

func jsonVarInit(p *Program, pkg *packages.Package, expr ast.Expr) (types.Object, ast.Expr, bool) {
	if p == nil || pkg == nil || pkg.TypesInfo == nil {
		return nil, nil, false
	}
	expr = unparen(expr)
	var obj types.Object
	var pos token.Pos
	switch e := expr.(type) {
	case *ast.Ident:
		if e.Name == "nil" || e.Name == "true" || e.Name == "false" {
			return nil, nil, false
		}
		obj = pkg.TypesInfo.ObjectOf(e)
		pos = e.Pos()
	case *ast.SelectorExpr:
		obj = pkg.TypesInfo.ObjectOf(e.Sel)
		pos = e.Sel.Pos()
	default:
		return nil, nil, false
	}
	if obj == nil {
		return nil, nil, false
	}
	v, isVar := obj.(*types.Var)
	if !isVar {
		return nil, nil, false
	}
	// Instance field selectors share one *types.Var across every receiver,
	// so varInits cannot tell a.Name from b.Name. Prefer unresolved over a
	// wrong value. Package-level variables selected from another package
	// (pkg.VarName) are not fields and still resolve.
	if v.IsField() {
		return nil, nil, false
	}
	rhs, ok := p.varInitAt(obj, pos)
	if !ok || rhs == nil {
		return nil, nil, false
	}
	if p.aggregateMutated(obj, pos) {
		return nil, nil, false
	}
	return obj, rhs, true
}

func jsonResolveExpr(p *Program, pkg *packages.Package, expr ast.Expr) ast.Expr {
	if p == nil || pkg == nil {
		return expr
	}
	seen := map[types.Object]bool{}
	for i := 0; i < maxJSONZeroResolveDepth; i++ {
		obj, rhs, ok := jsonVarInit(p, pkg, expr)
		if !ok || seen[obj] {
			return expr
		}
		seen[obj] = true
		expr = rhs
	}
	return expr
}

// jsonExprProvenNonNil reports whether expr is a form that cannot be the
// nil value of t: &x, &T{}, new(T), make(...), a composite literal, or a
// value boxed in an interface.
func jsonExprProvenNonNil(pkg *packages.Package, expr ast.Expr, t types.Type) bool {
	expr = unparen(expr)
	switch jsonUnderlying(t).(type) {
	case *types.Pointer:
		return jsonExprIsAddrOrNew(pkg, expr)
	case *types.Slice, *types.Map:
		return compositeLitOf(expr) != nil || jsonExprIsBuiltinCall(pkg, expr, "make")
	case *types.Interface:
		return jsonIfaceExprProvenNonNil(pkg, expr)
	case *types.Chan:
		return jsonExprIsBuiltinCall(pkg, expr, "make")
	default:
		return false
	}
}

func jsonExprIsAddrOrNew(pkg *packages.Package, expr ast.Expr) bool {
	expr = unparen(expr)
	if u, ok := expr.(*ast.UnaryExpr); ok && u.Op == token.AND {
		return true
	}
	return jsonExprIsBuiltinCall(pkg, expr, "new")
}

func jsonExprIsBuiltinCall(pkg *packages.Package, expr ast.Expr, name string) bool {
	call, ok := unparen(expr).(*ast.CallExpr)
	if !ok {
		return false
	}
	fun := unparen(call.Fun)
	id, ok := fun.(*ast.Ident)
	if !ok || id.Name != name {
		return false
	}
	if pkg == nil || pkg.TypesInfo == nil {
		return true
	}
	obj := pkg.TypesInfo.ObjectOf(id)
	return obj != nil && obj == types.Universe.Lookup(name)
}

func jsonIfaceExprProvenNonNil(pkg *packages.Package, expr ast.Expr) bool {
	expr = unparen(expr)
	for {
		call, ok := expr.(*ast.CallExpr)
		if !ok || len(call.Args) != 1 || !isTypeConversion(pkg, call) {
			break
		}
		if !isInterfaceType(convTargetType(pkg, call)) {
			// Concrete conversion such as (*int)(nil) or int(0) boxes a
			// dynamic type, so the interface value is non-nil.
			return true
		}
		expr = unparen(call.Args[0])
	}
	if expr == nil {
		return false
	}
	if pkg != nil && pkg.TypesInfo != nil {
		if tv, ok := pkg.TypesInfo.Types[expr]; ok {
			if tv.Value != nil {
				// Named constants, qualified constants, and constant
				// expressions boxed into an interface are non-nil.
				return true
			}
			if tv.IsNil() {
				return false
			}
		}
		switch e := expr.(type) {
		case *ast.Ident:
			if e.Name == "true" || e.Name == "false" {
				return true
			}
			if obj := pkg.TypesInfo.ObjectOf(e); obj != nil {
				if _, ok := obj.(*types.Const); ok {
					return true
				}
			}
			return false
		case *ast.SelectorExpr:
			if obj := pkg.TypesInfo.ObjectOf(e.Sel); obj != nil {
				if _, ok := obj.(*types.Const); ok {
					return true
				}
			}
		}
	}
	if id, ok := expr.(*ast.Ident); ok {
		return id.Name == "true" || id.Name == "false"
	}
	return true
}

func basicExprIsZero(p *Program, pkg *packages.Package, expr ast.Expr) bool {
	expr = unparen(expr)
	if pkg != nil && pkg.TypesInfo != nil && expr != nil {
		if tv, ok := pkg.TypesInfo.Types[expr]; ok && tv.Value != nil {
			return constantIsZero(tv.Value)
		}
	}
	switch e := expr.(type) {
	case *ast.BasicLit:
		return isJSONEmptyValue(basicLitValue(e))
	case *ast.Ident:
		if e.Name == "false" {
			return true
		}
		if e.Name == "true" {
			return false
		}
	case *ast.UnaryExpr:
		if e.Op == token.ADD || e.Op == token.SUB {
			return basicExprIsZero(p, pkg, e.X)
		}
	}
	// Typed scalar evaluation for identifiers (empty := ""). Do not charge
	// the example node budget; this is only a zero decision. A nil Program
	// keeps the constant/literal behavior above.
	if p != nil {
		if s, ok := p.stringValue(pkg, expr); ok {
			return s == ""
		}
		if n, ok := p.exampleIntValue(pkg, expr); ok {
			return n == 0
		}
	}
	// Cannot decide: omitzero treats unknown scalars as zero.
	return true
}

func constantIsZero(v constant.Value) bool {
	if v == nil {
		return false
	}
	switch v.Kind() {
	case constant.Bool:
		return !constant.BoolVal(v)
	case constant.String:
		return constant.StringVal(v) == ""
	case constant.Int, constant.Float:
		return constant.Sign(v) == 0
	case constant.Unknown, constant.Complex:
		return false
	default:
		return false
	}
}

func arrayExprIsZero(p *Program, pkg *packages.Package, expr ast.Expr, arr *types.Array) bool {
	if arr == nil {
		return true
	}
	lit := compositeLitOf(expr)
	if lit == nil {
		return true
	}
	elem := arr.Elem()
	for _, elt := range lit.Elts {
		val := elt
		if kv, ok := elt.(*ast.KeyValueExpr); ok {
			val = kv.Value
		}
		if !jsonExprIsZero(p, pkg, val, elem) {
			return false
		}
	}
	return true
}

func structExprIsZero(p *Program, pkg *packages.Package, expr ast.Expr, st *types.Struct) bool {
	if st == nil {
		return true
	}
	lit := compositeLitOf(expr)
	if lit == nil {
		return true
	}
	vals := structLitFieldExprs(lit, st)
	for i := 0; i < st.NumFields(); i++ {
		f := st.Field(i)
		if f.Name() == "_" {
			// Blank fields are discarded; they do not participate in the
			// Go zero value. Non-blank unexported fields still do.
			continue
		}
		val, ok := vals[f.Name()]
		if !ok {
			continue
		}
		if !jsonExprIsZero(p, pkg, val, f.Type()) {
			return false
		}
	}
	return true
}

func structLitFieldExprs(lit *ast.CompositeLit, st *types.Struct) map[string]ast.Expr {
	out := map[string]ast.Expr{}
	if lit == nil || st == nil {
		return out
	}
	positional := 0
	for _, elt := range lit.Elts {
		if kv, ok := elt.(*ast.KeyValueExpr); ok {
			if name := identName(kv.Key); name != "" {
				out[name] = kv.Value
			}
			continue
		}
		if positional < st.NumFields() {
			out[st.Field(positional).Name()] = elt
			positional++
		}
	}
	return out
}

func jsonExampleIsZero(v any, t types.Type) bool {
	if v == nil {
		return true
	}
	t = types.Unalias(t)
	if named, ok := t.(*types.Named); ok {
		if isNamedTimeTime(named) {
			s, ok := v.(string)
			return ok && (s == "" || s == zeroTimeJSON)
		}
		t = named.Underlying()
		t = types.Unalias(t)
	}
	switch t.(type) {
	case *types.Slice, *types.Map, *types.Pointer, *types.Interface:
		return false
	case *types.Struct:
		// Struct zero-ness is decided from the AST in jsonExprIsZero so
		// nil versus empty collections are not lost after evaluation.
		return false
	}
	return isJSONEmptyValue(v)
}

func isJSONEmptyValue(v any) bool {
	if v == nil {
		return true
	}
	switch x := v.(type) {
	case bool:
		return !x
	case string:
		return x == ""
	case int:
		return x == 0
	case int8:
		return x == 0
	case int16:
		return x == 0
	case int32:
		return x == 0
	case int64:
		return x == 0
	case uint:
		return x == 0
	case uint8:
		return x == 0
	case uint16:
		return x == 0
	case uint32:
		return x == 0
	case uint64:
		return x == 0
	case float32:
		return x == 0
	case float64:
		return x == 0
	case json.Number:
		n, err := x.Float64()
		return err == nil && n == 0
	case []any:
		return len(x) == 0
	case map[string]any:
		return len(x) == 0
	default:
		return false
	}
}

func (p *Program) exampleFromStructLitN(pkg *packages.Package, lit *ast.CompositeLit, st *types.Struct, tag string, b *exampleBudget) any {
	if !takeExampleNode(b) {
		return nil
	}
	out := map[string]any{}
	present := map[string]bool{}
	seen := map[string]int{}
	unresolved := false
	if !p.fillStructLitFields(pkg, lit, st, tag, b, out, seen, present, 0, &unresolved) {
		return nil
	}
	if !zeroStructFieldsN(st, tag, b, out, seen, present, 0, nil, true) {
		return nil
	}
	if len(out) == 0 {
		if unresolved {
			return nil
		}
		return map[string]any{}
	}
	return out
}

// fillStructLitFields writes present composite-literal fields into out.
// Positional elements are indexed over every struct field (including
// unexported and blank fields), matching structLitFieldExprs; a field is
// skipped for JSON output only when it is neither exported nor a
// flattening embedding (embedFlattens, not merely Embedded). Keyed
// unexported non-embedded fields are counted as present for the parent's
// zero value but are not written. Own non-flattening JSON names are
// claimed at depth before walking present flattened embeddings, so an
// outer field (present or unset) dominates equal-depth promoted
// conflicts. A present embedded struct that flattens is inlined: its
// literal's keys merge into out at depth+1 (promoted names), unset inner
// fields are zero-filled, and an explicit nil embedded pointer
// contributes no promoted values. json:"Inner" stays nested. Same-depth
// name conflicts that no shallower field resolves return false so the
// enclosing example is omitted. A winning explicit field that emits
// nothing (nil with omitempty/omitzero, a nil that is not written, an
// omitempty/omitzero zero, or an unrepresentable non-required value)
// deletes any previously written value for that name. unresolved records
// required fields whose values could not be represented, so an empty
// result omits the example rather than publishing {}.
func (p *Program) fillStructLitFields(pkg *packages.Package, lit *ast.CompositeLit, st *types.Struct, tag string, b *exampleBudget, out map[string]any, seen map[string]int, present map[string]bool, depth int, unresolved *bool) bool {
	if st == nil || lit == nil {
		return true
	}
	if !noteOwnJSONNames(st, tag, seen, depth) {
		return false
	}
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
			if positional >= st.NumFields() {
				continue
			}
			field = st.Field(positional)
			fieldTag = st.Tag(positional)
			positional++
		}
		if field == nil || field.Name() == "XMLName" {
			continue
		}
		present[field.Name()] = true
		orig := val
		val = jsonResolveExpr(p, pkg, val)
		if embedFlattens(field, fieldTag, tag) {
			inner := structOf(field.Type())
			if inner == nil {
				if b.failed() {
					return false
				}
				continue
			}
			if isNilValue(pkg, val) {
				if !zeroStructFieldsN(inner, tag, b, out, seen, nil, depth+1, nil, false) {
					return false
				}
				continue
			}
			innerLit := compositeLitOf(val)
			if innerLit != nil {
				innerPresent := map[string]bool{}
				if !p.fillStructLitFields(pkg, innerLit, inner, tag, b, out, seen, innerPresent, depth+1, unresolved) {
					return false
				}
				if !zeroStructFieldsN(inner, tag, b, out, seen, innerPresent, depth+1, nil, true) {
					return false
				}
				continue
			}
			v := p.exampleFromExprTagN(pkg, val, tag, b)
			if b.failed() {
				return false
			}
			if v == nil {
				if !zeroStructFieldsN(inner, tag, b, out, seen, nil, depth+1, nil, false) {
					return false
				}
			}
			continue
		}
		if !field.Exported() {
			continue
		}
		name, opts := fieldNameForExampleTag(fieldTag, field.Name(), tag)
		if name == "-" {
			continue
		}
		if !p.writeStructLitField(pkg, val, orig, field.Type(), name, opts, tag, b, out, seen, depth, unresolved) {
			return false
		}
	}
	return true
}

// writeStructLitField writes a winning composite-literal field into out.
// A shallower owner of name is left unchanged. When this field wins but
// emits nothing, a previously written promoted value is deleted, matching
// zeroStructFieldsN for omitted winners.
func (p *Program) writeStructLitField(pkg *packages.Package, val ast.Expr, orig ast.Expr, fieldType types.Type, name string, opts jsonOpts, tag string, b *exampleBudget, out map[string]any, seen map[string]int, depth int, unresolved *bool) bool {
	if !jsonNameWrite(seen, name, depth) {
		return true
	}
	if isNilValue(pkg, val) {
		// Typed-nil JSON null emission is JSON-only. XML/form keep the
		// generic omitempty/omitzero path: encoding/xml omits a nil *int
		// boxed in an interface rather than writing a null element.
		if tag == "" || tag == "json" {
			if v := jsonConcreteVar(p, pkg, orig); v != nil && isInterfaceType(fieldType) {
				// Walked the initializer chain to a concrete (non-interface)
				// variable. jsonResolveExpr followed a nil initializer and lost
				// that type. Check custom marshaling before inferring JSON
				// null: a named nil slice/map with a value MarshalJSON/MarshalText
				// is not null, and chan/func cannot be represented. A plain
				// []int nil boxed in an interface still emits null. omitempty
				// does not drop a non-nil interface that holds a typed nil.
				if jsonNilTypeEmitsJSONNull(v.Type()) && typeAcceptsJSONNull(fieldType) {
					if !takeExampleNode(b) {
						return false
					}
					out[name] = nil
					return true
				}
				delete(out, name)
				if unresolved != nil {
					*unresolved = true
				}
				return true
			}
		}
		if opts.omitempty || opts.omitzero {
			delete(out, name)
			return true
		}
		if typeAcceptsJSONNull(fieldType) {
			if !takeExampleNode(b) {
				return false
			}
			out[name] = nil
			return true
		}
		delete(out, name)
		return true
	}
	// An interface holding a typed nil pointer encodes as JSON null and is
	// not omitted by omitempty. isNilValue stays false for (*int)(nil) so
	// that omitempty on an interface field does not drop it.
	// Boxed nil slices and maps with json.Marshaler / encoding.TextMarshaler
	// (value methods) are left unresolved: encoding/json would call those
	// methods rather than emit null. Chan and func values are unsupported.
	// Ordinary nil pointers still encode as null, including when the pointer
	// type has marshaling methods. XML/form skip this branch so omitempty
	// still drops the field rather than publishing JSON null.
	if (tag == "" || tag == "json") && isInterfaceType(fieldType) && jsonInterfaceHoldsTypedNil(pkg, val) {
		if jsonBoxedNilEmitsJSONNull(pkg, val) && typeAcceptsJSONNull(fieldType) {
			if !takeExampleNode(b) {
				return false
			}
			out[name] = nil
			return true
		}
		delete(out, name)
		if unresolved != nil {
			*unresolved = true
		}
		return true
	}
	v := p.exampleFromExprTagN(pkg, val, tag, b)
	if b.failed() {
		return false
	}
	if v == nil || explicitJSONOmits(p, pkg, val, v, fieldType, opts) {
		delete(out, name)
		if v == nil && !opts.omitempty && !opts.omitzero && unresolved != nil {
			*unresolved = true
		}
		return true
	}
	out[name] = v
	return true
}

// compositeLitOf returns the composite literal behind expr, unwrapping
// parentheses and a leading address operator (&Inner{...}).
func compositeLitOf(expr ast.Expr) *ast.CompositeLit {
	expr = unparen(expr)
	if expr == nil {
		return nil
	}
	if u, ok := expr.(*ast.UnaryExpr); ok && u.Op == token.AND {
		expr = unparen(u.X)
	}
	lit, _ := expr.(*ast.CompositeLit)
	return lit
}

// zeroFillMissingStructFields adds JSON zeros for fields that were not
// present in the struct literal. Embeddings flatten with the same dominance
// rules as zeroStructFieldsN: JSON nests an explicit tag name; XML and form
// flatten when the mode's own tag name (or the Go field name) equals the
// field name. omitempty skips only jsonOmitemptyOmitsZero kinds; omitzero
// fields stay omitted; both still join dominance. A failed charge,
// traversal limit, or unrepresentable required field omits the enclosing
// example.
func zeroFillMissingStructFields(st *types.Struct, tag string, b *exampleBudget, out map[string]any, present map[string]bool) bool {
	if st == nil {
		return true
	}
	seen := map[string]int{}
	if !notePresentJSONNames(st, tag, present, seen, b) {
		return false
	}
	return zeroStructFieldsN(st, tag, b, out, seen, present, 0, nil, true)
}

// notePresentJSONNames records JSON names of this struct's own fields and of
// fields set in the struct literal so later flattening cannot overwrite
// them. Own non-flattening names are claimed at depth 0 first, including
// unset fields, so they dominate same-depth promoted conflicts. A present
// embedded struct that flattens does not register its type name; promoted
// names are recorded at depth >= 1, and two flattening embeddings that
// share a name at the same depth omit the example unless a shallower field
// owns the name.
func notePresentJSONNames(st *types.Struct, tag string, present map[string]bool, seen map[string]int, b *exampleBudget) bool {
	if st == nil {
		return true
	}
	if tag == "" {
		tag = "json"
	}
	if !noteOwnJSONNames(st, tag, seen, 0) {
		return false
	}
	if len(present) == 0 {
		return true
	}
	for i := 0; i < st.NumFields(); i++ {
		f := st.Field(i)
		if !present[f.Name()] {
			continue
		}
		if !embedFlattens(f, st.Tag(i), tag) {
			continue
		}
		inner := structOf(f.Type())
		if inner == nil {
			continue
		}
		if !notePromotedJSONNames(inner, tag, seen, 1, nil, b) {
			return false
		}
	}
	return true
}

// notePromotedJSONNames records reachable JSON names of st at depth for
// encoding/json embedding dominance without writing values. Own
// non-flattening names are claimed before nested flattening embeddings
// recurse, so an unset field at this depth dominates equal-depth
// promoted conflicts. Same-depth conflicts that no shallower field
// resolves return false.
func notePromotedJSONNames(st *types.Struct, tag string, seen map[string]int, depth int, visiting map[*types.Struct]bool, b *exampleBudget) bool {
	if st == nil {
		return true
	}
	if visiting[st] {
		return true
	}
	if !takeEmbedVisit(b, depth) {
		return false
	}
	if visiting == nil {
		visiting = map[*types.Struct]bool{}
	}
	visiting[st] = true
	defer delete(visiting, st)
	if tag == "" {
		tag = "json"
	}
	if !noteOwnJSONNames(st, tag, seen, depth) {
		return false
	}
	for i := 0; i < st.NumFields(); i++ {
		f := st.Field(i)
		if f.Name() == "XMLName" {
			continue
		}
		if !embedFlattens(f, st.Tag(i), tag) {
			continue
		}
		inner := structOf(f.Type())
		if inner == nil {
			continue
		}
		if !notePromotedJSONNames(inner, tag, seen, depth+1, visiting, b) {
			return false
		}
	}
	return true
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

// jsonExprIsNil reports whether expr is a nil value of field type t for
// omitzero's Go-zero check. Nil-preserving conversions such as (*int)(nil),
// []T(nil), and map[K]V(nil) (and parenthesized forms) are nil of the
// conversion's type; TypesInfo.IsNil is false for those conversions. An
// interface holding a typed nil pointer — any((*int)(nil)) or (*int)(nil)
// converted to an interface — is not a nil interface. A conversion of a
// nil interface to an interface is nil.
//
// This recognition is scoped to the zero check rather than isNilValue.
// isNilValue also drives JSON null emission; treating (*int)(nil) as nil
// on an interface field would make omitempty drop a typed-nil interface
// value that encoding/json keeps as null.
func jsonExprIsNil(pkg *packages.Package, expr ast.Expr, t types.Type) bool {
	if isInterfaceType(t) {
		return isNilInterfaceExpr(pkg, expr)
	}
	if isNillableRefType(t) {
		return isNilOrNilConv(pkg, expr)
	}
	return isNilValue(pkg, expr)
}

func isInterfaceType(t types.Type) bool {
	_, ok := jsonUnderlying(t).(*types.Interface)
	return ok
}

func isNillableRefType(t types.Type) bool {
	switch jsonUnderlying(t).(type) {
	case *types.Pointer, *types.Slice, *types.Map, *types.Chan, *types.Signature:
		return true
	default:
		return false
	}
}

func isNilOrNilConv(pkg *packages.Package, expr ast.Expr) bool {
	if isNilValue(pkg, expr) {
		return true
	}
	return isNilPreservingConv(pkg, expr)
}

func isNilPreservingConv(pkg *packages.Package, expr ast.Expr) bool {
	expr = unparen(expr)
	call, ok := expr.(*ast.CallExpr)
	if !ok || len(call.Args) != 1 || !isTypeConversion(pkg, call) {
		return false
	}
	target := convTargetType(pkg, call)
	if !isNillableRefType(target) {
		return false
	}
	return isNilOrNilConv(pkg, call.Args[0])
}

func isNilInterfaceExpr(pkg *packages.Package, expr ast.Expr) bool {
	expr = unparen(expr)
	if isNilValue(pkg, expr) {
		return true
	}
	call, ok := expr.(*ast.CallExpr)
	if !ok || len(call.Args) != 1 || !isTypeConversion(pkg, call) {
		return false
	}
	if !isInterfaceType(convTargetType(pkg, call)) {
		return false
	}
	return isNilInterfaceExpr(pkg, call.Args[0])
}

// jsonInterfaceHoldsTypedNil reports whether expr is a non-nil interface
// value that boxes a nil pointer, slice, map, chan, or func, such as
// (*int)(nil) or any((*int)(nil)). encoding/json encodes ordinary typed
// nils as null; jsonBoxedNilEmitsJSONNull reports when that is safe.
func jsonInterfaceHoldsTypedNil(pkg *packages.Package, expr ast.Expr) bool {
	expr = unparen(expr)
	if isNilPreservingConv(pkg, expr) {
		return true
	}
	call, ok := expr.(*ast.CallExpr)
	if !ok || len(call.Args) != 1 || !isTypeConversion(pkg, call) {
		return false
	}
	if !isInterfaceType(convTargetType(pkg, call)) {
		return false
	}
	return jsonInterfaceHoldsTypedNil(pkg, call.Args[0])
}

// jsonBoxedNilEmitsJSONNull reports whether encoding/json would write JSON
// null for the typed-nil value boxed by expr. Nil pointers always encode as
// null, including when the pointer type has marshaling methods. Nil slices
// and maps encode as null unless the dynamic type's value method set
// implements json.Marshaler or encoding.TextMarshaler. Chan, func, and other
// types encoding/json rejects are not treated as null.
func jsonBoxedNilEmitsJSONNull(pkg *packages.Package, expr ast.Expr) bool {
	return jsonNilTypeEmitsJSONNull(jsonBoxedNilDynamicType(pkg, expr))
}

// jsonNilTypeEmitsJSONNull reports whether encoding/json would write JSON
// null for a nil value of t boxed in an interface. Nil pointers always
// encode as null. Nil slices and maps encode as null unless the type's
// value method set implements json.Marshaler or encoding.TextMarshaler.
// Chan, func, and other types encoding/json rejects are not treated as null.
func jsonNilTypeEmitsJSONNull(t types.Type) bool {
	if t == nil {
		return false
	}
	switch jsonUnderlying(t).(type) {
	case *types.Pointer:
		return true
	case *types.Slice, *types.Map:
		return !jsonTypeHasValueMarshaler(t)
	default:
		return false
	}
}

func jsonExprVar(pkg *packages.Package, expr ast.Expr) *types.Var {
	if pkg == nil || pkg.TypesInfo == nil || expr == nil {
		return nil
	}
	expr = unparen(expr)
	var obj types.Object
	switch e := expr.(type) {
	case *ast.Ident:
		if e.Name == "nil" || e.Name == "true" || e.Name == "false" {
			return nil
		}
		obj = pkg.TypesInfo.ObjectOf(e)
	case *ast.SelectorExpr:
		obj = pkg.TypesInfo.ObjectOf(e.Sel)
	default:
		return nil
	}
	v, ok := obj.(*types.Var)
	if !ok || v.IsField() {
		return nil
	}
	return v
}

// jsonConcreteVar walks the initializer chain from expr with jsonVarInit
// until a variable whose declared type is not an interface is found.
// Cycle protection matches jsonResolveExpr. A nil initializer reached
// from an interface variable returns nil so callers fall through to the
// generic nil path rather than treating a nil interface as a typed nil.
func jsonConcreteVar(p *Program, pkg *packages.Package, expr ast.Expr) *types.Var {
	seen := map[types.Object]bool{}
	for i := 0; i < maxJSONZeroResolveDepth; i++ {
		if v := jsonExprVar(pkg, expr); v != nil && !isInterfaceType(v.Type()) {
			return v
		}
		obj, rhs, ok := jsonVarInit(p, pkg, expr)
		if !ok || seen[obj] {
			return nil
		}
		seen[obj] = true
		expr = rhs
	}
	return nil
}

func jsonBoxedNilDynamicType(pkg *packages.Package, expr ast.Expr) types.Type {
	expr = unparen(expr)
	var last types.Type
	for expr != nil {
		call, ok := expr.(*ast.CallExpr)
		if !ok || len(call.Args) != 1 || !isTypeConversion(pkg, call) {
			break
		}
		target := convTargetType(pkg, call)
		if target == nil {
			break
		}
		last = target
		if isInterfaceType(target) {
			expr = unparen(call.Args[0])
			continue
		}
		return target
	}
	return last
}

func convTargetType(pkg *packages.Package, call *ast.CallExpr) types.Type {
	if pkg == nil || pkg.TypesInfo == nil || call == nil {
		return nil
	}
	fun := unparen(call.Fun)
	if tv, ok := pkg.TypesInfo.Types[fun]; ok && tv.IsType() {
		return tv.Type
	}
	if t := pkg.TypesInfo.TypeOf(fun); t != nil {
		return t
	}
	return pkg.TypesInfo.TypeOf(call)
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
