package openapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
	"gopkg.in/yaml.v3"
)

// WriteDocument writes doc to filename as stable, human-readable YAML.
func WriteDocument(doc *openapi3.T, filename string) error {
	if doc == nil {
		return fmt.Errorf("nil openapi document")
	}
	data, err := MarshalYAML(doc)
	if err != nil {
		return err
	}
	dir := filepath.Dir(filename)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("creating %s: %w", dir, err)
		}
	}
	// OpenAPI documents are shared artifacts; 0644 matches typical spec checkouts.
	if err := os.WriteFile(filename, data, 0o644); err != nil { //nolint:gosec
		return fmt.Errorf("writing %s: %w", filename, err)
	}
	return nil
}

// MarshalYAML renders an OpenAPI document with stable key order.
func MarshalYAML(doc *openapi3.T) ([]byte, error) {
	if err := checkUnrepresentableEnumNumbers(doc); err != nil {
		return nil, err
	}
	node := documentNode(doc)
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(node); err != nil {
		return nil, fmt.Errorf("encoding yaml: %w", err)
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func documentNode(doc *openapi3.T) *yaml.Node {
	n := mapping()
	put(n, "openapi", scalar(firstNonEmpty(doc.OpenAPI, Version303)))
	if doc.Info != nil {
		put(n, "info", infoNode(doc.Info))
	}
	if len(doc.Servers) > 0 {
		put(n, "servers", serversNode(doc.Servers))
	}
	if len(doc.Tags) > 0 {
		put(n, "tags", tagsNode(doc.Tags))
	}
	if len(doc.Security) > 0 {
		put(n, "security", securityNode(doc.Security))
	}
	put(n, "paths", pathsNode(doc.Paths))
	if doc.Components != nil && !componentsEmpty(doc.Components) {
		put(n, "components", componentsNode(doc.Components))
	}
	if doc.ExternalDocs != nil {
		put(n, "externalDocs", externalDocsNode(doc.ExternalDocs))
	}
	return n
}

func infoNode(info *openapi3.Info) *yaml.Node {
	n := mapping()
	if info.Title != "" {
		put(n, "title", scalar(info.Title))
	}
	if info.Description != "" {
		put(n, "description", scalar(info.Description))
	}
	if info.TermsOfService != "" {
		put(n, "termsOfService", scalar(info.TermsOfService))
	}
	if info.Contact != nil {
		c := mapping()
		if info.Contact.Name != "" {
			put(c, "name", scalar(info.Contact.Name))
		}
		if info.Contact.URL != "" {
			put(c, "url", scalar(info.Contact.URL))
		}
		if info.Contact.Email != "" {
			put(c, "email", scalar(info.Contact.Email))
		}
		if len(c.Content) > 0 {
			put(n, "contact", c)
		}
	}
	if info.License != nil {
		l := mapping()
		if info.License.Name != "" {
			put(l, "name", scalar(info.License.Name))
		}
		if info.License.URL != "" {
			put(l, "url", scalar(info.License.URL))
		}
		if len(l.Content) > 0 {
			put(n, "license", l)
		}
	}
	if info.Version != "" {
		put(n, "version", scalar(info.Version))
	}
	return n
}

func serversNode(servers openapi3.Servers) *yaml.Node {
	seq := sequence()
	for _, s := range servers {
		if s == nil {
			continue
		}
		seq.Content = append(seq.Content, serverNode(s))
	}
	return seq
}

func serverNode(s *openapi3.Server) *yaml.Node {
	item := mapping()
	if s == nil {
		return item
	}
	if s.URL != "" {
		put(item, "url", scalar(s.URL))
	}
	if s.Description != "" {
		put(item, "description", scalar(s.Description))
	}
	if len(s.Variables) > 0 {
		putSortedMap(item, "variables", keysOf(s.Variables), func(k string) *yaml.Node {
			return serverVariableNode(s.Variables[k])
		})
	}
	return item
}

func serverVariableNode(v *openapi3.ServerVariable) *yaml.Node {
	n := mapping()
	if v == nil {
		return n
	}
	put(n, "default", scalar(v.Default))
	if len(v.Enum) > 0 {
		seq := sequence()
		for _, e := range v.Enum {
			seq.Content = append(seq.Content, scalar(e))
		}
		put(n, "enum", seq)
	}
	if v.Description != "" {
		put(n, "description", scalar(v.Description))
	}
	return n
}

func tagsNode(tags openapi3.Tags) *yaml.Node {
	seq := sequence()
	for _, t := range tags {
		if t == nil {
			continue
		}
		item := mapping()
		if t.Name != "" {
			put(item, "name", scalar(t.Name))
		}
		if t.Description != "" {
			put(item, "description", scalar(t.Description))
		}
		seq.Content = append(seq.Content, item)
	}
	return seq
}

func securityNode(reqs openapi3.SecurityRequirements) *yaml.Node {
	seq := sequence()
	for _, req := range reqs {
		item := mapping()
		keys := make([]string, 0, len(req))
		for k := range req {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			scopes := sequence()
			for _, s := range req[k] {
				scopes.Content = append(scopes.Content, scalar(s))
			}
			put(item, k, scopes)
		}
		seq.Content = append(seq.Content, item)
	}
	return seq
}

func pathsNode(paths *openapi3.Paths) *yaml.Node {
	n := mapping()
	if paths == nil {
		return n
	}
	keys := make([]string, 0, paths.Len())
	for k := range paths.Map() {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		put(n, k, pathItemNode(paths.Value(k)))
	}
	return n
}

func pathItemNode(item *openapi3.PathItem) *yaml.Node {
	n := mapping()
	if item == nil {
		return n
	}
	if item.Summary != "" {
		put(n, "summary", scalar(item.Summary))
	}
	if item.Description != "" {
		put(n, "description", scalar(item.Description))
	}
	if len(item.Parameters) > 0 {
		put(n, "parameters", parametersNode(item.Parameters))
	}
	// OpenAPI 3.0 PathItem fields. CONNECT is not in the spec; addRoute
	// warns and omits it so it is not silently dropped here.
	for _, method := range []string{"get", "put", "post", "delete", "options", "head", "patch", "trace"} {
		if op := item.GetOperation(strings.ToUpper(method)); op != nil {
			put(n, method, operationNode(op))
		}
	}
	return n
}

func operationNode(op *openapi3.Operation) *yaml.Node {
	n := mapping()
	if len(op.Tags) > 0 {
		tags := sequence()
		for _, t := range op.Tags {
			tags.Content = append(tags.Content, scalar(t))
		}
		put(n, "tags", tags)
	}
	if op.Summary != "" {
		put(n, "summary", scalar(op.Summary))
	}
	if op.Description != "" {
		put(n, "description", scalar(op.Description))
	}
	if op.ExternalDocs != nil {
		put(n, "externalDocs", externalDocsNode(op.ExternalDocs))
	}
	if op.OperationID != "" {
		put(n, "operationId", scalar(op.OperationID))
	}
	if len(op.Parameters) > 0 {
		put(n, "parameters", parametersNode(op.Parameters))
	}
	if op.RequestBody != nil {
		put(n, "requestBody", requestBodyNode(op.RequestBody))
	}
	if op.Responses != nil && op.Responses.Len() > 0 {
		put(n, "responses", responsesNode(op.Responses))
	}
	if len(op.Callbacks) > 0 {
		putSortedMap(n, "callbacks", keysOf(op.Callbacks), func(k string) *yaml.Node {
			return callbackRefNode(op.Callbacks[k])
		})
	}
	if op.Deprecated {
		put(n, "deprecated", boolNode(true))
	}
	if op.Security != nil {
		put(n, "security", securityNode(*op.Security))
	}
	if op.Servers != nil && len(*op.Servers) > 0 {
		put(n, "servers", serversNode(*op.Servers))
	}
	return n
}

func parametersNode(params openapi3.Parameters) *yaml.Node {
	seq := sequence()
	for _, p := range params {
		seq.Content = append(seq.Content, parameterNode(p))
	}
	return seq
}

func parameterNode(ref *openapi3.ParameterRef) *yaml.Node {
	if ref == nil {
		return mapping()
	}
	if ref.Ref != "" {
		n := mapping()
		put(n, "$ref", scalar(ref.Ref))
		return n
	}
	p := ref.Value
	if p == nil {
		return mapping()
	}
	n := mapping()
	put(n, "name", scalar(p.Name))
	put(n, "in", scalar(p.In))
	if p.Description != "" {
		put(n, "description", scalar(p.Description))
	}
	if p.Required {
		put(n, "required", boolNode(true))
	}
	if p.Deprecated {
		put(n, "deprecated", boolNode(true))
	}
	if p.AllowEmptyValue {
		put(n, "allowEmptyValue", boolNode(true))
	}
	if p.Style != "" {
		put(n, "style", scalar(p.Style))
	}
	if p.Explode != nil {
		put(n, "explode", boolNode(*p.Explode))
	}
	if p.AllowReserved {
		put(n, "allowReserved", boolNode(true))
	}
	if p.Schema != nil {
		put(n, "schema", schemaRefNode(p.Schema))
	}
	if len(p.Content) > 0 {
		put(n, "content", contentNode(p.Content))
	}
	if p.Example != nil {
		put(n, "example", anyNode(p.Example))
	}
	if len(p.Examples) > 0 {
		putSortedMap(n, "examples", keysOf(p.Examples), func(k string) *yaml.Node {
			return exampleRefNode(p.Examples[k])
		})
	}
	return n
}

func requestBodyNode(ref *openapi3.RequestBodyRef) *yaml.Node {
	if ref == nil {
		return mapping()
	}
	if ref.Ref != "" {
		n := mapping()
		put(n, "$ref", scalar(ref.Ref))
		return n
	}
	b := ref.Value
	if b == nil {
		return mapping()
	}
	n := mapping()
	if b.Description != "" {
		put(n, "description", scalar(b.Description))
	}
	if b.Required {
		put(n, "required", boolNode(true))
	}
	if len(b.Content) > 0 {
		put(n, "content", contentNode(b.Content))
	}
	return n
}

func responsesNode(resps *openapi3.Responses) *yaml.Node {
	n := mapping()
	keys := make([]string, 0, resps.Len())
	for k := range resps.Map() {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		return statusSortKey(keys[i]) < statusSortKey(keys[j])
	})
	for _, k := range keys {
		put(n, k, responseRefNode(resps.Value(k)))
	}
	return n
}

func statusSortKey(s string) int {
	if s == "default" {
		return 9999
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return 5000
	}
	return n
}

func responseRefNode(ref *openapi3.ResponseRef) *yaml.Node {
	if ref == nil {
		return mapping()
	}
	if ref.Ref != "" {
		n := mapping()
		put(n, "$ref", scalar(ref.Ref))
		return n
	}
	r := ref.Value
	if r == nil {
		return mapping()
	}
	n := mapping()
	if r.Description != nil {
		put(n, "description", scalar(*r.Description))
	}
	if len(r.Headers) > 0 {
		headers := mapping()
		keys := make([]string, 0, len(r.Headers))
		for k := range r.Headers {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			headers.Content = append(headers.Content, scalar(k), headerRefNode(r.Headers[k]))
		}
		put(n, "headers", headers)
	}
	if len(r.Content) > 0 {
		put(n, "content", contentNode(r.Content))
	}
	if len(r.Links) > 0 {
		putSortedMap(n, "links", keysOf(r.Links), func(k string) *yaml.Node {
			return linkRefNode(r.Links[k])
		})
	}
	return n
}

func headerRefNode(ref *openapi3.HeaderRef) *yaml.Node {
	if ref == nil {
		return mapping()
	}
	if ref.Ref != "" {
		n := mapping()
		put(n, "$ref", scalar(ref.Ref))
		return n
	}
	n := mapping()
	if ref.Value == nil {
		return n
	}
	h := ref.Value
	if h.Description != "" {
		put(n, "description", scalar(h.Description))
	}
	if h.Required {
		put(n, "required", boolNode(true))
	}
	if h.Deprecated {
		put(n, "deprecated", boolNode(true))
	}
	if h.Style != "" {
		put(n, "style", scalar(h.Style))
	}
	if h.Explode != nil {
		put(n, "explode", boolNode(*h.Explode))
	}
	if h.Schema != nil {
		put(n, "schema", schemaRefNode(h.Schema))
	}
	if len(h.Content) > 0 {
		put(n, "content", contentNode(h.Content))
	}
	if h.Example != nil {
		put(n, "example", anyNode(h.Example))
	}
	if len(h.Examples) > 0 {
		putSortedMap(n, "examples", keysOf(h.Examples), func(k string) *yaml.Node {
			return exampleRefNode(h.Examples[k])
		})
	}
	return n
}

func contentNode(content openapi3.Content) *yaml.Node {
	n := mapping()
	keys := make([]string, 0, len(content))
	for k := range content {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		mt := content[k]
		item := mapping()
		if mt != nil && mt.Schema != nil {
			put(item, "schema", schemaRefNode(mt.Schema))
		}
		if mt != nil && mt.Example != nil {
			put(item, "example", anyNode(mt.Example))
		}
		if mt != nil && len(mt.Examples) > 0 {
			putSortedMap(item, "examples", keysOf(mt.Examples), func(ek string) *yaml.Node {
				return exampleRefNode(mt.Examples[ek])
			})
		}
		put(n, k, item)
	}
	return n
}

func schemaRefNode(ref *openapi3.SchemaRef) *yaml.Node {
	if ref == nil {
		return mapping()
	}
	if ref.Ref != "" {
		n := mapping()
		put(n, "$ref", scalar(ref.Ref))
		return n
	}
	return schemaNode(ref.Value)
}

func schemaNode(s *openapi3.Schema) *yaml.Node {
	n := mapping()
	if s == nil {
		return n
	}
	if s.Title != "" {
		put(n, "title", scalar(s.Title))
	}
	if s.Type != nil && len(*s.Type) > 0 {
		if len(*s.Type) == 1 {
			put(n, "type", scalar((*s.Type)[0]))
		} else {
			seq := sequence()
			for _, t := range *s.Type {
				seq.Content = append(seq.Content, scalar(t))
			}
			put(n, "type", seq)
		}
	}
	if s.Format != "" {
		put(n, "format", scalar(s.Format))
	}
	if s.Description != "" {
		put(n, "description", scalar(s.Description))
	}
	if len(s.Enum) > 0 {
		put(n, "enum", enumNode(s.Enum))
	}
	if s.Pattern != "" {
		put(n, "pattern", scalar(s.Pattern))
	}
	if s.MinLength > 0 {
		put(n, "minLength", uintNode(s.MinLength))
	}
	if s.MaxLength != nil {
		put(n, "maxLength", uintNode(*s.MaxLength))
	}
	if s.MultipleOf != nil {
		put(n, "multipleOf", floatNode(*s.MultipleOf))
	}
	if s.Min != nil {
		put(n, "minimum", floatNode(*s.Min))
	}
	if nmin := exclusiveBoundNode(s.ExclusiveMin); nmin != nil {
		put(n, "exclusiveMinimum", nmin)
	}
	if s.Max != nil {
		put(n, "maximum", floatNode(*s.Max))
	}
	if nmax := exclusiveBoundNode(s.ExclusiveMax); nmax != nil {
		put(n, "exclusiveMaximum", nmax)
	}
	if s.Nullable {
		put(n, "nullable", boolNode(true))
	}
	if s.Example != nil {
		put(n, "example", anyNode(s.Example))
	}
	if s.MinItems > 0 {
		put(n, "minItems", uintNode(s.MinItems))
	}
	if s.MaxItems != nil {
		put(n, "maxItems", uintNode(*s.MaxItems))
	}
	if s.UniqueItems {
		put(n, "uniqueItems", boolNode(true))
	}
	if s.Items != nil {
		put(n, "items", schemaRefNode(s.Items))
	}
	if s.MinProps > 0 {
		put(n, "minProperties", uintNode(s.MinProps))
	}
	if s.MaxProps != nil {
		put(n, "maxProperties", uintNode(*s.MaxProps))
	}
	if len(s.Properties) > 0 {
		props := mapping()
		keys := make([]string, 0, len(s.Properties))
		for k := range s.Properties {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			props.Content = append(props.Content, scalar(k), schemaRefNode(s.Properties[k]))
		}
		put(n, "properties", props)
	}
	if len(s.Required) > 0 {
		req := sequence()
		for _, r := range s.Required {
			req.Content = append(req.Content, scalar(r))
		}
		put(n, "required", req)
	}
	if s.AdditionalProperties.Schema != nil {
		put(n, "additionalProperties", schemaRefNode(s.AdditionalProperties.Schema))
	} else if s.AdditionalProperties.Has != nil {
		put(n, "additionalProperties", boolNode(*s.AdditionalProperties.Has))
	}
	if len(s.AllOf) > 0 {
		put(n, "allOf", schemaRefsNode(s.AllOf))
	}
	if len(s.AnyOf) > 0 {
		put(n, "anyOf", schemaRefsNode(s.AnyOf))
	}
	if len(s.OneOf) > 0 {
		put(n, "oneOf", schemaRefsNode(s.OneOf))
	}
	if s.Not != nil {
		put(n, "not", schemaRefNode(s.Not))
	}
	return n
}

func schemaRefsNode(refs openapi3.SchemaRefs) *yaml.Node {
	seq := sequence()
	for _, r := range refs {
		seq.Content = append(seq.Content, schemaRefNode(r))
	}
	return seq
}

func enumNode(values []any) *yaml.Node {
	seq := sequence()
	for _, v := range values {
		seq.Content = append(seq.Content, enumValueNode(v))
	}
	return seq
}

func enumValueNode(v any) *yaml.Node {
	if v == nil {
		return nullNode()
	}
	switch x := v.(type) {
	case string:
		return scalar(x)
	case bool:
		return boolNode(x)
	case float64:
		return floatNode(x)
	case float32:
		return floatNode(float64(x))
	case int:
		return intNode(int64(x))
	case int8:
		return intNode(int64(x))
	case int16:
		return intNode(int64(x))
	case int32:
		return intNode(int64(x))
	case int64:
		return intNode(x)
	case uint:
		return uintNode(uint64(x))
	case uint8:
		return uintNode(uint64(x))
	case uint16:
		return uintNode(uint64(x))
	case uint32:
		return uintNode(uint64(x))
	case uint64:
		return uintNode(x)
	case json.Number:
		lit := x.String()
		if jsonIntegerLiteral(lit) {
			if yamlIntegerInRange(lit) {
				return yamlInt(lit)
			}
			// yaml.v3 cannot decode !!int outside MinInt64..MaxUint64
			// ("cannot decode !!float ... as a !!int"). Tag as !!float
			// with the original digits when that is a finite float64 so
			// reload succeeds as a number. MarshalYAML rejects integers
			// that cannot be parsed as a finite float64 before encoding.
			return yamlFloatLiteral(lit)
		}
		if f, err := x.Float64(); err == nil {
			return floatNode(f)
		}
		return scalar(lit)
	default:
		return anyNode(v)
	}
}

func nullNode() *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!null", Value: "null"}
}

func exclusiveBoundNode(eb openapi3.ExclusiveBound) *yaml.Node {
	if eb.Value != nil {
		return floatNode(*eb.Value)
	}
	if eb.Bool != nil {
		return boolNode(*eb.Bool)
	}
	return nil
}

func floatNode(v float64) *yaml.Node {
	if !math.IsNaN(v) && !math.IsInf(v, 0) && v == float64(int64(v)) {
		return intNode(int64(v))
	}
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!float", Value: strconv.FormatFloat(v, 'g', -1, 64)}
}

func intNode(v int64) *yaml.Node {
	return yamlInt(strconv.FormatInt(v, 10))
}

func uintNode(v uint64) *yaml.Node {
	return yamlInt(strconv.FormatUint(v, 10))
}

func yamlInt(s string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: s}
}

func yamlFloatLiteral(s string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!float", Value: s}
}

func jsonIntegerLiteral(s string) bool {
	if s == "" {
		return false
	}
	i := 0
	if s[0] == '-' {
		if len(s) == 1 {
			return false
		}
		i = 1
	}
	for ; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// yamlIntegerInRange reports whether s is an integer literal yaml.v3 can
// decode as !!int (MinInt64..MaxUint64, including leading zeros).
func yamlIntegerInRange(s string) bool {
	if s == "" {
		return false
	}
	if s[0] == '-' {
		_, err := strconv.ParseInt(s, 10, 64)
		return err == nil
	}
	_, err := strconv.ParseUint(s, 10, 64)
	return err == nil
}

// checkUnrepresentableEnumNumbers reports whether any serialized enum value
// is a json.Number integer outside MinInt64..MaxUint64 that is not a finite
// float64. yaml.v3 cannot decode those literals as !!float.
func checkUnrepresentableEnumNumbers(doc *openapi3.T) error {
	if doc == nil {
		return nil
	}
	seen := make(map[*openapi3.Schema]struct{})
	seenCB := make(map[*openapi3.Callback]struct{})
	var err error
	visit := func(s *openapi3.Schema) {
		if err != nil || s == nil {
			return
		}
		for _, v := range s.Enum {
			if e := unrepresentableEnumNumber(v); e != nil {
				err = e
				return
			}
		}
	}
	if doc.Components != nil {
		for _, ref := range doc.Components.Schemas {
			walkSchemaRefEnums(ref, seen, visit)
		}
		for _, ref := range doc.Components.Parameters {
			walkParameterEnums(ref, seen, visit)
		}
		for _, ref := range doc.Components.Headers {
			walkHeaderEnums(ref, seen, visit)
		}
		for _, ref := range doc.Components.RequestBodies {
			walkRequestBodyEnums(ref, seen, visit)
		}
		for _, ref := range doc.Components.Responses {
			walkResponseEnums(ref, seen, visit)
		}
		for _, ref := range doc.Components.Callbacks {
			walkCallbackRefEnums(ref, seen, seenCB, visit)
		}
	}
	if doc.Paths != nil {
		for _, item := range doc.Paths.Map() {
			walkPathItemEnums(item, seen, seenCB, visit)
		}
	}
	for _, item := range doc.Webhooks {
		walkPathItemEnums(item, seen, seenCB, visit)
	}
	return err
}

func unrepresentableEnumNumber(v any) error {
	n, ok := v.(json.Number)
	if !ok {
		return nil
	}
	lit := n.String()
	if !jsonIntegerLiteral(lit) || yamlIntegerInRange(lit) {
		return nil
	}
	f, err := strconv.ParseFloat(lit, 64)
	if err == nil && !math.IsInf(f, 0) && !math.IsNaN(f) {
		return nil
	}
	if err == nil {
		err = strconv.ErrRange
	}
	return fmt.Errorf("cannot encode enum integer %s as YAML: %w", lit, err)
}

func walkPathItemEnums(item *openapi3.PathItem, seen map[*openapi3.Schema]struct{}, seenCB map[*openapi3.Callback]struct{}, visit func(*openapi3.Schema)) {
	if item == nil {
		return
	}
	for _, p := range item.Parameters {
		walkParameterEnums(p, seen, visit)
	}
	for _, method := range []string{"get", "put", "post", "delete", "options", "head", "patch", "trace"} {
		walkOperationEnums(item.GetOperation(strings.ToUpper(method)), seen, seenCB, visit)
	}
}

func walkOperationEnums(op *openapi3.Operation, seen map[*openapi3.Schema]struct{}, seenCB map[*openapi3.Callback]struct{}, visit func(*openapi3.Schema)) {
	if op == nil {
		return
	}
	for _, p := range op.Parameters {
		walkParameterEnums(p, seen, visit)
	}
	walkRequestBodyEnums(op.RequestBody, seen, visit)
	if op.Responses != nil {
		for _, r := range op.Responses.Map() {
			walkResponseEnums(r, seen, visit)
		}
	}
	for _, ref := range op.Callbacks {
		walkCallbackRefEnums(ref, seen, seenCB, visit)
	}
}

func walkCallbackRefEnums(ref *openapi3.CallbackRef, seen map[*openapi3.Schema]struct{}, seenCB map[*openapi3.Callback]struct{}, visit func(*openapi3.Schema)) {
	if ref == nil || ref.Ref != "" || ref.Value == nil {
		return
	}
	walkCallbackEnums(ref.Value, seen, seenCB, visit)
}

func walkCallbackEnums(cb *openapi3.Callback, seen map[*openapi3.Schema]struct{}, seenCB map[*openapi3.Callback]struct{}, visit func(*openapi3.Schema)) {
	if cb == nil {
		return
	}
	if _, ok := seenCB[cb]; ok {
		return
	}
	seenCB[cb] = struct{}{}
	for _, item := range cb.Map() {
		if item != nil && item.Ref != "" {
			continue
		}
		walkPathItemEnums(item, seen, seenCB, visit)
	}
}

func walkParameterEnums(ref *openapi3.ParameterRef, seen map[*openapi3.Schema]struct{}, visit func(*openapi3.Schema)) {
	if ref == nil || ref.Ref != "" || ref.Value == nil {
		return
	}
	walkSchemaRefEnums(ref.Value.Schema, seen, visit)
	walkContentEnums(ref.Value.Content, seen, visit)
}

func walkRequestBodyEnums(ref *openapi3.RequestBodyRef, seen map[*openapi3.Schema]struct{}, visit func(*openapi3.Schema)) {
	if ref == nil || ref.Ref != "" || ref.Value == nil {
		return
	}
	walkContentEnums(ref.Value.Content, seen, visit)
}

func walkResponseEnums(ref *openapi3.ResponseRef, seen map[*openapi3.Schema]struct{}, visit func(*openapi3.Schema)) {
	if ref == nil || ref.Ref != "" || ref.Value == nil {
		return
	}
	walkContentEnums(ref.Value.Content, seen, visit)
	for _, h := range ref.Value.Headers {
		walkHeaderEnums(h, seen, visit)
	}
}

func walkHeaderEnums(ref *openapi3.HeaderRef, seen map[*openapi3.Schema]struct{}, visit func(*openapi3.Schema)) {
	if ref == nil || ref.Ref != "" || ref.Value == nil {
		return
	}
	walkSchemaRefEnums(ref.Value.Schema, seen, visit)
	walkContentEnums(ref.Value.Content, seen, visit)
}

func walkContentEnums(content openapi3.Content, seen map[*openapi3.Schema]struct{}, visit func(*openapi3.Schema)) {
	for _, mt := range content {
		if mt != nil {
			walkSchemaRefEnums(mt.Schema, seen, visit)
		}
	}
}

func walkSchemaRefEnums(ref *openapi3.SchemaRef, seen map[*openapi3.Schema]struct{}, visit func(*openapi3.Schema)) {
	if ref == nil || ref.Ref != "" || ref.Value == nil {
		return
	}
	walkSchemaEnums(ref.Value, seen, visit)
}

func walkSchemaEnums(s *openapi3.Schema, seen map[*openapi3.Schema]struct{}, visit func(*openapi3.Schema)) {
	if s == nil {
		return
	}
	if _, ok := seen[s]; ok {
		return
	}
	seen[s] = struct{}{}
	visit(s)
	walkSchemaRefEnums(s.Items, seen, visit)
	walkSchemaRefEnums(s.Not, seen, visit)
	for _, r := range s.AllOf {
		walkSchemaRefEnums(r, seen, visit)
	}
	for _, r := range s.AnyOf {
		walkSchemaRefEnums(r, seen, visit)
	}
	for _, r := range s.OneOf {
		walkSchemaRefEnums(r, seen, visit)
	}
	for _, r := range s.Properties {
		walkSchemaRefEnums(r, seen, visit)
	}
	if s.AdditionalProperties.Schema != nil {
		walkSchemaRefEnums(s.AdditionalProperties.Schema, seen, visit)
	}
}

func componentsNode(c *openapi3.Components) *yaml.Node {
	n := mapping()
	putSortedMap(n, "schemas", keysOf(c.Schemas), func(k string) *yaml.Node {
		return schemaRefNode(c.Schemas[k])
	})
	putSortedMap(n, "responses", keysOf(c.Responses), func(k string) *yaml.Node {
		return responseRefNode(c.Responses[k])
	})
	putSortedMap(n, "parameters", keysOf(c.Parameters), func(k string) *yaml.Node {
		return parameterNode(c.Parameters[k])
	})
	putSortedMap(n, "examples", keysOf(c.Examples), func(k string) *yaml.Node {
		return exampleRefNode(c.Examples[k])
	})
	putSortedMap(n, "requestBodies", keysOf(c.RequestBodies), func(k string) *yaml.Node {
		return requestBodyNode(c.RequestBodies[k])
	})
	putSortedMap(n, "headers", keysOf(c.Headers), func(k string) *yaml.Node {
		return headerRefNode(c.Headers[k])
	})
	putSortedMap(n, "securitySchemes", keysOf(c.SecuritySchemes), func(k string) *yaml.Node {
		return securitySchemeNode(c.SecuritySchemes[k])
	})
	putSortedMap(n, "links", keysOf(c.Links), func(k string) *yaml.Node {
		return linkRefNode(c.Links[k])
	})
	putSortedMap(n, "callbacks", keysOf(c.Callbacks), func(k string) *yaml.Node {
		return callbackRefNode(c.Callbacks[k])
	})
	return n
}

func keysOf[M ~map[string]V, V any](m M) []string {
	if len(m) == 0 {
		return nil
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return keys
}

func putSortedMap(n *yaml.Node, key string, keys []string, value func(string) *yaml.Node) {
	if len(keys) == 0 {
		return
	}
	sort.Strings(keys)
	inner := mapping()
	for _, k := range keys {
		inner.Content = append(inner.Content, scalar(k), value(k))
	}
	put(n, key, inner)
}

func exampleRefNode(ref *openapi3.ExampleRef) *yaml.Node {
	if ref == nil {
		return mapping()
	}
	if ref.Ref != "" {
		n := mapping()
		put(n, "$ref", scalar(ref.Ref))
		return n
	}
	n := mapping()
	if ref.Value == nil {
		return n
	}
	e := ref.Value
	if e.Summary != "" {
		put(n, "summary", scalar(e.Summary))
	}
	if e.Description != "" {
		put(n, "description", scalar(e.Description))
	}
	if e.Value != nil {
		put(n, "value", anyNode(e.Value))
	}
	if e.ExternalValue != "" {
		put(n, "externalValue", scalar(e.ExternalValue))
	}
	return n
}

func linkRefNode(ref *openapi3.LinkRef) *yaml.Node {
	if ref == nil {
		return mapping()
	}
	if ref.Ref != "" {
		n := mapping()
		put(n, "$ref", scalar(ref.Ref))
		return n
	}
	n := mapping()
	if ref.Value == nil {
		return n
	}
	l := ref.Value
	if l.OperationRef != "" {
		put(n, "operationRef", scalar(l.OperationRef))
	}
	if l.OperationID != "" {
		put(n, "operationId", scalar(l.OperationID))
	}
	if l.Description != "" {
		put(n, "description", scalar(l.Description))
	}
	if len(l.Parameters) > 0 {
		putSortedMap(n, "parameters", keysOf(l.Parameters), func(k string) *yaml.Node {
			return anyNode(l.Parameters[k])
		})
	}
	if l.RequestBody != nil {
		put(n, "requestBody", anyNode(l.RequestBody))
	}
	if l.Server != nil {
		put(n, "server", serverNode(l.Server))
	}
	return n
}

func callbackRefNode(ref *openapi3.CallbackRef) *yaml.Node {
	if ref == nil {
		return mapping()
	}
	if ref.Ref != "" {
		n := mapping()
		put(n, "$ref", scalar(ref.Ref))
		return n
	}
	n := mapping()
	if ref.Value == nil {
		return n
	}
	m := ref.Value.Map()
	keys := keysOf(m)
	sort.Strings(keys)
	for _, k := range keys {
		put(n, k, callbackPathItemNode(m[k]))
	}
	return n
}

func callbackPathItemNode(item *openapi3.PathItem) *yaml.Node {
	if item == nil {
		return mapping()
	}
	if item.Ref != "" {
		n := mapping()
		put(n, "$ref", scalar(item.Ref))
		return n
	}
	n := pathItemNode(item)
	if len(item.Servers) > 0 {
		put(n, "servers", serversNode(item.Servers))
	}
	return n
}

func securitySchemeNode(ref *openapi3.SecuritySchemeRef) *yaml.Node {
	n := mapping()
	if ref == nil {
		return n
	}
	if ref.Ref != "" {
		put(n, "$ref", scalar(ref.Ref))
		return n
	}
	if ref.Value == nil {
		return n
	}
	s := ref.Value
	if s.Type != "" {
		put(n, "type", scalar(s.Type))
	}
	if s.Description != "" {
		put(n, "description", scalar(s.Description))
	}
	if s.Name != "" {
		put(n, "name", scalar(s.Name))
	}
	if s.In != "" {
		put(n, "in", scalar(s.In))
	}
	if s.Scheme != "" {
		put(n, "scheme", scalar(s.Scheme))
	}
	if s.BearerFormat != "" {
		put(n, "bearerFormat", scalar(s.BearerFormat))
	}
	if len(s.Extensions) > 0 {
		keys := keysOf(s.Extensions)
		sort.Strings(keys)
		for _, k := range keys {
			put(n, k, anyNode(s.Extensions[k]))
		}
	}
	return n
}

func externalDocsNode(d *openapi3.ExternalDocs) *yaml.Node {
	n := mapping()
	if d.Description != "" {
		put(n, "description", scalar(d.Description))
	}
	if d.URL != "" {
		put(n, "url", scalar(d.URL))
	}
	return n
}

func componentsEmpty(c *openapi3.Components) bool {
	return len(c.Schemas) == 0 && len(c.Responses) == 0 && len(c.Parameters) == 0 &&
		len(c.RequestBodies) == 0 && len(c.Headers) == 0 && len(c.SecuritySchemes) == 0 &&
		len(c.Examples) == 0 && len(c.Links) == 0 && len(c.Callbacks) == 0
}

func mapping() *yaml.Node {
	return &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
}

func sequence() *yaml.Node {
	return &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
}

func scalar(s string) *yaml.Node {
	n := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: s}
	if needsQuotes(s) {
		n.Style = yaml.DoubleQuotedStyle
	}
	return n
}

func boolNode(v bool) *yaml.Node {
	if v {
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: "true"}
	}
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: "false"}
}

func anyNode(v any) *yaml.Node {
	var n yaml.Node
	if err := n.Encode(v); err != nil {
		return scalar(fmt.Sprint(v))
	}
	return &n
}

func put(m *yaml.Node, key string, value *yaml.Node) {
	m.Content = append(m.Content, scalar(key), value)
}

func needsQuotes(s string) bool {
	if s == "" {
		return true
	}
	if s == "true" || s == "false" || s == "null" || s == "yes" || s == "no" {
		return true
	}
	if _, err := strconv.Atoi(s); err == nil {
		return true
	}
	return strings.ContainsAny(s, ":#{}[],&*!|>%@`'")
}
