package extract_test

import (
	"go/token"
	"net/http"
	"strings"
	"testing"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/stretchr/testify/require"
	"golang.org/x/tools/go/packages"
)

// Issue 142: a local function variable that registers routes must be followed
// at each call site, including captured routers/prefixes and router parameters.
const issue142Src = `package main

import (
	"encoding/json"
	"net/http"
)

type Widget struct {
	Name string
}

func getWidget(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(Widget{Name: "a"})
}

func ok(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}

func main() {
	mux := http.NewServeMux()
	add := func(pattern string, h http.HandlerFunc) {
		mux.HandleFunc(pattern, h)
	}
	add("GET /widgets", getWidget)
	add("GET /once", ok)
	add("GET /twice", ok)

	prefix := "/api"
	prefixed := func(p string, h http.HandlerFunc) {
		mux.HandleFunc("GET "+prefix+p, h)
	}
	prefixed("/prefixed", ok)

	byMux := func(m *http.ServeMux, p string, h http.HandlerFunc) {
		m.HandleFunc(p, h)
	}
	byMux(mux, "GET /param-router", ok)

	api := http.NewServeMux()
	mux.Handle("/v1/", http.StripPrefix("/v1", api))
	capRouter := func(p string, h http.HandlerFunc) {
		api.HandleFunc(p, h)
	}
	capRouter("GET /captured", ok)

	never := func(p string, h http.HandlerFunc) {
		mux.HandleFunc(p, h)
	}
	_ = never

	re := func(p string, h http.HandlerFunc) {
		mux.HandleFunc(p, h)
	}
	re = func(p string, h http.HandlerFunc) {
		mux.HandleFunc("/other"+p, h)
	}
	re("/reassigned", ok)

	routesA(mux)
	routesB(mux)
	http.ListenAndServe(":8080", mux)
}

func routesA(mux *http.ServeMux) {
	add := func(p string, h http.HandlerFunc) {
		mux.HandleFunc(p, h)
	}
	add("GET /name-a", ok)
}

func routesB(mux *http.ServeMux) {
	add := func(p string, h http.HandlerFunc) {
		mux.HandleFunc(p, h)
	}
	add("GET /name-b", ok)
}
`

func TestExtract_Issue142LocalClosureRegistration(t *testing.T) {
	spec := extractStdlibSrc(t, issue142Src)
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /widgets")
	widget := got["GET /widgets"]
	require.True(t, hasStatus(widget, http.StatusOK))
	okBody := responseByStatus(widget, http.StatusOK)
	require.NotNil(t, okBody)
	require.Equal(t, "Widget", schemaRef(okBody.Body))

	require.Contains(t, got, "GET /once")
	require.Contains(t, got, "GET /twice")
	require.True(t, hasStatus(got["GET /once"], http.StatusNoContent))
	require.True(t, hasStatus(got["GET /twice"], http.StatusNoContent))

	require.Contains(t, got, "GET /api/prefixed")
	require.Contains(t, got, "GET /param-router")
	require.Contains(t, got, "GET /v1/captured")

	require.Contains(t, got, "GET /name-a")
	require.Contains(t, got, "GET /name-b")

	require.NotContains(t, got, "GET /never")
	require.NotContains(t, got, "GET /reassigned")
	require.NotContains(t, got, "GET /other/reassigned")

	joined := strings.Join(spec.Warnings, "\n")
	require.NotContains(t, joined, "GET /widgets")
}

func TestExtract_Issue142FixturesTypeCheck(t *testing.T) {
	for i, src := range []string{issue142Src, issue142NamedSrc, issue142TypedSrc, issue142NestedIIFESrc} {
		dir := writeTempModule(t, map[string]string{"main.go": src})
		restore, _ := extract.PinGoCommandForTest()
		cfg := &packages.Config{
			Mode: packages.NeedName | packages.NeedTypes | packages.NeedTypesInfo | packages.NeedSyntax,
			Fset: token.NewFileSet(),
			Dir:  dir,
		}
		pkgs, err := packages.Load(cfg, ".")
		restore()
		require.NoError(t, err, "fixture %d", i)
		require.NotEmpty(t, pkgs, "fixture %d", i)
		for _, pkg := range pkgs {
			require.Empty(t, pkg.Errors, "load errors in fixture %d (%s): %v", i, pkg.PkgPath, pkg.Errors)
		}
	}
}

// Named helpers that register a path parameter inside an immediately invoked
// function literal or a local closure must still expand at the helper call site.
const issue142NamedSrc = `package main

import (
	"net/http"
)

func ok(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}

func named(m *http.ServeMux, p string) {
	func() { m.HandleFunc(p, ok) }()
}

func named2(m *http.ServeMux, p string) {
	inner := func() { m.HandleFunc(p, ok) }
	inner()
}

func outer(m *http.ServeMux, prefix string) {
	add := func(p string) { m.HandleFunc("GET "+prefix+p, ok) }
	add("/outer")
}

func main() {
	mux := http.NewServeMux()
	named(mux, "GET /named")
	named2(mux, "POST /named2")
	outer(mux, "/prefix")
	http.ListenAndServe(":8080", mux)
}
`

func TestExtract_Issue142NamedHelperInsideFuncLit(t *testing.T) {
	spec := extractStdlibSrc(t, issue142NamedSrc)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /named")
	require.Contains(t, got, "POST /named2")
	require.Contains(t, got, "GET /prefix/outer")
	require.True(t, hasStatus(got["GET /named"], http.StatusNoContent))
	require.True(t, hasStatus(got["POST /named2"], http.StatusNoContent))
	require.True(t, hasStatus(got["GET /prefix/outer"], http.StatusNoContent))
}

func TestExtract_Issue142GorillaCapturedSubrouter(t *testing.T) {
	spec := mustExtract(t, "gorilla/issue142", extract.Options{Engine: "gorilla"})
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /named")
	require.Contains(t, got, "POST /named2")
	require.Contains(t, got, "GET /b/prefix/outer")
	require.Contains(t, got, "GET /a/captured")
	require.Contains(t, got, "PUT /a/param")
	require.Contains(t, got, "PUT /b/param")
	require.Contains(t, got, "GET /a/nested")
	require.Contains(t, got, "GET /inner/x")
	require.NotContains(t, got, "GET /x")
	require.Contains(t, got, "GET /a/inner/x")
	require.Contains(t, got, "GET /b/inner/y")
	require.Contains(t, got, "GET /a/namedsub/n")
	require.Contains(t, got, "GET /b/namedsub/n")
	require.Contains(t, got, "GET /a/namedmw/x")
	require.Contains(t, got, "GET /a/closuremw/y")
	require.Contains(t, got, "GET /b/closuremw/y")
	require.True(t, hasStatus(got["GET /a/namedmw/x"], http.StatusUnauthorized))
	require.True(t, hasParam(got["GET /a/namedmw/x"], extract.InHeader, "X-Child"))
	require.True(t, hasStatus(got["GET /a/closuremw/y"], http.StatusUnauthorized))
	require.True(t, hasParam(got["GET /a/closuremw/y"], extract.InHeader, "X-Child"))
	require.True(t, hasStatus(got["GET /b/closuremw/y"], http.StatusUnauthorized))
	require.True(t, hasParam(got["GET /b/closuremw/y"], extract.InHeader, "X-Child"))
	require.Contains(t, got, "GET /a/cap/z")
	require.Contains(t, got, "GET /a/chain/one")
	require.Contains(t, got, "GET /b/chain/two")
	require.NotContains(t, got, "GET /a/one-dynamic")
	require.NotContains(t, got, "GET /a/deep/one")
	require.NotContains(t, got, "POST /a/deep/one")
	require.NotContains(t, got, "GET /one-dynamic")
	require.Contains(t, got, "GET /inferred")
	require.Contains(t, got, "GET /typed")
	require.Contains(t, got, "GET /aliased")
	require.Equal(t, "Widget", schemaRef(responseByStatus(got["GET /named"], http.StatusOK).Body))
}

func TestExtract_Issue142GinLastHandler(t *testing.T) {
	spec := mustExtract(t, "gin/issue142", extract.Options{Engine: "gin"})
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /last")
	last := got["GET /last"]
	require.True(t, hasStatus(last, http.StatusCreated), "last gin handler is the endpoint")
	require.True(t, hasStatus(last, http.StatusUnauthorized), "preceding gin handler is middleware")
	require.True(t, hasParam(last, extract.InHeader, "X-MW"))
	require.Equal(t, "Widget", schemaRef(responseByStatus(last, http.StatusCreated).Body))

	require.Contains(t, got, "GET /early")
	require.Contains(t, got, "GET /late")
	require.False(t, hasStatus(got["GET /early"], http.StatusUnauthorized), "Use after the wrapper call must not apply retroactively")
	require.True(t, hasStatus(got["GET /late"], http.StatusUnauthorized), "Use before a later wrapper call applies")

	joined := strings.Join(spec.Warnings, "\n")
	require.Contains(t, joined, "could not resolve route path")

	require.Contains(t, got, "GET /a/inner/x")
	require.Contains(t, got, "GET /b/inner/y")
	require.Contains(t, got, "GET /a/cap/z")
	require.Contains(t, got, "GET /a/namedmw/x")
	require.Contains(t, got, "GET /a/closuremw/y")
	require.Contains(t, got, "GET /b/closuremw/y")
	require.True(t, hasStatus(got["GET /a/namedmw/x"], http.StatusUnauthorized))
	require.True(t, hasParam(got["GET /a/namedmw/x"], extract.InHeader, "X-Child"))
	require.True(t, hasStatus(got["GET /a/namedmw/x"], http.StatusCreated))
	require.True(t, hasStatus(got["GET /a/closuremw/y"], http.StatusUnauthorized))
	require.True(t, hasParam(got["GET /a/closuremw/y"], extract.InHeader, "X-Child"))
	require.True(t, hasStatus(got["GET /b/closuremw/y"], http.StatusUnauthorized))
	require.True(t, hasParam(got["GET /b/closuremw/y"], extract.InHeader, "X-Child"))
	require.True(t, hasStatus(got["GET /a/inner/x"], http.StatusCreated))
	require.True(t, hasStatus(got["GET /b/inner/y"], http.StatusCreated))
	require.True(t, hasStatus(got["GET /a/cap/z"], http.StatusCreated))
}

const issue142TypedSrc = `package main

import (
	"net/http"
)

func ok(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}

type pathFn func(string)

func main() {
	mux := http.NewServeMux()
	add := func(p string) { mux.HandleFunc(p, ok) }
	add("GET /inferred")
	var typed func(string) = func(p string) { mux.HandleFunc(p, ok) }
	typed("GET /typed")
	var aliased pathFn = func(p string) { mux.HandleFunc(p, ok) }
	aliased("GET /aliased")
	http.ListenAndServe(":8080", mux)
}
`

func TestExtract_Issue142TypedClosureVars(t *testing.T) {
	spec := extractStdlibSrc(t, issue142TypedSrc)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /inferred")
	require.Contains(t, got, "GET /typed")
	require.Contains(t, got, "GET /aliased")
	require.True(t, hasStatus(got["GET /typed"], http.StatusNoContent))
	require.True(t, hasStatus(got["GET /aliased"], http.StatusNoContent))
}

const issue142NestedIIFESrc = `package main

import (
	"net/http"
)

func ok(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}

func main() {
	m := http.NewServeMux()
	outer := func(p, q string) {
		inner := func(q string) {
			func() { m.HandleFunc(p+q, ok) }()
		}
		inner("/inner")
	}
	outer("GET /base", "/ghost")
	http.ListenAndServe(":8080", m)
}
`

func TestExtract_Issue142NestedIIFEUsesInnerWrapper(t *testing.T) {
	spec := extractStdlibSrc(t, issue142NestedIIFESrc)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /base/inner")
	require.NotContains(t, got, "GET /base/ghost")
	require.True(t, hasStatus(got["GET /base/inner"], http.StatusNoContent))
}
