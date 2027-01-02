package openapi

import (
	"errors"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
)

// schemaMergeCtx holds the original (unmerged) component sets so $refs can be
// resolved against the document they came from. mergedSchemas is the result of
// mergeSchemas(base.Schemas, gen.Schemas), cached so media examples can be
// checked against the schemas that mergeComponents later publishes. Inputs are
// never written.
type schemaMergeCtx struct {
	base *openapi3.Components
	gen  *openapi3.Components

	mergedSchemas     openapi3.Schemas
	mergedSchemasDone bool
	origins           *paramRefOrigins
}

// mergedComponentSchemas returns the component schema map mergeComponents
// publishes. Computed once per merge; later example checks and component
// merge share the same map.
func (ctx *schemaMergeCtx) mergedComponentSchemas() openapi3.Schemas {
	if ctx == nil {
		return nil
	}
	if ctx.mergedSchemasDone {
		return ctx.mergedSchemas
	}
	ctx.mergedSchemasDone = true
	var base, gen openapi3.Schemas
	if ctx.base != nil {
		base = ctx.base.Schemas
	}
	if ctx.gen != nil {
		gen = ctx.gen.Schemas
	}
	ctx.mergedSchemas = mergeSchemas(base, gen, ctx)
	return ctx.mergedSchemas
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
			return ctx.keepSchemaRef(base)
		}
		seen[key] = struct{}{}
	}

	bSpec := schemaRefSpecificity(base, ctx.base)
	gSpec := schemaRefSpecificity(gen, ctx.gen)
	bWeak := isWeakSpec(bSpec)
	gWeak := isWeakSpec(gSpec)
	if gWeak && !bWeak {
		return ctx.keepSchemaRef(base)
	}
	if bWeak && !gWeak {
		return keepRicherSchemaRef(base, gen, ctx)
	}
	if !bWeak && !gWeak {
		bKind := schemaRefKind(base, ctx.base)
		gKind := schemaRefKind(gen, ctx.gen)
		if bKind != kindNone && gKind != kindNone && bKind != gKind {
			return ctx.keepSchemaRef(base)
		}
	}
	if gSpec < bSpec {
		return ctx.keepSchemaRef(base)
	}
	if gSpec > bSpec {
		return keepRicherSchemaRef(base, gen, ctx)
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
	return ctx.keepSchemaRef(base)
}

func keepRicherSchemaRef(base, gen *openapi3.SchemaRef, ctx *schemaMergeCtx) *openapi3.SchemaRef {
	if gen.Ref != "" || gen.Value == nil || base.Value == nil {
		return ctx.keepSchemaRef(gen)
	}
	if !schemaNeedsDocOverlay(gen.Value, base.Value) {
		return ctx.keepSchemaRef(gen)
	}
	cp := *gen.Value
	overlaySchemaDocs(&cp, base.Value)
	return &openapi3.SchemaRef{Value: &cp}
}

func (ctx *schemaMergeCtx) keepSchemaRef(ref *openapi3.SchemaRef) *openapi3.SchemaRef {
	out := keepSchemaRef(ref)
	if ctx != nil {
		ctx.origins.adoptSchema(ref, out)
	}
	return out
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
	out.Required = mergeObjectRequired(base.Required, gen.Required, base.Properties, gen.Properties, schemaExampleValues(&out))
	if additionalPropertiesWeak(base.AdditionalProperties, ctx.base, make(map[*openapi3.Schema]int)) &&
		!additionalPropertiesWeak(gen.AdditionalProperties, ctx.gen, make(map[*openapi3.Schema]int)) {
		out.AdditionalProperties = gen.AdditionalProperties
	}
	return &out
}

// mergeObjectRequired keeps the base required list and adds a generated
// required name only when that property is newly introduced by generated
// and every preserved example still satisfies the addition.
func mergeObjectRequired(baseRequired, genRequired []string, baseProps, genProps openapi3.Schemas, examples []any) []string {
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
		if !examplesSatisfyRequired(examples, name) {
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

func schemaExampleValues(s *openapi3.Schema) []any {
	if s == nil {
		return nil
	}
	var out []any
	if s.Example != nil {
		out = append(out, s.Example)
	}
	out = append(out, s.Examples...)
	return out
}

func examplesSatisfyRequired(examples []any, name string) bool {
	if name == "" {
		return true
	}
	for _, ex := range examples {
		if !exampleHasRequiredProperty(ex, name) {
			return false
		}
	}
	return true
}

func exampleHasRequiredProperty(example any, name string) bool {
	switch v := example.(type) {
	case nil:
		return true
	case map[string]any:
		_, ok := v[name]
		return ok
	case map[any]any:
		for k := range v {
			if ks, ok := k.(string); ok && ks == name {
				return true
			}
		}
		return false
	default:
		return true
	}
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
		out[mt] = mergeMediaType(b, g, mt, ctx)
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

func mergeMediaType(base, gen *openapi3.MediaType, mediaType string, ctx *schemaMergeCtx) *openapi3.MediaType {
	if gen == nil {
		return base
	}
	if base == nil {
		return gen
	}
	out := *gen
	out.Schema = mergeSchemaRef(base.Schema, gen.Schema, ctx)
	assignMergedMediaExamples(&out, base, gen, mediaType, ctx)
	if len(base.Encoding) > 0 || len(gen.Encoding) > 0 {
		out.Encoding = cloneMapKeepExtra(base.Encoding, gen.Encoding)
	}
	out.Schema = dropRequiredConflictingWithExamples(out.Schema, base.Schema, mediaExampleValues(&out))
	return &out
}

// assignMergedMediaExamples picks one of Example or Examples. Base's
// representation wins; generated examples are kept only when base has none
// and they are compatible with the merged schema. The two fields are never
// both set (kin-openapi rejects "example and examples are mutually exclusive").
func assignMergedMediaExamples(out, base, gen *openapi3.MediaType, mediaType string, ctx *schemaMergeCtx) {
	kindsDiffer := schemaRefKindsDiffer(base.Schema, gen.Schema, ctx)
	filteredGen := withoutEmptyStringExamples(gen.Examples)
	if kindsDiffer {
		filteredGen = nil
	} else {
		filteredGen = compatibleNamedExamples(filteredGen, out.Schema, mediaType, ctx)
	}

	switch {
	case len(base.Examples) > 0:
		out.Examples = cloneMapKeepExtra(base.Examples, filteredGen)
		out.Example = nil
	case base.Example != nil:
		out.Example = base.Example
		out.Examples = nil
	case len(filteredGen) > 0:
		out.Examples = filteredGen
		out.Example = nil
	default:
		out.Examples = nil
		if exampleIsEmptyString(gen.Example) || kindsDiffer ||
			!exampleValueCompatible(gen.Example, out.Schema, mediaType, ctx) {
			out.Example = nil
		}
	}
}

func mediaExampleValues(mt *openapi3.MediaType) []any {
	if mt == nil {
		return nil
	}
	var out []any
	if mt.Example != nil {
		out = append(out, mt.Example)
	}
	for _, ref := range mt.Examples {
		if ref == nil || ref.Value == nil || ref.Value.Value == nil {
			continue
		}
		out = append(out, ref.Value.Value)
	}
	if mt.Schema != nil && mt.Schema.Value != nil {
		out = append(out, schemaExampleValues(mt.Schema.Value)...)
	}
	return out
}

func compatibleNamedExamples(examples openapi3.Examples, schema *openapi3.SchemaRef, mediaType string, ctx *schemaMergeCtx) openapi3.Examples {
	if len(examples) == 0 {
		return nil
	}
	out := make(openapi3.Examples, len(examples))
	for k, v := range examples {
		if !exampleRefCompatible(v, schema, mediaType, ctx) {
			continue
		}
		out[k] = v
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func exampleRefCompatible(ref *openapi3.ExampleRef, schema *openapi3.SchemaRef, mediaType string, ctx *schemaMergeCtx) bool {
	if ref == nil || ref.Value == nil {
		return true
	}
	return exampleValueCompatible(ref.Value.Value, schema, mediaType, ctx)
}

func exampleValueCompatible(value any, schema *openapi3.SchemaRef, mediaType string, ctx *schemaMergeCtx) bool {
	if value == nil {
		return true
	}
	s, ok := schemaForExampleCheck(schema, ctx)
	if !ok {
		return true
	}
	if !canJudgeMediaExample(mediaType, s) {
		return true
	}
	err := s.VisitJSON(value)
	if err == nil {
		return true
	}
	var unresolved *openapi3.UnresolvedRefError
	if errors.As(err, &unresolved) {
		return true
	}
	return false
}

func schemaForExampleCheck(ref *openapi3.SchemaRef, ctx *schemaMergeCtx) (*openapi3.Schema, bool) {
	if ref == nil {
		return nil, false
	}
	src := ref
	var merged openapi3.Schemas
	if ctx != nil {
		merged = ctx.mergedComponentSchemas()
		if name, ok := localComponentName(ref.Ref, "schemas"); ok {
			if target := merged[name]; target != nil {
				src = target
			}
		}
	}
	s := schemaClonedAndRebound(src, merged)
	if s == nil {
		return nil, false
	}
	return s, true
}

// schemaClonedAndRebound returns a schema equivalent to ref after local
// #/components/schemas $refs are pointed at merged. The result is a clone so
// neither the inputs nor the cached merged schemas are mutated.
func schemaClonedAndRebound(ref *openapi3.SchemaRef, merged openapi3.Schemas) *openapi3.Schema {
	if ref == nil {
		return nil
	}
	c := newDocCloner()
	clonedMerged := c.schemaMap(merged)
	clonedRef := c.schemaRef(ref)
	if clonedRef == nil {
		return nil
	}
	if len(clonedMerged) == 0 {
		return clonedRef.Value
	}
	comps := &openapi3.Components{Schemas: clonedMerged}
	w := newComponentRebinder(comps)
	if next, changed := w.components(comps); changed {
		w.comps = next
	}
	out, _ := w.schemaRef(clonedRef)
	if out == nil {
		return clonedRef.Value
	}
	return out.Value
}

func canJudgeMediaExample(mediaType string, s *openapi3.Schema) bool {
	if s == nil {
		return false
	}
	if isBinaryOrNonJSONSchema(s) {
		return false
	}
	if mediaType == "" {
		return true
	}
	return mediaTypeFamily(mediaType) == "json"
}

func isBinaryOrNonJSONSchema(s *openapi3.Schema) bool {
	if s == nil {
		return false
	}
	switch s.Format {
	case "binary", "byte":
		return true
	}
	if s.ContentMediaType != "" && mediaTypeFamily(s.ContentMediaType) != "json" {
		return true
	}
	return false
}

func dropRequiredConflictingWithExamples(merged, base *openapi3.SchemaRef, examples []any) *openapi3.SchemaRef {
	if merged == nil || len(examples) == 0 {
		return merged
	}
	s := merged.Value
	if s == nil || len(s.Required) == 0 {
		return merged
	}
	if merged.Ref != "" {
		return merged
	}
	var baseRequired []string
	if base != nil && base.Value != nil {
		baseRequired = base.Value.Required
	}
	next := requiredCompatibleWithExamples(s.Required, baseRequired, examples)
	if stringSlicesEqual(next, s.Required) {
		return merged
	}
	cp := *s
	cp.Required = next
	out := *merged
	out.Value = &cp
	return &out
}

// reconcileComponentRequiredWithExamples drops generated-added required names
// from merged component schemas when a preserved example that resolves to that
// component (media-type example/examples, including through arrays/items and
// nested properties, or a schema-level example) does not contain the field.
// Component $refs skip the inline drop in mergeMediaType; this pass runs after
// component merge and rebind. Schemas are copied so inputs are not mutated.
func reconcileComponentRequiredWithExamples(doc, base *openapi3.T) bool {
	if doc == nil || doc.Components == nil || len(doc.Components.Schemas) == 0 {
		return false
	}
	examples := collectPreservedExamplesByComponent(doc)
	changed := false
	for name, ref := range doc.Components.Schemas {
		if ref == nil || ref.Value == nil || len(ref.Value.Required) == 0 {
			continue
		}
		if base == nil || base.Components == nil || base.Components.Schemas[name] == nil {
			continue
		}
		var baseRequired []string
		if br := base.Components.Schemas[name].Value; br != nil {
			baseRequired = br.Required
		}
		ex := append([]any(nil), examples[name]...)
		ex = append(ex, schemaExampleValues(ref.Value)...)
		if len(ex) == 0 {
			continue
		}
		next := requiredCompatibleWithExamples(ref.Value.Required, baseRequired, ex)
		if stringSlicesEqual(next, ref.Value.Required) {
			continue
		}
		cp := *ref.Value
		cp.Required = next
		outRef := *ref
		outRef.Value = &cp
		doc.Components.Schemas[name] = &outRef
		changed = true
	}
	return changed
}

func collectPreservedExamplesByComponent(doc *openapi3.T) map[string][]any {
	into := make(map[string][]any)
	if doc == nil {
		return into
	}
	walkDocMediaTypes(doc, func(mt *openapi3.MediaType) {
		if mt == nil {
			return
		}
		walking := map[*openapi3.Schema]int{}
		for _, ex := range mediaTypeExampleValues(mt) {
			collectComponentExamples(mt.Schema, ex, doc.Components, into, walking)
		}
		if mt.Schema != nil && mt.Schema.Value != nil && mt.Schema.Ref == "" {
			for _, ex := range schemaExampleValues(mt.Schema.Value) {
				collectComponentExamples(mt.Schema, ex, doc.Components, into, walking)
			}
		}
	})
	return into
}

func mediaTypeExampleValues(mt *openapi3.MediaType) []any {
	if mt == nil {
		return nil
	}
	var out []any
	if mt.Example != nil {
		out = append(out, mt.Example)
	}
	for _, ref := range mt.Examples {
		if ref == nil || ref.Value == nil || ref.Value.Value == nil {
			continue
		}
		out = append(out, ref.Value.Value)
	}
	return out
}

func walkDocMediaTypes(doc *openapi3.T, fn func(*openapi3.MediaType)) {
	if doc == nil || fn == nil {
		return
	}
	walkContent := func(content openapi3.Content) {
		for _, mt := range content {
			fn(mt)
		}
	}
	walkItem := func(item *openapi3.PathItem) {
		if item == nil {
			return
		}
		for _, p := range item.Parameters {
			if p != nil && p.Value != nil {
				walkContent(p.Value.Content)
			}
		}
		for _, op := range item.Operations() {
			if op == nil {
				continue
			}
			if op.RequestBody != nil && op.RequestBody.Value != nil {
				walkContent(op.RequestBody.Value.Content)
			}
			if op.Responses != nil {
				for _, resp := range op.Responses.Map() {
					if resp == nil || resp.Value == nil {
						continue
					}
					walkContent(resp.Value.Content)
					for _, h := range resp.Value.Headers {
						if h != nil && h.Value != nil {
							walkContent(h.Value.Content)
						}
					}
				}
			}
			for _, p := range op.Parameters {
				if p != nil && p.Value != nil {
					walkContent(p.Value.Content)
				}
			}
		}
	}
	if doc.Paths != nil {
		for _, item := range doc.Paths.Map() {
			walkItem(item)
		}
	}
	for _, item := range doc.Webhooks {
		walkItem(item)
	}
	if doc.Components == nil {
		return
	}
	for _, r := range doc.Components.RequestBodies {
		if r != nil && r.Value != nil {
			walkContent(r.Value.Content)
		}
	}
	for _, r := range doc.Components.Responses {
		if r != nil && r.Value != nil {
			walkContent(r.Value.Content)
		}
	}
	for _, p := range doc.Components.Parameters {
		if p != nil && p.Value != nil {
			walkContent(p.Value.Content)
		}
	}
	for _, h := range doc.Components.Headers {
		if h != nil && h.Value != nil {
			walkContent(h.Value.Content)
		}
	}
}

func collectComponentExamples(ref *openapi3.SchemaRef, example any, comps *openapi3.Components, into map[string][]any, walking map[*openapi3.Schema]int) {
	if ref == nil || example == nil {
		return
	}
	if name, ok := localComponentName(ref.Ref, "schemas"); ok {
		into[name] = append(into[name], example)
		if comps != nil {
			if target := comps.Schemas[name]; target != nil && target != ref {
				collectComponentExamples(target, example, comps, into, walking)
				return
			}
		}
	}
	s := ref.Value
	if s == nil {
		return
	}
	if walking[s] > 0 {
		return
	}
	walking[s]++
	defer func() { walking[s]-- }()

	if s.Items != nil {
		for _, item := range exampleSlice(example) {
			collectComponentExamples(s.Items, item, comps, into, walking)
		}
	}
	if m := exampleObject(example); m != nil {
		for k, pref := range s.Properties {
			if v, ok := m[k]; ok {
				collectComponentExamples(pref, v, comps, into, walking)
			}
		}
	}
	for _, refs := range []openapi3.SchemaRefs{s.AllOf, s.OneOf, s.AnyOf} {
		for _, r := range refs {
			collectComponentExamples(r, example, comps, into, walking)
		}
	}
}

func exampleObject(v any) map[string]any {
	switch x := v.(type) {
	case map[string]any:
		return x
	case map[any]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			ks, ok := k.(string)
			if !ok {
				continue
			}
			out[ks] = val
		}
		return out
	default:
		return nil
	}
}

func exampleSlice(v any) []any {
	switch x := v.(type) {
	case []any:
		return x
	case []map[string]any:
		out := make([]any, len(x))
		for i := range x {
			out[i] = x[i]
		}
		return out
	default:
		return nil
	}
}

func requiredCompatibleWithExamples(required, baseRequired []string, examples []any) []string {
	if len(required) == 0 {
		return required
	}
	baseSet := make(map[string]bool, len(baseRequired))
	for _, name := range baseRequired {
		baseSet[name] = true
	}
	out := make([]string, 0, len(required))
	for _, name := range required {
		if !baseSet[name] && !examplesSatisfyRequired(examples, name) {
			continue
		}
		out = append(out, name)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func stringSlicesEqual(a, b []string) bool {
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
	stripped := dropContentTypeHeaders(gVal.Headers)
	if len(bVal.Headers) > 0 {
		out.Headers = cloneMapKeepExtra(stripped, bVal.Headers)
	} else if len(stripped) != len(gVal.Headers) {
		if len(stripped) == 0 {
			out.Headers = nil
		} else {
			out.Headers = stripped
		}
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
		if isContentTypeHeader(k) {
			continue
		}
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

func isContentTypeHeader(name string) bool {
	return strings.EqualFold(name, "Content-Type")
}

// dropContentTypeHeaders returns headers without Content-Type. The input map
// is returned when it has none, so callers can detect a change by length.
func dropContentTypeHeaders(headers openapi3.Headers) openapi3.Headers {
	if len(headers) == 0 {
		return headers
	}
	n := 0
	for k := range headers {
		if isContentTypeHeader(k) {
			n++
		}
	}
	if n == 0 {
		return headers
	}
	out := make(openapi3.Headers, len(headers)-n)
	for k, v := range headers {
		if isContentTypeHeader(k) {
			continue
		}
		out[k] = v
	}
	return out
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
	if gSpec > bSpec {
		return true
	}
	return generatedSchemaAdds(base, gen, ctx, make(map[schemaPair]struct{}))
}

// generatedSchemaAdds reports mergeable additive changes on gen relative to
// base: new properties, new required names, array item additions, or the
// same nested inside properties/items. Kind conflicts are not additive.
func generatedSchemaAdds(base, gen *openapi3.SchemaRef, ctx *schemaMergeCtx, seen map[schemaPair]struct{}) bool {
	if gen == nil || base == nil {
		return false
	}
	var baseComps, genComps *openapi3.Components
	if ctx != nil {
		baseComps = ctx.base
		genComps = ctx.gen
	}
	bVal := resolveSchemaRef(base, baseComps, map[string]bool{})
	gVal := resolveSchemaRef(gen, genComps, map[string]bool{})
	if bVal == nil || gVal == nil {
		return false
	}
	key := schemaPair{bVal, gVal}
	if _, ok := seen[key]; ok {
		return false
	}
	seen[key] = struct{}{}

	if isObjectLike(bVal) && isObjectLike(gVal) {
		for k, gv := range gVal.Properties {
			bv, ok := bVal.Properties[k]
			if !ok {
				return true
			}
			if generatedSchemaAdds(bv, gv, ctx, seen) {
				return true
			}
		}
		baseReq := make(map[string]bool, len(bVal.Required))
		for _, name := range bVal.Required {
			baseReq[name] = true
		}
		for _, name := range gVal.Required {
			if name == "" || baseReq[name] {
				continue
			}
			if _, existed := bVal.Properties[name]; existed {
				continue
			}
			if _, added := gVal.Properties[name]; added {
				return true
			}
		}
		return false
	}
	if isArrayLike(bVal) && isArrayLike(gVal) {
		if bVal.Items == nil && gVal.Items != nil {
			return true
		}
		return generatedSchemaAdds(bVal.Items, gVal.Items, ctx, seen)
	}
	return false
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
	// RFC 6901 §6: percent-decode the URI fragment first, then unescape
	// ~1/~0. jsonPointerTokens does both; using it here so ownership
	// lookups match pointer walks (#/components/links/%4Cocal → Local).
	tokens, ok := jsonPointerTokens(ref)
	if !ok || len(tokens) != 3 || tokens[0] != "components" || tokens[1] != section {
		return "", false
	}
	if tokens[2] == "" {
		return "", false
	}
	return tokens[2], true
}
