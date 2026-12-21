package openapi

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/getkin/kin-openapi/openapi3"
	"github.com/stretchr/testify/require"
)

func TestConvert_NullableLocationsTo31(t *testing.T) {
	doc := FromSpec(nullableSpec())
	converted := convertDocument(doc, Version311)
	require.Equal(t, Version311, converted.OpenAPI)

	raw, err := MarshalYAML(converted)
	require.NoError(t, err)
	text := string(raw)
	require.Contains(t, text, "openapi: 3.1.1")
	require.NotContains(t, text, "nullable:")

	user := converted.Components.Schemas["User"].Value
	require.False(t, user.Properties["name"].Value.Nullable)
	require.Equal(t, []string{"string", "null"}, user.Properties["name"].Value.Type.Slice())
	require.Empty(t, user.Properties["profile"].Ref)
	require.Len(t, user.Properties["profile"].Value.AnyOf, 2)
	require.Equal(t, "#/components/schemas/Profile", user.Properties["profile"].Value.AnyOf[0].Ref)
	require.True(t, user.Properties["profile"].Value.AnyOf[1].Value.Type.Is(openapi3.TypeNull))

	items := user.Properties["tags"].Value.Items.Value
	require.Equal(t, []string{"string", "null"}, items.Type.Slice())
	require.Equal(t, []string{"string", "null"}, user.Properties["attrs"].Value.AdditionalProperties.Schema.Value.Type.Slice())

	get := converted.Paths.Find("/users/{id}").Get
	require.Equal(t, []string{"string", "null"}, get.Parameters[1].Value.Schema.Value.Type.Slice()) // query
	require.Equal(t, []string{"string", "null"}, get.Parameters[2].Value.Schema.Value.Type.Slice()) // header
	require.Equal(t, []string{"string", "null"}, get.Responses.Value("200").Value.Headers["X-Request-Id"].Value.Schema.Value.Type.Slice())
	require.Equal(t, []string{"string", "null"}, get.Responses.Value("400").Value.Content["application/json"].Schema.Value.Type.Slice())

	post := converted.Paths.Find("/users").Post
	require.Equal(t, []string{"string", "null"}, post.RequestBody.Value.Content["application/json"].Schema.Value.Properties["name"].Value.Type.Slice())

	validateYAML(t, raw)
}

func TestConvert_31RoundTripTo30(t *testing.T) {
	doc31 := convertDocument(FromSpec(nullableSpec()), Version311)
	doc30 := convertDocument(doc31, Version303)
	require.Equal(t, Version303, doc30.OpenAPI)

	raw, err := MarshalYAML(doc30)
	require.NoError(t, err)
	text := string(raw)
	require.Contains(t, text, "openapi: 3.0.3")
	require.Contains(t, text, "nullable: true")

	user := doc30.Components.Schemas["User"].Value
	require.True(t, user.Properties["name"].Value.Nullable)
	require.True(t, user.Properties["name"].Value.Type.Is("string"))
	require.Equal(t, "#/components/schemas/Profile", user.Properties["profile"].Ref)
	require.True(t, user.Properties["profile"].Value.Nullable)
}

func TestConvert_ExclusiveBounds(t *testing.T) {
	min := 0.0
	max := 100.0
	trueVal := true
	falseVal := false
	doc := emptyDocument()
	doc.Components.Schemas["Count"] = &openapi3.SchemaRef{Value: &openapi3.Schema{
		Type:         &openapi3.Types{"integer"},
		Min:          &min,
		Max:          &max,
		ExclusiveMin: openapi3.ExclusiveBound{Bool: &trueVal},
		ExclusiveMax: openapi3.ExclusiveBound{Bool: &falseVal},
	}}
	doc.Paths.Set("/n", &openapi3.PathItem{
		Get: &openapi3.Operation{
			Responses: openapi3.NewResponses(),
		},
	})
	desc := "OK"
	doc.Paths.Value("/n").Get.Responses.Set("200", &openapi3.ResponseRef{
		Value: &openapi3.Response{
			Description: &desc,
			Content: openapi3.Content{
				"application/json": {Schema: &openapi3.SchemaRef{Ref: "#/components/schemas/Count"}},
			},
		},
	})

	got31 := convertDocument(doc, Version311)
	s := got31.Components.Schemas["Count"].Value
	require.Nil(t, s.Min)
	require.NotNil(t, s.ExclusiveMin.Value)
	require.Equal(t, 0.0, *s.ExclusiveMin.Value)
	require.False(t, s.ExclusiveMax.IsSet())
	require.NotNil(t, s.Max)
	require.Equal(t, 100.0, *s.Max)

	raw, err := MarshalYAML(got31)
	require.NoError(t, err)
	require.Contains(t, string(raw), "exclusiveMinimum: 0")
	require.NotContains(t, string(raw), "exclusiveMinimum: true")
	require.NotContains(t, string(raw), "minimum:")

	got30 := convertDocument(got31, Version303)
	s = got30.Components.Schemas["Count"].Value
	require.NotNil(t, s.Min)
	require.Equal(t, 0.0, *s.Min)
	require.True(t, s.ExclusiveMin.IsTrue())
	require.NotNil(t, s.Max)
	require.False(t, s.ExclusiveMax.IsSet())

	raw, err = MarshalYAML(got30)
	require.NoError(t, err)
	require.Contains(t, string(raw), "minimum: 0")
	require.Contains(t, string(raw), "exclusiveMinimum: true")
}

func TestConvert_DoesNotMutateOriginal(t *testing.T) {
	doc := FromSpec(nullableSpec())
	name := doc.Components.Schemas["User"].Value.Properties["name"].Value
	require.True(t, name.Nullable)
	_ = convertDocument(doc, Version311)
	require.True(t, name.Nullable)
	require.True(t, name.Type.Is("string"))
}

func TestConvert_NoTypeNullableWrapsAnyOf(t *testing.T) {
	s := &openapi3.Schema{Nullable: true, Description: "maybe"}
	doc := emptyDocument()
	doc.Components.Schemas["Maybe"] = &openapi3.SchemaRef{Value: s}
	got := convertDocument(doc, Version311)
	out := got.Components.Schemas["Maybe"].Value
	require.False(t, out.Nullable)
	require.Len(t, out.AnyOf, 2)
	require.Equal(t, "maybe", out.AnyOf[0].Value.Description)
	require.True(t, out.AnyOf[1].Value.Type.Is(openapi3.TypeNull))
}

func nullableSpec() *extract.Spec {
	return &extract.Spec{
		Title:   "nullable",
		Version: "1.0.0",
		Schemas: map[string]*extract.Schema{
			"Profile": {
				Type: "object",
				Properties: []extract.Prop{
					{Name: "bio", Schema: &extract.Schema{Type: "string"}},
				},
			},
			"User": {
				Type: "object",
				Properties: []extract.Prop{
					{Name: "name", Schema: &extract.Schema{Type: "string", Nullable: true}},
					{Name: "profile", Schema: &extract.Schema{Ref: "Profile", Nullable: true}},
					{Name: "tags", Schema: &extract.Schema{Type: "array", Items: &extract.Schema{Type: "string", Nullable: true}}},
					{Name: "attrs", Schema: &extract.Schema{Type: "object", Additional: &extract.Schema{Type: "string", Nullable: true}}},
				},
			},
		},
		Routes: []extract.Route{
			{
				Method: http.MethodGet,
				Path:   "/users/{id}",
				Params: []extract.Param{
					{Name: "id", In: extract.InPath, Required: true, Schema: &extract.Schema{Type: "string"}},
					{Name: "include", In: extract.InQuery, Schema: &extract.Schema{Type: "string", Nullable: true}},
					{Name: "X-Trace", In: extract.InHeader, Schema: &extract.Schema{Type: "string", Nullable: true}},
				},
				Responses: []extract.Response{
					{
						Status: http.StatusOK,
						Headers: []extract.Header{
							{Name: "X-Request-Id", Schema: &extract.Schema{Type: "string", Nullable: true}},
						},
						Body: &extract.Body{Schema: &extract.Schema{Ref: "User"}},
					},
					{
						Status: http.StatusBadRequest,
						Body:   &extract.Body{Schema: &extract.Schema{Type: "string", Nullable: true}},
					},
				},
			},
			{
				Method: http.MethodPost,
				Path:   "/users",
				RequestBody: &extract.Body{
					Required: true,
					Schema: &extract.Schema{
						Type: "object",
						Properties: []extract.Prop{
							{Name: "name", Schema: &extract.Schema{Type: "string", Nullable: true}},
						},
					},
				},
				Responses: []extract.Response{
					{Status: http.StatusCreated, Body: &extract.Body{Schema: &extract.Schema{Ref: "User"}}},
				},
			},
		},
	}
}

func validateYAML(t *testing.T, raw []byte) {
	t.Helper()
	loaded, err := openapi3.NewLoader().LoadFromData(raw)
	require.NoError(t, err)
	require.NoError(t, loaded.Validate(context.Background()))
}

func TestWrite_ExclusiveAndCombinatorsDoNotChangeBare30(t *testing.T) {
	doc := FromSpec(&extract.Spec{
		Title:   "API",
		Version: "1.0.0",
		Routes: []extract.Route{
			{Method: http.MethodGet, Path: "/ping", Responses: []extract.Response{{Status: http.StatusOK}}},
		},
	})
	raw, err := MarshalYAML(doc)
	require.NoError(t, err)
	require.Contains(t, string(raw), "openapi: 3.0.3")
	require.NotContains(t, string(raw), "exclusiveMinimum")
	require.NotContains(t, string(raw), "anyOf:")
}

func TestMergePreserving_ThenConvertUsesCopies(t *testing.T) {
	base := FromSpec(nullableSpec())
	base.OpenAPI = Version303
	name := base.Components.Schemas["User"].Value.Properties["name"].Value
	require.True(t, name.Nullable)

	generated := FromSpec(nullableSpec())
	merged := MergePreserving(base, generated)
	converted := convertDocument(merged, Version311)
	require.Equal(t, Version311, converted.OpenAPI)
	require.True(t, name.Nullable, "base schema must not be mutated")
	require.False(t, converted.Components.Schemas["User"].Value.Properties["name"].Value.Nullable)
}

func writeTempDoc(t *testing.T, doc *openapi3.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "openapi.yaml")
	require.NoError(t, WriteDocument(doc, path))
	return path
}

func TestGenerateWithOptions_InvalidVersionDoesNotWrite(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "openapi.yaml")
	require.NoError(t, os.WriteFile(out, []byte("sentinel\n"), 0o644))
	src := filepath.Join("testdata", "e2e", "stdlib", "basic")
	_, err := GenerateFileWithOptions([]string{src}, GenerateOptions{
		Extract:        extract.Options{Engine: "stdlib"},
		OpenAPIVersion: "2.0",
	}, out)
	require.Error(t, err)
	require.Contains(t, err.Error(), "unsupported OpenAPI version")
	raw, err := os.ReadFile(out)
	require.NoError(t, err)
	require.Equal(t, "sentinel\n", string(raw))
}

func TestGenerateWithOptions_OpenAPI31(t *testing.T) {
	src := filepath.Join("testdata", "e2e", "stdlib", "nullable")
	res, err := GenerateWithOptions([]string{src}, GenerateOptions{
		Extract:        extract.Options{Engine: "stdlib"},
		OpenAPIVersion: "3.1",
	})
	require.NoError(t, err)
	require.Equal(t, Version311, res.Document.OpenAPI)
	raw, err := MarshalYAML(res.Document)
	require.NoError(t, err)
	text := string(raw)
	require.Contains(t, text, "openapi: 3.1.1")
	require.NotContains(t, text, "nullable:")
	require.True(t, strings.Contains(text, "- \"null\"") || strings.Contains(text, "- 'null'"))
	validateYAML(t, raw)
}

func TestGenerateWithOptions_DefaultStays303(t *testing.T) {
	src := filepath.Join("testdata", "e2e", "stdlib", "nullable")
	res, err := GenerateWithOptions([]string{src}, GenerateOptions{
		Extract: extract.Options{Engine: "stdlib"},
	})
	require.NoError(t, err)
	require.Equal(t, Version303, res.Document.OpenAPI)
	raw, err := MarshalYAML(res.Document)
	require.NoError(t, err)
	text := string(raw)
	require.Contains(t, text, "openapi: 3.0.3")
	require.Contains(t, text, "nullable: true")
}

func TestGenerateWithOptions_Preserves31BaseVersion(t *testing.T) {
	src := filepath.Join("testdata", "e2e", "stdlib", "nullable")
	baseDoc := convertDocument(FromSpec(nullableSpec()), Version311)
	baseDoc.Info.Title = "Kept"
	basePath := writeTempDoc(t, baseDoc)

	res, err := GenerateWithOptions([]string{src}, GenerateOptions{
		Extract:      extract.Options{Engine: "stdlib"},
		BaseFilename: basePath,
	})
	require.NoError(t, err)
	require.Equal(t, Version311, res.Document.OpenAPI)
	require.Equal(t, "Kept", res.Document.Info.Title)
	raw, err := MarshalYAML(res.Document)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "nullable:")
	validateYAML(t, raw)
}

func TestGenerateWithOptions_30BaseStays303(t *testing.T) {
	src := filepath.Join("testdata", "e2e", "stdlib", "nullable")
	baseDoc := FromSpec(nullableSpec())
	baseDoc.Info.Title = "Kept30"
	basePath := writeTempDoc(t, baseDoc)

	res, err := GenerateWithOptions([]string{src}, GenerateOptions{
		Extract:      extract.Options{Engine: "stdlib"},
		BaseFilename: basePath,
	})
	require.NoError(t, err)
	require.Equal(t, Version303, res.Document.OpenAPI)
	require.Equal(t, "Kept30", res.Document.Info.Title)
	raw, err := MarshalYAML(res.Document)
	require.NoError(t, err)
	require.Contains(t, string(raw), "nullable: true")
}

func TestGenerateWithOptions_Explicit31Converts30Base(t *testing.T) {
	src := filepath.Join("testdata", "e2e", "stdlib", "nullable")
	baseDoc := FromSpec(nullableSpec())
	baseDoc.Info.Title = "From30"
	basePath := writeTempDoc(t, baseDoc)

	res, err := GenerateWithOptions([]string{src}, GenerateOptions{
		Extract:        extract.Options{Engine: "stdlib"},
		BaseFilename:   basePath,
		OpenAPIVersion: Version311,
	})
	require.NoError(t, err)
	require.Equal(t, Version311, res.Document.OpenAPI)
	require.Equal(t, "From30", res.Document.Info.Title)
	raw, err := MarshalYAML(res.Document)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "nullable:")
	validateYAML(t, raw)
}

func TestGenerateWithOptions_Explicit30Converts31Base(t *testing.T) {
	src := filepath.Join("testdata", "e2e", "stdlib", "nullable")
	baseDoc := convertDocument(FromSpec(nullableSpec()), Version311)
	baseDoc.Info.Title = "From31"
	basePath := writeTempDoc(t, baseDoc)

	res, err := GenerateWithOptions([]string{src}, GenerateOptions{
		Extract:        extract.Options{Engine: "stdlib"},
		BaseFilename:   basePath,
		OpenAPIVersion: Version303,
	})
	require.NoError(t, err)
	require.Equal(t, Version303, res.Document.OpenAPI)
	require.Equal(t, "From31", res.Document.Info.Title)
	raw, err := MarshalYAML(res.Document)
	require.NoError(t, err)
	require.Contains(t, string(raw), "nullable: true")
	require.Contains(t, string(raw), "openapi: 3.0.3")
}
