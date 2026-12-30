package openapi

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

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

func TestMergePreserving_DropsPathParamsMissingFromTemplate(t *testing.T) {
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
		Title:   "badges",
		Version: "1.0.0",
		Routes: []extract.Route{
			{
				Method: http.MethodGet,
				Path:   "/badges/{owner}",
				Params: []extract.Param{
					stringParam("owner"),
					{Name: "format", In: extract.InQuery, Schema: &extract.Schema{Type: "string"}},
				},
				Responses: ok,
				Summary:   "Get badge",
			},
		},
	})
	baseOp := base.Paths.Find("/badges/{owner}").Get
	baseOp.Description = "Hand-written badge"
	baseOp.Parameters = append(baseOp.Parameters,
		&openapi3.ParameterRef{Value: openapi3.NewPathParameter("repo_name").WithSchema(openapi3.NewStringSchema())},
		&openapi3.ParameterRef{Value: &openapi3.Parameter{
			Name:   "X-Request-Id",
			In:     openapi3.ParameterInHeader,
			Schema: &openapi3.SchemaRef{Value: openapi3.NewStringSchema()},
		}},
		&openapi3.ParameterRef{Value: &openapi3.Parameter{
			Name:   "session",
			In:     openapi3.ParameterInCookie,
			Schema: &openapi3.SchemaRef{Value: openapi3.NewStringSchema()},
		}},
	)

	generated := FromSpec(&extract.Spec{
		Title:   "badges",
		Version: "1.0.0",
		Routes: []extract.Route{
			{
				Method: http.MethodGet,
				Path:   "/badges/{owner}",
				Params: []extract.Param{
					stringParam("owner"),
					{Name: "format", In: extract.InQuery, Schema: &extract.Schema{Type: "string"}},
				},
				Responses: ok,
			},
			{
				Method: http.MethodGet,
				Path:   "/badges/{owner}/{repo_name}",
				Params: []extract.Param{
					stringParam("owner"),
					stringParam("repo_name"),
				},
				Responses: ok,
			},
		},
	})
	generated.Paths.Find("/badges/{owner}").Get.Parameters = append(
		generated.Paths.Find("/badges/{owner}").Get.Parameters,
		&openapi3.ParameterRef{Value: openapi3.NewPathParameter("repo_name").WithSchema(openapi3.NewStringSchema())},
	)

	merged := MergePreserving(base, generated)
	owner := merged.Paths.Find("/badges/{owner}")
	require.NotNil(t, owner)
	require.NotNil(t, owner.Get)
	require.Equal(t, "Get badge", owner.Get.Summary)
	require.Equal(t, "Hand-written badge", owner.Get.Description)
	require.Equal(t, []string{"owner"}, mergePathParamNames(t, owner.Get))
	require.True(t, mergeHasParam(t, owner.Get, openapi3.ParameterInQuery, "format"))
	require.True(t, mergeHasParam(t, owner.Get, openapi3.ParameterInHeader, "X-Request-Id"))
	require.True(t, mergeHasParam(t, owner.Get, openapi3.ParameterInCookie, "session"))
	require.False(t, mergeHasParam(t, owner.Get, openapi3.ParameterInPath, "repo_name"))

	both := merged.Paths.Find("/badges/{owner}/{repo_name}")
	require.NotNil(t, both)
	require.Equal(t, []string{"owner", "repo_name"}, mergePathParamNames(t, both.Get))

	require.NoError(t, merged.Validate(context.Background()))
}

func TestMergePreserving_KeepsReorderedBasePathParams(t *testing.T) {
	ok := []extract.Response{{Status: http.StatusOK, Description: "OK"}}
	reordered := []extract.Param{
		{
			Name:     "user",
			In:       extract.InPath,
			Required: true,
			Schema:   &extract.Schema{Type: "string", Pattern: "^(?:user)$"},
		},
		{
			Name:     "team",
			In:       extract.InPath,
			Required: true,
			Schema:   &extract.Schema{Type: "string", Pattern: "^(?:team)$"},
		},
	}
	base := FromSpec(&extract.Spec{
		Title:   "teams",
		Version: "1.0.0",
		Routes: []extract.Route{
			{Method: http.MethodGet, Path: "/teams/{team}/users/{user}", Params: reordered, Responses: ok},
			{Method: http.MethodGet, Path: "/legacy/{team}/users/{user}", Params: reordered, Responses: ok},
		},
	})
	generated := FromSpec(&extract.Spec{
		Title:   "teams",
		Version: "1.0.0",
		Routes: []extract.Route{
			{Method: http.MethodGet, Path: "/teams/{team}/users/{user}", Params: reordered, Responses: ok},
			{Method: http.MethodGet, Path: "/health", Responses: ok},
		},
	})

	merged := MergePreserving(base, generated)
	assertReordered := func(path string) {
		t.Helper()
		item := merged.Paths.Value(path)
		require.NotNil(t, item)
		require.Equal(t, []string{"user", "team"}, mergePathParamNames(t, item.Get))
		require.Equal(t, "^(?:user)$", item.Get.Parameters[0].Value.Schema.Value.Pattern)
		require.Equal(t, "^(?:team)$", item.Get.Parameters[1].Value.Schema.Value.Pattern)
	}
	assertReordered("/teams/{team}/users/{user}")
	assertReordered("/legacy/{team}/users/{user}")
}

func TestMergePreserving_DropsSingleForeignPathParam(t *testing.T) {
	ok := []extract.Response{{Status: http.StatusOK, Description: "OK"}}
	base := FromSpec(&extract.Spec{
		Title:   "badges",
		Version: "1.0.0",
		Routes: []extract.Route{
			{Method: http.MethodGet, Path: "/health", Responses: ok},
		},
	})
	generated := FromSpec(&extract.Spec{
		Title:   "badges",
		Version: "1.0.0",
		Routes: []extract.Route{
			{
				Method: http.MethodGet,
				Path:   "/badges/{owner}",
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
	generated.Paths.Find("/badges/{owner}").Get.Parameters = openapi3.Parameters{
		{Value: openapi3.NewPathParameter("repo_name").WithSchema(openapi3.NewStringSchema())},
	}

	merged := MergePreserving(base, generated)
	owner := merged.Paths.Find("/badges/{owner}")
	require.NotNil(t, owner)
	require.NotNil(t, owner.Get)
	require.Empty(t, mergePathParamNames(t, owner.Get))
	require.False(t, mergeHasParam(t, owner.Get, openapi3.ParameterInPath, "repo_name"))
	require.False(t, mergeHasParam(t, owner.Get, openapi3.ParameterInPath, "owner"))
}

func TestMergePreserving_FiltersBaseForeignParamsBeforeRename(t *testing.T) {
	ok := []extract.Response{{Status: http.StatusOK, Description: "OK"}}
	base := FromSpec(&extract.Spec{
		Title:   "badges",
		Version: "1.0.0",
		Routes: []extract.Route{
			{
				Method: http.MethodPost,
				Path:   "/badges/{name}",
				Params: []extract.Param{{
					Name:     "name",
					In:       extract.InPath,
					Required: true,
					Schema:   &extract.Schema{Type: "string"},
				}},
				Responses: ok,
			},
		},
	})
	post := base.Paths.Value("/badges/{name}").Post
	require.NotNil(t, post)
	require.Len(t, post.Parameters, 1)
	post.Parameters[0].Value.Description = "Hand-written name"
	post.Parameters = append(post.Parameters, &openapi3.ParameterRef{Value: &openapi3.Parameter{
		Name:        "owner",
		In:          openapi3.ParameterInPath,
		Required:    true,
		Description: "foreign",
		Schema:      &openapi3.SchemaRef{Value: openapi3.NewIntegerSchema()},
	}})

	generated := FromSpec(&extract.Spec{
		Title:   "badges",
		Version: "1.0.0",
		Routes: []extract.Route{
			{
				Method: http.MethodGet,
				Path:   "/badges/{owner}",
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
	_, item := findPathByTemplate(merged.Paths, "/badges/{owner}")
	require.NotNil(t, item)
	require.NotNil(t, item.Get)
	require.NotNil(t, item.Post)
	require.Equal(t, []string{"owner"}, mergePathParamNames(t, item.Post))
	require.Equal(t, "Hand-written name", item.Post.Parameters[0].Value.Description)
	require.NotNil(t, item.Post.Parameters[0].Value.Schema)
	require.NotNil(t, item.Post.Parameters[0].Value.Schema.Value)
	require.True(t, item.Post.Parameters[0].Value.Schema.Value.Type.Is(openapi3.TypeString))
	require.NoError(t, merged.Validate(context.Background()))
}

func TestMergePreserving_KeepsLiteralColonInPathParamName(t *testing.T) {
	ok := []extract.Response{{Status: http.StatusOK, Description: "OK"}}
	base := FromSpec(&extract.Spec{
		Title:   "users",
		Version: "1.0.0",
		Routes: []extract.Route{
			{
				Method: http.MethodGet,
				Path:   "/users/{user:name}",
				Params: []extract.Param{{
					Name:     "user:name",
					In:       extract.InPath,
					Required: true,
					Schema:   &extract.Schema{Type: "string"},
				}},
				Responses: ok,
			},
		},
	})
	item := base.Paths.Value("/users/{user:name}")
	require.NotNil(t, item)
	require.NotNil(t, item.Get)
	item.Get.Parameters = append(item.Get.Parameters, &openapi3.ParameterRef{Value: openapi3.NewPathParameter("user").WithSchema(openapi3.NewStringSchema())})

	generated := FromSpec(&extract.Spec{
		Title:   "users",
		Version: "1.0.0",
		Routes: []extract.Route{
			{
				Method: http.MethodGet,
				Path:   "/users/{user:name}",
				Params: []extract.Param{{
					Name:     "user:name",
					In:       extract.InPath,
					Required: true,
					Schema:   &extract.Schema{Type: "string"},
				}},
				Responses: ok,
			},
		},
	})

	merged := MergePreserving(base, generated)
	got := merged.Paths.Find("/users/{user:name}")
	require.NotNil(t, got)
	require.NotNil(t, got.Get)
	require.Equal(t, []string{"user:name"}, mergePathParamNames(t, got.Get))
	require.False(t, mergeHasParam(t, got.Get, openapi3.ParameterInPath, "user"))
	require.NoError(t, merged.Validate(context.Background()))
}

func TestMergePreserving_RemapsParameterArrayRefs(t *testing.T) {
	ok := []extract.Response{{Status: http.StatusOK, Description: "OK"}}
	generated := FromSpec(&extract.Spec{
		Title:   "badges",
		Version: "1.0.0",
		Routes: []extract.Route{
			{
				Method: http.MethodGet,
				Path:   "/badges/{owner}",
				Params: []extract.Param{{
					Name:     "owner",
					In:       extract.InPath,
					Required: true,
					Schema:   &extract.Schema{Type: "string"},
				}},
				Responses: ok,
			},
			{Method: http.MethodGet, Path: "/health", Responses: ok},
			{Method: http.MethodGet, Path: "/ready", Responses: ok},
		},
	})
	repo := &openapi3.ParameterRef{Value: openapi3.NewPathParameter("repo_name").WithSchema(openapi3.NewStringSchema())}
	format := &openapi3.ParameterRef{Value: &openapi3.Parameter{
		Name:   "format",
		In:     openapi3.ParameterInQuery,
		Schema: &openapi3.SchemaRef{Value: openapi3.NewStringSchema()},
	}}
	badges := generated.Paths.Value("/badges/{owner}")
	require.NotNil(t, badges)
	badges.Parameters = openapi3.Parameters{repo, format}
	opParams := append(openapi3.Parameters{repo, format}, badges.Get.Parameters...)
	badges.Get.Parameters = opParams
	generated.Paths.Value("/health").Get.Parameters = openapi3.Parameters{
		{Ref: "#/paths/~1badges~1{owner}/parameters/1"},
	}
	generated.Paths.Value("/ready").Get.Parameters = openapi3.Parameters{
		{Ref: "#/paths/~1badges~1{owner}/get/parameters/1"},
	}
	if generated.Components == nil {
		generated.Components = &openapi3.Components{}
	}
	generated.Components.Parameters = openapi3.ParametersMap{
		"Dropped": {Ref: "#/paths/~1badges~1{owner}/parameters/0"},
	}

	base := FromSpec(&extract.Spec{
		Title:   "badges",
		Version: "1.0.0",
		Routes:  []extract.Route{{Method: http.MethodGet, Path: "/ping", Responses: ok}},
	})
	merged := MergePreserving(base, generated)
	health := merged.Paths.Value("/health")
	require.NotNil(t, health)
	require.NotNil(t, health.Get)
	require.Equal(t, "#/paths/~1badges~1{owner}/parameters/0", health.Get.Parameters[0].Ref)
	ready := merged.Paths.Value("/ready")
	require.NotNil(t, ready)
	require.NotNil(t, ready.Get)
	require.Equal(t, "#/paths/~1badges~1{owner}/get/parameters/0", ready.Get.Parameters[0].Ref)
	dropped := merged.Components.Parameters["Dropped"]
	require.NotNil(t, dropped)
	require.Empty(t, dropped.Ref)
	require.NotNil(t, dropped.Value)
	require.Equal(t, "repo_name", dropped.Value.Name)
	require.Equal(t, openapi3.ParameterInPath, dropped.Value.In)

	raw, err := MarshalYAML(merged)
	require.NoError(t, err)
	loaded, err := openapi3.NewLoader().LoadFromData(raw)
	require.NoError(t, err)
	require.NoError(t, loaded.Validate(context.Background()))
	require.Equal(t, "format", loaded.Paths.Value("/health").Get.Parameters[0].Value.Name)
	require.Equal(t, openapi3.ParameterInQuery, loaded.Paths.Value("/health").Get.Parameters[0].Value.In)
	require.Equal(t, "format", loaded.Paths.Value("/ready").Get.Parameters[0].Value.Name)
}

const mergeCallbackCycleHelperEnv = "OPENAPI_MERGE_CALLBACK_CYCLE_HELPER"

func TestMergePreserving_CallbackPathItemAliasCycle(t *testing.T) {
	runMergeCallbackCycleHelper(t, "path-item", mergeCallbackPathItemAliasCycle)
}

func TestMergePreserving_CallbackComponentRefCycle(t *testing.T) {
	runMergeCallbackCycleHelper(t, "component", mergeCallbackComponentRefCycle)
}

func runMergeCallbackCycleHelper(t *testing.T, kind string, fn func()) {
	t.Helper()
	if os.Getenv(mergeCallbackCycleHelperEnv) == kind {
		fn()
		return
	}
	cmd := exec.Command(os.Args[0], "-test.run=^"+regexp.QuoteMeta(t.Name())+"$", "-test.count=1")
	cmd.Env = append(os.Environ(), mergeCallbackCycleHelperEnv+"="+kind)
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("callback cycle helper %s: %v\n%s", kind, err, buf.String())
		}
	case <-time.After(10 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatalf("callback cycle helper %s hung", kind)
	}
}

func mergeCallbackCycleGenerated() *openapi3.T {
	return FromSpec(&extract.Spec{
		Title:   "cycle",
		Version: "1.0.0",
		Routes: []extract.Route{{
			Method:    http.MethodGet,
			Path:      "/a",
			Responses: []extract.Response{{Status: http.StatusOK, Description: "OK"}},
		}},
	})
}

func mergeCallbackCycleOp() *openapi3.Operation {
	desc := "ok"
	return &openapi3.Operation{
		OperationID: "getA",
		Parameters: openapi3.Parameters{
			{Value: openapi3.NewPathParameter("repo_name").WithSchema(openapi3.NewStringSchema())},
		},
		Responses: openapi3.NewResponses(openapi3.WithStatus(200, &openapi3.ResponseRef{
			Value: &openapi3.Response{Description: &desc},
		})),
	}
}

func mergeCallbackPathItemAliasCycle() {
	op := mergeCallbackCycleOp()
	item := &openapi3.PathItem{Get: op}
	op.Callbacks = openapi3.Callbacks{
		"self": {Value: openapi3.NewCallback(openapi3.WithCallback("/hook", item))},
	}
	item.Ref = "#/paths/~1a"
	paths := openapi3.NewPaths()
	paths.Set("/a", item)
	base := &openapi3.T{
		OpenAPI: Version303,
		Info:    &openapi3.Info{Title: "cycle", Version: "1.0.0"},
		Paths:   paths,
	}
	if MergePreserving(base, mergeCallbackCycleGenerated()) == nil {
		panic("merge returned nil")
	}
}

func mergeCallbackComponentRefCycle() {
	op := mergeCallbackCycleOp()
	cb := openapi3.NewCallback(openapi3.WithCallback("/hook", &openapi3.PathItem{
		Ref: "#/paths/~1a",
		Get: op,
	}))
	op.Callbacks = openapi3.Callbacks{
		"self": {Ref: "#/components/callbacks/OnSelf", Value: cb},
	}
	paths := openapi3.NewPaths()
	paths.Set("/a", &openapi3.PathItem{Get: op})
	base := &openapi3.T{
		OpenAPI: Version303,
		Info:    &openapi3.Info{Title: "cycle", Version: "1.0.0"},
		Paths:   paths,
		Components: &openapi3.Components{
			Callbacks: openapi3.Callbacks{
				"OnSelf": {Value: cb},
			},
		},
	}
	if MergePreserving(base, mergeCallbackCycleGenerated()) == nil {
		panic("merge returned nil")
	}
}

func mergeHasParam(t *testing.T, op *openapi3.Operation, in, name string) bool {
	t.Helper()
	require.NotNil(t, op)
	for _, p := range op.Parameters {
		if p != nil && p.Value != nil && p.Value.In == in && p.Value.Name == name {
			return true
		}
	}
	return false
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

const issue38BaseYAML = `
openapi: 3.0.3
info:
  title: Files
  version: 1.0.0
paths:
  /files/{fileID}/validate:
    parameters:
      - $ref: '#/components/parameters/SkipAll'
      - $ref: '#/components/parameters/ValidateTotals'
    get:
      operationId: checkFile
      parameters:
        - name: fileID
          in: path
          required: true
          schema:
            type: string
      responses:
        '200':
          $ref: '#/components/responses/ValidateOK'
        '400':
          description: bad request
          headers:
            X-Error:
              $ref: '#/components/headers/XError'
          content:
            application/json:
              schema:
                type: object
              examples:
                sample:
                  $ref: '#/components/examples/ErrorExample'
          links:
            retry:
              $ref: '#/components/links/RetryValidate'
    post:
      operationId: validateFile
      parameters:
        - name: fileID
          in: path
          required: true
          schema:
            type: string
      requestBody:
        $ref: '#/components/requestBodies/ValidateBody'
      callbacks:
        onValidated:
          $ref: '#/components/callbacks/OnValidated'
      responses:
        '200':
          description: ok
components:
  schemas:
    File:
      type: object
  parameters:
    SkipAll:
      name: skipAll
      in: query
      description: skip all validation
      style: form
      explode: true
      schema:
        type: boolean
    ValidateTotals:
      name: validateTotals
      in: query
      deprecated: true
      schema:
        type: boolean
  responses:
    ValidateOK:
      description: validated
      content:
        application/json:
          schema:
            type: object
  headers:
    XError:
      description: error header
      schema:
        type: string
  requestBodies:
    ValidateBody:
      required: true
      content:
        application/json:
          schema:
            type: object
  examples:
    ErrorExample:
      summary: an error
      value:
        error: nope
  links:
    RetryValidate:
      operationId: checkFile
      description: retry validation
  callbacks:
    OnValidated:
      '{$request.body#/callbackUrl}':
        post:
          requestBody:
            content:
              application/json:
                schema:
                  type: object
          responses:
            '200':
              description: ok
  securitySchemes:
    apiKey:
      type: apiKey
      in: header
      name: X-API-Key
`

func TestMergePreserving_ComponentRefsStayValid(t *testing.T) {
	base, err := openapi3.NewLoader().LoadFromData([]byte(issue38BaseYAML))
	require.NoError(t, err)
	require.NoError(t, base.Validate(context.Background()))

	generated := FromSpec(&extract.Spec{
		Title:   "Files",
		Version: "1.0.0",
		Routes: []extract.Route{
			validateRoute(http.MethodGet, "/files/{fileID}/validate"),
			validateRoute(http.MethodPost, "/files/{fileID}/validate"),
		},
	})
	base.Components.Parameters["Collision"] = boolQueryParam("from-base")
	generated.Components.Parameters = openapi3.ParametersMap{
		"GeneratedOnly": boolQueryParam("generatedOnly"),
		"Collision":     boolQueryParam("from-gen"),
	}
	generated.Components.Examples = openapi3.Examples{
		"GeneratedExample": {Value: openapi3.NewExample(map[string]any{"ok": true})},
	}

	merged := MergePreserving(base, generated)
	require.NotNil(t, merged.Components)
	require.Contains(t, merged.Components.Parameters, "SkipAll")
	require.Equal(t, "from-gen", merged.Components.Parameters["Collision"].Value.Name)
	require.Contains(t, merged.Components.Parameters, "ValidateTotals")
	require.Contains(t, merged.Components.Parameters, "GeneratedOnly")
	require.Contains(t, merged.Components.Parameters, "Collision")
	require.Contains(t, merged.Components.Responses, "ValidateOK")
	require.Contains(t, merged.Components.Headers, "XError")
	require.Contains(t, merged.Components.RequestBodies, "ValidateBody")
	require.Contains(t, merged.Components.Examples, "ErrorExample")
	require.Contains(t, merged.Components.Examples, "GeneratedExample")
	require.Contains(t, merged.Components.Links, "RetryValidate")
	require.Contains(t, merged.Components.Callbacks, "OnValidated")
	require.Contains(t, merged.Components.SecuritySchemes, "apiKey")
	require.Contains(t, merged.Components.Schemas, "File")

	skip := merged.Components.Parameters["SkipAll"].Value
	require.Equal(t, "form", skip.Style)
	require.NotNil(t, skip.Explode)
	require.True(t, *skip.Explode)
	require.True(t, merged.Components.Parameters["ValidateTotals"].Value.Deprecated)

	raw, err := MarshalYAML(merged)
	require.NoError(t, err)
	text := string(raw)
	for _, section := range []string{
		"parameters:", "responses:", "headers:", "requestBodies:",
		"examples:", "links:", "callbacks:", "securitySchemes:", "schemas:",
	} {
		require.Contains(t, text, section)
	}
	require.Regexp(t, `(?m)\$ref: ['"]#/components/parameters/SkipAll['"]`, text)
	require.Contains(t, text, "style: form")
	require.Contains(t, text, "explode: true")
	require.Contains(t, text, "deprecated: true")

	loaded, err := openapi3.NewLoader().LoadFromData(raw)
	require.NoError(t, err)
	require.NoError(t, loaded.Validate(context.Background()))
	assertComponentRefTargetsPresent(t, raw, loaded)

	converted := convertDocument(merged, Version311)
	raw31, err := MarshalYAML(converted)
	require.NoError(t, err)
	loaded31, err := openapi3.NewLoader().LoadFromData(raw31)
	require.NoError(t, err)
	require.NoError(t, loaded31.Validate(context.Background()))
	assertComponentRefTargetsPresent(t, raw31, loaded31)
	require.Equal(t, Version311, loaded31.OpenAPI)
	require.Len(t, loaded31.Components.Parameters, 4)
	require.Equal(t, "from-gen", loaded31.Components.Parameters["Collision"].Value.Name)
	require.Contains(t, loaded31.Components.Callbacks, "OnValidated")
	require.Contains(t, loaded31.Components.Links, "RetryValidate")
	require.Contains(t, loaded31.Components.Examples, "ErrorExample")
}

func TestMergePreserving_PathItemParametersSurvive(t *testing.T) {
	const n = 25
	comps, pathParams := achLikeValidateParams(n)

	base := FromSpec(&extract.Spec{
		Title:   "ACH",
		Version: "1.0.0",
		Routes: []extract.Route{
			validateRoute(http.MethodGet, "/files/{fileID}/validate"),
			validateRoute(http.MethodPost, "/files/{fileID}/validate"),
		},
	})
	item := base.Paths.Value("/files/{fileID}/validate")
	require.NotNil(t, item)
	item.Parameters = pathParams
	base.Components.Parameters = comps

	generated := FromSpec(&extract.Spec{
		Title:   "ACH",
		Version: "1.0.0",
		Routes: []extract.Route{
			validateRoute(http.MethodGet, "/files/{fileID}/validate"),
			validateRoute(http.MethodPost, "/files/{fileID}/validate"),
		},
	})
	// Generated extraction often rediscovers some of the same query flags on
	// each operation; they must stay at path-item level, not be duplicated.
	dup := pathParams[0]
	generated.Paths.Value("/files/{fileID}/validate").Get.Parameters = append(
		generated.Paths.Value("/files/{fileID}/validate").Get.Parameters, dup)
	generated.Paths.Value("/files/{fileID}/validate").Post.Parameters = append(
		generated.Paths.Value("/files/{fileID}/validate").Post.Parameters, dup)

	merged := MergePreserving(base, generated)
	assertPathItemParamsUnique(t, merged.Paths.Value("/files/{fileID}/validate"), n)

	raw, err := MarshalYAML(merged)
	require.NoError(t, err)
	loaded, err := openapi3.NewLoader().LoadFromData(raw)
	require.NoError(t, err)
	require.NoError(t, loaded.Validate(context.Background()))
	assertComponentRefTargetsPresent(t, raw, loaded)

	got := loaded.Paths.Value("/files/{fileID}/validate")
	require.NotNil(t, got)
	require.NotNil(t, got.Get)
	require.NotNil(t, got.Post)
	assertPathItemParamsUnique(t, got, n)
	for i := 0; i < n; i++ {
		key := fmt.Sprintf("Flag%d", i)
		require.Contains(t, loaded.Components.Parameters, key)
		ref := "#/components/parameters/" + key
		require.Regexp(t, `(?m)\$ref: ['"]`+regexp.QuoteMeta(ref)+`['"]`, string(raw))
	}
}

func TestMergePreserving_PathItemParametersByShapeAndCollapse(t *testing.T) {
	boolSchema := &openapi3.SchemaRef{Value: &openapi3.Schema{Type: &openapi3.Types{openapi3.TypeBoolean}}}
	param := func(name string) *openapi3.ParameterRef {
		return &openapi3.ParameterRef{Value: &openapi3.Parameter{
			Name:   name,
			In:     openapi3.ParameterInQuery,
			Schema: boolSchema,
		}}
	}

	base := FromSpec(&extract.Spec{
		Title:   "Files",
		Version: "1.0.0",
		Routes:  []extract.Route{validateRoute(http.MethodGet, "/files/{id}/validate")},
	})
	base.Paths.Value("/files/{id}/validate").Parameters = openapi3.Parameters{param("skipAll")}

	generated := FromSpec(&extract.Spec{
		Title:   "Files",
		Version: "1.0.0",
		Routes: []extract.Route{
			validateRoute(http.MethodGet, "/files/{fileID}/validate"),
			validateRoute(http.MethodPost, "/files/{fileID}/validate"),
		},
	})
	// A second generated path of the same shape collapses onto the canonical key.
	post := *generated.Paths.Value("/files/{fileID}/validate").Post
	post.OperationID = "putFilesFileIDValidate"
	post.Parameters = rewriteOpenAPIParameters(post.Parameters, "/files/{fileID}/validate", "/files/{id}/validate")
	generated.Paths.Set("/files/{id}/validate", &openapi3.PathItem{
		Parameters: openapi3.Parameters{param("validateTotals")},
		Put:        &post,
	})

	merged := MergePreserving(base, generated)
	_, item := findPathByTemplate(merged.Paths, "/files/{fileID}/validate")
	require.NotNil(t, item)
	require.NotNil(t, item.Get)
	require.NotNil(t, item.Post)
	names := pathItemParamNames(t, item)
	require.ElementsMatch(t, []string{"skipAll", "validateTotals"}, names)
	assertNoDuplicateParamIdentities(t, item.Parameters)
	for _, op := range []*openapi3.Operation{item.Get, item.Post, item.Put} {
		if op == nil {
			continue
		}
		for _, p := range op.Parameters {
			key, ok := parameterIdentity(p)
			require.True(t, ok)
			require.NotEqual(t, "query|skipAll", key)
			require.NotEqual(t, "query|validateTotals", key)
		}
	}

	raw, err := MarshalYAML(merged)
	require.NoError(t, err)
	loaded, err := openapi3.NewLoader().LoadFromData(raw)
	require.NoError(t, err)
	require.NoError(t, loaded.Validate(context.Background()))
}

func TestMergePreserving_EquivalentTemplatesKeepStoredParamNames(t *testing.T) {
	ok := []extract.Response{{Status: http.StatusOK, Description: "OK"}}
	param := func(name string) extract.Param {
		return extract.Param{
			Name:     name,
			In:       extract.InPath,
			Required: true,
			Schema:   &extract.Schema{Type: "string", Pattern: "^(?:" + name + ")$"},
		}
	}
	base := FromSpec(&extract.Spec{
		Title:   "x",
		Version: "1.0.0",
		Routes: []extract.Route{
			{Method: http.MethodPost, Path: "/x/{a}/{b}", Params: []extract.Param{param("a"), param("b")}, Responses: ok},
		},
	})
	generated := FromSpec(&extract.Spec{
		Title:   "x",
		Version: "1.0.0",
		Routes: []extract.Route{
			{Method: http.MethodGet, Path: "/x/{a}/{b}", Params: []extract.Param{param("a"), param("b")}, Responses: ok},
		},
	})
	putDoc := FromSpec(&extract.Spec{
		Title:   "x",
		Version: "1.0.0",
		Routes: []extract.Route{
			{Method: http.MethodPut, Path: "/x/{b}/{a}", Params: []extract.Param{param("b"), param("a")}, Responses: ok},
		},
	})
	generated.Paths.Set("/x/{b}/{a}", putDoc.Paths.Value("/x/{b}/{a}"))

	sawAB := false
	for i := 0; i < 50; i++ {
		merged := MergePreserving(base, generated)
		path, item := findPathByTemplate(merged.Paths, "/x/{a}/{b}")
		require.NotNil(t, item)
		require.NotNil(t, item.Get)
		require.NotNil(t, item.Post)
		require.NotNil(t, item.Put)
		if path != "/x/{a}/{b}" {
			continue
		}
		sawAB = true
		require.Equal(t, []string{"a", "b"}, mergePathParamNames(t, item.Get))
		require.Equal(t, "^(?:a)$", pathParamPattern(t, item.Get, "a"))
		require.Equal(t, "^(?:b)$", pathParamPattern(t, item.Get, "b"))
	}
	require.True(t, sawAB, "did not observe canonical /x/{a}/{b}")
}

func pathParamPattern(t *testing.T, op *openapi3.Operation, name string) string {
	t.Helper()
	require.NotNil(t, op)
	for _, p := range op.Parameters {
		if p == nil || p.Value == nil || p.Value.In != openapi3.ParameterInPath || p.Value.Name != name {
			continue
		}
		require.NotNil(t, p.Value.Schema)
		require.NotNil(t, p.Value.Schema.Value)
		return p.Value.Schema.Value.Pattern
	}
	t.Fatalf("missing path parameter %q", name)
	return ""
}

const referencedPathParamBaseYAML = `
openapi: 3.0.3
info:
  title: Files
  version: 1.0.0
paths:
  /files/{id}:
    parameters:
      - $ref: '#/components/parameters/ID'
    get:
      operationId: getFile
      responses:
        '200':
          description: ok
    delete:
      operationId: deleteFile
      responses:
        '200':
          description: ok
  /other/{id}:
    parameters:
      - $ref: '#/components/parameters/ID'
    get:
      operationId: getOther
      responses:
        '200':
          description: ok
components:
  parameters:
    ID:
      name: id
      in: path
      required: true
      schema:
        type: string
`

func TestMergePreserving_RenamedReferencedPathParamInlined(t *testing.T) {
	base, err := openapi3.NewLoader().LoadFromData([]byte(referencedPathParamBaseYAML))
	require.NoError(t, err)
	require.NoError(t, base.Validate(context.Background()))

	generated := FromSpec(&extract.Spec{
		Title:   "Files",
		Version: "1.0.0",
		Routes: []extract.Route{
			validateRoute(http.MethodGet, "/files/{fileID}"),
			validateRoute(http.MethodDelete, "/files/{fileID}"),
		},
	})

	merged := MergePreserving(base, generated)
	require.Contains(t, merged.Paths.Map(), "/files/{fileID}")
	require.NotContains(t, merged.Paths.Map(), "/files/{id}")
	require.Contains(t, merged.Paths.Map(), "/other/{id}")

	idComp := merged.Components.Parameters["ID"]
	require.NotNil(t, idComp)
	require.NotNil(t, idComp.Value)
	require.Equal(t, "id", idComp.Value.Name)

	other := merged.Paths.Value("/other/{id}")
	require.NotNil(t, other)
	require.NotEmpty(t, other.Parameters)
	require.Equal(t, "#/components/parameters/ID", other.Parameters[0].Ref)
	require.Equal(t, "id", other.Parameters[0].Value.Name)

	raw, err := MarshalYAML(merged)
	require.NoError(t, err)
	loaded, err := openapi3.NewLoader().LoadFromData(raw)
	require.NoError(t, err)
	require.NoError(t, loaded.Validate(context.Background()))

	files := loaded.Paths.Value("/files/{fileID}")
	require.NotNil(t, files)
	require.NotEmpty(t, files.Parameters)
	require.Empty(t, files.Parameters[0].Ref, "renamed referenced path param must be inlined")
	require.Equal(t, "fileID", files.Parameters[0].Value.Name)
	require.Equal(t, openapi3.ParameterInPath, files.Parameters[0].Value.In)
	require.True(t, files.Parameters[0].Value.Required)

	require.Equal(t, "id", loaded.Components.Parameters["ID"].Value.Name)
	require.Equal(t, "#/components/parameters/ID", loaded.Paths.Value("/other/{id}").Parameters[0].Ref)

	text := string(raw)
	filesBlock := yamlPathBlock(t, text, "/files/{fileID}")
	require.NotContains(t, filesBlock, "name: id")
	require.Contains(t, filesBlock, "name: fileID")
}

const referencedOpPathParamBaseYAML = `
openapi: 3.0.3
info:
  title: Files
  version: 1.0.0
paths:
  /files/{id}:
    get:
      operationId: getFile
      parameters:
        - $ref: '#/components/parameters/ID'
      responses:
        '200':
          description: ok
    delete:
      operationId: deleteFile
      parameters:
        - $ref: '#/components/parameters/ID'
      responses:
        '200':
          description: ok
components:
  parameters:
    ID:
      name: id
      in: path
      required: true
      schema:
        type: string
`

func TestMergePreserving_RenamedReferencedOperationPathParamInlined(t *testing.T) {
	base, err := openapi3.NewLoader().LoadFromData([]byte(referencedOpPathParamBaseYAML))
	require.NoError(t, err)
	require.NoError(t, base.Validate(context.Background()))

	generated := FromSpec(&extract.Spec{
		Title:   "Files",
		Version: "1.0.0",
		Routes: []extract.Route{
			validateRoute(http.MethodGet, "/files/{fileID}"),
			validateRoute(http.MethodDelete, "/files/{fileID}"),
		},
	})

	merged := MergePreserving(base, generated)
	require.Equal(t, "id", merged.Components.Parameters["ID"].Value.Name)

	raw, err := MarshalYAML(merged)
	require.NoError(t, err)
	loaded, err := openapi3.NewLoader().LoadFromData(raw)
	require.NoError(t, err)
	require.NoError(t, loaded.Validate(context.Background()))

	files := loaded.Paths.Value("/files/{fileID}")
	require.NotNil(t, files)
	require.NotNil(t, files.Get)
	require.NotNil(t, files.Delete)
	for _, op := range []*openapi3.Operation{files.Get, files.Delete} {
		names := mergePathParamNames(t, op)
		if len(files.Parameters) > 0 {
			require.Equal(t, "fileID", files.Parameters[0].Value.Name)
			continue
		}
		require.Equal(t, []string{"fileID"}, names)
		for _, p := range op.Parameters {
			if p.Value != nil && p.Value.In == openapi3.ParameterInPath {
				require.Empty(t, p.Ref)
			}
		}
	}
	require.Equal(t, "id", loaded.Components.Parameters["ID"].Value.Name)
}

func TestRewritePathItemTemplateNames_InlinesRenamedRefs(t *testing.T) {
	id := &openapi3.Parameter{
		Name:     "id",
		In:       openapi3.ParameterInPath,
		Required: true,
		Schema:   &openapi3.SchemaRef{Value: openapi3.NewStringSchema()},
	}
	item := &openapi3.PathItem{
		Parameters: openapi3.Parameters{{
			Ref:   "#/components/parameters/ID",
			Value: id,
		}},
		Get: &openapi3.Operation{
			Parameters: openapi3.Parameters{{
				Ref:   "#/components/parameters/ID",
				Value: id,
			}},
			Responses: openapi3.NewResponses(openapi3.WithStatus(200, &openapi3.ResponseRef{
				Value: &openapi3.Response{Description: strPtr("ok")},
			})),
		},
	}

	out := rewritePathItemTemplateNames(item, "/files/{id}", "/files/{fileID}")
	require.Empty(t, out.Parameters[0].Ref)
	require.Equal(t, "fileID", out.Parameters[0].Value.Name)
	require.True(t, out.Parameters[0].Value.Required)
	require.Empty(t, out.Get.Parameters[0].Ref)
	require.Equal(t, "fileID", out.Get.Parameters[0].Value.Name)
	require.Equal(t, "id", id.Name)
	require.Equal(t, "#/components/parameters/ID", item.Parameters[0].Ref)
	require.Equal(t, "id", item.Parameters[0].Value.Name)
	require.Equal(t, "#/components/parameters/ID", item.Get.Parameters[0].Ref)
}

func TestMergePreserving_GeneratedReferencedPathParamRewritten(t *testing.T) {
	base := FromSpec(&extract.Spec{
		Title:   "Files",
		Version: "1.0.0",
		Routes: []extract.Route{
			validateRoute(http.MethodGet, "/files/{fileID}"),
		},
	})

	generatedYAML := `
openapi: 3.0.3
info:
  title: Files
  version: 1.0.0
paths:
  /files/{id}:
    parameters:
      - $ref: '#/components/parameters/ID'
    get:
      operationId: getFile
      responses:
        '200':
          description: ok
    post:
      operationId: postFile
      responses:
        '200':
          description: ok
components:
  parameters:
    ID:
      name: id
      in: path
      required: true
      schema:
        type: string
`
	generated, err := openapi3.NewLoader().LoadFromData([]byte(generatedYAML))
	require.NoError(t, err)
	require.NoError(t, generated.Validate(context.Background()))

	merged := MergePreserving(base, generated)
	require.Equal(t, "id", merged.Components.Parameters["ID"].Value.Name)

	raw, err := MarshalYAML(merged)
	require.NoError(t, err)
	loaded, err := openapi3.NewLoader().LoadFromData(raw)
	require.NoError(t, err)
	require.NoError(t, loaded.Validate(context.Background()))

	var pathKey string
	var item *openapi3.PathItem
	for k, v := range loaded.Paths.Map() {
		if templatedPathShape(k) == "/files/{}" {
			pathKey = k
			item = v
			break
		}
	}
	require.NotEmpty(t, pathKey)
	require.NotNil(t, item)
	placeholder := pathTemplateNames(pathKey)
	require.Len(t, placeholder, 1)

	var declared []string
	for _, p := range item.Parameters {
		require.NotNil(t, p.Value)
		if p.Value.In == openapi3.ParameterInPath {
			declared = append(declared, p.Value.Name)
			if p.Value.Name != placeholder[0] {
				require.Empty(t, p.Ref, "renamed $ref must be inlined so the written name matches %s", placeholder[0])
			}
		}
	}
	for _, op := range item.Operations() {
		for _, p := range op.Parameters {
			if p == nil || p.Value == nil || p.Value.In != openapi3.ParameterInPath {
				continue
			}
			declared = append(declared, p.Value.Name)
			if p.Value.Name != placeholder[0] && p.Ref != "" {
				t.Fatalf("written %s still $ref %s with name %s", pathKey, p.Ref, p.Value.Name)
			}
		}
	}
	require.Contains(t, declared, placeholder[0])
	require.Equal(t, "id", loaded.Components.Parameters["ID"].Value.Name)
}

func yamlPathBlock(t *testing.T, text, path string) string {
	t.Helper()
	markers := []string{
		"  " + path + ":\n",
		"  \"" + path + "\":\n",
		"  '" + path + "':\n",
	}
	start := -1
	markerLen := 0
	for _, marker := range markers {
		if i := strings.Index(text, marker); i >= 0 {
			start = i
			markerLen = len(marker)
			break
		}
	}
	require.GreaterOrEqual(t, start, 0, "path %s not in YAML", path)
	rest := text[start+markerLen:]
	end := len(rest)
	for _, next := range []string{"\n  /", "\n  \"/", "\n  '/", "\ncomponents:"} {
		if i := strings.Index(rest, next); i >= 0 && i < end {
			end = i
		}
	}
	return rest[:end]
}

const itemsOverrideBaseYAML = `
openapi: 3.0.3
info:
  title: Items
  version: 1.0.0
paths:
  /items:
    parameters:
      - name: limit
        in: query
        description: page size
        schema:
          type: integer
          maximum: 100
    get:
      operationId: listItems
      parameters:
        - name: limit
          in: query
          schema:
            type: integer
            maximum: 10
      responses:
        '200':
          description: ok
    delete:
      operationId: deleteItems
      parameters:
        - name: limit
          in: query
          schema:
            type: integer
            maximum: 10
      responses:
        '200':
          description: ok
`

func TestMergePreserving_OperationLevelParameterOverride(t *testing.T) {
	base, err := openapi3.NewLoader().LoadFromData([]byte(itemsOverrideBaseYAML))
	require.NoError(t, err)
	require.NoError(t, base.Validate(context.Background()))

	const generatedYAML = `
openapi: 3.0.3
info:
  title: Items
  version: 1.0.0
paths:
  /items:
    get:
      operationId: listItems
      parameters:
        - name: limit
          in: query
          schema:
            type: integer
            maximum: 100
      responses:
        '200':
          description: ok
    post:
      operationId: createItem
      parameters:
        - name: limit
          in: query
          schema:
            type: integer
            maximum: 100
      responses:
        '200':
          description: ok
`
	generated, err := openapi3.NewLoader().LoadFromData([]byte(generatedYAML))
	require.NoError(t, err)
	require.NoError(t, generated.Validate(context.Background()))

	merged := MergePreserving(base, generated)
	item := merged.Paths.Value("/items")
	require.NotNil(t, item)
	require.NotNil(t, item.Get)
	require.NotNil(t, item.Post)
	require.NotNil(t, item.Delete)

	requireQueryMaximum(t, item.Parameters, "limit", 100)
	requireQueryMaximum(t, item.Get.Parameters, "limit", 10)
	requireQueryMaximum(t, item.Delete.Parameters, "limit", 10)
	require.Nil(t, item.Post.Parameters.GetByInAndName(openapi3.ParameterInQuery, "limit"))

	raw, err := MarshalYAML(merged)
	require.NoError(t, err)
	loaded, err := openapi3.NewLoader().LoadFromData(raw)
	require.NoError(t, err)
	require.NoError(t, loaded.Validate(context.Background()))

	got := loaded.Paths.Value("/items")
	requireQueryMaximum(t, got.Parameters, "limit", 100)
	requireQueryMaximum(t, got.Get.Parameters, "limit", 10)
	requireQueryMaximum(t, got.Delete.Parameters, "limit", 10)
	require.Equal(t, "page size", got.Parameters.GetByInAndName(openapi3.ParameterInQuery, "limit").Description)
}

func TestSchemaRefsEquivalent_UnresolvedRefs(t *testing.T) {
	a := &openapi3.SchemaRef{Ref: "#/components/schemas/A"}
	b := &openapi3.SchemaRef{Ref: "#/components/schemas/B"}
	sameA := &openapi3.SchemaRef{Ref: "#/components/schemas/A"}
	inline := &openapi3.SchemaRef{Value: &openapi3.Schema{}}
	noRefNilA := &openapi3.SchemaRef{}
	noRefNilB := &openapi3.SchemaRef{}

	require.False(t, schemaRefsEquivalent(a, b))
	require.True(t, schemaRefsEquivalent(a, sameA))
	require.False(t, schemaRefsEquivalent(a, inline))
	require.True(t, schemaRefsEquivalent(noRefNilA, noRefNilB))
}

func TestMergePreserving_OperationLevelParameterUnresolvedSchemaRefOverride(t *testing.T) {
	const pathRef = "#/components/schemas/A"
	const opRef = "#/components/schemas/B"

	base := itemsUnresolvedSchemaRefDoc(pathRef, map[string]string{
		http.MethodGet:    opRef,
		http.MethodDelete: opRef,
	})
	generated := itemsUnresolvedSchemaRefDoc(pathRef, map[string]string{
		http.MethodGet:  pathRef,
		http.MethodPost: pathRef,
	})
	requireUnresolvedQuerySchemaRef(t, base.Paths.Value("/items").Parameters, "filter", pathRef)
	requireUnresolvedQuerySchemaRef(t, base.Paths.Value("/items").Get.Parameters, "filter", opRef)
	requireUnresolvedQuerySchemaRef(t, generated.Paths.Value("/items").Get.Parameters, "filter", pathRef)

	merged := MergePreserving(base, generated)
	item := merged.Paths.Value("/items")
	require.NotNil(t, item)
	require.NotNil(t, item.Get)
	require.NotNil(t, item.Post)
	require.NotNil(t, item.Delete)

	requireUnresolvedQuerySchemaRef(t, item.Parameters, "filter", pathRef)
	requireUnresolvedQuerySchemaRef(t, item.Get.Parameters, "filter", opRef)
	requireUnresolvedQuerySchemaRef(t, item.Delete.Parameters, "filter", opRef)
	require.Nil(t, item.Post.Parameters.GetByInAndName(openapi3.ParameterInQuery, "filter"))

	raw, err := MarshalYAML(merged)
	require.NoError(t, err)
	text := string(raw)
	require.Contains(t, text, pathRef)
	require.Contains(t, text, opRef)

	loaded, err := openapi3.NewLoader().LoadFromData(raw)
	require.NoError(t, err)
	require.NoError(t, loaded.Validate(context.Background()))

	got := loaded.Paths.Value("/items")
	requireQuerySchemaRef(t, got.Parameters, "filter", pathRef)
	requireQuerySchemaRef(t, got.Get.Parameters, "filter", opRef)
	requireQuerySchemaRef(t, got.Delete.Parameters, "filter", opRef)
	require.Nil(t, got.Post.Parameters.GetByInAndName(openapi3.ParameterInQuery, "filter"))
}

func TestMergePreserving_OperationLevelParameterSameUnresolvedSchemaRefDeduped(t *testing.T) {
	const pathRef = "#/components/schemas/A"

	base := itemsUnresolvedSchemaRefDoc(pathRef, map[string]string{
		http.MethodGet: pathRef,
	})
	generated := itemsUnresolvedSchemaRefDoc(pathRef, map[string]string{
		http.MethodGet: pathRef,
	})
	requireUnresolvedQuerySchemaRef(t, base.Paths.Value("/items").Parameters, "filter", pathRef)
	requireUnresolvedQuerySchemaRef(t, base.Paths.Value("/items").Get.Parameters, "filter", pathRef)

	merged := MergePreserving(base, generated)
	item := merged.Paths.Value("/items")
	require.NotNil(t, item)
	require.NotNil(t, item.Get)
	requireUnresolvedQuerySchemaRef(t, item.Parameters, "filter", pathRef)
	require.Nil(t, item.Get.Parameters.GetByInAndName(openapi3.ParameterInQuery, "filter"),
		"operation-level parameter with the same unresolved $ref as the path-level one must be stripped")

	raw, err := MarshalYAML(merged)
	require.NoError(t, err)
	loaded, err := openapi3.NewLoader().LoadFromData(raw)
	require.NoError(t, err)
	require.NoError(t, loaded.Validate(context.Background()))
	got := loaded.Paths.Value("/items")
	requireQuerySchemaRef(t, got.Parameters, "filter", pathRef)
	require.Nil(t, got.Get.Parameters.GetByInAndName(openapi3.ParameterInQuery, "filter"))
}

func TestMergePreserving_GeneratedOperationParamDiffersWins(t *testing.T) {
	base, err := openapi3.NewLoader().LoadFromData([]byte(itemsOverrideBaseYAML))
	require.NoError(t, err)
	require.NoError(t, base.Validate(context.Background()))

	const generatedYAML = `
openapi: 3.0.3
info:
  title: Items
  version: 1.0.0
paths:
  /items:
    get:
      operationId: listItems
      parameters:
        - name: limit
          in: query
          schema:
            type: string
      responses:
        '200':
          description: ok
`
	generated, err := openapi3.NewLoader().LoadFromData([]byte(generatedYAML))
	require.NoError(t, err)
	require.NoError(t, generated.Validate(context.Background()))

	merged := MergePreserving(base, generated)
	item := merged.Paths.Value("/items")
	require.NotNil(t, item.Get)
	getLimit := item.Get.Parameters.GetByInAndName(openapi3.ParameterInQuery, "limit")
	require.NotNil(t, getLimit)
	require.NotNil(t, getLimit.Schema)
	require.NotNil(t, getLimit.Schema.Value)
	require.True(t, getLimit.Schema.Value.Type.Is(openapi3.TypeString))
	require.Nil(t, getLimit.Schema.Value.Max)
	requireQueryMaximum(t, item.Delete.Parameters, "limit", 10)
	requireQueryMaximum(t, item.Parameters, "limit", 100)

	raw, err := MarshalYAML(merged)
	require.NoError(t, err)
	loaded, err := openapi3.NewLoader().LoadFromData(raw)
	require.NoError(t, err)
	require.NoError(t, loaded.Validate(context.Background()))
	got := loaded.Paths.Value("/items").Get.Parameters.GetByInAndName(openapi3.ParameterInQuery, "limit")
	require.NotNil(t, got)
	require.True(t, got.Schema.Value.Type.Is(openapi3.TypeString))
}

func TestMergePreserving_DocOnlyOperationParamDeduped(t *testing.T) {
	const baseYAML = `
openapi: 3.0.3
info:
  title: Items
  version: 1.0.0
paths:
  /items:
    parameters:
      - name: limit
        in: query
        description: page size
        example: 20
        schema:
          title: Limit
          description: max rows
          type: integer
          example: 20
    get:
      operationId: listItems
      responses:
        '200':
          description: ok
`
	base, err := openapi3.NewLoader().LoadFromData([]byte(baseYAML))
	require.NoError(t, err)
	require.NoError(t, base.Validate(context.Background()))

	const generatedYAML = `
openapi: 3.0.3
info:
  title: Items
  version: 1.0.0
paths:
  /items:
    get:
      operationId: listItems
      parameters:
        - name: limit
          in: query
          schema:
            type: integer
      responses:
        '200':
          description: ok
`
	generated, err := openapi3.NewLoader().LoadFromData([]byte(generatedYAML))
	require.NoError(t, err)
	require.NoError(t, generated.Validate(context.Background()))

	merged := MergePreserving(base, generated)
	item := merged.Paths.Value("/items")
	require.NotNil(t, item)
	pathLimit := item.Parameters.GetByInAndName(openapi3.ParameterInQuery, "limit")
	require.NotNil(t, pathLimit)
	require.Equal(t, "page size", pathLimit.Description)
	require.NotNil(t, item.Get)
	require.Nil(t, item.Get.Parameters.GetByInAndName(openapi3.ParameterInQuery, "limit"),
		"generated copy that differs only in documentation must be stripped")

	raw, err := MarshalYAML(merged)
	require.NoError(t, err)
	loaded, err := openapi3.NewLoader().LoadFromData(raw)
	require.NoError(t, err)
	require.NoError(t, loaded.Validate(context.Background()))
	got := loaded.Paths.Value("/items")
	require.Nil(t, got.Get.Parameters.GetByInAndName(openapi3.ParameterInQuery, "limit"))
	require.Equal(t, "page size", got.Parameters.GetByInAndName(openapi3.ParameterInQuery, "limit").Description)
}

func TestRewriteLocalPathPointer(t *testing.T) {
	remaps := map[string]string{
		"/files/{id}": "/files/{fileID}",
	}
	got, ok := rewriteLocalPathPointer("#/paths/~1files~1{id}", remaps)
	require.True(t, ok)
	require.Equal(t, "#/paths/~1files~1{fileID}", got)

	got, ok = rewriteLocalPathPointer("#/paths/~1files~1{id}/get", remaps)
	require.True(t, ok)
	require.Equal(t, "#/paths/~1files~1{fileID}/get", got)

	got, ok = rewriteLocalPathPointer("#/paths/~1files~1{id}~1contents", remaps)
	require.False(t, ok)
	require.Equal(t, "#/paths/~1files~1{id}~1contents", got)

	got, ok = rewriteLocalPathPointer("#/paths/~1files~1{id}~1contents/get", remaps)
	require.False(t, ok)
	require.Equal(t, "#/paths/~1files~1{id}~1contents/get", got)

	got, ok = rewriteLocalPathPointer("https://example.com/openapi.yaml#/paths/~1files~1{id}", remaps)
	require.False(t, ok)
	require.Equal(t, "https://example.com/openapi.yaml#/paths/~1files~1{id}", got)

	got, ok = rewriteLocalPathPointer("#/components/callbacks/OnEvent", remaps)
	require.False(t, ok)
	require.Equal(t, "#/components/callbacks/OnEvent", got)

	got, ok = rewriteLocalPathPointer("#/paths/~1files~1%7Bid%7D", remaps)
	require.True(t, ok)
	require.Equal(t, "#/paths/~1files~1{fileID}", got)

	got, ok = rewriteLocalPathPointer("#/paths/~1files~1%7Bid%7D/get", remaps)
	require.True(t, ok)
	require.Equal(t, "#/paths/~1files~1{fileID}/get", got)

	got, ok = rewriteLocalPathPointer("#/paths/~1files~1%7bid%7d", remaps)
	require.True(t, ok)
	require.Equal(t, "#/paths/~1files~1{fileID}", got)

	got, ok = rewriteLocalPathPointer("#/paths/~1files~1%7bid%7d/get", remaps)
	require.True(t, ok)
	require.Equal(t, "#/paths/~1files~1{fileID}/get", got)

	got, ok = rewriteLocalPathPointer("#/paths/~1files~1%ZZ", remaps)
	require.False(t, ok)
	require.Equal(t, "#/paths/~1files~1%ZZ", got)

	got, ok = rewriteLocalPathPointer("#/paths/~1files~1%", remaps)
	require.False(t, ok)
	require.Equal(t, "#/paths/~1files~1%", got)

	got, ok = rewriteLocalPathPointer("#/paths/~1files~1%7Bid%7D%2Fget", remaps)
	require.True(t, ok)
	require.Equal(t, "#/paths/~1files~1{fileID}/get", got)

	got, ok = rewriteLocalPathPointer("#/paths/~1files~1%7Bid%7D%2fget", remaps)
	require.True(t, ok)
	require.Equal(t, "#/paths/~1files~1{fileID}/get", got)

	got, ok = rewriteLocalPathPointer("#%2Fpaths%2F~1files~1%7Bid%7D%2Fget", remaps)
	require.True(t, ok)
	require.Equal(t, "#/paths/~1files~1{fileID}/get", got)

	got, ok = rewriteLocalPathPointer("#%2Fpaths%2F~1files~1{id}", remaps)
	require.True(t, ok)
	require.Equal(t, "#/paths/~1files~1{fileID}", got)

	got, ok = rewriteLocalPathPointer("#%2Fpaths%2F~1files~1{id}%ZZ", remaps)
	require.False(t, ok)
	require.Equal(t, "#%2Fpaths%2F~1files~1{id}%ZZ", got)

	got, ok = rewriteLocalPathPointer("x#%2Fpaths%2F~1files~1%7Bid%7D%2Fget", remaps)
	require.False(t, ok)
	require.Equal(t, "x#%2Fpaths%2F~1files~1%7Bid%7D%2Fget", got)

	pctRemaps := map[string]string{
		"/files/%25/{id}": "/files/%25/{fileID}",
		"/files/{id}":     "/files/%25/{fileID}",
	}
	got, ok = rewriteLocalPathPointer("#/paths/~1files~1%2525~1{id}", pctRemaps)
	require.True(t, ok)
	require.Equal(t, "#/paths/~1files~1%2525~1{fileID}", got)

	got, ok = rewriteLocalPathPointer("#/paths/~1files~1%2525~1{id}/get", pctRemaps)
	require.True(t, ok)
	require.Equal(t, "#/paths/~1files~1%2525~1{fileID}/get", got)

	got, ok = rewriteLocalPathPointer("#/paths/~1files~1{id}", pctRemaps)
	require.True(t, ok)
	require.Equal(t, "#/paths/~1files~1%2525~1{fileID}", got)

	got, ok = rewriteLocalPathPointer("#/paths/~1files~1%2525~1{id}/foo%2525bar", pctRemaps)
	require.True(t, ok)
	require.Equal(t, "#/paths/~1files~1%2525~1{fileID}/foo%2525bar", got)

	got, ok = rewriteLocalPathPointer("#/paths/~1files~1{id}", remaps)
	require.True(t, ok)
	require.Equal(t, "#/paths/~1files~1{fileID}", got)
}

const pathRefBaseYAML = `
openapi: 3.0.3
info:
  title: Files
  version: 1.0.0
paths:
  /files/{id}:
    parameters:
      - name: id
        in: path
        required: true
        schema:
          type: string
    get:
      operationId: getFile
      callbacks:
        onFetch:
          '{$request.body#/callbackUrl}':
            $ref: '#/paths/~1files~1{id}'
        nested:
          '{$request.body#/nested}':
            post:
              operationId: nestedPost
              callbacks:
                inner:
                  '{$request.body#/inner}':
                    $ref: '#/paths/~1files~1{id}'
              responses:
                '200':
                  description: ok
                  links:
                    nestedFile:
                      operationRef: '#/paths/~1files~1{id}/get'
      responses:
        '200':
          description: ok
          links:
            self:
              operationRef: '#/paths/~1files~1{id}'
            withGet:
              operationRef: '#/paths/~1files~1{id}/get'
            prefix:
              operationRef: '#/paths/~1files~1{id}~1contents'
            external:
              operationRef: 'https://example.com/openapi.yaml#/paths/~1files~1{id}'
  /files/{id}/contents:
    parameters:
      - name: id
        in: path
        required: true
        schema:
          type: string
    get:
      operationId: getContents
      responses:
        '200':
          description: ok
components:
  callbacks:
    OnEvent:
      '{$request.body#/url}':
        $ref: '#/paths/~1files~1{id}'
  links:
    GetFile:
      operationRef: '#/paths/~1files~1{id}'
    GetFileOp:
      operationRef: '#/paths/~1files~1{id}/get'
    Prefix:
      operationRef: '#/paths/~1files~1{id}~1contents'
  responses:
    FileOK:
      description: ok
      links:
        file:
          operationRef: '#/paths/~1files~1{id}/get'
`

func TestMergePreserving_RetargetsLocalPathRefs(t *testing.T) {
	base, err := openapi3.NewLoader().LoadFromData([]byte(pathRefBaseYAML))
	require.NoError(t, err)
	require.NoError(t, base.Validate(context.Background()))

	baseCallbackRef := base.Components.Callbacks["OnEvent"].Value.Value("{$request.body#/url}").Ref
	baseLinkRef := base.Components.Links["GetFile"].Value.OperationRef
	baseOpLink := base.Paths.Value("/files/{id}").Get.Responses.Value("200").Value.Links["self"].Value.OperationRef
	require.Equal(t, "#/paths/~1files~1{id}", baseCallbackRef)
	require.Equal(t, "#/paths/~1files~1{id}", baseLinkRef)

	generated := FromSpec(&extract.Spec{
		Title:   "Files",
		Version: "1.0.0",
		Routes:  []extract.Route{validateRoute(http.MethodGet, "/files/{fileID}")},
	})

	merged := MergePreserving(base, generated)
	require.Contains(t, merged.Paths.Map(), "/files/{fileID}")
	require.NotContains(t, merged.Paths.Map(), "/files/{id}")
	require.Contains(t, merged.Paths.Map(), "/files/{id}/contents")

	require.Equal(t, "#/paths/~1files~1{id}", base.Components.Callbacks["OnEvent"].Value.Value("{$request.body#/url}").Ref)
	require.Equal(t, "#/paths/~1files~1{id}", base.Components.Links["GetFile"].Value.OperationRef)
	require.Equal(t, "#/paths/~1files~1{id}", baseOpLink)
	require.Equal(t, "#/paths/~1files~1{id}", base.Paths.Value("/files/{id}").Get.Responses.Value("200").Value.Links["self"].Value.OperationRef)

	require.Equal(t, "#/paths/~1files~1{fileID}", merged.Components.Callbacks["OnEvent"].Value.Value("{$request.body#/url}").Ref)
	require.Equal(t, "#/paths/~1files~1{fileID}", merged.Components.Links["GetFile"].Value.OperationRef)
	require.Equal(t, "#/paths/~1files~1{fileID}/get", merged.Components.Links["GetFileOp"].Value.OperationRef)
	require.Equal(t, "#/paths/~1files~1{id}~1contents", merged.Components.Links["Prefix"].Value.OperationRef)
	require.Equal(t, "#/paths/~1files~1{fileID}/get", merged.Components.Responses["FileOK"].Value.Links["file"].Value.OperationRef)

	get := merged.Paths.Value("/files/{fileID}").Get
	require.NotNil(t, get)
	require.Equal(t, "#/paths/~1files~1{fileID}", get.Callbacks["onFetch"].Value.Value("{$request.body#/callbackUrl}").Ref)
	nested := get.Callbacks["nested"].Value.Value("{$request.body#/nested}")
	require.NotNil(t, nested)
	require.NotNil(t, nested.Post)
	require.Equal(t, "#/paths/~1files~1{fileID}", nested.Post.Callbacks["inner"].Value.Value("{$request.body#/inner}").Ref)
	require.Equal(t, "#/paths/~1files~1{fileID}/get", nested.Post.Responses.Value("200").Value.Links["nestedFile"].Value.OperationRef)

	links := get.Responses.Value("200").Value.Links
	require.Equal(t, "#/paths/~1files~1{fileID}", links["self"].Value.OperationRef)
	require.Equal(t, "#/paths/~1files~1{fileID}/get", links["withGet"].Value.OperationRef)
	require.Equal(t, "#/paths/~1files~1{id}~1contents", links["prefix"].Value.OperationRef)
	require.Equal(t, "https://example.com/openapi.yaml#/paths/~1files~1{id}", links["external"].Value.OperationRef)

	raw, err := MarshalYAML(merged)
	require.NoError(t, err)
	text := string(raw)
	require.Regexp(t, `(?m)\$ref: ['"]#/paths/~1files~1\{fileID\}['"]`, text)
	require.Contains(t, text, "#/paths/~1files~1{fileID}/get")
	require.Contains(t, text, "#/paths/~1files~1{id}~1contents")
	require.NotRegexp(t, `(?m)\$ref: ['"]#/paths/~1files~1\{id\}['"]`, text)
	require.Contains(t, text, "https://example.com/openapi.yaml#/paths/~1files~1{id}")

	loaded, err := openapi3.NewLoader().LoadFromData(raw)
	require.NoError(t, err)
	require.NoError(t, loaded.Validate(context.Background()))
	require.Equal(t, "#/paths/~1files~1{fileID}", loaded.Components.Callbacks["OnEvent"].Value.Value("{$request.body#/url}").Ref)
	require.Equal(t, "#/paths/~1files~1{fileID}", loaded.Components.Links["GetFile"].Value.OperationRef)
	require.Equal(t, "#/paths/~1files~1{fileID}/get", loaded.Components.Links["GetFileOp"].Value.OperationRef)
	require.Equal(t, "#/paths/~1files~1{id}~1contents", loaded.Components.Links["Prefix"].Value.OperationRef)
	require.Equal(t, "#/paths/~1files~1{fileID}", loaded.Paths.Value("/files/{fileID}").Get.Responses.Value("200").Value.Links["self"].Value.OperationRef)
	require.Equal(t, "#/paths/~1files~1{id}~1contents", loaded.Paths.Value("/files/{fileID}").Get.Responses.Value("200").Value.Links["prefix"].Value.OperationRef)
}

const pathRefPercentBaseYAML = `
openapi: 3.0.3
info:
  title: Files
  version: 1.0.0
paths:
  /files/{id}:
    parameters:
      - name: id
        in: path
        required: true
        schema:
          type: string
    get:
      operationId: getFile
      callbacks:
        onFetch:
          '{$request.body#/callbackUrl}':
            $ref: '#/paths/~1files~1%7Bid%7D'
        nested:
          '{$request.body#/nested}':
            post:
              operationId: nestedPost
              callbacks:
                inner:
                  '{$request.body#/inner}':
                    $ref: '#/paths/~1files~1%7Bid%7D'
              responses:
                '200':
                  description: ok
                  links:
                    nestedFile:
                      operationRef: '#/paths/~1files~1%7Bid%7D/get'
      responses:
        '200':
          description: ok
          links:
            self:
              operationRef: '#/paths/~1files~1%7Bid%7D'
            withGet:
              operationRef: '#/paths/~1files~1%7Bid%7D/get'
            prefix:
              operationRef: '#/paths/~1files~1{id}~1contents'
            external:
              operationRef: 'https://example.com/openapi.yaml#/paths/~1files~1%7Bid%7D'
  /files/{id}/contents:
    parameters:
      - name: id
        in: path
        required: true
        schema:
          type: string
    get:
      operationId: getContents
      responses:
        '200':
          description: ok
components:
  callbacks:
    OnEvent:
      '{$request.body#/url}':
        $ref: '#/paths/~1files~1%7Bid%7D'
  links:
    GetFile:
      operationRef: '#/paths/~1files~1%7Bid%7D'
    GetFileOp:
      operationRef: '#/paths/~1files~1%7Bid%7D/get'
    Prefix:
      operationRef: '#/paths/~1files~1{id}~1contents'
  responses:
    FileOK:
      description: ok
      links:
        file:
          operationRef: '#/paths/~1files~1%7Bid%7D/get'
`

func TestMergePreserving_RetargetsPercentEncodedLocalPathRefs(t *testing.T) {
	base, err := openapi3.NewLoader().LoadFromData([]byte(pathRefPercentBaseYAML))
	require.NoError(t, err)
	require.NoError(t, base.Validate(context.Background()))

	const oldRef = "#/paths/~1files~1%7Bid%7D"
	const oldOpRef = "#/paths/~1files~1%7Bid%7D/get"
	baseCallbackRef := base.Components.Callbacks["OnEvent"].Value.Value("{$request.body#/url}").Ref
	baseLinkRef := base.Components.Links["GetFile"].Value.OperationRef
	baseOpLink := base.Paths.Value("/files/{id}").Get.Responses.Value("200").Value.Links["self"].Value.OperationRef
	require.Equal(t, oldRef, baseCallbackRef)
	require.Equal(t, oldRef, baseLinkRef)
	require.Equal(t, oldRef, baseOpLink)

	generated := FromSpec(&extract.Spec{
		Title:   "Files",
		Version: "1.0.0",
		Routes:  []extract.Route{validateRoute(http.MethodGet, "/files/{fileID}")},
	})

	merged := MergePreserving(base, generated)
	require.Contains(t, merged.Paths.Map(), "/files/{fileID}")
	require.NotContains(t, merged.Paths.Map(), "/files/{id}")
	require.Contains(t, merged.Paths.Map(), "/files/{id}/contents")

	require.Equal(t, oldRef, base.Components.Callbacks["OnEvent"].Value.Value("{$request.body#/url}").Ref)
	require.Equal(t, oldRef, base.Components.Links["GetFile"].Value.OperationRef)
	require.Equal(t, oldRef, baseOpLink)
	require.Equal(t, oldRef, base.Paths.Value("/files/{id}").Get.Responses.Value("200").Value.Links["self"].Value.OperationRef)
	require.Equal(t, oldOpRef, base.Components.Links["GetFileOp"].Value.OperationRef)
	require.Equal(t, oldOpRef, base.Components.Responses["FileOK"].Value.Links["file"].Value.OperationRef)

	const newRef = "#/paths/~1files~1{fileID}"
	const newOpRef = "#/paths/~1files~1{fileID}/get"
	require.Equal(t, newRef, merged.Components.Callbacks["OnEvent"].Value.Value("{$request.body#/url}").Ref)
	require.Equal(t, newRef, merged.Components.Links["GetFile"].Value.OperationRef)
	require.Equal(t, newOpRef, merged.Components.Links["GetFileOp"].Value.OperationRef)
	require.Equal(t, "#/paths/~1files~1{id}~1contents", merged.Components.Links["Prefix"].Value.OperationRef)
	require.Equal(t, newOpRef, merged.Components.Responses["FileOK"].Value.Links["file"].Value.OperationRef)

	get := merged.Paths.Value("/files/{fileID}").Get
	require.NotNil(t, get)
	require.Equal(t, newRef, get.Callbacks["onFetch"].Value.Value("{$request.body#/callbackUrl}").Ref)
	nested := get.Callbacks["nested"].Value.Value("{$request.body#/nested}")
	require.NotNil(t, nested)
	require.NotNil(t, nested.Post)
	require.Equal(t, newRef, nested.Post.Callbacks["inner"].Value.Value("{$request.body#/inner}").Ref)
	require.Equal(t, newOpRef, nested.Post.Responses.Value("200").Value.Links["nestedFile"].Value.OperationRef)

	links := get.Responses.Value("200").Value.Links
	require.Equal(t, newRef, links["self"].Value.OperationRef)
	require.Equal(t, newOpRef, links["withGet"].Value.OperationRef)
	require.Equal(t, "#/paths/~1files~1{id}~1contents", links["prefix"].Value.OperationRef)
	require.Equal(t, "https://example.com/openapi.yaml#/paths/~1files~1%7Bid%7D", links["external"].Value.OperationRef)

	raw, err := MarshalYAML(merged)
	require.NoError(t, err)
	text := string(raw)
	require.Regexp(t, `(?m)\$ref: ['"]#/paths/~1files~1\{fileID\}['"]`, text)
	require.Contains(t, text, "#/paths/~1files~1{fileID}/get")
	require.Contains(t, text, "#/paths/~1files~1{id}~1contents")
	require.NotRegexp(t, `(?m)\$ref: ['"]#/paths/~1files~1%7Bid%7D['"]`, text)
	require.NotRegexp(t, `(?m)operationRef: ['"]#/paths/~1files~1%7Bid%7D`, text)
	require.Contains(t, text, "https://example.com/openapi.yaml#/paths/~1files~1%7Bid%7D")

	loaded, err := openapi3.NewLoader().LoadFromData(raw)
	require.NoError(t, err)
	require.NoError(t, loaded.Validate(context.Background()))
	require.Equal(t, newRef, loaded.Components.Callbacks["OnEvent"].Value.Value("{$request.body#/url}").Ref)
	require.Equal(t, newRef, loaded.Components.Links["GetFile"].Value.OperationRef)
	require.Equal(t, newOpRef, loaded.Components.Links["GetFileOp"].Value.OperationRef)
	require.Equal(t, "#/paths/~1files~1{id}~1contents", loaded.Components.Links["Prefix"].Value.OperationRef)
	require.Equal(t, newOpRef, loaded.Components.Responses["FileOK"].Value.Links["file"].Value.OperationRef)
	require.Equal(t, newRef, loaded.Paths.Value("/files/{fileID}").Get.Callbacks["onFetch"].Value.Value("{$request.body#/callbackUrl}").Ref)
	require.Equal(t, newRef, loaded.Paths.Value("/files/{fileID}").Get.Responses.Value("200").Value.Links["self"].Value.OperationRef)
	require.Equal(t, newOpRef, loaded.Paths.Value("/files/{fileID}").Get.Responses.Value("200").Value.Links["withGet"].Value.OperationRef)
}

const pathRefPercentSeparatorBaseYAML = `
openapi: 3.0.3
info:
  title: Files
  version: 1.0.0
paths:
  /files/{id}:
    parameters:
      - name: id
        in: path
        required: true
        schema:
          type: string
    get:
      operationId: getFile
      callbacks:
        onFetch:
          '{$request.body#/callbackUrl}':
            $ref: '#%2Fpaths%2F~1files~1%7Bid%7D'
      responses:
        '200':
          description: ok
          links:
            self:
              operationRef: '#/paths/~1files~1%7Bid%7D%2Fget'
`

func TestMergePreserving_RetargetsPercentEncodedSeparatorPathRefs(t *testing.T) {
	base, err := openapi3.NewLoader().LoadFromData([]byte(pathRefPercentSeparatorBaseYAML))
	require.NoError(t, err)

	const oldCallbackRef = "#%2Fpaths%2F~1files~1%7Bid%7D"
	const oldOpRef = "#/paths/~1files~1%7Bid%7D%2Fget"
	baseCallbackRef := base.Paths.Value("/files/{id}").Get.Callbacks["onFetch"].Value.Value("{$request.body#/callbackUrl}").Ref
	baseOpRef := base.Paths.Value("/files/{id}").Get.Responses.Value("200").Value.Links["self"].Value.OperationRef
	require.Equal(t, oldCallbackRef, baseCallbackRef)
	require.Equal(t, oldOpRef, baseOpRef)

	generated := FromSpec(&extract.Spec{
		Title:   "Files",
		Version: "1.0.0",
		Routes:  []extract.Route{validateRoute(http.MethodGet, "/files/{fileID}")},
	})

	merged := MergePreserving(base, generated)
	require.Contains(t, merged.Paths.Map(), "/files/{fileID}")
	require.NotContains(t, merged.Paths.Map(), "/files/{id}")

	require.Equal(t, oldCallbackRef, base.Paths.Value("/files/{id}").Get.Callbacks["onFetch"].Value.Value("{$request.body#/callbackUrl}").Ref)
	require.Equal(t, oldOpRef, base.Paths.Value("/files/{id}").Get.Responses.Value("200").Value.Links["self"].Value.OperationRef)

	const newRef = "#/paths/~1files~1{fileID}"
	const newOpRef = "#/paths/~1files~1{fileID}/get"
	get := merged.Paths.Value("/files/{fileID}").Get
	require.NotNil(t, get)
	require.Equal(t, newRef, get.Callbacks["onFetch"].Value.Value("{$request.body#/callbackUrl}").Ref)
	require.Equal(t, newOpRef, get.Responses.Value("200").Value.Links["self"].Value.OperationRef)

	raw, err := MarshalYAML(merged)
	require.NoError(t, err)
	text := string(raw)
	require.Regexp(t, `(?m)\$ref: ['"]#/paths/~1files~1\{fileID\}['"]`, text)
	require.Contains(t, text, "#/paths/~1files~1{fileID}/get")
	require.NotContains(t, text, "%2F")
	require.NotContains(t, text, "%7Bid%7D")

	loaded, err := openapi3.NewLoader().LoadFromData(raw)
	require.NoError(t, err)
	require.NoError(t, loaded.Validate(context.Background()))
	require.Equal(t, newRef, loaded.Paths.Value("/files/{fileID}").Get.Callbacks["onFetch"].Value.Value("{$request.body#/callbackUrl}").Ref)
	require.Equal(t, newOpRef, loaded.Paths.Value("/files/{fileID}").Get.Responses.Value("200").Value.Links["self"].Value.OperationRef)
}

const pathRefPercent25KeyBaseYAML = `
openapi: 3.0.3
info:
  title: Files
  version: 1.0.0
paths:
  "/files/%25/{id}":
    parameters:
      - name: id
        in: path
        required: true
        schema:
          type: string
    get:
      operationId: getFile
      callbacks:
        onFetch:
          '{$request.body#/callbackUrl}':
            $ref: '#/paths/~1files~1%2525~1{id}'
      responses:
        '200':
          description: ok
          links:
            self:
              operationRef: '#/paths/~1files~1%2525~1{id}/get'
`

func TestMergePreserving_RetargetsPercent25PathKeyRefs(t *testing.T) {
	base, err := openapi3.NewLoader().LoadFromData([]byte(pathRefPercent25KeyBaseYAML))
	require.NoError(t, err)
	require.NoError(t, base.Validate(context.Background()))

	const oldCallbackRef = "#/paths/~1files~1%2525~1{id}"
	const oldOpRef = "#/paths/~1files~1%2525~1{id}/get"
	baseCallbackRef := base.Paths.Value("/files/%25/{id}").Get.Callbacks["onFetch"].Value.Value("{$request.body#/callbackUrl}").Ref
	baseOpRef := base.Paths.Value("/files/%25/{id}").Get.Responses.Value("200").Value.Links["self"].Value.OperationRef
	require.Equal(t, oldCallbackRef, baseCallbackRef)
	require.Equal(t, oldOpRef, baseOpRef)

	generated := FromSpec(&extract.Spec{
		Title:   "Files",
		Version: "1.0.0",
		Routes:  []extract.Route{validateRoute(http.MethodGet, "/files/%25/{fileID}")},
	})

	merged := MergePreserving(base, generated)
	require.Contains(t, merged.Paths.Map(), "/files/%25/{fileID}")
	require.NotContains(t, merged.Paths.Map(), "/files/%25/{id}")

	require.Equal(t, oldCallbackRef, base.Paths.Value("/files/%25/{id}").Get.Callbacks["onFetch"].Value.Value("{$request.body#/callbackUrl}").Ref)
	require.Equal(t, oldOpRef, base.Paths.Value("/files/%25/{id}").Get.Responses.Value("200").Value.Links["self"].Value.OperationRef)

	const newRef = "#/paths/~1files~1%2525~1{fileID}"
	const newOpRef = "#/paths/~1files~1%2525~1{fileID}/get"
	get := merged.Paths.Value("/files/%25/{fileID}").Get
	require.NotNil(t, get)
	require.Equal(t, newRef, get.Callbacks["onFetch"].Value.Value("{$request.body#/callbackUrl}").Ref)
	require.Equal(t, newOpRef, get.Responses.Value("200").Value.Links["self"].Value.OperationRef)

	raw, err := MarshalYAML(merged)
	require.NoError(t, err)
	text := string(raw)
	require.Contains(t, text, "%2525")
	require.Regexp(t, `(?m)\$ref: ['"]#/paths/~1files~1%2525~1\{fileID\}['"]`, text)
	require.Contains(t, text, "#/paths/~1files~1%2525~1{fileID}/get")

	loaded, err := openapi3.NewLoader().LoadFromData(raw)
	require.NoError(t, err)
	require.NoError(t, loaded.Validate(context.Background()))

	target := loaded.Paths.Value("/files/%25/{fileID}")
	require.NotNil(t, target)
	loadedGet := target.Get
	require.NotNil(t, loadedGet)
	require.Equal(t, newRef, loadedGet.Callbacks["onFetch"].Value.Value("{$request.body#/callbackUrl}").Ref)
	require.Equal(t, newOpRef, loadedGet.Responses.Value("200").Value.Links["self"].Value.OperationRef)

	resolved := loadedGet.Callbacks["onFetch"].Value.Value("{$request.body#/callbackUrl}")
	require.NotNil(t, resolved)
	require.NotNil(t, resolved.Get)
	require.Equal(t, target.Get.OperationID, resolved.Get.OperationID)
	require.Equal(t, target.Get, resolved.Get)
}

func TestMergePreserving_GeneratedResponseMapsUnchanged(t *testing.T) {
	desc := "ok"
	header := func() *openapi3.HeaderRef {
		return &openapi3.HeaderRef{Value: &openapi3.Header{Parameter: openapi3.Parameter{
			Schema: &openapi3.SchemaRef{Value: openapi3.NewStringSchema()},
		}}}
	}
	link := func() *openapi3.LinkRef {
		return &openapi3.LinkRef{Value: &openapi3.Link{OperationID: "getX"}}
	}
	op := func(headers openapi3.Headers, links openapi3.Links) *openapi3.Operation {
		return &openapi3.Operation{
			OperationID: "getX",
			Responses: openapi3.NewResponses(openapi3.WithStatus(200, &openapi3.ResponseRef{
				Value: &openapi3.Response{Description: &desc, Headers: headers, Links: links},
			})),
		}
	}

	genHeaders := openapi3.Headers{"X-Gen": header()}
	genLinks := openapi3.Links{"gen": link()}
	baseHeaders := openapi3.Headers{"X-Gen": header(), "X-Base": header()}
	baseLinks := openapi3.Links{"gen": link(), "base": link()}

	basePaths := openapi3.NewPaths()
	basePaths.Set("/x", &openapi3.PathItem{Get: op(baseHeaders, baseLinks)})
	base := &openapi3.T{
		OpenAPI: Version303,
		Info:    &openapi3.Info{Title: "API", Version: "1.0.0"},
		Paths:   basePaths,
	}
	genPaths := openapi3.NewPaths()
	genPaths.Set("/x", &openapi3.PathItem{Get: op(genHeaders, genLinks)})
	generated := &openapi3.T{
		OpenAPI: Version303,
		Info:    &openapi3.Info{Title: "API", Version: "1.0.0"},
		Paths:   genPaths,
	}

	merged := MergePreserving(base, generated)

	genResp := generated.Paths.Value("/x").Get.Responses.Value("200").Value
	_, hasHeader := genResp.Headers["X-Base"]
	require.False(t, hasHeader, "generated Headers map must not gain base keys")
	_, hasLink := genResp.Links["base"]
	require.False(t, hasLink, "generated Links map must not gain base keys")
	require.Len(t, genResp.Headers, 1)
	require.Len(t, genResp.Links, 1)
	require.Contains(t, genResp.Headers, "X-Gen")
	require.Contains(t, genResp.Links, "gen")

	got := merged.Paths.Value("/x").Get.Responses.Value("200").Value
	require.Contains(t, got.Headers, "X-Gen")
	require.Contains(t, got.Headers, "X-Base")
	require.Contains(t, got.Links, "gen")
	require.Contains(t, got.Links, "base")
}

func TestMergePreserving_BaseOnlyPathRefsNotMutated(t *testing.T) {
	const baseYAML = `
openapi: 3.0.3
info:
  title: Files
  version: 1.0.0
paths:
  /files/{id}:
    parameters:
      - name: id
        in: path
        required: true
        schema:
          type: string
    get:
      operationId: getFile
      responses:
        '200':
          description: ok
    delete:
      operationId: deleteFile
      callbacks:
        onDelete:
          '{$request.query.url}':
            $ref: '#/paths/~1files~1{id}'
      responses:
        '200':
          description: ok
          links:
            file:
              operationRef: '#/paths/~1files~1{id}/get'
  /hooks:
    get:
      operationId: hooks
      callbacks:
        onHook:
          '{$request.query.url}':
            $ref: '#/paths/~1files~1{id}'
      responses:
        '200':
          description: ok
          links:
            file:
              operationRef: '#/paths/~1files~1{id}/get'
`
	base, err := openapi3.NewLoader().LoadFromData([]byte(baseYAML))
	require.NoError(t, err)
	require.NoError(t, base.Validate(context.Background()))

	baseHooks := base.Paths.Value("/hooks")
	baseDelete := base.Paths.Value("/files/{id}").Delete
	const oldRef = "#/paths/~1files~1{id}"
	const oldOpRef = "#/paths/~1files~1{id}/get"
	require.Equal(t, oldRef, baseHooks.Get.Callbacks["onHook"].Value.Value("{$request.query.url}").Ref)
	require.Equal(t, oldOpRef, baseHooks.Get.Responses.Value("200").Value.Links["file"].Value.OperationRef)
	require.Equal(t, oldRef, baseDelete.Callbacks["onDelete"].Value.Value("{$request.query.url}").Ref)
	require.Equal(t, oldOpRef, baseDelete.Responses.Value("200").Value.Links["file"].Value.OperationRef)

	generated := FromSpec(&extract.Spec{
		Title:   "Files",
		Version: "1.0.0",
		Routes:  []extract.Route{validateRoute(http.MethodGet, "/files/{fileID}")},
	})
	merged := MergePreserving(base, generated)

	require.Equal(t, oldRef, base.Paths.Value("/hooks").Get.Callbacks["onHook"].Value.Value("{$request.query.url}").Ref)
	require.Equal(t, oldOpRef, base.Paths.Value("/hooks").Get.Responses.Value("200").Value.Links["file"].Value.OperationRef)
	require.Equal(t, oldRef, base.Paths.Value("/files/{id}").Delete.Callbacks["onDelete"].Value.Value("{$request.query.url}").Ref)
	require.Equal(t, oldOpRef, base.Paths.Value("/files/{id}").Delete.Responses.Value("200").Value.Links["file"].Value.OperationRef)
	require.Equal(t, oldRef, baseHooks.Get.Callbacks["onHook"].Value.Value("{$request.query.url}").Ref)
	require.Equal(t, oldRef, baseDelete.Callbacks["onDelete"].Value.Value("{$request.query.url}").Ref)

	const newRef = "#/paths/~1files~1{fileID}"
	const newOpRef = "#/paths/~1files~1{fileID}/get"
	require.Equal(t, newRef, merged.Paths.Value("/hooks").Get.Callbacks["onHook"].Value.Value("{$request.query.url}").Ref)
	require.Equal(t, newOpRef, merged.Paths.Value("/hooks").Get.Responses.Value("200").Value.Links["file"].Value.OperationRef)
	require.Equal(t, newRef, merged.Paths.Value("/files/{fileID}").Delete.Callbacks["onDelete"].Value.Value("{$request.query.url}").Ref)
	require.Equal(t, newOpRef, merged.Paths.Value("/files/{fileID}").Delete.Responses.Value("200").Value.Links["file"].Value.OperationRef)
}

func TestRetargetCallback_SharedCallbackUsesRewrittenCopy(t *testing.T) {
	origin := &openapi3.Origin{Key: &openapi3.Location{Line: 4, Column: 2}}
	shared := openapi3.NewCallback(openapi3.WithCallback("{$url}", &openapi3.PathItem{
		Ref: "#/paths/~1files~1{id}",
	}))
	shared.Extensions = map[string]any{"x-cb": "v"}
	shared.Origin = origin
	rt := &pathRefRetarget{
		remaps:  map[string]string{"/files/{id}": "/files/{fileID}"},
		seen:    make(map[*openapi3.Callback]*openapi3.Callback),
		walking: make(map[*openapi3.Callback]struct{}),
	}
	cbs := openapi3.Callbacks{
		"a": {Value: shared},
		"b": {Value: shared},
	}

	out, changed := retargetCallbackMap(cbs, rt)
	require.True(t, changed)
	require.Equal(t, "#/paths/~1files~1{id}", shared.Value("{$url}").Ref, "original callback must stay unrewritten")
	require.Equal(t, "#/paths/~1files~1{fileID}", out["a"].Value.Value("{$url}").Ref)
	require.Equal(t, "#/paths/~1files~1{fileID}", out["b"].Value.Value("{$url}").Ref)
	require.Equal(t, map[string]any{"x-cb": "v"}, out["a"].Value.Extensions)
	require.Same(t, origin, out["a"].Value.Origin)
	require.Equal(t, map[string]any{"x-cb": "v"}, shared.Extensions)
	require.Same(t, origin, shared.Origin)
	require.Equal(t, out["a"].Value, out["b"].Value, "shared callback must reuse the rewritten copy")
	require.NotEqual(t, shared, out["a"].Value)
	require.Equal(t, out["a"].Value, rt.seen[shared], "seen must map the original to the rewritten copy")
}

func TestMergePreserving_SharedCallbackNotMutated(t *testing.T) {
	shared := openapi3.NewCallback(openapi3.WithCallback("{$url}", &openapi3.PathItem{
		Ref: "#/paths/~1files~1{id}",
	}))
	desc := "ok"
	fileItem := &openapi3.PathItem{
		Parameters: openapi3.Parameters{{Value: &openapi3.Parameter{
			Name: "id", In: openapi3.ParameterInPath, Required: true,
			Schema: &openapi3.SchemaRef{Value: openapi3.NewStringSchema()},
		}}},
		Get: &openapi3.Operation{
			OperationID: "getFile",
			Responses: openapi3.NewResponses(openapi3.WithStatus(200, &openapi3.ResponseRef{
				Value: &openapi3.Response{Description: &desc},
			})),
		},
	}
	hooks := &openapi3.PathItem{
		Get: &openapi3.Operation{
			OperationID: "hooks",
			Callbacks: openapi3.Callbacks{
				"onHook": {Value: shared},
			},
			Responses: openapi3.NewResponses(openapi3.WithStatus(200, &openapi3.ResponseRef{
				Value: &openapi3.Response{Description: &desc},
			})),
		},
	}
	basePaths := openapi3.NewPaths()
	basePaths.Set("/files/{id}", fileItem)
	basePaths.Set("/hooks", hooks)
	base := &openapi3.T{
		OpenAPI: Version303,
		Info:    &openapi3.Info{Title: "Files", Version: "1.0.0"},
		Paths:   basePaths,
		Components: &openapi3.Components{
			Callbacks: openapi3.Callbacks{
				"OnEvent": {Value: shared},
			},
		},
	}

	generated := FromSpec(&extract.Spec{
		Title:   "Files",
		Version: "1.0.0",
		Routes:  []extract.Route{validateRoute(http.MethodGet, "/files/{fileID}")},
	})
	merged := MergePreserving(base, generated)

	require.Equal(t, "#/paths/~1files~1{id}", shared.Value("{$url}").Ref)
	require.Equal(t, "#/paths/~1files~1{id}", base.Components.Callbacks["OnEvent"].Value.Value("{$url}").Ref)
	require.Equal(t, "#/paths/~1files~1{id}", base.Paths.Value("/hooks").Get.Callbacks["onHook"].Value.Value("{$url}").Ref)

	require.Equal(t, "#/paths/~1files~1{fileID}", merged.Components.Callbacks["OnEvent"].Value.Value("{$url}").Ref)
	require.Equal(t, "#/paths/~1files~1{fileID}", merged.Paths.Value("/hooks").Get.Callbacks["onHook"].Value.Value("{$url}").Ref)
	require.Equal(t, merged.Components.Callbacks["OnEvent"].Value, merged.Paths.Value("/hooks").Get.Callbacks["onHook"].Value)
}

func TestMergePreserving_RetargetsCallbackResponseLinkRefs(t *testing.T) {
	const baseYAML = `
openapi: 3.0.3
info:
  title: Files
  version: 1.0.0
paths:
  /files/{id}:
    parameters:
      - name: id
        in: path
        required: true
        schema:
          type: string
    get:
      operationId: getFile
      callbacks:
        onFetch:
          '{$request.body#/callbackUrl}':
            post:
              operationId: onFetchCb
              responses:
                '200':
                  description: ok
      responses:
        '200':
          description: ok
          links:
            self:
              operationRef: '#/paths/~1files~1{id}/get'
`
	base, err := openapi3.NewLoader().LoadFromData([]byte(baseYAML))
	require.NoError(t, err)
	require.NoError(t, base.Validate(context.Background()))
	if base.Components == nil {
		base.Components = &openapi3.Components{}
	}
	base.Components.Callbacks = openapi3.Callbacks{
		"Alias":    {Ref: "#/paths/~1files~1{id}/get/callbacks/onFetch"},
		"External": {Ref: "https://example.com/openapi.yaml#/paths/~1files~1{id}/get/callbacks/onFetch"},
	}
	base.Components.Responses = openapi3.ResponseBodies{
		"AliasOK": {Ref: "#/paths/~1files~1{id}/get/responses/200"},
	}
	base.Components.Links = openapi3.Links{
		"AliasLink": {Ref: "#/paths/~1files~1{id}/get/responses/200/links/self"},
		"Unchanged": {Ref: "#/components/links/AliasLink"},
	}

	const oldCallbackRef = "#/paths/~1files~1{id}/get/callbacks/onFetch"
	const oldResponseRef = "#/paths/~1files~1{id}/get/responses/200"
	const oldLinkRef = "#/paths/~1files~1{id}/get/responses/200/links/self"
	require.Equal(t, oldCallbackRef, base.Components.Callbacks["Alias"].Ref)
	require.Equal(t, oldResponseRef, base.Components.Responses["AliasOK"].Ref)
	require.Equal(t, oldLinkRef, base.Components.Links["AliasLink"].Ref)

	generated := FromSpec(&extract.Spec{
		Title:   "Files",
		Version: "1.0.0",
		Routes:  []extract.Route{validateRoute(http.MethodGet, "/files/{fileID}")},
	})
	merged := MergePreserving(base, generated)

	require.Equal(t, oldCallbackRef, base.Components.Callbacks["Alias"].Ref)
	require.Equal(t, oldResponseRef, base.Components.Responses["AliasOK"].Ref)
	require.Equal(t, oldLinkRef, base.Components.Links["AliasLink"].Ref)
	require.Equal(t, "https://example.com/openapi.yaml#/paths/~1files~1{id}/get/callbacks/onFetch", base.Components.Callbacks["External"].Ref)

	const newCallbackRef = "#/paths/~1files~1{fileID}/get/callbacks/onFetch"
	const newResponseRef = "#/paths/~1files~1{fileID}/get/responses/200"
	const newLinkRef = "#/paths/~1files~1{fileID}/get/responses/200/links/self"
	require.Equal(t, newCallbackRef, merged.Components.Callbacks["Alias"].Ref)
	require.Equal(t, newResponseRef, merged.Components.Responses["AliasOK"].Ref)
	require.Equal(t, newLinkRef, merged.Components.Links["AliasLink"].Ref)
	require.Equal(t, "#/components/links/AliasLink", merged.Components.Links["Unchanged"].Ref)
	require.Equal(t, "https://example.com/openapi.yaml#/paths/~1files~1{id}/get/callbacks/onFetch", merged.Components.Callbacks["External"].Ref)

	raw, err := MarshalYAML(merged)
	require.NoError(t, err)
	text := string(raw)
	require.Contains(t, text, newCallbackRef)
	require.Contains(t, text, newResponseRef)
	require.Contains(t, text, newLinkRef)
	require.Contains(t, text, "#/components/links/AliasLink")
	require.Contains(t, text, "https://example.com/openapi.yaml#/paths/~1files~1{id}/get/callbacks/onFetch")
	require.NotRegexp(t, `(?m)\$ref: ['"]#/paths/~1files~1\{id\}/`, text)
}

func TestMergePreserving_RetargetsLinkParameterKeys(t *testing.T) {
	const baseYAML = `
openapi: 3.0.3
info:
  title: Files
  version: 1.0.0
paths:
  /files/{id}:
    parameters:
      - name: id
        in: path
        required: true
        schema:
          type: string
    get:
      operationId: getFile
      responses:
        '200':
          description: ok
          links:
            self:
              operationRef: '#/paths/~1files~1{id}/get'
              parameters:
                id: '$response.body#/id'
                path.id: '$request.path.id'
                query.id: '$request.query.id'
                header.id: '$request.header.id'
            byOp:
              operationId: getFile
              parameters:
                id: '$response.body#/id'
                path.id: '$request.path.id'
                query.id: '$request.query.id'
components:
  links:
    GetFile:
      operationRef: '#/paths/~1files~1{id}/get'
      parameters:
        id: '$response.body#/id'
        path.id: '$request.path.id'
        query.id: '$request.query.id'
    GetFileByOp:
      operationId: getFile
      parameters:
        id: '$response.body#/id'
        path.id: '$request.path.id'
        query.id: '$request.query.id'
`
	base, err := openapi3.NewLoader().LoadFromData([]byte(baseYAML))
	require.NoError(t, err)
	require.NoError(t, base.Validate(context.Background()))

	generated := FromSpec(&extract.Spec{
		Title:   "Files",
		Version: "1.0.0",
		Routes:  []extract.Route{validateRoute(http.MethodGet, "/files/{fileID}")},
	})
	merged := MergePreserving(base, generated)

	assertLinkParamKeys := func(t *testing.T, params map[string]any) {
		t.Helper()
		require.Contains(t, params, "fileID")
		require.Contains(t, params, "path.fileID")
		require.Contains(t, params, "query.id")
		require.NotContains(t, params, "id")
		require.NotContains(t, params, "path.id")
		require.Equal(t, "$response.body#/id", params["fileID"])
		require.Equal(t, "$request.path.id", params["path.fileID"])
		require.Equal(t, "$request.query.id", params["query.id"])
	}

	links := merged.Paths.Value("/files/{fileID}").Get.Responses.Value("200").Value.Links
	assertLinkParamKeys(t, links["self"].Value.Parameters)
	require.Contains(t, links["self"].Value.Parameters, "header.id")
	assertLinkParamKeys(t, links["byOp"].Value.Parameters)
	assertLinkParamKeys(t, merged.Components.Links["GetFile"].Value.Parameters)
	assertLinkParamKeys(t, merged.Components.Links["GetFileByOp"].Value.Parameters)

	require.Contains(t, base.Paths.Value("/files/{id}").Get.Responses.Value("200").Value.Links["self"].Value.Parameters, "id")
	require.Contains(t, base.Components.Links["GetFile"].Value.Parameters, "id")

	raw, err := MarshalYAML(merged)
	require.NoError(t, err)
	text := string(raw)
	require.Contains(t, text, "fileID:")
	require.Contains(t, text, "path.fileID:")
	require.Contains(t, text, "query.id:")
	require.Contains(t, text, "header.id:")
	require.NotContains(t, text, "path.id:")

	loaded, err := openapi3.NewLoader().LoadFromData(raw)
	require.NoError(t, err)
	require.NoError(t, loaded.Validate(context.Background()))
	got := loaded.Paths.Value("/files/{fileID}").Get.Responses.Value("200").Value.Links
	assertLinkParamKeys(t, got["self"].Value.Parameters)
	assertLinkParamKeys(t, got["byOp"].Value.Parameters)
	assertLinkParamKeys(t, loaded.Components.Links["GetFile"].Value.Parameters)
	assertLinkParamKeys(t, loaded.Components.Links["GetFileByOp"].Value.Parameters)
}

func TestMergePreserving_LinkParamsUseFinalOperationIDOwnership(t *testing.T) {
	const baseYAML = `
openapi: 3.0.3
info:
  title: links
  version: 1.0.0
paths:
  /a:
    get:
      operationId: fetchA
      responses:
        '200':
          description: ok
          links:
            byOp:
              operationId: getASlash
              parameters:
                old: '$response.body#/id'
                path.old: '$request.path.old'
                query.old: '$request.query.old'
            byRef:
              operationRef: '#/paths/~1z~1{old}/get'
              parameters:
                old: '$response.body#/id'
                path.old: '$request.path.old'
  /z/{old}:
    parameters:
      - name: old
        in: path
        required: true
        schema:
          type: string
    get:
      operationId: getASlash
      responses:
        '200':
          description: ok
components:
  links:
    GetByOp:
      operationId: getASlash
      parameters:
        old: '$response.body#/id'
        path.old: '$request.path.old'
        query.old: '$request.query.old'
    GetByRef:
      operationRef: '#/paths/~1z~1{old}/get'
      parameters:
        old: '$response.body#/id'
        path.old: '$request.path.old'
`
	base, err := openapi3.NewLoader().LoadFromData([]byte(baseYAML))
	require.NoError(t, err)
	require.NoError(t, base.Validate(context.Background()))
	baseLink := base.Paths.Value("/a").Get.Responses.Value("200").Value.Links["byOp"].Value
	require.Contains(t, baseLink.Parameters, "path.old")

	idParam := extract.Param{Name: "new", In: extract.InPath, Required: true, Schema: &extract.Schema{Type: "string"}}
	generated := FromSpec(&extract.Spec{
		Title:   "links",
		Version: "1.0.0",
		Routes: []extract.Route{
			{Method: http.MethodGet, Path: "/a"},
			{Method: http.MethodGet, Path: "/a/"},
			{Method: http.MethodGet, Path: "/z/{new}", Params: []extract.Param{idParam}},
		},
	})
	require.Equal(t, "getA", generated.Paths.Value("/a").Get.OperationID)
	require.Equal(t, "getASlash", generated.Paths.Value("/a/").Get.OperationID)

	merged := MergePreserving(base, generated)
	ids := operationIDsByEndpoint(merged)
	require.Equal(t, "fetchA", ids["GET /a"])
	require.Equal(t, "getA", ids["GET /a/"])
	require.Equal(t, "getASlash", ids["GET /z/{new}"])
	require.NotNil(t, merged.Paths.Value("/z/{new}"))
	require.Nil(t, merged.Paths.Value("/z/{old}"))

	assertRewritten := func(t *testing.T, params map[string]any) {
		t.Helper()
		require.Contains(t, params, "new")
		require.Contains(t, params, "path.new")
		require.NotContains(t, params, "old")
		require.NotContains(t, params, "path.old")
		require.Equal(t, "$response.body#/id", params["new"])
		require.Equal(t, "$request.path.old", params["path.new"])
	}

	links := merged.Paths.Value("/a").Get.Responses.Value("200").Value.Links
	assertRewritten(t, links["byOp"].Value.Parameters)
	require.Contains(t, links["byOp"].Value.Parameters, "query.old")
	assertRewritten(t, links["byRef"].Value.Parameters)
	require.Equal(t, "#/paths/~1z~1{new}/get", links["byRef"].Value.OperationRef)
	assertRewritten(t, merged.Components.Links["GetByOp"].Value.Parameters)
	assertRewritten(t, merged.Components.Links["GetByRef"].Value.Parameters)
	require.Equal(t, "#/paths/~1z~1{new}/get", merged.Components.Links["GetByRef"].Value.OperationRef)

	require.Contains(t, base.Paths.Value("/a").Get.Responses.Value("200").Value.Links["byOp"].Value.Parameters, "path.old")
	require.Equal(t, "#/paths/~1z~1{old}/get", base.Paths.Value("/a").Get.Responses.Value("200").Value.Links["byRef"].Value.OperationRef)
	require.Contains(t, base.Components.Links["GetByOp"].Value.Parameters, "path.old")

	raw, err := MarshalYAML(merged)
	require.NoError(t, err)
	text := string(raw)
	require.Contains(t, text, "path.new:")
	require.NotContains(t, text, "path.old:")
	require.Contains(t, text, "#/paths/~1z~1{new}/get")
	require.NotContains(t, text, "#/paths/~1z~1{old}")

	loaded, err := openapi3.NewLoader().LoadFromData(raw)
	require.NoError(t, err)
	require.NoError(t, loaded.Validate(context.Background()))
	got := loaded.Paths.Value("/a").Get.Responses.Value("200").Value.Links
	assertRewritten(t, got["byOp"].Value.Parameters)
	assertRewritten(t, got["byRef"].Value.Parameters)
	assertRewritten(t, loaded.Components.Links["GetByOp"].Value.Parameters)
	assertRewritten(t, loaded.Components.Links["GetByRef"].Value.Parameters)
}

func TestMergePreserving_CallbackRefCachedValueMatchesYAML(t *testing.T) {
	const baseYAML = `
openapi: 3.0.3
info:
  title: Files
  version: 1.0.0
paths:
  /files/{id}:
    parameters:
      - name: id
        in: path
        required: true
        schema:
          type: string
    get:
      operationId: getFile
      callbacks:
        onFetch:
          $ref: '#/components/callbacks/OnEvent'
        nested:
          '{$request.body#/nested}':
            post:
              operationId: nestedPost
              callbacks:
                inner:
                  $ref: '#/components/callbacks/OnEvent'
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
        $ref: '#/paths/~1files~1{id}'
`
	base, err := openapi3.NewLoader().LoadFromData([]byte(baseYAML))
	require.NoError(t, err)
	require.NoError(t, base.Validate(context.Background()))

	opCB := base.Paths.Value("/files/{id}").Get.Callbacks["onFetch"]
	require.Equal(t, "#/components/callbacks/OnEvent", opCB.Ref)
	require.NotNil(t, opCB.Value)
	require.Equal(t, "#/paths/~1files~1{id}", opCB.Value.Value("{$request.body#/url}").Ref)

	generated := FromSpec(&extract.Spec{
		Title:   "Files",
		Version: "1.0.0",
		Routes:  []extract.Route{validateRoute(http.MethodGet, "/files/{fileID}")},
	})
	merged := MergePreserving(base, generated)

	const newRef = "#/paths/~1files~1{fileID}"
	require.Equal(t, newRef, merged.Components.Callbacks["OnEvent"].Value.Value("{$request.body#/url}").Ref)

	get := merged.Paths.Value("/files/{fileID}").Get
	require.Equal(t, "#/components/callbacks/OnEvent", get.Callbacks["onFetch"].Ref)
	require.NotNil(t, get.Callbacks["onFetch"].Value)
	require.Equal(t, newRef, get.Callbacks["onFetch"].Value.Value("{$request.body#/url}").Ref)
	require.Same(t, merged.Components.Callbacks["OnEvent"].Value, get.Callbacks["onFetch"].Value)

	nested := get.Callbacks["nested"].Value.Value("{$request.body#/nested}")
	require.Equal(t, "#/components/callbacks/OnEvent", nested.Post.Callbacks["inner"].Ref)
	require.Equal(t, newRef, nested.Post.Callbacks["inner"].Value.Value("{$request.body#/url}").Ref)
	require.Same(t, merged.Components.Callbacks["OnEvent"].Value, nested.Post.Callbacks["inner"].Value)

	raw, err := MarshalYAML(merged)
	require.NoError(t, err)
	loaded, err := openapi3.NewLoader().LoadFromData(raw)
	require.NoError(t, err)
	require.NoError(t, loaded.Validate(context.Background()))
	require.Equal(t, newRef, loaded.Components.Callbacks["OnEvent"].Value.Value("{$request.body#/url}").Ref)
	require.Equal(t, newRef, loaded.Paths.Value("/files/{fileID}").Get.Callbacks["onFetch"].Value.Value("{$request.body#/url}").Ref)
	require.Equal(t, newRef, get.Callbacks["onFetch"].Value.Value("{$request.body#/url}").Ref)
}

func TestMergePreserving_OperationCallbacks(t *testing.T) {
	const baseYAML = `
openapi: 3.0.3
info:
  title: Files
  version: 1.0.0
paths:
  /files/{fileID}:
    parameters:
      - name: fileID
        in: path
        required: true
        schema:
          type: string
    get:
      operationId: getFile
      callbacks:
        onGet:
          '{$request.query.url}':
            post:
              operationId: onGetCb
              responses:
                '200':
                  description: ok
        fromBase:
          '{$request.query.base}':
            post:
              operationId: fromBaseCb
              responses:
                '200':
                  description: ok
      responses:
        '200':
          description: ok
    delete:
      operationId: deleteFile
      callbacks:
        onDelete:
          '{$request.query.url}':
            post:
              operationId: onDeleteCb
              responses:
                '200':
                  description: ok
      responses:
        '200':
          description: ok
`
	base, err := openapi3.NewLoader().LoadFromData([]byte(baseYAML))
	require.NoError(t, err)
	require.NoError(t, base.Validate(context.Background()))

	t.Run("matched keeps base when generated has none", func(t *testing.T) {
		generated := FromSpec(&extract.Spec{
			Title:   "Files",
			Version: "1.0.0",
			Routes:  []extract.Route{validateRoute(http.MethodGet, "/files/{fileID}")},
		})
		merged := MergePreserving(base, generated)
		item := merged.Paths.Value("/files/{fileID}")
		require.NotNil(t, item.Get)
		require.Contains(t, item.Get.Callbacks, "onGet")
		require.Contains(t, item.Get.Callbacks, "fromBase")
		require.NotNil(t, item.Delete)
		require.Contains(t, item.Delete.Callbacks, "onDelete")

		raw, err := MarshalYAML(merged)
		require.NoError(t, err)
		text := string(raw)
		require.Contains(t, text, "onGet:")
		require.Contains(t, text, "onDelete:")
		require.Contains(t, text, "fromBase:")
		require.Contains(t, text, "operationId: onGetCb")
		require.Contains(t, text, "operationId: onDeleteCb")

		loaded, err := openapi3.NewLoader().LoadFromData(raw)
		require.NoError(t, err)
		require.NoError(t, loaded.Validate(context.Background()))
		got := loaded.Paths.Value("/files/{fileID}")
		require.Contains(t, got.Get.Callbacks, "onGet")
		require.Contains(t, got.Delete.Callbacks, "onDelete")
	})

	t.Run("matched unions generated and missing base keys", func(t *testing.T) {
		const generatedYAML = `
openapi: 3.0.3
info:
  title: Files
  version: 1.0.0
paths:
  /files/{fileID}:
    get:
      operationId: getFile
      parameters:
        - name: fileID
          in: path
          required: true
          schema:
            type: string
      callbacks:
        onGet:
          '{$request.query.generated}':
            post:
              operationId: generatedGetCb
              responses:
                '200':
                  description: ok
        fromGen:
          '{$request.query.gen}':
            post:
              operationId: fromGenCb
              responses:
                '200':
                  description: ok
      responses:
        '200':
          description: ok
`
		generated, err := openapi3.NewLoader().LoadFromData([]byte(generatedYAML))
		require.NoError(t, err)
		require.NoError(t, generated.Validate(context.Background()))

		merged := MergePreserving(base, generated)
		cbs := merged.Paths.Value("/files/{fileID}").Get.Callbacks
		require.Contains(t, cbs, "onGet")
		require.Equal(t, "generatedGetCb", cbs["onGet"].Value.Value("{$request.query.generated}").Post.OperationID)
		require.Contains(t, cbs, "fromGen")
		require.Contains(t, cbs, "fromBase")
		require.NotContains(t, generated.Paths.Value("/files/{fileID}").Get.Callbacks, "fromBase")

		raw, err := MarshalYAML(merged)
		require.NoError(t, err)
		loaded, err := openapi3.NewLoader().LoadFromData(raw)
		require.NoError(t, err)
		require.NoError(t, loaded.Validate(context.Background()))
		got := loaded.Paths.Value("/files/{fileID}").Get.Callbacks
		require.Contains(t, got, "onGet")
		require.Contains(t, got, "fromGen")
		require.Contains(t, got, "fromBase")
		require.Equal(t, "generatedGetCb", got["onGet"].Value.Value("{$request.query.generated}").Post.OperationID)
	})
}

func TestMergePreserving_OperationParamExampleOverride(t *testing.T) {
	t.Run("distinct parameter example kept", func(t *testing.T) {
		merged := mergeLimitExampleDocs(t, `
      - name: limit
        in: query
        example: 20
        schema:
          type: integer
    get:
      operationId: listItems
      parameters:
        - name: limit
          in: query
          example: 10
          schema:
            type: integer
`, generatedLimitParamYAML(""))
		item := merged.Paths.Value("/items")
		op := item.Get.Parameters.GetByInAndName(openapi3.ParameterInQuery, "limit")
		require.NotNil(t, op)
		require.EqualValues(t, 10, op.Example)
		require.EqualValues(t, 20, item.Parameters.GetByInAndName(openapi3.ParameterInQuery, "limit").Example)

		raw, err := MarshalYAML(merged)
		require.NoError(t, err)
		loaded, err := openapi3.NewLoader().LoadFromData(raw)
		require.NoError(t, err)
		require.NoError(t, loaded.Validate(context.Background()))
		got := loaded.Paths.Value("/items").Get.Parameters.GetByInAndName(openapi3.ParameterInQuery, "limit")
		require.NotNil(t, got)
		require.EqualValues(t, 10, got.Example)
	})

	t.Run("nested schema example kept", func(t *testing.T) {
		merged := mergeLimitExampleDocs(t, `
      - name: limit
        in: query
        schema:
          type: integer
          example: 20
    get:
      operationId: listItems
      parameters:
        - name: limit
          in: query
          schema:
            type: integer
            example: 10
`, generatedLimitParamYAML(""))
		op := merged.Paths.Value("/items").Get.Parameters.GetByInAndName(openapi3.ParameterInQuery, "limit")
		require.NotNil(t, op)
		require.EqualValues(t, 10, op.Schema.Value.Example)
		require.EqualValues(t, 20, merged.Paths.Value("/items").Parameters.GetByInAndName(openapi3.ParameterInQuery, "limit").Schema.Value.Example)

		raw, err := MarshalYAML(merged)
		require.NoError(t, err)
		loaded, err := openapi3.NewLoader().LoadFromData(raw)
		require.NoError(t, err)
		require.NoError(t, loaded.Validate(context.Background()))
		got := loaded.Paths.Value("/items").Get.Parameters.GetByInAndName(openapi3.ParameterInQuery, "limit")
		require.NotNil(t, got)
		require.EqualValues(t, 10, got.Schema.Value.Example)
	})

	t.Run("operation without example stripped", func(t *testing.T) {
		merged := mergeLimitExampleDocs(t, `
      - name: limit
        in: query
        example: 20
        schema:
          type: integer
    get:
      operationId: listItems
      parameters:
        - name: limit
          in: query
          schema:
            type: integer
`, generatedLimitParamYAML(""))
		require.Nil(t, merged.Paths.Value("/items").Get.Parameters.GetByInAndName(openapi3.ParameterInQuery, "limit"))
	})

	t.Run("same example stripped", func(t *testing.T) {
		merged := mergeLimitExampleDocs(t, `
      - name: limit
        in: query
        example: 20
        schema:
          type: integer
    get:
      operationId: listItems
      parameters:
        - name: limit
          in: query
          example: 20
          schema:
            type: integer
`, generatedLimitParamYAML("          example: 20\n"))
		require.Nil(t, merged.Paths.Value("/items").Get.Parameters.GetByInAndName(openapi3.ParameterInQuery, "limit"))
		require.EqualValues(t, 20, merged.Paths.Value("/items").Parameters.GetByInAndName(openapi3.ParameterInQuery, "limit").Example)
	})

	t.Run("description only stripped", func(t *testing.T) {
		merged := mergeLimitExampleDocs(t, `
      - name: limit
        in: query
        description: page size
        schema:
          title: Limit
          type: integer
    get:
      operationId: listItems
      parameters:
        - name: limit
          in: query
          description: other
          schema:
            title: Other
            type: integer
`, generatedLimitParamYAML(""))
		require.Nil(t, merged.Paths.Value("/items").Get.Parameters.GetByInAndName(openapi3.ParameterInQuery, "limit"))
		require.Equal(t, "page size", merged.Paths.Value("/items").Parameters.GetByInAndName(openapi3.ParameterInQuery, "limit").Description)
	})

	t.Run("shared allOf pointer nested example kept", func(t *testing.T) {
		merged := mergeSharedAllOfDocs(t, true)
		item := merged.Paths.Value("/items")
		op := item.Get.Parameters.GetByInAndName(openapi3.ParameterInQuery, "limit")
		require.NotNil(t, op)
		require.Len(t, op.Schema.Value.AllOf, 2)
		require.Same(t, op.Schema.Value.AllOf[0], op.Schema.Value.AllOf[1])
		require.Same(t, op.Schema.Value.AllOf[0].Value, op.Schema.Value.AllOf[1].Value)
		require.EqualValues(t, 10, op.Schema.Value.AllOf[0].Value.Example)
		require.EqualValues(t, 20, item.Parameters.GetByInAndName(openapi3.ParameterInQuery, "limit").Schema.Value.AllOf[1].Value.Example)

		raw, err := MarshalYAML(merged)
		require.NoError(t, err)
		text := string(raw)
		require.Contains(t, text, "example: 20")
		require.GreaterOrEqual(t, strings.Count(text, "name: limit"), 2)

		loaded, err := openapi3.NewLoader().LoadFromData(raw)
		require.NoError(t, err)
		require.NoError(t, loaded.Validate(context.Background()))
		got := loaded.Paths.Value("/items").Get.Parameters.GetByInAndName(openapi3.ParameterInQuery, "limit")
		require.NotNil(t, got)
		require.Len(t, got.Schema.Value.AllOf, 2)
		require.EqualValues(t, 10, got.Schema.Value.AllOf[0].Value.Example)
		require.EqualValues(t, 10, got.Schema.Value.AllOf[1].Value.Example)
		require.EqualValues(t, 20, loaded.Paths.Value("/items").Parameters.GetByInAndName(openapi3.ParameterInQuery, "limit").Schema.Value.AllOf[1].Value.Example)
	})

	t.Run("shared allOf pointer same example stripped", func(t *testing.T) {
		merged := mergeSharedAllOfDocs(t, false)
		require.Nil(t, merged.Paths.Value("/items").Get.Parameters.GetByInAndName(openapi3.ParameterInQuery, "limit"))
		path := merged.Paths.Value("/items").Parameters.GetByInAndName(openapi3.ParameterInQuery, "limit")
		require.NotNil(t, path)
		require.EqualValues(t, 10, path.Schema.Value.AllOf[0].Value.Example)
		require.EqualValues(t, 10, path.Schema.Value.AllOf[1].Value.Example)
	})
}

func mergeLimitExampleDocs(t *testing.T, baseParamsAndGet, generatedYAML string) *openapi3.T {
	t.Helper()
	baseYAML := `
openapi: 3.0.3
info:
  title: Items
  version: 1.0.0
paths:
  /items:
    parameters:
` + baseParamsAndGet + `
      responses:
        '200':
          description: ok
`
	base, err := openapi3.NewLoader().LoadFromData([]byte(baseYAML))
	require.NoError(t, err)
	require.NoError(t, base.Validate(context.Background()))
	pathSchema := base.Paths.Value("/items").Parameters.GetByInAndName(openapi3.ParameterInQuery, "limit").Schema
	var schemaExample any
	if pathSchema != nil && pathSchema.Value != nil {
		schemaExample = pathSchema.Value.Example
	}

	generated, err := openapi3.NewLoader().LoadFromData([]byte(generatedYAML))
	require.NoError(t, err)
	require.NoError(t, generated.Validate(context.Background()))

	merged := MergePreserving(base, generated)
	require.Equal(t, schemaExample, pathSchema.Value.Example, "path-level schema must not be mutated")
	return merged
}

func generatedLimitParamYAML(extra string) string {
	return `
openapi: 3.0.3
info:
  title: Items
  version: 1.0.0
paths:
  /items:
    get:
      operationId: listItems
      parameters:
        - name: limit
          in: query
` + extra + `          schema:
            type: integer
      responses:
        '200':
          description: ok
`
}

func mergeSharedAllOfDocs(t *testing.T, secondExampleDiffers bool) *openapi3.T {
	t.Helper()
	shared := &openapi3.SchemaRef{Value: &openapi3.Schema{
		Type:    &openapi3.Types{"integer"},
		Example: 10,
	}}
	pathSecond := shared
	if secondExampleDiffers {
		pathSecond = &openapi3.SchemaRef{Value: &openapi3.Schema{
			Type:    &openapi3.Types{"integer"},
			Example: 20,
		}}
	}
	ok := func() *openapi3.Responses {
		desc := "ok"
		return openapi3.NewResponses(openapi3.WithStatus(200, &openapi3.ResponseRef{
			Value: &openapi3.Response{Description: &desc},
		}))
	}
	limit := func(allOf openapi3.SchemaRefs) *openapi3.ParameterRef {
		return &openapi3.ParameterRef{Value: &openapi3.Parameter{
			Name:   "limit",
			In:     openapi3.ParameterInQuery,
			Schema: &openapi3.SchemaRef{Value: &openapi3.Schema{AllOf: allOf}},
		}}
	}

	basePaths := openapi3.NewPaths()
	basePaths.Set("/items", &openapi3.PathItem{
		Parameters: openapi3.Parameters{limit(openapi3.SchemaRefs{shared, pathSecond})},
		Get: &openapi3.Operation{
			OperationID: "listItems",
			Parameters:  openapi3.Parameters{limit(openapi3.SchemaRefs{shared, shared})},
			Responses:   ok(),
		},
	})
	base := &openapi3.T{
		OpenAPI: Version303,
		Info:    &openapi3.Info{Title: "Items", Version: "1.0.0"},
		Paths:   basePaths,
	}
	require.NoError(t, base.Validate(context.Background()))

	opSchema := base.Paths.Value("/items").Get.Parameters.GetByInAndName(openapi3.ParameterInQuery, "limit").Schema.Value
	pathSchema := base.Paths.Value("/items").Parameters.GetByInAndName(openapi3.ParameterInQuery, "limit").Schema.Value
	require.Same(t, opSchema.AllOf[0], opSchema.AllOf[1], "operation allOf must share one *SchemaRef")
	require.Same(t, opSchema.AllOf[0].Value, opSchema.AllOf[1].Value)
	require.Same(t, opSchema.AllOf[0], pathSchema.AllOf[0])
	if secondExampleDiffers {
		require.NotSame(t, opSchema.AllOf[0].Value, pathSchema.AllOf[1].Value)
		require.EqualValues(t, 20, pathSchema.AllOf[1].Value.Example)
		require.Empty(t, pathSchema.AllOf[1].Ref)
	} else {
		require.Same(t, opSchema.AllOf[0], pathSchema.AllOf[1])
	}

	genPaths := openapi3.NewPaths()
	genPaths.Set("/items", &openapi3.PathItem{
		Get: &openapi3.Operation{OperationID: "listItems", Responses: ok()},
	})
	generated := &openapi3.T{
		OpenAPI: Version303,
		Info:    &openapi3.Info{Title: "Items", Version: "1.0.0"},
		Paths:   genPaths,
	}
	require.NoError(t, generated.Validate(context.Background()))

	pathExample := pathSchema.AllOf[1].Value.Example
	merged := MergePreserving(base, generated)
	require.Equal(t, pathExample, base.Paths.Value("/items").Parameters.GetByInAndName(openapi3.ParameterInQuery, "limit").Schema.Value.AllOf[1].Value.Example, "path-level nested schema must not be mutated")
	return merged
}

func TestParameterExamplesDiffer_SharedAllOfPointer(t *testing.T) {
	shared := &openapi3.SchemaRef{Value: &openapi3.Schema{
		Type:    &openapi3.Types{"integer"},
		Example: 10,
	}}
	op := &openapi3.Parameter{
		Name: "limit",
		In:   openapi3.ParameterInQuery,
		Schema: &openapi3.SchemaRef{Value: &openapi3.Schema{
			AllOf: openapi3.SchemaRefs{shared, shared},
		}},
	}
	pathDiffer := &openapi3.Parameter{
		Name: "limit",
		In:   openapi3.ParameterInQuery,
		Schema: &openapi3.SchemaRef{Value: &openapi3.Schema{
			AllOf: openapi3.SchemaRefs{
				shared,
				{Value: &openapi3.Schema{Type: &openapi3.Types{"integer"}, Example: 20}},
			},
		}},
	}
	require.True(t, parameterExamplesDiffer(op, pathDiffer))

	pathSame := &openapi3.Parameter{
		Name: "limit",
		In:   openapi3.ParameterInQuery,
		Schema: &openapi3.SchemaRef{Value: &openapi3.Schema{
			AllOf: openapi3.SchemaRefs{shared, shared},
		}},
	}
	require.False(t, parameterExamplesDiffer(op, pathSame))
}

func TestMergePreserving_ParameterExamplesSerialized(t *testing.T) {
	const baseYAML = `
openapi: 3.0.3
info:
  title: Items
  version: 1.0.0
paths:
  /items:
    parameters:
      - name: limit
        in: query
        schema:
          type: integer
        examples:
          small:
            summary: a little
            value: 10
          large:
            value: 100
    get:
      operationId: listItems
      responses:
        '200':
          description: ok
components:
  parameters:
    Offset:
      name: offset
      in: query
      schema:
        type: integer
      examples:
        zero:
          summary: start
          value: 0
`
	base, err := openapi3.NewLoader().LoadFromData([]byte(baseYAML))
	require.NoError(t, err)
	require.NoError(t, base.Validate(context.Background()))

	generated := FromSpec(&extract.Spec{
		Title:   "Items",
		Version: "1.0.0",
		Routes: []extract.Route{{
			Method:    http.MethodGet,
			Path:      "/items",
			Responses: []extract.Response{{Status: http.StatusOK, Description: "OK"}},
		}},
	})
	merged := MergePreserving(base, generated)
	require.Contains(t, merged.Components.Parameters, "Offset")
	require.Contains(t, merged.Paths.Value("/items").Parameters.GetByInAndName(openapi3.ParameterInQuery, "limit").Examples, "small")

	raw, err := MarshalYAML(merged)
	require.NoError(t, err)
	text := string(raw)
	require.Contains(t, text, "examples:")
	require.Contains(t, text, "small:")
	require.Contains(t, text, "large:")
	require.Contains(t, text, "zero:")
	require.Contains(t, text, "summary: start")

	loaded, err := openapi3.NewLoader().LoadFromData(raw)
	require.NoError(t, err)
	require.NoError(t, loaded.Validate(context.Background()))
	limit := loaded.Paths.Value("/items").Parameters.GetByInAndName(openapi3.ParameterInQuery, "limit")
	require.Contains(t, limit.Examples, "small")
	require.Contains(t, limit.Examples, "large")
	require.Contains(t, loaded.Components.Parameters["Offset"].Value.Examples, "zero")
	require.Equal(t, "start", loaded.Components.Parameters["Offset"].Value.Examples["zero"].Value.Summary)
}

func TestMergePreserving_ExampleExternalValueOverride(t *testing.T) {
	t.Run("different externalValue kept", func(t *testing.T) {
		merged := mergeExternalValueDocs(t, "https://example.com/a.json", "https://example.com/b.json")
		op := merged.Paths.Value("/items").Get.Parameters.GetByInAndName(openapi3.ParameterInQuery, "limit")
		require.NotNil(t, op)
		require.Equal(t, "https://example.com/b.json", op.Examples["remote"].Value.ExternalValue)
		require.Equal(t, "https://example.com/a.json", merged.Paths.Value("/items").Parameters.GetByInAndName(openapi3.ParameterInQuery, "limit").Examples["remote"].Value.ExternalValue)

		raw, err := MarshalYAML(merged)
		require.NoError(t, err)
		require.Contains(t, string(raw), "https://example.com/b.json")
		loaded, err := openapi3.NewLoader().LoadFromData(raw)
		require.NoError(t, err)
		got := loaded.Paths.Value("/items").Get.Parameters.GetByInAndName(openapi3.ParameterInQuery, "limit")
		require.NotNil(t, got)
		require.Equal(t, "https://example.com/b.json", got.Examples["remote"].Value.ExternalValue)
	})

	t.Run("same externalValue stripped", func(t *testing.T) {
		merged := mergeExternalValueDocs(t, "https://example.com/a.json", "https://example.com/a.json")
		require.Nil(t, merged.Paths.Value("/items").Get.Parameters.GetByInAndName(openapi3.ParameterInQuery, "limit"))
		require.Equal(t, "https://example.com/a.json", merged.Paths.Value("/items").Parameters.GetByInAndName(openapi3.ParameterInQuery, "limit").Examples["remote"].Value.ExternalValue)
	})
}

func mergeExternalValueDocs(t *testing.T, pathURL, opURL string) *openapi3.T {
	t.Helper()
	example := func(url string) openapi3.Examples {
		return openapi3.Examples{"remote": {Value: &openapi3.Example{ExternalValue: url}}}
	}
	ok := func() *openapi3.Responses {
		desc := "ok"
		return openapi3.NewResponses(openapi3.WithStatus(200, &openapi3.ResponseRef{
			Value: &openapi3.Response{Description: &desc},
		}))
	}
	limit := func(url string) *openapi3.ParameterRef {
		return &openapi3.ParameterRef{Value: &openapi3.Parameter{
			Name:     "limit",
			In:       openapi3.ParameterInQuery,
			Schema:   &openapi3.SchemaRef{Value: &openapi3.Schema{Type: &openapi3.Types{"integer"}}},
			Examples: example(url),
		}}
	}

	basePaths := openapi3.NewPaths()
	basePaths.Set("/items", &openapi3.PathItem{
		Parameters: openapi3.Parameters{limit(pathURL)},
		Get: &openapi3.Operation{
			OperationID: "listItems",
			Parameters:  openapi3.Parameters{limit(opURL)},
			Responses:   ok(),
		},
	})
	base := &openapi3.T{
		OpenAPI: Version303,
		Info:    &openapi3.Info{Title: "Items", Version: "1.0.0"},
		Paths:   basePaths,
	}
	genPaths := openapi3.NewPaths()
	genPaths.Set("/items", &openapi3.PathItem{
		Get: &openapi3.Operation{OperationID: "listItems", Responses: ok()},
	})
	generated := &openapi3.T{
		OpenAPI: Version303,
		Info:    &openapi3.Info{Title: "Items", Version: "1.0.0"},
		Paths:   genPaths,
	}
	return MergePreserving(base, generated)
}

func TestMergePreserving_ContentMediaTypeExampleOverride(t *testing.T) {
	t.Run("different media type example kept", func(t *testing.T) {
		merged := mergeContentLimitDocs(t, 20, 10)
		item := merged.Paths.Value("/items")
		op := item.Get.Parameters.GetByInAndName(openapi3.ParameterInQuery, "limit")
		require.NotNil(t, op)
		require.EqualValues(t, 10, op.Content["application/json"].Example)
		require.EqualValues(t, 20, item.Parameters.GetByInAndName(openapi3.ParameterInQuery, "limit").Content["application/json"].Example)

		raw, err := MarshalYAML(merged)
		require.NoError(t, err)
		loaded, err := openapi3.NewLoader().LoadFromData(raw)
		require.NoError(t, err)
		require.NoError(t, loaded.Validate(context.Background()))
		got := loaded.Paths.Value("/items").Get.Parameters.GetByInAndName(openapi3.ParameterInQuery, "limit")
		require.NotNil(t, got)
		require.EqualValues(t, 10, got.Content["application/json"].Example)
	})

	t.Run("same media type example stripped", func(t *testing.T) {
		merged := mergeContentLimitDocs(t, 20, 20)
		require.Nil(t, merged.Paths.Value("/items").Get.Parameters.GetByInAndName(openapi3.ParameterInQuery, "limit"))
		require.EqualValues(t, 20, merged.Paths.Value("/items").Parameters.GetByInAndName(openapi3.ParameterInQuery, "limit").Content["application/json"].Example)
	})

	t.Run("operation without media type example stripped", func(t *testing.T) {
		merged := mergeContentLimitDocs(t, 20, nil)
		require.Nil(t, merged.Paths.Value("/items").Get.Parameters.GetByInAndName(openapi3.ParameterInQuery, "limit"))
		require.EqualValues(t, 20, merged.Paths.Value("/items").Parameters.GetByInAndName(openapi3.ParameterInQuery, "limit").Content["application/json"].Example)
	})
}

func mergeContentLimitDocs(t *testing.T, pathExample, opExample any) *openapi3.T {
	t.Helper()
	content := func(example any) openapi3.Content {
		mt := &openapi3.MediaType{
			Schema: &openapi3.SchemaRef{Value: &openapi3.Schema{Type: &openapi3.Types{"integer"}}},
		}
		if example != nil {
			mt.Example = example
		}
		return openapi3.Content{"application/json": mt}
	}
	ok := func() *openapi3.Responses {
		desc := "ok"
		return openapi3.NewResponses(openapi3.WithStatus(200, &openapi3.ResponseRef{
			Value: &openapi3.Response{Description: &desc},
		}))
	}
	limit := func(example any) *openapi3.ParameterRef {
		return &openapi3.ParameterRef{Value: &openapi3.Parameter{
			Name:    "limit",
			In:      openapi3.ParameterInQuery,
			Content: content(example),
		}}
	}

	basePaths := openapi3.NewPaths()
	basePaths.Set("/items", &openapi3.PathItem{
		Parameters: openapi3.Parameters{limit(pathExample)},
		Get: &openapi3.Operation{
			OperationID: "listItems",
			Parameters:  openapi3.Parameters{limit(opExample)},
			Responses:   ok(),
		},
	})
	base := &openapi3.T{
		OpenAPI: Version303,
		Info:    &openapi3.Info{Title: "Items", Version: "1.0.0"},
		Paths:   basePaths,
	}
	require.NoError(t, base.Validate(context.Background()))

	genPaths := openapi3.NewPaths()
	genPaths.Set("/items", &openapi3.PathItem{
		Get: &openapi3.Operation{OperationID: "listItems", Responses: ok()},
	})
	generated := &openapi3.T{
		OpenAPI: Version303,
		Info:    &openapi3.Info{Title: "Items", Version: "1.0.0"},
		Paths:   genPaths,
	}
	require.NoError(t, generated.Validate(context.Background()))
	return MergePreserving(base, generated)
}

func TestMergePreserving_OperationServersAndExternalDocs(t *testing.T) {
	const baseYAML = `
openapi: 3.0.3
info:
  title: Items
  version: 1.0.0
paths:
  /items:
    get:
      operationId: listItems
      externalDocs:
        description: item docs
        url: https://docs.example.com/items
      servers:
        - url: https://items.example.com
          description: items API
      responses:
        '200':
          description: ok
`
	base, err := openapi3.NewLoader().LoadFromData([]byte(baseYAML))
	require.NoError(t, err)
	require.NoError(t, base.Validate(context.Background()))

	generated := FromSpec(&extract.Spec{
		Title:   "Items",
		Version: "1.0.0",
		Routes: []extract.Route{{
			Method:    http.MethodGet,
			Path:      "/items",
			Responses: []extract.Response{{Status: http.StatusOK, Description: "OK"}},
		}},
	})
	merged := MergePreserving(base, generated)
	op := merged.Paths.Value("/items").Get
	require.NotNil(t, op.ExternalDocs)
	require.Equal(t, "https://docs.example.com/items", op.ExternalDocs.URL)
	require.Equal(t, "item docs", op.ExternalDocs.Description)
	require.NotNil(t, op.Servers)
	require.Len(t, *op.Servers, 1)
	require.Equal(t, "https://items.example.com", (*op.Servers)[0].URL)

	raw, err := MarshalYAML(merged)
	require.NoError(t, err)
	text := string(raw)
	require.Contains(t, text, "https://docs.example.com/items")
	require.Contains(t, text, "item docs")
	require.Contains(t, text, "https://items.example.com")
	pathBlock := yamlPathBlock(t, text, "/items")
	require.Contains(t, pathBlock, "externalDocs:")
	require.Contains(t, pathBlock, "servers:")

	loaded, err := openapi3.NewLoader().LoadFromData(raw)
	require.NoError(t, err)
	require.NoError(t, loaded.Validate(context.Background()))
	got := loaded.Paths.Value("/items").Get
	require.Equal(t, "https://docs.example.com/items", got.ExternalDocs.URL)
	require.Equal(t, "item docs", got.ExternalDocs.Description)
	require.NotNil(t, got.Servers)
	require.Equal(t, "https://items.example.com", (*got.Servers)[0].URL)
	require.Equal(t, "items API", (*got.Servers)[0].Description)
}

func TestMergePreserving_ParameterAllowEmptyValueAndAllowReserved(t *testing.T) {
	const baseYAML = `
openapi: 3.0.3
info:
  title: Items
  version: 1.0.0
paths:
  /items:
    get:
      operationId: listItems
      parameters:
        - name: filter
          in: query
          allowEmptyValue: true
          allowReserved: true
          schema:
            type: string
      responses:
        '200':
          description: ok
`
	base, err := openapi3.NewLoader().LoadFromData([]byte(baseYAML))
	require.NoError(t, err)
	require.NoError(t, base.Validate(context.Background()))

	generated := FromSpec(&extract.Spec{
		Title:   "Items",
		Version: "1.0.0",
		Routes: []extract.Route{{
			Method:    http.MethodGet,
			Path:      "/items",
			Responses: []extract.Response{{Status: http.StatusOK, Description: "OK"}},
		}},
	})
	merged := MergePreserving(base, generated)
	p := merged.Paths.Value("/items").Get.Parameters.GetByInAndName(openapi3.ParameterInQuery, "filter")
	require.NotNil(t, p)
	require.True(t, p.AllowEmptyValue)
	require.True(t, p.AllowReserved)

	raw, err := MarshalYAML(merged)
	require.NoError(t, err)
	text := string(raw)
	require.Contains(t, text, "allowEmptyValue: true")
	require.Contains(t, text, "allowReserved: true")

	loaded, err := openapi3.NewLoader().LoadFromData(raw)
	require.NoError(t, err)
	require.NoError(t, loaded.Validate(context.Background()))
	got := loaded.Paths.Value("/items").Get.Parameters.GetByInAndName(openapi3.ParameterInQuery, "filter")
	require.NotNil(t, got)
	require.True(t, got.AllowEmptyValue)
	require.True(t, got.AllowReserved)
}

func requireQueryMaximum(t *testing.T, params openapi3.Parameters, name string, max float64) {
	t.Helper()
	p := params.GetByInAndName(openapi3.ParameterInQuery, name)
	require.NotNil(t, p, "missing query parameter %s", name)
	require.NotNil(t, p.Schema)
	require.NotNil(t, p.Schema.Value)
	require.NotNil(t, p.Schema.Value.Max)
	require.Equal(t, max, *p.Schema.Value.Max)
}

func requireQuerySchemaRef(t *testing.T, params openapi3.Parameters, name, ref string) {
	t.Helper()
	p := params.GetByInAndName(openapi3.ParameterInQuery, name)
	require.NotNil(t, p, "missing query parameter %s", name)
	require.NotNil(t, p.Schema)
	require.Equal(t, ref, p.Schema.Ref)
}

func requireUnresolvedQuerySchemaRef(t *testing.T, params openapi3.Parameters, name, ref string) {
	t.Helper()
	requireQuerySchemaRef(t, params, name, ref)
	p := params.GetByInAndName(openapi3.ParameterInQuery, name)
	require.Nil(t, p.Schema.Value, "expected unresolved schema $ref %s", ref)
}

func itemsUnresolvedSchemaRefDoc(pathRef string, opRefs map[string]string) *openapi3.T {
	item := &openapi3.PathItem{
		Parameters: openapi3.Parameters{unresolvedQueryParam("filter", pathRef)},
	}
	for method, ref := range opRefs {
		op := &openapi3.Operation{
			OperationID: strings.ToLower(method) + "Items",
			Responses: openapi3.NewResponses(openapi3.WithStatus(200, &openapi3.ResponseRef{
				Value: &openapi3.Response{Description: strPtr("ok")},
			})),
		}
		if ref != "" {
			op.Parameters = openapi3.Parameters{unresolvedQueryParam("filter", ref)}
		}
		item.SetOperation(method, op)
	}
	paths := openapi3.NewPaths()
	paths.Set("/items", item)
	return &openapi3.T{
		OpenAPI: Version303,
		Info:    &openapi3.Info{Title: "Items", Version: "1.0.0"},
		Paths:   paths,
		Components: &openapi3.Components{
			Schemas: openapi3.Schemas{
				"A": {Value: &openapi3.Schema{Type: &openapi3.Types{openapi3.TypeString}}},
				"B": {Value: &openapi3.Schema{Type: &openapi3.Types{openapi3.TypeInteger}}},
			},
		},
	}
}

func unresolvedQueryParam(name, schemaRef string) *openapi3.ParameterRef {
	return &openapi3.ParameterRef{Value: &openapi3.Parameter{
		Name:   name,
		In:     openapi3.ParameterInQuery,
		Schema: &openapi3.SchemaRef{Ref: schemaRef},
	}}
}

func TestMergePreserving_ComponentMapsKeepBaseWhenGeneratedEmpty(t *testing.T) {
	ping := extract.Route{Method: http.MethodGet, Path: "/ping", Responses: []extract.Response{{Status: http.StatusOK}}}
	base := FromSpec(&extract.Spec{
		Title:   "API",
		Version: "1.0.0",
		Routes:  []extract.Route{ping},
	})
	base.Components.Parameters = openapi3.ParametersMap{"Keep": boolQueryParam("keep")}
	base.Components.Links = openapi3.Links{
		"Retry": {Value: &openapi3.Link{OperationID: "unused"}},
	}
	base.Components.Callbacks = openapi3.Callbacks{
		"Hook": {Value: openapi3.NewCallback(openapi3.WithCallback("{$url}", &openapi3.PathItem{
			Post: &openapi3.Operation{
				Responses: openapi3.NewResponses(openapi3.WithStatus(200, &openapi3.ResponseRef{
					Value: &openapi3.Response{Description: strPtr("ok")},
				})),
			},
		}))},
	}

	generated := FromSpec(&extract.Spec{
		Title:   "API",
		Version: "1.0.0",
		Routes:  []extract.Route{ping},
	})
	generated.Components.Parameters = openapi3.ParametersMap{}
	generated.Components.Links = openapi3.Links{}
	generated.Components.Callbacks = openapi3.Callbacks{}
	generated.Components.Examples = openapi3.Examples{}

	merged := MergePreserving(base, generated)
	require.Contains(t, merged.Components.Parameters, "Keep")
	require.Contains(t, merged.Components.Links, "Retry")
	require.Contains(t, merged.Components.Callbacks, "Hook")
}

func TestMergePreserving_UntypedObjectMapDoesNotReplaceBaseRefResponse(t *testing.T) {
	base := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: ACH
  version: 1.0.0
paths:
  /files:
    get:
      operationId: getFiles
      responses:
        '200':
          description: An object containing a list of File objects
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/Files'
components:
  schemas:
    Files:
      type: object
      additionalProperties:
        $ref: '#/components/schemas/File'
    File:
      type: object
      properties:
        id:
          type: string
      required: [id]
`)
	generated := FromSpec(&extract.Spec{
		Title:   "server",
		Version: "1.0.0",
		Routes: []extract.Route{{
			Method: http.MethodGet,
			Path:   "/files",
			Responses: []extract.Response{{
				Status: http.StatusOK,
				Body: &extract.Body{
					ContentType: "application/json",
					Schema:      genericMapExtractSchema(),
				},
			}},
		}},
	})

	merged := MergePreserving(base, generated)
	schema := jsonResponseSchema(t, merged, "/files", http.MethodGet, "200")
	require.Equal(t, "#/components/schemas/Files", schema.Ref)
	require.Contains(t, merged.Components.Schemas, "Files")
	require.Contains(t, merged.Components.Schemas, "File")
	requireRoundTripValidate(t, merged)
}

func TestMergePreserving_EmptyObjectBodyDoesNotReplaceBaseRefBody(t *testing.T) {
	base := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: ACH
  version: 1.0.0
paths:
  /files/{fileID}/balance:
    post:
      operationId: balanceFile
      parameters:
        - name: fileID
          in: path
          required: true
          schema:
            type: string
      requestBody:
        description: The offset account to use
        required: true
        content:
          application/json:
            schema:
              $ref: '#/components/schemas/BalanceFileRequest'
      responses:
        '200':
          description: The ID of the new balanced File
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/BalanceFileResponse'
components:
  schemas:
    BalanceFileRequest:
      type: object
      required: [routingNumber, accountNumber, accountType]
      properties:
        routingNumber:
          type: string
        accountNumber:
          type: string
        accountType:
          type: string
          enum: [checking, savings]
    BalanceFileResponse:
      type: object
      properties:
        id:
          type: string
`)
	generated := FromSpec(&extract.Spec{
		Title:   "server",
		Version: "1.0.0",
		Routes: []extract.Route{{
			Method: http.MethodPost,
			Path:   "/files/{fileID}/balance",
			Params: []extract.Param{{Name: "fileID", In: extract.InPath, Required: true, Schema: &extract.Schema{Type: "string"}}},
			RequestBody: &extract.Body{
				ContentType: "application/json",
				Required:    true,
				Schema:      &extract.Schema{Type: "object"},
			},
			Responses: []extract.Response{{
				Status: http.StatusOK,
				Body: &extract.Body{
					ContentType: "application/json",
					Schema:      genericMapExtractSchema(),
				},
			}},
		}},
	})

	merged := MergePreserving(base, generated)
	body := merged.Paths.Value("/files/{fileID}/balance").Post.RequestBody
	require.NotNil(t, body)
	require.NotNil(t, body.Value)
	require.Equal(t, "The offset account to use", body.Value.Description)
	require.True(t, body.Value.Required)
	require.Equal(t, "#/components/schemas/BalanceFileRequest", body.Value.Content["application/json"].Schema.Ref)
	require.Equal(t, "#/components/schemas/BalanceFileResponse", jsonResponseSchema(t, merged, "/files/{fileID}/balance", http.MethodPost, "200").Ref)
	requireRoundTripValidate(t, merged)
}

func TestMergePreserving_GeneratedMissingContentKeepsBaseContent(t *testing.T) {
	base := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /items:
    get:
      operationId: listItems
      responses:
        '200':
          description: a list of items
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/Items'
              example:
                items: []
components:
  schemas:
    Items:
      type: object
      properties:
        items:
          type: array
          items:
            type: string
`)
	generated := FromSpec(&extract.Spec{
		Title:   "API",
		Version: "1.0.0",
		Routes: []extract.Route{{
			Method:    http.MethodGet,
			Path:      "/items",
			Responses: []extract.Response{{Status: http.StatusOK, Description: "OK"}},
		}},
	})

	merged := MergePreserving(base, generated)
	mt := merged.Paths.Value("/items").Get.Responses.Value("200").Value.Content["application/json"]
	require.NotNil(t, mt)
	require.Equal(t, "#/components/schemas/Items", mt.Schema.Ref)
	require.Equal(t, map[string]any{"items": []any{}}, mt.Example)
	requireRoundTripValidate(t, merged)
}

func TestMergePreserving_WeakGeneratedOnlyMediaTypeNotAdded(t *testing.T) {
	base := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /items:
    post:
      operationId: createItem
      requestBody:
        required: true
        content:
          application/json:
            schema:
              $ref: '#/components/schemas/Item'
      responses:
        '200':
          description: ok
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/Item'
components:
  schemas:
    Item:
      type: object
      properties:
        id:
          type: string
`)
	generated := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /items:
    post:
      operationId: createItem
      requestBody:
        required: true
        content:
          application/json:
            schema:
              type: object
          text/html:
            schema:
              type: object
      responses:
        '200':
          description: OK
          content:
            application/json:
              schema:
                type: object
                additionalProperties:
                  type: object
            text/html:
              schema: {}
`)

	merged := MergePreserving(base, generated)
	body := merged.Paths.Value("/items").Post.RequestBody.Value.Content
	require.Contains(t, body, "application/json")
	require.NotContains(t, body, "text/html")
	require.Equal(t, "#/components/schemas/Item", body["application/json"].Schema.Ref)
	resp := merged.Paths.Value("/items").Post.Responses.Value("200").Value.Content
	require.Contains(t, resp, "application/json")
	require.NotContains(t, resp, "text/html")
	require.Equal(t, "#/components/schemas/Item", resp["application/json"].Schema.Ref)
	requireRoundTripValidate(t, merged)
}

func TestMergePreserving_WrongGeneratedBodyKeepsBaseMediaTypes(t *testing.T) {
	base := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: ACH
  version: 1.0.0
paths:
  /files/{fileID}:
    post:
      operationId: createFile
      parameters:
        - name: fileID
          in: path
          required: true
          schema:
            type: string
      requestBody:
        description: Content of the ACH file (in json or raw text)
        required: true
        content:
          text/plain:
            schema:
              description: A plaintext ACH file
              type: string
              example: "101 231380104"
          application/json:
            schema:
              $ref: '#/components/schemas/CreateFile'
      responses:
        '200':
          description: A JSON object containing a new File
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/CreateFileResponse'
components:
  schemas:
    CreateFile:
      type: object
      properties:
        fileHeader:
          type: object
    CreateFileResponse:
      type: object
      properties:
        id:
          type: string
        error:
          type: string
    advFileControl:
      type: object
      properties:
        batchCount:
          type: integer
`)
	generated := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: eed-ach
  version: 1.0.0
paths:
  /files/{fileID}:
    post:
      operationId: postFilesFileID
      parameters:
        - name: fileID
          in: path
          required: true
          schema:
            type: string
      requestBody:
        required: true
        content:
          application/json:
            schema:
              $ref: '#/components/schemas/advFileControl'
      responses:
        '200':
          description: OK
          content:
            application/json:
              schema:
                type: object
                additionalProperties:
                  type: object
components:
  schemas:
    advFileControl:
      type: object
      properties:
        batchCount:
          type: integer
`)

	merged := MergePreserving(base, generated)
	body := merged.Paths.Value("/files/{fileID}").Post.RequestBody.Value
	require.Equal(t, "Content of the ACH file (in json or raw text)", body.Description)
	require.Contains(t, body.Content, "text/plain")
	require.Contains(t, body.Content, "application/json")
	require.Equal(t, "#/components/schemas/CreateFile", body.Content["application/json"].Schema.Ref)
	require.Equal(t, openapi3.TypeString, schemaSingleType(body.Content["text/plain"].Schema.Value))
	require.Equal(t, "A plaintext ACH file", body.Content["text/plain"].Schema.Value.Description)
	require.Equal(t, "#/components/schemas/CreateFileResponse", jsonResponseSchema(t, merged, "/files/{fileID}", http.MethodPost, "200").Ref)
	require.Contains(t, merged.Components.Schemas, "CreateFile")
	require.Contains(t, merged.Components.Schemas, "advFileControl")
	requireRoundTripValidate(t, merged)
}

func TestMergePreserving_RefVsInlineEmptyObject(t *testing.T) {
	base := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /n:
    get:
      operationId: getN
      responses:
        '200':
          description: ok
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/Named'
components:
  schemas:
    Named:
      type: object
      properties:
        n:
          type: integer
`)
	generated := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /n:
    get:
      operationId: getN
      responses:
        '200':
          description: OK
          content:
            application/json:
              schema: {}
`)
	merged := MergePreserving(base, generated)
	require.Equal(t, "#/components/schemas/Named", jsonResponseSchema(t, merged, "/n", http.MethodGet, "200").Ref)
	requireRoundTripValidate(t, merged)
}

func TestMergePreserving_EmptyPropertiesRefBeatsGenericObject(t *testing.T) {
	baseYAML := `
openapi: 3.0.3
info:
  title: ACH
  version: 1.0.0
paths:
  /files/{fileID}/segment:
    post:
      operationId: segmentFileID
      parameters:
        - name: fileID
          in: path
          required: true
          schema:
            type: string
      requestBody:
        description: Optional configuration for segmenting files
        content:
          application/json:
            schema:
              $ref: '#/components/schemas/SegmentFileConfiguration'
      responses:
        '200':
          description: ok
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/SegmentFileConfiguration'
        '201':
          description: created
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/ClosedObject'
components:
  schemas:
    SegmentFileConfiguration:
      properties: {}
    ClosedObject:
      type: object
      additionalProperties: false
`
	base := loadOpenAPI(t, baseYAML)

	t.Run("vs type object", func(t *testing.T) {
		generated := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: server
  version: 1.0.0
paths:
  /files/{fileID}/segment:
    post:
      operationId: postFilesFileIDSegment
      parameters:
        - name: fileID
          in: path
          required: true
          schema:
            type: string
      requestBody:
        content:
          application/json:
            schema:
              type: object
      responses:
        '200':
          description: OK
          content:
            application/json:
              schema:
                type: object
        '201':
          description: OK
          content:
            application/json:
              schema:
                type: object
`)
		merged := MergePreserving(base, generated)
		body := merged.Paths.Value("/files/{fileID}/segment").Post.RequestBody.Value
		require.Equal(t, "#/components/schemas/SegmentFileConfiguration", body.Content["application/json"].Schema.Ref)
		require.Equal(t, "#/components/schemas/SegmentFileConfiguration", jsonResponseSchema(t, merged, "/files/{fileID}/segment", http.MethodPost, "200").Ref)
		require.Equal(t, "#/components/schemas/ClosedObject", jsonResponseSchema(t, merged, "/files/{fileID}/segment", http.MethodPost, "201").Ref)
		require.NotNil(t, merged.Components.Schemas["SegmentFileConfiguration"].Value.Properties)
		require.Empty(t, merged.Components.Schemas["SegmentFileConfiguration"].Value.Properties)
		requireRoundTripValidate(t, merged)
	})

	t.Run("vs object map", func(t *testing.T) {
		generated := FromSpec(&extract.Spec{
			Title:   "server",
			Version: "1.0.0",
			Routes: []extract.Route{{
				Method: http.MethodPost,
				Path:   "/files/{fileID}/segment",
				Params: []extract.Param{{Name: "fileID", In: extract.InPath, Required: true, Schema: &extract.Schema{Type: "string"}}},
				RequestBody: &extract.Body{
					ContentType: "application/json",
					Schema:      genericMapExtractSchema(),
				},
				Responses: []extract.Response{{
					Status: http.StatusOK,
					Body: &extract.Body{
						ContentType: "application/json",
						Schema:      genericMapExtractSchema(),
					},
				}, {
					Status: http.StatusCreated,
					Body: &extract.Body{
						ContentType: "application/json",
						Schema:      genericMapExtractSchema(),
					},
				}},
			}},
		})
		merged := MergePreserving(base, generated)
		body := merged.Paths.Value("/files/{fileID}/segment").Post.RequestBody.Value
		require.Equal(t, "#/components/schemas/SegmentFileConfiguration", body.Content["application/json"].Schema.Ref)
		require.Equal(t, "#/components/schemas/SegmentFileConfiguration", jsonResponseSchema(t, merged, "/files/{fileID}/segment", http.MethodPost, "200").Ref)
		require.Equal(t, "#/components/schemas/ClosedObject", jsonResponseSchema(t, merged, "/files/{fileID}/segment", http.MethodPost, "201").Ref)
		requireRoundTripValidate(t, merged)
	})
}

func TestMergePreserving_RequiredOnlyForNewGeneratedProperties(t *testing.T) {
	base := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /files:
    get:
      operationId: getFiles
      responses:
        '200':
          description: ok
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/File'
components:
  schemas:
    File:
      description: an ACH file
      type: object
      required: [name]
      properties:
        id:
          type: string
        name:
          type: string
          description: file name
        batches:
          type: array
          items:
            type: object
`)
	generated := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /files:
    get:
      operationId: getFiles
      responses:
        '200':
          description: OK
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/File'
components:
  schemas:
    File:
      type: object
      required: [id, name, batches, extra]
      properties:
        id:
          type: string
        name:
          type: string
        batches:
          type: array
          items:
            type: object
        extra:
          type: boolean
`)
	baseRequired := append([]string(nil), base.Components.Schemas["File"].Value.Required...)
	genRequired := append([]string(nil), generated.Components.Schemas["File"].Value.Required...)

	merged := MergePreserving(base, generated)
	file := merged.Components.Schemas["File"].Value
	require.Equal(t, "an ACH file", file.Description)
	require.Contains(t, file.Properties, "id")
	require.Contains(t, file.Properties, "name")
	require.Contains(t, file.Properties, "batches")
	require.Contains(t, file.Properties, "extra")
	require.Equal(t, []string{"name", "extra"}, file.Required)
	require.Equal(t, "file name", file.Properties["name"].Value.Description)
	require.Equal(t, baseRequired, base.Components.Schemas["File"].Value.Required)
	require.Equal(t, genRequired, generated.Components.Schemas["File"].Value.Required)
	requireRoundTripValidate(t, merged)
}

func TestMergePreserving_CrossFamilyGeneratedMediaTypeNotAdded(t *testing.T) {
	base := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: ACH
  version: 1.0.0
paths:
  /files/{fileID}/new:
    post:
      operationId: createNewFile
      parameters:
        - name: fileID
          in: path
          required: true
          schema:
            type: string
      requestBody:
        description: Content of the ACH file (in json or raw text)
        required: true
        content:
          text/plain:
            schema:
              description: A plaintext Nacha formatted file
              type: string
      responses:
        '200':
          description: created
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/CreateFileResponse'
components:
  schemas:
    CreateFileResponse:
      type: object
      properties:
        id:
          type: string
    advFileControl:
      type: object
      properties:
        batchCount:
          type: integer
`)
	generated := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: eed-ach
  version: 1.0.0
paths:
  /files/{fileID}/new:
    post:
      operationId: postFilesFileIDNew
      parameters:
        - name: fileID
          in: path
          required: true
          schema:
            type: string
      requestBody:
        required: true
        content:
          application/json:
            schema:
              $ref: '#/components/schemas/advFileControl'
      responses:
        '200':
          description: OK
          content:
            application/json:
              schema:
                type: object
                additionalProperties:
                  type: object
components:
  schemas:
    advFileControl:
      type: object
      properties:
        batchCount:
          type: integer
`)
	merged := MergePreserving(base, generated)
	body := merged.Paths.Value("/files/{fileID}/new").Post.RequestBody.Value
	require.Equal(t, "Content of the ACH file (in json or raw text)", body.Description)
	require.Contains(t, body.Content, "text/plain")
	require.NotContains(t, body.Content, "application/json")
	require.Equal(t, openapi3.TypeString, schemaSingleType(body.Content["text/plain"].Schema.Value))
	require.Equal(t, "#/components/schemas/CreateFileResponse", jsonResponseSchema(t, merged, "/files/{fileID}/new", http.MethodPost, "200").Ref)
	require.Contains(t, merged.Components.Schemas, "advFileControl")
	requireRoundTripValidate(t, merged)
}

func TestMergePreserving_JSONOnlyBaseDropsGeneratedText(t *testing.T) {
	base := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /items:
    post:
      operationId: createItem
      requestBody:
        content:
          application/json:
            schema:
              $ref: '#/components/schemas/Item'
      responses:
        '200':
          description: ok
components:
  schemas:
    Item:
      type: object
      properties:
        id:
          type: string
`)
	generated := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /items:
    post:
      operationId: createItem
      requestBody:
        content:
          text/plain:
            schema:
              type: string
      responses:
        '200':
          description: OK
`)
	merged := MergePreserving(base, generated)
	body := merged.Paths.Value("/items").Post.RequestBody.Value.Content
	require.Contains(t, body, "application/json")
	require.NotContains(t, body, "text/plain")
	require.Equal(t, "#/components/schemas/Item", body["application/json"].Schema.Ref)
	requireRoundTripValidate(t, merged)
}

func TestSchemaRefSpecificity_BooleanTrueRefIsAny(t *testing.T) {
	anyTrue := true
	comps := &openapi3.Components{Schemas: openapi3.Schemas{
		"Any":   {Value: &openapi3.Schema{Always: &anyTrue}},
		"Empty": {Value: &openapi3.Schema{Properties: openapi3.Schemas{}}},
	}}
	anyRef := &openapi3.SchemaRef{Ref: "#/components/schemas/Any", Value: comps.Schemas["Any"].Value}
	emptyRef := &openapi3.SchemaRef{Ref: "#/components/schemas/Empty", Value: comps.Schemas["Empty"].Value}
	generic := &openapi3.SchemaRef{Value: &openapi3.Schema{Type: &openapi3.Types{openapi3.TypeObject}}}
	require.Equal(t, specNone, schemaRefSpecificity(anyRef, comps))
	require.Equal(t, specConcreteObject, schemaRefSpecificity(emptyRef, comps))
	require.Greater(t, schemaRefSpecificity(emptyRef, comps), schemaRefSpecificity(generic, comps))
}

func TestMergePreserving_ArrayItemsNotReplacedByObjectRef(t *testing.T) {
	base := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: Watchman
  version: 1.0.0
paths:
  /v2/export/{fileType}:
    get:
      operationId: export
      parameters:
        - name: fileType
          in: path
          required: true
          schema:
            type: string
      responses:
        '200':
          description: a list of entities
          content:
            application/json:
              schema:
                type: array
                items:
                  $ref: '#/components/schemas/Entity'
components:
  schemas:
    Entity:
      type: object
      properties:
        id:
          type: string
        name:
          type: string
      required: [id]
    errorResponse:
      type: object
      properties:
        error:
          type: string
`)
	generated := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: Watchman
  version: 1.0.0
paths:
  /v2/export/{fileType}:
    get:
      operationId: getV2ExportFileType
      parameters:
        - name: fileType
          in: path
          required: true
          schema:
            type: string
      responses:
        '200':
          description: OK
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/errorResponse'
components:
  schemas:
    errorResponse:
      type: object
      properties:
        error:
          type: string
`)
	// Extraction emits example: "" on object schemas; kin-openapi Validate
	// rejects that YAML, so attach it the way FromSpec does after parse.
	jsonResponseMediaType(t, generated, "/v2/export/{fileType}", http.MethodGet, "200").Example = ""
	merged := MergePreserving(base, generated)
	schema := jsonResponseSchema(t, merged, "/v2/export/{fileType}", http.MethodGet, "200")
	require.Empty(t, schema.Ref)
	require.NotNil(t, schema.Value)
	require.Equal(t, openapi3.TypeArray, schemaSingleType(schema.Value))
	require.NotNil(t, schema.Value.Items)
	require.Equal(t, "#/components/schemas/Entity", schema.Value.Items.Ref)
	mt := merged.Paths.Value("/v2/export/{fileType}").Get.Responses.Value("200").Value.Content["application/json"]
	require.Nil(t, mt.Example)
	require.Equal(t, "", jsonResponseMediaType(t, generated, "/v2/export/{fileType}", http.MethodGet, "200").Example)
	require.Contains(t, merged.Components.Schemas, "Entity")
	require.Contains(t, merged.Components.Schemas, "errorResponse")
	requireRoundTripValidate(t, merged)
}

func TestMergePreserving_ArrayOfRefKeepsItemsOverGenericArray(t *testing.T) {
	base := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: Watchman
  version: 1.0.0
paths:
  /v2/export/{fileType}:
    get:
      operationId: export
      parameters:
        - name: fileType
          in: path
          required: true
          schema:
            type: string
      responses:
        '200':
          description: a list of entities
          content:
            application/json:
              schema:
                type: array
                items:
                  $ref: '#/components/schemas/Entity'
components:
  schemas:
    Entity:
      type: object
      properties:
        id:
          type: string
`)
	generated := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: Watchman
  version: 1.0.0
paths:
  /v2/export/{fileType}:
    get:
      operationId: getV2ExportFileType
      parameters:
        - name: fileType
          in: path
          required: true
          schema:
            type: string
      responses:
        '200':
          description: OK
          content:
            application/json:
              schema:
                type: array
                items:
                  type: object
                  additionalProperties:
                    type: object
`)
	merged := MergePreserving(base, generated)
	schema := jsonResponseSchema(t, merged, "/v2/export/{fileType}", http.MethodGet, "200")
	require.Equal(t, openapi3.TypeArray, schemaSingleType(schema.Value))
	require.Equal(t, "#/components/schemas/Entity", schema.Value.Items.Ref)
	requireRoundTripValidate(t, merged)
}

func TestMergePreserving_PrimitiveNotReplacedByObjectRef(t *testing.T) {
	base := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /id:
    get:
      operationId: getID
      responses:
        '200':
          description: ok
          content:
            application/json:
              schema:
                type: string
                format: uuid
`)
	generated := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /id:
    get:
      operationId: getID
      responses:
        '200':
          description: OK
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/Wrapper'
components:
  schemas:
    Wrapper:
      type: object
      properties:
        id:
          type: string
`)
	merged := MergePreserving(base, generated)
	s := merged.Paths.Value("/id").Get.Responses.Value("200").Value.Content["application/json"].Schema
	require.Empty(t, s.Ref)
	require.Equal(t, openapi3.TypeString, schemaSingleType(s.Value))
	require.Equal(t, "uuid", s.Value.Format)
	requireRoundTripValidate(t, merged)
}

func TestMergePreserving_DifferentKindDropsGeneratedExample(t *testing.T) {
	base := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /users/{id}:
    get:
      operationId: getUser
      parameters:
        - name: id
          in: path
          required: true
          schema:
            type: string
      responses:
        '400':
          description: bad request
          content:
            application/json:
              schema:
                type: string
                nullable: true
`)
	generated := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /users/{id}:
    get:
      operationId: getUsersId
      parameters:
        - name: id
          in: path
          required: true
          schema:
            type: string
      responses:
        '400':
          description: Bad Request
          content:
            application/json:
              schema:
                type: object
                additionalProperties:
                  type: string
              example:
                error: bad request
`)
	merged := MergePreserving(base, generated)
	mt := jsonResponseMediaType(t, merged, "/users/{id}", http.MethodGet, "400")
	require.Equal(t, openapi3.TypeString, schemaSingleType(mt.Schema.Value))
	require.Nil(t, mt.Example)
	require.Equal(t, map[string]any{"error": "bad request"}, jsonResponseMediaType(t, generated, "/users/{id}", http.MethodGet, "400").Example)
	requireRoundTripValidate(t, merged)
}

func TestMergePreserving_GeneratedEmptyStringMediaTypeExampleDropped(t *testing.T) {
	base := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /v2/search:
    get:
      operationId: search
      responses:
        '200':
          description: results
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/Search'
              examples:
                sample:
                  value:
                    query: alice
components:
  schemas:
    Search:
      type: object
      properties:
        query:
          type: string
`)
	generated := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /v2/search:
    get:
      operationId: getV2Search
      responses:
        '200':
          description: OK
          content:
            application/json:
              schema:
                type: object
                additionalProperties:
                  type: object
`)
	jsonResponseMediaType(t, generated, "/v2/search", http.MethodGet, "200").Example = ""
	merged := MergePreserving(base, generated)
	mt := merged.Paths.Value("/v2/search").Get.Responses.Value("200").Value.Content["application/json"]
	require.Equal(t, "#/components/schemas/Search", mt.Schema.Ref)
	require.Nil(t, mt.Example)
	require.Contains(t, mt.Examples, "sample")
	require.Equal(t, "", jsonResponseMediaType(t, generated, "/v2/search", http.MethodGet, "200").Example)
	requireRoundTripValidate(t, merged)
}

func TestMergePreserving_GeneratedEmptyStringNamedExampleDropped(t *testing.T) {
	base := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /v2/search:
    get:
      operationId: search
      responses:
        '200':
          description: results
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/Search'
components:
  schemas:
    Search:
      type: object
      properties:
        query:
          type: string
`)
	generated := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /v2/search:
    get:
      operationId: getV2Search
      responses:
        '200':
          description: OK
          content:
            application/json:
              schema:
                type: object
              examples:
                keep:
                  value:
                    query: bob
`)
	genMT := jsonResponseMediaType(t, generated, "/v2/search", http.MethodGet, "200")
	genMT.Examples["empty"] = &openapi3.ExampleRef{Value: &openapi3.Example{Value: ""}}
	merged := MergePreserving(base, generated)
	mt := merged.Paths.Value("/v2/search").Get.Responses.Value("200").Value.Content["application/json"]
	require.Equal(t, "#/components/schemas/Search", mt.Schema.Ref)
	require.NotContains(t, mt.Examples, "empty")
	require.Contains(t, mt.Examples, "keep")
	require.Contains(t, genMT.Examples, "empty")
	requireRoundTripValidate(t, merged)
}

func TestMergePreserving_GeneratedNonEmptyMediaTypeExampleKeptWhenBaseHasNone(t *testing.T) {
	base := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /ping:
    get:
      operationId: ping
      responses:
        '200':
          description: ok
          content:
            application/json:
              schema:
                type: object
`)
	generated := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /ping:
    get:
      operationId: ping
      responses:
        '200':
          description: OK
          content:
            application/json:
              schema:
                type: object
                properties:
                  ok:
                    type: boolean
              example:
                ok: true
`)
	merged := MergePreserving(base, generated)
	mt := merged.Paths.Value("/ping").Get.Responses.Value("200").Value.Content["application/json"]
	require.Equal(t, map[string]any{"ok": true}, mt.Example)
	require.Contains(t, mt.Schema.Value.Properties, "ok")
	requireRoundTripValidate(t, merged)
}

func TestMergePreserving_CombinatorsPreservedOverGenericObject(t *testing.T) {
	base := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /one:
    post:
      operationId: postOne
      requestBody:
        content:
          application/json:
            schema:
              oneOf:
                - $ref: '#/components/schemas/A'
                - $ref: '#/components/schemas/B'
      responses:
        '200':
          description: ok
          content:
            application/json:
              schema:
                anyOf:
                  - type: string
                  - type: integer
        '201':
          description: created
          content:
            application/json:
              schema:
                allOf:
                  - $ref: '#/components/schemas/A'
                  - type: object
                    properties:
                      extra:
                        type: boolean
components:
  schemas:
    A:
      type: object
      properties:
        a:
          type: string
    B:
      type: object
      properties:
        b:
          type: integer
`)
	generated := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /one:
    post:
      operationId: postOne
      requestBody:
        content:
          application/json:
            schema:
              type: object
      responses:
        '200':
          description: OK
          content:
            application/json:
              schema:
                type: object
                additionalProperties:
                  type: object
        '201':
          description: OK
          content:
            application/json:
              schema:
                type: object
`)
	merged := MergePreserving(base, generated)
	bodySchema := merged.Paths.Value("/one").Post.RequestBody.Value.Content["application/json"].Schema.Value
	require.Len(t, bodySchema.OneOf, 2)
	require.Equal(t, "#/components/schemas/A", bodySchema.OneOf[0].Ref)
	got200 := merged.Paths.Value("/one").Post.Responses.Value("200").Value.Content["application/json"].Schema.Value
	require.Len(t, got200.AnyOf, 2)
	got201 := merged.Paths.Value("/one").Post.Responses.Value("201").Value.Content["application/json"].Schema.Value
	require.Len(t, got201.AllOf, 2)
	requireRoundTripValidate(t, merged)
}

func TestMergePreserving_ExamplesAndDescriptionsPreserved(t *testing.T) {
	base := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /pets:
    get:
      operationId: listPets
      responses:
        '200':
          description: a pet list
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/Pet'
              examples:
                sample:
                  summary: a cat
                  value:
                    name: Whiskers
    post:
      operationId: createPet
      requestBody:
        content:
          multipart/form-data:
            schema:
              type: object
              properties:
                name:
                  type: string
            encoding:
              name:
                contentType: text/plain
            example:
              name: Whiskers
      responses:
        '200':
          description: created
components:
  schemas:
    Pet:
      description: a pet
      type: object
      properties:
        name:
          type: string
          description: pet name
          example: Whiskers
      example:
        name: Whiskers
`)
	generated := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /pets:
    get:
      operationId: listPets
      responses:
        '200':
          description: OK
          content:
            application/json:
              schema:
                type: object
                additionalProperties:
                  type: object
    post:
      operationId: createPet
      requestBody:
        content:
          multipart/form-data:
            schema:
              type: object
      responses:
        '200':
          description: OK
components:
  schemas:
    Pet:
      type: object
      properties:
        name:
          type: string
`)
	merged := MergePreserving(base, generated)
	mt := merged.Paths.Value("/pets").Get.Responses.Value("200").Value.Content["application/json"]
	require.Equal(t, "#/components/schemas/Pet", mt.Schema.Ref)
	require.Contains(t, mt.Examples, "sample")
	require.Equal(t, "a cat", mt.Examples["sample"].Value.Summary)
	postMT := merged.Paths.Value("/pets").Post.RequestBody.Value.Content["multipart/form-data"]
	require.Contains(t, postMT.Encoding, "name")
	require.Equal(t, map[string]any{"name": "Whiskers"}, postMT.Example)
	pet := merged.Components.Schemas["Pet"].Value
	require.Equal(t, "a pet", pet.Description)
	require.Equal(t, map[string]any{"name": "Whiskers"}, pet.Example)
	require.Equal(t, "pet name", pet.Properties["name"].Value.Description)
	require.Equal(t, "Whiskers", pet.Properties["name"].Value.Example)
	requireRoundTripValidate(t, merged)
}

func TestMergePreserving_NewStatusCodesMediaTypesAndFieldsMerged(t *testing.T) {
	base := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /pets:
    post:
      operationId: createPet
      requestBody:
        content:
          application/json:
            schema:
              $ref: '#/components/schemas/Pet'
      responses:
        '200':
          description: existing
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/Pet'
        '400':
          description: bad request
components:
  schemas:
    Pet:
      description: a pet
      type: object
      required: [name]
      properties:
        name:
          type: string
          description: pet name
    Problem:
      type: object
      properties:
        type:
          type: string
`)
	generated := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /pets:
    post:
      operationId: createPet
      requestBody:
        content:
          application/json:
            schema:
              $ref: '#/components/schemas/Pet'
          application/problem+json:
            schema:
              $ref: '#/components/schemas/Problem'
          application/xml:
            schema:
              $ref: '#/components/schemas/XmlPet'
      responses:
        '200':
          description: OK
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/Pet'
            application/problem+json:
              schema:
                $ref: '#/components/schemas/Problem'
            application/xml:
              schema:
                $ref: '#/components/schemas/XmlPet'
        '201':
          description: created
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/Pet'
components:
  schemas:
    Pet:
      type: object
      properties:
        name:
          type: string
        tag:
          type: string
    Problem:
      type: object
      properties:
        type:
          type: string
    XmlPet:
      type: object
      properties:
        name:
          type: string
`)
	merged := MergePreserving(base, generated)
	op := merged.Paths.Value("/pets").Post
	require.Contains(t, op.RequestBody.Value.Content, "application/json")
	require.Contains(t, op.RequestBody.Value.Content, "application/problem+json")
	require.NotContains(t, op.RequestBody.Value.Content, "application/xml")
	require.Equal(t, "#/components/schemas/Pet", op.RequestBody.Value.Content["application/json"].Schema.Ref)
	require.Equal(t, "#/components/schemas/Problem", op.RequestBody.Value.Content["application/problem+json"].Schema.Ref)
	require.NotNil(t, op.Responses.Value("200"))
	require.NotNil(t, op.Responses.Value("400"), "base-only status must be kept")
	require.NotNil(t, op.Responses.Value("201"), "generated-only status must be added")
	require.Equal(t, "existing", *op.Responses.Value("200").Value.Description)
	require.Contains(t, op.Responses.Value("200").Value.Content, "application/problem+json")
	require.NotContains(t, op.Responses.Value("200").Value.Content, "application/xml")
	pet := merged.Components.Schemas["Pet"].Value
	require.Equal(t, "a pet", pet.Description)
	require.Contains(t, pet.Properties, "name")
	require.Contains(t, pet.Properties, "tag")
	require.Equal(t, "pet name", pet.Properties["name"].Value.Description)
	require.Contains(t, pet.Required, "name")
	require.Contains(t, merged.Components.Schemas, "XmlPet")
	requireRoundTripValidate(t, merged)
}

func TestMergePreserving_ComponentSchemaWeakerGeneratedKeptBase(t *testing.T) {
	base := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /x:
    get:
      operationId: getX
      responses:
        '200':
          description: ok
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/Thing'
components:
  schemas:
    Thing:
      description: hand-authored
      type: object
      properties:
        id:
          type: string
          format: uuid
        name:
          type: string
          enum: [a, b]
      required: [id]
    OnlyBase:
      type: string
      format: email
`)
	generated := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /x:
    get:
      operationId: getX
      responses:
        '200':
          description: OK
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/Thing'
components:
  schemas:
    Thing:
      type: object
      additionalProperties:
        type: object
    OnlyGen:
      type: integer
`)
	merged := MergePreserving(base, generated)
	thing := merged.Components.Schemas["Thing"].Value
	require.Equal(t, "hand-authored", thing.Description)
	require.Contains(t, thing.Properties, "id")
	require.Equal(t, "uuid", thing.Properties["id"].Value.Format)
	require.Equal(t, []any{"a", "b"}, thing.Properties["name"].Value.Enum)
	require.Contains(t, merged.Components.Schemas, "OnlyBase")
	require.Contains(t, merged.Components.Schemas, "OnlyGen")
	require.Equal(t, "#/components/schemas/Thing", jsonResponseSchema(t, merged, "/x", http.MethodGet, "200").Ref)
	requireRoundTripValidate(t, merged)
}

func TestMergePreserving_StringConstraintsBeatBareString(t *testing.T) {
	base := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /t:
    get:
      operationId: getT
      responses:
        '200':
          description: ok
          content:
            application/json:
              schema:
                type: string
                format: uuid
                enum: [aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa]
                description: id
`)
	generated := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /t:
    get:
      operationId: getT
      responses:
        '200':
          description: OK
          content:
            application/json:
              schema:
                type: string
`)
	merged := MergePreserving(base, generated)
	s := merged.Paths.Value("/t").Get.Responses.Value("200").Value.Content["application/json"].Schema.Value
	require.Equal(t, "uuid", s.Format)
	require.Equal(t, []any{"aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"}, s.Enum)
	require.Equal(t, "id", s.Description)
	requireRoundTripValidate(t, merged)
}

func TestMergePreserving_RequestBodyAndResponseComponentRefs(t *testing.T) {
	base := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /v:
    post:
      operationId: validate
      requestBody:
        $ref: '#/components/requestBodies/ValidateBody'
      responses:
        '200':
          $ref: '#/components/responses/ValidateOK'
components:
  requestBodies:
    ValidateBody:
      required: true
      description: payload
      content:
        application/json:
          schema:
            $ref: '#/components/schemas/Payload'
  responses:
    ValidateOK:
      description: validated
      content:
        application/json:
          schema:
            $ref: '#/components/schemas/Payload'
  schemas:
    Payload:
      type: object
      properties:
        ok:
          type: boolean
`)
	generated := FromSpec(&extract.Spec{
		Title:   "API",
		Version: "1.0.0",
		Routes: []extract.Route{{
			Method: http.MethodPost,
			Path:   "/v",
			RequestBody: &extract.Body{
				ContentType: "application/json",
				Schema:      &extract.Schema{Type: "object"},
			},
			Responses: []extract.Response{{Status: http.StatusOK, Description: "OK"}},
		}},
	})

	merged := MergePreserving(base, generated)
	require.Equal(t, "#/components/requestBodies/ValidateBody", merged.Paths.Value("/v").Post.RequestBody.Ref)
	require.Equal(t, "#/components/responses/ValidateOK", merged.Paths.Value("/v").Post.Responses.Value("200").Ref)
	require.Contains(t, merged.Components.RequestBodies, "ValidateBody")
	require.Contains(t, merged.Components.Responses, "ValidateOK")
	requireRoundTripValidate(t, merged)
}

func TestMergePreserving_CyclicComponentSchemaRefs(t *testing.T) {
	base := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /nodes:
    get:
      operationId: getNodes
      responses:
        '200':
          description: ok
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/Node'
components:
  schemas:
    Node:
      description: a tree node
      type: object
      properties:
        child:
          $ref: '#/components/schemas/Node'
`)
	generated := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /nodes:
    get:
      operationId: getNodes
      responses:
        '200':
          description: OK
          content:
            application/json:
              schema:
                type: object
                additionalProperties:
                  type: object
components:
  schemas:
    Node:
      type: object
      additionalProperties:
        type: object
`)
	merged := MergePreserving(base, generated)
	require.Equal(t, "#/components/schemas/Node", jsonResponseSchema(t, merged, "/nodes", http.MethodGet, "200").Ref)
	node := merged.Components.Schemas["Node"].Value
	require.Equal(t, "a tree node", node.Description)
	require.Equal(t, "#/components/schemas/Node", node.Properties["child"].Ref)
	requireRoundTripValidate(t, merged)
}

func TestMergePreserving_SchemaMergeDoesNotMutateInputs(t *testing.T) {
	base := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /files:
    get:
      operationId: getFiles
      responses:
        '200':
          description: files
          headers:
            X-Total-Count:
              schema:
                type: integer
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/Files'
              example:
                a: {}
    post:
      operationId: createFiles
      requestBody:
        content:
          application/json:
            schema:
              $ref: '#/components/schemas/CreateFile'
      responses:
        '200':
          description: created
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/Files'
components:
  schemas:
    Files:
      description: map of files
      type: object
      additionalProperties:
        $ref: '#/components/schemas/File'
    File:
      type: object
      properties:
        id:
          type: string
    CreateFile:
      type: object
      properties:
        name:
          type: string
`)
	generated := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /files:
    get:
      operationId: getFiles
      responses:
        '200':
          description: OK
          headers:
            Content-Type:
              schema:
                type: string
          content:
            application/json:
              schema:
                type: object
                additionalProperties:
                  type: object
    post:
      operationId: createFiles
      requestBody:
        content:
          application/json:
            schema:
              type: object
      responses:
        '200':
          description: OK
          content:
            application/json:
              schema:
                type: object
components:
  schemas:
    Files:
      type: object
      additionalProperties:
        type: object
    CreateFile:
      type: object
`)
	genGet := generated.Paths.Value("/files").Get.Responses.Value("200").Value
	genGetContent := genGet.Content
	genGetHeaders := genGet.Headers
	genPostBody := generated.Paths.Value("/files").Post.RequestBody.Value.Content
	genFiles := generated.Components.Schemas["Files"].Value
	genFilesDesc := genFiles.Description
	genFilesAdd := genFiles.AdditionalProperties.Schema
	baseFilesDesc := base.Components.Schemas["Files"].Value.Description
	baseGetContent := base.Paths.Value("/files").Get.Responses.Value("200").Value.Content

	merged := MergePreserving(base, generated)

	require.Len(t, genGetContent, 1)
	require.NotContains(t, genGetContent, "text/plain")
	require.Empty(t, genGetContent["application/json"].Schema.Ref)
	require.Len(t, genGetHeaders, 1)
	_, hasBaseHeader := genGetHeaders["X-Total-Count"]
	require.False(t, hasBaseHeader)
	require.Len(t, genPostBody, 1)
	require.Empty(t, genPostBody["application/json"].Schema.Ref)
	require.Equal(t, genFilesDesc, generated.Components.Schemas["Files"].Value.Description)
	require.Equal(t, genFilesAdd, generated.Components.Schemas["Files"].Value.AdditionalProperties.Schema)
	require.Equal(t, baseFilesDesc, base.Components.Schemas["Files"].Value.Description)
	require.Equal(t, "#/components/schemas/Files", baseGetContent["application/json"].Schema.Ref)

	require.Equal(t, "#/components/schemas/Files", jsonResponseSchema(t, merged, "/files", http.MethodGet, "200").Ref)
	require.Equal(t, "#/components/schemas/CreateFile", merged.Paths.Value("/files").Post.RequestBody.Value.Content["application/json"].Schema.Ref)
	require.Equal(t, "map of files", merged.Components.Schemas["Files"].Value.Description)
	requireRoundTripValidate(t, merged)
}

func TestMergePreserving_BareStringDoesNotReplaceRef(t *testing.T) {
	base := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /id:
    get:
      operationId: getID
      responses:
        '200':
          description: ok
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/ID'
components:
  schemas:
    ID:
      type: string
      format: uuid
`)
	generated := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /id:
    get:
      operationId: getID
      responses:
        '200':
          description: OK
          content:
            application/json:
              schema:
                type: string
`)
	merged := MergePreserving(base, generated)
	require.Equal(t, "#/components/schemas/ID", jsonResponseSchema(t, merged, "/id", http.MethodGet, "200").Ref)
	requireRoundTripValidate(t, merged)
}

func loadOpenAPI(t *testing.T, yaml string) *openapi3.T {
	t.Helper()
	doc, err := openapi3.NewLoader().LoadFromData([]byte(strings.TrimSpace(yaml)))
	require.NoError(t, err)
	require.NoError(t, doc.Validate(context.Background()))
	return doc
}

func mustMarshalJSON(t *testing.T, doc *openapi3.T) []byte {
	t.Helper()
	raw, err := doc.MarshalJSON()
	require.NoError(t, err)
	return raw
}

func requireRoundTripValidate(t *testing.T, doc *openapi3.T) *openapi3.T {
	t.Helper()
	require.NoError(t, doc.Validate(context.Background()))
	raw, err := MarshalYAML(doc)
	require.NoError(t, err)
	loaded, err := openapi3.NewLoader().LoadFromData(raw)
	require.NoError(t, err)
	require.NoError(t, loaded.Validate(context.Background()))
	return loaded
}

func requireYAMLAndJSONValidate(t *testing.T, doc *openapi3.T) *openapi3.T {
	t.Helper()
	loaded := requireRoundTripValidate(t, doc)
	raw, err := doc.MarshalJSON()
	require.NoError(t, err)
	jloaded, err := openapi3.NewLoader().LoadFromData(raw)
	require.NoError(t, err)
	require.NoError(t, jloaded.Validate(context.Background()))
	return loaded
}

func jsonResponseSchema(t *testing.T, doc *openapi3.T, path, method, status string) *openapi3.SchemaRef {
	t.Helper()
	mt := jsonResponseMediaType(t, doc, path, method, status)
	require.NotNil(t, mt.Schema)
	return mt.Schema
}

func jsonResponseMediaType(t *testing.T, doc *openapi3.T, path, method, status string) *openapi3.MediaType {
	t.Helper()
	item := doc.Paths.Value(path)
	require.NotNil(t, item, path)
	op := item.GetOperation(method)
	require.NotNil(t, op, method+" "+path)
	resp := op.Responses.Value(status)
	require.NotNil(t, resp, status)
	require.NotNil(t, resp.Value)
	mt := resp.Value.Content["application/json"]
	require.NotNil(t, mt, "application/json content")
	return mt
}

func genericMapExtractSchema() *extract.Schema {
	return &extract.Schema{Type: "object", Additional: &extract.Schema{Type: "object"}}
}

func validateRoute(method, path string) extract.Route {
	name := "fileID"
	if strings.Contains(path, "{id}") && !strings.Contains(path, "{fileID}") {
		name = "id"
	}
	return extract.Route{
		Method: method,
		Path:   path,
		Params: []extract.Param{{
			Name:     name,
			In:       extract.InPath,
			Required: true,
			Schema:   &extract.Schema{Type: "string"},
		}},
		Responses: []extract.Response{{Status: http.StatusOK, Description: "OK"}},
	}
}

func boolQueryParam(name string) *openapi3.ParameterRef {
	return &openapi3.ParameterRef{Value: &openapi3.Parameter{
		Name:   name,
		In:     openapi3.ParameterInQuery,
		Schema: &openapi3.SchemaRef{Value: &openapi3.Schema{Type: &openapi3.Types{openapi3.TypeBoolean}}},
	}}
}

func achLikeValidateParams(n int) (openapi3.ParametersMap, openapi3.Parameters) {
	comps := make(openapi3.ParametersMap, n)
	refs := make(openapi3.Parameters, 0, n)
	for i := 0; i < n; i++ {
		key := fmt.Sprintf("Flag%d", i)
		name := fmt.Sprintf("flag%d", i)
		p := &openapi3.Parameter{
			Name:   name,
			In:     openapi3.ParameterInQuery,
			Schema: &openapi3.SchemaRef{Value: &openapi3.Schema{Type: &openapi3.Types{openapi3.TypeBoolean}}},
		}
		comps[key] = &openapi3.ParameterRef{Value: p}
		refs = append(refs, &openapi3.ParameterRef{
			Ref:   "#/components/parameters/" + key,
			Value: p,
		})
	}
	return comps, refs
}

func assertPathItemParamsUnique(t *testing.T, item *openapi3.PathItem, want int) {
	t.Helper()
	require.NotNil(t, item)
	require.Len(t, item.Parameters, want)
	assertNoDuplicateParamIdentities(t, item.Parameters)
	for method, op := range item.Operations() {
		assertNoDuplicateParamIdentities(t, op.Parameters)
		for _, p := range op.Parameters {
			if parameterCoveredBy(p, item.Parameters) {
				key, _ := parameterIdentity(p)
				t.Fatalf("path-level parameter %s duplicated onto %s", key, method)
			}
		}
	}
}

func assertNoDuplicateParamIdentities(t *testing.T, params openapi3.Parameters) {
	t.Helper()
	seen := map[string]bool{}
	for _, p := range params {
		key, ok := parameterIdentity(p)
		require.True(t, ok)
		require.False(t, seen[key], "duplicate parameter %s", key)
		seen[key] = true
	}
}

func pathItemParamNames(t *testing.T, item *openapi3.PathItem) []string {
	t.Helper()
	var names []string
	for _, p := range item.Parameters {
		require.NotNil(t, p)
		require.NotNil(t, p.Value)
		names = append(names, p.Value.Name)
	}
	return names
}

func strPtr(s string) *string { return &s }

var componentRefPattern = regexp.MustCompile(`#/components/(parameters|responses|headers|requestBodies|examples|links|callbacks|schemas|securitySchemes)/([^"' \n]+)`)

func assertComponentRefTargetsPresent(t *testing.T, raw []byte, doc *openapi3.T) {
	t.Helper()
	require.NotNil(t, doc.Components)
	matches := componentRefPattern.FindAllSubmatch(raw, -1)
	require.NotEmpty(t, matches, "expected component $refs in marshaled YAML")
	for _, m := range matches {
		section := string(m[1])
		name := strings.TrimRight(string(m[2]), ",")
		require.True(t, componentHas(doc.Components, section, name), "dangling $ref %s", m[0])
	}
}

func componentHas(c *openapi3.Components, section, name string) bool {
	if c == nil {
		return false
	}
	switch section {
	case "parameters":
		_, ok := c.Parameters[name]
		return ok
	case "responses":
		_, ok := c.Responses[name]
		return ok
	case "headers":
		_, ok := c.Headers[name]
		return ok
	case "requestBodies":
		_, ok := c.RequestBodies[name]
		return ok
	case "examples":
		_, ok := c.Examples[name]
		return ok
	case "links":
		_, ok := c.Links[name]
		return ok
	case "callbacks":
		_, ok := c.Callbacks[name]
		return ok
	case "schemas":
		_, ok := c.Schemas[name]
		return ok
	case "securitySchemes":
		_, ok := c.SecuritySchemes[name]
		return ok
	default:
		return false
	}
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

	baseBefore := mustMarshalJSON(t, base)
	genBefore := mustMarshalJSON(t, generated)

	merged := MergePreserving(base, generated)
	require.JSONEq(t, string(baseBefore), string(mustMarshalJSON(t, base)), "base input must not be mutated")
	require.JSONEq(t, string(genBefore), string(mustMarshalJSON(t, generated)), "generated input must not be mutated")
	require.Equal(t, "#/components/schemas/User", generated.Paths.Find("/item").Get.Responses.Value("200").Value.Content["application/json"].Schema.Ref)
	require.Contains(t, generated.Components.Schemas, "User")
	require.NotContains(t, generated.Components.Schemas, "User2")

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
