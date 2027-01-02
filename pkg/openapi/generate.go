package openapi

import (
	"fmt"
	"log/slog"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/getkin/kin-openapi/openapi3"
)

// FromSpec converts an extracted route spec into an OpenAPI 3 document.
// Operation emission is unlimited (MaxOperations: 0).
func FromSpec(spec *extract.Spec) *openapi3.T {
	return FromSpecWithOptions(spec, 0).Document
}

// FromSpecWithOptions converts an extracted route spec into an OpenAPI 3
// document, optionally emitting only the first maxOperations unique valid
// operations after deterministic sorting and canonical path deduplication.
// maxOperations <= 0 means unlimited and preserves FromSpec behavior.
// Route include/exclude filters live on GenerateOptions and are applied by
// GenerateWithOptions, not this function.
func FromSpecWithOptions(spec *extract.Spec, maxOperations int) GenerateResult {
	return fromSpec(spec, maxOperations, nil, nil, nil)
}

func fromSpec(spec *extract.Spec, maxOperations int, include, exclude []routePattern, baseByShape map[string][]string) GenerateResult {
	if spec == nil {
		spec = &extract.Spec{}
	}
	title := spec.Title
	if title == "" {
		title = "API"
	}
	version := spec.Version
	if version == "" {
		version = "1.0.0"
	}

	doc := &openapi3.T{
		OpenAPI: Version303,
		Info: &openapi3.Info{
			Title:   title,
			Version: version,
		},
		Paths: openapi3.NewPaths(),
		Components: &openapi3.Components{
			Schemas:         make(openapi3.Schemas),
			SecuritySchemes: make(openapi3.SecuritySchemes),
		},
	}

	for _, s := range spec.SecuritySchemes {
		if s.Name == "" {
			continue
		}
		doc.Components.SecuritySchemes[s.Name] = &openapi3.SecuritySchemeRef{
			Value: toOpenAPISecurityScheme(s),
		}
	}

	for name, schema := range spec.Schemas {
		if schema == nil {
			continue
		}
		doc.Components.Schemas[name] = &openapi3.SchemaRef{Value: toOpenAPISchema(schema)}
	}

	routes := spec.Routes
	filteredOut := false
	if len(include) > 0 || len(exclude) > 0 {
		kept := filterRoutes(routes, include, exclude, baseByShape)
		filteredOut = len(kept) != len(routes)
		routes = kept
	}

	sorted := sortRoutes(routes)
	unique := uniqueValidOperations(sorted)
	filtering := len(include) > 0 || len(exclude) > 0
	if filtering {
		kept := make([]uniqueOperation, 0, len(unique))
		for _, op := range unique {
			if routeAllowedIdentities(op.route.Method, operationIdentitiesForFilter(op.canonical, op.route.Path, baseByShape), include, exclude) {
				kept = append(kept, op)
				continue
			}
			filteredOut = true
		}
		unique = kept
	}

	total := len(unique)

	truncated := maxOperations > 0 && total > maxOperations
	emitted := total
	if truncated {
		emitted = maxOperations
	}
	if truncated || filtering {
		for _, op := range unique[:emitted] {
			if doc.Paths.Value(op.canonical) == nil {
				doc.Paths.Set(op.canonical, &openapi3.PathItem{})
			}
			addRoute(doc, op.route)
		}
	} else {
		for _, route := range sorted {
			addRoute(doc, route)
		}
	}
	if truncated || filteredOut {
		pruneUnusedSchemas(doc)
	}
	ensureUniqueOperationIDs(doc)
	return GenerateResult{
		Document:           doc,
		TotalOperations:    total,
		EmittedOperations:  emitted,
		Truncated:          truncated,
		DocumentOperations: emitted,
		Warnings:           append([]string(nil), spec.Warnings...),
		sourcePathRemaps:   sourcePathRemapsFromOps(unique[:emitted]),
	}
}

// uniqueOperation is one canonical path+method after dedup. Order is first
// occurrence; route is the last duplicate so capped emission matches unlimited
// PathItem.SetOperation last-wins. canonical is the first occurrence's path key.
type uniqueOperation struct {
	route     extract.Route
	canonical string
}

// uniqueValidOperations returns the first occurrence of each unique canonical
// path+method pair, in sorted order, skipping methods that are not valid
// OpenAPI 3.0 PathItem operations. Later duplicates replace the stored route
// so the last duplicate's content wins.
func uniqueValidOperations(sorted []extract.Route) []uniqueOperation {
	scratch := &openapi3.T{Paths: openapi3.NewPaths()}
	seen := make(map[string]int, len(sorted))
	out := make([]uniqueOperation, 0, len(sorted))
	for _, route := range sorted {
		method := strings.ToUpper(route.Method)
		if !isOpenAPI30Method(method) {
			continue
		}
		path := route.Path
		if path == "" {
			path = "/"
		}
		canonical := canonicalPathKey(scratch, path)
		id := canonical + "\x00" + method
		if i, ok := seen[id]; ok {
			out[i].route = route
			continue
		}
		seen[id] = len(out)
		if scratch.Paths.Value(canonical) == nil {
			scratch.Paths.Set(canonical, &openapi3.PathItem{})
		}
		out = append(out, uniqueOperation{route: route, canonical: canonical})
	}
	return out
}

func addRoute(doc *openapi3.T, route extract.Route) {
	method := strings.ToUpper(route.Method)
	if !isOpenAPI30Method(method) {
		slog.Warn("skipping HTTP method not defined on OpenAPI 3.0 PathItem",
			"method", method,
			"path", route.Path,
		)
		return
	}

	path := route.Path
	if path == "" {
		path = "/"
	}
	canonical := canonicalPathKey(doc, path)
	item := doc.Paths.Value(canonical)
	if item == nil {
		item = &openapi3.PathItem{}
		doc.Paths.Set(canonical, item)
	}

	op := &openapi3.Operation{
		OperationID: operationID(route),
		Summary:     route.Summary,
		Description: route.Description,
		Responses:   openapi3.NewResponsesWithCapacity(len(route.Responses) + 1),
	}
	if route.Name != "" && op.Summary == "" {
		op.Summary = route.Name
	}
	if route.MethodDefaulted {
		method := route.Method
		if method == "" {
			method = http.MethodGet
		}
		note := fmt.Sprintf("HTTP method was not specified in source; defaulted to %s.", method)
		if op.Description == "" {
			op.Description = note
		} else {
			op.Description = op.Description + "\n\n" + note
		}
	}

	for _, p := range rewritePathParamNames(filterParamsToPathTemplate(route.Params, path), path, canonical) {
		op.Parameters = append(op.Parameters, paramRef(p))
	}
	if route.RequestBody != nil {
		op.RequestBody = bodyRef(route.RequestBody)
	}
	if len(route.Responses) == 0 {
		desc := "OK"
		op.Responses.Set("200", &openapi3.ResponseRef{
			Value: &openapi3.Response{Description: &desc},
		})
	}
	for _, resp := range route.Responses {
		op.Responses.Set(strconv.Itoa(resp.Status), responseRef(resp))
	}
	if sec := toOpenAPISecurity(route.Security); sec != nil {
		op.Security = sec
	}
	markGeneratedOperation(op, route)

	item.SetOperation(method, op)
	if route.Name != "" {
		markExplicitNamedRoute(doc, canonical, method)
	} else {
		unmarkExplicitNamedRoute(doc, canonical, method)
	}
}

const (
	extInferredSecurity = "x-endpointelf-inferred-security"
	extMatcherHeaders   = "x-endpointelf-matcher-headers"
)

func markGeneratedOperation(op *openapi3.Operation, route extract.Route) {
	if op == nil {
		return
	}
	if names := route.MatcherHeaders(); len(names) > 0 {
		if op.Extensions == nil {
			op.Extensions = map[string]any{}
		}
		op.Extensions[extMatcherHeaders] = names
	}
	if op.Security == nil {
		return
	}
	if op.Extensions == nil {
		op.Extensions = map[string]any{}
	}
	// Record inferred security as a marker that stores both the
	// operation's current Security pointer and a cloned value. In-place
	// edits fail the value comparison; replacing Security with a new
	// pointer (even of equal contents) fails pointer identity. Internal
	// clones must re-bind the pointer (see cloneOpenAPIDoc).
	op.Extensions[extInferredSecurity] = newInferredSecurityMarker(op.Security)
}

type inferredSecurityMarker struct {
	ptr *openapi3.SecurityRequirements
	val openapi3.SecurityRequirements
}

func newInferredSecurityMarker(sec *openapi3.SecurityRequirements) *inferredSecurityMarker {
	if sec == nil {
		return nil
	}
	return &inferredSecurityMarker{
		ptr: sec,
		val: cloneSecurityReqsValue(*sec),
	}
}

func cloneSecurityReqs(sec *openapi3.SecurityRequirements) *openapi3.SecurityRequirements {
	if sec == nil {
		return nil
	}
	out := cloneSecurityReqsValue(*sec)
	return &out
}

func cloneSecurityReqsValue(sec openapi3.SecurityRequirements) openapi3.SecurityRequirements {
	out := make(openapi3.SecurityRequirements, len(sec))
	for i, req := range sec {
		nreq := make(openapi3.SecurityRequirement, len(req))
		for k, v := range req {
			scopes := make([]string, len(v))
			copy(scopes, v)
			nreq[k] = scopes
		}
		out[i] = nreq
	}
	return out
}

func toOpenAPISecurityScheme(s extract.SecurityScheme) *openapi3.SecurityScheme {
	out := &openapi3.SecurityScheme{
		Type:        s.Type,
		Description: s.Description,
		Name:        s.HeaderName,
		In:          s.In,
		Scheme:      s.Scheme,
	}
	return out
}

func toOpenAPISecurity(reqs []extract.SecurityRequirement) *openapi3.SecurityRequirements {
	if len(reqs) == 0 {
		return nil
	}
	out := make(openapi3.SecurityRequirements, 0, len(reqs))
	for _, r := range reqs {
		item := openapi3.SecurityRequirement{}
		for k, v := range r {
			// Empty scopes must be a non-nil slice so JSON marshals as
			// {"bearerAuth": []} (OpenAPI 3.0). append([]string(nil), v...)
			// is nil when v is empty and marshals as null.
			scopes := make([]string, len(v))
			copy(scopes, v)
			item[k] = scopes
		}
		out = append(out, item)
	}
	return &out
}

func isOpenAPI30Method(method string) bool {
	switch method {
	case http.MethodGet, http.MethodPut, http.MethodPost, http.MethodDelete,
		http.MethodOptions, http.MethodHead, http.MethodPatch, http.MethodTrace:
		return true
	default:
		return false
	}
}

func sortRoutes(routes []extract.Route) []extract.Route {
	out := append([]extract.Route(nil), routes...)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Path != out[j].Path {
			return out[i].Path < out[j].Path
		}
		oi, oj := openAPIMethodOrder(out[i].Method), openAPIMethodOrder(out[j].Method)
		if oi != oj {
			return oi < oj
		}
		return out[i].Method < out[j].Method
	})
	return out
}

func openAPIMethodOrder(m string) int {
	switch strings.ToUpper(m) {
	case http.MethodGet:
		return 1
	case http.MethodHead:
		return 2
	case http.MethodPost:
		return 3
	case http.MethodPut:
		return 4
	case http.MethodPatch:
		return 5
	case http.MethodDelete:
		return 6
	case http.MethodOptions:
		return 7
	case http.MethodTrace:
		return 8
	default:
		return 50
	}
}

// canonicalPathKey returns the path key already stored on doc.Paths that has
// the same templated shape as path. kin-openapi Paths.Find treats
// "/files/{fileID}" and "/files/{id}" as equal, which would merge operations
// onto a path key whose placeholder names do not match the operation
// parameters. The first sorted route's template wins and later equivalent
// templates are rewritten to match it.
func canonicalPathKey(doc *openapi3.T, path string) string {
	if doc == nil || doc.Paths == nil {
		return path
	}
	if item := doc.Paths.Value(path); item != nil {
		return path
	}
	shape := templatedPathShape(path)
	if shape == "" {
		return path
	}
	match := ""
	for _, key := range doc.Paths.Keys() {
		if templatedPathShape(key) != shape {
			continue
		}
		if match == "" || key < match {
			match = key
		}
	}
	if match == "" {
		return path
	}
	return match
}

func templatedPathShape(path string) string {
	var b strings.Builder
	i := 0
	for i < len(path) {
		if path[i] != '{' {
			b.WriteByte(path[i])
			i++
			continue
		}
		end := strings.IndexByte(path[i:], '}')
		if end < 0 {
			b.WriteString(path[i:])
			break
		}
		b.WriteString("{}")
		i += end + 1
	}
	return b.String()
}

// pathTemplateNames returns the complete literal placeholder names in an
// OpenAPI path template. "{user:name}" contributes "user:name"; router
// regex splitting belongs in extract.pathTemplateParamNames.
func pathTemplateNames(path string) []string {
	var names []string
	i := 0
	for i < len(path) {
		if path[i] != '{' {
			i++
			continue
		}
		end := strings.IndexByte(path[i:], '}')
		if end < 0 {
			break
		}
		name := path[i+1 : i+end]
		if name != "" {
			names = append(names, name)
		}
		i += end + 1
	}
	return names
}

func pathParamNameMapping(fromPath, toPath string) map[string]string {
	if fromPath == toPath {
		return nil
	}
	from := pathTemplateNames(fromPath)
	to := pathTemplateNames(toPath)
	if len(from) != len(to) {
		return nil
	}
	mapping := make(map[string]string, len(from))
	for i, name := range from {
		if name != to[i] {
			mapping[name] = to[i]
		}
	}
	if len(mapping) == 0 {
		return nil
	}
	return mapping
}

// filterParamsToPathTemplate drops in:path parameters whose names are not
// placeholders in path. Query, header, and cookie parameters are unchanged.
func filterParamsToPathTemplate(params []extract.Param, path string) []extract.Param {
	if len(params) == 0 {
		return params
	}
	allowed := pathTemplateParamSet(path)
	out := make([]extract.Param, 0, len(params))
	skipped := false
	for _, p := range params {
		if p.In == extract.InPath || p.In == openapi3.ParameterInPath {
			if _, ok := allowed[p.Name]; !ok {
				skipped = true
				continue
			}
		}
		out = append(out, p)
	}
	if !skipped {
		return params
	}
	return out
}

func pathTemplateParamSet(path string) map[string]struct{} {
	names := pathTemplateNames(path)
	out := make(map[string]struct{}, len(names))
	for _, name := range names {
		if name != "" {
			out[name] = struct{}{}
		}
	}
	return out
}

func rewritePathParamNames(params []extract.Param, fromPath, toPath string) []extract.Param {
	mapping := pathParamNameMapping(fromPath, toPath)
	if len(mapping) == 0 || len(params) == 0 {
		return params
	}
	out := make([]extract.Param, 0, len(params))
	seen := make(map[string]int, len(params))
	for _, p := range params {
		if p.In == extract.InPath || p.In == openapi3.ParameterInPath {
			if next, ok := mapping[p.Name]; ok {
				p.Name = next
			}
		}
		key := p.In + "\x00" + p.Name
		if i, ok := seen[key]; ok {
			if out[i].Pattern == "" && p.Pattern != "" {
				out[i].Pattern = p.Pattern
			}
			if out[i].Schema == nil {
				out[i].Schema = p.Schema
			}
			out[i].Required = out[i].Required || p.Required
			continue
		}
		seen[key] = len(out)
		out = append(out, p)
	}
	return out
}

func operationID(route extract.Route) string {
	if route.Name != "" {
		return sanitizeOpID(route.Name)
	}
	var b strings.Builder
	b.WriteString(strings.ToLower(route.Method))
	for _, r := range route.Path {
		switch {
		case r == '/' || r == '-' || r == '.':
			// skip separators; next letter is capitalized by word breaks
		case r == '{' || r == '}':
			// skip
		default:
			b.WriteRune(r)
		}
	}
	// Produce getUsersId from GET /users/{id}
	parts := strings.FieldsFunc(route.Path, func(r rune) bool {
		return r == '/' || r == '-' || r == '.' || r == '{' || r == '}'
	})
	b.Reset()
	b.WriteString(strings.ToLower(route.Method))
	for _, part := range parts {
		if part == "" {
			continue
		}
		b.WriteString(exportIdent(part))
	}
	id := b.String()
	if id == "" {
		return strings.ToLower(route.Method) + "Root"
	}
	return sanitizeOpID(id)
}

func sanitizeOpID(s string) string {
	var b strings.Builder
	for i, r := range s {
		if r == '_' || r == '-' || r == '.' {
			continue
		}
		if i == 0 && r >= '0' && r <= '9' {
			b.WriteByte('N')
		}
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	out := b.String()
	if out == "" {
		return "op"
	}
	return out
}

func exportIdent(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func paramRef(p extract.Param) *openapi3.ParameterRef {
	schema := toOpenAPISchema(p.Schema)
	if p.Pattern != "" {
		if schema == nil {
			schema = openapi3.NewStringSchema()
		}
		if schema.Pattern == "" {
			schema.Pattern = p.Pattern
		}
	}
	in := p.In
	if in == "" {
		in = openapi3.ParameterInQuery
	}
	required := p.Required
	if in == openapi3.ParameterInPath {
		required = true
	}
	param := &openapi3.Parameter{
		Name:     p.Name,
		In:       in,
		Required: required,
		Schema:   &openapi3.SchemaRef{Value: schema},
	}
	if p.Example != "" {
		param.Example = p.Example
		param.Description = p.Example
	}
	return &openapi3.ParameterRef{Value: param}
}

func bodyRef(body *extract.Body) *openapi3.RequestBodyRef {
	return &openapi3.RequestBodyRef{
		Value: &openapi3.RequestBody{
			Required: body.Required,
			Content:  bodyContentMap(body),
		},
	}
}

func bodyContentMap(body *extract.Body) openapi3.Content {
	ct := body.ContentType
	if ct == "" {
		ct = "application/json"
	}
	content := openapi3.NewContent()
	content[ct] = mediaType(body)
	for _, alt := range body.Alternates {
		if alt == nil {
			continue
		}
		altCT := alt.ContentType
		if altCT == "" {
			altCT = "application/json"
		}
		if _, exists := content[altCT]; exists {
			continue
		}
		content[altCT] = mediaType(alt)
	}
	return content
}

func responseRef(resp extract.Response) *openapi3.ResponseRef {
	desc := resp.Description
	if desc == "" {
		desc = http.StatusText(resp.Status)
		if desc == "" {
			desc = "Response"
		}
	}
	out := &openapi3.Response{Description: &desc}
	if len(resp.Headers) > 0 {
		out.Headers = make(openapi3.Headers, len(resp.Headers))
		for _, h := range resp.Headers {
			out.Headers[h.Name] = &openapi3.HeaderRef{
				Value: &openapi3.Header{
					Parameter: openapi3.Parameter{
						Description: h.Description,
						Schema:      &openapi3.SchemaRef{Value: toOpenAPISchema(h.Schema)},
					},
				},
			}
		}
	}
	if resp.Body != nil {
		out.Content = bodyContentMap(resp.Body)
	}
	return &openapi3.ResponseRef{Value: out}
}

func toOpenAPISchema(s *extract.Schema) *openapi3.Schema {
	if s == nil {
		return openapi3.NewSchema()
	}
	if s.Ref != "" {
		// Callers that need a $ref should use schemaRef.
		// Inline fallback: empty object pointing at the component via extension.
		out := openapi3.NewObjectSchema()
		return out
	}
	out := openapi3.NewSchema()
	if s.Type != "" {
		out.Type = &openapi3.Types{s.Type}
	}
	out.Format = s.Format
	out.Description = s.Description
	out.Pattern = s.Pattern
	out.Nullable = s.Nullable
	out.Example = s.Example
	if s.Items != nil {
		out.Items = schemaRef(s.Items)
	}
	if len(s.Properties) > 0 {
		out.Properties = make(openapi3.Schemas, len(s.Properties))
		for _, p := range s.Properties {
			out.Properties[p.Name] = schemaRef(p.Schema)
		}
	}
	if len(s.Required) > 0 {
		out.Required = append([]string(nil), s.Required...)
	}
	if s.Additional != nil {
		out.AdditionalProperties = openapi3.AdditionalProperties{
			Schema: schemaRef(s.Additional),
		}
	}
	if len(s.OneOf) > 0 {
		out.OneOf = make(openapi3.SchemaRefs, 0, len(s.OneOf))
		for _, o := range s.OneOf {
			out.OneOf = append(out.OneOf, schemaRef(o))
		}
	}
	if len(s.AnyOf) > 0 {
		out.AnyOf = make(openapi3.SchemaRefs, 0, len(s.AnyOf))
		for _, o := range s.AnyOf {
			out.AnyOf = append(out.AnyOf, schemaRef(o))
		}
	}
	return out
}

func mediaType(body *extract.Body) *openapi3.MediaType {
	if body == nil {
		return &openapi3.MediaType{}
	}
	mt := &openapi3.MediaType{
		Schema: schemaRef(body.Schema),
	}
	if body.Example != nil {
		mt.Example = body.Example
	}
	return mt
}

func schemaRef(s *extract.Schema) *openapi3.SchemaRef {
	if s == nil {
		return &openapi3.SchemaRef{Value: openapi3.NewSchema()}
	}
	if s.Ref != "" {
		ref := &openapi3.SchemaRef{Ref: componentRef(s.Ref)}
		if s.Nullable {
			// Preserve nullability for 3.1 conversion. The YAML writer still
			// emits a bare $ref in 3.0 mode, matching existing fixtures.
			ref.Value = &openapi3.Schema{Nullable: true}
		}
		return ref
	}
	return &openapi3.SchemaRef{Value: toOpenAPISchema(s)}
}

func componentRef(name string) string {
	if strings.HasPrefix(name, "#/") {
		return name
	}
	return fmt.Sprintf("#/components/schemas/%s", name)
}
