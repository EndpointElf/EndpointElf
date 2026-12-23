package extract_test

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/stretchr/testify/require"
)

func TestExtract_PrefixFlagBlackbox(t *testing.T) {
	spec := mustExtract(t, "stdlib/prefixflag", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)

	for _, path := range []string{"/metrics", "/probe", "/", "/-/reload", "/-/healthy", "/logs", "/config"} {
		require.Contains(t, got, "GET "+path, "missing %s", path)
	}
	require.NotContains(t, got, "GET /slow")
	require.Empty(t, spec.Warnings)
}

func TestExtract_PrefixFlagEmpty(t *testing.T) {
	spec := mustExtract(t, "stdlib/prefixflagempty", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)

	for _, path := range []string{"/metrics", "/probe", "/", "/-/reload", "/-/healthy", "/logs", "/config"} {
		require.Contains(t, got, "GET "+path, "missing %s", path)
	}
	require.NotContains(t, got, "GET /slow")
}

func TestExtract_ResolverTable(t *testing.T) {
	spec := mustExtract(t, "stdlib/resolver", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)

	cases := []struct {
		name string
		path string
	}{
		{"path.Join flag.String", "/join"},
		{"string concatenation", "/plus"},
		{"flag.StringVar", "/sv"},
		{"pflag.String", "/pflag"},
		{"pflag.StringVar", "/pflagvar"},
		{"kingpin Flag.Default.String", "/kingpin"},
		{"kingpin app.Flag.Default.String", "/appkp"},
		{"helper function", "/helper"},
		{"local joined variable", "/local"},
		{"strings.TrimRight", "/trimright"},
		{"strings.TrimSuffix", "/trimsuffix"},
		{"strings.TrimPrefix", "/keep"},
		{"filepath.ToSlash Join", "/fp"},
		{"fmt.Sprintf", "/fmt/sprintf"},
		{"path.Join probe", "/probe"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Contains(t, got, "GET "+tc.path)
		})
	}
	require.Empty(t, spec.Warnings)
}

func TestExtract_UnresolvedPathWarning(t *testing.T) {
	spec := mustExtract(t, "stdlib/unresolved", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /ok")
	require.NotContains(t, got, "GET /x")
	require.NotEmpty(t, spec.Warnings)
	joined := strings.Join(spec.Warnings, "\n")
	require.Contains(t, joined, "warning: could not resolve route path at")
	require.Contains(t, joined, "path.Join")
	require.Equal(t, spec.Warnings, append([]string(nil), spec.Warnings...))
	for i := 1; i < len(spec.Warnings); i++ {
		require.LessOrEqual(t, spec.Warnings[i-1], spec.Warnings[i])
	}
}

func TestExtract_PackageFilter(t *testing.T) {
	spec := mustExtract(t, "pkgfilter", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /app")
	require.Contains(t, got, "GET /kept")
	require.NotContains(t, got, "GET /slow")
	require.NotContains(t, got, "GET /testutil-route")
	require.NotContains(t, got, "GET /example-route")
	require.NotContains(t, got, "GET /third")
	require.NotContains(t, got, "GET /research-route")
	require.NotContains(t, got, "GET /tools-route")
	require.NotContains(t, got, "GET /scripts-route")
	require.NotContains(t, got, "GET /benchmarks-route")
	require.NotContains(t, got, "GET /benchmark-route")
	require.NotContains(t, got, "GET /hack-route")
}

func TestExtract_PackageFilterIncludePaths(t *testing.T) {
	spec := mustExtract(t, "pkgfilter", extract.Options{
		Engine:       "stdlib",
		IncludePaths: []string{"e2e"},
	})
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /app")
	require.Contains(t, got, "GET /slow")
	require.NotContains(t, got, "GET /testutil-route")
}

func TestExtract_PackageFilterIncludeResearch(t *testing.T) {
	spec := mustExtract(t, "pkgfilter", extract.Options{
		Engine:       "stdlib",
		IncludePaths: []string{"research"},
	})
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /app")
	require.Contains(t, got, "GET /research-route")
	require.NotContains(t, got, "GET /tools-route")
}

func TestExtract_PackageFilterExplicitSkipDir(t *testing.T) {
	spec := mustExtract(t, "pkgfilter/research", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /research-route")
}

func TestExtract_PackageFilterExcludePaths(t *testing.T) {
	spec := mustExtract(t, "pkgfilter", extract.Options{
		Engine:       "stdlib",
		ExcludePaths: []string{"kept"},
	})
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /app")
	require.NotContains(t, got, "GET /kept")
}

func TestExtract_PackageFilterIncludeTestsKeepsTestOnlyImport(t *testing.T) {
	spec := mustExtract(t, "pkgfilter", extract.Options{
		Engine:       "stdlib",
		IncludeTests: true,
	})
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /app")
	require.Contains(t, got, "GET /third")
}

func TestExtract_RootInsideTestdataE2E(t *testing.T) {
	dir := filepath.Join("..", "openapi", "testdata", "e2e", "stdlib", "basic")
	spec, err := extract.Extract([]string{dir}, extract.Options{Engine: "stdlib"})
	require.NoError(t, err)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /health")
	require.Contains(t, got, "GET /items/{id}")
}

func TestExtract_SchemaNameDisambiguation(t *testing.T) {
	spec := mustExtract(t, "schemaname", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /pairs")
	require.Contains(t, got, "GET /cascade")
	require.Contains(t, got, "GET /foobar")
	require.Contains(t, got, "GET /bazqux")

	require.Contains(t, spec.Schemas, "ollamaEmbedRequest")
	require.Contains(t, spec.Schemas, "widgetRequest")
	require.NotContains(t, spec.Schemas, "Opensanctions-pairsollamaEmbedRequest")
	require.NotContains(t, spec.Schemas, "Cascade-embeddingsollamaEmbedRequest")
	require.NotContains(t, spec.Schemas, "Foo_barwidgetRequest")
	require.NotContains(t, spec.Schemas, "Baz-quxwidgetRequest")

	prefixedOllama := collidingSchemaNames(spec, "ollamaEmbedRequest")
	require.Len(t, prefixedOllama, 1)
	require.Contains(t, []string{
		"OpensanctionsPairsOllamaEmbedRequest",
		"CascadeEmbeddingsOllamaEmbedRequest",
	}, prefixedOllama[0])

	prefixedWidget := collidingSchemaNames(spec, "widgetRequest")
	require.Len(t, prefixedWidget, 1)
	require.Contains(t, []string{
		"FooBarWidgetRequest",
		"BazQuxWidgetRequest",
	}, prefixedWidget[0])

	for _, path := range []string{"/pairs", "/cascade"} {
		ok := responseByStatus(got["GET "+path], http.StatusOK)
		require.NotNil(t, ok)
		require.NotNil(t, ok.Body)
		require.NotNil(t, ok.Body.Schema)
		ref := ok.Body.Schema.Ref
		require.NotEmpty(t, ref)
		require.Contains(t, spec.Schemas, ref, "path %s $ref %q must match a component name", path, ref)
	}
}

func collidingSchemaNames(spec *extract.Spec, plain string) []string {
	var out []string
	for name := range spec.Schemas {
		if name == plain {
			continue
		}
		if len(name) >= len(plain) && (name[len(name)-len(plain):] == plain || name[len(name)-len(exportNamePlain(plain)):] == exportNamePlain(plain)) {
			out = append(out, name)
		}
	}
	return out
}

func exportNamePlain(s string) string {
	if s == "" {
		return s
	}
	r := []rune(s)
	if r[0] >= 'a' && r[0] <= 'z' {
		r[0] = r[0] - 'a' + 'A'
	}
	return string(r)
}

func TestExtract_WatchmanLikeLayout(t *testing.T) {
	dir := writeTempModule(t, map[string]string{
		"cmd/server/main.go": `package main
import (
	"net/http"
	"example.com/app/pkg/api"
	_ "example.com/app/pkg/postal"
)
func main() {
	http.HandleFunc("/server", h)
	api.Register()
}
func h(http.ResponseWriter, *http.Request) {}
`,
		"cmd/postal-server/main.go": `package main
import (
	"net/http"
	"example.com/app/pkg/postal"
)
func main() {
	http.HandleFunc("/parse", h)
	postal.Register()
}
func h(http.ResponseWriter, *http.Request) {}
`,
		"cmd/ui/main.go": `package main
import (
	"net/http"
	"example.com/app/internal/ui"
	_ "example.com/app/internal/ast"
)
func main() {
	http.HandleFunc("/ui", h)
	ui.Register()
}
func h(http.ResponseWriter, *http.Request) {}
`,
		"pkg/api/api.go": `package api
import "net/http"
func Register() { http.HandleFunc("/api", func(http.ResponseWriter, *http.Request) {}) }
`,
		"pkg/postal/postal.go": `package postal
import "net/http"
func Register() { http.HandleFunc("/postal", func(http.ResponseWriter, *http.Request) {}) }
`,
		"internal/ui/ui.go": `package ui
import "net/http"
func Register() { http.HandleFunc("/uilab", func(http.ResponseWriter, *http.Request) {}) }
`,
		"internal/ast/ast.go": `package ast
func Parse() {}
`,
		"pkg/orphan/orphan.go": `package orphan
import "net/http"
func Register() { http.HandleFunc("/orphan", func(http.ResponseWriter, *http.Request) {}) }
`,
	})
	spec, err := extract.Extract([]string{dir}, extract.Options{Engine: "stdlib"})
	require.NoError(t, err)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /server")
	require.Contains(t, got, "GET /api")
	require.Contains(t, got, "GET /postal")
	require.Contains(t, got, "GET /orphan")
	require.Contains(t, got, "GET /ui")
	require.Contains(t, got, "GET /uilab")
	require.NotContains(t, got, "GET /parse")
}

func TestExtract_EqualReachTieBreakPrefersCmdServer(t *testing.T) {
	dir := writeTempModule(t, map[string]string{
		"cmd/server/main.go": `package main
import (
	"net/http"
	"example.com/app/lib"
)
func main() {
	http.HandleFunc("/server", h)
	lib.Register()
}
func h(http.ResponseWriter, *http.Request) {}
`,
		"cmd/aaa/main.go": `package main
import (
	"net/http"
	"example.com/app/lib"
)
func main() {
	http.HandleFunc("/aaa", h)
	lib.Register()
}
func h(http.ResponseWriter, *http.Request) {}
`,
		"lib/lib.go": `package lib
import "net/http"
func Register() { http.HandleFunc("/lib", func(http.ResponseWriter, *http.Request) {}) }
`,
	})
	spec, err := extract.Extract([]string{dir}, extract.Options{Engine: "stdlib"})
	require.NoError(t, err)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /server")
	require.Contains(t, got, "GET /lib")
	require.NotContains(t, got, "GET /aaa")
}

func TestExtract_ModuleRootIndependentMains(t *testing.T) {
	dir := writeTempModule(t, map[string]string{
		"cmd/a/main.go": `package main
import (
	"net/http"
	"example.com/app/pkg/a"
)
func main() {
	http.HandleFunc("/a", h)
	a.Register()
}
func h(http.ResponseWriter, *http.Request) {}
`,
		"cmd/b/main.go": `package main
import (
	"net/http"
	"example.com/app/pkg/b"
)
func main() {
	http.HandleFunc("/b", h)
	b.Register()
}
func h(http.ResponseWriter, *http.Request) {}
`,
		"pkg/a/a.go": `package a
import "net/http"
func Register() { http.HandleFunc("/alib", func(http.ResponseWriter, *http.Request) {}) }
`,
		"pkg/b/b.go": `package b
import "net/http"
func Register() { http.HandleFunc("/blib", func(http.ResponseWriter, *http.Request) {}) }
`,
	})
	spec, err := extract.Extract([]string{dir}, extract.Options{Engine: "stdlib"})
	require.NoError(t, err)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /a")
	require.Contains(t, got, "GET /b")
	require.Contains(t, got, "GET /alib")
	require.Contains(t, got, "GET /blib")
}

func TestExtract_ModuleRootSingleMain(t *testing.T) {
	dir := writeTempModule(t, map[string]string{
		"main.go": `package main
import "net/http"
func main() { http.HandleFunc("/app", h) }
func h(http.ResponseWriter, *http.Request) {}
`,
		"lib/lib.go": `package lib
import "net/http"
func Register() { http.HandleFunc("/lib", func(http.ResponseWriter, *http.Request) {}) }
`,
	})
	spec, err := extract.Extract([]string{dir}, extract.Options{Engine: "stdlib"})
	require.NoError(t, err)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /app")
	require.Contains(t, got, "GET /lib")
}

func TestExtract_ModuleRootMainIsTop(t *testing.T) {
	dir := writeTempModule(t, map[string]string{
		"main.go": `package main
import (
	"net/http"
	"example.com/app/server"
)
func main() {
	http.HandleFunc("/root", h)
	server.Register()
}
func h(http.ResponseWriter, *http.Request) {}
`,
		"server/server.go": `package server
import "net/http"
func Register() { http.HandleFunc("/health", func(http.ResponseWriter, *http.Request) {}) }
`,
		"cmd/cli/main.go": `package main
import (
	"net/http"
	"example.com/app/server"
)
func main() {
	http.HandleFunc("/cli", h)
	server.Register()
}
func h(http.ResponseWriter, *http.Request) {}
`,
	})
	spec, err := extract.Extract([]string{dir}, extract.Options{Engine: "stdlib"})
	require.NoError(t, err)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /root")
	require.Contains(t, got, "GET /health")
	require.NotContains(t, got, "GET /cli")
}

func TestExtract_StdlibOnlyMainStays(t *testing.T) {
	dir := writeTempModule(t, map[string]string{
		"main.go": `package main
import (
	"net/http"
	"example.com/app/server"
)
func main() {
	http.HandleFunc("/root", h)
	server.Register()
}
func h(http.ResponseWriter, *http.Request) {}
`,
		"server/server.go": `package server
import "net/http"
func Register() { http.HandleFunc("/health", func(http.ResponseWriter, *http.Request) {}) }
`,
		"cmd/health/main.go": `package main
import "net/http"
func main() { http.HandleFunc("/ready", h) }
func h(http.ResponseWriter, *http.Request) {}
`,
	})
	spec, err := extract.Extract([]string{dir}, extract.Options{Engine: "stdlib"})
	require.NoError(t, err)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /root")
	require.Contains(t, got, "GET /health")
	require.Contains(t, got, "GET /ready")
}

func TestExtract_ExplicitSecondaryBinaryStillAnalyzed(t *testing.T) {
	dir := writeTempModule(t, map[string]string{
		"cmd/server/main.go": `package main
import (
	"net/http"
	"example.com/app/pkg/api"
	_ "example.com/app/pkg/postal"
)
func main() {
	http.HandleFunc("/server", h)
	api.Register()
}
func h(http.ResponseWriter, *http.Request) {}
`,
		"cmd/postal-server/main.go": `package main
import (
	"net/http"
	"example.com/app/pkg/postal"
)
func main() {
	http.HandleFunc("/parse", h)
	postal.Register()
}
func h(http.ResponseWriter, *http.Request) {}
`,
		"pkg/api/api.go": `package api
import "net/http"
func Register() { http.HandleFunc("/api", func(http.ResponseWriter, *http.Request) {}) }
`,
		"pkg/postal/postal.go": `package postal
import "net/http"
func Register() { http.HandleFunc("/postal", func(http.ResponseWriter, *http.Request) {}) }
`,
	})
	spec, err := extract.Extract([]string{filepath.Join(dir, "cmd", "postal-server")}, extract.Options{Engine: "stdlib"})
	require.NoError(t, err)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /parse")
	require.NotContains(t, got, "GET /server")
}

func TestExtract_AchStyleLibraryAndServerStay(t *testing.T) {
	dir := writeTempModule(t, map[string]string{
		"ach.go": `package ach
import "net/http"
func Register() { http.HandleFunc("/lib", func(http.ResponseWriter, *http.Request) {}) }
`,
		"server/server.go": `package server
import "net/http"
func Register() { http.HandleFunc("/files", func(http.ResponseWriter, *http.Request) {}) }
`,
		"cmd/server/main.go": `package main
import (
	"net/http"
	ach "example.com/app"
	"example.com/app/server"
)
func main() {
	http.HandleFunc("/cmdserver", h)
	ach.Register()
	server.Register()
}
func h(http.ResponseWriter, *http.Request) {}
`,
		"cmd/cli/main.go": `package main
import (
	"net/http"
	_ "example.com/app"
)
func main() { http.HandleFunc("/cli", h) }
func h(http.ResponseWriter, *http.Request) {}
`,
	})
	spec, err := extract.Extract([]string{dir}, extract.Options{Engine: "stdlib"})
	require.NoError(t, err)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /cmdserver")
	require.Contains(t, got, "GET /files")
	require.Contains(t, got, "GET /lib")
	require.NotContains(t, got, "GET /cli")
}

func TestExtract_TempModuleE2EFilter(t *testing.T) {
	dir := writeTempModule(t, map[string]string{
		"main.go": `package main
import (
	"net/http"
	"path"
	"flag"
)
var prefix = flag.String("web.route-prefix", "/", "")
func main() {
	http.HandleFunc(path.Join(*prefix, "/metrics"), h)
	http.HandleFunc(*prefix, h)
}
func h(http.ResponseWriter, *http.Request) {}
`,
		"e2e/testserver/http.go": `package testserver
import "net/http"
func Register(mux *http.ServeMux) { mux.HandleFunc("/slow", func(http.ResponseWriter, *http.Request) {}) }
`,
		"testutil/util.go": `package testutil
import "net/http"
func Register(mux *http.ServeMux) { mux.HandleFunc("/testutil-route", func(http.ResponseWriter, *http.Request) {}) }
`,
	})
	spec, err := extract.Extract([]string{dir}, extract.Options{Engine: "stdlib"})
	require.NoError(t, err)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /metrics")
	require.Contains(t, got, "GET /")
	require.NotContains(t, got, "GET /slow")
	require.NotContains(t, got, "GET /testutil-route")
}

func writeTempModule(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	if _, ok := files["go.mod"]; !ok {
		require.NoError(t, os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/app\n\ngo 1.22\n"), 0o644))
	}
	for rel, src := range files {
		path := filepath.Join(dir, filepath.FromSlash(rel))
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(src), 0o644))
	}
	return dir
}
