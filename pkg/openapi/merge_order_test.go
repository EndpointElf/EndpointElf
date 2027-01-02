package openapi

import (
	"net/http"
	"strings"
	"testing"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/getkin/kin-openapi/openapi3"
	"github.com/stretchr/testify/require"
)

func TestMergePreserving_PreservesBasePathOrderThenAppendsNew(t *testing.T) {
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
  "/items/{id}":
    get:
      operationId: getItemsId
      parameters:
        - name: id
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
	require.Equal(t, []string{"/zebra", "/items/{id}"}, pathKeysInOrder(base.Paths))

	generated := FromSpec(&extract.Spec{
		Title:   "order",
		Version: "1.0.0",
		Routes: []extract.Route{
			orderRoute(http.MethodGet, "/alpha"),
			orderRoute(http.MethodGet, "/items/{id}"),
			orderRoute(http.MethodGet, "/zebra"),
		},
	})
	require.Equal(t, []string{"/alpha", "/items/{id}", "/zebra"}, pathKeysInOrder(generated.Paths))

	baseOrigin := originPathKeys(base.Paths)
	merged := MergePreserving(base, generated)
	require.Equal(t, []string{"/zebra", "/items/{id}", "/alpha"}, pathKeysInOrder(merged.Paths))
	require.Equal(t, baseOrigin, originPathKeys(base.Paths))
	require.NotNil(t, base.Paths.Value("/items/{id}"))
	require.NotNil(t, generated.Paths.Value("/alpha"))

	raw, err := MarshalYAML(merged)
	require.NoError(t, err)
	require.Equal(t, []string{"/zebra", "/items/{id}", "/alpha"}, pathKeysFromDocumentBytes(raw))

	converted := convertDocument(merged, Version311)
	raw31, err := MarshalYAML(converted)
	require.NoError(t, err)
	require.Equal(t, []string{"/zebra", "/items/{id}", "/alpha"}, pathKeysFromDocumentBytes(raw31))
}

func TestMergePreserving_EquivalentTemplatesKeepBasePosition(t *testing.T) {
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
  "/items/{id}":
    get:
      operationId: getItemsId
      parameters:
        - name: id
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

	idParam := extract.Param{Name: "itemID", In: extract.InPath, Required: true, Schema: &extract.Schema{Type: "string"}}
	generated := FromSpec(&extract.Spec{
		Title:   "order",
		Version: "1.0.0",
		Routes: []extract.Route{
			orderRoute(http.MethodGet, "/alpha"),
			{Method: http.MethodGet, Path: "/items/{itemID}", Params: []extract.Param{idParam}, Responses: orderOK()},
			orderRoute(http.MethodGet, "/zebra"),
		},
	})

	merged := MergePreserving(base, generated)
	require.Contains(t, merged.Paths.Map(), "/items/{itemID}")
	require.NotContains(t, merged.Paths.Map(), "/items/{id}")
	require.Equal(t, []string{"/zebra", "/items/{itemID}", "/alpha"}, pathKeysInOrder(merged.Paths))

	raw, err := MarshalYAML(merged)
	require.NoError(t, err)
	require.Equal(t, []string{"/zebra", "/items/{itemID}", "/alpha"}, pathKeysFromDocumentBytes(raw))
	require.NotContains(t, string(raw), "/items/{id}")
}

func TestMergePreserving_RetargetsRefsAndPreservesPathOrder(t *testing.T) {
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
          links:
            item:
              operationRef: '#/paths/~1items~1{id}'
  "/items/{id}":
    get:
      operationId: getItemsId
      parameters:
        - name: id
          in: path
          required: true
          schema:
            type: string
      responses:
        "200":
          description: ok
          links:
            self:
              operationRef: '#/paths/~1items~1{id}'
components:
  links:
    GetItem:
      operationRef: '#/paths/~1items~1{id}'
  callbacks:
    OnItem:
      '{$request.body#/url}':
        $ref: '#/paths/~1items~1{id}'
`
	base, err := FromReader(strings.NewReader(baseYAML))
	require.NoError(t, err)
	require.NoError(t, base.Validate(t.Context()))

	idParam := extract.Param{Name: "itemID", In: extract.InPath, Required: true, Schema: &extract.Schema{Type: "string"}}
	generated := FromSpec(&extract.Spec{
		Title:   "order",
		Version: "1.0.0",
		Routes: []extract.Route{
			orderRoute(http.MethodGet, "/alpha"),
			{Method: http.MethodGet, Path: "/items/{itemID}", Params: []extract.Param{idParam}, Responses: orderOK()},
			orderRoute(http.MethodGet, "/zebra"),
		},
	})

	baseLink := base.Components.Links["GetItem"].Value.OperationRef
	baseCallback := base.Components.Callbacks["OnItem"].Value.Value("{$request.body#/url}").Ref
	require.Equal(t, "#/paths/~1items~1{id}", baseLink)
	require.Equal(t, "#/paths/~1items~1{id}", baseCallback)

	merged := MergePreserving(base, generated)
	require.Equal(t, "#/paths/~1items~1{id}", base.Components.Links["GetItem"].Value.OperationRef)
	require.Equal(t, "#/paths/~1items~1{id}", base.Components.Callbacks["OnItem"].Value.Value("{$request.body#/url}").Ref)
	require.Equal(t, "#/paths/~1items~1{itemID}", merged.Components.Links["GetItem"].Value.OperationRef)
	require.Equal(t, "#/paths/~1items~1{itemID}", merged.Components.Callbacks["OnItem"].Value.Value("{$request.body#/url}").Ref)
	require.Equal(t, "#/paths/~1items~1{itemID}", merged.Paths.Value("/zebra").Get.Responses.Value("200").Value.Links["item"].Value.OperationRef)
	require.Equal(t, "#/paths/~1items~1{itemID}", merged.Paths.Value("/items/{itemID}").Get.Responses.Value("200").Value.Links["self"].Value.OperationRef)
	require.Equal(t, []string{"/zebra", "/items/{itemID}", "/alpha"}, pathKeysInOrder(merged.Paths))

	raw, err := MarshalYAML(merged)
	require.NoError(t, err)
	require.Equal(t, []string{"/zebra", "/items/{itemID}", "/alpha"}, pathKeysFromDocumentBytes(raw))
	require.Contains(t, string(raw), "#/paths/~1items~1{itemID}")
	require.NotRegexp(t, `(?m)operationRef: ['"]#/paths/~1items~1\{id\}['"]`, string(raw))

	loaded, err := openapi3.NewLoader().LoadFromData(raw)
	require.NoError(t, err)
	require.NoError(t, loaded.Validate(t.Context()))
	require.Equal(t, "#/paths/~1items~1{itemID}", loaded.Components.Links["GetItem"].Value.OperationRef)
	require.Equal(t, "#/paths/~1items~1{itemID}", loaded.Components.Callbacks["OnItem"].Value.Value("{$request.body#/url}").Ref)
}

func TestMergePreserving_WithoutBaseKeepsGeneratedPathOrder(t *testing.T) {
	generated := FromSpec(&extract.Spec{
		Title:   "order",
		Version: "1.0.0",
		Routes: []extract.Route{
			orderRoute(http.MethodGet, "/zebra"),
			orderRoute(http.MethodGet, "/alpha"),
			orderRoute(http.MethodGet, "/items/{id}"),
		},
	})
	fromGen := MergePreserving(nil, generated)
	raw, err := MarshalYAML(fromGen)
	require.NoError(t, err)
	require.Equal(t, []string{"/alpha", "/items/{id}", "/zebra"}, pathKeysFromDocumentBytes(raw))

	direct, err := MarshalYAML(generated)
	require.NoError(t, err)
	require.Equal(t, pathKeysFromDocumentBytes(raw), pathKeysFromDocumentBytes(direct))
}

func orderOK() []extract.Response {
	return []extract.Response{{Status: http.StatusOK, Description: "OK"}}
}

func orderRoute(method, path string) extract.Route {
	var params []extract.Param
	if strings.Contains(path, "{id}") {
		params = []extract.Param{{
			Name:     "id",
			In:       extract.InPath,
			Required: true,
			Schema:   &extract.Schema{Type: "string"},
		}}
	}
	return extract.Route{Method: method, Path: path, Params: params, Responses: orderOK()}
}
