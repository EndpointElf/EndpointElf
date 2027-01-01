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

const issue143StdlibSrc = `package main

import (
	"encoding/json"
	"net/http"
	"os"
)

type Widget struct {
	Name string ` + "`json:\"name\"`" + `
}

type Route struct {
	Pattern string
	Handler http.HandlerFunc
}

func get(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(Widget{})
}

func ok(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}

type svc struct{}

func (s *svc) Get(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(Widget{})
}

var pkgRoutes = []Route{
	{Pattern: "GET /pkg", Handler: get},
}

func routes() []Route {
	return []Route{
		{Pattern: "GET /widgets", Handler: get},
		{Pattern: "GET /gadgets", Handler: get},
	}
}

func main() {
	m := http.NewServeMux()
	for _, rt := range routes() {
		m.HandleFunc(rt.Pattern, rt.Handler)
	}
	for _, rt := range pkgRoutes {
		m.HandleFunc(rt.Pattern, rt.Handler)
	}
	local := []Route{
		{Pattern: "GET /local", Handler: get},
	}
	for _, rt := range local {
		m.HandleFunc(rt.Pattern, rt.Handler)
	}
	pos := []Route{{"GET /pos", get}}
	for _, rt := range pos {
		m.HandleFunc(rt.Pattern, rt.Handler)
	}
	for _, rt := range []Route{{Pattern: "GET /direct", Handler: get}} {
		m.HandleFunc(rt.Pattern, rt.Handler)
	}
	s := &svc{}
	for _, rt := range []Route{{Pattern: "GET /methodval", Handler: s.Get}} {
		m.HandleFunc(rt.Pattern, rt.Handler)
	}
	for p, h := range map[string]http.HandlerFunc{"GET /mapped": get} {
		m.HandleFunc(p, h)
	}
	for _, p := range []string{"GET /str"} {
		m.HandleFunc(p, ok)
	}
	dyn := os.Getenv("EE_PATH")
	mixed := []Route{
		{Pattern: "GET /known", Handler: get},
		{Pattern: dyn, Handler: get},
	}
	for _, rt := range mixed {
		m.HandleFunc(rt.Pattern, rt.Handler)
	}
	mut := []Route{{Pattern: "GET /mutated", Handler: get}}
	mut[0].Pattern = dyn
	for _, rt := range mut {
		m.HandleFunc(rt.Pattern, rt.Handler)
	}
	http.ListenAndServe(":8080", m)
}
`

func TestExtract_Issue143StdlibStaticTables(t *testing.T) {
	spec := extractStdlibSrc(t, issue143StdlibSrc)
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /widgets")
	require.Contains(t, got, "GET /gadgets")
	widget := got["GET /widgets"]
	require.True(t, hasStatus(widget, http.StatusOK))
	okBody := responseByStatus(widget, http.StatusOK)
	require.NotNil(t, okBody)
	require.Equal(t, "Widget", schemaRef(okBody.Body))
	require.Equal(t, "Widget", schemaRef(responseByStatus(got["GET /gadgets"], http.StatusOK).Body))

	require.Contains(t, got, "GET /pkg")
	require.Contains(t, got, "GET /local")
	require.Contains(t, got, "GET /pos")
	require.Contains(t, got, "GET /direct")
	require.Contains(t, got, "GET /methodval")
	require.Contains(t, got, "GET /mapped")
	require.Contains(t, got, "GET /str")
	require.Contains(t, got, "GET /known")
	require.Equal(t, "Widget", schemaRef(responseByStatus(got["GET /methodval"], http.StatusOK).Body))
	require.True(t, hasStatus(got["GET /str"], http.StatusNoContent))

	require.NotContains(t, got, "GET /mutated")
	require.Equal(t, 1, countRoutes(spec, "GET", "/widgets"))
	require.Equal(t, 1, countRoutes(spec, "GET", "/known"))

	joined := strings.Join(spec.Warnings, "\n")
	require.Contains(t, joined, "could not resolve route path")
	require.NotContains(t, joined, "GET /widgets")
}

func TestExtract_Issue143GorillaPrefixAndMiddleware(t *testing.T) {
	spec := mustExtract(t, "gorilla/issue143", extract.Options{Engine: "gorilla"})
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /api/widgets")
	require.Contains(t, got, "POST /api/gadgets")
	require.NotContains(t, got, "GET /widgets")
	require.NotContains(t, got, "POST /gadgets")
	require.Equal(t, 1, countRoutes(spec, "GET", "/api/widgets"))

	w := got["GET /api/widgets"]
	requireBearerAuth(t, w)
	require.True(t, hasStatus(w, http.StatusOK))
	require.True(t, hasStatus(w, http.StatusUnauthorized))
	require.Equal(t, "Widget", schemaRef(responseByStatus(w, http.StatusOK).Body))

	g := got["POST /api/gadgets"]
	requireBearerAuth(t, g)
	require.True(t, hasStatus(g, http.StatusNoContent))
	require.True(t, hasStatus(g, http.StatusUnauthorized))
}

func TestExtract_Issue143ChiPrefixAndMiddleware(t *testing.T) {
	spec := mustExtract(t, "chi/issue143", extract.Options{Engine: "chi"})
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /api/widgets")
	require.Contains(t, got, "POST /api/gadgets")
	require.NotContains(t, got, "GET /widgets")
	require.Equal(t, 1, countRoutes(spec, "GET", "/api/widgets"))

	w := got["GET /api/widgets"]
	requireBearerAuth(t, w)
	require.True(t, hasStatus(w, http.StatusOK))
	require.True(t, hasStatus(w, http.StatusUnauthorized))
	require.Equal(t, "Widget", schemaRef(responseByStatus(w, http.StatusOK).Body))
}

func TestExtract_Issue143GinPrefixAndMiddleware(t *testing.T) {
	spec := mustExtract(t, "gin/issue143", extract.Options{Engine: "gin"})
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /api/widgets")
	require.Contains(t, got, "POST /api/gadgets")
	require.NotContains(t, got, "GET /widgets")
	require.Equal(t, 1, countRoutes(spec, "GET", "/api/widgets"))

	w := got["GET /api/widgets"]
	requireBearerAuth(t, w)
	require.True(t, hasStatus(w, http.StatusOK))
	require.True(t, hasStatus(w, http.StatusUnauthorized))
	require.True(t, hasStatus(w, http.StatusForbidden))
	require.True(t, hasParam(w, extract.InHeader, "X-MW"))
	require.Equal(t, "Widget", schemaRef(responseByStatus(w, http.StatusOK).Body))
}

func TestExtract_Issue143RangeVarMutation(t *testing.T) {
	spec := extractStdlibSrc(t, `package main

import (
	"net/http"
	"os"
)

type Route struct {
	Pattern string
	Handler http.HandlerFunc
}

func get(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}

func main() {
	m := http.NewServeMux()
	dyn := os.Getenv("EE_PATH")
	changed := []Route{{"GET /changed-loop", get}}
	for _, rt := range changed {
		rt.Pattern = dyn
		m.HandleFunc(rt.Pattern, rt.Handler)
	}
	tbl := []Route{{"GET /tbl-write", get}}
	for _, rt := range tbl {
		tbl[0].Pattern = dyn
		m.HandleFunc(rt.Pattern, rt.Handler)
	}
	after := []Route{{"GET /after", get}}
	for _, rt := range after {
		m.HandleFunc(rt.Pattern, rt.Handler)
		rt.Pattern = dyn
	}
	http.ListenAndServe(":8080", m)
}
`)
	got := indexRoutes(spec)
	require.NotContains(t, got, "GET /changed-loop")
	require.NotContains(t, got, "GET /tbl-write")
	require.Contains(t, got, "GET /after")
	joined := strings.Join(spec.Warnings, "\n")
	require.Contains(t, joined, "could not resolve route path")
}

func TestExtract_Issue143UnknownHandlers(t *testing.T) {
	spec := extractStdlibSrc(t, `package main

import "net/http"

type hw struct{}

func (hw) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}

type Route struct {
	Pattern string
	Handler http.Handler
}

func get(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}

func knownFactory() http.Handler {
	return http.HandlerFunc(get)
}

func loadHandler() http.Handler {
	return nil
}

func wrap(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.ServeHTTP(w, r)
	})
}

type svc struct{}

func (s *svc) Get(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}

func main() {
	m := http.NewServeMux()
	s := &svc{}
	table := []Route{
		{"GET /named", http.HandlerFunc(get)},
		{"GET /methodval", http.HandlerFunc(s.Get)},
		{"GET /lit", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		})},
		{"GET /conv", http.HandlerFunc(get)},
		{"GET /wrap", wrap(http.HandlerFunc(get))},
		{"GET /fact", knownFactory()},
		{"GET /fs", http.FileServer(http.Dir("."))},
		{"GET /nf", http.NotFoundHandler()},
		{"GET /comp", hw{}},
		{"GET /unknown-handler", loadHandler()},
		{"GET /nilh", nil},
	}
	for _, rt := range table {
		m.Handle(rt.Pattern, rt.Handler)
	}
	http.ListenAndServe(":8080", m)
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /named")
	require.Contains(t, got, "GET /methodval")
	require.Contains(t, got, "GET /lit")
	require.Contains(t, got, "GET /conv")
	require.Contains(t, got, "GET /wrap")
	require.Contains(t, got, "GET /fact")
	require.Contains(t, got, "GET /fs")
	require.Contains(t, got, "GET /nf")
	require.Contains(t, got, "GET /comp")
	require.NotContains(t, got, "GET /unknown-handler")
	require.NotContains(t, got, "GET /nilh")
	require.True(t, hasStatus(got["GET /named"], http.StatusNoContent))
	joined := strings.Join(spec.Warnings, "\n")
	require.Contains(t, joined, "could not resolve route path")
}

func TestExtract_Issue143UniqueInitializer(t *testing.T) {
	spec := extractStdlibSrc(t, `package main

import (
	"net/http"
	"os"
)

type Route struct {
	Pattern string
	Handler http.HandlerFunc
}

func get(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}

func other() []Route {
	return []Route{{"GET /other", get}}
}

func load() []Route {
	return nil
}

func main() {
	m := http.NewServeMux()
	direct := other()
	for _, rt := range direct {
		m.HandleFunc(rt.Pattern, rt.Handler)
	}
	reassigned := []Route{{"GET /conditional", get}}
	if os.Getenv("EE_PATH") != "" {
		reassigned = load()
	}
	for _, rt := range reassigned {
		m.HandleFunc(rt.Pattern, rt.Handler)
	}
	http.ListenAndServe(":8080", m)
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /other")
	require.True(t, hasStatus(got["GET /other"], http.StatusNoContent))
	require.NotContains(t, got, "GET /conditional")
}

func TestExtract_Issue143RangeAliasAndBuiltinMutation(t *testing.T) {
	spec := extractStdlibSrc(t, `package main

import "net/http"

type Route struct {
	Pattern string
	Handler http.HandlerFunc
}

func get(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}

func main() {
	m := http.NewServeMux()
	aliased := []Route{{"GET /alias-stale", get}}
	alias := aliased
	for _, rt := range aliased {
		alias[0].Pattern = "GET /alias-actual"
		m.HandleFunc(rt.Pattern, rt.Handler)
	}
	src := []Route{{"GET /src-stale", get}}
	via := src
	for _, rt := range via {
		src[0].Pattern = "GET /src-actual"
		m.HandleFunc(rt.Pattern, rt.Handler)
	}
	copied := []Route{{"GET /copy-stale", get}}
	rep := []Route{{"GET /copy-actual", get}}
	for _, rt := range copied {
		copy(copied[:], rep)
		m.HandleFunc(rt.Pattern, rt.Handler)
	}
	http.ListenAndServe(":8080", m)
}
`)
	got := indexRoutes(spec)
	require.NotContains(t, got, "GET /alias-stale")
	require.NotContains(t, got, "GET /src-stale")
	require.NotContains(t, got, "GET /copy-stale")
	joined := strings.Join(spec.Warnings, "\n")
	require.Contains(t, joined, "could not resolve route path")
}

func TestExtract_Issue143ImportedPositionalTable(t *testing.T) {
	dir := writeTempModule(t, map[string]string{
		"routes/routes.go": `package routes

import "net/http"

type Route struct {
	Pattern string
	Handler http.HandlerFunc
}

func Get(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}

var Table = []Route{{"GET /imported", Get}}
`,
		"main.go": `package main

import (
	"net/http"

	"example.com/app/routes"
)

func main() {
	m := http.NewServeMux()
	for _, rt := range routes.Table {
		m.HandleFunc(rt.Pattern, rt.Handler)
	}
	http.ListenAndServe(":8080", m)
}
`,
	})
	spec, err := extract.Extract([]string{dir}, extract.Options{Engine: "stdlib"})
	require.NoError(t, err)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /imported")
	require.True(t, hasStatus(got["GET /imported"], http.StatusNoContent))
}

func TestExtract_Issue143ImportedTableScalarConst(t *testing.T) {
	dir := writeTempModule(t, map[string]string{
		"routes/routes.go": `package routes

import "net/http"

type Route struct {
	Pattern string
	Handler http.HandlerFunc
}

const Pattern = "GET /imported-const"

func Get(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}

var Table = []Route{{Pattern: Pattern, Handler: Get}}
`,
		"main.go": `package main

import (
	"net/http"

	"example.com/app/routes"
)

func Get(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}

func main() {
	m := http.NewServeMux()
	Pattern := "GET /local"
	_ = Pattern
	for _, rt := range routes.Table {
		m.HandleFunc(rt.Pattern, rt.Handler)
	}
	http.ListenAndServe(":8080", m)
}
`,
	})
	spec, err := extract.Extract([]string{dir}, extract.Options{Engine: "stdlib"})
	require.NoError(t, err)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /imported-const")
	require.NotContains(t, got, "GET /local")
	require.True(t, hasStatus(got["GET /imported-const"], http.StatusNoContent))
	require.False(t, hasStatus(got["GET /imported-const"], http.StatusOK))
}

func TestExtract_Issue143ImportedDispatchHandler(t *testing.T) {
	dir := writeTempModule(t, map[string]string{
		"routes/routes.go": `package routes

import "net/http"

type Route struct {
	Pattern string
	Handler http.HandlerFunc
}

func Dispatch(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/inner" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	http.NotFound(w, r)
}

var Table = []Route{{Pattern: "/", Handler: Dispatch}}
`,
		"main.go": `package main

import (
	"net/http"

	"example.com/app/routes"
)

func Dispatch(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/local-disp" {
		w.WriteHeader(http.StatusOK)
		return
	}
	http.NotFound(w, r)
}

func main() {
	m := http.NewServeMux()
	for _, rt := range routes.Table {
		m.HandleFunc(rt.Pattern, rt.Handler)
	}
	http.ListenAndServe(":8080", m)
}
`,
	})
	spec, err := extract.Extract([]string{dir}, extract.Options{Engine: "stdlib"})
	require.NoError(t, err)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /inner")
	require.NotContains(t, got, "GET /local-disp")
	require.True(t, hasStatus(got["GET /inner"], http.StatusNoContent))
}

func TestExtract_Issue143GinImportedHandlerAndConst(t *testing.T) {
	spec := mustExtract(t, "gin/issue143import", extract.Options{Engine: "gin"})
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /widgets")
	require.NotContains(t, got, "GET /local")
	w := got["GET /widgets"]
	requireBearerAuth(t, w)
	require.True(t, hasStatus(w, http.StatusOK))
	require.True(t, hasStatus(w, http.StatusUnauthorized))
	require.False(t, hasStatus(w, http.StatusNoContent))
	require.False(t, hasStatus(w, http.StatusForbidden))
	require.Equal(t, "Widget", schemaRef(responseByStatus(w, http.StatusOK).Body))
}

func TestExtract_Issue143FixturesTypeCheck(t *testing.T) {
	dir := writeTempModule(t, map[string]string{"main.go": issue143StdlibSrc})
	restore, _ := extract.PinGoCommandForTest()
	cfg := &packages.Config{
		Mode: packages.NeedName | packages.NeedTypes | packages.NeedTypesInfo | packages.NeedSyntax,
		Fset: token.NewFileSet(),
		Dir:  dir,
	}
	pkgs, err := packages.Load(cfg, ".")
	restore()
	require.NoError(t, err)
	require.NotEmpty(t, pkgs)
	for _, pkg := range pkgs {
		require.Empty(t, pkg.Errors, "load errors in %s: %v", pkg.PkgPath, pkg.Errors)
	}
}
