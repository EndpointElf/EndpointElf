package openapi

import (
	"context"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/getkin/kin-openapi/openapi3"
	"github.com/stretchr/testify/require"
)

func TestMerge_Info(t *testing.T) {
	merged, err := MergeFilepaths(
		filepath.Join("testdata", "merge", "info-base.yml"),
		filepath.Join("testdata", "merge", "info-second.yml"),
	)
	require.NoError(t, err)

	expected, err := OpenDocument(filepath.Join("testdata", "merge", "info-expected.yml"))
	require.NoError(t, err)

	require.Equal(t, expected.OpenAPI, merged.OpenAPI)
	require.Equal(t, *expected.Info, *merged.Info)
	require.Equal(t, expected.Tags, merged.Tags)
	require.Equal(t, expected.Servers, merged.Servers)
	require.Equal(t, expected.Security, merged.Security)
}

func TestMergePreserving_EquivalentPathTemplates(t *testing.T) {
	stringParam := func(name string) extract.Param {
		return extract.Param{
			Name:     name,
			In:       extract.InPath,
			Required: true,
			Schema:   &extract.Schema{Type: "string"},
		}
	}
	ok := []extract.Response{{Status: http.StatusOK, Description: "OK"}}

	base := FromSpec(&extract.Spec{
		Title:   "Files",
		Version: "1.0.0",
		Routes: []extract.Route{
			{Method: http.MethodGet, Path: "/files/{id}", Params: []extract.Param{stringParam("id")}, Responses: ok, Summary: "Get file"},
			{Method: http.MethodDelete, Path: "/files/{id}", Params: []extract.Param{stringParam("id")}, Responses: ok},
		},
	})
	base.Paths.Find("/files/{id}").Get.Description = "Hand-written get"

	generated := FromSpec(&extract.Spec{
		Title:   "Files",
		Version: "1.0.0",
		Routes: []extract.Route{
			{Method: http.MethodGet, Path: "/files/{fileID}", Params: []extract.Param{stringParam("fileID")}, Responses: ok},
			{Method: http.MethodPost, Path: "/files/{fileID}", Params: []extract.Param{stringParam("fileID")}, Responses: ok},
			{Method: http.MethodGet, Path: "/files/{fileID}/batches/{batchID}", Params: []extract.Param{stringParam("fileID"), stringParam("batchID")}, Responses: ok},
		},
	})

	merged := MergePreserving(base, generated)
	keys := merged.Paths.Map()
	require.Contains(t, keys, "/files/{fileID}")
	require.NotContains(t, keys, "/files/{id}")
	require.Contains(t, keys, "/files/{fileID}/batches/{batchID}")

	files := keys["/files/{fileID}"]
	require.NotNil(t, files)
	require.NotNil(t, files.Get)
	require.NotNil(t, files.Post)
	require.NotNil(t, files.Delete)
	require.Equal(t, "Get file", files.Get.Summary)
	require.Equal(t, "Hand-written get", files.Get.Description)
	require.Equal(t, []string{"fileID"}, mergePathParamNames(t, files.Get))
	require.Equal(t, []string{"fileID"}, mergePathParamNames(t, files.Post))
	require.Equal(t, []string{"fileID"}, mergePathParamNames(t, files.Delete))

	require.NoError(t, merged.Validate(context.Background()))
}

func mergePathParamNames(t *testing.T, op *openapi3.Operation) []string {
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

func TestMergePreserving_RetainedSchemaNameCollision(t *testing.T) {
	baseUser := &openapi3.Schema{
		Type: &openapi3.Types{openapi3.TypeObject},
		Properties: openapi3.Schemas{
			"name": {Value: openapi3.NewStringSchema()},
		},
		Required: []string{"name"},
	}
	genUser := &openapi3.Schema{
		Type: &openapi3.Types{openapi3.TypeObject},
		Properties: openapi3.Schemas{
			"item":  {Value: openapi3.NewObjectSchema()},
			"error": {Value: openapi3.NewObjectSchema()},
		},
	}
	okDesc := "OK"
	base := &openapi3.T{
		OpenAPI: Version303,
		Info:    &openapi3.Info{Title: "API", Version: "1.0.0"},
		Paths:   openapi3.NewPaths(),
		Components: &openapi3.Components{
			Schemas: openapi3.Schemas{
				"User": {Value: baseUser},
			},
			Parameters: openapi3.ParametersMap{
				"legacyHeader": &openapi3.ParameterRef{
					Value: &openapi3.Parameter{
						Name:     "X-Legacy",
						In:       openapi3.ParameterInHeader,
						Required: true,
						Schema:   &openapi3.SchemaRef{Value: openapi3.NewStringSchema()},
					},
				},
			},
		},
	}
	base.Paths.Set("/legacy", &openapi3.PathItem{
		Parameters: openapi3.Parameters{
			{Ref: "#/components/parameters/legacyHeader"},
		},
		Get: &openapi3.Operation{
			OperationID: "getLegacy",
			Responses: openapi3.NewResponses(
				openapi3.WithStatus(http.StatusOK, &openapi3.ResponseRef{
					Value: &openapi3.Response{
						Description: &okDesc,
						Content: openapi3.Content{
							"application/json": {Schema: &openapi3.SchemaRef{Ref: "#/components/schemas/User"}},
						},
					},
				}),
			),
		},
	})
	generated := &openapi3.T{
		OpenAPI: Version303,
		Info:    &openapi3.Info{Title: "API", Version: "1.0.0"},
		Paths:   openapi3.NewPaths(),
		Components: &openapi3.Components{
			Schemas: openapi3.Schemas{
				"User": {Value: genUser},
			},
		},
	}
	generated.Paths.Set("/item", &openapi3.PathItem{
		Get: &openapi3.Operation{
			OperationID: "getItem",
			Responses: openapi3.NewResponses(
				openapi3.WithStatus(http.StatusOK, &openapi3.ResponseRef{
					Value: &openapi3.Response{
						Description: &okDesc,
						Content: openapi3.Content{
							"application/json": {Schema: &openapi3.SchemaRef{Ref: "#/components/schemas/User"}},
						},
					},
				}),
			),
		},
	})

	merged := MergePreserving(base, generated)
	require.NotNil(t, merged)
	require.NotNil(t, merged.Components)
	require.Contains(t, merged.Components.Schemas, "User")
	require.Contains(t, merged.Components.Parameters, "legacyHeader")

	legacy := merged.Paths.Find("/legacy")
	require.NotNil(t, legacy)
	require.NotNil(t, legacy.Get)
	legacyRef := legacy.Get.Responses.Value("200").Value.Content["application/json"].Schema.Ref
	require.Equal(t, "#/components/schemas/User", legacyRef)
	user := merged.Components.Schemas["User"]
	require.NotNil(t, user)
	require.NotNil(t, user.Value)
	require.Contains(t, user.Value.Properties, "name")
	require.NotContains(t, user.Value.Properties, "item")

	item := merged.Paths.Find("/item")
	require.NotNil(t, item)
	require.NotNil(t, item.Get)
	itemRef := item.Get.Responses.Value("200").Value.Content["application/json"].Schema.Ref
	require.NotEqual(t, "#/components/schemas/User", itemRef)
	require.True(t, strings.HasPrefix(itemRef, "#/components/schemas/"))
	genName := strings.TrimPrefix(itemRef, "#/components/schemas/")
	require.Contains(t, merged.Components.Schemas, genName)
	renamed := merged.Components.Schemas[genName]
	require.NotNil(t, renamed)
	require.NotNil(t, renamed.Value)
	require.Contains(t, renamed.Value.Properties, "item")
	require.Contains(t, renamed.Value.Properties, "error")

	raw, err := MarshalYAML(merged)
	require.NoError(t, err)
	loaded, err := openapi3.NewLoader().LoadFromData(raw)
	require.NoError(t, err)
	require.NoError(t, loaded.Validate(context.Background()))
	require.Equal(t, "#/components/schemas/User", loaded.Paths.Find("/legacy").Get.Responses.Value("200").Value.Content["application/json"].Schema.Ref)
	require.Equal(t, itemRef, loaded.Paths.Find("/item").Get.Responses.Value("200").Value.Content["application/json"].Schema.Ref)
	require.Contains(t, loaded.Components.Schemas["User"].Value.Properties, "name")
	require.Contains(t, loaded.Components.Schemas[genName].Value.Properties, "item")
}

func TestMergePreserving_EquivalentSchemaNoRename(t *testing.T) {
	user := &openapi3.Schema{
		Type: &openapi3.Types{openapi3.TypeObject},
		Properties: openapi3.Schemas{
			"name": {Value: openapi3.NewStringSchema()},
		},
	}
	okDesc := "OK"
	mkDoc := func(path string) *openapi3.T {
		doc := &openapi3.T{
			OpenAPI: Version303,
			Info:    &openapi3.Info{Title: "API", Version: "1.0.0"},
			Paths:   openapi3.NewPaths(),
			Components: &openapi3.Components{
				Schemas: openapi3.Schemas{"User": {Value: user}},
			},
		}
		doc.Paths.Set(path, &openapi3.PathItem{
			Get: &openapi3.Operation{
				OperationID: strings.TrimPrefix(path, "/"),
				Responses: openapi3.NewResponses(
					openapi3.WithStatus(http.StatusOK, &openapi3.ResponseRef{
						Value: &openapi3.Response{
							Description: &okDesc,
							Content: openapi3.Content{
								"application/json": {Schema: &openapi3.SchemaRef{Ref: "#/components/schemas/User"}},
							},
						},
					}),
				),
			},
		})
		return doc
	}
	base := mkDoc("/legacy")
	generated := mkDoc("/item")
	merged := MergePreserving(base, generated)
	require.Contains(t, merged.Components.Schemas, "User")
	require.NotContains(t, merged.Components.Schemas, "User2")
	require.Equal(t, "#/components/schemas/User", merged.Paths.Find("/legacy").Get.Responses.Value("200").Value.Content["application/json"].Schema.Ref)
	require.Equal(t, "#/components/schemas/User", merged.Paths.Find("/item").Get.Responses.Value("200").Value.Content["application/json"].Schema.Ref)
}

func TestMergePreserving_NoBaseLeavesGenerated(t *testing.T) {
	okDesc := "OK"
	generated := &openapi3.T{
		OpenAPI: Version303,
		Info:    &openapi3.Info{Title: "API", Version: "1.0.0"},
		Paths:   openapi3.NewPaths(),
		Components: &openapi3.Components{
			Schemas: openapi3.Schemas{
				"User": {Value: openapi3.NewObjectSchema()},
			},
		},
	}
	generated.Paths.Set("/item", &openapi3.PathItem{
		Get: &openapi3.Operation{
			OperationID: "getItem",
			Responses: openapi3.NewResponses(
				openapi3.WithStatus(http.StatusOK, &openapi3.ResponseRef{
					Value: &openapi3.Response{
						Description: &okDesc,
						Content: openapi3.Content{
							"application/json": {Schema: &openapi3.SchemaRef{Ref: "#/components/schemas/User"}},
						},
					},
				}),
			),
		},
	})
	merged := MergePreserving(nil, generated)
	require.Equal(t, generated, merged)
	require.Contains(t, merged.Components.Schemas, "User")
	require.NotContains(t, merged.Components.Schemas, "User2")
}
