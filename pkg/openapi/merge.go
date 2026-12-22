package openapi

import (
	"bytes"
	"cmp"
	"fmt"
	"strconv"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
)

// MergePreserving overlays generated onto base while keeping hand-edited
// documentation fields from base: info, servers, tags, security, and per-operation
// summary/description/tags/operationId/deprecated/examples.
//
// Paths that exist only in base are kept. Generated paths are added or updated.
func MergePreserving(base, generated *openapi3.T) *openapi3.T {
	if generated == nil {
		if base == nil {
			return emptyDocument()
		}
		return base
	}
	if base == nil {
		return generated
	}

	generated = isolateGeneratedSchemaCollisions(base, generated)

	out := *generated
	out.Info = mergeInfo(base.Info, generated.Info)
	if len(base.Servers) > 0 {
		out.Servers = base.Servers
	}
	if len(base.Tags) > 0 {
		out.Tags = mergeTags(base.Tags, generated.Tags)
	}
	if len(base.Security) > 0 {
		out.Security = base.Security
	}
	if base.ExternalDocs != nil {
		out.ExternalDocs = base.ExternalDocs
	}

	out.Paths = openapi3.NewPaths()
	seenShape := map[string]bool{}

	if generated.Paths != nil {
		for path, genItem := range generated.Paths.Map() {
			canonical := canonicalPathKey(&out, path)
			if canonical != path {
				genItem = rewritePathItemTemplateNames(genItem, path, canonical)
			}
			var basePath string
			var baseItem *openapi3.PathItem
			if base.Paths != nil {
				basePath, baseItem = findPathByTemplate(base.Paths, canonical)
				if baseItem == nil && path != canonical {
					basePath, baseItem = findPathByTemplate(base.Paths, path)
				}
			}
			if baseItem != nil && basePath != canonical {
				baseItem = rewritePathItemTemplateNames(baseItem, basePath, canonical)
			}
			merged := mergePathItem(baseItem, genItem)
			if existing := out.Paths.Value(canonical); existing != nil {
				merged = mergePathItem(existing, merged)
			}
			out.Paths.Set(canonical, merged)
			seenShape[templatedPathShape(canonical)] = true
		}
	}
	if base.Paths != nil {
		for path, baseItem := range base.Paths.Map() {
			shape := templatedPathShape(path)
			if seenShape[shape] {
				continue
			}
			if out.Paths.Value(path) != nil {
				continue
			}
			out.Paths.Set(path, baseItem)
			seenShape[shape] = true
		}
	}

	out.Components = mergeComponents(base.Components, generated.Components)
	return &out
}

func mergeInfo(base, gen *openapi3.Info) *openapi3.Info {
	if gen == nil {
		gen = &openapi3.Info{}
	}
	out := *gen
	if base == nil {
		return &out
	}
	// Prefer the user's documented title/description/version when present.
	out.Title = firstNonEmpty(base.Title, gen.Title)
	out.Description = firstNonEmpty(base.Description, gen.Description)
	out.TermsOfService = firstNonEmpty(base.TermsOfService, gen.TermsOfService)
	out.Version = firstNonEmpty(base.Version, gen.Version)
	if base.Contact != nil {
		out.Contact = base.Contact
	}
	if base.License != nil {
		out.License = base.License
	}
	return &out
}

func mergeTags(base, gen openapi3.Tags) openapi3.Tags {
	seen := map[string]bool{}
	var out openapi3.Tags
	for _, t := range base {
		if t == nil || t.Name == "" || seen[t.Name] {
			continue
		}
		seen[t.Name] = true
		out = append(out, t)
	}
	for _, t := range gen {
		if t == nil || t.Name == "" || seen[t.Name] {
			continue
		}
		seen[t.Name] = true
		out = append(out, t)
	}
	return out
}

func findPathByTemplate(paths *openapi3.Paths, path string) (string, *openapi3.PathItem) {
	if paths == nil {
		return "", nil
	}
	if item := paths.Value(path); item != nil {
		return path, item
	}
	shape := templatedPathShape(path)
	if shape == "" {
		return "", nil
	}
	match := ""
	for _, key := range paths.Keys() {
		if templatedPathShape(key) != shape {
			continue
		}
		if match == "" || key < match {
			match = key
		}
	}
	if match == "" {
		return "", nil
	}
	return match, paths.Value(match)
}

func rewritePathItemTemplateNames(item *openapi3.PathItem, fromPath, toPath string) *openapi3.PathItem {
	if item == nil || pathParamNameMapping(fromPath, toPath) == nil {
		return item
	}
	out := *item
	out.Parameters = rewriteOpenAPIParameters(item.Parameters, fromPath, toPath)
	for method, op := range item.Operations() {
		if op == nil {
			continue
		}
		cp := *op
		cp.Parameters = rewriteOpenAPIParameters(op.Parameters, fromPath, toPath)
		out.SetOperation(method, &cp)
	}
	return &out
}

func rewriteOpenAPIParameters(params openapi3.Parameters, fromPath, toPath string) openapi3.Parameters {
	mapping := pathParamNameMapping(fromPath, toPath)
	if len(mapping) == 0 || len(params) == 0 {
		return params
	}
	out := make(openapi3.Parameters, 0, len(params))
	seen := make(map[string]int, len(params))
	for _, p := range params {
		if p == nil || p.Value == nil {
			out = append(out, p)
			continue
		}
		name := p.Value.Name
		if p.Value.In == openapi3.ParameterInPath {
			if next, ok := mapping[name]; ok {
				ref := *p
				val := *p.Value
				val.Name = next
				ref.Value = &val
				p = &ref
				name = next
			}
		}
		key := p.Value.In + "\x00" + name
		if i, ok := seen[key]; ok {
			out[i] = p
			continue
		}
		seen[key] = len(out)
		out = append(out, p)
	}
	return out
}

func mergePathItem(base, gen *openapi3.PathItem) *openapi3.PathItem {
	if gen == nil {
		return base
	}
	if base == nil {
		return gen
	}
	out := *gen
	out.Summary = firstNonEmpty(base.Summary, gen.Summary)
	out.Description = firstNonEmpty(base.Description, gen.Description)
	if base.Servers != nil {
		out.Servers = base.Servers
	}
	if len(base.Parameters) > 0 && len(gen.Parameters) == 0 {
		out.Parameters = base.Parameters
	}

	ops := map[string]*openapi3.Operation{}
	for method, op := range gen.Operations() {
		ops[method] = mergeOperation(base.GetOperation(method), op)
	}
	// Keep extra methods the user documented that we did not generate.
	for method, op := range base.Operations() {
		if _, ok := ops[method]; !ok {
			ops[method] = op
		}
	}
	// Clear then set to avoid leftover pointers from the copy.
	out.Get, out.Put, out.Post, out.Delete = nil, nil, nil, nil
	out.Options, out.Head, out.Patch, out.Trace = nil, nil, nil, nil
	for method, op := range ops {
		out.SetOperation(method, op)
	}
	return &out
}

func mergeOperation(base, gen *openapi3.Operation) *openapi3.Operation {
	if gen == nil {
		return base
	}
	if base == nil {
		return gen
	}
	out := *gen
	out.Summary = firstNonEmpty(base.Summary, gen.Summary)
	out.Description = firstNonEmpty(base.Description, gen.Description)
	if len(base.Tags) > 0 {
		out.Tags = append([]string(nil), base.Tags...)
	}
	if base.OperationID != "" {
		out.OperationID = base.OperationID
	}
	out.Deprecated = base.Deprecated
	if base.Security != nil {
		out.Security = base.Security
	}
	if base.Servers != nil && len(*base.Servers) > 0 {
		out.Servers = base.Servers
	}
	if base.ExternalDocs != nil {
		out.ExternalDocs = base.ExternalDocs
	}
	// Prefer generated parameters (they reflect source) but keep any extra
	// user-added parameters that we did not discover.
	out.Parameters = mergeParametersKeepExtra(base.Parameters, gen.Parameters)
	if gen.RequestBody == nil && base.RequestBody != nil {
		out.RequestBody = base.RequestBody
	}
	out.Responses = mergeResponsesPreserve(base.Responses, gen.Responses)
	return &out
}

func mergeParametersKeepExtra(base, gen openapi3.Parameters) openapi3.Parameters {
	seen := map[string]bool{}
	var out openapi3.Parameters
	for _, p := range gen {
		if p == nil || p.Value == nil {
			continue
		}
		seen[p.Value.In+"|"+p.Value.Name] = true
		out = append(out, p)
	}
	for _, p := range base {
		if p == nil || p.Value == nil {
			continue
		}
		key := p.Value.In + "|" + p.Value.Name
		if seen[key] {
			continue
		}
		out = append(out, p)
	}
	return out
}

func mergeResponsesPreserve(base, gen *openapi3.Responses) *openapi3.Responses {
	if gen == nil {
		return base
	}
	if base == nil {
		return gen
	}
	out := openapi3.NewResponses()
	for status, g := range gen.Map() {
		b := base.Value(status)
		out.Set(status, mergeResponseRef(b, g))
	}
	for status, b := range base.Map() {
		if out.Value(status) == nil {
			out.Set(status, b)
		}
	}
	return out
}

func mergeResponseRef(base, gen *openapi3.ResponseRef) *openapi3.ResponseRef {
	if gen == nil {
		return base
	}
	if base == nil || base.Value == nil || gen.Value == nil {
		return gen
	}
	out := *gen.Value
	if base.Value.Description != nil && (out.Description == nil || *out.Description == "" || isGenericDescription(*out.Description)) {
		out.Description = base.Value.Description
	}
	if len(base.Value.Headers) > 0 {
		if out.Headers == nil {
			out.Headers = make(openapi3.Headers)
		}
		for k, v := range base.Value.Headers {
			if _, ok := out.Headers[k]; !ok {
				out.Headers[k] = v
			}
		}
	}
	return &openapi3.ResponseRef{Value: &out}
}

func isGenericDescription(s string) bool {
	switch s {
	case "", "OK", "Created", "Accepted", "No Content", "Bad Request",
		"Unauthorized", "Forbidden", "Not Found", "Internal Server Error",
		"Response":
		return true
	}
	return false
}

func mergeComponents(base, gen *openapi3.Components) *openapi3.Components {
	if gen == nil {
		return base
	}
	if base == nil {
		return gen
	}
	out := *gen
	out.Schemas = mergeSchemas(base.Schemas, gen.Schemas)
	if out.Responses == nil {
		out.Responses = base.Responses
	}
	if out.Parameters == nil {
		out.Parameters = base.Parameters
	}
	if out.RequestBodies == nil {
		out.RequestBodies = base.RequestBodies
	}
	if out.Headers == nil {
		out.Headers = base.Headers
	}
	if out.SecuritySchemes == nil {
		out.SecuritySchemes = base.SecuritySchemes
	}
	return &out
}

func mergeSchemas(base, gen openapi3.Schemas) openapi3.Schemas {
	out := make(openapi3.Schemas)
	for k, v := range gen {
		out[k] = v
		if b, ok := base[k]; ok && b != nil && b.Value != nil && v != nil && v.Value != nil {
			if v.Value.Description == "" {
				v.Value.Description = b.Value.Description
			}
		}
	}
	for k, v := range base {
		if _, ok := out[k]; !ok {
			out[k] = v
		}
	}
	return out
}

// isolateGeneratedSchemaCollisions keeps base component schemas that are
// referenced by retained base-only operations when generated reuses those
// names for a different definition. The generated definition is published
// under a fresh name and refs in the generated document are rewritten.
func isolateGeneratedSchemaCollisions(base, generated *openapi3.T) *openapi3.T {
	if base == nil || generated == nil {
		return generated
	}
	retained := collectRetainedSchemaNames(base, generated)
	if len(retained) == 0 {
		return generated
	}
	var genSchemas, baseSchemas openapi3.Schemas
	if generated.Components != nil {
		genSchemas = generated.Components.Schemas
	}
	if base.Components != nil {
		baseSchemas = base.Components.Schemas
	}
	if len(genSchemas) == 0 || len(baseSchemas) == 0 {
		return generated
	}

	taken := make(map[string]struct{}, len(genSchemas)+len(baseSchemas))
	for k := range genSchemas {
		taken[k] = struct{}{}
	}
	for k := range baseSchemas {
		taken[k] = struct{}{}
	}

	mapping := map[string]string{}
	for name := range retained {
		gs, gok := genSchemas[name]
		bs, bok := baseSchemas[name]
		if !gok || !bok {
			continue
		}
		if schemaRefsEquivalent(bs, gs) {
			continue
		}
		fresh := nextSchemaName(name, taken)
		taken[fresh] = struct{}{}
		mapping[name] = fresh
	}
	if len(mapping) == 0 {
		return generated
	}

	newSchemas := make(openapi3.Schemas, len(genSchemas))
	for k, v := range genSchemas {
		if fresh, ok := mapping[k]; ok {
			newSchemas[fresh] = v
			continue
		}
		newSchemas[k] = v
	}
	if generated.Components == nil {
		generated.Components = &openapi3.Components{}
	}
	generated.Components.Schemas = newSchemas
	rewriteDocSchemaRefs(generated, mapping)
	return generated
}

func collectRetainedSchemaNames(base, gen *openapi3.T) map[string]struct{} {
	used := make(map[string]struct{})
	if base == nil || base.Paths == nil {
		return used
	}
	var baseSchemas openapi3.Schemas
	if base.Components != nil {
		baseSchemas = base.Components.Schemas
	}
	p := schemaPruner{
		schemas: baseSchemas,
		used:    used,
		seen:    map[*openapi3.Schema]struct{}{},
	}
	genIDs := operationIdentities(gen)
	for path, item := range base.Paths.Map() {
		if item == nil {
			continue
		}
		shape := templatedPathShape(path)
		retainedAny := false
		allRetained := true
		nOps := 0
		for method, op := range item.Operations() {
			nOps++
			id := shape + "\x00" + strings.ToUpper(method)
			if _, ok := genIDs[id]; ok {
				allRetained = false
				continue
			}
			retainedAny = true
			p.walkOperation(op)
		}
		if retainedAny && (allRetained || nOps == 0) {
			for _, param := range item.Parameters {
				p.walkParameter(param)
			}
		}
	}
	return p.used
}

func schemaRefsEquivalent(a, b *openapi3.SchemaRef) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	if a.Ref != b.Ref {
		return false
	}
	if a.Value == nil && b.Value == nil {
		return true
	}
	if a.Value == nil || b.Value == nil {
		return false
	}
	aj, err1 := a.Value.MarshalJSON()
	bj, err2 := b.Value.MarshalJSON()
	if err1 != nil || err2 != nil {
		return false
	}
	return bytes.Equal(aj, bj)
}

func nextSchemaName(base string, taken map[string]struct{}) string {
	for i := 2; ; i++ {
		cand := base + strconv.Itoa(i)
		if _, ok := taken[cand]; !ok {
			return cand
		}
	}
}

func rewriteDocSchemaRefs(doc *openapi3.T, mapping map[string]string) {
	if doc == nil || len(mapping) == 0 {
		return
	}
	w := schemaRefRewriter{mapping: mapping, seen: map[*openapi3.Schema]struct{}{}}
	w.walkPaths(doc.Paths)
	if doc.Components != nil {
		w.walkComponents(doc.Components)
	}
}

type schemaRefRewriter struct {
	mapping map[string]string
	seen    map[*openapi3.Schema]struct{}
}

func (w *schemaRefRewriter) rewrite(ref *string) {
	if ref == nil || *ref == "" {
		return
	}
	name := schemaNameFromRef(*ref)
	if name == "" {
		return
	}
	next, ok := w.mapping[name]
	if !ok {
		return
	}
	*ref = componentsSchemasPrefix + next
}

func (w *schemaRefRewriter) walkPaths(paths *openapi3.Paths) {
	if paths == nil {
		return
	}
	for _, item := range paths.Map() {
		w.walkPathItem(item)
	}
}

func (w *schemaRefRewriter) walkPathItem(item *openapi3.PathItem) {
	if item == nil {
		return
	}
	for _, param := range item.Parameters {
		w.walkParameter(param)
	}
	for _, op := range item.Operations() {
		w.walkOperation(op)
	}
}

func (w *schemaRefRewriter) walkOperation(op *openapi3.Operation) {
	if op == nil {
		return
	}
	for _, param := range op.Parameters {
		w.walkParameter(param)
	}
	w.walkRequestBody(op.RequestBody)
	if op.Responses != nil {
		for _, resp := range op.Responses.Map() {
			w.walkResponse(resp)
		}
	}
}

func (w *schemaRefRewriter) walkComponents(c *openapi3.Components) {
	if c == nil {
		return
	}
	for _, s := range c.Schemas {
		w.walkSchemaRef(s)
	}
	for _, p := range c.Parameters {
		w.walkParameter(p)
	}
	for _, r := range c.RequestBodies {
		w.walkRequestBody(r)
	}
	for _, r := range c.Responses {
		w.walkResponse(r)
	}
	for _, h := range c.Headers {
		w.walkHeader(h)
	}
}

func (w *schemaRefRewriter) walkParameter(ref *openapi3.ParameterRef) {
	if ref == nil {
		return
	}
	w.rewrite(&ref.Ref)
	if ref.Value == nil {
		return
	}
	w.walkSchemaRef(ref.Value.Schema)
	w.walkContent(ref.Value.Content)
}

func (w *schemaRefRewriter) walkRequestBody(ref *openapi3.RequestBodyRef) {
	if ref == nil {
		return
	}
	w.rewrite(&ref.Ref)
	if ref.Value == nil {
		return
	}
	w.walkContent(ref.Value.Content)
}

func (w *schemaRefRewriter) walkResponse(ref *openapi3.ResponseRef) {
	if ref == nil {
		return
	}
	w.rewrite(&ref.Ref)
	if ref.Value == nil {
		return
	}
	w.walkContent(ref.Value.Content)
	for _, h := range ref.Value.Headers {
		w.walkHeader(h)
	}
}

func (w *schemaRefRewriter) walkHeader(ref *openapi3.HeaderRef) {
	if ref == nil {
		return
	}
	w.rewrite(&ref.Ref)
	if ref.Value == nil {
		return
	}
	w.walkSchemaRef(ref.Value.Schema)
	w.walkContent(ref.Value.Content)
}

func (w *schemaRefRewriter) walkContent(content openapi3.Content) {
	for _, mt := range content {
		if mt == nil {
			continue
		}
		w.walkSchemaRef(mt.Schema)
	}
}

func (w *schemaRefRewriter) walkSchemaRef(ref *openapi3.SchemaRef) {
	if ref == nil {
		return
	}
	w.rewrite(&ref.Ref)
	w.walkSchema(ref.Value)
}

func (w *schemaRefRewriter) walkSchema(s *openapi3.Schema) {
	if s == nil {
		return
	}
	if _, ok := w.seen[s]; ok {
		return
	}
	w.seen[s] = struct{}{}
	w.walkSchemaRef(s.Items)
	w.walkSchemaRef(s.Not)
	w.walkSchemaRef(s.PropertyNames)
	w.walkSchemaRef(s.Contains)
	w.walkSchemaRef(s.If)
	w.walkSchemaRef(s.Then)
	w.walkSchemaRef(s.Else)
	w.walkSchemaRef(s.AdditionalProperties.Schema)
	w.walkSchemaRef(s.UnevaluatedItems.Schema)
	w.walkSchemaRef(s.UnevaluatedProperties.Schema)
	for _, ref := range s.AllOf {
		w.walkSchemaRef(ref)
	}
	for _, ref := range s.OneOf {
		w.walkSchemaRef(ref)
	}
	for _, ref := range s.AnyOf {
		w.walkSchemaRef(ref)
	}
	for _, ref := range s.PrefixItems {
		w.walkSchemaRef(ref)
	}
	for _, ref := range s.Properties {
		w.walkSchemaRef(ref)
	}
	for _, ref := range s.PatternProperties {
		w.walkSchemaRef(ref)
	}
	for _, ref := range s.DependentSchemas {
		w.walkSchemaRef(ref)
	}
	if s.Discriminator != nil {
		for k, ref := range s.Discriminator.Mapping {
			name := schemaNameFromRef(ref.Ref)
			if next, ok := w.mapping[name]; ok {
				cp := ref
				cp.Ref = componentsSchemasPrefix + next
				s.Discriminator.Mapping[k] = cp
			}
		}
	}
}

func firstNonEmpty(a, b string) string {
	return cmp.Or(strings.TrimSpace(a), b)
}

// MergeOpenAPIDocuments merges two documents, preferring doc1 and filling
// gaps from doc2. Kept for compatibility with existing tests.
func MergeOpenAPIDocuments(doc1, doc2 *openapi3.T) (*openapi3.T, error) {
	if doc1 == nil && doc2 == nil {
		return emptyDocument(), nil
	}
	if doc1 == nil {
		return doc2, nil
	}
	if doc2 == nil {
		return doc1, nil
	}
	out := overlaySecondary(doc1, doc2)
	out.Info = mergeInfoFillGaps(doc1.Info, doc2.Info)
	if len(out.Servers) == 0 {
		out.Servers = doc2.Servers
	}
	if len(out.Tags) == 0 {
		out.Tags = doc2.Tags
	}
	return out, nil
}

func mergeInfoFillGaps(primary, secondary *openapi3.Info) *openapi3.Info {
	if primary == nil {
		return secondary
	}
	out := *primary
	if secondary == nil {
		return &out
	}
	out.Title = firstNonEmpty(out.Title, secondary.Title)
	out.Description = firstNonEmpty(out.Description, secondary.Description)
	out.TermsOfService = firstNonEmpty(out.TermsOfService, secondary.TermsOfService)
	out.Version = firstNonEmpty(out.Version, secondary.Version)
	out.Contact = mergeContact(out.Contact, secondary.Contact)
	out.License = mergeLicense(out.License, secondary.License)
	return &out
}

func mergeContact(primary, secondary *openapi3.Contact) *openapi3.Contact {
	if primary == nil {
		return secondary
	}
	if secondary == nil {
		return primary
	}
	out := *primary
	out.Name = firstNonEmpty(out.Name, secondary.Name)
	out.URL = firstNonEmpty(out.URL, secondary.URL)
	out.Email = firstNonEmpty(out.Email, secondary.Email)
	return &out
}

func mergeLicense(primary, secondary *openapi3.License) *openapi3.License {
	if primary == nil {
		return secondary
	}
	if secondary == nil {
		return primary
	}
	out := *primary
	out.Name = firstNonEmpty(out.Name, secondary.Name)
	out.URL = firstNonEmpty(out.URL, secondary.URL)
	return &out
}

func overlaySecondary(primary, secondary *openapi3.T) *openapi3.T {
	out := *primary
	if out.Paths == nil {
		out.Paths = openapi3.NewPaths()
	} else {
		cloned := openapi3.NewPaths()
		for p, item := range primary.Paths.Map() {
			cloned.Set(p, item)
		}
		out.Paths = cloned
	}
	if secondary.Paths != nil {
		for p, item := range secondary.Paths.Map() {
			if existing := out.Paths.Find(p); existing != nil {
				for method, op := range item.Operations() {
					if existing.GetOperation(method) == nil {
						existing.SetOperation(method, op)
					}
				}
			} else {
				out.Paths.Set(p, item)
			}
		}
	}
	if out.Info == nil {
		out.Info = secondary.Info
	}
	return &out
}

// MergeFilepaths loads two OpenAPI files and merges them.
func MergeFilepaths(path1, path2 string) (*openapi3.T, error) {
	doc1, err := OpenDocument(path1)
	if err != nil {
		return nil, fmt.Errorf("opening %s: %w", path1, err)
	}
	doc2, err := OpenDocument(path2)
	if err != nil {
		return nil, fmt.Errorf("opening %s: %w", path2, err)
	}
	return MergeOpenAPIDocuments(doc1, doc2)
}
