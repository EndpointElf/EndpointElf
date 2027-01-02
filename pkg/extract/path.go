package extract

import (
	"path"
	"strings"
	"unicode"
)

// parsePattern splits a Go 1.22+ ServeMux pattern into method and path.
// "GET /users/{id}" -> ("GET", "/users/{id}")
// "/users" -> ("", "/users")
func parsePattern(pattern string) (method, path string) {
	pattern = strings.TrimSpace(pattern)
	if pattern == "" {
		return "", ""
	}
	method, path, ok := strings.Cut(pattern, " ")
	if !ok {
		return "", normalizePath(pattern)
	}
	method = strings.ToUpper(strings.TrimSpace(method))
	path = normalizePath(strings.TrimSpace(path))
	if !isHTTPMethod(method) {
		// Host-prefixed patterns: "example.com/path" have no method.
		return "", normalizePath(pattern)
	}
	return method, path
}

func isHTTPMethod(s string) bool {
	switch strings.ToUpper(s) {
	case "GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "CONNECT", "OPTIONS", "TRACE":
		return true
	}
	return false
}

func normalizePath(path string) string {
	if path == "" {
		return "/"
	}
	if !strings.HasPrefix(path, "/") {
		// Host-prefixed: "example.com/foo" or "GET example.com/foo" already split.
		if i := strings.Index(path, "/"); i >= 0 {
			path = path[i:]
		} else {
			path = "/" + path
		}
	}
	return path
}

// openAPIPath converts a stdlib or gorilla path template to OpenAPI form
// and returns the path parameters it declares.
func openAPIPath(path string) (string, []Param) {
	return openAPIPathNames(path, true)
}

func openAPIPathNames(path string, sanitize bool) (string, []Param) {
	if path == "" {
		return "/", nil
	}
	var params []Param
	var b strings.Builder
	i := 0
	for i < len(path) {
		if path[i] != '{' {
			if path[i] == '$' && (i == 0 || path[i-1] == '/') && (i+1 == len(path) || path[i+1] == '}') {
				// stray $ outside braces
				i++
				continue
			}
			b.WriteByte(path[i])
			i++
			continue
		}
		end := scanParamEnd(path, i)
		if end < 0 {
			b.WriteString(path[i:])
			break
		}
		inner := path[i+1 : end]
		i = end + 1

		// stdlib exact-match token {$}
		if inner == "$" {
			continue
		}

		name, pattern := splitWildcardRaw(inner)
		if sanitize {
			name = sanitizeParamName(name)
		} else {
			name = strings.TrimSpace(name)
		}
		if name == "" {
			continue
		}
		b.WriteByte('{')
		b.WriteString(name)
		b.WriteByte('}')

		sch := &Schema{Type: "string"}
		if pattern != "" {
			sch.Pattern = anchorSegmentPattern(pattern)
		}
		p := Param{
			Name:     name,
			In:       InPath,
			Required: true,
			Schema:   sch,
			Pattern:  pattern,
		}
		if looksLikeID(name) && pattern == "" {
			// Keep as string; IDs are not always numeric.
		}
		params = append(params, p)
	}
	out := b.String()
	if out == "" {
		out = "/"
	}
	return out, params
}

// scanParamEnd returns the index of the '}' that closes the parameter
// starting at openIdx ('{'). Nested braces in regex quantifiers such as
// {id:[0-9]{2}} are matched by depth; a backslash escapes the next character
// so \{ and \} are not counted.
func scanParamEnd(path string, openIdx int) int {
	depth := 0
	escaped := false
	for i := openIdx; i < len(path); i++ {
		if escaped {
			escaped = false
			continue
		}
		switch path[i] {
		case '\\':
			escaped = true
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func splitWildcard(inner string) (name, pattern string) {
	name, pat := splitWildcardRaw(inner)
	return sanitizeParamName(name), pat
}

func splitWildcardRaw(inner string) (name, pattern string) {
	// gorilla: {id:[0-9]+}  stdlib: {id} or {id...}
	if name, pat, ok := strings.Cut(inner, ":"); ok {
		return strings.TrimSpace(name), pat
	}
	if strings.HasSuffix(inner, "...") {
		return strings.TrimSpace(strings.TrimSuffix(inner, "...")), ""
	}
	return strings.TrimSpace(inner), ""
}

func sanitizeParamName(name string) string {
	name = strings.TrimSpace(name)
	var b strings.Builder
	for i, r := range name {
		if r == '_' || unicode.IsLetter(r) || (i > 0 && unicode.IsDigit(r)) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func looksLikeID(name string) bool {
	n := strings.ToLower(name)
	return n == "id" || strings.HasSuffix(n, "id")
}

// convertGinWildcards rewrites Gin :param and *filepath wildcards to {param}.
// A wildcard may follow a static prefix in the same segment (/v:version).
// Parameter names are preserved verbatim, including hyphens.
func convertGinWildcards(path string) string {
	if path == "" {
		return path
	}
	var b strings.Builder
	b.Grow(len(path) + 4)
	i := 0
	for i < len(path) {
		if path[i] == ':' || path[i] == '*' {
			j := i + 1
			for j < len(path) && path[j] != '/' {
				j++
			}
			name := path[i+1 : j]
			if name != "" {
				b.WriteByte('{')
				b.WriteString(name)
				b.WriteByte('}')
			}
			i = j
			continue
		}
		b.WriteByte(path[i])
		i++
	}
	return b.String()
}

// ginHasUnnamedWildcard reports whether path contains a Gin : or * wildcard
// whose parameter name is empty (":" or "*" followed by "/" or end).
func ginHasUnnamedWildcard(path string) bool {
	i := 0
	for i < len(path) {
		if path[i] == ':' || path[i] == '*' {
			j := i + 1
			for j < len(path) && path[j] != '/' {
				j++
			}
			if i+1 == j {
				return true
			}
			i = j
			continue
		}
		i++
	}
	return false
}

// ginWildcardNameEmpty reports whether the last path segment has started a
// Gin : or * wildcard and the name is still empty (the segment ends at the
// marker). An unknown field concatenated onto such a prefix would become the
// wildcard name.
func ginWildcardNameEmpty(s string) bool {
	i := strings.LastIndexByte(s, '/')
	seg := s
	if i >= 0 {
		seg = s[i+1:]
	}
	for j := 0; j < len(seg); j++ {
		if seg[j] == ':' || seg[j] == '*' {
			return j == len(seg)-1
		}
	}
	return false
}

// joinGinPaths matches github.com/gin-gonic/gin.joinPaths: empty relative
// paths keep the absolute prefix (including a trailing slash) and path.Join
// cleans ".." segments.
func joinGinPaths(absolutePath, relativePath string) string {
	if relativePath == "" {
		if absolutePath == "" {
			return "/"
		}
		return absolutePath
	}
	base := absolutePath
	if base == "" {
		base = "/"
	}
	finalPath := path.Join(base, relativePath)
	if relativePath[len(relativePath)-1] == '/' && (finalPath == "" || finalPath[len(finalPath)-1] != '/') {
		finalPath += "/"
	}
	if finalPath == "" {
		return "/"
	}
	if !strings.HasPrefix(finalPath, "/") {
		finalPath = "/" + finalPath
	}
	return finalPath
}

func joinPaths(prefix, path string) string {
	prefix = strings.TrimSuffix(prefix, "/")
	if path == "" {
		if prefix == "" {
			return "/"
		}
		return prefix
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	if prefix == "" {
		return path
	}
	if path == "/" {
		return prefix + "/"
	}
	return prefix + path
}

// joinGorillaPaths concatenates a gorilla/mux prefix and a later Path,
// PathPrefix, or Handle template the way mux.Route.addRegexpMatcher does:
//
//	strings.TrimRight(existing, "/") + tpl
//
// An empty tpl (Handle("")) stays empty, so a prefix of "/api/users" stays
// "/api/users" instead of growing a trailing slash. A trailing slash is kept
// when tpl itself has one. Non-empty templates that omit a leading slash get
// one so extraction still produces a usable path.
func joinGorillaPaths(prefix, path string) string {
	if path != "" && path[0] != '/' {
		path = "/" + path
	}
	if prefix == "" {
		return path
	}
	return strings.TrimRight(prefix, "/") + path
}

// gorillaPathAfterPrefix is the Path/PathPrefix remainder to store on a
// *mux.Route that already has an inherited subrouter prefix, so
// templateOfState(prefix, remainder) equals joined.
func gorillaPathAfterPrefix(prefix, joined string) string {
	if prefix == "" {
		return joined
	}
	head := strings.TrimRight(prefix, "/")
	if head == "" || joined == head || joined == prefix {
		return ""
	}
	if strings.HasPrefix(joined, head) && len(joined) > len(head) && joined[len(head)] == '/' {
		return joined[len(head):]
	}
	return joined
}

// filterParamsToPathTemplate drops in:path parameters whose names are not
// placeholders in path. Query, header, and other locations are unchanged.
func filterParamsToPathTemplate(params []Param, path string) []Param {
	if len(params) == 0 {
		return params
	}
	allowed := pathTemplateParamNames(path)
	out := make([]Param, 0, len(params))
	skipped := false
	for _, p := range params {
		if p.In == InPath {
			if _, ok := allowed[p.Name]; !ok {
				skipped = true
				continue
			}
		}
		out = append(out, p)
	}
	if !skipped {
		return params
	}
	return out
}

// pathTemplateParamNames returns the placeholder names in a router path
// template. "{id:[0-9]+}" contributes "id" (gorilla-style regex); "{id...}"
// and "{*}" are kept verbatim so catch-all parameters still match. Names are
// not trimmed: httprouter "/users/: id" becomes "/users/{ id}" with a
// parameter named " id".
func pathTemplateParamNames(path string) map[string]struct{} {
	out := map[string]struct{}{}
	i := 0
	for i < len(path) {
		if path[i] != '{' {
			i++
			continue
		}
		end := scanParamEnd(path, i)
		if end < 0 {
			break
		}
		inner := path[i+1 : end]
		name := inner
		if n, _, ok := strings.Cut(inner, ":"); ok {
			name = n
		}
		if name != "" {
			out[name] = struct{}{}
		}
		i = end + 1
	}
	return out
}

func mergeParams(dst, src []Param) []Param {
	if len(src) == 0 {
		return dst
	}
	seen := make(map[string]int, len(dst))
	for i, p := range dst {
		seen[p.In+"\x00"+p.Name] = i
	}
	for _, p := range src {
		key := p.In + "\x00" + p.Name
		if i, ok := seen[key]; ok {
			if dst[i].Pattern != "" && p.Pattern != "" && dst[i].Pattern != p.Pattern {
				dst[i].Pattern = combineRegexPatterns(dst[i].Pattern, p.Pattern)
				if dst[i].Schema != nil {
					sch := *dst[i].Schema
					if dst[i].In == InPath {
						sch.Pattern = anchorSegmentPattern(dst[i].Pattern)
					} else {
						// Gorilla header (and query) regexes are substring
						// matches; keep the union unanchored.
						sch.Pattern = dst[i].Pattern
					}
					dst[i].Schema = &sch
				}
			} else if dst[i].Pattern == "" && p.Pattern != "" {
				dst[i].Pattern = p.Pattern
			}
			if dst[i].In == InQuery {
				dst[i].Schema = mergeQueryParamSchema(dst[i].Schema, p.Schema)
			} else if dst[i].Schema == nil {
				dst[i].Schema = p.Schema
			} else if dst[i].Schema.Pattern == "" && p.Schema != nil && p.Schema.Pattern != "" {
				sch := *dst[i].Schema
				sch.Pattern = p.Schema.Pattern
				dst[i].Schema = &sch
			}
			req, inf, form := mergeRequiredFlags(dst[i], p)
			dst[i].Required = req
			if dst[i].In == InQuery {
				dst[i].queryInferred = inf
				dst[i].formInferred = form
			} else {
				dst[i].queryInferred = false
				dst[i].formInferred = false
			}
			continue
		}
		seen[key] = len(dst)
		dst = append(dst, p)
	}
	return dst
}

func combineRegexPatterns(a, b string) string {
	if a == b {
		return a
	}
	if a == "" {
		return b
	}
	if b == "" {
		return a
	}
	return "(?:" + a + ")|(?:" + b + ")"
}

func anchorSegmentPattern(pattern string) string {
	if pattern == "" {
		return ""
	}
	if fullyAnchoredNonCapturing(pattern) {
		return pattern
	}
	return "^(?:" + pattern + ")$"
}

// fullyAnchoredNonCapturing reports whether pattern is already ^(?:...)$
// where the group opened after ^ closes immediately before the final $.
// ^(?:foo)|(?:bar)$ starts with "^(?:" and ends with "$" but is not a
// single fully-anchored group.
func fullyAnchoredNonCapturing(pattern string) bool {
	if !strings.HasPrefix(pattern, "^(?:") || !strings.HasSuffix(pattern, "$") {
		return false
	}
	close := matchingParenClose(pattern, 1)
	return close == len(pattern)-2
}

func matchingParenClose(s string, open int) int {
	if open < 0 || open >= len(s) || s[open] != '(' {
		return -1
	}
	depth := 0
	i := open
	for i < len(s) {
		switch s[i] {
		case '\\':
			i += 2
			continue
		case '[':
			end := classEnd(s[i:])
			if end < 0 {
				return -1
			}
			i += end
			continue
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return i
			}
		}
		i++
	}
	return -1
}
