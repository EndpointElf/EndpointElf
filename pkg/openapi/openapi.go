// Package openapi turns extracted HTTP routes into OpenAPI 3 documents
// and merges them with existing specs while preserving hand-edited fields.
package openapi

import (
	"fmt"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/getkin/kin-openapi/openapi3"
)

// Generate extracts routes from sourceDirs and returns an OpenAPI document.
// If baseFilename is not empty, hand-edited fields from that document are kept.
func Generate(sourceDirs []string, opts extract.Options, baseFilename string) (*openapi3.T, error) {
	spec, err := extract.Extract(sourceDirs, opts)
	if err != nil {
		return nil, err
	}
	generated := FromSpec(spec)
	if baseFilename == "" {
		return generated, nil
	}
	base, err := OpenDocument(baseFilename)
	if err != nil {
		return nil, fmt.Errorf("opening base document: %w", err)
	}
	return MergePreserving(base, generated), nil
}

// GenerateFile extracts routes and writes the OpenAPI document to outputFilename.
func GenerateFile(sourceDirs []string, opts extract.Options, baseFilename, outputFilename string) (*openapi3.T, error) {
	doc, err := Generate(sourceDirs, opts, baseFilename)
	if err != nil {
		return nil, err
	}
	if err := WriteDocument(doc, outputFilename); err != nil {
		return nil, err
	}
	return doc, nil
}
