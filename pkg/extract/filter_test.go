package extract

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/tools/go/packages"
)

func TestRelHasSkipDir(t *testing.T) {
	t.Parallel()
	cases := []struct {
		rel  string
		skip bool
	}{
		{".", false},
		{"", false},
		{"pkg/server", false},
		{"testdata/foo", false},
		{"e2e/testserver", true},
		{"pkg/testutil", true},
		{"pkg/testutils/x", true},
		{"internal/testhelper", true},
		{"internal/testhelpers", true},
		{"examples/demo", true},
		{"example/demo", true},
		{"test/foo", true},
		{"tests/foo", true},
		{"testing/foo", true},
		{"research/opensanctions-pairs", true},
		{"tools/cmd", true},
		{"scripts/gen", true},
		{"benchmarks/http", true},
		{"benchmark/http", true},
		{"hack/scratch", true},
		{"pkg/research/x", true},
		filepathCase("cmd/api", false),
	}
	for _, tc := range cases {
		require.Equal(t, tc.skip, relHasSkipDir(tc.rel), tc.rel)
	}
}

func filepathCase(rel string, skip bool) struct {
	rel  string
	skip bool
} {
	return struct {
		rel  string
		skip bool
	}{rel: filepath.ToSlash(rel), skip: skip}
}

func TestSkipPackageName(t *testing.T) {
	t.Parallel()
	require.True(t, skipPackageName("foo_test", false))
	require.False(t, skipPackageName("foo_test", true))
	require.True(t, skipPackageName("testutil", false))
	require.True(t, skipPackageName("testutil", true))
	require.True(t, skipPackageName("testutils", false))
	require.True(t, skipPackageName("testhelper", false))
	require.True(t, skipPackageName("testhelpers", false))
	require.True(t, skipPackageName("testing", false))
	require.False(t, skipPackageName("main", false))
	require.False(t, skipPackageName("api", false))
}

func TestImportPathUnquote(t *testing.T) {
	t.Parallel()
	quoted, ok := importPath(&ast.ImportSpec{Path: &ast.BasicLit{Kind: token.STRING, Value: `"example.com/a"`}})
	require.True(t, ok)
	require.Equal(t, "example.com/a", quoted)
	raw, ok := importPath(&ast.ImportSpec{Path: &ast.BasicLit{Kind: token.STRING, Value: "`example.com/b`"}})
	require.True(t, ok)
	require.Equal(t, "example.com/b", raw)
}

func TestInternalScopeParent(t *testing.T) {
	t.Parallel()
	parent, ok := internalScopeParent(filepath.Join("/mod", "svc", "internal", "helper"))
	require.True(t, ok)
	require.Equal(t, filepath.Join("/mod", "svc"), parent)
	_, ok = internalScopeParent(filepath.Join("/mod", "svc", "lib"))
	require.False(t, ok)
}

func TestCollectPackageDirsPropagatesWalkError(t *testing.T) {
	root := t.TempDir()
	hidden := filepath.Join(root, "hidden")
	require.NoError(t, os.Mkdir(hidden, 0o755))
	require.NoError(t, os.Chmod(hidden, 0))
	t.Cleanup(func() { _ = os.Chmod(hidden, 0o755) })
	if _, err := os.ReadDir(hidden); err == nil {
		t.Skip("directory still readable after chmod 000")
	}
	_, err := collectPackageDirs(root)
	require.Error(t, err)
}

func TestRelMatch(t *testing.T) {
	t.Parallel()
	p := &Program{}
	require.True(t, p.relMatch("e2e/testserver", []string{"e2e"}))
	require.True(t, p.relMatch("e2e/testserver", []string{"e2e/testserver"}))
	require.True(t, p.relMatch("kept", []string{"kept"}))
	require.False(t, p.relMatch("kept", []string{"e2e"}))
	require.False(t, p.relMatch("pkg/server", []string{"e2e"}))
	require.True(t, p.relMatch("e2e/testserver", []string{"e2e/*"}))
	require.False(t, p.relMatch(".", []string{"e2e"}))
}

func TestSkipSecondaryMains_WatchmanLike(t *testing.T) {
	t.Parallel()
	mod := filepath.FromSlash("/mod")
	api := synthPkg("api", "example.com/app/pkg/api", mod, "/mod/pkg/api/api.go")
	postal := synthPkg("postal", "example.com/app/pkg/postal", mod, "/mod/pkg/postal/postal.go")
	uiLib := synthPkg("ui", "example.com/app/internal/ui", mod, "/mod/internal/ui/ui.go")
	astLib := synthPkg("ast", "example.com/app/internal/ast", mod, "/mod/internal/ast/ast.go")
	orphan := synthPkg("orphan", "example.com/app/pkg/orphan", mod, "/mod/pkg/orphan/orphan.go")
	server := synthPkg("main", "example.com/app/cmd/server", mod, "/mod/cmd/server/main.go")
	postalMain := synthPkg("main", "example.com/app/cmd/postal-server", mod, "/mod/cmd/postal-server/main.go")
	uiMain := synthPkg("main", "example.com/app/cmd/ui", mod, "/mod/cmd/ui/main.go")
	server.Imports = map[string]*packages.Package{
		"example.com/app/pkg/api":    api,
		"example.com/app/pkg/postal": postal,
	}
	postalMain.Imports = map[string]*packages.Package{
		"example.com/app/pkg/postal": postal,
	}
	uiMain.Imports = map[string]*packages.Package{
		"example.com/app/internal/ui":  uiLib,
		"example.com/app/internal/ast": astLib,
	}

	p := &Program{
		pkgs:  []*packages.Package{server, postalMain, uiMain, api, postal, uiLib, astLib, orphan},
		roots: []string{mod},
	}
	skipped := p.computeSkipped()
	require.False(t, skipped[server], "cmd/server stays")
	require.True(t, skipped[postalMain], "cmd/postal-server is a subset and is skipped")
	require.False(t, skipped[uiMain], "cmd/ui has extra imports and stays")
	require.False(t, skipped[api])
	require.False(t, skipped[postal], "shared library stays")
	require.False(t, skipped[uiLib], "UI libraries stay with the UI client")
	require.False(t, skipped[astLib])
	require.False(t, skipped[orphan], "library not imported by any main stays")
}

func TestSkipSecondaryMains_HTTPServingSubsetKeptWhenCovererIsNot(t *testing.T) {
	t.Parallel()
	mod := filepath.FromSlash("/mod")
	lib := synthPkg("lib", "example.com/app/lib", mod, "/mod/lib/lib.go")
	extra := synthPkg("workerpkg", "example.com/app/internal/worker", mod, "/mod/internal/worker/w.go")
	server := synthPkg("main", "example.com/app/cmd/server", mod, "/mod/cmd/server/main.go")
	worker := synthPkg("main", "example.com/app/cmd/worker", mod, "/mod/cmd/worker/main.go")
	server.Imports = map[string]*packages.Package{"example.com/app/lib": lib}
	worker.Imports = map[string]*packages.Package{
		"example.com/app/lib":             lib,
		"example.com/app/internal/worker": extra,
	}
	server.Syntax = []*ast.File{mustParseFile(t, "/mod/cmd/server/main.go", `package main
import "net/http"
func main() {
	http.HandleFunc("/api/ping", func(http.ResponseWriter, *http.Request) {})
	http.ListenAndServe(":8080", nil)
}
`)}
	worker.Syntax = []*ast.File{mustParseFile(t, "/mod/cmd/worker/main.go", `package main
import "net/http"
func main() {
	http.Get("https://example.com")
}
`)}

	p := &Program{
		pkgs:  []*packages.Package{server, worker, lib, extra},
		roots: []string{mod},
	}
	skipped := p.computeSkipped()
	require.False(t, skipped[server], "HTTP-serving cmd/server stays when the covering worker is not HTTP-serving")
	require.False(t, skipped[worker])
}

func TestSkipSecondaryMains_HTTPServingCoveredByHTTPStillSkipped(t *testing.T) {
	t.Parallel()
	mod := filepath.FromSlash("/mod")
	api := synthPkg("api", "example.com/app/pkg/api", mod, "/mod/pkg/api/api.go")
	postal := synthPkg("postal", "example.com/app/pkg/postal", mod, "/mod/pkg/postal/postal.go")
	server := synthPkg("main", "example.com/app/cmd/server", mod, "/mod/cmd/server/main.go")
	postalMain := synthPkg("main", "example.com/app/cmd/postal-server", mod, "/mod/cmd/postal-server/main.go")
	server.Imports = map[string]*packages.Package{
		"example.com/app/pkg/api":    api,
		"example.com/app/pkg/postal": postal,
	}
	postalMain.Imports = map[string]*packages.Package{
		"example.com/app/pkg/postal": postal,
	}
	server.Syntax = []*ast.File{mustParseFile(t, "/mod/cmd/server/main.go", `package main
import "net/http"
func main() {
	http.HandleFunc("/search", func(http.ResponseWriter, *http.Request) {})
	http.ListenAndServe(":8080", nil)
}
`)}
	postalMain.Syntax = []*ast.File{mustParseFile(t, "/mod/cmd/postal-server/main.go", `package main
import "net/http"
func main() {
	http.HandleFunc("/parse", func(http.ResponseWriter, *http.Request) {})
	http.ListenAndServe(":8081", nil)
}
`)}

	p := &Program{
		pkgs:  []*packages.Package{server, postalMain, api, postal},
		roots: []string{mod},
	}
	skipped := p.computeSkipped()
	require.False(t, skipped[server])
	require.True(t, skipped[postalMain], "secondary HTTP main covered by an HTTP-serving main stays skipped")
}

func TestPackageIsHTTPServing_ClientGetIsNotServing(t *testing.T) {
	t.Parallel()
	pkg := synthPkg("main", "example.com/app/cmd/worker", "/mod", "/mod/cmd/worker/main.go")
	pkg.Syntax = []*ast.File{mustParseFile(t, "/mod/cmd/worker/main.go", `package main
import "net/http"
func main() {
	http.Get("https://example.com")
	c := &http.Client{}
	c.Do(nil)
}
`)}
	p := &Program{}
	require.False(t, p.packageIsHTTPServing(pkg))
}

func TestPackageIsHTTPServing_ServerLitAndListen(t *testing.T) {
	t.Parallel()
	pkg := synthPkg("main", "example.com/app/cmd/server", "/mod", "/mod/cmd/server/main.go")
	pkg.Syntax = []*ast.File{mustParseFile(t, "/mod/cmd/server/main.go", `package main
import "net/http"
func main() {
	_ = &http.Server{Addr: ":8080"}
}
`)}
	p := &Program{}
	require.True(t, p.packageIsHTTPServing(pkg))
}

func TestSkipSecondaryMains_IndependentMains(t *testing.T) {
	t.Parallel()
	mod := filepath.FromSlash("/mod")
	aLib := synthPkg("alib", "example.com/app/pkg/a", mod, "/mod/pkg/a/a.go")
	bLib := synthPkg("blib", "example.com/app/pkg/b", mod, "/mod/pkg/b/b.go")
	aMain := synthPkg("main", "example.com/app/cmd/a", mod, "/mod/cmd/a/main.go")
	bMain := synthPkg("main", "example.com/app/cmd/b", mod, "/mod/cmd/b/main.go")
	aMain.Imports = map[string]*packages.Package{"example.com/app/pkg/a": aLib}
	bMain.Imports = map[string]*packages.Package{"example.com/app/pkg/b": bLib}

	p := &Program{
		pkgs:  []*packages.Package{aMain, bMain, aLib, bLib},
		roots: []string{mod},
	}
	skipped := p.computeSkipped()
	require.False(t, skipped[aMain])
	require.False(t, skipped[bMain])
	require.False(t, skipped[aLib])
	require.False(t, skipped[bLib])
}

func TestSkipSecondaryMains_SingleMain(t *testing.T) {
	t.Parallel()
	mod := filepath.FromSlash("/mod")
	lib := synthPkg("lib", "example.com/app/lib", mod, "/mod/lib/lib.go")
	main := synthPkg("main", "example.com/app", mod, "/mod/main.go")
	main.Imports = map[string]*packages.Package{"example.com/app/lib": lib}

	p := &Program{
		pkgs:  []*packages.Package{main, lib},
		roots: []string{mod},
	}
	skipped := p.computeSkipped()
	require.False(t, skipped[main])
	require.False(t, skipped[lib])
}

func TestSkipSecondaryMains_ExplicitSubpackageTarget(t *testing.T) {
	t.Parallel()
	mod := filepath.FromSlash("/mod")
	api := synthPkg("api", "example.com/app/pkg/api", mod, "/mod/pkg/api/api.go")
	auxlib := synthPkg("auxlib", "example.com/app/pkg/auxlib", mod, "/mod/pkg/auxlib/auxlib.go")
	server := synthPkg("main", "example.com/app/cmd/server", mod, "/mod/cmd/server/main.go")
	aux := synthPkg("main", "example.com/app/cmd/aux", mod, "/mod/cmd/aux/main.go")
	server.Imports = map[string]*packages.Package{
		"example.com/app/pkg/api":    api,
		"example.com/app/pkg/auxlib": auxlib,
	}
	aux.Imports = map[string]*packages.Package{
		"example.com/app/pkg/auxlib": auxlib,
	}

	p := &Program{
		pkgs:  []*packages.Package{aux, auxlib},
		roots: []string{filepath.FromSlash("/mod/cmd/aux")},
	}
	skipped := p.computeSkipped()
	require.False(t, skipped[aux], "explicit secondary binary stays")
	require.False(t, skipped[auxlib])
}

func TestSkipSecondaryMains_RootMainIsTop(t *testing.T) {
	t.Parallel()
	mod := filepath.FromSlash("/mod")
	srv := synthPkg("server", "example.com/app/server", mod, "/mod/server/server.go")
	root := synthPkg("main", "example.com/app", mod, "/mod/main.go")
	cli := synthPkg("main", "example.com/app/cmd/cli", mod, "/mod/cmd/cli/main.go")
	root.Imports = map[string]*packages.Package{"example.com/app/server": srv}
	cli.Imports = map[string]*packages.Package{"example.com/app/server": srv}

	p := &Program{
		pkgs:  []*packages.Package{root, srv, cli},
		roots: []string{mod},
	}
	skipped := p.computeSkipped()
	require.False(t, skipped[root], "module-root main is the top")
	require.False(t, skipped[srv])
	require.True(t, skipped[cli], "other binary skipped")
}

func TestSkipSecondaryMains_EqualReachLexTieBreak(t *testing.T) {
	t.Parallel()
	mod := filepath.FromSlash("/mod")
	lib := synthPkg("lib", "example.com/app/lib", mod, "/mod/lib/lib.go")
	a := synthPkg("main", "example.com/app/cmd/a", mod, "/mod/cmd/a/main.go")
	b := synthPkg("main", "example.com/app/cmd/b", mod, "/mod/cmd/b/main.go")
	a.Imports = map[string]*packages.Package{"example.com/app/lib": lib}
	b.Imports = map[string]*packages.Package{"example.com/app/lib": lib}

	p := &Program{
		pkgs:  []*packages.Package{a, b, lib},
		roots: []string{mod},
	}
	skipped := p.computeSkipped()
	require.False(t, skipped[a], "lexicographically smaller path stays")
	require.True(t, skipped[b], "equal-reach peer is skipped")
	require.False(t, skipped[lib])
}

func TestSkipSecondaryMains_EqualReachPrefersCmdServer(t *testing.T) {
	t.Parallel()
	mod := filepath.FromSlash("/mod")
	lib := synthPkg("lib", "example.com/app/lib", mod, "/mod/lib/lib.go")
	server := synthPkg("main", "example.com/app/cmd/server", mod, "/mod/cmd/server/main.go")
	other := synthPkg("main", "example.com/app/cmd/aaa", mod, "/mod/cmd/aaa/main.go")
	server.Imports = map[string]*packages.Package{"example.com/app/lib": lib}
	other.Imports = map[string]*packages.Package{"example.com/app/lib": lib}

	p := &Program{
		pkgs:  []*packages.Package{other, server, lib},
		roots: []string{mod},
	}
	skipped := p.computeSkipped()
	require.False(t, skipped[server], "cmd/server wins the equal-reach tie-break")
	require.True(t, skipped[other], "lex-smaller cmd/aaa is still skipped")
	require.False(t, skipped[lib])
}

func TestSkipSecondaryMains_EqualReachPrefersRootMain(t *testing.T) {
	t.Parallel()
	mod := filepath.FromSlash("/mod")
	lib := synthPkg("lib", "example.com/app/lib", mod, "/mod/lib/lib.go")
	root := synthPkg("main", "example.com/app", mod, "/mod/main.go")
	cli := synthPkg("main", "example.com/app/cmd/cli", mod, "/mod/cmd/cli/main.go")
	root.Imports = map[string]*packages.Package{"example.com/app/lib": lib}
	cli.Imports = map[string]*packages.Package{"example.com/app/lib": lib}

	p := &Program{
		pkgs:  []*packages.Package{root, cli, lib},
		roots: []string{mod},
	}
	skipped := p.computeSkipped()
	require.False(t, skipped[root], "module-root main wins the equal-reach tie-break")
	require.True(t, skipped[cli])
	require.False(t, skipped[lib])
}

func TestSkipSecondaryMains_FailedImportIgnored(t *testing.T) {
	t.Parallel()
	mod := filepath.FromSlash("/mod")
	api := synthPkg("api", "example.com/app/pkg/api", mod, "/mod/pkg/api/api.go")
	helper := synthPkg("helper", "example.com/app/pkg/helper", mod, "/mod/pkg/helper/helper.go")
	server := synthPkg("main", "example.com/app/cmd/server", mod, "/mod/cmd/server/main.go")
	aux := synthPkg("main", "example.com/app/cmd/aux", mod, "/mod/cmd/aux/main.go")
	server.Imports = map[string]*packages.Package{
		"example.com/app/pkg/api":    api,
		"example.com/app/pkg/helper": helper,
		"broken":                     nil,
		"failed":                     &packages.Package{},
	}
	aux.Imports = map[string]*packages.Package{
		"example.com/app/pkg/helper": helper,
	}

	p := &Program{
		pkgs:  []*packages.Package{server, aux, api, helper},
		roots: []string{mod},
	}
	skipped := p.computeSkipped()
	require.False(t, skipped[server])
	require.True(t, skipped[aux])
	require.False(t, skipped[api])
	require.False(t, skipped[helper])
}

func TestSkipSecondaryMains_EmptyReachMainStays(t *testing.T) {
	t.Parallel()
	mod := filepath.FromSlash("/mod")
	api := synthPkg("api", "example.com/app/pkg/api", mod, "/mod/pkg/api/api.go")
	server := synthPkg("main", "example.com/app/cmd/server", mod, "/mod/cmd/server/main.go")
	health := synthPkg("main", "example.com/app/cmd/health", mod, "/mod/cmd/health/main.go")
	server.Imports = map[string]*packages.Package{"example.com/app/pkg/api": api}

	p := &Program{
		pkgs:  []*packages.Package{server, health, api},
		roots: []string{mod},
	}
	skipped := p.computeSkipped()
	require.False(t, skipped[server])
	require.False(t, skipped[health], "stdlib-only main is never secondary")
	require.False(t, skipped[api])
}

func TestSkipSecondaryMains_StdlibOnlyMainsInDifferentModulesBothStay(t *testing.T) {
	t.Parallel()
	modA := filepath.FromSlash("/modA")
	modB := filepath.FromSlash("/modB")
	aMain := synthPkg("main", "example.com/a", modA, "/modA/main.go")
	aMain.Module.Path = "example.com/a"
	bMain := synthPkg("main", "example.com/b", modB, "/modB/main.go")
	bMain.Module.Path = "example.com/b"

	p := &Program{
		pkgs:  []*packages.Package{aMain, bMain},
		roots: []string{modA, modB},
	}
	skipped := p.computeSkipped()
	require.False(t, skipped[aMain], "stdlib-only main in module A stays")
	require.False(t, skipped[bMain], "stdlib-only main in module B stays")
}

func TestSkipSecondaryMains_DoesNotSuppressMainInOtherModule(t *testing.T) {
	t.Parallel()
	modA := filepath.FromSlash("/modA")
	modB := filepath.FromSlash("/modB")
	libA := synthPkg("alib", "example.com/a/lib", modA, "/modA/lib/lib.go")
	libA.Module.Path = "example.com/a"
	libB := synthPkg("blib", "example.com/b/lib", modB, "/modB/lib/lib.go")
	libB.Module.Path = "example.com/b"
	aMain := synthPkg("main", "example.com/a", modA, "/modA/main.go")
	aMain.Module.Path = "example.com/a"
	bMain := synthPkg("main", "example.com/b", modB, "/modB/main.go")
	bMain.Module.Path = "example.com/b"
	aMain.Imports = map[string]*packages.Package{"example.com/a/lib": libA}
	bMain.Imports = map[string]*packages.Package{
		"example.com/a/lib": libA,
		"example.com/b/lib": libB,
	}

	p := &Program{
		pkgs:  []*packages.Package{aMain, bMain, libA, libB},
		roots: []string{modA, modB},
	}
	skipped := p.computeSkipped()
	require.False(t, skipped[aMain], "main in module A is not secondary to a superset main in module B")
	require.False(t, skipped[bMain])
	require.False(t, skipped[libA])
	require.False(t, skipped[libB])
}

func TestSkipSecondaryMains_TestVariantDoesNotChangeSelection(t *testing.T) {
	t.Parallel()
	mod := filepath.FromSlash("/mod")
	aLib := synthPkg("alib", "example.com/app/pkg/a", mod, "/mod/pkg/a/a.go")
	bLib := synthPkg("blib", "example.com/app/pkg/b", mod, "/mod/pkg/b/b.go")
	aLibTest := synthPkg("alib", "example.com/app/pkg/a", mod, "/mod/pkg/a/a_test.go")
	aLibTest.ID = "example.com/app/pkg/a [example.com/app/pkg/a.test]"
	aLibTest.Imports = map[string]*packages.Package{"example.com/app/pkg/b": bLib}

	aMain := synthPkg("main", "example.com/app/cmd/a", mod, "/mod/cmd/a/main.go")
	bMain := synthPkg("main", "example.com/app/cmd/b", mod, "/mod/cmd/b/main.go")
	aMain.Imports = map[string]*packages.Package{"example.com/app/pkg/a": aLib}
	bMain.Imports = map[string]*packages.Package{"example.com/app/pkg/b": bLib}

	orders := []struct {
		name string
		pkgs []*packages.Package
	}{
		{"lib-then-test", []*packages.Package{aMain, bMain, aLib, aLibTest, bLib}},
		{"test-then-lib", []*packages.Package{aMain, bMain, aLibTest, aLib, bLib}},
		{"test-last", []*packages.Package{aMain, bMain, aLib, bLib, aLibTest}},
	}
	for _, tc := range orders {
		t.Run(tc.name, func(t *testing.T) {
			p := &Program{
				pkgs:  tc.pkgs,
				roots: []string{mod},
				opts:  Options{IncludeTests: true},
			}
			skipped := p.computeSkipped()
			require.False(t, skipped[aMain], "independent main a stays")
			require.False(t, skipped[bMain], "independent main b stays")
			require.False(t, skipped[aLib])
			require.False(t, skipped[bLib])
		})
	}
}

func TestSkipSecondaryMains_IncludePathsKeepsAuxMain(t *testing.T) {
	t.Parallel()
	mod := filepath.FromSlash("/mod")
	api := synthPkg("api", "example.com/app/pkg/api", mod, "/mod/pkg/api/api.go")
	server := synthPkg("main", "example.com/app/cmd/server", mod, "/mod/cmd/server/main.go")
	aux := synthPkg("main", "example.com/app/cmd/aux", mod, "/mod/cmd/aux/main.go")
	server.Imports = map[string]*packages.Package{"example.com/app/pkg/api": api}

	p := &Program{
		pkgs:  []*packages.Package{server, aux, api},
		roots: []string{mod},
		opts:  Options{IncludePaths: []string{"cmd/aux"}},
	}
	skipped := p.computeSkipped()
	require.False(t, skipped[server])
	require.False(t, skipped[aux], "IncludePaths re-includes the auxiliary main")
}

func TestSkipSecondaryMains_ResearchDirAlreadySkipped(t *testing.T) {
	t.Parallel()
	mod := filepath.FromSlash("/mod")
	api := synthPkg("api", "example.com/app/pkg/api", mod, "/mod/pkg/api/api.go")
	server := synthPkg("main", "example.com/app/cmd/server", mod, "/mod/cmd/server/main.go")
	research := synthPkg("main", "example.com/app/research/pairs", mod, "/mod/research/pairs/main.go")
	server.Imports = map[string]*packages.Package{"example.com/app/pkg/api": api}

	p := &Program{
		pkgs:  []*packages.Package{server, research, api},
		roots: []string{mod},
	}
	skipped := p.computeSkipped()
	require.True(t, skipped[research], "research/ skipped by directory name")
	require.False(t, skipped[server], "lone remaining main is not dropped")
}

func TestSkipSecondaryMains_AchStyleLibraryRootStays(t *testing.T) {
	t.Parallel()
	mod := filepath.FromSlash("/mod")
	lib := synthPkg("ach", "example.com/ach", mod, "/mod/ach.go")
	srv := synthPkg("server", "example.com/ach/server", mod, "/mod/server/server.go")
	cmd := synthPkg("main", "example.com/ach/cmd/server", mod, "/mod/cmd/server/main.go")
	cli := synthPkg("main", "example.com/ach/cmd/cli", mod, "/mod/cmd/cli/main.go")
	cmd.Imports = map[string]*packages.Package{
		"example.com/ach":        lib,
		"example.com/ach/server": srv,
	}
	cli.Imports = map[string]*packages.Package{
		"example.com/ach": lib,
	}

	p := &Program{
		pkgs:  []*packages.Package{lib, srv, cmd, cli},
		roots: []string{mod},
	}
	skipped := p.computeSkipped()
	require.False(t, skipped[lib], "library root stays")
	require.False(t, skipped[srv], "server package stays")
	require.False(t, skipped[cmd], "cmd/server is the top main")
	require.True(t, skipped[cli], "CLI binary skipped")
}

func TestAnalyzingModuleRoot(t *testing.T) {
	t.Parallel()
	mod := filepath.FromSlash("/mod")
	pkg := synthPkg("main", "example.com/app", mod, "/mod/main.go")
	p := &Program{pkgs: []*packages.Package{pkg}, roots: []string{mod}}
	require.True(t, p.analyzingModuleRoot())

	p.roots = []string{filepath.FromSlash("/mod/cmd/aux")}
	require.False(t, p.analyzingModuleRoot())

	p.pkgs[0].Module = nil
	p.roots = []string{mod}
	require.False(t, p.analyzingModuleRoot())
}

func TestSameModule(t *testing.T) {
	t.Parallel()
	mod := filepath.FromSlash("/mod")
	a := synthPkg("main", "example.com/a", mod, "/mod/a.go")
	b := synthPkg("main", "example.com/b", mod, "/mod/b.go")
	require.True(t, sameModule(a, b))

	other := synthPkg("main", "example.com/c", "/other", "/other/c.go")
	require.False(t, sameModule(a, other))

	pathA := synthPkg("main", "example.com/x", "", "/x/main.go")
	pathA.Module.Dir = ""
	pathA.Module.Path = "example.com/x"
	pathB := synthPkg("main", "example.com/x/cmd", "", "/x/cmd/main.go")
	pathB.Module.Dir = ""
	pathB.Module.Path = "example.com/x"
	pathC := synthPkg("main", "example.com/y", "", "/y/main.go")
	pathC.Module.Dir = ""
	pathC.Module.Path = "example.com/y"
	require.True(t, sameModule(pathA, pathB), "same Module.Path groups together when Dir is empty")
	require.False(t, sameModule(pathA, pathC))

	noMod := synthPkg("main", "example.com/z", mod, "/z/main.go")
	noMod.Module = nil
	alsoNo := synthPkg("main", "example.com/w", mod, "/w/main.go")
	alsoNo.Module = nil
	require.True(t, sameModule(noMod, alsoNo), "packages with no module group together")
	require.False(t, sameModule(noMod, a), "no-module packages are not grouped with a module")
}

func TestPreferredMain(t *testing.T) {
	t.Parallel()
	mod := filepath.FromSlash("/mod")
	rootDirs := map[string]bool{filepath.Clean(mod): true}
	root := synthPkg("main", "example.com/app", mod, "/mod/main.go")
	server := synthPkg("main", "example.com/app/cmd/server", mod, "/mod/cmd/server/main.go")
	cli := synthPkg("main", "example.com/app/cmd/cli", mod, "/mod/cmd/cli/main.go")
	aaa := synthPkg("main", "example.com/app/cmd/aaa", mod, "/mod/cmd/aaa/main.go")

	require.True(t, preferredMain(root, server, rootDirs))
	require.False(t, preferredMain(server, root, rootDirs))
	require.True(t, preferredMain(server, cli, rootDirs))
	require.False(t, preferredMain(cli, server, rootDirs))
	require.True(t, preferredMain(server, aaa, rootDirs), "cmd/server beats lex-smaller cmd/aaa")
	require.True(t, preferredMain(aaa, cli, rootDirs), "lexicographically smaller path")
	require.False(t, preferredMain(cli, aaa, rootDirs))
}

func synthPkg(name, pkgPath, modDir, file string) *packages.Package {
	return &packages.Package{
		Name:    name,
		PkgPath: pkgPath,
		GoFiles: []string{filepath.FromSlash(file)},
		Module:  &packages.Module{Dir: filepath.FromSlash(modDir), Path: "example.com/app"},
	}
}

func mustParseFile(t *testing.T, filename, src string) *ast.File {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), filename, src, 0)
	require.NoError(t, err)
	return f
}
