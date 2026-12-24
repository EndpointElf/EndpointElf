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
// pointers into the result) do not observe the rename. doc.Paths itself
// is updated in place; callers that share the Paths container must clone
// it first (see uniqueDocument).
//
// Link.operationId is left as authored. Generation never emits Links;
// merge copies base-authored ones. kin-openapi only checks that a link
// has operationId or operationRef, not that the id still names an
// operation, so a rename can make a link silently follow whichever
// operation kept the original id.
func ensureUniqueOperationIDs(doc *openapi3.T) {
	if doc == nil || doc.Paths == nil {
		return
	}
	ops := collectPathOperations(doc)
	used := make(map[string]struct{}, len(ops))
	var rename []pathOperation
	for _, po := range ops {
		if po.op == nil {
			continue
		}
		id := po.op.OperationID
		if id == "" {
			continue
		}
		if _, taken := used[id]; taken {
			rename = append(rename, po)
			continue
		}
		used[id] = struct{}{}
	}
	copiedItems := make(map[string]*openapi3.PathItem)
	for _, po := range rename {
		next := nextUniqueOperationID(po.path, po.op.OperationID, used)
		used[next] = struct{}{}
		item := copiedItems[po.path]
		if item == nil {
			orig := doc.Paths.Value(po.path)
			if orig == nil {
				continue
			}
			cp := *orig
			if orig.AdditionalOperations != nil {
				cp.AdditionalOperations = maps.Clone(orig.AdditionalOperations)
			}
			item = &cp
			copiedItems[po.path] = item
			doc.Paths.Set(po.path, item)
		}
		opCopy := *po.op
		opCopy.OperationID = next
		item.SetOperation(po.method, &opCopy)
	}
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
	for n := 2; ; n++ {
		candidate := id + strconv.Itoa(n)
		if _, taken := used[candidate]; !taken {
			return candidate
		}
	}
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
