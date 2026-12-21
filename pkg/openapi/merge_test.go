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
