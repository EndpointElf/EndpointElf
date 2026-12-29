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
// Unused security schemes are pruned after schemas.
func pruneUnusedSchemas(doc *openapi3.T) {
	if doc == nil || doc.Components == nil {
		return
	}
	if len(doc.Components.Schemas) > 0 {
		p := schemaPruner{
			schemas:        doc.Components.Schemas,
			used:           make(map[string]struct{}),
			seen:           make(map[*openapi3.Schema]struct{}),
			seenPathItems:  make(map[*openapi3.PathItem]struct{}),
			seenCallbacks:  make(map[*openapi3.Callback]struct{}),
			seenHeaders:    make(map[*openapi3.Header]struct{}),
			seenMediaTypes: make(map[*openapi3.MediaType]struct{}),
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
	pruneUnusedSecuritySchemes(doc)
}

// pruneUnusedSecuritySchemes drops component security schemes that are not
// referenced by document-level or operation security requirements, including
// operations on webhooks, callbacks, and component callbacks. Kept schemes
// whose $ref aliases another #/components/securitySchemes entry keep that
// target transitively, including the enclosing component for a deeper local
// pointer such as #/components/securitySchemes/{name}/x-auth and any
// $ref found at that nested location.
func pruneUnusedSecuritySchemes(doc *openapi3.T) {
	if doc == nil || doc.Components == nil || len(doc.Components.SecuritySchemes) == 0 {
		return
	}
	p := securitySchemePruner{
		schemes:       doc.Components.SecuritySchemes,
		used:          map[string]struct{}{},
		seenPathItems: map[*openapi3.PathItem]struct{}{},
		seenCallbacks: map[*openapi3.Callback]struct{}{},
	}
	for _, req := range doc.Security {
		p.markRequirement(req)
	}
	p.walkPaths(doc.Paths)
	p.walkWebhooks(doc.Webhooks)
	for _, cb := range doc.Components.Callbacks {
		p.walkCallbackRef(cb)
	}
	p.followAliases()
	keep := make(openapi3.SecuritySchemes, len(p.used))
	for name := range p.used {
		if s, ok := doc.Components.SecuritySchemes[name]; ok {
			keep[name] = s
		}
	}
	doc.Components.SecuritySchemes = keep
}

type securitySchemePruner struct {
	schemes       openapi3.SecuritySchemes
	used          map[string]struct{}
	seenPathItems map[*openapi3.PathItem]struct{}
	seenCallbacks map[*openapi3.Callback]struct{}
}

func (p *securitySchemePruner) markRequirement(req openapi3.SecurityRequirement) {
	for name := range req {
		if name != "" {
			p.used[name] = struct{}{}
		}
	}
}

func (p *securitySchemePruner) walkPaths(paths *openapi3.Paths) {
	if paths == nil {
		return
	}
	for _, item := range paths.Map() {
		p.walkPathItem(item)
	}
}

func (p *securitySchemePruner) walkWebhooks(webhooks map[string]*openapi3.PathItem) {
	for _, item := range webhooks {
		p.walkPathItem(item)
	}
}

func (p *securitySchemePruner) walkPathItem(item *openapi3.PathItem) {
	if item == nil {
		return
	}
	if _, ok := p.seenPathItems[item]; ok {
		return
	}
	p.seenPathItems[item] = struct{}{}
	for _, op := range item.Operations() {
		p.walkOperation(op)
	}
}

func (p *securitySchemePruner) walkOperation(op *openapi3.Operation) {
	if op == nil {
		return
	}
	if op.Security != nil {
		for _, req := range *op.Security {
			p.markRequirement(req)
		}
	}
	for _, cb := range op.Callbacks {
		p.walkCallbackRef(cb)
	}
}

func (p *securitySchemePruner) walkCallbackRef(ref *openapi3.CallbackRef) {
	if ref == nil {
		return
	}
	p.walkCallback(ref.Value)
}

func (p *securitySchemePruner) walkCallback(cb *openapi3.Callback) {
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

func (p *securitySchemePruner) followAliases() {
	followSecuritySchemeRefs(p.schemes, p.used)
}

// securitySchemeRefName returns the component name for a local $ref that is
// exactly #/components/securitySchemes/{name}. Deeper pointers into a scheme
// (for example .../{name}/x-auth) return empty so conflict comparison does
// not treat the enclosing scheme as the referenced definition.
func securitySchemeRefName(ref string) string {
	owner, extra := securitySchemeRefParts(ref)
	if len(extra) != 0 {
		return ""
	}
	return owner
}

// securitySchemeRefOwner returns the enclosing #/components/securitySchemes
// component name for a local pointer, including deeper pointers into that
// component.
func securitySchemeRefOwner(ref string) string {
	owner, _ := securitySchemeRefParts(ref)
	return owner
}

func securitySchemeRefParts(ref string) (owner string, extra []string) {
	tokens, ok := decodeLocalJSONPointerFragment(ref)
	if !ok || len(tokens) < 3 || tokens[0] != "components" || tokens[1] != "securitySchemes" {
		return "", nil
	}
	owner = tokens[2]
	if owner == "" {
		return "", nil
	}
	if len(tokens) > 3 {
		extra = tokens[3:]
	}
	return owner, extra
}

// securitySchemeRefsAt returns $ref strings found at extra JSON-pointer
// tokens inside scheme (for example ["x-auth"] for
// #/components/securitySchemes/container/x-auth).
func securitySchemeRefsAt(scheme *openapi3.SecuritySchemeRef, extra []string) []string {
	if scheme == nil || len(extra) == 0 {
		return nil
	}
	return collectRefStrings(securitySchemePointerValue(scheme, extra), 0)
}

func securitySchemePointerValue(scheme *openapi3.SecuritySchemeRef, extra []string) any {
	if scheme == nil {
		return nil
	}
	var cur any = scheme
	for _, tok := range extra {
		cur = jsonPointerIndex(cur, tok)
		if cur == nil {
			return nil
		}
	}
	return cur
}

func jsonPointerIndex(v any, tok string) any {
	switch x := v.(type) {
	case *openapi3.SecuritySchemeRef:
		if x == nil || x.Value == nil {
			return nil
		}
		return x.Value.Extensions[tok]
	case *openapi3.SecurityScheme:
		if x == nil {
			return nil
		}
		return x.Extensions[tok]
	case map[string]any:
		return x[tok]
	default:
		return nil
	}
}

func collectRefStrings(v any, depth int) []string {
	if v == nil || depth > 8 {
		return nil
	}
	switch x := v.(type) {
	case *openapi3.SecuritySchemeRef:
		if x != nil && x.Ref != "" {
			return []string{x.Ref}
		}
		return nil
	case map[string]any:
		if ref, ok := x["$ref"].(string); ok && ref != "" {
			return []string{ref}
		}
		var out []string
		for _, child := range x {
			out = append(out, collectRefStrings(child, depth+1)...)
		}
		return out
	default:
		return nil
	}
}

type schemaPruner struct {
	schemas        openapi3.Schemas
	used           map[string]struct{}
	seen           map[*openapi3.Schema]struct{}
	seenPathItems  map[*openapi3.PathItem]struct{}
	seenCallbacks  map[*openapi3.Callback]struct{}
	seenHeaders    map[*openapi3.Header]struct{}
	seenMediaTypes map[*openapi3.MediaType]struct{}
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
	if _, ok := p.seenHeaders[ref.Value]; ok {
		return
	}
	p.seenHeaders[ref.Value] = struct{}{}
	p.walkSchemaRef(ref.Value.Schema)
	p.walkContent(ref.Value.Content)
}

func (p *schemaPruner) walkContent(content openapi3.Content) {
	for _, mt := range content {
		if mt == nil {
			continue
		}
		if _, ok := p.seenMediaTypes[mt]; ok {
			continue
		}
		p.seenMediaTypes[mt] = struct{}{}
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
		owner, extra := schemaRefParts(ref.Ref)
		if owner != "" {
			if sr, ok := p.schemas[owner]; ok && sr != nil {
				ref.Value = resolveNestedSchema(sr.Value, extra)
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

func schemaRefParts(ref string) (owner string, extra []string) {
	tokens, ok := decodeLocalJSONPointerFragment(ref)
	if !ok || len(tokens) < 3 || tokens[0] != "components" || tokens[1] != "schemas" {
		return "", nil
	}
	owner = tokens[2]
	if owner == "" {
		return "", nil
	}
	if len(tokens) > 3 {
		extra = tokens[3:]
	}
	return owner, extra
}

func unescapeJSONPointerToken(s string) string {
	s = strings.ReplaceAll(s, "~1", "/")
	s = strings.ReplaceAll(s, "~0", "~")
	return s
}

// decodeLocalJSONPointerFragment returns RFC 6901 tokens for a same-document
// JSON Pointer ($ref starting with '#'). The entire URI fragment is
// percent-decoded once, then each token is ~1/~0-unescaped once.
func decodeLocalJSONPointerFragment(ref string) ([]string, bool) {
	if !strings.HasPrefix(ref, "#") {
		return nil, false
	}
	frag := ref[1:]
	decoded, err := url.PathUnescape(frag)
	if err != nil {
		decoded = frag
	}
	if decoded == "" || decoded[0] != '/' {
		return nil, false
	}
	if decoded == "/" {
		return []string{""}, true
	}
	parts := strings.Split(decoded[1:], "/")
	for i, p := range parts {
		parts[i] = unescapeJSONPointerToken(p)
	}
	return parts, true
}

// escapeJSONPointerToken encodes a JSON Pointer token per RFC 6901:
// "~" -> "~0" first, then "/" -> "~1".
func escapeJSONPointerToken(s string) string {
	s = strings.ReplaceAll(s, "~", "~0")
	s = strings.ReplaceAll(s, "/", "~1")
	return s
}

func resolveNestedSchema(root *openapi3.Schema, tokens []string) *openapi3.Schema {
	return resolveNestedSchemaTokens(root, tokens)
}

func resolveNestedSchemaTokens(root *openapi3.Schema, tokens []string) *openapi3.Schema {
	if root == nil {
		return nil
	}
	cur := root
	for i := 0; i < len(tokens); {
		if cur == nil {
			return nil
		}
		tok := tokens[i]
		i++
		switch tok {
		case "properties", "patternProperties", "dependentSchemas", "$defs":
			if i >= len(tokens) {
				return nil
			}
			name := tokens[i]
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
			idx, err := strconv.Atoi(tokens[i])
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
