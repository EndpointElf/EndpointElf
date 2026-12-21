package extract_test

import (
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
