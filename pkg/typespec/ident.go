package typespec

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// TypeSpec reserved words that cannot be used as unquoted identifiers.
var reservedWords = map[string]struct{}{
	"alias": {}, "boolean": {}, "bytes": {}, "const": {}, "dec": {},
	"else": {}, "enum": {}, "extends": {}, "extern": {}, "false": {},
	"float32": {}, "float64": {}, "fn": {}, "if": {}, "import": {},
	"init": {}, "int32": {}, "int64": {}, "integer": {}, "interface": {},
	"is": {}, "keyof": {}, "model": {}, "namespace": {}, "never": {},
	"null": {}, "numeric": {}, "object": {}, "op": {}, "return": {},
	"scalar": {}, "string": {}, "true": {}, "typeof": {}, "union": {},
	"unknown": {}, "using": {}, "valueof": {}, "void": {},
}

func isReserved(s string) bool {
	_, ok := reservedWords[s]
	return ok
}

func isValidIdent(s string) bool {
	if s == "" {
		return false
	}
	for i, r := range s {
		if i == 0 {
			if !unicode.IsLetter(r) && r != '_' {
				return false
			}
			continue
		}
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' {
			return false
		}
	}
	return true
}

// ident returns a TypeSpec identifier, backtick-quoted when required.
func ident(name string) string {
	if name == "" {
		return ident("_")
	}
	if isValidIdent(name) && !isReserved(name) {
		return name
	}
	return backtickIdent(name)
}

func backtickIdent(name string) string {
	if name == "" {
		name = "_"
	}
	var b strings.Builder
	b.Grow(len(name) + 2)
	b.WriteByte('`')
	for _, r := range name {
		if r == '`' || r == '\\' {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	b.WriteByte('`')
	return b.String()
}

// toPascal maps an arbitrary string to a PascalCase identifier.
// Non-alphanumeric characters are treated as word boundaries. A leading
// digit is prefixed with "N". Empty input yields "".
func lowerFirst(s string) string {
	if s == "" {
		return s
	}
	r, size := utf8.DecodeRuneInString(s)
	return string(unicode.ToLower(r)) + s[size:]
}

func toPascal(s string) string {
	var b strings.Builder
	capNext := true
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			if capNext {
				b.WriteRune(unicode.ToUpper(r))
				capNext = false
			} else {
				b.WriteRune(r)
			}
			continue
		}
		capNext = true
	}
	out := b.String()
	if out == "" {
		return ""
	}
	r, _ := utf8.DecodeRuneInString(out)
	if unicode.IsDigit(r) {
		return "N" + out
	}
	return out
}

func quote(s string) string {
	var b strings.Builder
	b.Grow(len(s) + 2)
	b.WriteByte('"')
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '\\':
			b.WriteString(`\\`)
		case c == '"':
			b.WriteString(`\"`)
		case c == '\n':
			b.WriteString(`\n`)
		case c == '\r':
			b.WriteString(`\r`)
		case c == '\t':
			b.WriteString(`\t`)
		case c == '$' && i+1 < len(s) && s[i+1] == '{':
			b.WriteString(`\${`)
			i++
		case c == '@':
			b.WriteString(`\@`)
		default:
			// TypeSpec string literals only allow \r \n \t \" \\ \$ \@ and
			// backtick escapes. Control characters are written raw; \uXXXX
			// is an invalid-escape-sequence error.
			b.WriteByte(c)
		}
	}
	b.WriteByte('"')
	return b.String()
}

func opNameFromID(operationID, method, path string) string {
	if operationID != "" {
		if isValidIdent(operationID) && !isReserved(operationID) {
			return operationID
		}
		if p := toPascal(operationID); p != "" {
			return p
		}
	}
	parts := method + " " + strings.ReplaceAll(path, "/", " ")
	parts = strings.ReplaceAll(parts, "{", " ")
	parts = strings.ReplaceAll(parts, "}", " ")
	if p := toPascal(parts); p != "" {
		return p
	}
	return "Op"
}

func interfaceNameFromPrefix(prefix string) string {
	seg := strings.Trim(prefix, "/")
	if seg == "" {
		return "Root"
	}
	if p := toPascal(seg); p != "" {
		return p
	}
	return "Routes"
}
