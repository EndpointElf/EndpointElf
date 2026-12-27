package openapi

import (
	"net/http"
	"sort"
	"testing"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/getkin/kin-openapi/openapi3"
	"github.com/stretchr/testify/require"
)

func TestMergePreserving_IncompatibleSecuritySchemeRenamesGenerated(t *testing.T) {
	ok := []extract.Response{{Status: http.StatusOK}}
	base := FromSpec(&extract.Spec{
		Title: "api",
		Routes: []extract.Route{
			{
				Method: http.MethodGet, Path: "/base", Responses: ok,
				Security: []extract.SecurityRequirement{{"apiKeyAuth": {}}},
			},
		},
		SecuritySchemes: []extract.SecurityScheme{
			{Name: "apiKeyAuth", Type: "apiKey", In: "header", HeaderName: "X-Old"},
		},
	})
	generated := FromSpec(&extract.Spec{
		Title: "api",
		Routes: []extract.Route{
			{
				Method: http.MethodGet, Path: "/base", Responses: ok,
				Security: []extract.SecurityRequirement{{"apiKeyAuth": {}}},
			},
			{
				Method: http.MethodGet, Path: "/gen", Responses: ok,
				Security: []extract.SecurityRequirement{{"apiKeyAuth": {}}},
			},
		},
		SecuritySchemes: []extract.SecurityScheme{
			{Name: "apiKeyAuth", Type: "apiKey", In: "header", HeaderName: "X-Api-Key"},
		},
	})
	baseName := base.Components.SecuritySchemes["apiKeyAuth"].Value.Name
	genKeys := schemeNames(generated)

	merged := MergePreserving(base, generated)

	require.Equal(t, "X-Old", merged.Components.SecuritySchemes["apiKeyAuth"].Value.Name)
	require.Contains(t, merged.Components.SecuritySchemes, "apiKeyAuth2")
	require.Equal(t, "X-Api-Key", merged.Components.SecuritySchemes["apiKeyAuth2"].Value.Name)

	baseOp := merged.Paths.Find("/base").Get
	require.NotNil(t, baseOp.Security)
	require.Contains(t, (*baseOp.Security)[0], "apiKeyAuth")
	require.NotContains(t, (*baseOp.Security)[0], "apiKeyAuth2")

	genOp := merged.Paths.Find("/gen").Get
	require.NotNil(t, genOp.Security)
	require.Contains(t, (*genOp.Security)[0], "apiKeyAuth2")
	require.NotContains(t, (*genOp.Security)[0], "apiKeyAuth")

	require.Equal(t, baseName, base.Components.SecuritySchemes["apiKeyAuth"].Value.Name)
	require.Equal(t, genKeys, schemeNames(generated))
	require.NotContains(t, generated.Components.SecuritySchemes, "apiKeyAuth2")
}

func TestMergePreserving_CompatibleSecuritySchemeKeepsName(t *testing.T) {
	ok := []extract.Response{{Status: http.StatusOK}}
	spec := &extract.Spec{
		Title: "api",
		Routes: []extract.Route{
			{
				Method: http.MethodGet, Path: "/items", Responses: ok,
				Security: []extract.SecurityRequirement{{"apiKeyAuth": {}}},
			},
		},
		SecuritySchemes: []extract.SecurityScheme{
			{Name: "apiKeyAuth", Type: "apiKey", In: "header", HeaderName: "X-Api-Key"},
		},
	}
	base := FromSpec(spec)
	generated := FromSpec(spec)
	merged := MergePreserving(base, generated)
	require.Contains(t, merged.Components.SecuritySchemes, "apiKeyAuth")
	require.NotContains(t, merged.Components.SecuritySchemes, "apiKeyAuth2")
	require.Equal(t, "X-Api-Key", merged.Components.SecuritySchemes["apiKeyAuth"].Value.Name)
}

func TestMergePreserving_InheritedDocumentSecurityNotOverridden(t *testing.T) {
	ok := []extract.Response{{Status: http.StatusOK}}
	base := FromSpec(&extract.Spec{
		Title:   "api",
		Routes:  []extract.Route{{Method: http.MethodGet, Path: "/items", Responses: ok}},
		Version: "1.0.0",
	})
	base.Security = openapi3.SecurityRequirements{{"bearerAuth": []string{}}}
	base.Components.SecuritySchemes["bearerAuth"] = &openapi3.SecuritySchemeRef{
		Value: &openapi3.SecurityScheme{Type: "http", Scheme: "bearer"},
	}
	require.Nil(t, base.Paths.Find("/items").Get.Security)

	generated := FromSpec(&extract.Spec{
		Title: "api",
		Routes: []extract.Route{
			{
				Method: http.MethodGet, Path: "/items",
				Responses: []extract.Response{{Status: http.StatusOK}, {Status: http.StatusUnauthorized}},
				Security:  []extract.SecurityRequirement{{"bearerAuth": {}}},
			},
			{
				Method: http.MethodGet, Path: "/only-gen",
				Responses: []extract.Response{{Status: http.StatusOK}, {Status: http.StatusUnauthorized}},
				Security:  []extract.SecurityRequirement{{"apiKeyAuth": {}}},
			},
		},
		SecuritySchemes: []extract.SecurityScheme{
			{Name: "bearerAuth", Type: "http", Scheme: "bearer"},
			{Name: "apiKeyAuth", Type: "apiKey", In: "header", HeaderName: "X-Api-Key"},
		},
	})

	merged := MergePreserving(base, generated)
	require.Nil(t, merged.Paths.Find("/items").Get.Security, "inherited document security must stay unset on the operation")
	require.Equal(t, base.Security, merged.Security)
	onlyGen := merged.Paths.Find("/only-gen").Get
	require.NotNil(t, onlyGen.Security)
	require.Contains(t, (*onlyGen.Security)[0], "apiKeyAuth")
}

func TestMergePreserving_NoDocumentSecurityAppliesGenerated(t *testing.T) {
	ok := []extract.Response{{Status: http.StatusOK}}
	base := FromSpec(&extract.Spec{
		Title:  "api",
		Routes: []extract.Route{{Method: http.MethodGet, Path: "/items", Responses: ok}},
	})
	require.Nil(t, base.Paths.Find("/items").Get.Security)
	require.Empty(t, base.Security)

	generated := FromSpec(&extract.Spec{
		Title: "api",
		Routes: []extract.Route{
			{
				Method: http.MethodGet, Path: "/items",
				Responses: []extract.Response{{Status: http.StatusOK}, {Status: http.StatusUnauthorized}},
				Security:  []extract.SecurityRequirement{{"bearerAuth": {}}},
			},
		},
		SecuritySchemes: []extract.SecurityScheme{
			{Name: "bearerAuth", Type: "http", Scheme: "bearer"},
		},
	})

	merged := MergePreserving(base, generated)
	op := merged.Paths.Find("/items").Get
	require.NotNil(t, op.Security)
	require.Contains(t, (*op.Security)[0], "bearerAuth")
}

func TestMergePreserving_ExplicitBaseOperationSecurityWins(t *testing.T) {
	ok := []extract.Response{{Status: http.StatusOK}}
	base := FromSpec(&extract.Spec{
		Title: "api",
		Routes: []extract.Route{
			{
				Method: http.MethodGet, Path: "/items", Responses: ok,
				Security: []extract.SecurityRequirement{{"oauth2": {}}},
			},
		},
		SecuritySchemes: []extract.SecurityScheme{
			{Name: "oauth2", Type: "oauth2"},
		},
	})
	generated := FromSpec(&extract.Spec{
		Title: "api",
		Routes: []extract.Route{
			{
				Method: http.MethodGet, Path: "/items",
				Responses: []extract.Response{{Status: http.StatusOK}, {Status: http.StatusUnauthorized}},
				Security:  []extract.SecurityRequirement{{"bearerAuth": {}}},
			},
		},
		SecuritySchemes: []extract.SecurityScheme{
			{Name: "bearerAuth", Type: "http", Scheme: "bearer"},
		},
	})

	merged := MergePreserving(base, generated)
	op := merged.Paths.Find("/items").Get
	require.NotNil(t, op.Security)
	require.Contains(t, (*op.Security)[0], "oauth2")
	require.NotContains(t, (*op.Security)[0], "bearerAuth")
}

func schemeNames(doc *openapi3.T) []string {
	if doc == nil || doc.Components == nil {
		return nil
	}
	var names []string
	for n := range doc.Components.SecuritySchemes {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}
