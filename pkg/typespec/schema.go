package typespec

import (
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"sort"
	"strconv"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
)

func (g *generator) writeSchemaDecl(b *strings.Builder, name string, ref *openapi3.SchemaRef) {
	id := ident(name)
	if ref == nil || (ref.Ref == "" && ref.Value == nil) {
		fmt.Fprintf(b, "alias %s = unknown;\n", id)
		return
	}
	if ref.Ref != "" {
		fmt.Fprintf(b, "alias %s = %s;\n", id, g.typeExpr(ref))
		return
	}
	s := ref.Value
	if isPlainObjectModel(s) {
		g.writeModel(b, id, s)
		return
	}
	fmt.Fprintf(b, "alias %s = %s;\n", id, g.renderSchema(s))
}

func isPlainObjectModel(s *openapi3.Schema) bool {
	if s == nil {
		return false
	}
	if s.Nullable || typeIncludesNull(s.Type) {
		return false
	}
	if s.Const != nil || len(s.Enum) > 0 {
		return false
	}
	if len(s.AllOf) > 0 || len(s.AnyOf) > 0 || len(s.OneOf) > 0 {
		return false
	}
	types := nonNullTypes(s.Type)
	if len(types) > 1 {
		return false
	}
	if len(types) == 1 && types[0] != openapi3.TypeObject {
		return false
	}
	if len(s.Properties) > 0 {
		return true
	}
	hasAdd := s.AdditionalProperties.Schema != nil || (s.AdditionalProperties.Has != nil && *s.AdditionalProperties.Has)
	return len(types) == 1 && types[0] == openapi3.TypeObject && !hasAdd
}

func (g *generator) writeModel(b *strings.Builder, name string, s *openapi3.Schema) {
	g.visiting[s]++
	defer func() { g.visiting[s]-- }()
	fmt.Fprintf(b, "model %s {\n", name)
	g.writeModelBody(b, "  ", s)
	b.WriteString("}\n")
}

func (g *generator) writeModelBody(b *strings.Builder, indent string, s *openapi3.Schema) {
	required := requiredSet(s.Required)
	keys := sortedSchemaKeys(s.Properties)
	for _, k := range keys {
		prop := s.Properties[k]
		if prop == nil {
			continue
		}
		if desc := propertyDoc(prop); desc != "" {
			fmt.Fprintf(b, "%s@doc(%s)\n", indent, quote(desc))
		}
		opt := "?"
		if required[k] {
			opt = ""
		}
		fmt.Fprintf(b, "%s%s%s: %s;\n", indent, ident(k), opt, g.typeExpr(prop))
	}
	if t, ok := g.additionalRecordType(s); ok {
		fmt.Fprintf(b, "%s...Record<%s>;\n", indent, t)
	}
}

func propertyDoc(ref *openapi3.SchemaRef) string {
	if ref == nil || ref.Value == nil || ref.Ref != "" {
		return ""
	}
	return ref.Value.Description
}

func (g *generator) additionalRecordType(s *openapi3.Schema) (string, bool) {
	if s == nil {
		return "", false
	}
	ap := s.AdditionalProperties
	if ap.Schema != nil {
		return g.typeExpr(ap.Schema), true
	}
	if ap.Has != nil && *ap.Has {
		return unknownType, true
	}
	return "", false
}

func (g *generator) typeExpr(ref *openapi3.SchemaRef) string {
	if ref == nil {
		return unknownType
	}
	if ref.Ref != "" {
		if name, ok := componentSchemaName(ref.Ref); ok {
			if identName, exists := g.schemaNames[name]; exists {
				return ident(identName)
			}
			if g.doc.Components != nil {
				if _, exists := g.doc.Components.Schemas[name]; exists {
					return ident(toPascal(name))
				}
			}
		}
		return unknownType
	}
	return g.renderSchema(ref.Value)
}

func (g *generator) renderSchema(s *openapi3.Schema) string {
	if s == nil {
		return unknownType
	}
	if g.visiting[s] > 0 {
		return unknownType
	}
	g.visiting[s]++
	defer func() { g.visiting[s]-- }()

	if s.Always != nil {
		if *s.Always {
			return unknownType
		}
		return "never"
	}

	nullable := s.Nullable || typeIncludesNull(s.Type)
	anyOf, anyNull := splitNullRefs(s.AnyOf)
	oneOf, oneNull := splitNullRefs(s.OneOf)
	if anyNull || oneNull {
		nullable = true
	}

	if onlyNullSchema(s, anyOf, oneOf) {
		return "null"
	}

	expr := g.renderSchemaCore(s, anyOf, oneOf)
	return applyNull(expr, nullable)
}

func onlyNullSchema(s *openapi3.Schema, anyOf, oneOf openapi3.SchemaRefs) bool {
	if s.Const != nil || len(s.Enum) > 0 {
		return false
	}
	if len(s.AllOf) > 0 || len(anyOf) > 0 || len(oneOf) > 0 {
		return false
	}
	if len(s.Properties) > 0 || s.Items != nil {
		return false
	}
	if s.AdditionalProperties.Schema != nil || s.AdditionalProperties.Has != nil {
		return false
	}
	types := nonNullTypes(s.Type)
	return len(types) == 0 && typeIncludesNull(s.Type)
}

func (g *generator) renderSchemaCore(s *openapi3.Schema, anyOf, oneOf openapi3.SchemaRefs) string {
	if s.Const != nil {
		return literal(s.Const)
	}
	if len(s.Enum) > 0 {
		return joinUnion(enumLiterals(s.Enum))
	}

	var inter []string
	for _, r := range s.AllOf {
		if r == nil {
			continue
		}
		inter = append(inter, g.typeExpr(r))
	}

	var unions []string
	for _, r := range anyOf {
		if r == nil {
			continue
		}
		unions = append(unions, g.typeExpr(r))
	}
	for _, r := range oneOf {
		if r == nil {
			continue
		}
		unions = append(unions, g.typeExpr(r))
	}

	if len(inter) > 0 || len(unions) > 0 {
		if hasObjectShape(s) {
			inter = append(inter, g.objectExpr(s))
		}
		return g.combineAllOfOneOf(inter, unions)
	}

	types := nonNullTypes(s.Type)
	if len(types) > 1 {
		parts := make([]string, 0, len(types))
		for _, t := range types {
			parts = append(parts, g.renderSingleType(s, t))
		}
		return joinUnion(parts)
	}
	if len(types) == 1 {
		return g.renderSingleType(s, types[0])
	}
	if hasObjectShape(s) {
		return g.objectExpr(s)
	}
	if s.Items != nil {
		return g.renderSingleType(s, openapi3.TypeArray)
	}
	return unknownType
}

func (g *generator) renderSingleType(s *openapi3.Schema, typ string) string {
	switch typ {
	case openapi3.TypeString:
		return stringType(s.Format)
	case openapi3.TypeInteger:
		return integerType(s.Format)
	case openapi3.TypeNumber:
		return numberType(s.Format)
	case openapi3.TypeBoolean:
		return "boolean"
	case openapi3.TypeNull:
		return "null"
	case openapi3.TypeArray:
		elem := unknownType
		if s.Items != nil {
			elem = g.typeExpr(s.Items)
		}
		return arrayOf(elem)
	case openapi3.TypeObject:
		return g.objectExpr(s)
	default:
		return unknownType
	}
}

func (g *generator) objectExpr(s *openapi3.Schema) string {
	if s == nil {
		return "{}"
	}
	if len(s.Properties) == 0 {
		if t, ok := g.additionalRecordType(s); ok {
			return "Record<" + t + ">"
		}
		return "{}"
	}
	required := requiredSet(s.Required)
	keys := sortedSchemaKeys(s.Properties)
	var fields []string
	for _, k := range keys {
		prop := s.Properties[k]
		if prop == nil {
			continue
		}
		opt := "?"
		if required[k] {
			opt = ""
		}
		fields = append(fields, ident(k)+opt+": "+g.typeExpr(prop))
	}
	if t, ok := g.additionalRecordType(s); ok {
		fields = append(fields, "...Record<"+t+">")
	}
	if len(fields) == 0 {
		return "{}"
	}
	return "{ " + strings.Join(fields, "; ") + " }"
}

func stringType(format string) string {
	switch format {
	case "date-time":
		return "utcDateTime"
	case "date":
		return "plainDate"
	case "byte", "binary":
		return "bytes"
	default:
		return "string"
	}
}

func integerType(format string) string {
	switch format {
	case "int64":
		return "int64"
	default:
		return "int32"
	}
}

func numberType(format string) string {
	switch format {
	case "float", "float32":
		return "float32"
	default:
		return "float64"
	}
}

func arrayOf(elem string) string {
	if isTopLevelUnion(elem) || isTopLevelIntersect(elem) {
		return "(" + elem + ")[]"
	}
	return elem + "[]"
}

func applyNull(expr string, nullable bool) string {
	if !nullable || expr == "null" {
		return expr
	}
	if isTopLevelIntersect(expr) {
		expr = "(" + expr + ")"
	}
	return expr + " | null"
}

func typeIncludesNull(t *openapi3.Types) bool {
	return t != nil && t.IncludesNull()
}

func nonNullTypes(t *openapi3.Types) []string {
	if t == nil {
		return nil
	}
	out := make([]string, 0, len(*t))
	for _, v := range *t {
		if v == openapi3.TypeNull {
			continue
		}
		out = append(out, v)
	}
	return out
}

func splitNullRefs(refs openapi3.SchemaRefs) (openapi3.SchemaRefs, bool) {
	if len(refs) == 0 {
		return refs, false
	}
	out := make(openapi3.SchemaRefs, 0, len(refs))
	hadNull := false
	for _, r := range refs {
		if isNullRef(r) {
			hadNull = true
			continue
		}
		out = append(out, r)
	}
	return out, hadNull
}

func isNullRef(ref *openapi3.SchemaRef) bool {
	if ref == nil || ref.Ref != "" || ref.Value == nil {
		return false
	}
	s := ref.Value
	if s.Const != nil || len(s.Enum) > 0 || len(s.Properties) > 0 || s.Items != nil {
		return false
	}
	if len(s.AllOf) > 0 || len(s.AnyOf) > 0 || len(s.OneOf) > 0 {
		return false
	}
	return s.Type != nil && len(nonNullTypes(s.Type)) == 0 && typeIncludesNull(s.Type)
}

func hasObjectShape(s *openapi3.Schema) bool {
	if s == nil {
		return false
	}
	if len(s.Properties) > 0 {
		return true
	}
	return s.AdditionalProperties.Schema != nil || s.AdditionalProperties.Has != nil
}

func requiredSet(req []string) map[string]bool {
	if len(req) == 0 {
		return nil
	}
	out := make(map[string]bool, len(req))
	for _, r := range req {
		out[r] = true
	}
	return out
}

func sortedSchemaKeys(m openapi3.Schemas) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func componentSchemaName(ref string) (string, bool) {
	return componentName(ref, "schemas")
}

func componentName(ref, kind string) (string, bool) {
	const prefix = "#/components/"
	if !strings.HasPrefix(ref, prefix) {
		return "", false
	}
	rest := strings.TrimPrefix(ref, prefix)
	want := kind + "/"
	if !strings.HasPrefix(rest, want) {
		return "", false
	}
	name := strings.TrimPrefix(rest, want)
	if name == "" || strings.Contains(name, "/") {
		return "", false
	}
	return name, true
}

func enumLiterals(values []any) []string {
	out := make([]string, 0, len(values))
	for _, v := range values {
		out = append(out, literal(v))
	}
	return out
}

func literal(v any) string {
	if v == nil {
		return "null"
	}
	if isCompositeLiteral(v) {
		return unknownType
	}
	switch x := v.(type) {
	case string:
		return quote(x)
	case bool:
		if x {
			return "true"
		}
		return "false"
	case float64:
		if !math.IsNaN(x) && !math.IsInf(x, 0) && x == float64(int64(x)) {
			return strconv.FormatInt(int64(x), 10)
		}
		return strconv.FormatFloat(x, 'g', -1, 64)
	case float32:
		return literal(float64(x))
	case int:
		return strconv.Itoa(x)
	case int8:
		return strconv.FormatInt(int64(x), 10)
	case int16:
		return strconv.FormatInt(int64(x), 10)
	case int32:
		return strconv.FormatInt(int64(x), 10)
	case int64:
		return strconv.FormatInt(x, 10)
	case uint:
		return strconv.FormatUint(uint64(x), 10)
	case uint8:
		return strconv.FormatUint(uint64(x), 10)
	case uint16:
		return strconv.FormatUint(uint64(x), 10)
	case uint32:
		return strconv.FormatUint(uint64(x), 10)
	case uint64:
		return strconv.FormatUint(x, 10)
	case json.Number:
		return x.String()
	default:
		return quote(fmt.Sprint(v))
	}
}

func isCompositeLiteral(v any) bool {
	switch v.(type) {
	case map[string]any, map[any]any, []any:
		return true
	}
	rv := reflect.ValueOf(v)
	if !rv.IsValid() {
		return false
	}
	for rv.Kind() == reflect.Pointer {
		if rv.IsNil() {
			return false
		}
		rv = rv.Elem()
	}
	k := rv.Kind()
	return k == reflect.Map || k == reflect.Slice || k == reflect.Array || k == reflect.Struct
}

func joinUnion(parts []string) string {
	parts = compactParts(parts)
	if len(parts) == 0 {
		return unknownType
	}
	if len(parts) == 1 {
		return parts[0]
	}
	for i, p := range parts {
		if isTopLevelIntersect(p) {
			parts[i] = "(" + p + ")"
		}
	}
	return strings.Join(parts, " | ")
}

func joinInter(parts []string) string {
	parts = compactParts(parts)
	if len(parts) == 0 {
		return ""
	}
	for i, p := range parts {
		if isTopLevelUnion(p) {
			parts[i] = "(" + p + ")"
		}
	}
	return strings.Join(parts, " & ")
}

// combineAllOfOneOf renders OpenAPI allOf combined with anyOf/oneOf.
// TypeSpec `&` requires model operands, so a conjunction of allOf models is
// distributed over each union member: (Base & Cat) | (Base & Dog). Nested
// unions in allOf parts are flattened the same way.
//
// Non-model allOf operands (primitives, arrays, literals, unions of
// those, and named aliases to them) cannot be intersected. They are
// dropped so the result still compiles; if nothing model-like remains,
// the leftover expressions are joined with `|` as a last-resort
// approximation.
func (g *generator) combineAllOfOneOf(inter, unions []string) string {
	unions = compactParts(unions)
	if len(unions) == 0 {
		return g.intersectExprs(inter)
	}
	var parts []string
	for _, u := range unions {
		for _, m := range splitTopLevel(u, '|') {
			m = strings.TrimSpace(m)
			if m == "" {
				continue
			}
			parts = append(parts, g.intersectExprs(append(append([]string{}, inter...), m)))
		}
	}
	return joinUnion(parts)
}

func (g *generator) intersectExprs(parts []string) string {
	parts = compactParts(parts)
	var groups [][]string
	var dropped []string
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		members := splitTopLevel(p, '|')
		allModel := true
		trimmed := make([]string, 0, len(members))
		for _, m := range members {
			m = strings.TrimSpace(m)
			if m == "" {
				continue
			}
			if !g.isModelExpr(m) {
				allModel = false
				break
			}
			trimmed = append(trimmed, m)
		}
		if !allModel || len(trimmed) == 0 {
			dropped = append(dropped, p)
			continue
		}
		groups = append(groups, trimmed)
	}
	if len(groups) == 0 {
		return joinUnion(dropped)
	}
	combos := [][]string{{}}
	for _, grp := range groups {
		var next [][]string
		for _, c := range combos {
			for _, m := range grp {
				next = append(next, append(append([]string{}, c...), m))
			}
		}
		combos = next
	}
	out := make([]string, 0, len(combos))
	for _, c := range combos {
		out = append(out, joinInter(c))
	}
	return joinUnion(out)
}

func (g *generator) isModelExpr(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" {
		return false
	}
	for len(s) >= 2 && s[0] == '(' && s[len(s)-1] == ')' && balancedParens(s) {
		inner := strings.TrimSpace(s[1 : len(s)-1])
		if isTopLevelUnion(inner) || isTopLevelIntersect(inner) {
			break
		}
		s = inner
	}
	if isTopLevelUnion(s) {
		return false
	}
	if isTopLevelIntersect(s) {
		for _, p := range splitTopLevel(s, '&') {
			if !g.isModelExpr(p) {
				return false
			}
		}
		return true
	}
	if strings.HasPrefix(s, "{") || strings.HasPrefix(s, "Record<") {
		return true
	}
	switch s {
	case "string", "int32", "int64", "float32", "float64", "boolean", "bytes",
		"utcDateTime", "plainDate", "null", "never", "unknown", "void",
		"numeric", "integer", "decimal", "decimal128":
		return false
	}
	if strings.HasSuffix(s, "[]") {
		return false
	}
	if s == "true" || s == "false" {
		return false
	}
	switch s[0] {
	case '"', '\'', '0', '1', '2', '3', '4', '5', '6', '7', '8', '9', '-':
		return false
	}
	return g.identIsModelOperand(s)
}

// identIsModelOperand reports whether a TypeSpec identifier is a valid `&`
// operand. Named components are classified from the definition that would be
// emitted for them: `model X { ... }` and aliases that resolve to a model
// (including Record<T> and `{ ... }`) count; aliases to primitives, arrays,
// unions, or enums do not. Cycles are treated as non-models.
func (g *generator) identIsModelOperand(emitted string) bool {
	if v, ok := g.modelIdent[emitted]; ok {
		return v
	}
	ref, ok := g.identSchema[emitted]
	if !ok {
		return true
	}
	if g.visitingIdent[emitted] {
		return false
	}
	g.visitingIdent[emitted] = true
	defer delete(g.visitingIdent, emitted)

	result, complete := g.componentDeclIsModel(ref)
	if complete {
		g.modelIdent[emitted] = result
	}
	return result
}

func (g *generator) componentDeclIsModel(ref *openapi3.SchemaRef) (isModel bool, complete bool) {
	if ref == nil || (ref.Ref == "" && ref.Value == nil) {
		return false, true
	}
	if ref.Ref != "" {
		return g.isModelExpr(g.typeExpr(ref)), true
	}
	if isPlainObjectModel(ref.Value) {
		return true, true
	}
	s := ref.Value
	if g.visiting[s] > 0 {
		// Currently rendering this schema; renderSchema would return
		// unknown. Do not cache that as the component's classification.
		return false, false
	}
	return g.isModelExpr(g.renderSchema(s)), true
}

func balancedParens(s string) bool {
	if len(s) < 2 || s[0] != '(' || s[len(s)-1] != ')' {
		return false
	}
	depth := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return i == len(s)-1
			}
			if depth < 0 {
				return false
			}
		}
	}
	return depth == 0
}

func splitTopLevel(s string, op byte) []string {
	var parts []string
	depth, angle := 0, 0
	start := 0
	var q byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		if q != 0 {
			if c == '\\' && i+1 < len(s) {
				i++
				continue
			}
			if c == q {
				q = 0
			}
			continue
		}
		if c == '"' || c == '`' {
			q = c
			continue
		}
		switch c {
		case '(', '{', '[':
			depth++
		case ')', '}', ']':
			if depth > 0 {
				depth--
			}
		case '<':
			angle++
		case '>':
			if angle > 0 {
				angle--
			}
		case op:
			if depth == 0 && angle == 0 {
				parts = append(parts, strings.TrimSpace(s[start:i]))
				start = i + 1
			}
		}
	}
	parts = append(parts, strings.TrimSpace(s[start:]))
	return parts
}

func compactParts(parts []string) []string {
	out := make([]string, 0, len(parts))
	seen := map[string]struct{}{}
	for _, p := range parts {
		if p == "" {
			continue
		}
		if _, ok := seen[p]; ok {
			continue
		}
		seen[p] = struct{}{}
		out = append(out, p)
	}
	return out
}

func isTopLevelUnion(s string) bool {
	return hasTopLevel(s, '|')
}

func isTopLevelIntersect(s string) bool {
	return hasTopLevel(s, '&')
}

func hasTopLevel(s string, op byte) bool {
	depth := 0
	angle := 0
	var q byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		if q != 0 {
			if c == '\\' && i+1 < len(s) {
				i++
				continue
			}
			if c == q {
				q = 0
			}
			continue
		}
		if c == '"' || c == '`' {
			q = c
			continue
		}
		switch c {
		case '(', '{', '[':
			depth++
		case ')', '}', ']':
			if depth > 0 {
				depth--
			}
		case '<':
			angle++
		case '>':
			if angle > 0 {
				angle--
			}
		case op:
			if depth == 0 && angle == 0 {
				return true
			}
		}
	}
	return false
}

const unknownType = "unknown"
