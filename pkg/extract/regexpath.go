package extract

import (
	"regexp/syntax"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	maxRegexPathExpand = 16
	maxRegexPathParams = 8
)

type reTokKind int

const (
	reTokLit reTokKind = iota
	reTokSlash
	reTokParam
	reTokAlt
	reTokEnd
	reTokBegin
	reTokUnsupported
)

type reTok struct {
	kind    reTokKind
	lit     string
	pattern string
	alts    [][]reTok
}

// regexToGorillaPaths converts a path-matching regex into one or more
// gorilla-style templates ({name:pattern}) that openAPIPath can consume.
// varName is the regexp variable (topicPathRegex, fileRegex, …) used to
// infer path parameter names.
func regexToGorillaPaths(pattern, varName string) ([]string, bool) {
	paths, ok, _ := regexToGorillaPathsDetail(pattern, varName)
	return paths, ok
}

func regexToGorillaPathsDetail(pattern, varName string) (paths []string, ok bool, partial bool) {
	if pattern == "" {
		return nil, false, false
	}
	re, err := syntax.Parse(pattern, syntax.Perl)
	if err != nil {
		return nil, false, false
	}
	unanchored := !regexpAnchoredAtStart(re)
	toks, tokOK := tokenizeRegexp(re)
	if !tokOK {
		return nil, false, false
	}
	expanded, expOK, dropped := expandRegexpToks(toks, maxRegexPathExpand)
	if !expOK {
		return nil, false, dropped
	}
	out := make([]string, 0, len(expanded))
	seen := make(map[string]bool, len(expanded))
	skipped := dropped
	for _, seq := range expanded {
		p, pok := toksToGorillaPath(seq, varName)
		if !pok || p == "" {
			skipped = true
			continue
		}
		if !validRegexPathTemplate(p) {
			skipped = true
			continue
		}
		if seen[p] {
			continue
		}
		seen[p] = true
		out = append(out, p)
	}
	if len(out) == 0 {
		return nil, false, skipped || unanchored
	}
	return out, true, skipped || unanchored || regexpHasEndLine(re)
}

func regexPartialWarn(pattern string) string {
	re, err := syntax.Parse(pattern, syntax.Perl)
	if err != nil {
		return "skipped regex alternative"
	}
	if !regexpAnchoredAtStart(re) {
		return "regex not anchored at start"
	}
	if regexpHasEndLine(re) {
		return "regex uses multiline end assertion"
	}
	return "skipped regex alternative"
}

// regexpAnchoredAtStart reports whether every alternative of re is anchored
// at the start of the text (\A or ^ without (?m)). OpBeginLine is excluded
// because (?m)^ also matches after a newline. Empty-able prefixes such as
// (^)? are skipped so (^)?^/foo$ is treated as anchored.
func regexpAnchoredAtStart(re *syntax.Regexp) bool {
	if re == nil {
		return false
	}
	switch re.Op { //nolint:exhaustive // only anchors, captures, concatenations and alternations can anchor the start
	case syntax.OpBeginText:
		return true
	case syntax.OpCapture:
		if len(re.Sub) == 0 {
			return false
		}
		return regexpAnchoredAtStart(re.Sub[0])
	case syntax.OpConcat:
		for _, sub := range re.Sub {
			if sub == nil {
				continue
			}
			if regexpAnchoredAtStart(sub) {
				return true
			}
			if regexpCanBeEmpty(sub) {
				continue
			}
			return false
		}
		return false
	case syntax.OpAlternate:
		if len(re.Sub) == 0 {
			return false
		}
		for _, sub := range re.Sub {
			if !regexpAnchoredAtStart(sub) {
				return false
			}
		}
		return true
	default:
		return false
	}
}

func regexpCanBeEmpty(re *syntax.Regexp) bool {
	if re == nil {
		return true
	}
	switch re.Op { //nolint:exhaustive // unknown ops are treated as consuming
	case syntax.OpEmptyMatch,
		syntax.OpBeginLine, syntax.OpEndLine,
		syntax.OpBeginText, syntax.OpEndText,
		syntax.OpWordBoundary, syntax.OpNoWordBoundary:
		return true
	case syntax.OpLiteral:
		return len(re.Rune) == 0
	case syntax.OpQuest, syntax.OpStar:
		return true
	case syntax.OpPlus, syntax.OpCapture:
		if len(re.Sub) == 0 {
			return true
		}
		return regexpCanBeEmpty(re.Sub[0])
	case syntax.OpRepeat:
		if re.Min == 0 {
			return true
		}
		if len(re.Sub) == 0 {
			return true
		}
		return regexpCanBeEmpty(re.Sub[0])
	case syntax.OpConcat:
		for _, sub := range re.Sub {
			if !regexpCanBeEmpty(sub) {
				return false
			}
		}
		return true
	case syntax.OpAlternate:
		if len(re.Sub) == 0 {
			return true
		}
		for _, sub := range re.Sub {
			if regexpCanBeEmpty(sub) {
				return true
			}
		}
		return false
	default:
		return false
	}
}

func regexpHasEndLine(re *syntax.Regexp) bool {
	if re == nil {
		return false
	}
	if re.Op == syntax.OpEndLine {
		return true
	}
	for _, sub := range re.Sub {
		if regexpHasEndLine(sub) {
			return true
		}
	}
	return false
}

func tokenizeRegexp(re *syntax.Regexp) ([]reTok, bool) {
	if re == nil {
		return nil, false
	}
	switch re.Op {
	case syntax.OpNoMatch:
		return nil, false
	case syntax.OpEmptyMatch:
		return nil, true
	case syntax.OpBeginText, syntax.OpBeginLine:
		// Zero-width start assertion. resolveBeginToks decides after
		// expansion whether it is at the start of that sequence.
		return []reTok{{kind: reTokBegin}}, true
	case syntax.OpEndLine:
		// OpEndLine is (?m)$: it also matches before a newline, so it
		// must not become reTokEnd (which would publish an exact path).
		return nil, true
	case syntax.OpWordBoundary, syntax.OpNoWordBoundary:
		return nil, false
	case syntax.OpEndText:
		return []reTok{{kind: reTokEnd}}, true
	case syntax.OpConcat:
		var out []reTok
		for _, sub := range re.Sub {
			toks, ok := tokenizeRegexp(sub)
			if !ok {
				return nil, false
			}
			out = append(out, toks...)
		}
		return out, true
	case syntax.OpCapture:
		if len(re.Sub) == 0 {
			return nil, true
		}
		return tokenizeRegexp(re.Sub[0])
	case syntax.OpLiteral:
		if re.Flags&syntax.FoldCase != 0 {
			return nil, false
		}
		return splitRegexpLiteral(re.Rune), true
	case syntax.OpAnyCharNotNL, syntax.OpAnyChar:
		return []reTok{{kind: reTokParam, pattern: "."}}, true
	case syntax.OpCharClass:
		if alts, ok := expandSmallCharClass(re); ok {
			if len(alts) == 1 {
				return alts[0], true
			}
			return []reTok{{kind: reTokAlt, alts: alts}}, true
		}
		pat, ok := ecmaPattern(re)
		if !ok || pat == "" {
			return nil, false
		}
		return []reTok{{kind: reTokParam, pattern: pat}}, true
	case syntax.OpAlternate:
		alts := make([][]reTok, 0, len(re.Sub))
		for _, sub := range re.Sub {
			toks, ok := tokenizeRegexp(sub)
			if !ok {
				return nil, false
			}
			alts = append(alts, toks)
		}
		if len(alts) == 0 {
			return nil, true
		}
		if len(alts) == 1 {
			return alts[0], true
		}
		return []reTok{{kind: reTokAlt, alts: alts}}, true
	case syntax.OpQuest:
		if len(re.Sub) == 0 {
			return nil, true
		}
		inner, ok := tokenizeRegexp(re.Sub[0])
		if !ok {
			return nil, false
		}
		return []reTok{{kind: reTokAlt, alts: [][]reTok{nil, inner}}}, true
	case syntax.OpStar, syntax.OpPlus, syntax.OpRepeat:
		if len(re.Sub) == 0 {
			return nil, false
		}
		if regexpHasSlash(re.Sub[0]) {
			return nil, false
		}
		if regexpHasFoldCase(re.Sub[0]) {
			return nil, false
		}
		pat, ok := ecmaPattern(re)
		if !ok || pat == "" {
			return nil, false
		}
		return []reTok{{kind: reTokParam, pattern: pat}}, true
	default:
		return nil, false
	}
}

func splitRegexpLiteral(runes []rune) []reTok {
	var out []reTok
	var b strings.Builder
	flush := func() {
		if b.Len() == 0 {
			return
		}
		out = append(out, reTok{kind: reTokLit, lit: b.String()})
		b.Reset()
	}
	for _, r := range runes {
		if r == '/' {
			flush()
			out = append(out, reTok{kind: reTokSlash})
			continue
		}
		b.WriteRune(r)
	}
	flush()
	return out
}

func regexpHasSlash(re *syntax.Regexp) bool {
	if re == nil {
		return false
	}
	if re.Op == syntax.OpLiteral {
		for _, r := range re.Rune {
			if r == '/' {
				return true
			}
		}
		return false
	}
	for _, sub := range re.Sub {
		if regexpHasSlash(sub) {
			return true
		}
	}
	return false
}

func toksCanConsume(toks []reTok) bool {
	for _, t := range toks {
		if tokCanConsume(t) {
			return true
		}
	}
	return false
}

func tokCanConsume(t reTok) bool {
	switch t.kind { //nolint:exhaustive // begin, end and unsupported markers are zero-width
	case reTokLit:
		return t.lit != ""
	case reTokSlash, reTokParam:
		return true
	case reTokAlt:
		for _, alt := range t.alts {
			if toksCanConsume(alt) {
				return true
			}
		}
		return false
	default:
		return false
	}
}

// patternCanMatchSlash reports whether pat's language includes a string
// containing '/'. known is false when the pattern cannot be parsed.
//
// The slash check is a conservative approximation: for concatenations it
// returns true if any child can match '/', even when surrounding
// assertions make the whole language empty. The caller then keeps the
// original template with a broader-route warning.
func patternCanMatchSlash(pat string) (matches, known bool) {
	if pat == "" {
		return false, true
	}
	re, err := syntax.Parse(ecmaUnicodeEscapesToGo(pat), syntax.Perl)
	if err != nil {
		return false, false
	}
	return regexpCanMatchRune(re.Simplify(), '/')
}

// regexpCanMatchRune reports whether re can match a string containing r.
// Concatenation is a conservative approximation: true if any child can
// match r, even when surrounding assertions make the whole language empty.
func regexpCanMatchRune(re *syntax.Regexp, r rune) (can, known bool) {
	if re == nil {
		return false, true
	}
	switch re.Op {
	case syntax.OpNoMatch, syntax.OpEmptyMatch,
		syntax.OpBeginLine, syntax.OpEndLine,
		syntax.OpBeginText, syntax.OpEndText,
		syntax.OpWordBoundary, syntax.OpNoWordBoundary:
		return false, true
	case syntax.OpLiteral:
		for _, rr := range re.Rune {
			if rr == r {
				return true, true
			}
		}
		return false, true
	case syntax.OpCharClass:
		return charClassContainsRune(re.Rune, r), true
	case syntax.OpAnyCharNotNL:
		return r != '\n', true
	case syntax.OpAnyChar:
		return true, true
	case syntax.OpCapture, syntax.OpPlus, syntax.OpStar, syntax.OpQuest, syntax.OpRepeat:
		if len(re.Sub) == 0 {
			return false, true
		}
		return regexpCanMatchRune(re.Sub[0], r)
	case syntax.OpConcat, syntax.OpAlternate:
		unknown := false
		for _, sub := range re.Sub {
			can, known := regexpCanMatchRune(sub, r)
			if can {
				return true, true
			}
			if !known {
				unknown = true
			}
		}
		if unknown {
			return false, false
		}
		return false, true
	default:
		return false, false
	}
}

func charClassContainsRune(runes []rune, r rune) bool {
	for i := 0; i+1 < len(runes); i += 2 {
		if runes[i] <= r && r <= runes[i+1] {
			return true
		}
	}
	return false
}

func regexpHasFoldCase(re *syntax.Regexp) bool {
	if re == nil {
		return false
	}
	if re.Op == syntax.OpLiteral || re.Op == syntax.OpCharClass {
		return re.Flags&syntax.FoldCase != 0
	}
	for _, sub := range re.Sub {
		if regexpHasFoldCase(sub) {
			return true
		}
	}
	return false
}

// expandRegexpToks enumerates alternative sequences up to limit.
// Combinations with an interior beginning assertion are dropped before
// the limit is applied; dropped reports that an alternative was skipped.
func expandRegexpToks(toks []reTok, limit int) (seqs [][]reTok, ok, dropped bool) {
	return expandRegexpToksDrop(toks, limit, true)
}

func expandRegexpToksDrop(toks []reTok, limit int, dropUnsupported bool) ([][]reTok, bool, bool) {
	if limit <= 0 {
		return nil, false, false
	}
	out := [][]reTok{{}}
	dropped := false
	for _, t := range toks {
		if t.kind != reTokAlt {
			for i := range out {
				out[i] = append(out[i], t)
			}
			continue
		}
		if len(t.alts) == 0 {
			continue
		}
		next := make([][]reTok, 0, len(out)*len(t.alts))
		for _, prefix := range out {
			for _, alt := range t.alts {
				expanded, ok, d := expandRegexpToksDrop(alt, limit, false)
				dropped = dropped || d
				if !ok {
					return nil, false, dropped
				}
				for _, e := range expanded {
					combo := make([]reTok, 0, len(prefix)+len(e))
					combo = append(combo, prefix...)
					combo = append(combo, e...)
					if dropUnsupported {
						combo = resolveBeginToks(combo)
						if toksHasUnsupported(combo) {
							dropped = true
							continue
						}
					}
					if len(next)+1 > limit {
						return nil, false, dropped
					}
					next = append(next, combo)
				}
			}
		}
		if len(next) == 0 {
			return nil, false, dropped
		}
		if len(next) > limit {
			return nil, false, dropped
		}
		out = next
	}
	if dropUnsupported {
		kept := make([][]reTok, 0, len(out))
		for _, seq := range out {
			seq = resolveBeginToks(seq)
			if toksHasUnsupported(seq) {
				dropped = true
				continue
			}
			kept = append(kept, seq)
		}
		out = kept
	}
	if len(out) == 0 {
		return nil, false, dropped
	}
	if len(out) > limit {
		return nil, false, dropped
	}
	return out, true, dropped
}

func resolveBeginToks(toks []reTok) []reTok {
	consumed := false
	out := make([]reTok, 0, len(toks))
	for _, t := range toks {
		if t.kind == reTokBegin {
			if consumed {
				out = append(out, reTok{kind: reTokUnsupported})
			}
			continue
		}
		if tokCanConsume(t) {
			consumed = true
		}
		out = append(out, t)
	}
	return out
}

func toksHasUnsupported(toks []reTok) bool {
	for _, t := range toks {
		if t.kind == reTokUnsupported {
			return true
		}
	}
	return false
}

func toksToGorillaPath(toks []reTok, varName string) (string, bool) {
	type seg struct {
		lit     string
		param   bool
		pattern string
	}
	var segs []seg
	var cur []reTok
	flush := func() {
		s, ok := segmentFromToks(cur)
		if !ok {
			segs = append(segs, seg{})
			cur = nil
			return
		}
		segs = append(segs, s)
		cur = nil
	}
	sawSlash := false
	lastWasSlash := false
	hasEnd := false
	for _, t := range toks {
		if t.kind == reTokEnd {
			hasEnd = true
			continue
		}
		if t.kind == reTokBegin {
			continue
		}
		if t.kind == reTokUnsupported {
			return "", false
		}
		if t.kind == reTokAlt {
			return "", false
		}
		if t.kind == reTokSlash {
			sawSlash = true
			lastWasSlash = true
			flush()
			continue
		}
		lastWasSlash = false
		cur = append(cur, t)
	}
	if len(cur) > 0 {
		flush()
	} else if lastWasSlash {
		flush()
	}
	if !sawSlash {
		return "", false
	}

	nparam := 0
	for _, s := range segs {
		if s.param {
			nparam++
		}
	}
	if nparam > maxRegexPathParams {
		return "", false
	}
	used := make(map[string]bool)
	var parts []string
	paramIdx := 0
	prefix := ""
	for _, s := range segs {
		if s.param {
			name := inferRegexParamName(varName, prefix, s.pattern, paramIdx, nparam, used)
			used[name] = true
			paramIdx++
			part := "{" + name
			if s.pattern != "" {
				part += ":" + s.pattern
			}
			part += "}"
			parts = append(parts, part)
			prefix += "/{" + name + "}"
			continue
		}
		if s.lit == "" {
			parts = append(parts, "")
			prefix += "/"
			continue
		}
		if strings.ContainsAny(s.lit, "/:{}") {
			return "", false
		}
		parts = append(parts, s.lit)
		prefix += "/" + s.lit
	}
	if len(parts) == 0 {
		if sawSlash {
			parts = []string{""}
		} else {
			return "", false
		}
	}
	out := strings.Join(parts, "/")
	if !strings.HasPrefix(out, "/") {
		out = "/" + out
	}
	if !hasEnd {
		out = appendUnanchoredTail(out, varName, used, paramIdx, nparam)
	}
	return out, true
}

func appendUnanchoredTail(path, varName string, used map[string]bool, paramIdx, nparam int) string {
	if path == "" {
		path = "/"
	}
	if folded, ok := foldUnanchoredIntoLastParam(path); ok {
		return folded
	}
	name := inferRegexParamName(varName, path, ".*", paramIdx, nparam+1, used)
	tail := "{" + name + ":.*}"
	if strings.HasSuffix(path, "/") {
		// A trailing slash means the unanchored suffix starts a new segment.
		return path + tail
	}
	// Literal last segment: ^/foo matches /foo and /foobar, so do not
	// insert a slash before the optional rest parameter.
	return path + tail
}

// foldUnanchoredIntoLastParam widens a last-segment parameter so the
// unanchored suffix stays in that parameter instead of appending {name:.*}
// beside it (/files/{id}{path} is ambiguous).
func foldUnanchoredIntoLastParam(path string) (string, bool) {
	prefix, last := lastPathSegment(path)
	if last == "" {
		return "", false
	}
	start, end, ok := lastParamAtEnd(last)
	if !ok {
		return "", false
	}
	name, pat := splitWildcardRaw(last[start+1 : end])
	if name == "" {
		return "", false
	}
	if coversTrailingPathSegments(pat) {
		return path, true
	}
	if pat == "" {
		pat = ".*"
	} else {
		pat = "(?:" + pat + ")(?:.*)"
	}
	return prefix + last[:start] + "{" + name + ":" + pat + "}", true
}

func lastPathSegment(path string) (prefix, last string) {
	lastSlash := -1
	for i := 0; i < len(path); {
		if path[i] == '{' {
			end := scanParamEnd(path, i)
			if end < 0 {
				break
			}
			i = end + 1
			continue
		}
		if path[i] == '/' {
			lastSlash = i
		}
		i++
	}
	if lastSlash < 0 {
		return "", path
	}
	return path[:lastSlash+1], path[lastSlash+1:]
}

func lastParamAtEnd(seg string) (start, end int, ok bool) {
	start, end = -1, -1
	for i := 0; i < len(seg); {
		if seg[i] != '{' {
			i++
			continue
		}
		e := scanParamEnd(seg, i)
		if e < 0 {
			return 0, 0, false
		}
		start, end = i, e
		i = e + 1
	}
	if start >= 0 && end == len(seg)-1 {
		return start, end, true
	}
	return 0, 0, false
}

func coversTrailingPathSegments(pattern string) bool {
	switch pattern {
	case ".+", ".*", "(?:.)+", "(?:.)*":
		return true
	}
	return false
}

func segmentFromToks(toks []reTok) (struct {
	lit     string
	param   bool
	pattern string
}, bool) {
	var (
		out struct {
			lit     string
			param   bool
			pattern string
		}
		lit strings.Builder
		pat strings.Builder
	)
	if len(toks) == 0 {
		return out, true
	}
	dynamic := false
	for _, t := range toks {
		switch t.kind {
		case reTokLit:
			lit.WriteString(t.lit)
			if t.lit != "" {
				pat.WriteString(ecmaQuoteMeta(t.lit))
			}
		case reTokParam:
			dynamic = true
			pat.WriteString(t.pattern)
		case reTokSlash, reTokAlt, reTokEnd, reTokBegin, reTokUnsupported:
			return out, false
		default:
			return out, false
		}
	}
	if !dynamic {
		out.lit = lit.String()
		return out, true
	}
	out.param = true
	out.pattern = pat.String()
	return out, true
}

func validRegexPathTemplate(path string) bool {
	if path == "" || path[0] != '/' {
		return false
	}
	if strings.Contains(path, "//") {
		return false
	}
	i := 0
	for i < len(path) {
		if path[i] == '{' {
			end := scanParamEnd(path, i)
			if end < 0 {
				return false
			}
			i = end + 1
			continue
		}
		if path[i] == ':' {
			return false
		}
		i++
	}
	return true
}

func inferRegexParamName(varName, prefix, pattern string, index, _ int, used map[string]bool) string {
	tokens := regexNameTokens(varName)
	last := lastStaticSegment(prefix)

	try := func(name string) string {
		name = sanitizeParamName(name)
		if name == "" || used[name] {
			return ""
		}
		return name
	}

	switch last {
	case "file", "devices", "device":
		if n := try("id"); n != "" {
			return n
		}
	case "reservation":
		if n := try("topic"); n != "" {
			return n
		}
	case "verify", "reset":
		if n := try("token"); n != "" {
			return n
		}
	case "success":
		if n := try("id"); n != "" {
			return n
		}
	case "docs", "static":
		if n := try("path"); n != "" {
			return n
		}
	}

	has := func(s string) bool {
		for _, t := range tokens {
			if t == s {
				return true
			}
		}
		return false
	}

	switch {
	case has("file") || has("device") || has("devices"):
		if n := try("id"); n != "" {
			return n
		}
	case has("token") || has("verify") || has("reset"):
		if n := try("token"); n != "" {
			return n
		}
	case index == 0 && (has("external") || has("host")):
		if n := try("host"); n != "" {
			return n
		}
	}

	if looksLikeRestPattern(pattern) && (last == "docs" || last == "static" || last == "file") {
		if n := try("path"); n != "" {
			return n
		}
	}

	if has("topic") || looksLikeTopicPattern(pattern) {
		if n := try("topic"); n != "" {
			return n
		}
		if n := try("id"); n != "" {
			return n
		}
	}

	if looksLikeRestPattern(pattern) {
		if n := try("path"); n != "" {
			return n
		}
	}

	for _, cand := range []string{"id", "path", "token", "name"} {
		if n := try(cand); n != "" {
			return n
		}
	}
	for i := 2; i < 10; i++ {
		if n := try("param" + itoa(i)); n != "" {
			return n
		}
	}
	return "id"
}

func regexNameTokens(name string) []string {
	name = strings.TrimSpace(name)
	for _, suf := range []string{"Regex", "Re", "Pattern", "Single", "Path"} {
		name = strings.TrimSuffix(name, suf)
	}
	if name == "" {
		return nil
	}
	var (
		out  []string
		cur  strings.Builder
		prev rune
	)
	flush := func() {
		if cur.Len() == 0 {
			return
		}
		out = append(out, strings.ToLower(cur.String()))
		cur.Reset()
	}
	for _, r := range name {
		switch {
		case r == '_' || r == '-':
			flush()
		case unicode.IsUpper(r) && cur.Len() > 0 && (unicode.IsLower(prev) || unicode.IsDigit(prev)):
			flush()
			cur.WriteRune(unicode.ToLower(r))
		default:
			cur.WriteRune(unicode.ToLower(r))
		}
		prev = r
	}
	flush()
	return out
}

func lastStaticSegment(prefix string) string {
	prefix = strings.Trim(prefix, "/")
	if prefix == "" {
		return ""
	}
	parts := strings.Split(prefix, "/")
	for i := len(parts) - 1; i >= 0; i-- {
		p := parts[i]
		if p == "" || strings.Contains(p, "{") {
			continue
		}
		return strings.ToLower(p)
	}
	return ""
}

func looksLikeTopicPattern(pattern string) bool {
	if pattern == "" {
		return false
	}
	// ntfy-style topic: alnum plus _- with a bounded or + repeat, optionally
	// followed by comma-separated repeats of the same class.
	core := pattern
	if i := strings.Index(pattern, "(?:"); i > 0 {
		core = pattern[:i]
	}
	if !strings.HasPrefix(core, "[") {
		return false
	}
	end := strings.IndexByte(core, ']')
	if end < 0 {
		return false
	}
	class := core[1:end]
	if !strings.Contains(class, "A-Z") && !strings.Contains(class, "a-z") {
		return false
	}
	if !strings.Contains(class, "0-9") {
		return false
	}
	return true
}

func looksLikeRestPattern(pattern string) bool {
	switch pattern {
	case ".+", ".*", "[^/]+", "[^/]*":
		return true
	}
	return strings.HasPrefix(pattern, ".") || strings.HasPrefix(pattern, "[^/")
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [16]byte
	i := len(buf)
	neg := n < 0
	if neg {
		n = -n
	}
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

func ecmaPattern(re *syntax.Regexp) (string, bool) {
	if re == nil {
		return "", false
	}
	switch re.Op {
	case syntax.OpLiteral:
		if re.Flags&syntax.FoldCase != 0 {
			return "", false
		}
		return ecmaQuoteMeta(string(re.Rune)), true
	case syntax.OpCharClass:
		if re.Flags&syntax.FoldCase != 0 {
			return "", false
		}
		return classToECMA(re.Rune)
	case syntax.OpAnyCharNotNL, syntax.OpAnyChar:
		return ".", true
	case syntax.OpEmptyMatch:
		return "", true
	case syntax.OpCapture:
		if len(re.Sub) == 0 {
			return "", true
		}
		return ecmaPattern(re.Sub[0])
	case syntax.OpConcat:
		var b strings.Builder
		for _, sub := range re.Sub {
			p, ok := ecmaPattern(sub)
			if !ok {
				return "", false
			}
			b.WriteString(p)
		}
		return b.String(), true
	case syntax.OpAlternate:
		if len(re.Sub) == 0 {
			return "", true
		}
		var b strings.Builder
		b.WriteString("(?:")
		for i, sub := range re.Sub {
			if i > 0 {
				b.WriteByte('|')
			}
			p, ok := ecmaPattern(sub)
			if !ok {
				return "", false
			}
			b.WriteString(p)
		}
		b.WriteByte(')')
		return b.String(), true
	case syntax.OpStar:
		inner, ok := quantifiedInner(re)
		if !ok {
			return "", false
		}
		return inner + "*", true
	case syntax.OpPlus:
		inner, ok := quantifiedInner(re)
		if !ok {
			return "", false
		}
		return inner + "+", true
	case syntax.OpQuest:
		inner, ok := quantifiedInner(re)
		if !ok {
			return "", false
		}
		return inner + "?", true
	case syntax.OpRepeat:
		inner, ok := quantifiedInner(re)
		if !ok {
			return "", false
		}
		return inner + repeatSuffix(re.Min, re.Max), true
	case syntax.OpNoMatch, syntax.OpBeginLine, syntax.OpEndLine,
		syntax.OpBeginText, syntax.OpEndText, syntax.OpWordBoundary,
		syntax.OpNoWordBoundary:
		return "", false
	default:
		return "", false
	}
}

func quantifiedInner(re *syntax.Regexp) (string, bool) {
	if re == nil || len(re.Sub) == 0 {
		return "", false
	}
	inner, ok := ecmaPattern(re.Sub[0])
	if !ok {
		return "", false
	}
	return wrapRegexAtom(inner), true
}

func wrapRegexAtom(s string) string {
	if s == "" {
		return "(?:)"
	}
	if isRegexAtom(s) {
		return s
	}
	return "(?:" + s + ")"
}

func isRegexAtom(s string) bool {
	if s == "" {
		return false
	}
	switch s[0] {
	case '[':
		end := classEnd(s)
		return end == len(s)
	case '(':
		if !strings.HasPrefix(s, "(?:") {
			return false
		}
		depth := 0
		for i := 0; i < len(s); i++ {
			switch s[i] {
			case '\\':
				i++
			case '(':
				depth++
			case ')':
				depth--
				if depth == 0 {
					return i+1 == len(s)
				}
			}
		}
		return false
	case '\\':
		_, n := utf8.DecodeRuneInString(s[1:])
		return 1+n == len(s)
	default:
		r, n := utf8.DecodeRuneInString(s)
		if n == 0 || n != len(s) {
			return false
		}
		return !strings.ContainsRune(`\^$.|?*+()[]{}`, r)
	}
}

func classEnd(s string) int {
	if len(s) < 2 || s[0] != '[' {
		return -1
	}
	i := 1
	if s[i] == '^' {
		i++
	}
	for i < len(s) {
		if s[i] == '\\' {
			i += 2
			continue
		}
		if s[i] == ']' && i > 1 {
			return i + 1
		}
		i++
	}
	return -1
}

func repeatSuffix(min, max int) string {
	switch {
	case min == 0 && max == -1:
		return "*"
	case min == 1 && max == -1:
		return "+"
	case min == 0 && max == 1:
		return "?"
	case max < 0:
		return "{" + itoa(min) + ",}"
	case min == max:
		return "{" + itoa(min) + "}"
	default:
		return "{" + itoa(min) + "," + itoa(max) + "}"
	}
}

func classToECMA(runes []rune) (string, bool) {
	if s, ok := asNegatedClass(runes); ok {
		return s, true
	}
	var dash bool
	var parts [][2]rune
	for i := 0; i+1 < len(runes); i += 2 {
		lo, hi := runes[i], runes[i+1]
		if lo == '-' && hi == '-' {
			dash = true
			continue
		}
		parts = append(parts, [2]rune{lo, hi})
	}
	var b strings.Builder
	b.WriteByte('[')
	if dash {
		b.WriteByte('-')
	}
	for _, p := range parts {
		esc, ok := escapeClassRuneOK(p[0])
		if !ok {
			return "", false
		}
		b.WriteString(esc)
		if p[0] != p[1] {
			b.WriteByte('-')
			esc, ok = escapeClassRuneOK(p[1])
			if !ok {
				return "", false
			}
			b.WriteString(esc)
		}
	}
	b.WriteByte(']')
	return b.String(), true
}

func expandSmallCharClass(re *syntax.Regexp) ([][]reTok, bool) {
	if re == nil || re.Op != syntax.OpCharClass || re.Flags&syntax.FoldCase != 0 {
		return nil, false
	}
	var runes []rune
	for i := 0; i+1 < len(re.Rune); i += 2 {
		lo, hi := re.Rune[i], re.Rune[i+1]
		if hi < lo {
			continue
		}
		if int(hi-lo)+1 > maxRegexPathExpand {
			return nil, false
		}
		for r := lo; r <= hi; r++ {
			if strings.ContainsRune("/:{}", r) {
				return nil, false
			}
			runes = append(runes, r)
			if len(runes) > maxRegexPathExpand {
				return nil, false
			}
		}
	}
	if len(runes) == 0 {
		return nil, false
	}
	alts := make([][]reTok, 0, len(runes))
	for _, r := range runes {
		alts = append(alts, []reTok{{kind: reTokLit, lit: string(r)}})
	}
	return alts, true
}

func asNegatedClass(runes []rune) (string, bool) {
	if len(runes) < 2 || len(runes)%2 != 0 {
		return "", false
	}
	const maxRune = unicode.MaxRune
	var excluded []rune
	expect := rune(0)
	for i := 0; i+1 < len(runes); i += 2 {
		lo, hi := runes[i], runes[i+1]
		if lo > expect {
			for r := expect; r < lo; r++ {
				excluded = append(excluded, r)
				if len(excluded) > 4 {
					return "", false
				}
			}
		}
		if hi+1 > expect {
			expect = hi + 1
		}
	}
	if expect <= maxRune {
		if maxRune-expect+1 > 4 {
			return "", false
		}
		for r := expect; r <= maxRune; r++ {
			excluded = append(excluded, r)
		}
	}
	if len(excluded) == 0 {
		return "", false
	}
	var b strings.Builder
	b.WriteString("[^")
	for _, r := range excluded {
		esc, ok := escapeClassRuneOK(r)
		if !ok {
			return "", false
		}
		b.WriteString(esc)
	}
	b.WriteByte(']')
	return b.String(), true
}

func escapeClassRuneOK(r rune) (string, bool) {
	if r > 0xffff {
		return "", false
	}
	switch r {
	case '\\', ']', '^', '-', '{', '}':
		return `\` + string(r), true
	}
	if r < 0x20 || r == 0x7f {
		return `\x` + hex2(int(r)), true
	}
	if r > 0x7e {
		return `\u` + hex4(r), true
	}
	return string(r), true
}

func hex2(n int) string {
	const hex = "0123456789abcdef"
	return string([]byte{hex[(n>>4)&0xf], hex[n&0xf]})
}

func hex4(r rune) string {
	const hex = "0123456789abcdef"
	return string([]byte{
		hex[(r>>12)&0xf],
		hex[(r>>8)&0xf],
		hex[(r>>4)&0xf],
		hex[r&0xf],
	})
}

func ecmaQuoteMeta(s string) string {
	var b strings.Builder
	for _, r := range s {
		if strings.ContainsRune(`\.+*?()|[]{}^$`, r) {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

func pathTemplateShape(path string) string {
	var b strings.Builder
	i := 0
	for i < len(path) {
		if path[i] != '{' {
			b.WriteByte(path[i])
			i++
			continue
		}
		end := scanParamEnd(path, i)
		if end < 0 {
			b.WriteString(path[i:])
			break
		}
		b.WriteString("{}")
		i = end + 1
	}
	return b.String()
}

func pathTemplateNames(path string) []string {
	var names []string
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
		name, _ := splitWildcardRaw(inner)
		if name != "" {
			names = append(names, name)
		}
		i = end + 1
	}
	return names
}

func rewritePathTemplateNames(path string, names []string) string {
	if len(names) == 0 {
		return path
	}
	var b strings.Builder
	i := 0
	idx := 0
	for i < len(path) {
		if path[i] != '{' {
			b.WriteByte(path[i])
			i++
			continue
		}
		end := scanParamEnd(path, i)
		if end < 0 || idx >= len(names) {
			b.WriteString(path[i:])
			break
		}
		b.WriteByte('{')
		b.WriteString(names[idx])
		b.WriteByte('}')
		idx++
		i = end + 1
	}
	return b.String()
}

func paramNameScore(names []string, count int) int {
	score := count * 100
	for i, n := range names {
		switch strings.ToLower(n) {
		case "topic":
			score += 10
			if i == 0 {
				score += 5
			}
		case "id":
			score += 9
			if i == len(names)-1 {
				score += 3
			}
		case "token":
			score += 8
		case "path":
			score += 6
		case "host":
			score += 3
		}
	}
	return score
}

// reconcileSiblingPathParams rewrites templated paths that share a structure
// (/{}/{}/x) but use different parameter names so OpenAPI 3.0 / kin-openapi
// does not treat them as conflicting duplicate paths.
func reconcileSiblingPathParams(routes []Route) []Route {
	if len(routes) < 2 {
		return routes
	}
	type group struct {
		idxs  []int
		names [][]string
	}
	byShape := make(map[string]*group)
	for i, r := range routes {
		if !strings.Contains(r.Path, "{") {
			continue
		}
		shape := pathTemplateShape(r.Path)
		if !strings.Contains(shape, "{}") {
			continue
		}
		g := byShape[shape]
		if g == nil {
			g = &group{}
			byShape[shape] = g
		}
		g.idxs = append(g.idxs, i)
		g.names = append(g.names, pathTemplateNames(r.Path))
	}
	if len(byShape) == 0 {
		return routes
	}

	out := append([]Route(nil), routes...)
	for _, g := range byShape {
		if len(g.idxs) < 2 {
			continue
		}
		canonical := g.names[0]
		best := paramNameScore(canonical, 1)
		counts := map[string]int{}
		for _, names := range g.names {
			key := strings.Join(names, "\x00")
			counts[key]++
		}
		seen := map[string]bool{}
		for i, names := range g.names {
			key := strings.Join(names, "\x00")
			if seen[key] {
				continue
			}
			seen[key] = true
			sc := paramNameScore(names, counts[key])
			if sc > best || (sc == best && i == 0) {
				best = sc
				canonical = names
			}
		}
		conflict := false
		for _, names := range g.names {
			if len(names) != len(canonical) {
				continue
			}
			for j := range names {
				if names[j] != canonical[j] {
					conflict = true
					break
				}
			}
		}
		if !conflict {
			continue
		}
		for _, idx := range g.idxs {
			from := pathTemplateNames(out[idx].Path)
			if len(from) != len(canonical) {
				continue
			}
			mapping := make(map[string]string, len(from))
			same := true
			for j, name := range from {
				if name != canonical[j] {
					mapping[name] = canonical[j]
					same = false
				}
			}
			if same {
				continue
			}
			out[idx].Path = rewritePathTemplateNames(out[idx].Path, canonical)
			if len(out[idx].Params) == 0 {
				continue
			}
			params := append([]Param(nil), out[idx].Params...)
			for j := range params {
				if params[j].In != InPath {
					continue
				}
				if next, ok := mapping[params[j].Name]; ok {
					params[j].Name = next
				}
			}
			out[idx].Params = params
		}
	}
	return out
}
