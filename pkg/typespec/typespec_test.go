package typespec

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/EndpointElf/EndpointElf/internal/goldentest"
	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/EndpointElf/EndpointElf/pkg/openapi"
	"github.com/getkin/kin-openapi/openapi3"
	"github.com/stretchr/testify/require"
)

func TestMarshal_NilDoc(t *testing.T) {
	t.Parallel()
	_, err := Marshal(nil)
	require.Error(t, err)
	require.Contains(t, err.Error(), "nil openapi document")
}

func TestMarshalWithStats_NilDoc(t *testing.T) {
	t.Parallel()
	_, stats, err := MarshalWithStats(nil)
	require.Error(t, err)
	require.Contains(t, err.Error(), "nil openapi document")
	require.Equal(t, Stats{}, stats)
}

func TestMarshalWithStats_EmittedAndOmitted(t *testing.T) {
	t.Parallel()
	doc := &openapi3.T{
		Info:  &openapi3.Info{Title: "API"},
		Paths: openapi3.NewPaths(),
	}
	doc.Paths.Set("/x", &openapi3.PathItem{
		Get:     &openapi3.Operation{OperationID: "getX", Responses: okResponse()},
		Post:    &openapi3.Operation{OperationID: "postX", Responses: okResponse()},
		Options: &openapi3.Operation{OperationID: "optionsX", Responses: okResponse()},
		Trace:   &openapi3.Operation{OperationID: "traceX", Responses: okResponse()},
	})
	got, stats, err := MarshalWithStats(doc)
	require.NoError(t, err)
	require.Equal(t, 2, stats.EmittedOperations)
	require.Equal(t, 2, stats.OmittedOperations)
	text := string(got)
	require.Contains(t, text, "@get op getX()")
	require.Contains(t, text, "@post op postX()")
	require.Contains(t, text, `omitted because @typespec/http has no verb decorator for OPTIONS`)
	require.Contains(t, text, `omitted because @typespec/http has no verb decorator for TRACE`)
	compileTSP(t, got)
}

func TestWriteDocumentWithStats(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "main.tsp")
	doc := &openapi3.T{
		Info:  &openapi3.Info{Title: "API"},
		Paths: openapi3.NewPaths(),
	}
	doc.Paths.Set("/x", &openapi3.PathItem{
		Get:   &openapi3.Operation{OperationID: "getX", Responses: okResponse()},
		Trace: &openapi3.Operation{OperationID: "traceX", Responses: okResponse()},
	})
	stats, err := WriteDocumentWithStats(doc, path)
	require.NoError(t, err)
	require.Equal(t, 1, stats.EmittedOperations)
	require.Equal(t, 1, stats.OmittedOperations)
	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Contains(t, string(raw), "@get op getX()")
}

func TestWriteDocument_NilDoc(t *testing.T) {
	t.Parallel()
	err := WriteDocument(nil, filepath.Join(t.TempDir(), "main.tsp"))
	require.Error(t, err)
	require.Contains(t, err.Error(), "nil openapi document")
	_, err = WriteDocumentWithStats(nil, filepath.Join(t.TempDir(), "main.tsp"))
	require.Error(t, err)
	require.Contains(t, err.Error(), "nil openapi document")
}

func TestMarshal_EmptyDoc(t *testing.T) {
	t.Parallel()
	got, err := Marshal(&openapi3.T{})
	require.NoError(t, err)
	text := string(got)
	require.Contains(t, text, `import "@typespec/http";`)
	require.Contains(t, text, "using TypeSpec.Http;")
	require.Contains(t, text, `@service(#{ title: "API" })`)
	require.Contains(t, text, "namespace Api;")
	require.True(t, strings.HasSuffix(text, "\n"))
}

func TestWriteDocument_CreatesParentAndMode(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "nested", "out", "main.tsp")
	err := WriteDocument(&openapi3.T{Info: &openapi3.Info{Title: "Demo"}}, path)
	require.NoError(t, err)
	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Contains(t, string(raw), "namespace Demo;")
	st, err := os.Stat(path)
	require.NoError(t, err)
	if runtime.GOOS != "windows" {
		require.Equal(t, os.FileMode(0o644), st.Mode().Perm())
	}
}

func TestMarshal_Deterministic(t *testing.T) {
	t.Parallel()
	doc := representativeDoc()
	first, err := Marshal(doc)
	require.NoError(t, err)
	for i := 0; i < 25; i++ {
		again, err := Marshal(doc)
		require.NoError(t, err)
		require.Equal(t, string(first), string(again), "iteration %d", i)
	}
}

func TestMarshal_FromExtractedRoutes(t *testing.T) {
	src := filepath.Join("..", "extract", "testdata", "stdlib", "basic")
	doc, err := openapi.Generate([]string{src}, extract.Options{Engine: "stdlib"}, "")
	require.NoError(t, err)
	got, err := Marshal(doc)
	require.NoError(t, err)
	text := string(got)
	require.Contains(t, text, `import "@typespec/http";`)
	require.Contains(t, text, "@get")
	require.Contains(t, text, "@route(")
	require.Contains(t, text, "op ")
}

func TestMarshal_GoKitOneOfSuccessTypes(t *testing.T) {
	src := filepath.Join("..", "extract", "testdata", "gokit", "basic")
	doc, err := openapi.Generate([]string{src}, extract.Options{Engine: "auto"}, "")
	require.NoError(t, err)
	got, err := Marshal(doc)
	require.NoError(t, err)
	text := string(got)
	require.Contains(t, text, "@route(\"/dual\")")
	require.Contains(t, text, "AlphaResponse")
	require.Contains(t, text, "BetaResponse")
	require.Contains(t, text, "@body body: AlphaResponse | BetaResponse;")
}

func TestMarshal_ModelInterfaceCollision(t *testing.T) {
	t.Parallel()
	doc := &openapi3.T{
		Info:  &openapi3.Info{Title: "whoami"},
		Paths: openapi3.NewPaths(),
		Components: &openapi3.Components{
			Schemas: openapi3.Schemas{
				"Data": &openapi3.SchemaRef{Value: &openapi3.Schema{
					Type: &openapi3.Types{openapi3.TypeObject},
					Properties: openapi3.Schemas{
						"value": &openapi3.SchemaRef{Value: openapi3.NewStringSchema()},
					},
				}},
			},
		},
	}
	doc.Paths.Set("/data", &openapi3.PathItem{
		Get: &openapi3.Operation{OperationID: "getData", Responses: okResponse()},
	})
	got, err := Marshal(doc)
	require.NoError(t, err)
	text := string(got)
	require.Contains(t, text, "model Data {")
	require.Contains(t, text, "interface DataRoutes {")
	require.NotContains(t, text, "interface Data {")
	require.Contains(t, text, "namespace Whoami;")
}

func TestMarshal_HealthModelInterfaceCollision(t *testing.T) {
	t.Parallel()
	doc := &openapi3.T{
		Info:  &openapi3.Info{Title: "dispatch"},
		Paths: openapi3.NewPaths(),
		Components: &openapi3.Components{
			Schemas: openapi3.Schemas{
				"Health": &openapi3.SchemaRef{Value: openapi3.NewObjectSchema()},
			},
		},
	}
	doc.Paths.Set("/health", &openapi3.PathItem{
		Get: &openapi3.Operation{OperationID: "getHealth", Responses: okResponse()},
	})
	got, err := Marshal(doc)
	require.NoError(t, err)
	text := string(got)
	require.Contains(t, text, "model Health {")
	require.Contains(t, text, "interface HealthRoutes {")
	require.NotContains(t, text, "interface Health {")
}

func TestMarshal_NamespaceModelCollision(t *testing.T) {
	t.Parallel()
	doc := &openapi3.T{
		Info: &openapi3.Info{Title: "Health"},
		Components: &openapi3.Components{
			Schemas: openapi3.Schemas{
				"Health": &openapi3.SchemaRef{Value: openapi3.NewObjectSchema()},
			},
		},
	}
	got, err := Marshal(doc)
	require.NoError(t, err)
	text := string(got)
	require.Contains(t, text, "model Health {")
	require.Contains(t, text, "namespace Health2;")
	require.NotContains(t, text, "namespace Health;")
}

func TestMarshal_NamespaceInterfaceCollision(t *testing.T) {
	t.Parallel()
	doc := &openapi3.T{
		Info:  &openapi3.Info{Title: "Pets"},
		Paths: openapi3.NewPaths(),
	}
	doc.Paths.Set("/pets", &openapi3.PathItem{
		Get: &openapi3.Operation{OperationID: "listPets", Responses: okResponse()},
	})
	got, err := Marshal(doc)
	require.NoError(t, err)
	text := string(got)
	require.Contains(t, text, "namespace Pets;")
	require.Contains(t, text, "interface PetsRoutes {")
	require.NotContains(t, text, "interface Pets {")
}

func TestMarshal_InterfaceRoutes2Collision(t *testing.T) {
	t.Parallel()
	doc := &openapi3.T{
		Info:  &openapi3.Info{Title: "API"},
		Paths: openapi3.NewPaths(),
		Components: &openapi3.Components{
			Schemas: openapi3.Schemas{
				"Health":       &openapi3.SchemaRef{Value: openapi3.NewObjectSchema()},
				"HealthRoutes": &openapi3.SchemaRef{Value: openapi3.NewObjectSchema()},
			},
		},
	}
	doc.Paths.Set("/health", &openapi3.PathItem{
		Get: &openapi3.Operation{OperationID: "getHealth", Responses: okResponse()},
	})
	got, err := Marshal(doc)
	require.NoError(t, err)
	text := string(got)
	require.Contains(t, text, "model Health {")
	require.Contains(t, text, "model HealthRoutes {")
	require.Contains(t, text, "interface HealthRoutes2 {")
}

func TestMarshal_RecordComponentRenamed(t *testing.T) {
	t.Parallel()
	doc := &openapi3.T{
		Info: &openapi3.Info{Title: "API"},
		Components: &openapi3.Components{
			Schemas: openapi3.Schemas{
				"Record": {Value: &openapi3.Schema{
					Type: &openapi3.Types{openapi3.TypeObject},
					Properties: openapi3.Schemas{
						"id": &openapi3.SchemaRef{Value: openapi3.NewStringSchema()},
					},
					AdditionalProperties: openapi3.AdditionalProperties{
						Schema: &openapi3.SchemaRef{Value: openapi3.NewStringSchema()},
					},
				}},
			},
		},
	}
	got, err := Marshal(doc)
	require.NoError(t, err)
	text := string(got)
	require.Contains(t, text, "model Record2 {")
	require.Contains(t, text, "...Record<string>;")
	require.NotContains(t, text, "model Record {")
	compileTSP(t, got)
}

func TestMarshal_Golden(t *testing.T) {
	t.Parallel()
	got, err := Marshal(representativeDoc())
	require.NoError(t, err)
	goldentest.Compare(t, filepath.Join("testdata", "golden.tsp"), got)
	compileTSP(t, got)
}

func TestMarshal_NamespaceFromTitle(t *testing.T) {
	t.Parallel()
	cases := []struct {
		title, wantNS string
	}{
		{"ntfy", "Ntfy"},
		{"whoami", "Whoami"},
		{"My Cool API", "MyCoolAPI"},
		{"", "Api"},
		{"123", "N123"},
	}
	for _, tc := range cases {
		t.Run(tc.title, func(t *testing.T) {
			t.Parallel()
			doc := &openapi3.T{Info: &openapi3.Info{Title: tc.title}}
			got, err := Marshal(doc)
			require.NoError(t, err)
			require.Contains(t, string(got), "namespace "+tc.wantNS+";")
		})
	}
}

func TestMarshal_DanglingAndNilRefs(t *testing.T) {
	t.Parallel()
	doc := &openapi3.T{
		Info: &openapi3.Info{Title: "Refs"},
		Components: &openapi3.Components{
			Schemas: openapi3.Schemas{
				"Broken": &openapi3.SchemaRef{Ref: "#/components/schemas/Missing"},
				"NilVal": nil,
				"Empty":  &openapi3.SchemaRef{},
				"OtherKind": &openapi3.SchemaRef{
					Ref: "#/components/parameters/Q",
				},
				"OK": &openapi3.SchemaRef{Value: openapi3.NewStringSchema()},
			},
		},
	}
	got, err := Marshal(doc)
	require.NoError(t, err)
	text := string(got)
	require.Contains(t, text, "alias Broken = unknown;")
	require.Contains(t, text, "alias NilVal = unknown;")
	require.Contains(t, text, "alias Empty = unknown;")
	require.Contains(t, text, "alias OtherKind = unknown;")
	require.Contains(t, text, "alias OK = string;")
}

func TestMarshal_RecursiveNamedSchema(t *testing.T) {
	t.Parallel()
	node := &openapi3.Schema{
		Type: &openapi3.Types{openapi3.TypeObject},
		Properties: openapi3.Schemas{
			"child": &openapi3.SchemaRef{Ref: "#/components/schemas/Node"},
		},
	}
	doc := &openapi3.T{
		Info: &openapi3.Info{Title: "Tree"},
		Components: &openapi3.Components{
			Schemas: openapi3.Schemas{
				"Node": &openapi3.SchemaRef{Value: node},
			},
		},
	}
	got, err := Marshal(doc)
	require.NoError(t, err)
	require.Contains(t, string(got), "child?: Node;")
}

func TestMarshal_AnonymousRecursiveUnknown(t *testing.T) {
	t.Parallel()
	s := &openapi3.Schema{Type: &openapi3.Types{openapi3.TypeObject}}
	s.Properties = openapi3.Schemas{
		"self": &openapi3.SchemaRef{Value: s},
	}
	doc := &openapi3.T{
		Info: &openapi3.Info{Title: "Loop"},
		Components: &openapi3.Components{
			Schemas: openapi3.Schemas{
				"Loop": &openapi3.SchemaRef{Value: s},
			},
		},
	}
	got, err := Marshal(doc)
	require.NoError(t, err)
	require.Contains(t, string(got), "self?: unknown;")
}

func representativeDoc() *openapi3.T {
	trueVal := true
	desc := "created"
	widget := &openapi3.Schema{
		Type: &openapi3.Types{openapi3.TypeObject},
		Properties: openapi3.Schemas{
			"id": &openapi3.SchemaRef{Value: &openapi3.Schema{
				Type:        &openapi3.Types{openapi3.TypeString},
				Description: "Unique id",
			}},
			"name": &openapi3.SchemaRef{Value: openapi3.NewStringSchema()},
		},
		Required:             []string{"id"},
		AdditionalProperties: openapi3.AdditionalProperties{Has: &trueVal},
	}
	doc := &openapi3.T{
		OpenAPI: "3.0.3",
		Info: &openapi3.Info{
			Title:       "Widget API",
			Description: "Widgets and more",
			Version:     "1.0.0",
		},
		Paths: openapi3.NewPaths(),
		Components: &openapi3.Components{
			Schemas: openapi3.Schemas{
				"Widget": &openapi3.SchemaRef{Value: widget},
				"WidgetMap": &openapi3.SchemaRef{Value: &openapi3.Schema{
					Type:                 &openapi3.Types{openapi3.TypeObject},
					AdditionalProperties: openapi3.AdditionalProperties{Schema: &openapi3.SchemaRef{Value: openapi3.NewStringSchema()}},
				}},
				"Status": &openapi3.SchemaRef{Value: &openapi3.Schema{
					Type: &openapi3.Types{openapi3.TypeString},
					Enum: []any{"on", "off"},
				}},
				"Count": &openapi3.SchemaRef{Value: openapi3.NewIntegerSchema()},
				"Tags": &openapi3.SchemaRef{Value: &openapi3.Schema{
					Type:  &openapi3.Types{openapi3.TypeArray},
					Items: &openapi3.SchemaRef{Value: openapi3.NewStringSchema()},
				}},
			},
		},
	}
	doc.Paths.Set("/widgets", &openapi3.PathItem{
		Get: &openapi3.Operation{
			OperationID: "listWidgets",
			Summary:     "List widgets",
			Tags:        []string{"widgets"},
			Parameters: openapi3.Parameters{
				{Value: &openapi3.Parameter{
					Name:   "limit",
					In:     openapi3.ParameterInQuery,
					Schema: &openapi3.SchemaRef{Value: openapi3.NewIntegerSchema()},
				}},
			},
			Responses: openapi3.NewResponses(
				openapi3.WithStatus(200, &openapi3.ResponseRef{Value: &openapi3.Response{
					Content: openapi3.NewContentWithJSONSchemaRef(&openapi3.SchemaRef{
						Value: &openapi3.Schema{
							Type:  &openapi3.Types{openapi3.TypeArray},
							Items: &openapi3.SchemaRef{Ref: "#/components/schemas/Widget"},
						},
					}),
				}}),
			),
		},
		Post: &openapi3.Operation{
			OperationID: "createWidget",
			RequestBody: &openapi3.RequestBodyRef{Value: &openapi3.RequestBody{
				Required: true,
				Content:  openapi3.NewContentWithJSONSchemaRef(&openapi3.SchemaRef{Ref: "#/components/schemas/Widget"}),
			}},
			Responses: openapi3.NewResponses(
				openapi3.WithStatus(201, &openapi3.ResponseRef{Value: &openapi3.Response{
					Description: &desc,
					Content:     openapi3.NewContentWithJSONSchemaRef(&openapi3.SchemaRef{Ref: "#/components/schemas/Widget"}),
				}}),
				openapi3.WithStatus(400, &openapi3.ResponseRef{Value: &openapi3.Response{}}),
			),
		},
	})
	doc.Paths.Set("/widgets/{id}", &openapi3.PathItem{
		Get: &openapi3.Operation{
			OperationID: "getWidget",
			Parameters: openapi3.Parameters{
				{Value: openapi3.NewPathParameter("id").WithSchema(openapi3.NewStringSchema())},
			},
			Responses: openapi3.NewResponses(
				openapi3.WithStatus(200, &openapi3.ResponseRef{Value: &openapi3.Response{
					Content: openapi3.NewContentWithJSONSchemaRef(&openapi3.SchemaRef{Ref: "#/components/schemas/Widget"}),
				}}),
				openapi3.WithName("default", &openapi3.Response{}),
			),
		},
	})
	return doc
}
