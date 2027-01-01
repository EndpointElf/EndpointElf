package extract_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/EndpointElf/EndpointElf/pkg/openapi"
	"github.com/getkin/kin-openapi/openapi3"
	"github.com/stretchr/testify/require"
)

func TestExtract_StdlibSchemaExampleMatch(t *testing.T) {
	spec := mustExtract(t, "stdlib/schemaxample", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)

	search := got["GET /search"]
	searchOK := responseByStatus(search, http.StatusOK)
	require.NotNil(t, searchOK)
	require.NotNil(t, searchOK.Body)
	require.Equal(t, "SearchResult", searchOK.Body.Schema.Ref)
	require.False(t, isStringExample(searchOK.Body.Example), "newline string must not attach to $ref object")

	export := got["GET /export/{fileType}"]
	exportOK := responseByStatus(export, http.StatusOK)
	require.NotNil(t, exportOK)
	require.NotNil(t, exportOK.Body)
	require.Equal(t, "SearchResult", exportOK.Body.Schema.Ref)
	require.False(t, isStringExample(exportOK.Body.Example), "newline byte-slice must not attach to $ref object")

	validate := got["POST /overrides/validate-field"]
	bad := responseByStatus(validate, http.StatusBadRequest)
	require.NotNil(t, bad)
	require.NotNil(t, bad.Body)
	errPlain := bodyForContentType(bad.Body, "text/plain")
	js := bodyForContentType(bad.Body, "application/json")
	require.NotNil(t, errPlain, "http.Error keeps a text/plain string body")
	require.Equal(t, "string", schemaType(errPlain))
	require.NotNil(t, js, "JSON 400 keeps ValidationResponse")
	require.Equal(t, "ValidationResponse", schemaRef(js))
	require.False(t, isStringExample(js.Example), "http.Error string must not attach to object $ref")
	require.Equal(t, map[string]any{"valid": false, "field": "name"}, js.Example)

	raw := got["GET /raw-json"]
	rawOK := responseByStatus(raw, http.StatusOK)
	require.NotNil(t, rawOK)
	require.NotNil(t, rawOK.Body)
	require.Equal(t, "object", rawOK.Body.Schema.Type)
	require.False(t, isStringExample(rawOK.Body.Example), "JSON-looking write must not keep raw string example on object schema")

	plain := got["GET /plain"]
	plainOK := responseByStatus(plain, http.StatusOK)
	require.NotNil(t, plainOK)
	require.NotNil(t, plainOK.Body)
	require.Equal(t, "string", plainOK.Body.Schema.Type)
	require.Equal(t, "pong", plainOK.Body.Example)

	book := got["GET /book"]
	bookOK := responseByStatus(book, http.StatusOK)
	require.NotNil(t, bookOK)
	require.NotNil(t, bookOK.Body)
	require.Equal(t, "SearchResult", bookOK.Body.Schema.Ref)
	require.Equal(t, map[string]any{"query": "go", "hits": 2}, bookOK.Body.Example)

	ws := responseByStatus(got["GET /writestring"], http.StatusOK)
	require.NotNil(t, ws)
	require.NotNil(t, ws.Body)
	require.Equal(t, "string", ws.Body.Schema.Type)
	require.Equal(t, "hello", ws.Body.Example)

	fp := responseByStatus(got["GET /fprint"], http.StatusOK)
	require.NotNil(t, fp)
	require.NotNil(t, fp.Body)
	require.Equal(t, "string", fp.Body.Schema.Type)
	require.Equal(t, "ok", fp.Body.Example)

	assertOpenAPIValid(t, spec)
}

func TestExtract_GinSchemaExampleMatch(t *testing.T) {
	spec := mustExtract(t, "gin/schemaxample", extract.Options{Engine: "gin"})
	got := indexRoutes(spec)

	validate := got["POST /overrides/validate-field"]
	bad := responseByStatus(validate, http.StatusBadRequest)
	require.NotNil(t, bad)
	require.NotNil(t, bad.Body)
	js := bodyForContentType(bad.Body, "application/json")
	require.NotNil(t, js, "JSON 400 keeps the object schema")
	require.False(t, isStringExample(js.Example), "gin String example must not attach to JSON object schema")

	plain := responseByStatus(got["GET /plain"], http.StatusOK)
	require.NotNil(t, plain)
	require.NotNil(t, plain.Body)
	require.Equal(t, "string", plain.Body.Schema.Type)
	require.Equal(t, "pong", plain.Body.Example)

	book := responseByStatus(got["GET /book"], http.StatusOK)
	require.NotNil(t, book)
	require.NotNil(t, book.Body)
	require.Equal(t, "ErrorBody", book.Body.Schema.Ref)
	require.Equal(t, map[string]any{"error": "none"}, book.Body.Example)

	assertOpenAPIValid(t, spec)
}

func isStringExample(ex any) bool {
	_, ok := ex.(string)
	return ok
}

func marshalSpecYAML(t *testing.T, spec *extract.Spec) string {
	t.Helper()
	doc := openapi.FromSpec(spec)
	require.NotNil(t, doc)
	raw, err := openapi.MarshalYAML(doc)
	require.NoError(t, err)
	return string(raw)
}

func assertOpenAPIValid(t *testing.T, spec *extract.Spec) {
	t.Helper()
	raw := marshalSpecYAML(t, spec)
	loaded, err := openapi3.NewLoader().LoadFromData([]byte(raw))
	require.NoError(t, err)
	require.NoError(t, loaded.Validate(context.Background()))
}
