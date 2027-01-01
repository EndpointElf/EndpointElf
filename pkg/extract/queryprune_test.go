package extract_test

import (
	"net/http"
	"testing"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/stretchr/testify/require"
)

func TestExtract_QueryHelperCacheNotPruned(t *testing.T) {
	spec := mustExtract(t, "stdlib/queryprune", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /both")
	require.Contains(t, got, "GET /only-second")
	require.True(t, hasParam(got["GET /both"], extract.InQuery, "shared"))
	require.True(t, hasParam(got["GET /only-second"], extract.InQuery, "shared"))
	require.True(t, hasStatus(got["GET /both"], http.StatusNoContent))
	require.True(t, hasStatus(got["GET /only-second"], http.StatusNoContent))
}
