package extract_test

import (
	"net/http"
	"testing"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/stretchr/testify/require"
)

func TestExtract_StdlibIssue156MapProperties(t *testing.T) {
	spec := mustExtract(t, "stdlib/issue156", extract.Options{Engine: "stdlib"})
	routes := indexRoutes(spec)
	body := func(path string) *extract.Body {
		r := responseByStatus(routes["GET "+path], http.StatusOK)
		require.NotNil(t, r)
		require.NotNil(t, r.Body)
		require.NotNil(t, r.Body.Schema)
		return r.Body
	}

	book := body("/book")
	requireUnconstrainedMapSchema(t, book.Schema)
	require.Equal(t, map[string]any{
		"book":  map[string]any{"title": "Example"},
		"count": 3,
	}, book.Example)
	require.Len(t, book.Schema.Properties, 2)
	require.Equal(t, "book", book.Schema.Properties[0].Name)
	require.Equal(t, "Book", book.Schema.Properties[0].Schema.Ref)
	require.Equal(t, "count", book.Schema.Properties[1].Name)
	require.Equal(t, "integer", book.Schema.Properties[1].Schema.Type)

	mixed := body("/mixed")
	requireUnconstrainedMapSchema(t, mixed.Schema)
	require.Len(t, mixed.Schema.Properties, 3)
	require.Equal(t, "ok", mixed.Schema.Properties[0].Name)
	require.Equal(t, "boolean", mixed.Schema.Properties[0].Schema.Type)
	require.Equal(t, "data", mixed.Schema.Properties[1].Name)
	require.True(t, mixed.Schema.Properties[1].Schema.Nullable)
	require.Equal(t, "method", mixed.Schema.Properties[2].Name)
	require.Equal(t, "string", mixed.Schema.Properties[2].Schema.Type)

	buffer := body("/buffer")
	require.Len(t, buffer.Schema.Properties, 1)
	require.Equal(t, "message", buffer.Schema.Properties[0].Name)
	require.Equal(t, "string", buffer.Schema.Additional.Type)
	assertOpenAPIValid(t, spec)
}
