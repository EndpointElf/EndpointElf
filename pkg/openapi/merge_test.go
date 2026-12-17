package openapi

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMerge_Info(t *testing.T) {
	merged, err := MergeFilepaths(
		filepath.Join("testdata", "merge", "info-base.yml"),
		filepath.Join("testdata", "merge", "info-second.yml"),
	)
	require.NoError(t, err)

	expected, err := OpenDocument(filepath.Join("testdata", "merge", "info-expected.yml"))
	require.NoError(t, err)

	require.Equal(t, expected.OpenAPI, merged.OpenAPI)
	require.Equal(t, *expected.Info, *merged.Info)
	require.Equal(t, expected.Tags, merged.Tags)
	require.Equal(t, expected.Servers, merged.Servers)
	require.Equal(t, expected.Security, merged.Security)
}
