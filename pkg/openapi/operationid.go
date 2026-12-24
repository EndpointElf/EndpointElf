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
// "Used" includes every id a higher-priority operation kept or was assigned,
// so a rename never steals an id that another operation originally held
// (for example POST /v1/acl/auth-method/slash keeping postV1AclAuthMethodSlash
// while the trailing-slash duplicate takes a numeric suffix). A second pass
// is a no-op: unique ids, including Slash suffixes, are not rewritten.
//
// Renames are copy-on-write. The Operation is shallow-copied with the new
// id, and its PathItem is shallow-copied before SetOperation, so callers
// that share PathItems or Operations (MergePreserving stores some base
// pointers into the result) do not observe the rename. The copied PathItem
// has Ref cleared: kin-openapi marshals a PathItem with non-empty Ref as
// only {"$ref": ...}, which would restore the pre-rename id on a JSON
// round trip. Resolved fields (operations, parameters, servers) are kept.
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

// assignUniqueOperationIDs is ensureUniqueOperationIDs with an optional
// preferred set. Operations in prefer claim their original ids first (in
// path/method order among themselves); remaining operations then claim in
// path/method order. All kept original ids are reserved before any rename,
// so a rename never steals an id another operation still holds. prefer is
// not mutated. Inputs referenced by doc.Paths are not mutated.
//
// When prefer is set (MergePreserving), a generated operation renamed
// because its id was kept by a preferred (base-authored) operation may
// reclaim a free natural id; see nextMergedGeneratedOperationID.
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

	used := make(map[string]struct{}, len(ops))
	var rename []pathOperation
	claim := func(list []pathOperation) {
		for _, po := range list {
			id := po.op.OperationID
			if _, taken := used[id]; taken {
				rename = append(rename, po)
				continue
			}
			used[id] = struct{}{}
		}
	}
	claim(preferred)
	baseKept := maps.Clone(used)
	claim(rest)

	copiedItems := make(map[string]*openapi3.PathItem)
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
		item := copiedItems[po.path]
		if item == nil {
			orig := doc.Paths.Value(po.path)
			if orig == nil {
				continue
			}
			item = copyPathItemForOperationRename(orig)
			copiedItems[po.path] = item
			doc.Paths.Set(po.path, item)
		}
		opCopy := *po.op
		opCopy.OperationID = next
		item.SetOperation(po.method, &opCopy)
	}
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
	used := make(map[string]struct{})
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
		ops := item.Operations()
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
// nextUniqueOperationID (Slash then numeric).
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
