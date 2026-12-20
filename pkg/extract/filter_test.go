package extract

import (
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
