package openapi

import (
	"github.com/getkin/kin-openapi/openapi3"
)

// rebindLocalComponentRefs points local component $refs in doc at the merged
// component targets. Wrappers and containers are copied when they still share
// pointers with an input document so neither input is mutated. Schema cycles
// are preserved.
func rebindLocalComponentRefs(doc *openapi3.T, origins *paramRefOrigins) {
	if doc == nil || doc.Components == nil {
		return
	}
	w := newComponentRebinder(doc.Components)
	w.origins = origins
	comps, compsChanged := w.components(doc.Components)
	if compsChanged {
		doc.Components = comps
		w.comps = comps
	}
	if doc.Paths != nil {
		for _, path := range append([]string(nil), doc.Paths.Keys()...) {
			item := doc.Paths.Value(path)
			if next := w.pathItem(item); next != item {
				doc.Paths.Set(path, next)
			}
		}
	}
	if len(doc.Webhooks) > 0 {
		changed := false
		out := make(map[string]*openapi3.PathItem, len(doc.Webhooks))
		for k, v := range doc.Webhooks {
			next := w.pathItem(v)
			out[k] = next
			if next != v {
				changed = true
			}
		}
		if changed {
			doc.Webhooks = out
		}
	}
}

type componentRebinder struct {
	comps        *openapi3.Components
	origins      *paramRefOrigins
	seenSchema   map[*openapi3.Schema]*openapi3.Schema
	walking      map[*openapi3.Schema]struct{}
	seenPathItem map[*openapi3.PathItem]*openapi3.PathItem
	seenOp       map[*openapi3.Operation]*openapi3.Operation
	seenCallback map[*openapi3.Callback]*openapi3.Callback
}

func newComponentRebinder(comps *openapi3.Components) *componentRebinder {
	return &componentRebinder{
		comps:        comps,
		seenSchema:   map[*openapi3.Schema]*openapi3.Schema{},
		walking:      map[*openapi3.Schema]struct{}{},
		seenPathItem: map[*openapi3.PathItem]*openapi3.PathItem{},
		seenOp:       map[*openapi3.Operation]*openapi3.Operation{},
		seenCallback: map[*openapi3.Callback]*openapi3.Callback{},
	}
}

func (w *componentRebinder) components(in *openapi3.Components) (*openapi3.Components, bool) {
	if in == nil {
		return in, false
	}
	schemas, sChanged := w.schemaMap(in.Schemas)
	params, pChanged := w.parameterRefMap(in.Parameters)
	headers, hChanged := w.headerRefMap(in.Headers)
	bodies, bChanged := w.requestBodyRefMap(in.RequestBodies)
	resps, rChanged := w.responseRefMap(in.Responses)
	if !sChanged && !pChanged && !hChanged && !bChanged && !rChanged {
		return in, false
	}
	out := *in
	out.Schemas = schemas
	out.Parameters = params
	out.Headers = headers
	out.RequestBodies = bodies
	out.Responses = resps
	return &out, true
}

func (w *componentRebinder) pathItem(in *openapi3.PathItem) *openapi3.PathItem {
	if in == nil {
		return nil
	}
	if prev, ok := w.seenPathItem[in]; ok {
		return prev
	}
	w.seenPathItem[in] = in
	params, pChanged := w.parameters(in.Parameters)
	changed := pChanged
	type opPair struct {
		method string
		op     *openapi3.Operation
	}
	var ops []opPair
	for method, op := range in.Operations() {
		next := w.operation(op)
		ops = append(ops, opPair{method, next})
		if next != op {
			changed = true
		}
	}
	if !changed {
		return in
	}
	out := *in
	out.Parameters = params
	out.Get, out.Put, out.Post, out.Delete = nil, nil, nil, nil
	out.Options, out.Head, out.Patch, out.Trace = nil, nil, nil, nil
	out.Query = nil
	out.AdditionalOperations = nil
	for _, p := range ops {
		out.SetOperation(p.method, p.op)
	}
	w.seenPathItem[in] = &out
	return &out
}

func (w *componentRebinder) operation(in *openapi3.Operation) *openapi3.Operation {
	if in == nil {
		return nil
	}
	if prev, ok := w.seenOp[in]; ok {
		return prev
	}
	w.seenOp[in] = in
	params, pChanged := w.parameters(in.Parameters)
	body, bChanged := w.requestBodyRef(in.RequestBody)
	resps, rChanged := w.responses(in.Responses)
	cbs, cChanged := w.callbackRefMap(in.Callbacks)
	if !pChanged && !bChanged && !rChanged && !cChanged {
		return in
	}
	out := *in
	out.Parameters = params
	out.RequestBody = body
	out.Responses = resps
	out.Callbacks = cbs
	w.seenOp[in] = &out
	return &out
}

func (w *componentRebinder) responses(in *openapi3.Responses) (*openapi3.Responses, bool) {
	if in == nil {
		return in, false
	}
	changed := false
	type pair struct {
		status string
		ref    *openapi3.ResponseRef
	}
	pairs := make([]pair, 0, in.Len())
	for _, status := range in.Keys() {
		next, c := w.responseRef(in.Value(status))
		if c {
			changed = true
		}
		pairs = append(pairs, pair{status, next})
	}
	if !changed {
		return in, false
	}
	out := openapi3.NewResponsesWithCapacity(len(pairs))
	out.Extensions = in.Extensions
	out.Origin = in.Origin
	for _, p := range pairs {
		out.Set(p.status, p.ref)
	}
	return out, true
}

func (w *componentRebinder) parameters(in openapi3.Parameters) (openapi3.Parameters, bool) {
	if len(in) == 0 {
		return in, false
	}
	out := make(openapi3.Parameters, len(in))
	changed := false
	for i, p := range in {
		next, c := w.parameterRef(p)
		out[i] = next
		if c {
			changed = true
		}
	}
	if !changed {
		return in, false
	}
	return out, true
}

func (w *componentRebinder) schemaRef(in *openapi3.SchemaRef) (*openapi3.SchemaRef, bool) {
	if in == nil {
		return nil, false
	}
	if name, ok := localComponentName(in.Ref, "schemas"); ok && w.comps != nil {
		if target := w.comps.Schemas[name]; target != nil && target.Value != nil && in.Value != nil {
			want := target.Value
			if copied, ok := w.seenSchema[want]; ok {
				want = copied
			}
			if in.Value != want {
				return w.copySchemaRef(in, want), true
			}
		}
		return in, false
	}
	nextVal, valChanged := w.schema(in.Value)
	if !valChanged {
		return in, false
	}
	return w.copySchemaRef(in, nextVal), true
}

func (w *componentRebinder) copySchemaRef(in *openapi3.SchemaRef, value *openapi3.Schema) *openapi3.SchemaRef {
	out := *in
	out.Value = value
	cp := &out
	if w != nil {
		w.origins.adoptSchema(in, cp)
	}
	return cp
}

func (w *componentRebinder) schema(in *openapi3.Schema) (*openapi3.Schema, bool) {
	if in == nil {
		return nil, false
	}
	if prev, ok := w.seenSchema[in]; ok {
		return prev, prev != in
	}
	if _, looping := w.walking[in]; looping {
		return in, false
	}
	w.seenSchema[in] = in
	w.walking[in] = struct{}{}
	defer delete(w.walking, in)

	items, itemsC := w.schemaRef(in.Items)
	not, notC := w.schemaRef(in.Not)
	add, addC := w.schemaRef(in.AdditionalProperties.Schema)
	contains, containsC := w.schemaRef(in.Contains)
	names, namesC := w.schemaRef(in.PropertyNames)
	ui, uiC := w.schemaRef(in.UnevaluatedItems.Schema)
	up, upC := w.schemaRef(in.UnevaluatedProperties.Schema)
	iff, ifC := w.schemaRef(in.If)
	then, thenC := w.schemaRef(in.Then)
	els, elseC := w.schemaRef(in.Else)
	cs, csC := w.schemaRef(in.ContentSchema)
	oneOf, oneC := w.schemaRefs(in.OneOf)
	anyOf, anyC := w.schemaRefs(in.AnyOf)
	allOf, allC := w.schemaRefs(in.AllOf)
	prefix, prefixC := w.schemaRefs(in.PrefixItems)
	props, propsC := w.schemaMap(in.Properties)
	pattern, patternC := w.schemaMap(in.PatternProperties)
	deps, depsC := w.schemaMap(in.DependentSchemas)
	defs, defsC := w.schemaMap(in.Defs)
	changed := itemsC || notC || addC || containsC || namesC || uiC || upC ||
		ifC || thenC || elseC || csC || oneC || anyC || allC || prefixC ||
		propsC || patternC || depsC || defsC
	if !changed {
		w.seenSchema[in] = in
		return in, false
	}
	out := *in
	out.Items = items
	out.Not = not
	out.AdditionalProperties = openapi3.AdditionalProperties{Has: in.AdditionalProperties.Has, Schema: add}
	out.Contains = contains
	out.PropertyNames = names
	out.UnevaluatedItems = openapi3.BoolSchema{Has: in.UnevaluatedItems.Has, Schema: ui}
	out.UnevaluatedProperties = openapi3.BoolSchema{Has: in.UnevaluatedProperties.Has, Schema: up}
	out.If = iff
	out.Then = then
	out.Else = els
	out.ContentSchema = cs
	out.OneOf = oneOf
	out.AnyOf = anyOf
	out.AllOf = allOf
	out.PrefixItems = prefix
	out.Properties = props
	out.PatternProperties = pattern
	out.DependentSchemas = deps
	out.Defs = defs
	w.seenSchema[in] = &out
	return &out, true
}

func (w *componentRebinder) schemaRefs(in openapi3.SchemaRefs) (openapi3.SchemaRefs, bool) {
	if len(in) == 0 {
		return in, false
	}
	out := make(openapi3.SchemaRefs, len(in))
	changed := false
	for i, r := range in {
		next, c := w.schemaRef(r)
		out[i] = next
		if c {
			changed = true
		}
	}
	if !changed {
		return in, false
	}
	return out, true
}

func (w *componentRebinder) schemaMap(in openapi3.Schemas) (openapi3.Schemas, bool) {
	if len(in) == 0 {
		return in, false
	}
	out := make(openapi3.Schemas, len(in))
	changed := false
	for k, v := range in {
		next, c := w.schemaRef(v)
		out[k] = next
		if c {
			changed = true
		}
	}
	if !changed {
		return in, false
	}
	return out, true
}

func (w *componentRebinder) requestBodyRef(in *openapi3.RequestBodyRef) (*openapi3.RequestBodyRef, bool) {
	if in == nil {
		return nil, false
	}
	nextVal, valChanged := w.requestBody(in.Value)
	if name, ok := localComponentName(in.Ref, "requestBodies"); ok && w.comps != nil {
		if target := w.comps.RequestBodies[name]; target != nil && target.Value != nil && in.Value != nil && in.Value != target.Value {
			nextVal = target.Value
			valChanged = true
		}
	}
	if !valChanged {
		return in, false
	}
	out := *in
	out.Value = nextVal
	return &out, true
}

func (w *componentRebinder) requestBody(in *openapi3.RequestBody) (*openapi3.RequestBody, bool) {
	if in == nil {
		return nil, false
	}
	content, changed := w.content(in.Content)
	if !changed {
		return in, false
	}
	out := *in
	out.Content = content
	return &out, true
}

func (w *componentRebinder) responseRef(in *openapi3.ResponseRef) (*openapi3.ResponseRef, bool) {
	if in == nil {
		return nil, false
	}
	nextVal, valChanged := w.response(in.Value)
	if name, ok := localComponentName(in.Ref, "responses"); ok && w.comps != nil {
		if target := w.comps.Responses[name]; target != nil && target.Value != nil && in.Value != nil && in.Value != target.Value {
			nextVal = target.Value
			valChanged = true
		}
	}
	if !valChanged {
		return in, false
	}
	out := *in
	out.Value = nextVal
	return &out, true
}

func (w *componentRebinder) response(in *openapi3.Response) (*openapi3.Response, bool) {
	if in == nil {
		return nil, false
	}
	content, cChanged := w.content(in.Content)
	headers, hChanged := w.headerRefMap(in.Headers)
	if !cChanged && !hChanged {
		return in, false
	}
	out := *in
	out.Content = content
	out.Headers = headers
	return &out, true
}

func (w *componentRebinder) parameterRef(in *openapi3.ParameterRef) (*openapi3.ParameterRef, bool) {
	if in == nil {
		return nil, false
	}
	nextVal, valChanged := w.parameter(in.Value)
	if name, ok := localComponentName(in.Ref, "parameters"); ok && w.comps != nil {
		if target := w.comps.Parameters[name]; target != nil && target.Value != nil && in.Value != nil && in.Value != target.Value {
			nextVal = target.Value
			valChanged = true
		}
	}
	if !valChanged {
		return in, false
	}
	return w.copyParameterRef(in, nextVal), true
}

func (w *componentRebinder) copyParameterRef(in *openapi3.ParameterRef, value *openapi3.Parameter) *openapi3.ParameterRef {
	out := *in
	out.Value = value
	cp := &out
	if w != nil {
		w.origins.adoptParam(in, cp)
	}
	return cp
}

func (w *componentRebinder) parameter(in *openapi3.Parameter) (*openapi3.Parameter, bool) {
	if in == nil {
		return nil, false
	}
	schema, sChanged := w.schemaRef(in.Schema)
	content, cChanged := w.content(in.Content)
	if !sChanged && !cChanged {
		return in, false
	}
	out := *in
	out.Schema = schema
	out.Content = content
	return &out, true
}

func (w *componentRebinder) headerRef(in *openapi3.HeaderRef) (*openapi3.HeaderRef, bool) {
	if in == nil {
		return nil, false
	}
	nextVal, valChanged := w.header(in.Value)
	if name, ok := localComponentName(in.Ref, "headers"); ok && w.comps != nil {
		if target := w.comps.Headers[name]; target != nil && target.Value != nil && in.Value != nil && in.Value != target.Value {
			nextVal = target.Value
			valChanged = true
		}
	}
	if !valChanged {
		return in, false
	}
	out := *in
	out.Value = nextVal
	return &out, true
}

func (w *componentRebinder) header(in *openapi3.Header) (*openapi3.Header, bool) {
	if in == nil {
		return nil, false
	}
	schema, sChanged := w.schemaRef(in.Schema)
	content, cChanged := w.content(in.Content)
	if !sChanged && !cChanged {
		return in, false
	}
	out := *in
	out.Schema = schema
	out.Content = content
	return &out, true
}

func (w *componentRebinder) content(in openapi3.Content) (openapi3.Content, bool) {
	if len(in) == 0 {
		return in, false
	}
	out := make(openapi3.Content, len(in))
	changed := false
	for k, mt := range in {
		next, c := w.mediaType(mt)
		out[k] = next
		if c {
			changed = true
		}
	}
	if !changed {
		return in, false
	}
	return out, true
}

func (w *componentRebinder) mediaType(in *openapi3.MediaType) (*openapi3.MediaType, bool) {
	if in == nil {
		return nil, false
	}
	schema, sChanged := w.schemaRef(in.Schema)
	item, iChanged := w.schemaRef(in.ItemSchema)
	if !sChanged && !iChanged {
		return in, false
	}
	out := *in
	out.Schema = schema
	out.ItemSchema = item
	return &out, true
}

func (w *componentRebinder) parameterRefMap(in openapi3.ParametersMap) (openapi3.ParametersMap, bool) {
	if len(in) == 0 {
		return in, false
	}
	out := make(openapi3.ParametersMap, len(in))
	changed := false
	for k, v := range in {
		next, c := w.parameterRef(v)
		out[k] = next
		if c {
			changed = true
		}
	}
	if !changed {
		return in, false
	}
	return out, true
}

func (w *componentRebinder) headerRefMap(in openapi3.Headers) (openapi3.Headers, bool) {
	if len(in) == 0 {
		return in, false
	}
	out := make(openapi3.Headers, len(in))
	changed := false
	for k, v := range in {
		next, c := w.headerRef(v)
		out[k] = next
		if c {
			changed = true
		}
	}
	if !changed {
		return in, false
	}
	return out, true
}

func (w *componentRebinder) requestBodyRefMap(in openapi3.RequestBodies) (openapi3.RequestBodies, bool) {
	if len(in) == 0 {
		return in, false
	}
	out := make(openapi3.RequestBodies, len(in))
	changed := false
	for k, v := range in {
		next, c := w.requestBodyRef(v)
		out[k] = next
		if c {
			changed = true
		}
	}
	if !changed {
		return in, false
	}
	return out, true
}

func (w *componentRebinder) responseRefMap(in openapi3.ResponseBodies) (openapi3.ResponseBodies, bool) {
	if len(in) == 0 {
		return in, false
	}
	out := make(openapi3.ResponseBodies, len(in))
	changed := false
	for k, v := range in {
		next, c := w.responseRef(v)
		out[k] = next
		if c {
			changed = true
		}
	}
	if !changed {
		return in, false
	}
	return out, true
}

func (w *componentRebinder) callbackRefMap(in openapi3.Callbacks) (openapi3.Callbacks, bool) {
	if len(in) == 0 {
		return in, false
	}
	out := make(openapi3.Callbacks, len(in))
	changed := false
	for k, v := range in {
		next, c := w.callbackRef(v)
		out[k] = next
		if c {
			changed = true
		}
	}
	if !changed {
		return in, false
	}
	return out, true
}

func (w *componentRebinder) callbackRef(in *openapi3.CallbackRef) (*openapi3.CallbackRef, bool) {
	if in == nil {
		return nil, false
	}
	nextVal, valChanged := w.callback(in.Value)
	if !valChanged {
		return in, false
	}
	out := *in
	out.Value = nextVal
	return &out, true
}

func (w *componentRebinder) callback(in *openapi3.Callback) (*openapi3.Callback, bool) {
	if in == nil {
		return nil, false
	}
	if prev, ok := w.seenCallback[in]; ok {
		return prev, prev != in
	}
	w.seenCallback[in] = in
	changed := false
	nextItems := make(map[string]*openapi3.PathItem, in.Len())
	for _, k := range in.Keys() {
		item := in.Value(k)
		next := w.pathItem(item)
		nextItems[k] = next
		if next != item {
			changed = true
		}
	}
	if !changed {
		return in, false
	}
	out := openapi3.NewCallbackWithCapacity(len(nextItems))
	out.Extensions = in.Extensions
	out.Origin = in.Origin
	for _, k := range in.Keys() {
		out.Set(k, nextItems[k])
	}
	w.seenCallback[in] = out
	return out, true
}
