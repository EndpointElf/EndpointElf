package extract

import (
	"go/ast"
	"os"
	"path/filepath"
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

func TestEvalString_ItoaConcat(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/eval\n\ngo 1.22\n"), 0o644))
	src := `package main

import "strconv"

const (
	idPrefix = "d_"
	idLength = 26
)

var IDPattern = idPrefix + "[A-Za-z0-9]{" + strconv.Itoa(idLength-len(idPrefix)) + "}"
var devices = "^/v1/devices/(" + IDPattern + ")$"
`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "main.go"), []byte(src), 0o644))
	prog, err := Load([]string{dir})
	require.NoError(t, err)
	require.NotEmpty(t, prog.pkgs)
	pkg := prog.pkgs[0]
	found := map[string]bool{}
	for _, file := range pkg.Syntax {
		ast.Inspect(file, func(n ast.Node) bool {
			spec, ok := n.(*ast.ValueSpec)
			if !ok {
				return true
			}
			for i, name := range spec.Names {
				if i >= len(spec.Values) {
					continue
				}
				s, ok := prog.stringValue(pkg, spec.Values[i])
				if ok {
					found[name.Name+"="+s] = true
				}
			}
			return true
		})
	}
	require.True(t, found[`IDPattern=d_[A-Za-z0-9]{24}`], "got %v", keys(found))
	require.True(t, found[`devices=^/v1/devices/(d_[A-Za-z0-9]{24})$`], "got %v", keys(found))
}

func keys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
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
