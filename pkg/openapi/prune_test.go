package openapi

import (
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/stretchr/testify/require"
)

func TestEscapeJSONPointerToken(t *testing.T) {
	require.Equal(t, "~1files~1{id}", escapeJSONPointerToken("/files/{id}"))
	require.Equal(t, "~1files~1{id}~1contents", escapeJSONPointerToken("/files/{id}/contents"))
	require.Equal(t, "tilde~0name", escapeJSONPointerToken("tilde~name"))
	require.Equal(t, "~0~1slash", escapeJSONPointerToken("~/slash"))
	round := unescapeJSONPointerToken(escapeJSONPointerToken("/files/{id}/a~b"))
	require.Equal(t, "/files/{id}/a~b", round)
}

func TestSecuritySchemeRefName_ComponentRootOnly(t *testing.T) {
	t.Parallel()
	require.Equal(t, "bearerAuth", securitySchemeRefName("#/components/securitySchemes/bearerAuth"))
	require.Equal(t, "realBearer", securitySchemeRefName("#%2Fcomponents%2FsecuritySchemes%2FrealBearer"))
	require.Equal(t, "Foo/Bar", securitySchemeRefName("#/components/securitySchemes/Foo~1Bar"))
	require.Equal(t, "", securitySchemeRefName("#/components/securitySchemes/container/x-auth"))
	require.Equal(t, "", securitySchemeRefName("#/components/schemas/Foo"))
	require.Equal(t, "", securitySchemeRefName("#/components/securitySchemes/"))
	require.Equal(t, "", securitySchemeRefName(""))
}

func TestSecuritySchemeRefOwner_KeepsEnclosingComponent(t *testing.T) {
	t.Parallel()
	require.Equal(t, "bearerAuth", securitySchemeRefOwner("#/components/securitySchemes/bearerAuth"))
	require.Equal(t, "container", securitySchemeRefOwner("#/components/securitySchemes/container/x-auth"))
	require.Equal(t, "container", securitySchemeRefOwner("#%2Fcomponents%2FsecuritySchemes%2Fcontainer%2Fx-auth"))
	require.Equal(t, "Foo/Bar", securitySchemeRefOwner("#/components/securitySchemes/Foo~1Bar/x-auth"))
	require.Equal(t, "", securitySchemeRefOwner("#/components/schemas/Foo"))
	require.Equal(t, "", securitySchemeRefOwner("#/components/securitySchemes/"))
	require.Equal(t, "", securitySchemeRefOwner(""))
}

func TestSchemaNameFromRef(t *testing.T) {
	require.Equal(t, "Envelope", schemaNameFromRef("#/components/schemas/Envelope"))
	require.Equal(t, "Envelope", schemaNameFromRef("#/components/schemas/Envelope/properties/item"))
	require.Equal(t, "Foo/Bar", schemaNameFromRef("#/components/schemas/Foo~1Bar"))
	require.Equal(t, "Tilde~Name", schemaNameFromRef("#/components/schemas/Tilde~0Name"))
	require.Equal(t, "My Payload", schemaNameFromRef("#/components/schemas/My%20Payload"))
	require.Equal(t, "Tilde~Name", schemaNameFromRef("#/components/schemas/Tilde%7E0Name"))
	require.Equal(t, "Payload", schemaNameFromRef("#/components/schemas/Payload%2Fproperties%2Fid"))
	require.Equal(t, "Payload", schemaNameFromRef("#%2Fcomponents%2Fschemas%2FPayload"))
	require.Equal(t, "", schemaNameFromRef("#/components/responses/X"))
	require.Equal(t, "", schemaNameFromRef(""))
	require.Equal(t, "", schemaNameFromRef("#/components/schemas/"))
}

func TestDecodeLocalJSONPointerFragment(t *testing.T) {
	t.Parallel()
	tokens, ok := decodeLocalJSONPointerFragment("#/paths/~1legacy%2Fget%2Fresponses%2F200")
	require.True(t, ok)
	require.Equal(t, []string{"paths", "/legacy", "get", "responses", "200"}, tokens)

	tokens, ok = decodeLocalJSONPointerFragment("#%2Fpaths%2F~1legacy%2Fget")
	require.True(t, ok)
	require.Equal(t, []string{"paths", "/legacy", "get"}, tokens)

	tokens, ok = decodeLocalJSONPointerFragment("#/components/schemas/Payload%2Fproperties%2Fid")
	require.True(t, ok)
	require.Equal(t, []string{"components", "schemas", "Payload", "properties", "id"}, tokens)

	tokens, ok = decodeLocalJSONPointerFragment("#%2Fcomponents%2Fschemas%2FPayload")
	require.True(t, ok)
	require.Equal(t, []string{"components", "schemas", "Payload"}, tokens)

	_, ok = decodeLocalJSONPointerFragment("https://example.com/openapi.yaml#/paths/~1legacy")
	require.False(t, ok)
}

func TestSchemaRefParts_EncodedFragment(t *testing.T) {
	t.Parallel()
	owner, extra := schemaRefParts("#/components/schemas/Payload%2Fproperties%2Fid")
	require.Equal(t, "Payload", owner)
	require.Equal(t, []string{"properties", "id"}, extra)

	owner, extra = schemaRefParts("#%2Fcomponents%2Fschemas%2FPayload")
	require.Equal(t, "Payload", owner)
	require.Empty(t, extra)

	owner, extra = schemaRefParts("#/components/schemas/Payload/properties/a%2520b")
	require.Equal(t, "Payload", owner)
	require.Equal(t, []string{"properties", "a%20b"}, extra)
}

func TestResolveNestedSchema(t *testing.T) {
	item := &openapi3.Schema{Type: &openapi3.Types{"object"}}
	item.Properties = openapi3.Schemas{
		"id": {Value: &openapi3.Schema{Type: &openapi3.Types{"string"}}},
	}
	envelope := &openapi3.Schema{Type: &openapi3.Types{"object"}}
	envelope.Properties = openapi3.Schemas{
		"item": {Value: item},
	}

	got := resolveNestedSchema(envelope, []string{"properties", "item"})
	require.Equal(t, item, got)
	require.Nil(t, resolveNestedSchema(envelope, []string{"properties", "missing"}))
	require.Equal(t, envelope, resolveNestedSchema(envelope, nil))

	spaced := &openapi3.Schema{Type: &openapi3.Types{"string"}}
	envelope.Properties["My Field"] = &openapi3.SchemaRef{Value: spaced}
	require.Equal(t, spaced, resolveNestedSchema(envelope, []string{"properties", "My Field"}))

	encoded := &openapi3.Schema{Type: &openapi3.Types{"string"}}
	envelope.Properties["a%20b"] = &openapi3.SchemaRef{Value: encoded}
	require.Equal(t, encoded, resolveNestedSchema(envelope, []string{"properties", "a%20b"}))
}

func TestPruneUnusedSchemas_PreservesSchemasReferencedByRetainedComponents(t *testing.T) {
	desc := "OK"
	doc := pruneTestDoc()
	doc.Paths.Set("/keep", &openapi3.PathItem{
		Get: pruneJSONOp("KeepPayload"),
	})
	doc.Components.Schemas["KeepPayload"] = &openapi3.SchemaRef{Value: openapi3.NewObjectSchema()}
	doc.Components.Schemas["SavedPayload"] = &openapi3.SchemaRef{Value: openapi3.NewObjectSchema()}
	doc.Components.Schemas["Unused"] = &openapi3.SchemaRef{Value: openapi3.NewObjectSchema()}
	doc.Components.Responses = openapi3.ResponseBodies{
		"SavedResponse": {
			Value: &openapi3.Response{
				Description: &desc,
				Content: openapi3.Content{
					"application/json": &openapi3.MediaType{
						Schema: &openapi3.SchemaRef{Ref: "#/components/schemas/SavedPayload"},
					},
				},
			},
		},
	}

	pruneUnusedSchemas(doc)

	require.NotNil(t, doc.Components.Schemas["KeepPayload"])
	require.NotNil(t, doc.Components.Schemas["SavedPayload"])
	require.Nil(t, doc.Components.Schemas["Unused"])
	require.NotNil(t, doc.Components.Responses["SavedResponse"])
}

func TestPruneUnusedSchemas_PreservesCallbackWebhookAndEncodingSchemas(t *testing.T) {
	doc := pruneTestDoc()
	cbPayload := &openapi3.SchemaRef{Value: openapi3.NewObjectSchema()}
	hookPayload := &openapi3.SchemaRef{Value: openapi3.NewObjectSchema()}
	encPayload := &openapi3.SchemaRef{Value: openapi3.NewObjectSchema()}
	doc.Components.Schemas["CallbackPayload"] = cbPayload
	doc.Components.Schemas["WebhookPayload"] = hookPayload
	doc.Components.Schemas["EncodingHeader"] = encPayload
	doc.Components.Schemas["Unused"] = &openapi3.SchemaRef{Value: openapi3.NewObjectSchema()}

	cb := openapi3.NewCallback(openapi3.WithCallback("{$url}", &openapi3.PathItem{
		Post: pruneJSONOp("CallbackPayload"),
	}))
	keep := pruneJSONOp("KeepPayload")
	keep.Callbacks = openapi3.Callbacks{"onEvent": {Value: cb}}
	keep.RequestBody = &openapi3.RequestBodyRef{
		Value: &openapi3.RequestBody{
			Content: openapi3.Content{
				"multipart/form-data": {
					Schema: &openapi3.SchemaRef{Value: openapi3.NewObjectSchema()},
					Encoding: openapi3.Encodings{
						"file": {
							Headers: openapi3.Headers{
								"X-Meta": {
									Value: &openapi3.Header{
										Parameter: openapi3.Parameter{
											Schema: &openapi3.SchemaRef{Ref: "#/components/schemas/EncodingHeader"},
										},
									},
								},
							},
						},
					},
				},
			},
		},
	}
	doc.Components.Schemas["KeepPayload"] = &openapi3.SchemaRef{Value: openapi3.NewObjectSchema()}
	doc.Paths.Set("/keep", &openapi3.PathItem{Post: keep})
	doc.Webhooks = map[string]*openapi3.PathItem{
		"onFile": {Post: pruneJSONOp("WebhookPayload")},
	}

	pruneUnusedSchemas(doc)

	require.NotNil(t, doc.Components.Schemas["CallbackPayload"])
	require.NotNil(t, doc.Components.Schemas["WebhookPayload"])
	require.NotNil(t, doc.Components.Schemas["EncodingHeader"])
	require.NotNil(t, doc.Components.Schemas["KeepPayload"])
	require.Nil(t, doc.Components.Schemas["Unused"])
}

func TestPruneUnusedSchemas_RecursiveSchemaAndCallback(t *testing.T) {
	doc := pruneTestDoc()

	node := &openapi3.Schema{Type: &openapi3.Types{"object"}}
	node.Properties = openapi3.Schemas{
		"children": {
			Value: &openapi3.Schema{
				Type:  &openapi3.Types{"array"},
				Items: &openapi3.SchemaRef{Ref: "#/components/schemas/Node", Value: node},
			},
		},
	}
	doc.Components.Schemas["Node"] = &openapi3.SchemaRef{Value: node}
	doc.Components.Schemas["Unused"] = &openapi3.SchemaRef{Value: openapi3.NewObjectSchema()}
	doc.Paths.Set("/tree", &openapi3.PathItem{Get: pruneJSONOp("Node")})

	cb := openapi3.NewCallback()
	cbOp := pruneJSONOp("Node")
	cbOp.Callbacks = openapi3.Callbacks{"again": {Value: cb}}
	cb.Set("{$url}", &openapi3.PathItem{Post: cbOp})
	doc.Paths.Value("/tree").Get.Callbacks = openapi3.Callbacks{"on": {Value: cb}}

	pruneUnusedSchemas(doc)

	require.NotNil(t, doc.Components.Schemas["Node"])
	require.Nil(t, doc.Components.Schemas["Unused"])
}

func TestPruneUnusedSchemas_FollowsContentSchemaAndDefs(t *testing.T) {
	doc := pruneTestDoc()
	wrapper := &openapi3.Schema{Type: &openapi3.Types{"object"}}
	wrapper.ContentSchema = &openapi3.SchemaRef{Ref: "#/components/schemas/ContentTarget"}
	wrapper.Defs = openapi3.Schemas{
		"Local": {Ref: "#/components/schemas/DefsTarget"},
	}
	doc.Components.Schemas["Wrapper"] = &openapi3.SchemaRef{Value: wrapper}
	doc.Components.Schemas["ContentTarget"] = &openapi3.SchemaRef{Value: openapi3.NewObjectSchema()}
	doc.Components.Schemas["DefsTarget"] = &openapi3.SchemaRef{Value: openapi3.NewStringSchema()}
	doc.Components.Schemas["Unused"] = &openapi3.SchemaRef{Value: openapi3.NewObjectSchema()}
	doc.Paths.Set("/w", &openapi3.PathItem{Get: pruneJSONOp("Wrapper")})

	pruneUnusedSchemas(doc)

	require.NotNil(t, doc.Components.Schemas["Wrapper"])
	require.NotNil(t, doc.Components.Schemas["ContentTarget"])
	require.NotNil(t, doc.Components.Schemas["DefsTarget"])
	require.Nil(t, doc.Components.Schemas["Unused"])
}

func TestPruneUnusedSchemas_ContentSchemaAndDefsCycles(t *testing.T) {
	doc := pruneTestDoc()
	wrapper := &openapi3.Schema{Type: &openapi3.Types{"object"}}
	node := &openapi3.Schema{Type: &openapi3.Types{"object"}}
	wrapper.ContentSchema = &openapi3.SchemaRef{Ref: "#/components/schemas/Node", Value: node}
	node.ContentSchema = &openapi3.SchemaRef{Ref: "#/components/schemas/Wrapper", Value: wrapper}
	node.Defs = openapi3.Schemas{
		"self": {Ref: "#/components/schemas/Node", Value: node},
		"wrap": {Ref: "#/components/schemas/Wrapper", Value: wrapper},
	}
	doc.Components.Schemas["Wrapper"] = &openapi3.SchemaRef{Value: wrapper}
	doc.Components.Schemas["Node"] = &openapi3.SchemaRef{Value: node}
	doc.Components.Schemas["Unused"] = &openapi3.SchemaRef{Value: openapi3.NewObjectSchema()}
	doc.Paths.Set("/w", &openapi3.PathItem{Get: pruneJSONOp("Wrapper")})

	pruneUnusedSchemas(doc)

	require.NotNil(t, doc.Components.Schemas["Wrapper"])
	require.NotNil(t, doc.Components.Schemas["Node"])
	require.Nil(t, doc.Components.Schemas["Unused"])
}

func TestPruneUnusedSchemas_NestedPropertyPercentEncodedOnce(t *testing.T) {
	t.Parallel()
	doc := pruneTestDoc()
	inner := openapi3.NewObjectSchema()
	payload := &openapi3.Schema{Type: &openapi3.Types{"object"}}
	payload.Properties = openapi3.Schemas{
		"a%20b": {
			Value: &openapi3.Schema{
				AllOf: openapi3.SchemaRefs{
					{Ref: "#/components/schemas/Inner"},
				},
			},
		},
	}
	doc.Components.Schemas["Payload"] = &openapi3.SchemaRef{Value: payload}
	doc.Components.Schemas["Inner"] = &openapi3.SchemaRef{Value: inner}
	doc.Components.Schemas["Unused"] = &openapi3.SchemaRef{Value: openapi3.NewObjectSchema()}

	op := &openapi3.Operation{Responses: openapi3.NewResponses()}
	desc := "OK"
	nested := &openapi3.SchemaRef{Ref: "#/components/schemas/Payload/properties/a%2520b"}
	op.Responses.Set("200", &openapi3.ResponseRef{
		Value: &openapi3.Response{
			Description: &desc,
			Content: openapi3.Content{
				"application/json": &openapi3.MediaType{Schema: nested},
			},
		},
	})
	doc.Paths.Set("/keep", &openapi3.PathItem{Get: op})

	pruneUnusedSchemas(doc)

	require.NotNil(t, nested.Value)
	require.Equal(t, payload.Properties["a%20b"].Value, nested.Value)
	require.NotNil(t, doc.Components.Schemas["Payload"])
	require.NotNil(t, doc.Components.Schemas["Inner"])
	require.Nil(t, doc.Components.Schemas["Unused"])
}

func TestPruneUnusedSchemas_CyclicHeaderViaEncoding(t *testing.T) {
	t.Parallel()
	doc := pruneTestDoc()
	headerSchema := openapi3.NewStringSchema()
	mediaSchema := openapi3.NewObjectSchema()
	doc.Components.Schemas["HeaderSchema"] = &openapi3.SchemaRef{Value: headerSchema}
	doc.Components.Schemas["MediaSchema"] = &openapi3.SchemaRef{Value: mediaSchema}
	doc.Components.Schemas["Unused"] = &openapi3.SchemaRef{Value: openapi3.NewObjectSchema()}

	header := &openapi3.Header{}
	mt := &openapi3.MediaType{
		Schema: &openapi3.SchemaRef{Ref: "#/components/schemas/MediaSchema"},
		Encoding: openapi3.Encodings{
			"file": {
				Headers: openapi3.Headers{
					"X-Self": {Value: header},
				},
			},
		},
	}
	header.Parameter = openapi3.Parameter{
		Schema: &openapi3.SchemaRef{Ref: "#/components/schemas/HeaderSchema"},
		Content: openapi3.Content{
			"application/json": mt,
		},
	}

	desc := "OK"
	keep := &openapi3.Operation{Responses: openapi3.NewResponses()}
	keep.Responses.Set("200", &openapi3.ResponseRef{
		Value: &openapi3.Response{
			Description: &desc,
			Headers: openapi3.Headers{
				"X-Self": {Value: header},
			},
		},
	})
	doc.Paths.Set("/keep", &openapi3.PathItem{Get: keep})
	doc.Paths.Set("/legacy", &openapi3.PathItem{Get: pruneJSONOp("Unused")})

	exclude, err := compileRoutePatterns([]string{"/legacy"})
	require.NoError(t, err)
	require.True(t, filterDocumentPaths(doc, nil, exclude))
	pruneUnusedSchemas(doc)

	require.Nil(t, doc.Paths.Value("/legacy"))
	require.NotNil(t, doc.Components.Schemas["HeaderSchema"])
	require.NotNil(t, doc.Components.Schemas["MediaSchema"])
	require.Nil(t, doc.Components.Schemas["Unused"])
}

func TestPruneUnusedSchemas_URIEscapedSchemaName(t *testing.T) {
	doc := pruneTestDoc()
	doc.Components.Schemas["My Payload"] = &openapi3.SchemaRef{Value: openapi3.NewObjectSchema()}
	doc.Components.Schemas["Unused"] = &openapi3.SchemaRef{Value: openapi3.NewObjectSchema()}
	op := &openapi3.Operation{Responses: openapi3.NewResponses()}
	desc := "OK"
	op.Responses.Set("200", &openapi3.ResponseRef{
		Value: &openapi3.Response{
			Description: &desc,
			Content: openapi3.Content{
				"application/json": &openapi3.MediaType{
					Schema: &openapi3.SchemaRef{Ref: "#/components/schemas/My%20Payload"},
				},
			},
		},
	})
	doc.Paths.Set("/keep", &openapi3.PathItem{Get: op})

	pruneUnusedSchemas(doc)

	require.NotNil(t, doc.Components.Schemas["My Payload"])
	require.Nil(t, doc.Components.Schemas["Unused"])
}

func pruneTestDoc() *openapi3.T {
	return &openapi3.T{
		OpenAPI: Version303,
		Info:    &openapi3.Info{Title: "API", Version: "1.0.0"},
		Paths:   openapi3.NewPaths(),
		Components: &openapi3.Components{
			Schemas: make(openapi3.Schemas),
		},
	}
}

func pruneJSONOp(schemaName string) *openapi3.Operation {
	desc := "OK"
	op := &openapi3.Operation{Responses: openapi3.NewResponses()}
	op.Responses.Set("200", &openapi3.ResponseRef{
		Value: &openapi3.Response{
			Description: &desc,
			Content: openapi3.Content{
				"application/json": &openapi3.MediaType{
					Schema: &openapi3.SchemaRef{Ref: "#/components/schemas/" + schemaName},
				},
			},
		},
	})
	return op
}

func TestPruneUnusedSecuritySchemes(t *testing.T) {
	doc := &openapi3.T{
		Paths: openapi3.NewPaths(),
		Components: &openapi3.Components{
			SecuritySchemes: openapi3.SecuritySchemes{
				"bearerAuth": {Value: &openapi3.SecurityScheme{Type: "http", Scheme: "bearer"}},
				"apiKeyAuth": {Value: &openapi3.SecurityScheme{Type: "apiKey", In: "header", Name: "X-Api-Key"}},
			},
		},
	}
	item := &openapi3.PathItem{}
	sec := openapi3.SecurityRequirements{{"bearerAuth": []string{}}}
	item.Get = &openapi3.Operation{Security: &sec, Responses: openapi3.NewResponses()}
	doc.Paths.Set("/secret", item)

	pruneUnusedSecuritySchemes(doc)
	require.Contains(t, doc.Components.SecuritySchemes, "bearerAuth")
	require.NotContains(t, doc.Components.SecuritySchemes, "apiKeyAuth")
}

func TestPruneUnusedSecuritySchemes_WebhooksCallbacksAndAliases(t *testing.T) {
	t.Parallel()
	webhookSec := openapi3.SecurityRequirements{{"hookAuth": []string{}}}
	callbackSec := openapi3.SecurityRequirements{{"cbAuth": []string{}}}
	compCbSec := openapi3.SecurityRequirements{{"compCbAuth": []string{}}}
	cb := openapi3.NewCallback(openapi3.WithCallback("{$url}", &openapi3.PathItem{
		Post: &openapi3.Operation{Security: &callbackSec, Responses: openapi3.NewResponses()},
	}))
	compCb := openapi3.NewCallback(openapi3.WithCallback("{$url}", &openapi3.PathItem{
		Post: &openapi3.Operation{Security: &compCbSec, Responses: openapi3.NewResponses()},
	}))
	doc := &openapi3.T{
		Paths: openapi3.NewPaths(),
		Webhooks: map[string]*openapi3.PathItem{
			"onFile": {Post: &openapi3.Operation{Security: &webhookSec, Responses: openapi3.NewResponses()}},
		},
		Components: &openapi3.Components{
			SecuritySchemes: openapi3.SecuritySchemes{
				"hookAuth":    {Value: &openapi3.SecurityScheme{Type: "http", Scheme: "bearer"}},
				"cbAuth":      {Value: &openapi3.SecurityScheme{Type: "apiKey", In: "header", Name: "X-Cb"}},
				"compCbAuth":  {Value: &openapi3.SecurityScheme{Type: "apiKey", In: "header", Name: "X-Comp"}},
				"realBearer":  {Value: &openapi3.SecurityScheme{Type: "http", Scheme: "bearer"}},
				"aliasBearer": {Ref: "#%2Fcomponents%2FsecuritySchemes%2FrealBearer"},
				"unusedAuth":  {Value: &openapi3.SecurityScheme{Type: "apiKey", In: "query", Name: "k"}},
			},
			Callbacks: openapi3.Callbacks{"compHook": {Value: compCb}},
		},
	}
	pathSec := openapi3.SecurityRequirements{{"aliasBearer": []string{}}}
	keep := &openapi3.Operation{Security: &pathSec, Responses: openapi3.NewResponses()}
	keep.Callbacks = openapi3.Callbacks{"onEvent": {Value: cb}}
	doc.Paths.Set("/keep", &openapi3.PathItem{Get: keep})

	pruneUnusedSchemas(doc)
	require.Contains(t, doc.Components.SecuritySchemes, "hookAuth")
	require.Contains(t, doc.Components.SecuritySchemes, "cbAuth")
	require.Contains(t, doc.Components.SecuritySchemes, "compCbAuth")
	require.Contains(t, doc.Components.SecuritySchemes, "aliasBearer")
	require.Contains(t, doc.Components.SecuritySchemes, "realBearer")
	require.NotContains(t, doc.Components.SecuritySchemes, "unusedAuth")
}

func TestPruneUnusedSecuritySchemes_KeepsEnclosingSchemeForNestedPointer(t *testing.T) {
	t.Parallel()
	nestedSec := openapi3.SecurityRequirements{{"alias": []string{}}}
	doc := &openapi3.T{
		Paths: openapi3.NewPaths(),
		Components: &openapi3.Components{
			SecuritySchemes: openapi3.SecuritySchemes{
				"container": {Value: &openapi3.SecurityScheme{Type: "http", Scheme: "bearer"}},
				"outer":     {Ref: "#/components/securitySchemes/container/x-auth"},
				"alias":     {Ref: "#/components/securitySchemes/outer"},
				"unused":    {Value: &openapi3.SecurityScheme{Type: "http", Scheme: "basic"}},
			},
		},
	}
	doc.Paths.Set("/secret", &openapi3.PathItem{
		Get: &openapi3.Operation{Security: &nestedSec, Responses: openapi3.NewResponses()},
	})

	pruneUnusedSecuritySchemes(doc)
	require.Contains(t, doc.Components.SecuritySchemes, "alias")
	require.Contains(t, doc.Components.SecuritySchemes, "outer")
	require.Contains(t, doc.Components.SecuritySchemes, "container")
	require.NotContains(t, doc.Components.SecuritySchemes, "unused")
}

func TestPruneUnusedSecuritySchemes_FollowsNestedPointerRefToTarget(t *testing.T) {
	t.Parallel()
	nestedSec := openapi3.SecurityRequirements{{"alias": []string{}}}
	doc := &openapi3.T{
		Paths: openapi3.NewPaths(),
		Components: &openapi3.Components{
			SecuritySchemes: openapi3.SecuritySchemes{
				"container": {Value: &openapi3.SecurityScheme{
					Type:   "http",
					Scheme: "bearer",
					Extensions: map[string]any{
						"x-auth": map[string]any{"$ref": "#/components/securitySchemes/target"},
					},
				}},
				"alias":  {Ref: "#/components/securitySchemes/container/x-auth"},
				"target": {Value: &openapi3.SecurityScheme{Type: "http", Scheme: "bearer"}},
				"unused": {Value: &openapi3.SecurityScheme{Type: "http", Scheme: "basic"}},
			},
		},
	}
	doc.Paths.Set("/secret", &openapi3.PathItem{
		Get: &openapi3.Operation{Security: &nestedSec, Responses: openapi3.NewResponses()},
	})

	pruneUnusedSecuritySchemes(doc)
	require.Contains(t, doc.Components.SecuritySchemes, "alias")
	require.Contains(t, doc.Components.SecuritySchemes, "container")
	require.Contains(t, doc.Components.SecuritySchemes, "target")
	require.NotContains(t, doc.Components.SecuritySchemes, "unused")
}

func TestPruneUnusedSecuritySchemes_NestedPointerRefCycle(t *testing.T) {
	t.Parallel()
	nestedSec := openapi3.SecurityRequirements{{"alias": []string{}}}
	doc := &openapi3.T{
		Paths: openapi3.NewPaths(),
		Components: &openapi3.Components{
			SecuritySchemes: openapi3.SecuritySchemes{
				"container": {Value: &openapi3.SecurityScheme{
					Type:   "http",
					Scheme: "bearer",
					Extensions: map[string]any{
						"x-auth": map[string]any{"$ref": "#/components/securitySchemes/alias"},
					},
				}},
				"alias": {Ref: "#/components/securitySchemes/container/x-auth"},
			},
		},
	}
	doc.Paths.Set("/secret", &openapi3.PathItem{
		Get: &openapi3.Operation{Security: &nestedSec, Responses: openapi3.NewResponses()},
	})

	pruneUnusedSecuritySchemes(doc)
	require.Contains(t, doc.Components.SecuritySchemes, "alias")
	require.Contains(t, doc.Components.SecuritySchemes, "container")
}
