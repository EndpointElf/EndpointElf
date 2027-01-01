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

func TestEvalString_UnknownFieldConcat(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/eval\n\ngo 1.22\n"), 0o644))
	src := `package main

type Cfg struct{ Base string }

const known = "/const"

func use(cfg *Cfg, param string) {
	_ = cfg.Base + "/api/v1"
	_ = "/pre" + cfg.Base + "/suf"
	_ = cfg.Base + "/api" + "/v3"
	_ = known + "/v2"
	_ = cfg.Base
	_ = param + "/api/v1"
	local := cfg.Base + "/localp"
	_ = local
}
`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "main.go"), []byte(src), 0o644))
	prog, err := Load([]string{dir})
	require.NoError(t, err)
	require.NotEmpty(t, prog.pkgs)
	pkg := prog.pkgs[0]

	found := map[string]bool{}
	unresolved := map[string]bool{}
	for _, file := range pkg.Syntax {
		ast.Inspect(file, func(n ast.Node) bool {
			as, ok := n.(*ast.AssignStmt)
			if !ok || len(as.Rhs) != 1 {
				return true
			}
			s, ok := prog.stringValue(pkg, as.Rhs[0])
			text := exprString(prog.fset, as.Rhs[0])
			if ok {
				found[text+"="+s] = true
			} else {
				unresolved[text] = true
			}
			return true
		})
	}

	require.True(t, unresolved[`cfg.Base + "/api/v1"`], "general evalString must not approximate fields, got %v", keys(found))
	require.True(t, unresolved[`"/pre" + cfg.Base + "/suf"`], "general evalString must not approximate fields, got %v", keys(found))
	require.True(t, unresolved[`cfg.Base + "/api" + "/v3"`], "general evalString must not approximate fields, got %v", keys(found))
	require.True(t, found[`known + "/v2"=/const/v2`], "got %v", keys(found))
	require.True(t, unresolved["cfg.Base"], "field-only must stay unresolved, got %v", keys(found))
	require.True(t, unresolved[`param + "/api/v1"`], "param concat must stay unresolved, got %v", keys(found))
	require.True(t, unresolved["local"], "local field-concat must stay unresolved in general eval, got %v", keys(found))
	require.True(t, unresolved[`cfg.Base + "/localp"`], "general evalString must not approximate fields, got %v", keys(found))

	ginFound := map[string]bool{}
	ginUnresolved := map[string]bool{}
	for _, file := range pkg.Syntax {
		ast.Inspect(file, func(n ast.Node) bool {
			as, ok := n.(*ast.AssignStmt)
			if !ok || len(as.Rhs) != 1 {
				return true
			}
			s, ok := prog.evalGinPath(pkg, as.Rhs[0], nil)
			text := exprString(prog.fset, as.Rhs[0])
			if ok {
				ginFound[text+"="+s] = true
			} else {
				ginUnresolved[text] = true
			}
			return true
		})
	}
	require.True(t, ginFound[`cfg.Base + "/api/v1"=/api/v1`], "got %v", keys(ginFound))
	require.True(t, ginFound[`"/pre" + cfg.Base + "/suf"=/pre/suf`], "got %v", keys(ginFound))
	require.True(t, ginFound[`cfg.Base + "/api" + "/v3"=/api/v3`], "got %v", keys(ginFound))
	require.True(t, ginFound[`known + "/v2"=/const/v2`], "got %v", keys(ginFound))
	require.True(t, ginUnresolved["cfg.Base"], "field-only gin path must stay unresolved, got %v", keys(ginFound))
	require.True(t, ginUnresolved[`param + "/api/v1"`], "param concat gin path must stay unresolved, got %v", keys(ginFound))
	require.True(t, ginFound[`cfg.Base + "/localp"=/localp`], "got %v", keys(ginFound))
	require.True(t, ginFound[`local=/localp`], "local var prefix must be followed, got %v", keys(ginFound))
}

func TestEvalGinPath_WildcardNameAndCompoundAssign(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/eval\n\ngo 1.22\n"), 0o644))
	src := `package main

type Cfg struct {
	Base  string
	Extra string
	Name  string
}

func use(cfg *Cfg) {
	_ = "/users/:" + cfg.Name + "/info"
	_ = cfg.Base + "/api/:id"
	_ = "/files/*" + cfg.Name
	_ = cfg.Base + "/files/*filepath"
	a := cfg.Base + "/first"
	a += cfg.Extra + "/last"
	_ = a
	firstOnly := cfg.Base + "/firstonly"
	_ = firstOnly
	knownComp := "/kfirst"
	knownComp += "/klast"
	_ = knownComp
}
`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "main.go"), []byte(src), 0o644))
	prog, err := Load([]string{dir})
	require.NoError(t, err)
	require.NotEmpty(t, prog.pkgs)
	pkg := prog.pkgs[0]

	ginFound := map[string]bool{}
	ginUnresolved := map[string]bool{}
	for _, file := range pkg.Syntax {
		ast.Inspect(file, func(n ast.Node) bool {
			as, ok := n.(*ast.AssignStmt)
			if !ok || len(as.Lhs) != 1 || len(as.Rhs) != 1 {
				return true
			}
			lhs, ok := as.Lhs[0].(*ast.Ident)
			if !ok || lhs.Name != "_" {
				return true
			}
			s, ok := prog.evalGinPath(pkg, as.Rhs[0], nil)
			text := exprString(prog.fset, as.Rhs[0])
			if ok {
				ginFound[text+"="+s] = true
			} else {
				ginUnresolved[text] = true
			}
			return true
		})
	}

	require.True(t, ginUnresolved[`"/users/:" + cfg.Name + "/info"`], "wildcard-name field must stay unresolved, got %v", keys(ginFound))
	require.True(t, ginFound[`cfg.Base + "/api/:id"=/api/:id`], "got %v", keys(ginFound))
	require.True(t, ginUnresolved[`"/files/*" + cfg.Name`], "catch-all name field must stay unresolved, got %v", keys(ginFound))
	require.True(t, ginFound[`cfg.Base + "/files/*filepath"=/files/*filepath`], "got %v", keys(ginFound))
	require.True(t, ginFound[`a=/first/last`], "compound += must preserve the preceding value, got %v unresolved %v", keys(ginFound), keys(ginUnresolved))
	require.False(t, ginFound[`a=/last`], "+= must not keep only the RHS")
	require.True(t, ginFound[`firstOnly=/firstonly`], "got %v", keys(ginFound))
	require.True(t, ginFound[`knownComp=/kfirst/klast`], "got %v", keys(ginFound))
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

func TestCommentBefore_EnclosingStatement(t *testing.T) {
	src := `package p

import "net/http"

func h(http.ResponseWriter, *http.Request) {}

func f() http.Handler {
	mux := http.NewServeMux()

	// assign define doc
	rt := mux.HandleFunc("/assign-def", h)
	_ = rt

	var rv func(string, http.HandlerFunc)
	// assign eq doc
	rv = mux.HandleFunc("/assign-eq", h)
	_ = rv

	// var init doc
	var rt3 = mux.HandleFunc("/assign-var", h)
	_ = rt3

	// return doc
	return mux.HandleFunc("/ret", h)
}

func g() {
	mux := http.NewServeMux()
	// separated doc
	mux.HandleFunc("/sep-other", h)
	mux.HandleFunc("/sep", h)
}
`
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "enclosing.go", src, parser.ParseComments)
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

	require.Equal(t, "assign define doc", summary("/assign-def"))
	require.Equal(t, "assign eq doc", summary("/assign-eq"))
	require.Equal(t, "var init doc", summary("/assign-var"))
	require.Equal(t, "return doc", summary("/ret"))
	require.Equal(t, "separated doc", summary("/sep-other"))
	require.Equal(t, "", summary("/sep"))
}

func TestTrailingInlineComment_DefaultClauses(t *testing.T) {
	src := `package p

import "net/http"

func h(http.ResponseWriter, *http.Request) {}

func f() {
	mux := http.NewServeMux()
	switch {
	default: // switch default trailing
		mux.HandleFunc("/sw-def", h)
	}
	select {
	default: // select default trailing
		mux.HandleFunc("/sel-def", h)
	}
	switch {
	case true: // case trailing
		mux.HandleFunc("/case", h)
	}
}
`
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "defaults.go", src, parser.ParseComments)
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

	require.Equal(t, "", summary("/sw-def"))
	require.Equal(t, "", summary("/sel-def"))
	require.Equal(t, "", summary("/case"))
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
