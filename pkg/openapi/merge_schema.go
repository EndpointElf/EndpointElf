package openapi

import (
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
)

// schemaMergeCtx holds the original (unmerged) component sets so $refs can be
// resolved against the document they came from. Inputs are never written.
type schemaMergeCtx struct {
	base *openapi3.Components
	gen  *openapi3.Components
}

// Specificity ranks used to decide whether a generated schema is weaker than a
// hand-authored base schema. Higher is richer.
const (
	specNone = iota
	specGenericObject
	specBarePrimitive
	specConstrained
	specArray
	specConcreteObject
	specCombinator
)

// Concrete schema kinds. Two concrete schemas of different kinds (array vs
// object, string vs object, …) are an equal-specificity conflict: keep base.
type schemaKind string

const (
	kindNone       schemaKind = ""
	kindArray      schemaKind = "array"
	kindObject     schemaKind = "object"
	kindCombinator schemaKind = "combinator"
)

// Equal-specificity choice: when two schemas are equally specific and
// structurally different (for example base $ref A vs generated $ref B), keep
// the base schema. Extraction often infers a plausible named type that is
// simply wrong (ACH POST /files/{fileID} body: CreateFile vs advFileControl).
// Real code changes still land through new status codes, new specific media
// types, and newly added properties on same-named component schemas.
func mergeSchemaRef(base, gen *openapi3.SchemaRef, ctx *schemaMergeCtx) *openapi3.SchemaRef {
	return mergeSchemaRefSeen(base, gen, ctx, make(map[schemaPair]struct{}))
}

func mergeSchemaRefSeen(base, gen *openapi3.SchemaRef, ctx *schemaMergeCtx, seen map[schemaPair]struct{}) *openapi3.SchemaRef {
	if gen == nil {
		return base
	}
	if base == nil {
		return gen
	}
	if base.Value != nil && gen.Value != nil {
		key := schemaPair{base.Value, gen.Value}
		if _, ok := seen[key]; ok {
			return keepSchemaRef(base)
		}
		seen[key] = struct{}{}
	}

	bSpec := schemaRefSpecificity(base, ctx.base)
	gSpec := schemaRefSpecificity(gen, ctx.gen)
	bWeak := isWeakSpec(bSpec)
	gWeak := isWeakSpec(gSpec)
	if gWeak && !bWeak {
		return keepSchemaRef(base)
	}
	if bWeak && !gWeak {
		return keepRicherSchemaRef(base, gen)
	}
	if !bWeak && !gWeak {
		bKind := schemaRefKind(base, ctx.base)
		gKind := schemaRefKind(gen, ctx.gen)
		if bKind != kindNone && gKind != kindNone && bKind != gKind {
			return keepSchemaRef(base)
		}
	}
	if gSpec < bSpec {
		return keepSchemaRef(base)
	}
	if gSpec > bSpec {
		return keepRicherSchemaRef(base, gen)
	}

	bVal := base.Value
	gVal := gen.Value
	if base.Ref == "" && gen.Ref == "" && bVal != nil && gVal != nil {
		if isObjectLike(bVal) && isObjectLike(gVal) {
			return &openapi3.SchemaRef{Value: mergeObjectSchemas(bVal, gVal, ctx, seen)}
		}
		if isArrayLike(bVal) && isArrayLike(gVal) {
			return &openapi3.SchemaRef{Value: mergeArraySchemas(bVal, gVal, ctx, seen)}
		}
	}
	return keepSchemaRef(base)
}

func keepRicherSchemaRef(base, gen *openapi3.SchemaRef) *openapi3.SchemaRef {
	if gen.Ref != "" || gen.Value == nil || base.Value == nil {
		return keepSchemaRef(gen)
	}
	if !schemaNeedsDocOverlay(gen.Value, base.Value) {
		return keepSchemaRef(gen)
	}
	cp := *gen.Value
	overlaySchemaDocs(&cp, base.Value)
	return &openapi3.SchemaRef{Value: &cp}
}

func keepSchemaRef(ref *openapi3.SchemaRef) *openapi3.SchemaRef {
	if ref == nil {
		return nil
	}
	cp := *ref
	return &cp
}

func schemaNeedsDocOverlay(dst, src *openapi3.Schema) bool {
	if dst == nil || src == nil {
		return false
	}
	return (dst.Description == "" && src.Description != "") ||
		(dst.Title == "" && src.Title != "") ||
		(dst.Example == nil && src.Example != nil) ||
		(len(dst.Examples) == 0 && len(src.Examples) > 0)
}

func overlaySchemaDocs(dst, src *openapi3.Schema) {
	if dst == nil || src == nil {
		return
	}
	if dst.Description == "" {
		dst.Description = src.Description
	}
	if dst.Title == "" {
		dst.Title = src.Title
	}
	if dst.Example == nil {
		dst.Example = src.Example
	}
	if len(dst.Examples) == 0 {
		dst.Examples = src.Examples
	}
}

func mergeObjectSchemas(base, gen *openapi3.Schema, ctx *schemaMergeCtx, seen map[schemaPair]struct{}) *openapi3.Schema {
	out := *base
	if out.Type == nil {
		out.Type = gen.Type
	}
	overlaySchemaDocs(&out, gen)
	if len(out.Enum) == 0 {
		out.Enum = gen.Enum
	}
	if out.Format == "" {
		out.Format = gen.Format
	}
	if out.Pattern == "" {
		out.Pattern = gen.Pattern
	}
	if len(gen.Properties) > 0 {
		props := make(openapi3.Schemas, len(base.Properties)+len(gen.Properties))
		for k, v := range base.Properties {
			props[k] = v
		}
		for k, gv := range gen.Properties {
			if bv, ok := props[k]; ok {
				props[k] = mergeSchemaRefSeen(bv, gv, ctx, seen)
			} else {
				props[k] = gv
			}
		}
		out.Properties = props
	}
	out.Required = mergeObjectRequired(base.Required, gen.Required, base.Properties, gen.Properties)
	if additionalPropertiesWeak(base.AdditionalProperties, ctx.base, make(map[*openapi3.Schema]int)) &&
		!additionalPropertiesWeak(gen.AdditionalProperties, ctx.gen, make(map[*openapi3.Schema]int)) {
		out.AdditionalProperties = gen.AdditionalProperties
	}
	return &out
}

// mergeObjectRequired keeps the base required list and adds a generated
// required name only when that property is newly introduced by generated.
func mergeObjectRequired(baseRequired, genRequired []string, baseProps, genProps openapi3.Schemas) []string {
	out := append([]string(nil), baseRequired...)
	if len(genRequired) == 0 {
		return out
	}
	seen := make(map[string]bool, len(out)+len(genRequired))
	for _, name := range out {
		seen[name] = true
	}
	for _, name := range genRequired {
		if name == "" || seen[name] {
			continue
		}
		if _, existed := baseProps[name]; existed {
			continue
		}
		if _, added := genProps[name]; !added {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func mergeArraySchemas(base, gen *openapi3.Schema, ctx *schemaMergeCtx, seen map[schemaPair]struct{}) *openapi3.Schema {
	out := *base
	overlaySchemaDocs(&out, gen)
	if out.Items != nil || gen.Items != nil {
		out.Items = mergeSchemaRefSeen(base.Items, gen.Items, ctx, seen)
	}
	return &out
}

func mergeContent(base, gen openapi3.Content, ctx *schemaMergeCtx) openapi3.Content {
	if len(gen) == 0 {
		return cloneContent(base)
	}
	if len(base) == 0 {
		return cloneContent(gen)
	}
	out := make(openapi3.Content, len(base)+len(gen))
	for mt, g := range gen {
		b := base[mt]
		if b == nil {
			if !shouldAddGeneratedMediaType(base, mt, g, ctx.gen) {
				continue
			}
			out[mt] = g
			continue
		}
		out[mt] = mergeMediaType(b, g, ctx)
	}
	for mt, b := range base {
		if _, ok := out[mt]; !ok {
			out[mt] = b
		}
	}
	return out
}

func cloneContent(c openapi3.Content) openapi3.Content {
	if c == nil {
		return nil
	}
	out := make(openapi3.Content, len(c))
	for k, v := range c {
		out[k] = v
	}
	return out
}

func mergeMediaType(base, gen *openapi3.MediaType, ctx *schemaMergeCtx) *openapi3.MediaType {
	if gen == nil {
		return base
	}
	if base == nil {
		return gen
	}
	out := *gen
	out.Schema = mergeSchemaRef(base.Schema, gen.Schema, ctx)
	// Empty-string generated examples are extraction noise. Examples that
	// belong to a different-kind generated schema (object example on a
	// kept string/array schema) would fail validation if copied.
	kindsDiffer := schemaRefKindsDiffer(base.Schema, gen.Schema, ctx)
	if base.Example != nil {
		out.Example = base.Example
	} else if exampleIsEmptyString(gen.Example) || kindsDiffer {
		out.Example = nil
	}
	filteredGenExamples := withoutEmptyStringExamples(gen.Examples)
	if kindsDiffer {
		filteredGenExamples = nil
	}
	if len(base.Examples) > 0 {
		out.Examples = cloneMapKeepExtra(base.Examples, filteredGenExamples)
	} else if len(filteredGenExamples) > 0 {
		out.Examples = filteredGenExamples
	} else {
		out.Examples = nil
	}
	if len(base.Encoding) > 0 || len(gen.Encoding) > 0 {
		out.Encoding = cloneMapKeepExtra(base.Encoding, gen.Encoding)
	}
	return &out
}

func exampleIsEmptyString(v any) bool {
	s, ok := v.(string)
	return ok && s == ""
}

func withoutEmptyStringExamples(examples openapi3.Examples) openapi3.Examples {
	if len(examples) == 0 {
		return nil
	}
	out := make(openapi3.Examples, len(examples))
	for k, v := range examples {
		if exampleRefIsEmptyString(v) {
			continue
		}
		out[k] = v
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func exampleRefIsEmptyString(ref *openapi3.ExampleRef) bool {
	if ref == nil || ref.Value == nil {
		return false
	}
	return exampleIsEmptyString(ref.Value.Value)
}

func isWeakMediaType(mt *openapi3.MediaType, comps *openapi3.Components) bool {
	if mt == nil {
		return true
	}
	spec := schemaRefSpecificity(mt.Schema, comps)
	return spec == specNone || spec == specGenericObject
}

// shouldAddGeneratedMediaType reports whether a generated-only media type
// should be copied into a non-empty base content map. Weak/untyped schemas
// are skipped. A specific generated-only type is added only when it shares a
// family with some base media type (JSON with JSON, text with text, …).
// Cross-family additions (text/plain vs application/json, JSON vs XML) are
// usually extraction artifacts; keeping them would change the documented
// contract for no real code signal.
func shouldAddGeneratedMediaType(base openapi3.Content, mt string, g *openapi3.MediaType, comps *openapi3.Components) bool {
	if isWeakMediaType(g, comps) {
		return false
	}
	if len(base) == 0 {
		return true
	}
	return sharesMediaTypeFamily(base, mt)
}

func sharesMediaTypeFamily(base openapi3.Content, mt string) bool {
	fam := mediaTypeFamily(mt)
	if fam == "" {
		return false
	}
	for bmt := range base {
		if mediaTypeFamily(bmt) == fam {
			return true
		}
	}
	return false
}

func mediaTypeFamily(mt string) string {
	mt = strings.ToLower(strings.TrimSpace(mt))
	if i := strings.IndexByte(mt, ';'); i >= 0 {
		mt = strings.TrimSpace(mt[:i])
	}
	if mt == "" {
		return ""
	}
	if mt == "application/json" || strings.HasSuffix(mt, "+json") {
		return "json"
	}
	if mt == "application/xml" || mt == "text/xml" || strings.HasSuffix(mt, "+xml") {
		return "xml"
	}
	typ, _, ok := strings.Cut(mt, "/")
	if !ok || typ == "" {
		return mt
	}
	return typ
}

func mergeRequestBodyRef(base, gen *openapi3.RequestBodyRef, ctx *schemaMergeCtx) *openapi3.RequestBodyRef {
	if gen == nil {
		return base
	}
	if base == nil {
		return gen
	}
	bVal := resolveRequestBody(base, ctx.base)
	gVal := resolveRequestBody(gen, ctx.gen)
	if gVal == nil {
		return base
	}
	if bVal == nil {
		return gen
	}
	if base.Ref != "" && !generatedContentAddsSpecific(bVal.Content, gVal.Content, ctx) {
		return base
	}
	out := *gVal
	out.Content = mergeContent(bVal.Content, gVal.Content, ctx)
	out.Description = firstNonEmpty(bVal.Description, gVal.Description)
	if bVal.Required {
		out.Required = true
	}
	return &openapi3.RequestBodyRef{Value: &out}
}

func mergeResponseRef(base, gen *openapi3.ResponseRef, ctx *schemaMergeCtx) *openapi3.ResponseRef {
	if gen == nil {
		return base
	}
	if base == nil {
		return gen
	}
	bVal := resolveResponse(base, ctx.base)
	gVal := resolveResponse(gen, ctx.gen)
	if gVal == nil {
		return base
	}
	if bVal == nil {
		return gen
	}
	if base.Ref != "" && !generatedResponseAddsSpecific(bVal, gVal, ctx) {
		return base
	}
	out := *gVal
	if bVal.Description != nil && (out.Description == nil || *out.Description == "" || isGenericDescription(*out.Description)) {
		out.Description = bVal.Description
	}
	if len(bVal.Headers) > 0 {
		out.Headers = cloneMapKeepExtra(out.Headers, bVal.Headers)
	}
	if len(bVal.Links) > 0 {
		out.Links = cloneMapKeepExtra(out.Links, bVal.Links)
	}
	out.Content = mergeContent(bVal.Content, gVal.Content, ctx)
	return &openapi3.ResponseRef{Value: &out}
}

func generatedResponseAddsSpecific(base, gen *openapi3.Response, ctx *schemaMergeCtx) bool {
	if gen == nil {
		return false
	}
	if base == nil {
		return true
	}
	for k := range gen.Headers {
		if _, ok := base.Headers[k]; !ok {
			return true
		}
	}
	for k := range gen.Links {
		if _, ok := base.Links[k]; !ok {
			return true
		}
	}
	return generatedContentAddsSpecific(base.Content, gen.Content, ctx)
}

func generatedContentAddsSpecific(base, gen openapi3.Content, ctx *schemaMergeCtx) bool {
	if len(gen) == 0 {
		return false
	}
	for mt, g := range gen {
		b := base[mt]
		if b == nil {
			if shouldAddGeneratedMediaType(base, mt, g, ctx.gen) {
				return true
			}
			continue
		}
		if generatedSchemaStronger(b.Schema, g.Schema, ctx) {
			return true
		}
	}
	return false
}

func mergeRequestBodyMap(base, gen openapi3.RequestBodies, ctx *schemaMergeCtx) openapi3.RequestBodies {
	if len(base) == 0 {
		return gen
	}
	if len(gen) == 0 {
		return base
	}
	out := make(openapi3.RequestBodies, len(base)+len(gen))
	for k, g := range gen {
		if b, ok := base[k]; ok {
			out[k] = mergeRequestBodyRef(b, g, ctx)
		} else {
			out[k] = g
		}
	}
	for k, b := range base {
		if _, ok := out[k]; !ok {
			out[k] = b
		}
	}
	return out
}

func mergeResponseBodyMap(base, gen openapi3.ResponseBodies, ctx *schemaMergeCtx) openapi3.ResponseBodies {
	if len(base) == 0 {
		return gen
	}
	if len(gen) == 0 {
		return base
	}
	out := make(openapi3.ResponseBodies, len(base)+len(gen))
	for k, g := range gen {
		if b, ok := base[k]; ok {
			out[k] = mergeResponseRef(b, g, ctx)
		} else {
			out[k] = g
		}
	}
	for k, b := range base {
		if _, ok := out[k]; !ok {
			out[k] = b
		}
	}
	return out
}

func isWeakSpec(spec int) bool {
	return spec == specNone || spec == specGenericObject
}

func generatedSchemaStronger(base, gen *openapi3.SchemaRef, ctx *schemaMergeCtx) bool {
	if gen == nil || base == nil {
		return false
	}
	bSpec := schemaRefSpecificity(base, ctx.base)
	gSpec := schemaRefSpecificity(gen, ctx.gen)
	if isWeakSpec(gSpec) {
		return false
	}
	if isWeakSpec(bSpec) {
		return true
	}
	bKind := schemaRefKind(base, ctx.base)
	gKind := schemaRefKind(gen, ctx.gen)
	if bKind != kindNone && gKind != kindNone && bKind != gKind {
		return false
	}
	return gSpec > bSpec
}

func schemaRefKindsDiffer(base, gen *openapi3.SchemaRef, ctx *schemaMergeCtx) bool {
	if base == nil || gen == nil || ctx == nil {
		return false
	}
	bKind := schemaRefKind(base, ctx.base)
	gKind := schemaRefKind(gen, ctx.gen)
	return bKind != kindNone && gKind != kindNone && bKind != gKind
}

func schemaRefKind(ref *openapi3.SchemaRef, comps *openapi3.Components) schemaKind {
	if ref == nil {
		return kindNone
	}
	s := resolveSchemaRef(ref, comps, map[string]bool{})
	if s == nil {
		if ref.Ref != "" {
			return kindObject
		}
		return kindNone
	}
	return schemaKindOf(s)
}

func schemaKindOf(s *openapi3.Schema) schemaKind {
	if s == nil {
		return kindNone
	}
	if s.Always != nil && *s.Always {
		return kindNone
	}
	if len(s.OneOf) > 0 || len(s.AnyOf) > 0 || len(s.AllOf) > 0 {
		return kindCombinator
	}
	if isArrayLike(s) {
		return kindArray
	}
	t := schemaSingleType(s)
	if t == openapi3.TypeObject || s.Properties != nil || additionalPropertiesClosed(s.AdditionalProperties) {
		return kindObject
	}
	if t != "" {
		return schemaKind(t)
	}
	if s.AdditionalProperties.Schema != nil || additionalPropertiesHasTrue(s.AdditionalProperties) {
		return kindObject
	}
	return kindNone
}

func schemaRefSpecificity(ref *openapi3.SchemaRef, comps *openapi3.Components) int {
	if ref == nil {
		return specNone
	}
	localRef := false
	if ref.Ref != "" {
		if _, ok := localComponentName(ref.Ref, "schemas"); ok {
			localRef = true
		} else {
			return specConcreteObject
		}
	}
	s := resolveSchemaRef(ref, comps, map[string]bool{})
	if s == nil {
		if ref.Ref != "" {
			return specConcreteObject
		}
		return specNone
	}
	if s.Always != nil && *s.Always {
		return specNone
	}
	score := schemaSpecificity(s, comps, map[*openapi3.Schema]int{})
	// A named #/components/schemas $ref is hand-authored even when the
	// target is an empty object (properties: {}). Keep it above generic
	// {type: object} unless the target is JSON Schema true (any).
	if localRef && score < specConcreteObject {
		return specConcreteObject
	}
	return score
}

func schemaSpecificity(s *openapi3.Schema, comps *openapi3.Components, seen map[*openapi3.Schema]int) int {
	if s == nil {
		return specNone
	}
	if cached, ok := seen[s]; ok {
		return cached
	}
	seen[s] = specConcreteObject
	if s.Always != nil {
		if *s.Always {
			seen[s] = specNone
			return specNone
		}
		seen[s] = specConstrained
		return specConstrained
	}
	if len(s.OneOf) > 0 || len(s.AnyOf) > 0 || len(s.AllOf) > 0 {
		seen[s] = specCombinator
		return specCombinator
	}

	t := schemaSingleType(s)
	declaredObject := s.Properties != nil || additionalPropertiesClosed(s.AdditionalProperties)
	addWeak := additionalPropertiesWeak(s.AdditionalProperties, comps, seen)

	var score int
	switch {
	case declaredObject:
		score = specConcreteObject
	case t == openapi3.TypeObject && !addWeak && s.AdditionalProperties.Schema != nil:
		score = specConcreteObject
	case t == openapi3.TypeArray:
		if s.Items != nil {
			score = specArray
		} else if hasSchemaConstraints(s) {
			score = specConstrained
		} else {
			score = specBarePrimitive
		}
	case t == openapi3.TypeObject:
		score = specGenericObject
	case t == "" && (s.AdditionalProperties.Schema != nil || additionalPropertiesHasTrue(s.AdditionalProperties)):
		score = specGenericObject
	case t != "":
		if hasSchemaConstraints(s) {
			score = specConstrained
		} else {
			score = specBarePrimitive
		}
	case hasSchemaConstraints(s):
		score = specConstrained
	default:
		score = specNone
	}
	seen[s] = score
	return score
}

func additionalPropertiesHasTrue(ap openapi3.AdditionalProperties) bool {
	return ap.Has != nil && *ap.Has
}

func additionalPropertiesClosed(ap openapi3.AdditionalProperties) bool {
	return ap.Has != nil && !*ap.Has
}

func additionalPropertiesWeak(ap openapi3.AdditionalProperties, comps *openapi3.Components, seen map[*openapi3.Schema]int) bool {
	if ap.Has != nil && !*ap.Has {
		return false
	}
	if ap.Schema == nil {
		return true
	}
	if ap.Schema.Ref != "" {
		return false
	}
	return schemaSpecificity(ap.Schema.Value, comps, seen) <= specGenericObject
}

func hasSchemaConstraints(s *openapi3.Schema) bool {
	if s == nil {
		return false
	}
	return s.Format != "" || len(s.Enum) > 0 || s.Pattern != "" ||
		s.Min != nil || s.Max != nil || s.MultipleOf != nil ||
		s.MinLength > 0 || s.MaxLength != nil ||
		s.MinItems > 0 || s.MaxItems != nil ||
		s.MinProps > 0 || s.MaxProps != nil
}

func schemaSingleType(s *openapi3.Schema) string {
	if s == nil || s.Type == nil {
		return ""
	}
	for _, t := range *s.Type {
		if t != openapi3.TypeNull {
			return t
		}
	}
	return ""
}

func isObjectLike(s *openapi3.Schema) bool {
	if s == nil {
		return false
	}
	if len(s.OneOf) > 0 || len(s.AnyOf) > 0 || len(s.AllOf) > 0 {
		return false
	}
	t := schemaSingleType(s)
	return t == "" || t == openapi3.TypeObject || len(s.Properties) > 0
}

func isArrayLike(s *openapi3.Schema) bool {
	if s == nil {
		return false
	}
	t := schemaSingleType(s)
	return t == openapi3.TypeArray || s.Items != nil
}

func resolveSchemaRef(ref *openapi3.SchemaRef, comps *openapi3.Components, visiting map[string]bool) *openapi3.Schema {
	if ref == nil {
		return nil
	}
	if name, ok := localComponentName(ref.Ref, "schemas"); ok {
		if visiting[name] {
			return ref.Value
		}
		visiting[name] = true
		if comps != nil && comps.Schemas != nil {
			if target, ok := comps.Schemas[name]; ok && target != ref {
				resolved := resolveSchemaRef(target, comps, visiting)
				delete(visiting, name)
				return resolved
			}
		}
		delete(visiting, name)
	}
	return ref.Value
}

func resolveRequestBody(ref *openapi3.RequestBodyRef, comps *openapi3.Components) *openapi3.RequestBody {
	return resolveRequestBodyDepth(ref, comps, 0)
}

func resolveRequestBodyDepth(ref *openapi3.RequestBodyRef, comps *openapi3.Components, depth int) *openapi3.RequestBody {
	if ref == nil {
		return nil
	}
	if depth > 16 {
		return ref.Value
	}
	if name, ok := localComponentName(ref.Ref, "requestBodies"); ok && comps != nil && comps.RequestBodies != nil {
		if target, ok := comps.RequestBodies[name]; ok && target != nil && target != ref {
			if resolved := resolveRequestBodyDepth(target, comps, depth+1); resolved != nil {
				return resolved
			}
		}
	}
	return ref.Value
}

func resolveResponse(ref *openapi3.ResponseRef, comps *openapi3.Components) *openapi3.Response {
	return resolveResponseDepth(ref, comps, 0)
}

func resolveResponseDepth(ref *openapi3.ResponseRef, comps *openapi3.Components, depth int) *openapi3.Response {
	if ref == nil {
		return nil
	}
	if depth > 16 {
		return ref.Value
	}
	if name, ok := localComponentName(ref.Ref, "responses"); ok && comps != nil && comps.Responses != nil {
		if target, ok := comps.Responses[name]; ok && target != nil && target != ref {
			if resolved := resolveResponseDepth(target, comps, depth+1); resolved != nil {
				return resolved
			}
		}
	}
	return ref.Value
}

func localComponentName(ref, section string) (string, bool) {
	const prefix = "#/components/"
	if !strings.HasPrefix(ref, prefix) {
		return "", false
	}
	rest := ref[len(prefix):]
	want := section + "/"
	if !strings.HasPrefix(rest, want) {
		return "", false
	}
	name := rest[len(want):]
	if name == "" || strings.Contains(name, "/") {
		return "", false
	}
	return unescapeJSONPointerToken(name), true
}
