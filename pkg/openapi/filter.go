package openapi

import (
	"fmt"
	"reflect"
	"sort"

	"github.com/getkin/kin-openapi/openapi3"
)

// FilterSecondaryPaths takes two OpenAPI documents and filters the secondary document
// to only include paths that exist in the primary document. This ensures that any
// additional routes in the secondary document are removed.
//
// Security scheme definitions from primary are kept. Secondary schemes whose
// names are absent from primary are added. If primary and secondary define the
// same scheme name with incompatible Values, and a retained secondary
// operation (operation-level security on a kept path) references that name,
// FilterSecondaryPaths returns an error naming the conflicting scheme. An
// unreferenced conflicting secondary definition is dropped with the primary
// definition kept. Compatible (deep-equal Value) definitions share the name.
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

	if secondary.Components != nil && secondary.Components.SecuritySchemes != nil {
		var conflicts []string
		for name, scheme := range secondary.Components.SecuritySchemes {
			existing, exists := filtered.Components.SecuritySchemes[name]
			if !exists {
				filtered.Components.SecuritySchemes[name] = scheme
				continue
			}
			if securitySchemeDefsCompatible(existing, scheme) {
				continue
			}
			if retainedOperationReferencesScheme(filtered, name) {
				conflicts = append(conflicts, name)
			}
		}
		if len(conflicts) > 0 {
			sort.Strings(conflicts)
			return nil, fmt.Errorf("conflicting security scheme %q", conflicts[0])
		}
	}

	pruneUnusedSecuritySchemes(filtered)

	// // Validate the resulting document // TODO(adam):
	// if err := filtered.Validate(context.Background()); err != nil {
	// 	return nil, fmt.Errorf("validation failed for filtered document: %w", err)
	// }

	return filtered, nil
}

func securitySchemeDefsCompatible(a, b *openapi3.SecuritySchemeRef) bool {
	if a == nil || b == nil {
		return a == b
	}
	if a.Value != nil && b.Value != nil {
		return reflect.DeepEqual(a.Value, b.Value)
	}
	return a.Ref == b.Ref && reflect.DeepEqual(a.Value, b.Value)
}

func retainedOperationReferencesScheme(doc *openapi3.T, name string) bool {
	if doc == nil || doc.Paths == nil || name == "" {
		return false
	}
	for _, item := range doc.Paths.Map() {
		if item == nil {
			continue
		}
		for _, op := range item.Operations() {
			if op == nil || op.Security == nil {
				continue
			}
			for _, req := range *op.Security {
				if _, ok := req[name]; ok {
					return true
				}
			}
		}
	}
	return false
}
