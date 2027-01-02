package openapi

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/stretchr/testify/require"
)

const swagger20Err = "base document is Swagger 2.0; convert it to OpenAPI 3 first (for example with swagger2openapi)"

func TestFromReader_RejectsSwagger20(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		in   string
	}{
		{"yaml quoted", "swagger: \"2.0\"\ninfo:\n  title: API\n  version: 1.0.0\npaths: {}\n"},
		{"yaml single quoted", "swagger: '2.0'\ninfo:\n  title: API\n  version: 1.0.0\npaths: {}\n"},
		{"yaml unquoted", "swagger: 2.0\ninfo:\n  title: API\n  version: 1.0.0\npaths: {}\n"},
		{"yaml doc start", "---\nswagger: \"2.0\"\ninfo:\n  title: API\n  version: 1.0.0\npaths: {}\n"},
		{"json string", `{"swagger":"2.0","info":{"title":"API","version":"1.0.0"},"paths":{}}`},
		{"json number", `{"swagger":2.0,"info":{"title":"API","version":"1.0.0"},"paths":{}}`},
		{"json pretty", "{\n  \"swagger\": \"2.0\",\n  \"info\": {\"title\": \"API\", \"version\": \"1.0.0\"},\n  \"paths\": {}\n}\n"},
		{"json escaped slash", `{"swagger":"2.0","info":{"title":"API","version":"1.0.0","description":"https:\/\/example.com"},"paths":{}}`},
		{"json surrogate pair", `{"swagger":"2.0","info":{"title":"API","version":"1.0.0","description":"\uD83D\uDE00"},"paths":{}}`},
		{"swagger after info", "info:\n  title: API\n  version: 1.0.0\nswagger: \"2.0\"\npaths: {}\n"},
		{"yaml merge mapping", "<<: {swagger: '2.0'}\ninfo:\n  title: API\n  version: 1.0.0\npaths: {}\n"},
		{"yaml merge sequence", "<<:\n  - {swagger: '2.0'}\ninfo:\n  title: API\n  version: 1.0.0\npaths: {}\n"},
		{"yaml alias", "x-version: &version '2.0'\nswagger: *version\ninfo:\n  title: API\n  version: 1.0.0\npaths: {}\n"},
		{"yaml merge alias", "x-fields: &fields\n  swagger: '2.0'\n<<: *fields\ninfo:\n  title: API\n  version: 1.0.0\npaths: {}\n"},
		{"yaml merge then alias value", "x-version: &version '2.0'\n<<: {swagger: *version}\ninfo:\n  title: API\n  version: 1.0.0\npaths: {}\n"},
		{"yaml cyclic merge still explicit", "x: &cycle\n  <<: *cycle\nswagger: '2.0'\ninfo:\n  title: API\n  version: 1.0.0\npaths: {}\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := FromReader(strings.NewReader(tc.in))
			require.Error(t, err)
			require.Equal(t, swagger20Err, err.Error())
		})
	}
}

func TestOpenDocument_RejectsSwagger20(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "spec.json")
	require.NoError(t, os.WriteFile(path, []byte(`{"swagger":"2.0","info":{"title":"API","version":"1.0.0"}}`), 0o644))
	_, err := OpenDocument(path)
	require.Error(t, err)
	require.Equal(t, swagger20Err, err.Error())
}

func TestFromReader_OpenAPI3WithSwaggerWordIsAccepted(t *testing.T) {
	t.Parallel()
	in := `openapi: 3.0.3
info:
  title: API
  version: 1.0.0
  description: Migrated from swagger 2.0
paths:
  /swagger:
    get:
      summary: swagger UI
      responses:
        "200":
          description: ok
          content:
            application/json:
              schema:
                type: object
                properties:
                  swagger:
                    type: string
                    example: "2.0"
              example:
                swagger: "2.0"
`
	doc, err := FromReader(strings.NewReader(in))
	require.NoError(t, err)
	require.NotNil(t, doc)
	require.Equal(t, "3.0.3", doc.OpenAPI)
}

func TestFromReader_OpenAPI3JSONWithNestedSwaggerIsAccepted(t *testing.T) {
	t.Parallel()
	in := `{
  "openapi": "3.0.3",
  "info": {"title": "API", "version": "1.0.0", "description": "uses swagger UI"},
  "paths": {
    "/docs": {
      "get": {
        "responses": {
          "200": {
            "description": "swagger: 2.0 in a description"
          }
        }
      }
    }
  }
}`
	doc, err := FromReader(strings.NewReader(in))
	require.NoError(t, err)
	require.NotNil(t, doc)
	require.Equal(t, "3.0.3", doc.OpenAPI)
}

func TestFromReader_OpenAPI3JSONEncodingsYAMLRejectsAreAccepted(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		in   string
	}{
		{"escaped slash", `{"openapi":"3.0.3","info":{"title":"API","version":"1.0.0","description":"https:\/\/example.com"},"paths":{}}`},
		{"surrogate pair", `{"openapi":"3.0.3","info":{"title":"API","version":"1.0.0","description":"\uD83D\uDE00"},"paths":{}}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			doc, err := FromReader(strings.NewReader(tc.in))
			require.NoError(t, err)
			require.NotNil(t, doc)
			require.Equal(t, "3.0.3", doc.OpenAPI)
		})
	}
}

func TestFromReader_OpenAPI3NestedYAMLMergeAndAliasAreAccepted(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		in   string
	}{
		{"nested example merge", `openapi: 3.0.3
info:
  title: API
  version: 1.0.0
paths:
  /x:
    get:
      responses:
        "200":
          description: ok
          content:
            application/json:
              example:
                <<: {swagger: '2.0'}
`},
		{"nested alias", `openapi: 3.0.3
info:
  title: API
  version: 1.0.0
x-version: &version '2.0'
paths: {}
components:
  schemas:
    Note:
      type: string
      example: *version
`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			doc, err := FromReader(strings.NewReader(tc.in))
			require.NoError(t, err)
			require.NotNil(t, doc)
			require.Equal(t, "3.0.3", doc.OpenAPI)
		})
	}
}

func TestRejectSwagger20YAML_CyclicMergeIsNotSwagger(t *testing.T) {
	t.Parallel()
	in := []byte(`openapi: 3.0.3
info:
  title: API
  version: 1.0.0
x-cycle: &cycle
  <<: *cycle
paths: {}
`)
	require.NoError(t, rejectSwagger20Document(in))
}

func TestGenerateWithOptions_Swagger20Base(t *testing.T) {
	t.Parallel()
	src := filepath.Join("testdata", "e2e", "stdlib", "basic")
	base := filepath.Join(t.TempDir(), "base.yaml")
	require.NoError(t, os.WriteFile(base, []byte("swagger: \"2.0\"\ninfo:\n  title: API\n  version: 1.0.0\npaths: {}\n"), 0o644))

	_, err := GenerateWithOptions([]string{src}, GenerateOptions{
		Extract:      extract.Options{Engine: "stdlib"},
		BaseFilename: base,
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "opening base document")
	require.Contains(t, err.Error(), swagger20Err)
}

func TestGenerateFile_Swagger20BaseDoesNotWrite(t *testing.T) {
	t.Parallel()
	src := filepath.Join("testdata", "e2e", "stdlib", "basic")
	dir := t.TempDir()
	base := filepath.Join(dir, "base.yaml")
	out := filepath.Join(dir, "out.yaml")
	require.NoError(t, os.WriteFile(base, []byte("swagger: 2.0\ninfo:\n  title: API\n  version: 1.0.0\npaths: {}\n"), 0o644))
	require.NoError(t, os.WriteFile(out, []byte("sentinel\n"), 0o644))

	_, err := GenerateFile([]string{src}, extract.Options{Engine: "stdlib"}, base, out)
	require.Error(t, err)
	require.Contains(t, err.Error(), swagger20Err)
	raw, err := os.ReadFile(out)
	require.NoError(t, err)
	require.Equal(t, "sentinel\n", string(raw))
}

func TestMergeFilepaths_Swagger20Base(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	swagger := filepath.Join(dir, "swagger.yaml")
	other := filepath.Join(dir, "other.yaml")
	require.NoError(t, os.WriteFile(swagger, []byte("swagger: '2.0'\ninfo:\n  title: API\n  version: 1.0.0\npaths: {}\n"), 0o644))
	require.NoError(t, os.WriteFile(other, []byte("openapi: 3.0.3\ninfo:\n  title: Other\n  version: 1.0.0\npaths: {}\n"), 0o644))

	_, err := MergeFilepaths(swagger, other)
	require.Error(t, err)
	require.Contains(t, err.Error(), swagger20Err)

	_, err = MergeFilepaths(other, swagger)
	require.Error(t, err)
	require.Contains(t, err.Error(), swagger20Err)
}
