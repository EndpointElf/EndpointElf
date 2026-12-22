package openapi

import (
	"net/http"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/stretchr/testify/require"
)

func TestMergePreserving_RequiredNotAddedWhenBaseExampleLacksField_RequestBody(t *testing.T) {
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
        required: true
        content:
          application/json:
            schema:
              type: object
              required: [name]
              properties:
                name:
                  type: string
            example:
              name: n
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
  /pets:
    post:
      operationId: createPet
      requestBody:
        required: true
        content:
          application/json:
            schema:
              type: object
              required: [name, tag]
              properties:
                name:
                  type: string
                tag:
                  type: string
            example:
              name: n
              tag: t
      responses:
        '200':
          description: OK
`)
	assertInputsUnchanged(t, base, generated, func() *openapi3.T {
		return MergePreserving(base, generated)
	})
	merged := MergePreserving(base, generated)
	mt := merged.Paths.Value("/pets").Post.RequestBody.Value.Content["application/json"]
	require.Equal(t, map[string]any{"name": "n"}, mt.Example)
	require.Contains(t, mt.Schema.Value.Properties, "tag")
	require.Equal(t, []string{"name"}, mt.Schema.Value.Required)
	requireRoundTripValidate(t, merged)
}

func TestMergePreserving_RequiredNotAddedWhenBaseExampleLacksField_Response(t *testing.T) {
	base := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /pets:
    get:
      operationId: getPet
      responses:
        '200':
          description: a pet
          content:
            application/json:
              schema:
                type: object
                required: [name]
                properties:
                  name:
                    type: string
              examples:
                sample:
                  value:
                    name: n
`)
	generated := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /pets:
    get:
      operationId: getPet
      responses:
        '200':
          description: OK
          content:
            application/json:
              schema:
                type: object
                required: [name, tag]
                properties:
                  name:
                    type: string
                  tag:
                    type: string
              example:
                name: n
                tag: t
`)
	merged := MergePreserving(base, generated)
	mt := jsonResponseMediaType(t, merged, "/pets", http.MethodGet, "200")
	require.Nil(t, mt.Example)
	require.Contains(t, mt.Examples, "sample")
	require.Equal(t, map[string]any{"name": "n"}, mt.Examples["sample"].Value.Value)
	require.Contains(t, mt.Schema.Value.Properties, "tag")
	require.Equal(t, []string{"name"}, mt.Schema.Value.Required)
	requireRoundTripValidate(t, merged)
}

func TestMergePreserving_RequiredNotAddedWhenSchemaExampleLacksField(t *testing.T) {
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
              type: object
              required: [name]
              properties:
                name:
                  type: string
              example:
                name: n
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
  /pets:
    post:
      operationId: createPet
      requestBody:
        content:
          application/json:
            schema:
              type: object
              required: [name, tag]
              properties:
                name:
                  type: string
                tag:
                  type: string
      responses:
        '200':
          description: OK
`)
	merged := MergePreserving(base, generated)
	schema := merged.Paths.Value("/pets").Post.RequestBody.Value.Content["application/json"].Schema.Value
	require.Equal(t, map[string]any{"name": "n"}, schema.Example)
	require.Contains(t, schema.Properties, "tag")
	require.Equal(t, []string{"name"}, schema.Required)
	requireRoundTripValidate(t, merged)
}

func TestMergePreserving_GeneratedEnumIncompatibleExampleDropped(t *testing.T) {
	base := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /code:
    get:
      operationId: getCode
      responses:
        '200':
          description: ok
          content:
            application/json:
              schema:
                type: string
                enum: [a]
`)
	generated := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /code:
    get:
      operationId: getCode
      responses:
        '200':
          description: OK
          content:
            application/json:
              schema:
                type: string
              example: b
`)
	merged := MergePreserving(base, generated)
	mt := jsonResponseMediaType(t, merged, "/code", http.MethodGet, "200")
	require.Equal(t, []any{"a"}, mt.Schema.Value.Enum)
	require.Nil(t, mt.Example)
	require.Equal(t, "b", jsonResponseMediaType(t, generated, "/code", http.MethodGet, "200").Example)
	requireRoundTripValidate(t, merged)
}

func TestMergePreserving_GeneratedCompatibleEnumExampleKept(t *testing.T) {
	base := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /code:
    get:
      operationId: getCode
      responses:
        '200':
          description: ok
          content:
            application/json:
              schema:
                type: string
                enum: [a, b]
`)
	generated := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /code:
    get:
      operationId: getCode
      responses:
        '200':
          description: OK
          content:
            application/json:
              schema:
                type: string
              example: b
`)
	merged := MergePreserving(base, generated)
	mt := jsonResponseMediaType(t, merged, "/code", http.MethodGet, "200")
	require.Equal(t, "b", mt.Example)
	require.Nil(t, mt.Examples)
	requireRoundTripValidate(t, merged)
}

func TestMergePreserving_GeneratedNamedExampleDroppedWhenIncompatible(t *testing.T) {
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
                type: integer
                minimum: 10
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
              schema:
                type: integer
              examples:
                tooSmall:
                  value: 1
                ok:
                  value: 12
`)
	merged := MergePreserving(base, generated)
	mt := jsonResponseMediaType(t, merged, "/n", http.MethodGet, "200")
	require.NotContains(t, mt.Examples, "tooSmall")
	require.Contains(t, mt.Examples, "ok")
	require.Nil(t, mt.Example)
	requireRoundTripValidate(t, merged)
}

func TestMergePreserving_NonJSONMediaExampleNotDropped(t *testing.T) {
	base := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /file:
    get:
      operationId: getFile
      responses:
        '200':
          description: ok
          content:
            application/octet-stream:
              schema:
                type: string
                format: binary
`)
	generated := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /file:
    get:
      operationId: getFile
      responses:
        '200':
          description: OK
          content:
            application/octet-stream:
              schema:
                type: string
                format: binary
              example: not-valid-against-json-schema
`)
	merged := MergePreserving(base, generated)
	mt := merged.Paths.Value("/file").Get.Responses.Value("200").Value.Content["application/octet-stream"]
	require.Equal(t, "not-valid-against-json-schema", mt.Example)
	requireRoundTripValidate(t, merged)
}

func TestMergePreserving_ExampleAndExamplesMutuallyExclusive_BaseExamplesWin(t *testing.T) {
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
          description: pets
          content:
            application/json:
              schema:
                type: object
                properties:
                  name:
                    type: string
              examples:
                sample:
                  value:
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
                properties:
                  name:
                    type: string
              example:
                name: generated
`)
	merged := MergePreserving(base, generated)
	mt := jsonResponseMediaType(t, merged, "/pets", http.MethodGet, "200")
	require.Nil(t, mt.Example)
	require.Contains(t, mt.Examples, "sample")
	requireRoundTripValidate(t, merged)
}

func TestMergePreserving_ExampleAndExamplesMutuallyExclusive_BaseExampleWins(t *testing.T) {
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
              type: object
              properties:
                name:
                  type: string
            example:
              name: Whiskers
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
  /pets:
    post:
      operationId: createPet
      requestBody:
        content:
          application/json:
            schema:
              type: object
              properties:
                name:
                  type: string
            examples:
              sample:
                value:
                  name: generated
      responses:
        '200':
          description: OK
`)
	merged := MergePreserving(base, generated)
	mt := merged.Paths.Value("/pets").Post.RequestBody.Value.Content["application/json"]
	require.Equal(t, map[string]any{"name": "Whiskers"}, mt.Example)
	require.Nil(t, mt.Examples)
	requireRoundTripValidate(t, merged)
}

func TestMergePreserving_ComponentRefInlinedWhenGeneratedAddsProperty_RequestBody(t *testing.T) {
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
        $ref: '#/components/requestBodies/CreatePet'
      responses:
        '200':
          description: ok
components:
  requestBodies:
    CreatePet:
      required: true
      content:
        application/json:
          schema:
            type: object
            required: [name]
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
  /pets:
    post:
      operationId: createPet
      requestBody:
        required: true
        content:
          application/json:
            schema:
              type: object
              required: [name, tag]
              properties:
                name:
                  type: string
                tag:
                  type: string
      responses:
        '200':
          description: OK
`)
	merged := MergePreserving(base, generated)
	body := merged.Paths.Value("/pets").Post.RequestBody
	require.Empty(t, body.Ref)
	require.NotNil(t, body.Value)
	schema := body.Value.Content["application/json"].Schema.Value
	require.Contains(t, schema.Properties, "name")
	require.Contains(t, schema.Properties, "tag")
	requireRoundTripValidate(t, merged)
}

func TestMergePreserving_ComponentRefInlinedWhenGeneratedAddsProperty_Response(t *testing.T) {
	base := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /pets:
    get:
      operationId: getPet
      responses:
        '200':
          $ref: '#/components/responses/PetOk'
components:
  responses:
    PetOk:
      description: a pet
      content:
        application/json:
          schema:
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
  /pets:
    get:
      operationId: getPet
      responses:
        '200':
          description: OK
          content:
            application/json:
              schema:
                type: object
                properties:
                  name:
                    type: string
                  tag:
                    type: string
`)
	merged := MergePreserving(base, generated)
	resp := merged.Paths.Value("/pets").Get.Responses.Value("200")
	require.Empty(t, resp.Ref)
	schema := resp.Value.Content["application/json"].Schema.Value
	require.Contains(t, schema.Properties, "name")
	require.Contains(t, schema.Properties, "tag")
	requireRoundTripValidate(t, merged)
}

func TestMergePreserving_RebindsLocalSchemaRefToMergedComponent(t *testing.T) {
	base := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /pets:
    get:
      operationId: getPet
      responses:
        '200':
          description: ok
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/Pet'
    post:
      operationId: createPet
      requestBody:
        content:
          application/json:
            schema:
              $ref: '#/components/schemas/Pet'
      responses:
        '200':
          description: ok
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
`)
	generated := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /pets:
    get:
      operationId: getPet
      responses:
        '200':
          description: OK
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/Pet'
    post:
      operationId: createPet
      requestBody:
        content:
          application/json:
            schema:
              $ref: '#/components/schemas/Pet'
      responses:
        '200':
          description: OK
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
`)
	merged := MergePreserving(base, generated)
	comp := merged.Components.Schemas["Pet"].Value
	require.Contains(t, comp.Properties, "tag")

	getSchema := jsonResponseSchema(t, merged, "/pets", http.MethodGet, "200")
	require.Equal(t, "#/components/schemas/Pet", getSchema.Ref)
	require.NotNil(t, getSchema.Value)
	require.Contains(t, getSchema.Value.Properties, "tag")
	require.Equal(t, comp, getSchema.Value)

	postBody := merged.Paths.Value("/pets").Post.RequestBody.Value.Content["application/json"].Schema
	require.Equal(t, "#/components/schemas/Pet", postBody.Ref)
	require.Contains(t, postBody.Value.Properties, "tag")
	require.Equal(t, comp, postBody.Value)

	require.NotContains(t, base.Components.Schemas["Pet"].Value.Properties, "tag")
	requireRoundTripValidate(t, merged)
}

func TestMergePreserving_GeneratedOnlyConsumerKeepsGeneratedSchemaOnKindConflict(t *testing.T) {
	base := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /old:
    get:
      operationId: getOld
      responses:
        '200':
          description: ok
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/Payload'
components:
  schemas:
    Payload:
      type: string
`)
	generated := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /old:
    get:
      operationId: getOld
      responses:
        '200':
          description: OK
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/Payload'
  /new:
    get:
      operationId: getNew
      responses:
        '200':
          description: OK
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/Payload'
components:
  schemas:
    Payload:
      type: object
      properties:
        id:
          type: string
`)
	baseBefore := mustMarshalJSON(t, base)
	genBefore := mustMarshalJSON(t, generated)
	merged := MergePreserving(base, generated)
	require.JSONEq(t, string(baseBefore), string(mustMarshalJSON(t, base)))
	require.JSONEq(t, string(genBefore), string(mustMarshalJSON(t, generated)))

	oldSchema := jsonResponseSchema(t, merged, "/old", http.MethodGet, "200")
	require.Equal(t, "#/components/schemas/Payload", oldSchema.Ref)
	require.Equal(t, openapi3.TypeString, schemaSingleType(merged.Components.Schemas["Payload"].Value))

	newSchema := jsonResponseSchema(t, merged, "/new", http.MethodGet, "200")
	require.True(t, strings.HasPrefix(newSchema.Ref, "#/components/schemas/"))
	require.NotEqual(t, "#/components/schemas/Payload", newSchema.Ref)
	fresh := strings.TrimPrefix(newSchema.Ref, "#/components/schemas/")
	require.Contains(t, merged.Components.Schemas, fresh)
	require.Contains(t, merged.Components.Schemas[fresh].Value.Properties, "id")
	require.Equal(t, openapi3.TypeObject, schemaSingleType(merged.Components.Schemas[fresh].Value))

	require.Equal(t, "#/components/schemas/Payload", generated.Paths.Value("/new").Get.Responses.Value("200").Value.Content["application/json"].Schema.Ref)
	requireRoundTripValidate(t, merged)
}

func TestMergePreserving_GeneratedOnlyStatusAndComponentSchemaRewriteKindConflict(t *testing.T) {
	base := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /old:
    get:
      operationId: getOld
      responses:
        '200':
          description: ok
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/Payload'
components:
  schemas:
    Payload:
      type: string
    Shared:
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
  /old:
    get:
      operationId: getOld
      responses:
        '200':
          description: OK
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/Payload'
        '201':
          description: created
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/Payload'
components:
  schemas:
    Payload:
      type: object
      properties:
        id:
          type: string
    Shared:
      type: object
      properties:
        n:
          type: integer
        extra:
          $ref: '#/components/schemas/Payload'
    Wrapper:
      type: object
      properties:
        data:
          $ref: '#/components/schemas/Payload'
`)
	merged := MergePreserving(base, generated)

	require.Equal(t, "#/components/schemas/Payload", jsonResponseSchema(t, merged, "/old", http.MethodGet, "200").Ref)
	require.Equal(t, openapi3.TypeString, schemaSingleType(merged.Components.Schemas["Payload"].Value))

	created := jsonResponseSchema(t, merged, "/old", http.MethodGet, "201")
	require.NotEqual(t, "#/components/schemas/Payload", created.Ref)
	fresh := strings.TrimPrefix(created.Ref, "#/components/schemas/")
	require.Contains(t, merged.Components.Schemas, fresh)
	require.Contains(t, merged.Components.Schemas[fresh].Value.Properties, "id")

	wrapper := merged.Components.Schemas["Wrapper"]
	require.NotNil(t, wrapper)
	require.Equal(t, created.Ref, wrapper.Value.Properties["data"].Ref)

	sharedExtra := merged.Components.Schemas["Shared"].Value.Properties["extra"]
	require.Equal(t, "#/components/schemas/Payload", sharedExtra.Ref)

	requireRoundTripValidate(t, merged)
}

func assertInputsUnchanged(t *testing.T, base, generated *openapi3.T, merge func() *openapi3.T) {
	t.Helper()
	baseBefore := mustMarshalJSON(t, base)
	genBefore := mustMarshalJSON(t, generated)
	_ = merge()
	require.JSONEq(t, string(baseBefore), string(mustMarshalJSON(t, base)))
	require.JSONEq(t, string(genBefore), string(mustMarshalJSON(t, generated)))
}

func TestMergePreserving_ClonePreservesSchemaCycles(t *testing.T) {
	base := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /legacy:
    get:
      operationId: getLegacy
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
      type: object
      properties:
        name:
          type: string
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
                $ref: '#/components/schemas/Node'
components:
  schemas:
    Node:
      type: object
      properties:
        id:
          type: string
        child:
          $ref: '#/components/schemas/Node'
`)
	node := generated.Components.Schemas["Node"].Value
	require.Equal(t, node, generated.Components.Schemas["Node"].Value.Properties["child"].Value)

	merged := MergePreserving(base, generated)
	require.Contains(t, merged.Components.Schemas, "Node")
	require.Contains(t, merged.Components.Schemas["Node"].Value.Properties, "name")
	require.NotContains(t, merged.Components.Schemas["Node"].Value.Properties, "id")

	freshRef := jsonResponseSchema(t, merged, "/nodes", http.MethodGet, "200").Ref
	require.NotEqual(t, "#/components/schemas/Node", freshRef)
	fresh := strings.TrimPrefix(freshRef, "#/components/schemas/")
	cloned := merged.Components.Schemas[fresh].Value
	require.Contains(t, cloned.Properties, "id")
	require.Equal(t, cloned, cloned.Properties["child"].Value)

	require.Equal(t, node, generated.Components.Schemas["Node"].Value)
	require.Equal(t, node, generated.Components.Schemas["Node"].Value.Properties["child"].Value)
	requireRoundTripValidate(t, merged)
}

func TestMergePreserving_GeneratedOnlyUsesMergedWhenEquivalent(t *testing.T) {
	base := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /old:
    get:
      operationId: getOld
      responses:
        '200':
          description: ok
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/Pet'
components:
  schemas:
    Pet:
      description: a pet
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
  /old:
    get:
      operationId: getOld
      responses:
        '200':
          description: OK
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/Pet'
  /new:
    get:
      operationId: getNew
      responses:
        '200':
          description: OK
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
`)
	merged := MergePreserving(base, generated)
	require.Equal(t, "#/components/schemas/Pet", jsonResponseSchema(t, merged, "/old", http.MethodGet, "200").Ref)
	require.Equal(t, "#/components/schemas/Pet", jsonResponseSchema(t, merged, "/new", http.MethodGet, "200").Ref)
	require.Contains(t, merged.Components.Schemas["Pet"].Value.Properties, "tag")
	require.NotContains(t, merged.Components.Schemas, "Pet2")
	requireRoundTripValidate(t, merged)
}

func TestMergePreserving_ComponentRefRequiredNotAddedWhenBaseExampleLacksField(t *testing.T) {
	base := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /a:
    post:
      operationId: createA
      requestBody:
        required: true
        content:
          application/json:
            schema:
              $ref: '#/components/schemas/Obj'
            example:
              name: n
      responses:
        '200':
          description: ok
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/Obj'
              examples:
                sample:
                  value:
                    name: n
components:
  schemas:
    Obj:
      type: object
      required: [name]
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
  /a:
    post:
      operationId: createA
      requestBody:
        required: true
        content:
          application/json:
            schema:
              $ref: '#/components/schemas/Obj'
            example:
              name: n
              tag: t
      responses:
        '200':
          description: OK
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/Obj'
              example:
                name: n
                tag: t
components:
  schemas:
    Obj:
      type: object
      required: [name, tag]
      properties:
        name:
          type: string
        tag:
          type: string
`)
	assertInputsUnchanged(t, base, generated, func() *openapi3.T {
		return MergePreserving(base, generated)
	})
	merged := MergePreserving(base, generated)
	obj := merged.Components.Schemas["Obj"].Value
	require.Contains(t, obj.Properties, "tag")
	require.Equal(t, []string{"name"}, obj.Required)

	reqMT := merged.Paths.Value("/a").Post.RequestBody.Value.Content["application/json"]
	require.Equal(t, map[string]any{"name": "n"}, reqMT.Example)
	require.Equal(t, "#/components/schemas/Obj", reqMT.Schema.Ref)

	respMT := jsonResponseMediaType(t, merged, "/a", http.MethodPost, "200")
	require.Nil(t, respMT.Example)
	require.Equal(t, map[string]any{"name": "n"}, respMT.Examples["sample"].Value.Value)
	require.Equal(t, "#/components/schemas/Obj", respMT.Schema.Ref)

	require.Equal(t, []string{"name"}, base.Components.Schemas["Obj"].Value.Required)
	require.Equal(t, []string{"name", "tag"}, generated.Components.Schemas["Obj"].Value.Required)
	requireYAMLAndJSONValidate(t, merged)
}

func TestMergePreserving_ComponentSchemaExampleLacksGeneratedRequired(t *testing.T) {
	base := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /a:
    post:
      operationId: createA
      requestBody:
        content:
          application/json:
            schema:
              $ref: '#/components/schemas/Obj'
      responses:
        '200':
          description: ok
components:
  schemas:
    Obj:
      type: object
      required: [name]
      properties:
        name:
          type: string
      example:
        name: n
`)
	generated := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /a:
    post:
      operationId: createA
      requestBody:
        content:
          application/json:
            schema:
              $ref: '#/components/schemas/Obj'
      responses:
        '200':
          description: OK
components:
  schemas:
    Obj:
      type: object
      required: [name, tag]
      properties:
        name:
          type: string
        tag:
          type: string
`)
	merged := MergePreserving(base, generated)
	obj := merged.Components.Schemas["Obj"].Value
	require.Contains(t, obj.Properties, "tag")
	require.Equal(t, []string{"name"}, obj.Required)
	require.Equal(t, map[string]any{"name": "n"}, obj.Example)
	requireYAMLAndJSONValidate(t, merged)
}

func TestMergePreserving_ComponentRefRequiredNotAddedWhenArrayExampleLacksField(t *testing.T) {
	base := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /a:
    post:
      operationId: createA
      requestBody:
        content:
          application/json:
            schema:
              type: array
              items:
                $ref: '#/components/schemas/Obj'
            example:
              - name: n
      responses:
        '200':
          description: ok
          content:
            application/json:
              schema:
                type: object
                properties:
                  item:
                    $ref: '#/components/schemas/Obj'
              example:
                item:
                  name: n
components:
  schemas:
    Obj:
      type: object
      required: [name]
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
  /a:
    post:
      operationId: createA
      requestBody:
        content:
          application/json:
            schema:
              type: array
              items:
                $ref: '#/components/schemas/Obj'
      responses:
        '200':
          description: OK
          content:
            application/json:
              schema:
                type: object
                properties:
                  item:
                    $ref: '#/components/schemas/Obj'
components:
  schemas:
    Obj:
      type: object
      required: [name, tag]
      properties:
        name:
          type: string
        tag:
          type: string
`)
	merged := MergePreserving(base, generated)
	require.Equal(t, []string{"name"}, merged.Components.Schemas["Obj"].Value.Required)
	require.Contains(t, merged.Components.Schemas["Obj"].Value.Properties, "tag")
	requireYAMLAndJSONValidate(t, merged)
}

func TestMergePreserving_GeneratedOnlyRequestBodyOnSharedOpKeepsGeneratedSchema(t *testing.T) {
	base := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /old:
    post:
      operationId: postOld
      responses:
        '200':
          description: ok
components:
  schemas:
    Payload:
      type: string
`)
	generated := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /old:
    post:
      operationId: postOld
      requestBody:
        content:
          application/json:
            schema:
              $ref: '#/components/schemas/Payload'
      responses:
        '200':
          description: OK
components:
  schemas:
    Payload:
      type: object
      properties:
        id:
          type: string
`)
	assertInputsUnchanged(t, base, generated, func() *openapi3.T {
		return MergePreserving(base, generated)
	})
	merged := MergePreserving(base, generated)
	require.Equal(t, openapi3.TypeString, schemaSingleType(merged.Components.Schemas["Payload"].Value))

	body := merged.Paths.Value("/old").Post.RequestBody
	require.NotNil(t, body)
	require.NotNil(t, body.Value)
	schema := body.Value.Content["application/json"].Schema
	require.True(t, strings.HasPrefix(schema.Ref, "#/components/schemas/"))
	require.NotEqual(t, "#/components/schemas/Payload", schema.Ref)
	fresh := strings.TrimPrefix(schema.Ref, "#/components/schemas/")
	require.Contains(t, merged.Components.Schemas, fresh)
	require.Equal(t, openapi3.TypeObject, schemaSingleType(merged.Components.Schemas[fresh].Value))
	require.Contains(t, merged.Components.Schemas[fresh].Value.Properties, "id")

	require.Equal(t, "#/components/schemas/Payload", generated.Paths.Value("/old").Post.RequestBody.Value.Content["application/json"].Schema.Ref)
	requireRoundTripValidate(t, merged)
}

func TestMergePreserving_GeneratedOnlyMediaTypeOnSharedResponseKeepsGeneratedSchema(t *testing.T) {
	base := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /old:
    get:
      operationId: getOld
      responses:
        '200':
          description: ok
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/Payload'
components:
  schemas:
    Payload:
      type: string
`)
	generated := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /old:
    get:
      operationId: getOld
      responses:
        '200':
          description: OK
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/Payload'
            application/problem+json:
              schema:
                $ref: '#/components/schemas/Payload'
  /new:
    get:
      operationId: getNew
      responses:
        '200':
          description: OK
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/Payload'
components:
  schemas:
    Payload:
      type: object
      properties:
        id:
          type: string
`)
	assertInputsUnchanged(t, base, generated, func() *openapi3.T {
		return MergePreserving(base, generated)
	})
	merged := MergePreserving(base, generated)

	oldJSON := jsonResponseSchema(t, merged, "/old", http.MethodGet, "200")
	require.Equal(t, "#/components/schemas/Payload", oldJSON.Ref)
	require.Equal(t, openapi3.TypeString, schemaSingleType(merged.Components.Schemas["Payload"].Value))

	problem := merged.Paths.Value("/old").Get.Responses.Value("200").Value.Content["application/problem+json"]
	require.NotNil(t, problem)
	require.NotEqual(t, "#/components/schemas/Payload", problem.Schema.Ref)
	fresh := strings.TrimPrefix(problem.Schema.Ref, "#/components/schemas/")
	require.Contains(t, merged.Components.Schemas, fresh)
	require.Equal(t, openapi3.TypeObject, schemaSingleType(merged.Components.Schemas[fresh].Value))
	require.Contains(t, merged.Components.Schemas[fresh].Value.Properties, "id")

	newSchema := jsonResponseSchema(t, merged, "/new", http.MethodGet, "200")
	require.Equal(t, problem.Schema.Ref, newSchema.Ref)

	require.Equal(t, "#/components/schemas/Payload", generated.Paths.Value("/old").Get.Responses.Value("200").Value.Content["application/problem+json"].Schema.Ref)
	requireRoundTripValidate(t, merged)
}

func TestMergePreserving_GeneratedOnlyMediaTypeOnSharedRequestBodyKeepsGeneratedSchema(t *testing.T) {
	base := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /old:
    post:
      operationId: postOld
      requestBody:
        content:
          application/json:
            schema:
              $ref: '#/components/schemas/Payload'
      responses:
        '200':
          description: ok
components:
  schemas:
    Payload:
      type: string
`)
	generated := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /old:
    post:
      operationId: postOld
      requestBody:
        content:
          application/json:
            schema:
              $ref: '#/components/schemas/Payload'
          application/problem+json:
            schema:
              $ref: '#/components/schemas/Payload'
      responses:
        '200':
          description: OK
components:
  schemas:
    Payload:
      type: object
      properties:
        id:
          type: string
`)
	merged := MergePreserving(base, generated)
	body := merged.Paths.Value("/old").Post.RequestBody.Value.Content
	require.Equal(t, "#/components/schemas/Payload", body["application/json"].Schema.Ref)
	require.Equal(t, openapi3.TypeString, schemaSingleType(merged.Components.Schemas["Payload"].Value))
	require.NotEqual(t, "#/components/schemas/Payload", body["application/problem+json"].Schema.Ref)
	fresh := strings.TrimPrefix(body["application/problem+json"].Schema.Ref, "#/components/schemas/")
	require.Contains(t, merged.Components.Schemas, fresh)
	require.Equal(t, openapi3.TypeObject, schemaSingleType(merged.Components.Schemas[fresh].Value))
	requireRoundTripValidate(t, merged)
}

func TestMergePreserving_GeneratedOnlyParameterOnSharedOpKeepsGeneratedSchema(t *testing.T) {
	base := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /old:
    get:
      operationId: getOld
      responses:
        '200':
          description: ok
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/Payload'
components:
  schemas:
    Payload:
      type: string
`)
	generated := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /old:
    get:
      operationId: getOld
      parameters:
        - name: filter
          in: query
          schema:
            $ref: '#/components/schemas/Payload'
      responses:
        '200':
          description: OK
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/Payload'
components:
  schemas:
    Payload:
      type: object
      properties:
        id:
          type: string
`)
	merged := MergePreserving(base, generated)
	require.Equal(t, "#/components/schemas/Payload", jsonResponseSchema(t, merged, "/old", http.MethodGet, "200").Ref)
	require.Equal(t, openapi3.TypeString, schemaSingleType(merged.Components.Schemas["Payload"].Value))

	params := merged.Paths.Value("/old").Get.Parameters
	require.NotEmpty(t, params)
	var filter *openapi3.ParameterRef
	for _, p := range params {
		if p != nil && p.Value != nil && p.Value.Name == "filter" {
			filter = p
			break
		}
	}
	require.NotNil(t, filter)
	require.NotEqual(t, "#/components/schemas/Payload", filter.Value.Schema.Ref)
	fresh := strings.TrimPrefix(filter.Value.Schema.Ref, "#/components/schemas/")
	require.Contains(t, merged.Components.Schemas, fresh)
	require.Equal(t, openapi3.TypeObject, schemaSingleType(merged.Components.Schemas[fresh].Value))
	require.Contains(t, merged.Components.Schemas[fresh].Value.Properties, "id")

	require.Equal(t, "#/components/schemas/Payload", generated.Paths.Value("/old").Get.Parameters[0].Value.Schema.Ref)
	requireRoundTripValidate(t, merged)
}

func TestMergePreserving_ReferencedMergedSchemaKeepsCompatibleGeneratedExample(t *testing.T) {
	baseUser := `
components:
  schemas:
    User:
      type: object
      additionalProperties: false
      properties:
        x:
          type: string
`
	genUser := `
components:
  schemas:
    User:
      type: object
      properties:
        y:
          type: string
`

	t.Run("response $ref", func(t *testing.T) {
		base := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /users:
    get:
      operationId: getUser
      responses:
        '200':
          description: ok
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/User'
`+baseUser)
		generated := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /users:
    get:
      operationId: getUser
      responses:
        '200':
          description: OK
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/User'
              example:
                y: value
`+genUser)
		assertInputsUnchanged(t, base, generated, func() *openapi3.T {
			return MergePreserving(base, generated)
		})
		merged := MergePreserving(base, generated)
		mt := jsonResponseMediaType(t, merged, "/users", http.MethodGet, "200")
		require.Equal(t, "#/components/schemas/User", mt.Schema.Ref)
		require.Equal(t, map[string]any{"y": "value"}, mt.Example)
		require.Contains(t, merged.Components.Schemas["User"].Value.Properties, "y")
		requireRoundTripValidate(t, merged)
	})

	t.Run("request body $ref", func(t *testing.T) {
		base := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /users:
    post:
      operationId: createUser
      requestBody:
        content:
          application/json:
            schema:
              $ref: '#/components/schemas/User'
      responses:
        '200':
          description: ok
`+baseUser)
		generated := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /users:
    post:
      operationId: createUser
      requestBody:
        content:
          application/json:
            schema:
              $ref: '#/components/schemas/User'
            example:
              y: value
      responses:
        '200':
          description: OK
`+genUser)
		merged := MergePreserving(base, generated)
		mt := merged.Paths.Value("/users").Post.RequestBody.Value.Content["application/json"]
		require.Equal(t, "#/components/schemas/User", mt.Schema.Ref)
		require.Equal(t, map[string]any{"y": "value"}, mt.Example)
		require.Contains(t, merged.Components.Schemas["User"].Value.Properties, "y")
		requireRoundTripValidate(t, merged)
	})

	t.Run("named examples", func(t *testing.T) {
		base := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /users:
    get:
      operationId: getUser
      responses:
        '200':
          description: ok
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/User'
`+baseUser)
		generated := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /users:
    get:
      operationId: getUser
      responses:
        '200':
          description: OK
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/User'
              examples:
                withY:
                  value:
                    y: value
`+genUser)
		merged := MergePreserving(base, generated)
		mt := jsonResponseMediaType(t, merged, "/users", http.MethodGet, "200")
		require.Equal(t, "#/components/schemas/User", mt.Schema.Ref)
		require.Nil(t, mt.Example)
		require.Contains(t, mt.Examples, "withY")
		require.Equal(t, map[string]any{"y": "value"}, mt.Examples["withY"].Value.Value)
		requireRoundTripValidate(t, merged)
	})
}

func TestMergePreserving_NestedRefExampleCheckedAgainstMergedComponent(t *testing.T) {
	base := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /users:
    get:
      operationId: listUsers
      responses:
        '200':
          description: ok
          content:
            application/json:
              schema:
                type: array
                items:
                  $ref: '#/components/schemas/User'
components:
  schemas:
    User:
      type: object
      additionalProperties: false
      properties:
        x:
          type: string
`)
	generated := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /users:
    get:
      operationId: listUsers
      responses:
        '200':
          description: OK
          content:
            application/json:
              schema:
                type: array
                items:
                  $ref: '#/components/schemas/User'
              example:
                - y: value
components:
  schemas:
    User:
      type: object
      properties:
        y:
          type: string
`)
	merged := MergePreserving(base, generated)
	mt := jsonResponseMediaType(t, merged, "/users", http.MethodGet, "200")
	require.Equal(t, "#/components/schemas/User", mt.Schema.Value.Items.Ref)
	require.Equal(t, []any{map[string]any{"y": "value"}}, mt.Example)
	require.Contains(t, merged.Components.Schemas["User"].Value.Properties, "y")
	requireRoundTripValidate(t, merged)
}

func TestMergePreserving_ReferencedMergedSchemaDropsIncompatibleGeneratedExample(t *testing.T) {
	base := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /users:
    get:
      operationId: getUser
      responses:
        '200':
          description: ok
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/User'
components:
  schemas:
    User:
      type: object
      additionalProperties: false
      properties:
        x:
          type: string
`)
	generated := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /users:
    get:
      operationId: getUser
      responses:
        '200':
          description: OK
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/User'
components:
  schemas:
    User:
      type: object
      properties:
        y:
          type: string
`)
	jsonResponseMediaType(t, generated, "/users", http.MethodGet, "200").Example = map[string]any{"y": 1}
	merged := MergePreserving(base, generated)
	mt := jsonResponseMediaType(t, merged, "/users", http.MethodGet, "200")
	require.Equal(t, "#/components/schemas/User", mt.Schema.Ref)
	require.Nil(t, mt.Example)
	require.Contains(t, merged.Components.Schemas["User"].Value.Properties, "y")
	require.NotNil(t, jsonResponseMediaType(t, generated, "/users", http.MethodGet, "200").Example)
	requireRoundTripValidate(t, merged)
}
