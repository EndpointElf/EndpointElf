package openapi

import (
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/stretchr/testify/require"
)

func TestParameterIdentity_HeaderNamesAreCaseInsensitive(t *testing.T) {
	headerA := &openapi3.ParameterRef{Value: &openapi3.Parameter{Name: "X-Request-ID", In: openapi3.ParameterInHeader}}
	headerB := &openapi3.ParameterRef{Value: &openapi3.Parameter{Name: "X-Request-Id", In: openapi3.ParameterInHeader}}
	ka, oka := parameterIdentity(headerA)
	kb, okb := parameterIdentity(headerB)
	require.True(t, oka)
	require.True(t, okb)
	require.Equal(t, ka, kb)

	queryA := &openapi3.ParameterRef{Value: &openapi3.Parameter{Name: "q", In: openapi3.ParameterInQuery}}
	queryB := &openapi3.ParameterRef{Value: &openapi3.Parameter{Name: "Q", In: openapi3.ParameterInQuery}}
	kqa, _ := parameterIdentity(queryA)
	kqb, _ := parameterIdentity(queryB)
	require.NotEqual(t, kqa, kqb)

	pathA := &openapi3.ParameterRef{Value: &openapi3.Parameter{Name: "id", In: openapi3.ParameterInPath}}
	pathB := &openapi3.ParameterRef{Value: &openapi3.Parameter{Name: "ID", In: openapi3.ParameterInPath}}
	kpa, _ := parameterIdentity(pathA)
	kpb, _ := parameterIdentity(pathB)
	require.NotEqual(t, kpa, kpb)

	cookieA := &openapi3.ParameterRef{Value: &openapi3.Parameter{Name: "session", In: openapi3.ParameterInCookie}}
	cookieB := &openapi3.ParameterRef{Value: &openapi3.Parameter{Name: "Session", In: openapi3.ParameterInCookie}}
	kca, _ := parameterIdentity(cookieA)
	kcb, _ := parameterIdentity(cookieB)
	require.NotEqual(t, kca, kcb)
}

func TestParameterDefsEquivalent_HeaderNamesAreCaseInsensitive(t *testing.T) {
	a := &openapi3.Parameter{
		Name:   "X-Request-ID",
		In:     openapi3.ParameterInHeader,
		Schema: &openapi3.SchemaRef{Value: openapi3.NewStringSchema()},
	}
	b := &openapi3.Parameter{
		Name:   "X-Request-Id",
		In:     openapi3.ParameterInHeader,
		Schema: &openapi3.SchemaRef{Value: openapi3.NewStringSchema()},
	}
	require.True(t, parameterDefsEquivalent(a, b))
	require.False(t, parameterDefsEquivalent(a, &openapi3.Parameter{
		Name:   "q",
		In:     openapi3.ParameterInQuery,
		Schema: &openapi3.SchemaRef{Value: openapi3.NewStringSchema()},
	}))
	require.False(t, parameterDefsEquivalent(
		&openapi3.Parameter{Name: "q", In: openapi3.ParameterInQuery, Schema: &openapi3.SchemaRef{Value: openapi3.NewStringSchema()}},
		&openapi3.Parameter{Name: "Q", In: openapi3.ParameterInQuery, Schema: &openapi3.SchemaRef{Value: openapi3.NewStringSchema()}},
	))
}

func TestMergePreserving_HeaderParamCaseInsensitiveMatch(t *testing.T) {
	base := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /items:
    get:
      operationId: listItems
      parameters:
        - name: X-Request-ID
          in: header
          description: Correlation identifier
          example: req_123
          schema:
            type: string
            minLength: 1
            example: req_123
      responses:
        '200':
          description: ok
`)
	generated := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /items:
    get:
      operationId: listItems
      parameters:
        - name: X-Request-Id
          in: header
          schema:
            type: string
            pattern: '^[A-Za-z0-9_-]+$'
      responses:
        '200':
          description: OK
`)
	assertInputsUnchanged(t, base, generated, func() *openapi3.T {
		return MergePreserving(base, generated)
	})
	merged := MergePreserving(base, generated)
	params := merged.Paths.Value("/items").Get.Parameters
	require.Len(t, params, 1)
	got := params[0].Value
	require.Equal(t, "X-Request-ID", got.Name)
	require.Equal(t, openapi3.ParameterInHeader, got.In)
	require.Equal(t, "Correlation identifier", got.Description)
	require.EqualValues(t, "req_123", got.Example)
	require.Equal(t, uint64(1), got.Schema.Value.MinLength)
	require.EqualValues(t, "req_123", got.Schema.Value.Example)
	require.Equal(t, "^[A-Za-z0-9_-]+$", got.Schema.Value.Pattern)

	require.Equal(t, "X-Request-ID", base.Paths.Value("/items").Get.Parameters[0].Value.Name)
	require.Equal(t, "X-Request-Id", generated.Paths.Value("/items").Get.Parameters[0].Value.Name)

	again := MergePreserving(merged, generated)
	raw1, err := MarshalYAML(merged)
	require.NoError(t, err)
	raw2, err := MarshalYAML(again)
	require.NoError(t, err)
	require.Equal(t, string(raw1), string(raw2))
	requireRoundTripValidate(t, merged)
}

func TestMergePreserving_HeaderParamCaseInsensitivePathLevel(t *testing.T) {
	base := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /items:
    parameters:
      - name: X-Request-ID
        in: header
        description: Correlation identifier
        example: req_123
        schema:
          type: string
          minLength: 1
    get:
      operationId: listItems
      responses:
        '200':
          description: ok
`)
	generated := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /items:
    get:
      operationId: listItems
      parameters:
        - name: X-Request-Id
          in: header
          schema:
            type: string
      responses:
        '200':
          description: OK
`)
	merged := MergePreserving(base, generated)
	item := merged.Paths.Value("/items")
	pathHdr := item.Parameters.GetByInAndName(openapi3.ParameterInHeader, "X-Request-ID")
	require.NotNil(t, pathHdr)
	require.Equal(t, "X-Request-ID", pathHdr.Name)
	require.Equal(t, "Correlation identifier", pathHdr.Description)
	require.EqualValues(t, "req_123", pathHdr.Example)
	require.Equal(t, uint64(1), pathHdr.Schema.Value.MinLength)
	require.Nil(t, item.Get.Parameters.GetByInAndName(openapi3.ParameterInHeader, "X-Request-Id"),
		"generated operation header must not shadow the inherited path-level header")
	require.Nil(t, item.Get.Parameters.GetByInAndName(openapi3.ParameterInHeader, "X-Request-ID"))
	requireRoundTripValidate(t, merged)
}

func TestMergePreserving_QueryPathCookieNamesStayCaseSensitive(t *testing.T) {
	base := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /search/{id}:
    get:
      operationId: search
      parameters:
        - name: id
          in: path
          required: true
          schema:
            type: string
        - name: q
          in: query
          description: base query
          schema:
            type: string
        - name: session
          in: cookie
          description: base cookie
          schema:
            type: string
      responses:
        '200':
          description: ok
`)
	generated := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /search/{id}:
    get:
      operationId: search
      parameters:
        - name: id
          in: path
          required: true
          schema:
            type: string
        - name: Q
          in: query
          schema:
            type: string
        - name: Session
          in: cookie
          schema:
            type: string
      responses:
        '200':
          description: OK
`)
	merged := MergePreserving(base, generated)
	params := merged.Paths.Value("/search/{id}").Get.Parameters
	require.True(t, mergeHasParam(t, merged.Paths.Value("/search/{id}").Get, openapi3.ParameterInQuery, "q"))
	require.True(t, mergeHasParam(t, merged.Paths.Value("/search/{id}").Get, openapi3.ParameterInQuery, "Q"))
	require.True(t, mergeHasParam(t, merged.Paths.Value("/search/{id}").Get, openapi3.ParameterInCookie, "session"))
	require.True(t, mergeHasParam(t, merged.Paths.Value("/search/{id}").Get, openapi3.ParameterInCookie, "Session"))
	require.Equal(t, "base query", params.GetByInAndName(openapi3.ParameterInQuery, "q").Description)
	require.Equal(t, "base cookie", params.GetByInAndName(openapi3.ParameterInCookie, "session").Description)
	requireRoundTripValidate(t, merged)
}

func TestMergePreserving_HeaderParamCaseInsensitiveKeepsBaseRef(t *testing.T) {
	base := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /items:
    get:
      operationId: listItems
      parameters:
        - $ref: '#/components/parameters/RequestID'
      responses:
        '200':
          description: ok
components:
  parameters:
    RequestID:
      name: X-Request-ID
      in: header
      description: Correlation identifier
      example: req_123
      schema:
        type: string
        example: req_123
`)
	generated := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /items:
    get:
      operationId: listItems
      parameters:
        - name: X-Request-Id
          in: header
          schema:
            type: string
      responses:
        '200':
          description: OK
`)
	merged := MergePreserving(base, generated)
	refs := merged.Paths.Value("/items").Get.Parameters
	require.Len(t, refs, 1)
	require.Equal(t, "#/components/parameters/RequestID", refs[0].Ref)
	require.Contains(t, merged.Components.Parameters, "RequestID")
	got := merged.Components.Parameters["RequestID"].Value
	require.Equal(t, "X-Request-ID", got.Name)
	require.Equal(t, "Correlation identifier", got.Description)
	require.EqualValues(t, "req_123", got.Example)
	requireRoundTripValidate(t, merged)
}

func TestMergePreserving_HeaderParamCaseInsensitivePathLevelRef(t *testing.T) {
	base := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /items:
    parameters:
      - $ref: '#/components/parameters/RequestID'
    get:
      operationId: listItems
      responses:
        '200':
          description: ok
components:
  parameters:
    RequestID:
      name: X-Request-ID
      in: header
      description: Correlation identifier
      schema:
        type: string
`)
	generated := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /items:
    get:
      operationId: listItems
      parameters:
        - name: X-Request-Id
          in: header
          schema:
            type: string
      responses:
        '200':
          description: OK
`)
	merged := MergePreserving(base, generated)
	item := merged.Paths.Value("/items")
	require.Equal(t, "#/components/parameters/RequestID", item.Parameters[0].Ref)
	require.Empty(t, item.Get.Parameters)
	require.Equal(t, "X-Request-ID", merged.Components.Parameters["RequestID"].Value.Name)
	requireRoundTripValidate(t, merged)
}

func TestMergePreserving_HeaderParamCaseDifferingComponentInlined(t *testing.T) {
	base := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /items:
    get:
      operationId: listItems
      parameters:
        - $ref: '#/components/parameters/RequestID'
      responses:
        '200':
          description: ok
components:
  parameters:
    RequestID:
      name: X-Request-ID
      in: header
      required: true
      description: Correlation identifier
      schema:
        type: string
        minLength: 8
`)
	generated := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /items:
    get:
      operationId: listItems
      parameters:
        - $ref: '#/components/parameters/RequestID'
      responses:
        '200':
          description: OK
  /other:
    get:
      operationId: other
      parameters:
        - $ref: '#/components/parameters/RequestID'
      responses:
        '200':
          description: OK
components:
  parameters:
    RequestID:
      name: X-Request-Id
      in: header
      schema:
        type: string
`)
	assertInputsUnchanged(t, base, generated, func() *openapi3.T {
		return MergePreserving(base, generated)
	})
	merged := MergePreserving(base, generated)
	items := merged.Paths.Value("/items").Get.Parameters
	require.Len(t, items, 1)
	require.Empty(t, items[0].Ref)
	require.Equal(t, "X-Request-ID", items[0].Value.Name)
	require.Equal(t, openapi3.ParameterInHeader, items[0].Value.In)
	require.True(t, items[0].Value.Required)
	require.Equal(t, "Correlation identifier", items[0].Value.Description)
	require.Equal(t, uint64(8), items[0].Value.Schema.Value.MinLength)

	other := merged.Paths.Value("/other").Get.Parameters
	require.Len(t, other, 1)
	require.Equal(t, "#/components/parameters/RequestID", other[0].Ref)
	require.Equal(t, "X-Request-Id", other[0].Value.Name)

	comp := merged.Components.Parameters["RequestID"]
	require.NotNil(t, comp)
	require.Equal(t, "X-Request-Id", comp.Value.Name)
	require.Empty(t, comp.Value.Description)
	require.False(t, comp.Value.Required)
	require.Equal(t, uint64(0), comp.Value.Schema.Value.MinLength)
	requireRoundTripValidate(t, merged)
}

func TestMergePreserving_HeaderCaseKeepsOperationDescriptionOverride(t *testing.T) {
	base := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /items:
    parameters:
      - name: X-Request-ID
        in: header
        description: Shared description
        schema:
          type: string
    get:
      operationId: listItems
      parameters:
        - name: X-Request-Id
          in: header
          description: Operation-specific description
          schema:
            type: string
      responses:
        '200':
          description: ok
`)
	generated := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /items:
    get:
      operationId: listItems
      parameters:
        - name: X-Request-Id
          in: header
          schema:
            type: string
      responses:
        '200':
          description: OK
`)
	assertInputsUnchanged(t, base, generated, func() *openapi3.T {
		return MergePreserving(base, generated)
	})
	merged := MergePreserving(base, generated)
	item := merged.Paths.Value("/items")
	pathHdr := item.Parameters.GetByInAndName(openapi3.ParameterInHeader, "X-Request-ID")
	require.NotNil(t, pathHdr)
	require.Equal(t, "X-Request-ID", pathHdr.Name)
	require.Equal(t, "Shared description", pathHdr.Description)

	opHdr := item.Get.Parameters.GetByInAndName(openapi3.ParameterInHeader, "X-Request-Id")
	require.NotNil(t, opHdr)
	require.Equal(t, "X-Request-Id", opHdr.Name)
	require.Equal(t, "Operation-specific description", opHdr.Description)
	requireRoundTripValidate(t, merged)
}

func TestMergePreserving_HeaderParamCaseInsensitiveRemapsArrayRefs(t *testing.T) {
	base := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /items:
    get:
      operationId: listItems
      parameters:
        - name: q
          in: query
          schema:
            type: string
        - name: X-Request-ID
          in: header
          description: Correlation identifier
          schema:
            type: string
      responses:
        '200':
          description: ok
  /other:
    get:
      operationId: other
      parameters:
        - $ref: '#/paths/~1items/get/parameters/1'
      responses:
        '200':
          description: ok
`)
	generated := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /items:
    get:
      operationId: listItems
      parameters:
        - name: X-Request-Id
          in: header
          schema:
            type: string
        - name: q
          in: query
          schema:
            type: string
      responses:
        '200':
          description: OK
`)
	merged := MergePreserving(base, generated)
	items := merged.Paths.Value("/items").Get.Parameters
	require.Len(t, items, 2)
	require.Equal(t, "X-Request-ID", items[0].Value.Name)
	require.Equal(t, openapi3.ParameterInHeader, items[0].Value.In)
	require.Equal(t, "q", items[1].Value.Name)

	other := merged.Paths.Value("/other").Get.Parameters
	require.Len(t, other, 1)
	require.Equal(t, "#/paths/~1items/get/parameters/0", other[0].Ref)

	loaded := reloadMerged(t, merged)
	require.Equal(t, "X-Request-ID", loaded.Paths.Value("/other").Get.Parameters[0].Value.Name)
	require.Equal(t, openapi3.ParameterInHeader, loaded.Paths.Value("/other").Get.Parameters[0].Value.In)
	require.Equal(t, "Correlation identifier", loaded.Paths.Value("/other").Get.Parameters[0].Value.Description)
}

func TestMergePreserving_NoBaseKeepsGeneratedHeaderSpelling(t *testing.T) {
	generated := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /items:
    get:
      operationId: listItems
      parameters:
        - name: X-Request-Id
          in: header
          schema:
            type: string
      responses:
        '200':
          description: OK
`)
	merged := MergePreserving(nil, generated)
	got := merged.Paths.Value("/items").Get.Parameters
	require.Len(t, got, 1)
	require.Equal(t, "X-Request-Id", got[0].Value.Name)
	requireRoundTripValidate(t, merged)
}
