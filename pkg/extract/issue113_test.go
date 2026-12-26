package extract_test

import (
	"net/http"
	"testing"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/stretchr/testify/require"
)

func TestExtract_StdlibIssue113JSONOmit(t *testing.T) {
	spec := mustExtract(t, "stdlib/issue113", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)

	example := func(path string) any {
		t.Helper()
		resp := responseByStatus(got["GET "+path], http.StatusOK)
		require.NotNil(t, resp, path)
		require.NotNil(t, resp.Body, path)
		return resp.Body.Example
	}

	require.Equal(t, map[string]any{"i": 0, "n": 1}, example("/omit-iface-zero"))
	require.Equal(t, map[string]any{"n": 1}, example("/omit-iface-nil"))
	require.Equal(t, map[string]any{"p": map[string]any{}, "n": 1}, example("/omit-ptr-empty"))
	require.Equal(t, map[string]any{"n": 1}, example("/omit-ptr-nil"))
	require.Equal(t, map[string]any{"n": 1}, example("/omit-scalar-zero"))

	require.Equal(t, map[string]any{"n": 1}, example("/omit-both-empty-slice"))
	require.Equal(t, map[string]any{"n": 1}, example("/omit-both-empty-map"))

	require.Equal(t, map[string]any{"c": map[string]any{"xs": []any{}}, "n": 1}, example("/omit-struct-empty-slice"))
	require.Equal(t, map[string]any{"n": 1}, example("/omit-struct-nil-slice"))
	require.Equal(t, map[string]any{"c": map[string]any{"m": map[string]any{}}, "n": 1}, example("/omit-struct-empty-map"))
	require.Equal(t, map[string]any{"n": 1}, example("/omit-struct-nil-map"))
	require.Equal(t, map[string]any{"c": map[string]any{"inner": map[string]any{"xs": []any{}}}, "n": 1}, example("/omit-nested-empty-slice"))
	require.Equal(t, map[string]any{"n": 1}, example("/omit-nested-nil-slice"))
	require.Equal(t, map[string]any{"n": 1}, example("/omit-struct-nil-ptr"))
	require.Equal(t, map[string]any{"c": map[string]any{"p": map[string]any{}}, "n": 1}, example("/omit-struct-non-nil-ptr"))
	require.Equal(t, map[string]any{"c": map[string]any{"i": 0}, "n": 1}, example("/omit-struct-iface-zero"))
	require.Equal(t, map[string]any{"n": 1}, example("/omit-struct-iface-nil"))
	require.Equal(t, map[string]any{"n": 1}, example("/omit-struct-zero-array"))
	require.Equal(t, map[string]any{"c": map[string]any{"a": []any{1}}, "n": 1}, example("/omit-struct-nonzero-array"))
	require.Equal(t, map[string]any{"n": 1}, example("/omit-struct-zero-time"))

	assertOpenAPIValid(t, spec)
}
