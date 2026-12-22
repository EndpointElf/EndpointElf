package openapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/getkin/kin-openapi/openapi3"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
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
	profile := user.Properties["profile"]
	require.Empty(t, profile.Ref)
	require.Len(t, profile.Value.AnyOf, 2)
	require.Equal(t, "#/components/schemas/Profile", profile.Value.AnyOf[0].Ref)
	require.True(t, isNullSchemaRef(profile.Value.AnyOf[1]))
	requireValidOpenAPI30Types(t, user)

	loaded, err := openapi3.NewLoader().LoadFromData(raw)
	require.NoError(t, err)
	require.NoError(t, loaded.Validate(context.Background()))
	loadedProfile := loaded.Components.Schemas["User"].Value.Properties["profile"].Value
	require.NotNil(t, loadedProfile.AnyOf[0].Value, "reloaded $ref must resolve")
	requireVisitJSON(t, loadedProfile,
		[]any{map[string]any{}, map[string]any{"bio": "x"}, nil},
		[]any{"x", true, float64(1)},
	)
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
	require.NotContains(t, string(raw), "not:")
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

func TestConvert_MultiTypeArrayToAnyOf30(t *testing.T) {
	t.Run("with null", func(t *testing.T) {
		got, raw := convertComponent(t, &openapi3.Schema{
			Description: "union",
			Type:        &openapi3.Types{"string", "integer", openapi3.TypeNull},
		}, Version303)
		requireValidOpenAPI30Types(t, got)
		require.Nil(t, got.Type)
		require.Equal(t, "union", got.Description)
		require.Len(t, got.AnyOf, 2)
		require.True(t, got.AnyOf[0].Value.Type.Is("string"))
		require.True(t, got.AnyOf[0].Value.Nullable)
		require.True(t, got.AnyOf[1].Value.Type.Is("integer"))
		require.True(t, got.AnyOf[1].Value.Nullable)
		text := string(raw)
		require.NotContains(t, text, "type: \"null\"")
		require.NotContains(t, text, "type: 'null'")
		require.NotRegexp(t, `(?m)^      type:\n        - `, text)
		validateYAML(t, raw)
	})
	t.Run("without null", func(t *testing.T) {
		got, raw := convertComponent(t, &openapi3.Schema{
			Description: "pair",
			Type:        &openapi3.Types{"string", "integer"},
		}, Version303)
		requireValidOpenAPI30Types(t, got)
		require.Nil(t, got.Type)
		require.Equal(t, "pair", got.Description)
		require.Len(t, got.AnyOf, 2)
		require.True(t, got.AnyOf[0].Value.Type.Is("string"))
		require.False(t, got.AnyOf[0].Value.Nullable)
		require.True(t, got.AnyOf[1].Value.Type.Is("integer"))
		require.False(t, got.AnyOf[1].Value.Nullable)
		validateYAML(t, raw)
	})
	t.Run("single type with null unchanged", func(t *testing.T) {
		got, raw := convertComponent(t, &openapi3.Schema{
			Type: &openapi3.Types{"string", openapi3.TypeNull},
		}, Version303)
		requireValidOpenAPI30Types(t, got)
		require.True(t, got.Type.Is("string"))
		require.True(t, got.Nullable)
		require.Empty(t, got.AnyOf)
		require.Contains(t, string(raw), "type: string")
		require.Contains(t, string(raw), "nullable: true")
		validateYAML(t, raw)
	})
}

func TestConvert_MultiTypeArrayItems30(t *testing.T) {
	t.Run("with parent items", func(t *testing.T) {
		got, raw := convertComponent(t, &openapi3.Schema{
			Type:  &openapi3.Types{"string", "array"},
			Items: &openapi3.SchemaRef{Value: &openapi3.Schema{Type: &openapi3.Types{"integer"}}},
		}, Version303)
		requireValidOpenAPI30Types(t, got)
		require.Nil(t, got.Items)
		require.Nil(t, got.Type)
		arr := arrayAnyOfBranch(t, got)
		require.NotNil(t, arr.Items)
		require.NotNil(t, arr.Items.Value)
		require.True(t, arr.Items.Value.Type.Is("integer"))
		require.NotContains(t, string(raw), "items: {}")
		loaded := loadedComponent(t, raw)
		requireVisitJSON(t, loaded, []any{"a", []any{1, 2}}, []any{[]any{"x"}, 42})
	})
	t.Run("without parent items", func(t *testing.T) {
		got, raw := convertComponent(t, &openapi3.Schema{
			Type: &openapi3.Types{"string", "array"},
		}, Version303)
		requireValidOpenAPI30Types(t, got)
		require.Nil(t, got.Items)
		arr := arrayAnyOfBranch(t, got)
		require.NotNil(t, arr.Items)
		require.NotNil(t, arr.Items.Value)
		require.Nil(t, arr.Items.Value.Type)
		require.Contains(t, string(raw), "items: {}")
		loaded := loadedComponent(t, raw)
		requireVisitJSON(t, loaded, []any{"a", []any{1, "x"}}, []any{42})
	})
	t.Run("nullable with parent items", func(t *testing.T) {
		got, raw := convertComponent(t, &openapi3.Schema{
			Type:  &openapi3.Types{"string", "array", openapi3.TypeNull},
			Items: &openapi3.SchemaRef{Value: &openapi3.Schema{Type: &openapi3.Types{"integer"}}},
		}, Version303)
		requireValidOpenAPI30Types(t, got)
		require.Nil(t, got.Items)
		arr := arrayAnyOfBranch(t, got)
		require.NotNil(t, arr.Items)
		require.True(t, arr.Items.Value.Type.Is("integer"))
		require.True(t, arr.Nullable)
		loaded := loadedComponent(t, raw)
		requireVisitJSON(t, loaded, []any{"a", []any{1, 2}, nil}, []any{[]any{"x"}, 42})
	})
}

func TestConvert_SingleTypeArrayRequiresItems30(t *testing.T) {
	t.Run("array and null without items", func(t *testing.T) {
		got, raw := convertComponent(t, &openapi3.Schema{
			Type: &openapi3.Types{openapi3.TypeArray, openapi3.TypeNull},
		}, Version303)
		requireValidOpenAPI30Types(t, got)
		require.True(t, got.Type.Is(openapi3.TypeArray))
		require.True(t, got.Nullable)
		require.NotNil(t, got.Items)
		require.NotNil(t, got.Items.Value)
		require.Nil(t, got.Items.Value.Type)
		require.Contains(t, string(raw), "items: {}")
		loaded := loadedComponent(t, raw)
		requireVisitJSON(t, loaded,
			[]any{[]any{}, []any{"a", float64(1)}, nil},
			[]any{"x", float64(42), true, map[string]any{}},
		)
	})
	t.Run("plain array without items", func(t *testing.T) {
		got, raw := convertComponent(t, &openapi3.Schema{
			Type: &openapi3.Types{openapi3.TypeArray},
		}, Version303)
		requireValidOpenAPI30Types(t, got)
		require.True(t, got.Type.Is(openapi3.TypeArray))
		require.False(t, got.Nullable)
		require.NotNil(t, got.Items)
		require.NotNil(t, got.Items.Value)
		require.Nil(t, got.Items.Value.Type)
		require.Contains(t, string(raw), "items: {}")
		loaded := loadedComponent(t, raw)
		requireVisitJSON(t, loaded,
			[]any{[]any{}, []any{"a", float64(1)}},
			[]any{nil, "x", float64(42), true, map[string]any{}},
		)
	})
	t.Run("array with items unchanged", func(t *testing.T) {
		got, raw := convertComponent(t, &openapi3.Schema{
			Type:  &openapi3.Types{openapi3.TypeArray, openapi3.TypeNull},
			Items: &openapi3.SchemaRef{Value: &openapi3.Schema{Type: &openapi3.Types{"integer"}}},
		}, Version303)
		requireValidOpenAPI30Types(t, got)
		require.True(t, got.Type.Is(openapi3.TypeArray))
		require.True(t, got.Nullable)
		require.NotNil(t, got.Items)
		require.True(t, got.Items.Value.Type.Is("integer"))
		require.NotContains(t, string(raw), "items: {}")
		loaded := loadedComponent(t, raw)
		requireVisitJSON(t, loaded,
			[]any{[]any{float64(1), float64(2)}, nil},
			[]any{[]any{"x"}, "x", float64(42)},
		)
	})
	t.Run("31 keeps array without items", func(t *testing.T) {
		got, raw := convertComponent(t, &openapi3.Schema{
			Type: &openapi3.Types{openapi3.TypeArray, openapi3.TypeNull},
		}, Version311)
		require.Nil(t, got.Items)
		require.NotContains(t, string(raw), "items:")
		require.Contains(t, string(raw), "array")
	})
}

func TestConvert_MultiTypeArrayIntersectsExistingAnyOf30(t *testing.T) {
	got, raw := convertComponent(t, &openapi3.Schema{
		Type: &openapi3.Types{"string", "integer"},
		AnyOf: openapi3.SchemaRefs{
			{Value: &openapi3.Schema{Type: &openapi3.Types{"boolean"}}},
			{Value: &openapi3.Schema{Type: &openapi3.Types{"string"}}},
		},
	}, Version303)
	requireValidOpenAPI30Types(t, got)
	require.Nil(t, got.Type)
	require.Empty(t, got.AnyOf)
	require.Len(t, got.AllOf, 2)
	require.Len(t, got.AllOf[0].Value.AnyOf, 2)
	require.Len(t, got.AllOf[1].Value.AnyOf, 2)
	loaded := loadedComponent(t, raw)
	requireVisitJSON(t, loaded, []any{"hello"}, []any{true, 42})
}

func TestConvert_MultiTypeArrayIntersectsExistingOneOf30(t *testing.T) {
	got, raw := convertComponent(t, &openapi3.Schema{
		Type: &openapi3.Types{"string", "integer"},
		OneOf: openapi3.SchemaRefs{
			{Value: &openapi3.Schema{Type: &openapi3.Types{"boolean"}}},
			{Value: &openapi3.Schema{Type: &openapi3.Types{"string"}}},
		},
	}, Version303)
	requireValidOpenAPI30Types(t, got)
	require.Nil(t, got.Type)
	require.Empty(t, got.OneOf)
	require.Len(t, got.AllOf, 2)
	require.Len(t, got.AllOf[0].Value.AnyOf, 2)
	require.Len(t, got.AllOf[1].Value.OneOf, 2)
	loaded := loadedComponent(t, raw)
	requireVisitJSON(t, loaded, []any{"hello"}, []any{true, 42})
}

func TestConvert_NullOnlyType30(t *testing.T) {
	t.Run("empty enum", func(t *testing.T) {
		got, raw := convertComponent(t, &openapi3.Schema{
			Description: "nothing",
			Type:        &openapi3.Types{openapi3.TypeNull},
		}, Version303)
		requireValidOpenAPI30Types(t, got)
		require.Nil(t, got.Type)
		require.True(t, got.Nullable)
		require.Equal(t, []any{nil}, got.Enum)
		require.Equal(t, "nothing", got.Description)
		text := string(raw)
		require.Contains(t, text, "enum:")
		require.Contains(t, text, "- null")
		require.NotContains(t, text, "type: \"null\"")
		require.NotContains(t, text, "type: 'null'")
		require.NotContains(t, text, "- \"null\"")
		loaded := loadedComponent(t, raw)
		requireVisitJSON(t, loaded, []any{nil}, []any{"x", 1, map[string]any{}})
	})
	t.Run("enum contains null", func(t *testing.T) {
		got, raw := convertComponent(t, &openapi3.Schema{
			Type: &openapi3.Types{openapi3.TypeNull},
			Enum: []any{"x", nil},
		}, Version303)
		requireValidOpenAPI30Types(t, got)
		require.Nil(t, got.Type)
		require.True(t, got.Nullable)
		require.Equal(t, []any{nil}, got.Enum)
		require.Nil(t, got.Not)
		loaded := loadedComponent(t, raw)
		requireVisitJSON(t, loaded, []any{nil}, []any{"x"})
	})
	t.Run("enum without null is unsatisfiable", func(t *testing.T) {
		got, raw := convertComponent(t, &openapi3.Schema{
			Type: &openapi3.Types{openapi3.TypeNull},
			Enum: []any{"x"},
		}, Version303)
		requireValidOpenAPI30Types(t, got)
		require.Nil(t, got.Type)
		require.False(t, got.Nullable)
		require.Empty(t, got.Enum)
		require.NotNil(t, got.Not)
		require.Contains(t, string(raw), "not:")
		require.NotContains(t, string(raw), "enum:")
		loaded := loadedComponent(t, raw)
		requireVisitJSON(t, loaded, nil, []any{"x", nil, 1, map[string]any{}})
	})
}

func TestConvert_UnwrapNullAnyOfPreservesRequired(t *testing.T) {
	got, raw := convertComponent(t, &openapi3.Schema{
		Description: "wrapper",
		Required:    []string{"id"},
		AnyOf: openapi3.SchemaRefs{
			{Value: &openapi3.Schema{
				Type:        &openapi3.Types{"object"},
				Description: "inner",
			}},
			{Value: &openapi3.Schema{Type: &openapi3.Types{openapi3.TypeNull}}},
		},
	}, Version303)
	requireValidOpenAPI30Types(t, got)
	require.True(t, got.Type.Is("object"))
	require.True(t, got.Nullable)
	require.Equal(t, []string{"id"}, got.Required)
	require.Equal(t, "inner", got.Description, "inner keywords win on conflict")
	require.Empty(t, got.AnyOf)
	require.Contains(t, string(raw), "required:")
	require.Contains(t, string(raw), "- id")
	validateYAML(t, raw)
}

func TestConvert_UnwrapNullAnyOfRefPreservesRequired(t *testing.T) {
	doc := componentDoc(&openapi3.Schema{
		Required: []string{"id"},
		AnyOf: openapi3.SchemaRefs{
			{Ref: "#/components/schemas/Profile"},
			{Value: &openapi3.Schema{Type: &openapi3.Types{openapi3.TypeNull}}},
		},
	})
	doc.Components.Schemas["Profile"] = &openapi3.SchemaRef{Value: &openapi3.Schema{
		Type: &openapi3.Types{"object"},
	}}
	got := convertDocument(doc, Version303)
	raw, err := MarshalYAML(got)
	require.NoError(t, err)
	wrap := got.Components.Schemas["S"]
	require.Empty(t, wrap.Ref)
	nonNull := requireNullableAnyOf30(t, wrap.Value)
	require.Equal(t, []string{"id"}, nonNull.Required)
	require.Len(t, nonNull.AllOf, 1)
	require.Equal(t, "#/components/schemas/Profile", nonNull.AllOf[0].Ref)
	require.Contains(t, string(raw), "required:")
	require.Contains(t, string(raw), "- id")
	loaded := loadedComponent(t, raw)
	requireVisitJSON(t, loaded,
		[]any{map[string]any{"id": 1}, nil},
		[]any{map[string]any{}, "x", 42},
	)
}

func TestConvert_UnwrapNullAnyOfOverlappingRequired(t *testing.T) {
	got, raw := convertComponent(t, &openapi3.Schema{
		Required: []string{"id"},
		AnyOf: openapi3.SchemaRefs{
			{Value: &openapi3.Schema{
				Type:     &openapi3.Types{"object"},
				Required: []string{"name"},
			}},
			{Value: &openapi3.Schema{Type: &openapi3.Types{openapi3.TypeNull}}},
		},
	}, Version303)
	requireValidOpenAPI30Types(t, got)
	require.True(t, got.Type.Is("object"))
	require.True(t, got.Nullable)
	require.Equal(t, []string{"name", "id"}, got.Required)
	require.Empty(t, got.AnyOf)
	loaded := loadedComponent(t, raw)
	requireVisitJSON(t, loaded,
		[]any{map[string]any{"id": 1, "name": "x"}, nil},
		[]any{map[string]any{"name": "x"}, map[string]any{"id": 1}},
	)
}

func TestConvert_UnwrapNullAnyOfOverlappingProperties(t *testing.T) {
	t.Run("disjoint properties merge", func(t *testing.T) {
		got, raw := convertComponent(t, &openapi3.Schema{
			Properties: openapi3.Schemas{
				"id": {Value: &openapi3.Schema{Type: &openapi3.Types{"integer"}}},
			},
			AnyOf: openapi3.SchemaRefs{
				{Value: &openapi3.Schema{
					Type: &openapi3.Types{"object"},
					Properties: openapi3.Schemas{
						"name": {Value: &openapi3.Schema{Type: &openapi3.Types{"string"}}},
					},
				}},
				{Value: &openapi3.Schema{Type: &openapi3.Types{openapi3.TypeNull}}},
			},
		}, Version303)
		requireValidOpenAPI30Types(t, got)
		require.True(t, got.Type.Is("object"))
		require.True(t, got.Nullable)
		require.Contains(t, got.Properties, "id")
		require.Contains(t, got.Properties, "name")
		require.Empty(t, got.AnyOf)
		loaded := loadedComponent(t, raw)
		requireVisitJSON(t, loaded,
			[]any{map[string]any{"id": 1, "name": "x"}, nil},
			[]any{map[string]any{"id": "nope"}, map[string]any{"name": 2}},
		)
	})
	t.Run("same property different schemas uses allOf", func(t *testing.T) {
		got, raw := convertComponent(t, &openapi3.Schema{
			Properties: openapi3.Schemas{
				"id": {Value: &openapi3.Schema{Type: &openapi3.Types{"integer"}}},
			},
			AnyOf: openapi3.SchemaRefs{
				{Value: &openapi3.Schema{
					Type: &openapi3.Types{"object"},
					Properties: openapi3.Schemas{
						"id": {Value: &openapi3.Schema{Type: &openapi3.Types{"string"}}},
					},
				}},
				{Value: &openapi3.Schema{Type: &openapi3.Types{openapi3.TypeNull}}},
			},
		}, Version303)
		requireValidOpenAPI30Types(t, got)
		nonNull := requireNullableAnyOf30(t, got)
		require.Len(t, nonNull.AllOf, 1)
		require.Contains(t, nonNull.Properties, "id")
		loaded := loadedComponent(t, raw)
		requireVisitJSON(t, loaded, []any{nil}, []any{
			map[string]any{"id": 1},
			map[string]any{"id": "x"},
		})
	})
}

func TestConvert_UnwrapNullAnyOfAdditionalProperties(t *testing.T) {
	intSchema := func() *openapi3.SchemaRef {
		return &openapi3.SchemaRef{Value: &openapi3.Schema{Type: &openapi3.Types{"integer"}}}
	}
	t.Run("outer additionalProperties inner extra property", func(t *testing.T) {
		got, raw := convertComponent(t, &openapi3.Schema{
			Properties: openapi3.Schemas{
				"id": intSchema(),
			},
			AdditionalProperties: openapi3.AdditionalProperties{Schema: intSchema()},
			AnyOf: openapi3.SchemaRefs{
				{Value: &openapi3.Schema{
					Type: &openapi3.Types{"object"},
					Properties: openapi3.Schemas{
						"name": {Value: &openapi3.Schema{Type: &openapi3.Types{"string"}}},
					},
				}},
				{Value: &openapi3.Schema{Type: &openapi3.Types{openapi3.TypeNull}}},
			},
		}, Version303)
		requireValidOpenAPI30Types(t, got)
		nonNull := requireNullableAnyOf30(t, got)
		require.Contains(t, nonNull.Properties, "id")
		require.NotContains(t, nonNull.Properties, "name")
		require.Len(t, nonNull.AllOf, 1)
		require.Contains(t, nonNull.AllOf[0].Value.Properties, "name")
		loaded := loadedComponent(t, raw)
		requireVisitJSON(t, loaded,
			[]any{map[string]any{"id": 1}, nil},
			[]any{map[string]any{"id": 1, "name": "x"}, map[string]any{"id": "nope"}},
		)
	})
	t.Run("inner additionalProperties outer extra property", func(t *testing.T) {
		got, raw := convertComponent(t, &openapi3.Schema{
			Properties: openapi3.Schemas{
				"id": intSchema(),
			},
			AnyOf: openapi3.SchemaRefs{
				{Value: &openapi3.Schema{
					Type: &openapi3.Types{"object"},
					Properties: openapi3.Schemas{
						"name": {Value: &openapi3.Schema{Type: &openapi3.Types{"string"}}},
					},
					AdditionalProperties: openapi3.AdditionalProperties{Schema: intSchema()},
				}},
				{Value: &openapi3.Schema{Type: &openapi3.Types{openapi3.TypeNull}}},
			},
		}, Version303)
		requireValidOpenAPI30Types(t, got)
		nonNull := requireNullableAnyOf30(t, got)
		require.Contains(t, nonNull.Properties, "id")
		require.NotContains(t, nonNull.Properties, "name")
		require.Len(t, nonNull.AllOf, 1)
		require.Contains(t, nonNull.AllOf[0].Value.Properties, "name")
		require.NotNil(t, nonNull.AllOf[0].Value.AdditionalProperties.Schema)
		loaded := loadedComponent(t, raw)
		requireVisitJSON(t, loaded,
			[]any{map[string]any{"id": 1}, map[string]any{"id": 1, "name": "x"}, nil},
			[]any{map[string]any{"id": "nope"}, map[string]any{"name": 2}},
		)
	})
}

func TestWrite_BooleanAdditionalProperties(t *testing.T) {
	t.Run("false rejects extra properties", func(t *testing.T) {
		deny := false
		got, raw := convertComponent(t, &openapi3.Schema{
			Type: &openapi3.Types{"object"},
			Properties: openapi3.Schemas{
				"id": {Value: &openapi3.Schema{Type: &openapi3.Types{"integer"}}},
			},
			AdditionalProperties: openapi3.AdditionalProperties{Has: &deny},
		}, Version303)
		require.NotNil(t, got.AdditionalProperties.Has)
		require.False(t, *got.AdditionalProperties.Has)
		require.Contains(t, string(raw), "additionalProperties: false")
		loaded := loadedComponent(t, raw)
		requireVisitJSON(t, loaded,
			[]any{map[string]any{}, map[string]any{"id": float64(1)}},
			[]any{map[string]any{"id": float64(1), "extra": true}, nil, "x"},
		)
	})
	t.Run("true accepts extra properties", func(t *testing.T) {
		allow := true
		got, raw := convertComponent(t, &openapi3.Schema{
			Type: &openapi3.Types{"object"},
			Properties: openapi3.Schemas{
				"id": {Value: &openapi3.Schema{Type: &openapi3.Types{"integer"}}},
			},
			AdditionalProperties: openapi3.AdditionalProperties{Has: &allow},
		}, Version303)
		require.NotNil(t, got.AdditionalProperties.Has)
		require.True(t, *got.AdditionalProperties.Has)
		require.Contains(t, string(raw), "additionalProperties: true")
		loaded := loadedComponent(t, raw)
		requireVisitJSON(t, loaded,
			[]any{
				map[string]any{},
				map[string]any{"id": float64(1)},
				map[string]any{"id": float64(1), "extra": true},
			},
			[]any{nil, "x"},
		)
	})
}

func TestConvert_OuterTypeRejectsNullAnyOf30(t *testing.T) {
	t.Run("object properties additionalProperties false", func(t *testing.T) {
		deny := false
		got, raw := convertComponent(t, &openapi3.Schema{
			Type: &openapi3.Types{"object"},
			Properties: openapi3.Schemas{
				"id": {Value: &openapi3.Schema{Type: &openapi3.Types{"integer"}}},
			},
			AdditionalProperties: openapi3.AdditionalProperties{Has: &deny},
			AnyOf: openapi3.SchemaRefs{
				{Value: &openapi3.Schema{
					Type: &openapi3.Types{"object"},
					Properties: openapi3.Schemas{
						"name": {Value: &openapi3.Schema{Type: &openapi3.Types{"string"}}},
					},
				}},
				{Value: &openapi3.Schema{Type: &openapi3.Types{openapi3.TypeNull}}},
			},
		}, Version303)
		requireValidOpenAPI30Types(t, got)
		require.True(t, got.Type.Is("object"))
		require.False(t, got.Nullable)
		require.Empty(t, got.AnyOf)
		require.NotContains(t, string(raw), "nullable: true")
		require.Contains(t, string(raw), "additionalProperties: false")
		loaded := loadedComponent(t, raw)
		requireVisitJSON(t, loaded,
			[]any{map[string]any{}, map[string]any{"id": float64(1)}},
			[]any{
				nil,
				map[string]any{"id": float64(1), "name": "x"},
				map[string]any{"name": "x"},
				"x",
			},
		)
	})
	t.Run("object required name", func(t *testing.T) {
		got, raw := convertComponent(t, &openapi3.Schema{
			Type: &openapi3.Types{"object"},
			AnyOf: openapi3.SchemaRefs{
				{Value: &openapi3.Schema{
					Type:     &openapi3.Types{"object"},
					Required: []string{"name"},
				}},
				{Value: &openapi3.Schema{Type: &openapi3.Types{openapi3.TypeNull}}},
			},
		}, Version303)
		requireValidOpenAPI30Types(t, got)
		require.True(t, got.Type.Is("object"))
		require.False(t, got.Nullable)
		require.Equal(t, []string{"name"}, got.Required)
		require.Empty(t, got.AnyOf)
		require.NotContains(t, string(raw), "nullable: true")
		loaded := loadedComponent(t, raw)
		requireVisitJSON(t, loaded,
			[]any{map[string]any{"name": "x"}, map[string]any{"name": "x", "extra": true}},
			[]any{nil, map[string]any{}, "x"},
		)
	})
	t.Run("ref branch", func(t *testing.T) {
		doc := componentDoc(&openapi3.Schema{
			Type: &openapi3.Types{"object"},
			AnyOf: openapi3.SchemaRefs{
				{Ref: "#/components/schemas/Profile"},
				{Value: &openapi3.Schema{Type: &openapi3.Types{openapi3.TypeNull}}},
			},
		})
		doc.Components.Schemas["Profile"] = &openapi3.SchemaRef{Value: &openapi3.Schema{
			Type:     &openapi3.Types{"object"},
			Required: []string{"name"},
			Properties: openapi3.Schemas{
				"name": {Value: &openapi3.Schema{Type: &openapi3.Types{"string"}}},
			},
		}}
		got := convertDocument(doc, Version303)
		raw, err := MarshalYAML(got)
		require.NoError(t, err)
		wrap := got.Components.Schemas["S"].Value
		require.False(t, wrap.Nullable)
		require.Empty(t, wrap.AnyOf)
		require.True(t, wrap.Type.Is("object"))
		require.Len(t, wrap.AllOf, 1)
		require.Equal(t, "#/components/schemas/Profile", wrap.AllOf[0].Ref)
		require.NotContains(t, string(raw), "nullable: true")
		loaded := loadedComponent(t, raw)
		requireVisitJSON(t, loaded,
			[]any{map[string]any{"name": "x"}},
			[]any{nil, map[string]any{}, "x"},
		)
	})
	t.Run("multi branch drops null", func(t *testing.T) {
		got, raw := convertComponent(t, &openapi3.Schema{
			Type: &openapi3.Types{"object"},
			AnyOf: openapi3.SchemaRefs{
				{Value: &openapi3.Schema{Type: &openapi3.Types{"object"}, Required: []string{"a"}}},
				{Value: &openapi3.Schema{Type: &openapi3.Types{"object"}, Required: []string{"b"}}},
				{Value: &openapi3.Schema{Type: &openapi3.Types{openapi3.TypeNull}}},
			},
		}, Version303)
		requireValidOpenAPI30Types(t, got)
		require.True(t, got.Type.Is("object"))
		require.False(t, got.Nullable)
		require.Len(t, got.AnyOf, 2)
		require.NotContains(t, string(raw), "nullable: true")
		loaded := loadedComponent(t, raw)
		requireVisitJSON(t, loaded,
			[]any{map[string]any{"a": 1}, map[string]any{"b": 1}, map[string]any{"a": 1, "b": 1}},
			[]any{nil, map[string]any{}, "x"},
		)
	})
	t.Run("outer enum excludes null", func(t *testing.T) {
		got, raw := convertComponent(t, &openapi3.Schema{
			Enum: []any{"a", "b"},
			AnyOf: openapi3.SchemaRefs{
				{Value: &openapi3.Schema{Type: &openapi3.Types{"string"}}},
				{Value: &openapi3.Schema{Type: &openapi3.Types{openapi3.TypeNull}}},
			},
		}, Version303)
		requireValidOpenAPI30Types(t, got)
		require.True(t, got.Type.Is("string"))
		require.False(t, got.Nullable)
		require.Equal(t, []any{"a", "b"}, got.Enum)
		require.Empty(t, got.AnyOf)
		require.NotContains(t, string(raw), "nullable: true")
		loaded := loadedComponent(t, raw)
		requireVisitJSON(t, loaded, []any{"a", "b"}, []any{nil, "c", float64(1)})
	})
}

func TestConvert_UnwrapNullAnyOfRefOverlappingRequired(t *testing.T) {
	doc := componentDoc(&openapi3.Schema{
		Required: []string{"id"},
		AnyOf: openapi3.SchemaRefs{
			{Ref: "#/components/schemas/Profile"},
			{Value: &openapi3.Schema{Type: &openapi3.Types{openapi3.TypeNull}}},
		},
	})
	doc.Components.Schemas["Profile"] = &openapi3.SchemaRef{Value: &openapi3.Schema{
		Type:     &openapi3.Types{"object"},
		Required: []string{"name"},
		Properties: openapi3.Schemas{
			"id":   {Value: &openapi3.Schema{Type: &openapi3.Types{"integer"}}},
			"name": {Value: &openapi3.Schema{Type: &openapi3.Types{"string"}}},
		},
	}}
	got := convertDocument(doc, Version303)
	raw, err := MarshalYAML(got)
	require.NoError(t, err)
	wrap := got.Components.Schemas["S"]
	nonNull := requireNullableAnyOf30(t, wrap.Value)
	require.Equal(t, []string{"id"}, nonNull.Required)
	require.Len(t, nonNull.AllOf, 1)
	require.Equal(t, "#/components/schemas/Profile", nonNull.AllOf[0].Ref)
	loaded := loadedComponent(t, raw)
	requireVisitJSON(t, loaded,
		[]any{map[string]any{"id": 1, "name": "x"}, nil},
		[]any{map[string]any{"name": "x"}, map[string]any{"id": 1}},
	)
}

func TestConvert_MultiBranchAnyOfNull30(t *testing.T) {
	got, raw := convertComponent(t, &openapi3.Schema{
		AnyOf: openapi3.SchemaRefs{
			{Value: &openapi3.Schema{Type: &openapi3.Types{"string"}}},
			{Value: &openapi3.Schema{Type: &openapi3.Types{"integer"}}},
			{Value: &openapi3.Schema{Type: &openapi3.Types{openapi3.TypeNull}}},
		},
	}, Version303)
	requireValidOpenAPI30Types(t, got)
	require.Len(t, got.AnyOf, 3)
	require.True(t, got.AnyOf[0].Value.Type.Is("string"))
	require.True(t, got.AnyOf[0].Value.Nullable)
	require.True(t, got.AnyOf[1].Value.Type.Is("integer"))
	require.True(t, got.AnyOf[1].Value.Nullable)
	require.True(t, isNullSchemaRef(got.AnyOf[2]))
	text := string(raw)
	require.NotContains(t, text, "type: \"null\"")
	loaded := loadedComponent(t, raw)
	requireVisitJSON(t, loaded, []any{"hello", float64(1), nil}, []any{true})
	validateYAML(t, raw)

	t.Run("two-branch string null still unwraps", func(t *testing.T) {
		got, raw := convertComponent(t, &openapi3.Schema{
			AnyOf: openapi3.SchemaRefs{
				{Value: &openapi3.Schema{Type: &openapi3.Types{"string"}}},
				{Value: &openapi3.Schema{Type: &openapi3.Types{openapi3.TypeNull}}},
			},
		}, Version303)
		require.True(t, got.Type.Is("string"))
		require.True(t, got.Nullable)
		require.Empty(t, got.AnyOf)
		validateYAML(t, raw)
	})
}

func TestConvert_MultiBranchAnyOfNullWithEnum30(t *testing.T) {
	got, raw := convertComponent(t, &openapi3.Schema{
		AnyOf: openapi3.SchemaRefs{
			{Value: &openapi3.Schema{Type: &openapi3.Types{"string"}, Enum: []any{"a"}}},
			{Value: &openapi3.Schema{Type: &openapi3.Types{"integer"}, Enum: []any{1}}},
			{Value: &openapi3.Schema{Type: &openapi3.Types{openapi3.TypeNull}}},
		},
	}, Version303)
	requireValidOpenAPI30Types(t, got)
	require.Len(t, got.AnyOf, 3)
	require.True(t, isNullSchemaRef(got.AnyOf[2]))
	loaded := loadedComponent(t, raw)
	requireVisitJSON(t, loaded, []any{"a", float64(1), nil}, []any{"b", float64(2)})

	t.Run("reprocessed still accepts null", func(t *testing.T) {
		doc := convertDocument(componentDoc(&openapi3.Schema{
			AnyOf: openapi3.SchemaRefs{
				{Value: &openapi3.Schema{Type: &openapi3.Types{"string"}, Enum: []any{"a"}}},
				{Value: &openapi3.Schema{Type: &openapi3.Types{"integer"}, Enum: []any{1}}},
				{Value: &openapi3.Schema{Type: &openapi3.Types{openapi3.TypeNull}}},
			},
		}), Version303)
		again := convertDocument(doc, Version303)
		raw, err := MarshalYAML(again)
		require.NoError(t, err)
		s := again.Components.Schemas["S"].Value
		require.True(t, isNullSchemaRef(s.AnyOf[len(s.AnyOf)-1]))
		loaded := loadedComponent(t, raw)
		requireVisitJSON(t, loaded, []any{"a", float64(1), nil}, []any{"b", float64(2)})
	})
}

func TestConvert_ExclusiveBoundsPreferStricter(t *testing.T) {
	ptr := func(v float64) *float64 { return &v }
	tests := []struct {
		name          string
		min, max      *float64
		exMin, exMax  *float64
		wantMin       *float64
		wantMax       *float64
		wantExMin     bool
		wantExMax     bool
		yamlHasExMin  bool
		yamlHasExMax  bool
		yamlForbidMin string
		yamlForbidMax string
	}{
		{
			name:         "minimum exclusive stricter",
			min:          ptr(5),
			exMin:        ptr(10),
			wantMin:      ptr(10),
			wantExMin:    true,
			yamlHasExMin: true,
		},
		{
			name:          "minimum inclusive stricter",
			min:           ptr(10),
			exMin:         ptr(0),
			wantMin:       ptr(10),
			wantExMin:     false,
			yamlHasExMin:  false,
			yamlForbidMin: "exclusiveMinimum: false",
		},
		{
			name:         "minimum tie prefers exclusive",
			min:          ptr(10),
			exMin:        ptr(10),
			wantMin:      ptr(10),
			wantExMin:    true,
			yamlHasExMin: true,
		},
		{
			name:         "maximum exclusive stricter",
			max:          ptr(100),
			exMax:        ptr(50),
			wantMax:      ptr(50),
			wantExMax:    true,
			yamlHasExMax: true,
		},
		{
			name:          "maximum inclusive stricter",
			max:           ptr(50),
			exMax:         ptr(100),
			wantMax:       ptr(50),
			wantExMax:     false,
			yamlHasExMax:  false,
			yamlForbidMax: "exclusiveMaximum: false",
		},
		{
			name:         "maximum tie prefers exclusive",
			max:          ptr(50),
			exMax:        ptr(50),
			wantMax:      ptr(50),
			wantExMax:    true,
			yamlHasExMax: true,
		},
		{
			name:         "exclusive only lower",
			exMin:        ptr(0),
			wantMin:      ptr(0),
			wantExMin:    true,
			yamlHasExMin: true,
		},
		{
			name:         "exclusive only upper",
			exMax:        ptr(100),
			wantMax:      ptr(100),
			wantExMax:    true,
			yamlHasExMax: true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := &openapi3.Schema{Type: &openapi3.Types{"number"}}
			s.Min = tc.min
			s.Max = tc.max
			if tc.exMin != nil {
				s.ExclusiveMin = openapi3.ExclusiveBound{Value: floatPtr(*tc.exMin)}
			}
			if tc.exMax != nil {
				s.ExclusiveMax = openapi3.ExclusiveBound{Value: floatPtr(*tc.exMax)}
			}
			got, raw := convertComponent(t, s, Version303)
			text := string(raw)
			if tc.wantMin != nil {
				require.NotNil(t, got.Min)
				require.Equal(t, *tc.wantMin, *got.Min)
			} else {
				require.Nil(t, got.Min)
			}
			if tc.wantMax != nil {
				require.NotNil(t, got.Max)
				require.Equal(t, *tc.wantMax, *got.Max)
			} else {
				require.Nil(t, got.Max)
			}
			require.Equal(t, tc.wantExMin, got.ExclusiveMin.IsTrue())
			require.Equal(t, tc.wantExMax, got.ExclusiveMax.IsTrue())
			if !tc.wantExMin {
				require.False(t, got.ExclusiveMin.IsSet())
			}
			if !tc.wantExMax {
				require.False(t, got.ExclusiveMax.IsSet())
			}
			if tc.yamlHasExMin {
				require.Contains(t, text, "exclusiveMinimum: true")
			} else {
				require.NotContains(t, text, "exclusiveMinimum:")
			}
			if tc.yamlHasExMax {
				require.Contains(t, text, "exclusiveMaximum: true")
			} else {
				require.NotContains(t, text, "exclusiveMaximum:")
			}
			if tc.yamlForbidMin != "" {
				require.NotContains(t, text, tc.yamlForbidMin)
			}
			if tc.yamlForbidMax != "" {
				require.NotContains(t, text, tc.yamlForbidMax)
			}
			validateYAML(t, raw)
		})
	}
}

func TestWrite_OneOfEnumBranches(t *testing.T) {
	doc := componentDoc(&openapi3.Schema{
		OneOf: openapi3.SchemaRefs{
			{Value: &openapi3.Schema{Type: &openapi3.Types{"string"}, Enum: []any{"a"}}},
			{Value: &openapi3.Schema{Type: &openapi3.Types{"string"}, Enum: []any{"b"}}},
			{Value: &openapi3.Schema{Enum: []any{nil}, Nullable: true}},
		},
	})
	raw, err := MarshalYAML(doc)
	require.NoError(t, err)
	text := string(raw)
	require.Contains(t, text, "oneOf:")
	require.Contains(t, text, "enum:")
	require.Contains(t, text, "- a")
	require.Contains(t, text, "- b")
	require.Contains(t, text, "- null")
	require.NotContains(t, text, "- \"null\"")

	loaded, err := openapi3.NewLoader().LoadFromData(raw)
	require.NoError(t, err)
	choice := loaded.Components.Schemas["S"].Value
	require.Len(t, choice.OneOf, 3)
	require.Equal(t, []any{"a"}, choice.OneOf[0].Value.Enum)
	require.Equal(t, []any{"b"}, choice.OneOf[1].Value.Enum)
	require.Len(t, choice.OneOf[2].Value.Enum, 1)
	require.Nil(t, choice.OneOf[2].Value.Enum[0])
	require.NoError(t, choice.VisitJSON("a"))
	require.NoError(t, choice.VisitJSON("b"))
	require.NoError(t, choice.VisitJSON(nil))
	require.Error(t, choice.VisitJSON("c"))
}

func TestWrite_EnumValueTypesAndOrder(t *testing.T) {
	doc := componentDoc(&openapi3.Schema{
		Enum: []any{"z", "true", 2, true, 1.5, nil, json.Number("3"), "null"},
	})
	raw, err := MarshalYAML(doc)
	require.NoError(t, err)
	text := string(raw)
	enumIdx := strings.Index(text, "enum:")
	require.Greater(t, enumIdx, 0)
	body := text[enumIdx:]
	require.Contains(t, body, "- z")
	require.Contains(t, body, "- \"true\"")
	require.Contains(t, body, "- 2")
	require.Contains(t, body, "- true")
	require.Contains(t, body, "- 1.5")
	require.Contains(t, body, "- null")
	require.Contains(t, body, "- 3")
	require.Contains(t, body, "- \"null\"")
	z := strings.Index(body, "- z")
	quotedTrue := strings.Index(body, "- \"true\"")
	two := strings.Index(body, "- 2")
	boolTrue := strings.Index(body, "\n        - true\n")
	if boolTrue < 0 {
		boolTrue = strings.Index(body, "- true")
	}
	onePointFive := strings.Index(body, "- 1.5")
	nullVal := strings.Index(body, "- null")
	three := strings.Index(body, "- 3")
	quotedNull := strings.Index(body, "- \"null\"")
	require.Less(t, z, quotedTrue)
	require.Less(t, quotedTrue, two)
	require.Less(t, two, boolTrue)
	require.Less(t, boolTrue, onePointFive)
	require.Less(t, onePointFive, nullVal)
	require.Less(t, nullVal, three)
	require.Less(t, three, quotedNull)
}

func TestConvert_MultiTypeOuterAnyOfNullNormalizesNestedType30(t *testing.T) {
	t.Run("type array without null", func(t *testing.T) {
		got, raw := convertComponent(t, &openapi3.Schema{
			Type: &openapi3.Types{"string", "integer"},
			AnyOf: openapi3.SchemaRefs{
				{Value: &openapi3.Schema{Type: &openapi3.Types{"string"}}},
				{Value: &openapi3.Schema{Type: &openapi3.Types{openapi3.TypeNull}}},
			},
		}, Version303)
		requireValidOpenAPI30Types(t, got)
		loaded := loadedComponent(t, raw)
		requireValidOpenAPI30Types(t, loaded)
		// Outer [string, integer] is intersected with the remaining {type: string} branch.
		requireVisitJSON(t, loaded, []any{"a"}, []any{true, float64(1), nil})
	})
	t.Run("type array includes null nests the converted union", func(t *testing.T) {
		got, raw := convertComponent(t, &openapi3.Schema{
			Type: &openapi3.Types{"string", "integer", openapi3.TypeNull},
			AnyOf: openapi3.SchemaRefs{
				{Value: &openapi3.Schema{Type: &openapi3.Types{"string"}}},
				{Value: &openapi3.Schema{Type: &openapi3.Types{openapi3.TypeNull}}},
			},
		}, Version303)
		requireValidOpenAPI30Types(t, got)
		loaded := loadedComponent(t, raw)
		requireValidOpenAPI30Types(t, loaded)
		requireVisitJSON(t, loaded, []any{"a", nil}, []any{true, float64(1)})
	})
}

func TestConvert_CompositeEnumEqualsDoesNotPanic30(t *testing.T) {
	t.Run("equal object enum", func(t *testing.T) {
		entry := map[string]any{"id": 1}
		got, raw := convertComponent(t, &openapi3.Schema{
			Enum: []any{entry},
			AnyOf: openapi3.SchemaRefs{
				{Value: &openapi3.Schema{
					Type: &openapi3.Types{"object"},
					Enum: []any{map[string]any{"id": 1}},
				}},
				{Value: &openapi3.Schema{Type: &openapi3.Types{openapi3.TypeNull}}},
			},
		}, Version303)
		requireValidOpenAPI30Types(t, got)
		loaded := loadedComponent(t, raw)
		requireVisitJSON(t, loaded,
			[]any{map[string]any{"id": float64(1)}},
			[]any{map[string]any{"id": float64(2)}, "x", nil},
		)
	})
	t.Run("differing object enum", func(t *testing.T) {
		got, raw := convertComponent(t, &openapi3.Schema{
			Enum: []any{map[string]any{"id": 1}},
			AnyOf: openapi3.SchemaRefs{
				{Value: &openapi3.Schema{
					Type: &openapi3.Types{"object"},
					Enum: []any{map[string]any{"id": 2}},
				}},
				{Value: &openapi3.Schema{Type: &openapi3.Types{openapi3.TypeNull}}},
			},
		}, Version303)
		requireValidOpenAPI30Types(t, got)
		loaded := loadedComponent(t, raw)
		require.Error(t, loaded.VisitJSON(map[string]any{"id": float64(1)}))
		require.Error(t, loaded.VisitJSON(map[string]any{"id": float64(2)}))
	})
	t.Run("equal array enum", func(t *testing.T) {
		got, raw := convertComponent(t, &openapi3.Schema{
			Enum: []any{[]any{1, 2}},
			AnyOf: openapi3.SchemaRefs{
				{Value: &openapi3.Schema{
					Type:  &openapi3.Types{"array"},
					Items: &openapi3.SchemaRef{Value: &openapi3.Schema{Type: &openapi3.Types{"integer"}}},
					Enum:  []any{[]any{1, 2}},
				}},
				{Value: &openapi3.Schema{Type: &openapi3.Types{openapi3.TypeNull}}},
			},
		}, Version303)
		requireValidOpenAPI30Types(t, got)
		loaded := loadedComponent(t, raw)
		requireVisitJSON(t, loaded,
			[]any{[]any{float64(1), float64(2)}},
			[]any{[]any{float64(1)}, "x", nil},
		)
	})
	t.Run("differing array enum", func(t *testing.T) {
		got, raw := convertComponent(t, &openapi3.Schema{
			Enum: []any{[]any{1, 2}},
			AnyOf: openapi3.SchemaRefs{
				{Value: &openapi3.Schema{
					Type:  &openapi3.Types{"array"},
					Items: &openapi3.SchemaRef{Value: &openapi3.Schema{Type: &openapi3.Types{"integer"}}},
					Enum:  []any{[]any{3, 4}},
				}},
				{Value: &openapi3.Schema{Type: &openapi3.Types{openapi3.TypeNull}}},
			},
		}, Version303)
		requireValidOpenAPI30Types(t, got)
		loaded := loadedComponent(t, raw)
		require.Error(t, loaded.VisitJSON([]any{float64(1), float64(2)}))
		require.Error(t, loaded.VisitJSON([]any{float64(3), float64(4)}))
	})
}

func TestWrite_NotPreservesMinLength30(t *testing.T) {
	got, raw := convertComponent(t, &openapi3.Schema{
		Type: &openapi3.Types{"string"},
		Not: &openapi3.SchemaRef{Value: &openapi3.Schema{
			Type:      &openapi3.Types{"string"},
			MinLength: 1,
		}},
	}, Version303)
	requireValidOpenAPI30Types(t, got)
	require.Contains(t, string(raw), "minLength: 1")
	loaded := loadedComponent(t, raw)
	requireVisitJSON(t, loaded, []any{""}, []any{"a"})
}

func TestWrite_SchemaValidationKeywords30(t *testing.T) {
	maxLen := uint64(10)
	maxItems := uint64(4)
	maxProps := uint64(3)
	multiple := 2.0
	got, raw := convertComponent(t, &openapi3.Schema{
		Title:       "Limits",
		Type:        &openapi3.Types{"object"},
		MinLength:   1,
		MaxLength:   &maxLen,
		MultipleOf:  &multiple,
		MinItems:    2,
		MaxItems:    &maxItems,
		UniqueItems: true,
		MinProps:    1,
		MaxProps:    &maxProps,
		Properties: openapi3.Schemas{
			"n": {Value: &openapi3.Schema{Type: &openapi3.Types{"integer"}}},
		},
	}, Version303)
	requireValidOpenAPI30Types(t, got)
	text := string(raw)
	for _, want := range []string{
		"title: Limits",
		"minLength: 1",
		"maxLength: 10",
		"multipleOf: 2",
		"minItems: 2",
		"maxItems: 4",
		"uniqueItems: true",
		"minProperties: 1",
		"maxProperties: 3",
	} {
		require.Contains(t, text, want)
	}
	loaded := loadedComponent(t, raw)
	requireVisitJSON(t, loaded,
		[]any{map[string]any{"n": float64(1)}},
		[]any{map[string]any{}, "x"},
	)
}

func TestConvert_TypedAllOfRefKeepsNullUnion30(t *testing.T) {
	doc := componentDoc(&openapi3.Schema{
		AnyOf: openapi3.SchemaRefs{
			{Value: &openapi3.Schema{
				Type:  &openapi3.Types{"string"},
				AllOf: openapi3.SchemaRefs{{Ref: "#/components/schemas/Code"}},
			}},
			{Value: &openapi3.Schema{Type: &openapi3.Types{openapi3.TypeNull}}},
		},
	})
	doc.Components.Schemas["Code"] = &openapi3.SchemaRef{Value: &openapi3.Schema{
		Type: &openapi3.Types{"string"},
	}}
	got := convertDocument(doc, Version303)
	raw, err := MarshalYAML(got)
	require.NoError(t, err)
	s := got.Components.Schemas["S"].Value
	requireValidOpenAPI30Types(t, s)
	require.Len(t, s.AnyOf, 2)
	require.True(t, isNullSchemaRef(s.AnyOf[1]))
	loaded := loadedComponent(t, raw)
	requireVisitJSON(t, loaded, []any{"a", nil}, []any{float64(1), true})
}

func TestConvert_EnumExcludingNullKeepsNullUnion30(t *testing.T) {
	got, raw := convertComponent(t, &openapi3.Schema{
		AnyOf: openapi3.SchemaRefs{
			{Value: &openapi3.Schema{Type: &openapi3.Types{"string"}, Enum: []any{"a"}}},
			{Value: &openapi3.Schema{Type: &openapi3.Types{openapi3.TypeNull}}},
		},
	}, Version303)
	requireValidOpenAPI30Types(t, got)
	require.Len(t, got.AnyOf, 2)
	require.True(t, isNullSchemaRef(got.AnyOf[1]))
	loaded := loadedComponent(t, raw)
	requireVisitJSON(t, loaded, []any{"a", nil}, []any{"b", float64(1)})
}

func TestWrite_IntegerEnumPreservesLargeValues30(t *testing.T) {
	const (
		beyondFloat = int64(9007199254740993)
		maxUint64   = uint64(18446744073709551615)
	)
	got, raw := convertComponent(t, &openapi3.Schema{
		Type: &openapi3.Types{"integer"},
		Enum: []any{beyondFloat, maxUint64},
	}, Version303)
	requireValidOpenAPI30Types(t, got)
	text := string(raw)
	require.Contains(t, text, "9007199254740993")
	require.NotContains(t, text, "9007199254740992")
	require.Contains(t, text, "18446744073709551615")
	loaded := loadedComponent(t, raw)
	requireValidOpenAPI30Types(t, loaded)
	var decoded struct {
		Components struct {
			Schemas map[string]struct {
				Enum []any `yaml:"enum"`
			} `yaml:"schemas"`
		} `yaml:"components"`
	}
	require.NoError(t, yaml.Unmarshal(raw, &decoded))
	enum := decoded.Components.Schemas["S"].Enum
	require.Len(t, enum, 2)
	require.Equal(t, "9007199254740993", enumNumberLiteral(enum[0]))
	require.Equal(t, "18446744073709551615", enumNumberLiteral(enum[1]))
	requireVisitJSON(t, loaded,
		[]any{json.Number("9007199254740993"), json.Number("18446744073709551615")},
		[]any{float64(0), "x"},
	)
}

func TestConvert_BareRefNullAnyOfKeepsNullability30(t *testing.T) {
	doc := componentDoc(&openapi3.Schema{
		AnyOf: openapi3.SchemaRefs{
			{Ref: "#/components/schemas/Foo"},
			{Value: &openapi3.Schema{Type: &openapi3.Types{openapi3.TypeNull}}},
		},
	})
	doc.Components.Schemas["Foo"] = &openapi3.SchemaRef{Value: &openapi3.Schema{
		Type:     &openapi3.Types{"object"},
		Required: []string{"id"},
		Properties: openapi3.Schemas{
			"id": {Value: &openapi3.Schema{Type: &openapi3.Types{"integer"}}},
		},
	}}
	got := convertDocument(doc, Version303)
	raw, err := MarshalYAML(got)
	require.NoError(t, err)
	s := got.Components.Schemas["S"].Value
	requireValidOpenAPI30Types(t, s)
	require.Empty(t, got.Components.Schemas["S"].Ref)
	require.Len(t, s.AnyOf, 2)
	require.Equal(t, "#/components/schemas/Foo", s.AnyOf[0].Ref)
	require.True(t, isNullSchemaRef(s.AnyOf[1]))
	loaded := loadedComponent(t, raw)
	require.NotNil(t, loaded.AnyOf[0].Value, "reloaded $ref must resolve")
	requireVisitJSON(t, loaded,
		[]any{map[string]any{"id": float64(1)}, nil},
		[]any{map[string]any{}, "x", float64(1)},
	)
}

func TestConvert_InheritedTypeArrayCombinatorNormalizes30(t *testing.T) {
	got, raw := convertComponent(t, &openapi3.Schema{
		Type: &openapi3.Types{"string", openapi3.TypeNull},
		AnyOf: openapi3.SchemaRefs{
			{Value: &openapi3.Schema{
				OneOf: openapi3.SchemaRefs{
					{Value: &openapi3.Schema{Type: &openapi3.Types{"string"}, Enum: []any{"a"}}},
					{Value: &openapi3.Schema{Type: &openapi3.Types{"string"}, Enum: []any{"b"}}},
				},
			}},
			{Value: &openapi3.Schema{Type: &openapi3.Types{openapi3.TypeNull}}},
		},
	}, Version303)
	requireValidOpenAPI30Types(t, got)
	loaded := loadedComponent(t, raw)
	requireValidOpenAPI30Types(t, loaded)
	requireVisitJSON(t, loaded, []any{"a", "b", nil}, []any{"c", float64(1), true})
}

func TestConvert_OuterCombinatorsStayOutsideNullableUnion30(t *testing.T) {
	t.Run("allOf type string rejects null", func(t *testing.T) {
		got, raw := convertComponent(t, &openapi3.Schema{
			AllOf: openapi3.SchemaRefs{
				{Value: &openapi3.Schema{Type: &openapi3.Types{"string"}}},
			},
			AnyOf: openapi3.SchemaRefs{
				{Value: &openapi3.Schema{Type: &openapi3.Types{"string"}}},
				{Value: &openapi3.Schema{Type: &openapi3.Types{openapi3.TypeNull}}},
			},
		}, Version303)
		requireValidOpenAPI30Types(t, got)
		loaded := loadedComponent(t, raw)
		requireValidOpenAPI30Types(t, loaded)
		requireVisitJSON(t, loaded, []any{"hello"}, []any{nil, float64(1), true})
	})
	t.Run("oneOf type string rejects null", func(t *testing.T) {
		got, raw := convertComponent(t, &openapi3.Schema{
			OneOf: openapi3.SchemaRefs{
				{Value: &openapi3.Schema{Type: &openapi3.Types{"string"}}},
			},
			AnyOf: openapi3.SchemaRefs{
				{Value: &openapi3.Schema{Type: &openapi3.Types{"string"}}},
				{Value: &openapi3.Schema{Type: &openapi3.Types{openapi3.TypeNull}}},
			},
		}, Version303)
		requireValidOpenAPI30Types(t, got)
		loaded := loadedComponent(t, raw)
		requireValidOpenAPI30Types(t, loaded)
		requireVisitJSON(t, loaded, []any{"hello"}, []any{nil, float64(1), true})
	})
	t.Run("not type null rejects null", func(t *testing.T) {
		got, raw := convertComponent(t, &openapi3.Schema{
			Not: &openapi3.SchemaRef{Value: &openapi3.Schema{Type: &openapi3.Types{openapi3.TypeNull}}},
			AnyOf: openapi3.SchemaRefs{
				{Value: &openapi3.Schema{Type: &openapi3.Types{"string"}}},
				{Value: &openapi3.Schema{Type: &openapi3.Types{openapi3.TypeNull}}},
			},
		}, Version303)
		requireValidOpenAPI30Types(t, got)
		loaded := loadedComponent(t, raw)
		requireValidOpenAPI30Types(t, loaded)
		requireVisitJSON(t, loaded, []any{"hello"}, []any{nil, float64(1), true})
	})
	t.Run("allOf nullable admits null", func(t *testing.T) {
		got, raw := convertComponent(t, &openapi3.Schema{
			AllOf: openapi3.SchemaRefs{
				{Value: &openapi3.Schema{Type: &openapi3.Types{"string", openapi3.TypeNull}}},
			},
			AnyOf: openapi3.SchemaRefs{
				{Value: &openapi3.Schema{Type: &openapi3.Types{"string"}}},
				{Value: &openapi3.Schema{Type: &openapi3.Types{openapi3.TypeNull}}},
			},
		}, Version303)
		requireValidOpenAPI30Types(t, got)
		loaded := loadedComponent(t, raw)
		requireValidOpenAPI30Types(t, loaded)
		requireVisitJSON(t, loaded, []any{"hello", nil}, []any{float64(1), true})
	})
}

func TestConvert_WrapUnwrappedAnyOfStripsNullWhenDisallowed30(t *testing.T) {
	t.Run("allowNull false multi-type", func(t *testing.T) {
		got, raw := convertComponent(t, &openapi3.Schema{
			Type:      &openapi3.Types{"string", "integer", openapi3.TypeNull},
			Enum:      []any{"hello"},
			MinLength: 5,
			AnyOf: openapi3.SchemaRefs{
				{Value: &openapi3.Schema{Type: &openapi3.Types{"string"}, MinLength: 1}},
				{Value: &openapi3.Schema{Type: &openapi3.Types{openapi3.TypeNull}}},
			},
		}, Version303)
		requireValidOpenAPI30Types(t, got)
		loaded := loadedComponent(t, raw)
		requireValidOpenAPI30Types(t, loaded)
		requireVisitJSON(t, loaded, []any{"hello"}, []any{nil, "hi", float64(1), true})
	})
	t.Run("allowNull true multi-type", func(t *testing.T) {
		got, raw := convertComponent(t, &openapi3.Schema{
			Type:      &openapi3.Types{"string", "integer", openapi3.TypeNull},
			MinLength: 5,
			AnyOf: openapi3.SchemaRefs{
				{Value: &openapi3.Schema{Type: &openapi3.Types{"string"}, MinLength: 1}},
				{Value: &openapi3.Schema{Type: &openapi3.Types{openapi3.TypeNull}}},
			},
		}, Version303)
		requireValidOpenAPI30Types(t, got)
		loaded := loadedComponent(t, raw)
		requireValidOpenAPI30Types(t, loaded)
		requireVisitJSON(t, loaded, []any{"hello", nil}, []any{"hi", true})
	})
}

func TestConvert_WrapUnwrappedAnyOfNullOnlyTypeUnsatisfiable30(t *testing.T) {
	got, raw := convertComponent(t, &openapi3.Schema{
		Type: &openapi3.Types{openapi3.TypeNull},
		Enum: []any{"hello"},
		AnyOf: openapi3.SchemaRefs{
			{Value: &openapi3.Schema{Type: &openapi3.Types{"string"}}},
			{Value: &openapi3.Schema{Type: &openapi3.Types{openapi3.TypeNull}}},
		},
	}, Version303)
	requireValidOpenAPI30Types(t, got)
	loaded := loadedComponent(t, raw)
	requireValidOpenAPI30Types(t, loaded)
	requireVisitJSON(t, loaded, nil, []any{"hello", nil, 1, true, map[string]any{}, []any{}})
}

func TestWrite_OutOfRangeIntegerEnumReloads30(t *testing.T) {
	const (
		overMaxUint64 = "18446744073709551616"
		belowMinInt64 = "-9223372036854775809"
	)
	got, raw := convertComponent(t, &openapi3.Schema{
		Type: &openapi3.Types{"number"},
		Enum: []any{json.Number(overMaxUint64), json.Number(belowMinInt64)},
	}, Version303)
	requireValidOpenAPI30Types(t, got)
	text := string(raw)
	require.Contains(t, text, overMaxUint64)
	require.Contains(t, text, belowMinInt64)
	require.NotContains(t, text, "!!int "+overMaxUint64)
	require.NotContains(t, text, "!!int "+belowMinInt64)
	loaded := loadedComponent(t, raw)
	requireValidOpenAPI30Types(t, loaded)
	var decoded any
	require.NoError(t, yaml.Unmarshal(raw, &decoded), "yaml.v3 must decode the out-of-range enum literals")
	requireVisitJSON(t, loaded,
		[]any{json.Number(overMaxUint64), json.Number(belowMinInt64), float64(18446744073709551616), float64(-9223372036854775809)},
		[]any{float64(0), "x", nil},
	)
}

func TestWrite_UnrepresentableIntegerEnumErrors(t *testing.T) {
	huge := json.Number("1" + strings.Repeat("0", 309))
	schema := &openapi3.Schema{
		Type: &openapi3.Types{"number"},
		Enum: []any{huge},
	}

	t.Run("component schema", func(t *testing.T) {
		doc := componentDoc(schema)
		_, err := MarshalYAML(doc)
		require.Error(t, err)
		require.Contains(t, err.Error(), string(huge))
		require.Contains(t, err.Error(), "YAML")
	})

	t.Run("parameter schema", func(t *testing.T) {
		doc := emptyDocument()
		desc := "OK"
		doc.Paths.Set("/x", &openapi3.PathItem{
			Get: &openapi3.Operation{
				Parameters: openapi3.Parameters{
					{Value: &openapi3.Parameter{
						Name: "n",
						In:   openapi3.ParameterInQuery,
						Schema: &openapi3.SchemaRef{
							Value: &openapi3.Schema{
								Type: &openapi3.Types{"number"},
								Enum: []any{huge},
							},
						},
					}},
				},
				Responses: openapi3.NewResponses(),
			},
		})
		doc.Paths.Value("/x").Get.Responses.Set("200", &openapi3.ResponseRef{
			Value: &openapi3.Response{Description: &desc},
		})
		_, err := MarshalYAML(doc)
		require.Error(t, err)
		require.Contains(t, err.Error(), string(huge))
	})

	t.Run("WriteDocument writes no file", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "out.yaml")
		err := WriteDocument(componentDoc(schema), path)
		require.Error(t, err)
		require.Contains(t, err.Error(), string(huge))
		_, statErr := os.Stat(path)
		require.Error(t, statErr)
		require.True(t, os.IsNotExist(statErr))
	})

	hugeParam := &openapi3.Parameter{
		Name: "n",
		In:   openapi3.ParameterInQuery,
		Schema: &openapi3.SchemaRef{
			Value: &openapi3.Schema{
				Type: &openapi3.Types{"number"},
				Enum: []any{huge},
			},
		},
	}
	okOp := func(id string) *openapi3.Operation {
		desc := "OK"
		return &openapi3.Operation{
			OperationID: id,
			Responses: openapi3.NewResponses(openapi3.WithStatus(200, &openapi3.ResponseRef{
				Value: &openapi3.Response{Description: &desc},
			})),
		}
	}
	callbackWithHugeParam := func() *openapi3.Callback {
		return openapi3.NewCallback(openapi3.WithCallback("{$url}", &openapi3.PathItem{
			Post: &openapi3.Operation{
				OperationID: "cb",
				Parameters:  openapi3.Parameters{{Value: hugeParam}},
				Responses: openapi3.NewResponses(openapi3.WithStatus(200, &openapi3.ResponseRef{
					Value: &openapi3.Response{Description: strPtr("ok")},
				})),
			},
		}))
	}

	t.Run("component callback parameter schema", func(t *testing.T) {
		doc := emptyDocument()
		doc.Paths.Set("/x", &openapi3.PathItem{Get: okOp("getX")})
		doc.Components.Callbacks = openapi3.Callbacks{
			"OnEvent": {Value: callbackWithHugeParam()},
		}
		_, err := MarshalYAML(doc)
		require.Error(t, err)
		require.Contains(t, err.Error(), string(huge))
		require.Contains(t, err.Error(), "YAML")
	})

	t.Run("inline operation callback parameter schema", func(t *testing.T) {
		doc := emptyDocument()
		op := okOp("getX")
		op.Callbacks = openapi3.Callbacks{
			"OnEvent": {Value: callbackWithHugeParam()},
		}
		doc.Paths.Set("/x", &openapi3.PathItem{Get: op})
		_, err := MarshalYAML(doc)
		require.Error(t, err)
		require.Contains(t, err.Error(), string(huge))
		require.Contains(t, err.Error(), "YAML")
	})

	t.Run("callback path item ref ignores cached unrepresentable enum", func(t *testing.T) {
		item := &openapi3.PathItem{
			Ref: "#/paths/~1x",
			Get: &openapi3.Operation{
				OperationID: "cached",
				Parameters:  openapi3.Parameters{{Value: hugeParam}},
				Responses: openapi3.NewResponses(openapi3.WithStatus(200, &openapi3.ResponseRef{
					Value: &openapi3.Response{Description: strPtr("ok")},
				})),
			},
		}
		doc := emptyDocument()
		op := okOp("getX")
		op.Callbacks = openapi3.Callbacks{
			"OnEvent": {Value: openapi3.NewCallback(openapi3.WithCallback("{$url}", item))},
		}
		doc.Paths.Set("/x", &openapi3.PathItem{Get: op})
		raw, err := MarshalYAML(doc)
		require.NoError(t, err)
		text := string(raw)
		require.Contains(t, text, "$ref:")
		require.NotContains(t, text, string(huge))
	})
}

func TestConvert_OperationAndNestedCallbacks(t *testing.T) {
	callbackSchema := func(t *testing.T, op *openapi3.Operation, expr string) *openapi3.Schema {
		t.Helper()
		require.NotNil(t, op)
		item := op.Callbacks["onEvent"].Value.Value(expr)
		require.NotNil(t, item)
		require.NotNil(t, item.Post)
		require.NotNil(t, item.Post.RequestBody)
		mt := item.Post.RequestBody.Value.Content["application/json"]
		require.NotNil(t, mt)
		require.NotNil(t, mt.Schema)
		require.NotNil(t, mt.Schema.Value)
		return mt.Schema.Value
	}
	nestedSchema := func(t *testing.T, op *openapi3.Operation, expr, nestedExpr string) *openapi3.Schema {
		t.Helper()
		item := op.Callbacks["onEvent"].Value.Value(expr)
		return callbackSchema(t, item.Post, nestedExpr)
	}

	t.Run("3.0 nullable to 3.1.1", func(t *testing.T) {
		const src = `
openapi: 3.0.3
info:
  title: Hooks
  version: 1.0.0
paths:
  /hook:
    post:
      operationId: hook
      callbacks:
        onEvent:
          '{$request.body#/url}':
            post:
              operationId: onEventCb
              requestBody:
                content:
                  application/json:
                    schema:
                      type: string
                      nullable: true
              callbacks:
                onEvent:
                  '{$request.body#/nested}':
                    post:
                      operationId: nestedCb
                      requestBody:
                        content:
                          application/json:
                            schema:
                              type: integer
                              nullable: true
                      responses:
                        '200':
                          description: ok
              responses:
                '200':
                  description: ok
      responses:
        '200':
          description: ok
components:
  callbacks:
    OnEvent:
      '{$request.body#/url}':
        post:
          operationId: componentCb
          requestBody:
            content:
              application/json:
                schema:
                  type: boolean
                  nullable: true
          callbacks:
            onEvent:
              '{$request.body#/nested}':
                post:
                  operationId: componentNestedCb
                  requestBody:
                    content:
                      application/json:
                        schema:
                          type: number
                          nullable: true
                  responses:
                    '200':
                      description: ok
          responses:
            '200':
              description: ok
`
		doc, err := openapi3.NewLoader().LoadFromData([]byte(src))
		require.NoError(t, err)
		require.NoError(t, doc.Validate(context.Background()))

		got := convertDocument(doc, Version311)
		require.Equal(t, Version311, got.OpenAPI)
		inline := callbackSchema(t, got.Paths.Value("/hook").Post, "{$request.body#/url}")
		require.False(t, inline.Nullable)
		require.Equal(t, []string{"string", openapi3.TypeNull}, inline.Type.Slice())
		nested := nestedSchema(t, got.Paths.Value("/hook").Post, "{$request.body#/url}", "{$request.body#/nested}")
		require.False(t, nested.Nullable)
		require.Equal(t, []string{"integer", openapi3.TypeNull}, nested.Type.Slice())

		compCB := &openapi3.Operation{Callbacks: openapi3.Callbacks{"onEvent": got.Components.Callbacks["OnEvent"]}}
		comp := callbackSchema(t, compCB, "{$request.body#/url}")
		require.False(t, comp.Nullable)
		require.Equal(t, []string{"boolean", openapi3.TypeNull}, comp.Type.Slice())
		compNested := nestedSchema(t, compCB, "{$request.body#/url}", "{$request.body#/nested}")
		require.False(t, compNested.Nullable)
		require.Equal(t, []string{"number", openapi3.TypeNull}, compNested.Type.Slice())

		raw, err := MarshalYAML(got)
		require.NoError(t, err)
		text := string(raw)
		require.Contains(t, text, "openapi: 3.1.1")
		require.NotContains(t, text, "nullable:")
		loaded, err := openapi3.NewLoader().LoadFromData(raw)
		require.NoError(t, err)
		require.NoError(t, loaded.Validate(context.Background()))
		loadedInline := callbackSchema(t, loaded.Paths.Value("/hook").Post, "{$request.body#/url}")
		require.Equal(t, []string{"string", openapi3.TypeNull}, loadedInline.Type.Slice())
		loadedNested := nestedSchema(t, loaded.Paths.Value("/hook").Post, "{$request.body#/url}", "{$request.body#/nested}")
		require.Equal(t, []string{"integer", openapi3.TypeNull}, loadedNested.Type.Slice())
	})

	t.Run("3.1 type array to 3.0.3", func(t *testing.T) {
		const src = `
openapi: 3.1.1
info:
  title: Hooks
  version: 1.0.0
paths:
  /hook:
    post:
      operationId: hook
      callbacks:
        onEvent:
          '{$request.body#/url}':
            post:
              operationId: onEventCb
              requestBody:
                content:
                  application/json:
                    schema:
                      type:
                        - string
                        - "null"
              callbacks:
                onEvent:
                  '{$request.body#/nested}':
                    post:
                      operationId: nestedCb
                      requestBody:
                        content:
                          application/json:
                            schema:
                              type:
                                - integer
                                - "null"
                      responses:
                        '200':
                          description: ok
              responses:
                '200':
                  description: ok
      responses:
        '200':
          description: ok
components:
  callbacks:
    OnEvent:
      '{$request.body#/url}':
        post:
          operationId: componentCb
          requestBody:
            content:
              application/json:
                schema:
                  type:
                    - boolean
                    - "null"
          callbacks:
            onEvent:
              '{$request.body#/nested}':
                post:
                  operationId: componentNestedCb
                  requestBody:
                    content:
                      application/json:
                        schema:
                          type:
                            - number
                            - "null"
                  responses:
                    '200':
                      description: ok
          responses:
            '200':
              description: ok
`
		doc, err := openapi3.NewLoader().LoadFromData([]byte(src))
		require.NoError(t, err)
		require.NoError(t, doc.Validate(context.Background()))

		got := convertDocument(doc, Version303)
		require.Equal(t, Version303, got.OpenAPI)
		inline := callbackSchema(t, got.Paths.Value("/hook").Post, "{$request.body#/url}")
		requireValidOpenAPI30Types(t, inline)
		require.True(t, inline.Type.Is("string"))
		require.True(t, inline.Nullable)
		nested := nestedSchema(t, got.Paths.Value("/hook").Post, "{$request.body#/url}", "{$request.body#/nested}")
		requireValidOpenAPI30Types(t, nested)
		require.True(t, nested.Type.Is("integer"))
		require.True(t, nested.Nullable)

		compCB := &openapi3.Operation{Callbacks: openapi3.Callbacks{"onEvent": got.Components.Callbacks["OnEvent"]}}
		comp := callbackSchema(t, compCB, "{$request.body#/url}")
		requireValidOpenAPI30Types(t, comp)
		require.True(t, comp.Type.Is("boolean"))
		require.True(t, comp.Nullable)
		compNested := nestedSchema(t, compCB, "{$request.body#/url}", "{$request.body#/nested}")
		requireValidOpenAPI30Types(t, compNested)
		require.True(t, compNested.Type.Is("number"))
		require.True(t, compNested.Nullable)

		raw, err := MarshalYAML(got)
		require.NoError(t, err)
		text := string(raw)
		require.Contains(t, text, "openapi: 3.0.3")
		require.Contains(t, text, "nullable: true")
		loaded, err := openapi3.NewLoader().LoadFromData(raw)
		require.NoError(t, err)
		require.NoError(t, loaded.Validate(context.Background()))
		loadedInline := callbackSchema(t, loaded.Paths.Value("/hook").Post, "{$request.body#/url}")
		require.True(t, loadedInline.Type.Is("string"))
		require.True(t, loadedInline.Nullable)
		loadedNested := nestedSchema(t, loaded.Paths.Value("/hook").Post, "{$request.body#/url}", "{$request.body#/nested}")
		require.True(t, loadedNested.Type.Is("integer"))
		require.True(t, loadedNested.Nullable)
	})
}

func TestConvert_TypedNullableNotKeepsBindingOnNull31(t *testing.T) {
	t.Run("not enum null stays on typed schema", func(t *testing.T) {
		got, raw := convertComponent(t, &openapi3.Schema{
			Type:     &openapi3.Types{"string"},
			Nullable: true,
			Not:      &openapi3.SchemaRef{Value: &openapi3.Schema{Enum: []any{nil}}},
		}, Version311)
		require.Empty(t, got.AnyOf)
		require.NotNil(t, got.Not)
		require.Equal(t, []string{"string", openapi3.TypeNull}, got.Type.Slice())
		require.NotContains(t, string(raw), "anyOf:")
		loaded := loadedComponent(t, raw)
		require.Empty(t, loaded.AnyOf)
		require.NotNil(t, loaded.Not)
		require.Equal(t, []string{"string", openapi3.TypeNull}, loaded.Type.Slice())
		// kin-openapi admits null when type includes null before applying not;
		// the structural checks above are what distinguish this from wrapping
		// not inside one anyOf branch beside an unrestricted null alternative.
		requireVisitJSON(t, loaded, []any{"hello"}, []any{float64(1), true})
	})
	t.Run("not minLength 5 admits null rejects long strings", func(t *testing.T) {
		got, raw := convertComponent(t, &openapi3.Schema{
			Type:     &openapi3.Types{"string"},
			Nullable: true,
			Not:      &openapi3.SchemaRef{Value: &openapi3.Schema{MinLength: 5}},
		}, Version311)
		require.Empty(t, got.AnyOf)
		require.NotNil(t, got.Not)
		require.Equal(t, []string{"string", openapi3.TypeNull}, got.Type.Slice())
		loaded := loadedComponent(t, raw)
		requireVisitJSON(t, loaded, []any{nil, "ab"}, []any{"abcde", "hello", float64(1)})
	})
	t.Run("untyped not stays unwrapped", func(t *testing.T) {
		got, raw := convertComponent(t, &openapi3.Schema{
			Nullable: true,
			Not:      &openapi3.SchemaRef{Value: &openapi3.Schema{Enum: []any{nil}}},
		}, Version311)
		require.Empty(t, got.AnyOf)
		require.NotNil(t, got.Not)
		require.Nil(t, got.Type)
		loaded := loadedComponent(t, raw)
		requireVisitJSON(t, loaded, []any{"hello", float64(1)}, []any{nil})
	})
}

func enumNumberLiteral(v any) string {
	switch x := v.(type) {
	case int:
		return strconv.FormatInt(int64(x), 10)
	case int8:
		return strconv.FormatInt(int64(x), 10)
	case int16:
		return strconv.FormatInt(int64(x), 10)
	case int32:
		return strconv.FormatInt(int64(x), 10)
	case int64:
		return strconv.FormatInt(x, 10)
	case uint:
		return strconv.FormatUint(uint64(x), 10)
	case uint8:
		return strconv.FormatUint(uint64(x), 10)
	case uint16:
		return strconv.FormatUint(uint64(x), 10)
	case uint32:
		return strconv.FormatUint(uint64(x), 10)
	case uint64:
		return strconv.FormatUint(x, 10)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case json.Number:
		return x.String()
	default:
		return fmt.Sprint(v)
	}
}

func loadedComponent(t *testing.T, raw []byte) *openapi3.Schema {
	t.Helper()
	loaded, err := openapi3.NewLoader().LoadFromData(raw)
	require.NoError(t, err)
	require.NoError(t, loaded.Validate(context.Background()))
	ref := loaded.Components.Schemas["S"]
	require.NotNil(t, ref)
	require.NotNil(t, ref.Value)
	return ref.Value
}

func requireVisitJSON(t *testing.T, s *openapi3.Schema, accept, reject []any) {
	t.Helper()
	for _, v := range accept {
		require.NoError(t, s.VisitJSON(v), "expected accepted: %#v", v)
	}
	for _, v := range reject {
		require.Error(t, s.VisitJSON(v), "expected rejected: %#v", v)
	}
}

func convertComponent(t *testing.T, s *openapi3.Schema, target string) (*openapi3.Schema, []byte) {
	t.Helper()
	got := convertDocument(componentDoc(s), target)
	raw, err := MarshalYAML(got)
	require.NoError(t, err)
	ref := got.Components.Schemas["S"]
	require.NotNil(t, ref)
	require.NotNil(t, ref.Value)
	return ref.Value, raw
}

func componentDoc(s *openapi3.Schema) *openapi3.T {
	doc := emptyDocument()
	doc.OpenAPI = Version311
	doc.Components.Schemas["S"] = &openapi3.SchemaRef{Value: s}
	desc := "OK"
	doc.Paths.Set("/x", &openapi3.PathItem{
		Get: &openapi3.Operation{
			Responses: openapi3.NewResponses(),
		},
	})
	doc.Paths.Value("/x").Get.Responses.Set("200", &openapi3.ResponseRef{
		Value: &openapi3.Response{
			Description: &desc,
			Content: openapi3.Content{
				"application/json": {Schema: &openapi3.SchemaRef{Ref: "#/components/schemas/S"}},
			},
		},
	})
	return doc
}

func requireValidOpenAPI30Types(t *testing.T, s *openapi3.Schema) {
	t.Helper()
	walkSchema(s, func(schema *openapi3.Schema) {
		if schema == nil || schema.Type == nil {
			return
		}
		require.LessOrEqual(t, len(*schema.Type), 1, "OpenAPI 3.0 type must be a scalar, got %v", *schema.Type)
		if len(*schema.Type) == 1 {
			require.NotEqual(t, openapi3.TypeNull, (*schema.Type)[0], "OpenAPI 3.0 must not emit type: null")
			if (*schema.Type)[0] == openapi3.TypeArray {
				require.NotNil(t, schema.Items, "OpenAPI 3.0 type: array requires items")
			}
		}
	})
}

func requireNullableAnyOf30(t *testing.T, s *openapi3.Schema) *openapi3.Schema {
	t.Helper()
	require.NotNil(t, s)
	require.False(t, s.Nullable)
	require.Empty(t, s.AllOf)
	require.Len(t, s.AnyOf, 2)
	require.True(t, isNullSchemaRef(s.AnyOf[1]), "expected trailing null-enum branch")
	require.NotNil(t, s.AnyOf[0])
	require.NotNil(t, s.AnyOf[0].Value)
	require.Empty(t, s.AnyOf[0].Ref)
	return s.AnyOf[0].Value
}

func arrayAnyOfBranch(t *testing.T, s *openapi3.Schema) *openapi3.Schema {
	t.Helper()
	var found *openapi3.Schema
	walkSchema(s, func(schema *openapi3.Schema) {
		if schema != nil && schema.Type != nil && schema.Type.Is(openapi3.TypeArray) {
			found = schema
		}
	})
	require.NotNil(t, found, "expected type: array branch")
	return found
}

func walkSchema(s *openapi3.Schema, fn func(*openapi3.Schema)) {
	if s == nil {
		return
	}
	fn(s)
	walkSchemaRef(s.Items, fn)
	walkSchemaRef(s.Not, fn)
	for _, r := range s.AllOf {
		walkSchemaRef(r, fn)
	}
	for _, r := range s.AnyOf {
		walkSchemaRef(r, fn)
	}
	for _, r := range s.OneOf {
		walkSchemaRef(r, fn)
	}
	for _, r := range s.Properties {
		walkSchemaRef(r, fn)
	}
	if s.AdditionalProperties.Schema != nil {
		walkSchemaRef(s.AdditionalProperties.Schema, fn)
	}
}

func walkSchemaRef(ref *openapi3.SchemaRef, fn func(*openapi3.Schema)) {
	if ref == nil || ref.Value == nil || ref.Ref != "" {
		return
	}
	walkSchema(ref.Value, fn)
}
