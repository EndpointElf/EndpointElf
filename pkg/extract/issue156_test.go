package extract_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"testing"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/getkin/kin-openapi/openapi3"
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

func TestExtract_StdlibIssue156WireValues(t *testing.T) {
	spec := mustExtract(t, "stdlib/issue156", extract.Options{Engine: "stdlib"})
	doc, err := openapi3.NewLoader().LoadFromData([]byte(marshalSpecYAML(t, spec)))
	require.NoError(t, err)
	raw, err := json.Marshal(url.URL{Scheme: "https", Host: "example.org"})
	require.NoError(t, err)
	var link map[string]any
	require.NoError(t, json.Unmarshal(raw, &link))
	for _, tc := range []struct {
		path  string
		value map[string]any
	}{
		{"/shadow", map[string]any{"count": 3}},
		{"/write", map[string]any{"count": "new"}},
		{"/escape", map[string]any{"count": "new"}},
		{"/branch", map[string]any{"count": "new"}},
		{"/number", map[string]any{"n": 3}},
		{"/url", map[string]any{"url": link}},
		{"/alternatives", map[string]any{"count": "x", "ok": true}},
		{"/alternatives", map[string]any{"count": 3, "ok": false}},
		{"/ambiguous", map[string]any{"data": map[string]any{}}},
		{"/nested", map[string]any{"data": map[string]any{"Tags": nil}}},
		{"/quoted", map[string]any{"data": map[string]any{"count": "0"}}},
		{"/bytes", map[string]any{"data": []any{0, 0}}},
		{"/loop", map[string]any{"count": "new"}},
		{"/closure", map[string]any{"count": "new"}},
		{"/collision", map[string]any{"count": "new"}},
		{"/nil", map[string]any{"tags": nil, "err": nil, "book": nil}},
		{"/custom", map[string]any{"count": "wire"}},
		{"/wire", map[string]any{"label": "label", "time": "2026-01-01T00:00:00Z"}},
	} {
		t.Run(tc.path, func(t *testing.T) {
			resp := doc.Paths.Find(tc.path).Get.Responses.Status(http.StatusOK)
			schema := resp.Value.Content.Get("application/json").Schema.Value
			require.NoError(t, schema.VisitJSON(tc.value))
			if tc.path == "/alternatives" {
				require.Error(t, schema.VisitJSON(map[string]any{"count": 3, "ok": "no"}))
			}
			if tc.path == "/shadow" {
				require.Error(t, schema.VisitJSON(map[string]any{"count": "inner"}))
			}
			if tc.path == "/wire" {
				require.Equal(t, "date-time", schema.Properties["time"].Value.Format)
			}
		})
	}
}
