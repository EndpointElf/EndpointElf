package extract

import (
	"os"
	"path/filepath"
	"regexp/syntax"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func extractRound4(t *testing.T, src string) *Spec {
	t.Helper()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/r4\n\ngo 1.22\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "main.go"), []byte(src), 0o644))
	spec, err := Extract([]string{dir}, Options{Engine: "stdlib"})
	require.NoError(t, err)
	require.NotNil(t, spec)
	return spec
}

func round4Index(spec *Spec) map[string]Route {
	out := make(map[string]Route, len(spec.Routes))
	for _, r := range spec.Routes {
		out[r.Method+" "+r.Path] = r
	}
	return out
}

func round4ParamPattern(r Route, name string) string {
	for _, p := range r.Params {
		if p.In == InPath && p.Name == name {
			return p.Pattern
		}
	}
	return ""
}

func TestPR77R4_InheritedMethodsIntersectExclusion(t *testing.T) {
	spec := extractRound4(t, `package main
import (
	"net/http"
	"regexp"
)

var re = regexp.MustCompile(`+"`"+`^/items/([0-9]+)$`+"`"+`)

func main() { http.HandleFunc("/", handle) }
func handle(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		if r.Method != http.MethodPost {
			if re.MatchString(r.URL.Path) {
				w.WriteHeader(http.StatusOK)
				return
			}
		}
	}
	http.NotFound(w, r)
}
`)
	got := round4Index(spec)
	require.Contains(t, got, "GET /items/{id}")
	for _, m := range []string{"CONNECT", "DELETE", "HEAD", "OPTIONS", "PATCH", "PUT", "TRACE", "POST"} {
		require.NotContains(t, got, m+" /items/{id}")
	}
}

func TestPR77R4_InheritedMethodsIntersectExclusionLiteral(t *testing.T) {
	spec := extractRound4(t, `package main
import "net/http"

func main() { http.HandleFunc("/", handle) }
func handle(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		if r.Method != http.MethodPost {
			if r.URL.Path == "/items/1" {
				w.WriteHeader(http.StatusOK)
				return
			}
		}
	}
	http.NotFound(w, r)
}
`)
	got := round4Index(spec)
	require.Contains(t, got, "GET /items/1")
	for _, m := range []string{"CONNECT", "DELETE", "HEAD", "OPTIONS", "PATCH", "PUT", "TRACE", "POST"} {
		require.NotContains(t, got, m+" /items/1")
	}
}

func TestPR77R4_UnconvertedRegexInheritsIntersectedMethods(t *testing.T) {
	spec := extractRound4(t, `package main
import (
	"net/http"
	"os"
	"regexp"
)

var bad = regexp.MustCompile(os.Getenv("EED_BAD_RE"))

func main() { http.HandleFunc("/", handle) }
func handle(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		if r.Method != http.MethodPost {
			if bad.MatchString(r.URL.Path) {
				if r.URL.Path == "/health" {
					w.WriteHeader(http.StatusOK)
					return
				}
			}
		}
	}
	http.NotFound(w, r)
}
`)
	got := round4Index(spec)
	require.Contains(t, got, "GET /health")
	for _, m := range []string{"CONNECT", "DELETE", "HEAD", "OPTIONS", "PATCH", "PUT", "TRACE", "POST"} {
		require.NotContains(t, got, m+" /health")
	}
}

func TestPR77R4_EmptyInheritedExclusionUnchanged(t *testing.T) {
	spec := extractRound4(t, `package main
import (
	"net/http"
	"regexp"
)

var re = regexp.MustCompile(`+"`"+`^/items/([0-9]+)$`+"`"+`)

func main() { http.HandleFunc("/", handle) }
func handle(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		if re.MatchString(r.URL.Path) {
			w.WriteHeader(http.StatusOK)
			return
		}
	}
	http.NotFound(w, r)
}
`)
	got := round4Index(spec)
	require.Contains(t, got, "GET /items/{id}")
	require.NotContains(t, got, "POST /items/{id}")
	require.Contains(t, got, "PUT /items/{id}")
	require.Contains(t, got, "DELETE /items/{id}")
}

func TestPR77R4_NestedPostUnderNeqPostStillAbsent(t *testing.T) {
	spec := extractRound4(t, `package main
import (
	"net/http"
	"regexp"
)

var re = regexp.MustCompile(`+"`"+`^/items/([0-9]+)$`+"`"+`)

func main() { http.HandleFunc("/", handle) }
func handle(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		if r.Method == http.MethodPost && re.MatchString(r.URL.Path) {
			w.WriteHeader(http.StatusOK)
			return
		}
	}
	http.NotFound(w, r)
}
`)
	got := round4Index(spec)
	require.NotContains(t, got, "POST /items/{id}")
}

func TestPR77R4_RegexpAnchoredAtStart_OpBeginLine(t *testing.T) {
	t.Parallel()
	parse := func(pat string) *syntax.Regexp {
		t.Helper()
		re, err := syntax.Parse(pat, syntax.Perl)
		require.NoError(t, err)
		return re
	}
	require.True(t, regexpAnchoredAtStart(parse(`^/foo$`)))
	require.True(t, regexpAnchoredAtStart(parse(`\A/foo\z`)))
	require.False(t, regexpAnchoredAtStart(parse(`(?m)^/foo$`)))
	require.True(t, regexpAnchoredAtStart(parse(`^/foo(?m)$`)))
	require.True(t, regexpAnchoredAtStart(parse(`(?m)\A/foo$`)))
	require.False(t, regexpAnchoredAtStart(parse(`/foo$`)))
}

func TestPR77R4_RegexToGorillaPaths_MultilineAnchors(t *testing.T) {
	t.Parallel()
	exact, ok, partial := regexToGorillaPathsDetail(`^/foo$`, "re")
	require.True(t, ok)
	require.False(t, partial)
	require.Equal(t, []string{"/foo"}, exact)

	z, zOK, zPartial := regexToGorillaPathsDetail(`\A/foo\z`, "re")
	require.True(t, zOK)
	require.False(t, zPartial)
	require.Equal(t, []string{"/foo"}, z)

	mStart, mOK, mPartial := regexToGorillaPathsDetail(`(?m)^/foo$`, "re")
	require.True(t, mOK)
	require.True(t, mPartial)
	require.Equal(t, []string{"/foo{path:.*}"}, mStart)

	mEnd, eOK, ePartial := regexToGorillaPathsDetail(`^/foo(?m)$`, "re")
	require.True(t, eOK)
	require.False(t, ePartial)
	require.Equal(t, []string{"/foo{path:.*}"}, mEnd)

	mBothEnd, bOK, _ := regexToGorillaPathsDetail(`(?m)\A/foo$`, "re")
	require.True(t, bOK)
	require.Equal(t, []string{"/foo{path:.*}"}, mBothEnd)
}

func TestPR77R4_DispatchMultilineCaretIsPartial(t *testing.T) {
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
	require.NotContains(t, got, "GET /foo")
	require.Contains(t, got, "GET /foo{path}")
	joined := strings.Join(spec.Warnings, "\n")
	require.Contains(t, joined, "regex not anchored at start")
}

func TestPR77R4_DispatchNonMultilineDollarUnchanged(t *testing.T) {
	spec := extractRound4(t, `package main
import (
	"net/http"
	"regexp"
)

var re = regexp.MustCompile(`+"`"+`^/foo$`+"`"+`)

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
	require.NotContains(t, got, "GET /foo{path}")
}

func TestPR77R4_PrefixAndRegexNarrowsTemplate(t *testing.T) {
	spec := extractRound4(t, `package main
import (
	"net/http"
	"regexp"
	"strings"
)

var grpRe = regexp.MustCompile(`+"`"+`^/items/([a-z]+)/([0-9]+)$`+"`"+`)

func main() { http.HandleFunc("/", handle) }
func handle(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/items/admin/") && grpRe.MatchString(r.URL.Path) {
		w.WriteHeader(http.StatusOK)
		return
	}
	http.NotFound(w, r)
}
`)
	got := round4Index(spec)
	require.Contains(t, got, "GET /items/admin/{path}")
	require.NotContains(t, got, "GET /items/{id}/{path}")
	require.Equal(t, "[0-9]+", round4ParamPattern(got["GET /items/admin/{path}"], "path"))
	joined := strings.Join(spec.Warnings, "\n")
	require.NotContains(t, joined, "broader than the prefix guard")
}

func TestPR77R4_PrefixAndRegexUnsatisfiableDropped(t *testing.T) {
	spec := extractRound4(t, `package main
import (
	"net/http"
	"regexp"
	"strings"
)

var grpRe = regexp.MustCompile(`+"`"+`^/items/([a-z]+)/([0-9]+)$`+"`"+`)

func main() { http.HandleFunc("/", handle) }
func handle(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/items/ADMIN/") && grpRe.MatchString(r.URL.Path) {
		w.WriteHeader(http.StatusOK)
		return
	}
	http.NotFound(w, r)
}
`)
	got := round4Index(spec)
	require.NotContains(t, got, "GET /items/{id}/{path}")
	require.NotContains(t, got, "GET /items/ADMIN/{path}")
	joined := strings.Join(spec.Warnings, "\n")
	require.Contains(t, joined, "unsatisfiable path and prefix conjunction")
}

func TestPR77R4_PrefixMidSegmentWarnsBroader(t *testing.T) {
	spec := extractRound4(t, `package main
import (
	"net/http"
	"regexp"
	"strings"
)

var grpRe = regexp.MustCompile(`+"`"+`^/items/([a-z]+)/([0-9]+)$`+"`"+`)

func main() { http.HandleFunc("/", handle) }
func handle(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/items/ad") && grpRe.MatchString(r.URL.Path) {
		w.WriteHeader(http.StatusOK)
		return
	}
	http.NotFound(w, r)
}
`)
	got := round4Index(spec)
	require.Contains(t, got, "GET /items/{id}/{path}")
	joined := strings.Join(spec.Warnings, "\n")
	require.Contains(t, joined, "route is broader than the prefix guard")
}

func TestPR77R4_PrefixOnlyHasPrefixUnchanged(t *testing.T) {
	spec := extractRound4(t, `package main
import (
	"net/http"
	"strings"
)

func main() { http.HandleFunc("/", handle) }
func handle(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/v1/files/") {
		w.WriteHeader(http.StatusOK)
		return
	}
	http.NotFound(w, r)
}
`)
	got := round4Index(spec)
	require.Contains(t, got, "GET /v1/files/{path}")
}

func TestPR77R4_PrefixCatchAllTail(t *testing.T) {
	spec := extractRound4(t, `package main
import (
	"net/http"
	"regexp"
	"strings"
)

var restRe = regexp.MustCompile(`+"`"+`^/items/(.*)$`+"`"+`)

func main() { http.HandleFunc("/", handle) }
func handle(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/items/admin/") && restRe.MatchString(r.URL.Path) {
		w.WriteHeader(http.StatusOK)
		return
	}
	http.NotFound(w, r)
}
`)
	got := round4Index(spec)
	require.Contains(t, got, "GET /items/admin/{id}")
	require.NotContains(t, got, "GET /items/{id}")
	require.True(t, gorillaSegmentMatches(round4ParamPattern(got["GET /items/admin/{id}"], "id"), "extra/tail"))
}

func TestPR77R4_IntersectPrefixAndPathEq(t *testing.T) {
	t.Parallel()
	kept, warn, ok := intersectPrefixAndPathEq("/items/admin/", "/items/{id:[a-z]+}/{path:[0-9]+}")
	require.True(t, ok)
	require.Empty(t, warn)
	require.Equal(t, "/items/admin/{path:[0-9]+}", kept)

	kept, warn, ok = intersectPrefixAndPathEq("/items/", "/items/{id:[a-z]+}/{path:[0-9]+}")
	require.True(t, ok)
	require.Empty(t, warn)
	require.Equal(t, "/items/{id:[a-z]+}/{path:[0-9]+}", kept)

	_, warn, ok = intersectPrefixAndPathEq("/items/ad", "/items/{id:[a-z]+}/{path:[0-9]+}")
	require.True(t, ok)
	require.Contains(t, warn, "broader than the prefix guard")

	_, _, ok = intersectPrefixAndPathEq("/items/ADMIN/", "/items/{id:[a-z]+}/{path:[0-9]+}")
	require.False(t, ok)

	kept, warn, ok = intersectPrefixAndPathEq("/items/admin/", "/items/admin/123")
	require.True(t, ok)
	require.Empty(t, warn)
	require.Equal(t, "/items/admin/123", kept)

	_, _, ok = intersectPrefixAndPathEq("/other/", "/items/admin/123")
	require.False(t, ok)

	kept, warn, ok = intersectPrefixAndPathEq("/items/admin/", "/items/{path:.*}")
	require.True(t, ok)
	require.Empty(t, warn)
	require.Equal(t, "/items/admin/{path:.*}", kept)

	kept, warn, ok = intersectPrefixAndPathEq("/items/admin/", "/items/{id:(?:.)*}")
	require.True(t, ok)
	require.Empty(t, warn)
	require.Equal(t, "/items/admin/{id:(?:.)*}", kept)
}

func TestPR77R4_MergeWarnsWhenTwoPathParamsDiffer(t *testing.T) {
	spec := extractRound4(t, `package main
import (
	"net/http"
	"regexp"
)

var aRe = regexp.MustCompile(`+"`"+`^/p/([a-z]+)/([0-9]+)$`+"`"+`)
var bRe = regexp.MustCompile(`+"`"+`^/p/([0-9]+)/([a-z]+)$`+"`"+`)

func main() { http.HandleFunc("/", handle) }
func handle(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet && aRe.MatchString(r.URL.Path) {
		w.WriteHeader(http.StatusOK)
		return
	}
	if r.Method == http.MethodGet && bRe.MatchString(r.URL.Path) {
		w.WriteHeader(http.StatusOK)
		return
	}
	http.NotFound(w, r)
}
`)
	got := round4Index(spec)
	require.Contains(t, got, "GET /p/{id}/{path}")
	idPat := round4ParamPattern(got["GET /p/{id}/{path}"], "id")
	pathPat := round4ParamPattern(got["GET /p/{id}/{path}"], "path")
	require.Contains(t, idPat, "[a-z]+")
	require.Contains(t, idPat, "[0-9]+")
	require.Contains(t, pathPat, "[a-z]+")
	require.Contains(t, pathPat, "[0-9]+")
	joined := strings.Join(spec.Warnings, "\n")
	require.Contains(t, joined, "merged routes constrain multiple path parameters together")
}

func TestPR77R4_MergeNoWarnWhenOnePathParamDiffers(t *testing.T) {
	spec := extractRound4(t, `package main
import (
	"net/http"
	"regexp"
)

var numRe = regexp.MustCompile(`+"`"+`^/users/([0-9]+)$`+"`"+`)
var wordRe = regexp.MustCompile(`+"`"+`^/users/([a-z]+)$`+"`"+`)

func main() { http.HandleFunc("/", handle) }
func handle(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet && numRe.MatchString(r.URL.Path) {
		w.WriteHeader(http.StatusOK)
		return
	}
	if r.Method == http.MethodGet && wordRe.MatchString(r.URL.Path) {
		w.WriteHeader(http.StatusOK)
		return
	}
	http.NotFound(w, r)
}
`)
	got := round4Index(spec)
	require.Contains(t, got, "GET /users/{id}")
	joined := strings.Join(spec.Warnings, "\n")
	require.NotContains(t, joined, "merged routes constrain multiple path parameters together")
}

func TestPR77R4_MergeNoWarnWhenPathParamsEqual(t *testing.T) {
	spec := extractRound4(t, `package main
import (
	"net/http"
	"regexp"
)

var aRe = regexp.MustCompile(`+"`"+`^/p/([a-z]+)/([0-9]+)$`+"`"+`)
var bRe = regexp.MustCompile(`+"`"+`^/p/([a-z]+)/([0-9]+)$`+"`"+`)

func main() { http.HandleFunc("/", handle) }
func handle(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet && aRe.MatchString(r.URL.Path) {
		w.WriteHeader(http.StatusOK)
		return
	}
	if r.Method == http.MethodGet && bRe.MatchString(r.URL.Path) {
		w.WriteHeader(http.StatusCreated)
		return
	}
	http.NotFound(w, r)
}
`)
	got := round4Index(spec)
	require.Contains(t, got, "GET /p/{id}/{path}")
	joined := strings.Join(spec.Warnings, "\n")
	require.NotContains(t, joined, "merged routes constrain multiple path parameters together")
}

func TestPR77R4_IndependentPathParamUnionWarningHelper(t *testing.T) {
	t.Parallel()
	a := []Param{
		{Name: "id", In: InPath, Pattern: "[a-z]+"},
		{Name: "path", In: InPath, Pattern: "[0-9]+"},
	}
	b := []Param{
		{Name: "id", In: InPath, Pattern: "[0-9]+"},
		{Name: "path", In: InPath, Pattern: "[a-z]+"},
	}
	require.Equal(t, independentPathParamUnionMsg, independentPathParamUnionWarning(a, b))

	one := []Param{{Name: "id", In: InPath, Pattern: "[0-9]+"}}
	oneB := []Param{{Name: "id", In: InPath, Pattern: "[a-z]+"}}
	require.Empty(t, independentPathParamUnionWarning(one, oneB))

	eq := []Param{
		{Name: "id", In: InPath, Pattern: "[a-z]+"},
		{Name: "path", In: InPath, Pattern: "[0-9]+"},
	}
	require.Empty(t, independentPathParamUnionWarning(eq, eq))

	hdr := []Param{
		{Name: "id", In: InPath, Pattern: "[a-z]+"},
		{Name: "X-A", In: InHeader, Pattern: "v1"},
	}
	hdrB := []Param{
		{Name: "id", In: InPath, Pattern: "[0-9]+"},
		{Name: "X-A", In: InHeader, Pattern: "v2"},
	}
	require.Empty(t, independentPathParamUnionWarning(hdr, hdrB))
}

func TestPR77R4_NtfyRegexMergeWarning(t *testing.T) {
	spec, err := Extract([]string{filepath.Join("testdata", "stdlib", "dispatchregex")}, Options{Engine: "stdlib"})
	require.NoError(t, err)
	joined := strings.Join(spec.Warnings, "\n")
	t.Logf("dispatchregex independent-param-union warning present: %v", strings.Contains(joined, "constrain multiple path parameters together"))

	ntfy, err := Extract([]string{filepath.Join("testdata", "stdlib", "ntfyreal")}, Options{Engine: "stdlib"})
	require.NoError(t, err)
	ntfyJoined := strings.Join(ntfy.Warnings, "\n")
	t.Logf("ntfyreal independent-param-union warning present: %v", strings.Contains(ntfyJoined, "constrain multiple path parameters together"))
}
