package openapi

import (
	"fmt"
	"io"
	"os"

	"github.com/getkin/kin-openapi/openapi3"
)

// OpenDocument loads an OpenAPI document from a YAML or JSON file.
func OpenDocument(filename string) (*openapi3.T, error) {
	fd, err := os.Open(filename)
	if err != nil {
		return nil, fmt.Errorf("opening %s: %w", filename, err)
	}
	defer fd.Close()
	return FromReader(fd)
}

// FromReader loads an OpenAPI document from r.
func FromReader(r io.Reader) (*openapi3.T, error) {
	loader := openapi3.NewLoader()
	loader.IsExternalRefsAllowed = true
	doc, err := loader.LoadFromIoReader(r)
	if err != nil {
		return nil, fmt.Errorf("reading openapi document: %w", err)
	}
	return doc, nil
}

func emptyDocument() *openapi3.T {
	return &openapi3.T{
		OpenAPI: Version303,
		Info: &openapi3.Info{
			Title:   "API",
			Version: "1.0.0",
		},
		Paths: openapi3.NewPaths(),
		Components: &openapi3.Components{
			Schemas: make(openapi3.Schemas),
		},
	}
}
