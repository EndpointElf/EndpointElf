package openapi

import (
	"context"
	"net/http"
	"path/filepath"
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
