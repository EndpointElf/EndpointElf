package openapi

import (
	"github.com/getkin/kin-openapi/openapi3"
)

// DeduplicatePathsAndMethods removes duplicates in paths and methods within an OpenAPI document
func DeduplicatePathsAndMethods(doc *openapi3.T) error {
	if doc.Paths == nil {
		return nil
	}

	// Map to track seen paths and methods
	seenPaths := make(map[string]*openapi3.PathItem)

	for path, pathItem := range doc.Paths.Map() {
		if existingPathItem, exists := seenPaths[path]; exists {
			// Path is duplicated, merge the path items
			dedupPathItems(existingPathItem, pathItem)
		} else {
			// First occurrence, store it
			seenPaths[path] = pathItem
		}
	}

	// Now, reset doc.Paths with deduplicated paths
	deduplicatedPaths := openapi3.NewPaths()
	for path, pathItem := range seenPaths {
		deduplicatedPaths.Set(path, pathItem)
	}
	doc.Paths = deduplicatedPaths

	return nil
}

// dedupPathItems merges two PathItem objects by combining their operations and other fields.
func dedupPathItems(existing, new *openapi3.PathItem) {
	for method, operation := range new.Operations() {
		if existingOperation := existing.GetOperation(method); existingOperation != nil {
			// Merge the operations
			dedupOperations(existingOperation, operation)
		} else {
			// Add the new operation
			existing.SetOperation(method, operation)
		}
	}
}

// dedupOperations merges two operations into one by combining their parameters, request bodies, and other relevant details.
func dedupOperations(existing, new *openapi3.Operation) {
	// Combine summaries and descriptions
	if new.Summary != "" {
		existing.Summary = dedupStrings(existing.Summary, new.Summary)
	}
	if new.Description != "" {
		existing.Description = dedupStrings(existing.Description, new.Description)
	}

	// Combine tags
	existing.Tags = append(existing.Tags, new.Tags...)

	// Combine parameters
	existing.Parameters = dedupParameters(existing.Parameters, new.Parameters)

	// Combine request bodies
	if new.RequestBody != nil {
		if existing.RequestBody == nil {
			existing.RequestBody = new.RequestBody
		} else {
			dedupRequestBodies(existing.RequestBody, new.RequestBody)
		}
	}

	// Combine responses
	existing.Responses = dedupResponses(existing.Responses, new.Responses)

	// Combine other relevant fields as needed
}

// dedupStrings combines two strings, for example by concatenation or selection
func dedupStrings(existing, new string) string {
	// Example: concatenate with a separator, but this can be adjusted
	if existing != "" && new != "" {
		return existing + "; " + new
	}
	if new != "" {
		return new
	}
	return existing
}

// dedupParameters combines two slices of parameters, avoiding duplicates
func dedupParameters(existing, new openapi3.Parameters) openapi3.Parameters {
	paramMap := make(map[string]*openapi3.ParameterRef)

	for _, param := range existing {
		paramMap[param.Value.Name] = param
	}

	for _, param := range new {
		if _, exists := paramMap[param.Value.Name]; !exists {
			paramMap[param.Value.Name] = param
		}
	}

	var merged openapi3.Parameters
	for _, param := range paramMap {
		merged = append(merged, param)
	}

	return merged
}

// dedupRequestBodies combines two request bodies, favoring non-empty fields
func dedupRequestBodies(existing, new *openapi3.RequestBodyRef) {
	if new.Value.Description != "" {
		existing.Value.Description = new.Value.Description
	}
	if new.Value.Content != nil {
		for contentType, mediaType := range new.Value.Content {
			if existing.Value.Content == nil {
				existing.Value.Content = make(map[string]*openapi3.MediaType)
			}
			existing.Value.Content[contentType] = mediaType
		}
	}
}

// dedupResponses combines two response maps, preferring new entries if they overlap
func dedupResponses(existing, new *openapi3.Responses) *openapi3.Responses {
	if new == nil {
		return existing
	}
	if existing == nil {
		existing = &openapi3.Responses{}
	}

	for status, response := range new.Map() { // Use the Map() method to get the underlying map
		existing.Set(status, response) // Use the Set method to add or overwrite responses
	}
	return existing
}
