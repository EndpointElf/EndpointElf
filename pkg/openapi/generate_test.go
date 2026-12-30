package openapi_test

import (
	"bytes"
	"context"
	"encoding/json"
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

func TestFromSpec_SecuritySchemesAndOperationSecurity(t *testing.T) {
	spec := &extract.Spec{
		Title: "auth",
		Routes: []extract.Route{
			{
				Method: http.MethodGet,
				Path:   "/secret",
				Security: []extract.SecurityRequirement{
					{"apiKeyAuth": {}},
					{"bearerAuth": {}},
				},
				Responses: []extract.Response{{Status: http.StatusOK}, {Status: http.StatusUnauthorized}},
			},
			{
				Method:    http.MethodGet,
				Path:      "/public",
				Responses: []extract.Response{{Status: http.StatusOK}},
			},
		},
		SecuritySchemes: []extract.SecurityScheme{
			{Name: "apiKeyAuth", Type: "apiKey", In: "header", HeaderName: "X-Api-Key"},
			{Name: "bearerAuth", Type: "http", Scheme: "bearer"},
		},
	}
	doc := openapi.FromSpec(spec)
	require.NotNil(t, doc.Components)
	require.Contains(t, doc.Components.SecuritySchemes, "bearerAuth")
	require.Contains(t, doc.Components.SecuritySchemes, "apiKeyAuth")
	bearer := doc.Components.SecuritySchemes["bearerAuth"].Value
	require.Equal(t, "http", bearer.Type)
	require.Equal(t, "bearer", bearer.Scheme)
	apiKey := doc.Components.SecuritySchemes["apiKeyAuth"].Value
	require.Equal(t, "apiKey", apiKey.Type)
	require.Equal(t, "header", apiKey.In)
	require.Equal(t, "X-Api-Key", apiKey.Name)

	secret := doc.Paths.Find("/secret").Get
	require.NotNil(t, secret.Security)
	require.Equal(t, openapi3.SecurityRequirements{
		{"apiKeyAuth": []string{}},
		{"bearerAuth": []string{}},
	}, *secret.Security)
	require.NotNil(t, (*secret.Security)[0]["apiKeyAuth"])
	require.NotNil(t, (*secret.Security)[1]["bearerAuth"])

	require.NoError(t, doc.Validate(context.Background()))
	raw, err := json.Marshal(doc)
	require.NoError(t, err)
	text := string(raw)
	require.Contains(t, text, `"apiKeyAuth":[]`)
	require.Contains(t, text, `"bearerAuth":[]`)
	require.NotContains(t, text, `"apiKeyAuth":null`)
	require.NotContains(t, text, `"bearerAuth":null`)

	public := doc.Paths.Find("/public").Get
	require.Nil(t, public.Security)
}

func TestFromSpec_EmptySecurityAlternative(t *testing.T) {
	spec := &extract.Spec{
		Title: "auth",
		Routes: []extract.Route{
			{
				Method: http.MethodGet,
				Path:   "/items",
				Security: []extract.SecurityRequirement{
					{},
					{"bearerAuth": {}},
				},
				Responses: []extract.Response{{Status: http.StatusOK}, {Status: http.StatusUnauthorized}},
			},
		},
		SecuritySchemes: []extract.SecurityScheme{
			{Name: "bearerAuth", Type: "http", Scheme: "bearer"},
		},
	}
	doc := openapi.FromSpec(spec)
	op := doc.Paths.Find("/items").Get
	require.NotNil(t, op.Security)
	require.Equal(t, openapi3.SecurityRequirements{
		{},
		{"bearerAuth": []string{}},
	}, *op.Security)
	require.NoError(t, doc.Validate(context.Background()))
	raw, err := json.Marshal(doc)
	require.NoError(t, err)
	require.Contains(t, string(raw), `"security":[{},{"bearerAuth":[]}]`)
}

func TestFromSpec_DefaultOpenAPI303AndNullable(t *testing.T) {
	spec, err := extract.Extract([]string{filepath.Join("testdata", "e2e", "stdlib", "nullable")}, extract.Options{Engine: "stdlib"})
	require.NoError(t, err)
	doc := openapi.FromSpec(spec)
	require.Equal(t, "3.0.3", doc.OpenAPI)
	raw, err := openapi.MarshalYAML(doc)
	require.NoError(t, err)
	text := string(raw)
	require.Contains(t, text, "openapi: 3.0.3")
	require.Contains(t, text, "nullable: true")
}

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

func TestFromSpec_GoKitOneOfSuccessTypes(t *testing.T) {
	spec, err := extract.Extract([]string{filepath.Join("..", "extract", "testdata", "gokit", "basic")}, extract.Options{Engine: "auto"})
	require.NoError(t, err)
	doc := openapi.FromSpec(spec)
	dual := doc.Paths.Find("/dual")
	require.NotNil(t, dual)
	require.NotNil(t, dual.Get)
	ok := dual.Get.Responses.Value("200")
	require.NotNil(t, ok)
	mt := ok.Value.Content["application/json"]
	require.NotNil(t, mt)
	require.NotNil(t, mt.Schema)
	require.NotNil(t, mt.Schema.Value)
	require.Empty(t, mt.Schema.Value.OneOf)
	require.Len(t, mt.Schema.Value.AnyOf, 2)
	refs := make([]string, 0, 2)
	for _, r := range mt.Schema.Value.AnyOf {
		require.NotNil(t, r)
		refs = append(refs, r.Ref)
	}
	require.Contains(t, refs, "#/components/schemas/alphaResponse")
	require.Contains(t, refs, "#/components/schemas/betaResponse")

	raw, err := openapi.MarshalYAML(doc)
	require.NoError(t, err)
	text := string(raw)
	require.Contains(t, text, "anyOf:")
	require.Contains(t, text, "#/components/schemas/alphaResponse")
	require.Contains(t, text, "#/components/schemas/betaResponse")

	loaded, err := openapi3.NewLoader().LoadFromData(raw)
	require.NoError(t, err)
	loadedDual := loaded.Paths.Find("/dual").Get.Responses.Value("200").Value.Content["application/json"].Schema.Value
	require.Len(t, loadedDual.AnyOf, 2)
	require.Empty(t, loadedDual.OneOf)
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

func TestFromSpec_MultiContentTypeRequestBody(t *testing.T) {
	spec := &extract.Spec{
		Title: "files",
		Routes: []extract.Route{
			{
				Method: http.MethodPost,
				Path:   "/files",
				RequestBody: &extract.Body{
					ContentType: "application/json",
					Schema:      &extract.Schema{Type: "object"},
					Required:    true,
					Alternates: []*extract.Body{{
						ContentType: "text/plain",
						Schema:      &extract.Schema{Type: "string"},
						Required:    true,
					}},
				},
				Responses: []extract.Response{{Status: http.StatusOK}},
			},
		},
	}
	doc := openapi.FromSpec(spec)
	post := doc.Paths.Find("/files").Post
	require.NotNil(t, post)
	require.NotNil(t, post.RequestBody)
	require.NotNil(t, post.RequestBody.Value)
	require.Contains(t, post.RequestBody.Value.Content, "application/json")
	require.Contains(t, post.RequestBody.Value.Content, "text/plain")
	jsonMT := post.RequestBody.Value.Content["application/json"]
	require.NotNil(t, jsonMT.Schema)
	require.NotNil(t, jsonMT.Schema.Value)
	require.Equal(t, []string{"object"}, jsonMT.Schema.Value.Type.Slice())
	textMT := post.RequestBody.Value.Content["text/plain"]
	require.NotNil(t, textMT.Schema)
	require.NotNil(t, textMT.Schema.Value)
	require.Equal(t, []string{"string"}, textMT.Schema.Value.Type.Slice())

	src := `package main
import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
)
type Item struct {
	Name string ` + "`json:\"name\"`" + `
}
type achReader struct{}
func NewReader(r io.Reader) *achReader { return &achReader{} }
func main() {
	http.HandleFunc("POST /dual", dual)
}
func dual(w http.ResponseWriter, r *http.Request) {
	bs, _ := io.ReadAll(r.Body)
	if json.Valid(bs) {
		var it Item
		_ = json.NewDecoder(bytes.NewReader(bs)).Decode(&it)
	} else {
		_ = NewReader(bytes.NewReader(bs))
	}
}
`
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/app\n\ngo 1.22\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "main.go"), []byte(src), 0o644))
	extracted, err := extract.Extract([]string{dir}, extract.Options{Engine: "stdlib"})
	require.NoError(t, err)
	extractedDoc := openapi.FromSpec(extracted)
	extractedPost := extractedDoc.Paths.Find("/dual").Post
	require.NotNil(t, extractedPost)
	require.NotNil(t, extractedPost.RequestBody)
	require.Contains(t, extractedPost.RequestBody.Value.Content, "application/json")
	require.Contains(t, extractedPost.RequestBody.Value.Content, "text/plain")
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

func TestFromSpec_DropsPathParamsMissingFromTemplate(t *testing.T) {
	stringParam := func(name string) extract.Param {
		return extract.Param{
			Name:     name,
			In:       extract.InPath,
			Required: true,
			Schema:   &extract.Schema{Type: "string"},
		}
	}
	ok := []extract.Response{{Status: http.StatusOK, Description: "OK"}}
	doc := openapi.FromSpec(&extract.Spec{
		Title: "badges",
		Routes: []extract.Route{
			{
				Method: http.MethodGet,
				Path:   "/badges/{owner}",
				Params: []extract.Param{
					stringParam("owner"),
					stringParam("repo_name"),
					{Name: "format", In: extract.InQuery, Schema: &extract.Schema{Type: "string"}},
					{Name: "X-Request-Id", In: extract.InHeader, Schema: &extract.Schema{Type: "string"}},
				},
				Responses: ok,
			},
			{
				Method: http.MethodGet,
				Path:   "/badges/{owner}/{repo_name}",
				Params: []extract.Param{
					stringParam("owner"),
					stringParam("repo_name"),
					{Name: "format", In: extract.InQuery, Schema: &extract.Schema{Type: "string"}},
				},
				Responses: ok,
			},
			{
				Method:    http.MethodGet,
				Path:      "/files/{filepath}",
				Params:    []extract.Param{stringParam("filepath"), stringParam("id")},
				Responses: ok,
			},
		},
	})

	owner := doc.Paths.Find("/badges/{owner}")
	require.NotNil(t, owner)
	require.NotNil(t, owner.Get)
	require.Equal(t, []string{"owner"}, pathParamNames(t, owner.Get))
	require.True(t, hasOpenAPIParam(owner.Get, openapi3.ParameterInQuery, "format"))
	require.True(t, hasOpenAPIParam(owner.Get, openapi3.ParameterInHeader, "X-Request-Id"))
	require.False(t, hasOpenAPIParam(owner.Get, openapi3.ParameterInPath, "repo_name"))

	both := doc.Paths.Find("/badges/{owner}/{repo_name}")
	require.NotNil(t, both)
	require.Equal(t, []string{"owner", "repo_name"}, pathParamNames(t, both.Get))

	files := doc.Paths.Find("/files/{filepath}")
	require.NotNil(t, files)
	require.Equal(t, []string{"filepath"}, pathParamNames(t, files.Get))
	require.False(t, hasOpenAPIParam(files.Get, openapi3.ParameterInPath, "id"))

	require.NoError(t, doc.Validate(context.Background()))
}

func TestFromSpec_KeepsLiteralColonInPathParamName(t *testing.T) {
	ok := []extract.Response{{Status: http.StatusOK, Description: "OK"}}
	doc := openapi.FromSpec(&extract.Spec{
		Title: "users",
		Routes: []extract.Route{
			{
				Method: http.MethodGet,
				Path:   "/users/{user:name}",
				Params: []extract.Param{
					{
						Name:     "user:name",
						In:       extract.InPath,
						Required: true,
						Schema:   &extract.Schema{Type: "string"},
					},
					{
						Name:     "user",
						In:       extract.InPath,
						Required: true,
						Schema:   &extract.Schema{Type: "string"},
					},
				},
				Responses: ok,
			},
		},
	})
	item := doc.Paths.Find("/users/{user:name}")
	require.NotNil(t, item)
	require.NotNil(t, item.Get)
	require.Equal(t, []string{"user:name"}, pathParamNames(t, item.Get))
	require.False(t, hasOpenAPIParam(item.Get, openapi3.ParameterInPath, "user"))
	require.NoError(t, doc.Validate(context.Background()))
}

func TestFromSpec_FiltersForeignPathParamBeforeCanonicalRename(t *testing.T) {
	ok := []extract.Response{{Status: http.StatusOK, Description: "OK"}}
	doc := openapi.FromSpec(&extract.Spec{
		Title: "files",
		Routes: []extract.Route{
			{
				Method: http.MethodPost,
				Path:   "/files/{fileID}",
				Params: []extract.Param{{
					Name:     "fileID",
					In:       extract.InPath,
					Required: true,
					Schema:   &extract.Schema{Type: "string"},
				}},
				Responses: ok,
			},
			{
				Method: http.MethodGet,
				Path:   "/files/{id}",
				Params: []extract.Param{
					{
						Name:     "fileID",
						In:       extract.InPath,
						Required: true,
						Schema:   &extract.Schema{Type: "string", Pattern: "^(?:drop)$"},
					},
					{
						Name:     "id",
						In:       extract.InPath,
						Required: true,
						Schema:   &extract.Schema{Type: "string", Pattern: "^(?:keep)$"},
					},
				},
				Responses: ok,
			},
		},
	})

	files := doc.Paths.Find("/files/{fileID}")
	require.NotNil(t, files)
	require.NotNil(t, files.Get)
	require.Equal(t, []string{"fileID"}, pathParamNames(t, files.Get))
	require.Len(t, files.Get.Parameters, 1)
	require.Equal(t, "^(?:keep)$", files.Get.Parameters[0].Value.Schema.Value.Pattern)
	require.NoError(t, doc.Validate(context.Background()))
}

func hasOpenAPIParam(op *openapi3.Operation, in, name string) bool {
	if op == nil {
		return false
	}
	for _, p := range op.Parameters {
		if p != nil && p.Value != nil && p.Value.In == in && p.Value.Name == name {
			return true
		}
	}
	return false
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

func TestFromSpecWithOptions_CappedDuplicateMatchesUnlimited(t *testing.T) {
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
		Title: "dup",
		Routes: []extract.Route{
			{Method: http.MethodGet, Path: "/a", Responses: ok},
			{Method: http.MethodGet, Path: "/files/{fileID}", Params: []extract.Param{stringParam("fileID")}, Responses: ok, Summary: "first"},
			{Method: http.MethodGet, Path: "/files/{id}", Params: []extract.Param{stringParam("id")}, Responses: ok, Summary: "last-wins"},
			{Method: http.MethodGet, Path: "/g", Responses: ok},
			{Method: http.MethodGet, Path: "/h", Responses: ok},
			{Method: http.MethodGet, Path: "/i", Responses: ok},
			{Method: http.MethodGet, Path: "/z", Responses: ok},
		},
	}

	unlimited := openapi.FromSpecWithOptions(spec, 0)
	require.False(t, unlimited.Truncated)
	require.Equal(t, 6, unlimited.TotalOperations)

	capped := openapi.FromSpecWithOptions(spec, 5)
	require.True(t, capped.Truncated)
	require.Equal(t, 6, capped.TotalOperations)
	require.Equal(t, 5, capped.EmittedOperations)
	require.Nil(t, capped.Document.Paths.Find("/z"))
	require.NotNil(t, unlimited.Document.Paths.Find("/z"))

	uFiles := unlimited.Document.Paths.Find("/files/{fileID}")
	cFiles := capped.Document.Paths.Find("/files/{fileID}")
	require.NotNil(t, uFiles)
	require.NotNil(t, cFiles)
	require.NotNil(t, uFiles.Get)
	require.NotNil(t, cFiles.Get)
	require.Equal(t, "last-wins", uFiles.Get.Summary)
	require.Equal(t, uFiles.Get.Summary, cFiles.Get.Summary)
	require.Equal(t, uFiles.Get.OperationID, cFiles.Get.OperationID)
	require.Equal(t, pathParamNames(t, uFiles.Get), pathParamNames(t, cFiles.Get))
	_, capHasID := capped.Document.Paths.Map()["/files/{id}"]
	_, unlimHasID := unlimited.Document.Paths.Map()["/files/{id}"]
	require.False(t, capHasID)
	require.False(t, unlimHasID)
	_, capHasFileID := capped.Document.Paths.Map()["/files/{fileID}"]
	_, unlimHasFileID := unlimited.Document.Paths.Map()["/files/{fileID}"]
	require.True(t, capHasFileID)
	require.True(t, unlimHasFileID)
}

func TestFromSpecWithOptions_NestedComponentSchemaRef(t *testing.T) {
	spec := &extract.Spec{
		Title: "nested-ref",
		Schemas: map[string]*extract.Schema{
			"Envelope": {
				Type: "object",
				Properties: []extract.Prop{
					{Name: "item", Schema: &extract.Schema{
						Type: "object",
						Properties: []extract.Prop{
							{Name: "id", Schema: &extract.Schema{Type: "string"}},
						},
					}},
				},
			},
			"Dropped": {Type: "object"},
		},
		Routes: []extract.Route{
			{
				Method: http.MethodGet,
				Path:   "/wrap",
				Responses: []extract.Response{{
					Status: http.StatusOK,
					Body: &extract.Body{
						ContentType: "application/json",
						Schema:      &extract.Schema{Ref: "#/components/schemas/Envelope/properties/item"},
					},
				}},
			},
			okRoute(http.MethodGet, "/a"),
			okRoute(http.MethodGet, "/b"),
			okRoute(http.MethodGet, "/c"),
			okRoute(http.MethodGet, "/d"),
			bodyRoute(http.MethodGet, "/z", "Dropped"),
		},
	}

	res := openapi.FromSpecWithOptions(spec, 5)
	require.True(t, res.Truncated)
	require.NotNil(t, res.Document.Components.Schemas["Envelope"])
	require.Nil(t, res.Document.Components.Schemas["Dropped"])
	require.Nil(t, res.Document.Paths.Find("/z"))

	wrap := res.Document.Paths.Find("/wrap")
	require.NotNil(t, wrap)
	require.NotNil(t, wrap.Get)
	schemaRef := wrap.Get.Responses.Value("200").Value.Content["application/json"].Schema
	require.NotNil(t, schemaRef)
	require.Equal(t, "#/components/schemas/Envelope/properties/item", schemaRef.Ref)
	require.NotNil(t, schemaRef.Value, "nested pointer must bind to the nested subschema")
	require.Contains(t, schemaRef.Value.Properties, "id")
	env := res.Document.Components.Schemas["Envelope"]
	require.NotNil(t, env)
	require.NotNil(t, env.Value)
	require.NotNil(t, env.Value.Properties["item"])
	require.Equal(t, env.Value.Properties["item"].Value, schemaRef.Value)

	require.NoError(t, res.Document.Validate(context.Background()))
}

func TestFromSpecWithOptions_UnresolvedNestedSchemaRefLeavesValueNil(t *testing.T) {
	spec := &extract.Spec{
		Title: "nested-missing",
		Schemas: map[string]*extract.Schema{
			"Envelope": {
				Type: "object",
				Properties: []extract.Prop{
					{Name: "item", Schema: &extract.Schema{Type: "string"}},
				},
			},
		},
		Routes: []extract.Route{
			{
				Method: http.MethodGet,
				Path:   "/wrap",
				Responses: []extract.Response{{
					Status: http.StatusOK,
					Body: &extract.Body{
						ContentType: "application/json",
						Schema:      &extract.Schema{Ref: "#/components/schemas/Envelope/properties/missing"},
					},
				}},
			},
			okRoute(http.MethodGet, "/a"),
			okRoute(http.MethodGet, "/b"),
			okRoute(http.MethodGet, "/c"),
			okRoute(http.MethodGet, "/d"),
			okRoute(http.MethodGet, "/z"),
		},
	}

	res := openapi.FromSpecWithOptions(spec, 5)
	require.True(t, res.Truncated)
	require.NotNil(t, res.Document.Components.Schemas["Envelope"])
	schemaRef := res.Document.Paths.Find("/wrap").Get.Responses.Value("200").Value.Content["application/json"].Schema
	require.Equal(t, "#/components/schemas/Envelope/properties/missing", schemaRef.Ref)
	require.Nil(t, schemaRef.Value, "unresolvable nested pointer must not bind the owner schema")
}

func TestGenerateWithOptions_MergeMetadata(t *testing.T) {
	dir := filepath.Join("testdata", "e2e", "stdlib", "basic")

	t.Run("without base document equals emitted", func(t *testing.T) {
		res, err := openapi.GenerateWithOptions([]string{dir}, openapi.GenerateOptions{
			Extract:       extract.Options{Engine: "stdlib"},
			MaxOperations: 5,
		})
		require.NoError(t, err)
		require.True(t, res.Truncated)
		require.Equal(t, 5, res.EmittedOperations)
		require.Equal(t, res.EmittedOperations, res.DocumentOperations)
		require.Equal(t, 0, res.RetainedOperations)
		require.Equal(t, 0, res.RefreshedOperations)
		require.Equal(t, 5, countOperations(res.Document))
	})

	t.Run("unlimited metadata meaning unchanged", func(t *testing.T) {
		res, err := openapi.GenerateWithOptions([]string{dir}, openapi.GenerateOptions{
			Extract: extract.Options{Engine: "stdlib"},
		})
		require.NoError(t, err)
		require.False(t, res.Truncated)
		require.Equal(t, res.TotalOperations, res.EmittedOperations)
		require.Equal(t, res.EmittedOperations, res.DocumentOperations)
		require.Equal(t, 0, res.RetainedOperations)
		require.Greater(t, res.TotalOperations, 5)
		require.Equal(t, res.EmittedOperations, countOperations(res.Document))
	})

	t.Run("capped with base retains extra operations", func(t *testing.T) {
		unlimited, err := openapi.GenerateWithOptions([]string{dir}, openapi.GenerateOptions{
			Extract: extract.Options{Engine: "stdlib"},
		})
		require.NoError(t, err)
		basePath := filepath.Join(t.TempDir(), "base.yaml")
		require.NoError(t, openapi.WriteDocument(unlimited.Document, basePath))
		baseCount := countOperations(unlimited.Document)

		capped, err := openapi.GenerateWithOptions([]string{dir}, openapi.GenerateOptions{
			Extract:       extract.Options{Engine: "stdlib"},
			BaseFilename:  basePath,
			MaxOperations: 5,
		})
		require.NoError(t, err)
		require.True(t, capped.Truncated)
		require.Equal(t, 5, capped.EmittedOperations)
		require.Equal(t, countOperations(capped.Document), capped.DocumentOperations)
		require.Equal(t, baseCount, capped.DocumentOperations)
		require.Greater(t, capped.RetainedOperations, 0)
		require.Equal(t, capped.EmittedOperations+capped.RetainedOperations, capped.DocumentOperations)
	})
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
