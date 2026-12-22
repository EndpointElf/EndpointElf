package openapi

import (
	"context"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/stretchr/testify/require"
)

func TestWrite_ContentBasedComponentHeader(t *testing.T) {
	const src = `
openapi: 3.0.3
info:
  title: Headers
  version: 1.0.0
paths:
  /x:
    get:
      operationId: getX
      responses:
        '200':
          description: ok
          headers:
            X-Payload:
              $ref: '#/components/headers/XPayload'
            X-Trace:
              $ref: '#/components/headers/XTrace'
components:
  headers:
    XPayload:
      description: json header
      required: true
      deprecated: true
      content:
        application/json:
          schema:
            type: object
            properties:
              ok:
                type: boolean
          example:
            ok: true
    XTrace:
      description: trace id
      required: true
      deprecated: true
      style: simple
      explode: true
      schema:
        type: string
      example: abc
      examples:
        sample:
          summary: a trace
          value: abc
`
	doc, err := openapi3.NewLoader().LoadFromData([]byte(src))
	require.NoError(t, err)
	require.NoError(t, doc.Validate(context.Background()))

	raw, err := MarshalYAML(doc)
	require.NoError(t, err)
	text := string(raw)
	require.Contains(t, text, "application/json:")
	require.Contains(t, text, "required: true")
	require.Contains(t, text, "deprecated: true")
	require.Contains(t, text, "style: simple")
	require.Contains(t, text, "explode: true")
	require.Contains(t, text, "examples:")

	loaded, err := openapi3.NewLoader().LoadFromData(raw)
	require.NoError(t, err)
	require.NoError(t, loaded.Validate(context.Background()))

	payload := loaded.Components.Headers["XPayload"]
	require.NotNil(t, payload)
	require.NotNil(t, payload.Value)
	require.True(t, payload.Value.Required)
	require.True(t, payload.Value.Deprecated)
	require.Nil(t, payload.Value.Schema)
	require.Contains(t, payload.Value.Content, "application/json")
	require.NotNil(t, payload.Value.Content["application/json"].Schema)

	resp := loaded.Paths.Value("/x").Get.Responses.Value("200")
	require.Equal(t, "#/components/headers/XPayload", resp.Value.Headers["X-Payload"].Ref)

	trace := loaded.Components.Headers["XTrace"]
	require.NotNil(t, trace.Value.Schema)
	require.Equal(t, "simple", trace.Value.Style)
	require.NotNil(t, trace.Value.Explode)
	require.True(t, *trace.Value.Explode)
	require.Equal(t, "abc", trace.Value.Example)
	require.Contains(t, trace.Value.Examples, "sample")
}

func TestWrite_LinkServerVariables(t *testing.T) {
	const src = `
openapi: 3.0.3
info:
  title: Links
  version: 1.0.0
paths:
  /ping:
    get:
      operationId: ping
      responses:
        '200':
          description: ok
components:
  links:
    Retry:
      operationId: ping
      description: retry ping
      server:
        url: https://{env}.example.com
        description: link server
        variables:
          env:
            default: prod
            enum:
              - prod
              - staging
            description: environment
    Bare:
      operationId: ping
      server:
        url: https://example.com
`
	doc, err := openapi3.NewLoader().LoadFromData([]byte(src))
	require.NoError(t, err)
	require.NoError(t, doc.Validate(context.Background()))

	raw, err := MarshalYAML(doc)
	require.NoError(t, err)
	text := string(raw)
	require.Contains(t, text, "https://{env}.example.com")
	require.Contains(t, text, "default: prod")
	require.Contains(t, text, "- prod")
	require.Contains(t, text, "- staging")
	require.Contains(t, text, "description: environment")

	require.Contains(t, text, "https://example.com")
	require.NotContains(t, serverBlock(t, text, "https://example.com"), "variables:")

	loaded, err := openapi3.NewLoader().LoadFromData(raw)
	require.NoError(t, err)
	require.NoError(t, loaded.Validate(context.Background()))

	retry := loaded.Components.Links["Retry"].Value
	require.NotNil(t, retry.Server)
	require.Equal(t, "https://{env}.example.com", retry.Server.URL)
	require.Contains(t, retry.Server.Variables, "env")
	env := retry.Server.Variables["env"]
	require.Equal(t, "prod", env.Default)
	require.Equal(t, []string{"prod", "staging"}, env.Enum)
	require.Equal(t, "environment", env.Description)

	bare := loaded.Components.Links["Bare"].Value
	require.NotNil(t, bare.Server)
	require.Equal(t, "https://example.com", bare.Server.URL)
	require.Empty(t, bare.Server.Variables)
}

func TestWrite_LinkServerVariablesEmptyDefault(t *testing.T) {
	const src = `
openapi: 3.0.3
info:
  title: Links
  version: 1.0.0
paths:
  /ping:
    get:
      operationId: ping
      responses:
        '200':
          description: ok
components:
  links:
    Retry:
      operationId: ping
      description: retry ping
      server:
        url: https://{env}.example.com
        description: link server
        variables:
          env:
            default: ""
            enum:
              - ""
              - prod
              - staging
            description: environment
`
	doc, err := openapi3.NewLoader().LoadFromData([]byte(src))
	require.NoError(t, err)
	require.NoError(t, doc.Validate(context.Background()))
	require.Equal(t, "", doc.Components.Links["Retry"].Value.Server.Variables["env"].Default)

	raw, err := MarshalYAML(doc)
	require.NoError(t, err)
	text := string(raw)
	require.Contains(t, text, "https://{env}.example.com")
	require.Regexp(t, `default: (?:""|'')`, text)
	require.Contains(t, text, "description: environment")

	loaded, err := openapi3.NewLoader().LoadFromData(raw)
	require.NoError(t, err)
	require.NoError(t, loaded.Validate(context.Background()))

	retry := loaded.Components.Links["Retry"].Value
	require.NotNil(t, retry.Server)
	env := retry.Server.Variables["env"]
	require.NotNil(t, env)
	require.Equal(t, "", env.Default)
	require.Equal(t, []string{"", "prod", "staging"}, env.Enum)
	require.Equal(t, "environment", env.Description)
}

func TestWrite_CallbackPathItemRef(t *testing.T) {
	const src = `
openapi: 3.0.3
info:
  title: Callbacks
  version: 1.0.0
paths:
  /a:
    get:
      operationId: getA
      responses:
        '200':
          description: ok
components:
  callbacks:
    OnEvent:
      '{$request.body#/url}':
        $ref: '#/paths/~1a'
`
	doc, err := openapi3.NewLoader().LoadFromData([]byte(src))
	require.NoError(t, err)
	require.NoError(t, doc.Validate(context.Background()))

	cb := doc.Components.Callbacks["OnEvent"].Value
	require.NotNil(t, cb)
	item := cb.Value("{$request.body#/url}")
	require.NotNil(t, item)
	require.Equal(t, "#/paths/~1a", item.Ref)

	raw, err := MarshalYAML(doc)
	require.NoError(t, err)
	text := string(raw)
	require.Regexp(t, `(?m)\$ref: ['"]#/paths/~1a['"]`, text)
	onEvent := componentCallbackBlock(t, text, "OnEvent")
	require.NotContains(t, onEvent, "get:")
	require.NotContains(t, onEvent, "operationId: getA")

	loaded, err := openapi3.NewLoader().LoadFromData(raw)
	require.NoError(t, err)
	require.NoError(t, loaded.Validate(context.Background()))
	got := loaded.Components.Callbacks["OnEvent"].Value.Value("{$request.body#/url}")
	require.NotNil(t, got)
	require.Equal(t, "#/paths/~1a", got.Ref)
}

func TestWrite_CallbackServersWithVariables(t *testing.T) {
	const src = `
openapi: 3.0.3
info:
  title: Callbacks
  version: 1.0.0
paths:
  /hook:
    post:
      operationId: hook
      responses:
        '200':
          description: ok
components:
  callbacks:
    OnEvent:
      '{$request.body#/callbackUrl}':
        servers:
          - url: https://{env}.example.com/cb
            description: callback server
            variables:
              env:
                default: prod
                enum:
                  - prod
                  - staging
                description: environment
        post:
          operationId: callbackPost
          responses:
            '200':
              description: ok
`
	doc, err := openapi3.NewLoader().LoadFromData([]byte(src))
	require.NoError(t, err)
	require.NoError(t, doc.Validate(context.Background()))

	raw, err := MarshalYAML(doc)
	require.NoError(t, err)
	text := string(raw)
	require.Contains(t, text, "https://{env}.example.com/cb")
	require.Contains(t, text, "default: prod")
	require.Contains(t, text, "- staging")
	require.Contains(t, text, "description: environment")

	loaded, err := openapi3.NewLoader().LoadFromData(raw)
	require.NoError(t, err)
	require.NoError(t, loaded.Validate(context.Background()))

	item := loaded.Components.Callbacks["OnEvent"].Value.Value("{$request.body#/callbackUrl}")
	require.NotNil(t, item)
	require.Len(t, item.Servers, 1)
	require.Equal(t, "https://{env}.example.com/cb", item.Servers[0].URL)
	require.Equal(t, "callback server", item.Servers[0].Description)
	env := item.Servers[0].Variables["env"]
	require.NotNil(t, env)
	require.Equal(t, "prod", env.Default)
	require.Equal(t, []string{"prod", "staging"}, env.Enum)
	require.Equal(t, "environment", env.Description)
	require.NotNil(t, item.Post)
}

func TestWrite_CallbackServersWithVariablesEmptyDefault(t *testing.T) {
	const src = `
openapi: 3.0.3
info:
  title: Callbacks
  version: 1.0.0
paths:
  /hook:
    post:
      operationId: hook
      responses:
        '200':
          description: ok
components:
  callbacks:
    OnEvent:
      '{$request.body#/callbackUrl}':
        servers:
          - url: https://{env}.example.com/cb
            description: callback server
            variables:
              env:
                default: ""
                enum:
                  - ""
                  - prod
                  - staging
                description: environment
        post:
          operationId: callbackPost
          responses:
            '200':
              description: ok
`
	doc, err := openapi3.NewLoader().LoadFromData([]byte(src))
	require.NoError(t, err)
	require.NoError(t, doc.Validate(context.Background()))
	require.Equal(t, "", doc.Components.Callbacks["OnEvent"].Value.Value("{$request.body#/callbackUrl}").Servers[0].Variables["env"].Default)

	raw, err := MarshalYAML(doc)
	require.NoError(t, err)
	text := string(raw)
	require.Contains(t, text, "https://{env}.example.com/cb")
	require.Regexp(t, `default: (?:""|'')`, text)
	require.Contains(t, text, "description: environment")

	loaded, err := openapi3.NewLoader().LoadFromData(raw)
	require.NoError(t, err)
	require.NoError(t, loaded.Validate(context.Background()))

	item := loaded.Components.Callbacks["OnEvent"].Value.Value("{$request.body#/callbackUrl}")
	require.NotNil(t, item)
	require.Len(t, item.Servers, 1)
	env := item.Servers[0].Variables["env"]
	require.NotNil(t, env)
	require.Equal(t, "", env.Default)
	require.Equal(t, []string{"", "prod", "staging"}, env.Enum)
	require.Equal(t, "environment", env.Description)
	require.NotNil(t, item.Post)
}

func TestWrite_TopLevelPathItemServersOmitted(t *testing.T) {
	const src = `
openapi: 3.0.3
info:
  title: Paths
  version: 1.0.0
servers:
  - url: https://api.example.com
    description: production
paths:
  /x:
    servers:
      - url: https://{env}.example.com
        variables:
          env:
            default: prod
    get:
      operationId: getX
      responses:
        '200':
          description: ok
`
	doc, err := openapi3.NewLoader().LoadFromData([]byte(src))
	require.NoError(t, err)
	require.NoError(t, doc.Validate(context.Background()))
	require.NotEmpty(t, doc.Paths.Value("/x").Servers)

	raw, err := MarshalYAML(doc)
	require.NoError(t, err)
	text := string(raw)
	require.Contains(t, text, "https://api.example.com")
	require.NotContains(t, text, "variables:")
	pathBlock := yamlPathBlock(t, text, "/x")
	require.NotContains(t, pathBlock, "servers:")
	require.NotContains(t, pathBlock, "{env}")
}

func TestWrite_ParameterExamples(t *testing.T) {
	const src = `
openapi: 3.0.3
info:
  title: Params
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
	doc, err := openapi3.NewLoader().LoadFromData([]byte(src))
	require.NoError(t, err)
	require.NoError(t, doc.Validate(context.Background()))

	raw, err := MarshalYAML(doc)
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
	require.EqualValues(t, 10, limit.Examples["small"].Value.Value)
	require.Contains(t, loaded.Components.Parameters["Offset"].Value.Examples, "zero")
}

func TestWrite_ResponseLinksAndMediaTypeExamples(t *testing.T) {
	const src = `
openapi: 3.0.3
info:
  title: LinksAndExamples
  version: 1.0.0
paths:
  /ping:
    post:
      operationId: ping
      requestBody:
        content:
          application/json:
            schema:
              type: object
            examples:
              sample:
                summary: a ping
                value:
                  ok: true
      responses:
        '200':
          description: ok
          headers:
            X-Meta:
              content:
                application/json:
                  schema:
                    type: object
                  examples:
                    hdr:
                      value:
                        n: 1
          content:
            application/json:
              schema:
                type: object
              examples:
                body:
                  summary: a pong
                  value:
                    pong: true
          links:
            retry:
              operationId: ping
              description: retry ping
components:
  responses:
    OK:
      description: ok
      links:
        next:
          operationId: ping
          description: next ping
`
	doc, err := openapi3.NewLoader().LoadFromData([]byte(src))
	require.NoError(t, err)
	require.NoError(t, doc.Validate(context.Background()))

	raw, err := MarshalYAML(doc)
	require.NoError(t, err)
	text := string(raw)
	require.Contains(t, text, "retry:")
	require.Contains(t, text, "operationId: ping")
	require.Contains(t, text, "next:")
	require.Contains(t, text, "examples:")
	require.Contains(t, text, "sample:")
	require.Contains(t, text, "body:")
	require.Contains(t, text, "hdr:")

	loaded, err := openapi3.NewLoader().LoadFromData(raw)
	require.NoError(t, err)
	require.NoError(t, loaded.Validate(context.Background()))

	post := loaded.Paths.Value("/ping").Post
	require.Contains(t, post.RequestBody.Value.Content["application/json"].Examples, "sample")
	require.Equal(t, "a ping", post.RequestBody.Value.Content["application/json"].Examples["sample"].Value.Summary)
	resp := post.Responses.Value("200").Value
	require.Contains(t, resp.Links, "retry")
	require.Equal(t, "ping", resp.Links["retry"].Value.OperationID)
	require.Contains(t, resp.Content["application/json"].Examples, "body")
	require.Contains(t, resp.Headers["X-Meta"].Value.Content["application/json"].Examples, "hdr")
	require.Contains(t, loaded.Components.Responses["OK"].Value.Links, "next")
	require.Equal(t, "ping", loaded.Components.Responses["OK"].Value.Links["next"].Value.OperationID)
}

func serverBlock(t *testing.T, text, url string) string {
	t.Helper()
	start := strings.Index(text, url)
	require.GreaterOrEqual(t, start, 0, "url %s not in YAML", url)
	rest := text[start:]
	end := len(rest)
	for _, next := range []string{"\n    ", "\ncomponents:", "\npaths:"} {
		if i := strings.Index(rest[len(url):], next); i >= 0 && i+len(url) < end {
			end = i + len(url)
		}
	}
	return rest[:end]
}

func componentCallbackBlock(t *testing.T, text, name string) string {
	t.Helper()
	marker := "    " + name + ":\n"
	start := strings.Index(text, marker)
	require.GreaterOrEqual(t, start, 0, "callback %s not in YAML", name)
	rest := text[start+len(marker):]
	end := len(rest)
	if i := strings.Index(rest, "\n    "); i >= 0 {
		end = i
	}
	return rest[:end]
}
