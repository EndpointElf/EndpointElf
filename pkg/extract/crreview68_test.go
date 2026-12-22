package extract_test

import (
	"testing"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/stretchr/testify/require"
)

func TestExtract_StdlibCRReview68(t *testing.T) {
	spec := mustExtract(t, "stdlib/crreview68", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /f1")
	f1 := got["GET /f1"]
	require.True(t, hasParam(f1, extract.InQuery, "primary"))
	require.True(t, hasParam(f1, extract.InQuery, "fallback"))

	require.Contains(t, got, "GET /f2")
	f2 := got["GET /f2"]
	require.True(t, hasParam(f2, extract.InQuery, "search"))

	require.Contains(t, got, "GET /f3")
	f3 := got["GET /f3"]
	require.True(t, hasParam(f3, extract.InQuery, "restored3"))
	require.False(t, hasParam(f3, extract.InQuery, "fixed3"))
	require.False(t, hasParam(f3, extract.InQuery, "multi3"))

	require.Contains(t, got, "GET /f4")
	f4 := got["GET /f4"]
	require.True(t, hasParam(f4, extract.InQuery, "aS"))
	require.True(t, hasParam(f4, extract.InQuery, "b"))
	require.True(t, hasParam(f4, extract.InQuery, "a"))
	require.True(t, hasParam(f4, extract.InQuery, "Sb"))

	require.Contains(t, got, "GET /f5")
	f5 := got["GET /f5"]
	require.False(t, hasParam(f5, extract.InQuery, "ghost5"))

	require.Contains(t, got, "GET /f6")
	f6 := got["GET /f6"]
	require.False(t, hasParam(f6, extract.InQuery, "ghost6"))

	require.Contains(t, got, "GET /f7")
	f7 := got["GET /f7"]
	require.True(t, hasParam(f7, extract.InQuery, "aliasIndex"))

	require.Contains(t, got, "GET /f8")
	f8 := got["GET /f8"]
	require.False(t, hasParam(f8, extract.InQuery, "old"))

	require.Contains(t, got, "GET /f9")
	f9 := got["GET /f9"]
	require.True(t, hasParam(f9, extract.InQuery, "search"))

	require.Contains(t, got, "GET /imported")
	imported := got["GET /imported"]
	require.False(t, hasParam(imported, extract.InQuery, "importedGhost"))
	require.True(t, hasParam(imported, extract.InQuery, "importedReal"))
}
