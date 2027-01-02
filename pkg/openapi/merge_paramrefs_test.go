package openapi

import (
	"context"
	"net/http"
	"strconv"
	"testing"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/getkin/kin-openapi/openapi3"
	"github.com/stretchr/testify/require"
)

func TestMergePreserving_BaseParameterRefsUseOriginalBaseIndexes(t *testing.T) {
	ok := []extract.Response{{Status: http.StatusOK, Description: "OK"}}
	stringParam := func(name string) extract.Param {
		return extract.Param{
			Name:     name,
			In:       extract.InPath,
			Required: true,
			Schema:   &extract.Schema{Type: "string"},
		}
	}

	base := FromSpec(&extract.Spec{
		Title:   "API",
		Version: "1.0.0",
		Routes: []extract.Route{
			{
				Method:    http.MethodGet,
				Path:      "/x/{owner}",
				Params:    []extract.Param{stringParam("owner")},
				Responses: ok,
			},
			{Method: http.MethodGet, Path: "/y", Responses: ok},
		},
	})
	owner := &openapi3.ParameterRef{Value: openapi3.NewPathParameter("owner").WithSchema(openapi3.NewStringSchema())}
	repo := &openapi3.ParameterRef{Value: openapi3.NewPathParameter("repo_name").WithSchema(openapi3.NewStringSchema())}
	q := &openapi3.ParameterRef{Value: &openapi3.Parameter{
		Name:   "q",
		In:     openapi3.ParameterInQuery,
		Schema: &openapi3.SchemaRef{Value: openapi3.NewStringSchema()},
	}}
	x := base.Paths.Value("/x/{owner}")
	require.NotNil(t, x)
	require.NotNil(t, x.Get)
	x.Get.Parameters = openapi3.Parameters{owner, repo, q}
	y := base.Paths.Value("/y")
	require.NotNil(t, y)
	require.NotNil(t, y.Get)
	y.Get.Description = "Hand-written y"
	y.Get.Parameters = openapi3.Parameters{
		{Ref: "#/paths/~1x~1{owner}/get/parameters/2"},
	}

	generated := FromSpec(&extract.Spec{
		Title:   "API",
		Version: "1.0.0",
		Routes: []extract.Route{
			{
				Method:    http.MethodGet,
				Path:      "/x/{owner}",
				Params:    []extract.Param{stringParam("owner")},
				Responses: ok,
			},
			{Method: http.MethodGet, Path: "/health", Responses: ok},
		},
	})
	gx := generated.Paths.Value("/x/{owner}")
	require.NotNil(t, gx)
	require.NotNil(t, gx.Get)
	gx.Get.Parameters = openapi3.Parameters{
		{Value: openapi3.NewPathParameter("owner").WithSchema(openapi3.NewStringSchema())},
		{Value: &openapi3.Parameter{
			Name:   "q",
			In:     openapi3.ParameterInQuery,
			Schema: &openapi3.SchemaRef{Value: openapi3.NewStringSchema()},
		}},
	}
	generated.Paths.Value("/health").Get.Parameters = openapi3.Parameters{
		{Ref: "#/paths/~1x~1{owner}/get/parameters/1"},
	}

	merged := MergePreserving(base, generated)
	gotY := merged.Paths.Value("/y")
	require.NotNil(t, gotY)
	require.NotNil(t, gotY.Get)
	require.Equal(t, "Hand-written y", gotY.Get.Description)
	require.Len(t, gotY.Get.Parameters, 1)
	require.Equal(t, "#/paths/~1x~1{owner}/get/parameters/1", gotY.Get.Parameters[0].Ref)
	require.False(t, mergeHasParam(t, gotY.Get, openapi3.ParameterInPath, "repo_name"))

	gotHealth := merged.Paths.Value("/health")
	require.NotNil(t, gotHealth)
	require.NotNil(t, gotHealth.Get)
	require.Len(t, gotHealth.Get.Parameters, 1)
	require.Equal(t, "#/paths/~1x~1{owner}/get/parameters/1", gotHealth.Get.Parameters[0].Ref)

	loaded := reloadMerged(t, merged)
	require.Equal(t, "q", loaded.Paths.Value("/y").Get.Parameters[0].Value.Name)
	require.Equal(t, openapi3.ParameterInQuery, loaded.Paths.Value("/y").Get.Parameters[0].Value.In)
	require.Equal(t, "q", loaded.Paths.Value("/health").Get.Parameters[0].Value.Name)
	require.Equal(t, openapi3.ParameterInQuery, loaded.Paths.Value("/health").Get.Parameters[0].Value.In)

	again := MergePreserving(merged, generated)
	require.Equal(t, "#/paths/~1x~1{owner}/get/parameters/1", again.Paths.Value("/y").Get.Parameters[0].Ref)
	require.Equal(t, "Hand-written y", again.Paths.Value("/y").Get.Description)
	reloaded := reloadMerged(t, again)
	require.Equal(t, "q", reloaded.Paths.Value("/y").Get.Parameters[0].Value.Name)
	require.Equal(t, openapi3.ParameterInQuery, reloaded.Paths.Value("/y").Get.Parameters[0].Value.In)
}

func reloadMerged(t *testing.T, doc *openapi3.T) *openapi3.T {
	t.Helper()
	raw, err := MarshalYAML(doc)
	require.NoError(t, err)
	loaded, err := openapi3.NewLoader().LoadFromData(raw)
	require.NoError(t, err)
	require.NoError(t, loaded.Validate(context.Background()))
	return loaded
}

func TestMergePreserving_RemapsNestedParameterSchemaRefs(t *testing.T) {
	ok := []extract.Response{{Status: http.StatusOK, Description: "OK"}}
	base := FromSpec(&extract.Spec{
		Title:   "API",
		Version: "1.0.0",
		Routes: []extract.Route{
			{
				Method: http.MethodGet,
				Path:   "/x/{owner}",
				Params: []extract.Param{{
					Name:     "owner",
					In:       extract.InPath,
					Required: true,
					Schema:   &extract.Schema{Type: "string"},
				}},
				Responses: ok,
			},
		},
	})
	item := base.Paths.Value("/x/{owner}")
	require.NotNil(t, item)
	qSchema := openapi3.NewStringSchema()
	foreignSchema := openapi3.NewIntegerSchema()
	item.Parameters = openapi3.Parameters{
		{Value: openapi3.NewPathParameter("foreign").WithSchema(foreignSchema)},
		{Value: &openapi3.Parameter{
			Name:   "q",
			In:     openapi3.ParameterInQuery,
			Schema: &openapi3.SchemaRef{Value: qSchema},
		}},
	}
	if base.Components == nil {
		base.Components = &openapi3.Components{}
	}
	base.Components.Schemas = openapi3.Schemas{
		"Saved": {Ref: "#/paths/~1x~1{owner}/parameters/1/schema", Value: qSchema},
		"Gone":  {Ref: "#/paths/~1x~1{owner}/parameters/0/schema", Value: foreignSchema},
	}

	generated := FromSpec(&extract.Spec{
		Title:   "API",
		Version: "1.0.0",
		Routes: []extract.Route{
			{
				Method: http.MethodGet,
				Path:   "/x/{owner}",
				Params: []extract.Param{{
					Name:     "owner",
					In:       extract.InPath,
					Required: true,
					Schema:   &extract.Schema{Type: "string"},
				}},
				Responses: ok,
			},
		},
	})

	merged := MergePreserving(base, generated)
	saved := merged.Components.Schemas["Saved"]
	require.NotNil(t, saved)
	require.Equal(t, "#/paths/~1x~1{owner}/parameters/0/schema", saved.Ref)

	gone := merged.Components.Schemas["Gone"]
	require.NotNil(t, gone)
	require.Empty(t, gone.Ref)
	require.NotNil(t, gone.Value)
	require.True(t, gone.Value.Type.Is(openapi3.TypeInteger))

	loaded := requireRoundTripValidate(t, merged)
	loadedSaved := loaded.Components.Schemas["Saved"]
	require.NotNil(t, loadedSaved)
	require.NotNil(t, loadedSaved.Value)
	require.True(t, loadedSaved.Value.Type.Is(openapi3.TypeString))
	loadedGone := loaded.Components.Schemas["Gone"]
	require.NotNil(t, loadedGone)
	require.NotNil(t, loadedGone.Value)
	require.True(t, loadedGone.Value.Type.Is(openapi3.TypeInteger))
}

func TestMergePreserving_InlinesDroppedParameterThatIsItselfARef(t *testing.T) {
	ok := []extract.Response{{Status: http.StatusOK, Description: "OK"}}
	stringParam := func(name string) extract.Param {
		return extract.Param{
			Name:     name,
			In:       extract.InPath,
			Required: true,
			Schema:   &extract.Schema{Type: "string"},
		}
	}

	base := FromSpec(&extract.Spec{
		Title:   "API",
		Version: "1.0.0",
		Routes: []extract.Route{
			{
				Method:    http.MethodGet,
				Path:      "/target/{repo_name}",
				Params:    []extract.Param{stringParam("repo_name")},
				Responses: ok,
			},
			{Method: http.MethodGet, Path: "/x", Responses: ok},
		},
	})
	target := base.Paths.Value("/target/{repo_name}")
	require.NotNil(t, target)
	require.NotNil(t, target.Get)
	foreign := &openapi3.ParameterRef{Value: openapi3.NewPathParameter("foreign").WithSchema(openapi3.NewStringSchema())}
	repo := &openapi3.ParameterRef{Value: openapi3.NewPathParameter("repo_name").WithSchema(openapi3.NewStringSchema())}
	target.Get.Parameters = openapi3.Parameters{foreign, repo}
	x := base.Paths.Value("/x")
	require.NotNil(t, x)
	x.Parameters = openapi3.Parameters{
		{Ref: "#/paths/~1target~1{repo_name}/get/parameters/1", Value: repo.Value},
	}
	if base.Components == nil {
		base.Components = &openapi3.Components{}
	}
	base.Components.Parameters = openapi3.ParametersMap{
		"Saved": {Ref: "#/paths/~1x/parameters/0"},
	}

	generated := FromSpec(&extract.Spec{
		Title:   "API",
		Version: "1.0.0",
		Routes: []extract.Route{
			{
				Method:    http.MethodGet,
				Path:      "/target/{repo_name}",
				Params:    []extract.Param{stringParam("repo_name")},
				Responses: ok,
			},
			{Method: http.MethodGet, Path: "/x", Responses: ok},
		},
	})
	gt := generated.Paths.Value("/target/{repo_name}")
	require.NotNil(t, gt)
	require.NotNil(t, gt.Get)
	gt.Get.Parameters = openapi3.Parameters{
		{Value: openapi3.NewPathParameter("foreign").WithSchema(openapi3.NewStringSchema())},
		{Value: openapi3.NewPathParameter("repo_name").WithSchema(openapi3.NewStringSchema())},
	}

	merged := MergePreserving(base, generated)
	saved := merged.Components.Parameters["Saved"]
	require.NotNil(t, saved)
	if saved.Ref != "" {
		tokens, ok := jsonPointerTokens(saved.Ref)
		require.True(t, ok, saved.Ref)
		targetItem := merged.Paths.Value("/target/{repo_name}")
		require.NotNil(t, targetItem)
		require.NotNil(t, targetItem.Get)
		switch {
		case len(tokens) >= 5 && tokens[3] == "parameters":
			idx, err := strconv.Atoi(tokens[4])
			require.NoError(t, err)
			require.GreaterOrEqual(t, idx, 0)
			require.Less(t, idx, len(targetItem.Get.Parameters), saved.Ref)
			resolved := targetItem.Get.Parameters[idx]
			require.NotNil(t, resolved)
			require.NotNil(t, resolved.Value)
			require.Equal(t, "repo_name", resolved.Value.Name)
		case len(tokens) >= 4 && tokens[2] == "parameters":
			idx, err := strconv.Atoi(tokens[3])
			require.NoError(t, err)
			require.GreaterOrEqual(t, idx, 0)
			require.Less(t, idx, len(targetItem.Parameters), saved.Ref)
		default:
			t.Fatalf("unexpected Saved ref %q", saved.Ref)
		}
	} else {
		require.NotNil(t, saved.Value)
		require.Equal(t, "repo_name", saved.Value.Name)
		require.Equal(t, openapi3.ParameterInPath, saved.Value.In)
	}

	raw, err := MarshalYAML(merged)
	require.NoError(t, err)
	loaded, err := openapi3.NewLoader().LoadFromData(raw)
	require.NoError(t, err)
	require.NoError(t, loaded.Validate(context.Background()))
	loadedSaved := loaded.Components.Parameters["Saved"]
	require.NotNil(t, loadedSaved)
	require.NotNil(t, loadedSaved.Value)
	require.Equal(t, "repo_name", loadedSaved.Value.Name)
}
