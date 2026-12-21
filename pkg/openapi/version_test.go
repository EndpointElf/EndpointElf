package openapi

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNormalizeOpenAPIVersion(t *testing.T) {
	t.Parallel()
	cases := []struct {
		in, want string
	}{
		{"", Version303},
		{"  ", Version303},
		{"3.0", Version303},
		{"  3.0  ", Version303},
		{"3.0.3", Version303},
		{"3.1", Version311},
		{" 3.1.1 ", Version311},
		{"3.1.1", Version311},
	}
	for _, tc := range cases {
		t.Run(tc.in, func(t *testing.T) {
			t.Parallel()
			got, err := NormalizeOpenAPIVersion(tc.in)
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}
}

func TestNormalizeOpenAPIVersion_Unsupported(t *testing.T) {
	t.Parallel()
	for _, in := range []string{"2.0", "3.2.0", "3.1.0", "foo", "3", "3.0.0", "v3.1.1"} {
		t.Run(in, func(t *testing.T) {
			t.Parallel()
			_, err := NormalizeOpenAPIVersion(in)
			require.Error(t, err)
			require.Contains(t, err.Error(), "unsupported OpenAPI version")
			require.Contains(t, err.Error(), Version303)
			require.Contains(t, err.Error(), Version311)
		})
	}
}

func TestParseOpenAPIVersion(t *testing.T) {
	t.Parallel()
	v, specified, err := ParseOpenAPIVersion("")
	require.NoError(t, err)
	require.False(t, specified)
	require.Equal(t, Version303, v)

	v, specified, err = ParseOpenAPIVersion("  ")
	require.NoError(t, err)
	require.False(t, specified)
	require.Equal(t, Version303, v)

	v, specified, err = ParseOpenAPIVersion("3.1")
	require.NoError(t, err)
	require.True(t, specified)
	require.Equal(t, Version311, v)

	_, specified, err = ParseOpenAPIVersion("2.0")
	require.Error(t, err)
	require.False(t, specified)
}

func TestIsOpenAPI31x(t *testing.T) {
	t.Parallel()
	require.True(t, isOpenAPI31x("3.1"))
	require.True(t, isOpenAPI31x("3.1.0"))
	require.True(t, isOpenAPI31x("3.1.1"))
	require.True(t, isOpenAPI31x(" 3.1.2 "))
	require.False(t, isOpenAPI31x("3.0.3"))
	require.False(t, isOpenAPI31x("3.10.0"))
	require.False(t, isOpenAPI31x(""))
}

func TestResolveOpenAPIVersion(t *testing.T) {
	t.Parallel()
	require.Equal(t, Version303, resolveOpenAPIVersion(Version303, false, ""))
	require.Equal(t, Version303, resolveOpenAPIVersion(Version303, false, "3.0.3"))
	require.Equal(t, Version311, resolveOpenAPIVersion(Version303, false, "3.1.0"))
	require.Equal(t, Version311, resolveOpenAPIVersion(Version303, false, "3.1.1"))
	require.Equal(t, Version303, resolveOpenAPIVersion(Version303, true, "3.1.1"))
	require.Equal(t, Version311, resolveOpenAPIVersion(Version311, true, "3.0.3"))
}
