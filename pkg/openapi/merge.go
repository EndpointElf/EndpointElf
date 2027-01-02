package openapi

import (
	"bytes"
	"cmp"
	"fmt"
	"net/http"
	"net/url"
	"reflect"
	"sort"
	"strconv"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
)

// MergePreserving overlays generated onto base while keeping hand-edited
// documentation fields from base: info, servers, tags, security, and per-operation
// summary/description/tags/operationId/deprecated/examples.
//
// Parameters that exist in both documents keep the base definition
// (name spelling, description, example/examples, schema constraints).
// Header names match case-insensitively; query, path, and cookie names
// are compared as written. Empty fields are filled from the generated
// parameter when they are compatible with the retained base schema. A
// generated operation parameter with no matching base operation
// parameter inherits the path-item parameter of the same name and
// location, including when the generated method is new on an existing
// path. Explicit base operation parameters remain overrides.
// Generated schema constraints are omitted when they would reject a
// retained base example, default, or enum value. Style and explode are
// copied from generated only when the pair stays a valid serialization
// method. Generated-only parameters are added. Parameter $refs are left
// as $refs. When a retained base $ref would resolve to a merged component
// whose name or location no longer matches the original base parameter,
// the original base parameter is inlined. Merging never writes both
// example and examples, or both schema and content, onto one parameter.
//
// When merging into an existing base response, a generated Content-Type
// header is dropped: the media type is already in response.content. A
// Content-Type header the base response defines is kept, as are other
// response headers. Generation without a base is unchanged.
//
// Request body and response schemas keep the richer hand-authored base form
// whenever the generated schema is weaker (empty, untyped, generic object map).
// Named #/components/schemas $refs count as concrete even when the target is
// an empty object. Concrete schemas of different kinds (array vs object,
// primitive vs object) keep the base. New generated status codes, same-family
// media types, and properties on concrete objects are merged in.
// Generated-only media types of a different family (JSON vs text, JSON vs XML)
// are dropped. Equal-specificity conflicts keep the base schema; see
// mergeSchemaRef. Inputs are not mutated.
//
// Paths that exist only in base are kept. Generated paths are added or updated.
// Existing paths stay in the order they appear in the base document; newly
// discovered generated paths are appended in generated order. Equivalent path
// templates with different parameter names keep the base path key and
// placeholder names; generated path parameters are renamed to match. When the
// base has no matching path, equivalent generated templates collapse onto the
// first stored generated key. YAML serializes PathItem methods in a fixed
// OpenAPI 3.0 field order.
//
// Non-empty operationIds are then made unique. Operations whose operationId
// is preserved from base keep that id over a colliding generated operation,
// even when the generated operation sorts earlier by path. Two base
// operations that share an id are resolved in path/method order among
// themselves using the same Slash-then-numeric rules as
// ensureUniqueOperationIDs. A generated trailing-slash operation whose
// current id is a uniqueness suffix of its method+path natural id
// reclaims that natural id when it is free and not owned by another
// operation, even if the current id did not collide (GET /a/ reclaims
// getA after generated /a was overridden to fetchA). An already-natural
// id is left alone, so GET /a/slash/ keeps getASlash. A generated
// operation whose id came from an explicit route.Name is never reclaimed
// to the method+path natural id (GET /a/ named getA2 stays getA2) but is
// still renamed on collision. A generated trailing-slash operation
// renamed because its id collided with a base-authored id uses the same
// natural-then-numeric rule. Base-authored ids are never taken from
// another operation.
func MergePreserving(base, generated *openapi3.T) *openapi3.T {
	if generated == nil {
		if base == nil {
			return emptyDocument()
		}
		return uniqueDocument(base)
	}
	if base == nil {
		return uniqueDocument(generated)
	}

	generated = cloneOpenAPIDoc(generated)
	generated = isolateGeneratedSchemaCollisions(base, generated)
	generated = isolateGeneratedSecuritySchemeCollisions(base, generated)
	baseParamSnap := snapshotParamArrays(base)
	genParamSnap := snapshotParamArrays(generated)
	baseOrigins := collectParamRefOrigins(base)
	baseOrigins.genRefs = collectParamRefOrigins(generated).refs
	ctx := &schemaMergeCtx{base: base.Components, gen: generated.Components, origins: baseOrigins}

	out := *generated
	copyExplicitNamedRouteIDs(generated, &out)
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
	generatedPaths := map[string]struct{}{}
	paramRemaps := newParamArrayRemaps()
	opSourcePaths := map[pathMethod]string{}

	if generated.Paths != nil {
		for path, genItem := range generated.Paths.Map() {
			canonical := canonicalPathKey(&out, path)
			var basePath string
			var baseItem *openapi3.PathItem
			if base.Paths != nil {
				basePath, baseItem = findPathByTemplate(base.Paths, path)
				if baseItem == nil && path != canonical {
					basePath, baseItem = findPathByTemplate(base.Paths, canonical)
				}
			}
			if baseItem != nil {
				canonical = basePath
			}
			if canonical != path {
				genItem = filterPathItemParamsRecording(genItem, path, canonical, paramRemaps)
				genItem = rewritePathItemTemplateNames(genItem, path, canonical)
				remapExplicitNamedRoutePath(&out, path, canonical)
			}
			recordOperationSourcePaths(opSourcePaths, canonical, path, genItem)
			inheritDoc := len(base.Security) > 0
			merged := mergePathItem(baseItem, genItem, ctx, inheritDoc)
			if existing := out.Paths.Value(canonical); existing != nil {
				merged = mergePathItem(existing, merged, ctx, inheritDoc)
			}
			out.Paths.Set(canonical, merged)
			seenShape[templatedPathShape(canonical)] = true
			generatedPaths[canonical] = struct{}{}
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

	out.Components = mergeComponents(base.Components, generated.Components, ctx)
	restoreIncompatibleBaseParameterRefs(&out, base, baseOrigins)
	rebindLocalComponentRefs(&out, baseOrigins)
	if reconcileComponentRequiredWithExamples(&out, base) {
		rebindLocalComponentRefs(&out, baseOrigins)
	}
	// Compute remaps before uniqueness so rewriteStaleLinkOperationIDs can
	// resolve ownership pointers through dropped path keys. Retarget still
	// runs after uniqueness so operationId -> path ownership used by link
	// parameter key rewrites is the final assignment, not a temporary
	// generated id that uniqueness will give back to a base-authored op.
	// Link parameter keys and $request.path.* values are rewritten using
	// the original path of the operation that authored or is targeted by
	// the link, not every remap that happens to share the same retained key.
	baseRemaps := droppedPathKeys(base.Paths, out.Paths)
	remaps := droppedPathKeyRemaps(base.Paths, generated.Paths, out.Paths)
	genLinks := collectLinkValues(generated)
	baseLinks := collectLinkValues(base)
	linkCopies := map[*openapi3.Link]*openapi3.Link{}
	assignUniqueOperationIDs(&out, baseAuthoredOperations(base, &out), remaps, linkCopies)
	for orig, cp := range linkCopies {
		if _, ok := genLinks[orig]; ok {
			genLinks[cp] = struct{}{}
		}
		if _, ok := baseLinks[orig]; ok {
			baseLinks[cp] = struct{}{}
		}
	}
	if len(remaps) > 0 {
		retargetLocalPathRefs(&out, remaps, &linkRewriteOrigin{
			baseRemaps:    baseRemaps,
			genLinks:      genLinks,
			baseLinks:     baseLinks,
			opSourcePaths: opSourcePaths,
		})
	}
	filterDocumentPathParams(&out, generatedPaths, paramRemaps)
	// Index remaps are original-array -> final-array by parameter identity,
	// chosen per $ref origin so a base pointer is not interpreted against
	// the merged order. Filter remaps are only a fallback.
	rewriteParameterArrayPointers(&out, &paramRefRewrite{
		base:   identityParamRemaps(baseParamSnap, &out, remaps, generatedPaths),
		gen:    identityParamRemaps(genParamSnap, &out, remaps, generatedPaths),
		filter: paramRemaps,
		origin: baseOrigins,
		paths:  remaps,
	})
	applyMergedPathKeyOrder(base.Paths, generated.Paths, out.Paths)
	return &out
}

// baseAuthoredOperations reports merged path+method pairs whose operationId
// is preserved from base. A matching base path is found by templated shape
// (findPathByTemplate) so template parameter names may differ after
// canonicalization. The method is base-authored when that base operation
// exists and has a non-empty OperationID: base-only paths, base-only
// methods on shared paths, and merged operations where mergeOperation
// copied base.OperationID.
func baseAuthoredOperations(base, merged *openapi3.T) map[pathMethod]struct{} {
	if base == nil || base.Paths == nil || merged == nil || merged.Paths == nil {
		return nil
	}
	out := make(map[pathMethod]struct{})
	for _, po := range collectPathOperations(merged) {
		_, item := findPathByTemplate(base.Paths, po.path)
		if item == nil {
			continue
		}
		baseOp := item.GetOperation(po.method)
		if baseOp == nil || baseOp.OperationID == "" {
			continue
		}
		out[pathMethod{path: po.path, method: po.method}] = struct{}{}
	}
	return out
}

// droppedPathKeyRemaps records old path keys from base or generated that are
// no longer present on out but have a same-shape canonical key that is.
func droppedPathKeyRemaps(base, generated, out *openapi3.Paths) map[string]string {
	if out == nil {
		return nil
	}
	remaps := map[string]string{}
	recordDroppedPathKeys(remaps, base, out)
	recordDroppedPathKeys(remaps, generated, out)
	if len(remaps) == 0 {
		return nil
	}
	return remaps
}

// droppedPathKeys records old keys from paths that are absent on out but
// have a same-shape canonical key that is.
func droppedPathKeys(paths, out *openapi3.Paths) map[string]string {
	if out == nil || paths == nil {
		return nil
	}
	remaps := map[string]string{}
	recordDroppedPathKeys(remaps, paths, out)
	if len(remaps) == 0 {
		return nil
	}
	return remaps
}

func recordDroppedPathKeys(remaps map[string]string, paths, out *openapi3.Paths) {
	if remaps == nil || paths == nil || out == nil {
		return
	}
	for _, old := range paths.Keys() {
		if out.Value(old) != nil {
			continue
		}
		canonical, item := findPathByTemplate(out, old)
		if item == nil || canonical == "" || canonical == old {
			continue
		}
		remaps[old] = canonical
	}
}

// retargetLocalPathRefs rewrites same-document path pointers that still
// name a dropped path key. After Ref strings and inline operations are
// updated, locally owned PathItem aliases are rebound so in-memory
// operations match the retargeted target. External PathItem chains are
// not rebound.
func retargetLocalPathRefs(doc *openapi3.T, remaps map[string]string, origin *linkRewriteOrigin) {
	if doc == nil || len(remaps) == 0 {
		return
	}
	rt := &pathRefRetarget{
		doc:     doc,
		remaps:  remaps,
		seen:    make(map[*openapi3.Callback]*openapi3.Callback),
		walking: make(map[*openapi3.Callback]struct{}),
		opIDs:   operationIDLocations(doc),
	}
	if origin != nil {
		rt.baseRemaps = origin.baseRemaps
		rt.genLinks = origin.genLinks
		rt.baseLinks = origin.baseLinks
		rt.opSourcePaths = origin.opSourcePaths
	}
	if doc.Components != nil {
		cbs, cbsChanged := retargetCallbackMap(doc.Components.Callbacks, rt)
		links, linksChanged := retargetLinkMap(doc.Components.Links, rt)
		resps, respsChanged := retargetResponseMap(doc.Components.Responses, rt)
		if cbsChanged || linksChanged || respsChanged {
			comps := *doc.Components
			comps.Callbacks = cbs
			comps.Links = links
			comps.Responses = resps
			doc.Components = &comps
		}
	}
	if doc.Paths != nil {
		for _, path := range append([]string(nil), doc.Paths.Keys()...) {
			rt.sourcePath = path
			item := doc.Paths.Value(path)
			if next := retargetPathItemRefs(item, rt); next != item {
				doc.Paths.Set(path, next)
			}
		}
		rt.sourcePath = ""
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
			next := retargetPathItemRefs(item, rt)
			if next != item {
				changed = true
			}
			out[name] = next
		}
		if changed {
			doc.Webhooks = out
		}
	}
	rebindLocalPathItemAliases(doc, remaps)
}

type pathRefRetarget struct {
	doc            *openapi3.T
	remaps         map[string]string
	baseRemaps     map[string]string
	genLinks       map[*openapi3.Link]struct{}
	baseLinks      map[*openapi3.Link]struct{}
	opSourcePaths  map[pathMethod]string
	sourcePath     string
	sourceOrigPath string
	seen           map[*openapi3.Callback]*openapi3.Callback
	walking        map[*openapi3.Callback]struct{}
	opIDs          map[string]pathMethod
}

// linkRewriteOrigin tracks which document authored each link and which
// path keys that document dropped, so parameter-key and $request.path.*
// rewrites use only that document's remaps. opSourcePaths is the original
// generated path of each merged path+method, used when two generated
// templates collapse onto one retained key.
type linkRewriteOrigin struct {
	baseRemaps    map[string]string
	genLinks      map[*openapi3.Link]struct{}
	baseLinks     map[*openapi3.Link]struct{}
	opSourcePaths map[pathMethod]string
}

func collectLinkValues(doc *openapi3.T) map[*openapi3.Link]struct{} {
	if doc == nil {
		return nil
	}
	c := &linkValueCollector{
		out:      map[*openapi3.Link]struct{}{},
		seenItem: map[*openapi3.PathItem]struct{}{},
		seenOp:   map[*openapi3.Operation]struct{}{},
		seenCB:   map[*openapi3.Callback]struct{}{},
	}
	if doc.Paths != nil {
		for _, path := range doc.Paths.Keys() {
			c.pathItem(doc.Paths.Value(path))
		}
	}
	if doc.Components != nil {
		c.links(doc.Components.Links)
		for _, ref := range doc.Components.Responses {
			c.responseRef(ref)
		}
		for _, ref := range doc.Components.Callbacks {
			c.callbackRef(ref)
		}
	}
	for _, item := range doc.Webhooks {
		c.pathItem(item)
	}
	if len(c.out) == 0 {
		return nil
	}
	return c.out
}

type linkValueCollector struct {
	out      map[*openapi3.Link]struct{}
	seenItem map[*openapi3.PathItem]struct{}
	seenOp   map[*openapi3.Operation]struct{}
	seenCB   map[*openapi3.Callback]struct{}
}

func (c *linkValueCollector) pathItem(item *openapi3.PathItem) {
	if item == nil {
		return
	}
	if _, ok := c.seenItem[item]; ok {
		return
	}
	c.seenItem[item] = struct{}{}
	for _, op := range item.Operations() {
		c.operation(op)
	}
}

func (c *linkValueCollector) operation(op *openapi3.Operation) {
	if op == nil {
		return
	}
	if _, ok := c.seenOp[op]; ok {
		return
	}
	c.seenOp[op] = struct{}{}
	c.responses(op.Responses)
	for _, ref := range op.Callbacks {
		c.callbackRef(ref)
	}
}

func (c *linkValueCollector) callbackRef(ref *openapi3.CallbackRef) {
	if ref == nil || ref.Value == nil {
		return
	}
	c.callback(ref.Value)
}

func (c *linkValueCollector) callback(cb *openapi3.Callback) {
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

func (c *linkValueCollector) responses(resps *openapi3.Responses) {
	if resps == nil {
		return
	}
	for _, ref := range resps.Map() {
		c.responseRef(ref)
	}
}

func (c *linkValueCollector) responseRef(ref *openapi3.ResponseRef) {
	if ref == nil || ref.Value == nil {
		return
	}
	c.links(ref.Value.Links)
}

func (c *linkValueCollector) links(links openapi3.Links) {
	for _, ref := range links {
		if ref == nil || ref.Value == nil {
			continue
		}
		c.out[ref.Value] = struct{}{}
	}
}

func operationIDLocations(doc *openapi3.T) map[string]pathMethod {
	if doc == nil || doc.Paths == nil {
		return nil
	}
	out := make(map[string]pathMethod)
	keys := append([]string(nil), doc.Paths.Keys()...)
	sort.Strings(keys)
	for _, path := range keys {
		item := doc.Paths.Value(path)
		if item == nil {
			continue
		}
		for method, op := range item.Operations() {
			if op == nil || op.OperationID == "" {
				continue
			}
			if _, exists := out[op.OperationID]; !exists {
				out[op.OperationID] = pathMethod{path: path, method: method}
			}
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func recordOperationSourcePaths(dst map[pathMethod]string, canonical, source string, item *openapi3.PathItem) {
	if dst == nil || item == nil || canonical == "" || source == "" {
		return
	}
	for method, op := range item.Operations() {
		if op == nil || method == "" {
			continue
		}
		dst[pathMethod{path: canonical, method: method}] = source
	}
}

func (rt *pathRefRetarget) operationSourcePath(loc pathMethod) string {
	if rt == nil || len(rt.opSourcePaths) == 0 {
		return ""
	}
	return rt.opSourcePaths[loc]
}

func rewriteLocalPathPointer(ref string, remaps map[string]string) (string, bool) {
	token, suffix, found, ok := splitLocalPathPointer(ref)
	if !ok {
		return ref, false
	}
	neu, ok := remaps[unescapeJSONPointerToken(token)]
	if !ok {
		return ref, false
	}
	// Rebuild, then percent-encode so URI parsers recover this pointer.
	// Otherwise '%' in a token (path key /files/%25/{fileID}) is treated as an
	// escape and the ref targets /files/%/{fileID}. The suffix was decoded with
	// the rest of the fragment, so re-encode each of its '/' segments too.
	next := "#/paths/" + encodeURIFragmentSegment(escapeJSONPointerToken(neu))
	if found {
		next += "/" + encodeURIFragmentPath(suffix)
	}
	if next == ref {
		return ref, false
	}
	return next, true
}

func splitLocalPathPointer(ref string) (token, suffix string, found, ok bool) {
	if !strings.HasPrefix(ref, "#") {
		return "", "", false, false
	}
	// RFC 6901 §6: percent-decode the entire URI fragment before splitting
	// JSON Pointer tokens. "%2F" is a separator; "~1" is a literal '/' in a token.
	decoded, err := url.PathUnescape(ref[1:])
	if err != nil {
		return "", "", false, false
	}
	if !strings.HasPrefix(decoded, "/paths/") {
		return "", "", false, false
	}
	rest := decoded[len("/paths/"):]
	token, suffix, found = strings.Cut(rest, "/")
	return token, suffix, found, true
}

func localPathFromPointer(ref string) (string, bool) {
	token, _, _, ok := splitLocalPathPointer(ref)
	if !ok {
		return "", false
	}
	key := unescapeJSONPointerToken(token)
	if key == "" {
		return "", false
	}
	return key, true
}

func sameDocumentRef(ref string) bool {
	return ref == "" || strings.HasPrefix(ref, "#")
}

// jsonPointerTokens returns RFC 6901 tokens for a same-document JSON Pointer
// ($ref starting with '#'). The URI fragment is percent-decoded first.
func jsonPointerTokens(ref string) ([]string, bool) {
	return decodeLocalJSONPointerFragment(ref)
}

// encodeURIFragmentPath percent-encodes each slash-separated fragment segment
// so JSON Pointer '/' separators stay literal.
func encodeURIFragmentPath(s string) string {
	parts := strings.Split(s, "/")
	for i, p := range parts {
		parts[i] = encodeURIFragmentSegment(p)
	}
	return strings.Join(parts, "/")
}

// encodeURIFragmentSegment percent-encodes bytes that RFC 3986 does not allow
// unescaped in a URI fragment (unreserved, sub-delims, ':', '@', '?').
// '{' and '}' are left as-is so OpenAPI path templates match existing
// #/paths/~1files~1{fileID} refs; kin-openapi resolves either form.
func encodeURIFragmentSegment(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if uriFragmentByteAllowed(c) {
			b.WriteByte(c)
			continue
		}
		const hex = "0123456789ABCDEF"
		b.WriteByte('%')
		b.WriteByte(hex[c>>4])
		b.WriteByte(hex[c&0x0F])
	}
	return b.String()
}

func uriFragmentByteAllowed(c byte) bool {
	if 'A' <= c && c <= 'Z' || 'a' <= c && c <= 'z' || '0' <= c && c <= '9' {
		return true
	}
	switch c {
	case '-', '.', '_', '~',
		'!', '$', '&', '\'', '(', ')', '*', '+', ',', ';', '=',
		':', '@', '?',
		'{', '}':
		return true
	}
	return false
}

func retargetCallbackMap(cbs openapi3.Callbacks, rt *pathRefRetarget) (openapi3.Callbacks, bool) {
	if len(cbs) == 0 {
		return cbs, false
	}
	changed := false
	out := make(openapi3.Callbacks, len(cbs))
	for k, ref := range cbs {
		nr := retargetCallbackRef(ref, rt)
		out[k] = nr
		if nr != ref {
			changed = true
		}
	}
	if !changed {
		return cbs, false
	}
	return out, true
}

func retargetCallbackRef(ref *openapi3.CallbackRef, rt *pathRefRetarget) *openapi3.CallbackRef {
	if ref == nil {
		return nil
	}
	nextRef, refChanged := rewriteLocalPathPointer(ref.Ref, rt.remaps)
	nextVal := ref.Value
	valChanged := false
	// Ownership follows the (possibly remapped) $ref chain at every hop,
	// matching rewriteStaleLinkOperationIDs. pathRemaps rewrite dropped
	// path keys so a hop through #/paths/~1u~1{uid}/... still resolves.
	// The Ref string itself is still rewritten when it is a local path
	// pointer.
	if ref.Value != nil && !externallyOwnedComponentRef(rt.doc, nextRef, "callbacks", rt.remaps) {
		nextVal = retargetCallback(ref.Value, rt)
		valChanged = nextVal != ref.Value
	}
	if !refChanged && !valChanged {
		return ref
	}
	cp := *ref
	if refChanged {
		cp.Ref = nextRef
	}
	if valChanged {
		cp.Value = nextVal
	}
	return &cp
}

func retargetCallback(cb *openapi3.Callback, rt *pathRefRetarget) *openapi3.Callback {
	if cb == nil {
		return nil
	}
	if prev, ok := rt.seen[cb]; ok {
		return prev
	}
	if _, inProgress := rt.walking[cb]; inProgress {
		// Cycle: do not record the original as the rewritten result.
		return cb
	}
	rt.walking[cb] = struct{}{}
	m := cb.Map()
	changed := false
	nextItems := make(map[string]*openapi3.PathItem, len(m))
	for k, item := range m {
		next := retargetPathItemRefs(item, rt)
		nextItems[k] = next
		if next != item {
			changed = true
		}
	}
	delete(rt.walking, cb)
	if !changed {
		rt.seen[cb] = cb
		return cb
	}
	out := openapi3.NewCallbackWithCapacity(len(nextItems))
	out.Extensions = cb.Extensions
	out.Origin = cb.Origin
	for _, k := range cb.Keys() {
		out.Set(k, nextItems[k])
	}
	rt.seen[cb] = out
	return out
}

func retargetPathItemRefs(item *openapi3.PathItem, rt *pathRefRetarget) *openapi3.PathItem {
	if item == nil {
		return nil
	}
	if item.Ref != "" {
		// Rewrite the $ref string when it names a dropped path key.
		// Resolved operations on locally owned aliases are rebound
		// afterwards (rebindLocalPathItemAliases) so both views expose
		// the retargeted operation. External chains are left as stored.
		next, ok := rewriteLocalPathPointer(item.Ref, rt.remaps)
		if !ok {
			return item
		}
		cp := *item
		cp.Ref = next
		return &cp
	}
	var cp *openapi3.PathItem
	for method, op := range item.Operations() {
		nop := retargetOperationRefs(op, rt, method)
		if nop == op {
			continue
		}
		if cp == nil {
			cloned := *item
			cp = &cloned
		}
		cp.SetOperation(method, nop)
	}
	if cp == nil {
		return item
	}
	return cp
}

// rebindLocalPathItemAliases copy-on-write updates callback, webhook, and
// component-callback PathItems whose $ref chain is locally owned so
// in-memory operations match the retargeted target. retargetPathItemRefs
// rewrites local path $ref strings but leaves resolved operations on
// those aliases, so a caller following the in-memory alias would see
// pre-retarget parameter keys. Chains that reach an external PathItem,
// cycle, or unresolvable pointer are not rebound. Stored $ref strings
// are unchanged except where remaps already rewrote them.
func rebindLocalPathItemAliases(doc *openapi3.T, remaps map[string]string) {
	if doc == nil {
		return
	}
	w := &pathItemAliasRebinder{
		doc:       doc,
		remaps:    remaps,
		seenItem:  make(map[*openapi3.PathItem]*openapi3.PathItem),
		seenOp:    make(map[*openapi3.Operation]*openapi3.Operation),
		seenCB:    make(map[*openapi3.Callback]*openapi3.Callback),
		pendingOp: make(map[*openapi3.Operation]*openapi3.Operation),
	}
	if doc.Components != nil && len(doc.Components.Callbacks) > 0 {
		names := make([]string, 0, len(doc.Components.Callbacks))
		for name := range doc.Components.Callbacks {
			names = append(names, name)
		}
		sort.Strings(names)
		changed := false
		out := make(openapi3.Callbacks, len(doc.Components.Callbacks))
		for k, v := range doc.Components.Callbacks {
			out[k] = v
		}
		for _, name := range names {
			ref := out[name]
			next := w.callbackRef(ref)
			if next != ref {
				out[name] = next
				changed = true
			}
		}
		if changed {
			comps := *doc.Components
			comps.Callbacks = out
			doc.Components = &comps
		}
	}
	if doc.Paths != nil {
		for _, path := range append([]string(nil), doc.Paths.Keys()...) {
			item := doc.Paths.Value(path)
			if next := w.pathItem(item); next != item {
				doc.Paths.Set(path, next)
			}
		}
	}
	if len(doc.Webhooks) == 0 {
		return
	}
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

type pathItemAliasRebinder struct {
	doc      *openapi3.T
	remaps   map[string]string
	seenItem map[*openapi3.PathItem]*openapi3.PathItem
	seenOp   map[*openapi3.Operation]*openapi3.Operation
	seenCB   map[*openapi3.Callback]*openapi3.Callback
	// pendingOp is the published shallow copy of an operation that still
	// needs its callbacks rebound. Re-entrant aliases copy this pointer
	// from an in-progress PathItem; operation() fills it in place.
	pendingOp map[*openapi3.Operation]*openapi3.Operation
}

func (w *pathItemAliasRebinder) pathItem(item *openapi3.PathItem) *openapi3.PathItem {
	if item == nil {
		return nil
	}
	if next, ok := w.seenItem[item]; ok {
		return next
	}
	if item.Ref != "" {
		if externallyOwnedComponentRef(w.doc, item.Ref, "pathItems", w.remaps) {
			w.seenItem[item] = item
			return item
		}
		target := followLocalPathItemRefChain(w.doc, item.Ref, w.remaps)
		if target == nil || target == item {
			w.seenItem[item] = item
			return item
		}
		// Publish a shared copy before rebinding the target so a
		// cycle or re-entry observes the same object that becomes
		// the final result. Fill the copy in place; do not mutate item.
		placeholder := copyPathItemKeepingRef(item)
		w.seenItem[item] = placeholder
		w.seenItem[placeholder] = placeholder
		rebound := w.pathItem(target)
		if rebound == nil {
			w.seenItem[item] = item
			w.seenItem[placeholder] = item
			return item
		}
		for method, op := range rebound.Operations() {
			placeholder.SetOperation(method, op)
		}
		return placeholder
	}
	// Publish a shared copy and attach operation placeholders before
	// walking callbacks so a re-entrant alias that copies this item's
	// operations shares the objects that finish as the final result.
	placeholder := copyPathItemKeepingRef(item)
	w.seenItem[item] = placeholder
	w.seenItem[placeholder] = placeholder
	ops := item.Operations()
	for method, op := range ops {
		placeholder.SetOperation(method, w.publishOperation(op))
	}
	changed := false
	for method, op := range ops {
		nop := w.operation(op)
		if nop != op {
			changed = true
		}
		placeholder.SetOperation(method, nop)
	}
	if !changed {
		w.seenItem[item] = item
		w.seenItem[placeholder] = item
		return item
	}
	return placeholder
}

// publishOperation records a stable result for op before any callback
// walk. Operations without callbacks stay the original pointer.
// Operations with callbacks get a shallow copy that operation() fills
// in place.
func (w *pathItemAliasRebinder) publishOperation(op *openapi3.Operation) *openapi3.Operation {
	if op == nil {
		return nil
	}
	if next, ok := w.seenOp[op]; ok {
		return next
	}
	if len(op.Callbacks) == 0 {
		w.seenOp[op] = op
		return op
	}
	cp := *op
	w.seenOp[op] = &cp
	w.seenOp[&cp] = &cp
	w.pendingOp[op] = &cp
	return &cp
}

func (w *pathItemAliasRebinder) operation(op *openapi3.Operation) *openapi3.Operation {
	if op == nil {
		return nil
	}
	placeholder := w.publishOperation(op)
	pending, needFill := w.pendingOp[op]
	if !needFill {
		return placeholder
	}
	delete(w.pendingOp, op)
	cbs, changed := w.callbackMap(op.Callbacks)
	if !changed {
		w.seenOp[op] = op
		w.seenOp[pending] = op
		return op
	}
	pending.Callbacks = cbs
	return pending
}

func (w *pathItemAliasRebinder) callbackMap(cbs openapi3.Callbacks) (openapi3.Callbacks, bool) {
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

func (w *pathItemAliasRebinder) callbackRef(ref *openapi3.CallbackRef) *openapi3.CallbackRef {
	if ref == nil || ref.Value == nil {
		return ref
	}
	if externallyOwnedComponentRef(w.doc, ref.Ref, "callbacks", w.remaps) {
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

func (w *pathItemAliasRebinder) callback(cb *openapi3.Callback) *openapi3.Callback {
	if cb == nil {
		return nil
	}
	if next, ok := w.seenCB[cb]; ok {
		return next
	}
	// Publish a stable copy before walking PathItems so a re-entrant
	// $ref (path operation -> this callback, while this callback's
	// expression aliases that path) observes the same object that
	// becomes the final result. Fill the copy in place; do not mutate cb.
	out := cloneCallbackShallow(cb)
	w.seenCB[cb] = out
	w.seenCB[out] = out
	changed := false
	for _, k := range cb.Keys() {
		item := cb.Value(k)
		next := w.pathItem(item)
		if next != item {
			changed = true
		}
		out.Set(k, next)
	}
	if !changed {
		w.seenCB[cb] = cb
		w.seenCB[out] = cb
		return cb
	}
	return out
}

func retargetOperationRefs(op *openapi3.Operation, rt *pathRefRetarget, method string) *openapi3.Operation {
	if op == nil {
		return nil
	}
	// Callback requests are not the parent operation; $request.path.*
	// rewrites must not use the parent path's source rename.
	savedPath := rt.sourcePath
	savedOrig := rt.sourceOrigPath
	rt.sourcePath = ""
	rt.sourceOrigPath = ""
	cbs, cbsChanged := retargetCallbackMap(op.Callbacks, rt)
	rt.sourcePath = savedPath
	rt.sourceOrigPath = rt.operationSourcePath(pathMethod{path: savedPath, method: method})
	resps := retargetResponses(op.Responses, rt)
	rt.sourcePath = savedPath
	rt.sourceOrigPath = savedOrig
	if !cbsChanged && resps == op.Responses {
		return op
	}
	cp := *op
	cp.Callbacks = cbs
	cp.Responses = resps
	return &cp
}

func retargetResponses(resps *openapi3.Responses, rt *pathRefRetarget) *openapi3.Responses {
	if resps == nil || resps.Len() == 0 {
		return resps
	}
	type pair struct {
		status string
		ref    *openapi3.ResponseRef
	}
	pairs := make([]pair, 0, resps.Len())
	changed := false
	for status, ref := range resps.Map() {
		nr := retargetResponseRef(ref, rt)
		if nr != ref {
			changed = true
		}
		pairs = append(pairs, pair{status, nr})
	}
	if !changed {
		return resps
	}
	out := openapi3.NewResponsesWithCapacity(len(pairs))
	out.Extensions = resps.Extensions
	out.Origin = resps.Origin
	for _, p := range pairs {
		out.Set(p.status, p.ref)
	}
	return out
}

func retargetResponseMap(resps openapi3.ResponseBodies, rt *pathRefRetarget) (openapi3.ResponseBodies, bool) {
	if len(resps) == 0 {
		return resps, false
	}
	changed := false
	out := make(openapi3.ResponseBodies, len(resps))
	for k, ref := range resps {
		nr := retargetResponseRef(ref, rt)
		out[k] = nr
		if nr != ref {
			changed = true
		}
	}
	if !changed {
		return resps, false
	}
	return out, true
}

func retargetResponseRef(ref *openapi3.ResponseRef, rt *pathRefRetarget) *openapi3.ResponseRef {
	if ref == nil {
		return nil
	}
	nextRef, refChanged := rewriteLocalPathPointer(ref.Ref, rt.remaps)
	nextVal := ref.Value
	valChanged := false
	if ref.Value != nil && !externallyOwnedComponentRef(rt.doc, nextRef, "responses", rt.remaps) {
		links, changed := retargetLinkMap(ref.Value.Links, rt)
		if changed {
			rv := *ref.Value
			rv.Links = links
			nextVal = &rv
			valChanged = true
		}
	}
	if !refChanged && !valChanged {
		return ref
	}
	cp := *ref
	if refChanged {
		cp.Ref = nextRef
	}
	if valChanged {
		cp.Value = nextVal
	}
	return &cp
}

func retargetLinkMap(links openapi3.Links, rt *pathRefRetarget) (openapi3.Links, bool) {
	if len(links) == 0 {
		return links, false
	}
	changed := false
	out := make(openapi3.Links, len(links))
	for k, ref := range links {
		nr := retargetLinkRef(ref, rt)
		out[k] = nr
		if nr != ref {
			changed = true
		}
	}
	if !changed {
		return links, false
	}
	return out, true
}

func retargetLinkRef(ref *openapi3.LinkRef, rt *pathRefRetarget) *openapi3.LinkRef {
	if ref == nil {
		return nil
	}
	nextRef, refChanged := rewriteLocalPathPointer(ref.Ref, rt.remaps)
	nextVal := ref.Value
	valChanged := false
	exprChanged := false
	if ref.Value != nil && !externallyOwnedComponentRef(rt.doc, nextRef, "links", rt.remaps) {
		if v, changed, exprs := retargetLinkValue(ref.Value, rt); changed {
			nextVal = v
			valChanged = true
			exprChanged = exprs
		}
	}
	if !refChanged && !valChanged {
		return ref
	}
	cp := *ref
	if refChanged {
		cp.Ref = nextRef
	}
	if valChanged {
		cp.Value = nextVal
		// Serialization writes $ref and drops the rewritten value. Inline
		// at this use site when a source-path rename changed expressions.
		if exprChanged && ref.Ref != "" {
			cp.Ref = ""
		}
	}
	return &cp
}

func retargetLinkValue(link *openapi3.Link, rt *pathRefRetarget) (*openapi3.Link, bool, bool) {
	if link == nil {
		return nil, false, false
	}
	nextOp, opChanged := rewriteLocalPathPointer(link.OperationRef, rt.remaps)
	params, paramsChanged := rewriteLinkParameterKeys(link.Parameters, linkTargetPathParamRenames(link, rt))
	params, body, exprChanged := rewriteLinkRequestPathExprs(params, link.RequestBody, linkSourcePathParamRenames(link, rt))
	if !opChanged && !paramsChanged && !exprChanged {
		return link, false, false
	}
	cp := *link
	if opChanged {
		cp.OperationRef = nextOp
	}
	if paramsChanged || exprChanged {
		cp.Parameters = params
	}
	if exprChanged {
		cp.RequestBody = body
	}
	return &cp, true, exprChanged
}

func linkTargetPathParamRenames(link *openapi3.Link, rt *pathRefRetarget) map[string]string {
	if link == nil || rt == nil {
		return nil
	}
	var oldPath, newPath string
	if key, ok := localPathFromPointer(link.OperationRef); ok {
		remaps := linkOriginRemaps(link, rt)
		if neu, mapped := remaps[key]; mapped {
			oldPath, newPath = key, neu
		}
	} else if link.OperationID != "" && rt.opIDs != nil {
		if loc, ok := rt.opIDs[link.OperationID]; ok {
			newPath = loc.path
			if linkFromGenerated(link, rt) {
				oldPath = loc.path
				if orig := rt.operationSourcePath(loc); orig != "" {
					oldPath = orig
				}
				// The operation kept its generated path; a dropped base
				// key may still have landed on this same retained path.
				if oldPath == newPath {
					if baseOld, baseNew := uniqueRemapTargeting(rt.baseRemaps, newPath); baseOld != "" {
						oldPath, newPath = baseOld, baseNew
					}
				}
			} else {
				oldPath, newPath = uniqueRemapTargeting(linkOriginRemaps(link, rt), loc.path)
			}
		}
	}
	if oldPath == "" || newPath == "" {
		return nil
	}
	return pathParamNameMapping(oldPath, newPath)
}

func linkSourcePathParamRenames(link *openapi3.Link, rt *pathRefRetarget) map[string]string {
	if link == nil || rt == nil || rt.sourcePath == "" {
		return nil
	}
	if !linkFromGenerated(link, rt) {
		return nil
	}
	oldPath := rt.sourceOrigPath
	if oldPath == "" || oldPath == rt.sourcePath {
		return nil
	}
	return pathParamNameMapping(oldPath, rt.sourcePath)
}

func linkFromGenerated(link *openapi3.Link, rt *pathRefRetarget) bool {
	if link == nil || rt == nil {
		return false
	}
	if len(rt.genLinks) == 0 && len(rt.baseLinks) == 0 {
		return false
	}
	_, ok := rt.genLinks[link]
	return ok
}

func uniqueRemapTargeting(remaps map[string]string, newPath string) (oldPath, mapped string) {
	if len(remaps) == 0 || newPath == "" {
		return "", ""
	}
	for old, neu := range remaps {
		if neu != newPath {
			continue
		}
		if oldPath == "" || old < oldPath {
			oldPath, mapped = old, neu
		}
	}
	return oldPath, mapped
}

func linkOriginRemaps(link *openapi3.Link, rt *pathRefRetarget) map[string]string {
	if rt == nil {
		return nil
	}
	if len(rt.genLinks) == 0 && len(rt.baseLinks) == 0 {
		return rt.remaps
	}
	if _, ok := rt.genLinks[link]; ok {
		// Generated keys use generated names; the target may also have
		// moved because a base path was dropped. Use every remap.
		return rt.remaps
	}
	if _, ok := rt.baseLinks[link]; ok {
		return rt.baseRemaps
	}
	return nil
}

const requestPathExprPrefix = "$request.path."

func rewriteLinkRequestPathExprs(params map[string]any, body any, names map[string]string) (map[string]any, any, bool) {
	if len(names) == 0 {
		return params, body, false
	}
	changed := false
	nextParams := params
	if len(params) > 0 {
		nextParams = make(map[string]any, len(params))
		for k, v := range params {
			nv, ok := rewriteRequestPathExpr(v, names)
			if ok {
				changed = true
			}
			nextParams[k] = nv
		}
		if !changed {
			nextParams = params
		}
	}
	nextBody, bodyChanged := rewriteRequestPathExpr(body, names)
	if !bodyChanged {
		nextBody = body
	}
	return nextParams, nextBody, changed || bodyChanged
}

func rewriteRequestPathExpr(v any, names map[string]string) (any, bool) {
	s, ok := v.(string)
	if !ok || !strings.HasPrefix(s, requestPathExprPrefix) {
		return v, false
	}
	old := s[len(requestPathExprPrefix):]
	if neu, mapped := names[old]; mapped {
		return requestPathExprPrefix + neu, true
	}
	return v, false
}

func rewriteLinkParameterKeys(params map[string]any, names map[string]string) (map[string]any, bool) {
	if len(params) == 0 || len(names) == 0 {
		return params, false
	}
	keys := make([]string, 0, len(params))
	desired := make(map[string]string, len(params))
	anyMapped := false
	for k := range params {
		keys = append(keys, k)
		next := rewriteLinkParameterKey(k, names)
		desired[k] = next
		if next != k {
			anyMapped = true
		}
	}
	if !anyMapped {
		return params, false
	}
	sort.Strings(keys)
	final := make(map[string]string, len(desired))
	for k, v := range desired {
		final[k] = v
	}
	for {
		stayers := make(map[string]struct{}, len(keys))
		claims := make(map[string]int, len(keys))
		for _, k := range keys {
			dest := final[k]
			claims[dest]++
			if dest == k {
				stayers[k] = struct{}{}
			}
		}
		changed := false
		for _, k := range keys {
			dest := final[k]
			if dest == k {
				continue
			}
			if _, stay := stayers[dest]; stay || claims[dest] > 1 {
				final[k] = k
				changed = true
			}
		}
		if !changed {
			break
		}
	}
	out := make(map[string]any, len(params))
	changed := false
	for _, k := range keys {
		next := final[k]
		if next != k {
			changed = true
		}
		out[next] = params[k]
	}
	if !changed {
		return params, false
	}
	return out, true
}

func rewriteLinkParameterKey(key string, names map[string]string) string {
	const pathPrefix = "path."
	if strings.HasPrefix(key, pathPrefix) {
		old := key[len(pathPrefix):]
		if neu, ok := names[old]; ok {
			return pathPrefix + neu
		}
		return key
	}
	if i := strings.IndexByte(key, '.'); i >= 0 {
		switch key[:i] {
		case "query", "header", "cookie":
			return key
		}
	}
	if neu, ok := names[key]; ok {
		return neu
	}
	return key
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

func mergePathItem(base, gen *openapi3.PathItem, ctx *schemaMergeCtx, inheritDocSecurity bool) *openapi3.PathItem {
	if gen == nil {
		return base
	}
	if base == nil {
		if inheritDocSecurity {
			clearInferredOperationSecurity(gen)
		}
		return gen
	}
	out := *gen
	out.Summary = firstNonEmpty(base.Summary, gen.Summary)
	out.Description = firstNonEmpty(base.Description, gen.Description)
	if base.Servers != nil {
		out.Servers = base.Servers
	}
	out.Parameters = mergeParametersKeepExtra(base.Parameters, gen.Parameters, paramOrigins(ctx))

	ops := map[string]*openapi3.Operation{}
	for method, op := range gen.Operations() {
		ops[method] = mergeOperation(base.GetOperation(method), op, out.Parameters, ctx, inheritDocSecurity)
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

func mergeOperation(base, gen *openapi3.Operation, pathParams openapi3.Parameters, ctx *schemaMergeCtx, inheritDocSecurity bool) *openapi3.Operation {
	if gen == nil {
		return base
	}
	if base == nil {
		if inheritDocSecurity {
			gen = clearInferredOp(gen)
		}
		if len(pathParams) == 0 {
			return gen
		}
		params := mergeOperationParameters(nil, gen.Parameters, pathParams, paramOrigins(ctx))
		cp := *gen
		cp.Parameters = params
		return &cp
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
	clearedInferred := false
	if base.Security != nil {
		out.Security = base.Security
	} else if inheritDocSecurity && isInferredOperation(&out) {
		// Base operation has no operation-level security and inherits a
		// non-empty document-level policy. Leave security unset so the
		// merged operation keeps inheriting; generated inferred schemes
		// must not override that policy. Explicit generated security,
		// including security: [], is preserved.
		out.Security = nil
		clearedInferred = true
	}
	if base.Servers != nil && len(*base.Servers) > 0 {
		out.Servers = base.Servers
	}
	if base.ExternalDocs != nil {
		out.ExternalDocs = base.ExternalDocs
	}
	out.Parameters = mergeOperationParameters(base.Parameters, gen.Parameters, pathParams, paramOrigins(ctx))
	if clearedInferred {
		restoreMatcherHeaderParams(&out)
	}
	out.RequestBody = mergeRequestBodyRef(base.RequestBody, gen.RequestBody, ctx)
	out.Responses = mergeResponsesPreserve(base.Responses, gen.Responses, ctx)
	out.Callbacks = mergeOperationCallbacks(base.Callbacks, gen.Callbacks)
	return &out
}

func clearInferredOperationSecurity(item *openapi3.PathItem) {
	if item == nil {
		return
	}
	for method, op := range item.Operations() {
		cleared := clearInferredOp(op)
		if cleared != op {
			item.SetOperation(method, cleared)
		}
	}
}

func isInferredOperation(op *openapi3.Operation) bool {
	if op == nil || op.Extensions == nil {
		return false
	}
	v, ok := op.Extensions[extInferredSecurity]
	if !ok || v == nil {
		return false
	}
	switch rec := v.(type) {
	case *inferredSecurityMarker:
		if rec == nil || op.Security != rec.ptr {
			return false
		}
		return securityReqsDeepEqual(op.Security, &rec.val)
	case *openapi3.SecurityRequirements:
		return securityReqsStillInferred(op.Security, rec)
	default:
		return false
	}
}

func securityReqsStillInferred(cur, recorded *openapi3.SecurityRequirements) bool {
	if cur == recorded {
		return true
	}
	return securityReqsDeepEqual(cur, recorded)
}

func securityReqsDeepEqual(cur, recorded *openapi3.SecurityRequirements) bool {
	if cur == nil || recorded == nil {
		return cur == recorded
	}
	return reflect.DeepEqual(*cur, *recorded)
}

func operationMatcherHeaders(op *openapi3.Operation) []string {
	if op == nil || op.Extensions == nil {
		return nil
	}
	v, ok := op.Extensions[extMatcherHeaders]
	if !ok || v == nil {
		return nil
	}
	switch names := v.(type) {
	case []string:
		return names
	case []any:
		out := make([]string, 0, len(names))
		for _, n := range names {
			s, ok := n.(string)
			if !ok || s == "" {
				continue
			}
			out = append(out, s)
		}
		return out
	default:
		return nil
	}
}

func clearInferredOp(op *openapi3.Operation) *openapi3.Operation {
	if op == nil || op.Security == nil || !isInferredOperation(op) {
		return op
	}
	cp := *op
	cp.Security = nil
	restoreMatcherHeaderParams(&cp)
	return &cp
}

func restoreMatcherHeaderParams(op *openapi3.Operation) {
	if op == nil {
		return
	}
	names := operationMatcherHeaders(op)
	if len(names) == 0 {
		return
	}
	existing := map[string]bool{}
	for _, p := range op.Parameters {
		if p == nil || p.Value == nil || p.Value.In != openapi3.ParameterInHeader {
			continue
		}
		existing[http.CanonicalHeaderKey(p.Value.Name)] = true
	}
	var added openapi3.Parameters
	for _, name := range names {
		if name == "" {
			continue
		}
		canon := http.CanonicalHeaderKey(name)
		if existing[canon] {
			continue
		}
		existing[canon] = true
		added = append(added, &openapi3.ParameterRef{
			Value: &openapi3.Parameter{
				Name:     name,
				In:       openapi3.ParameterInHeader,
				Required: true,
				Schema:   &openapi3.SchemaRef{Value: openapi3.NewStringSchema()},
			},
		})
	}
	if len(added) == 0 {
		return
	}
	op.Parameters = append(append(openapi3.Parameters(nil), op.Parameters...), added...)
}

// mergeOperationCallbacks keeps generated callback entries and fills in base
// keys that generation omitted. An empty generated map yields the base map.
func mergeOperationCallbacks(base, gen openapi3.Callbacks) openapi3.Callbacks {
	if len(gen) == 0 {
		return base
	}
	if len(base) == 0 {
		return gen
	}
	return mergeComponentMap(base, gen)
}

// mergeOperationParameters keeps matching base operation parameters, filling
// empty fields from generated, then appends generated-only and leftover base
// operation parameters. When the base operation has no matching parameter,
// inherited (path-item) parameters of the same name and location are used so
// a generated operation parameter does not shadow the path-level definition.
// Path-level duplicates are stripped later by withoutPathItemParameters.
func mergeOperationParameters(base, gen, inherited openapi3.Parameters, origins *paramRefOrigins) openapi3.Parameters {
	seen := map[string]bool{}
	var out openapi3.Parameters
	for _, g := range gen {
		key, ok := parameterIdentity(g)
		if !ok || seen[key] {
			continue
		}
		seen[key] = true
		if b := parameterByIdentity(base, key); b != nil {
			out = append(out, mergeParameterRef(b, g, origins))
			continue
		}
		if b := parameterByIdentity(inherited, key); b != nil {
			out = append(out, mergeParameterRef(b, g, origins))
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

func filterDocumentPathParams(doc *openapi3.T, paths map[string]struct{}, remaps *paramArrayRemaps) {
	if doc == nil || doc.Paths == nil || len(paths) == 0 {
		return
	}
	for path := range paths {
		item := doc.Paths.Value(path)
		filtered := filterPathItemParamsRecording(item, path, path, remaps)
		if filtered != item {
			doc.Paths.Set(path, filtered)
		}
	}
}

func filterPathItemParamsRecording(item *openapi3.PathItem, fromPath, storePath string, remaps *paramArrayRemaps) *openapi3.PathItem {
	filtered, pathRemap, opRemaps := filterPathItemParamsToTemplate(item, fromPath)
	if remaps != nil {
		remaps.add(storePath, "", pathRemap)
		for method, m := range opRemaps {
			remaps.add(storePath, method, m)
		}
	}
	return filtered
}

// filterPathItemParamsToTemplate drops in:path parameters whose names are not
// placeholders in path. Query, header, and cookie parameters are unchanged.
// The input is returned when nothing changes.
func filterPathItemParamsToTemplate(item *openapi3.PathItem, path string) (*openapi3.PathItem, *paramIndexRemap, map[string]*paramIndexRemap) {
	if item == nil {
		return item, nil, nil
	}
	allowed := pathTemplateParamSet(path)
	newParams, pathRemap, paramsChanged := filterOpenAPIParamsToTemplate(item.Parameters, allowed)
	var out *openapi3.PathItem
	ensure := func() *openapi3.PathItem {
		if out == nil {
			cp := *item
			out = &cp
		}
		return out
	}
	if paramsChanged {
		ensure().Parameters = newParams
	}
	var opRemaps map[string]*paramIndexRemap
	for method, op := range item.Operations() {
		if op == nil {
			continue
		}
		filtered, remap, changed := filterOpenAPIParamsToTemplate(op.Parameters, allowed)
		if remap != nil {
			if opRemaps == nil {
				opRemaps = map[string]*paramIndexRemap{}
			}
			opRemaps[strings.ToLower(method)] = remap
		}
		if !changed {
			continue
		}
		cp := *op
		cp.Parameters = filtered
		ensure().SetOperation(method, &cp)
	}
	if out == nil {
		return item, pathRemap, opRemaps
	}
	return out, pathRemap, opRemaps
}

func filterOpenAPIParamsToTemplate(params openapi3.Parameters, allowed map[string]struct{}) (openapi3.Parameters, *paramIndexRemap, bool) {
	if len(params) == 0 {
		return params, nil, false
	}
	out := make(openapi3.Parameters, 0, len(params))
	oldToNew := make([]int, len(params))
	dropped := make([]*openapi3.ParameterRef, len(params))
	skipped := false
	for i, p := range params {
		if p != nil && p.Value != nil && p.Value.In == openapi3.ParameterInPath {
			if _, ok := allowed[p.Value.Name]; !ok {
				oldToNew[i] = -1
				dropped[i] = p
				skipped = true
				continue
			}
		}
		oldToNew[i] = len(out)
		out = append(out, p)
	}
	if !skipped {
		return params, nil, false
	}
	return out, &paramIndexRemap{oldToNew: oldToNew, dropped: dropped}, true
}

type paramArrayRemaps struct {
	m    map[string]*paramIndexRemap
	orig map[string]struct{}
}

type paramIndexRemap struct {
	oldToNew []int
	dropped  []*openapi3.ParameterRef
}

func newParamArrayRemaps() *paramArrayRemaps {
	return &paramArrayRemaps{m: map[string]*paramIndexRemap{}}
}

func paramArrayRemapKey(path, method string) string {
	return path + "\x00" + method
}

func (r *paramArrayRemaps) add(path, method string, next *paramIndexRemap) {
	if r == nil || next == nil {
		return
	}
	if r.m == nil {
		r.m = map[string]*paramIndexRemap{}
	}
	key := paramArrayRemapKey(path, method)
	if existing := r.m[key]; existing != nil {
		existing.compose(next)
		return
	}
	r.m[key] = next
}

func (r *paramArrayRemaps) lookup(path, method string) *paramIndexRemap {
	if r == nil || len(r.m) == 0 {
		return nil
	}
	return r.m[paramArrayRemapKey(path, method)]
}

func (r *paramArrayRemaps) empty() bool {
	return r == nil || len(r.m) == 0
}

func (r *paramArrayRemaps) markOrig(path, method string) {
	if r == nil {
		return
	}
	if r.orig == nil {
		r.orig = map[string]struct{}{}
	}
	r.orig[paramArrayRemapKey(path, method)] = struct{}{}
}

func (r *paramArrayRemaps) hasOrig(path, method string) bool {
	if r == nil || len(r.orig) == 0 {
		return false
	}
	_, ok := r.orig[paramArrayRemapKey(path, method)]
	return ok
}

func (r *paramArrayRemaps) set(path, method string, next *paramIndexRemap) {
	if r == nil || next == nil {
		return
	}
	if r.m == nil {
		r.m = map[string]*paramIndexRemap{}
	}
	r.m[paramArrayRemapKey(path, method)] = next
}

func (m *paramIndexRemap) compose(next *paramIndexRemap) {
	if m == nil || next == nil {
		return
	}
	for i, mid := range m.oldToNew {
		if mid < 0 {
			continue
		}
		if mid >= len(next.oldToNew) {
			continue
		}
		if next.oldToNew[mid] < 0 {
			m.oldToNew[i] = -1
			if i < len(m.dropped) {
				m.dropped[i] = next.dropped[mid]
			}
			continue
		}
		m.oldToNew[i] = next.oldToNew[mid]
	}
}

func parsePathParameterArrayPointer(ref string) (path, method string, index int, extra []string, ok bool) {
	tokens, tokOK := jsonPointerTokens(ref)
	if !tokOK {
		return "", "", 0, nil, false
	}
	if len(tokens) >= 5 && tokens[0] == "paths" && tokens[3] == "parameters" && jsonPointerOperationMethod(tokens[2]) {
		idx, err := strconv.Atoi(tokens[4])
		if err != nil || idx < 0 {
			return "", "", 0, nil, false
		}
		return tokens[1], tokens[2], idx, tokens[5:], true
	}
	if len(tokens) >= 4 && tokens[0] == "paths" && tokens[2] == "parameters" {
		idx, err := strconv.Atoi(tokens[3])
		if err != nil || idx < 0 {
			return "", "", 0, nil, false
		}
		return tokens[1], "", idx, tokens[4:], true
	}
	return "", "", 0, nil, false
}

func formatPathParameterArrayPointer(path, method string, index int, extra ...string) string {
	next := "#/paths/" + encodeURIFragmentSegment(escapeJSONPointerToken(path))
	if method != "" {
		next += "/" + method
	}
	next += "/parameters/" + strconv.Itoa(index)
	for _, tok := range extra {
		next += "/" + encodeURIFragmentSegment(escapeJSONPointerToken(tok))
	}
	return next
}

func jsonPointerOperationMethod(s string) bool {
	switch s {
	case "get", "put", "post", "delete", "options", "head", "patch", "trace":
		return true
	default:
		return false
	}
}

func cloneParameterRef(p *openapi3.ParameterRef) *openapi3.ParameterRef {
	if p == nil {
		return nil
	}
	cp := *p
	if p.Value != nil {
		val := *p.Value
		cp.Value = &val
	}
	return &cp
}

func mergeParametersKeepExtra(base, gen openapi3.Parameters, origins *paramRefOrigins) openapi3.Parameters {
	seen := map[string]bool{}
	var out openapi3.Parameters
	for _, g := range gen {
		key, ok := parameterIdentity(g)
		if !ok || seen[key] {
			continue
		}
		seen[key] = true
		if b := parameterByIdentity(base, key); b != nil {
			out = append(out, mergeParameterRef(b, g, origins))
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

func paramOrigins(ctx *schemaMergeCtx) *paramRefOrigins {
	if ctx == nil {
		return nil
	}
	return ctx.origins
}

// mergeParameterRef keeps the base parameter and fills fields the base leaves
// empty from gen. A base $ref is returned unchanged; restoreIncompatibleBaseParameterRefs
// inlines it later if the merged component target is incompatible. Inputs are
// not mutated.
func mergeParameterRef(base, gen *openapi3.ParameterRef, origins *paramRefOrigins) *openapi3.ParameterRef {
	if gen == nil {
		return base
	}
	if base == nil {
		return gen
	}
	if base.Ref != "" {
		return base
	}
	if base.Value == nil {
		return gen
	}
	if gen.Value == nil {
		return base
	}
	filled, ok := fillParameterValue(base.Value, gen.Value, origins)
	if !ok {
		return base
	}
	out := &openapi3.ParameterRef{Value: filled}
	if origins != nil {
		origins.adoptParam(base, out)
	}
	return out
}

func fillParameterValue(base, gen *openapi3.Parameter, origins *paramRefOrigins) (*openapi3.Parameter, bool) {
	if base == nil {
		return gen, gen != nil
	}
	if gen == nil {
		return base, false
	}
	cp := *base
	changed := false
	if cp.Description == "" && gen.Description != "" {
		cp.Description = gen.Description
		changed = true
	}
	if cp.Style == "" && gen.Style != "" && styleExplodeCompatible(gen.Style, cp.Explode) {
		cp.Style = gen.Style
		changed = true
	}
	if cp.Explode == nil && gen.Explode != nil && styleExplodeCompatible(cp.Style, gen.Explode) {
		cp.Explode = gen.Explode
		changed = true
	}
	if cp.Schema == nil && len(cp.Content) == 0 {
		if gen.Schema != nil {
			cp.Schema = gen.Schema
			changed = true
		} else if len(gen.Content) > 0 {
			cp.Content = gen.Content
			changed = true
		}
	} else if cp.Schema != nil && gen.Schema != nil && len(cp.Content) == 0 {
		merged := mergeParameterSchemaRef(cp.Schema, gen.Schema, origins, parameterValueExamples(base))
		if merged != cp.Schema {
			cp.Schema = merged
			changed = true
		}
	}
	if schemaTypesCompatible(schemaRefValue(cp.Schema), schemaRefValue(gen.Schema)) &&
		cp.Example == nil && len(cp.Examples) == 0 {
		if gen.Example != nil && valueFitsParameterSchema(cp.Schema, gen.Example) {
			cp.Example = gen.Example
			changed = true
		} else if len(gen.Examples) > 0 {
			if fitted := examplesFittingSchema(gen.Examples, cp.Schema); len(fitted) > 0 {
				cp.Examples = fitted
				changed = true
			}
		}
	}
	if cp.Example != nil && len(cp.Examples) > 0 {
		if base.Example != nil {
			cp.Examples = nil
		} else {
			cp.Example = nil
		}
		changed = true
	}
	if cp.Schema != nil && len(cp.Content) > 0 {
		if base.Schema != nil || len(base.Content) == 0 {
			cp.Content = nil
		} else {
			cp.Schema = nil
		}
		changed = true
	}
	if !changed {
		return base, false
	}
	return &cp, true
}

func mergeParameterSchemaRef(base, gen *openapi3.SchemaRef, origins *paramRefOrigins, extra []any) *openapi3.SchemaRef {
	if gen == nil {
		return base
	}
	if base == nil {
		return gen
	}
	if base.Ref != "" {
		return base
	}
	if base.Value == nil {
		return gen
	}
	if gen.Value == nil {
		return base
	}
	filled, ok := fillSchemaConstraints(base.Value, gen.Value, extra)
	if !ok {
		return base
	}
	out := &openapi3.SchemaRef{Value: filled}
	if origins != nil {
		origins.adoptSchema(base, out)
	}
	return out
}

func fillSchemaConstraints(base, gen *openapi3.Schema, extra []any) (*openapi3.Schema, bool) {
	if base == nil || gen == nil {
		return base, false
	}
	cp := *base
	changed := false
	if cp.Title == "" && gen.Title != "" {
		cp.Title = gen.Title
		changed = true
	}
	if cp.Description == "" && gen.Description != "" {
		cp.Description = gen.Description
		changed = true
	}
	if (cp.Type == nil || len(*cp.Type) == 0) && gen.Type != nil && len(*gen.Type) > 0 {
		cp.Type = gen.Type
		changed = true
	}
	if schemaTypesCompatible(&cp, gen) {
		trial := cp
		if fillCompatibleSchemaConstraints(&trial, gen) && schemaAdmitsExistingValues(&trial, base, extra) {
			cp = trial
			changed = true
		}
	}
	if !changed {
		return base, false
	}
	return &cp, true
}

func fillCompatibleSchemaConstraints(cp, gen *openapi3.Schema) bool {
	changed := false
	if cp.Format == "" && gen.Format != "" {
		cp.Format = gen.Format
		changed = true
	}
	if schemaPermitsType(cp, openapi3.TypeString) {
		if cp.Pattern == "" && gen.Pattern != "" {
			cp.Pattern = gen.Pattern
			changed = true
		}
		if fillLengthBounds(cp, gen) {
			changed = true
		}
	}
	if schemaPermitsType(cp, openapi3.TypeNumber) || schemaPermitsType(cp, openapi3.TypeInteger) {
		if fillNumericBounds(cp, gen) {
			changed = true
		}
		if cp.MultipleOf == nil && gen.MultipleOf != nil {
			cp.MultipleOf = gen.MultipleOf
			changed = true
		}
	}
	if schemaPermitsType(cp, openapi3.TypeArray) {
		if fillItemBounds(cp, gen) {
			changed = true
		}
		if cp.Items == nil && gen.Items != nil {
			cp.Items = gen.Items
			changed = true
		}
	}
	if schemaPermitsType(cp, openapi3.TypeObject) {
		if fillObjectStructure(cp, gen) {
			changed = true
		}
	}
	if !schemaHasComposition(cp) && schemaHasComposition(gen) {
		cp.AllOf = gen.AllOf
		cp.OneOf = gen.OneOf
		cp.AnyOf = gen.AnyOf
		cp.Not = gen.Not
		changed = true
	}
	if len(cp.Enum) == 0 && len(gen.Enum) > 0 {
		if fitted := enumValuesFittingSchema(gen.Enum, cp); len(fitted) > 0 {
			cp.Enum = fitted
			changed = true
		}
	}
	if cp.Default == nil && gen.Default != nil && valueFitsSchema(cp, gen.Default) {
		cp.Default = gen.Default
		changed = true
	}
	if cp.Example == nil && gen.Example != nil && valueFitsSchema(cp, gen.Example) {
		cp.Example = gen.Example
		changed = true
	}
	return changed
}

func fillObjectStructure(cp, gen *openapi3.Schema) bool {
	changed := false
	if len(cp.Properties) == 0 && len(gen.Properties) > 0 {
		cp.Properties = gen.Properties
		changed = true
	}
	if len(cp.Required) == 0 && len(gen.Required) > 0 {
		if req := requiredInProperties(gen.Required, cp.Properties); len(req) > 0 {
			cp.Required = req
			changed = true
		}
	}
	if additionalPropertiesUnset(cp.AdditionalProperties) && !additionalPropertiesUnset(gen.AdditionalProperties) {
		cp.AdditionalProperties = gen.AdditionalProperties
		changed = true
	}
	return changed
}

func requiredInProperties(required []string, props openapi3.Schemas) []string {
	if len(required) == 0 || len(props) == 0 {
		return nil
	}
	out := make([]string, 0, len(required))
	seen := make(map[string]bool, len(required))
	for _, name := range required {
		if name == "" || seen[name] {
			continue
		}
		if _, ok := props[name]; !ok {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func additionalPropertiesUnset(ap openapi3.AdditionalProperties) bool {
	return ap.Has == nil && ap.Schema == nil
}

func schemaHasComposition(s *openapi3.Schema) bool {
	return s != nil && (len(s.AllOf) > 0 || len(s.OneOf) > 0 || len(s.AnyOf) > 0 || s.Not != nil)
}

func fillLengthBounds(cp, gen *openapi3.Schema) bool {
	min := cp.MinLength
	max := cp.MaxLength
	takeMin := min == 0 && gen.MinLength > 0
	takeMax := max == nil && gen.MaxLength != nil
	if takeMin {
		min = gen.MinLength
	}
	if takeMax {
		max = gen.MaxLength
	}
	if uintBoundsConflict(min, max) {
		return false
	}
	changed := false
	if takeMin {
		cp.MinLength = gen.MinLength
		changed = true
	}
	if takeMax {
		cp.MaxLength = gen.MaxLength
		changed = true
	}
	return changed
}

func fillItemBounds(cp, gen *openapi3.Schema) bool {
	min := cp.MinItems
	max := cp.MaxItems
	takeMin := min == 0 && gen.MinItems > 0
	takeMax := max == nil && gen.MaxItems != nil
	if takeMin {
		min = gen.MinItems
	}
	if takeMax {
		max = gen.MaxItems
	}
	if uintBoundsConflict(min, max) {
		return false
	}
	changed := false
	if takeMin {
		cp.MinItems = gen.MinItems
		changed = true
	}
	if takeMax {
		cp.MaxItems = gen.MaxItems
		changed = true
	}
	return changed
}

func uintBoundsConflict(min uint64, max *uint64) bool {
	return max != nil && min > *max
}

func fillNumericBounds(cp, gen *openapi3.Schema) bool {
	min := cp.Min
	max := cp.Max
	exclMin := cp.ExclusiveMin
	exclMax := cp.ExclusiveMax
	takeMin := min == nil && gen.Min != nil
	takeMax := max == nil && gen.Max != nil
	takeExclMin := !exclMin.IsSet() && gen.ExclusiveMin.IsSet()
	takeExclMax := !exclMax.IsSet() && gen.ExclusiveMax.IsSet()
	if takeMin {
		min = gen.Min
	}
	if takeMax {
		max = gen.Max
	}
	if takeExclMin {
		exclMin = gen.ExclusiveMin
	}
	if takeExclMax {
		exclMax = gen.ExclusiveMax
	}
	if numericBoundsConflict(min, exclMin, max, exclMax) {
		return false
	}
	changed := false
	if takeMin {
		cp.Min = gen.Min
		changed = true
	}
	if takeMax {
		cp.Max = gen.Max
		changed = true
	}
	if takeExclMin {
		cp.ExclusiveMin = gen.ExclusiveMin
		changed = true
	}
	if takeExclMax {
		cp.ExclusiveMax = gen.ExclusiveMax
		changed = true
	}
	return changed
}

func numericBoundsConflict(min *float64, exclMin openapi3.ExclusiveBound, max *float64, exclMax openapi3.ExclusiveBound) bool {
	lo, loEx, loOK := numericLowerBound(min, exclMin)
	hi, hiEx, hiOK := numericUpperBound(max, exclMax)
	if !loOK || !hiOK {
		return false
	}
	if lo > hi {
		return true
	}
	return lo == hi && (loEx || hiEx)
}

func numericLowerBound(min *float64, excl openapi3.ExclusiveBound) (float64, bool, bool) {
	if excl.Value != nil {
		return *excl.Value, true, true
	}
	if min == nil {
		return 0, false, false
	}
	return *min, excl.IsTrue(), true
}

func numericUpperBound(max *float64, excl openapi3.ExclusiveBound) (float64, bool, bool) {
	if excl.Value != nil {
		return *excl.Value, true, true
	}
	if max == nil {
		return 0, false, false
	}
	return *max, excl.IsTrue(), true
}

func schemaTypesCompatible(base, gen *openapi3.Schema) bool {
	bTypes := schemaNonNullTypes(base)
	gTypes := schemaNonNullTypes(gen)
	if len(bTypes) == 0 || len(gTypes) == 0 {
		return true
	}
	for _, bt := range bTypes {
		for _, gt := range gTypes {
			if bt == gt {
				return true
			}
			if bt == openapi3.TypeNumber && gt == openapi3.TypeInteger {
				return true
			}
		}
	}
	return false
}

func schemaNonNullTypes(s *openapi3.Schema) []string {
	if s == nil || s.Type == nil {
		return nil
	}
	out := make([]string, 0, len(*s.Type))
	for _, t := range *s.Type {
		if t == "" || t == openapi3.TypeNull {
			continue
		}
		out = append(out, t)
	}
	return out
}

func schemaPermitsType(s *openapi3.Schema, typ string) bool {
	if s == nil || s.Type == nil || len(*s.Type) == 0 {
		return true
	}
	if s.Type.Permits(typ) {
		return true
	}
	return typ == openapi3.TypeInteger && s.Type.Permits(openapi3.TypeNumber)
}

func schemaRefValue(ref *openapi3.SchemaRef) *openapi3.Schema {
	if ref == nil {
		return nil
	}
	return ref.Value
}

func valueFitsSchema(s *openapi3.Schema, v any) bool {
	if s == nil || v == nil {
		return true
	}
	return s.VisitJSON(v) == nil
}

func styleExplodeCompatible(style string, explode *bool) bool {
	if style == openapi3.SerializationDeepObject && explode != nil && !*explode {
		return false
	}
	return true
}

func parameterValueExamples(p *openapi3.Parameter) []any {
	if p == nil {
		return nil
	}
	var out []any
	if p.Example != nil {
		out = append(out, p.Example)
	}
	for _, ref := range p.Examples {
		if ref == nil || ref.Value == nil || ref.Value.Value == nil {
			continue
		}
		out = append(out, ref.Value.Value)
	}
	return out
}

func schemaAdmitsExistingValues(candidate, base *openapi3.Schema, extra []any) bool {
	if candidate == nil {
		return true
	}
	for _, v := range existingSchemaValues(base, extra) {
		if !valueFitsSchema(candidate, v) {
			return false
		}
	}
	return true
}

func existingSchemaValues(base *openapi3.Schema, extra []any) []any {
	var out []any
	if base != nil {
		if base.Example != nil {
			out = append(out, base.Example)
		}
		if base.Default != nil {
			out = append(out, base.Default)
		}
		out = append(out, base.Enum...)
		out = append(out, base.Examples...)
	}
	out = append(out, extra...)
	return out
}

func enumValuesFittingSchema(enum []any, s *openapi3.Schema) []any {
	if len(enum) == 0 {
		return nil
	}
	out := make([]any, 0, len(enum))
	for _, v := range enum {
		if valueFitsSchema(s, v) {
			out = append(out, v)
		}
	}
	if len(out) == 0 {
		return nil
	}
	if len(out) == len(enum) {
		return enum
	}
	return out
}

func valueFitsParameterSchema(schema *openapi3.SchemaRef, v any) bool {
	if v == nil || schema == nil || schema.Value == nil {
		return true
	}
	return valueFitsSchema(schema.Value, v)
}

func examplesFittingSchema(examples openapi3.Examples, schema *openapi3.SchemaRef) openapi3.Examples {
	if len(examples) == 0 {
		return nil
	}
	out := make(openapi3.Examples, len(examples))
	for k, ref := range examples {
		if ref != nil && ref.Value != nil && !valueFitsParameterSchema(schema, ref.Value.Value) {
			continue
		}
		out[k] = ref
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// restoreIncompatibleBaseParameterRefs inlines a retained base parameter $ref
// when mergeComponentMap replaced that component with an incompatible
// definition (different name or location). Generated $refs to the same
// name keep pointing at the merged component. Inputs are not mutated.
func restoreIncompatibleBaseParameterRefs(doc, base *openapi3.T, origins *paramRefOrigins) {
	incompatible := incompatibleParameterComponents(base, doc)
	if len(incompatible) == 0 || doc == nil {
		return
	}
	w := &incompatibleParamRestorer{
		orig:     incompatible,
		origins:  origins,
		seenItem: map[*openapi3.PathItem]*openapi3.PathItem{},
		seenOp:   map[*openapi3.Operation]*openapi3.Operation{},
		seenCB:   map[*openapi3.Callback]*openapi3.Callback{},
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
	if doc.Components == nil {
		return
	}
	params, pChanged := w.parameterMap(doc.Components.Parameters)
	cbs, cChanged := w.callbackMap(doc.Components.Callbacks)
	if !pChanged && !cChanged {
		return
	}
	comps := *doc.Components
	if pChanged {
		comps.Parameters = params
	}
	if cChanged {
		comps.Callbacks = cbs
	}
	doc.Components = &comps
}

func incompatibleParameterComponents(base, doc *openapi3.T) map[string]*openapi3.ParameterRef {
	if base == nil || base.Components == nil || len(base.Components.Parameters) == 0 {
		return nil
	}
	var merged openapi3.ParametersMap
	if doc != nil && doc.Components != nil {
		merged = doc.Components.Parameters
	}
	out := map[string]*openapi3.ParameterRef{}
	for name, orig := range base.Components.Parameters {
		if orig == nil || orig.Value == nil {
			continue
		}
		var mv *openapi3.Parameter
		if cur := merged[name]; cur != nil {
			mv = cur.Value
		}
		if parameterComponentCompatible(orig.Value, mv) {
			continue
		}
		out[name] = orig
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func parameterComponentCompatible(orig, merged *openapi3.Parameter) bool {
	if orig == nil {
		return true
	}
	if merged == nil {
		return false
	}
	return orig.Name == merged.Name && orig.In == merged.In
}

type incompatibleParamRestorer struct {
	orig     map[string]*openapi3.ParameterRef
	origins  *paramRefOrigins
	seenItem map[*openapi3.PathItem]*openapi3.PathItem
	seenOp   map[*openapi3.Operation]*openapi3.Operation
	seenCB   map[*openapi3.Callback]*openapi3.Callback
}

func (w *incompatibleParamRestorer) pathItem(in *openapi3.PathItem) *openapi3.PathItem {
	if in == nil {
		return nil
	}
	if prev, ok := w.seenItem[in]; ok {
		return prev
	}
	w.seenItem[in] = in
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
	w.seenItem[in] = &out
	return &out
}

func (w *incompatibleParamRestorer) operation(in *openapi3.Operation) *openapi3.Operation {
	if in == nil {
		return nil
	}
	if prev, ok := w.seenOp[in]; ok {
		return prev
	}
	w.seenOp[in] = in
	params, pChanged := w.parameters(in.Parameters)
	cbs, cChanged := w.callbackMap(in.Callbacks)
	if !pChanged && !cChanged {
		return in
	}
	out := *in
	if pChanged {
		out.Parameters = params
	}
	if cChanged {
		out.Callbacks = cbs
	}
	w.seenOp[in] = &out
	return &out
}

func (w *incompatibleParamRestorer) parameters(in openapi3.Parameters) (openapi3.Parameters, bool) {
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

func (w *incompatibleParamRestorer) parameterMap(in openapi3.ParametersMap) (openapi3.ParametersMap, bool) {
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

func (w *incompatibleParamRestorer) parameterRef(in *openapi3.ParameterRef) (*openapi3.ParameterRef, bool) {
	if in == nil {
		return nil, false
	}
	name, ok := localComponentName(in.Ref, "parameters")
	if !ok {
		return in, false
	}
	orig, bad := w.orig[name]
	if !bad || orig == nil || orig.Value == nil {
		return in, false
	}
	if !w.shouldInline(in, orig.Value) {
		return in, false
	}
	cp := cloneParameterRef(orig)
	if cp == nil {
		return in, false
	}
	cp.Ref = ""
	w.origins.adoptParam(in, cp)
	return cp, true
}

func (w *incompatibleParamRestorer) shouldInline(in *openapi3.ParameterRef, orig *openapi3.Parameter) bool {
	if in.Value != nil {
		if in.Value.In != orig.In || !parameterNamesEqual(orig.In, in.Value.Name, orig.Name) {
			return false
		}
		if in.Value.Name == orig.Name {
			return true
		}
		return w.origins.isBaseParam(in)
	}
	return w.origins.isBaseParam(in)
}

func (w *incompatibleParamRestorer) callbackMap(in openapi3.Callbacks) (openapi3.Callbacks, bool) {
	if len(in) == 0 {
		return in, false
	}
	out := make(openapi3.Callbacks, len(in))
	changed := false
	for k, v := range in {
		next := w.callbackRef(v)
		out[k] = next
		if next != v {
			changed = true
		}
	}
	if !changed {
		return in, false
	}
	return out, true
}

func (w *incompatibleParamRestorer) callbackRef(in *openapi3.CallbackRef) *openapi3.CallbackRef {
	if in == nil || in.Value == nil {
		return in
	}
	cb := w.callback(in.Value)
	if cb == in.Value {
		return in
	}
	out := *in
	out.Value = cb
	return &out
}

func (w *incompatibleParamRestorer) callback(in *openapi3.Callback) *openapi3.Callback {
	if in == nil {
		return nil
	}
	if prev, ok := w.seenCB[in]; ok {
		return prev
	}
	w.seenCB[in] = in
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
		return in
	}
	out := openapi3.NewCallbackWithCapacity(len(nextItems))
	out.Extensions = in.Extensions
	out.Origin = in.Origin
	for _, k := range in.Keys() {
		out.Set(k, nextItems[k])
	}
	w.seenCB[in] = out
	return out
}

func parameterIdentity(p *openapi3.ParameterRef) (string, bool) {
	return parameterIdentityMapped(p, nil)
}

// parameterIdentityName is the name half of an in|name identity key.
// Header names are HTTP field names, so they match case-insensitively.
func parameterIdentityName(in, name string) string {
	if in == openapi3.ParameterInHeader {
		return strings.ToLower(name)
	}
	return name
}

func parameterNamesEqual(in, a, b string) bool {
	if in == openapi3.ParameterInHeader {
		return strings.EqualFold(a, b)
	}
	return a == b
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
// A header whose name differs only in case from the path-level header is
// kept when it has a non-empty description different from the path-level
// one; a generated header with no description is still omitted.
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
		if !parametersEquivalent(p, q) {
			return false
		}
		if parameterExamplesDiffer(p.Value, q.Value) {
			return false
		}
		return !headerCaseDescriptionOverride(p.Value, q.Value)
	}
	return false
}

func headerCaseDescriptionOverride(op, path *openapi3.Parameter) bool {
	if op == nil || path == nil {
		return false
	}
	if op.In != openapi3.ParameterInHeader || path.In != openapi3.ParameterInHeader {
		return false
	}
	if op.Name == path.Name || op.Description == "" || op.Description == path.Description {
		return false
	}
	return true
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
	// Description is documentation-only and ignored. Example/Examples are
	// ignored here; parameterCoveredBy keeps an operation parameter that
	// carries a differing example as an override.
	if a.In != b.In || !parameterNamesEqual(a.In, a.Name, b.Name) {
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

// schemaPair is a (operation schema, path-level schema) pointer pair used as
// a cycle-protection key. Tracking only the operation schema would skip a
// later visit of the same *Schema with a different path-level counterpart
// (for example two allOf $refs that resolve to one component).
type schemaPair struct {
	a, b *openapi3.Schema
}

// parameterExamplesDiffer reports whether op carries an example/examples
// (parameter-level or nested schema Example/Examples that stripSchemaDocs
// visits) that is not equal to path's. An operation parameter with no
// examples of its own is not considered different.
func parameterExamplesDiffer(op, path *openapi3.Parameter) bool {
	if op == nil {
		return false
	}
	var pathEx any
	var pathExs openapi3.Examples
	var pathSchema *openapi3.SchemaRef
	var pathContent openapi3.Content
	if path != nil {
		pathEx = path.Example
		pathExs = path.Examples
		pathSchema = path.Schema
		pathContent = path.Content
	}
	if op.Example != nil && !reflect.DeepEqual(op.Example, pathEx) {
		return true
	}
	if exampleMapsDiffer(op.Examples, pathExs) {
		return true
	}
	seen := make(map[schemaPair]struct{})
	if schemaRefExamplesDiffer(op.Schema, pathSchema, seen) {
		return true
	}
	return contentSchemaExamplesDiffer(op.Content, pathContent, seen)
}

func exampleMapsDiffer(op, path openapi3.Examples) bool {
	if len(op) == 0 {
		return false
	}
	if len(op) != len(path) {
		return true
	}
	for k, ov := range op {
		pv, ok := path[k]
		if !ok || exampleRefsDiffer(ov, pv) {
			return true
		}
	}
	return false
}

func exampleRefsDiffer(a, b *openapi3.ExampleRef) bool {
	if a == nil || b == nil {
		return a != b
	}
	if a.Ref != b.Ref {
		return true
	}
	if a.Value == nil || b.Value == nil {
		return a.Value != b.Value
	}
	if a.Value.ExternalValue != b.Value.ExternalValue {
		return true
	}
	return !reflect.DeepEqual(a.Value.Value, b.Value.Value)
}

func contentSchemaExamplesDiffer(op, path openapi3.Content, seen map[schemaPair]struct{}) bool {
	for k, amt := range op {
		if amt == nil {
			continue
		}
		var bmt *openapi3.MediaType
		if path != nil {
			bmt = path[k]
		}
		var bschema *openapi3.SchemaRef
		var bEx any
		var bExs openapi3.Examples
		if bmt != nil {
			bschema = bmt.Schema
			bEx = bmt.Example
			bExs = bmt.Examples
		}
		if amt.Example != nil && !reflect.DeepEqual(amt.Example, bEx) {
			return true
		}
		if exampleMapsDiffer(amt.Examples, bExs) {
			return true
		}
		if schemaRefExamplesDiffer(amt.Schema, bschema, seen) {
			return true
		}
	}
	return false
}

func schemaRefExamplesDiffer(op, path *openapi3.SchemaRef, seen map[schemaPair]struct{}) bool {
	if op == nil {
		return false
	}
	var pv *openapi3.Schema
	if path != nil {
		pv = path.Value
	}
	return schemaExamplesDiffer(op.Value, pv, seen)
}

func schemaExamplesDiffer(a, b *openapi3.Schema, seen map[schemaPair]struct{}) bool {
	if a == nil {
		return false
	}
	key := schemaPair{a, b}
	if _, ok := seen[key]; ok {
		return false
	}
	seen[key] = struct{}{}
	if a.Example != nil && (b == nil || !reflect.DeepEqual(a.Example, b.Example)) {
		return true
	}
	if len(a.Examples) > 0 && (b == nil || !reflect.DeepEqual(a.Examples, b.Examples)) {
		return true
	}
	if b == nil {
		b = &openapi3.Schema{}
	}
	return schemaRefsExamplesDiffer(a.OneOf, b.OneOf, seen) ||
		schemaRefsExamplesDiffer(a.AnyOf, b.AnyOf, seen) ||
		schemaRefsExamplesDiffer(a.AllOf, b.AllOf, seen) ||
		schemaRefExamplesDiffer(a.Not, b.Not, seen) ||
		schemaRefExamplesDiffer(a.Items, b.Items, seen) ||
		schemasMapExamplesDiffer(a.Properties, b.Properties, seen) ||
		schemaRefExamplesDiffer(a.AdditionalProperties.Schema, b.AdditionalProperties.Schema, seen) ||
		schemaRefsExamplesDiffer(a.PrefixItems, b.PrefixItems, seen) ||
		schemaRefExamplesDiffer(a.Contains, b.Contains, seen) ||
		schemasMapExamplesDiffer(a.PatternProperties, b.PatternProperties, seen) ||
		schemasMapExamplesDiffer(a.DependentSchemas, b.DependentSchemas, seen) ||
		schemaRefExamplesDiffer(a.PropertyNames, b.PropertyNames, seen) ||
		schemaRefExamplesDiffer(a.If, b.If, seen) ||
		schemaRefExamplesDiffer(a.Then, b.Then, seen) ||
		schemaRefExamplesDiffer(a.Else, b.Else, seen) ||
		schemaRefExamplesDiffer(a.UnevaluatedItems.Schema, b.UnevaluatedItems.Schema, seen) ||
		schemaRefExamplesDiffer(a.UnevaluatedProperties.Schema, b.UnevaluatedProperties.Schema, seen)
}

func schemaRefsExamplesDiffer(a, b openapi3.SchemaRefs, seen map[schemaPair]struct{}) bool {
	for i, ar := range a {
		var br *openapi3.SchemaRef
		if i < len(b) {
			br = b[i]
		}
		if schemaRefExamplesDiffer(ar, br, seen) {
			return true
		}
	}
	return false
}

func schemasMapExamplesDiffer(a, b openapi3.Schemas, seen map[schemaPair]struct{}) bool {
	for k, ar := range a {
		if schemaRefExamplesDiffer(ar, b[k], seen) {
			return true
		}
	}
	return false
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

func mergeResponsesPreserve(base, gen *openapi3.Responses, ctx *schemaMergeCtx) *openapi3.Responses {
	if gen == nil {
		return base
	}
	if base == nil {
		return gen
	}
	out := openapi3.NewResponses()
	for status, g := range gen.Map() {
		b := base.Value(status)
		out.Set(status, mergeResponseRef(b, g, ctx))
	}
	for status, b := range base.Map() {
		if out.Value(status) == nil {
			out.Set(status, b)
		}
	}
	return out
}

// cloneMapKeepExtra copies dst and adds keys from extra that dst lacks.
// The returned map is always new so dst and extra are left unchanged.
func cloneMapKeepExtra[M ~map[string]V, V any](dst, extra M) M {
	out := make(M, len(dst)+len(extra))
	for k, v := range dst {
		out[k] = v
	}
	for k, v := range extra {
		if _, ok := out[k]; !ok {
			out[k] = v
		}
	}
	return out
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

func mergeComponents(base, gen *openapi3.Components, ctx *schemaMergeCtx) *openapi3.Components {
	if gen == nil {
		return base
	}
	if base == nil {
		return gen
	}
	out := *gen
	if ctx != nil {
		out.Schemas = ctx.mergedComponentSchemas()
	} else {
		out.Schemas = mergeSchemas(base.Schemas, gen.Schemas, ctx)
	}
	out.Responses = mergeResponseBodyMap(base.Responses, gen.Responses, ctx)
	out.Parameters = mergeComponentMap(base.Parameters, gen.Parameters)
	out.RequestBodies = mergeRequestBodyMap(base.RequestBodies, gen.RequestBodies, ctx)
	out.Headers = mergeComponentMap(base.Headers, gen.Headers)
	out.SecuritySchemes = mergeComponentMap(base.SecuritySchemes, gen.SecuritySchemes)
	out.Examples = mergeComponentMap(base.Examples, gen.Examples)
	out.Links = mergeComponentMap(base.Links, gen.Links)
	out.Callbacks = mergeComponentMap(base.Callbacks, gen.Callbacks)
	return &out
}

// mergeComponentMap keeps every base entry and lets generated values win on
// matching names. Schemas, request bodies, and responses use richness-aware
// merges instead of this helper.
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

func mergeSchemas(base, gen openapi3.Schemas, ctx *schemaMergeCtx) openapi3.Schemas {
	if len(base) == 0 {
		return gen
	}
	if len(gen) == 0 {
		return base
	}
	out := make(openapi3.Schemas, len(base)+len(gen))
	for k, g := range gen {
		if b, ok := base[k]; ok {
			out[k] = mergeSchemaRef(b, g, ctx)
		} else {
			out[k] = g
		}
	}
	for k, b := range base {
		if _, ok := out[k]; !ok {
			out[k] = b
		}
	}
	return out
}

// isolateGeneratedSecuritySchemeCollisions keeps colliding generated
// security scheme definitions under a fresh name when the generated Value
// is incompatible with the base scheme of the same name. Base operations
// and base document-level security keep the original name. Generated
// operations and generated document-level security are rewritten to the
// new name. Compatible definitions share the name. generated is assumed
// to already be a clone; base is not mutated.
func isolateGeneratedSecuritySchemeCollisions(base, generated *openapi3.T) *openapi3.T {
	if base == nil || generated == nil {
		return generated
	}
	var genSchemes, baseSchemes openapi3.SecuritySchemes
	if generated.Components != nil {
		genSchemes = generated.Components.SecuritySchemes
	}
	if base.Components != nil {
		baseSchemes = base.Components.SecuritySchemes
	}
	if len(genSchemes) == 0 || len(baseSchemes) == 0 {
		return generated
	}

	taken := make(map[string]struct{}, len(genSchemes)+len(baseSchemes))
	for k := range genSchemes {
		taken[k] = struct{}{}
	}
	for k := range baseSchemes {
		taken[k] = struct{}{}
	}

	mapping := map[string]string{}
	for name, gs := range genSchemes {
		bs, ok := baseSchemes[name]
		if !ok {
			continue
		}
		if securitySchemeDefsCompatible(bs, gs) {
			continue
		}
		if reused := compatibleSuffixedSchemeName(name, gs, baseSchemes, genSchemes); reused != "" {
			mapping[name] = reused
			continue
		}
		fresh := nextSchemaName(name, taken)
		taken[fresh] = struct{}{}
		mapping[name] = fresh
	}
	if len(mapping) == 0 {
		return generated
	}

	newSchemes := make(openapi3.SecuritySchemes, len(genSchemes))
	for k, v := range genSchemes {
		if _, renamed := mapping[k]; renamed {
			continue
		}
		newSchemes[k] = v
	}
	for old, fresh := range mapping {
		if _, exists := newSchemes[fresh]; exists {
			continue
		}
		if _, exists := baseSchemes[fresh]; exists {
			continue
		}
		newSchemes[fresh] = genSchemes[old]
	}
	newSchemes = rewriteSecuritySchemeLocalRefs(newSchemes, mapping)
	if generated.Components == nil {
		generated.Components = &openapi3.Components{}
	}
	generated.Components.SecuritySchemes = newSchemes
	generated.Security = rewriteSecurityReqsValue(generated.Security, mapping)
	rewriteDocOperationSecurityNames(generated, mapping)
	return generated
}

const componentsSecuritySchemesPrefix = "#/components/securitySchemes/"

func compatibleSuffixedSchemeName(name string, gs *openapi3.SecuritySchemeRef, base, gen openapi3.SecuritySchemes) string {
	for i := 2; ; i++ {
		cand := name + strconv.Itoa(i)
		br, bok := base[cand]
		gr, gok := gen[cand]
		if !bok && !gok {
			return ""
		}
		if bok && securitySchemeDefsCompatible(br, gs) {
			if gok {
				// Generated already occupies this suffix. Reusing it can
				// retarget a generated alias onto itself after rewrite
				// (apiKeyAuth → apiKeyAuth2 while gen.apiKeyAuth2 refs
				// apiKeyAuth). Isolate under a later suffix instead.
				continue
			}
			return cand
		}
		if bok {
			// Base defines this candidate incompatibly; skip it so the
			// merged document does not reuse a name whose surviving
			// definition does not match the generated scheme.
			continue
		}
		if gok && securitySchemeDefsCompatible(gr, gs) {
			return cand
		}
	}
}

func rewriteSecuritySchemeLocalRefs(schemes openapi3.SecuritySchemes, mapping map[string]string) openapi3.SecuritySchemes {
	if len(schemes) == 0 || len(mapping) == 0 {
		return schemes
	}
	out := make(openapi3.SecuritySchemes, len(schemes))
	for k, ref := range schemes {
		if ref == nil {
			out[k] = nil
			continue
		}
		name := securitySchemeNameFromLocalRef(ref.Ref)
		next, ok := mapping[name]
		if !ok {
			out[k] = ref
			continue
		}
		cp := *ref
		cp.Ref = componentsSecuritySchemesPrefix + next
		out[k] = &cp
	}
	return out
}

func securitySchemeNameFromLocalRef(ref string) string {
	if ref == "" || !strings.HasPrefix(ref, componentsSecuritySchemesPrefix) {
		return ""
	}
	rest := ref[len(componentsSecuritySchemesPrefix):]
	if rest == "" || strings.Contains(rest, "/") {
		return ""
	}
	return unescapeJSONPointerToken(rest)
}

func rewriteDocOperationSecurityNames(doc *openapi3.T, mapping map[string]string) {
	if doc == nil || len(mapping) == 0 {
		return
	}
	w := securityNameRewriter{
		mapping:   mapping,
		seenOps:   map[*openapi3.Operation]struct{}{},
		seenCBs:   map[*openapi3.Callback]struct{}{},
		seenItems: map[*openapi3.PathItem]struct{}{},
	}
	if doc.Paths != nil {
		for _, item := range doc.Paths.Map() {
			w.walkPathItem(item)
		}
	}
	if doc.Components != nil {
		for _, ref := range doc.Components.Callbacks {
			w.walkCallbackRef(ref)
		}
	}
	for _, item := range doc.Webhooks {
		w.walkPathItem(item)
	}
}

type securityNameRewriter struct {
	mapping   map[string]string
	seenOps   map[*openapi3.Operation]struct{}
	seenCBs   map[*openapi3.Callback]struct{}
	seenItems map[*openapi3.PathItem]struct{}
}

func (w *securityNameRewriter) walkPathItem(item *openapi3.PathItem) {
	if item == nil {
		return
	}
	if _, ok := w.seenItems[item]; ok {
		return
	}
	w.seenItems[item] = struct{}{}
	for method, op := range item.Operations() {
		w.walkOperation(op)
		if op != nil {
			item.SetOperation(method, op)
		}
	}
}

func (w *securityNameRewriter) walkOperation(op *openapi3.Operation) {
	if op == nil {
		return
	}
	if _, ok := w.seenOps[op]; ok {
		return
	}
	w.seenOps[op] = struct{}{}
	if op.Security != nil {
		wasInferred := isInferredOperation(op)
		op.Security = rewriteSecurityReqs(op.Security, w.mapping)
		if wasInferred {
			if op.Extensions == nil {
				op.Extensions = map[string]any{}
			}
			op.Extensions[extInferredSecurity] = newInferredSecurityMarker(op.Security)
		}
	}
	for _, ref := range op.Callbacks {
		w.walkCallbackRef(ref)
	}
}

func (w *securityNameRewriter) walkCallbackRef(ref *openapi3.CallbackRef) {
	if ref == nil || ref.Value == nil {
		return
	}
	w.walkCallback(ref.Value)
}

func (w *securityNameRewriter) walkCallback(cb *openapi3.Callback) {
	if cb == nil {
		return
	}
	if _, ok := w.seenCBs[cb]; ok {
		return
	}
	w.seenCBs[cb] = struct{}{}
	for _, item := range cb.Map() {
		w.walkPathItem(item)
	}
}

func rewriteSecurityReqs(sec *openapi3.SecurityRequirements, mapping map[string]string) *openapi3.SecurityRequirements {
	if sec == nil {
		return nil
	}
	out := rewriteSecurityReqsValue(*sec, mapping)
	return &out
}

func rewriteSecurityReqsValue(sec openapi3.SecurityRequirements, mapping map[string]string) openapi3.SecurityRequirements {
	if len(sec) == 0 {
		return sec
	}
	out := make(openapi3.SecurityRequirements, len(sec))
	for i, req := range sec {
		nreq := make(openapi3.SecurityRequirement, len(req))
		for k, v := range req {
			if next, ok := mapping[k]; ok {
				k = next
			}
			nreq[k] = unionSecurityScopes(nreq[k], v)
		}
		out[i] = nreq
	}
	return out
}

func unionSecurityScopes(a, b []string) []string {
	seen := make(map[string]struct{}, len(a)+len(b))
	out := make([]string, 0, len(a)+len(b))
	for _, s := range a {
		if _, ok := seen[s]; ok {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	for _, s := range b {
		if _, ok := seen[s]; ok {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	sort.Strings(out)
	if out == nil {
		return []string{}
	}
	return out
}

// isolateGeneratedSchemaCollisions keeps colliding generated component
// schemas under a fresh name when publishing the shared name would lose the
// generated definition for some consumers.
//
// Base-only retained operations keep the existing behavior: the generated
// definition is moved off the shared name and every generated $ref is
// rewritten, so mergeSchemas publishes the base schema.
//
// Generated-only consumers (generated-only operations, generated-only
// statuses, generated-only request bodies on shared operations, generated-only
// media types kept in shared content, generated-only parameters on shared
// operations, and generated-only component request bodies/responses/schemas)
// are rewritten to a copy of the generated definition when the merged shared
// schema would not be equivalent to generated. Shared operations keep
// following base-preferred merge rules under the original name.
func isolateGeneratedSchemaCollisions(base, generated *openapi3.T) *openapi3.T {
	if base == nil || generated == nil {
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

	retained := collectRetainedSchemaNames(base, generated)
	retainedMapping := map[string]string{}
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
		retainedMapping[name] = fresh
	}

	newSchemas := make(openapi3.Schemas, len(genSchemas)+len(retainedMapping))
	for k, v := range genSchemas {
		if fresh, ok := retainedMapping[k]; ok {
			newSchemas[fresh] = v
			continue
		}
		newSchemas[k] = v
	}
	if len(retainedMapping) > 0 {
		if generated.Components == nil {
			generated.Components = &openapi3.Components{}
		}
		generated.Components.Schemas = newSchemas
		rewriteDocSchemaRefs(generated, retainedMapping)
	}

	return isolateGeneratedOnlySchemaCollisions(base, generated, taken)
}

func isolateGeneratedOnlySchemaCollisions(base, generated *openapi3.T, taken map[string]struct{}) *openapi3.T {
	if base == nil || generated == nil || generated.Components == nil {
		return generated
	}
	genSchemas := generated.Components.Schemas
	var baseSchemas openapi3.Schemas
	if base.Components != nil {
		baseSchemas = base.Components.Schemas
	}
	if len(genSchemas) == 0 || len(baseSchemas) == 0 {
		return generated
	}
	if taken == nil {
		taken = map[string]struct{}{}
		for k := range genSchemas {
			taken[k] = struct{}{}
		}
		for k := range baseSchemas {
			taken[k] = struct{}{}
		}
	}

	scope := collectGeneratedOnlyRefScope(base, generated)
	if scope.empty() {
		return generated
	}
	ctx := &schemaMergeCtx{base: base.Components, gen: generated.Components}
	mapping := map[string]string{}
	used := scope.referencedSchemaNames()
	for name := range used {
		if _, already := mapping[name]; already {
			continue
		}
		gs, gok := genSchemas[name]
		bs, bok := baseSchemas[name]
		if !gok || !bok {
			continue
		}
		if schemaRefsEquivalent(bs, gs) {
			continue
		}
		merged := mergeSchemaRef(bs, gs, ctx)
		if schemaRefsEquivalent(merged, gs) {
			continue
		}
		fresh := nextSchemaName(name, taken)
		taken[fresh] = struct{}{}
		mapping[name] = fresh
	}
	if len(mapping) == 0 {
		return generated
	}

	newSchemas := make(openapi3.Schemas, len(genSchemas)+len(mapping))
	for k, v := range genSchemas {
		newSchemas[k] = v
	}
	for name, fresh := range mapping {
		src := genSchemas[name]
		if src == nil {
			continue
		}
		cp := *src
		newSchemas[fresh] = &cp
	}
	generated.Components.Schemas = newSchemas
	rewriteGeneratedOnlySchemaRefs(generated, mapping, scope)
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
	// Read-only walk: schemaPruner binds unresolved $refs to their component
	// values, which would mutate the caller's base document.
	p := &retainedSchemaRefWalker{
		schemas:    baseSchemas,
		components: base.Components,
		used:       used,
		seen:       map[*openapi3.Schema]struct{}{},
		seenRefs:   map[string]struct{}{},
		seenOps:    map[*openapi3.Operation]struct{}{},
		seenItems:  map[*openapi3.PathItem]struct{}{},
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
		w.walkMediaType(mt)
	}
}

func (w *schemaRefRewriter) walkMediaType(mt *openapi3.MediaType) {
	if mt == nil {
		return
	}
	w.walkSchemaRef(mt.Schema)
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

type generatedOnlyRefScope struct {
	ops           map[string]struct{}
	statuses      map[string]map[string]struct{}
	requestBodies map[string]struct{}
	opReqMedia    map[string]map[string]struct{}
	opRespMedia   map[string]map[string]map[string]struct{}
	opParams      map[string]map[string]struct{}
	compSchemas   map[string]struct{}
	compReqBodies map[string]struct{}
	compResponses map[string]struct{}
	compParams    map[string]struct{}
	compHeaders   map[string]struct{}
	schemaNames   map[string]struct{}
}

func (s *generatedOnlyRefScope) empty() bool {
	return s == nil || (len(s.ops) == 0 && len(s.statuses) == 0 &&
		len(s.requestBodies) == 0 && len(s.opReqMedia) == 0 &&
		len(s.opRespMedia) == 0 && len(s.opParams) == 0 &&
		len(s.compSchemas) == 0 && len(s.compReqBodies) == 0 &&
		len(s.compResponses) == 0 && len(s.compParams) == 0 && len(s.compHeaders) == 0)
}

func (s *generatedOnlyRefScope) referencedSchemaNames() map[string]struct{} {
	if s == nil {
		return nil
	}
	return s.schemaNames
}

func collectGeneratedOnlyRefScope(base, gen *openapi3.T) *generatedOnlyRefScope {
	scope := &generatedOnlyRefScope{
		ops:           map[string]struct{}{},
		statuses:      map[string]map[string]struct{}{},
		requestBodies: map[string]struct{}{},
		opReqMedia:    map[string]map[string]struct{}{},
		opRespMedia:   map[string]map[string]map[string]struct{}{},
		opParams:      map[string]map[string]struct{}{},
		compSchemas:   map[string]struct{}{},
		compReqBodies: map[string]struct{}{},
		compResponses: map[string]struct{}{},
		compParams:    map[string]struct{}{},
		compHeaders:   map[string]struct{}{},
		schemaNames:   map[string]struct{}{},
	}
	if gen == nil {
		return scope
	}
	baseIDs := operationIdentities(base)
	var baseComps *openapi3.Components
	if base != nil {
		baseComps = base.Components
	}
	collector := newGeneratedOnlyNameCollector(gen, baseComps, scope)

	if gen.Paths != nil {
		for path, item := range gen.Paths.Map() {
			if item == nil {
				continue
			}
			shape := templatedPathShape(path)
			var baseItem *openapi3.PathItem
			if base != nil && base.Paths != nil {
				_, baseItem = findPathByTemplate(base.Paths, path)
			}
			pathGenOnly := baseItem == nil
			if pathGenOnly {
				collector.walkPathItem(item)
			}
			for method, op := range item.Operations() {
				if op == nil {
					continue
				}
				id := shape + "\x00" + strings.ToUpper(method)
				if _, shared := baseIDs[id]; !shared {
					scope.ops[id] = struct{}{}
					if !pathGenOnly {
						collector.walkOperation(op)
					}
					continue
				}
				if pathGenOnly {
					continue
				}
				var baseOp *openapi3.Operation
				if baseItem != nil {
					baseOp = baseItem.GetOperation(method)
				}
				collectSharedOpGeneratedOnly(scope, collector, id, baseOp, op, baseComps, gen.Components)
			}
		}
	}

	if gen.Components != nil {
		for name, s := range gen.Components.Schemas {
			if baseComps != nil && baseComps.Schemas[name] != nil {
				continue
			}
			scope.compSchemas[name] = struct{}{}
			collector.walkSchemaRef(s)
		}
		for name, r := range gen.Components.RequestBodies {
			if baseComps != nil && baseComps.RequestBodies[name] != nil {
				continue
			}
			scope.compReqBodies[name] = struct{}{}
			collector.walkRequestBody(r)
		}
		for name, r := range gen.Components.Responses {
			if baseComps != nil && baseComps.Responses[name] != nil {
				continue
			}
			scope.compResponses[name] = struct{}{}
			collector.walkResponse(r)
		}
		for name, p := range gen.Components.Parameters {
			if baseComps != nil && baseComps.Parameters[name] != nil {
				continue
			}
			scope.compParams[name] = struct{}{}
			collector.walkParameter(p)
		}
		for name, h := range gen.Components.Headers {
			if baseComps != nil && baseComps.Headers[name] != nil {
				continue
			}
			scope.compHeaders[name] = struct{}{}
			collector.walkHeader(h)
		}
	}
	return scope
}

func collectSharedOpGeneratedOnly(scope *generatedOnlyRefScope, collector *generatedOnlyNameCollector, id string, baseOp, genOp *openapi3.Operation, baseComps, genComps *openapi3.Components) {
	if genOp == nil {
		return
	}
	if genOp.RequestBody != nil && (baseOp == nil || baseOp.RequestBody == nil) {
		scope.requestBodies[id] = struct{}{}
		collector.walkRequestBody(genOp.RequestBody)
	} else if genOp.RequestBody != nil && baseOp != nil && baseOp.RequestBody != nil {
		bVal := resolveRequestBody(baseOp.RequestBody, baseComps)
		gVal := resolveRequestBody(genOp.RequestBody, genComps)
		if bVal != nil && gVal != nil {
			if mts := collectGeneratedOnlyMediaNames(collector, bVal.Content, gVal.Content, genComps); len(mts) > 0 {
				scope.opReqMedia[id] = mts
			}
		}
	}

	baseParam := map[string]bool{}
	if baseOp != nil {
		for _, p := range baseOp.Parameters {
			if key, ok := parameterIdentity(p); ok {
				baseParam[key] = true
			}
		}
	}
	var paramKeys map[string]struct{}
	for _, p := range genOp.Parameters {
		key, ok := parameterIdentity(p)
		if !ok || baseParam[key] {
			continue
		}
		if paramKeys == nil {
			paramKeys = map[string]struct{}{}
		}
		paramKeys[key] = struct{}{}
		collector.walkParameter(p)
	}
	if len(paramKeys) > 0 {
		scope.opParams[id] = paramKeys
	}

	if genOp.Responses == nil {
		return
	}
	for status, resp := range genOp.Responses.Map() {
		var baseResp *openapi3.ResponseRef
		if baseOp != nil && baseOp.Responses != nil {
			baseResp = baseOp.Responses.Value(status)
		}
		if baseResp == nil {
			if scope.statuses[id] == nil {
				scope.statuses[id] = map[string]struct{}{}
			}
			scope.statuses[id][status] = struct{}{}
			collector.walkResponse(resp)
			continue
		}
		bVal := resolveResponse(baseResp, baseComps)
		gVal := resolveResponse(resp, genComps)
		if bVal == nil || gVal == nil {
			continue
		}
		mts := collectGeneratedOnlyMediaNames(collector, bVal.Content, gVal.Content, genComps)
		if len(mts) == 0 {
			continue
		}
		if scope.opRespMedia[id] == nil {
			scope.opRespMedia[id] = map[string]map[string]struct{}{}
		}
		scope.opRespMedia[id][status] = mts
	}
}

func collectGeneratedOnlyMediaNames(collector *generatedOnlyNameCollector, base, gen openapi3.Content, genComps *openapi3.Components) map[string]struct{} {
	var out map[string]struct{}
	for mt, g := range gen {
		if _, ok := base[mt]; ok {
			continue
		}
		if !shouldAddGeneratedMediaType(base, mt, g, genComps) {
			continue
		}
		if out == nil {
			out = map[string]struct{}{}
		}
		out[mt] = struct{}{}
		if g != nil {
			collector.walkSchemaRef(g.Schema)
		}
	}
	return out
}

func newGeneratedOnlyNameCollector(doc *openapi3.T, baseComps *openapi3.Components, scope *generatedOnlyRefScope) *generatedOnlyNameCollector {
	var schemas openapi3.Schemas
	if doc != nil && doc.Components != nil {
		schemas = doc.Components.Schemas
	}
	return &generatedOnlyNameCollector{
		schemas:   schemas,
		baseComps: baseComps,
		used:      scope.schemaNames,
		seen:      map[*openapi3.Schema]struct{}{},
		seenOps:   map[*openapi3.Operation]struct{}{},
		seenItems: map[*openapi3.PathItem]struct{}{},
	}
}

// generatedOnlyNameCollector records component schema names referenced from
// generated-only locations. Shared component definitions are not followed
// (those keep merged/base-preferred rules); generated-only component schemas
// are walked so their internal refs can be rewritten.
type generatedOnlyNameCollector struct {
	schemas   openapi3.Schemas
	baseComps *openapi3.Components
	used      map[string]struct{}
	seen      map[*openapi3.Schema]struct{}
	seenOps   map[*openapi3.Operation]struct{}
	seenItems map[*openapi3.PathItem]struct{}
}

func (w *generatedOnlyNameCollector) walkPathItem(item *openapi3.PathItem) {
	if item == nil {
		return
	}
	if _, ok := w.seenItems[item]; ok {
		return
	}
	w.seenItems[item] = struct{}{}
	for _, ref := range item.Parameters {
		w.walkParameter(ref)
	}
	for _, op := range item.Operations() {
		w.walkOperation(op)
	}
}

func (w *generatedOnlyNameCollector) walkOperation(op *openapi3.Operation) {
	if op == nil {
		return
	}
	if _, ok := w.seenOps[op]; ok {
		return
	}
	w.seenOps[op] = struct{}{}
	for _, ref := range op.Parameters {
		w.walkParameter(ref)
	}
	w.walkRequestBody(op.RequestBody)
	if op.Responses != nil {
		for _, resp := range op.Responses.Map() {
			w.walkResponse(resp)
		}
	}
}

func (w *generatedOnlyNameCollector) walkParameter(ref *openapi3.ParameterRef) {
	if ref == nil || ref.Value == nil {
		return
	}
	w.walkSchemaRef(ref.Value.Schema)
	w.walkContent(ref.Value.Content)
}

func (w *generatedOnlyNameCollector) walkRequestBody(ref *openapi3.RequestBodyRef) {
	if ref == nil || ref.Value == nil {
		return
	}
	w.walkContent(ref.Value.Content)
}

func (w *generatedOnlyNameCollector) walkResponse(ref *openapi3.ResponseRef) {
	if ref == nil || ref.Value == nil {
		return
	}
	w.walkContent(ref.Value.Content)
	for _, h := range ref.Value.Headers {
		w.walkHeader(h)
	}
}

func (w *generatedOnlyNameCollector) walkHeader(ref *openapi3.HeaderRef) {
	if ref == nil || ref.Value == nil {
		return
	}
	w.walkSchemaRef(ref.Value.Schema)
	w.walkContent(ref.Value.Content)
}

func (w *generatedOnlyNameCollector) walkContent(content openapi3.Content) {
	for _, mt := range content {
		if mt != nil {
			w.walkSchemaRef(mt.Schema)
		}
	}
}

func (w *generatedOnlyNameCollector) walkSchemaRef(ref *openapi3.SchemaRef) {
	if ref == nil {
		return
	}
	if name := schemaNameFromRef(ref.Ref); name != "" {
		w.used[name] = struct{}{}
		shared := w.baseComps != nil && w.baseComps.Schemas[name] != nil
		if !shared {
			if sr, ok := w.schemas[name]; ok && sr != nil {
				w.walkSchema(sr.Value)
			}
		}
	}
	w.walkSchema(ref.Value)
}

func (w *generatedOnlyNameCollector) walkSchema(s *openapi3.Schema) {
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
	w.walkSchemaRef(s.ContentSchema)
	for _, refs := range []openapi3.SchemaRefs{s.AllOf, s.OneOf, s.AnyOf, s.PrefixItems} {
		for _, ref := range refs {
			w.walkSchemaRef(ref)
		}
	}
	for _, mm := range []openapi3.Schemas{s.Properties, s.PatternProperties, s.DependentSchemas, s.Defs} {
		for _, ref := range mm {
			w.walkSchemaRef(ref)
		}
	}
	if s.Discriminator != nil {
		for _, ref := range s.Discriminator.Mapping {
			if name := schemaNameFromRef(ref.Ref); name != "" {
				w.used[name] = struct{}{}
			}
		}
	}
}

func rewriteGeneratedOnlySchemaRefs(doc *openapi3.T, mapping map[string]string, scope *generatedOnlyRefScope) {
	if doc == nil || len(mapping) == 0 || scope == nil {
		return
	}
	w := schemaRefRewriter{mapping: mapping, seen: map[*openapi3.Schema]struct{}{}}
	if doc.Paths != nil {
		for path, item := range doc.Paths.Map() {
			if item == nil {
				continue
			}
			shape := templatedPathShape(path)
			pathGenOnly := true
			for method := range item.Operations() {
				id := shape + "\x00" + strings.ToUpper(method)
				if _, ok := scope.ops[id]; !ok {
					pathGenOnly = false
					break
				}
			}
			if pathGenOnly && len(item.Operations()) > 0 {
				w.walkPathItem(item)
				continue
			}
			for method, op := range item.Operations() {
				id := shape + "\x00" + strings.ToUpper(method)
				if _, ok := scope.ops[id]; ok {
					w.walkOperation(op)
					continue
				}
				if op == nil {
					continue
				}
				if _, ok := scope.requestBodies[id]; ok {
					w.walkRequestBody(op.RequestBody)
				} else if op.RequestBody != nil && op.RequestBody.Value != nil {
					for mt, media := range op.RequestBody.Value.Content {
						if _, ok := scope.opReqMedia[id][mt]; ok {
							w.walkMediaType(media)
						}
					}
				}
				if keys := scope.opParams[id]; len(keys) > 0 {
					for _, p := range op.Parameters {
						key, ok := parameterIdentity(p)
						if !ok {
							continue
						}
						if _, want := keys[key]; want {
							w.walkParameter(p)
						}
					}
				}
				if op.Responses == nil {
					continue
				}
				for status, resp := range op.Responses.Map() {
					if _, ok := scope.statuses[id][status]; ok {
						w.walkResponse(resp)
						continue
					}
					if resp == nil || resp.Value == nil {
						continue
					}
					for mt, media := range resp.Value.Content {
						if _, ok := scope.opRespMedia[id][status][mt]; ok {
							w.walkMediaType(media)
						}
					}
				}
			}
		}
	}
	if doc.Components == nil {
		return
	}
	for name, s := range doc.Components.Schemas {
		if _, ok := scope.compSchemas[name]; ok {
			w.walkSchemaRef(s)
		}
	}
	for name, r := range doc.Components.RequestBodies {
		if _, ok := scope.compReqBodies[name]; ok {
			w.walkRequestBody(r)
		}
	}
	for name, r := range doc.Components.Responses {
		if _, ok := scope.compResponses[name]; ok {
			w.walkResponse(r)
		}
	}
	for name, p := range doc.Components.Parameters {
		if _, ok := scope.compParams[name]; ok {
			w.walkParameter(p)
		}
	}
	for name, h := range doc.Components.Headers {
		if _, ok := scope.compHeaders[name]; ok {
			w.walkHeader(h)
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

// retainedSchemaRefWalker collects component schema names referenced by
// retained base operations without modifying any ref (unlike schemaPruner,
// which binds unresolved $refs to their component values).
type retainedSchemaRefWalker struct {
	schemas    openapi3.Schemas
	components *openapi3.Components
	used       map[string]struct{}
	seen       map[*openapi3.Schema]struct{}
	seenRefs   map[string]struct{}
	seenOps    map[*openapi3.Operation]struct{}
	seenItems  map[*openapi3.PathItem]struct{}
}

func (w *retainedSchemaRefWalker) firstVisit(ref string) bool {
	if ref == "" {
		return false
	}
	if _, ok := w.seenRefs[ref]; ok {
		return false
	}
	w.seenRefs[ref] = struct{}{}
	return true
}

func componentRefName(ref, prefix string) string {
	if !strings.HasPrefix(ref, prefix) {
		return ""
	}
	return unescapeJSONPointerToken(ref[len(prefix):])
}

func (w *retainedSchemaRefWalker) walkOperation(op *openapi3.Operation) {
	if op == nil {
		return
	}
	if _, ok := w.seenOps[op]; ok {
		return
	}
	w.seenOps[op] = struct{}{}
	for _, ref := range op.Parameters {
		w.walkParameter(ref)
	}
	w.walkRequestBody(op.RequestBody)
	if op.Responses != nil {
		for _, resp := range op.Responses.Map() {
			w.walkResponse(resp)
		}
	}
	for _, cb := range op.Callbacks {
		if cb == nil || cb.Value == nil {
			continue
		}
		for _, item := range cb.Value.Map() {
			w.walkPathItem(item)
		}
	}
}

func (w *retainedSchemaRefWalker) walkPathItem(item *openapi3.PathItem) {
	if item == nil {
		return
	}
	if _, ok := w.seenItems[item]; ok {
		return
	}
	w.seenItems[item] = struct{}{}
	for _, ref := range item.Parameters {
		w.walkParameter(ref)
	}
	for _, op := range item.Operations() {
		w.walkOperation(op)
	}
}

func (w *retainedSchemaRefWalker) walkParameter(ref *openapi3.ParameterRef) {
	if ref == nil {
		return
	}
	if ref.Value == nil {
		if w.components != nil && w.firstVisit(ref.Ref) {
			if name := componentRefName(ref.Ref, "#/components/parameters/"); name != "" {
				if cr := w.components.Parameters[name]; cr != nil && cr != ref {
					w.walkParameter(cr)
				}
			}
		}
		return
	}
	w.walkSchemaRef(ref.Value.Schema)
	w.walkContent(ref.Value.Content)
}

func (w *retainedSchemaRefWalker) walkRequestBody(ref *openapi3.RequestBodyRef) {
	if ref == nil {
		return
	}
	if ref.Value == nil {
		if w.components != nil && w.firstVisit(ref.Ref) {
			if name := componentRefName(ref.Ref, "#/components/requestBodies/"); name != "" {
				if cr := w.components.RequestBodies[name]; cr != nil && cr != ref {
					w.walkRequestBody(cr)
				}
			}
		}
		return
	}
	w.walkContent(ref.Value.Content)
}

func (w *retainedSchemaRefWalker) walkResponse(ref *openapi3.ResponseRef) {
	if ref == nil {
		return
	}
	if ref.Value == nil {
		if w.components != nil && w.firstVisit(ref.Ref) {
			if name := componentRefName(ref.Ref, "#/components/responses/"); name != "" {
				if cr := w.components.Responses[name]; cr != nil && cr != ref {
					w.walkResponse(cr)
				}
			}
		}
		return
	}
	w.walkContent(ref.Value.Content)
	for _, h := range ref.Value.Headers {
		w.walkHeader(h)
	}
}

func (w *retainedSchemaRefWalker) walkHeader(ref *openapi3.HeaderRef) {
	if ref == nil {
		return
	}
	if ref.Value == nil {
		if w.components != nil && w.firstVisit(ref.Ref) {
			if name := componentRefName(ref.Ref, "#/components/headers/"); name != "" {
				if cr := w.components.Headers[name]; cr != nil && cr != ref {
					w.walkHeader(cr)
				}
			}
		}
		return
	}
	w.walkSchemaRef(ref.Value.Schema)
	w.walkContent(ref.Value.Content)
}

func (w *retainedSchemaRefWalker) walkContent(content openapi3.Content) {
	for _, mt := range content {
		if mt != nil {
			w.walkSchemaRef(mt.Schema)
		}
	}
}

func (w *retainedSchemaRefWalker) walkSchemaRef(ref *openapi3.SchemaRef) {
	if ref == nil {
		return
	}
	if name := schemaNameFromRef(ref.Ref); name != "" {
		w.markSchema(name)
	}
	w.walkSchema(ref.Value)
}

func (w *retainedSchemaRefWalker) markSchema(name string) {
	if _, ok := w.used[name]; ok {
		return
	}
	w.used[name] = struct{}{}
	if sr, ok := w.schemas[name]; ok && sr != nil {
		if n := schemaNameFromRef(sr.Ref); n != "" {
			w.markSchema(n)
		}
		w.walkSchema(sr.Value)
	}
}

func (w *retainedSchemaRefWalker) walkSchema(s *openapi3.Schema) {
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
	for _, refs := range []openapi3.SchemaRefs{s.AllOf, s.OneOf, s.AnyOf, s.PrefixItems} {
		for _, ref := range refs {
			w.walkSchemaRef(ref)
		}
	}
	for _, mm := range []openapi3.Schemas{s.Properties, s.PatternProperties, s.DependentSchemas} {
		for _, ref := range mm {
			w.walkSchemaRef(ref)
		}
	}
	if s.Discriminator != nil {
		for _, ref := range s.Discriminator.Mapping {
			if name := schemaNameFromRef(ref.Ref); name != "" {
				w.markSchema(name)
			}
		}
	}
}
