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
