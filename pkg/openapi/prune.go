package openapi

import (
	"net/url"
	"strconv"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
)

const componentsSchemasPrefix = "#/components/schemas/"

// pruneUnusedSchemas drops component schemas that are not transitively
// referenced by the document's emitted operations, webhooks, or retained
// reusable components. Nested $ref values inside remaining component
// schemas (properties, items, additionalProperties, allOf/oneOf/anyOf, not)
// are followed so the result stays valid.
//
// Reachable #/components/schemas/... refs also get their Value bound so
// doc.Validate can resolve them. Non-schema component maps are not pruned;
// schemas they reference stay so leftover $refs remain resolvable.
func pruneUnusedSchemas(doc *openapi3.T) {
	if doc == nil || doc.Components == nil || len(doc.Components.Schemas) == 0 {
		return
	}
	p := schemaPruner{
		schemas:       doc.Components.Schemas,
		used:          make(map[string]struct{}),
		seen:          make(map[*openapi3.Schema]struct{}),
		seenPathItems: make(map[*openapi3.PathItem]struct{}),
		seenCallbacks: make(map[*openapi3.Callback]struct{}),
	}
	p.walkPaths(doc.Paths)
	p.walkWebhooks(doc.Webhooks)
	p.walkComponents(doc.Components)
	keep := make(openapi3.Schemas, len(p.used))
	for name := range p.used {
		if sr, ok := p.schemas[name]; ok {
			keep[name] = sr
		}
	}
	doc.Components.Schemas = keep
}

type schemaPruner struct {
	schemas       openapi3.Schemas
	used          map[string]struct{}
	seen          map[*openapi3.Schema]struct{}
	seenPathItems map[*openapi3.PathItem]struct{}
	seenCallbacks map[*openapi3.Callback]struct{}
}

func (p *schemaPruner) walkPaths(paths *openapi3.Paths) {
	if paths == nil {
		return
	}
	for _, item := range paths.Map() {
		p.walkPathItem(item)
	}
}

func (p *schemaPruner) walkWebhooks(webhooks map[string]*openapi3.PathItem) {
	for _, item := range webhooks {
		p.walkPathItem(item)
	}
}

func (p *schemaPruner) walkComponents(c *openapi3.Components) {
	if c == nil {
		return
	}
	for _, ref := range c.Parameters {
		p.walkParameter(ref)
	}
	for _, ref := range c.RequestBodies {
		p.walkRequestBody(ref)
	}
	for _, ref := range c.Responses {
		p.walkResponse(ref)
	}
	for _, ref := range c.Headers {
		p.walkHeader(ref)
	}
	for _, ref := range c.Callbacks {
		p.walkCallbackRef(ref)
	}
}

func (p *schemaPruner) walkPathItem(item *openapi3.PathItem) {
	if item == nil {
		return
	}
	if _, ok := p.seenPathItems[item]; ok {
		return
	}
	p.seenPathItems[item] = struct{}{}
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
	for _, cb := range op.Callbacks {
		p.walkCallbackRef(cb)
	}
}

func (p *schemaPruner) walkCallbackRef(ref *openapi3.CallbackRef) {
	if ref == nil {
		return
	}
	p.markRef(ref.Ref)
	p.walkCallback(ref.Value)
}

func (p *schemaPruner) walkCallback(cb *openapi3.Callback) {
	if cb == nil {
		return
	}
	if _, ok := p.seenCallbacks[cb]; ok {
		return
	}
	p.seenCallbacks[cb] = struct{}{}
	for _, item := range cb.Map() {
		p.walkPathItem(item)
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
		p.walkSchemaRef(mt.ItemSchema)
		for _, enc := range mt.Encoding {
			if enc == nil {
				continue
			}
			for _, h := range enc.Headers {
				p.walkHeader(h)
			}
		}
	}
}

func (p *schemaPruner) walkSchemaRef(ref *openapi3.SchemaRef) {
	if ref == nil {
		return
	}
	p.markRef(ref.Ref)
	if ref.Value == nil {
		owner, pointer := schemaRefParts(ref.Ref)
		if owner != "" {
			if sr, ok := p.schemas[owner]; ok && sr != nil {
				if pointer == "" {
					ref.Value = sr.Value
				} else {
					ref.Value = resolveNestedSchema(sr.Value, pointer)
				}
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
	p.walkSchemaRef(s.ContentSchema)
	for _, ref := range s.Defs {
		p.walkSchemaRef(ref)
	}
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
	owner, _ := schemaRefParts(ref)
	return owner
}

func schemaRefParts(ref string) (owner, pointer string) {
	if ref == "" || !strings.HasPrefix(ref, componentsSchemasPrefix) {
		return "", ""
	}
	rest := ref[len(componentsSchemasPrefix):]
	if rest == "" {
		return "", ""
	}
	ownerPart, extra, found := strings.Cut(rest, "/")
	owner = unescapeURIJSONPointerToken(ownerPart)
	if owner == "" {
		return "", ""
	}
	if found {
		pointer = extra
	}
	return owner, pointer
}

func unescapeJSONPointerToken(s string) string {
	s = strings.ReplaceAll(s, "~1", "/")
	s = strings.ReplaceAll(s, "~0", "~")
	return s
}

// unescapeURIJSONPointerToken percent-decodes a JSON Pointer token (RFC 6901
// §6) then applies ~1/~0 unescaping. Invalid percent-sequences keep the
// raw token. Used when the token has not already been fragment-decoded.
func unescapeURIJSONPointerToken(s string) string {
	decoded, err := url.PathUnescape(s)
	if err != nil {
		decoded = s
	}
	return unescapeJSONPointerToken(decoded)
}

// escapeJSONPointerToken encodes a JSON Pointer token per RFC 6901:
// "~" -> "~0" first, then "/" -> "~1".
func escapeJSONPointerToken(s string) string {
	s = strings.ReplaceAll(s, "~", "~0")
	s = strings.ReplaceAll(s, "/", "~1")
	return s
}

func resolveNestedSchema(root *openapi3.Schema, pointer string) *openapi3.Schema {
	if root == nil {
		return nil
	}
	if pointer == "" {
		return root
	}
	cur := root
	tokens := strings.Split(pointer, "/")
	for i := 0; i < len(tokens); {
		if cur == nil {
			return nil
		}
		tok := unescapeURIJSONPointerToken(tokens[i])
		i++
		switch tok {
		case "properties", "patternProperties", "dependentSchemas", "$defs":
			if i >= len(tokens) {
				return nil
			}
			name := unescapeURIJSONPointerToken(tokens[i])
			i++
			var m openapi3.Schemas
			switch tok {
			case "properties":
				m = cur.Properties
			case "patternProperties":
				m = cur.PatternProperties
			case "dependentSchemas":
				m = cur.DependentSchemas
			case "$defs":
				m = cur.Defs
			}
			ref, ok := m[name]
			if !ok || ref == nil {
				return nil
			}
			cur = ref.Value
		case "allOf", "oneOf", "anyOf", "prefixItems":
			if i >= len(tokens) {
				return nil
			}
			idx, err := strconv.Atoi(unescapeURIJSONPointerToken(tokens[i]))
			i++
			if err != nil || idx < 0 {
				return nil
			}
			var refs openapi3.SchemaRefs
			switch tok {
			case "allOf":
				refs = cur.AllOf
			case "oneOf":
				refs = cur.OneOf
			case "anyOf":
				refs = cur.AnyOf
			case "prefixItems":
				refs = cur.PrefixItems
			}
			if idx >= len(refs) || refs[idx] == nil {
				return nil
			}
			cur = refs[idx].Value
		case "items":
			if cur.Items == nil {
				return nil
			}
			cur = cur.Items.Value
		case "additionalProperties":
			if cur.AdditionalProperties.Schema == nil {
				return nil
			}
			cur = cur.AdditionalProperties.Schema.Value
		case "not":
			if cur.Not == nil {
				return nil
			}
			cur = cur.Not.Value
		case "contains":
			if cur.Contains == nil {
				return nil
			}
			cur = cur.Contains.Value
		case "propertyNames":
			if cur.PropertyNames == nil {
				return nil
			}
			cur = cur.PropertyNames.Value
		case "if":
			if cur.If == nil {
				return nil
			}
			cur = cur.If.Value
		case "then":
			if cur.Then == nil {
				return nil
			}
			cur = cur.Then.Value
		case "else":
			if cur.Else == nil {
				return nil
			}
			cur = cur.Else.Value
		case "contentSchema":
			if cur.ContentSchema == nil {
				return nil
			}
			cur = cur.ContentSchema.Value
		case "unevaluatedItems":
			if cur.UnevaluatedItems.Schema == nil {
				return nil
			}
			cur = cur.UnevaluatedItems.Schema.Value
		case "unevaluatedProperties":
			if cur.UnevaluatedProperties.Schema == nil {
				return nil
			}
			cur = cur.UnevaluatedProperties.Schema.Value
		default:
			return nil
		}
	}
	return cur
}
