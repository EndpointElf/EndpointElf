package openapi

import (
	"path/filepath"
	"testing"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/getkin/kin-openapi/openapi3"
	"github.com/stretchr/testify/require"
)

func TestMergePreserving_GoKitInferredStatusWithoutBodyKeepsAuthoredContent(t *testing.T) {
	dir := filepath.Join("..", "extract", "testdata", "gokit", "basic")
	generated, err := Generate([]string{dir}, extract.Options{Engine: "auto"}, "")
	require.NoError(t, err)
	require.NotNil(t, generated)

	item := generated.Paths.Value("/enc-nobody")
	require.NotNil(t, item)
	require.NotNil(t, item.Get)
	gen413 := item.Get.Responses.Value("413")
	require.NotNil(t, gen413)
	require.NotNil(t, gen413.Value)
	require.Empty(t, gen413.Value.Content, "go-kit extractor infers 413 with no body")

	base := loadOpenAPI(t, `
openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /enc-nobody:
    get:
      operationId: encNobody
      responses:
        '200':
          description: OK
        '413':
          description: payload too large
          content:
            text/plain:
              schema:
                type: string
              example: request too large
`)
	merged := MergePreserving(base, generated)
	got := merged.Paths.Value("/enc-nobody").Get.Responses.Value("413")
	require.NotNil(t, got)
	require.NotNil(t, got.Value)
	mt := got.Value.Content["text/plain"]
	require.NotNil(t, mt, "hand-authored 413 text body must survive a generated response with no content")
	require.NotNil(t, mt.Schema)
	require.NotNil(t, mt.Schema.Value)
	require.True(t, mt.Schema.Value.Type.Is(openapi3.TypeString))
	require.Equal(t, "request too large", mt.Example)
}
