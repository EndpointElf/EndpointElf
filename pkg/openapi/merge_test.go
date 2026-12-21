package openapi

import (
	"context"
	"fmt"
	"net/http"
	"path/filepath"
	"regexp"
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
	seen := map[string]bool{}
	for _, p := range item.Parameters {
		key, ok := parameterIdentity(p)
		require.True(t, ok)
		seen[key] = true
	}
	for method, op := range item.Operations() {
		for _, p := range op.Parameters {
			key, ok := parameterIdentity(p)
			if ok && seen[key] {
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
