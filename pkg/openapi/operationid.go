package openapi

import (
	"maps"
	"sort"
	"strconv"
	"strings"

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
// Unresolved aliases (Get == nil after a chained $ref) copy the final
// target's pre-rename fields; if the chain cannot be resolved the $ref
// is left in place. Uniqueness follows those chains so assignment is
// independent of loader resolution order.
// doc.Paths itself is updated in place; callers that share the Paths
// container must clone it first (see uniqueDocument).
//
// Link.operationId is left as authored. Generation never emits Links;
// merge copies base-authored ones. kin-openapi only checks that a link
// has operationId or operationRef, not that the id still names an
// operation, so a rename can make a link silently follow whichever
// operation kept the original id.
func ensureUniqueOperationIDs(doc *openapi3.T) {
	assignUniqueOperationIDs(doc, nil)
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
// operation whose current id is natural+"Slash"*n reclaims natural when
// that id is free, even if the current id did not collide. A generated
// operation renamed because its id was kept by a preferred (base-authored)
// operation may also reclaim a free natural id; see
// nextMergedGeneratedOperationID. Base-authored ids are never changed
// except to resolve collisions among themselves or with reserved
// callback/webhook ids.
func assignUniqueOperationIDs(doc *openapi3.T, prefer map[pathMethod]struct{}) {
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
			id := po.op.OperationID
			natural, ok := slashStrippedNaturalID(po.path, id)
			if !ok {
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
			next = nextMergedGeneratedOperationID(po.path, id, used)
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
			item = copyPathItemForOperationRename(orig)
			copiedItems[ar.po.path] = item
			doc.Paths.Set(ar.po.path, item)
		}
		opCopy := *ar.po.op
		opCopy.OperationID = ar.next
		item.SetOperation(ar.po.method, &opCopy)
	}
	materializeRetainedPathAliases(doc, copiedItems, originalItems, originalOps)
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
// callbacks and components.callbacks) and webhook operations. Path
// operation pointers are skipped so a path op does not reserve its own id
// when a callback $ref resolves to it.
func collectReservedOperationIDs(doc *openapi3.T) map[string]struct{} {
	used := make(map[string]struct{})
	if doc == nil {
		return used
	}
	pathOps := make(map[*openapi3.Operation]struct{})
	for _, po := range collectPathOperations(doc) {
		if po.op != nil {
			pathOps[po.op] = struct{}{}
		}
	}
	seenOp := make(map[*openapi3.Operation]struct{})
	seenCB := make(map[*openapi3.Callback]struct{})
	seenItem := make(map[*openapi3.PathItem]struct{})

	var walkOp func(*openapi3.Operation)
	var walkItem func(*openapi3.PathItem)
	var walkCB func(*openapi3.Callback)
	walkOp = func(op *openapi3.Operation) {
		if op == nil {
			return
		}
		if _, ok := seenOp[op]; ok {
			return
		}
		seenOp[op] = struct{}{}
		if _, isPath := pathOps[op]; !isPath && op.OperationID != "" {
			used[op.OperationID] = struct{}{}
		}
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
		for _, op := range item.Operations() {
			walkOp(op)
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
				walkOp(op)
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
// If the path has n trailing slashes (n>0) and id is natural+"Slash"*n with
// natural non-empty — the suffix the generation pass would have appended —
// the natural id is used when it is free. That restores GET /a/ to getA
// when generated /a was overridden to fetchA and getASlash is reserved by
// base. If natural is owned or already assigned, numeric suffixes of the
// current id are tried (getASlash2, …) so the result is not getASlashSlash.
//
// Other generated collisions, and all base-authored duplicates, keep
// nextUniqueOperationID (Slash then numeric). Non-colliding generated
// trailing-slash operations reclaim a free natural id in
// assignUniqueOperationIDs when prefer is set.
func nextMergedGeneratedOperationID(path, id string, used map[string]struct{}) string {
	if natural, ok := slashStrippedNaturalID(path, id); ok {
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

// slashStrippedNaturalID reports the unsuffixed id when path has n>0 trailing
// slashes and id ends with n copies of "Slash" with a non-empty remainder.
func slashStrippedNaturalID(path, id string) (string, bool) {
	n := trailingSlashCount(path)
	if n == 0 {
		return "", false
	}
	suffix := strings.Repeat("Slash", n)
	if !strings.HasSuffix(id, suffix) {
		return "", false
	}
	natural := strings.TrimSuffix(id, suffix)
	if natural == "" {
		return "", false
	}
	return natural, true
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
