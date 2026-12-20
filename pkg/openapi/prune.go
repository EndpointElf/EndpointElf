package openapi

import (
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
)

const componentsSchemasPrefix = "#/components/schemas/"

// pruneUnusedSchemas drops component schemas that are not transitively
// referenced by the document's emitted operations. Nested $ref values inside
// remaining component schemas (properties, items, additionalProperties,
// allOf/oneOf/anyOf, not) are followed so the result stays valid.
//
// Reachable #/components/schemas/... refs also get their Value bound so
// doc.Validate can resolve them.
func pruneUnusedSchemas(doc *openapi3.T) {
	if doc == nil || doc.Components == nil || len(doc.Components.Schemas) == 0 {
		return
	}
	p := schemaPruner{
		schemas: doc.Components.Schemas,
		used:    make(map[string]struct{}),
		seen:    make(map[*openapi3.Schema]struct{}),
	}
	p.walkPaths(doc.Paths)
	keep := make(openapi3.Schemas, len(p.used))
	for name := range p.used {
		if sr, ok := p.schemas[name]; ok {
			keep[name] = sr
		}
	}
	doc.Components.Schemas = keep
}

type schemaPruner struct {
	schemas openapi3.Schemas
	used    map[string]struct{}
	seen    map[*openapi3.Schema]struct{}
}

func (p *schemaPruner) walkPaths(paths *openapi3.Paths) {
	if paths == nil {
		return
	}
	for _, item := range paths.Map() {
		p.walkPathItem(item)
	}
}

func (p *schemaPruner) walkPathItem(item *openapi3.PathItem) {
	if item == nil {
		return
	}
	for _, param := range item.Parameters {
		p.walkParameter(param)
	}
	for _, op := range item.Operations() {
		p.walkOperation(op)
	}
}

func (p *schemaPruner) walkOperation(op *openapi3.Operation) {
	if op == nil {
		return
	}
	for _, param := range op.Parameters {
		p.walkParameter(param)
	}
	p.walkRequestBody(op.RequestBody)
	if op.Responses != nil {
		for _, resp := range op.Responses.Map() {
			p.walkResponse(resp)
		}
	}
}

func (p *schemaPruner) walkParameter(ref *openapi3.ParameterRef) {
	if ref == nil {
		return
	}
	p.markRef(ref.Ref)
	if ref.Value == nil {
		return
	}
	p.walkSchemaRef(ref.Value.Schema)
	p.walkContent(ref.Value.Content)
}

func (p *schemaPruner) walkRequestBody(ref *openapi3.RequestBodyRef) {
	if ref == nil {
		return
	}
	p.markRef(ref.Ref)
	if ref.Value == nil {
		return
	}
	p.walkContent(ref.Value.Content)
}

func (p *schemaPruner) walkResponse(ref *openapi3.ResponseRef) {
	if ref == nil {
		return
	}
	p.markRef(ref.Ref)
	if ref.Value == nil {
		return
	}
	p.walkContent(ref.Value.Content)
	for _, h := range ref.Value.Headers {
		p.walkHeader(h)
	}
}

func (p *schemaPruner) walkHeader(ref *openapi3.HeaderRef) {
	if ref == nil {
		return
	}
	p.markRef(ref.Ref)
	if ref.Value == nil {
		return
	}
	p.walkSchemaRef(ref.Value.Schema)
	p.walkContent(ref.Value.Content)
}

func (p *schemaPruner) walkContent(content openapi3.Content) {
	for _, mt := range content {
		if mt == nil {
			continue
		}
		p.walkSchemaRef(mt.Schema)
	}
}

func (p *schemaPruner) walkSchemaRef(ref *openapi3.SchemaRef) {
	if ref == nil {
		return
	}
	p.markRef(ref.Ref)
	if ref.Value == nil {
		if name := schemaNameFromRef(ref.Ref); name != "" {
			if sr, ok := p.schemas[name]; ok && sr != nil {
				ref.Value = sr.Value
			}
		}
	}
	p.walkSchema(ref.Value)
}

func (p *schemaPruner) walkSchema(s *openapi3.Schema) {
	if s == nil {
		return
	}
	if _, ok := p.seen[s]; ok {
		return
	}
	p.seen[s] = struct{}{}
	p.walkSchemaRef(s.Items)
	p.walkSchemaRef(s.Not)
	p.walkSchemaRef(s.PropertyNames)
	p.walkSchemaRef(s.Contains)
	p.walkSchemaRef(s.If)
	p.walkSchemaRef(s.Then)
	p.walkSchemaRef(s.Else)
	p.walkSchemaRef(s.AdditionalProperties.Schema)
	p.walkSchemaRef(s.UnevaluatedItems.Schema)
	p.walkSchemaRef(s.UnevaluatedProperties.Schema)
	for _, ref := range s.AllOf {
		p.walkSchemaRef(ref)
	}
	for _, ref := range s.OneOf {
		p.walkSchemaRef(ref)
	}
	for _, ref := range s.AnyOf {
		p.walkSchemaRef(ref)
	}
	for _, ref := range s.PrefixItems {
		p.walkSchemaRef(ref)
	}
	for _, ref := range s.Properties {
		p.walkSchemaRef(ref)
	}
	for _, ref := range s.PatternProperties {
		p.walkSchemaRef(ref)
	}
	for _, ref := range s.DependentSchemas {
		p.walkSchemaRef(ref)
	}
	if s.Discriminator != nil {
		for _, ref := range s.Discriminator.Mapping {
			p.markRef(ref.Ref)
		}
	}
}

func (p *schemaPruner) markRef(ref string) {
	name := schemaNameFromRef(ref)
	if name == "" {
		return
	}
	if _, ok := p.used[name]; ok {
		return
	}
	p.used[name] = struct{}{}
	if sr, ok := p.schemas[name]; ok {
		p.walkSchemaRef(sr)
	}
}

func schemaNameFromRef(ref string) string {
	if ref == "" {
		return ""
	}
	if strings.HasPrefix(ref, componentsSchemasPrefix) {
		return ref[len(componentsSchemasPrefix):]
	}
	return ""
}
