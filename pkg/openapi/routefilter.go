package openapi

import (
	"fmt"
	"maps"
	"regexp"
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
	if len(include) > 0 {
		ok := false
		for _, p := range include {
			if p.match(method, path) {
				ok = true
				break
			}
		}
		if !ok {
			return false
		}
	}
	for _, p := range exclude {
		if p.match(method, path) {
			return false
		}
	}
	return true
}

func filterRoutes(routes []extract.Route, include, exclude []routePattern) []extract.Route {
	if len(include) == 0 && len(exclude) == 0 {
		return routes
	}
	out := make([]extract.Route, 0, len(routes))
	for _, r := range routes {
		if routeAllowed(r.Method, r.Path, include, exclude) {
			out = append(out, r)
		}
	}
	return out
}

// filterBaseOnlyOperations drops operations that exist only in base (their
// templated path-shape + method is not in generated) when they are disallowed
// against the original base path. Refreshed operations are kept so
// MergePreserving can copy hand-edited metadata onto a rekeyed generated
// path. The caller's base is not mutated; a clone is returned when anything
// is dropped. When both pattern slices are empty, base is returned unchanged.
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
	return cloned, true
}

// filterDocumentPaths drops operations that do not match include/exclude.
// Empty PathItems are removed. Returns true when at least one operation was
// removed. When both pattern slices are empty, the document is unchanged.
func filterDocumentPaths(doc *openapi3.T, include, exclude []routePattern) bool {
	if doc == nil || doc.Paths == nil || (len(include) == 0 && len(exclude) == 0) {
		return false
	}
	return applyPathFilter(doc, func(path, method string) bool {
		return !routeAllowed(method, path, include, exclude)
	})
}

// applyPathFilter drops operations for which drop returns true. Before
// deleting a path or clearing methods, retained PathItems that $ref that
// path (callbacks, webhooks, component callbacks, other paths) are
// materialized so marshal/reload keep their operations. PathItems that
// themselves have a $ref and lose any method get Ref cleared so JSON/YAML
// emit the filtered operations instead of the unfiltered target.
func applyPathFilter(doc *openapi3.T, drop func(path, method string) bool) bool {
	if doc == nil || doc.Paths == nil {
		return false
	}
	affected := map[string]bool{}
	for path, item := range doc.Paths.Map() {
		if item == nil {
			continue
		}
		for method := range item.Operations() {
			if drop(path, method) {
				affected[path] = true
				break
			}
		}
	}
	if len(affected) == 0 {
		return false
	}
	materializePathRefsForFilter(doc, affected)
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
	return removed
}

func materializePathRefsForFilter(doc *openapi3.T, affected map[string]bool) {
	if doc == nil || len(affected) == 0 {
		return
	}
	targets := map[*openapi3.PathItem]struct{}{}
	for path := range affected {
		if item := doc.Paths.Value(path); item != nil {
			targets[item] = struct{}{}
		}
	}
	fn := func(item *openapi3.PathItem) *openapi3.PathItem {
		if item == nil {
			return nil
		}
		if _, shared := targets[item]; shared {
			return copyPathItemForOperationRename(item)
		}
		if item.Ref == "" {
			return item
		}
		key, ok := localPathFromPointer(item.Ref)
		if !ok || !affected[key] {
			return item
		}
		return materializePathItemAgainstTarget(item, doc.Paths.Value(key))
	}
	seen := map[*openapi3.PathItem]*openapi3.PathItem{}
	wrap := func(item *openapi3.PathItem) *openapi3.PathItem {
		return rewritePathItemTree(item, seen, fn)
	}
	if doc.Paths != nil {
		for _, path := range doc.Paths.Keys() {
			item := doc.Paths.Value(path)
			if affected[path] {
				rewriteNestedCallbacks(item, seen, fn)
				continue
			}
			if next := wrap(item); next != item {
				doc.Paths.Set(path, next)
			}
		}
	}
	if len(doc.Webhooks) > 0 {
		for name, item := range doc.Webhooks {
			if next := wrap(item); next != item {
				doc.Webhooks[name] = next
			}
		}
	}
	if doc.Components != nil {
		for _, ref := range doc.Components.Callbacks {
			if ref == nil || ref.Value == nil {
				continue
			}
			cb := ref.Value
			for _, k := range cb.Keys() {
				if next := wrap(cb.Value(k)); next != cb.Value(k) {
					cb.Set(k, next)
				}
			}
		}
	}
}

func rewriteNestedCallbacks(item *openapi3.PathItem, seen map[*openapi3.PathItem]*openapi3.PathItem, fn func(*openapi3.PathItem) *openapi3.PathItem) {
	if item == nil {
		return
	}
	for _, op := range item.Operations() {
		if op == nil {
			continue
		}
		for _, cbRef := range op.Callbacks {
			if cbRef == nil || cbRef.Value == nil {
				continue
			}
			cb := cbRef.Value
			for _, k := range cb.Keys() {
				nested := cb.Value(k)
				if next := rewritePathItemTree(nested, seen, fn); next != nested {
					cb.Set(k, next)
				}
			}
		}
	}
}

func rewritePathItemTree(item *openapi3.PathItem, seen map[*openapi3.PathItem]*openapi3.PathItem, fn func(*openapi3.PathItem) *openapi3.PathItem) *openapi3.PathItem {
	if item == nil {
		return nil
	}
	if next, ok := seen[item]; ok {
		return next
	}
	next := fn(item)
	if next == nil {
		next = item
	}
	seen[item] = next
	if next != item {
		seen[next] = next
	}
	rewriteNestedCallbacks(next, seen, fn)
	return next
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
