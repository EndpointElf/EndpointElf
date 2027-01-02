package openapi

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/getkin/kin-openapi/openapi3"
	"github.com/stretchr/testify/require"
)

func widgetPathParam(name string) extract.Param {
	return extract.Param{
		Name:     name,
		In:       extract.InPath,
		Required: true,
		Schema:   &extract.Schema{Type: "string"},
	}
}

func widgetOK() []extract.Response {
	return []extract.Response{{Status: http.StatusOK, Description: "OK"}}
}

func TestMergePreserving_KeepsBasePathKeyAndParamNames(t *testing.T) {
	baseYAML := `
openapi: 3.0.3
info:
  title: widgets
  version: 1.0.0
paths:
  /widgets/{widget_id}:
    parameters:
      - name: widget_id
        in: path
        required: true
        description: Base path-level widget
        schema:
          type: string
    get:
      operationId: getWidget
      responses:
        "200":
          description: ok
`
	base, err := FromReader(strings.NewReader(baseYAML))
	require.NoError(t, err)
	baseOrigin := originPathKeys(base.Paths)

	generated := FromSpec(&extract.Spec{
		Title:   "widgets",
		Version: "1.0.0",
		Routes: []extract.Route{
			{
				Method:    http.MethodGet,
				Path:      "/widgets/{widgetID}",
				Params:    []extract.Param{widgetPathParam("widgetID")},
				Responses: widgetOK(),
			},
			{
				Method:    http.MethodPost,
				Path:      "/widgets/{widgetID}",
				Params:    []extract.Param{widgetPathParam("widgetID")},
				Responses: widgetOK(),
			},
		},
	})
	genPath := generated.Paths.Value("/widgets/{widgetID}")
	require.NotNil(t, genPath)
	genGetParams := append(openapi3.Parameters(nil), genPath.Get.Parameters...)

	merged := MergePreserving(base, generated)
	require.Contains(t, merged.Paths.Map(), "/widgets/{widget_id}")
	require.NotContains(t, merged.Paths.Map(), "/widgets/{widgetID}")
	require.Equal(t, []string{"/widgets/{widget_id}"}, pathKeysInOrder(merged.Paths))
	require.Equal(t, baseOrigin, originPathKeys(base.Paths))
	require.NotNil(t, base.Paths.Value("/widgets/{widget_id}"))
	require.NotNil(t, generated.Paths.Value("/widgets/{widgetID}"))
	require.Equal(t, "widgetID", genGetParams[0].Value.Name)
	require.Equal(t, "widgetID", generated.Paths.Value("/widgets/{widgetID}").Get.Parameters[0].Value.Name)

	item := merged.Paths.Value("/widgets/{widget_id}")
	require.NotNil(t, item)
	require.NotNil(t, item.Get)
	require.NotNil(t, item.Post)
	require.NotEmpty(t, item.Parameters)
	require.Equal(t, "widget_id", item.Parameters[0].Value.Name)
	require.Equal(t, "Base path-level widget", item.Parameters[0].Value.Description)
	require.Empty(t, mergePathParamNames(t, item.Get))
	require.Empty(t, mergePathParamNames(t, item.Post))

	again := MergePreserving(merged, generated)
	require.Contains(t, again.Paths.Map(), "/widgets/{widget_id}")
	require.NotContains(t, again.Paths.Map(), "/widgets/{widgetID}")
	require.Equal(t, "widget_id", again.Paths.Value("/widgets/{widget_id}").Parameters[0].Value.Name)
	require.Equal(t, "Base path-level widget", again.Paths.Value("/widgets/{widget_id}").Parameters[0].Value.Description)

	raw, err := MarshalYAML(merged)
	require.NoError(t, err)
	require.Contains(t, string(raw), "/widgets/{widget_id}")
	require.NotContains(t, string(raw), "/widgets/{widgetID}")
	loaded, err := openapi3.NewLoader().LoadFromData(raw)
	require.NoError(t, err)
	require.NoError(t, loaded.Validate(context.Background()))
	got := loaded.Paths.Value("/widgets/{widget_id}")
	require.NotNil(t, got)
	require.Equal(t, "widget_id", got.Parameters[0].Value.Name)
	require.Equal(t, "Base path-level widget", got.Parameters[0].Value.Description)
}

func TestMergePreserving_RenamesGeneratedOperationAndPathLevelParams(t *testing.T) {
	baseYAML := `
openapi: 3.0.3
info:
  title: widgets
  version: 1.0.0
paths:
  /widgets/{widget_id}:
    parameters:
      - name: widget_id
        in: path
        required: true
        description: keep me
        schema:
          type: string
    get:
      operationId: getWidget
      parameters:
        - name: widget_id
          in: path
          required: true
          description: operation-level base
          schema:
            type: string
      responses:
        "200":
          description: ok
`
	base, err := FromReader(strings.NewReader(baseYAML))
	require.NoError(t, err)

	generatedYAML := `
openapi: 3.0.3
info:
  title: widgets
  version: 1.0.0
paths:
  /widgets/{widgetID}:
    parameters:
      - name: widgetID
        in: path
        required: true
        schema:
          type: string
    get:
      operationId: getWidget
      parameters:
        - name: widgetID
          in: path
          required: true
          schema:
            type: string
      responses:
        "200":
          description: ok
    patch:
      operationId: patchWidget
      parameters:
        - name: widgetID
          in: path
          required: true
          schema:
            type: string
      responses:
        "200":
          description: ok
`
	generated, err := FromReader(strings.NewReader(generatedYAML))
	require.NoError(t, err)

	merged := MergePreserving(base, generated)
	item := merged.Paths.Value("/widgets/{widget_id}")
	require.NotNil(t, item)
	require.Nil(t, merged.Paths.Value("/widgets/{widgetID}"))
	require.Equal(t, "widget_id", item.Parameters[0].Value.Name)
	require.Equal(t, "keep me", item.Parameters[0].Value.Description)
	require.Empty(t, mergePathParamNames(t, item.Get), "equivalent operation path param is stripped")
	require.Empty(t, mergePathParamNames(t, item.Patch))

	require.Equal(t, "widgetID", generated.Paths.Value("/widgets/{widgetID}").Parameters[0].Value.Name)
	require.Equal(t, "widget_id", base.Paths.Value("/widgets/{widget_id}").Parameters[0].Value.Name)

	loaded := reloadMerged(t, merged)
	got := loaded.Paths.Value("/widgets/{widget_id}")
	require.Equal(t, "widget_id", got.Parameters[0].Value.Name)
	require.Empty(t, mergePathParamNames(t, got.Get))
}

func TestMergePreserving_KeepsBaseReferencedPathParam(t *testing.T) {
	baseYAML := `
openapi: 3.0.3
info:
  title: widgets
  version: 1.0.0
paths:
  /widgets/{widget_id}:
    parameters:
      - $ref: '#/components/parameters/WidgetID'
    get:
      operationId: getWidget
      responses:
        "200":
          description: ok
  /other/{widget_id}:
    parameters:
      - $ref: '#/components/parameters/WidgetID'
    get:
      operationId: getOther
      responses:
        "200":
          description: ok
components:
  parameters:
    WidgetID:
      name: widget_id
      in: path
      required: true
      description: shared widget
      schema:
        type: string
`
	base, err := FromReader(strings.NewReader(baseYAML))
	require.NoError(t, err)
	require.NoError(t, base.Validate(t.Context()))

	generated := FromSpec(&extract.Spec{
		Title:   "widgets",
		Version: "1.0.0",
		Routes: []extract.Route{
			{Method: http.MethodGet, Path: "/widgets/{widgetID}", Params: []extract.Param{widgetPathParam("widgetID")}, Responses: widgetOK()},
			{Method: http.MethodDelete, Path: "/widgets/{widgetID}", Params: []extract.Param{widgetPathParam("widgetID")}, Responses: widgetOK()},
		},
	})

	merged := MergePreserving(base, generated)
	require.Contains(t, merged.Paths.Map(), "/widgets/{widget_id}")
	require.NotContains(t, merged.Paths.Map(), "/widgets/{widgetID}")
	require.Contains(t, merged.Paths.Map(), "/other/{widget_id}")
	require.Equal(t, "widget_id", merged.Components.Parameters["WidgetID"].Value.Name)
	require.Equal(t, "#/components/parameters/WidgetID", merged.Paths.Value("/widgets/{widget_id}").Parameters[0].Ref)
	require.Equal(t, "#/components/parameters/WidgetID", merged.Paths.Value("/other/{widget_id}").Parameters[0].Ref)

	loaded := reloadMerged(t, merged)
	widgets := loaded.Paths.Value("/widgets/{widget_id}")
	require.Equal(t, "#/components/parameters/WidgetID", widgets.Parameters[0].Ref)
	require.Equal(t, "widget_id", widgets.Parameters[0].Value.Name)
	require.Equal(t, "shared widget", widgets.Parameters[0].Value.Description)
	require.Equal(t, "widget_id", loaded.Components.Parameters["WidgetID"].Value.Name)
	require.Equal(t, "#/components/parameters/WidgetID", loaded.Paths.Value("/other/{widget_id}").Parameters[0].Ref)
}

func TestMergePreserving_InlinesRenamedGeneratedReferencedPathParam(t *testing.T) {
	baseYAML := `
openapi: 3.0.3
info:
  title: widgets
  version: 1.0.0
paths:
  /widgets/{widget_id}:
    parameters:
      - name: widget_id
        in: path
        required: true
        description: base widget
        schema:
          type: string
    get:
      operationId: getWidget
      responses:
        "200":
          description: ok
`
	base, err := FromReader(strings.NewReader(baseYAML))
	require.NoError(t, err)

	generatedYAML := `
openapi: 3.0.3
info:
  title: widgets
  version: 1.0.0
paths:
  /widgets/{widgetID}:
    parameters:
      - $ref: '#/components/parameters/WID'
    get:
      operationId: getWidget
      responses:
        "200":
          description: ok
    post:
      operationId: postWidget
      parameters:
        - $ref: '#/components/parameters/WID'
      responses:
        "200":
          description: ok
components:
  parameters:
    WID:
      name: widgetID
      in: path
      required: true
      schema:
        type: string
`
	generated, err := FromReader(strings.NewReader(generatedYAML))
	require.NoError(t, err)
	require.NoError(t, generated.Validate(context.Background()))

	merged := MergePreserving(base, generated)
	require.Contains(t, merged.Paths.Map(), "/widgets/{widget_id}")
	require.NotContains(t, merged.Paths.Map(), "/widgets/{widgetID}")
	require.Equal(t, "widgetID", merged.Components.Parameters["WID"].Value.Name)

	loaded := reloadMerged(t, merged)
	item := loaded.Paths.Value("/widgets/{widget_id}")
	require.NotNil(t, item)
	require.NotEmpty(t, item.Parameters)
	require.Empty(t, item.Parameters[0].Ref)
	require.Equal(t, "widget_id", item.Parameters[0].Value.Name)
	require.Equal(t, "base widget", item.Parameters[0].Value.Description)
	require.Equal(t, "widgetID", loaded.Components.Parameters["WID"].Value.Name)
	if item.Post != nil {
		for _, p := range item.Post.Parameters {
			if p.Value != nil && p.Value.In == openapi3.ParameterInPath {
				require.Empty(t, p.Ref)
				require.Equal(t, "widget_id", p.Value.Name)
			}
		}
	}
}

func TestMergePreserving_RetargetsGeneratedPathPointersToBaseKey(t *testing.T) {
	baseYAML := `
openapi: 3.0.3
info:
  title: widgets
  version: 1.0.0
paths:
  /widgets/{widget_id}:
    parameters:
      - name: widget_id
        in: path
        required: true
        schema:
          type: string
    get:
      operationId: getWidget
      responses:
        "200":
          description: ok
          links:
            self:
              operationRef: '#/paths/~1widgets~1{widget_id}'
components:
  links:
    GetWidget:
      operationRef: '#/paths/~1widgets~1{widget_id}'
`
	base, err := FromReader(strings.NewReader(baseYAML))
	require.NoError(t, err)
	require.NoError(t, base.Validate(t.Context()))

	generatedYAML := `
openapi: 3.0.3
info:
  title: widgets
  version: 1.0.0
paths:
  /widgets/{widgetID}:
    parameters:
      - name: widgetID
        in: path
        required: true
        schema:
          type: string
    get:
      operationId: getWidget
      responses:
        "200":
          description: ok
          links:
            self:
              operationRef: '#/paths/~1widgets~1{widgetID}'
            param:
              operationRef: '#/paths/~1widgets~1{widgetID}/get'
  /hooks:
    get:
      operationId: hooks
      responses:
        "200":
          description: ok
          links:
            widget:
              operationRef: '#/paths/~1widgets~1{widgetID}'
components:
  schemas:
    FromParam:
      $ref: '#/paths/~1widgets~1{widgetID}/parameters/0/schema'
  links:
    FromGen:
      operationRef: '#/paths/~1widgets~1{widgetID}'
  callbacks:
    OnWidget:
      '{$request.body#/url}':
        $ref: '#/paths/~1widgets~1{widgetID}'
`
	generated, err := FromReader(strings.NewReader(generatedYAML))
	require.NoError(t, err)
	require.NoError(t, generated.Validate(t.Context()))

	merged := MergePreserving(base, generated)
	require.Contains(t, merged.Paths.Map(), "/widgets/{widget_id}")
	require.NotContains(t, merged.Paths.Map(), "/widgets/{widgetID}")

	const baseRef = "#/paths/~1widgets~1{widget_id}"
	require.Equal(t, baseRef, base.Components.Links["GetWidget"].Value.OperationRef)
	require.Equal(t, "#/paths/~1widgets~1{widgetID}", generated.Components.Links["FromGen"].Value.OperationRef)

	require.Equal(t, baseRef, merged.Components.Links["GetWidget"].Value.OperationRef)
	require.Equal(t, baseRef, merged.Components.Links["FromGen"].Value.OperationRef)
	require.Equal(t, baseRef, merged.Components.Callbacks["OnWidget"].Value.Value("{$request.body#/url}").Ref)
	require.Equal(t, baseRef, merged.Paths.Value("/widgets/{widget_id}").Get.Responses.Value("200").Value.Links["self"].Value.OperationRef)
	require.Equal(t, baseRef, merged.Paths.Value("/hooks").Get.Responses.Value("200").Value.Links["widget"].Value.OperationRef)
	require.Equal(t, "#/paths/~1widgets~1{widget_id}/parameters/0/schema", merged.Components.Schemas["FromParam"].Ref)

	remaps := droppedPathKeyRemaps(base.Paths, generated.Paths, merged.Paths)
	require.Equal(t, map[string]string{"/widgets/{widgetID}": "/widgets/{widget_id}"}, remaps)

	loaded := reloadMerged(t, merged)
	require.Equal(t, baseRef, loaded.Components.Links["GetWidget"].Value.OperationRef)
	require.Equal(t, baseRef, loaded.Components.Links["FromGen"].Value.OperationRef)
	require.Equal(t, baseRef, loaded.Components.Callbacks["OnWidget"].Value.Value("{$request.body#/url}").Ref)
	require.NotNil(t, loaded.Components.Schemas["FromParam"].Value)
	require.True(t, loaded.Components.Schemas["FromParam"].Value.Type.Is(openapi3.TypeString))
}

func TestMergePreserving_EquivalentGeneratedPathsWithoutBaseKeepGeneratedKey(t *testing.T) {
	ok := widgetOK()
	generated := FromSpec(&extract.Spec{
		Title:   "gadgets",
		Version: "1.0.0",
		Routes: []extract.Route{
			{Method: http.MethodGet, Path: "/gadgets/{gadgetID}", Params: []extract.Param{widgetPathParam("gadgetID")}, Responses: ok},
		},
	})
	alt := FromSpec(&extract.Spec{
		Title:   "gadgets",
		Version: "1.0.0",
		Routes: []extract.Route{
			{Method: http.MethodPut, Path: "/gadgets/{gid}", Params: []extract.Param{widgetPathParam("gid")}, Responses: ok},
		},
	})
	generated.Paths.Set("/gadgets/{gid}", alt.Paths.Value("/gadgets/{gid}"))

	base := FromSpec(&extract.Spec{
		Title:   "gadgets",
		Version: "1.0.0",
		Routes:  []extract.Route{{Method: http.MethodGet, Path: "/health", Responses: ok}},
	})

	merged := MergePreserving(base, generated)
	require.Contains(t, merged.Paths.Map(), "/health")
	keys := merged.Paths.Map()
	_, hasGadgetID := keys["/gadgets/{gadgetID}"]
	_, hasGID := keys["/gadgets/{gid}"]
	require.True(t, hasGadgetID != hasGID, "exactly one generated key should remain")
	if hasGadgetID {
		item := keys["/gadgets/{gadgetID}"]
		require.NotNil(t, item.Get)
		require.NotNil(t, item.Put)
		require.Equal(t, []string{"gadgetID"}, mergePathParamNames(t, item.Get))
		require.Equal(t, []string{"gadgetID"}, mergePathParamNames(t, item.Put))
	} else {
		item := keys["/gadgets/{gid}"]
		require.NotNil(t, item.Get)
		require.NotNil(t, item.Put)
		require.Equal(t, []string{"gid"}, mergePathParamNames(t, item.Get))
		require.Equal(t, []string{"gid"}, mergePathParamNames(t, item.Put))
	}
}

func TestMergePreserving_KeepsGeneratedKeyWhenBaseHasNoMatchingPath(t *testing.T) {
	base := FromSpec(&extract.Spec{
		Title:   "widgets",
		Version: "1.0.0",
		Routes: []extract.Route{
			{Method: http.MethodGet, Path: "/health", Responses: widgetOK()},
		},
	})
	generated := FromSpec(&extract.Spec{
		Title:   "widgets",
		Version: "1.0.0",
		Routes: []extract.Route{
			{Method: http.MethodGet, Path: "/widgets/{widgetID}", Params: []extract.Param{widgetPathParam("widgetID")}, Responses: widgetOK()},
			{Method: http.MethodGet, Path: "/health", Responses: widgetOK()},
		},
	})

	merged := MergePreserving(base, generated)
	require.Contains(t, merged.Paths.Map(), "/widgets/{widgetID}")
	require.NotContains(t, merged.Paths.Map(), "/widgets/{widget_id}")
	require.Equal(t, []string{"widgetID"}, mergePathParamNames(t, merged.Paths.Value("/widgets/{widgetID}").Get))
	require.Equal(t, []string{"/health", "/widgets/{widgetID}"}, pathKeysInOrder(merged.Paths))
}

func TestMergePreserving_NilBaseLeavesGeneratedPathKeys(t *testing.T) {
	generated := FromSpec(&extract.Spec{
		Title:   "widgets",
		Version: "1.0.0",
		Routes: []extract.Route{
			{Method: http.MethodGet, Path: "/widgets/{widgetID}", Params: []extract.Param{widgetPathParam("widgetID")}, Responses: widgetOK()},
			{Method: http.MethodGet, Path: "/widgets/{widgetID}/parts/{partID}", Params: []extract.Param{widgetPathParam("widgetID"), widgetPathParam("partID")}, Responses: widgetOK()},
		},
	})
	merged := MergePreserving(nil, generated)
	require.Contains(t, merged.Paths.Map(), "/widgets/{widgetID}")
	require.Contains(t, merged.Paths.Map(), "/widgets/{widgetID}/parts/{partID}")
	require.Equal(t, []string{"widgetID"}, mergePathParamNames(t, merged.Paths.Value("/widgets/{widgetID}").Get))
}

func TestMergePreserving_EquivalentTemplatesKeepBasePathOrder(t *testing.T) {
	baseYAML := `
openapi: 3.0.3
info:
  title: order
  version: 1.0.0
paths:
  /zebra:
    get:
      operationId: getZebra
      responses:
        "200":
          description: ok
  "/widgets/{widget_id}":
    get:
      operationId: getWidget
      parameters:
        - name: widget_id
          in: path
          required: true
          schema:
            type: string
      responses:
        "200":
          description: ok
`
	base, err := FromReader(strings.NewReader(baseYAML))
	require.NoError(t, err)

	generated := FromSpec(&extract.Spec{
		Title:   "order",
		Version: "1.0.0",
		Routes: []extract.Route{
			{Method: http.MethodGet, Path: "/alpha", Responses: widgetOK()},
			{Method: http.MethodGet, Path: "/widgets/{widgetID}", Params: []extract.Param{widgetPathParam("widgetID")}, Responses: widgetOK()},
			{Method: http.MethodGet, Path: "/zebra", Responses: widgetOK()},
		},
	})

	merged := MergePreserving(base, generated)
	require.Equal(t, []string{"/zebra", "/widgets/{widget_id}", "/alpha"}, pathKeysInOrder(merged.Paths))
	require.Contains(t, merged.Paths.Map(), "/widgets/{widget_id}")
	require.NotContains(t, merged.Paths.Map(), "/widgets/{widgetID}")

	raw, err := MarshalYAML(merged)
	require.NoError(t, err)
	require.Equal(t, []string{"/zebra", "/widgets/{widget_id}", "/alpha"}, pathKeysFromDocumentBytes(raw))
}
