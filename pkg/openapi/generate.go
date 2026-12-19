package openapi

import (
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/getkin/kin-openapi/openapi3"
)

// FromSpec converts an extracted route spec into an OpenAPI 3 document.
func FromSpec(spec *extract.Spec) *openapi3.T {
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
		OpenAPI: "3.0.3",
		Info: &openapi3.Info{
			Title:   title,
			Version: version,
		},
		Paths: openapi3.NewPaths(),
		Components: &openapi3.Components{
			Schemas: make(openapi3.Schemas),
		},
	}

	for name, schema := range spec.Schemas {
		if schema == nil {
			continue
		}
		doc.Components.Schemas[name] = &openapi3.SchemaRef{Value: toOpenAPISchema(schema)}
	}

	for _, route := range spec.Routes {
		addRoute(doc, route)
	}
	return doc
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
	item := doc.Paths.Find(path)
	if item == nil {
		item = &openapi3.PathItem{}
		doc.Paths.Set(path, item)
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
		note := "HTTP method was not specified in source; defaulted to GET."
		if op.Description == "" {
			op.Description = note
		} else {
			op.Description = op.Description + "\n\n" + note
		}
	}

	for _, p := range route.Params {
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

	item.SetOperation(method, op)
}

// isOpenAPI30Method reports whether method is a PathItem field in OpenAPI 3.0.
// CONNECT is not defined by the spec (kin-openapi stores it, but writing it
// would produce a document that is not valid OpenAPI 3.0).
func isOpenAPI30Method(method string) bool {
	switch method {
	case http.MethodGet, http.MethodPut, http.MethodPost, http.MethodDelete,
		http.MethodOptions, http.MethodHead, http.MethodPatch, http.MethodTrace:
		return true
	default:
		return false
	}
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
		schema.Pattern = p.Pattern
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
	ct := body.ContentType
	if ct == "" {
		ct = "application/json"
	}
	content := openapi3.NewContent()
	content[ct] = mediaType(body)
	return &openapi3.RequestBodyRef{
		Value: &openapi3.RequestBody{
			Required: body.Required,
			Content:  content,
		},
	}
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
		ct := resp.Body.ContentType
		if ct == "" {
			ct = "application/json"
		}
		out.Content = openapi3.NewContent()
		out.Content[ct] = mediaType(resp.Body)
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
		return &openapi3.SchemaRef{Ref: componentRef(s.Ref)}
	}
	return &openapi3.SchemaRef{Value: toOpenAPISchema(s)}
}

func componentRef(name string) string {
	if strings.HasPrefix(name, "#/") {
		return name
	}
	return fmt.Sprintf("#/components/schemas/%s", name)
}
