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

func TestMergePreserving_CopiedBaseSchemaRefKeepsBaseParameterOrigin(t *testing.T) {
	ok := []extract.Response{{Status: http.StatusOK, Description: "OK"}}
	base := FromSpec(&extract.Spec{
		Title:   "API",
		Version: "1.0.0",
		Routes:  []extract.Route{{Method: http.MethodGet, Path: "/x", Responses: ok}},
	})
	qSchema := openapi3.NewStringSchema()
	base.Paths.Value("/x").Get.Parameters = openapi3.Parameters{
		{Value: &openapi3.Parameter{
			Name:   "q",
			In:     openapi3.ParameterInQuery,
			Schema: &openapi3.SchemaRef{Value: qSchema},
		}},
	}
	desc := "OK"
	base.Paths.Value("/x").Get.Responses.Set("200", &openapi3.ResponseRef{Value: &openapi3.Response{
		Description: &desc,
		Content: openapi3.Content{
			"application/json": {Schema: &openapi3.SchemaRef{
				Ref:   "#/paths/~1x/get/parameters/0/schema",
				Value: qSchema,
			}},
		},
	}})

	generated := FromSpec(&extract.Spec{
		Title:   "API",
		Version: "1.0.0",
		Routes:  []extract.Route{{Method: http.MethodGet, Path: "/x", Responses: ok}},
	})
	generated.Paths.Value("/x").Get.Parameters = openapi3.Parameters{
		{Value: openapi3.NewPathParameter("foreign").WithSchema(openapi3.NewIntegerSchema())},
		{Value: &openapi3.Parameter{
			Name:   "q",
			In:     openapi3.ParameterInQuery,
			Schema: &openapi3.SchemaRef{Value: openapi3.NewStringSchema()},
		}},
	}
	generated.Paths.Value("/x").Get.Responses.Set("200", &openapi3.ResponseRef{Value: &openapi3.Response{
		Description: &desc,
		Content: openapi3.Content{
			"application/json": {Schema: &openapi3.SchemaRef{Value: openapi3.NewStringSchema()}},
		},
	}})

	merged := MergePreserving(base, generated)
	schema := jsonResponseSchema(t, merged, "/x", http.MethodGet, "200")
	require.NotNil(t, schema)
	if schema.Ref != "" {
		require.Equal(t, "#/paths/~1x/get/parameters/0/schema", schema.Ref)
	}
	loaded := reloadMerged(t, merged)
	got := jsonResponseSchema(t, loaded, "/x", http.MethodGet, "200")
	require.NotNil(t, got.Value)
	require.True(t, got.Value.Type.Is(openapi3.TypeString), "copied base ref must keep q's string schema, got %#v", got.Value)
}

func TestMergePreserving_RewritesParameterSchemaRefPathOnTemplateRename(t *testing.T) {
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
		Routes: []extract.Route{{
			Method:    http.MethodGet,
			Path:      "/repos/{name}",
			Params:    []extract.Param{stringParam("name")},
			Responses: ok,
		}},
	})
	qSchema := openapi3.NewStringSchema()
	base.Paths.Value("/repos/{name}").Get.Parameters = openapi3.Parameters{
		{Value: openapi3.NewPathParameter("name").WithSchema(openapi3.NewStringSchema())},
		{Value: &openapi3.Parameter{
			Name:   "q",
			In:     openapi3.ParameterInQuery,
			Schema: &openapi3.SchemaRef{Value: qSchema},
		}},
		{Value: &openapi3.Parameter{
			Name:   "filter",
			In:     openapi3.ParameterInQuery,
			Schema: &openapi3.SchemaRef{Value: openapi3.NewStringSchema()},
		}},
	}
	if base.Components == nil {
		base.Components = &openapi3.Components{}
	}
	base.Components.Schemas = openapi3.Schemas{
		"Query": {Ref: "#/paths/~1repos~1{name}/get/parameters/1/schema", Value: qSchema},
	}

	generated := FromSpec(&extract.Spec{
		Title:   "API",
		Version: "1.0.0",
		Routes: []extract.Route{{
			Method:    http.MethodGet,
			Path:      "/repos/{repo}",
			Params:    []extract.Param{stringParam("repo")},
			Responses: ok,
		}},
	})
	generated.Paths.Value("/repos/{repo}").Get.Parameters = openapi3.Parameters{
		{Value: &openapi3.Parameter{
			Name:   "filter",
			In:     openapi3.ParameterInQuery,
			Schema: &openapi3.SchemaRef{Value: openapi3.NewStringSchema()},
		}},
		{Value: openapi3.NewPathParameter("repo").WithSchema(openapi3.NewStringSchema())},
		{Value: &openapi3.Parameter{
			Name:   "q",
			In:     openapi3.ParameterInQuery,
			Schema: &openapi3.SchemaRef{Value: openapi3.NewStringSchema()},
		}},
	}

	merged := MergePreserving(base, generated)
	require.NotNil(t, merged.Paths.Value("/repos/{repo}"))
	require.Nil(t, merged.Paths.Value("/repos/{name}"))
	query := merged.Components.Schemas["Query"]
	require.NotNil(t, query)
	require.Contains(t, query.Ref, "~1repos~1{repo}")
	require.NotContains(t, query.Ref, "~1repos~1{name}")

	loaded := reloadMerged(t, merged)
	loadedQuery := loaded.Components.Schemas["Query"]
	require.NotNil(t, loadedQuery)
	require.NotNil(t, loadedQuery.Value)
	require.True(t, loadedQuery.Value.Type.Is(openapi3.TypeString))
}

func TestMergePreserving_RewritesParameterRefPathWhenIndexesUnchanged(t *testing.T) {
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
		Routes: []extract.Route{{
			Method:    http.MethodGet,
			Path:      "/repos/{name}",
			Params:    []extract.Param{stringParam("name")},
			Responses: ok,
		}},
	})
	qSchema := openapi3.NewStringSchema()
	base.Paths.Value("/repos/{name}").Get.Parameters = openapi3.Parameters{
		{Value: openapi3.NewPathParameter("name").WithSchema(openapi3.NewStringSchema())},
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
		"Query": {Ref: "#/paths/~1repos~1{name}/get/parameters/1/schema", Value: qSchema},
	}

	generated := FromSpec(&extract.Spec{
		Title:   "API",
		Version: "1.0.0",
		Routes: []extract.Route{{
			Method:    http.MethodGet,
			Path:      "/repos/{repo}",
			Params:    []extract.Param{stringParam("repo")},
			Responses: ok,
		}},
	})
	generated.Paths.Value("/repos/{repo}").Get.Parameters = openapi3.Parameters{
		{Value: openapi3.NewPathParameter("repo").WithSchema(openapi3.NewStringSchema())},
		{Value: &openapi3.Parameter{
			Name:   "q",
			In:     openapi3.ParameterInQuery,
			Schema: &openapi3.SchemaRef{Value: openapi3.NewStringSchema()},
		}},
	}

	merged := MergePreserving(base, generated)
	query := merged.Components.Schemas["Query"]
	require.NotNil(t, query)
	require.Equal(t, "#/paths/~1repos~1{repo}/get/parameters/1/schema", query.Ref)

	loaded := reloadMerged(t, merged)
	require.True(t, loaded.Components.Schemas["Query"].Value.Type.Is(openapi3.TypeString))
}

func TestMergePreserving_InlinesDroppedParameterNestedSchemaSuffix(t *testing.T) {
	ok := []extract.Response{{Status: http.StatusOK, Description: "OK"}}

	t.Run("schema/items", func(t *testing.T) {
		itemSchema := openapi3.NewIntegerSchema()
		arr := &openapi3.Schema{Items: &openapi3.SchemaRef{Value: itemSchema}}
		arr.Type = &openapi3.Types{openapi3.TypeArray}
		merged := mergeDroppedParamSchemaRef(t, ok,
			&openapi3.ParameterRef{Value: openapi3.NewPathParameter("foreign").WithSchema(arr)},
			"#/paths/~1x/parameters/0/schema/items",
			itemSchema,
		)
		gone := merged.Components.Schemas["Gone"]
		require.NotNil(t, gone)
		require.Empty(t, gone.Ref)
		require.NotNil(t, gone.Value)
		require.True(t, gone.Value.Type.Is(openapi3.TypeInteger))
		loaded := reloadMerged(t, merged)
		require.True(t, loaded.Components.Schemas["Gone"].Value.Type.Is(openapi3.TypeInteger))
	})

	t.Run("schema/properties", func(t *testing.T) {
		prop := openapi3.NewIntegerSchema()
		obj := openapi3.NewObjectSchema()
		obj.Properties = openapi3.Schemas{"x": {Value: prop}}
		merged := mergeDroppedParamSchemaRef(t, ok,
			&openapi3.ParameterRef{Value: openapi3.NewPathParameter("foreign").WithSchema(obj)},
			"#/paths/~1x/parameters/0/schema/properties/x",
			prop,
		)
		gone := merged.Components.Schemas["Gone"]
		require.NotNil(t, gone)
		require.Empty(t, gone.Ref)
		require.NotNil(t, gone.Value)
		require.True(t, gone.Value.Type.Is(openapi3.TypeInteger))
		loaded := reloadMerged(t, merged)
		require.True(t, loaded.Components.Schemas["Gone"].Value.Type.Is(openapi3.TypeInteger))
	})

	t.Run("content/json/schema", func(t *testing.T) {
		body := openapi3.NewIntegerSchema()
		foreign := &openapi3.ParameterRef{Value: &openapi3.Parameter{
			Name:     "foreign",
			In:       openapi3.ParameterInPath,
			Required: true,
			Content: openapi3.Content{
				"application/json": {Schema: &openapi3.SchemaRef{Value: body}},
			},
		}}
		merged := mergeDroppedParamSchemaRef(t, ok, foreign,
			"#/paths/~1x/parameters/0/content/application~1json/schema",
			body,
		)
		gone := merged.Components.Schemas["Gone"]
		require.NotNil(t, gone)
		require.Empty(t, gone.Ref)
		require.NotNil(t, gone.Value)
		require.True(t, gone.Value.Type.Is(openapi3.TypeInteger))
		loaded := reloadMerged(t, merged)
		require.True(t, loaded.Components.Schemas["Gone"].Value.Type.Is(openapi3.TypeInteger))
	})
}

func mergeDroppedParamSchemaRef(t *testing.T, ok []extract.Response, dropped *openapi3.ParameterRef, ref string, resolved *openapi3.Schema) *openapi3.T {
	t.Helper()
	base := FromSpec(&extract.Spec{
		Title:   "API",
		Version: "1.0.0",
		Routes:  []extract.Route{{Method: http.MethodGet, Path: "/x", Responses: ok}},
	})
	base.Paths.Value("/x").Parameters = openapi3.Parameters{dropped}
	if base.Components == nil {
		base.Components = &openapi3.Components{}
	}
	base.Components.Schemas = openapi3.Schemas{
		"Gone": {Ref: ref, Value: resolved},
	}
	generated := FromSpec(&extract.Spec{
		Title:   "API",
		Version: "1.0.0",
		Routes:  []extract.Route{{Method: http.MethodGet, Path: "/x", Responses: ok}},
	})
	return MergePreserving(base, generated)
}
