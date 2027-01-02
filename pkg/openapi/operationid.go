package openapi

import (
	"maps"
	"sort"
	"strconv"
	"strings"
	"sync"
	"weak"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/getkin/kin-openapi/openapi3"
)

// ensureUniqueOperationIDs makes every non-empty operationId in doc.Paths
// unique. Empty IDs are left unchanged; kin-openapi ignores them.
//
// Operations are visited in path-string order, then OpenAPI method order
// (see openAPIMethodOrder). The first operation that uses an id keeps it.
// Later collisions are renamed: a path that ends in "/" (except the root
// "/") first tries id plus "Slash" repeated once per trailing slash; if
// that candidate is already used, numeric suffixes id+"2", id+"3", … are
// tried until one is free.
//
// "Used" includes every id a higher-priority path operation kept or was
// assigned, and every non-empty operationId on callback operations
// (operation callbacks, nested callbacks, components.callbacks) and
// webhooks. kin-openapi only checks uniqueness across paths; replacement
// ids therefore must not reuse a callback or webhook id, and a path
// operation whose own id equals one of those is treated as a collision
// (document-wide uniqueness). Path operations are renamed; callback and
// webhook ids are left as authored.
//
// "Used" also includes every id a higher-priority operation kept or was
// assigned, so a rename never steals an id that another operation
// originally held (for example POST /v1/acl/auth-method/slash keeping
// postV1AclAuthMethodSlash while the trailing-slash duplicate takes a
// numeric suffix). A second pass is a no-op: unique ids, including Slash
// suffixes, are not rewritten.
//
// Renames are copy-on-write. The Operation is shallow-copied with the new
// id, and its PathItem is shallow-copied before SetOperation, so callers
// that share PathItems or Operations (MergePreserving stores some base
// pointers into the result) do not observe the rename. The copied PathItem
// has Ref cleared: kin-openapi marshals a PathItem with non-empty Ref as
// only {"$ref": ...}, which would restore the pre-rename id on a JSON
// round trip. Resolved fields (operations, parameters, servers) are kept.
// Retained aliases whose $ref targets a renamed path (including alias
// chains) are copy-on-write materialized with the pre-rename operations.
// Unresolved aliases (Get == nil after a chained $ref) are resolved to
// the final target's pre-rename PathItem before the first operation-id
// change is applied, so the copy keeps every method and path-level field;
// if the chain cannot be resolved the $ref is left in place. Uniqueness
// follows those chains so assignment is independent of loader resolution
// order. Callback/webhook PathItems that $ref #/paths (including a chain
// through #/webhooks that ultimately targets a path) keep that $ref and
// follow the path's final in-memory operations, including nested
// callbacks on targets whose own ids did not change.
// doc.Paths itself is updated in place; callers that share the Paths
// container must clone it first (see uniqueDocument).
//
// After assignment, Link.operationId values that named a path operation's
// pre-assignment id are rewritten to that operation's final id when the
// old id is no longer used by any path, callback, or webhook operation.
// Ambiguous old ids (two operations with the same pre-assignment id that
// moved to different final ids) are left alone. Generation never emits
// Links; merge copies base-authored ones and library callers may attach
// them to a generated document before MergePreserving. Link.operationRef
// is a path pointer and is not rewritten here.
func ensureUniqueOperationIDs(doc *openapi3.T) {
	assignUniqueOperationIDs(doc, nil, nil, nil)
}

// pathMethod identifies one operation on a path key in a document.
type pathMethod struct {
	path   string
	method string
}

// assignedOperationID is one path operation that will receive next.
type assignedOperationID struct {
	po   pathOperation
	next string
}

// assignUniqueOperationIDs is ensureUniqueOperationIDs with an optional
// preferred set. Operations in prefer claim their original ids first (in
// path/method order among themselves); remaining operations then claim in
// path/method order. All kept original ids are reserved before any rename,
// so a rename never steals an id another operation still holds. prefer is
// not mutated. Inputs referenced by doc.Paths are not mutated.
//
// When prefer is set (MergePreserving overlay), a generated trailing-slash
// operation whose current id is a uniqueness suffix of its natural
// method+path id (Slash and/or numeric) reclaims natural when that id is
// free, even if the current id did not collide. The natural id is
// operationID(extract.Route{Method, Path}) with Name unset, matching
// unnamed generation. An already-natural id is left alone so a literal
// path segment "slash" (GET /a/slash/ → getASlash) is not mistaken for
// an allocator suffix. A generated operation whose id came from an
// explicit route.Name (gorilla Name, and so on) is never reclaimed to the
// method+path natural id, even when that name looks like a Slash or
// numeric uniqueness suffix (GET /a/ named getA2 stays getA2). Named ids
// that collide are still renamed with nextUniqueOperationID. A generated
// operation renamed because its id was kept by a preferred (base-authored)
// operation may also reclaim a free natural id; see
// nextMergedGeneratedOperationID. Base-authored ids are never changed
// except to resolve collisions among themselves or with reserved
// callback/webhook ids.
//
// pathRemaps maps dropped path keys to their same-shape canonical keys
// (see droppedPathKeyRemaps). It is used only so link-ID ownership can
// resolve same-document pointers through those old keys; $ref strings
// are not rewritten here. MergePreserving passes remaps computed before
// uniqueness; ensureUniqueOperationIDs passes nil.
//
// linkCopies, when non-nil, records each Link that this pass copy-on-write
// updates (original -> copy) so merge can keep document-origin tracking
// across the uniqueness rewrite.
func assignUniqueOperationIDs(doc *openapi3.T, prefer map[pathMethod]struct{}, pathRemaps map[string]string, linkCopies map[*openapi3.Link]*openapi3.Link) {
	if doc == nil || doc.Paths == nil {
		return
	}
	ops := collectPathOperations(doc)
	var preferred, rest []pathOperation
	for _, po := range ops {
		if po.op == nil || po.op.OperationID == "" {
			continue
		}
		if _, ok := prefer[pathMethod{path: po.path, method: po.method}]; ok {
			preferred = append(preferred, po)
			continue
		}
		rest = append(rest, po)
	}

	used := collectReservedOperationIDs(doc)
	var rename []pathOperation
	var restKept []pathOperation
	baseKept := make(map[string]struct{})
	for _, po := range preferred {
		id := po.op.OperationID
		if _, taken := used[id]; taken {
			rename = append(rename, po)
			continue
		}
		used[id] = struct{}{}
		baseKept[id] = struct{}{}
	}
	for _, po := range rest {
		id := po.op.OperationID
		if _, taken := used[id]; taken {
			rename = append(rename, po)
			continue
		}
		used[id] = struct{}{}
		restKept = append(restKept, po)
	}

	var assigned []assignedOperationID
	if prefer != nil {
		for _, po := range restKept {
			if isExplicitNamedRoute(doc, po.path, po.method) {
				continue
			}
			id := po.op.OperationID
			natural := generatedNaturalOperationID(po.method, po.path)
			if !isGeneratedUniquenessSuffix(id, natural, po.path) {
				continue
			}
			if _, taken := used[natural]; taken {
				continue
			}
			delete(used, id)
			used[natural] = struct{}{}
			assigned = append(assigned, assignedOperationID{po: po, next: natural})
		}
	}
	for _, po := range rename {
		id := po.op.OperationID
		var next string
		_, isBase := prefer[pathMethod{path: po.path, method: po.method}]
		_, fromBase := baseKept[id]
		if !isBase && fromBase {
			if isExplicitNamedRoute(doc, po.path, po.method) {
				next = nextUniqueOperationID(po.path, id, used)
			} else {
				next = nextMergedGeneratedOperationID(po.path, po.method, id, used)
			}
		} else {
			next = nextUniqueOperationID(po.path, id, used)
		}
		used[next] = struct{}{}
		assigned = append(assigned, assignedOperationID{po: po, next: next})
	}

	copiedItems := make(map[string]*openapi3.PathItem)
	originalItems := make(map[string]*openapi3.PathItem)
	originalOps := make(map[*openapi3.Operation]struct{}, len(assigned))
	for _, ar := range assigned {
		originalOps[ar.po.op] = struct{}{}
		item := copiedItems[ar.po.path]
		if item == nil {
			orig := doc.Paths.Value(ar.po.path)
			if orig == nil {
				continue
			}
			originalItems[ar.po.path] = orig
			// Resolve unresolved $ref aliases before copying so the
			// materialized item keeps every method and path-level field
			// from the pre-rename target. Applying a rename to a
			// loader-unresolved PathItem (Ref only) would otherwise
			// drop POST/parameters/servers and skip later alias
			// materialization because the path is already in copiedItems.
			if cp, ok := copyMaterializedAlias(doc, orig, originalItems); ok {
				item = cp
			} else {
				item = copyPathItemForOperationRename(orig)
			}
			copiedItems[ar.po.path] = item
			doc.Paths.Set(ar.po.path, item)
		}
		opCopy := *ar.po.op
		opCopy.OperationID = ar.next
		item.SetOperation(ar.po.method, &opCopy)
	}
	materializeRetainedPathAliases(doc, copiedItems, originalItems, originalOps)
	retargetPathAliasOperations(doc, copiedItems)
	rewriteStaleLinkOperationIDs(doc, staleLinkOperationIDMap(assigned, doc), pathRemaps, linkCopies)
}

// copyPathItemForOperationRename returns a shallow copy of orig with
// AdditionalOperations cloned so SetOperation cannot mutate the original
// map. Ref is cleared: the copy materializes resolved operations, and a
// leftover $ref would hide those fields on marshal.
func copyPathItemForOperationRename(orig *openapi3.PathItem) *openapi3.PathItem {
	cp := *orig
	cp.Ref = ""
	if orig.AdditionalOperations != nil {
		cp.AdditionalOperations = maps.Clone(orig.AdditionalOperations)
	}
	return &cp
}

// materializeRetainedPathAliases copy-on-write materializes path items (and
// webhook path items) that still $ref a renamed path. The copy keeps the
// pre-rename operations: aliases share the original Operation pointer with
// the target, and the renamed target already holds a replacement copy.
//
// kin-openapi resolves PathItem $refs in sorted path-key order and does not
// follow chains, so an alias may have a $ref and no resolved operations
// (/a -> /b -> /z leaves /a.Get nil). Those aliases copy the final target's
// pre-rename PathItem (originalItems if that path was renamed). If the
// chain cannot be resolved, the $ref is left untouched so marshal does not
// emit an empty path item.
//
// Alias chains are followed transitively through #/paths/... and
// #/webhooks/... refs; #/components/pathItems/... is recognized but cannot
// be followed because kin-openapi has no Components.PathItems. Pointer
// identity of shared operations covers loader-resolved aliases even when
// the $ref cannot be followed.
func materializeRetainedPathAliases(doc *openapi3.T, renamedPaths, originalItems map[string]*openapi3.PathItem, originalOps map[*openapi3.Operation]struct{}) {
	if doc == nil || len(renamedPaths) == 0 {
		return
	}
	if doc.Paths != nil {
		keys := append([]string(nil), doc.Paths.Keys()...)
		sort.Strings(keys)
		for _, path := range keys {
			if _, already := renamedPaths[path]; already {
				continue
			}
			item := doc.Paths.Value(path)
			if !shouldMaterializePathAlias(doc, item, renamedPaths, originalOps) {
				continue
			}
			cp, ok := copyMaterializedAlias(doc, item, originalItems)
			if !ok {
				continue
			}
			renamedPaths[path] = cp
			doc.Paths.Set(path, cp)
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
		// A webhook $ref into #/paths (including a chain through other
		// webhooks) is an alias of that path operation, not an independent
		// location. Keep the $ref and retarget in-memory operations after
		// rename (see retargetPathAliasOperations).
		if pathItemAliasesDocumentPath(doc, item) {
			out[name] = item
			continue
		}
		if !shouldMaterializePathAlias(doc, item, renamedPaths, originalOps) {
			out[name] = item
			continue
		}
		cp, ok := copyMaterializedAlias(doc, item, originalItems)
		if !ok {
			out[name] = item
			continue
		}
		out[name] = cp
		changed = true
	}
	if changed {
		doc.Webhooks = out
	}
}

// copyMaterializedAlias returns a Ref-cleared copy of item with resolved
// operations. If item has none, the $ref chain is followed to the final
// target's pre-rename PathItem. ok is false when the chain cannot be
// resolved; the caller must leave item's Ref in place.
func copyMaterializedAlias(doc *openapi3.T, item *openapi3.PathItem, originalItems map[string]*openapi3.PathItem) (*openapi3.PathItem, bool) {
	if item == nil {
		return nil, false
	}
	src := item
	if !pathItemHasOperations(item) {
		src = followPathRefChain(doc, item.Ref, originalItems)
		if !pathItemHasOperations(src) {
			return nil, false
		}
	}
	return copyPathItemForOperationRename(src), true
}

func pathItemHasOperations(item *openapi3.PathItem) bool {
	return item != nil && len(item.Operations()) > 0
}

func shouldMaterializePathAlias(doc *openapi3.T, item *openapi3.PathItem, renamedPaths map[string]*openapi3.PathItem, originalOps map[*openapi3.Operation]struct{}) bool {
	if item == nil || item.Ref == "" {
		return false
	}
	if pathItemSharesOriginalOp(item, originalOps) {
		return true
	}
	return refTargetsRenamedPath(doc, item.Ref, renamedPaths, nil)
}

func pathItemSharesOriginalOp(item *openapi3.PathItem, originalOps map[*openapi3.Operation]struct{}) bool {
	if item == nil || len(originalOps) == 0 {
		return false
	}
	for _, op := range item.Operations() {
		if _, ok := originalOps[op]; ok {
			return true
		}
	}
	return false
}

func refTargetsRenamedPath(doc *openapi3.T, ref string, renamedPaths map[string]*openapi3.PathItem, seen map[string]struct{}) bool {
	if doc == nil || ref == "" || len(renamedPaths) == 0 {
		return false
	}
	if seen == nil {
		seen = make(map[string]struct{})
	}
	if path, ok := localPathFromPointer(ref); ok {
		key := "path\x00" + path
		if _, loop := seen[key]; loop {
			return false
		}
		seen[key] = struct{}{}
		if _, ok := renamedPaths[path]; ok {
			return true
		}
		if doc.Paths == nil {
			return false
		}
		item := doc.Paths.Value(path)
		if item == nil || item.Ref == "" {
			return false
		}
		return refTargetsRenamedPath(doc, item.Ref, renamedPaths, seen)
	}
	if name, ok := localWebhookName(ref); ok {
		key := "webhook\x00" + name
		if _, loop := seen[key]; loop {
			return false
		}
		seen[key] = struct{}{}
		item := doc.Webhooks[name]
		if item == nil || item.Ref == "" {
			return false
		}
		return refTargetsRenamedPath(doc, item.Ref, renamedPaths, seen)
	}
	if _, ok := localComponentName(ref, "pathItems"); ok {
		// kin-openapi v0.149 has no Components.PathItems, so the target
		// cannot be followed. Pointer identity still materializes aliases
		// whose operations were resolved onto the renamed path.
		return false
	}
	return false
}

func localWebhookName(ref string) (string, bool) {
	const prefix = "#/webhooks/"
	if !strings.HasPrefix(ref, prefix) {
		return "", false
	}
	name := unescapeJSONPointerToken(ref[len(prefix):])
	if name == "" || strings.Contains(name, "/") {
		return "", false
	}
	return name, true
}

// followPathRefChain walks #/paths/... and #/webhooks/... refs until the
// chain ends, looping, or a ref cannot be resolved. originalItems supplies
// pre-rename PathItems so a renamed target is not used. The last path item
// that has operations is returned.
func followPathRefChain(doc *openapi3.T, ref string, originalItems map[string]*openapi3.PathItem) *openapi3.PathItem {
	if doc == nil || ref == "" {
		return nil
	}
	seen := make(map[string]struct{})
	var lastWithOps *openapi3.PathItem
	curRef := ref
	for curRef != "" {
		item, key, ok := lookupPathItemByRef(doc, curRef, originalItems)
		if !ok {
			break
		}
		if _, loop := seen[key]; loop {
			break
		}
		seen[key] = struct{}{}
		if pathItemHasOperations(item) {
			lastWithOps = item
		}
		curRef = item.Ref
	}
	return lastWithOps
}

func lookupPathItemByRef(doc *openapi3.T, ref string, originalItems map[string]*openapi3.PathItem) (*openapi3.PathItem, string, bool) {
	if path, ok := localPathFromPointer(ref); ok {
		key := "path\x00" + path
		item := originalItems[path]
		if item == nil && doc.Paths != nil {
			item = doc.Paths.Value(path)
		}
		if item == nil {
			return nil, key, false
		}
		return item, key, true
	}
	if name, ok := localWebhookName(ref); ok {
		key := "webhook\x00" + name
		item := doc.Webhooks[name]
		if item == nil {
			return nil, key, false
		}
		return item, key, true
	}
	return nil, "", false
}

// lookupPathItemRef resolves one PathItem $ref hop for ownership and
// alias rebind: #/paths/{key} (pathRemaps rewrite dropped keys),
// #/webhooks/{name}, #/components/callbacks/{name}/{expr}, or a nested
// operation-callback PathItem under paths, webhooks, or
// components.callbacks. Remaining tokens after a callback expression
// continue through nested {method}/callbacks/{name}/{expr} segments; a
// PathItem is returned only when the complete pointer is consumed.
// #/components/pathItems is unresolvable (kin-openapi has no
// Components.PathItems).
func lookupPathItemRef(doc *openapi3.T, ref string, pathRemaps map[string]string) *openapi3.PathItem {
	if doc == nil || !sameDocumentRef(ref) {
		return nil
	}
	tokens, ok := jsonPointerTokens(ref)
	if !ok || len(tokens) == 0 {
		return nil
	}
	switch tokens[0] {
	case "paths":
		if doc.Paths == nil || len(tokens) < 2 {
			return nil
		}
		key := tokens[1]
		if neu, mapped := pathRemaps[key]; mapped {
			key = neu
		}
		item := doc.Paths.Value(key)
		if len(tokens) == 2 {
			return item
		}
		return pathItemAtOperationCallback(item, tokens[2:])
	case "webhooks":
		if len(tokens) < 2 {
			return nil
		}
		item := doc.Webhooks[tokens[1]]
		if len(tokens) == 2 {
			return item
		}
		return pathItemAtOperationCallback(item, tokens[2:])
	case "components":
		return pathItemAtComponents(doc.Components, tokens[1:])
	default:
		return nil
	}
}

func pathItemAtComponents(comps *openapi3.Components, tokens []string) *openapi3.PathItem {
	if comps == nil || len(tokens) < 2 {
		return nil
	}
	switch tokens[0] {
	case "pathItems":
		return nil
	case "callbacks":
		if len(tokens) < 3 {
			return nil
		}
		ref := comps.Callbacks[tokens[1]]
		if ref == nil || ref.Value == nil {
			return nil
		}
		item := ref.Value.Value(tokens[2])
		if len(tokens) == 3 {
			return item
		}
		return pathItemAtOperationCallback(item, tokens[3:])
	default:
		return nil
	}
}

// pathItemAtOperationCallback resolves tokens of the form
// {method}/callbacks/{name}/{expr} followed by zero or more nested
// operation-callback segments. A PathItem is returned only when every
// remaining token is consumed.
func pathItemAtOperationCallback(item *openapi3.PathItem, tokens []string) *openapi3.PathItem {
	if item == nil || len(tokens) < 4 || tokens[1] != "callbacks" {
		return nil
	}
	op := pathItemOperationJSON(item, tokens[0])
	if op == nil {
		return nil
	}
	ref := op.Callbacks[tokens[2]]
	if ref == nil || ref.Value == nil {
		return nil
	}
	next := ref.Value.Value(tokens[3])
	if len(tokens) == 4 {
		return next
	}
	return pathItemAtOperationCallback(next, tokens[4:])
}

// followLocalPathItemRefChain walks PathItem $refs until an inline
// PathItem, a cycle, an external hop, or an unresolvable pointer.
// pathRemaps apply at each #/paths hop.
func followLocalPathItemRefChain(doc *openapi3.T, ref string, pathRemaps map[string]string) *openapi3.PathItem {
	if doc == nil || ref == "" {
		return nil
	}
	seen := make(map[string]struct{})
	cur := ref
	var item *openapi3.PathItem
	for cur != "" {
		if !sameDocumentRef(cur) {
			return nil
		}
		if _, loop := seen[cur]; loop {
			return nil
		}
		seen[cur] = struct{}{}
		item = lookupPathItemRef(doc, cur, pathRemaps)
		if item == nil {
			return nil
		}
		cur = item.Ref
	}
	return item
}

// pathItemResolvedForOperations returns item if it has operations, otherwise
// the last path item in item's $ref chain that does. Used so uniqueness
// sees aliases that kin-openapi left unresolved (Get == nil).
func pathItemResolvedForOperations(doc *openapi3.T, item *openapi3.PathItem) *openapi3.PathItem {
	if pathItemHasOperations(item) {
		return item
	}
	if item == nil || item.Ref == "" {
		return nil
	}
	return followPathRefChain(doc, item.Ref, nil)
}

// collectReservedOperationIDs returns non-empty operationIds of operations
// that are not doc.Paths operations: callback operations (including nested
// callbacks and components.callbacks) and webhook operations.
//
// A callback or webhook PathItem whose Ref points into #/paths, including
// a chain through #/webhooks that ultimately targets a path
// (followPathRefChain), is an alias of that path operation, not an
// independent authored id. Its id is not reserved, so a path operation is
// not renamed merely because an alias points at it; after rename,
// retargetPathAliasOperations makes the alias follow the path's final id
// (serialized form keeps the $ref).
//
// Inline callback/webhook operations reserve their ids even when the
// *Operation pointer is also a path operation. Pointer identity alone is
// not enough to treat a location as an alias: an inline callback that
// happens to share a pointer still has its own serialized operationId.
func collectReservedOperationIDs(doc *openapi3.T) map[string]struct{} {
	used := make(map[string]struct{})
	if doc == nil {
		return used
	}
	seenOp := make(map[*openapi3.Operation]struct{})
	seenCB := make(map[*openapi3.Callback]struct{})
	seenItem := make(map[*openapi3.PathItem]struct{})

	var walkOp func(op *openapi3.Operation, reserve bool)
	var walkItem func(*openapi3.PathItem)
	var walkCB func(*openapi3.Callback)
	walkOp = func(op *openapi3.Operation, reserve bool) {
		if op == nil {
			return
		}
		if reserve && op.OperationID != "" {
			used[op.OperationID] = struct{}{}
		}
		if _, ok := seenOp[op]; ok {
			return
		}
		seenOp[op] = struct{}{}
		for _, ref := range op.Callbacks {
			if ref != nil {
				walkCB(ref.Value)
			}
		}
	}
	walkItem = func(item *openapi3.PathItem) {
		if item == nil {
			return
		}
		if _, ok := seenItem[item]; ok {
			return
		}
		seenItem[item] = struct{}{}
		reserve := !pathItemAliasesDocumentPath(doc, item)
		for _, op := range item.Operations() {
			walkOp(op, reserve)
		}
	}
	walkCB = func(cb *openapi3.Callback) {
		if cb == nil {
			return
		}
		if _, ok := seenCB[cb]; ok {
			return
		}
		seenCB[cb] = struct{}{}
		for _, k := range cb.Keys() {
			walkItem(cb.Value(k))
		}
	}

	if doc.Paths != nil {
		for _, path := range doc.Paths.Keys() {
			item := doc.Paths.Value(path)
			if item == nil {
				continue
			}
			for _, op := range item.Operations() {
				walkOp(op, false)
			}
		}
	}
	if doc.Components != nil {
		for _, ref := range doc.Components.Callbacks {
			if ref != nil {
				walkCB(ref.Value)
			}
		}
	}
	for _, item := range doc.Webhooks {
		walkItem(item)
	}
	return used
}

// pathItemAliasesDocumentPath reports whether item is a $ref alias of a
// document path, including chains through #/paths/... and #/webhooks/...
// (followPathRefChain). A callback or webhook alias that ultimately
// targets a path is not independently authored, so its id is not reserved;
// after rename, retargetPathAliasOperations makes the alias follow the
// path's final operations (serialized form keeps the $ref).
func pathItemAliasesDocumentPath(doc *openapi3.T, item *openapi3.PathItem) bool {
	_, ok := firstPathKeyInRefChain(doc, item)
	return ok
}

// firstPathKeyInRefChain returns the first #/paths/... key reached by
// walking item's $ref through #/paths and #/webhooks. Cycles and
// unresolvable refs stop the walk; ok is false when no document path is
// reached.
func firstPathKeyInRefChain(doc *openapi3.T, item *openapi3.PathItem) (string, bool) {
	if item == nil || item.Ref == "" {
		return "", false
	}
	return pathKeyFromRefChain(doc, item.Ref)
}

func pathKeyFromRefChain(doc *openapi3.T, ref string) (string, bool) {
	if doc == nil || ref == "" {
		return "", false
	}
	seen := make(map[string]struct{})
	cur := ref
	for cur != "" {
		if path, ok := localPathFromPointer(cur); ok {
			return path, true
		}
		item, key, ok := lookupPathItemByRef(doc, cur, nil)
		if !ok {
			return "", false
		}
		if _, loop := seen[key]; loop {
			return "", false
		}
		seen[key] = struct{}{}
		if item == nil {
			return "", false
		}
		cur = item.Ref
	}
	return "", false
}

// retargetPathAliasOperations copy-on-write updates callback and webhook
// PathItems whose $ref points at a document path (directly or through a
// #/webhooks chain) so in-memory operations follow that path's final ids,
// including nested callbacks on targets whose own operation ids did not
// change. Aliases are rebound to the target's operations after that target
// has itself been retargeted, so an outer alias does not keep a
// pre-retarget snapshot. Ref is kept: kin-openapi marshals a PathItem with
// non-empty Ref as only {"$ref": ...}, so the serialized form continues to
// alias the path.
//
// When an alias closes a cycle, the target is still walking nested
// callbacks. Rebinding is deferred until that target is finalized so the
// alias does not snapshot in-progress operations. Placeholder copies are
// filled in place; serialized $ref values are unchanged.
//
// Aliases that copy operations from a pending placeholder (or from an
// alias of one) are recorded as waiters and finalized transitively once
// the placeholder is populated. An alias whose own operations are empty
// still receives the target's final operations when that target is a
// materialized doc.Paths item.
func retargetPathAliasOperations(doc *openapi3.T, renamedPaths map[string]*openapi3.PathItem) {
	if doc == nil || len(renamedPaths) == 0 {
		return
	}
	seenItem := make(map[*openapi3.PathItem]*openapi3.PathItem)
	seenOp := make(map[*openapi3.Operation]*openapi3.Operation)
	seenCB := make(map[*openapi3.Callback]*openapi3.Callback)
	inProgress := make(map[*openapi3.PathItem]struct{})
	pending := make(map[*openapi3.PathItem][]*openapi3.PathItem)
	pendingSet := make(map[*openapi3.PathItem]struct{})

	var fixItem func(*openapi3.PathItem) (*openapi3.PathItem, bool)
	var fixOp func(*openapi3.Operation) (*openapi3.Operation, bool)
	var fixCB func(*openapi3.Callback) (*openapi3.Callback, bool)

	fixOp = func(op *openapi3.Operation) (*openapi3.Operation, bool) {
		if op == nil {
			return nil, false
		}
		if next, ok := seenOp[op]; ok {
			return next, next != op
		}
		placeholder := *op
		seenOp[op] = &placeholder
		seenOp[&placeholder] = &placeholder
		if len(op.Callbacks) == 0 {
			seenOp[op] = op
			return op, false
		}
		changed := false
		var newMap openapi3.Callbacks
		for name, ref := range op.Callbacks {
			if ref == nil || ref.Value == nil {
				continue
			}
			cb, cbChanged := fixCB(ref.Value)
			if !cbChanged {
				continue
			}
			if newMap == nil {
				newMap = maps.Clone(op.Callbacks)
			}
			cp := *ref
			cp.Value = cb
			newMap[name] = &cp
			changed = true
		}
		if !changed {
			seenOp[op] = op
			return op, false
		}
		placeholder.Callbacks = newMap
		return &placeholder, true
	}

	rememberItem := func(orig, next *openapi3.PathItem) {
		seenItem[orig] = next
		if next != orig && next != nil {
			seenItem[next] = next
		}
	}

	bindAliasOps := func(alias, target *openapi3.PathItem) {
		if alias == nil || target == nil {
			return
		}
		for method, op := range target.Operations() {
			alias.SetOperation(method, op)
		}
	}

	var bindPending func(key, finalized *openapi3.PathItem)
	bindPending = func(key, finalized *openapi3.PathItem) {
		waiters := pending[key]
		delete(pending, key)
		delete(pendingSet, key)
		if len(waiters) == 0 {
			return
		}
		for _, alias := range waiters {
			bindAliasOps(alias, finalized)
			delete(pendingSet, alias)
			bindPending(alias, finalized)
		}
	}

	waitFor := func(key, alias *openapi3.PathItem) {
		if key == nil || alias == nil {
			return
		}
		pending[key] = append(pending[key], alias)
		pendingSet[alias] = struct{}{}
	}

	finishItem := func(orig, next *openapi3.PathItem, changed bool) (*openapi3.PathItem, bool) {
		delete(inProgress, orig)
		if next == nil {
			next = orig
		}
		rememberItem(orig, next)
		bindPending(orig, next)
		if next != orig {
			bindPending(next, next)
		}
		return next, changed
	}

	fixItem = func(item *openapi3.PathItem) (*openapi3.PathItem, bool) {
		if item == nil {
			return nil, false
		}
		if next, ok := seenItem[item]; ok {
			return next, next != item
		}
		placeholder := copyPathItemKeepingRef(item)
		seenItem[item] = placeholder
		seenItem[placeholder] = placeholder
		inProgress[item] = struct{}{}
		if path, ok := firstPathKeyInRefChain(doc, item); ok {
			target := doc.Paths.Value(path)
			if target == nil {
				return finishItem(item, item, false)
			}
			fixedTarget, targetChanged := fixItem(target)
			if _, cycling := inProgress[target]; cycling {
				waitFor(target, placeholder)
				return finishItem(item, placeholder, true)
			}
			if targetChanged && doc.Paths != nil {
				doc.Paths.Set(path, fixedTarget)
			}
			changed := targetChanged
			if _, wait := pendingSet[fixedTarget]; wait {
				waitFor(fixedTarget, placeholder)
				changed = true
			}
			for method, op := range fixedTarget.Operations() {
				if item.GetOperation(method) != op {
					changed = true
				}
				placeholder.SetOperation(method, op)
			}
			if !pathItemHasOperations(item) && pathItemHasOperations(fixedTarget) {
				changed = true
			}
			if !changed {
				return finishItem(item, item, false)
			}
			return finishItem(item, placeholder, true)
		}
		changed := false
		for method, op := range item.Operations() {
			nop, oc := fixOp(op)
			if !oc {
				continue
			}
			placeholder.SetOperation(method, nop)
			changed = true
		}
		if !changed {
			return finishItem(item, item, false)
		}
		return finishItem(item, placeholder, true)
	}

	fixCB = func(cb *openapi3.Callback) (*openapi3.Callback, bool) {
		if cb == nil {
			return nil, false
		}
		if next, ok := seenCB[cb]; ok {
			return next, next != cb
		}
		placeholder := cloneCallbackShallow(cb)
		seenCB[cb] = placeholder
		seenCB[placeholder] = placeholder
		changed := false
		for _, k := range cb.Keys() {
			next, itemChanged := fixItem(cb.Value(k))
			if !itemChanged {
				continue
			}
			placeholder.Set(k, next)
			changed = true
		}
		if !changed {
			seenCB[cb] = cb
			return cb, false
		}
		return placeholder, true
	}

	if doc.Paths != nil {
		keys := append([]string(nil), doc.Paths.Keys()...)
		sort.Strings(keys)
		for _, path := range keys {
			item := doc.Paths.Value(path)
			next, changed := fixItem(item)
			if changed {
				doc.Paths.Set(path, next)
			}
		}
	}
	if doc.Components != nil && len(doc.Components.Callbacks) > 0 {
		names := make([]string, 0, len(doc.Components.Callbacks))
		for name := range doc.Components.Callbacks {
			names = append(names, name)
		}
		sort.Strings(names)
		changed := false
		out := maps.Clone(doc.Components.Callbacks)
		for _, name := range names {
			ref := out[name]
			if ref == nil || ref.Value == nil {
				continue
			}
			cb, cbChanged := fixCB(ref.Value)
			if !cbChanged {
				continue
			}
			cp := *ref
			cp.Value = cb
			out[name] = &cp
			changed = true
		}
		if changed {
			comps := *doc.Components
			comps.Callbacks = out
			doc.Components = &comps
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
		next, itemChanged := fixItem(item)
		if itemChanged {
			changed = true
		}
		out[name] = next
	}
	if changed {
		doc.Webhooks = out
	}
}

// copyPathItemKeepingRef is copyPathItemForOperationRename without clearing
// Ref, used so callback/webhook path aliases keep their $ref on marshal.
func copyPathItemKeepingRef(orig *openapi3.PathItem) *openapi3.PathItem {
	cp := *orig
	if orig.AdditionalOperations != nil {
		cp.AdditionalOperations = maps.Clone(orig.AdditionalOperations)
	}
	return &cp
}

func cloneCallbackShallow(cb *openapi3.Callback) *openapi3.Callback {
	out := openapi3.NewCallbackWithCapacity(cb.Len())
	out.Extensions = cb.Extensions
	out.Origin = cb.Origin
	for _, k := range cb.Keys() {
		out.Set(k, cb.Value(k))
	}
	return out
}

// staleLinkOperationIDMap maps a path operation's pre-assignment id to its
// final id when that old id is unambiguous and no longer used by any
// authored operation in doc. assigned still holds the original Operation
// pointers (old ids); doc must already have the final assignment.
func staleLinkOperationIDMap(assigned []assignedOperationID, doc *openapi3.T) map[string]string {
	if len(assigned) == 0 {
		return nil
	}
	nextByOld := make(map[string]string, len(assigned))
	ambiguous := make(map[string]struct{})
	for _, ar := range assigned {
		if ar.po.op == nil {
			continue
		}
		old := ar.po.op.OperationID
		if old == "" || old == ar.next {
			continue
		}
		if _, amb := ambiguous[old]; amb {
			continue
		}
		if prev, ok := nextByOld[old]; ok && prev != ar.next {
			delete(nextByOld, old)
			ambiguous[old] = struct{}{}
			continue
		}
		nextByOld[old] = ar.next
	}
	if len(nextByOld) == 0 {
		return nil
	}
	live := collectLiveOperationIDs(doc)
	out := make(map[string]string)
	for old, next := range nextByOld {
		if next == "" {
			continue
		}
		if _, still := live[old]; still {
			continue
		}
		out[old] = next
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// collectLiveOperationIDs returns non-empty operationIds that still name an
// operation in doc: path operations plus reserved callback and webhook ids.
func collectLiveOperationIDs(doc *openapi3.T) map[string]struct{} {
	live := collectReservedOperationIDs(doc)
	for _, po := range collectPathOperations(doc) {
		if po.op != nil && po.op.OperationID != "" {
			live[po.op.OperationID] = struct{}{}
		}
	}
	return live
}

// rewriteStaleLinkOperationIDs copy-on-write updates Link.OperationID when
// mapping has an old->new rewrite. Link objects, Responses, Operations, and
// PathItems from the caller are not mutated. Link.OperationRef is left as
// authored. mapping is not mutated.
//
// Cycle re-entry through a shared Operation, PathItem, Callback, Response,
// or Link returns a placeholder that is filled in place once the rewrite
// finishes, so a callback alias that points back at the object under
// rewrite observes the final link ids. External $ref sites (Ref non-empty
// and not starting with #) are left untouched so in-memory Values agree
// with the serialized reference. A PathItem whose $ref chain is
// externally owned — a non-same-document hop, a cycle, or an
// unresolvable local pointer, including aliases that reach an external
// PathItem through #/paths, #/webhooks, or components.callbacks — is
// skipped entirely, including resolved operations. Local aliases of
// local PathItems still follow the rewrite. Local $refs — both
// #/components/{section}/... names and same-document pointers that
// resolve to an inline link, response, or callback — are rewritten
// through Value so a ref site exposes the same final object as the
// inline target (via the rewritten-object caches). Chains that reach an
// external $ref, a cycle, or an unresolvable pointer are externally
// owned and are not rewritten through. pathRemaps lets ownership resolve
// pointers through dropped path keys (link-ID rewrite runs before path
// retarget); stored $ref strings are left unchanged here. Rebuilt
// Responses keep Extensions and Origin.
func rewriteStaleLinkOperationIDs(doc *openapi3.T, mapping, pathRemaps map[string]string, linkCopies map[*openapi3.Link]*openapi3.Link) {
	if doc == nil || len(mapping) == 0 {
		return
	}
	w := &linkIDRewriter{
		doc:        doc,
		mapping:    mapping,
		pathRemaps: pathRemaps,
		linkCopies: linkCopies,
		seenOp:     make(map[*openapi3.Operation]*openapi3.Operation),
		seenItem:   make(map[*openapi3.PathItem]*openapi3.PathItem),
		seenCB:     make(map[*openapi3.Callback]*openapi3.Callback),
		seenResp:   make(map[*openapi3.Response]*openapi3.Response),
		seenLink:   make(map[*openapi3.Link]*openapi3.Link),
	}
	if doc.Components != nil {
		links, linksChanged := w.linkMap(doc.Components.Links)
		resps, respsChanged := w.responseBodyMap(doc.Components.Responses)
		cbs, cbsChanged := w.callbackMap(doc.Components.Callbacks)
		if linksChanged || respsChanged || cbsChanged {
			comps := *doc.Components
			comps.Links = links
			comps.Responses = resps
			comps.Callbacks = cbs
			doc.Components = &comps
		}
	}
	if doc.Paths != nil {
		keys := append([]string(nil), doc.Paths.Keys()...)
		sort.Strings(keys)
		for _, path := range keys {
			item := doc.Paths.Value(path)
			next, changed := w.pathItem(item)
			if changed {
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
		next, itemChanged := w.pathItem(item)
		if itemChanged {
			changed = true
		}
		out[name] = next
	}
	if changed {
		doc.Webhooks = out
	}
}

type linkIDRewriter struct {
	doc        *openapi3.T
	mapping    map[string]string
	pathRemaps map[string]string
	linkCopies map[*openapi3.Link]*openapi3.Link
	seenOp     map[*openapi3.Operation]*openapi3.Operation
	seenItem   map[*openapi3.PathItem]*openapi3.PathItem
	seenCB     map[*openapi3.Callback]*openapi3.Callback
	seenResp   map[*openapi3.Response]*openapi3.Response
	seenLink   map[*openapi3.Link]*openapi3.Link
}

func (w *linkIDRewriter) pathItem(item *openapi3.PathItem) (*openapi3.PathItem, bool) {
	if item == nil {
		return nil, false
	}
	if next, ok := w.seenItem[item]; ok {
		return next, next != item
	}
	if externallyOwnedComponentRef(w.doc, item.Ref, "pathItems", w.pathRemaps) {
		return item, false
	}
	placeholder := copyPathItemKeepingRef(item)
	w.seenItem[item] = placeholder
	w.seenItem[placeholder] = placeholder
	changed := false
	for method, op := range item.Operations() {
		nop, oc := w.operation(op)
		if !oc {
			continue
		}
		placeholder.SetOperation(method, nop)
		changed = true
	}
	if !changed {
		w.seenItem[item] = item
		return item, false
	}
	return placeholder, true
}

func (w *linkIDRewriter) operation(op *openapi3.Operation) (*openapi3.Operation, bool) {
	if op == nil {
		return nil, false
	}
	if next, ok := w.seenOp[op]; ok {
		return next, next != op
	}
	placeholder := *op
	w.seenOp[op] = &placeholder
	w.seenOp[&placeholder] = &placeholder
	cbs, cbsChanged := w.callbackMap(op.Callbacks)
	resps, respsChanged := w.responses(op.Responses)
	if !cbsChanged && !respsChanged {
		w.seenOp[op] = op
		return op, false
	}
	if cbsChanged {
		placeholder.Callbacks = cbs
	}
	if respsChanged {
		placeholder.Responses = resps
	}
	return &placeholder, true
}

func (w *linkIDRewriter) callbackMap(cbs openapi3.Callbacks) (openapi3.Callbacks, bool) {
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
		nr, refChanged := w.callbackRef(ref)
		if !refChanged {
			continue
		}
		if out == nil {
			out = maps.Clone(cbs)
		}
		out[name] = nr
		changed = true
	}
	if !changed {
		return cbs, false
	}
	return out, true
}

func (w *linkIDRewriter) callbackRef(ref *openapi3.CallbackRef) (*openapi3.CallbackRef, bool) {
	if ref == nil || ref.Value == nil {
		return ref, false
	}
	if externallyOwnedComponentRef(w.doc, ref.Ref, "callbacks", w.pathRemaps) {
		return ref, false
	}
	cb, changed := w.callback(ref.Value)
	if !changed {
		return ref, false
	}
	cp := *ref
	cp.Value = cb
	return &cp, true
}

func (w *linkIDRewriter) callback(cb *openapi3.Callback) (*openapi3.Callback, bool) {
	if cb == nil {
		return nil, false
	}
	if next, ok := w.seenCB[cb]; ok {
		return next, next != cb
	}
	placeholder := cloneCallbackShallow(cb)
	w.seenCB[cb] = placeholder
	w.seenCB[placeholder] = placeholder
	changed := false
	for _, k := range cb.Keys() {
		next, itemChanged := w.pathItem(cb.Value(k))
		if !itemChanged {
			continue
		}
		placeholder.Set(k, next)
		changed = true
	}
	if !changed {
		w.seenCB[cb] = cb
		return cb, false
	}
	return placeholder, true
}

func (w *linkIDRewriter) responses(resps *openapi3.Responses) (*openapi3.Responses, bool) {
	if resps == nil || resps.Len() == 0 {
		return resps, false
	}
	type pair struct {
		status string
		ref    *openapi3.ResponseRef
	}
	pairs := make([]pair, 0, resps.Len())
	changed := false
	for status, ref := range resps.Map() {
		nr, refChanged := w.responseRef(ref)
		if refChanged {
			changed = true
		}
		pairs = append(pairs, pair{status, nr})
	}
	if !changed {
		return resps, false
	}
	out := openapi3.NewResponsesWithCapacity(len(pairs))
	out.Extensions = resps.Extensions
	out.Origin = resps.Origin
	for _, p := range pairs {
		out.Set(p.status, p.ref)
	}
	return out, true
}

func (w *linkIDRewriter) responseBodyMap(resps openapi3.ResponseBodies) (openapi3.ResponseBodies, bool) {
	if len(resps) == 0 {
		return resps, false
	}
	changed := false
	out := make(openapi3.ResponseBodies, len(resps))
	names := make([]string, 0, len(resps))
	for name := range resps {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		nr, refChanged := w.responseRef(resps[name])
		out[name] = nr
		if refChanged {
			changed = true
		}
	}
	if !changed {
		return resps, false
	}
	return out, true
}

func (w *linkIDRewriter) responseRef(ref *openapi3.ResponseRef) (*openapi3.ResponseRef, bool) {
	if ref == nil || ref.Value == nil {
		return ref, false
	}
	if externallyOwnedComponentRef(w.doc, ref.Ref, "responses", w.pathRemaps) {
		return ref, false
	}
	resp, changed := w.response(ref.Value)
	if !changed {
		return ref, false
	}
	cp := *ref
	cp.Value = resp
	return &cp, true
}

func (w *linkIDRewriter) response(resp *openapi3.Response) (*openapi3.Response, bool) {
	if resp == nil {
		return nil, false
	}
	if next, ok := w.seenResp[resp]; ok {
		return next, next != resp
	}
	placeholder := *resp
	w.seenResp[resp] = &placeholder
	w.seenResp[&placeholder] = &placeholder
	links, changed := w.linkMap(resp.Links)
	if !changed {
		w.seenResp[resp] = resp
		return resp, false
	}
	placeholder.Links = links
	return &placeholder, true
}

func (w *linkIDRewriter) linkMap(links openapi3.Links) (openapi3.Links, bool) {
	if len(links) == 0 {
		return links, false
	}
	changed := false
	out := make(openapi3.Links, len(links))
	names := make([]string, 0, len(links))
	for name := range links {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		nr, refChanged := w.linkRef(links[name])
		out[name] = nr
		if refChanged {
			changed = true
		}
	}
	if !changed {
		return links, false
	}
	return out, true
}

func (w *linkIDRewriter) linkRef(ref *openapi3.LinkRef) (*openapi3.LinkRef, bool) {
	if ref == nil || ref.Value == nil {
		return ref, false
	}
	if externallyOwnedComponentRef(w.doc, ref.Ref, "links", w.pathRemaps) {
		return ref, false
	}
	next, changed := w.link(ref.Value)
	if !changed {
		return ref, false
	}
	cp := *ref
	cp.Value = next
	return &cp, true
}

func (w *linkIDRewriter) link(l *openapi3.Link) (*openapi3.Link, bool) {
	if l == nil {
		return nil, false
	}
	if next, ok := w.seenLink[l]; ok {
		return next, next != l
	}
	placeholder := *l
	w.seenLink[l] = &placeholder
	w.seenLink[&placeholder] = &placeholder
	nextID, ok := w.mapping[l.OperationID]
	if !ok {
		w.seenLink[l] = l
		return l, false
	}
	placeholder.OperationID = nextID
	if w.linkCopies != nil {
		w.linkCopies[l] = &placeholder
	}
	return &placeholder, true
}

// externallyOwnedComponentRef reports whether ref is not a locally owned
// definition. An empty ref (inline) is local. A non-same-document $ref is
// external. A same-document $ref is external when following hops — through
// #/components/{section}/... names, or same-document pointers that resolve
// to a link, response, or callback — reaches a non-same-document $ref, a
// cycle, or a pointer that cannot be resolved in doc. A same-document
// pointer outside components that resolves to an inline object of the
// requested section is local.
//
// pathRemaps, when set, rewrites dropped path keys at every hop so a
// pointer through #/paths/~1u~1{uid}/... still resolves after that key
// has been canonicalized to /u/{id}. URI fragments are percent-decoded
// before component lookup (RFC 6901 §6). Walking through a response,
// callback, or PathItem follows that object's full $ref chain, not only
// the first hop. PathItem chains walk #/paths, #/webhooks, and
// components.callbacks (components.pathItems is unresolvable in
// kin-openapi).
func externallyOwnedComponentRef(doc *openapi3.T, ref, section string, pathRemaps map[string]string) bool {
	if ref == "" {
		return false
	}
	if !sameDocumentRef(ref) {
		return true
	}
	o := &refOwnership{
		doc:        doc,
		pathRemaps: pathRemaps,
		active:     make(map[string]struct{}),
	}
	return o.externallyOwned(ref, section)
}

type refOwnership struct {
	doc        *openapi3.T
	pathRemaps map[string]string
	// active is the $ref chain currently under inspection. Nested
	// ownership checks share it so a real cycle is rejected, then pop
	// their own hops on return so a completed nested check is not
	// mistaken for a later cycle. Results are not memoized: a hop can
	// be local in one section or path and cyclic in another.
	active   map[string]struct{}
	walkResp map[*openapi3.ResponseRef]struct{}
}

func (o *refOwnership) externallyOwned(ref, section string) bool {
	cur := ref
	var added []string
	defer func() {
		for _, r := range added {
			delete(o.active, r)
		}
	}()
	for cur != "" {
		if !sameDocumentRef(cur) {
			return true
		}
		if _, loop := o.active[cur]; loop {
			return true
		}
		o.active[cur] = struct{}{}
		added = append(added, cur)
		next, ok := o.nextComponentRef(cur, section)
		if !ok {
			return true
		}
		cur = next
	}
	return false
}

func (o *refOwnership) nextComponentRef(ref, section string) (string, bool) {
	if name, ok := localComponentName(ref, section); ok {
		if o.doc == nil || o.doc.Components == nil {
			return "", false
		}
		switch section {
		case "links":
			if r := o.doc.Components.Links[name]; r != nil {
				return r.Ref, true
			}
		case "responses":
			if r := o.doc.Components.Responses[name]; r != nil {
				return r.Ref, true
			}
		case "callbacks":
			if r := o.doc.Components.Callbacks[name]; r != nil {
				return r.Ref, true
			}
		}
		return "", false
	}
	return o.localPointerComponentRef(ref, section)
}

// localPointerComponentRef resolves a same-document JSON Pointer that is
// not a bare #/components/{section}/{name} to the $ref of the link,
// response, or callback at that location. An inline target returns
// ("", true). Walking through a non-same-document $ref fails so chains
// that reach external documents stay excluded.
func (o *refOwnership) localPointerComponentRef(ref, section string) (string, bool) {
	if o.doc == nil {
		return "", false
	}
	tokens, ok := jsonPointerTokens(ref)
	if !ok || len(tokens) == 0 {
		return "", false
	}
	switch tokens[0] {
	case "paths":
		if o.doc.Paths == nil || len(tokens) < 2 {
			return "", false
		}
		key := tokens[1]
		if neu, ok := o.pathRemaps[key]; ok {
			key = neu
		}
		return o.walkPathItemComponentRef(o.doc.Paths.Value(key), tokens[2:], section)
	case "webhooks":
		if len(tokens) < 2 {
			return "", false
		}
		return o.walkPathItemComponentRef(o.doc.Webhooks[tokens[1]], tokens[2:], section)
	case "components":
		return o.walkComponentsPointerRef(o.doc.Components, tokens[1:], section)
	default:
		return "", false
	}
}

func (o *refOwnership) walkComponentsPointerRef(comps *openapi3.Components, tokens []string, section string) (string, bool) {
	if comps == nil || len(tokens) < 2 {
		return "", false
	}
	name := tokens[1]
	rest := tokens[2:]
	switch tokens[0] {
	case "links":
		return o.walkLinkRef(comps.Links[name], rest, section)
	case "responses":
		return o.walkResponseRef(comps.Responses[name], rest, section)
	case "callbacks":
		return o.walkCallbackRef(comps.Callbacks[name], rest, section)
	default:
		return "", false
	}
}

func (o *refOwnership) walkPathItemComponentRef(item *openapi3.PathItem, tokens []string, section string) (string, bool) {
	if item == nil {
		return "", false
	}
	// JSON-pointer walks consume tokens at every step, so they terminate
	// even if the object graph revisits this PathItem (a callback alias
	// of the enclosing path, or the same pointer nested under itself).
	// $ref cycles are detected by o.active when following item.Ref;
	// treating a structural revisit as a cycle would reject a local
	// enclosing-path alias whose ownership check resolves the same
	// PathItem already on the pointer walk.
	if len(tokens) == 0 {
		if section != "pathItems" {
			return "", false
		}
		return item.Ref, true
	}
	if item.Ref != "" && o.externallyOwned(item.Ref, "pathItems") {
		return "", false
	}
	op := pathItemOperationJSON(item, tokens[0])
	if op == nil {
		return "", false
	}
	return o.walkOperationComponentRef(op, tokens[1:], section)
}

func pathItemOperationJSON(item *openapi3.PathItem, key string) *openapi3.Operation {
	if item == nil {
		return nil
	}
	switch key {
	case "get":
		return item.Get
	case "put":
		return item.Put
	case "post":
		return item.Post
	case "delete":
		return item.Delete
	case "options":
		return item.Options
	case "head":
		return item.Head
	case "patch":
		return item.Patch
	case "trace":
		return item.Trace
	case "connect":
		return item.Connect
	case "query":
		return item.Query
	default:
		return item.AdditionalOperations[key]
	}
}

func (o *refOwnership) walkOperationComponentRef(op *openapi3.Operation, tokens []string, section string) (string, bool) {
	if op == nil || len(tokens) == 0 {
		return "", false
	}
	switch tokens[0] {
	case "responses":
		if op.Responses == nil || len(tokens) < 2 {
			return "", false
		}
		return o.walkResponseRef(op.Responses.Value(tokens[1]), tokens[2:], section)
	case "callbacks":
		if len(tokens) < 2 {
			return "", false
		}
		return o.walkCallbackRef(op.Callbacks[tokens[1]], tokens[2:], section)
	default:
		return "", false
	}
}

func (o *refOwnership) walkResponseRef(ref *openapi3.ResponseRef, tokens []string, section string) (string, bool) {
	if ref == nil {
		return "", false
	}
	if len(tokens) == 0 {
		if section != "responses" {
			return "", false
		}
		return ref.Ref, true
	}
	if o.walkResp == nil {
		o.walkResp = make(map[*openapi3.ResponseRef]struct{})
	}
	if _, loop := o.walkResp[ref]; loop {
		return "", false
	}
	o.walkResp[ref] = struct{}{}
	defer delete(o.walkResp, ref)
	if ref.Ref != "" && o.externallyOwned(ref.Ref, "responses") {
		return "", false
	}
	if ref.Value == nil || tokens[0] != "links" || len(tokens) < 2 {
		return "", false
	}
	return o.walkLinkRef(ref.Value.Links[tokens[1]], tokens[2:], section)
}

func (o *refOwnership) walkCallbackRef(ref *openapi3.CallbackRef, tokens []string, section string) (string, bool) {
	if ref == nil {
		return "", false
	}
	if len(tokens) == 0 {
		if section != "callbacks" {
			return "", false
		}
		return ref.Ref, true
	}
	if ref.Ref != "" && o.externallyOwned(ref.Ref, "callbacks") {
		return "", false
	}
	if ref.Value == nil {
		return "", false
	}
	return o.walkPathItemComponentRef(ref.Value.Value(tokens[0]), tokens[1:], section)
}

func (o *refOwnership) walkLinkRef(ref *openapi3.LinkRef, tokens []string, section string) (string, bool) {
	if ref == nil || len(tokens) != 0 || section != "links" {
		return "", false
	}
	return ref.Ref, true
}

// uniqueDocument returns doc with unique non-empty operationIds. If no
// rename is required, doc is returned as-is. Otherwise a clone is
// unique-ified so the caller's Paths, PathItems, and Operations stay
// unchanged (MergePreserving shortcuts share the input document).
func uniqueDocument(doc *openapi3.T) *openapi3.T {
	if doc == nil || !operationIDsNeedRename(doc) {
		return doc
	}
	out := cloneOpenAPIDoc(doc)
	ensureUniqueOperationIDs(out)
	return out
}

func operationIDsNeedRename(doc *openapi3.T) bool {
	if doc == nil || doc.Paths == nil {
		return false
	}
	used := collectReservedOperationIDs(doc)
	for _, po := range collectPathOperations(doc) {
		if po.op == nil || po.op.OperationID == "" {
			continue
		}
		if _, taken := used[po.op.OperationID]; taken {
			return true
		}
		used[po.op.OperationID] = struct{}{}
	}
	return false
}

type pathOperation struct {
	path   string
	method string
	op     *openapi3.Operation
}

func collectPathOperations(doc *openapi3.T) []pathOperation {
	if doc == nil || doc.Paths == nil {
		return nil
	}
	keys := append([]string(nil), doc.Paths.Keys()...)
	sort.Strings(keys)
	var out []pathOperation
	for _, path := range keys {
		item := doc.Paths.Value(path)
		if item == nil {
			continue
		}
		opsItem := pathItemResolvedForOperations(doc, item)
		if opsItem == nil {
			continue
		}
		ops := opsItem.Operations()
		if len(ops) == 0 {
			continue
		}
		methods := make([]string, 0, len(ops))
		for method, op := range ops {
			if op == nil {
				continue
			}
			methods = append(methods, method)
		}
		sort.Slice(methods, func(i, j int) bool {
			oi, oj := openAPIMethodOrder(methods[i]), openAPIMethodOrder(methods[j])
			if oi != oj {
				return oi < oj
			}
			return methods[i] < methods[j]
		})
		for _, method := range methods {
			out = append(out, pathOperation{path: path, method: method, op: ops[method]})
		}
	}
	return out
}

func nextUniqueOperationID(path, id string, used map[string]struct{}) string {
	if n := trailingSlashCount(path); n > 0 {
		candidate := id + strings.Repeat("Slash", n)
		if _, taken := used[candidate]; !taken {
			return candidate
		}
	}
	return nextNumericOperationID(id, used)
}

// nextMergedGeneratedOperationID chooses a rename for a generated operation
// in MergePreserving whose current id collided with a base-authored id.
//
// If the current id is a uniqueness suffix of the method+path natural id
// (Slash and/or numeric), the natural id is used when it is free. That
// restores GET /a/ to getA when generated /a was overridden to fetchA and
// getASlash is reserved by base. A generated trailing-slash operation whose
// current id already is its natural id (GET /a/slash/ → getASlash) is not
// stripped. If natural is owned or already assigned, numeric suffixes of
// the current id are tried (getASlash2, …) so the result is not
// getASlashSlash.
//
// Other generated collisions, all base-authored duplicates, and
// generated operations whose id came from route.Name keep
// nextUniqueOperationID (Slash then numeric). Non-colliding generated
// trailing-slash operations reclaim a free natural id in
// assignUniqueOperationIDs when prefer is set, except explicit named
// routes.
func nextMergedGeneratedOperationID(path, method, id string, used map[string]struct{}) string {
	natural := generatedNaturalOperationID(method, path)
	if isGeneratedUniquenessSuffix(id, natural, path) {
		if _, taken := used[natural]; !taken {
			return natural
		}
		return nextNumericOperationID(id, used)
	}
	return nextUniqueOperationID(path, id, used)
}

func nextNumericOperationID(id string, used map[string]struct{}) string {
	for n := 2; ; n++ {
		candidate := id + strconv.Itoa(n)
		if _, taken := used[candidate]; !taken {
			return candidate
		}
	}
}

// generatedNaturalOperationID is the id generation would assign from
// method+path before the uniqueness pass. Name is omitted so reclaim
// restores method+path naturals. Explicit route.Name provenance is tracked
// separately (explicitNamedRouteIDs); a named id that happens to look like
// a uniqueness suffix is not reclaimed.
func generatedNaturalOperationID(method, path string) string {
	return operationID(extract.Route{Method: method, Path: path})
}

// isGeneratedUniquenessSuffix reports whether id is the uniqueness-pass
// assignment for a generated trailing-slash operation whose natural
// method+path id is natural: natural+"Slash"*n, natural+"2", …, or
// natural+"Slash"*n+"2", …. An id equal to natural is not a suffix, so
// GET /a/slash/ keeping getASlash is not reclaimed to getA.
func isGeneratedUniquenessSuffix(id, natural, path string) bool {
	if trailingSlashCount(path) == 0 || natural == "" || id == natural {
		return false
	}
	if !strings.HasPrefix(id, natural) {
		return false
	}
	rest := id[len(natural):]
	n := trailingSlashCount(path)
	suffix := strings.Repeat("Slash", n)
	if rest == suffix {
		return true
	}
	if strings.HasPrefix(rest, suffix) {
		rest = rest[len(suffix):]
	}
	return isNumericOperationSuffix(rest)
}

func isNumericOperationSuffix(s string) bool {
	if s == "" {
		return false
	}
	n, err := strconv.Atoi(s)
	return err == nil && n >= 2
}

// trailingSlashCount returns how many '/' bytes path ends with. The root
// path "/" is treated as having none so GET / is not renamed to getSlash.
func trailingSlashCount(path string) int {
	if path == "" || path == "/" {
		return 0
	}
	n := 0
	for i := len(path) - 1; i >= 0 && path[i] == '/'; i-- {
		n++
	}
	return n
}

// explicitNamedRouteIDs records generated path+method pairs whose
// operationId came from extract.Route.Name rather than the method+path
// allocator. Keyed by weak document pointer so generated documents can
// be collected. Provenance is not stored on Operation (JSON/YAML/TypeSpec
// must not see it) and is copied with the document, not with operation
// pointers, so cloneOpenAPIDoc, mergeOperation, convertDocument, and
// copy-on-write operation copies cannot drop it.
var (
	namedRouteMu          sync.Mutex
	explicitNamedRouteIDs = map[weak.Pointer[openapi3.T]]map[pathMethod]struct{}{}
)

func namedRouteKey(doc *openapi3.T) weak.Pointer[openapi3.T] {
	return weak.Make(doc)
}

// sweepNamedRouteIDsLocked drops entries whose document has been collected.
// Caller must hold namedRouteMu.
func sweepNamedRouteIDsLocked() {
	for wp := range explicitNamedRouteIDs {
		if wp.Value() == nil {
			delete(explicitNamedRouteIDs, wp)
		}
	}
}

func markExplicitNamedRoute(doc *openapi3.T, path, method string) {
	if doc == nil {
		return
	}
	namedRouteMu.Lock()
	defer namedRouteMu.Unlock()
	sweepNamedRouteIDsLocked()
	key := namedRouteKey(doc)
	m := explicitNamedRouteIDs[key]
	if m == nil {
		m = make(map[pathMethod]struct{})
		explicitNamedRouteIDs[key] = m
	}
	m[pathMethod{path: path, method: method}] = struct{}{}
}

func unmarkExplicitNamedRoute(doc *openapi3.T, path, method string) {
	if doc == nil {
		return
	}
	namedRouteMu.Lock()
	defer namedRouteMu.Unlock()
	sweepNamedRouteIDsLocked()
	key := namedRouteKey(doc)
	m := explicitNamedRouteIDs[key]
	if m == nil {
		return
	}
	delete(m, pathMethod{path: path, method: method})
	if len(m) == 0 {
		delete(explicitNamedRouteIDs, key)
	}
}

func isExplicitNamedRoute(doc *openapi3.T, path, method string) bool {
	if doc == nil {
		return false
	}
	namedRouteMu.Lock()
	defer namedRouteMu.Unlock()
	_, ok := explicitNamedRouteIDs[namedRouteKey(doc)][pathMethod{path: path, method: method}]
	return ok
}

func copyExplicitNamedRouteIDs(from, to *openapi3.T) {
	if from == nil || to == nil || from == to {
		return
	}
	namedRouteMu.Lock()
	defer namedRouteMu.Unlock()
	sweepNamedRouteIDsLocked()
	src := explicitNamedRouteIDs[namedRouteKey(from)]
	dst := namedRouteKey(to)
	if len(src) == 0 {
		delete(explicitNamedRouteIDs, dst)
		return
	}
	explicitNamedRouteIDs[dst] = maps.Clone(src)
}

func remapExplicitNamedRoutePath(doc *openapi3.T, oldPath, newPath string) {
	if doc == nil || oldPath == newPath {
		return
	}
	namedRouteMu.Lock()
	defer namedRouteMu.Unlock()
	sweepNamedRouteIDsLocked()
	key := namedRouteKey(doc)
	m := explicitNamedRouteIDs[key]
	if len(m) == 0 {
		return
	}
	next := make(map[pathMethod]struct{}, len(m))
	for pm := range m {
		if pm.path == oldPath {
			pm.path = newPath
		}
		next[pm] = struct{}{}
	}
	explicitNamedRouteIDs[key] = next
}
