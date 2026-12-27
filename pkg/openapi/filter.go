package openapi

import (
	"fmt"

	"github.com/getkin/kin-openapi/openapi3"
)

// FilterSecondaryPaths takes two OpenAPI documents and filters the secondary document
// to only include paths that exist in the primary document. This ensures that any
// additional routes in the secondary document are removed.
func FilterSecondaryPaths(primary, secondary *openapi3.T) (*openapi3.T, error) {
	if primary == nil || secondary == nil {
		return nil, fmt.Errorf("both primary and secondary documents must be non-nil")
	}

	// Create a new filtered document based on the secondary
	filtered := &openapi3.T{
		OpenAPI: primary.OpenAPI,
		Info:    primary.Info,
		Servers: primary.Servers,
		Components: &openapi3.Components{
			Schemas:         make(map[string]*openapi3.SchemaRef),
			SecuritySchemes: make(openapi3.SecuritySchemes),
		},
		Security:     primary.Security,
		Tags:         primary.Tags,
		ExternalDocs: primary.ExternalDocs,
		Paths:        openapi3.NewPaths(),
	}

	// Copy schemas from primary to filtered
	if primary.Components != nil && primary.Components.Schemas != nil {
		for schemaName, schema := range primary.Components.Schemas {
			filtered.Components.Schemas[schemaName] = schema
		}
	}

	// Add schemas from secondary to filtered, if not already present
	if secondary.Components != nil && secondary.Components.Schemas != nil {
		for schemaName, schema := range secondary.Components.Schemas {
			if _, exists := filtered.Components.Schemas[schemaName]; !exists {
				filtered.Components.Schemas[schemaName] = schema
			}
		}
	}

	if primary.Components != nil && primary.Components.SecuritySchemes != nil {
		for name, scheme := range primary.Components.SecuritySchemes {
			filtered.Components.SecuritySchemes[name] = scheme
		}
	}
	if secondary.Components != nil && secondary.Components.SecuritySchemes != nil {
		for name, scheme := range secondary.Components.SecuritySchemes {
			if _, exists := filtered.Components.SecuritySchemes[name]; !exists {
				filtered.Components.SecuritySchemes[name] = scheme
			}
		}
	}

	// Only keep paths from secondary that exist in primary
	if primary.Paths != nil && secondary.Paths != nil {
		primaryPaths := primary.Paths.Map()
		secondaryPaths := secondary.Paths.Map()

		for primaryPath := range primaryPaths {
			if secondaryPath, exists := secondaryPaths[primaryPath]; exists {
				// If the path exists in both documents, copy it from secondary to filtered
				filtered.Paths.Set(primaryPath, secondaryPath)
			}
		}
	}

	pruneUnusedSecuritySchemes(filtered)

	// // Validate the resulting document // TODO(adam):
	// if err := filtered.Validate(context.Background()); err != nil {
	// 	return nil, fmt.Errorf("validation failed for filtered document: %w", err)
	// }

	return filtered, nil
}
