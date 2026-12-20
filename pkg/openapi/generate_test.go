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

func TestFromSpecWithOptions_CapsAtFive(t *testing.T) {
	spec := manyRouteSpec(t, 12)
	res := openapi.FromSpecWithOptions(spec, 5)
	require.True(t, res.Truncated)
	require.Equal(t, 12, res.TotalOperations)
	require.Equal(t, 5, res.EmittedOperations)
	require.Equal(t, 5, countOperations(res.Document))

	require.NotNil(t, res.Document.Paths.Find("/a"))
	require.NotNil(t, res.Document.Paths.Find("/b"))
	require.NotNil(t, res.Document.Paths.Find("/c"))
	require.NotNil(t, res.Document.Paths.Find("/d"))
	require.NotNil(t, res.Document.Paths.Find("/e"))
	require.Nil(t, res.Document.Paths.Find("/f"))
	require.Nil(t, res.Document.Paths.Find("/l"))
}

func TestFromSpecWithOptions_DeterministicFirstFive(t *testing.T) {
	// Unsorted input: selection must follow path ascending then method order.
	spec := &extract.Spec{
		Title: "cap",
		Routes: []extract.Route{
			okRoute(http.MethodDelete, "/z"),
			okRoute(http.MethodPost, "/a"),
			okRoute(http.MethodGet, "/m"),
			okRoute(http.MethodGet, "/a"),
			okRoute(http.MethodPut, "/a"),
			okRoute(http.MethodPatch, "/b"),
			okRoute(http.MethodGet, "/b"),
			okRoute(http.MethodHead, "/a"),
		},
	}
	res := openapi.FromSpecWithOptions(spec, 5)
	require.True(t, res.Truncated)
	require.Equal(t, 8, res.TotalOperations)
	require.Equal(t, 5, res.EmittedOperations)

	// Sorted: GET /a, HEAD /a, POST /a, PUT /a, GET /b, PATCH /b, GET /m, DELETE /z
	a := res.Document.Paths.Find("/a")
	require.NotNil(t, a)
	require.NotNil(t, a.Get)
	require.NotNil(t, a.Head)
	require.NotNil(t, a.Post)
	require.NotNil(t, a.Put)
	b := res.Document.Paths.Find("/b")
	require.NotNil(t, b)
	require.NotNil(t, b.Get)
	require.Nil(t, b.Patch)
	require.Nil(t, res.Document.Paths.Find("/m"))
	require.Nil(t, res.Document.Paths.Find("/z"))
}

func TestFromSpecWithOptions_CanonicalPathDedupBeforeCount(t *testing.T) {
	stringParam := func(name string) extract.Param {
		return extract.Param{
			Name:     name,
			In:       extract.InPath,
			Required: true,
			Schema:   &extract.Schema{Type: "string"},
		}
	}
	ok := []extract.Response{{Status: http.StatusOK, Description: "OK"}}
	spec := &extract.Spec{
		Title: "dedup",
		Routes: []extract.Route{
			{Method: http.MethodGet, Path: "/files/{fileID}", Params: []extract.Param{stringParam("fileID")}, Responses: ok},
			{Method: http.MethodGet, Path: "/files/{id}", Params: []extract.Param{stringParam("id")}, Responses: ok},
			{Method: http.MethodPost, Path: "/files/{id}", Params: []extract.Param{stringParam("id")}, Responses: ok},
			{Method: http.MethodGet, Path: "/a", Responses: ok},
			{Method: http.MethodGet, Path: "/b", Responses: ok},
			{Method: http.MethodGet, Path: "/c", Responses: ok},
			{Method: http.MethodGet, Path: "/d", Responses: ok},
		},
	}

	unlimited := openapi.FromSpecWithOptions(spec, 0)
	require.False(t, unlimited.Truncated)
	require.Equal(t, 6, unlimited.TotalOperations, "identical canonical GET /files/{...} must count once")
	require.Equal(t, 6, unlimited.EmittedOperations)
	keys := unlimited.Document.Paths.Map()
	require.Contains(t, keys, "/files/{fileID}")
	require.NotContains(t, keys, "/files/{id}")

	capped := openapi.FromSpecWithOptions(spec, 5)
	require.True(t, capped.Truncated)
	require.Equal(t, 6, capped.TotalOperations)
	require.Equal(t, 5, capped.EmittedOperations)
	require.Equal(t, 5, countOperations(capped.Document))
}

func TestFromSpecWithOptions_SchemaPruningAndValidate(t *testing.T) {
	schemas := map[string]*extract.Schema{
		"NestedA": {
			Type: "object",
			Properties: []extract.Prop{
				{Name: "id", Schema: &extract.Schema{Type: "string"}},
			},
		},
		"SchemaA": {
			Type: "object",
			Properties: []extract.Prop{
				{Name: "nested", Schema: &extract.Schema{Ref: "NestedA"}},
			},
		},
		"Item": {Type: "object", Properties: []extract.Prop{{Name: "n", Schema: &extract.Schema{Type: "string"}}}},
		"SchemaList": {
			Type:  "array",
			Items: &extract.Schema{Ref: "Item"},
		},
		"Extra": {Type: "object"},
		"SchemaMap": {
			Type:       "object",
			Additional: &extract.Schema{Ref: "Extra"},
		},
		"Unused":   {Type: "object"},
		"DroppedF": {Type: "object"},
	}
	// GET /a uses SchemaA -> NestedA; GET /b uses SchemaList -> Item; GET /c uses SchemaMap -> Extra.
	// GET /f uses DroppedF and is past the cap. Unused is never referenced.
	spec := &extract.Spec{
		Title:   "prune",
		Schemas: schemas,
		Routes: []extract.Route{
			bodyRoute(http.MethodGet, "/a", "SchemaA"),
			bodyRoute(http.MethodGet, "/b", "SchemaList"),
			bodyRoute(http.MethodGet, "/c", "SchemaMap"),
			okRoute(http.MethodGet, "/d"),
			okRoute(http.MethodGet, "/e"),
			bodyRoute(http.MethodGet, "/f", "DroppedF"),
			okRoute(http.MethodGet, "/g"),
		},
	}

	res := openapi.FromSpecWithOptions(spec, 5)
	require.True(t, res.Truncated)
	require.Equal(t, 7, res.TotalOperations)
	require.NoError(t, res.Document.Validate(context.Background()))

	require.NotNil(t, res.Document.Components.Schemas["SchemaA"])
	require.NotNil(t, res.Document.Components.Schemas["NestedA"])
	require.NotNil(t, res.Document.Components.Schemas["SchemaList"])
	require.NotNil(t, res.Document.Components.Schemas["Item"])
	require.NotNil(t, res.Document.Components.Schemas["SchemaMap"])
	require.NotNil(t, res.Document.Components.Schemas["Extra"])
	require.Nil(t, res.Document.Components.Schemas["Unused"])
	require.Nil(t, res.Document.Components.Schemas["DroppedF"])
	require.Nil(t, res.Document.Paths.Find("/f"))
}

func TestFromSpecWithOptions_UnlimitedEmitsAll(t *testing.T) {
	spec := manyRouteSpec(t, 12)
	spec.Schemas = map[string]*extract.Schema{
		"Unused": {Type: "object"},
	}
	res := openapi.FromSpecWithOptions(spec, 0)
	require.False(t, res.Truncated)
	require.Equal(t, 12, res.TotalOperations)
	require.Equal(t, 12, res.EmittedOperations)
	require.Equal(t, 12, countOperations(res.Document))
	require.NotNil(t, res.Document.Paths.Find("/l"))
	// Unlimited keeps all schemas, matching FromSpec.
	require.NotNil(t, res.Document.Components.Schemas["Unused"])

	fromSpec := openapi.FromSpec(spec)
	require.Equal(t, countOperations(fromSpec), countOperations(res.Document))
	require.NotNil(t, fromSpec.Components.Schemas["Unused"])
}

func TestFromSpecWithOptions_SkipsCONNECTInCount(t *testing.T) {
	spec := &extract.Spec{
		Title: "any",
		Routes: []extract.Route{
			okRoute(http.MethodConnect, "/any"),
			okRoute(http.MethodGet, "/any"),
			okRoute(http.MethodPost, "/any"),
		},
	}
	res := openapi.FromSpecWithOptions(spec, 0)
	require.Equal(t, 2, res.TotalOperations)
	require.Equal(t, 2, res.EmittedOperations)
	require.Nil(t, res.Document.Paths.Find("/any").Connect)
}

func TestGenerateWithOptions_Cap(t *testing.T) {
	dir := filepath.Join("testdata", "e2e", "stdlib", "basic")
	res, err := openapi.GenerateWithOptions([]string{dir}, openapi.GenerateOptions{
		Extract:       extract.Options{Engine: "stdlib"},
		MaxOperations: 5,
	})
	require.NoError(t, err)
	require.True(t, res.Truncated)
	require.Greater(t, res.TotalOperations, 5)
	require.Equal(t, 5, res.EmittedOperations)
	require.Equal(t, 5, countOperations(res.Document))
	require.NoError(t, res.Document.Validate(context.Background()))
}

func TestGenerateFileWithOptions_WritesCappedDoc(t *testing.T) {
	out := filepath.Join(t.TempDir(), "openapi.yaml")
	res, err := openapi.GenerateFileWithOptions(
		[]string{filepath.Join("testdata", "e2e", "stdlib", "basic")},
		openapi.GenerateOptions{Extract: extract.Options{Engine: "stdlib"}, MaxOperations: 5},
		out,
	)
	require.NoError(t, err)
	require.True(t, res.Truncated)
	raw, err := os.ReadFile(out)
	require.NoError(t, err)
	require.Contains(t, string(raw), "/health:")
	require.NotContains(t, string(raw), "deleteItemsId")
}

func manyRouteSpec(t *testing.T, n int) *extract.Spec {
	t.Helper()
	spec := &extract.Spec{Title: "many", Version: "1.0.0"}
	for i := 0; i < n; i++ {
		spec.Routes = append(spec.Routes, okRoute(http.MethodGet, "/"+string(rune('a'+i))))
	}
	return spec
}

func okRoute(method, path string) extract.Route {
	return extract.Route{
		Method:    method,
		Path:      path,
		Responses: []extract.Response{{Status: http.StatusOK, Description: "OK"}},
	}
}

func bodyRoute(method, path, schema string) extract.Route {
	r := okRoute(method, path)
	r.Responses[0].Body = &extract.Body{
		ContentType: "application/json",
		Schema:      &extract.Schema{Ref: schema},
	}
	return r
}

func countOperations(doc *openapi3.T) int {
	if doc == nil || doc.Paths == nil {
		return 0
	}
	n := 0
	for _, item := range doc.Paths.Map() {
		n += len(item.Operations())
	}
	return n
}
