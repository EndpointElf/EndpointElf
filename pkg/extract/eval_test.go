package extract

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestEvalString_Table(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/eval\n\ngo 1.22\n"), 0o644))
	src := `package main

import (
	"flag"
	"fmt"
	"net/http"
	"path"
	"path/filepath"
	"strings"
)

var prefix = flag.String("web.route-prefix", "/", "")
var sv string

func init() {
	flag.StringVar(&sv, "sv", "/sv", "")
}

func route(p string) string {
	return path.Join(*prefix, p)
}

func main() {
	http.HandleFunc(path.Join(*prefix, "/join"), h)
	http.HandleFunc(*prefix+"plus", h)
	http.HandleFunc(sv, h)
	http.HandleFunc(route("/helper"), h)
	joined := path.Join(*prefix, "/local")
	http.HandleFunc(joined, h)
	http.HandleFunc(strings.TrimRight("/trimright/", "/"), h)
	http.HandleFunc(strings.TrimSuffix("/trimsuffix/", "/"), h)
	http.HandleFunc(strings.TrimPrefix("/trimmed/keep", "/trimmed"), h)
	http.HandleFunc(filepath.ToSlash(filepath.Join(*prefix, "fp")), h)
	http.HandleFunc(fmt.Sprintf("%s/%s", "/fmt", "sprintf"), h)
	http.HandleFunc(*prefix, h)
}

func h(http.ResponseWriter, *http.Request) {}
`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "main.go"), []byte(src), 0o644))

	prog, err := Load([]string{dir})
	require.NoError(t, err)
	require.NotEmpty(t, prog.pkgs)
	pkg := prog.pkgs[0]

	cases := []struct {
		name string
		want string
	}{
		{"path.Join flag.String", "/join"},
		{"concatenation", "/plus"},
		{"flag.StringVar", "/sv"},
		{"helper function", "/helper"},
		{"local joined variable", "/local"},
		{"strings.TrimRight", "/trimright"},
		{"strings.TrimSuffix", "/trimsuffix"},
		{"strings.TrimPrefix", "/keep"},
		{"filepath.ToSlash Join", "/fp"},
		{"fmt.Sprintf", "/fmt/sprintf"},
		{"flag default prefix", "/"},
	}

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

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.True(t, found[tc.want], "missing %s in %v", tc.want, keys(found))
		})
	}
}

func keys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func TestCommentBefore(t *testing.T) {
	src := `package p

import "net/http"

func h(http.ResponseWriter, *http.Request) {}

func f() {
	mux := http.NewServeMux()
	mux.HandleFunc("/prev", h) // trailing inline
	mux.HandleFunc("/next", h)

	// standalone doc
	mux.HandleFunc("/docs", h)

	// first line of group
	// second line
	mux.HandleFunc("/multiline", h)

	mux.HandleFunc("/bprev", h) /* trailing block */
	mux.HandleFunc("/bnext", h)

	/* standalone block */
	mux.HandleFunc("/bdocs", h)

	mux.HandleFunc("/mprev", h) // trailing grouped
	// own-line documents mixed
	mux.HandleFunc("/mixed", h)

	// blank line allowed

	mux.HandleFunc("/blank", h)

	// too far


	mux.HandleFunc("/toofar", h)

	mux.HandleFunc("/same", h) /* block starts here
and continues */
	mux.HandleFunc("/afterblock", h)

	// section header
	mux.HandleFunc("/mid", h) // trailing of mid
	mux.HandleFunc("/after-section", h)
}
`
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "comments.go", src, parser.ParseComments)
	require.NoError(t, err)

	summary := func(path string) string {
		t.Helper()
		var pos token.Pos
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || len(call.Args) < 1 {
				return true
			}
			lit, ok := call.Args[0].(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			s, err := strconv.Unquote(lit.Value)
			if err != nil || s != path {
				return true
			}
			pos = call.Pos()
			return true
		})
		require.True(t, pos.IsValid(), "missing HandleFunc(%q)", path)
		return commentBefore(file, pos, fset)
	}

	require.Equal(t, "", summary("/next"))
	require.Equal(t, "standalone doc", summary("/docs"))
	require.Equal(t, "first line of group", summary("/multiline"))
	require.Equal(t, "", summary("/bnext"))
	require.Equal(t, "standalone block", summary("/bdocs"))
	require.Equal(t, "own-line documents mixed", summary("/mixed"))
	require.Equal(t, "blank line allowed", summary("/blank"))
	require.Equal(t, "", summary("/toofar"))
	require.Equal(t, "", summary("/afterblock"))
	require.Equal(t, "", summary("/after-section"))

	require.Equal(t, "", commentBefore(nil, token.NoPos, fset))
	require.Equal(t, "", commentBefore(file, token.NoPos, fset))
	require.Equal(t, "", commentBefore(file, file.Pos(), nil))
}

func TestEvalString_Unresolved(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/eval\n\ngo 1.22\n"), 0o644))
	src := `package main
import (
	"net/http"
	"os"
	"path"
)
func main() {
	dynamic := os.Getenv("PREFIX")
	http.HandleFunc(path.Join(dynamic, "/x"), h)
}
func h(http.ResponseWriter, *http.Request) {}
`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "main.go"), []byte(src), 0o644))
	prog, err := Load([]string{dir})
	require.NoError(t, err)
	pkg := prog.pkgs[0]
	var expr ast.Expr
	for _, file := range pkg.Syntax {
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || !prog.isStdlibRegistration(pkg, call) {
				return true
			}
			sc := prog.resolveCall(pkg, call)
			if len(sc.Args) > 0 {
				expr = sc.Args[0]
			}
			return true
		})
	}
	require.NotNil(t, expr)
	_, ok := prog.stringValue(pkg, expr)
	require.False(t, ok)
}
