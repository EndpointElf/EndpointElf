package extract

import (
	"fmt"
	"go/ast"
	"go/types"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"golang.org/x/tools/go/packages"
)

func TestPinGoCommandRespectsUserGOTOOLCHAIN(t *testing.T) {
	goBin := compiledGoBinary()
	if goBin == "" {
		t.Skip("compiled GOROOT has no go binary")
	}

	t.Setenv("GOTOOLCHAIN", "go1.22.0")
	oldPath := os.Getenv("PATH")
	oldRoot, hadRoot := os.LookupEnv("GOROOT")

	restore, userSet := pinGoCommand()
	require.True(t, userSet)
	require.Equal(t, "go1.22.0", os.Getenv("GOTOOLCHAIN"), "user GOTOOLCHAIN must not be overridden")
	require.Equal(t, compiledGOROOT(), os.Getenv("GOROOT"))
	bin := filepath.Dir(goBin)
	require.True(t, strings.HasPrefix(os.Getenv("PATH"), bin+string(os.PathListSeparator)) || os.Getenv("PATH") == bin)
	found, err := exec.LookPath("go")
	require.NoError(t, err)
	require.Equal(t, goBin, found)
	restore()

	require.Equal(t, oldPath, os.Getenv("PATH"))
	require.Equal(t, "go1.22.0", os.Getenv("GOTOOLCHAIN"))
	_, stillRoot := os.LookupEnv("GOROOT")
	require.Equal(t, hadRoot, stillRoot)
	if hadRoot {
		require.Equal(t, oldRoot, os.Getenv("GOROOT"))
	}
}

func TestIsGoToolchainError(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		text string
		want bool
	}{
		{
			name: "requires go >= with local pin",
			text: "go: go.mod requires go >= 1.27.0 (running go 1.26.12; GOTOOLCHAIN=local)",
			want: true,
		},
		{
			name: "requires go1.X",
			text: "err: exit status 1: stderr: go: module example.com/foo requires go1.22",
			want: true,
		},
		{
			name: "requires go 1.X",
			text: "go: go.mod requires go 1.27.0",
			want: true,
		},
		{
			name: "toolchain download",
			text: "go: downloading go1.27.0 (linux/amd64)\ngo: download go1.27.0 for linux/amd64: toolchain not available",
			want: true,
		},
		{
			name: "golang.org/toolchain module",
			text: "go: golang.org/toolchain@v0.0.1-go1.27.0.linux-amd64: verifying module: checksum database disabled",
			want: true,
		},
		{
			name: "GOTOOLCHAIN=off",
			text: "go: go.mod requires go >= 1.27.0 (running go 1.26.12; GOTOOLCHAIN=off)",
			want: true,
		},
		{
			name: "requires toolchain",
			text: "go: go.mod requires toolchain go1.27.0",
			want: true,
		},
		{
			name: "ordinary type error",
			text: "main.go:3:1: undefined: foo",
			want: false,
		},
		{
			name: "empty",
			text: "",
			want: false,
		},
		{
			name: "unrelated list error",
			text: "no Go files in /tmp/example",
			want: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.want, isGoToolchainErrorText(tc.text), tc.text)
			err := error(nil)
			if tc.text != "" {
				err = fmt.Errorf("%s", tc.text)
			}
			require.Equal(t, tc.want, isGoToolchainError(err, nil), tc.text)
			if tc.text != "" {
				pkgs := []*packages.Package{{
					Errors: []packages.Error{{Msg: tc.text}},
				}}
				require.Equal(t, tc.want, isGoToolchainError(nil, pkgs), tc.text)
			}
		})
	}
}

func TestParseRequiredGoVersion(t *testing.T) {
	t.Parallel()
	cases := []struct {
		text, want string
	}{
		{"go: go.mod requires go >= 1.27.0 (running go 1.26.12; GOTOOLCHAIN=local)", "1.27.0"},
		{"go: module example.com/foo requires go >= 1.22", "1.22"},
		{"go: module example.com/foo requires go1.21.5", "1.21.5"},
		{"go: downloading go1.99.0 (linux/amd64)", "1.99.0"},
		{"go: download go1.27.0 for linux/amd64: toolchain not available", "1.27.0"},
		{"main.go:3:1: undefined: foo", ""},
		{"", ""},
	}
	for _, tc := range cases {
		require.Equal(t, tc.want, parseRequiredGoVersion(tc.text), tc.text)
	}
}

func TestToolchainLoadError(t *testing.T) {
	t.Parallel()
	first := fmt.Errorf("err: exit status 1: stderr: go: go.mod requires go >= 1.27.0 (running go 1.26.12; GOTOOLCHAIN=local)")
	retry := fmt.Errorf("go: download go1.27.0 for linux/amd64: toolchain not available")
	err := toolchainLoadError(first, nil, retry, nil)
	require.Error(t, err)
	msg := err.Error()
	require.Contains(t, msg, "1.27.0")
	require.Contains(t, msg, runtime.Version())
	require.Contains(t, msg, "GOTOOLCHAIN=auto")
	require.Contains(t, msg, "GOTOOLCHAIN=go1.27.0")
	require.Contains(t, msg, "upgrade/rebuild EndpointElf")
	require.Contains(t, msg, "toolchain not available")
	require.Contains(t, msg, "loading packages:")
}

func TestLoadNormalModulePinsWithoutRetry(t *testing.T) {
	unsetGoToolchain(t)
	setTempGoEnv(t, "")
	compiled := mustCompiledGoVersion(t)
	dir := writeLoadTestModule(t, compatibleGoModVersion(compiled))

	oldPath := os.Getenv("PATH")
	oldRoot, hadRoot := os.LookupEnv("GOROOT")
	_, hadTC := os.LookupEnv("GOTOOLCHAIN")

	prog, err := Load([]string{dir})
	require.NoError(t, err)
	require.NotNil(t, prog)

	assertEnvRestored(t, oldPath, hadRoot, oldRoot, hadTC)
}

func TestLoadUserGOTOOLCHAINSkipsFallback(t *testing.T) {
	compiled := mustCompiledGoVersion(t)
	newer := compiled.bumpPatch().String()
	t.Setenv("GOTOOLCHAIN", "local")
	dir := writeLoadTestModule(t, newer)

	oldPath := os.Getenv("PATH")
	oldRoot, hadRoot := os.LookupEnv("GOROOT")

	_, err := Load([]string{dir})
	require.Error(t, err)
	require.Contains(t, err.Error(), "GOTOOLCHAIN=local")
	require.NotContains(t, err.Error(), "upgrade/rebuild EndpointElf")

	require.Equal(t, oldPath, os.Getenv("PATH"))
	require.Equal(t, "local", os.Getenv("GOTOOLCHAIN"))
	_, stillRoot := os.LookupEnv("GOROOT")
	require.Equal(t, hadRoot, stillRoot)
	if hadRoot {
		require.Equal(t, oldRoot, os.Getenv("GOROOT"))
	}
}

func TestLoadNewerGoModuleFallsBackToAuto(t *testing.T) {
	unsetGoToolchain(t)
	setTempGoEnv(t, "")
	compiled := mustCompiledGoVersion(t)
	newer, ok := firstAvailableNewerToolchain(t, compiled)
	if !ok {
		t.Skipf("no Go toolchain newer than %s is available to test GOTOOLCHAIN=auto fallback", compiled)
	}
	dir := writeLoadTestModule(t, newer)

	oldPath := os.Getenv("PATH")
	oldRoot, hadRoot := os.LookupEnv("GOROOT")
	_, hadTC := os.LookupEnv("GOTOOLCHAIN")

	prog, err := Load([]string{dir})
	require.NoError(t, err)
	require.NotNil(t, prog)
	require.NotEmpty(t, prog.pkgs)

	assertEnvRestored(t, oldPath, hadRoot, oldRoot, hadTC)
}

func TestLoadMissingToolchainReturnsActionableError(t *testing.T) {
	unsetGoToolchain(t)
	setTempGoEnv(t, "")
	compiled := mustCompiledGoVersion(t)
	missing := missingToolchainVersion(compiled)
	dir := writeLoadTestModule(t, missing)

	oldPath := os.Getenv("PATH")
	oldRoot, hadRoot := os.LookupEnv("GOROOT")
	_, hadTC := os.LookupEnv("GOTOOLCHAIN")

	_, err := Load([]string{dir})
	require.Error(t, err)
	msg := err.Error()
	require.Contains(t, msg, missing)
	require.Contains(t, msg, runtime.Version())
	require.Contains(t, msg, "GOTOOLCHAIN=auto")
	require.Contains(t, msg, "upgrade/rebuild EndpointElf")
	require.Regexp(t, `(?i)toolchain not available|download go1\.|requires go`, msg)
	assertEnvRestored(t, oldPath, hadRoot, oldRoot, hadTC)
}

func TestLoadOverlappingPinDoesNotSkipFallback(t *testing.T) {
	unsetGoToolchain(t)
	setTempGoEnv(t, "")
	compiled := mustCompiledGoVersion(t)
	newer, ok := firstAvailableNewerToolchain(t, compiled)
	if !ok {
		t.Skipf("no Go toolchain newer than %s is available to test GOTOOLCHAIN=auto fallback", compiled)
	}
	dir := writeLoadTestModule(t, newer)

	oldPath := os.Getenv("PATH")
	oldRoot, hadRoot := os.LookupEnv("GOROOT")
	_, hadTC := os.LookupEnv("GOTOOLCHAIN")

	goPinMu.Lock()
	require.NoError(t, os.Setenv("GOTOOLCHAIN", "local"))

	type loadResult struct {
		prog *Program
		err  error
	}
	ch := make(chan loadResult, 1)
	go func() {
		prog, err := Load([]string{dir})
		ch <- loadResult{prog, err}
	}()

	time.Sleep(200 * time.Millisecond)
	require.NoError(t, os.Unsetenv("GOTOOLCHAIN"))
	goPinMu.Unlock()

	got := <-ch
	require.NoError(t, got.err)
	require.NotNil(t, got.prog)
	require.NotEmpty(t, got.prog.pkgs)
	assertEnvRestored(t, oldPath, hadRoot, oldRoot, hadTC)
}

func TestLoadSavedGOTOOLCHAINLocalSkipsFallback(t *testing.T) {
	if compiledGoBinary() == "" {
		t.Skip("compiled GOROOT has no go binary")
	}
	unsetGoToolchain(t)
	setTempGoEnv(t, "GOTOOLCHAIN=local\n")
	compiled := mustCompiledGoVersion(t)
	newer := compiled.bumpPatch().String()
	dir := writeLoadTestModule(t, newer)

	oldPath := os.Getenv("PATH")
	oldRoot, hadRoot := os.LookupEnv("GOROOT")
	_, hadTC := os.LookupEnv("GOTOOLCHAIN")

	_, err := Load([]string{dir})
	require.Error(t, err)
	require.Contains(t, err.Error(), "GOTOOLCHAIN=local")
	require.NotContains(t, err.Error(), "upgrade/rebuild EndpointElf")
	assertEnvRestored(t, oldPath, hadRoot, oldRoot, hadTC)
}

func TestLoadSavedGOTOOLCHAINAutoFallsBack(t *testing.T) {
	if compiledGoBinary() == "" {
		t.Skip("compiled GOROOT has no go binary")
	}
	unsetGoToolchain(t)
	setTempGoEnv(t, "GOTOOLCHAIN=auto\n")
	compiled := mustCompiledGoVersion(t)
	newer, ok := firstAvailableNewerToolchain(t, compiled)
	if !ok {
		t.Skipf("no Go toolchain newer than %s is available to test GOTOOLCHAIN=auto fallback", compiled)
	}
	dir := writeLoadTestModule(t, newer)

	oldPath := os.Getenv("PATH")
	oldRoot, hadRoot := os.LookupEnv("GOROOT")
	_, hadTC := os.LookupEnv("GOTOOLCHAIN")

	prog, err := Load([]string{dir})
	require.NoError(t, err)
	require.NotNil(t, prog)
	require.NotEmpty(t, prog.pkgs)
	assertEnvRestored(t, oldPath, hadRoot, oldRoot, hadTC)
}

func TestLoadEmptyGOENVFallsBack(t *testing.T) {
	if compiledGoBinary() == "" {
		t.Skip("compiled GOROOT has no go binary")
	}
	unsetGoToolchain(t)
	setTempGoEnv(t, "")
	compiled := mustCompiledGoVersion(t)
	newer, ok := firstAvailableNewerToolchain(t, compiled)
	if !ok {
		t.Skipf("no Go toolchain newer than %s is available to test GOTOOLCHAIN=auto fallback", compiled)
	}
	dir := writeLoadTestModule(t, newer)

	oldPath := os.Getenv("PATH")
	oldRoot, hadRoot := os.LookupEnv("GOROOT")
	_, hadTC := os.LookupEnv("GOTOOLCHAIN")

	prog, err := Load([]string{dir})
	require.NoError(t, err)
	require.NotNil(t, prog)
	require.NotEmpty(t, prog.pkgs)
	assertEnvRestored(t, oldPath, hadRoot, oldRoot, hadTC)
}

func TestLoadNormalModuleWithSavedGOTOOLCHAINLocal(t *testing.T) {
	if compiledGoBinary() == "" {
		t.Skip("compiled GOROOT has no go binary")
	}
	unsetGoToolchain(t)
	setTempGoEnv(t, "GOTOOLCHAIN=local\n")
	compiled := mustCompiledGoVersion(t)
	dir := writeLoadTestModule(t, compatibleGoModVersion(compiled))

	oldPath := os.Getenv("PATH")
	oldRoot, hadRoot := os.LookupEnv("GOROOT")
	_, hadTC := os.LookupEnv("GOTOOLCHAIN")

	prog, err := Load([]string{dir})
	require.NoError(t, err)
	require.NotNil(t, prog)
	assertEnvRestored(t, oldPath, hadRoot, oldRoot, hadTC)
}

func TestAllowsAutoToolchainRetry(t *testing.T) {
	t.Parallel()
	cases := []struct {
		val  string
		want bool
	}{
		{"auto", true},
		{"  auto\n", true},
		{"go1.26.12+auto", true},
		{"go1.26.12+auto ", true},
		{"local", false},
		{"path", false},
		{"off", false},
		{"go1.26.12", false},
		{"go1.26.12+path", false},
		{"", false},
		{"AUTO", false},
		{"min", false},
	}
	for _, tc := range cases {
		require.Equal(t, tc.want, allowsAutoToolchainRetry(tc.val), "%q", tc.val)
	}
}

func TestShouldRetryToolchain(t *testing.T) {
	t.Parallel()
	mismatch := fmt.Errorf("go: go.mod requires go >= 1.27.0 (running go 1.26.12; GOTOOLCHAIN=local)")
	require.True(t, shouldRetryToolchain(mismatch, nil))
	require.False(t, shouldRetryToolchain(fmt.Errorf("no Go files in /tmp/example"), nil))
	require.False(t, shouldRetryToolchain(nil, nil))

	mismatchPkgs := []*packages.Package{{
		Errors: []packages.Error{{Msg: mismatch.Error()}},
	}}
	require.True(t, shouldRetryToolchain(nil, mismatchPkgs))

	okPkgs := []*packages.Package{{
		TypesInfo: &types.Info{},
		Syntax:    []*ast.File{{}},
	}}
	require.False(t, shouldRetryToolchain(nil, okPkgs))
	require.True(t, shouldRetryToolchain(mismatch, okPkgs))
}

func TestParseGoVersion(t *testing.T) {
	t.Parallel()
	v, ok := parseGoVersion("go1.26.12")
	require.True(t, ok)
	require.Equal(t, goVer{1, 26, 12}, v)
	v, ok = parseGoVersion("go1.27")
	require.True(t, ok)
	require.Equal(t, goVer{1, 27, 0}, v)
	v, ok = parseGoVersion("devel go1.23-abcxyz")
	require.True(t, ok)
	require.Equal(t, goVer{1, 23, 0}, v)
	_, ok = parseGoVersion("not a version")
	require.False(t, ok)
	require.True(t, goVer{1, 26, 12}.less(goVer{1, 27, 0}))
	require.True(t, goVer{1, 27, 0}.less(goVer{1, 27, 5}))
	require.False(t, goVer{1, 27, 5}.less(goVer{1, 27, 5}))
}

func unsetGoToolchain(t *testing.T) {
	t.Helper()
	old, had := os.LookupEnv("GOTOOLCHAIN")
	require.NoError(t, os.Unsetenv("GOTOOLCHAIN"))
	t.Cleanup(func() {
		restoreEnv("GOTOOLCHAIN", old, had)
	})
}

func setTempGoEnv(t *testing.T, contents string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "goenv")
	require.NoError(t, os.WriteFile(path, []byte(contents), 0o644))
	t.Setenv("GOENV", path)
}

func writeLoadTestModule(t *testing.T, goVersion string) string {
	t.Helper()
	dir := t.TempDir()
	gomod := "module example.com/loadtest\n\ngo " + goVersion + "\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "go.mod"), []byte(gomod), 0o644))
	src := `package main

import "net/http"

func main() {
	http.HandleFunc("/ping", func(http.ResponseWriter, *http.Request) {})
}
`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "main.go"), []byte(src), 0o644))
	return dir
}

func assertEnvRestored(t *testing.T, oldPath string, hadRoot bool, oldRoot string, hadTC bool) {
	t.Helper()
	require.Equal(t, oldPath, os.Getenv("PATH"))
	_, stillRoot := os.LookupEnv("GOROOT")
	require.Equal(t, hadRoot, stillRoot)
	if hadRoot {
		require.Equal(t, oldRoot, os.Getenv("GOROOT"))
	}
	_, stillTC := os.LookupEnv("GOTOOLCHAIN")
	require.Equal(t, hadTC, stillTC)
}

type goVer struct {
	major, minor, patch int
}

func (v goVer) String() string {
	return fmt.Sprintf("%d.%d.%d", v.major, v.minor, v.patch)
}

func (v goVer) less(w goVer) bool {
	if v.major != w.major {
		return v.major < w.major
	}
	if v.minor != w.minor {
		return v.minor < w.minor
	}
	return v.patch < w.patch
}

func (v goVer) bumpPatch() goVer {
	return goVer{v.major, v.minor, v.patch + 1}
}

var goVerRe = regexp.MustCompile(`go(\d+)\.(\d+)(?:\.(\d+))?`)

func parseGoVersion(s string) (goVer, bool) {
	m := goVerRe.FindStringSubmatch(s)
	if m == nil {
		return goVer{}, false
	}
	major, err1 := strconv.Atoi(m[1])
	minor, err2 := strconv.Atoi(m[2])
	if err1 != nil || err2 != nil {
		return goVer{}, false
	}
	patch := 0
	if m[3] != "" {
		var err error
		patch, err = strconv.Atoi(m[3])
		if err != nil {
			return goVer{}, false
		}
	}
	return goVer{major, minor, patch}, true
}

func mustCompiledGoVersion(t *testing.T) goVer {
	t.Helper()
	v, ok := parseGoVersion(runtime.Version())
	if !ok {
		t.Fatalf("cannot parse runtime.Version %q", runtime.Version())
	}
	return v
}

func compatibleGoModVersion(compiled goVer) string {
	v22, ok := parseGoVersion("go1.22")
	if ok && !compiled.less(v22) {
		return "1.22"
	}
	return compiled.String()
}

func missingToolchainVersion(compiled goVer) string {
	missing, ok := parseGoVersion("go1.99.0")
	if !ok || !compiled.less(missing) {
		return goVer{compiled.major, compiled.minor + 50, 0}.String()
	}
	return missing.String()
}

func firstAvailableNewerToolchain(t *testing.T, compiled goVer) (string, bool) {
	t.Helper()
	seen := make(map[goVer]bool)
	try := func(list []goVer) (string, bool) {
		for _, cand := range list {
			if !compiled.less(cand) || seen[cand] {
				continue
			}
			seen[cand] = true
			if toolchainRunnable(t, cand) {
				return cand.String(), true
			}
		}
		return "", false
	}
	cached := cachedGoToolchains()
	sort.Slice(cached, func(i, j int) bool { return cached[i].less(cached[j]) })
	if ver, ok := try(cached); ok {
		return ver, true
	}
	return try(newerGoCandidates(compiled))
}

func newerGoCandidates(compiled goVer) []goVer {
	var all []goVer
	for p := compiled.patch + 1; p <= compiled.patch+20; p++ {
		all = append(all, goVer{compiled.major, compiled.minor, p})
	}
	for dm := 1; dm <= 3; dm++ {
		for p := 0; p <= 15; p++ {
			all = append(all, goVer{compiled.major, compiled.minor + dm, p})
		}
	}
	return all
}

var toolchainDirRe = regexp.MustCompile(`toolchain@v0\.0\.1-go(\d+\.\d+(?:\.\d+)?)`)

func cachedGoToolchains() []goVer {
	cache := goModCache()
	if cache == "" {
		return nil
	}
	matches, err := filepath.Glob(filepath.Join(cache, "golang.org", "toolchain@v0.0.1-go*"))
	if err != nil {
		return nil
	}
	var out []goVer
	for _, m := range matches {
		found := toolchainDirRe.FindStringSubmatch(filepath.Base(m))
		if found == nil {
			continue
		}
		v, ok := parseGoVersion("go" + found[1])
		if ok {
			out = append(out, v)
		}
	}
	return out
}

func goModCache() string {
	cmd := exec.Command("go", "env", "GOMODCACHE")
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func toolchainRunnable(t *testing.T, v goVer) bool {
	t.Helper()
	goBin := compiledGoBinary()
	if goBin == "" {
		goBin = "go"
	}
	cmd := exec.Command(goBin, "version")
	cmd.Env = append(os.Environ(), "GOTOOLCHAIN=go"+v.String(), "GOPROXY=off")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return false
	}
	got, ok := parseGoVersion(string(out))
	return ok && got == v
}

func TestIsStdlibPackage(t *testing.T) {
	t.Parallel()
	if !isStdlibPackage(&packages.Package{PkgPath: "net/url"}) {
		t.Fatal("net/url")
	}
	if !isStdlibPackage(&packages.Package{PkgPath: "fmt"}) {
		t.Fatal("fmt")
	}
	if !isStdlibPackage(&packages.Package{PkgPath: "unsafe"}) {
		t.Fatal("unsafe")
	}
	if !isStdlibPackage(&packages.Package{PkgPath: "encoding/json", Module: &packages.Module{Path: "std"}}) {
		t.Fatal("std module")
	}
	if isStdlibPackage(&packages.Package{
		PkgPath: "github.com/gorilla/mux",
		Module:  &packages.Module{Path: "github.com/gorilla/mux"},
	}) {
		t.Fatal("gorilla/mux")
	}
	if isStdlibPackage(&packages.Package{
		PkgPath: "github.com/EndpointElf/EndpointElf/pkg/extract/testdata/stdlib/querywrap/api",
		Module:  &packages.Module{Path: "github.com/EndpointElf/EndpointElf"},
	}) {
		t.Fatal("same-module import")
	}
}

func TestFindQueryCtorDecl_ImportedSameModule(t *testing.T) {
	prog, err := LoadWithOptions([]string{filepath.Join("testdata", "stdlib", "crreview68")}, Options{})
	require.NoError(t, err)
	require.NotEmpty(t, prog.pkgs)
	for _, pkg := range prog.pkgs {
		require.True(t, prog.inRoots(pkg), "root package %s must stay in p.pkgs", pkg.PkgPath)
	}

	var fn *types.Func
	for _, pkg := range prog.pkgs {
		if pkg.TypesInfo == nil {
			continue
		}
		for id, obj := range pkg.TypesInfo.Uses {
			if id == nil || id.Name != "NewFixedQueryParams" {
				continue
			}
			if f, ok := obj.(*types.Func); ok {
				fn = f
				break
			}
		}
	}
	require.NotNil(t, fn, "caller TypesInfo must see NewFixedQueryParams")

	rootPkg, rootDecl := prog.findFuncDecl(fn)
	require.Nil(t, rootPkg, "findFuncDecl must not see imported packages")
	require.Nil(t, rootDecl)

	apiPath := "github.com/EndpointElf/EndpointElf/pkg/extract/testdata/stdlib/querywrap/api"
	gotPkg, decl := prog.findQueryCtorDecl(fn)
	require.NotNil(t, decl)
	require.NotNil(t, decl.Body)
	require.NotNil(t, gotPkg)
	require.Equal(t, apiPath, gotPkg.PkgPath)
	require.False(t, prog.inRoots(gotPkg), "imported api package must not be treated as a scan root")
	for _, pkg := range prog.pkgs {
		require.NotEqual(t, gotPkg, pkg, "imported api package must not join p.pkgs")
	}
	cachedPkg, cachedDecl := prog.findQueryCtorDecl(fn)
	require.Equal(t, gotPkg, cachedPkg, "constructor decl lookup must be cached")
	require.Equal(t, decl, cachedDecl)
	require.Equal(t, gotPkg, prog.ctorDeclPkgs[apiPath], "on-demand load must be cached on Program")
}

func TestCtorDeclLoad_SkipsThirdPartyAndCachesFailure(t *testing.T) {
	prog, err := LoadWithOptions([]string{filepath.Join("testdata", "stdlib", "crreview68")}, Options{})
	require.NoError(t, err)

	third := "github.com/moov-io/base/http"
	require.False(t, prog.sameModuleAsRoots(third))
	require.Nil(t, prog.ensureCtorDeclPkg(third))
	require.True(t, prog.ctorLoadFailed[third], "third-party skip must be cached")
	require.Nil(t, prog.ensureCtorDeclPkg(third))

	apiPath := "github.com/EndpointElf/EndpointElf/pkg/extract/testdata/stdlib/querywrap/api"
	require.True(t, prog.sameModuleAsRoots(apiPath))
}
