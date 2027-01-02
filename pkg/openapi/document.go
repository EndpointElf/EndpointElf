package openapi

import (
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
	"gopkg.in/yaml.v3"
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
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, fmt.Errorf("reading openapi document: %w", err)
	}
	if err := rejectSwagger20Document(data); err != nil {
		return nil, err
	}
	loader := openapi3.NewLoader()
	loader.IsExternalRefsAllowed = true
	doc, err := loader.LoadFromData(data)
	if err != nil {
		return nil, fmt.Errorf("reading openapi document: %w", err)
	}
	return doc, nil
}

// rejectSwagger20Document fails when data is a Swagger 2.0 document, identified
// by a root-level swagger: 2.0 field (YAML or JSON, quoted or unquoted). Nested
// "swagger" keys in descriptions, examples, or other data are ignored.
func rejectSwagger20Document(data []byte) error {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil
	}
	n := yamlRootMapping(&doc)
	if n == nil {
		return nil
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		key := n.Content[i]
		if key.Kind != yaml.ScalarNode || key.Value != "swagger" {
			continue
		}
		if isSwagger20Scalar(n.Content[i+1]) {
			return fmt.Errorf("base document is Swagger 2.0; convert it to OpenAPI 3 first (for example with swagger2openapi)")
		}
	}
	return nil
}

func yamlRootMapping(n *yaml.Node) *yaml.Node {
	if n == nil {
		return nil
	}
	if n.Kind == yaml.DocumentNode {
		if len(n.Content) == 0 {
			return nil
		}
		n = n.Content[0]
	}
	if n.Kind != yaml.MappingNode {
		return nil
	}
	return n
}

func isSwagger20Scalar(n *yaml.Node) bool {
	if n == nil || n.Kind != yaml.ScalarNode {
		return false
	}
	s := strings.TrimSpace(n.Value)
	if s == "2.0" {
		return true
	}
	// Unquoted YAML 2.0 is a float; yaml.v3 may store the value as "2.0" or "2".
	f, err := strconv.ParseFloat(s, 64)
	return err == nil && f == 2.0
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
