package extract

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPR90R1_ParamMatchesAcrossSlashesAnySlash(t *testing.T) {
	t.Parallel()
	require.True(t, paramMatchesAcrossSlashes(`[^bé]+`))
	require.True(t, paramMatchesAcrossSlashes(`[^b\u00e9]+`))
	require.False(t, paramMatchesAcrossSlashes(`[a-z]+`))
	require.False(t, paramMatchesAcrossSlashes(`[0-9]+`))
	require.False(t, paramMatchesAcrossSlashes(`[^/]+`))
	require.True(t, paramMatchesAcrossSlashes(`.+`))
	require.True(t, paramMatchesAcrossSlashes(`*`))

	kept, warn, ok := intersectPrefixAndPathEq("/items/admin/", `/items/{id:[^bé]+}`)
	require.True(t, ok)
	require.Contains(t, warn, "route is broader than the prefix guard")
	require.Equal(t, `/items/{id:[^bé]+}`, kept)

	kept, warn, ok = intersectPrefixAndPathEq("/items/admin/", `/items/{id:[^b\u00e9]+}`)
	require.True(t, ok)
	require.Contains(t, warn, "route is broader than the prefix guard")
	require.Equal(t, `/items/{id:[^b\u00e9]+}`, kept)

	kept, warn, ok = intersectPrefixAndPathEq("/items/admin/", "/items/{id:[a-z]+}/{path:[0-9]+}")
	require.True(t, ok)
	require.Empty(t, warn)
	require.Equal(t, "/items/admin/{path:[0-9]+}", kept)
}

func TestPR90R1_DispatchNegatedClassSlashSpanningKeepsOriginal(t *testing.T) {
	spec := extractRound4(t, `package main
import (
	"net/http"
	"regexp"
	"strings"
)

var re = regexp.MustCompile(`+"`"+`^/items/[^bé]+$`+"`"+`)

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
	require.Equal(t, `[^b\u00e9]+`, round4ParamPattern(got["GET /items/{id}"], "id"))
	joined := strings.Join(spec.Warnings, "\n")
	require.Contains(t, joined, "route is broader than the prefix guard")
	require.NotContains(t, joined, "unsatisfiable path and prefix conjunction")
}

func TestPR90R1_PlusTailRelaxesAfterNonEmptyPrefix(t *testing.T) {
	t.Parallel()
	kept, warn, ok := intersectPrefixAndPathEq("/items/admin/", "/items/{id:.+}")
	require.True(t, ok)
	require.Empty(t, warn)
	require.Equal(t, "/items/admin/{id:.*}", kept)
	require.True(t, gorillaSegmentMatches(".*", ""))

	kept, warn, ok = intersectPrefixAndPathEq("/items/", "/items/{id:.+}")
	require.True(t, ok)
	require.Empty(t, warn)
	require.Equal(t, "/items/{id:.+}", kept)

	kept, warn, ok = intersectPrefixAndPathEq("/items/admin/", "/items/{id:(?:.)+}")
	require.True(t, ok)
	require.Empty(t, warn)
	require.Equal(t, "/items/admin/{id:(?:.)*}", kept)

	kept, warn, ok = intersectPrefixAndPathEq("/items/admin/", "/items/{id:.*}")
	require.True(t, ok)
	require.Empty(t, warn)
	require.Equal(t, "/items/admin/{id:.*}", kept)
}

func TestPR90R1_DispatchPlusTailCoversBarePrefix(t *testing.T) {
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
	pat := round4ParamPattern(got["GET /items/admin/{id}"], "id")
	require.Equal(t, "(?:.)*", pat)
	require.True(t, gorillaSegmentMatches(pat, ""))
	require.True(t, gorillaSegmentMatches(pat, "x"))
	require.True(t, gorillaSegmentMatches(pat, "extra/tail"))
}

func TestPR90R1_OptionalBeginTextKeepsAtStart(t *testing.T) {
	t.Parallel()
	paths, ok := regexToGorillaPaths(`(^)?^/foo$`, "re")
	require.True(t, ok)
	require.Equal(t, []string{"/foo"}, paths)

	paths, ok = regexToGorillaPaths(`(^)^/foo$`, "re")
	require.True(t, ok)
	require.Equal(t, []string{"/foo"}, paths)

	_, ok = regexToGorillaPaths(`^a^/foo$`, "re")
	require.False(t, ok)
}

func TestPR90R1_InteriorBeginTextSkipsOnlyThatAlternative(t *testing.T) {
	t.Parallel()
	paths, ok, partial := regexToGorillaPathsDetail(`^/(x|^y)$`, "re")
	require.True(t, ok)
	require.True(t, partial)
	require.Equal(t, []string{"/x"}, paths)

	_, ok = regexToGorillaPaths(`^/foo^bar$`, "re")
	require.False(t, ok)

	_, ok = regexToGorillaPaths(`^/(^x|^y)$`, "re")
	require.False(t, ok)
}

func TestPR90R1_DispatchInteriorCaretKeepsSibling(t *testing.T) {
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
