package openapi

import (
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/stretchr/testify/require"
)

func TestMergePreserving_PathLevelParamInheritedWhenGeneratedEmitsOnOperation(t *testing.T) {
	base := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /x/{id}:
    parameters:
      - name: id
        in: path
        required: true
        description: shared id
        example: abc
        schema:
          type: string
          maxLength: 9
          example: abc
    get:
      operationId: getX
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
  /x/{id}:
    get:
      operationId: getX
      parameters:
        - name: id
          in: path
          required: true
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
	item := merged.Paths.Value("/x/{id}")
	pathID := item.Parameters.GetByInAndName(openapi3.ParameterInPath, "id")
	require.NotNil(t, pathID)
	require.Equal(t, "shared id", pathID.Description)
	require.EqualValues(t, "abc", pathID.Example)
	require.NotNil(t, pathID.Schema.Value.MaxLength)
	require.Equal(t, uint64(9), *pathID.Schema.Value.MaxLength)
	require.Nil(t, item.Get.Parameters.GetByInAndName(openapi3.ParameterInPath, "id"),
		"generated operation parameter must not shadow the inherited path-level parameter")
	requireRoundTripValidate(t, merged)
}

func TestMergePreserving_PathLevelParamInheritedOnNewGeneratedMethod(t *testing.T) {
	base := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /x/{id}:
    parameters:
      - name: id
        in: path
        required: true
        description: shared id
        example: abc
        schema:
          type: string
          maxLength: 9
    get:
      operationId: getX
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
  /x/{id}:
    get:
      operationId: getX
      parameters:
        - name: id
          in: path
          required: true
          schema:
            type: string
      responses:
        '200':
          description: OK
    post:
      operationId: createX
      parameters:
        - name: id
          in: path
          required: true
          schema:
            type: string
      responses:
        '200':
          description: OK
`)
	merged := MergePreserving(base, generated)
	item := merged.Paths.Value("/x/{id}")
	pathID := item.Parameters.GetByInAndName(openapi3.ParameterInPath, "id")
	require.NotNil(t, pathID)
	require.Equal(t, "shared id", pathID.Description)
	require.NotNil(t, pathID.Schema.Value.MaxLength)
	require.Equal(t, uint64(9), *pathID.Schema.Value.MaxLength)
	require.Nil(t, item.Get.Parameters.GetByInAndName(openapi3.ParameterInPath, "id"))
	require.NotNil(t, item.Post)
	require.Nil(t, item.Post.Parameters.GetByInAndName(openapi3.ParameterInPath, "id"),
		"new generated method must inherit the path-level parameter")
	requireRoundTripValidate(t, merged)
}

func TestMergePreserving_BaseOperationParamOverrideNotReplacedByPathLevel(t *testing.T) {
	base := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /x/{id}:
    parameters:
      - name: id
        in: path
        required: true
        description: shared id
        schema:
          type: string
          maxLength: 9
    get:
      operationId: getX
      parameters:
        - name: id
          in: path
          required: true
          schema:
            type: string
            maxLength: 5
      responses:
        '200':
          description: ok
    delete:
      operationId: deleteX
      parameters:
        - name: id
          in: path
          required: true
          schema:
            type: string
            maxLength: 5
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
  /x/{id}:
    get:
      operationId: getX
      parameters:
        - name: id
          in: path
          required: true
          schema:
            type: string
      responses:
        '200':
          description: OK
    post:
      operationId: createX
      parameters:
        - name: id
          in: path
          required: true
          schema:
            type: string
      responses:
        '200':
          description: OK
`)
	merged := MergePreserving(base, generated)
	item := merged.Paths.Value("/x/{id}")
	require.Equal(t, uint64(9), *item.Parameters.GetByInAndName(openapi3.ParameterInPath, "id").Schema.Value.MaxLength)
	require.Equal(t, uint64(5), *item.Get.Parameters.GetByInAndName(openapi3.ParameterInPath, "id").Schema.Value.MaxLength)
	require.Equal(t, uint64(5), *item.Delete.Parameters.GetByInAndName(openapi3.ParameterInPath, "id").Schema.Value.MaxLength)
	require.Nil(t, item.Post.Parameters.GetByInAndName(openapi3.ParameterInPath, "id"))
	requireRoundTripValidate(t, merged)
}

func TestMergePreserving_PathLevelParamRefNotOverriddenByGeneratedOperationParam(t *testing.T) {
	base := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /x/{id}:
    parameters:
      - $ref: '#/components/parameters/ItemID'
    get:
      operationId: getX
      responses:
        '200':
          description: ok
components:
  parameters:
    ItemID:
      name: id
      in: path
      required: true
      description: shared id
      example: abc
      schema:
        type: string
        maxLength: 9
`)
	generated := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /x/{id}:
    get:
      operationId: getX
      parameters:
        - name: id
          in: path
          required: true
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
	item := merged.Paths.Value("/x/{id}")
	require.Equal(t, "#/components/parameters/ItemID", item.Parameters[0].Ref)
	require.Nil(t, item.Get.Parameters.GetByInAndName(openapi3.ParameterInPath, "id"))
	requireRoundTripValidate(t, merged)
}

func TestMergePreserving_DeepObjectStyleNotCombinedWithGeneratedExplodeFalse(t *testing.T) {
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
        - name: filter
          in: query
          style: deepObject
          schema:
            type: object
            properties:
              q:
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
        - name: filter
          in: query
          style: form
          explode: false
          schema:
            type: object
            additionalProperties:
              type: string
      responses:
        '200':
          description: OK
`)
	merged := MergePreserving(base, generated)
	got := merged.Paths.Value("/items").Get.Parameters.GetByInAndName(openapi3.ParameterInQuery, "filter")
	require.NotNil(t, got)
	require.Equal(t, openapi3.SerializationDeepObject, got.Style)
	require.Nil(t, got.Explode)
	requireRoundTripValidate(t, merged)
}

func TestMergePreserving_GeneratedConstraintsDoNotInvalidateBaseValues(t *testing.T) {
	t.Run("schema example", func(t *testing.T) {
		merged := mergeQueryStringParam(t,
			"type: string\n            example: a",
			"type: string\n            minLength: 3",
		)
		got := queryParamSchema(t, merged, "code")
		require.EqualValues(t, "a", got.Example)
		require.Equal(t, uint64(0), got.MinLength)
		requireRoundTripValidate(t, merged)
	})
	t.Run("schema default", func(t *testing.T) {
		merged := mergeQueryStringParam(t,
			"type: string\n            default: a",
			"type: string\n            minLength: 3",
		)
		got := queryParamSchema(t, merged, "code")
		require.EqualValues(t, "a", got.Default)
		require.Equal(t, uint64(0), got.MinLength)
		requireRoundTripValidate(t, merged)
	})
	t.Run("parameter example", func(t *testing.T) {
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
        - name: code
          in: query
          example: a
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
        - name: code
          in: query
          schema:
            type: string
            minLength: 3
      responses:
        '200':
          description: OK
`)
		merged := MergePreserving(base, generated)
		p := merged.Paths.Value("/items").Get.Parameters.GetByInAndName(openapi3.ParameterInQuery, "code")
		require.EqualValues(t, "a", p.Example)
		require.Equal(t, uint64(0), p.Schema.Value.MinLength)
		requireRoundTripValidate(t, merged)
	})
	t.Run("enum versus pattern", func(t *testing.T) {
		merged := mergeQueryStringParam(t,
			"type: string\n            enum: [a]",
			"type: string\n            pattern: '^b'",
		)
		got := queryParamSchema(t, merged, "code")
		require.Equal(t, []any{"a"}, got.Enum)
		require.Empty(t, got.Pattern)
		requireRoundTripValidate(t, merged)
	})
	t.Run("skip generated enum that fits none of retained constraints", func(t *testing.T) {
		merged := mergeQueryStringParam(t,
			"type: string\n            minLength: 3",
			"type: string\n            enum: [a]",
		)
		got := queryParamSchema(t, merged, "code")
		require.Equal(t, uint64(3), got.MinLength)
		require.Nil(t, got.Enum)
		requireRoundTripValidate(t, merged)
	})
	t.Run("keep generated enum values that fit retained constraints", func(t *testing.T) {
		merged := mergeQueryStringParam(t,
			"type: string\n            minLength: 3",
			"type: string\n            enum: [a, abcd]",
		)
		got := queryParamSchema(t, merged, "code")
		require.Equal(t, uint64(3), got.MinLength)
		require.Equal(t, []any{"abcd"}, got.Enum)
		requireRoundTripValidate(t, merged)
	})
	t.Run("compatible minLength still applied", func(t *testing.T) {
		merged := mergeQueryStringParam(t,
			"type: string\n            example: abcd",
			"type: string\n            minLength: 3",
		)
		got := queryParamSchema(t, merged, "code")
		require.EqualValues(t, "abcd", got.Example)
		require.Equal(t, uint64(3), got.MinLength)
		requireRoundTripValidate(t, merged)
	})
}

func mergeQueryStringParam(t *testing.T, baseSchema, genSchema string) *openapi3.T {
	t.Helper()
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
        - name: code
          in: query
          schema:
            `+baseSchema+`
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
        - name: code
          in: query
          schema:
            `+genSchema+`
      responses:
        '200':
          description: OK
`)
	return MergePreserving(base, generated)
}

func queryParamSchema(t *testing.T, doc *openapi3.T, name string) *openapi3.Schema {
	t.Helper()
	p := doc.Paths.Value("/items").Get.Parameters.GetByInAndName(openapi3.ParameterInQuery, name)
	require.NotNil(t, p)
	require.NotNil(t, p.Schema)
	require.NotNil(t, p.Schema.Value)
	return p.Schema.Value
}
