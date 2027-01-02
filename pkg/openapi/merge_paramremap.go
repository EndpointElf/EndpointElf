package openapi

import (
	"maps"
	"sort"
	"strconv"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
)

type paramRefRewrite struct {
	base   *paramArrayRemaps
	gen    *paramArrayRemaps
	filter *paramArrayRemaps
	origin *paramRefOrigins
	paths  map[string]string
}

func (p *paramRefRewrite) empty() bool {
	return p == nil || (p.base.empty() && p.gen.empty() && p.filter.empty() && len(p.paths) == 0)
}

type paramRefOrigins struct {
	params  map[*openapi3.ParameterRef]struct{}
	schemas map[*openapi3.SchemaRef]struct{}
	refs    map[string]struct{}
	genRefs map[string]struct{}
}

func (o *paramRefOrigins) hasParam(ref *openapi3.ParameterRef) bool {
	if o == nil || ref == nil {
		return false
	}
	_, ok := o.params[ref]
	return ok
}

func (o *paramRefOrigins) hasSchema(ref *openapi3.SchemaRef) bool {
	if o == nil || ref == nil {
		return false
	}
	_, ok := o.schemas[ref]
	return ok
}

func (o *paramRefOrigins) adoptParam(from, to *openapi3.ParameterRef) {
	if o == nil || from == nil || to == nil || from == to {
		return
	}
	if _, ok := o.params[from]; ok {
		o.params[to] = struct{}{}
	}
}

func (o *paramRefOrigins) adoptSchema(from, to *openapi3.SchemaRef) {
	if o == nil || from == nil || to == nil || from == to {
		return
	}
	if _, ok := o.schemas[from]; ok {
		o.schemas[to] = struct{}{}
	}
}

func (o *paramRefOrigins) recordRef(s string) {
	if o == nil || s == "" {
		return
	}
	if _, _, _, _, ok := parsePathParameterArrayPointer(s); !ok {
		return
	}
	if o.refs == nil {
		o.refs = map[string]struct{}{}
	}
	o.refs[s] = struct{}{}
}

func (o *paramRefOrigins) uniqueBaseRef(s string) bool {
	if o == nil || s == "" {
		return false
	}
	if _, ok := o.refs[s]; !ok {
		return false
	}
	if _, ok := o.genRefs[s]; ok {
		return false
	}
	return true
}

func (o *paramRefOrigins) isBaseParam(ref *openapi3.ParameterRef) bool {
	if o.hasParam(ref) {
		return true
	}
	if ref == nil {
		return false
	}
	return o.uniqueBaseRef(ref.Ref)
}

func (o *paramRefOrigins) isBaseSchema(ref *openapi3.SchemaRef) bool {
	if o.hasSchema(ref) {
		return true
	}
	if ref == nil {
		return false
	}
	return o.uniqueBaseRef(ref.Ref)
}

func snapshotParamArrays(doc *openapi3.T) map[string]openapi3.Parameters {
	out := map[string]openapi3.Parameters{}
	if doc == nil || doc.Paths == nil {
		return out
	}
	for _, path := range doc.Paths.Keys() {
		item := doc.Paths.Value(path)
		if item == nil {
			continue
		}
		out[paramArrayRemapKey(path, "")] = item.Parameters
		for method, op := range item.Operations() {
			if op == nil {
				continue
			}
			out[paramArrayRemapKey(path, strings.ToLower(method))] = op.Parameters
		}
	}
	return out
}

func splitParamArrayRemapKey(key string) (path, method string) {
	path, method, _ = strings.Cut(key, "\x00")
	return path, method
}

// identityParamRemaps maps each original parameter index onto the final array
// by in+name (or $ref). Header names match case-insensitively. Path template
// renames are applied before matching so this is a single original->final
// step, not a composition of filter remaps.
func identityParamRemaps(orig map[string]openapi3.Parameters, finalDoc *openapi3.T, pathKeyRemaps map[string]string, filteredPaths map[string]struct{}) *paramArrayRemaps {
	remaps := newParamArrayRemaps()
	if len(orig) == 0 {
		return remaps
	}
	final := snapshotParamArrays(finalDoc)
	for key, origParams := range orig {
		path, method := splitParamArrayRemapKey(key)
		finalPath := path
		if neu, ok := pathKeyRemaps[path]; ok && neu != "" {
			finalPath = neu
		}
		remaps.markOrig(path, method)
		if finalPath != path {
			remaps.markOrig(finalPath, method)
		}
		nameMap := pathParamNameMapping(path, finalPath)
		var origAllowed map[string]struct{}
		if _, filtered := filteredPaths[finalPath]; filtered {
			origAllowed = pathTemplateParamSet(path)
		}
		remap := remapParamsByIdentity(origParams, final[paramArrayRemapKey(finalPath, method)], nameMap, origAllowed)
		if remap == nil {
			continue
		}
		remaps.set(finalPath, method, remap)
		if finalPath != path {
			remaps.set(path, method, remap)
		}
	}
	return remaps
}

func remapParamsByIdentity(orig, final openapi3.Parameters, nameMap map[string]string, origPathParams map[string]struct{}) *paramIndexRemap {
	if len(orig) == 0 {
		return nil
	}
	finalIdx := make(map[string]int, len(final))
	for i, p := range final {
		k, ok := parameterIdentity(p)
		if !ok {
			continue
		}
		if _, exists := finalIdx[k]; !exists {
			finalIdx[k] = i
		}
	}
	oldToNew := make([]int, len(orig))
	dropped := make([]*openapi3.ParameterRef, len(orig))
	changed := false
	for i, p := range orig {
		if origPathParams != nil && pathParamMissingFromTemplate(p, origPathParams) {
			oldToNew[i] = -1
			dropped[i] = p
			changed = true
			continue
		}
		k, ok := parameterIdentityMapped(p, nameMap)
		if !ok {
			oldToNew[i] = -1
			dropped[i] = p
			changed = true
			continue
		}
		j, ok := finalIdx[k]
		if !ok {
			oldToNew[i] = -1
			dropped[i] = p
			changed = true
			continue
		}
		oldToNew[i] = j
		if j != i {
			changed = true
		}
	}
	if !changed {
		return nil
	}
	return &paramIndexRemap{oldToNew: oldToNew, dropped: dropped}
}

func pathParamMissingFromTemplate(p *openapi3.ParameterRef, allowed map[string]struct{}) bool {
	if p == nil || p.Value == nil || p.Value.In != openapi3.ParameterInPath {
		return false
	}
	_, ok := allowed[p.Value.Name]
	return !ok
}

func parameterIdentityMapped(p *openapi3.ParameterRef, nameMap map[string]string) (string, bool) {
	if p == nil {
		return "", false
	}
	if p.Value != nil && p.Value.In != "" && p.Value.Name != "" {
		name := p.Value.Name
		if p.Value.In == openapi3.ParameterInPath && len(nameMap) > 0 {
			if neu, ok := nameMap[name]; ok {
				name = neu
			}
		}
		return p.Value.In + "|" + parameterIdentityName(p.Value.In, name), true
	}
	if p.Ref != "" {
		return "ref|" + p.Ref, true
	}
	return "", false
}

func collectParamRefOrigins(doc *openapi3.T) *paramRefOrigins {
	o := &paramRefOrigins{
		params:  map[*openapi3.ParameterRef]struct{}{},
		schemas: map[*openapi3.SchemaRef]struct{}{},
		refs:    map[string]struct{}{},
	}
	if doc == nil {
		return o
	}
	c := &originCollector{
		origin:     o,
		seenItem:   map[*openapi3.PathItem]struct{}{},
		seenOp:     map[*openapi3.Operation]struct{}{},
		seenCB:     map[*openapi3.Callback]struct{}{},
		seenSchema: map[*openapi3.Schema]struct{}{},
	}
	if doc.Paths != nil {
		for _, path := range doc.Paths.Keys() {
			c.pathItem(doc.Paths.Value(path))
		}
	}
	c.components(doc.Components)
	for _, item := range doc.Webhooks {
		c.pathItem(item)
	}
	return o
}

type originCollector struct {
	origin     *paramRefOrigins
	seenItem   map[*openapi3.PathItem]struct{}
	seenOp     map[*openapi3.Operation]struct{}
	seenCB     map[*openapi3.Callback]struct{}
	seenSchema map[*openapi3.Schema]struct{}
}

func (c *originCollector) components(in *openapi3.Components) {
	if in == nil {
		return
	}
	for _, ref := range in.Schemas {
		c.schemaRef(ref)
	}
	for _, ref := range in.Parameters {
		c.parameterRef(ref)
	}
	for _, ref := range in.Headers {
		c.headerRef(ref)
	}
	for _, ref := range in.RequestBodies {
		c.requestBodyRef(ref)
	}
	for _, ref := range in.Responses {
		c.responseRef(ref)
	}
	for _, ref := range in.Callbacks {
		c.callbackRef(ref)
	}
}

func (c *originCollector) pathItem(item *openapi3.PathItem) {
	if item == nil {
		return
	}
	if _, ok := c.seenItem[item]; ok {
		return
	}
	c.seenItem[item] = struct{}{}
	for _, ref := range item.Parameters {
		c.parameterRef(ref)
	}
	for _, op := range item.Operations() {
		c.operation(op)
	}
}

func (c *originCollector) operation(op *openapi3.Operation) {
	if op == nil {
		return
	}
	if _, ok := c.seenOp[op]; ok {
		return
	}
	c.seenOp[op] = struct{}{}
	for _, ref := range op.Parameters {
		c.parameterRef(ref)
	}
	c.requestBodyRef(op.RequestBody)
	if op.Responses != nil {
		for _, ref := range op.Responses.Map() {
			c.responseRef(ref)
		}
	}
	for _, ref := range op.Callbacks {
		c.callbackRef(ref)
	}
}

func (c *originCollector) parameterRef(ref *openapi3.ParameterRef) {
	if ref == nil {
		return
	}
	c.origin.params[ref] = struct{}{}
	c.origin.recordRef(ref.Ref)
	if ref.Value != nil {
		c.schemaRef(ref.Value.Schema)
		c.content(ref.Value.Content)
	}
}

func (c *originCollector) headerRef(ref *openapi3.HeaderRef) {
	if ref == nil || ref.Value == nil {
		return
	}
	c.schemaRef(ref.Value.Schema)
	c.content(ref.Value.Content)
}

func (c *originCollector) requestBodyRef(ref *openapi3.RequestBodyRef) {
	if ref == nil || ref.Value == nil {
		return
	}
	c.content(ref.Value.Content)
}

func (c *originCollector) responseRef(ref *openapi3.ResponseRef) {
	if ref == nil || ref.Value == nil {
		return
	}
	c.content(ref.Value.Content)
	for _, h := range ref.Value.Headers {
		c.headerRef(h)
	}
}

func (c *originCollector) callbackRef(ref *openapi3.CallbackRef) {
	if ref == nil || ref.Value == nil {
		return
	}
	c.callback(ref.Value)
}

func (c *originCollector) callback(cb *openapi3.Callback) {
	if cb == nil {
		return
	}
	if _, ok := c.seenCB[cb]; ok {
		return
	}
	c.seenCB[cb] = struct{}{}
	for _, k := range cb.Keys() {
		c.pathItem(cb.Value(k))
	}
}

func (c *originCollector) content(content openapi3.Content) {
	for _, mt := range content {
		if mt == nil {
			continue
		}
		c.schemaRef(mt.Schema)
		c.schemaRef(mt.ItemSchema)
		for _, enc := range mt.Encoding {
			if enc == nil {
				continue
			}
			for _, h := range enc.Headers {
				c.headerRef(h)
			}
		}
	}
}

func (c *originCollector) schemaRef(ref *openapi3.SchemaRef) {
	if ref == nil {
		return
	}
	c.origin.schemas[ref] = struct{}{}
	c.origin.recordRef(ref.Ref)
	c.schema(ref.Value)
}

func (c *originCollector) schema(s *openapi3.Schema) {
	if s == nil {
		return
	}
	if _, ok := c.seenSchema[s]; ok {
		return
	}
	c.seenSchema[s] = struct{}{}
	c.schemaRef(s.Items)
	c.schemaRef(s.Not)
	c.schemaRef(s.PropertyNames)
	c.schemaRef(s.Contains)
	c.schemaRef(s.If)
	c.schemaRef(s.Then)
	c.schemaRef(s.Else)
	c.schemaRef(s.AdditionalProperties.Schema)
	c.schemaRef(s.UnevaluatedItems.Schema)
	c.schemaRef(s.UnevaluatedProperties.Schema)
	c.schemaRef(s.ContentSchema)
	for _, refs := range []openapi3.SchemaRefs{s.AllOf, s.OneOf, s.AnyOf, s.PrefixItems} {
		for _, ref := range refs {
			c.schemaRef(ref)
		}
	}
	for _, mm := range []openapi3.Schemas{s.Properties, s.PatternProperties, s.DependentSchemas, s.Defs} {
		for _, ref := range mm {
			c.schemaRef(ref)
		}
	}
}

type paramRefRewriter struct {
	doc         *openapi3.T
	rw          *paramRefRewrite
	seenItem    map[*openapi3.PathItem]*openapi3.PathItem
	walkingItem map[*openapi3.PathItem]struct{}
	seenOp      map[*openapi3.Operation]*openapi3.Operation
	walkingOp   map[*openapi3.Operation]struct{}
	seenCB      map[*openapi3.Callback]*openapi3.Callback
	walkingCB   map[*openapi3.Callback]struct{}
	seenSchema  map[*openapi3.Schema]*openapi3.Schema
	walkingSch  map[*openapi3.Schema]struct{}
	seenSRef    map[*openapi3.SchemaRef]*openapi3.SchemaRef
}

func rewriteParameterArrayPointers(doc *openapi3.T, rw *paramRefRewrite) {
	if doc == nil || rw.empty() {
		return
	}
	w := &paramRefRewriter{
		doc:         doc,
		rw:          rw,
		seenItem:    map[*openapi3.PathItem]*openapi3.PathItem{},
		walkingItem: map[*openapi3.PathItem]struct{}{},
		seenOp:      map[*openapi3.Operation]*openapi3.Operation{},
		walkingOp:   map[*openapi3.Operation]struct{}{},
		seenCB:      map[*openapi3.Callback]*openapi3.Callback{},
		walkingCB:   map[*openapi3.Callback]struct{}{},
		seenSchema:  map[*openapi3.Schema]*openapi3.Schema{},
		walkingSch:  map[*openapi3.Schema]struct{}{},
		seenSRef:    map[*openapi3.SchemaRef]*openapi3.SchemaRef{},
	}
	if doc.Paths != nil {
		for _, path := range append([]string(nil), doc.Paths.Keys()...) {
			item := doc.Paths.Value(path)
			if next := w.pathItem(item); next != item {
				doc.Paths.Set(path, next)
			}
		}
	}
	if doc.Components != nil {
		if next, changed := w.components(doc.Components); changed {
			doc.Components = next
		}
	}
	if len(doc.Webhooks) > 0 {
		names := make([]string, 0, len(doc.Webhooks))
		for name := range doc.Webhooks {
			names = append(names, name)
		}
		sort.Strings(names)
		changed := false
		out := make(map[string]*openapi3.PathItem, len(doc.Webhooks))
		for _, name := range names {
			item := doc.Webhooks[name]
			next := w.pathItem(item)
			if next != item {
				changed = true
			}
			out[name] = next
		}
		if changed {
			doc.Webhooks = out
		}
	}
}

func (w *paramRefRewriter) lookup(path, method string, fromBase bool) *paramIndexRemap {
	if m, known := w.lookupAt(path, method, fromBase); known {
		return m
	}
	if neu := w.mappedPath(path); neu != path {
		m, _ := w.lookupAt(neu, method, fromBase)
		return m
	}
	return nil
}

func (w *paramRefRewriter) lookupAt(path, method string, fromBase bool) (*paramIndexRemap, bool) {
	primary, secondary := w.rw.gen, w.rw.base
	if fromBase {
		primary, secondary = w.rw.base, w.rw.gen
	}
	if primary.hasOrig(path, method) {
		return primary.lookup(path, method), true
	}
	if m := w.rw.filter.lookup(path, method); m != nil {
		return m, true
	}
	if secondary.hasOrig(path, method) {
		return secondary.lookup(path, method), true
	}
	return nil, false
}

func (w *paramRefRewriter) mappedPath(path string) string {
	if w == nil || w.rw == nil || len(w.rw.paths) == 0 {
		return path
	}
	if neu, ok := w.rw.paths[path]; ok && neu != "" {
		return neu
	}
	return path
}

func (w *paramRefRewriter) pathPointer(path, method string, index int, extra []string) string {
	next := formatPathParameterArrayPointer(path, method, index, extra...)
	if remapped, ok := rewriteLocalPathPointer(next, w.rw.paths); ok {
		return remapped
	}
	return next
}

func (w *paramRefRewriter) external(ref, section string) bool {
	if w == nil {
		return false
	}
	var paths map[string]string
	if w.rw != nil {
		paths = w.rw.paths
	}
	return externallyOwnedComponentRef(w.doc, ref, section, paths)
}

func (w *paramRefRewriter) components(in *openapi3.Components) (*openapi3.Components, bool) {
	if in == nil {
		return in, false
	}
	schemas, sChanged := w.schemaMap(in.Schemas)
	params, pChanged := w.parameterMap(in.Parameters)
	headers, hChanged := w.headerMap(in.Headers)
	bodies, bChanged := w.requestBodyMap(in.RequestBodies)
	resps, rChanged := w.responseMap(in.Responses)
	cbs, cChanged := w.callbackMap(in.Callbacks)
	if !sChanged && !pChanged && !hChanged && !bChanged && !rChanged && !cChanged {
		return in, false
	}
	out := *in
	out.Schemas = schemas
	out.Parameters = params
	out.Headers = headers
	out.RequestBodies = bodies
	out.Responses = resps
	out.Callbacks = cbs
	return &out, true
}

func (w *paramRefRewriter) pathItem(item *openapi3.PathItem) *openapi3.PathItem {
	if item == nil {
		return item
	}
	if next, ok := w.seenItem[item]; ok {
		return next
	}
	if _, inProgress := w.walkingItem[item]; inProgress {
		return item
	}
	w.walkingItem[item] = struct{}{}
	if item.Ref != "" && w.external(item.Ref, "pathItems") {
		delete(w.walkingItem, item)
		w.seenItem[item] = item
		return item
	}
	var out *openapi3.PathItem
	ensure := func() *openapi3.PathItem {
		if out == nil {
			cp := *item
			// SetOperation writes custom methods into AdditionalOperations.
			// Clone it so a copy-on-write PathItem cannot mutate the input.
			cp.AdditionalOperations = maps.Clone(item.AdditionalOperations)
			out = &cp
		}
		return out
	}
	if params, changed := w.parameterSlice(item.Parameters); changed {
		ensure().Parameters = params
	}
	for method, op := range item.Operations() {
		nop := w.operation(op)
		if nop != op {
			ensure().SetOperation(method, nop)
		}
	}
	delete(w.walkingItem, item)
	if out == nil {
		w.seenItem[item] = item
		return item
	}
	w.seenItem[item] = out
	return out
}

func (w *paramRefRewriter) operation(op *openapi3.Operation) *openapi3.Operation {
	if op == nil {
		return op
	}
	if next, ok := w.seenOp[op]; ok {
		return next
	}
	if _, inProgress := w.walkingOp[op]; inProgress {
		return op
	}
	w.walkingOp[op] = struct{}{}
	params, pChanged := w.parameterSlice(op.Parameters)
	body := w.requestBodyRef(op.RequestBody)
	resps, rChanged := w.responses(op.Responses)
	cbs, cChanged := w.callbackMap(op.Callbacks)
	delete(w.walkingOp, op)
	if !pChanged && body == op.RequestBody && !rChanged && !cChanged {
		w.seenOp[op] = op
		return op
	}
	cp := *op
	if pChanged {
		cp.Parameters = params
	}
	if body != op.RequestBody {
		cp.RequestBody = body
	}
	if rChanged {
		cp.Responses = resps
	}
	if cChanged {
		cp.Callbacks = cbs
	}
	w.seenOp[op] = &cp
	return &cp
}

func (w *paramRefRewriter) callbackMap(cbs openapi3.Callbacks) (openapi3.Callbacks, bool) {
	if len(cbs) == 0 {
		return cbs, false
	}
	changed := false
	var out openapi3.Callbacks
	names := make([]string, 0, len(cbs))
	for name := range cbs {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		ref := cbs[name]
		nr := w.callbackRef(ref)
		if nr == ref {
			continue
		}
		if out == nil {
			out = make(openapi3.Callbacks, len(cbs))
			for k, v := range cbs {
				out[k] = v
			}
		}
		out[name] = nr
		changed = true
	}
	if !changed {
		return cbs, false
	}
	return out, true
}

func (w *paramRefRewriter) callbackRef(ref *openapi3.CallbackRef) *openapi3.CallbackRef {
	if ref == nil || ref.Value == nil || w.external(ref.Ref, "callbacks") {
		return ref
	}
	cb := w.callback(ref.Value)
	if cb == ref.Value {
		return ref
	}
	cp := *ref
	cp.Value = cb
	return &cp
}

func (w *paramRefRewriter) callback(cb *openapi3.Callback) *openapi3.Callback {
	if cb == nil {
		return cb
	}
	if prev, ok := w.seenCB[cb]; ok {
		return prev
	}
	if _, inProgress := w.walkingCB[cb]; inProgress {
		return cb
	}
	w.walkingCB[cb] = struct{}{}
	changed := false
	nextItems := make(map[string]*openapi3.PathItem, len(cb.Map()))
	for _, k := range cb.Keys() {
		item := cb.Value(k)
		next := w.pathItem(item)
		nextItems[k] = next
		if next != item {
			changed = true
		}
	}
	delete(w.walkingCB, cb)
	if !changed {
		w.seenCB[cb] = cb
		return cb
	}
	out := openapi3.NewCallbackWithCapacity(len(nextItems))
	out.Extensions = cb.Extensions
	out.Origin = cb.Origin
	for _, k := range cb.Keys() {
		out.Set(k, nextItems[k])
	}
	w.seenCB[cb] = out
	return out
}

func (w *paramRefRewriter) parameterMap(in openapi3.ParametersMap) (openapi3.ParametersMap, bool) {
	if len(in) == 0 {
		return in, false
	}
	changed := false
	out := make(openapi3.ParametersMap, len(in))
	for k, ref := range in {
		nr := w.parameterRef(ref)
		out[k] = nr
		if nr != ref {
			changed = true
		}
	}
	if !changed {
		return in, false
	}
	return out, true
}

func (w *paramRefRewriter) parameterSlice(params openapi3.Parameters) (openapi3.Parameters, bool) {
	if len(params) == 0 {
		return params, false
	}
	changed := false
	var out openapi3.Parameters
	for i, p := range params {
		np := w.parameterRef(p)
		if np == p {
			continue
		}
		if out == nil {
			out = append(openapi3.Parameters(nil), params...)
		}
		out[i] = np
		changed = true
	}
	if !changed {
		return params, false
	}
	return out, true
}

func (w *paramRefRewriter) parameterRef(ref *openapi3.ParameterRef) *openapi3.ParameterRef {
	if ref == nil {
		return nil
	}
	rewritten := w.rewriteParamRef(ref)
	if rewritten.Value == nil || w.external(rewritten.Ref, "parameters") {
		return rewritten
	}
	schema := w.schemaRef(rewritten.Value.Schema)
	content, cChanged := w.content(rewritten.Value.Content)
	if schema == rewritten.Value.Schema && !cChanged {
		return rewritten
	}
	out := rewritten
	if rewritten == ref {
		cp := *ref
		out = &cp
	}
	v := *rewritten.Value
	v.Schema = schema
	if cChanged {
		v.Content = content
	}
	out.Value = &v
	return out
}

func (w *paramRefRewriter) rewriteParamRef(ref *openapi3.ParameterRef) *openapi3.ParameterRef {
	if ref == nil || ref.Ref == "" {
		return ref
	}
	path, method, index, extra, ok := parsePathParameterArrayPointer(ref.Ref)
	if !ok || len(extra) != 0 {
		return ref
	}
	remap := w.lookup(path, method, w.rw.origin.isBaseParam(ref))
	if remap != nil && index >= 0 && index < len(remap.oldToNew) {
		newIdx := remap.oldToNew[index]
		if newIdx >= 0 {
			return w.retargetOrInlineBorrowedParam(ref, w.pathPointer(path, method, newIdx, nil))
		}
		orig := remap.dropped[index]
		if orig == nil {
			return ref
		}
		return cloneDroppedParameterRef(orig)
	}
	next, ok := rewriteLocalPathPointer(ref.Ref, w.rw.paths)
	if !ok {
		return ref
	}
	return w.retargetOrInlineBorrowedParam(ref, next)
}

// retargetOrInlineBorrowedParam rewrites a positional parameter $ref onto next.
// When the borrower is generated and the retargeted path parameter would have
// a different name than this use site needs, the parameter is inlined with
// the borrower's name so serialization keeps a matching template placeholder.
func (w *paramRefRewriter) retargetOrInlineBorrowedParam(ref *openapi3.ParameterRef, next string) *openapi3.ParameterRef {
	if inlined := w.inlineBorrowedPathParamIfRenamed(ref, next); inlined != nil {
		return inlined
	}
	return w.withParamRef(ref, next)
}

func (w *paramRefRewriter) inlineBorrowedPathParamIfRenamed(ref *openapi3.ParameterRef, next string) *openapi3.ParameterRef {
	if ref == nil || ref.Value == nil || ref.Value.In != openapi3.ParameterInPath {
		return nil
	}
	if w.rw.origin.isBaseParam(ref) {
		return nil
	}
	got := w.parameterNameAtPointer(next)
	if got == "" || got == ref.Value.Name {
		return nil
	}
	cp := cloneParameterRef(ref)
	cp.Ref = ""
	return cp
}

func (w *paramRefRewriter) parameterNameAtPointer(ref string) string {
	path, method, index, extra, ok := parsePathParameterArrayPointer(ref)
	if !ok || len(extra) != 0 || w == nil || w.doc == nil || w.doc.Paths == nil {
		return ""
	}
	item := w.doc.Paths.Value(path)
	if item == nil {
		if neu := w.mappedPath(path); neu != path {
			item = w.doc.Paths.Value(neu)
		}
	}
	if item == nil {
		return ""
	}
	var params openapi3.Parameters
	if method == "" {
		params = item.Parameters
	} else {
		op := item.GetOperation(strings.ToUpper(method))
		if op == nil {
			return ""
		}
		params = op.Parameters
	}
	if index < 0 || index >= len(params) {
		return ""
	}
	p := params[index]
	if p == nil || p.Value == nil {
		return ""
	}
	return p.Value.Name
}

func (w *paramRefRewriter) withParamRef(ref *openapi3.ParameterRef, next string) *openapi3.ParameterRef {
	if next == "" || next == ref.Ref {
		return ref
	}
	cp := *ref
	cp.Ref = next
	return &cp
}

func cloneDroppedParameterRef(orig *openapi3.ParameterRef) *openapi3.ParameterRef {
	cp := cloneParameterRef(orig)
	if cp == nil {
		return orig
	}
	// A dropped entry that is itself a positional $ref would keep a stale
	// index. Value is already resolved; clear Ref rather than remapping it.
	if cp.Value != nil && cp.Ref != "" {
		if _, _, _, extra, ok := parsePathParameterArrayPointer(cp.Ref); ok && len(extra) == 0 {
			cp.Ref = ""
		}
	}
	return cp
}

func (w *paramRefRewriter) schemaMap(in openapi3.Schemas) (openapi3.Schemas, bool) {
	if len(in) == 0 {
		return in, false
	}
	changed := false
	out := make(openapi3.Schemas, len(in))
	for k, ref := range in {
		nr := w.schemaRef(ref)
		out[k] = nr
		if nr != ref {
			changed = true
		}
	}
	if !changed {
		return in, false
	}
	return out, true
}

func (w *paramRefRewriter) schemaRefs(in openapi3.SchemaRefs) (openapi3.SchemaRefs, bool) {
	if len(in) == 0 {
		return in, false
	}
	changed := false
	out := make(openapi3.SchemaRefs, len(in))
	for i, ref := range in {
		nr := w.schemaRef(ref)
		out[i] = nr
		if nr != ref {
			changed = true
		}
	}
	if !changed {
		return in, false
	}
	return out, true
}

func (w *paramRefRewriter) schemaRef(ref *openapi3.SchemaRef) *openapi3.SchemaRef {
	if ref == nil {
		return nil
	}
	if prev, ok := w.seenSRef[ref]; ok {
		return prev
	}
	w.seenSRef[ref] = ref
	rewritten := w.rewriteSchemaRef(ref)
	if w.external(rewritten.Ref, "schemas") {
		w.seenSRef[ref] = rewritten
		return rewritten
	}
	nextVal := w.schema(rewritten.Value)
	if rewritten == ref && nextVal == ref.Value {
		return ref
	}
	out := rewritten
	if rewritten == ref {
		cp := *ref
		out = &cp
	}
	if nextVal != rewritten.Value {
		out.Value = nextVal
	}
	w.seenSRef[ref] = out
	return out
}

func (w *paramRefRewriter) rewriteSchemaRef(ref *openapi3.SchemaRef) *openapi3.SchemaRef {
	if ref == nil || ref.Ref == "" {
		return ref
	}
	path, method, index, extra, ok := parsePathParameterArrayPointer(ref.Ref)
	if !ok {
		return ref
	}
	remap := w.lookup(path, method, w.rw.origin.isBaseSchema(ref))
	if remap != nil && index >= 0 && index < len(remap.oldToNew) {
		newIdx := remap.oldToNew[index]
		if newIdx >= 0 {
			return w.withSchemaRef(ref, w.pathPointer(path, method, newIdx, extra))
		}
		orig := remap.dropped[index]
		if inlined := inlineDroppedParameterSchema(orig, extra); inlined != nil {
			return inlined
		}
		return ref
	}
	next, ok := rewriteLocalPathPointer(ref.Ref, w.rw.paths)
	if !ok {
		return ref
	}
	return w.withSchemaRef(ref, next)
}

func (w *paramRefRewriter) withSchemaRef(ref *openapi3.SchemaRef, next string) *openapi3.SchemaRef {
	if next == "" || next == ref.Ref {
		return ref
	}
	cp := *ref
	cp.Ref = next
	return &cp
}

func inlineDroppedParameterSchema(orig *openapi3.ParameterRef, extra []string) *openapi3.SchemaRef {
	src := schemaRefFromParameter(orig, extra)
	if src == nil {
		return nil
	}
	cp := *src
	if src.Value != nil {
		val := *src.Value
		cp.Value = &val
	}
	if _, _, _, _, ok := parsePathParameterArrayPointer(cp.Ref); ok {
		cp.Ref = ""
	}
	return &cp
}

func schemaRefFromParameter(orig *openapi3.ParameterRef, extra []string) *openapi3.SchemaRef {
	if orig == nil || orig.Value == nil || len(extra) == 0 {
		return nil
	}
	switch extra[0] {
	case "schema":
		return nestedParameterSchemaRef(orig.Value.Schema, extra[1:])
	case "content":
		if len(extra) < 3 || extra[2] != "schema" || orig.Value.Content == nil {
			return nil
		}
		mt := orig.Value.Content[extra[1]]
		if mt == nil {
			return nil
		}
		return nestedParameterSchemaRef(mt.Schema, extra[3:])
	default:
		return nil
	}
}

func nestedParameterSchemaRef(root *openapi3.SchemaRef, tokens []string) *openapi3.SchemaRef {
	if root == nil {
		return nil
	}
	if len(tokens) == 0 {
		return root
	}
	return resolveNestedSchemaRef(root, tokens)
}

func resolveNestedSchemaRef(root *openapi3.SchemaRef, tokens []string) *openapi3.SchemaRef {
	if root == nil {
		return nil
	}
	cur := root
	for i := 0; i < len(tokens); {
		if cur == nil || cur.Value == nil {
			return nil
		}
		s := cur.Value
		tok := tokens[i]
		i++
		var next *openapi3.SchemaRef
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
				m = s.Properties
			case "patternProperties":
				m = s.PatternProperties
			case "dependentSchemas":
				m = s.DependentSchemas
			case "$defs":
				m = s.Defs
			}
			next = m[name]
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
				refs = s.AllOf
			case "oneOf":
				refs = s.OneOf
			case "anyOf":
				refs = s.AnyOf
			case "prefixItems":
				refs = s.PrefixItems
			}
			if idx >= len(refs) {
				return nil
			}
			next = refs[idx]
		case "items":
			next = s.Items
		case "additionalProperties":
			next = s.AdditionalProperties.Schema
		case "not":
			next = s.Not
		case "contains":
			next = s.Contains
		case "propertyNames":
			next = s.PropertyNames
		case "if":
			next = s.If
		case "then":
			next = s.Then
		case "else":
			next = s.Else
		case "contentSchema":
			next = s.ContentSchema
		case "unevaluatedItems":
			next = s.UnevaluatedItems.Schema
		case "unevaluatedProperties":
			next = s.UnevaluatedProperties.Schema
		default:
			return nil
		}
		if next == nil {
			return nil
		}
		cur = next
	}
	return cur
}

func (w *paramRefRewriter) schema(s *openapi3.Schema) *openapi3.Schema {
	if s == nil {
		return nil
	}
	if prev, ok := w.seenSchema[s]; ok {
		return prev
	}
	if _, looping := w.walkingSch[s]; looping {
		return s
	}
	w.seenSchema[s] = s
	w.walkingSch[s] = struct{}{}
	defer delete(w.walkingSch, s)

	items := w.schemaRef(s.Items)
	not := w.schemaRef(s.Not)
	add := w.schemaRef(s.AdditionalProperties.Schema)
	contains := w.schemaRef(s.Contains)
	names := w.schemaRef(s.PropertyNames)
	ui := w.schemaRef(s.UnevaluatedItems.Schema)
	up := w.schemaRef(s.UnevaluatedProperties.Schema)
	iff := w.schemaRef(s.If)
	then := w.schemaRef(s.Then)
	els := w.schemaRef(s.Else)
	cs := w.schemaRef(s.ContentSchema)
	oneOf, oneC := w.schemaRefs(s.OneOf)
	anyOf, anyC := w.schemaRefs(s.AnyOf)
	allOf, allC := w.schemaRefs(s.AllOf)
	prefix, prefixC := w.schemaRefs(s.PrefixItems)
	props, propsC := w.schemaMap(s.Properties)
	pattern, patternC := w.schemaMap(s.PatternProperties)
	deps, depsC := w.schemaMap(s.DependentSchemas)
	defs, defsC := w.schemaMap(s.Defs)
	changed := items != s.Items || not != s.Not || add != s.AdditionalProperties.Schema ||
		contains != s.Contains || names != s.PropertyNames || ui != s.UnevaluatedItems.Schema ||
		up != s.UnevaluatedProperties.Schema || iff != s.If || then != s.Then || els != s.Else ||
		cs != s.ContentSchema || oneC || anyC || allC || prefixC || propsC || patternC || depsC || defsC
	if !changed {
		return s
	}
	out := *s
	out.Items = items
	out.Not = not
	out.AdditionalProperties = openapi3.AdditionalProperties{Has: s.AdditionalProperties.Has, Schema: add}
	out.Contains = contains
	out.PropertyNames = names
	out.UnevaluatedItems = openapi3.BoolSchema{Has: s.UnevaluatedItems.Has, Schema: ui}
	out.UnevaluatedProperties = openapi3.BoolSchema{Has: s.UnevaluatedProperties.Has, Schema: up}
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
	w.seenSchema[s] = &out
	return &out
}

func (w *paramRefRewriter) headerMap(in openapi3.Headers) (openapi3.Headers, bool) {
	if len(in) == 0 {
		return in, false
	}
	changed := false
	out := make(openapi3.Headers, len(in))
	for k, ref := range in {
		nr := w.headerRef(ref)
		out[k] = nr
		if nr != ref {
			changed = true
		}
	}
	if !changed {
		return in, false
	}
	return out, true
}

func (w *paramRefRewriter) headerRef(ref *openapi3.HeaderRef) *openapi3.HeaderRef {
	if ref == nil || ref.Value == nil || w.external(ref.Ref, "headers") {
		return ref
	}
	schema := w.schemaRef(ref.Value.Schema)
	content, cChanged := w.content(ref.Value.Content)
	if schema == ref.Value.Schema && !cChanged {
		return ref
	}
	hv := *ref.Value
	hv.Schema = schema
	if cChanged {
		hv.Content = content
	}
	cp := *ref
	cp.Value = &hv
	return &cp
}

func (w *paramRefRewriter) requestBodyMap(in openapi3.RequestBodies) (openapi3.RequestBodies, bool) {
	if len(in) == 0 {
		return in, false
	}
	changed := false
	out := make(openapi3.RequestBodies, len(in))
	for k, ref := range in {
		nr := w.requestBodyRef(ref)
		out[k] = nr
		if nr != ref {
			changed = true
		}
	}
	if !changed {
		return in, false
	}
	return out, true
}

func (w *paramRefRewriter) requestBodyRef(ref *openapi3.RequestBodyRef) *openapi3.RequestBodyRef {
	if ref == nil || ref.Value == nil || w.external(ref.Ref, "requestBodies") {
		return ref
	}
	content, changed := w.content(ref.Value.Content)
	if !changed {
		return ref
	}
	bv := *ref.Value
	bv.Content = content
	cp := *ref
	cp.Value = &bv
	return &cp
}

func (w *paramRefRewriter) responseMap(in openapi3.ResponseBodies) (openapi3.ResponseBodies, bool) {
	if len(in) == 0 {
		return in, false
	}
	changed := false
	out := make(openapi3.ResponseBodies, len(in))
	for k, ref := range in {
		nr := w.responseRef(ref)
		out[k] = nr
		if nr != ref {
			changed = true
		}
	}
	if !changed {
		return in, false
	}
	return out, true
}

func (w *paramRefRewriter) responses(in *openapi3.Responses) (*openapi3.Responses, bool) {
	if in == nil || in.Len() == 0 {
		return in, false
	}
	type pair struct {
		status string
		ref    *openapi3.ResponseRef
	}
	pairs := make([]pair, 0, in.Len())
	changed := false
	for _, status := range in.Keys() {
		nr := w.responseRef(in.Value(status))
		if nr != in.Value(status) {
			changed = true
		}
		pairs = append(pairs, pair{status, nr})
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

func (w *paramRefRewriter) responseRef(ref *openapi3.ResponseRef) *openapi3.ResponseRef {
	if ref == nil || ref.Value == nil || w.external(ref.Ref, "responses") {
		return ref
	}
	content, cChanged := w.content(ref.Value.Content)
	headers, hChanged := w.headerMap(ref.Value.Headers)
	if !cChanged && !hChanged {
		return ref
	}
	rv := *ref.Value
	if cChanged {
		rv.Content = content
	}
	if hChanged {
		rv.Headers = headers
	}
	cp := *ref
	cp.Value = &rv
	return &cp
}

func (w *paramRefRewriter) content(content openapi3.Content) (openapi3.Content, bool) {
	if len(content) == 0 {
		return content, false
	}
	changed := false
	var out openapi3.Content
	for k, mt := range content {
		if mt == nil {
			continue
		}
		schema := w.schemaRef(mt.Schema)
		itemSchema := w.schemaRef(mt.ItemSchema)
		encoding, eChanged := w.encodingMap(mt.Encoding)
		if schema == mt.Schema && itemSchema == mt.ItemSchema && !eChanged {
			continue
		}
		if out == nil {
			out = make(openapi3.Content, len(content))
			for ck, cv := range content {
				out[ck] = cv
			}
		}
		cp := *mt
		cp.Schema = schema
		cp.ItemSchema = itemSchema
		if eChanged {
			cp.Encoding = encoding
		}
		out[k] = &cp
		changed = true
	}
	if !changed {
		return content, false
	}
	return out, true
}

func (w *paramRefRewriter) encodingMap(in openapi3.Encodings) (openapi3.Encodings, bool) {
	if len(in) == 0 {
		return in, false
	}
	changed := false
	var out openapi3.Encodings
	for k, enc := range in {
		if enc == nil {
			continue
		}
		headers, hChanged := w.headerMap(enc.Headers)
		if !hChanged {
			continue
		}
		if out == nil {
			out = make(openapi3.Encodings, len(in))
			for ek, ev := range in {
				out[ek] = ev
			}
		}
		cp := *enc
		cp.Headers = headers
		out[k] = &cp
		changed = true
	}
	if !changed {
		return in, false
	}
	return out, true
}
