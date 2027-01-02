package openapi

import (
	"maps"

	"github.com/getkin/kin-openapi/openapi3"
)

// cloneOpenAPIDoc returns a deep copy of doc. Schema, path item, operation,
// request body, response, parameter, and header values are interned so cycles
// are preserved. Ref wrappers are always copied so later $ref rewrites cannot
// leak into the original document.
func cloneOpenAPIDoc(doc *openapi3.T) *openapi3.T {
	if doc == nil {
		return nil
	}
	c := newDocCloner()
	out := *doc
	out.Components = c.components(doc.Components)
	out.Paths = c.paths(doc.Paths)
	if len(doc.Webhooks) > 0 {
		out.Webhooks = make(map[string]*openapi3.PathItem, len(doc.Webhooks))
		for k, v := range doc.Webhooks {
			out.Webhooks[k] = c.pathItem(v)
		}
	}
	cloned := &out
	copyExplicitNamedRouteIDs(doc, cloned)
	return cloned
}

type docCloner struct {
	seenSchemas    map[*openapi3.Schema]*openapi3.Schema
	seenPathItems  map[*openapi3.PathItem]*openapi3.PathItem
	seenOps        map[*openapi3.Operation]*openapi3.Operation
	seenReqBodies  map[*openapi3.RequestBody]*openapi3.RequestBody
	seenResponses  map[*openapi3.Response]*openapi3.Response
	seenParams     map[*openapi3.Parameter]*openapi3.Parameter
	seenHeaders    map[*openapi3.Header]*openapi3.Header
	seenExamples   map[*openapi3.Example]*openapi3.Example
	seenCallbacks  map[*openapi3.Callback]*openapi3.Callback
	seenLinks      map[*openapi3.Link]*openapi3.Link
	seenMediaTypes map[*openapi3.MediaType]*openapi3.MediaType
	seenEncodings  map[*openapi3.Encoding]*openapi3.Encoding
}

func newDocCloner() *docCloner {
	return &docCloner{
		seenSchemas:    map[*openapi3.Schema]*openapi3.Schema{},
		seenPathItems:  map[*openapi3.PathItem]*openapi3.PathItem{},
		seenOps:        map[*openapi3.Operation]*openapi3.Operation{},
		seenReqBodies:  map[*openapi3.RequestBody]*openapi3.RequestBody{},
		seenResponses:  map[*openapi3.Response]*openapi3.Response{},
		seenParams:     map[*openapi3.Parameter]*openapi3.Parameter{},
		seenHeaders:    map[*openapi3.Header]*openapi3.Header{},
		seenExamples:   map[*openapi3.Example]*openapi3.Example{},
		seenCallbacks:  map[*openapi3.Callback]*openapi3.Callback{},
		seenLinks:      map[*openapi3.Link]*openapi3.Link{},
		seenMediaTypes: map[*openapi3.MediaType]*openapi3.MediaType{},
		seenEncodings:  map[*openapi3.Encoding]*openapi3.Encoding{},
	}
}

func (c *docCloner) components(in *openapi3.Components) *openapi3.Components {
	if in == nil {
		return nil
	}
	out := *in
	out.Schemas = c.schemaMap(in.Schemas)
	out.Parameters = c.parameterRefMap(in.Parameters)
	out.Headers = c.headerRefMap(in.Headers)
	out.RequestBodies = c.requestBodyRefMap(in.RequestBodies)
	out.Responses = c.responseRefMap(in.Responses)
	out.Examples = c.exampleRefMap(in.Examples)
	out.Links = c.linkRefMap(in.Links)
	out.Callbacks = c.callbackRefMap(in.Callbacks)
	out.SecuritySchemes = maps.Clone(in.SecuritySchemes)
	return &out
}

func (c *docCloner) paths(in *openapi3.Paths) *openapi3.Paths {
	if in == nil {
		return nil
	}
	out := openapi3.NewPathsWithCapacity(in.Len())
	out.Extensions = in.Extensions
	out.Origin = cloneOrigin(in.Origin)
	for _, k := range pathKeysInOrder(in) {
		out.Set(k, c.pathItem(in.Value(k)))
	}
	return out
}

func (c *docCloner) pathItem(in *openapi3.PathItem) *openapi3.PathItem {
	if in == nil {
		return nil
	}
	if prev, ok := c.seenPathItems[in]; ok {
		return prev
	}
	out := *in
	c.seenPathItems[in] = &out
	out.Parameters = c.parameters(in.Parameters)
	out.Connect = c.operation(in.Connect)
	out.Delete = c.operation(in.Delete)
	out.Get = c.operation(in.Get)
	out.Head = c.operation(in.Head)
	out.Options = c.operation(in.Options)
	out.Patch = c.operation(in.Patch)
	out.Post = c.operation(in.Post)
	out.Put = c.operation(in.Put)
	out.Trace = c.operation(in.Trace)
	out.Query = c.operation(in.Query)
	if len(in.AdditionalOperations) > 0 {
		out.AdditionalOperations = make(map[string]*openapi3.Operation, len(in.AdditionalOperations))
		for k, v := range in.AdditionalOperations {
			out.AdditionalOperations[k] = c.operation(v)
		}
	}
	return &out
}

func (c *docCloner) operation(in *openapi3.Operation) *openapi3.Operation {
	if in == nil {
		return nil
	}
	if prev, ok := c.seenOps[in]; ok {
		return prev
	}
	out := *in
	c.seenOps[in] = &out
	out.Extensions = maps.Clone(in.Extensions)
	out.Parameters = c.parameters(in.Parameters)
	out.RequestBody = c.requestBodyRef(in.RequestBody)
	out.Responses = c.responses(in.Responses)
	out.Callbacks = c.callbackRefMap(in.Callbacks)
	if m, ok := out.Extensions[extInferredSecurity].(*inferredSecurityMarker); ok && m != nil {
		stillInferred := isInferredOperation(in)
		if out.Security != nil {
			out.Security = cloneSecurityReqs(out.Security)
		}
		if stillInferred {
			cp := *m
			cp.ptr = out.Security
			if out.Security != nil {
				cp.val = cloneSecurityReqsValue(*out.Security)
			}
			out.Extensions[extInferredSecurity] = &cp
		} else {
			delete(out.Extensions, extInferredSecurity)
		}
	}
	return &out
}

func (c *docCloner) responses(in *openapi3.Responses) *openapi3.Responses {
	if in == nil {
		return nil
	}
	out := openapi3.NewResponsesWithCapacity(in.Len())
	out.Extensions = in.Extensions
	out.Origin = in.Origin
	for _, k := range in.Keys() {
		out.Set(k, c.responseRef(in.Value(k)))
	}
	return out
}

func (c *docCloner) parameters(in openapi3.Parameters) openapi3.Parameters {
	if in == nil {
		return nil
	}
	out := make(openapi3.Parameters, len(in))
	for i, p := range in {
		out[i] = c.parameterRef(p)
	}
	return out
}

func (c *docCloner) schemaMap(in openapi3.Schemas) openapi3.Schemas {
	if in == nil {
		return nil
	}
	out := make(openapi3.Schemas, len(in))
	for k, v := range in {
		out[k] = c.schemaRef(v)
	}
	return out
}

func (c *docCloner) schemaRefs(in openapi3.SchemaRefs) openapi3.SchemaRefs {
	if in == nil {
		return nil
	}
	out := make(openapi3.SchemaRefs, len(in))
	for i, v := range in {
		out[i] = c.schemaRef(v)
	}
	return out
}

func (c *docCloner) schemaRef(in *openapi3.SchemaRef) *openapi3.SchemaRef {
	if in == nil {
		return nil
	}
	out := *in
	out.Value = c.schema(in.Value)
	return &out
}

func (c *docCloner) schema(in *openapi3.Schema) *openapi3.Schema {
	if in == nil {
		return nil
	}
	if prev, ok := c.seenSchemas[in]; ok {
		return prev
	}
	out := *in
	c.seenSchemas[in] = &out
	if in.Type != nil {
		t := append(openapi3.Types(nil), (*in.Type)...)
		out.Type = &t
	}
	if in.Required != nil {
		out.Required = append([]string(nil), in.Required...)
	}
	if in.Enum != nil {
		out.Enum = append([]any(nil), in.Enum...)
	}
	if in.Examples != nil {
		out.Examples = append([]any(nil), in.Examples...)
	}
	out.OneOf = c.schemaRefs(in.OneOf)
	out.AnyOf = c.schemaRefs(in.AnyOf)
	out.AllOf = c.schemaRefs(in.AllOf)
	out.Not = c.schemaRef(in.Not)
	out.Items = c.schemaRef(in.Items)
	out.Properties = c.schemaMap(in.Properties)
	out.AdditionalProperties = openapi3.AdditionalProperties{
		Has:    in.AdditionalProperties.Has,
		Schema: c.schemaRef(in.AdditionalProperties.Schema),
	}
	out.PrefixItems = c.schemaRefs(in.PrefixItems)
	out.Contains = c.schemaRef(in.Contains)
	out.PatternProperties = c.schemaMap(in.PatternProperties)
	out.DependentSchemas = c.schemaMap(in.DependentSchemas)
	out.PropertyNames = c.schemaRef(in.PropertyNames)
	out.UnevaluatedItems = openapi3.BoolSchema{
		Has:    in.UnevaluatedItems.Has,
		Schema: c.schemaRef(in.UnevaluatedItems.Schema),
	}
	out.UnevaluatedProperties = openapi3.BoolSchema{
		Has:    in.UnevaluatedProperties.Has,
		Schema: c.schemaRef(in.UnevaluatedProperties.Schema),
	}
	out.If = c.schemaRef(in.If)
	out.Then = c.schemaRef(in.Then)
	out.Else = c.schemaRef(in.Else)
	out.Defs = c.schemaMap(in.Defs)
	out.ContentSchema = c.schemaRef(in.ContentSchema)
	if in.Discriminator != nil {
		d := *in.Discriminator
		if in.Discriminator.Mapping != nil {
			d.Mapping = maps.Clone(in.Discriminator.Mapping)
		}
		out.Discriminator = &d
	}
	if in.DependentRequired != nil {
		out.DependentRequired = make(map[string][]string, len(in.DependentRequired))
		for k, v := range in.DependentRequired {
			out.DependentRequired[k] = append([]string(nil), v...)
		}
	}
	return &out
}

func (c *docCloner) requestBodyRef(in *openapi3.RequestBodyRef) *openapi3.RequestBodyRef {
	if in == nil {
		return nil
	}
	out := *in
	out.Value = c.requestBody(in.Value)
	return &out
}

func (c *docCloner) requestBody(in *openapi3.RequestBody) *openapi3.RequestBody {
	if in == nil {
		return nil
	}
	if prev, ok := c.seenReqBodies[in]; ok {
		return prev
	}
	out := *in
	c.seenReqBodies[in] = &out
	out.Content = c.content(in.Content)
	return &out
}

func (c *docCloner) responseRef(in *openapi3.ResponseRef) *openapi3.ResponseRef {
	if in == nil {
		return nil
	}
	out := *in
	out.Value = c.response(in.Value)
	return &out
}

func (c *docCloner) response(in *openapi3.Response) *openapi3.Response {
	if in == nil {
		return nil
	}
	if prev, ok := c.seenResponses[in]; ok {
		return prev
	}
	out := *in
	c.seenResponses[in] = &out
	out.Content = c.content(in.Content)
	out.Headers = c.headerRefMap(in.Headers)
	out.Links = c.linkRefMap(in.Links)
	return &out
}

func (c *docCloner) parameterRef(in *openapi3.ParameterRef) *openapi3.ParameterRef {
	if in == nil {
		return nil
	}
	out := *in
	out.Value = c.parameter(in.Value)
	return &out
}

func (c *docCloner) parameter(in *openapi3.Parameter) *openapi3.Parameter {
	if in == nil {
		return nil
	}
	if prev, ok := c.seenParams[in]; ok {
		return prev
	}
	out := *in
	c.seenParams[in] = &out
	out.Schema = c.schemaRef(in.Schema)
	out.Content = c.content(in.Content)
	out.Examples = c.exampleRefMap(in.Examples)
	return &out
}

func (c *docCloner) headerRef(in *openapi3.HeaderRef) *openapi3.HeaderRef {
	if in == nil {
		return nil
	}
	out := *in
	out.Value = c.header(in.Value)
	return &out
}

func (c *docCloner) header(in *openapi3.Header) *openapi3.Header {
	if in == nil {
		return nil
	}
	if prev, ok := c.seenHeaders[in]; ok {
		return prev
	}
	out := *in
	c.seenHeaders[in] = &out
	out.Schema = c.schemaRef(in.Schema)
	out.Content = c.content(in.Content)
	out.Examples = c.exampleRefMap(in.Examples)
	return &out
}

func (c *docCloner) exampleRef(in *openapi3.ExampleRef) *openapi3.ExampleRef {
	if in == nil {
		return nil
	}
	out := *in
	out.Value = c.example(in.Value)
	return &out
}

func (c *docCloner) example(in *openapi3.Example) *openapi3.Example {
	if in == nil {
		return nil
	}
	if prev, ok := c.seenExamples[in]; ok {
		return prev
	}
	out := *in
	c.seenExamples[in] = &out
	return &out
}

func (c *docCloner) callbackRef(in *openapi3.CallbackRef) *openapi3.CallbackRef {
	if in == nil {
		return nil
	}
	out := *in
	out.Value = c.callback(in.Value)
	return &out
}

func (c *docCloner) callback(in *openapi3.Callback) *openapi3.Callback {
	if in == nil {
		return nil
	}
	if prev, ok := c.seenCallbacks[in]; ok {
		return prev
	}
	out := openapi3.NewCallbackWithCapacity(in.Len())
	c.seenCallbacks[in] = out
	out.Extensions = in.Extensions
	out.Origin = in.Origin
	for _, k := range in.Keys() {
		out.Set(k, c.pathItem(in.Value(k)))
	}
	return out
}

func (c *docCloner) linkRef(in *openapi3.LinkRef) *openapi3.LinkRef {
	if in == nil {
		return nil
	}
	out := *in
	out.Value = c.link(in.Value)
	return &out
}

func (c *docCloner) link(in *openapi3.Link) *openapi3.Link {
	if in == nil {
		return nil
	}
	if prev, ok := c.seenLinks[in]; ok {
		return prev
	}
	out := *in
	c.seenLinks[in] = &out
	if in.Parameters != nil {
		out.Parameters = maps.Clone(in.Parameters)
	}
	return &out
}

func (c *docCloner) content(in openapi3.Content) openapi3.Content {
	if in == nil {
		return nil
	}
	out := make(openapi3.Content, len(in))
	for k, v := range in {
		out[k] = c.mediaType(v)
	}
	return out
}

func (c *docCloner) mediaType(in *openapi3.MediaType) *openapi3.MediaType {
	if in == nil {
		return nil
	}
	if prev, ok := c.seenMediaTypes[in]; ok {
		return prev
	}
	out := *in
	c.seenMediaTypes[in] = &out
	out.Schema = c.schemaRef(in.Schema)
	out.ItemSchema = c.schemaRef(in.ItemSchema)
	out.Examples = c.exampleRefMap(in.Examples)
	out.Encoding = c.encodingMap(in.Encoding)
	return &out
}

func (c *docCloner) encodingMap(in openapi3.Encodings) openapi3.Encodings {
	if in == nil {
		return nil
	}
	out := make(openapi3.Encodings, len(in))
	for k, v := range in {
		out[k] = c.encoding(v)
	}
	return out
}

func (c *docCloner) encoding(in *openapi3.Encoding) *openapi3.Encoding {
	if in == nil {
		return nil
	}
	if prev, ok := c.seenEncodings[in]; ok {
		return prev
	}
	out := *in
	c.seenEncodings[in] = &out
	out.Headers = c.headerRefMap(in.Headers)
	return &out
}

func (c *docCloner) parameterRefMap(in openapi3.ParametersMap) openapi3.ParametersMap {
	if in == nil {
		return nil
	}
	out := make(openapi3.ParametersMap, len(in))
	for k, v := range in {
		out[k] = c.parameterRef(v)
	}
	return out
}

func (c *docCloner) headerRefMap(in openapi3.Headers) openapi3.Headers {
	if in == nil {
		return nil
	}
	out := make(openapi3.Headers, len(in))
	for k, v := range in {
		out[k] = c.headerRef(v)
	}
	return out
}

func (c *docCloner) requestBodyRefMap(in openapi3.RequestBodies) openapi3.RequestBodies {
	if in == nil {
		return nil
	}
	out := make(openapi3.RequestBodies, len(in))
	for k, v := range in {
		out[k] = c.requestBodyRef(v)
	}
	return out
}

func (c *docCloner) responseRefMap(in openapi3.ResponseBodies) openapi3.ResponseBodies {
	if in == nil {
		return nil
	}
	out := make(openapi3.ResponseBodies, len(in))
	for k, v := range in {
		out[k] = c.responseRef(v)
	}
	return out
}

func (c *docCloner) exampleRefMap(in openapi3.Examples) openapi3.Examples {
	if in == nil {
		return nil
	}
	out := make(openapi3.Examples, len(in))
	for k, v := range in {
		out[k] = c.exampleRef(v)
	}
	return out
}

func (c *docCloner) linkRefMap(in openapi3.Links) openapi3.Links {
	if in == nil {
		return nil
	}
	out := make(openapi3.Links, len(in))
	for k, v := range in {
		out[k] = c.linkRef(v)
	}
	return out
}

func (c *docCloner) callbackRefMap(in openapi3.Callbacks) openapi3.Callbacks {
	if in == nil {
		return nil
	}
	out := make(openapi3.Callbacks, len(in))
	for k, v := range in {
		out[k] = c.callbackRef(v)
	}
	return out
}
