package openapi

import (
	"fmt"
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
	for _, path := range cloned.Paths.Keys() {
		item := cloned.Paths.Value(path)
		if item == nil {
			continue
		}
		removed := false
		for method := range item.Operations() {
			if !shouldDrop(path, method) {
				continue
			}
			item.SetOperation(method, nil)
			removed = true
		}
		if removed && len(item.Operations()) == 0 {
			cloned.Paths.Delete(path)
		}
	}
	return cloned, true
}

// filterDocumentPaths drops operations that do not match include/exclude.
// Empty PathItems are removed. Returns true when at least one operation was
// removed. When both pattern slices are empty, the document is unchanged.
func filterDocumentPaths(doc *openapi3.T, include, exclude []routePattern) bool {
	if doc == nil || doc.Paths == nil || (len(include) == 0 && len(exclude) == 0) {
		return false
	}
	removed := false
	for _, path := range doc.Paths.Keys() {
		item := doc.Paths.Value(path)
		if item == nil {
			continue
		}
		dropped := false
		for method := range item.Operations() {
			if routeAllowed(method, path, include, exclude) {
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
