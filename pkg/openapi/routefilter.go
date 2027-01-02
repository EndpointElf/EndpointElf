package openapi

import (
	"fmt"
	"maps"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/getkin/kin-openapi/openapi3"
)

// routePattern is one include/exclude rule: an optional HTTP method and a path glob.
type routePattern struct {
	raw    string
	method string // uppercase; empty matches any method
	path   *regexp.Regexp
}

func compileRoutePatterns(patterns []string) ([]routePattern, error) {
	if len(patterns) == 0 {
		return nil, nil
	}
	out := make([]routePattern, 0, len(patterns))
	for _, raw := range patterns {
		p, err := parseRoutePattern(raw)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}

func parseRoutePattern(raw string) (routePattern, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return routePattern{}, fmt.Errorf("invalid route pattern %q: pattern is empty", raw)
	}
	fields := strings.Fields(s)
	var method, path string
	switch len(fields) {
	case 1:
		path = fields[0]
	case 2:
		method = strings.ToUpper(fields[0])
		path = fields[1]
		if !validHTTPMethodToken(method) {
			return routePattern{}, fmt.Errorf("invalid route pattern %q: invalid HTTP method %q", raw, fields[0])
		}
	default:
		return routePattern{}, fmt.Errorf("invalid route pattern %q: extra tokens", raw)
	}
	if !strings.HasPrefix(path, "/") {
		return routePattern{}, fmt.Errorf("invalid route pattern %q: path must start with /", raw)
	}
	re, err := compilePathGlob(path)
	if err != nil {
		return routePattern{}, fmt.Errorf("invalid route pattern %q: %w", raw, err)
	}
	return routePattern{raw: raw, method: method, path: re}, nil
}

// validHTTPMethodToken reports whether method is a non-empty HTTP token
// (RFC 9110 tchar) after uppercasing. Tokens containing "/" or other
// separators are rejected.
func validHTTPMethodToken(method string) bool {
	if method == "" {
		return false
	}
	for i := 0; i < len(method); i++ {
		c := method[i]
		if c >= 'A' && c <= 'Z' {
			continue
		}
		if c >= '0' && c <= '9' {
			continue
		}
		switch c {
		case '!', '#', '$', '%', '&', '\'', '*', '+', '-', '.', '^', '_', '`', '|', '~':
			continue
		default:
			return false
		}
	}
	return true
}

// compilePathGlob converts a path glob to a fully-anchored regexp.
//
//   - "*" matches zero or more characters except "/"
//   - "**" matches zero or more characters including "/"
//   - a slash-bounded "**" ("/**" at end or "/**/" in the middle) also matches
//     zero extra segments, so "/api/inventory/**" matches "/api/inventory"
//     and "/api/**/items" matches "/api/items"
//   - consecutive segment-aligned globstars collapse: "/api/**/**" matches
//     "/api", and "/api/**/**/items" matches "/api/items". A trailing slash
//     after the run is still literal ("/api/**/**/" matches "/api/").
//   - "{param}" and other characters are literal (not glob syntax)
func compilePathGlob(pattern string) (*regexp.Regexp, error) {
	var b strings.Builder
	b.WriteByte('^')
	i := 0
	n := len(pattern)
	for i < n {
		if pattern[i] == '/' && i+2 < n && pattern[i+1] == '*' && pattern[i+2] == '*' {
			rest := i + 3
			if rest == n || pattern[rest] == '/' {
				j := rest
				for j+2 < n && pattern[j] == '/' && pattern[j+1] == '*' && pattern[j+2] == '*' {
					next := j + 3
					if next == n || pattern[next] == '/' {
						j = next
						continue
					}
					break
				}
				if j == n {
					b.WriteString("(?:/.*)?")
					i = j
				} else {
					b.WriteString("(?:/.*)?/")
					i = j + 1
				}
				continue
			}
			// / ** not segment-aligned (e.g. /api/**items)
			b.WriteByte('/')
			b.WriteString(".*")
			i = rest
			continue
		}
		if pattern[i] == '*' {
			if i+1 < n && pattern[i+1] == '*' {
				b.WriteString(".*")
				i += 2
				continue
			}
			b.WriteString("[^/]*")
			i++
			continue
		}
		b.WriteString(regexp.QuoteMeta(pattern[i : i+1]))
		i++
	}
	b.WriteByte('$')
	return regexp.Compile(b.String())
}

func (p routePattern) match(method, path string) bool {
	if p.path == nil {
		return false
	}
	if p.method != "" && p.method != strings.ToUpper(method) {
		return false
	}
	if path == "" {
		path = "/"
	}
	return p.path.MatchString(path)
}

func routeAllowed(method, path string, include, exclude []routePattern) bool {
	return routeAllowedIdentities(method, []string{path}, include, exclude)
}

func routeAllowedIdentities(method string, paths []string, include, exclude []routePattern) bool {
	if len(paths) == 0 {
		paths = []string{""}
	}
	if len(include) > 0 {
		ok := false
		for _, path := range paths {
			for _, p := range include {
				if p.match(method, path) {
					ok = true
					break
				}
			}
			if ok {
				break
			}
		}
		if !ok {
			return false
		}
	}
	for _, path := range paths {
		for _, p := range exclude {
			if p.match(method, path) {
				return false
			}
		}
	}
	return true
}

func pathIdentities(path string, aliases map[string][]string) []string {
	extra := aliases[path]
	if len(extra) == 0 {
		return []string{path}
	}
	out := make([]string, 0, 1+len(extra))
	out = append(out, path)
	out = append(out, extra...)
	return out
}

// basePathKeysByShape maps templatedPathShape(path) to the path keys in
// base that share that shape. Pre-merge include/exclude uses this so a
// pattern written for the base spelling still matches the source route.
func basePathKeysByShape(base *openapi3.T) map[string][]string {
	if base == nil || base.Paths == nil {
		return nil
	}
	out := make(map[string][]string)
	for _, key := range base.Paths.Keys() {
		shape := templatedPathShape(key)
		if shape == "" {
			continue
		}
		out[shape] = append(out[shape], key)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// identitiesWithBase is the source path plus equivalent base path keys of
// the same templated shape. Without a base it is just path.
func identitiesWithBase(path string, baseByShape map[string][]string) []string {
	extras := baseByShape[templatedPathShape(path)]
	if len(extras) == 0 {
		return []string{path}
	}
	out := make([]string, 0, 1+len(extras))
	out = append(out, path)
	for _, extra := range extras {
		if extra != path {
			out = append(out, extra)
		}
	}
	return out
}

// operationIdentitiesForFilter is the canonical stored path plus equivalent
// base keys. When merging with a base (baseByShape non-nil), the operation's
// original source spelling is included too so a pattern written for a
// collapsed template still matches. Without a base, only the canonical path
// is used so fresh generation is unchanged.
func operationIdentitiesForFilter(canonical, source string, baseByShape map[string][]string) []string {
	if canonical == "" {
		canonical = "/"
	}
	ids := identitiesWithBase(canonical, baseByShape)
	if baseByShape == nil {
		return ids
	}
	if source == "" {
		source = "/"
	}
	if source == canonical {
		return ids
	}
	for _, p := range ids {
		if p == source {
			return ids
		}
	}
	return append(ids, source)
}

func sourcePathRemapsFromOps(ops []uniqueOperation) map[string]string {
	var out map[string]string
	for _, op := range ops {
		src := op.route.Path
		if src == "" {
			src = "/"
		}
		if src == op.canonical || op.canonical == "" {
			continue
		}
		if out == nil {
			out = map[string]string{}
		}
		out[src] = op.canonical
	}
	return out
}

// withSourcePathRemaps adds original extracted path spellings onto remaps
// so a post-merge filter can match a pattern written for a template that
// was collapsed onto another document path key. Each source spelling is
// resolved through an existing remap of its canonical key, then to the
// stored key on out.
func withSourcePathRemaps(remaps, source map[string]string, out *openapi3.Paths) map[string]string {
	if len(source) == 0 {
		return remaps
	}
	if remaps == nil {
		remaps = map[string]string{}
	}
	for src, canonical := range source {
		if src == "" || canonical == "" || src == canonical {
			continue
		}
		if _, exists := remaps[src]; exists {
			continue
		}
		final := canonical
		if next, ok := remaps[canonical]; ok && next != "" {
			final = next
		} else if out != nil && out.Value(canonical) == nil {
			if key, item := findPathByTemplate(out, src); item != nil {
				final = key
			} else if key, item := findPathByTemplate(out, canonical); item != nil {
				final = key
			}
		}
		if final == "" || final == src {
			continue
		}
		remaps[src] = final
	}
	if len(remaps) == 0 {
		return nil
	}
	return remaps
}

func aliasesFromPathRemaps(remaps map[string]string) map[string][]string {
	if len(remaps) == 0 {
		return nil
	}
	out := make(map[string][]string, len(remaps))
	for old, neu := range remaps {
		if old == "" || neu == "" || old == neu {
			continue
		}
		out[neu] = append(out[neu], old)
	}
	return out
}

func filterRoutes(routes []extract.Route, include, exclude []routePattern, baseByShape map[string][]string) []extract.Route {
	if len(include) == 0 && len(exclude) == 0 {
		return routes
	}
	out := make([]extract.Route, 0, len(routes))
	for _, r := range routes {
		if routeAllowedIdentities(r.Method, identitiesWithBase(r.Path, baseByShape), include, exclude) {
			out = append(out, r)
		}
	}
	return out
}

// filterBaseOnlyOperations drops operations that exist only in base (their
// templated path-shape + method is not in generated) when they are disallowed
// against the original base path. Refreshed operations are kept so
// MergePreserving can copy hand-edited metadata onto the matching stored
// path. When every method on a base path is dropped, an empty PathItem is
// kept if generated still has a matching shape, so MergePreserving can
// select the base key without restoring excluded methods or their metadata.
// The caller's base is not mutated; a clone is returned when anything is
// dropped. When both pattern slices are empty, base is returned unchanged.
func filterBaseOnlyOperations(base, generated *openapi3.T, include, exclude []routePattern) (*openapi3.T, bool) {
	if base == nil || base.Paths == nil || (len(include) == 0 && len(exclude) == 0) {
		return base, false
	}
	genKeys := operationIdentities(generated)
	shouldDrop := func(path, method string) bool {
		id := templatedPathShape(path) + "\x00" + strings.ToUpper(method)
		if _, inGen := genKeys[id]; inGen {
			return false
		}
		return !routeAllowed(method, path, include, exclude)
	}
	needed := false
	for path, item := range base.Paths.Map() {
		if item == nil {
			continue
		}
		for method := range item.Operations() {
			if shouldDrop(path, method) {
				needed = true
			}
		}
	}
	if !needed {
		return base, false
	}
	cloned := cloneOpenAPIDoc(base)
	applyPathFilter(cloned, shouldDrop)
	preserveFilteredBasePathKeys(base, cloned, generated)
	return cloned, true
}

// preserveFilteredBasePathKeys puts back an empty PathItem for base paths
// whose operations were all dropped but that still have a generated
// counterpart of the same templated shape. MergePreserving can then keep
// the base spelling for key selection and final filtering without
// restoring excluded methods or path-level metadata.
func preserveFilteredBasePathKeys(base, filtered, generated *openapi3.T) {
	if base == nil || base.Paths == nil || filtered == nil || generated == nil || generated.Paths == nil {
		return
	}
	if filtered.Paths == nil {
		filtered.Paths = openapi3.NewPaths()
	}
	genShapes := map[string]struct{}{}
	for _, key := range generated.Paths.Keys() {
		if shape := templatedPathShape(key); shape != "" {
			genShapes[shape] = struct{}{}
		}
	}
	if len(genShapes) == 0 {
		return
	}
	for _, path := range base.Paths.Keys() {
		if filtered.Paths.Value(path) != nil {
			continue
		}
		if _, ok := genShapes[templatedPathShape(path)]; !ok {
			continue
		}
		filtered.Paths.Set(path, &openapi3.PathItem{})
	}
}

// filterDocumentPaths drops operations that do not match include/exclude.
// Empty PathItems are removed. Returns true when at least one operation was
// removed. When both pattern slices are empty, the document is unchanged.
func filterDocumentPaths(doc *openapi3.T, include, exclude []routePattern) bool {
	return filterDocumentPathsRemapped(doc, include, exclude, nil)
}

// filterDocumentPathsRemapped is filterDocumentPaths with dropped-path
// remaps: a pattern written for a stored key or an equivalent dropped key
// still matches.
func filterDocumentPathsRemapped(doc *openapi3.T, include, exclude []routePattern, remaps map[string]string) bool {
	if doc == nil || doc.Paths == nil || (len(include) == 0 && len(exclude) == 0) {
		return false
	}
	aliases := aliasesFromPathRemaps(remaps)
	return applyPathFilter(doc, func(path, method string) bool {
		return !routeAllowedIdentities(method, pathIdentities(path, aliases), include, exclude)
	})
}

// applyPathFilter drops operations for which drop returns true. Before
// deleting a path or clearing methods, retained $ref wrappers that point
// into a removed path or operation (PathItem, ResponseRef, ParameterRef,
// RequestBodyRef, HeaderRef, ExampleRef, LinkRef, CallbackRef, SchemaRef)
// are materialized so WriteDocument does not emit dangling #/paths/...
// pointers. PathItems that themselves have a $ref and lose any method get
// Ref cleared so JSON/YAML emit the filtered operations instead of the
// unfiltered target.
func applyPathFilter(doc *openapi3.T, drop func(path, method string) bool) bool {
	if doc == nil || doc.Paths == nil {
		return false
	}
	affected := map[string]bool{}
	removedPaths := map[string]bool{}
	removedOps := map[removedOp]struct{}{}
	for path, item := range doc.Paths.Map() {
		if item == nil {
			continue
		}
		ops := item.Operations()
		allDropped := len(ops) > 0
		anyDropped := false
		for method := range ops {
			if drop(path, method) {
				anyDropped = true
				removedOps[removedOp{path: path, method: strings.ToUpper(method)}] = struct{}{}
			} else {
				allDropped = false
			}
		}
		if anyDropped {
			affected[path] = true
		}
		if allDropped {
			removedPaths[path] = true
		}
	}
	if len(affected) == 0 {
		return false
	}
	removedOpIDs := removedOperationIDs(doc, drop)
	materializeInvalidatedRefs(doc, affected, removedPaths, removedOps)
	removed := false
	for _, path := range doc.Paths.Keys() {
		item := doc.Paths.Value(path)
		if item == nil {
			continue
		}
		if item.Ref != "" {
			dropping := false
			for method := range item.Operations() {
				if drop(path, method) {
					dropping = true
					break
				}
			}
			if dropping {
				var target *openapi3.PathItem
				if key, ok := localPathFromPointer(item.Ref); ok {
					target = doc.Paths.Value(key)
				}
				next := materializePathItemAgainstTarget(item, target)
				if next != item {
					doc.Paths.Set(path, next)
				}
				item = next
			}
		}
		dropped := false
		for method := range item.Operations() {
			if !drop(path, method) {
				continue
			}
			item.SetOperation(method, nil)
			dropped = true
		}
		if !dropped {
			continue
		}
		removed = true
		if len(item.Operations()) == 0 {
			doc.Paths.Delete(path)
		}
	}
	if removed {
		pruneDanglingLinks(doc, affected, removedPaths, removedOps, removedOpIDs)
	}
	return removed
}

func removedOperationIDs(doc *openapi3.T, drop func(path, method string) bool) map[string]struct{} {
	dropped := map[string]struct{}{}
	surviving := map[string]struct{}{}
	if doc == nil || doc.Paths == nil {
		return dropped
	}
	for path, item := range doc.Paths.Map() {
		if item == nil {
			continue
		}
		for method, op := range item.Operations() {
			if op == nil || op.OperationID == "" {
				continue
			}
			if drop(path, method) {
				dropped[op.OperationID] = struct{}{}
			} else {
				surviving[op.OperationID] = struct{}{}
			}
		}
	}
	out := map[string]struct{}{}
	for id := range dropped {
		if _, keep := surviving[id]; keep {
			continue
		}
		out[id] = struct{}{}
	}
	return out
}

type removedOp struct {
	path, method string
}

// pointerInvalidatedByFilter reports whether a local JSON Pointer $ref into
// #/paths/... is invalidated by the pending path filter. Tokens come from
// decodeLocalJSONPointerFragment (RFC 6901 §6: percent-decode the whole
// fragment, then ~1/~0 per token).
//
//   - Exact #/paths/<path> is invalidated when any method on that path is dropped.
//   - A sub-pointer is invalidated when the whole path is deleted, when the
//     first remaining segment is a dropped HTTP method, or when it names
//     additionalOperations/<method> for a dropped method.
func pointerInvalidatedByFilter(ref string, affected, removedPaths map[string]bool, removedOps map[removedOp]struct{}) bool {
	path, rest, ok := pathRefParts(ref)
	if !ok {
		return false
	}
	if len(rest) == 0 {
		return affected[path]
	}
	if removedPaths[path] {
		return true
	}
	seg := rest[0]
	if isFilterHTTPMethod(seg) {
		_, hit := removedOps[removedOp{path: path, method: strings.ToUpper(seg)}]
		return hit
	}
	if strings.EqualFold(seg, "additionalOperations") && len(rest) >= 2 {
		_, hit := removedOps[removedOp{path: path, method: strings.ToUpper(rest[1])}]
		return hit
	}
	return false
}

func pathRefParts(ref string) (path string, rest []string, ok bool) {
	tokens, ok := decodeLocalJSONPointerFragment(ref)
	if !ok || len(tokens) < 2 || tokens[0] != "paths" {
		return "", nil, false
	}
	path = tokens[1]
	if path == "" {
		return "", nil, false
	}
	if len(tokens) > 2 {
		rest = tokens[2:]
	}
	return path, rest, true
}

func isFilterHTTPMethod(seg string) bool {
	switch strings.ToUpper(seg) {
	case http.MethodGet, http.MethodPost, http.MethodPut, http.MethodDelete,
		http.MethodPatch, http.MethodHead, http.MethodOptions, http.MethodTrace,
		http.MethodConnect, openapi3.MethodQuery:
		return true
	default:
		return false
	}
}

func materializeInvalidatedRefs(doc *openapi3.T, affected, removedPaths map[string]bool, removedOps map[removedOp]struct{}) {
	if doc == nil || len(affected) == 0 {
		return
	}
	m := newRefMaterializer(doc, affected, removedPaths, removedOps)
	if doc.Paths != nil {
		for _, path := range doc.Paths.Keys() {
			item := doc.Paths.Value(path)
			if affected[path] {
				// Mutate this PathItem in place (methods will be cleared next).
				// Nested callback PathItems that share identity with an affected
				// target are still detached while walking operations.
				m.walkPathItem(item, false)
				continue
			}
			if next := m.walkPathItem(item, true); next != item {
				doc.Paths.Set(path, next)
			}
		}
	}
	for _, name := range sortedKeys(doc.Webhooks) {
		item := doc.Webhooks[name]
		if next := m.walkPathItem(item, true); next != item {
			doc.Webhooks[name] = next
		}
	}
	if doc.Components == nil {
		return
	}
	c := doc.Components
	for _, name := range sortedKeys(c.Parameters) {
		m.walkParameterRef(c.Parameters[name])
	}
	for _, name := range sortedKeys(c.RequestBodies) {
		m.walkRequestBodyRef(c.RequestBodies[name])
	}
	for _, name := range sortedKeys(c.Responses) {
		m.walkResponseRef(c.Responses[name])
	}
	for _, name := range sortedKeys(c.Headers) {
		m.walkHeaderRef(c.Headers[name])
	}
	for _, name := range sortedKeys(c.Examples) {
		m.walkExampleRef(c.Examples[name])
	}
	for _, name := range sortedKeys(c.Links) {
		m.walkLinkRef(c.Links[name])
	}
	for _, name := range sortedKeys(c.Callbacks) {
		m.walkCallbackRef(c.Callbacks[name])
	}
	for _, name := range sortedKeys(c.Schemas) {
		m.walkSchemaRef(c.Schemas[name])
	}
}

type refMaterializer struct {
	doc          *openapi3.T
	affected     map[string]bool
	removedPaths map[string]bool
	removedOps   map[removedOp]struct{}
	targets      map[*openapi3.PathItem]struct{}
	rewritten    map[*openapi3.PathItem]*openapi3.PathItem

	seenPathItems        map[*openapi3.PathItem]struct{}
	seenOps              map[*openapi3.Operation]struct{}
	seenCallbacks        map[*openapi3.Callback]struct{}
	seenSchemas          map[*openapi3.Schema]struct{}
	seenResponseRefs     map[*openapi3.ResponseRef]struct{}
	seenParameterRefs    map[*openapi3.ParameterRef]struct{}
	seenRequestBodyRefs  map[*openapi3.RequestBodyRef]struct{}
	seenHeaderRefs       map[*openapi3.HeaderRef]struct{}
	seenExampleRefs      map[*openapi3.ExampleRef]struct{}
	seenLinkRefs         map[*openapi3.LinkRef]struct{}
	seenCallbackRefs     map[*openapi3.CallbackRef]struct{}
	seenSchemaRefs       map[*openapi3.SchemaRef]struct{}
	hoisted              map[*openapi3.Schema]string
	hoistedNames         map[string]struct{}
	hoistedCallbacks     map[*openapi3.Callback]string
	hoistedCallbackNames map[string]struct{}
}

func newRefMaterializer(doc *openapi3.T, affected, removedPaths map[string]bool, removedOps map[removedOp]struct{}) *refMaterializer {
	m := &refMaterializer{
		doc:                  doc,
		affected:             affected,
		removedPaths:         removedPaths,
		removedOps:           removedOps,
		targets:              map[*openapi3.PathItem]struct{}{},
		rewritten:            map[*openapi3.PathItem]*openapi3.PathItem{},
		seenPathItems:        map[*openapi3.PathItem]struct{}{},
		seenOps:              map[*openapi3.Operation]struct{}{},
		seenCallbacks:        map[*openapi3.Callback]struct{}{},
		seenSchemas:          map[*openapi3.Schema]struct{}{},
		seenResponseRefs:     map[*openapi3.ResponseRef]struct{}{},
		seenParameterRefs:    map[*openapi3.ParameterRef]struct{}{},
		seenRequestBodyRefs:  map[*openapi3.RequestBodyRef]struct{}{},
		seenHeaderRefs:       map[*openapi3.HeaderRef]struct{}{},
		seenExampleRefs:      map[*openapi3.ExampleRef]struct{}{},
		seenLinkRefs:         map[*openapi3.LinkRef]struct{}{},
		seenCallbackRefs:     map[*openapi3.CallbackRef]struct{}{},
		seenSchemaRefs:       map[*openapi3.SchemaRef]struct{}{},
		hoisted:              map[*openapi3.Schema]string{},
		hoistedNames:         map[string]struct{}{},
		hoistedCallbacks:     map[*openapi3.Callback]string{},
		hoistedCallbackNames: map[string]struct{}{},
	}
	if doc != nil && doc.Paths != nil {
		for path := range affected {
			if item := doc.Paths.Value(path); item != nil {
				m.targets[item] = struct{}{}
			}
		}
	}
	return m
}

func (m *refMaterializer) invalidated(ref string) bool {
	return pointerInvalidatedByFilter(ref, m.affected, m.removedPaths, m.removedOps)
}

func (m *refMaterializer) walkPathItem(item *openapi3.PathItem, detach bool) *openapi3.PathItem {
	if item == nil {
		return nil
	}
	if detach {
		if next, ok := m.rewritten[item]; ok {
			return next
		}
		next := m.rewritePathItemIdentity(item)
		if next == nil {
			next = item
		}
		m.rewritten[item] = next
		if next != item {
			m.rewritten[next] = next
		}
		item = next
	}
	if _, ok := m.seenPathItems[item]; ok {
		return item
	}
	m.seenPathItems[item] = struct{}{}
	for _, p := range item.Parameters {
		m.walkParameterRef(p)
	}
	ops := item.Operations()
	for _, method := range sortedKeys(ops) {
		m.walkOperation(ops[method])
	}
	return item
}

func (m *refMaterializer) rewritePathItemIdentity(item *openapi3.PathItem) *openapi3.PathItem {
	if item == nil {
		return nil
	}
	if _, shared := m.targets[item]; shared {
		return copyPathItemForOperationRename(item)
	}
	if item.Ref != "" && m.invalidated(item.Ref) {
		var target *openapi3.PathItem
		if key, ok := localPathFromPointer(item.Ref); ok {
			target = m.doc.Paths.Value(key)
		}
		return materializePathItemAgainstTarget(item, target)
	}
	return item
}

func (m *refMaterializer) walkOperation(op *openapi3.Operation) {
	if op == nil {
		return
	}
	if _, ok := m.seenOps[op]; ok {
		return
	}
	m.seenOps[op] = struct{}{}
	for _, p := range op.Parameters {
		m.walkParameterRef(p)
	}
	m.walkRequestBodyRef(op.RequestBody)
	if op.Responses != nil {
		for _, code := range op.Responses.Keys() {
			m.walkResponseRef(op.Responses.Value(code))
		}
	}
	for _, name := range sortedKeys(op.Callbacks) {
		m.walkCallbackRef(op.Callbacks[name])
	}
}

func (m *refMaterializer) walkCallbackRef(ref *openapi3.CallbackRef) {
	if ref == nil {
		return
	}
	if _, ok := m.seenCallbackRefs[ref]; ok {
		return
	}
	m.seenCallbackRefs[ref] = struct{}{}
	if m.invalidated(ref.Ref) {
		if ref.Value == nil {
			ref.Value = asCallback(m.lookup(ref.Ref))
		}
		m.clearOrAdoptRef(&ref.Ref)
	}
	if ref.Value != nil && !m.isHoistedCallbackEntry(ref) {
		if m.callbackCycleNeedsHoist(ref.Value) {
			ref.Ref = m.hoistCallback(ref.Value)
		} else if name, ok := m.hoistedCallbacks[ref.Value]; ok {
			ref.Ref = m.componentCallbackRef(name)
		}
	}
	m.walkCallback(ref.Value)
}

func (m *refMaterializer) walkCallback(cb *openapi3.Callback) {
	if cb == nil {
		return
	}
	if _, ok := m.seenCallbacks[cb]; ok {
		return
	}
	m.seenCallbacks[cb] = struct{}{}
	for _, k := range cb.Keys() {
		nested := cb.Value(k)
		if next := m.walkPathItem(nested, true); next != nested {
			cb.Set(k, next)
		}
	}
}

func (m *refMaterializer) walkResponseRef(ref *openapi3.ResponseRef) {
	if ref == nil {
		return
	}
	if _, ok := m.seenResponseRefs[ref]; ok {
		return
	}
	m.seenResponseRefs[ref] = struct{}{}
	if m.invalidated(ref.Ref) {
		if ref.Value == nil {
			ref.Value = asResponse(m.lookup(ref.Ref))
		}
		m.clearOrAdoptRef(&ref.Ref)
	}
	if ref.Value == nil {
		return
	}
	m.walkContent(ref.Value.Content)
	for _, name := range sortedKeys(ref.Value.Headers) {
		m.walkHeaderRef(ref.Value.Headers[name])
	}
	for _, name := range sortedKeys(ref.Value.Links) {
		m.walkLinkRef(ref.Value.Links[name])
	}
}

func (m *refMaterializer) walkParameterRef(ref *openapi3.ParameterRef) {
	if ref == nil {
		return
	}
	if _, ok := m.seenParameterRefs[ref]; ok {
		return
	}
	m.seenParameterRefs[ref] = struct{}{}
	if m.invalidated(ref.Ref) {
		if ref.Value == nil {
			ref.Value = asParameter(m.lookup(ref.Ref))
		}
		m.clearOrAdoptRef(&ref.Ref)
	}
	if ref.Value == nil {
		return
	}
	m.walkSchemaRef(ref.Value.Schema)
	m.walkContent(ref.Value.Content)
	for _, name := range sortedKeys(ref.Value.Examples) {
		m.walkExampleRef(ref.Value.Examples[name])
	}
}

func (m *refMaterializer) walkRequestBodyRef(ref *openapi3.RequestBodyRef) {
	if ref == nil {
		return
	}
	if _, ok := m.seenRequestBodyRefs[ref]; ok {
		return
	}
	m.seenRequestBodyRefs[ref] = struct{}{}
	if m.invalidated(ref.Ref) {
		if ref.Value == nil {
			ref.Value = asRequestBody(m.lookup(ref.Ref))
		}
		m.clearOrAdoptRef(&ref.Ref)
	}
	if ref.Value == nil {
		return
	}
	m.walkContent(ref.Value.Content)
}

func (m *refMaterializer) walkHeaderRef(ref *openapi3.HeaderRef) {
	if ref == nil {
		return
	}
	if _, ok := m.seenHeaderRefs[ref]; ok {
		return
	}
	m.seenHeaderRefs[ref] = struct{}{}
	if m.invalidated(ref.Ref) {
		if ref.Value == nil {
			ref.Value = asHeader(m.lookup(ref.Ref))
		}
		m.clearOrAdoptRef(&ref.Ref)
	}
	if ref.Value == nil {
		return
	}
	m.walkSchemaRef(ref.Value.Schema)
	m.walkContent(ref.Value.Content)
	for _, name := range sortedKeys(ref.Value.Examples) {
		m.walkExampleRef(ref.Value.Examples[name])
	}
}

func (m *refMaterializer) walkExampleRef(ref *openapi3.ExampleRef) {
	if ref == nil {
		return
	}
	if _, ok := m.seenExampleRefs[ref]; ok {
		return
	}
	m.seenExampleRefs[ref] = struct{}{}
	if m.invalidated(ref.Ref) {
		if ref.Value == nil {
			ref.Value = asExample(m.lookup(ref.Ref))
		}
		m.clearOrAdoptRef(&ref.Ref)
	}
}

func (m *refMaterializer) walkLinkRef(ref *openapi3.LinkRef) {
	if ref == nil {
		return
	}
	if _, ok := m.seenLinkRefs[ref]; ok {
		return
	}
	m.seenLinkRefs[ref] = struct{}{}
	if m.invalidated(ref.Ref) {
		if ref.Value == nil {
			ref.Value = asLink(m.lookup(ref.Ref))
		}
		m.clearOrAdoptRef(&ref.Ref)
	}
}

func (m *refMaterializer) walkSchemaRef(ref *openapi3.SchemaRef) {
	if ref == nil {
		return
	}
	if _, ok := m.seenSchemaRefs[ref]; ok {
		return
	}
	m.seenSchemaRefs[ref] = struct{}{}
	if m.invalidated(ref.Ref) {
		if ref.Value == nil {
			ref.Value = asSchema(m.lookup(ref.Ref))
		}
		if stable := m.adoptStableRef(ref.Ref); stable != "" {
			ref.Ref = stable
		} else if ref.Value != nil && m.schemaCycleNeedsHoist(ref.Value) {
			ref.Ref = m.hoistSchema(ref.Value)
		} else {
			ref.Ref = ""
		}
	} else if ref.Ref == "" && ref.Value != nil && !m.isHoistedComponentEntry(ref) {
		if name, ok := m.hoisted[ref.Value]; ok {
			ref.Ref = m.componentSchemaRef(name)
		}
	}
	m.walkSchema(ref.Value)
}

func (m *refMaterializer) walkContent(content openapi3.Content) {
	for _, name := range sortedKeys(content) {
		m.walkMediaType(content[name])
	}
}

func (m *refMaterializer) walkMediaType(mt *openapi3.MediaType) {
	if mt == nil {
		return
	}
	m.walkSchemaRef(mt.Schema)
	m.walkSchemaRef(mt.ItemSchema)
	for _, name := range sortedKeys(mt.Examples) {
		m.walkExampleRef(mt.Examples[name])
	}
	for _, name := range sortedKeys(mt.Encoding) {
		enc := mt.Encoding[name]
		if enc == nil {
			continue
		}
		for _, hName := range sortedKeys(enc.Headers) {
			m.walkHeaderRef(enc.Headers[hName])
		}
	}
}

func (m *refMaterializer) walkSchema(s *openapi3.Schema) {
	if s == nil {
		return
	}
	if _, ok := m.seenSchemas[s]; ok {
		return
	}
	m.seenSchemas[s] = struct{}{}
	m.walkSchemaRef(s.Items)
	m.walkSchemaRef(s.Not)
	m.walkSchemaRef(s.PropertyNames)
	m.walkSchemaRef(s.Contains)
	m.walkSchemaRef(s.If)
	m.walkSchemaRef(s.Then)
	m.walkSchemaRef(s.Else)
	m.walkSchemaRef(s.AdditionalProperties.Schema)
	m.walkSchemaRef(s.UnevaluatedItems.Schema)
	m.walkSchemaRef(s.UnevaluatedProperties.Schema)
	m.walkSchemaRef(s.ContentSchema)
	for _, name := range sortedKeys(s.Defs) {
		m.walkSchemaRef(s.Defs[name])
	}
	for _, ref := range s.AllOf {
		m.walkSchemaRef(ref)
	}
	for _, ref := range s.OneOf {
		m.walkSchemaRef(ref)
	}
	for _, ref := range s.AnyOf {
		m.walkSchemaRef(ref)
	}
	for _, ref := range s.PrefixItems {
		m.walkSchemaRef(ref)
	}
	for _, name := range sortedKeys(s.Properties) {
		m.walkSchemaRef(s.Properties[name])
	}
	for _, name := range sortedKeys(s.PatternProperties) {
		m.walkSchemaRef(s.PatternProperties[name])
	}
	for _, name := range sortedKeys(s.DependentSchemas) {
		m.walkSchemaRef(s.DependentSchemas[name])
	}
}

func (m *refMaterializer) schemaCycleNeedsHoist(s *openapi3.Schema) bool {
	return m.schemaReachesInvalidatedCycle(s, map[*openapi3.Schema]int{})
}

func (m *refMaterializer) schemaReachesInvalidatedCycle(s *openapi3.Schema, state map[*openapi3.Schema]int) bool {
	if s == nil {
		return false
	}
	switch state[s] {
	case 1:
		return true
	case 2:
		return false
	}
	state[s] = 1
	cyclic := false
	forEachNestedSchemaRef(s, func(ref *openapi3.SchemaRef) {
		if cyclic || ref == nil {
			return
		}
		if ref.Ref != "" && !m.invalidated(ref.Ref) {
			return
		}
		if m.schemaReachesInvalidatedCycle(ref.Value, state) {
			cyclic = true
		}
	})
	state[s] = 2
	return cyclic
}

func forEachNestedSchemaRef(s *openapi3.Schema, fn func(*openapi3.SchemaRef)) {
	if s == nil {
		return
	}
	fn(s.Items)
	fn(s.Not)
	fn(s.PropertyNames)
	fn(s.Contains)
	fn(s.If)
	fn(s.Then)
	fn(s.Else)
	fn(s.AdditionalProperties.Schema)
	fn(s.UnevaluatedItems.Schema)
	fn(s.UnevaluatedProperties.Schema)
	fn(s.ContentSchema)
	for _, ref := range s.Defs {
		fn(ref)
	}
	for _, ref := range s.AllOf {
		fn(ref)
	}
	for _, ref := range s.OneOf {
		fn(ref)
	}
	for _, ref := range s.AnyOf {
		fn(ref)
	}
	for _, ref := range s.PrefixItems {
		fn(ref)
	}
	for _, ref := range s.Properties {
		fn(ref)
	}
	for _, ref := range s.PatternProperties {
		fn(ref)
	}
	for _, ref := range s.DependentSchemas {
		fn(ref)
	}
}

func (m *refMaterializer) hoistSchema(s *openapi3.Schema) string {
	if name, ok := m.hoisted[s]; ok {
		return m.componentSchemaRef(name)
	}
	name := m.allocHoistedSchemaName(s)
	m.hoisted[s] = name
	m.hoistedNames[name] = struct{}{}
	if m.doc.Components == nil {
		m.doc.Components = &openapi3.Components{}
	}
	if m.doc.Components.Schemas == nil {
		m.doc.Components.Schemas = make(openapi3.Schemas)
	}
	m.doc.Components.Schemas[name] = &openapi3.SchemaRef{Value: s}
	ref := m.componentSchemaRef(name)
	entry := m.doc.Components.Schemas[name]
	for sr := range m.seenSchemaRefs {
		if sr != nil && sr.Value == s && sr != entry {
			sr.Ref = ref
		}
	}
	return ref
}

func (m *refMaterializer) isHoistedComponentEntry(ref *openapi3.SchemaRef) bool {
	if ref == nil || ref.Value == nil || m.doc == nil || m.doc.Components == nil {
		return false
	}
	name, ok := m.hoisted[ref.Value]
	if !ok {
		return false
	}
	return m.doc.Components.Schemas[name] == ref
}

func (m *refMaterializer) componentSchemaRef(name string) string {
	return componentsSchemasPrefix + escapeJSONPointerToken(name)
}

func (m *refMaterializer) allocHoistedSchemaName(s *openapi3.Schema) string {
	if s != nil && validComponentSchemaName(s.Title) && !m.schemaNameTaken(s.Title) {
		return s.Title
	}
	for i := 1; ; i++ {
		name := fmt.Sprintf("FilteredSchema%d", i)
		if !m.schemaNameTaken(name) {
			return name
		}
	}
}

func (m *refMaterializer) schemaNameTaken(name string) bool {
	if _, ok := m.hoistedNames[name]; ok {
		return true
	}
	if m.doc != nil && m.doc.Components != nil {
		if _, ok := m.doc.Components.Schemas[name]; ok {
			return true
		}
	}
	return false
}

func validComponentSchemaName(name string) bool {
	if name == "" {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		case c == '.' || c == '_' || c == '-':
		default:
			return false
		}
	}
	return true
}

func (m *refMaterializer) callbackCycleNeedsHoist(cb *openapi3.Callback) bool {
	if cb == nil {
		return false
	}
	for _, k := range cb.Keys() {
		if m.pathItemClosesCallbackCycle(cb.Value(k), cb) {
			return true
		}
	}
	return false
}

func (m *refMaterializer) pathItemClosesCallbackCycle(item *openapi3.PathItem, cb *openapi3.Callback) bool {
	if item == nil {
		return false
	}
	if item.Ref != "" && m.invalidated(item.Ref) {
		if key, ok := localPathFromPointer(item.Ref); ok {
			if pathItemHasCallback(m.doc.Paths.Value(key), cb) {
				return true
			}
		}
	}
	if item.Ref == "" && pathItemHasCallback(item, cb) {
		return true
	}
	return false
}

func pathItemHasCallback(item *openapi3.PathItem, cb *openapi3.Callback) bool {
	if item == nil || cb == nil {
		return false
	}
	for _, op := range item.Operations() {
		if op == nil {
			continue
		}
		for _, cr := range op.Callbacks {
			if cr != nil && cr.Value == cb {
				return true
			}
		}
	}
	return false
}

func (m *refMaterializer) hoistCallback(cb *openapi3.Callback) string {
	if name, ok := m.hoistedCallbacks[cb]; ok {
		return m.componentCallbackRef(name)
	}
	name := m.allocHoistedCallbackName()
	m.hoistedCallbacks[cb] = name
	m.hoistedCallbackNames[name] = struct{}{}
	if m.doc.Components == nil {
		m.doc.Components = &openapi3.Components{}
	}
	if m.doc.Components.Callbacks == nil {
		m.doc.Components.Callbacks = make(openapi3.Callbacks)
	}
	m.doc.Components.Callbacks[name] = &openapi3.CallbackRef{Value: cb}
	ref := m.componentCallbackRef(name)
	entry := m.doc.Components.Callbacks[name]
	for cr := range m.seenCallbackRefs {
		if cr != nil && cr.Value == cb && cr != entry {
			cr.Ref = ref
		}
	}
	return ref
}

func (m *refMaterializer) isHoistedCallbackEntry(ref *openapi3.CallbackRef) bool {
	if ref == nil || ref.Value == nil || m.doc == nil || m.doc.Components == nil {
		return false
	}
	name, ok := m.hoistedCallbacks[ref.Value]
	if !ok {
		return false
	}
	return m.doc.Components.Callbacks[name] == ref
}

func (m *refMaterializer) componentCallbackRef(name string) string {
	return "#/components/callbacks/" + escapeJSONPointerToken(name)
}

func (m *refMaterializer) allocHoistedCallbackName() string {
	for i := 1; ; i++ {
		name := fmt.Sprintf("FilteredCallback%d", i)
		if !m.callbackNameTaken(name) {
			return name
		}
	}
}

func (m *refMaterializer) callbackNameTaken(name string) bool {
	if _, ok := m.hoistedCallbackNames[name]; ok {
		return true
	}
	if m.doc != nil && m.doc.Components != nil {
		if _, ok := m.doc.Components.Callbacks[name]; ok {
			return true
		}
	}
	return false
}

func sortedKeys[V any](m map[string]V) []string {
	if len(m) == 0 {
		return nil
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func (m *refMaterializer) clearOrAdoptRef(ref *string) {
	if ref == nil || *ref == "" {
		return
	}
	if stable := m.adoptStableRef(*ref); stable != "" {
		*ref = stable
		return
	}
	*ref = ""
}

func (m *refMaterializer) adoptStableRef(ref string) string {
	seen := map[string]struct{}{}
	cur := ref
	for cur != "" {
		if _, loop := seen[cur]; loop {
			return ""
		}
		seen[cur] = struct{}{}
		if !m.invalidated(cur) {
			return cur
		}
		next := wrapperRef(m.lookup(cur))
		if next == "" || next == cur {
			return ""
		}
		cur = next
	}
	return ""
}

func wrapperRef(v any) string {
	switch t := v.(type) {
	case *openapi3.SchemaRef:
		if t != nil {
			return t.Ref
		}
	case *openapi3.ResponseRef:
		if t != nil {
			return t.Ref
		}
	case *openapi3.ParameterRef:
		if t != nil {
			return t.Ref
		}
	case *openapi3.RequestBodyRef:
		if t != nil {
			return t.Ref
		}
	case *openapi3.HeaderRef:
		if t != nil {
			return t.Ref
		}
	case *openapi3.ExampleRef:
		if t != nil {
			return t.Ref
		}
	case *openapi3.LinkRef:
		if t != nil {
			return t.Ref
		}
	case *openapi3.CallbackRef:
		if t != nil {
			return t.Ref
		}
	case *openapi3.PathItem:
		if t != nil {
			return t.Ref
		}
	}
	return ""
}

func asResponse(v any) *openapi3.Response {
	switch t := v.(type) {
	case *openapi3.ResponseRef:
		if t != nil {
			return t.Value
		}
	case *openapi3.Response:
		return t
	}
	return nil
}

func asParameter(v any) *openapi3.Parameter {
	switch t := v.(type) {
	case *openapi3.ParameterRef:
		if t != nil {
			return t.Value
		}
	case *openapi3.Parameter:
		return t
	}
	return nil
}

func asRequestBody(v any) *openapi3.RequestBody {
	switch t := v.(type) {
	case *openapi3.RequestBodyRef:
		if t != nil {
			return t.Value
		}
	case *openapi3.RequestBody:
		return t
	}
	return nil
}

func asHeader(v any) *openapi3.Header {
	switch t := v.(type) {
	case *openapi3.HeaderRef:
		if t != nil {
			return t.Value
		}
	case *openapi3.Header:
		return t
	}
	return nil
}

func asExample(v any) *openapi3.Example {
	switch t := v.(type) {
	case *openapi3.ExampleRef:
		if t != nil {
			return t.Value
		}
	case *openapi3.Example:
		return t
	}
	return nil
}

func asLink(v any) *openapi3.Link {
	switch t := v.(type) {
	case *openapi3.LinkRef:
		if t != nil {
			return t.Value
		}
	case *openapi3.Link:
		return t
	}
	return nil
}

func asCallback(v any) *openapi3.Callback {
	switch t := v.(type) {
	case *openapi3.CallbackRef:
		if t != nil {
			return t.Value
		}
	case *openapi3.Callback:
		return t
	}
	return nil
}

func asSchema(v any) *openapi3.Schema {
	switch t := v.(type) {
	case *openapi3.SchemaRef:
		if t != nil {
			return t.Value
		}
	case *openapi3.Schema:
		return t
	}
	return nil
}

func (m *refMaterializer) lookup(ref string) any {
	tokens, ok := jsonPointerTokens(ref)
	if !ok || m.doc == nil {
		return nil
	}
	var cur any = m.doc
	for _, tok := range tokens {
		cur = stepPointer(cur, tok)
		if cur == nil {
			return nil
		}
	}
	return cur
}

func stepPointer(cur any, tok string) any {
	switch v := cur.(type) {
	case *openapi3.T:
		switch tok {
		case "paths":
			return v.Paths
		case "webhooks":
			return v.Webhooks
		case "components":
			return v.Components
		}
	case *openapi3.Paths:
		return v.Value(tok)
	case map[string]*openapi3.PathItem:
		return v[tok]
	case *openapi3.PathItem:
		switch tok {
		case "parameters":
			return v.Parameters
		case "additionalOperations":
			return v.AdditionalOperations
		}
		if op := v.GetOperation(strings.ToUpper(tok)); op != nil {
			return op
		}
		return v.GetOperation(tok)
	case map[string]*openapi3.Operation:
		if op, ok := v[tok]; ok {
			return op
		}
		return v[strings.ToUpper(tok)]
	case *openapi3.Operation:
		switch tok {
		case "parameters":
			return v.Parameters
		case "requestBody":
			return v.RequestBody
		case "responses":
			return v.Responses
		case "callbacks":
			return v.Callbacks
		}
	case openapi3.Parameters:
		i, err := strconv.Atoi(tok)
		if err != nil || i < 0 || i >= len(v) {
			return nil
		}
		return v[i]
	case *openapi3.ParameterRef:
		if v == nil || v.Value == nil {
			return nil
		}
		return stepPointer(v.Value, tok)
	case *openapi3.Parameter:
		switch tok {
		case "schema":
			return v.Schema
		case "content":
			return v.Content
		case "examples":
			return v.Examples
		}
	case *openapi3.RequestBodyRef:
		if v == nil || v.Value == nil {
			return nil
		}
		return stepPointer(v.Value, tok)
	case *openapi3.RequestBody:
		if tok == "content" {
			return v.Content
		}
	case *openapi3.Responses:
		return v.Value(tok)
	case *openapi3.ResponseRef:
		if v == nil || v.Value == nil {
			return nil
		}
		return stepPointer(v.Value, tok)
	case *openapi3.Response:
		switch tok {
		case "content":
			return v.Content
		case "headers":
			return v.Headers
		case "links":
			return v.Links
		}
	case openapi3.Content:
		if mt, ok := v[tok]; ok {
			return mt
		}
		return nil
	case *openapi3.MediaType:
		switch tok {
		case "schema":
			return v.Schema
		case "itemSchema":
			return v.ItemSchema
		case "examples":
			return v.Examples
		case "encoding":
			return v.Encoding
		}
	case openapi3.Encodings:
		return v[tok]
	case *openapi3.Encoding:
		if tok == "headers" {
			return v.Headers
		}
	case *openapi3.HeaderRef:
		if v == nil || v.Value == nil {
			return nil
		}
		return stepPointer(&v.Value.Parameter, tok)
	case *openapi3.Header:
		return stepPointer(&v.Parameter, tok)
	case openapi3.Headers:
		return v[tok]
	case openapi3.Examples:
		return v[tok]
	case *openapi3.ExampleRef:
		if v != nil {
			return v.Value
		}
	case openapi3.Links:
		return v[tok]
	case *openapi3.LinkRef:
		if v != nil {
			return v.Value
		}
	case openapi3.Callbacks:
		return v[tok]
	case *openapi3.CallbackRef:
		if v == nil || v.Value == nil {
			return nil
		}
		return stepPointer(v.Value, tok)
	case *openapi3.Callback:
		return v.Value(tok)
	case *openapi3.Components:
		switch tok {
		case "schemas":
			return v.Schemas
		case "parameters":
			return v.Parameters
		case "requestBodies":
			return v.RequestBodies
		case "responses":
			return v.Responses
		case "headers":
			return v.Headers
		case "examples":
			return v.Examples
		case "links":
			return v.Links
		case "callbacks":
			return v.Callbacks
		}
	case openapi3.Schemas:
		return v[tok]
	case openapi3.SchemaRefs:
		i, err := strconv.Atoi(tok)
		if err != nil || i < 0 || i >= len(v) {
			return nil
		}
		return v[i]
	case openapi3.ParametersMap:
		return v[tok]
	case openapi3.RequestBodies:
		return v[tok]
	case openapi3.ResponseBodies:
		return v[tok]
	case *openapi3.SchemaRef:
		if v == nil || v.Value == nil {
			return nil
		}
		return stepPointer(v.Value, tok)
	case *openapi3.Schema:
		return stepSchema(v, tok)
	}
	return nil
}

func stepSchema(s *openapi3.Schema, tok string) any {
	if s == nil {
		return nil
	}
	switch tok {
	case "items":
		return s.Items
	case "not":
		return s.Not
	case "propertyNames":
		return s.PropertyNames
	case "contains":
		return s.Contains
	case "if":
		return s.If
	case "then":
		return s.Then
	case "else":
		return s.Else
	case "additionalProperties":
		return s.AdditionalProperties.Schema
	case "unevaluatedItems":
		return s.UnevaluatedItems.Schema
	case "unevaluatedProperties":
		return s.UnevaluatedProperties.Schema
	case "contentSchema":
		return s.ContentSchema
	case "$defs", "defs":
		return s.Defs
	case "allOf":
		return s.AllOf
	case "oneOf":
		return s.OneOf
	case "anyOf":
		return s.AnyOf
	case "prefixItems":
		return s.PrefixItems
	case "properties":
		return s.Properties
	case "patternProperties":
		return s.PatternProperties
	case "dependentSchemas":
		return s.DependentSchemas
	}
	return nil
}

func materializePathItemAgainstTarget(item, target *openapi3.PathItem) *openapi3.PathItem {
	if item == nil {
		return nil
	}
	if target == item {
		return copyPathItemForOperationRename(item)
	}
	if len(item.Operations()) == 0 {
		if target == nil || len(target.Operations()) == 0 {
			return item
		}
		copyPathItemContents(item, target)
	}
	item.Ref = ""
	return item
}

func copyPathItemContents(dst, src *openapi3.PathItem) {
	if dst == nil || src == nil || dst == src {
		return
	}
	dst.Summary = src.Summary
	dst.Description = src.Description
	dst.Servers = src.Servers
	dst.Parameters = src.Parameters
	dst.Extensions = src.Extensions
	dst.Origin = src.Origin
	dst.Connect = src.Connect
	dst.Delete = src.Delete
	dst.Get = src.Get
	dst.Head = src.Head
	dst.Options = src.Options
	dst.Patch = src.Patch
	dst.Post = src.Post
	dst.Put = src.Put
	dst.Trace = src.Trace
	dst.Query = src.Query
	if src.AdditionalOperations != nil {
		dst.AdditionalOperations = maps.Clone(src.AdditionalOperations)
	}
}

func pruneDanglingLinks(doc *openapi3.T, affected, removedPaths map[string]bool, removedOps map[removedOp]struct{}, removedOpIDs map[string]struct{}) {
	if doc == nil {
		return
	}
	droppedComponentLinks := map[string]struct{}{}
	if doc.Components != nil && len(doc.Components.Links) > 0 {
		changed := true
		for changed {
			changed = false
			for name, ref := range doc.Components.Links {
				if _, ok := droppedComponentLinks[name]; ok {
					continue
				}
				if linkRefTargetsRemoved(doc, ref, affected, removedPaths, removedOps, removedOpIDs, droppedComponentLinks) {
					droppedComponentLinks[name] = struct{}{}
					changed = true
				}
			}
		}
		for name := range droppedComponentLinks {
			delete(doc.Components.Links, name)
		}
	}
	p := danglingLinkPruner{
		doc:                   doc,
		affected:              affected,
		removedPaths:          removedPaths,
		removedOps:            removedOps,
		removedOpIDs:          removedOpIDs,
		droppedComponentLinks: droppedComponentLinks,
		seenPathItems:         map[*openapi3.PathItem]struct{}{},
		seenCallbacks:         map[*openapi3.Callback]struct{}{},
	}
	p.walkPaths(doc.Paths)
	p.walkWebhooks(doc.Webhooks)
	if doc.Components != nil {
		for _, resp := range doc.Components.Responses {
			p.walkResponse(resp)
		}
		for _, cb := range doc.Components.Callbacks {
			p.walkCallbackRef(cb)
		}
	}
}

type danglingLinkPruner struct {
	doc                   *openapi3.T
	affected              map[string]bool
	removedPaths          map[string]bool
	removedOps            map[removedOp]struct{}
	removedOpIDs          map[string]struct{}
	droppedComponentLinks map[string]struct{}
	seenPathItems         map[*openapi3.PathItem]struct{}
	seenCallbacks         map[*openapi3.Callback]struct{}
}

func (p *danglingLinkPruner) walkPaths(paths *openapi3.Paths) {
	if paths == nil {
		return
	}
	for _, item := range paths.Map() {
		p.walkPathItem(item)
	}
}

func (p *danglingLinkPruner) walkWebhooks(webhooks map[string]*openapi3.PathItem) {
	for _, item := range webhooks {
		p.walkPathItem(item)
	}
}

func (p *danglingLinkPruner) walkPathItem(item *openapi3.PathItem) {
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

func (p *danglingLinkPruner) walkOperation(op *openapi3.Operation) {
	if op == nil {
		return
	}
	if op.Responses != nil {
		for _, resp := range op.Responses.Map() {
			p.walkResponse(resp)
		}
	}
	for _, cb := range op.Callbacks {
		p.walkCallbackRef(cb)
	}
}

func (p *danglingLinkPruner) walkCallbackRef(ref *openapi3.CallbackRef) {
	if ref == nil || ref.Value == nil {
		return
	}
	p.walkCallback(ref.Value)
}

func (p *danglingLinkPruner) walkCallback(cb *openapi3.Callback) {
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

func (p *danglingLinkPruner) walkResponse(ref *openapi3.ResponseRef) {
	if ref == nil || ref.Value == nil || len(ref.Value.Links) == 0 {
		return
	}
	for name, link := range ref.Value.Links {
		if linkRefTargetsRemoved(p.doc, link, p.affected, p.removedPaths, p.removedOps, p.removedOpIDs, p.droppedComponentLinks) {
			delete(ref.Value.Links, name)
		}
	}
}

func linkRefTargetsRemoved(doc *openapi3.T, ref *openapi3.LinkRef, affected, removedPaths map[string]bool, removedOps map[removedOp]struct{}, removedOpIDs, droppedComponentLinks map[string]struct{}) bool {
	if ref == nil {
		return false
	}
	if ref.Ref != "" {
		if pointerInvalidatedByFilter(ref.Ref, affected, removedPaths, removedOps) {
			return true
		}
		if name := componentLinkName(ref.Ref); name != "" {
			if _, ok := droppedComponentLinks[name]; ok {
				return true
			}
		}
		if externallyOwnedComponentRef(doc, ref.Ref, "links", nil) {
			return false
		}
	}
	link := ref.Value
	if link == nil {
		return false
	}
	if link.OperationRef != "" && pointerInvalidatedByFilter(link.OperationRef, affected, removedPaths, removedOps) {
		return true
	}
	if link.OperationID != "" {
		if _, ok := removedOpIDs[link.OperationID]; ok {
			return true
		}
	}
	return false
}

func componentLinkName(ref string) string {
	tokens, ok := decodeLocalJSONPointerFragment(ref)
	if !ok || len(tokens) < 3 || tokens[0] != "components" || tokens[1] != "links" {
		return ""
	}
	return tokens[2]
}
