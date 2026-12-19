package extract

import (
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
		end := strings.IndexByte(path[i:], '}')
		if end < 0 {
			b.WriteString(path[i:])
			break
		}
		inner := path[i+1 : i+end]
		i += end + 1

		// stdlib exact-match token {$}
		if inner == "$" {
			continue
		}

		name, pattern := splitWildcard(inner)
		if name == "" {
			continue
		}
		b.WriteByte('{')
		b.WriteString(name)
		b.WriteByte('}')

		sch := &Schema{Type: "string"}
		if pattern != "" {
			sch.Pattern = pattern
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

func splitWildcard(inner string) (name, pattern string) {
	// gorilla: {id:[0-9]+}  stdlib: {id} or {id...}
	if name, pat, ok := strings.Cut(inner, ":"); ok {
		return sanitizeParamName(name), pat
	}
	if strings.HasSuffix(inner, "...") {
		return sanitizeParamName(strings.TrimSuffix(inner, "...")), ""
	}
	return sanitizeParamName(inner), ""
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

// convertGinWildcards rewrites Gin :param and *filepath segments to {param}.
func convertGinWildcards(path string) string {
	if path == "" {
		return path
	}
	var b strings.Builder
	b.Grow(len(path) + 4)
	i := 0
	for i < len(path) {
		if (path[i] == ':' || path[i] == '*') && (i == 0 || path[i-1] == '/') {
			j := i + 1
			for j < len(path) && path[j] != '/' {
				j++
			}
			name := sanitizeParamName(path[i+1 : j])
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
			if dst[i].Pattern == "" && p.Pattern != "" {
				dst[i].Pattern = p.Pattern
			}
			if dst[i].Schema == nil {
				dst[i].Schema = p.Schema
			}
			dst[i].Required = dst[i].Required || p.Required
			continue
		}
		seen[key] = len(dst)
		dst = append(dst, p)
	}
	return dst
}
