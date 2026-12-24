package extract

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestIssue89_RestrictedSlashSpanningKeepsOriginal(t *testing.T) {
	t.Parallel()
	kept, warn, ok := intersectPrefixAndPathEq("/items/admin/", "/items/{id:a.+}")
	require.True(t, ok)
	require.Contains(t, warn, "route is broader than the prefix guard")
	require.Equal(t, "/items/{id:a.+}", kept)

	kept, warn, ok = intersectPrefixAndPathEq("/items/admin/", "/items/{id:a.b.*}")
	require.True(t, ok)
	require.Contains(t, warn, "route is broader than the prefix guard")
	require.Equal(t, "/items/{id:a.b.*}", kept)

	kept, warn, ok = intersectPrefixAndPathEq("/items/admin/", "/items/{id:a(?:.)+}")
	require.True(t, ok)
	require.Contains(t, warn, "route is broader than the prefix guard")
	require.Equal(t, "/items/{id:a(?:.)+}", kept)
}

func TestIssue89_UnrestrictedSlashTailStillSpecializes(t *testing.T) {
	t.Parallel()
	kept, warn, ok := intersectPrefixAndPathEq("/items/admin/", "/items/{id:.+}")
	require.True(t, ok)
	require.Empty(t, warn)
	require.Equal(t, "/items/admin/{id:.*}", kept)

	kept, warn, ok = intersectPrefixAndPathEq("/items/admin/", "/items/{id:.*}")
	require.True(t, ok)
	require.Empty(t, warn)
	require.Equal(t, "/items/admin/{id:.*}", kept)

	kept, warn, ok = intersectPrefixAndPathEq("/items/admin/", "/items/{id:(?:.)+}")
	require.True(t, ok)
	require.Empty(t, warn)
	require.Equal(t, "/items/admin/{id:(?:.)*}", kept)

	kept, warn, ok = intersectPrefixAndPathEq("/items/admin/", "/items/{id:(?:.)*}")
	require.True(t, ok)
	require.Empty(t, warn)
	require.Equal(t, "/items/admin/{id:(?:.)*}", kept)
}

func TestIssue89_DispatchRestrictedSlashSpanningWarns(t *testing.T) {
	spec := extractRound4(t, `package main
import (
	"net/http"
	"regexp"
	"strings"
)

var re = regexp.MustCompile(`+"`"+`^/items/(a.+)$`+"`"+`)

func main() { http.HandleFunc("/", handle) }
func handle(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/items/admin/") && re.MatchString(r.URL.Path) {
		w.WriteHeader(http.StatusOK)
		return
	}
	http.NotFound(w, r)
}
`)
	got := round4Index(spec)
	require.NotContains(t, got, "GET /items/admin/{id}")
	require.Contains(t, got, "GET /items/{id}")
	require.Equal(t, "a(?:.)+", round4ParamPattern(got["GET /items/{id}"], "id"))
	joined := strings.Join(spec.Warnings, "\n")
	require.Contains(t, joined, "route is broader than the prefix guard")
}

func TestIssue89_DispatchDotStarLikePlusSpecializes(t *testing.T) {
	spec := extractRound4(t, `package main
import (
	"net/http"
	"regexp"
	"strings"
)

var re = regexp.MustCompile(`+"`"+`^/items/.+$`+"`"+`)

func main() { http.HandleFunc("/", handle) }
func handle(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/items/admin/") && re.MatchString(r.URL.Path) {
		w.WriteHeader(http.StatusOK)
		return
	}
	http.NotFound(w, r)
}
`)
	got := round4Index(spec)
	require.Contains(t, got, "GET /items/admin/{id}")
	require.NotContains(t, got, "GET /items/{id}")
	require.True(t, gorillaSegmentMatches(round4ParamPattern(got["GET /items/admin/{id}"], "id"), ""))
	joined := strings.Join(spec.Warnings, "\n")
	require.NotContains(t, joined, "broader than the prefix guard")
}

func TestIssue89_UnicodePatternUnsatisfiablePrefix(t *testing.T) {
	t.Parallel()
	_, _, ok := intersectPrefixAndPathEq("/items/admin/", `/items/{id:[\u00e9-\u00ea]+}`)
	require.False(t, ok)

	matches, known := gorillaSegmentMatchesKnown(`[\u00e9-\u00ea]+`, "admin")
	require.True(t, known)
	require.False(t, matches)

	matches, known = gorillaSegmentMatchesKnown(`[\u00e9-\u00ea]+`, "é")
	require.True(t, known)
	require.True(t, matches)
}

func TestIssue89_UnknownSegmentMatchIsBroader(t *testing.T) {
	t.Parallel()
	kept, warn, ok := intersectPrefixAndPathEq("/items/admin/", "/items/{id:*}")
	require.True(t, ok)
	require.Contains(t, warn, "route is broader than the prefix guard")
	require.Equal(t, "/items/{id:*}", kept)

	require.True(t, paramMatchesAcrossSlashes(`*`))
	_, known := gorillaSegmentMatchesKnown(`*`, "admin")
	require.False(t, known)
}

func TestIssue89_DispatchUnicodePrefixUnsatisfiable(t *testing.T) {
	spec := extractRound4(t, `package main
import (
	"net/http"
	"regexp"
	"strings"
)

var re = regexp.MustCompile(`+"`"+`^/items/[éê]+$`+"`"+`)

func main() { http.HandleFunc("/", handle) }
func handle(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/items/admin/") && re.MatchString(r.URL.Path) {
		w.WriteHeader(http.StatusOK)
		return
	}
	http.NotFound(w, r)
}
`)
	got := round4Index(spec)
	require.NotContains(t, got, "GET /items/admin/{id}")
	require.NotContains(t, got, "GET /items/{id}")
	joined := strings.Join(spec.Warnings, "\n")
	require.Contains(t, joined, "unsatisfiable path and prefix conjunction")
}

func TestIssue89_InteriorBeginTextFailsConversion(t *testing.T) {
	t.Parallel()
	_, ok := regexToGorillaPaths(`^/foo^bar$`, "re")
	require.False(t, ok)

	paths, ok, partial := regexToGorillaPathsDetail(`^/(x|^y)$`, "re")
	require.True(t, ok)
	require.True(t, partial)
	require.Equal(t, []string{"/x"}, paths)
	require.Equal(t, "skipped regex alternative", regexPartialWarn(`^/(x|^y)$`))

	paths, ok = regexToGorillaPaths(`^/foo$`, "re")
	require.True(t, ok)
	require.Equal(t, []string{"/foo"}, paths)

	paths, ok, partial = regexToGorillaPathsDetail(`(?m)^/foo$`, "re")
	require.True(t, ok)
	require.True(t, partial)
	require.Equal(t, []string{"/foo{path:.*}"}, paths)
	require.Equal(t, "regex not anchored at start", regexPartialWarn(`(?m)^/foo$`))

	paths, ok = regexToGorillaPaths(`(^/foo|^/bar)$`, "re")
	require.True(t, ok)
	require.ElementsMatch(t, []string{"/foo", "/bar"}, paths)
}

func TestIssue89_DispatchInteriorCaretNoWrongRoute(t *testing.T) {
	spec := extractRound4(t, `package main
import (
	"net/http"
	"regexp"
)

var re = regexp.MustCompile(`+"`"+`^/foo^bar$`+"`"+`)

func main() { http.HandleFunc("/", handle) }
func handle(w http.ResponseWriter, r *http.Request) {
	if re.MatchString(r.URL.Path) {
		w.WriteHeader(http.StatusOK)
		return
	}
	http.NotFound(w, r)
}
`)
	got := round4Index(spec)
	require.NotContains(t, got, "GET /foobar")
	require.NotContains(t, got, "GET /foo")
	joined := strings.Join(spec.Warnings, "\n")
	require.Contains(t, joined, "could not convert regex MatchString dispatch")
}

func TestIssue89_DispatchInteriorCaretInAltNoSpuriousY(t *testing.T) {
	spec := extractRound4(t, `package main
import (
	"net/http"
	"regexp"
)

var re = regexp.MustCompile(`+"`"+`^/(x|^y)$`+"`"+`)

func main() { http.HandleFunc("/", handle) }
func handle(w http.ResponseWriter, r *http.Request) {
	if re.MatchString(r.URL.Path) {
		w.WriteHeader(http.StatusOK)
		return
	}
	http.NotFound(w, r)
}
`)
	got := round4Index(spec)
	require.Contains(t, got, "GET /x")
	require.NotContains(t, got, "GET /y")
	joined := strings.Join(spec.Warnings, "\n")
	require.Contains(t, joined, "skipped regex alternative")
}

func TestIssue89_NtfyShapesStillConvert(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		pattern, varName string
	}{
		{`^/[-_A-Za-z0-9]{1,64}$`, "topicPathRegex"},
		{`^/[-_A-Za-z0-9]{1,64}(,[-_A-Za-z0-9]{1,64})*/sse$`, "ssePathRegex"},
		{`^/file/([-_A-Za-z0-9]{1,64})(?:\.[A-Za-z0-9]{1,16})?$`, "fileRegex"},
		{`^/docs(|/.*)$`, "docsRegex"},
		{`/v1/account/reservation/([-_A-Za-z0-9]{1,64})$`, "apiAccountReservationSingleRegex"},
	} {
		got, ok := regexToGorillaPaths(tc.pattern, tc.varName)
		require.True(t, ok, "pattern %s", tc.pattern)
		require.NotEmpty(t, got, "pattern %s", tc.pattern)
	}
}

func TestIssue89_OpEndLineIsPartial(t *testing.T) {
	t.Parallel()
	paths, ok, partial := regexToGorillaPathsDetail(`^/foo(?m)$`, "re")
	require.True(t, ok)
	require.True(t, partial)
	require.Equal(t, []string{"/foo{path:.*}"}, paths)
	require.Equal(t, "regex uses multiline end assertion", regexPartialWarn(`^/foo(?m)$`))

	exact, eOK, ePartial := regexToGorillaPathsDetail(`^/foo$`, "re")
	require.True(t, eOK)
	require.False(t, ePartial)
	require.Equal(t, []string{"/foo"}, exact)
}

func TestIssue89_DispatchOpEndLineWarns(t *testing.T) {
	spec := extractRound4(t, `package main
import (
	"net/http"
	"regexp"
)

var re = regexp.MustCompile(`+"`"+`^/foo(?m)$`+"`"+`)

func main() { http.HandleFunc("/", handle) }
func handle(w http.ResponseWriter, r *http.Request) {
	if re.MatchString(r.URL.Path) {
		w.WriteHeader(http.StatusOK)
		return
	}
	http.NotFound(w, r)
}
`)
	got := round4Index(spec)
	require.Contains(t, got, "GET /foo{path}")
	require.NotContains(t, got, "GET /foo")
	joined := strings.Join(spec.Warnings, "\n")
	require.Contains(t, joined, "regex uses multiline end assertion")
}
