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
		if n, ok := p.intValue(pkg, e); ok {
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
			// Width-aware unsigned negation (-n for a uint8 param -> 255)
			// only needs the identifier fast path. Selectors such as
			// -http.StatusOK, where http is a local struct, must not hit
			// intValue's spelling-only status fallback.
			if _, ok := unparen(e.X).(*ast.Ident); ok {
				if n, ok := p.intValue(pkg, e); ok {
					return n
				}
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

func (p *Program) exampleFromMapLit(pkg *packages.Package, lit *ast.CompositeLit, tag string, elem types.Type) map[string]any {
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
		return nil
	}
	return out
}

func (p *Program) exampleFromListLit(pkg *packages.Package, lit *ast.CompositeLit, tag string, elem types.Type) []any {
	var out []any
	for _, elt := range lit.Elts {
		if kv, ok := elt.(*ast.KeyValueExpr); ok {
			elt = kv.Value
		}
		if isNilValue(pkg, elt) {
			if typeAcceptsJSONNull(elem) {
				out = append(out, nil)
			}
			continue
		}
		if v := p.exampleFromExprTag(pkg, elt, tag); v != nil {
			out = append(out, v)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func (p *Program) exampleFromStructLit(pkg *packages.Package, lit *ast.CompositeLit, st *types.Struct, tag string) map[string]any {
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
func pointerElemAllowsEmittedNull(elem types.Type) bool {
	elem = types.Unalias(elem)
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
