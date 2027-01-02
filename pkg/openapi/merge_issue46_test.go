package openapi

import (
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/stretchr/testify/require"
)

func TestMergePreserving_MatchingParameterKeepsBaseDocsAndConstraints(t *testing.T) {
	base := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /items/{id}:
    get:
      operationId: getItem
      parameters:
        - name: id
          in: path
          description: Item ID
          required: true
          example: item_123
          schema:
            type: string
            example: item_123
            minLength: 3
      responses:
        '200':
          description: the item
`)
	generated := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /items/{id}:
    get:
      operationId: getItem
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
	baseParam := base.Paths.Value("/items/{id}").Get.Parameters.GetByInAndName(openapi3.ParameterInPath, "id")
	baseDesc := baseParam.Description
	baseExample := baseParam.Example
	baseSchemaExample := baseParam.Schema.Value.Example
	baseMinLen := baseParam.Schema.Value.MinLength

	merged := MergePreserving(base, generated)
	got := merged.Paths.Value("/items/{id}").Get.Parameters.GetByInAndName(openapi3.ParameterInPath, "id")
	require.NotNil(t, got)
	require.Equal(t, "Item ID", got.Description)
	require.EqualValues(t, "item_123", got.Example)
	require.EqualValues(t, "item_123", got.Schema.Value.Example)
	require.Equal(t, uint64(3), got.Schema.Value.MinLength)
	require.Nil(t, got.Examples)
	require.Empty(t, got.Content)

	require.Equal(t, baseDesc, baseParam.Description)
	require.Equal(t, baseExample, baseParam.Example)
	require.Equal(t, baseSchemaExample, baseParam.Schema.Value.Example)
	require.Equal(t, baseMinLen, baseParam.Schema.Value.MinLength)
	require.Empty(t, generated.Paths.Value("/items/{id}").Get.Parameters.GetByInAndName(openapi3.ParameterInPath, "id").Description)

	again := MergePreserving(merged, generated)
	raw1, err := MarshalYAML(merged)
	require.NoError(t, err)
	raw2, err := MarshalYAML(again)
	require.NoError(t, err)
	require.Equal(t, string(raw1), string(raw2))
	requireRoundTripValidate(t, merged)
}

func TestMergePreserving_PathLevelMatchingParameterKeepsBaseDocs(t *testing.T) {
	base := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /items/{id}:
    parameters:
      - name: id
        in: path
        description: Item ID
        required: true
        example: item_123
        schema:
          type: string
          example: item_123
    get:
      operationId: getItem
      responses:
        '200':
          description: the item
`)
	generated := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /items/{id}:
    parameters:
      - name: id
        in: path
        required: true
        schema:
          type: string
    get:
      operationId: getItem
      responses:
        '200':
          description: OK
`)
	merged := MergePreserving(base, generated)
	got := merged.Paths.Value("/items/{id}").Parameters.GetByInAndName(openapi3.ParameterInPath, "id")
	require.NotNil(t, got)
	require.Equal(t, "Item ID", got.Description)
	require.EqualValues(t, "item_123", got.Example)
	require.EqualValues(t, "item_123", got.Schema.Value.Example)
	requireRoundTripValidate(t, merged)
}

func TestMergePreserving_FillsEmptyParameterFieldsFromGenerated(t *testing.T) {
	base := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /items/{id}:
    get:
      operationId: getItem
      parameters:
        - name: id
          in: path
          description: Item ID
          required: true
          schema:
            type: string
        - name: q
          in: query
          schema:
            type: string
      responses:
        '200':
          description: the item
`)
	generated := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /items/{id}:
    get:
      operationId: getItem
      parameters:
        - name: id
          in: path
          required: true
          schema:
            type: string
            pattern: '^[a-z0-9_]+$'
            minLength: 1
        - name: expand
          in: query
          schema:
            type: boolean
      responses:
        '200':
          description: OK
`)
	merged := MergePreserving(base, generated)
	id := merged.Paths.Value("/items/{id}").Get.Parameters.GetByInAndName(openapi3.ParameterInPath, "id")
	require.Equal(t, "Item ID", id.Description)
	require.Equal(t, "^[a-z0-9_]+$", id.Schema.Value.Pattern)
	require.Equal(t, uint64(1), id.Schema.Value.MinLength)

	q := merged.Paths.Value("/items/{id}").Get.Parameters.GetByInAndName(openapi3.ParameterInQuery, "q")
	require.NotNil(t, q)
	require.True(t, q.Schema.Value.Type.Is(openapi3.TypeString))

	expand := merged.Paths.Value("/items/{id}").Get.Parameters.GetByInAndName(openapi3.ParameterInQuery, "expand")
	require.NotNil(t, expand)
	require.True(t, expand.Schema.Value.Type.Is(openapi3.TypeBoolean))
	requireRoundTripValidate(t, merged)
}

func TestMergePreserving_MatchingParameterKeepsBaseRef(t *testing.T) {
	base := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /items/{id}:
    get:
      operationId: getItem
      parameters:
        - $ref: '#/components/parameters/ItemID'
      responses:
        '200':
          description: the item
components:
  parameters:
    ItemID:
      name: id
      in: path
      description: Item ID
      required: true
      example: item_123
      schema:
        type: string
        example: item_123
`)
	generated := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /items/{id}:
    get:
      operationId: getItem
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
	refs := merged.Paths.Value("/items/{id}").Get.Parameters
	require.Len(t, refs, 1)
	require.Equal(t, "#/components/parameters/ItemID", refs[0].Ref)
	require.Contains(t, merged.Components.Parameters, "ItemID")
	require.Equal(t, "Item ID", merged.Components.Parameters["ItemID"].Value.Description)
	requireRoundTripValidate(t, merged)
}

func TestMergePreserving_ParameterMergeDoesNotCombineExampleAndExamples(t *testing.T) {
	base := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /search:
    get:
      operationId: search
      parameters:
        - name: q
          in: query
          example: widgets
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
  /search:
    get:
      operationId: search
      parameters:
        - name: q
          in: query
          schema:
            type: string
          examples:
            empty:
              value: ""
            full:
              value: widgets
      responses:
        '200':
          description: OK
`)
	merged := MergePreserving(base, generated)
	q := merged.Paths.Value("/search").Get.Parameters.GetByInAndName(openapi3.ParameterInQuery, "q")
	require.EqualValues(t, "widgets", q.Example)
	require.Empty(t, q.Examples)
	requireRoundTripValidate(t, merged)
}

func TestMergePreserving_ParameterMergeDoesNotCombineSchemaAndContent(t *testing.T) {
	base := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /search:
    get:
      operationId: search
      parameters:
        - name: filter
          in: query
          schema:
            type: string
            minLength: 1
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
  /search:
    get:
      operationId: search
      parameters:
        - name: filter
          in: query
          content:
            application/json:
              schema:
                type: object
      responses:
        '200':
          description: OK
`)
	merged := MergePreserving(base, generated)
	filter := merged.Paths.Value("/search").Get.Parameters.GetByInAndName(openapi3.ParameterInQuery, "filter")
	require.NotNil(t, filter.Schema)
	require.True(t, filter.Schema.Value.Type.Is(openapi3.TypeString))
	require.Equal(t, uint64(1), filter.Schema.Value.MinLength)
	require.Empty(t, filter.Content)
	requireRoundTripValidate(t, merged)
}

func TestMergePreserving_SkipsGeneratedContentTypeOnExistingResponse(t *testing.T) {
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
          description: listed
          headers:
            X-Total-Count:
              schema:
                type: integer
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
  /items:
    get:
      operationId: listItems
      responses:
        '200':
          description: OK
          headers:
            Content-Type:
              description: application/json
              schema:
                type: string
            X-Request-Id:
              schema:
                type: string
          content:
            application/json:
              schema:
                type: object
        '400':
          description: Bad Request
          headers:
            Content-Type:
              description: application/json
              schema:
                type: string
`)
	gen200 := generated.Paths.Value("/items").Get.Responses.Value("200").Value
	require.Contains(t, gen200.Headers, "Content-Type")

	merged := MergePreserving(base, generated)
	got200 := merged.Paths.Value("/items").Get.Responses.Value("200").Value
	require.NotContains(t, got200.Headers, "Content-Type")
	require.Contains(t, got200.Headers, "X-Total-Count")
	require.Contains(t, got200.Headers, "X-Request-Id")
	require.NotContains(t, gen200.Headers, "X-Total-Count")

	got400 := merged.Paths.Value("/items").Get.Responses.Value("400").Value
	require.Contains(t, got400.Headers, "Content-Type", "new generated status keeps Content-Type")
	requireRoundTripValidate(t, merged)
}

func TestMergePreserving_KeepsBaseContentTypeResponseHeader(t *testing.T) {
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
          description: listed
          headers:
            Content-Type:
              description: always json
              schema:
                type: string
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
  /items:
    get:
      operationId: listItems
      responses:
        '200':
          description: OK
          headers:
            Content-Type:
              description: application/json
              schema:
                type: string
          content:
            application/json:
              schema:
                type: object
`)
	merged := MergePreserving(base, generated)
	h := merged.Paths.Value("/items").Get.Responses.Value("200").Value.Headers["Content-Type"]
	require.NotNil(t, h)
	require.Equal(t, "always json", h.Value.Description)
	requireRoundTripValidate(t, merged)
}

func TestMergePreserving_GeneratedWithoutBaseKeepsContentTypeHeader(t *testing.T) {
	generated := loadOpenAPI(t, `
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
          description: OK
          headers:
            Content-Type:
              description: application/json
              schema:
                type: string
          content:
            application/json:
              schema:
                type: object
`)
	merged := MergePreserving(nil, generated)
	require.Contains(t, merged.Paths.Value("/items").Get.Responses.Value("200").Value.Headers, "Content-Type")
	requireRoundTripValidate(t, merged)
}

func TestMergePreserving_MatchingParameterDoesNotMutateInputs(t *testing.T) {
	base := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /items/{id}:
    get:
      operationId: getItem
      parameters:
        - name: id
          in: path
          description: Item ID
          required: true
          example: item_123
          schema:
            type: string
            example: item_123
      responses:
        '200':
          description: the item
          headers:
            X-Total-Count:
              schema:
                type: integer
`)
	generated := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /items/{id}:
    get:
      operationId: getItem
      parameters:
        - name: id
          in: path
          required: true
          schema:
            type: string
            pattern: '^[a-z]+$'
      responses:
        '200':
          description: OK
          headers:
            Content-Type:
              schema:
                type: string
`)
	baseParam := base.Paths.Value("/items/{id}").Get.Parameters[0]
	baseSchema := baseParam.Value.Schema.Value
	genParam := generated.Paths.Value("/items/{id}").Get.Parameters[0]
	genHeaders := generated.Paths.Value("/items/{id}").Get.Responses.Value("200").Value.Headers

	_ = MergePreserving(base, generated)

	require.Equal(t, "Item ID", baseParam.Value.Description)
	require.EqualValues(t, "item_123", baseParam.Value.Example)
	require.Empty(t, baseSchema.Pattern)
	require.Empty(t, genParam.Value.Description)
	require.Nil(t, genParam.Value.Example)
	require.Equal(t, "^[a-z]+$", genParam.Value.Schema.Value.Pattern)
	require.Contains(t, genHeaders, "Content-Type")
	_, hasBaseHeader := genHeaders["X-Total-Count"]
	require.False(t, hasBaseHeader)
}

func TestMergePreserving_IncompatibleParameterComponentRefInlined(t *testing.T) {
	base := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /x/{id}:
    get:
      operationId: getX
      parameters:
        - $ref: '#/components/parameters/ID'
      responses:
        '200':
          description: ok
  /y/{id}:
    get:
      operationId: getY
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
  /search:
    get:
      operationId: search
      parameters:
        - $ref: '#/components/parameters/ID'
      responses:
        '200':
          description: OK
components:
  parameters:
    ID:
      name: q
      in: query
      schema:
        type: string
`)
	assertInputsUnchanged(t, base, generated, func() *openapi3.T {
		return MergePreserving(base, generated)
	})
	merged := MergePreserving(base, generated)

	x := merged.Paths.Value("/x/{id}").Get.Parameters
	require.Len(t, x, 1)
	require.Empty(t, x[0].Ref)
	require.Equal(t, "id", x[0].Value.Name)
	require.Equal(t, openapi3.ParameterInPath, x[0].Value.In)
	require.True(t, x[0].Value.Required)

	y := merged.Paths.Value("/y/{id}").Get.Parameters
	require.Len(t, y, 1)
	require.Empty(t, y[0].Ref)
	require.Equal(t, "id", y[0].Value.Name)
	require.Equal(t, openapi3.ParameterInPath, y[0].Value.In)

	search := merged.Paths.Value("/search").Get.Parameters
	require.Len(t, search, 1)
	require.Equal(t, "#/components/parameters/ID", search[0].Ref)
	require.Equal(t, "q", search[0].Value.Name)
	require.Equal(t, openapi3.ParameterInQuery, search[0].Value.In)

	id := merged.Components.Parameters["ID"]
	require.NotNil(t, id)
	require.Equal(t, "q", id.Value.Name)
	require.Equal(t, openapi3.ParameterInQuery, id.Value.In)

	require.Equal(t, "#/components/parameters/ID", base.Paths.Value("/x/{id}").Get.Parameters[0].Ref)
	require.Equal(t, "id", base.Components.Parameters["ID"].Value.Name)
	requireRoundTripValidate(t, merged)
}

func TestMergePreserving_SkipsGeneratedSchemaValuesWhenTypesDiffer(t *testing.T) {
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
        - name: limit
          in: query
          schema:
            type: integer
        - name: offset
          in: query
          schema:
            type: number
        - name: page
          in: query
          schema:
            type: integer
            maximum: 5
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
        - name: limit
          in: query
          example: "10"
          schema:
            type: string
            example: "10"
            default: "10"
            enum: ["10", "20"]
            format: byte
            minLength: 1
        - name: offset
          in: query
          schema:
            type: integer
            example: 2
            minimum: 0
        - name: page
          in: query
          example: 10
          schema:
            type: integer
            example: 10
      responses:
        '200':
          description: OK
`)
	merged := MergePreserving(base, generated)
	params := merged.Paths.Value("/items").Get.Parameters

	limit := params.GetByInAndName(openapi3.ParameterInQuery, "limit")
	require.NotNil(t, limit)
	require.Nil(t, limit.Example)
	require.True(t, limit.Schema.Value.Type.Is(openapi3.TypeInteger))
	require.Nil(t, limit.Schema.Value.Example)
	require.Nil(t, limit.Schema.Value.Default)
	require.Empty(t, limit.Schema.Value.Enum)
	require.Empty(t, limit.Schema.Value.Format)
	require.Equal(t, uint64(0), limit.Schema.Value.MinLength)

	offset := params.GetByInAndName(openapi3.ParameterInQuery, "offset")
	require.NotNil(t, offset)
	require.True(t, offset.Schema.Value.Type.Is(openapi3.TypeNumber))
	require.EqualValues(t, 2, offset.Schema.Value.Example)
	require.NotNil(t, offset.Schema.Value.Min)
	require.Equal(t, float64(0), *offset.Schema.Value.Min)

	page := params.GetByInAndName(openapi3.ParameterInQuery, "page")
	require.NotNil(t, page)
	require.Nil(t, page.Example)
	require.True(t, page.Schema.Value.Type.Is(openapi3.TypeInteger))
	require.Nil(t, page.Schema.Value.Example)
	require.NotNil(t, page.Schema.Value.Max)
	require.Equal(t, float64(5), *page.Schema.Value.Max)

	requireRoundTripValidate(t, merged)
}

func TestMergePreserving_FillsMissingObjectStructureFromGenerated(t *testing.T) {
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
          schema:
            type: object
        - name: q
          in: query
          schema:
            type: object
            properties:
              name:
                type: string
        - name: wrap
          in: query
          schema:
            type: object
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
          schema:
            type: object
            properties:
              id:
                type: integer
            required: [id]
            additionalProperties: false
        - name: q
          in: query
          schema:
            type: object
            properties:
              id:
                type: integer
            required: [id]
        - name: wrap
          in: query
          schema:
            allOf:
              - type: object
                properties:
                  id:
                    type: integer
      responses:
        '200':
          description: OK
`)
	merged := MergePreserving(base, generated)
	params := merged.Paths.Value("/items").Get.Parameters

	filter := params.GetByInAndName(openapi3.ParameterInQuery, "filter")
	require.NotNil(t, filter.Schema.Value.Properties)
	require.Contains(t, filter.Schema.Value.Properties, "id")
	require.Equal(t, []string{"id"}, filter.Schema.Value.Required)
	require.NotNil(t, filter.Schema.Value.AdditionalProperties.Has)
	require.False(t, *filter.Schema.Value.AdditionalProperties.Has)

	q := params.GetByInAndName(openapi3.ParameterInQuery, "q")
	require.Contains(t, q.Schema.Value.Properties, "name")
	require.NotContains(t, q.Schema.Value.Properties, "id")
	require.Empty(t, q.Schema.Value.Required)

	wrap := params.GetByInAndName(openapi3.ParameterInQuery, "wrap")
	require.Len(t, wrap.Schema.Value.AllOf, 1)
	require.Contains(t, wrap.Schema.Value.AllOf[0].Value.Properties, "id")

	requireRoundTripValidate(t, merged)
}

func TestMergePreserving_RejectsGeneratedBoundsThatConflictWithBase(t *testing.T) {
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
            type: string
            minLength: 5
        - name: amount
          in: query
          schema:
            type: number
            minimum: 10
        - name: tags
          in: query
          schema:
            type: array
            minItems: 5
            items:
              type: string
        - name: score
          in: query
          schema:
            type: number
            minimum: 5
            exclusiveMinimum: true
        - name: name
          in: query
          schema:
            type: string
            minLength: 3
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
            maxLength: 3
        - name: amount
          in: query
          schema:
            type: number
            maximum: 5
        - name: tags
          in: query
          schema:
            type: array
            maxItems: 2
            items:
              type: string
        - name: score
          in: query
          schema:
            type: number
            maximum: 5
        - name: name
          in: query
          schema:
            type: string
            maxLength: 10
      responses:
        '200':
          description: OK
`)
	merged := MergePreserving(base, generated)
	params := merged.Paths.Value("/items").Get.Parameters

	code := params.GetByInAndName(openapi3.ParameterInQuery, "code")
	require.Equal(t, uint64(5), code.Schema.Value.MinLength)
	require.Nil(t, code.Schema.Value.MaxLength)

	amount := params.GetByInAndName(openapi3.ParameterInQuery, "amount")
	require.NotNil(t, amount.Schema.Value.Min)
	require.Equal(t, float64(10), *amount.Schema.Value.Min)
	require.Nil(t, amount.Schema.Value.Max)

	tags := params.GetByInAndName(openapi3.ParameterInQuery, "tags")
	require.Equal(t, uint64(5), tags.Schema.Value.MinItems)
	require.Nil(t, tags.Schema.Value.MaxItems)

	score := params.GetByInAndName(openapi3.ParameterInQuery, "score")
	require.NotNil(t, score.Schema.Value.Min)
	require.Equal(t, float64(5), *score.Schema.Value.Min)
	require.True(t, score.Schema.Value.ExclusiveMin.IsTrue())
	require.Nil(t, score.Schema.Value.Max)

	name := params.GetByInAndName(openapi3.ParameterInQuery, "name")
	require.Equal(t, uint64(3), name.Schema.Value.MinLength)
	require.NotNil(t, name.Schema.Value.MaxLength)
	require.Equal(t, uint64(10), *name.Schema.Value.MaxLength)

	requireRoundTripValidate(t, merged)
}
