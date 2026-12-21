package openapi

import (
	"bytes"
	"cmp"
	"fmt"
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
				// Inline a renamed copy. Clearing Ref avoids writing a
				// $ref whose shared component still declares the old name.
				val := *p.Value
				val.Name = next
				p = &openapi3.ParameterRef{Value: &val}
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
	out.Parameters = mergeParametersKeepExtra(base.Parameters, gen.Parameters)

	ops := map[string]*openapi3.Operation{}
	for method, op := range gen.Operations() {
		ops[method] = mergeOperation(base.GetOperation(method), op, out.Parameters)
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
		out.SetOperation(method, withoutPathItemParameters(op, out.Parameters))
	}
	return &out
}

func mergeOperation(base, gen *openapi3.Operation, pathParams openapi3.Parameters) *openapi3.Operation {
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
	out.Parameters = mergeOperationParameters(base.Parameters, gen.Parameters, pathParams)
	if gen.RequestBody == nil && base.RequestBody != nil {
		out.RequestBody = base.RequestBody
	}
	out.Responses = mergeResponsesPreserve(base.Responses, gen.Responses)
	return &out
}

// mergeOperationParameters prefers generated parameters, but keeps a base
// operation-level override when generated only rediscovered the path-level
// definition.
func mergeOperationParameters(base, gen, pathParams openapi3.Parameters) openapi3.Parameters {
	seen := map[string]bool{}
	var out openapi3.Parameters
	for _, g := range gen {
		key, ok := parameterIdentity(g)
		if !ok || seen[key] {
			continue
		}
		seen[key] = true
		if b := parameterByIdentity(base, key); b != nil &&
			parameterCoveredBy(g, pathParams) && !parameterCoveredBy(b, pathParams) {
			out = append(out, b)
			continue
		}
		out = append(out, g)
	}
	for _, b := range base {
		key, ok := parameterIdentity(b)
		if !ok || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, b)
	}
	return out
}

func parameterByIdentity(params openapi3.Parameters, key string) *openapi3.ParameterRef {
	for _, p := range params {
		k, ok := parameterIdentity(p)
		if ok && k == key {
			return p
		}
	}
	return nil
}

func mergeParametersKeepExtra(base, gen openapi3.Parameters) openapi3.Parameters {
	seen := map[string]bool{}
	var out openapi3.Parameters
	for _, p := range gen {
		key, ok := parameterIdentity(p)
		if !ok || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, p)
	}
	for _, p := range base {
		key, ok := parameterIdentity(p)
		if !ok || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, p)
	}
	return out
}

func parameterIdentity(p *openapi3.ParameterRef) (string, bool) {
	if p == nil {
		return "", false
	}
	if p.Value != nil && p.Value.In != "" && p.Value.Name != "" {
		return p.Value.In + "|" + p.Value.Name, true
	}
	if p.Ref != "" {
		return "ref|" + p.Ref, true
	}
	return "", false
}

func withoutPathItemParameters(op *openapi3.Operation, pathParams openapi3.Parameters) *openapi3.Operation {
	if op == nil || len(pathParams) == 0 {
		return op
	}
	stripped := stripParametersPresent(op.Parameters, pathParams)
	if len(stripped) == len(op.Parameters) {
		return op
	}
	cp := *op
	cp.Parameters = stripped
	return &cp
}

func stripParametersPresent(params, present openapi3.Parameters) openapi3.Parameters {
	if len(params) == 0 || len(present) == 0 {
		return params
	}
	out := make(openapi3.Parameters, 0, len(params))
	for _, p := range params {
		if parameterCoveredBy(p, present) {
			continue
		}
		out = append(out, p)
	}
	return out
}

// parameterCoveredBy reports whether p is an equivalent duplicate of a
// path-level parameter and can be omitted. A same-name/location parameter
// with a different definition is an operation-level override and is kept.
func parameterCoveredBy(p *openapi3.ParameterRef, present openapi3.Parameters) bool {
	key, ok := parameterIdentity(p)
	if !ok {
		return false
	}
	for _, q := range present {
		qKey, qOk := parameterIdentity(q)
		if !qOk || qKey != key {
			continue
		}
		return parametersEquivalent(p, q)
	}
	return false
}

func parametersEquivalent(a, b *openapi3.ParameterRef) bool {
	if a == nil || b == nil {
		return a == b
	}
	if a.Ref != "" && a.Ref == b.Ref {
		return true
	}
	return parameterDefsEquivalent(a.Value, b.Value)
}

func parameterDefsEquivalent(a, b *openapi3.Parameter) bool {
	if a == nil || b == nil {
		return a == b
	}
	if a == b {
		return true
	}
	// Description, Example, and Examples are documentation-only and ignored.
	if a.Name != b.Name || a.In != b.In {
		return false
	}
	if a.Required != b.Required || a.Deprecated != b.Deprecated {
		return false
	}
	if a.Style != b.Style || a.AllowEmptyValue != b.AllowEmptyValue || a.AllowReserved != b.AllowReserved {
		return false
	}
	if !boolPtrEqual(a.Explode, b.Explode) {
		return false
	}
	if !schemaRefsEquivalent(a.Schema, b.Schema) {
		return false
	}
	return contentEquivalent(a.Content, b.Content)
}

func boolPtrEqual(a, b *bool) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func schemaRefsEquivalent(a, b *openapi3.SchemaRef) bool {
	if a == nil || b == nil {
		return a == b
	}
	if a.Ref != "" && a.Ref == b.Ref {
		return true
	}
	if a.Ref != b.Ref {
		return false
	}
	return schemasEquivalent(a.Value, b.Value)
}

func schemasEquivalent(a, b *openapi3.Schema) bool {
	if a == nil || b == nil {
		return a == b
	}
	if a == b {
		return true
	}
	left, err := marshalSchemaIgnoringDocs(a)
	if err != nil {
		return false
	}
	right, err := marshalSchemaIgnoringDocs(b)
	if err != nil {
		return false
	}
	return bytes.Equal(left, right)
}

func marshalSchemaIgnoringDocs(s *openapi3.Schema) ([]byte, error) {
	return stripSchemaDocs(s, make(map[*openapi3.Schema]*openapi3.Schema)).MarshalJSON()
}

// stripSchemaDocs returns a copy of s with documentation-only fields cleared
// so structural comparison can ignore description/example/title.
func stripSchemaDocs(s *openapi3.Schema, seen map[*openapi3.Schema]*openapi3.Schema) *openapi3.Schema {
	if s == nil {
		return nil
	}
	if prev, ok := seen[s]; ok {
		return prev
	}
	cp := *s
	out := &cp
	seen[s] = out
	out.Title = ""
	out.Description = ""
	out.Example = nil
	out.Examples = nil
	out.OneOf = stripSchemaRefsDocs(s.OneOf, seen)
	out.AnyOf = stripSchemaRefsDocs(s.AnyOf, seen)
	out.AllOf = stripSchemaRefsDocs(s.AllOf, seen)
	out.Not = stripSchemaRefDocs(s.Not, seen)
	out.Items = stripSchemaRefDocs(s.Items, seen)
	out.Properties = stripSchemasDocs(s.Properties, seen)
	out.AdditionalProperties = openapi3.AdditionalProperties{
		Has:    s.AdditionalProperties.Has,
		Schema: stripSchemaRefDocs(s.AdditionalProperties.Schema, seen),
	}
	out.PrefixItems = stripSchemaRefsDocs(s.PrefixItems, seen)
	out.Contains = stripSchemaRefDocs(s.Contains, seen)
	out.PatternProperties = stripSchemasDocs(s.PatternProperties, seen)
	out.DependentSchemas = stripSchemasDocs(s.DependentSchemas, seen)
	out.PropertyNames = stripSchemaRefDocs(s.PropertyNames, seen)
	out.If = stripSchemaRefDocs(s.If, seen)
	out.Then = stripSchemaRefDocs(s.Then, seen)
	out.Else = stripSchemaRefDocs(s.Else, seen)
	out.UnevaluatedItems = openapi3.BoolSchema{
		Has:    s.UnevaluatedItems.Has,
		Schema: stripSchemaRefDocs(s.UnevaluatedItems.Schema, seen),
	}
	out.UnevaluatedProperties = openapi3.BoolSchema{
		Has:    s.UnevaluatedProperties.Has,
		Schema: stripSchemaRefDocs(s.UnevaluatedProperties.Schema, seen),
	}
	return out
}

func stripSchemaRefDocs(ref *openapi3.SchemaRef, seen map[*openapi3.Schema]*openapi3.Schema) *openapi3.SchemaRef {
	if ref == nil {
		return nil
	}
	return &openapi3.SchemaRef{Ref: ref.Ref, Value: stripSchemaDocs(ref.Value, seen)}
}

func stripSchemaRefsDocs(refs openapi3.SchemaRefs, seen map[*openapi3.Schema]*openapi3.Schema) openapi3.SchemaRefs {
	if len(refs) == 0 {
		return refs
	}
	out := make(openapi3.SchemaRefs, len(refs))
	for i, r := range refs {
		out[i] = stripSchemaRefDocs(r, seen)
	}
	return out
}

func stripSchemasDocs(schemas openapi3.Schemas, seen map[*openapi3.Schema]*openapi3.Schema) openapi3.Schemas {
	if len(schemas) == 0 {
		return schemas
	}
	out := make(openapi3.Schemas, len(schemas))
	for k, v := range schemas {
		out[k] = stripSchemaRefDocs(v, seen)
	}
	return out
}

func contentEquivalent(a, b openapi3.Content) bool {
	if len(a) != len(b) {
		return len(a) == 0 && len(b) == 0
	}
	for k, av := range a {
		bv, ok := b[k]
		if !ok {
			return false
		}
		if av == nil || bv == nil {
			if av != bv {
				return false
			}
			continue
		}
		if !schemaRefsEquivalent(av.Schema, bv.Schema) {
			return false
		}
	}
	return true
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
	out.Responses = mergeComponentMap(base.Responses, gen.Responses)
	out.Parameters = mergeComponentMap(base.Parameters, gen.Parameters)
	out.RequestBodies = mergeComponentMap(base.RequestBodies, gen.RequestBodies)
	out.Headers = mergeComponentMap(base.Headers, gen.Headers)
	out.SecuritySchemes = mergeComponentMap(base.SecuritySchemes, gen.SecuritySchemes)
	out.Examples = mergeComponentMap(base.Examples, gen.Examples)
	out.Links = mergeComponentMap(base.Links, gen.Links)
	out.Callbacks = mergeComponentMap(base.Callbacks, gen.Callbacks)
	return &out
}

// mergeComponentMap keeps every base entry and lets generated values win on
// matching names, matching mergeSchemas' keep-and-overlay rule.
func mergeComponentMap[M ~map[string]V, V any](base, gen M) M {
	if len(base) == 0 {
		return gen
	}
	if len(gen) == 0 {
		return base
	}
	out := make(M, len(base)+len(gen))
	for k, v := range gen {
		out[k] = v
	}
	for k, v := range base {
		if _, ok := out[k]; !ok {
			out[k] = v
		}
	}
	return out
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
