package extract

import (
	"go/ast"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPR77_MergeParamsCombinesPatterns(t *testing.T) {
	t.Parallel()
	dst := []Param{{Name: "id", In: InPath, Pattern: "[0-9]+", Schema: &Schema{Type: "string", Pattern: "^(?:[0-9]+)$"}}}
	src := []Param{{Name: "id", In: InPath, Pattern: "[a-z]+", Schema: &Schema{Type: "string", Pattern: "^(?:[a-z]+)$"}}}
	got := mergeParams(dst, src)
	require.Len(t, got, 1)
	require.Equal(t, "(?:[0-9]+)|(?:[a-z]+)", got[0].Pattern)
	require.Equal(t, "^(?:(?:[0-9]+)|(?:[a-z]+))$", got[0].Schema.Pattern)
}

func TestPR77_RegexToGorillaPaths_SkippedAlternative(t *testing.T) {
	t.Parallel()
	paths, ok, partial := regexToGorillaPathsDetail(`^/(health|jobs:run)$`, "re")
	require.True(t, ok)
	require.True(t, partial)
	require.Equal(t, []string{"/health"}, paths)
}

func TestPR77_RegexToGorillaPaths_MissingEndAnchor(t *testing.T) {
	t.Parallel()
	paths, ok := regexToGorillaPaths(`^/static/`, "staticRe")
	require.True(t, ok)
	require.Equal(t, []string{"/static/{path}"}, paths)
}

func TestPR77_RegexToGorillaPaths_FoldCaseRejected(t *testing.T) {
	t.Parallel()
	_, ok := regexToGorillaPaths(`(?i)^/health$`, "re")
	require.False(t, ok)
}

func TestPR77_RegexToGorillaPaths_WildcardDots(t *testing.T) {
	t.Parallel()
	paths, ok := regexToGorillaPaths(`^/codes/..$`, "re")
	require.True(t, ok)
	require.Len(t, paths, 1)
	require.NotEqual(t, "/codes/..", paths[0])
	require.Contains(t, paths[0], "{")
	_, params := openAPIPath(paths[0])
	require.NotEmpty(t, params)
	require.Equal(t, "..", params[0].Pattern)

	seg, ok := regexToGorillaPaths(`^/x/[0-9]+.[0-9]+$`, "re")
	require.True(t, ok)
	require.Len(t, seg, 1)
	_, params = openAPIPath(seg[0])
	require.NotEmpty(t, params)
	require.Equal(t, `[0-9]+.[0-9]+`, params[0].Pattern)
	require.NotContains(t, params[0].Pattern, `\.`)
}

func TestPR77_RegexToGorillaPaths_SmallClassExpansion(t *testing.T) {
	t.Parallel()
	paths, ok := regexToGorillaPaths(`^/(users|userz)$`, "re")
	require.True(t, ok)
	require.ElementsMatch(t, []string{"/users", "/userz"}, paths)

	explicit, ok := regexToGorillaPaths(`^/[ab]$`, "re")
	require.True(t, ok)
	require.ElementsMatch(t, []string{"/a", "/b"}, explicit)
}

func TestPR77_RegexToGorillaPaths_OptionalSameSegment(t *testing.T) {
	t.Parallel()
	users, ok := regexToGorillaPaths(`^/users?$`, "re")
	require.True(t, ok)
	require.ElementsMatch(t, []string{"/user", "/users"}, users)

	optParam, ok := regexToGorillaPaths(`^/x/(?:[0-9]+)?$`, "re")
	require.True(t, ok)
	openAPI := make([]string, 0, len(optParam))
	for _, p := range optParam {
		o, _ := openAPIPath(p)
		openAPI = append(openAPI, o)
	}
	require.Contains(t, openAPI, "/x/")
	require.Contains(t, openAPI, "/x/{id}")

	filePaths, ok := regexToGorillaPaths(`^/files/([0-9]+)(?:\.json)?$`, "re")
	require.True(t, ok)
	var pats []string
	for _, p := range filePaths {
		_, params := openAPIPath(p)
		require.NotEmpty(t, params)
		pats = append(pats, params[0].Pattern)
	}
	joined := "(?:" + strings.Join(pats, ")|(?:") + ")"
	re, err := regexp.Compile("^(?:" + joined + ")$")
	require.NoError(t, err)
	require.True(t, re.MatchString("12"))
	require.True(t, re.MatchString("12.json"))
}

func TestPR77_RegexToGorillaPaths_TrailingSlashAndEmptySegment(t *testing.T) {
	t.Parallel()
	paths, ok := regexToGorillaPaths(`^/v1/users/$`, "re")
	require.True(t, ok)
	require.Equal(t, []string{"/v1/users/"}, paths)

	_, emptyOK := regexToGorillaPaths(`^/a//b$`, "re")
	require.False(t, emptyOK)
}

func TestPR77_RegexToGorillaPaths_LiteralBracesRejected(t *testing.T) {
	t.Parallel()
	_, ok := regexToGorillaPaths(`^/x/\{id\}$`, "re")
	require.False(t, ok)
}

func TestPR77_OpenAPIPath_AnchorsSegmentPattern(t *testing.T) {
	t.Parallel()
	_, params := openAPIPath("/x/{id:[0-9]{2}}")
	require.Len(t, params, 1)
	require.Equal(t, "[0-9]{2}", params[0].Pattern)
	require.Equal(t, "^(?:[0-9]{2})$", params[0].Schema.Pattern)
}

func TestPR77_RegexToGorillaPaths_EscapesBracesInClass(t *testing.T) {
	t.Parallel()
	paths, ok := regexToGorillaPaths(`^/x/[^}]+$`, "re")
	require.True(t, ok)
	require.Len(t, paths, 1)
	require.Contains(t, paths[0], `[^\}]`)
	oa, params := openAPIPath(paths[0])
	require.Equal(t, "/x/{id}", oa)
	require.NotEmpty(t, params)
	require.Contains(t, params[0].Pattern, "}")
	require.NotEqual(t, "[^", params[0].Pattern)
}

func TestPR77_RegexToGorillaPaths_RejectsAstralClass(t *testing.T) {
	t.Parallel()
	_, ok := regexToGorillaPaths(`^/x/[a😀]+$`, "re")
	require.False(t, ok)
}

func TestPR77_IntValue_TypedArithmeticAndBuiltinLen(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/pr77\n\ngo 1.22\n"), 0o644))
	xs := strings.Repeat("x", 250)
	src := `package main

import (
	"net/http"
	"strconv"
)

func main() {
	s := "` + xs + `"
	http.HandleFunc("/"+strconv.Itoa(int(uint8(len(s))+210)), h)
	one := "x"
	http.HandleFunc("/neg/"+strconv.Itoa(int(-uint8(len(one)))), h)
	ten := "abcdefghij"
	http.HandleFunc("/len/"+strconv.Itoa(len(ten)), h)
}

func h(http.ResponseWriter, *http.Request) {}
`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "main.go"), []byte(src), 0o644))
	prog, err := Load([]string{dir})
	require.NoError(t, err)
	require.NotEmpty(t, prog.pkgs)
	pkg := prog.pkgs[0]
	found := map[string]bool{}
	for _, file := range pkg.Syntax {
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || !prog.isStdlibRegistration(pkg, call) {
				return true
			}
			sc := prog.resolveCall(pkg, call)
			if len(sc.Args) < 1 {
				return true
			}
			s, ok := prog.resolveRoutePath(pkg, file, sc.Args[0], call.Pos())
			if ok {
				found[s] = true
			}
			return true
		})
	}
	require.True(t, found["/204"], "uint8(len(s))+210 must wrap; got %v", keys(found))
	require.False(t, found["/460"])
	require.True(t, found["/neg/255"], "unsigned negation must wrap; got %v", keys(found))
	require.True(t, found["/len/10"], "builtin len of a variable must resolve; got %v", keys(found))
}

func TestPR77_IntValue_UserLenIsNotBuiltin(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/pr77\n\ngo 1.22\n"), 0o644))
	src := `package main

import "net/http"

func len(string) int { return 201 }

func main() {
	http.HandleFunc("/userlen", h)
}

func h(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(len("abcdefghij"))
}
`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "main.go"), []byte(src), 0o644))
	spec, err := Extract([]string{dir}, Options{Engine: "stdlib"})
	require.NoError(t, err)
	var route *Route
	for i := range spec.Routes {
		if spec.Routes[i].Method == "GET" && spec.Routes[i].Path == "/userlen" {
			route = &spec.Routes[i]
			break
		}
	}
	require.NotNil(t, route)
	for _, resp := range route.Responses {
		require.NotEqual(t, 10, resp.Status)
	}
}

func TestPR77_IntValue_LenCycleGuard(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/pr77\n\ngo 1.22\n"), 0o644))
	src := `package main

import (
	"net/http"
	"strconv"
)

func main() {
	s := "abc"
	s = strconv.Itoa(len(s))
	http.HandleFunc("/"+s, h)
}

func h(http.ResponseWriter, *http.Request) {}
`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "main.go"), []byte(src), 0o644))
	spec, err := Extract([]string{dir}, Options{Engine: "stdlib"})
	require.NoError(t, err)
	for _, r := range spec.Routes {
		require.NotEqual(t, "/3", r.Path)
		require.NotEqual(t, "/1", r.Path)
	}
	joined := strings.Join(spec.Warnings, "\n")
	require.Contains(t, joined, "could not resolve route path")
}
