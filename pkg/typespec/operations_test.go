package typespec

import (
	"net/http"
	"strings"
	"testing"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/EndpointElf/EndpointElf/pkg/openapi"
	"github.com/getkin/kin-openapi/openapi3"
	"github.com/stretchr/testify/require"
)

func TestOperations_ParamsAndBody(t *testing.T) {
	t.Parallel()
	doc := &openapi3.T{
		Info:  &openapi3.Info{Title: "API"},
		Paths: openapi3.NewPaths(),
		Components: &openapi3.Components{
			Parameters: openapi3.ParametersMap{
				"Page": &openapi3.ParameterRef{Value: &openapi3.Parameter{
					Name:   "page",
					In:     openapi3.ParameterInQuery,
					Schema: &openapi3.SchemaRef{Value: openapi3.NewIntegerSchema()},
				}},
			},
		},
	}
	item := &openapi3.PathItem{
		Parameters: openapi3.Parameters{
			{Value: openapi3.NewPathParameter("id").WithSchema(openapi3.NewStringSchema())},
		},
		Get: &openapi3.Operation{
			OperationID: "getItem",
			Parameters: openapi3.Parameters{
				{Ref: "#/components/parameters/Page"},
				{Value: &openapi3.Parameter{
					Name:   "X-Trace",
					In:     openapi3.ParameterInHeader,
					Schema: &openapi3.SchemaRef{Value: openapi3.NewStringSchema()},
				}},
				{Value: &openapi3.Parameter{
					Name:   "session",
					In:     openapi3.ParameterInCookie,
					Schema: &openapi3.SchemaRef{Value: openapi3.NewStringSchema()},
				}},
				{Value: &openapi3.Parameter{
					Name: "filter",
					In:   openapi3.ParameterInQuery,
					Content: openapi3.Content{
						"application/json": &openapi3.MediaType{
							Schema: &openapi3.SchemaRef{Value: openapi3.NewObjectSchema()},
						},
					},
				}},
			},
			Responses: okResponse(),
		},
		Post: &openapi3.Operation{
			OperationID: "createItem",
			RequestBody: &openapi3.RequestBodyRef{Value: &openapi3.RequestBody{
				Required: true,
				Content: openapi3.Content{
					"text/plain": {Schema: &openapi3.SchemaRef{Value: openapi3.NewStringSchema()}},
					"application/json": {Schema: &openapi3.SchemaRef{Value: &openapi3.Schema{
						Type: &openapi3.Types{openapi3.TypeObject},
						Properties: openapi3.Schemas{
							"name": &openapi3.SchemaRef{Value: openapi3.NewStringSchema()},
						},
					}}},
				},
			}},
			Responses: okResponse(),
		},
		Patch: &openapi3.Operation{
			OperationID: "patchItem",
			RequestBody: &openapi3.RequestBodyRef{Value: &openapi3.RequestBody{
				Required: false,
				Content:  openapi3.NewContentWithJSONSchema(openapi3.NewStringSchema()),
			}},
			Responses: okResponse(),
		},
	}
	doc.Paths.Set("/items/{id}", item)

	got, err := Marshal(doc)
	require.NoError(t, err)
	text := string(got)
	require.Contains(t, text, "@path id: string")
	require.Contains(t, text, "@query page?: int32")
	require.Contains(t, text, `@header("X-Trace") `+"`X-Trace`?: string")
	require.Contains(t, text, "@cookie session?: string")
	require.Contains(t, text, "@query filter?: {}")
	require.Contains(t, text, "@body body: { name?: string }")
	require.Contains(t, text, "@body body?: string")
	require.Contains(t, text, "@get @route(\"/{id}\") op getItem(")
	require.Contains(t, text, "@post @route(\"/{id}\") op createItem(")
	require.Contains(t, text, "@patch @route(\"/{id}\") op patchItem(")
}

func TestOperations_MethodOrderAndGrouping(t *testing.T) {
	t.Parallel()
	doc := &openapi3.T{
		Info:  &openapi3.Info{Title: "API"},
		Paths: openapi3.NewPaths(),
	}
	doc.Paths.Set("/pets", &openapi3.PathItem{
		Put:    &openapi3.Operation{OperationID: "putPets", Responses: okResponse()},
		Get:    &openapi3.Operation{OperationID: "getPets", Responses: okResponse()},
		Post:   &openapi3.Operation{OperationID: "postPets", Responses: okResponse()},
		Delete: &openapi3.Operation{OperationID: "deletePets", Responses: okResponse()},
	})
	doc.Paths.Set("/users", &openapi3.PathItem{
		Get: &openapi3.Operation{OperationID: "getUsers", Responses: okResponse()},
	})
	got, err := Marshal(doc)
	require.NoError(t, err)
	text := string(got)
	get := strings.Index(text, "op getPets")
	put := strings.Index(text, "op putPets")
	post := strings.Index(text, "op postPets")
	del := strings.Index(text, "op deletePets")
	require.Greater(t, put, get)
	require.Greater(t, post, put)
	require.Greater(t, del, post)
	pets := strings.Index(text, `@route("/pets")`)
	users := strings.Index(text, `@route("/users")`)
	require.Greater(t, users, pets)
}

func TestOperations_SingleAndMultipleResponses(t *testing.T) {
	t.Parallel()
	doc := &openapi3.T{
		Info:  &openapi3.Info{Title: "API"},
		Paths: openapi3.NewPaths(),
	}
	doc.Paths.Set("/one", &openapi3.PathItem{
		Get: &openapi3.Operation{
			OperationID: "only200",
			Responses: openapi3.NewResponses(
				openapi3.WithStatus(200, &openapi3.ResponseRef{Value: &openapi3.Response{}}),
			),
		},
	})
	doc.Paths.Set("/many", &openapi3.PathItem{
		Get: &openapi3.Operation{
			OperationID: "many",
			Responses: openapi3.NewResponses(
				openapi3.WithStatus(200, &openapi3.ResponseRef{Value: &openapi3.Response{
					Content: openapi3.NewContentWithJSONSchema(openapi3.NewStringSchema()),
					Headers: openapi3.Headers{
						"X-Count": {Value: &openapi3.Header{Parameter: openapi3.Parameter{
							Schema: &openapi3.SchemaRef{Value: openapi3.NewIntegerSchema()},
						}}},
					},
				}}),
				openapi3.WithStatus(404, &openapi3.ResponseRef{Value: &openapi3.Response{}}),
			),
		},
	})
	doc.Paths.Set("/def", &openapi3.PathItem{
		Get: &openapi3.Operation{
			OperationID: "fallback",
			Responses: openapi3.NewResponses(
				openapi3.WithName("default", &openapi3.Response{
					Content: openapi3.NewContentWithJSONSchema(openapi3.NewStringSchema()),
				}),
			),
		},
	})
	got, err := Marshal(doc)
	require.NoError(t, err)
	text := string(got)
	require.Contains(t, text, "op only200(): { @statusCode statusCode: 200; };")
	require.Contains(t, text, "@statusCode statusCode: 200;")
	require.Contains(t, text, "@statusCode statusCode: 404;")
	require.Contains(t, text, `@header("X-Count") `+"`X-Count`?: int32;")
	require.Contains(t, text, "@body body: string;")
	require.Contains(t, text, `@doc("default response")`)
	require.NotContains(t, text, "@statusCode statusCode: int32;")
	require.Contains(t, text, "|")
	compileTSP(t, got)
}

func TestOperations_DeprecatedTagsSummaryDoc(t *testing.T) {
	t.Parallel()
	doc := &openapi3.T{
		Info:  &openapi3.Info{Title: "API"},
		Paths: openapi3.NewPaths(),
	}
	doc.Paths.Set("/old", &openapi3.PathItem{
		Get: &openapi3.Operation{
			OperationID: "oldOp",
			Summary:     "old thing",
			Description: "do not use",
			Deprecated:  true,
			Tags:        []string{"legacy", "admin"},
			Responses:   okResponse(),
		},
	})
	got, err := Marshal(doc)
	require.NoError(t, err)
	text := string(got)
	require.Contains(t, text, `#deprecated "Deprecated."`)
	require.NotContains(t, text, "#deprecated\n")
	require.Contains(t, text, `@doc("do not use")`)
	require.Contains(t, text, `@summary("old thing")`)
	require.Contains(t, text, "// tags: legacy, admin")
	require.NotContains(t, text, "@tag(")
}

func TestOperations_NameCollisionAndMissingID(t *testing.T) {
	t.Parallel()
	doc := &openapi3.T{
		Info:  &openapi3.Info{Title: "API"},
		Paths: openapi3.NewPaths(),
	}
	doc.Paths.Set("/a", &openapi3.PathItem{
		Get: &openapi3.Operation{OperationID: "dup", Responses: okResponse()},
	})
	doc.Paths.Set("/b", &openapi3.PathItem{
		Get: &openapi3.Operation{OperationID: "dup", Responses: okResponse()},
	})
	doc.Paths.Set("/c", &openapi3.PathItem{
		Get: &openapi3.Operation{Responses: okResponse()},
	})
	got, err := Marshal(doc)
	require.NoError(t, err)
	text := string(got)
	require.Contains(t, text, "op dup(")
	require.Contains(t, text, "op dup2(")
	require.Contains(t, text, "op GetC(")
}

func TestOperations_CyclicParamRefNoPanic(t *testing.T) {
	t.Parallel()
	doc := &openapi3.T{
		Info:  &openapi3.Info{Title: "API"},
		Paths: openapi3.NewPaths(),
		Components: &openapi3.Components{
			Parameters: openapi3.ParametersMap{
				"A": {Ref: "#/components/parameters/B"},
				"B": {Ref: "#/components/parameters/A"},
			},
		},
	}
	doc.Paths.Set("/x", &openapi3.PathItem{
		Get: &openapi3.Operation{
			OperationID: "x",
			Parameters:  openapi3.Parameters{{Ref: "#/components/parameters/A"}},
			Responses:   okResponse(),
		},
	})
	got, err := Marshal(doc)
	require.NoError(t, err)
	require.Contains(t, string(got), "op x()")
}

func TestOperations_DanglingParamRefSkipped(t *testing.T) {
	t.Parallel()
	doc := &openapi3.T{
		Info:  &openapi3.Info{Title: "API"},
		Paths: openapi3.NewPaths(),
	}
	doc.Paths.Set("/x", &openapi3.PathItem{
		Get: &openapi3.Operation{
			OperationID: "x",
			Parameters: openapi3.Parameters{
				{Ref: "#/components/parameters/Missing"},
				nil,
			},
			Responses: okResponse(),
		},
	})
	got, err := Marshal(doc)
	require.NoError(t, err)
	require.Contains(t, string(got), "op x(): { @statusCode statusCode: 200; };")
}

func TestOperations_OptionalBodyAndNonJSON(t *testing.T) {
	t.Parallel()
	doc := &openapi3.T{
		Info:  &openapi3.Info{Title: "API"},
		Paths: openapi3.NewPaths(),
	}
	doc.Paths.Set("/upload", &openapi3.PathItem{
		Post: &openapi3.Operation{
			OperationID: "upload",
			RequestBody: &openapi3.RequestBodyRef{Value: &openapi3.RequestBody{
				Required: false,
				Content: openapi3.Content{
					"application/octet-stream": {Schema: &openapi3.SchemaRef{Value: &openapi3.Schema{
						Type:   &openapi3.Types{openapi3.TypeString},
						Format: "binary",
					}}},
				},
			}},
			Responses: openapi3.NewResponses(
				openapi3.WithStatus(200, &openapi3.ResponseRef{Value: &openapi3.Response{
					Content: openapi3.Content{
						"image/png": {Schema: &openapi3.SchemaRef{Value: &openapi3.Schema{
							Type:   &openapi3.Types{openapi3.TypeString},
							Format: "binary",
						}}},
					},
				}}),
			),
		},
	})
	got, err := Marshal(doc)
	require.NoError(t, err)
	text := string(got)
	require.Contains(t, text, "@body body?: bytes")
	require.Contains(t, text, "@body body: bytes;")
}

func TestOperations_ReservedOpIdent(t *testing.T) {
	t.Parallel()
	doc := &openapi3.T{
		Info:  &openapi3.Info{Title: "API"},
		Paths: openapi3.NewPaths(),
	}
	doc.Paths.Set("/x", &openapi3.PathItem{
		Get: &openapi3.Operation{OperationID: "model", Responses: okResponse()},
	})
	got, err := Marshal(doc)
	require.NoError(t, err)
	require.Contains(t, string(got), "op Model(")
}

func TestOperations_SynthesizeMissingPathParam(t *testing.T) {
	t.Parallel()
	doc := &openapi3.T{
		Info:  &openapi3.Info{Title: "API"},
		Paths: openapi3.NewPaths(),
	}
	doc.Paths.Set("/users/{id}", &openapi3.PathItem{
		Get: &openapi3.Operation{OperationID: "getUser", Responses: okResponse()},
	})
	got, err := Marshal(doc)
	require.NoError(t, err)
	text := string(got)
	require.Contains(t, text, `@route("/{id}")`)
	require.Contains(t, text, "@path id: string")
}

func TestOperations_MismatchedPathParamBecomesQuery(t *testing.T) {
	t.Parallel()
	doc := &openapi3.T{
		Info:  &openapi3.Info{Title: "API"},
		Paths: openapi3.NewPaths(),
	}
	doc.Paths.Set("/users/{id}", &openapi3.PathItem{
		Get: &openapi3.Operation{
			OperationID: "getUser",
			Parameters: openapi3.Parameters{
				{Value: openapi3.NewPathParameter("userId").WithSchema(openapi3.NewIntegerSchema())},
			},
			Responses: okResponse(),
		},
	})
	got, err := Marshal(doc)
	require.NoError(t, err)
	text := string(got)
	require.Contains(t, text, "@path id: string")
	require.Contains(t, text, "@query userId: int32")
	require.NotContains(t, text, "@path userId")
}

func TestOperations_WildcardAndRegexPaths(t *testing.T) {
	t.Parallel()
	doc := &openapi3.T{
		Info:  &openapi3.Info{Title: "API"},
		Paths: openapi3.NewPaths(),
	}
	doc.Paths.Set("/files/{path...}", &openapi3.PathItem{
		Get: &openapi3.Operation{OperationID: "getFile", Responses: okResponse()},
	})
	doc.Paths.Set("/users/{id:[0-9]+}", &openapi3.PathItem{
		Get: &openapi3.Operation{
			OperationID: "getUser",
			Parameters: openapi3.Parameters{
				{Value: openapi3.NewPathParameter("id").WithSchema(openapi3.NewStringSchema())},
			},
			Responses: okResponse(),
		},
	})
	doc.Paths.Set("/static/{*filepath}", &openapi3.PathItem{
		Get: &openapi3.Operation{OperationID: "getStatic", Responses: okResponse()},
	})
	got, err := Marshal(doc)
	require.NoError(t, err)
	text := string(got)
	require.Contains(t, text, `@route("/{path}")`)
	require.Contains(t, text, "@path path: string")
	require.NotContains(t, text, "{path...}")
	require.Contains(t, text, `@route("/{id}")`)
	require.Contains(t, text, "@path id: string")
	require.NotContains(t, text, "{id:[0-9]+}")
	require.Contains(t, text, `@route("/{filepath}")`)
	require.Contains(t, text, "@path filepath: string")
	require.NotContains(t, text, "{*filepath}")
}

func TestOperations_MatchingPathAndExtraBecomesQuery(t *testing.T) {
	t.Parallel()
	doc := &openapi3.T{
		Info:  &openapi3.Info{Title: "API"},
		Paths: openapi3.NewPaths(),
	}
	doc.Paths.Set("/users/{id}", &openapi3.PathItem{
		Get: &openapi3.Operation{
			OperationID: "getUser",
			Parameters: openapi3.Parameters{
				{Value: openapi3.NewPathParameter("id").WithSchema(openapi3.NewStringSchema())},
				{Value: openapi3.NewPathParameter("userId").WithSchema(openapi3.NewIntegerSchema())},
			},
			Responses: okResponse(),
		},
	})
	got, err := Marshal(doc)
	require.NoError(t, err)
	text := string(got)
	require.Contains(t, text, "@path id: string")
	require.Contains(t, text, "@query userId: int32")
	require.NotContains(t, text, "@path userId")
}

func TestOperations_SharedHandlerOmitsForeignPathParams(t *testing.T) {
	t.Parallel()
	stringParam := func(name string) extract.Param {
		return extract.Param{
			Name:     name,
			In:       extract.InPath,
			Required: true,
			Schema:   &extract.Schema{Type: "string"},
		}
	}
	ok := []extract.Response{{Status: http.StatusOK, Description: "OK"}}
	doc := openapi.FromSpec(&extract.Spec{
		Title: "API",
		Routes: []extract.Route{
			{
				Method: http.MethodGet,
				Path:   "/badges/{owner}",
				Params: []extract.Param{
					stringParam("owner"),
					stringParam("repo_name"),
					{Name: "format", In: extract.InQuery, Schema: &extract.Schema{Type: "string"}},
					{Name: "X-Request-Id", In: extract.InHeader, Schema: &extract.Schema{Type: "string"}},
				},
				Responses: ok,
			},
			{
				Method: http.MethodGet,
				Path:   "/badges/{owner}/{repo_name}",
				Params: []extract.Param{
					stringParam("owner"),
					stringParam("repo_name"),
				},
				Responses: ok,
			},
		},
	})
	got, err := Marshal(doc)
	require.NoError(t, err)
	text := string(got)
	ownerText := typespecOpDecl(t, text, "getBadgesOwner")
	repoText := typespecOpDecl(t, text, "getBadgesOwnerReponame")
	require.Contains(t, ownerText, "@path owner: string")
	require.NotContains(t, ownerText, "@path repo_name")
	require.NotContains(t, ownerText, "@query repo_name")
	require.Contains(t, ownerText, "@query format?: string")
	require.Contains(t, ownerText, `@header("X-Request-Id") `+"`X-Request-Id`?: string")
	require.Contains(t, repoText, "@path owner: string")
	require.Contains(t, repoText, "@path repo_name: string")
}

func typespecOpDecl(t *testing.T, text, name string) string {
	t.Helper()
	marker := "op " + name + "("
	start := strings.Index(text, marker)
	require.GreaterOrEqual(t, start, 0, "missing %s", name)
	end := strings.Index(text[start:], ";\n")
	require.GreaterOrEqual(t, end, 0, "unterminated %s", name)
	return text[start : start+end]
}

func TestOperations_OperationLevelParamOverrideWins(t *testing.T) {
	t.Parallel()
	doc := &openapi3.T{
		Info:  &openapi3.Info{Title: "API"},
		Paths: openapi3.NewPaths(),
	}
	doc.Paths.Set("/items", &openapi3.PathItem{
		Parameters: openapi3.Parameters{
			{Value: &openapi3.Parameter{
				Name:     "limit",
				In:       openapi3.ParameterInQuery,
				Required: false,
				Schema:   &openapi3.SchemaRef{Value: openapi3.NewIntegerSchema()},
			}},
		},
		Get: &openapi3.Operation{
			OperationID: "listItems",
			Parameters: openapi3.Parameters{
				{Value: &openapi3.Parameter{
					Name:     "limit",
					In:       openapi3.ParameterInQuery,
					Required: true,
					Schema:   &openapi3.SchemaRef{Value: openapi3.NewStringSchema()},
				}},
			},
			Responses: okResponse(),
		},
	})
	got, err := Marshal(doc)
	require.NoError(t, err)
	text := string(got)
	require.Contains(t, text, "@query limit: string")
	require.NotContains(t, text, "@query limit?:")
	require.NotContains(t, text, "@query limit: int32")
}

func TestOperations_OpCollidesWithModel(t *testing.T) {
	t.Parallel()
	doc := &openapi3.T{
		Info:  &openapi3.Info{Title: "API"},
		Paths: openapi3.NewPaths(),
		Components: &openapi3.Components{
			Schemas: openapi3.Schemas{
				"Data": &openapi3.SchemaRef{Value: openapi3.NewObjectSchema()},
			},
		},
	}
	doc.Paths.Set("/x", &openapi3.PathItem{
		Get: &openapi3.Operation{OperationID: "Data", Responses: okResponse()},
	})
	got, err := Marshal(doc)
	require.NoError(t, err)
	text := string(got)
	require.Contains(t, text, "model Data {")
	require.Contains(t, text, "op Data2(")
	require.NotContains(t, text, "op Data(")
}

func TestOperations_ResponseHeaderHyphens(t *testing.T) {
	t.Parallel()
	doc := &openapi3.T{
		Info:  &openapi3.Info{Title: "API"},
		Paths: openapi3.NewPaths(),
	}
	doc.Paths.Set("/x", &openapi3.PathItem{
		Get: &openapi3.Operation{
			OperationID: "x",
			Responses: openapi3.NewResponses(
				openapi3.WithStatus(200, &openapi3.ResponseRef{Value: &openapi3.Response{
					Headers: openapi3.Headers{
						"Content-Type": {Value: &openapi3.Header{Parameter: openapi3.Parameter{
							Schema: &openapi3.SchemaRef{Value: openapi3.NewStringSchema()},
						}}},
						"X-Request-Id": {Value: &openapi3.Header{Parameter: openapi3.Parameter{
							Schema: &openapi3.SchemaRef{Value: openapi3.NewStringSchema()},
						}}},
					},
				}}),
			),
		},
	})
	got, err := Marshal(doc)
	require.NoError(t, err)
	text := string(got)
	require.Contains(t, text, `@header("Content-Type") `+"`Content-Type`?: string;")
	require.Contains(t, text, `@header("X-Request-Id") `+"`X-Request-Id`?: string;")
}

func TestOperations_HeaderAlwaysExplicitName(t *testing.T) {
	t.Parallel()
	doc := &openapi3.T{
		Info:  &openapi3.Info{Title: "API"},
		Paths: openapi3.NewPaths(),
	}
	doc.Paths.Set("/x", &openapi3.PathItem{
		Get: &openapi3.Operation{
			OperationID: "getX",
			Parameters: openapi3.Parameters{
				{Value: &openapi3.Parameter{
					Name:   "apiKey",
					In:     openapi3.ParameterInHeader,
					Schema: &openapi3.SchemaRef{Value: openapi3.NewStringSchema()},
				}},
			},
			Responses: okResponse(),
		},
	})
	got, err := Marshal(doc)
	require.NoError(t, err)
	require.Contains(t, string(got), `@header("apiKey") apiKey?: string`)
	compileTSP(t, got)
}

func TestOperations_ParamNameCollisions(t *testing.T) {
	t.Parallel()
	doc := &openapi3.T{
		Info:  &openapi3.Info{Title: "API"},
		Paths: openapi3.NewPaths(),
	}
	doc.Paths.Set("/items/{id}", &openapi3.PathItem{
		Get: &openapi3.Operation{
			OperationID: "getItem",
			Parameters: openapi3.Parameters{
				{Value: openapi3.NewPathParameter("id").WithSchema(openapi3.NewStringSchema())},
				{Value: &openapi3.Parameter{
					Name:   "id",
					In:     openapi3.ParameterInQuery,
					Schema: &openapi3.SchemaRef{Value: openapi3.NewStringSchema()},
				}},
				{Value: &openapi3.Parameter{
					Name:   "id",
					In:     openapi3.ParameterInHeader,
					Schema: &openapi3.SchemaRef{Value: openapi3.NewStringSchema()},
				}},
			},
			RequestBody: &openapi3.RequestBodyRef{Value: &openapi3.RequestBody{
				Required: true,
				Content:  openapi3.NewContentWithJSONSchema(openapi3.NewStringSchema()),
			}},
			Responses: okResponse(),
		},
	})
	doc.Paths.Set("/search", &openapi3.PathItem{
		Get: &openapi3.Operation{
			OperationID: "search",
			Parameters: openapi3.Parameters{
				{Value: &openapi3.Parameter{
					Name:   "id",
					In:     openapi3.ParameterInQuery,
					Schema: &openapi3.SchemaRef{Value: openapi3.NewStringSchema()},
				}},
				{Value: &openapi3.Parameter{
					Name:   "id",
					In:     openapi3.ParameterInHeader,
					Schema: &openapi3.SchemaRef{Value: openapi3.NewStringSchema()},
				}},
			},
			Responses: okResponse(),
		},
	})
	got, err := Marshal(doc)
	require.NoError(t, err)
	text := string(got)
	require.Contains(t, text, "@path id: string")
	require.Contains(t, text, `// query parameter "id" (optional, string): omitted because @typespec/http treats a query parameter whose name matches a path placeholder as the path parameter.`)
	require.NotContains(t, text, `@query("id")`)
	require.NotContains(t, text, "idQuery")
	require.Contains(t, text, `@header("id") idHeader?: string`)
	require.Contains(t, text, "@body body: string")
	require.Contains(t, text, "@query id?: string")
	require.NotContains(t, text, "@query id?: string, @query id?:")
	compileTSP(t, got)
}

func TestOperations_BodyNameCollisionUsesAllocatedProps(t *testing.T) {
	t.Parallel()
	doc := &openapi3.T{
		Info:  &openapi3.Info{Title: "API"},
		Paths: openapi3.NewPaths(),
	}
	doc.Paths.Set("/x", &openapi3.PathItem{
		Post: &openapi3.Operation{
			OperationID: "postX",
			Parameters: openapi3.Parameters{
				{Value: &openapi3.Parameter{
					Name:   "body",
					In:     openapi3.ParameterInQuery,
					Schema: &openapi3.SchemaRef{Value: openapi3.NewStringSchema()},
				}},
			},
			RequestBody: &openapi3.RequestBodyRef{Value: &openapi3.RequestBody{
				Required: true,
				Content:  openapi3.NewContentWithJSONSchema(openapi3.NewStringSchema()),
			}},
			Responses: okResponse(),
		},
	})
	got, err := Marshal(doc)
	require.NoError(t, err)
	text := string(got)
	require.Contains(t, text, "@query body?: string")
	require.Contains(t, text, "@body requestBody: string")
	compileTSP(t, got)
}

func TestOperations_StatusRangeNXX(t *testing.T) {
	t.Parallel()
	doc := &openapi3.T{
		Info:  &openapi3.Info{Title: "API"},
		Paths: openapi3.NewPaths(),
	}
	doc.Paths.Set("/x", &openapi3.PathItem{
		Get: &openapi3.Operation{
			OperationID: "getX",
			Responses: openapi3.NewResponses(
				openapi3.WithStatus(200, &openapi3.ResponseRef{Value: &openapi3.Response{}}),
				openapi3.WithName("4XX", &openapi3.Response{}),
				openapi3.WithName("5xx", &openapi3.Response{}),
			),
		},
	})
	got, err := Marshal(doc)
	require.NoError(t, err)
	text := string(got)
	require.Contains(t, text, "@minValue(400) @maxValue(499) @statusCode statusCode: int32;")
	require.Contains(t, text, "@minValue(500) @maxValue(599) @statusCode statusCode: int32;")
	compileTSP(t, got)
}

func TestOperations_StatusKeyTieBreakDeterministic(t *testing.T) {
	t.Parallel()
	doc := &openapi3.T{
		Info:  &openapi3.Info{Title: "API"},
		Paths: openapi3.NewPaths(),
	}
	doc.Paths.Set("/x", &openapi3.PathItem{
		Get: &openapi3.Operation{
			OperationID: "getX",
			Responses: openapi3.NewResponses(
				openapi3.WithName("5XX", &openapi3.Response{}),
				openapi3.WithName("4XX", &openapi3.Response{}),
				openapi3.WithName("0200", &openapi3.Response{}),
				openapi3.WithStatus(200, &openapi3.ResponseRef{Value: &openapi3.Response{}}),
			),
		},
	})
	first, err := Marshal(doc)
	require.NoError(t, err)
	text := string(first)
	idx0200 := strings.Index(text, "@statusCode statusCode: 200;")
	require.Greater(t, idx0200, 0)
	idx4 := strings.Index(text, "@minValue(400)")
	idx5 := strings.Index(text, "@minValue(500)")
	require.Greater(t, idx4, 0)
	require.Greater(t, idx5, idx4)
	require.Greater(t, idx4, idx0200)
	for i := 0; i < 25; i++ {
		again, err := Marshal(doc)
		require.NoError(t, err)
		require.Equal(t, string(first), string(again), "iteration %d", i)
	}
}

func TestOperations_HyphenatedAndReservedPathParams(t *testing.T) {
	t.Parallel()
	doc := &openapi3.T{
		Info:  &openapi3.Info{Title: "API"},
		Paths: openapi3.NewPaths(),
	}
	doc.Paths.Set("/pets/{pet-id}", &openapi3.PathItem{
		Get: &openapi3.Operation{
			OperationID: "getPet",
			Parameters: openapi3.Parameters{
				{Value: openapi3.NewPathParameter("pet-id").WithSchema(openapi3.NewStringSchema())},
			},
			Responses: okResponse(),
		},
	})
	doc.Paths.Set("/x/{model}", &openapi3.PathItem{
		Get: &openapi3.Operation{
			OperationID: "getModel",
			Parameters: openapi3.Parameters{
				{Value: openapi3.NewPathParameter("model").WithSchema(openapi3.NewStringSchema())},
			},
			Responses: okResponse(),
		},
	})
	got, err := Marshal(doc)
	require.NoError(t, err)
	text := string(got)
	require.Contains(t, text, `@route("/{pet-id}")`)
	require.NotContains(t, text, "{`pet-id`}")
	require.Contains(t, text, "@path `pet-id`: string")
	require.Contains(t, text, `@route("/{model}")`)
	require.NotContains(t, text, "{`model`}")
	require.Contains(t, text, "@path `model`: string")
	compileTSP(t, got)
}

func TestRewritePathKeepsRawHyphenAndReserved(t *testing.T) {
	t.Parallel()
	formatted, params := rewritePath("/pets/{pet-id}")
	require.Equal(t, "/pets/{pet-id}", formatted)
	require.Equal(t, []string{"pet-id"}, params)

	formatted, params = rewritePath("/x/{model}")
	require.Equal(t, "/x/{model}", formatted)
	require.Equal(t, []string{"model"}, params)
}

func TestOperations_OptionsAndTraceOmitted(t *testing.T) {
	t.Parallel()
	doc := &openapi3.T{
		Info:  &openapi3.Info{Title: "API"},
		Paths: openapi3.NewPaths(),
	}
	doc.Paths.Set("/x", &openapi3.PathItem{
		Get:     &openapi3.Operation{OperationID: "getX", Responses: okResponse()},
		Options: &openapi3.Operation{OperationID: "optionsX", Responses: okResponse()},
		Trace:   &openapi3.Operation{OperationID: "traceX", Responses: okResponse()},
		Head:    &openapi3.Operation{OperationID: "headX", Responses: okResponse()},
	})
	got, stats, err := MarshalWithStats(doc)
	require.NoError(t, err)
	require.Equal(t, 2, stats.EmittedOperations)
	require.Equal(t, 2, stats.OmittedOperations)
	text := string(got)
	require.Contains(t, text, "@get op getX()")
	require.Contains(t, text, "@head op headX()")
	require.Contains(t, text, `// HTTP OPTIONS operation "optionsX": omitted because @typespec/http has no verb decorator for OPTIONS.`)
	require.Contains(t, text, `// HTTP TRACE operation "traceX": omitted because @typespec/http has no verb decorator for TRACE.`)
	require.NotContains(t, text, "@options")
	require.NotContains(t, text, "@trace")
	require.NotContains(t, text, "op optionsX")
	require.NotContains(t, text, "op traceX")
	compileTSP(t, got)
}

func TestOperations_BoundedApproxComment(t *testing.T) {
	t.Parallel()
	doc := boundedOpenAltDoc()
	doc.Paths = openapi3.NewPaths()
	doc.Paths.Set("/x", &openapi3.PathItem{
		Post: &openapi3.Operation{
			OperationID: "create",
			RequestBody: &openapi3.RequestBodyRef{Value: &openapi3.RequestBody{
				Required: true,
				Content:  openapi3.NewContentWithJSONSchema(boundedOpenAltSchema()),
			}},
			Responses: okResponse(),
		},
	})
	got, err := Marshal(doc)
	require.NoError(t, err)
	text := string(got)
	require.Contains(t, text, "// "+approxAllOfComment)
	require.Contains(t, text, "@post op create(")
	iface := text[strings.Index(text, "interface"):]
	require.Contains(t, iface, "// "+approxAllOfComment)
	require.True(t, strings.Index(iface, "// "+approxAllOfComment) < strings.Index(iface, "@post op create("),
		"approximation comment must sit next to the operation")
	compileTSP(t, got)
}

func TestOperations_CachedApproxComment(t *testing.T) {
	t.Parallel()
	body := func() *openapi3.Schema {
		return &openapi3.Schema{
			AllOf: openapi3.SchemaRefs{
				{Ref: "#/components/schemas/A"},
				{Value: &openapi3.Schema{
					Type:       &openapi3.Types{openapi3.TypeObject},
					Properties: openapi3.Schemas{"x": {Value: openapi3.NewIntegerSchema()}},
				}},
			},
		}
	}
	doc := &openapi3.T{
		Info:  &openapi3.Info{Title: "API"},
		Paths: openapi3.NewPaths(),
		Components: &openapi3.Components{
			Schemas: openapi3.Schemas{
				"A": {Value: boundedOpenAltSchema()},
			},
		},
	}
	doc.Paths.Set("/b", &openapi3.PathItem{
		Post: &openapi3.Operation{
			OperationID: "createB",
			RequestBody: &openapi3.RequestBodyRef{Value: &openapi3.RequestBody{
				Required: true,
				Content:  openapi3.NewContentWithJSONSchema(body()),
			}},
			Responses: okResponse(),
		},
	})
	doc.Paths.Set("/c", &openapi3.PathItem{
		Post: &openapi3.Operation{
			OperationID: "createC",
			RequestBody: &openapi3.RequestBodyRef{Value: &openapi3.RequestBody{
				Required: true,
				Content:  openapi3.NewContentWithJSONSchema(body()),
			}},
			Responses: okResponse(),
		},
	})
	got, err := Marshal(doc)
	require.NoError(t, err)
	text := string(got)
	for _, op := range []string{"createB", "createC"} {
		idx := strings.Index(text, "@post op "+op+"(")
		require.GreaterOrEqual(t, idx, 0, "missing operation %s", op)
		prefix := text[:idx]
		lastComment := strings.LastIndex(prefix, "// "+approxAllOfComment)
		require.GreaterOrEqual(t, lastComment, 0, "missing approximation comment on %s", op)
		between := prefix[lastComment:]
		require.NotContains(t, between, "@post op ", "approximation comment for %s must sit next to it", op)
	}
	compileTSP(t, got)
}

func TestOperations_CachedApproxDefaultResponse(t *testing.T) {
	t.Parallel()
	payload := func() *openapi3.Response {
		return &openapi3.Response{
			Content: openapi3.NewContentWithJSONSchema(&openapi3.Schema{
				AllOf: openapi3.SchemaRefs{
					{Ref: "#/components/schemas/A"},
					{Value: &openapi3.Schema{
						Type:       &openapi3.Types{openapi3.TypeObject},
						Properties: openapi3.Schemas{"x": {Value: openapi3.NewIntegerSchema()}},
					}},
				},
			}),
		}
	}
	doc := &openapi3.T{
		Info:  &openapi3.Info{Title: "API"},
		Paths: openapi3.NewPaths(),
		Components: &openapi3.Components{
			Schemas: openapi3.Schemas{
				"A": {Value: boundedOpenAltSchema()},
			},
		},
	}
	for _, path := range []string{"/b", "/c"} {
		resps := openapi3.NewResponses()
		resps.Set("default", &openapi3.ResponseRef{Value: payload()})
		doc.Paths.Set(path, &openapi3.PathItem{
			Get: &openapi3.Operation{
				OperationID: "get" + strings.ToUpper(path[1:]),
				Responses:   resps,
			},
		})
	}
	got, err := Marshal(doc)
	require.NoError(t, err)
	text := string(got)
	require.GreaterOrEqual(t, strings.Count(text, "// "+approxAllOfComment), 3)
	compileTSP(t, got)
}

func TestOperations_QueryMatchingPathPlaceholderOmitted(t *testing.T) {
	t.Parallel()
	doc := &openapi3.T{
		Info:  &openapi3.Info{Title: "API"},
		Paths: openapi3.NewPaths(),
	}
	doc.Paths.Set("/pets/{id}", &openapi3.PathItem{
		Get: &openapi3.Operation{
			OperationID: "getPet",
			Parameters: openapi3.Parameters{
				{Value: &openapi3.Parameter{
					Name:     "id",
					In:       openapi3.ParameterInQuery,
					Required: true,
					Schema:   &openapi3.SchemaRef{Value: openapi3.NewIntegerSchema()},
				}},
			},
			Responses: okResponse(),
		},
	})
	got, err := Marshal(doc)
	require.NoError(t, err)
	text := string(got)
	require.Contains(t, text, "@path id: string")
	require.Contains(t, text, `// query parameter "id" (required, int32): omitted because @typespec/http treats a query parameter whose name matches a path placeholder as the path parameter.`)
	require.NotContains(t, text, "@query")
	require.Contains(t, text, `@route("/{id}")`)
	compileTSP(t, got)
}

func TestOperations_EmptyDefaultResponseModel(t *testing.T) {
	t.Parallel()
	doc := &openapi3.T{
		Info:  &openapi3.Info{Title: "API"},
		Paths: openapi3.NewPaths(),
		Components: &openapi3.Components{
			Schemas: openapi3.Schemas{
				"DefaultResponse": {Value: &openapi3.Schema{
					Type: &openapi3.Types{openapi3.TypeObject},
					Properties: openapi3.Schemas{
						"ok": &openapi3.SchemaRef{Value: openapi3.NewBoolSchema()},
					},
				}},
			},
		},
	}
	doc.Paths.Set("/empty", &openapi3.PathItem{
		Get: &openapi3.Operation{
			OperationID: "emptyDefault",
			Responses: openapi3.NewResponses(
				openapi3.WithName("default", &openapi3.Response{}),
			),
		},
	})
	doc.Paths.Set("/payload", &openapi3.PathItem{
		Get: &openapi3.Operation{
			OperationID: "payloadDefault",
			Responses: openapi3.NewResponses(
				openapi3.WithName("default", &openapi3.Response{
					Headers: openapi3.Headers{
						"X-Request-Id": {Value: &openapi3.Header{Parameter: openapi3.Parameter{
							Schema: &openapi3.SchemaRef{Value: openapi3.NewStringSchema()},
						}}},
					},
					Content: openapi3.NewContentWithJSONSchema(openapi3.NewStringSchema()),
				}),
			),
		},
	})
	got, err := Marshal(doc)
	require.NoError(t, err)
	text := string(got)
	require.Contains(t, text, "model DefaultResponse {")
	require.Contains(t, text, "@doc(\"default response\")")
	require.Contains(t, text, "@error")
	require.Contains(t, text, "model DefaultResponse2 {}")
	require.Contains(t, text, "op emptyDefault(): DefaultResponse2;")
	require.NotContains(t, text, "op emptyDefault(): {")
	require.Contains(t, text, `@header("X-Request-Id")`)
	require.Contains(t, text, "@body body: string;")
	require.NotContains(t, text, "@statusCode statusCode: int32;")
	require.Contains(t, text, "op payloadDefault(): DefaultResponse3;")
	oa, ok := emitOpenAPI3(t, got)
	if !ok {
		return
	}
	require.Contains(t, openAPIResponseKeys(t, oa, "/empty", "get"), "default")
	require.Contains(t, openAPIResponseKeys(t, oa, "/payload", "get"), "default")
}

func okResponse() *openapi3.Responses {
	return openapi3.NewResponses(
		openapi3.WithStatus(200, &openapi3.ResponseRef{Value: &openapi3.Response{}}),
	)
}
