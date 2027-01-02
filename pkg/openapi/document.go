package openapi

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
	"gopkg.in/yaml.v3"
)

var errSwagger20 = fmt.Errorf("base document is Swagger 2.0; convert it to OpenAPI 3 first (for example with swagger2openapi)")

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
	attachPathKeyOrder(doc, pathKeysFromDocumentBytes(data))
	return doc, nil
}

// pathKeysFromDocumentBytes returns paths-object keys in YAML (or JSON-as-YAML)
// source order. kin-openapi Paths.Keys is sorted, so load-time order is stored
// separately and used when merging and serializing.
func pathKeysFromDocumentBytes(data []byte) []string {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil
	}
	root := yamlRootMapping(&doc)
	if root == nil {
		return nil
	}
	fields := resolveYAMLMapping(root, map[*yaml.Node]struct{}{})
	if fields == nil {
		return nil
	}
	return yamlMappingKeysInOrder(fields["paths"])
}

func yamlMappingKeysInOrder(n *yaml.Node) []string {
	n = resolveYAMLAlias(n, nil)
	if n == nil || n.Kind != yaml.MappingNode {
		return nil
	}
	var keys []string
	seen := map[string]struct{}{}
	seenNodes := map[*yaml.Node]struct{}{}
	var walk func(*yaml.Node)
	walk = func(node *yaml.Node) {
		node = resolveYAMLAlias(node, nil)
		if node == nil || node.Kind != yaml.MappingNode {
			return
		}
		if _, ok := seenNodes[node]; ok {
			return
		}
		seenNodes[node] = struct{}{}
		for i := 0; i+1 < len(node.Content); i += 2 {
			key := resolveYAMLAlias(node.Content[i], nil)
			if isYAMLMergeKey(key) {
				walk(node.Content[i+1])
				continue
			}
			if key == nil || key.Kind != yaml.ScalarNode || key.Value == "" {
				continue
			}
			if _, ok := seen[key.Value]; ok {
				continue
			}
			seen[key.Value] = struct{}{}
			keys = append(keys, key.Value)
		}
	}
	walk(n)
	return keys
}

// rejectSwagger20Document fails when data is a Swagger 2.0 document, identified
// by a root-level swagger: 2.0 field. JSON is checked first to match
// kin-openapi's loader, which accepts encodings yaml.v3 rejects (for example
// \/ and surrogate pairs). YAML root merge keys and aliases are resolved;
// nested mappings are not walked.
func rejectSwagger20Document(data []byte) error {
	var root map[string]json.RawMessage
	if err := json.Unmarshal(data, &root); err == nil {
		if root != nil && isSwagger20JSONValue(root["swagger"]) {
			return errSwagger20
		}
		return nil
	}
	return rejectSwagger20YAML(data)
}

func isSwagger20JSONValue(raw json.RawMessage) bool {
	if len(raw) == 0 {
		return false
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return isSwagger20String(s)
	}
	var n float64
	if err := json.Unmarshal(raw, &n); err == nil {
		return n == 2.0
	}
	return false
}

func rejectSwagger20YAML(data []byte) error {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil
	}
	root := yamlRootMapping(&doc)
	if root == nil {
		return nil
	}
	fields := resolveYAMLMapping(root, map[*yaml.Node]struct{}{})
	if fields == nil {
		return nil
	}
	if isSwagger20Scalar(resolveYAMLAlias(fields["swagger"], nil)) {
		return errSwagger20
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
	n = resolveYAMLAlias(n, nil)
	if n == nil || n.Kind != yaml.MappingNode {
		return nil
	}
	return n
}

func resolveYAMLAlias(n *yaml.Node, seen map[*yaml.Node]struct{}) *yaml.Node {
	if seen == nil {
		seen = map[*yaml.Node]struct{}{}
	}
	for n != nil && n.Kind == yaml.AliasNode {
		if _, ok := seen[n]; ok {
			return n
		}
		seen[n] = struct{}{}
		if n.Alias == nil {
			return n
		}
		n = n.Alias
	}
	return n
}

func resolveYAMLMapping(n *yaml.Node, seen map[*yaml.Node]struct{}) map[string]*yaml.Node {
	n = resolveYAMLAlias(n, seen)
	if n == nil || n.Kind != yaml.MappingNode {
		return nil
	}
	if _, ok := seen[n]; ok {
		return nil
	}
	seen[n] = struct{}{}
	defer delete(seen, n)

	out := make(map[string]*yaml.Node)
	var merges []*yaml.Node
	for i := 0; i+1 < len(n.Content); i += 2 {
		key := resolveYAMLAlias(n.Content[i], seen)
		val := n.Content[i+1]
		if isYAMLMergeKey(key) {
			merges = append(merges, val)
			continue
		}
		if key == nil || key.Kind != yaml.ScalarNode {
			continue
		}
		out[key.Value] = val
	}
	for _, m := range merges {
		applyYAMLMerge(out, m, seen)
	}
	return out
}

func isYAMLMergeKey(n *yaml.Node) bool {
	if n == nil || n.Kind != yaml.ScalarNode {
		return false
	}
	return n.Value == "<<" || n.Tag == "!!merge"
}

func applyYAMLMerge(out map[string]*yaml.Node, val *yaml.Node, seen map[*yaml.Node]struct{}) {
	val = resolveYAMLAlias(val, seen)
	if val == nil {
		return
	}
	if val.Kind == yaml.MappingNode {
		for k, v := range resolveYAMLMapping(val, seen) {
			if _, exists := out[k]; !exists {
				out[k] = v
			}
		}
		return
	}
	if val.Kind == yaml.SequenceNode {
		for _, item := range val.Content {
			applyYAMLMerge(out, item, seen)
		}
	}
}

func isSwagger20Scalar(n *yaml.Node) bool {
	if n == nil || n.Kind != yaml.ScalarNode {
		return false
	}
	return isSwagger20String(n.Value)
}

func isSwagger20String(s string) bool {
	s = strings.TrimSpace(s)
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
