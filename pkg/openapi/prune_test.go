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

func TestSchemaNameFromRef(t *testing.T) {
	require.Equal(t, "Envelope", schemaNameFromRef("#/components/schemas/Envelope"))
	require.Equal(t, "Envelope", schemaNameFromRef("#/components/schemas/Envelope/properties/item"))
	require.Equal(t, "Foo/Bar", schemaNameFromRef("#/components/schemas/Foo~1Bar"))
	require.Equal(t, "Tilde~Name", schemaNameFromRef("#/components/schemas/Tilde~0Name"))
	require.Equal(t, "", schemaNameFromRef("#/components/responses/X"))
	require.Equal(t, "", schemaNameFromRef(""))
	require.Equal(t, "", schemaNameFromRef("#/components/schemas/"))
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

	got := resolveNestedSchema(envelope, "properties/item")
	require.Equal(t, item, got)
	require.Nil(t, resolveNestedSchema(envelope, "properties/missing"))
	require.Equal(t, envelope, resolveNestedSchema(envelope, ""))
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

func TestPruneUnusedSecuritySchemes_RetainsAliasTargets(t *testing.T) {
	doc := &openapi3.T{
		Paths: openapi3.NewPaths(),
		Components: &openapi3.Components{
			SecuritySchemes: openapi3.SecuritySchemes{
				"alias":      {Ref: "#/components/securitySchemes/bearerAuth"},
				"bearerAuth": {Value: &openapi3.SecurityScheme{Type: "http", Scheme: "bearer"}},
				"apiKeyAuth": {Value: &openapi3.SecurityScheme{Type: "apiKey", In: "header", Name: "X-Api-Key"}},
			},
		},
	}
	item := &openapi3.PathItem{}
	sec := openapi3.SecurityRequirements{{"alias": []string{}}}
	item.Get = &openapi3.Operation{Security: &sec, Responses: openapi3.NewResponses()}
	doc.Paths.Set("/secret", item)

	pruneUnusedSecuritySchemes(doc)
	require.Contains(t, doc.Components.SecuritySchemes, "alias")
	require.Contains(t, doc.Components.SecuritySchemes, "bearerAuth", "target used only through an alias must be kept")
	require.NotContains(t, doc.Components.SecuritySchemes, "apiKeyAuth")
}
