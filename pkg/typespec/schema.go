package typespec

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"math"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/getkin/kin-openapi/openapi3"
)

// approxAllOfComment is emitted as a TypeSpec // line comment next to a
// declaration whose type was produced by renderBoundedIntersect.
const approxAllOfComment = "approximated: allOf intersection exceeded 64 combinations; exclusive alternatives were merged and some required properties may be optional"

func (g *generator) writeSchemaDecl(b *strings.Builder, name string, ref *openapi3.SchemaRef) {
	id := ident(name)
	if ref == nil || (ref.Ref == "" && ref.Value == nil) {
		fmt.Fprintf(b, "alias %s = unknown;\n", id)
		return
	}
	if ref.Ref != "" {
		typ, approx := g.typeExprApprox(ref)
		if approx {
			g.writeApproxComment(b, "", id)
		}
		fmt.Fprintf(b, "alias %s = %s;\n", id, typ)
		return
	}
	s := ref.Value
	if isPlainObjectModel(s) {
		g.writeModel(b, id, s)
		return
	}
	typ := g.renderSchema(s)
	if g.isApproxExpr(typ) {
		g.writeApproxComment(b, "", id)
	}
	fmt.Fprintf(b, "alias %s = %s;\n", id, typ)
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
	g.writeModelBody(b, "  ", name, s)
	b.WriteString("}\n")
}

func (g *generator) writeModelBody(b *strings.Builder, indent, modelName string, s *openapi3.Schema) {
	required := requiredSet(s.Required)
	keys := sortedSchemaKeys(s.Properties)
	for _, k := range keys {
		prop := s.Properties[k]
		if prop == nil {
			continue
		}
		opt := "?"
		if required[k] {
			opt = ""
		}
		typ, approx := g.typeExprApprox(prop)
		if approx {
			g.writeApproxComment(b, indent, modelName+"."+k)
		}
		if desc := propertyDoc(prop); desc != "" {
			fmt.Fprintf(b, "%s@doc(%s)\n", indent, quote(desc))
		}
		fmt.Fprintf(b, "%s%s%s: %s;\n", indent, ident(k), opt, typ)
	}
	if t, ok := g.additionalRecordType(s); ok {
		if g.isApproxExpr(t) {
			g.writeApproxComment(b, indent, modelName+"...Record")
		}
		fmt.Fprintf(b, "%s...Record<%s>;\n", indent, t)
	}
}

func (g *generator) typeExprApprox(ref *openapi3.SchemaRef) (string, bool) {
	typ := g.typeExpr(ref)
	return typ, g.isApproxExpr(typ)
}

func (g *generator) writeApproxComment(b *strings.Builder, indent, decl string) {
	fmt.Fprintf(b, "%s// %s\n", indent, approxAllOfComment)
	slog.Warn("typespec: approximating allOf that exceeded 64 intersection combinations", "declaration", decl)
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
	typ := g.typeExprCore(ref)
	if g.approxSink != nil && g.isApproxExpr(typ) {
		*g.approxSink = true
	}
	return typ
}

func (g *generator) typeExprCore(ref *openapi3.SchemaRef) string {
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
		g.cycleCuts++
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
		expr := "{}"
		g.recordExprOpen(expr, true)
		return expr
	}
	open := schemaIsOpen(s)
	if len(s.Properties) == 0 {
		if t, ok := g.additionalRecordType(s); ok {
			expr := "Record<" + t + ">"
			g.recordExprOpen(expr, true)
			if g.isApproxExpr(t) {
				g.recordExprApprox(expr)
			}
			return expr
		}
		expr := "{}"
		g.recordExprOpen(expr, open)
		return expr
	}
	required := requiredSet(s.Required)
	keys := sortedSchemaKeys(s.Properties)
	var fields []string
	approx := false
	for _, k := range keys {
		prop := s.Properties[k]
		if prop == nil {
			continue
		}
		opt := "?"
		if required[k] {
			opt = ""
		}
		typ := g.typeExpr(prop)
		if g.isApproxExpr(typ) {
			approx = true
		}
		fields = append(fields, ident(k)+opt+": "+typ)
	}
	if t, ok := g.additionalRecordType(s); ok {
		if g.isApproxExpr(t) {
			approx = true
		}
		fields = append(fields, "...Record<"+t+">")
	}
	if len(fields) == 0 {
		expr := "{}"
		g.recordExprOpen(expr, open)
		return expr
	}
	expr := "{ " + strings.Join(fields, "; ") + " }"
	g.recordExprOpen(expr, open)
	if approx {
		g.recordExprApprox(expr)
	}
	return expr
}

// schemaIsOpen reports whether s allows additional properties. Closed only
// when additionalProperties is explicitly false.
func schemaIsOpen(s *openapi3.Schema) bool {
	if s == nil {
		return true
	}
	ap := s.AdditionalProperties
	if ap.Schema != nil {
		return true
	}
	if ap.Has != nil && !*ap.Has {
		return false
	}
	return true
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

const maxIntersectCombos = 64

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
	if _, ok := cartesianComboCount(groups); !ok {
		return g.renderBoundedIntersect(groups)
	}
	combos := [][]string{{}}
	for _, grp := range groups {
		next := make([][]string, 0, len(combos)*len(grp))
		for _, c := range combos {
			for _, m := range grp {
				next = append(next, append(append([]string{}, c...), m))
			}
		}
		combos = next
	}
	out := make([]string, 0, len(combos))
	for _, c := range combos {
		out = append(out, g.renderIntersectCombo(c))
	}
	return joinUnion(out)
}

func cartesianComboCount(groups [][]string) (int, bool) {
	n := 1
	for _, grp := range groups {
		k := len(grp)
		if k == 0 {
			return 0, false
		}
		if n > math.MaxInt/k {
			return 0, false
		}
		next := n * k
		if next > maxIntersectCombos {
			return next, false
		}
		n = next
	}
	return n, true
}

// renderBoundedIntersect over-approximates an allOf intersection whose
// Cartesian product would exceed maxIntersectCombos. Each union group is
// merged as a union first (a property is required only when every
// alternative requires it), then those per-group shapes are intersected.
// The result is a single anonymous model; the Cartesian product is not
// expanded.
func (g *generator) renderBoundedIntersect(groups [][]string) string {
	shapes := make([]modelShape, 0, len(groups))
	for _, grp := range groups {
		if len(grp) == 0 {
			continue
		}
		if len(grp) == 1 {
			shapes = append(shapes, g.exprShape(grp[0]))
			continue
		}
		alts := make([]modelShape, len(grp))
		for i, m := range grp {
			alts[i] = g.exprShape(m)
		}
		shapes = append(shapes, unionMergeShapes(alts))
	}
	merged := g.mergeShapes(shapes)
	merged.approx = true
	g.boundedApprox++
	if !merged.ok {
		return unknownType
	}
	result := renderModelShape(merged)
	g.recordExprApprox(result)
	g.recordExprOpen(result, merged.open)
	return result
}

// unionMergeShapes over-approximates a union of model shapes. A property is
// required only if it is present and required in every alternative; otherwise
// it is optional. Differing property types become a union (or unknown).
func unionMergeShapes(shapes []modelShape) modelShape {
	out := modelShape{ok: true, open: false}
	n := len(shapes)
	if n == 0 {
		return out
	}
	type acc struct {
		name     string
		present  int
		required int
		types    []string
	}
	byName := map[string]int{}
	var accs []acc
	anyUnknown := false
	for _, sh := range shapes {
		out.approx = out.approx || sh.approx
		if !sh.ok {
			anyUnknown = true
			out.open = true
			continue
		}
		out.open = out.open || sh.open
		seen := map[string]struct{}{}
		for _, p := range sh.props {
			id := ident(p.name)
			if _, dup := seen[id]; dup {
				continue
			}
			seen[id] = struct{}{}
			if i, exists := byName[id]; exists {
				a := &accs[i]
				a.present++
				if p.required {
					a.required++
				}
				a.types = append(a.types, p.typ)
				continue
			}
			req := 0
			if p.required {
				req = 1
			}
			byName[id] = len(accs)
			accs = append(accs, acc{
				name:     p.name,
				present:  1,
				required: req,
				types:    []string{p.typ},
			})
		}
		out.records = append(out.records, sh.records...)
	}
	if anyUnknown {
		out.records = append(out.records, unknownType)
	}
	for _, a := range accs {
		types := a.types
		id := ident(a.name)
		for _, sh := range shapes {
			if modelShapeHasProp(sh, id) {
				continue
			}
			if t := missingPropFallback(sh); t != "" {
				types = append(types, t)
			}
		}
		out.props = append(out.props, propDecl{
			name:     a.name,
			required: a.present == n && a.required == n,
			typ:      unionPropTypes(types),
		})
	}
	if len(out.props) == 0 && len(compactParts(out.records)) == 0 && anyUnknown {
		out.records = []string{unknownType}
	}
	return out
}

func modelShapeHasProp(sh modelShape, id string) bool {
	if !sh.ok {
		return false
	}
	for _, p := range sh.props {
		if ident(p.name) == id {
			return true
		}
	}
	return false
}

func missingPropFallback(sh modelShape) string {
	if !sh.ok {
		return unknownType
	}
	recs := compactParts(sh.records)
	if len(recs) == 0 {
		if sh.open {
			// OpenAPI objects that omit additionalProperties (or set
			// them true) are open. An alternative that does not
			// declare this property may still accept it as an
			// additional property of unknown type.
			return unknownType
		}
		// Explicitly closed (additionalProperties: false): the
		// alternative does not allow this property at all.
		return ""
	}
	rec := recs[0]
	for _, r := range recs[1:] {
		if r != rec {
			return unknownType
		}
	}
	return rec
}

func unionPropTypes(types []string) string {
	var parts []string
	var walk func(string)
	walk = func(t string) {
		t = unwrapParens(strings.TrimSpace(t))
		if t == "" {
			return
		}
		if isTopLevelUnion(t) {
			for _, p := range splitTopLevel(t, '|') {
				walk(p)
			}
			return
		}
		parts = append(parts, t)
	}
	for _, t := range types {
		walk(t)
	}
	parts = compactParts(parts)
	if len(parts) == 0 {
		return unknownType
	}
	return joinUnion(parts)
}

func (g *generator) renderIntersectCombo(operands []string) string {
	operands = compactParts(operands)
	if len(operands) == 0 {
		return unknownType
	}
	if len(operands) == 1 {
		return operands[0]
	}
	shapes := make([]modelShape, len(operands))
	allOK := true
	for i, op := range operands {
		shapes[i] = g.exprShape(op)
		if !shapes[i].ok {
			allOK = false
		}
	}
	if allOK && namedPropsPairwiseDisjoint(shapes) && !anyRecordSpread(shapes) {
		result := joinInter(operands)
		if anyShapeApprox(shapes) {
			g.recordExprApprox(result)
		}
		return result
	}
	merged := g.mergeShapes(shapes)
	if !merged.ok {
		return unknownType
	}
	result := renderModelShape(merged)
	if merged.approx {
		g.recordExprApprox(result)
	}
	g.recordExprOpen(result, merged.open)
	return result
}

func anyShapeApprox(shapes []modelShape) bool {
	for _, sh := range shapes {
		if sh.approx {
			return true
		}
	}
	return false
}

type propDecl struct {
	name     string
	required bool
	typ      string
}

type modelShape struct {
	props   []propDecl
	records []string
	ok      bool
	approx  bool
	open    bool
}

func namedPropsPairwiseDisjoint(shapes []modelShape) bool {
	seen := map[string]struct{}{}
	for _, sh := range shapes {
		for _, p := range sh.props {
			id := ident(p.name)
			if _, ok := seen[id]; ok {
				return false
			}
			seen[id] = struct{}{}
		}
	}
	return true
}

func anyRecordSpread(shapes []modelShape) bool {
	for _, sh := range shapes {
		if len(sh.records) > 0 {
			return true
		}
	}
	return false
}

func (g *generator) mergeShapes(shapes []modelShape) modelShape {
	out := modelShape{ok: true, open: true}
	byName := map[string]int{}
	anyUnknown := false
	sawOK := false
	for _, sh := range shapes {
		out.approx = out.approx || sh.approx
		if !sh.ok {
			anyUnknown = true
			continue
		}
		if !sawOK {
			out.open = sh.open
			sawOK = true
		} else {
			out.open = out.open && sh.open
		}
		for _, p := range sh.props {
			id := ident(p.name)
			if i, exists := byName[id]; exists {
				existing := &out.props[i]
				existing.required = existing.required || p.required
				existing.typ = g.combinePropType(existing.typ, p.typ)
				continue
			}
			byName[id] = len(out.props)
			out.props = append(out.props, p)
		}
		out.records = append(out.records, sh.records...)
	}
	if anyUnknown {
		out.records = append(out.records, unknownType)
	}
	if len(out.props) == 0 && len(compactParts(out.records)) == 0 && anyUnknown {
		out.records = []string{unknownType}
	}
	return out
}

func (g *generator) combinePropType(first, second string) string {
	if first == second {
		return first
	}
	if !g.isModelExpr(first) || !g.isModelExpr(second) {
		return first
	}
	s1 := g.exprShape(first)
	s2 := g.exprShape(second)
	if s1.ok && s2.ok && namedPropsPairwiseDisjoint([]modelShape{s1, s2}) && !anyRecordSpread([]modelShape{s1, s2}) {
		return joinInter([]string{first, second})
	}
	return first
}

func renderModelShape(sh modelShape) string {
	var fields []string
	for _, p := range sh.props {
		opt := "?"
		if p.required {
			opt = ""
		}
		fields = append(fields, ident(p.name)+opt+": "+p.typ)
	}
	rec := recordTypeForProps(sh.props, compactParts(sh.records))
	if rec != "" {
		fields = append(fields, "...Record<"+rec+">")
	}
	if len(fields) == 0 {
		return "{}"
	}
	if len(sh.props) == 0 && rec != "" {
		return "Record<" + rec + ">"
	}
	return "{ " + strings.Join(fields, "; ") + " }"
}

func recordTypeForProps(props []propDecl, records []string) string {
	if len(records) == 0 {
		return ""
	}
	rec := records[0]
	for _, r := range records[1:] {
		if r != rec {
			rec = unknownType
			break
		}
	}
	if rec == unknownType {
		return rec
	}
	for _, p := range props {
		if p.typ != rec {
			return unknownType
		}
	}
	return rec
}

func (g *generator) exprShape(s string) modelShape {
	s = unwrapParens(s)
	if s == "" {
		return modelShape{}
	}
	if cached, ok := g.exprShapeCache[s]; ok {
		sh := cloneModelShape(cached)
		g.applyExprMeta(&sh, s)
		return sh
	}
	if g.shapeVisiting[s] {
		g.cycleCuts++
		return modelShape{}
	}
	if g.shapeVisiting == nil {
		g.shapeVisiting = map[string]bool{}
	}
	if g.exprShapeCache == nil {
		g.exprShapeCache = map[string]modelShape{}
	}
	g.shapeVisiting[s] = true
	cuts := g.cycleCuts
	defer delete(g.shapeVisiting, s)

	var sh modelShape
	switch {
	case isTopLevelUnion(s):
		sh = modelShape{}
	case isTopLevelIntersect(s):
		var shapes []modelShape
		for _, p := range splitTopLevel(s, '&') {
			p = strings.TrimSpace(p)
			if p == "" {
				continue
			}
			shapes = append(shapes, g.exprShape(p))
		}
		sh = g.mergeShapes(shapes)
	case strings.HasPrefix(s, "{"):
		parsed, ok := parseInlineModel(s)
		if ok {
			sh = parsed
			if _, recorded := g.exprOpen[s]; !recorded {
				sh.open = true
			}
		}
	default:
		if elem, ok := recordElemType(s); ok {
			sh = modelShape{records: []string{elem}, ok: true, open: true}
			if g.isApproxExpr(elem) {
				sh.approx = true
			}
		} else if ref, ok := g.identSchema[s]; ok {
			sh = g.schemaRefShape(ref)
		}
	}
	g.applyExprMeta(&sh, s)
	if g.cycleCuts == cuts {
		g.exprShapeCache[s] = cloneModelShape(sh)
	}
	return sh
}

func cloneModelShape(sh modelShape) modelShape {
	out := modelShape{ok: sh.ok, approx: sh.approx, open: sh.open}
	if sh.props != nil {
		out.props = append([]propDecl(nil), sh.props...)
	}
	if sh.records != nil {
		out.records = append([]string(nil), sh.records...)
	}
	return out
}

func (g *generator) applyExprMeta(sh *modelShape, expr string) {
	if sh == nil {
		return
	}
	if g.exprApprox[expr] {
		sh.approx = true
	}
	if open, ok := g.exprOpen[expr]; ok {
		sh.open = open
	}
}

func (g *generator) recordExprOpen(expr string, open bool) {
	if expr == "" {
		return
	}
	if g.exprOpen == nil {
		g.exprOpen = map[string]bool{}
	}
	if prev, ok := g.exprOpen[expr]; ok {
		g.exprOpen[expr] = prev || open
		return
	}
	g.exprOpen[expr] = open
}

func (g *generator) recordExprApprox(expr string) {
	if expr == "" || expr == unknownType {
		return
	}
	if g.exprApprox == nil {
		g.exprApprox = map[string]bool{}
	}
	g.exprApprox[expr] = true
}

func (g *generator) isApproxExpr(s string) bool {
	return g.isApproxExprAt(s, map[string]struct{}{})
}

func (g *generator) isApproxExprAt(s string, visiting map[string]struct{}) bool {
	s = unwrapParens(strings.TrimSpace(s))
	if s == "" || s == unknownType || s == "never" || s == "null" {
		return false
	}
	if g.exprApprox[s] {
		return true
	}
	if _, seen := visiting[s]; seen {
		return false
	}
	visiting[s] = struct{}{}
	defer delete(visiting, s)

	if isTopLevelUnion(s) {
		for _, p := range splitTopLevel(s, '|') {
			if g.isApproxExprAt(p, visiting) {
				return true
			}
		}
		return false
	}
	if isTopLevelIntersect(s) {
		for _, p := range splitTopLevel(s, '&') {
			if g.isApproxExprAt(p, visiting) {
				return true
			}
		}
		return false
	}
	if strings.HasSuffix(s, "[]") {
		return g.isApproxExprAt(strings.TrimSpace(s[:len(s)-2]), visiting)
	}
	if elem, ok := recordElemType(s); ok {
		return g.isApproxExprAt(elem, visiting)
	}
	if strings.HasPrefix(s, "{") {
		sh, ok := parseInlineModel(s)
		if !ok {
			return false
		}
		if sh.approx {
			return true
		}
		for _, p := range sh.props {
			if g.isApproxExprAt(p.typ, visiting) {
				return true
			}
		}
		for _, r := range sh.records {
			if g.isApproxExprAt(r, visiting) {
				return true
			}
		}
		return false
	}
	if ref, ok := g.identSchema[s]; ok {
		if g.schemaRefComputing(ref) {
			return false
		}
		sh := g.schemaRefShape(ref)
		if sh.approx {
			return true
		}
		for _, p := range sh.props {
			if g.isApproxExprAt(p.typ, visiting) {
				return true
			}
		}
		for _, r := range sh.records {
			if g.isApproxExprAt(r, visiting) {
				return true
			}
		}
		return false
	}
	return false
}

func (g *generator) schemaRefComputing(ref *openapi3.SchemaRef) bool {
	return ref != nil && ref.Value != nil && g.shapeComputing[ref.Value]
}

func (g *generator) schemaRefShape(ref *openapi3.SchemaRef) modelShape {
	if ref == nil || (ref.Ref == "" && ref.Value == nil) {
		return modelShape{}
	}
	if ref.Ref != "" {
		return g.exprShape(g.typeExpr(ref))
	}
	return g.schemaShape(ref.Value)
}

func (g *generator) schemaShape(s *openapi3.Schema) modelShape {
	if s == nil {
		return modelShape{}
	}
	if cached, ok := g.schemaShapeCache[s]; ok {
		return cloneModelShape(cached)
	}
	if g.visiting[s] > 0 || g.shapeComputing[s] {
		g.cycleCuts++
		return modelShape{}
	}
	if g.schemaShapeCache == nil {
		g.schemaShapeCache = map[*openapi3.Schema]modelShape{}
	}
	if g.shapeComputing == nil {
		g.shapeComputing = map[*openapi3.Schema]bool{}
	}
	g.shapeComputing[s] = true
	defer delete(g.shapeComputing, s)
	cuts := g.cycleCuts
	var sh modelShape
	switch {
	case len(s.AllOf) > 0 || len(s.AnyOf) > 0 || len(s.OneOf) > 0:
		sh = g.exprShape(g.renderSchema(s))
	case isPlainObjectModel(s) || hasObjectShape(s):
		sh = g.objectSchemaShape(s)
	default:
		sh = g.exprShape(g.renderSchema(s))
	}
	if g.cycleCuts == cuts {
		g.schemaShapeCache[s] = cloneModelShape(sh)
	}
	return sh
}

func (g *generator) objectSchemaShape(s *openapi3.Schema) modelShape {
	sh := modelShape{ok: true, open: schemaIsOpen(s)}
	req := requiredSet(s.Required)
	for _, k := range sortedSchemaKeys(s.Properties) {
		prop := s.Properties[k]
		if prop == nil {
			continue
		}
		typ := g.typeExpr(prop)
		if g.isApproxExpr(typ) {
			sh.approx = true
		}
		sh.props = append(sh.props, propDecl{
			name:     k,
			required: req[k],
			typ:      typ,
		})
	}
	if t, ok := g.additionalRecordType(s); ok {
		if g.isApproxExpr(t) {
			sh.approx = true
		}
		sh.records = append(sh.records, t)
	}
	return sh
}

func unwrapParens(s string) string {
	s = strings.TrimSpace(s)
	for len(s) >= 2 && s[0] == '(' && s[len(s)-1] == ')' && balancedParens(s) {
		s = strings.TrimSpace(s[1 : len(s)-1])
	}
	return s
}

func recordElemType(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if !strings.HasPrefix(s, "Record<") || !strings.HasSuffix(s, ">") {
		return "", false
	}
	inner := s[len("Record<") : len(s)-1]
	if hasTopLevel(s[len("Record"):], '|') || hasTopLevel(s[len("Record"):], '&') {
		return "", false
	}
	return strings.TrimSpace(inner), true
}

func parseInlineModel(s string) (modelShape, bool) {
	s = strings.TrimSpace(s)
	if !strings.HasPrefix(s, "{") || !strings.HasSuffix(s, "}") {
		return modelShape{}, false
	}
	inner := strings.TrimSpace(s[1 : len(s)-1])
	sh := modelShape{ok: true}
	if inner == "" {
		return sh, true
	}
	for _, part := range splitTopLevel(inner, ';') {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		part = stripLeadingDecorators(part)
		if part == "" {
			continue
		}
		if strings.HasPrefix(part, "...") {
			rest := strings.TrimSpace(part[3:])
			elem, ok := recordElemType(rest)
			if !ok {
				return modelShape{}, false
			}
			sh.records = append(sh.records, elem)
			continue
		}
		p, ok := parsePropDecl(part)
		if !ok {
			return modelShape{}, false
		}
		sh.props = append(sh.props, p)
	}
	return sh, true
}

func stripLeadingDecorators(s string) string {
	s = strings.TrimSpace(s)
	for strings.HasPrefix(s, "@") {
		i := len("@")
		for i < len(s) {
			r, size := utf8.DecodeRuneInString(s[i:])
			if r == '_' || r == '.' || unicode.IsLetter(r) || unicode.IsDigit(r) {
				i += size
				continue
			}
			break
		}
		s = strings.TrimSpace(s[i:])
		if strings.HasPrefix(s, "(") {
			end := matchingDelim(s, 0)
			if end < 0 {
				return s
			}
			s = strings.TrimSpace(s[end+1:])
		}
	}
	return s
}

func matchingDelim(s string, open int) int {
	if open < 0 || open >= len(s) {
		return -1
	}
	pairs := map[byte]byte{'(': ')', '{': '}', '[': ']', '<': '>'}
	want, ok := pairs[s[open]]
	if !ok {
		return -1
	}
	depth, angle := 0, 0
	var q byte
	for i := open; i < len(s); i++ {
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
			if c == want && depth == 0 && angle == 0 && i > open {
				return i
			}
		case '<':
			angle++
		case '>':
			if angle > 0 {
				angle--
			}
			if c == want && depth == 0 && angle == 0 && i > open {
				return i
			}
		}
	}
	return -1
}

func parsePropDecl(s string) (propDecl, bool) {
	name, rest, ok := splitIdent(s)
	if !ok {
		return propDecl{}, false
	}
	rest = strings.TrimSpace(rest)
	required := true
	if strings.HasPrefix(rest, "?") {
		required = false
		rest = strings.TrimSpace(rest[1:])
	}
	if !strings.HasPrefix(rest, ":") {
		return propDecl{}, false
	}
	typ := strings.TrimSpace(rest[1:])
	if typ == "" {
		return propDecl{}, false
	}
	return propDecl{name: name, required: required, typ: typ}, true
}

func splitIdent(s string) (name, rest string, ok bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", "", false
	}
	if s[0] == '`' {
		var b strings.Builder
		for i := 1; i < len(s); i++ {
			if s[i] == '\\' && i+1 < len(s) {
				b.WriteByte(s[i+1])
				i++
				continue
			}
			if s[i] == '`' {
				return b.String(), s[i+1:], true
			}
			b.WriteByte(s[i])
		}
		return "", "", false
	}
	r, size := utf8.DecodeRuneInString(s)
	if !unicode.IsLetter(r) && r != '_' {
		return "", "", false
	}
	i := size
	for i < len(s) {
		r, size = utf8.DecodeRuneInString(s[i:])
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' {
			break
		}
		i += size
	}
	return s[:i], s[i:], true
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
		g.cycleCuts++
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
		// unknown. Count a cycle cut so exprShape/schemaShape do not
		// cache the truncated result as complete.
		g.cycleCuts++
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
