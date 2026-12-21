package extract_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/stretchr/testify/require"
)

func TestExtract_TestOnlyImporterVisibility(t *testing.T) {
	dir := writeTempModule(t, map[string]string{
		"main.go": `package main
import (
	"net/http"
	"example.com/app/svc/lib"
)
func main() { lib.Register(http.DefaultServeMux) }
`,
		"main_test.go": `package main
import (
	"testing"
	_ "example.com/app/onlytest"
)
func TestDummy(t *testing.T) {}
`,
		"onlytest/onlytest.go": `package onlytest
import "net/http"
func Register(mux *http.ServeMux) { mux.HandleFunc("/onlytest", func(http.ResponseWriter, *http.Request) {}) }
`,
		"svc/svc.go": `package svc
`,
		"svc/svc_test.go": `package svc
import (
	"testing"
	_ "example.com/app/svc/lib"
	_ "example.com/app/svc/internal/priv"
)
func TestDummy(t *testing.T) {}
`,
		"svc/lib/lib.go": `package lib
import "net/http"
func Register(mux *http.ServeMux) { mux.HandleFunc("/lib", func(http.ResponseWriter, *http.Request) {}) }
`,
		"svc/internal/priv/priv.go": `package priv
import "net/http"
func Register(mux *http.ServeMux) { mux.HandleFunc("/priv", func(http.ResponseWriter, *http.Request) {}) }
`,
		"svc/e2e/testserver/http.go": `package testserver
import "net/http"
func Register(mux *http.ServeMux) { mux.HandleFunc("/slow", func(http.ResponseWriter, *http.Request) {}) }
`,
	})

	subtree, err := extract.Extract([]string{filepath.Join(dir, "svc")}, extract.Options{Engine: "stdlib"})
	require.NoError(t, err)
	subGot := indexRoutes(subtree)
	require.Contains(t, subGot, "GET /lib", "subtree scan must keep a package imported by production code outside the scan root")
	require.NotContains(t, subGot, "GET /priv", "internal package whose scope is inside the scan root is still skipped when only tests import it")
	require.NotContains(t, subGot, "GET /slow", "e2e/ under a subtree scan is still skipped")

	root, err := extract.Extract([]string{dir}, extract.Options{Engine: "stdlib"})
	require.NoError(t, err)
	rootGot := indexRoutes(root)
	require.Contains(t, rootGot, "GET /lib")
	require.NotContains(t, rootGot, "GET /onlytest", "module-root scan still skips a genuinely test-only package")
	require.NotContains(t, rootGot, "GET /slow")
}

func TestExtract_HelperLocalInitializer(t *testing.T) {
	spec := mustExtract(t, "stdlib/reviewround1", extract.Options{Engine: "stdlib"})
	require.Contains(t, indexRoutes(spec), "GET /api/items")
}

func TestExtract_KingpinLastDefaultWins(t *testing.T) {
	spec := mustExtract(t, "stdlib/reviewround1", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /last")
	require.NotContains(t, got, "GET /first")
}

func TestExtract_KingpinClauseVariable(t *testing.T) {
	spec := mustExtract(t, "stdlib/reviewround1", extract.Options{Engine: "stdlib"})
	require.Contains(t, indexRoutes(spec), "GET /api/health")
}

func TestExtract_LocalGetenvDoesNotMatchOsGetenv(t *testing.T) {
	spec := mustExtract(t, "stdlib/reviewround1", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /getenv-ok")
	require.NotContains(t, got, "GET /local-getenv/x")
	require.NotEmpty(t, spec.Warnings)
}

func TestExtract_HelperDoesNotInheritCallerLocals(t *testing.T) {
	spec := mustExtract(t, "stdlib/reviewround1", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /local")
	require.Contains(t, got, "GET /api")
}

func TestExtract_HelperParameterAssignment(t *testing.T) {
	spec := mustExtract(t, "stdlib/reviewround1", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /fixed")
	require.NotContains(t, got, "GET /input")
}

func TestExtract_RouterUsesClearedBetweenCalls(t *testing.T) {
	dir := testdata(t, "gorilla/mwleak")
	prog, err := extract.LoadWithOptions([]string{dir}, extract.Options{})
	require.NoError(t, err)

	first, err := prog.Extract(extract.Options{Engine: "gorilla"})
	require.NoError(t, err)
	firstGot := indexRoutes(first)
	require.Contains(t, firstGot, "GET /ok")
	require.True(t, hasParam(firstGot["GET /ok"], extract.InHeader, "Authorization"))

	second, err := prog.Extract(extract.Options{Engine: "gorilla", ExcludePaths: []string{"mw"}})
	require.NoError(t, err)
	secondGot := indexRoutes(second)
	require.Contains(t, secondGot, "GET /ok")
	require.False(t, hasParam(secondGot["GET /ok"], extract.InHeader, "Authorization"))
}

func TestExtract_ExcludeDotKeepsExplicitRoot(t *testing.T) {
	spec := mustExtract(t, "pkgfilter", extract.Options{
		Engine:       "stdlib",
		ExcludePaths: []string{"."},
	})
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /app")
}

func TestExtract_RawStringTestImportIsTestOnly(t *testing.T) {
	dir := writeTempModule(t, map[string]string{
		"main.go": `package main
import "net/http"
func main() { http.HandleFunc("/app", h) }
func h(http.ResponseWriter, *http.Request) {}
`,
		"rawimp/raw.go": `package rawimp
import "net/http"
func Register(mux *http.ServeMux) { mux.HandleFunc("/raw", func(http.ResponseWriter, *http.Request) {}) }
`,
		"main_test.go": "package main\nimport (\n\t\"testing\"\n\t_ `example.com/app/rawimp`\n)\nfunc TestDummy(t *testing.T) {}\n",
	})
	spec, err := extract.Extract([]string{dir}, extract.Options{Engine: "stdlib"})
	require.NoError(t, err)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /app")
	require.NotContains(t, got, "GET /raw")
}

func TestExtract_TestdataWalkError(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "testdata", "app")
	require.NoError(t, os.MkdirAll(root, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example.com/app\n\ngo 1.22\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(root, "main.go"), []byte("package main\nfunc main() {}\n"), 0o644))
	hidden := filepath.Join(root, "hidden")
	require.NoError(t, os.Mkdir(hidden, 0o755))
	require.NoError(t, os.Chmod(hidden, 0))
	t.Cleanup(func() { _ = os.Chmod(hidden, 0o755) })
	if _, err := os.ReadDir(hidden); err == nil {
		t.Skip("directory still readable after chmod 000")
	}
	_, err := extract.Load([]string{root})
	require.Error(t, err)
}

func TestExtract_ReassignedVariableAtRegistration(t *testing.T) {
	spec := mustExtract(t, "stdlib/reviewround1", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /v1/items")
	require.Contains(t, got, "GET /v2/items")
}

func TestExtract_StringVarDefaultDeclaredLater(t *testing.T) {
	spec := mustExtract(t, "stdlib/reviewround1", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /api/v1/items")
	require.Contains(t, got, "GET /pflag/v1/items")
}

func TestExtract_CustomGorillaPathDoesNotSuppressRoute(t *testing.T) {
	spec := mustExtract(t, "gorilla/custompath", extract.Options{Engine: "gorilla"})
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /ok")
	require.Contains(t, got, "GET /assigned")
}
