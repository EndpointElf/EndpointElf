// Package openapi turns extracted HTTP routes into OpenAPI 3 documents
// and merges them with existing specs while preserving hand-edited fields.
package openapi

import (
	"fmt"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/getkin/kin-openapi/openapi3"
)

// GenerateOptions controls extraction, merge, and the operation cap.
// MaxOperations 0 means unlimited (backwards compatible with Generate).
type GenerateOptions struct {
	Extract       extract.Options
	BaseFilename  string
	MaxOperations int
}

// GenerateResult is the document produced by GenerateWithOptions plus cap metadata.
type GenerateResult struct {
	Document          *openapi3.T
	TotalOperations   int
	EmittedOperations int
	Truncated         bool
}

// Generate extracts routes from sourceDirs and returns an OpenAPI document.
// If baseFilename is not empty, hand-edited fields from that document are kept.
// Operation emission is unlimited (MaxOperations: 0).
func Generate(sourceDirs []string, opts extract.Options, baseFilename string) (*openapi3.T, error) {
	res, err := GenerateWithOptions(sourceDirs, GenerateOptions{
		Extract:      opts,
		BaseFilename: baseFilename,
	})
	if err != nil {
		return nil, err
	}
	return res.Document, nil
}

// GenerateWithOptions extracts routes and optionally caps the number of emitted
// OpenAPI operations. Cap application happens after route sorting and
// canonical path deduplication.
func GenerateWithOptions(sourceDirs []string, opts GenerateOptions) (GenerateResult, error) {
	spec, err := extract.Extract(sourceDirs, opts.Extract)
	if err != nil {
		return GenerateResult{}, err
	}
	res := FromSpecWithOptions(spec, opts.MaxOperations)
	if opts.BaseFilename == "" {
		return res, nil
	}
	base, err := OpenDocument(opts.BaseFilename)
	if err != nil {
		return GenerateResult{}, fmt.Errorf("opening base document: %w", err)
	}
	res.Document = MergePreserving(base, res.Document)
	return res, nil
}

// GenerateFile extracts routes and writes the OpenAPI document to outputFilename.
// Operation emission is unlimited (MaxOperations: 0).
func GenerateFile(sourceDirs []string, opts extract.Options, baseFilename, outputFilename string) (*openapi3.T, error) {
	res, err := GenerateFileWithOptions(sourceDirs, GenerateOptions{
		Extract:      opts,
		BaseFilename: baseFilename,
	}, outputFilename)
	if err != nil {
		return nil, err
	}
	return res.Document, nil
}

// GenerateFileWithOptions extracts routes, optionally caps operations, and
// writes the OpenAPI document to outputFilename.
func GenerateFileWithOptions(sourceDirs []string, opts GenerateOptions, outputFilename string) (GenerateResult, error) {
	res, err := GenerateWithOptions(sourceDirs, opts)
	if err != nil {
		return GenerateResult{}, err
	}
	if err := WriteDocument(res.Document, outputFilename); err != nil {
		return GenerateResult{}, err
	}
	return res, nil
}
