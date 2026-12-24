package extract

import (
	"regexp/syntax"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPR90R2_UnsupportedAltDroppedBeforeExpandLimit(t *testing.T) {
	t.Parallel()
	// 16 letters x surviving "x" = 16, which fits; the ^y branch must
	// not count toward maxRegexPathExpand.
	paths, ok, partial := regexToGorillaPathsDetail(`^/([a-p])(x|^y)$`, "re")
	require.True(t, ok)
	require.True(t, partial)
	want := make([]string, 0, 16)
	for r := 'a'; r <= 'p'; r++ {
		want = append(want, "/"+string(r)+"x")
	}
	require.Equal(t, want, paths)
	require.Equal(t, "skipped regex alternative", regexPartialWarn(`^/([a-p])(x|^y)$`))

	_, ok = regexToGorillaPaths(`^/([a-p])(x|^y)`, "re")
	require.True(t, ok)

	// 16 x 2 real routes still exceeds the limit.
	_, ok, partial = regexToGorillaPathsDetail(`^/([a-p])(x|y)$`, "re")
	require.False(t, ok)
	require.False(t, partial)

	_, ok, partial = regexToGorillaPathsDetail(`^/([a-p])(^x|^y)$`, "re")
	require.False(t, ok)
	require.True(t, partial)
}

func TestPR90R2_InteriorBeginAfterEmptyablePrefix(t *testing.T) {
	t.Parallel()
	cases := []struct {
		pattern string
		want    []string
	}{
		{`^(a)?^/foo$`, []string{"/foo"}},
		{`^(a|)^/foo$`, []string{"/foo"}},
		{`^(/a)?^/x$`, []string{"/x"}},
		{`(a?)^/foo$`, []string{"/foo"}},
	}
	for _, tc := range cases {
		t.Run(tc.pattern, func(t *testing.T) {
			paths, ok, partial := regexToGorillaPathsDetail(tc.pattern, "re")
			require.True(t, ok)
			require.True(t, partial)
			require.Equal(t, tc.want, paths)
			require.Equal(t, "skipped regex alternative", regexPartialWarn(tc.pattern))
			for _, p := range paths {
				require.NotContains(t, p, "/a/")
				require.NotEqual(t, "/a/foo", p)
				require.NotEqual(t, "/a/x", p)
			}
		})
	}

	_, ok := regexToGorillaPaths(`^/foo^bar$`, "re")
	require.False(t, ok)

	paths, ok, partial := regexToGorillaPathsDetail(`^/(x|^y)$`, "re")
	require.True(t, ok)
	require.True(t, partial)
	require.Equal(t, []string{"/x"}, paths)
}

func TestPR90R2_OptionalLeadingCaretIsAnchored(t *testing.T) {
	t.Parallel()
	parse := func(pat string) *syntax.Regexp {
		t.Helper()
		re, err := syntax.Parse(pat, syntax.Perl)
		require.NoError(t, err)
		return re
	}
	require.True(t, regexpAnchoredAtStart(parse(`(^)?^/foo$`)))
	require.True(t, regexpAnchoredAtStart(parse(`^/foo$`)))
	require.False(t, regexpAnchoredAtStart(parse(`(?m)^/foo$`)))
	require.False(t, regexpAnchoredAtStart(parse(`(^)?/foo$`)))

	paths, ok, partial := regexToGorillaPathsDetail(`(^)?^/foo$`, "re")
	require.True(t, ok)
	require.False(t, partial)
	require.Equal(t, []string{"/foo"}, paths)
	require.NotEqual(t, "regex not anchored at start", regexPartialWarn(`(^)?^/foo$`))

	mStart, mOK, mPartial := regexToGorillaPathsDetail(`(?m)^/foo$`, "re")
	require.True(t, mOK)
	require.True(t, mPartial)
	require.Equal(t, []string{"/foo{path:.*}"}, mStart)
	require.Equal(t, "regex not anchored at start", regexPartialWarn(`(?m)^/foo$`))
}

func TestPR90R2_DispatchUnsupportedAltWithinLimit(t *testing.T) {
	spec := extractRound4(t, `package main
import (
	"net/http"
	"regexp"
)

var re = regexp.MustCompile(`+"`"+`^/([a-p])(x|^y)$`+"`"+`)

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
	for r := 'a'; r <= 'p'; r++ {
		require.Contains(t, got, "GET /"+string(r)+"x")
		require.NotContains(t, got, "GET /"+string(r)+"y")
	}
	joined := strings.Join(spec.Warnings, "\n")
	require.Contains(t, joined, "skipped regex alternative")
}

func TestPR90R2_DispatchRealExpandLimitStillFails(t *testing.T) {
	spec := extractRound4(t, `package main
import (
	"net/http"
	"regexp"
)

var re = regexp.MustCompile(`+"`"+`^/([a-p])(x|y)$`+"`"+`)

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
	require.NotContains(t, got, "GET /ax")
	require.NotContains(t, got, "GET /ay")
	joined := strings.Join(spec.Warnings, "\n")
	require.Contains(t, joined, "could not convert regex MatchString dispatch")
}

func TestPR90R2_DispatchEmptyablePrefixCaret(t *testing.T) {
	spec := extractRound4(t, `package main
import (
	"net/http"
	"regexp"
)

var re = regexp.MustCompile(`+"`"+`^(a)?^/foo$`+"`"+`)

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
	require.Contains(t, got, "GET /foo")
	require.NotContains(t, got, "GET /a/foo")
	joined := strings.Join(spec.Warnings, "\n")
	require.Contains(t, joined, "skipped regex alternative")
}

func TestPR90R2_DispatchOptionalLeadingCaretNoSpuriousUnanchored(t *testing.T) {
	spec := extractRound4(t, `package main
import (
	"net/http"
	"regexp"
)

var re = regexp.MustCompile(`+"`"+`(^)?^/foo$`+"`"+`)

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
	require.Contains(t, got, "GET /foo")
	joined := strings.Join(spec.Warnings, "\n")
	require.NotContains(t, joined, "regex not anchored at start")
}

func TestPR90R2_DispatchMultilineCaretStillPartial(t *testing.T) {
	spec := extractRound4(t, `package main
import (
	"net/http"
	"regexp"
)

var re = regexp.MustCompile(`+"`"+`(?m)^/foo$`+"`"+`)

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
	joined := strings.Join(spec.Warnings, "\n")
	require.Contains(t, joined, "regex not anchored at start")
}

func TestPR90R2_BarePrefixPlusTailUnchanged(t *testing.T) {
	t.Parallel()
	kept, warn, ok := intersectPrefixAndPathEq("/items/admin/", "/items/{id:.+}")
	require.True(t, ok)
	require.Empty(t, warn)
	require.Equal(t, "/items/admin/{id:.*}", kept)
}
