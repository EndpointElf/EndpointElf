package openapi

import (
	"github.com/getkin/kin-openapi/openapi3"
)

// convertDocument returns a copy of doc rewritten for targetVersion.
// Shared schema objects from a merged base are cloned so the original is not mutated.
func convertDocument(doc *openapi3.T, targetVersion string) *openapi3.T {
	if doc == nil {
		return nil
	}
	c := &converter{
		to31: targetVersion == Version311,
		seen: make(map[*openapi3.Schema]*openapi3.Schema),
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
	return &out
}

type converter struct {
	to31 bool
	seen map[*openapi3.Schema]*openapi3.Schema
}

func (c *converter) paths(paths *openapi3.Paths) *openapi3.Paths {
	if paths == nil {
		return nil
	}
	out := openapi3.NewPaths()
	for _, k := range paths.Keys() {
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
	return &out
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

	if hasCombinators(s) || s.Type == nil || len(*s.Type) == 0 {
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
		unwrapped.Nullable = true
		return unwrapped
	}
	if s.Type != nil && s.Type.IncludesNull() {
		rest := typesWithoutNull(*s.Type)
		if len(rest) == 0 {
			return s
		}
		s.Nullable = true
		if len(rest) == 1 {
			s.Type = &openapi3.Types{rest[0]}
		} else {
			s.Type = (*openapi3.Types)(&rest)
		}
	}
	return s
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
		return &openapi3.SchemaRef{
			Ref:   other.Ref,
			Value: &openapi3.Schema{Nullable: true},
		}, true
	}
	if other.Value != nil {
		val := *other.Value
		val.Nullable = true
		return &openapi3.SchemaRef{Value: &val}, true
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
	if len(rest) == 1 && rest[0] != nil && rest[0].Ref != "" {
		return nil, false
	}
	if len(rest) == 1 && rest[0] != nil && rest[0].Ref == "" && rest[0].Value != nil {
		out := *rest[0].Value
		out.Nullable = true
		return &out, true
	}
	if foundNull && len(rest) > 0 {
		out := *s
		out.AnyOf = rest
		out.Nullable = true
		return &out, true
	}
	return nil, false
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
	if s.Type == nil || !s.Type.Is(openapi3.TypeNull) {
		return false
	}
	return !hasCombinators(s) && s.Items == nil && len(s.Properties) == 0
}

func hasCombinators(s *openapi3.Schema) bool {
	return s != nil && (len(s.AllOf) > 0 || len(s.AnyOf) > 0 || len(s.OneOf) > 0)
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
	s.ExclusiveMin = numericExclusiveToBool(s.ExclusiveMin, &s.Min)
	s.ExclusiveMax = numericExclusiveToBool(s.ExclusiveMax, &s.Max)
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

func numericExclusiveToBool(eb openapi3.ExclusiveBound, bound **float64) openapi3.ExclusiveBound {
	if eb.Value == nil {
		if eb.Bool != nil {
			v := *eb.Bool
			return openapi3.ExclusiveBound{Bool: &v}
		}
		return openapi3.ExclusiveBound{}
	}
	v := *eb.Value
	if bound != nil {
		*bound = floatPtr(v)
	}
	t := true
	return openapi3.ExclusiveBound{Bool: &t}
}

func floatPtr(v float64) *float64 {
	return &v
}
