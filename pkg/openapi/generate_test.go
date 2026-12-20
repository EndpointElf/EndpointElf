package openapi_test

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/EndpointElf/EndpointElf/pkg/openapi"
	"github.com/getkin/kin-openapi/openapi3"
	"github.com/stretchr/testify/require"
)

func TestFromSpec_StdlibBasic(t *testing.T) {
	spec, err := extract.Extract([]string{filepath.Join("..", "extract", "testdata", "stdlib", "basic")}, extract.Options{Engine: "stdlib"})
	require.NoError(t, err)

	doc := openapi.FromSpec(spec)
	require.Equal(t, "3.0.3", doc.OpenAPI)
	require.NotNil(t, doc.Paths.Find("/home"))
	require.NotNil(t, doc.Paths.Find("/home").Get)
	require.NotNil(t, doc.Paths.Find("/contact"))
	require.NotNil(t, doc.Paths.Find("/contact").Post)
	require.NotNil(t, doc.Paths.Find("/users/{id}"))
	require.NotNil(t, doc.Paths.Find("/users/{id}").Get)
	require.NotNil(t, doc.Paths.Find("/users/{id}").Delete)

	getUser := doc.Paths.Find("/users/{id}").Get
	require.NotEmpty(t, getUser.Parameters)
	require.NotNil(t, getUser.Responses.Value("200"))
	require.NotNil(t, getUser.Responses.Value("400"))

	contact := doc.Paths.Find("/contact").Post
	require.NotNil(t, contact.RequestBody)
	require.Contains(t, contact.RequestBody.Value.Content, "application/json")
	require.Equal(t, "#/components/schemas/ContactRequest", contact.RequestBody.Value.Content["application/json"].Schema.Ref)
	require.NotNil(t, doc.Components.Schemas["ContactRequest"])
	require.NotNil(t, doc.Components.Schemas["ContactResponse"])
	require.Nil(t, contact.Responses.Value("default"))
}

func TestFromSpec_GorillaMultifile(t *testing.T) {
	spec, err := extract.Extract([]string{filepath.Join("..", "extract", "testdata", "gorilla", "multifile")}, extract.Options{})
	require.NoError(t, err)
	doc := openapi.FromSpec(spec)

	require.NotNil(t, doc.Paths.Find("/posts").Get)
	require.NotNil(t, doc.Paths.Find("/signup").Post)
	require.NotNil(t, doc.Components.Schemas["SignupParams"])
	require.NotNil(t, doc.Components.Schemas["SignupResponse"])

	signup := doc.Paths.Find("/signup").Post
	require.NotNil(t, signup.RequestBody)
	require.NotNil(t, signup.Responses.Value("200"))
	require.NotNil(t, signup.Responses.Value("400"))
}

func TestFromSpec_BodyExamples(t *testing.T) {
	spec, err := extract.Extract([]string{filepath.Join("..", "extract", "testdata", "stdlib", "bodies")}, extract.Options{Engine: "stdlib"})
	require.NoError(t, err)
	doc := openapi.FromSpec(spec)

	jsonGet := doc.Paths.Find("/books/{id}").Get
	require.NotNil(t, jsonGet)
	ok := jsonGet.Responses.Value("200")
	require.NotNil(t, ok.Value.Content["application/json"])
	require.Equal(t, "#/components/schemas/Book", ok.Value.Content["application/json"].Schema.Ref)
	require.Equal(t, map[string]any{"isbn": "978-0", "title": "Go", "pages": 200}, ok.Value.Content["application/json"].Example)

	xmlGet := doc.Paths.Find("/books/{id}.xml").Get
	require.NotNil(t, xmlGet)
	xmlOK := xmlGet.Responses.Value("200")
	require.Contains(t, xmlOK.Value.Content, "application/xml")
	require.Equal(t, "#/components/schemas/Book", xmlOK.Value.Content["application/xml"].Schema.Ref)
	require.Equal(t, map[string]any{"isbn": "978-0", "title": "Go"}, xmlOK.Value.Content["application/xml"].Example)

	raw, err := openapi.MarshalYAML(doc)
	require.NoError(t, err)
	text := string(raw)
	require.Contains(t, text, "application/json:")
	require.Contains(t, text, "application/xml:")
	require.Contains(t, text, "example:")
	require.Contains(t, text, "isbn:")
}

func TestWriteAndMergePreserve(t *testing.T) {
	spec, err := extract.Extract([]string{filepath.Join("..", "extract", "testdata", "gorilla", "basic")}, extract.Options{Engine: "gorilla"})
	require.NoError(t, err)
	generated := openapi.FromSpec(spec)

	dir := t.TempDir()
	out := filepath.Join(dir, "api.yaml")
	require.NoError(t, openapi.WriteDocument(generated, out))

	raw, err := os.ReadFile(out)
	require.NoError(t, err)
	text := string(raw)
	require.Contains(t, text, "openapi: 3.0.3")
	require.Contains(t, text, "/ping:")
	require.Contains(t, text, "get:")
	require.Contains(t, text, `"200"`)
	require.NotContains(t, text, "type:\n      - string") // type should be a scalar

	base := generated
	base.Info.Title = "Ping API"
	base.Info.Description = "Hand-written description"
	base.Paths.Find("/ping").Get.Summary = "Health check"
	base.Paths.Find("/ping").Get.Tags = []string{"ops"}
	basePath := filepath.Join(dir, "base.yaml")
	require.NoError(t, openapi.WriteDocument(base, basePath))

	// Re-generate and merge.
	again := openapi.FromSpec(spec)
	again.Info.Title = "EndpointElf"
	again.Info.Description = ""
	again.Paths.Find("/ping").Get.Summary = ""
	merged := openapi.MergePreserving(mustOpen(t, basePath), again)
	require.Equal(t, "Ping API", merged.Info.Title)
	require.Equal(t, "Hand-written description", merged.Info.Description)
	require.Equal(t, "Health check", merged.Paths.Find("/ping").Get.Summary)
	require.Equal(t, []string{"ops"}, merged.Paths.Find("/ping").Get.Tags)
}

func TestMarshalYAML_StableOrder(t *testing.T) {
	spec, err := extract.Extract([]string{filepath.Join("..", "extract", "testdata", "stdlib", "basic")}, extract.Options{Engine: "stdlib"})
	require.NoError(t, err)
	doc := openapi.FromSpec(spec)

	a, err := openapi.MarshalYAML(doc)
	require.NoError(t, err)
	b, err := openapi.MarshalYAML(doc)
	require.NoError(t, err)
	require.Equal(t, string(a), string(b))
}

func TestFromSpec_WarnsOnUnsupportedMethod(t *testing.T) {
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelWarn})))
	t.Cleanup(func() { slog.SetDefault(prev) })

	spec := &extract.Spec{
		Title: "any",
		Routes: []extract.Route{
			{Method: http.MethodConnect, Path: "/any", Responses: []extract.Response{{Status: http.StatusOK}}},
			{Method: http.MethodGet, Path: "/any", Responses: []extract.Response{{Status: http.StatusOK}}},
		},
	}
	doc := openapi.FromSpec(spec)
	item := doc.Paths.Find("/any")
	require.NotNil(t, item)
	require.NotNil(t, item.Get)
	require.Nil(t, item.Connect)

	require.Contains(t, buf.String(), "CONNECT")
	require.Contains(t, buf.String(), "OpenAPI 3.0")

	raw, err := openapi.MarshalYAML(doc)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "connect:")
}

func TestFromSpec_GinAnyOmitsCONNECT(t *testing.T) {
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelWarn})))
	t.Cleanup(func() { slog.SetDefault(prev) })

	spec, err := extract.Extract([]string{filepath.Join("..", "extract", "testdata", "gin", "basic")}, extract.Options{Engine: "gin"})
	require.NoError(t, err)
	var hasCONNECT bool
	for _, r := range spec.Routes {
		if r.Method == http.MethodConnect && r.Path == "/any" {
			hasCONNECT = true
			break
		}
	}
	require.True(t, hasCONNECT, "extractor still records gin.Any CONNECT")

	doc := openapi.FromSpec(spec)
	raw, err := openapi.MarshalYAML(doc)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "connect:")
	require.Contains(t, buf.String(), "CONNECT")
	if item := doc.Paths.Find("/any"); item != nil {
		require.Nil(t, item.Connect)
		require.NotNil(t, item.Get)
	}
}

func TestFromSpec_MergesEquivalentPathTemplates(t *testing.T) {
	stringParam := func(name string) extract.Param {
		return extract.Param{
			Name:     name,
			In:       extract.InPath,
			Required: true,
			Schema:   &extract.Schema{Type: "string"},
		}
	}
	ok := []extract.Response{{Status: http.StatusOK, Description: "OK"}}

	// moov-io/ach-style: POST uses {fileID} while GET/DELETE use {id}.
	// Multi-segment routes similarly disagree on placeholder names.
	routes := []extract.Route{
		{Method: http.MethodPost, Path: "/files/{fileID}", Params: []extract.Param{stringParam("fileID")}, Responses: ok},
		{Method: http.MethodGet, Path: "/files/{id}", Params: []extract.Param{stringParam("id")}, Responses: ok},
		{Method: http.MethodDelete, Path: "/files/{id}", Params: []extract.Param{stringParam("id")}, Responses: ok},
		{Method: http.MethodGet, Path: "/files/{fileID}/batches/{batchID}", Params: []extract.Param{stringParam("fileID"), stringParam("batchID")}, Responses: ok},
		{Method: http.MethodPost, Path: "/files/{id}/batches/{bID}", Params: []extract.Param{stringParam("id"), stringParam("bID")}, Responses: ok},
	}

	reversed := append([]extract.Route(nil), routes...)
	for i, j := 0, len(reversed)-1; i < j; i, j = i+1, j-1 {
		reversed[i], reversed[j] = reversed[j], reversed[i]
	}

	assertMerged := func(t *testing.T, specRoutes []extract.Route) {
		t.Helper()
		doc := openapi.FromSpec(&extract.Spec{Title: "ach", Version: "1.0.0", Routes: specRoutes})
		keys := doc.Paths.Map()

		require.Contains(t, keys, "/files/{fileID}")
		require.NotContains(t, keys, "/files/{id}")
		require.Contains(t, keys, "/files/{fileID}/batches/{batchID}")
		require.NotContains(t, keys, "/files/{id}/batches/{bID}")

		files := keys["/files/{fileID}"]
		require.NotNil(t, files)
		require.NotNil(t, files.Post)
		require.NotNil(t, files.Get)
		require.NotNil(t, files.Delete)
		require.Equal(t, []string{"fileID"}, pathParamNames(t, files.Post))
		require.Equal(t, []string{"fileID"}, pathParamNames(t, files.Get))
		require.Equal(t, []string{"fileID"}, pathParamNames(t, files.Delete))

		batches := keys["/files/{fileID}/batches/{batchID}"]
		require.NotNil(t, batches)
		require.NotNil(t, batches.Get)
		require.NotNil(t, batches.Post)
		require.Equal(t, []string{"fileID", "batchID"}, pathParamNames(t, batches.Get))
		require.Equal(t, []string{"fileID", "batchID"}, pathParamNames(t, batches.Post))

		require.NoError(t, doc.Validate(context.Background()))
	}

	t.Run("source order", func(t *testing.T) { assertMerged(t, routes) })
	t.Run("reversed order", func(t *testing.T) { assertMerged(t, reversed) })
}

func pathParamNames(t *testing.T, op *openapi3.Operation) []string {
	t.Helper()
	require.NotNil(t, op)
	var names []string
	for _, p := range op.Parameters {
		require.NotNil(t, p)
		require.NotNil(t, p.Value)
		if p.Value.In == openapi3.ParameterInPath {
			names = append(names, p.Value.Name)
		}
	}
	return names
}

func mustOpen(t *testing.T, path string) *openapi3.T {
	t.Helper()
	doc, err := openapi.OpenDocument(path)
	require.NoError(t, err)
	return doc
}
