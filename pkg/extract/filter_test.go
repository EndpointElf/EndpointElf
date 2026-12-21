package extract

import (
	"go/ast"
	"go/token"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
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
