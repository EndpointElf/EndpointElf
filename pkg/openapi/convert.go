package openapi

import (
	"reflect"

	"github.com/getkin/kin-openapi/openapi3"
)

// convertDocument returns a copy of doc rewritten for targetVersion.
// Shared schema objects from a merged base are cloned so the original is not mutated.
func convertDocument(doc *openapi3.T, targetVersion string) *openapi3.T {
	if doc == nil {
		return nil
	}
	c := &converter{
		to31:   targetVersion == Version311,
		seen:   make(map[*openapi3.Schema]*openapi3.Schema),
		seenCB: make(map[*openapi3.Callback]*openapi3.Callback),
	}
	out := *doc
	out.OpenAPI = targetVersion
	out.Paths = c.paths(doc.Paths)
	out.Components = c.components(doc.Components)
	if doc.Webhooks != nil {
		out.Webhooks = make(map[string]*openapi3.PathItem, len(doc.Webhooks))
		for k, v := range doc.Webhooks {
			out.Webhooks[k] = c.pathItem(v)
		}
	}
	converted := &out
	copyExplicitNamedRouteIDs(doc, converted)
	return converted
}

type converter struct {
	to31   bool
	seen   map[*openapi3.Schema]*openapi3.Schema
	seenCB map[*openapi3.Callback]*openapi3.Callback
}

func (c *converter) paths(paths *openapi3.Paths) *openapi3.Paths {
	if paths == nil {
		return nil
	}
	out := openapi3.NewPathsWithCapacity(paths.Len())
	out.Origin = cloneOrigin(paths.Origin)
	for _, k := range pathKeysInOrder(paths) {
		out.Set(k, c.pathItem(paths.Value(k)))
	}
	return out
}

func (c *converter) pathItem(item *openapi3.PathItem) *openapi3.PathItem {
	if item == nil {
		return nil
	}
	out := *item
	out.Parameters = c.parameters(item.Parameters)
	out.Get = c.operation(item.Get)
	out.Put = c.operation(item.Put)
	out.Post = c.operation(item.Post)
	out.Delete = c.operation(item.Delete)
	out.Options = c.operation(item.Options)
	out.Head = c.operation(item.Head)
	out.Patch = c.operation(item.Patch)
	out.Trace = c.operation(item.Trace)
	return &out
}

func (c *converter) operation(op *openapi3.Operation) *openapi3.Operation {
	if op == nil {
		return nil
	}
	out := *op
	out.Parameters = c.parameters(op.Parameters)
	out.RequestBody = c.requestBody(op.RequestBody)
	out.Responses = c.responses(op.Responses)
	out.Callbacks = c.callbacks(op.Callbacks)
	return &out
}

func (c *converter) callbacks(cbs openapi3.Callbacks) openapi3.Callbacks {
	if len(cbs) == 0 {
		return cbs
	}
	out := make(openapi3.Callbacks, len(cbs))
	for k, v := range cbs {
		out[k] = c.callback(v)
	}
	return out
}

func (c *converter) parameters(params openapi3.Parameters) openapi3.Parameters {
	if len(params) == 0 {
		return params
	}
	out := make(openapi3.Parameters, len(params))
	for i, p := range params {
		out[i] = c.parameter(p)
	}
	return out
}

func (c *converter) parameter(ref *openapi3.ParameterRef) *openapi3.ParameterRef {
	if ref == nil {
		return nil
	}
	out := *ref
	if ref.Value != nil {
		val := *ref.Value
		val.Schema = c.schemaRef(ref.Value.Schema)
		val.Content = c.content(ref.Value.Content)
		out.Value = &val
	}
	return &out
}

func (c *converter) requestBody(ref *openapi3.RequestBodyRef) *openapi3.RequestBodyRef {
	if ref == nil {
		return nil
	}
	out := *ref
	if ref.Value != nil {
		val := *ref.Value
		val.Content = c.content(ref.Value.Content)
		out.Value = &val
	}
	return &out
}

func (c *converter) responses(resps *openapi3.Responses) *openapi3.Responses {
	if resps == nil {
		return nil
	}
	out := openapi3.NewResponses()
	for k, v := range resps.Map() {
		out.Set(k, c.response(v))
	}
	return out
}

func (c *converter) response(ref *openapi3.ResponseRef) *openapi3.ResponseRef {
	if ref == nil {
		return nil
	}
	out := *ref
	if ref.Value != nil {
		val := *ref.Value
		val.Content = c.content(ref.Value.Content)
		if ref.Value.Headers != nil {
			val.Headers = make(openapi3.Headers, len(ref.Value.Headers))
			for k, h := range ref.Value.Headers {
				val.Headers[k] = c.header(h)
			}
		}
		out.Value = &val
	}
	return &out
}

func (c *converter) header(ref *openapi3.HeaderRef) *openapi3.HeaderRef {
	if ref == nil {
		return nil
	}
	out := *ref
	if ref.Value != nil {
		val := *ref.Value
		val.Schema = c.schemaRef(ref.Value.Schema)
		val.Content = c.content(ref.Value.Content)
		out.Value = &val
	}
	return &out
}

func (c *converter) content(content openapi3.Content) openapi3.Content {
	if content == nil {
		return nil
	}
	out := make(openapi3.Content, len(content))
	for k, mt := range content {
		out[k] = c.mediaType(mt)
	}
	return out
}

func (c *converter) mediaType(mt *openapi3.MediaType) *openapi3.MediaType {
	if mt == nil {
		return nil
	}
	out := *mt
	out.Schema = c.schemaRef(mt.Schema)
	return &out
}

func (c *converter) components(comp *openapi3.Components) *openapi3.Components {
	if comp == nil {
		return nil
	}
	out := *comp
	out.Schemas = c.schemaMap(comp.Schemas)
	if comp.Parameters != nil {
		out.Parameters = make(openapi3.ParametersMap, len(comp.Parameters))
		for k, v := range comp.Parameters {
			out.Parameters[k] = c.parameter(v)
		}
	}
	if comp.RequestBodies != nil {
		out.RequestBodies = make(openapi3.RequestBodies, len(comp.RequestBodies))
		for k, v := range comp.RequestBodies {
			out.RequestBodies[k] = c.requestBody(v)
		}
	}
	if comp.Responses != nil {
		out.Responses = make(openapi3.ResponseBodies, len(comp.Responses))
		for k, v := range comp.Responses {
			out.Responses[k] = c.response(v)
		}
	}
	if comp.Headers != nil {
		out.Headers = make(openapi3.Headers, len(comp.Headers))
		for k, v := range comp.Headers {
			out.Headers[k] = c.header(v)
		}
	}
	if comp.Examples != nil {
		out.Examples = make(openapi3.Examples, len(comp.Examples))
		for k, v := range comp.Examples {
			out.Examples[k] = c.example(v)
		}
	}
	if comp.Links != nil {
		out.Links = make(openapi3.Links, len(comp.Links))
		for k, v := range comp.Links {
			out.Links[k] = c.link(v)
		}
	}
	if comp.SecuritySchemes != nil {
		out.SecuritySchemes = make(openapi3.SecuritySchemes, len(comp.SecuritySchemes))
		for k, v := range comp.SecuritySchemes {
			out.SecuritySchemes[k] = c.securityScheme(v)
		}
	}
	out.Callbacks = c.callbacks(comp.Callbacks)
	return &out
}

func (c *converter) securityScheme(ref *openapi3.SecuritySchemeRef) *openapi3.SecuritySchemeRef {
	if ref == nil {
		return nil
	}
	out := *ref
	if ref.Value != nil {
		val := *ref.Value
		out.Value = &val
	}
	return &out
}

func (c *converter) example(ref *openapi3.ExampleRef) *openapi3.ExampleRef {
	if ref == nil {
		return nil
	}
	out := *ref
	if ref.Value != nil {
		val := *ref.Value
		out.Value = &val
	}
	return &out
}

func (c *converter) link(ref *openapi3.LinkRef) *openapi3.LinkRef {
	if ref == nil {
		return nil
	}
	out := *ref
	if ref.Value != nil {
		val := *ref.Value
		out.Value = &val
	}
	return &out
}

func (c *converter) callback(ref *openapi3.CallbackRef) *openapi3.CallbackRef {
	if ref == nil {
		return nil
	}
	out := *ref
	if ref.Value == nil {
		return &out
	}
	if prev, ok := c.seenCB[ref.Value]; ok {
		out.Value = prev
		return &out
	}
	cb := openapi3.NewCallbackWithCapacity(ref.Value.Len())
	c.seenCB[ref.Value] = cb
	for k, item := range ref.Value.Map() {
		cb.Set(k, c.pathItem(item))
	}
	out.Value = cb
	return &out
}

func (c *converter) schemaMap(schemas openapi3.Schemas) openapi3.Schemas {
	if schemas == nil {
		return nil
	}
	out := make(openapi3.Schemas, len(schemas))
	for k, v := range schemas {
		out[k] = c.schemaRef(v)
	}
	return out
}

func (c *converter) schemaRefs(refs openapi3.SchemaRefs) openapi3.SchemaRefs {
	if refs == nil {
		return nil
	}
	out := make(openapi3.SchemaRefs, len(refs))
	for i, r := range refs {
		out[i] = c.schemaRef(r)
	}
	return out
}

func (c *converter) schemaRef(ref *openapi3.SchemaRef) *openapi3.SchemaRef {
	if ref == nil {
		return nil
	}
	if ref.Ref != "" {
		nullable := ref.Value != nil && ref.Value.Nullable
		if c.to31 && nullable {
			return &openapi3.SchemaRef{Value: wrapAnyOfNull(&openapi3.SchemaRef{Ref: ref.Ref})}
		}
		out := &openapi3.SchemaRef{Ref: ref.Ref, Extensions: ref.Extensions}
		if nullable {
			out.Value = &openapi3.Schema{Nullable: true}
		}
		return out
	}
	out := *ref
	if ref.Value != nil {
		out.Value = c.schema(ref.Value)
	}
	if !c.to31 {
		if unwrapped, ok := unwrapNullAnyOfRef(out.Value); ok {
			return unwrapped
		}
	}
	return &out
}

func (c *converter) schema(s *openapi3.Schema) *openapi3.Schema {
	if s == nil {
		return nil
	}
	if cp, ok := c.seen[s]; ok {
		return cp
	}
	cp := *s
	c.seen[s] = &cp
	cp.Items = c.schemaRef(s.Items)
	cp.Not = c.schemaRef(s.Not)
	cp.PropertyNames = c.schemaRef(s.PropertyNames)
	cp.Contains = c.schemaRef(s.Contains)
	cp.If = c.schemaRef(s.If)
	cp.Then = c.schemaRef(s.Then)
	cp.Else = c.schemaRef(s.Else)
	cp.ContentSchema = c.schemaRef(s.ContentSchema)
	if s.AdditionalProperties.Schema != nil {
		cp.AdditionalProperties.Schema = c.schemaRef(s.AdditionalProperties.Schema)
	}
	if s.UnevaluatedItems.Schema != nil {
		cp.UnevaluatedItems.Schema = c.schemaRef(s.UnevaluatedItems.Schema)
	}
	if s.UnevaluatedProperties.Schema != nil {
		cp.UnevaluatedProperties.Schema = c.schemaRef(s.UnevaluatedProperties.Schema)
	}
	cp.AllOf = c.schemaRefs(s.AllOf)
	cp.AnyOf = c.schemaRefs(s.AnyOf)
	cp.OneOf = c.schemaRefs(s.OneOf)
	cp.PrefixItems = c.schemaRefs(s.PrefixItems)
	if s.Properties != nil {
		cp.Properties = c.schemaMap(s.Properties)
	}
	if s.PatternProperties != nil {
		cp.PatternProperties = c.schemaMap(s.PatternProperties)
	}
	if s.DependentSchemas != nil {
		cp.DependentSchemas = c.schemaMap(s.DependentSchemas)
	}
	if s.Defs != nil {
		cp.Defs = c.schemaMap(s.Defs)
	}

	if c.to31 {
		convertExclusiveTo31(&cp)
		applied := applyNullable31(&cp)
		if applied != &cp {
			c.seen[s] = applied
			return applied
		}
		return &cp
	}
	convertExclusiveTo30(&cp)
	applied := applyNullable30(&cp)
	if applied != &cp {
		c.seen[s] = applied
		return applied
	}
	return &cp
}

func applyNullable31(s *openapi3.Schema) *openapi3.Schema {
	if s == nil {
		return nil
	}
	if !s.Nullable {
		return s
	}
	s.Nullable = false

	if isRefOnlyAllOf(s) {
		inner := s.AllOf[0]
		return wrapAnyOfNull(&openapi3.SchemaRef{Ref: inner.Ref})
	}

	typed := s.Type != nil && len(*s.Type) > 0
	// A typed schema whose only combinator is not must keep not on the same
	// schema as the type union so the negation still applies to null.
	// Untyped schemas with not stay unwrapped for the same reason.
	onlyNot := s.Not != nil && len(s.AllOf) == 0 && len(s.AnyOf) == 0 && len(s.OneOf) == 0
	if onlyNot && !typed {
		return s
	}
	if !onlyNot && (hasCombinators(s) || !typed) {
		inner := *s
		return wrapAnyOfNull(&openapi3.SchemaRef{Value: &inner})
	}
	if len(*s.Type) == 1 {
		t := (*s.Type)[0]
		if t != openapi3.TypeNull {
			s.Type = &openapi3.Types{t, openapi3.TypeNull}
		}
		return s
	}
	if !s.Type.IncludesNull() {
		next := append(append([]string{}, (*s.Type)...), openapi3.TypeNull)
		s.Type = (*openapi3.Types)(&next)
	}
	return s
}

func applyNullable30(s *openapi3.Schema) *openapi3.Schema {
	if s == nil {
		return nil
	}
	if unwrapped, ok := unwrapNullAnyOfSchema(s); ok {
		s = unwrapped
	}
	return convertTypesTo30(s)
}

// convertTypesTo30 rewrites 3.1 type arrays into valid OpenAPI 3.0 forms.
// A single non-null type (optionally with null) stays a scalar type + nullable.
// Multiple non-null types become anyOf of scalar-typed schemas; null in the
// union sets nullable on each typed branch. type: "null" becomes enum: [null].
func convertTypesTo30(s *openapi3.Schema) *openapi3.Schema {
	if s == nil || s.Type == nil || len(*s.Type) == 0 {
		return s
	}
	rest := typesWithoutNull(*s.Type)
	hadNull := s.Type.IncludesNull()
	if len(rest) == 0 {
		return representNullType30(s)
	}
	if hadNull {
		s.Nullable = true
	}
	if len(rest) == 1 {
		s.Type = &openapi3.Types{rest[0]}
		if rest[0] == openapi3.TypeArray && s.Items == nil {
			s.Items = emptySchemaRef()
		}
		return s
	}
	intersectTypeUnion30(s, scalarTypeAnyOf(rest, hadNull, s))
	s.Type = nil
	return s
}

// intersectTypeUnion30 keeps a multi-type array as anyOf of scalar types.
// When the schema already has combinators, the type union is ANDed with them
// via allOf so neither constraint is dropped.
func intersectTypeUnion30(s *openapi3.Schema, typeUnion openapi3.SchemaRefs) {
	if len(s.AnyOf) == 0 && len(s.OneOf) == 0 && len(s.AllOf) == 0 {
		s.AnyOf = typeUnion
		return
	}
	parts := openapi3.SchemaRefs{
		{Value: &openapi3.Schema{AnyOf: typeUnion}},
	}
	if len(s.AnyOf) > 0 {
		parts = append(parts, &openapi3.SchemaRef{Value: &openapi3.Schema{AnyOf: s.AnyOf}})
		s.AnyOf = nil
	}
	if len(s.OneOf) > 0 {
		parts = append(parts, &openapi3.SchemaRef{Value: &openapi3.Schema{OneOf: s.OneOf}})
		s.OneOf = nil
	}
	s.AllOf = append(parts, s.AllOf...)
}

func representNullType30(s *openapi3.Schema) *openapi3.Schema {
	s.Type = nil
	if len(s.Enum) == 0 {
		s.Nullable = true
		s.Enum = []any{nil}
		return s
	}
	if enumContainsNil(s.Enum) {
		s.Nullable = true
		s.Enum = []any{nil}
		return s
	}
	// type: null AND an enum that does not include null is unsatisfiable.
	// not: {} is empty to kin-openapi (and {} rejects null in OAS 3.0), so
	// not of a tautology that includes null is used instead.
	s.Nullable = false
	s.Enum = nil
	s.Not = &openapi3.SchemaRef{Value: &openapi3.Schema{Nullable: true}}
	return s
}

func scalarTypeAnyOf(types []string, nullable bool, parent *openapi3.Schema) openapi3.SchemaRefs {
	out := make(openapi3.SchemaRefs, 0, len(types))
	for _, t := range types {
		branch := &openapi3.Schema{
			Type:     &openapi3.Types{t},
			Nullable: nullable,
		}
		if t == openapi3.TypeArray {
			if parent != nil && parent.Items != nil {
				branch.Items = parent.Items
				parent.Items = nil
			} else {
				branch.Items = emptySchemaRef()
			}
		}
		out = append(out, &openapi3.SchemaRef{Value: branch})
	}
	return out
}

func emptySchemaRef() *openapi3.SchemaRef {
	return &openapi3.SchemaRef{Value: &openapi3.Schema{}}
}

func unwrapNullAnyOfRef(s *openapi3.Schema) (*openapi3.SchemaRef, bool) {
	if s == nil || len(s.AnyOf) < 2 {
		return nil, false
	}
	var rest openapi3.SchemaRefs
	foundNull := false
	for _, r := range s.AnyOf {
		if isNullSchemaRef(r) {
			foundNull = true
			continue
		}
		rest = append(rest, r)
	}
	if !foundNull || len(rest) != 1 {
		return nil, false
	}
	other := rest[0]
	if other == nil {
		return nil, false
	}
	if other.Ref != "" {
		allowNull := !outerRejectsNull(s)
		if schemaHasSiblings(s) {
			return &openapi3.SchemaRef{Value: wrapUnwrappedAnyOf30(&openapi3.SchemaRef{Ref: other.Ref}, s, allowNull)}, true
		}
		if !allowNull {
			return &openapi3.SchemaRef{Ref: other.Ref}, true
		}
		// A bare $ref cannot carry nullable in OpenAPI 3.0.3 YAML ($ref
		// admits no sibling keywords), so keep an explicit null alternative.
		return &openapi3.SchemaRef{Value: wrapUnwrappedAnyOf30(&openapi3.SchemaRef{Ref: other.Ref}, s, true)}, true
	}
	return nil, false
}

func unwrapNullAnyOfSchema(s *openapi3.Schema) (*openapi3.Schema, bool) {
	if s == nil || len(s.AnyOf) < 2 {
		return nil, false
	}
	var rest openapi3.SchemaRefs
	foundNull := false
	for _, r := range s.AnyOf {
		if isNullSchemaRef(r) {
			foundNull = true
			continue
		}
		rest = append(rest, r)
	}
	if !foundNull {
		return nil, false
	}
	if len(rest) == 0 {
		out := *s
		out.AnyOf = nil
		if outerRejectsNull(s) {
			return &out, true
		}
		return representNullType30(&out), true
	}
	if len(rest) == 1 && rest[0] != nil && rest[0].Ref != "" {
		return nil, false
	}
	if len(rest) == 1 && rest[0] != nil && rest[0].Ref == "" && rest[0].Value != nil {
		inner := *rest[0].Value
		return mergeUnwrappedSchema(&inner, s), true
	}
	if len(rest) > 0 {
		out := *s
		if outerRejectsNull(s) {
			out.AnyOf = rest
			return &out, true
		}
		out.AnyOf = nullableAnyOfBranches(rest)
		out.Nullable = true
		return &out, true
	}
	return nil, false
}

// nullableAnyOfBranches sets nullable on each non-ref alternative and always
// adds a null-accepting enum alternative. OpenAPI 3.0 nullable does not
// override enum (or $ref / combinators), so a dedicated null branch is
// required for the union to keep accepting null.
func nullableAnyOfBranches(rest openapi3.SchemaRefs) openapi3.SchemaRefs {
	out := make(openapi3.SchemaRefs, 0, len(rest)+1)
	for _, r := range rest {
		if r == nil {
			continue
		}
		if r.Ref != "" {
			out = append(out, r)
			continue
		}
		if r.Value != nil {
			v := *r.Value
			v.Nullable = true
			out = append(out, &openapi3.SchemaRef{Value: &v})
			continue
		}
		out = append(out, r)
	}
	out = append(out, nullEnumRef30())
	return out
}

func nullEnumRef30() *openapi3.SchemaRef {
	return &openapi3.SchemaRef{
		Value: &openapi3.Schema{
			Enum:     []any{nil},
			Nullable: true,
		},
	}
}

func wrapAnyOfNull(inner *openapi3.SchemaRef) *openapi3.Schema {
	return &openapi3.Schema{
		AnyOf: openapi3.SchemaRefs{
			inner,
			nullTypeRef(),
		},
	}
}

func nullTypeRef() *openapi3.SchemaRef {
	return &openapi3.SchemaRef{
		Value: &openapi3.Schema{Type: &openapi3.Types{openapi3.TypeNull}},
	}
}

func isNullSchemaRef(ref *openapi3.SchemaRef) bool {
	if ref == nil || ref.Ref != "" || ref.Value == nil {
		return false
	}
	s := ref.Value
	if hasCombinators(s) || s.Items != nil || len(s.Properties) > 0 {
		return false
	}
	if s.Type != nil && s.Type.Is(openapi3.TypeNull) {
		return true
	}
	return isNullEnumSchema(s)
}

func isNullEnumSchema(s *openapi3.Schema) bool {
	if s == nil {
		return false
	}
	if s.Type != nil && len(*s.Type) > 0 {
		return false
	}
	return len(s.Enum) == 1 && s.Enum[0] == nil
}

func enumContainsNil(enum []any) bool {
	for _, v := range enum {
		if v == nil {
			return true
		}
	}
	return false
}

// schemaHasSiblings reports whether s carries keywords other than AnyOf/Nullable
// (the nullable-wrapper combinator and its flag).
func schemaHasSiblings(s *openapi3.Schema) bool {
	if s == nil {
		return false
	}
	if s.Title != "" || s.Description != "" || s.Format != "" || s.Pattern != "" {
		return true
	}
	if s.Type != nil && len(*s.Type) > 0 {
		return true
	}
	if len(s.Required) > 0 || len(s.Properties) > 0 || len(s.Enum) > 0 {
		return true
	}
	if s.Items != nil || s.Min != nil || s.Max != nil || s.Default != nil || s.Example != nil {
		return true
	}
	if s.AdditionalProperties.Schema != nil || s.AdditionalProperties.Has != nil {
		return true
	}
	if len(s.AllOf) > 0 || len(s.OneOf) > 0 || s.Not != nil {
		return true
	}
	if s.MinLength > 0 || s.MaxLength != nil || s.MinItems > 0 || s.MaxItems != nil {
		return true
	}
	if s.MinProps > 0 || s.MaxProps != nil || s.MultipleOf != nil {
		return true
	}
	if s.UniqueItems || s.Deprecated || s.ReadOnly || s.WriteOnly {
		return true
	}
	if s.ExclusiveMin.IsSet() || s.ExclusiveMax.IsSet() {
		return true
	}
	return false
}

// mergeUnwrappedSchema applies outer (nullable-wrapper) keywords onto inner
// (the non-null anyOf branch). Additive keywords are unioned. If a constraint
// would be dropped, both sides are kept via a nullable anyOf fallback.
func mergeUnwrappedSchema(inner, outer *openapi3.Schema) *openapi3.Schema {
	if inner == nil {
		inner = &openapi3.Schema{}
	}
	if outer == nil {
		return nullableMergedSchema(inner)
	}
	allowNull := !outerRejectsNull(outer)
	if unwrapConstraintsConflict(inner, outer) {
		innerCopy := *inner
		return wrapUnwrappedAnyOf30(&openapi3.SchemaRef{Value: &innerCopy}, outer, allowNull)
	}
	fillSchemaIfUnset(inner, outer)
	var merged *openapi3.Schema
	if !allowNull {
		merged = inner
	} else {
		merged = nullableMergedSchema(inner)
	}
	return applyOuterCombinators30(merged, outer)
}

// nullableMergedSchema marks a typed schema nullable. OpenAPI 3.0.3 nullable
// only widens a local type; it does not override combinators, $ref, or enum.
// Combinators and enums that omit null keep an explicit null-enum anyOf.
func nullableMergedSchema(s *openapi3.Schema) *openapi3.Schema {
	if s == nil {
		return wrapNullableAnyOf30(emptySchemaRef(), nil)
	}
	if hasCombinators(s) || (len(s.Enum) > 0 && !enumContainsNil(s.Enum)) {
		// Convert inherited 3.1 type arrays before nesting; convertTypesTo30
		// on the untyped wrapper would miss them and the writer would emit
		// an array-valued type, which OpenAPI 3.0.3 does not allow.
		convertTypesTo30(s)
		return wrapNullableAnyOf30(&openapi3.SchemaRef{Value: s}, nil)
	}
	s.Nullable = true
	return s
}

// applyOuterCombinators30 keeps outer allOf/oneOf/not outside a nullable union
// so those constraints apply to every alternative, including null.
func applyOuterCombinators30(inner, outer *openapi3.Schema) *openapi3.Schema {
	if inner == nil || outer == nil {
		return inner
	}
	if len(outer.AllOf) == 0 && len(outer.OneOf) == 0 && outer.Not == nil {
		return inner
	}
	out := &openapi3.Schema{
		OneOf: outer.OneOf,
		Not:   outer.Not,
	}
	out.AllOf = append(append(openapi3.SchemaRefs{}, outer.AllOf...), &openapi3.SchemaRef{Value: inner})
	return out
}

func wrapNullableAnyOf30(inner *openapi3.SchemaRef, outer *openapi3.Schema) *openapi3.Schema {
	return wrapUnwrappedAnyOf30(inner, outer, true)
}

// wrapUnwrappedAnyOf30 intersects inner with outer keywords. When allowNull is
// true the result is a 3.0.3-valid nullable union; outer allOf/oneOf/not stay
// on the wrapper so they apply to every alternative:
//
//	allOf/oneOf/not: <outer combinators>
//	anyOf:
//	  - {outer keywords, allOf: [inner]}  // or inner if outer has no other keywords
//	  - {enum: [null], nullable: true}
//
// When allowNull is false the unreachable null alternative is dropped and the
// non-null intersection is returned directly. A bare $ref cannot sit beside
// sibling keywords; inner stays inside allOf when outer still has keywords
// after AnyOf/Nullable are stripped.
func wrapUnwrappedAnyOf30(inner *openapi3.SchemaRef, outer *openapi3.Schema, allowNull bool) *openapi3.Schema {
	if inner == nil {
		inner = emptySchemaRef()
	}
	if outer == nil || !schemaHasSiblings(outer) {
		if !allowNull {
			if inner.Ref == "" && inner.Value != nil {
				return inner.Value
			}
			return &openapi3.Schema{AllOf: openapi3.SchemaRefs{inner}}
		}
		return &openapi3.Schema{
			AnyOf: openapi3.SchemaRefs{inner, nullEnumRef30()},
		}
	}
	nonNull := *outer
	nonNull.AnyOf = nil
	nonNull.Nullable = false
	outerAllOf := nonNull.AllOf
	outerOneOf := nonNull.OneOf
	outerNot := nonNull.Not
	if allowNull {
		// Outer combinators must stay outside the nullable union so they
		// still constrain the null alternative.
		nonNull.AllOf = nil
		nonNull.OneOf = nil
		nonNull.Not = nil
	}
	nonNull.AllOf = append(openapi3.SchemaRefs{inner}, nonNull.AllOf...)
	if !allowNull && nonNull.Type != nil {
		nonNullTypes := typesWithoutNull(*nonNull.Type)
		if len(nonNullTypes) > 0 {
			nonNull.Type = (*openapi3.Types)(&nonNullTypes)
		}
		// If the outer type was only "null", stripping would leave an empty
		// type array and the writer would omit the constraint. Keep type
		// ["null"] so convertTypesTo30 can represent the unsatisfiable
		// intersection (see representNullType30).
	}
	// convertTypesTo30 on the parent does not walk this new branch, so
	// normalize any copied 3.1 type array before nesting it.
	convertTypesTo30(&nonNull)
	if !allowNull {
		return &nonNull
	}
	return &openapi3.Schema{
		AllOf: outerAllOf,
		OneOf: outerOneOf,
		Not:   outerNot,
		AnyOf: openapi3.SchemaRefs{
			{Value: &nonNull},
			nullEnumRef30(),
		},
	}
}

// outerRejectsNull reports whether s itself forbids null, so a nested
// {type: "null"} anyOf branch is unreachable. A typed schema that does not
// include null (and is not nullable) rejects null; an enum that does not
// list null does too.
func outerRejectsNull(s *openapi3.Schema) bool {
	if s == nil || s.Nullable {
		return false
	}
	if s.Type != nil && len(*s.Type) > 0 && !s.Type.IncludesNull() {
		return true
	}
	if len(s.Enum) > 0 && !enumContainsNil(s.Enum) {
		return true
	}
	return false
}

// unwrapConstraintsConflict reports whether inner and outer both set the same
// non-additive constraint in incompatible ways. Required lists and disjoint
// properties are merged instead of treated as conflicts, except when
// additionalProperties is set on one side and the other declares a property
// that side does not already declare (merging would weaken additionalProperties).
func unwrapConstraintsConflict(inner, outer *openapi3.Schema) bool {
	if inner == nil || outer == nil {
		return false
	}
	if propertiesConflict(inner.Properties, outer.Properties) {
		return true
	}
	if additionalPropertiesWeakensMerge(inner, outer) {
		return true
	}
	if typesConflict(inner.Type, outer.Type) {
		return true
	}
	if bothNonEmptyDiffer(inner.Format, outer.Format) || bothNonEmptyDiffer(inner.Pattern, outer.Pattern) {
		return true
	}
	if floatPtrsConflict(inner.Min, outer.Min) || floatPtrsConflict(inner.Max, outer.Max) {
		return true
	}
	if exclusiveConflict(inner.ExclusiveMin, outer.ExclusiveMin) || exclusiveConflict(inner.ExclusiveMax, outer.ExclusiveMax) {
		return true
	}
	if len(inner.Enum) > 0 && len(outer.Enum) > 0 && !enumsEqual(inner.Enum, outer.Enum) {
		return true
	}
	if inner.Items != nil && outer.Items != nil && !schemaRefEqual(inner.Items, outer.Items) {
		return true
	}
	if additionalPropsConflict(inner.AdditionalProperties, outer.AdditionalProperties) {
		return true
	}
	if len(inner.AllOf) > 0 && len(outer.AllOf) > 0 {
		return true
	}
	if len(inner.OneOf) > 0 && len(outer.OneOf) > 0 {
		return true
	}
	if inner.Not != nil && outer.Not != nil {
		return true
	}
	if inner.MinLength > 0 && outer.MinLength > 0 && inner.MinLength != outer.MinLength {
		return true
	}
	if uint64PtrsConflict(inner.MaxLength, outer.MaxLength) {
		return true
	}
	if inner.MinItems > 0 && outer.MinItems > 0 && inner.MinItems != outer.MinItems {
		return true
	}
	if uint64PtrsConflict(inner.MaxItems, outer.MaxItems) {
		return true
	}
	if inner.MinProps > 0 && outer.MinProps > 0 && inner.MinProps != outer.MinProps {
		return true
	}
	if uint64PtrsConflict(inner.MaxProps, outer.MaxProps) {
		return true
	}
	if floatPtrsConflict(inner.MultipleOf, outer.MultipleOf) {
		return true
	}
	return false
}

func propertiesConflict(a, b openapi3.Schemas) bool {
	if len(a) == 0 || len(b) == 0 {
		return false
	}
	for k, av := range a {
		bv, ok := b[k]
		if !ok {
			continue
		}
		if !schemaRefEqual(av, bv) {
			return true
		}
	}
	return false
}

func typesConflict(a, b *openapi3.Types) bool {
	if a == nil || len(*a) == 0 || b == nil || len(*b) == 0 {
		return false
	}
	if len(*a) != len(*b) {
		return true
	}
	for i := range *a {
		if (*a)[i] != (*b)[i] {
			return true
		}
	}
	return false
}

func bothNonEmptyDiffer(a, b string) bool {
	return a != "" && b != "" && a != b
}

func floatPtrsConflict(a, b *float64) bool {
	if a == nil || b == nil {
		return false
	}
	return *a != *b
}

func uint64PtrsConflict(a, b *uint64) bool {
	if a == nil || b == nil {
		return false
	}
	return *a != *b
}

func exclusiveConflict(a, b openapi3.ExclusiveBound) bool {
	if !a.IsSet() || !b.IsSet() {
		return false
	}
	if a.Bool != nil && b.Bool != nil && a.Value == nil && b.Value == nil {
		return *a.Bool != *b.Bool
	}
	if a.Value != nil && b.Value != nil && a.Bool == nil && b.Bool == nil {
		return *a.Value != *b.Value
	}
	return true
}

func enumsEqual(a, b []any) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !reflect.DeepEqual(a[i], b[i]) {
			return false
		}
	}
	return true
}

func schemaRefEqual(a, b *openapi3.SchemaRef) bool {
	if a == b {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	if a.Ref != "" || b.Ref != "" {
		return a.Ref == b.Ref
	}
	return a.Value == b.Value
}

func additionalPropertiesSet(ap openapi3.AdditionalProperties) bool {
	return ap.Schema != nil || ap.Has != nil
}

func hasPropertyMissingFrom(src, declared openapi3.Schemas) bool {
	for k := range src {
		if _, ok := declared[k]; !ok {
			return true
		}
	}
	return false
}

func additionalPropertiesWeakensMerge(inner, outer *openapi3.Schema) bool {
	if additionalPropertiesSet(inner.AdditionalProperties) && hasPropertyMissingFrom(outer.Properties, inner.Properties) {
		return true
	}
	if additionalPropertiesSet(outer.AdditionalProperties) && hasPropertyMissingFrom(inner.Properties, outer.Properties) {
		return true
	}
	return false
}

func additionalPropsConflict(a, b openapi3.AdditionalProperties) bool {
	aSet := additionalPropertiesSet(a)
	bSet := additionalPropertiesSet(b)
	if !aSet || !bSet {
		return false
	}
	if (a.Has == nil) != (b.Has == nil) {
		return true
	}
	if a.Has != nil && *a.Has != *b.Has {
		return true
	}
	return !schemaRefEqual(a.Schema, b.Schema)
}

func unionRequired(inner, outer []string) []string {
	if len(inner) == 0 && len(outer) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(inner)+len(outer))
	out := make([]string, 0, len(inner)+len(outer))
	for _, r := range inner {
		if _, ok := seen[r]; ok {
			continue
		}
		seen[r] = struct{}{}
		out = append(out, r)
	}
	for _, r := range outer {
		if _, ok := seen[r]; ok {
			continue
		}
		seen[r] = struct{}{}
		out = append(out, r)
	}
	return out
}

func unionProperties(inner, outer openapi3.Schemas) openapi3.Schemas {
	out := make(openapi3.Schemas, len(inner)+len(outer))
	for k, v := range inner {
		out[k] = v
	}
	for k, v := range outer {
		if _, ok := out[k]; ok {
			continue
		}
		out[k] = v
	}
	return out
}

// fillSchemaIfUnset copies keywords from src onto dst when dst does not already
// set them. AnyOf is not copied (the nullable wrapper's AnyOf must not leak).
// allOf/oneOf/not are left on src so applyOuterCombinators30 can keep them
// outside the nullable union. Required lists and properties maps are unioned
// so outer constraints are kept.
func fillSchemaIfUnset(dst, src *openapi3.Schema) {
	if dst == nil || src == nil {
		return
	}
	if (dst.Type == nil || len(*dst.Type) == 0) && src.Type != nil && len(*src.Type) > 0 {
		dst.Type = src.Type
	}
	if dst.Title == "" {
		dst.Title = src.Title
	}
	if dst.Description == "" {
		dst.Description = src.Description
	}
	if dst.Format == "" {
		dst.Format = src.Format
	}
	if dst.Pattern == "" {
		dst.Pattern = src.Pattern
	}
	if dst.Min == nil {
		dst.Min = src.Min
	}
	if !dst.ExclusiveMin.IsSet() {
		dst.ExclusiveMin = src.ExclusiveMin
	}
	if dst.Max == nil {
		dst.Max = src.Max
	}
	if !dst.ExclusiveMax.IsSet() {
		dst.ExclusiveMax = src.ExclusiveMax
	}
	if dst.Default == nil {
		dst.Default = src.Default
	}
	if dst.Example == nil {
		dst.Example = src.Example
	}
	if len(dst.Enum) == 0 {
		dst.Enum = src.Enum
	}
	if dst.Items == nil {
		dst.Items = src.Items
	}
	if len(dst.Properties) == 0 {
		dst.Properties = src.Properties
	} else if len(src.Properties) > 0 {
		dst.Properties = unionProperties(dst.Properties, src.Properties)
	}
	dst.Required = unionRequired(dst.Required, src.Required)
	if dst.AdditionalProperties.Schema == nil && dst.AdditionalProperties.Has == nil {
		if src.AdditionalProperties.Schema != nil || src.AdditionalProperties.Has != nil {
			dst.AdditionalProperties = src.AdditionalProperties
		}
	}
	// allOf/oneOf/not stay on the outer schema so applyOuterCombinators30
	// can keep them outside the nullable union.
	if dst.MinLength == 0 {
		dst.MinLength = src.MinLength
	}
	if dst.MaxLength == nil {
		dst.MaxLength = src.MaxLength
	}
	if dst.MinItems == 0 {
		dst.MinItems = src.MinItems
	}
	if dst.MaxItems == nil {
		dst.MaxItems = src.MaxItems
	}
	if dst.MinProps == 0 {
		dst.MinProps = src.MinProps
	}
	if dst.MaxProps == nil {
		dst.MaxProps = src.MaxProps
	}
	if dst.MultipleOf == nil {
		dst.MultipleOf = src.MultipleOf
	}
	if !dst.UniqueItems {
		dst.UniqueItems = src.UniqueItems
	}
	if !dst.Deprecated {
		dst.Deprecated = src.Deprecated
	}
	if !dst.ReadOnly {
		dst.ReadOnly = src.ReadOnly
	}
	if !dst.WriteOnly {
		dst.WriteOnly = src.WriteOnly
	}
}

func hasCombinators(s *openapi3.Schema) bool {
	return s != nil && (len(s.AllOf) > 0 || len(s.AnyOf) > 0 || len(s.OneOf) > 0 || s.Not != nil)
}

func isRefOnlyAllOf(s *openapi3.Schema) bool {
	if s == nil || len(s.AllOf) != 1 || s.AllOf[0] == nil || s.AllOf[0].Ref == "" {
		return false
	}
	if s.Type != nil || s.Items != nil || len(s.Properties) > 0 || len(s.AnyOf) > 0 || len(s.OneOf) > 0 {
		return false
	}
	return true
}

func typesWithoutNull(types openapi3.Types) []string {
	out := make([]string, 0, len(types))
	for _, t := range types {
		if t != openapi3.TypeNull {
			out = append(out, t)
		}
	}
	return out
}

func convertExclusiveTo31(s *openapi3.Schema) {
	if s == nil {
		return
	}
	s.ExclusiveMin = boolExclusiveToNumeric(s.ExclusiveMin, &s.Min)
	s.ExclusiveMax = boolExclusiveToNumeric(s.ExclusiveMax, &s.Max)
}

func convertExclusiveTo30(s *openapi3.Schema) {
	if s == nil {
		return
	}
	s.ExclusiveMin = numericExclusiveToBool(s.ExclusiveMin, &s.Min, true)
	s.ExclusiveMax = numericExclusiveToBool(s.ExclusiveMax, &s.Max, false)
}

func boolExclusiveToNumeric(eb openapi3.ExclusiveBound, bound **float64) openapi3.ExclusiveBound {
	if eb.Value != nil {
		return openapi3.ExclusiveBound{Value: floatPtr(*eb.Value)}
	}
	if eb.Bool == nil {
		return openapi3.ExclusiveBound{}
	}
	if *eb.Bool && bound != nil && *bound != nil {
		v := **bound
		*bound = nil
		return openapi3.ExclusiveBound{Value: floatPtr(v)}
	}
	return openapi3.ExclusiveBound{}
}

// numericExclusiveToBool converts a 3.1 numeric exclusive bound to 3.0
// minimum/maximum + exclusive boolean. lower is true for exclusiveMinimum
// (larger value is stricter; a tie prefers exclusive) and false for
// exclusiveMaximum (smaller value is stricter; a tie prefers exclusive).
// When the inclusive bound is kept, the exclusive boolean is omitted.
func numericExclusiveToBool(eb openapi3.ExclusiveBound, bound **float64, lower bool) openapi3.ExclusiveBound {
	if eb.Value == nil {
		if eb.Bool != nil {
			v := *eb.Bool
			return openapi3.ExclusiveBound{Bool: &v}
		}
		return openapi3.ExclusiveBound{}
	}
	v := *eb.Value
	t := true
	exclusive := openapi3.ExclusiveBound{Bool: &t}
	if bound == nil {
		return exclusive
	}
	if *bound == nil {
		*bound = floatPtr(v)
		return exclusive
	}
	inclusive := **bound
	exclusiveWins := v == inclusive
	if lower {
		exclusiveWins = exclusiveWins || v > inclusive
	} else {
		exclusiveWins = exclusiveWins || v < inclusive
	}
	if exclusiveWins {
		*bound = floatPtr(v)
		return exclusive
	}
	return openapi3.ExclusiveBound{}
}

func floatPtr(v float64) *float64 {
	return &v
}
