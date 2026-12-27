package openapi

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/stretchr/testify/require"
)

func TestFilterSecondaryPaths(t *testing.T) {
	loader := openapi3.NewLoader()

	primary, err := loader.LoadFromFile(filepath.Join("testdata", "filter", "primary.yaml"))
	require.NoError(t, err)

	secondary, err := loader.LoadFromFile(filepath.Join("testdata", "filter", "secondary.yaml"))
	require.NoError(t, err)

	// Run the filter function
	filtered, err := FilterSecondaryPaths(primary, secondary)
	require.NoError(t, err)

	// Verify the results
	tests := []struct {
		name        string
		path        string
		shouldExist bool
	}{
		{
			name:        "should keep existing path /users",
			path:        "/users",
			shouldExist: true,
		},
		{
			name:        "should keep existing path /products",
			path:        "/products",
			shouldExist: true,
		},
		{
			name:        "should remove non-existing path /orders",
			path:        "/orders",
			shouldExist: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pathItem := filtered.Paths.Find(tt.path)
			require.Equal(t, tt.shouldExist, pathItem != nil, "path existence mismatch for %s", tt.path)
		})
	}

	// Additional verification
	t.Run("filtered should maintain secondary implementations", func(t *testing.T) {
		usersPath := filtered.Paths.Find("/users")
		require.NotNil(t, usersPath)
		require.Contains(t, usersPath.Get.Summary, "secondary",
			"should maintain secondary implementation details")
	})

	// Test error cases
	t.Run("nil documents", func(t *testing.T) {
		_, err := FilterSecondaryPaths(nil, secondary)
		require.Error(t, err, "should error with nil primary")

		_, err = FilterSecondaryPaths(primary, nil)
		require.Error(t, err, "should error with nil secondary")
	})
}

func TestFilterSecondaryPaths_ConflictingSecurityScheme(t *testing.T) {
	primary := newSchemeDoc("apiKeyAuth", "X-Primary", "/items", true)
	secondary := newSchemeDoc("apiKeyAuth", "X-Secondary", "/items", true)
	_, err := FilterSecondaryPaths(primary, secondary)
	require.Error(t, err)
	require.Contains(t, err.Error(), "apiKeyAuth")

	unused := newSchemeDoc("apiKeyAuth", "X-Secondary", "/items", false)
	filtered, err := FilterSecondaryPaths(primary, unused)
	require.NoError(t, err)
	require.NotNil(t, filtered)
	if _, ok := filtered.Components.SecuritySchemes["apiKeyAuth"]; ok {
		require.Equal(t, "X-Primary", filtered.Components.SecuritySchemes["apiKeyAuth"].Value.Name)
	}

	compat := newSchemeDoc("apiKeyAuth", "X-Primary", "/items", true)
	filtered, err = FilterSecondaryPaths(primary, compat)
	require.NoError(t, err)
	require.NotNil(t, filtered.Paths.Find("/items").Get.Security)
}

func newSchemeDoc(name, header, path string, reference bool) *openapi3.T {
	doc := &openapi3.T{
		OpenAPI: "3.0.3",
		Info:    &openapi3.Info{Title: "t", Version: "1"},
		Paths:   openapi3.NewPaths(),
		Components: &openapi3.Components{
			SecuritySchemes: openapi3.SecuritySchemes{
				name: &openapi3.SecuritySchemeRef{
					Value: &openapi3.SecurityScheme{Type: "apiKey", In: "header", Name: header},
				},
			},
		},
	}
	op := &openapi3.Operation{
		Responses: openapi3.NewResponses(),
	}
	desc := "OK"
	op.Responses.Set("200", &openapi3.ResponseRef{Value: &openapi3.Response{Description: &desc}})
	if reference {
		op.Security = openapi3.NewSecurityRequirements().With(openapi3.SecurityRequirement{name: []string{}})
	}
	doc.Paths.Set(path, &openapi3.PathItem{Get: op})
	return doc
}

// TestFilterSecondaryPathsWithRealFiles tests the function with actual files
func TestFilterSecondaryPathsWithRealFiles(t *testing.T) {
	// Skip if files don't exist
	if _, err := os.Stat("testdata/primary.yaml"); os.IsNotExist(err) {
		t.Skip("testdata/primary.yaml not found, skipping real file test")
	}

	loader := openapi3.NewLoader()

	primary, err := loader.LoadFromFile("testdata/primary.yaml")
	require.NoError(t, err)

	secondary, err := loader.LoadFromFile("testdata/secondary.yaml")
	require.NoError(t, err)

	filtered, err := FilterSecondaryPaths(primary, secondary)
	require.NoError(t, err)

	// Verify that the number of paths in filtered is less than or equal to primary
	require.LessOrEqual(t, len(filtered.Paths.Map()), len(primary.Paths.Map()),
		"filtered should not have more paths than primary")
}
