// Package typespec renders an OpenAPI 3 document as TypeSpec source that uses
// @typespec/http.
//
// Integer schemas without a format become int32; format "int64" becomes int64.
// Number schemas become float64 unless format is "float" or "float32" (float32).
//
// Interface names are unique across models, aliases, the namespace, and other
// interfaces. A collision renames the interface by appending "Routes", then
// "Routes2", and so on; model names are left unchanged.
//
// Every {name} in a route template gets a matching @path parameter. Missing
// path parameters are synthesized as string. A declared path parameter whose
// name does not appear in the template is emitted as @query so the output
// still compiles.
package typespec

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
)

// Stats reports how many operations Marshal emitted as TypeSpec ops versus
// commented out (unsupported HTTP verbs or unrepresentable security).
type Stats struct {
	EmittedOperations int
	OmittedOperations int
}

// Marshal renders doc as deterministic TypeSpec source.
func Marshal(doc *openapi3.T) ([]byte, error) {
	data, _, err := MarshalWithStats(doc)
	return data, err
}

// MarshalWithStats renders doc as TypeSpec source and reports how many
// operations were emitted versus commented out.
func MarshalWithStats(doc *openapi3.T) ([]byte, Stats, error) {
	if doc == nil {
		return nil, Stats{}, fmt.Errorf("nil openapi document")
	}
	g := newGenerator(doc)
	return g.marshal(), g.stats, nil
}

// WriteDocument writes doc to filename as TypeSpec source.
func WriteDocument(doc *openapi3.T, filename string) error {
	_, err := WriteDocumentWithStats(doc, filename)
	return err
}

// WriteDocumentWithStats writes doc as TypeSpec source and returns emission stats.
func WriteDocumentWithStats(doc *openapi3.T, filename string) (Stats, error) {
	data, stats, err := MarshalWithStats(doc)
	if err != nil {
		return Stats{}, err
	}
	if err := writeTypeSpecFile(filename, data); err != nil {
		return Stats{}, err
	}
	return stats, nil
}

func writeTypeSpecFile(filename string, data []byte) error {
	dir := filepath.Dir(filename)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("creating %s: %w", dir, err)
		}
	}
	// TypeSpec files are shared artifacts; 0644 matches typical spec checkouts.
	if err := os.WriteFile(filename, data, 0o644); err != nil { //nolint:gosec
		return fmt.Errorf("writing %s: %w", filename, err)
	}
	return nil
}

type defaultErrorModel struct {
	name   string
	fields []string
	approx bool
}

type generator struct {
	doc                 *openapi3.T
	schemaNames         map[string]string
	identSchema         map[string]*openapi3.SchemaRef
	modelIdent          map[string]bool
	visitingIdent       map[string]bool
	visiting            map[*openapi3.Schema]int
	shapeVisiting       map[string]bool
	shapeComputing      map[*openapi3.Schema]bool
	exprShapeCache      map[string]modelShape
	schemaShapeCache    map[*openapi3.Schema]modelShape
	exprOpen            map[string]bool
	exprApprox          map[string]bool
	approxSink          *bool
	cycleCuts           int
	used                map[string]struct{}
	namespace           string
	authWarned          map[string]struct{}
	defaultResponseName string
	defaultPayloads     []defaultErrorModel
	defaultModelByOp    map[*openapi3.Operation]string
	stats               Stats
	boundedApprox       int
	splitServers        bool
}

// Names that must stay free so generated @useAuth expressions and
// Record<T> spreads resolve to @typespec/http / built-in templates.
var reservedEmittedNames = []string{
	"Record",
	"NoAuth",
	"BasicAuth",
	"BearerAuth",
	"ApiKeyAuth",
	"ApiKeyLocation",
	"OAuth2Auth",
	"OAuth2Flow",
	"OAuth2FlowType",
	"OpenIdConnectAuth",
	"HttpAuth",
	"AuthType",
}

func newGenerator(doc *openapi3.T) *generator {
	used := make(map[string]struct{}, len(reservedEmittedNames))
	for _, name := range reservedEmittedNames {
		used[name] = struct{}{}
	}
	g := &generator{
		doc:              doc,
		schemaNames:      map[string]string{},
		identSchema:      map[string]*openapi3.SchemaRef{},
		modelIdent:       map[string]bool{},
		visitingIdent:    map[string]bool{},
		visiting:         map[*openapi3.Schema]int{},
		shapeVisiting:    map[string]bool{},
		shapeComputing:   map[*openapi3.Schema]bool{},
		exprShapeCache:   map[string]modelShape{},
		schemaShapeCache: map[*openapi3.Schema]modelShape{},
		exprOpen:         map[string]bool{},
		exprApprox:       map[string]bool{},
		used:             used,
	}
	g.assignSchemaNames()
	g.assignNamespace()
	return g
}

func (g *generator) assignSchemaNames() {
	if g.doc.Components == nil || len(g.doc.Components.Schemas) == 0 {
		return
	}
	keys := make([]string, 0, len(g.doc.Components.Schemas))
	for name := range g.doc.Components.Schemas {
		keys = append(keys, name)
	}
	sort.Strings(keys)
	for _, raw := range keys {
		id := uniqueIdent(toPascal(raw), "Model", g.used)
		g.schemaNames[raw] = id
		g.identSchema[ident(id)] = g.doc.Components.Schemas[raw]
	}
}

func (g *generator) assignNamespace() {
	ns := "Api"
	if g.doc.Info != nil && g.doc.Info.Title != "" {
		if p := toPascal(g.doc.Info.Title); p != "" {
			ns = p
		}
	}
	g.namespace = uniqueIdent(ns, "Api", g.used)
}

func (g *generator) marshal() []byte {
	g.prepareDefaultResponse()
	g.splitServers = g.operationsNeedServerSplit()

	var b strings.Builder
	b.WriteString("import \"@typespec/http\";\n\n")
	b.WriteString("using TypeSpec.Http;\n\n")

	title := "API"
	desc := ""
	if g.doc.Info != nil {
		if g.doc.Info.Title != "" {
			title = g.doc.Info.Title
		}
		desc = g.doc.Info.Description
	}
	b.WriteString("@service(#{ title: " + quote(title) + " })\n")
	if desc != "" {
		b.WriteString("@doc(" + quote(desc) + ")\n")
	}
	g.writeDocumentAuth(&b)
	if !g.splitServers {
		g.writeServers(&b)
	}
	g.writeNestedServerComment(&b)
	b.WriteString("namespace " + ident(g.namespace) + ";\n")

	models := g.schemaDecls()
	ops := g.operationDecls()
	if models != "" {
		b.WriteByte('\n')
		b.WriteString(models)
	}
	g.writeDefaultResponseModels(&b)
	if ops != "" {
		b.WriteByte('\n')
		b.WriteString(ops)
	}
	out := b.String()
	if !strings.HasSuffix(out, "\n") {
		out += "\n"
	}
	return []byte(out)
}

func (g *generator) schemaDecls() string {
	if g.doc.Components == nil || len(g.doc.Components.Schemas) == 0 {
		return ""
	}
	keys := make([]string, 0, len(g.doc.Components.Schemas))
	for name := range g.doc.Components.Schemas {
		keys = append(keys, name)
	}
	sort.Strings(keys)
	var b strings.Builder
	for i, raw := range keys {
		if i > 0 {
			b.WriteByte('\n')
		}
		g.writeSchemaDecl(&b, g.schemaNames[raw], g.doc.Components.Schemas[raw])
	}
	return b.String()
}

func (g *generator) writeDefaultResponseModels(b *strings.Builder) {
	if g.defaultResponseName != "" {
		b.WriteByte('\n')
		b.WriteString("@error\n")
		b.WriteString("@doc(" + quote("default response") + ")\n")
		b.WriteString("model " + ident(g.defaultResponseName) + " {}\n")
	}
	for _, m := range g.defaultPayloads {
		b.WriteByte('\n')
		if m.approx {
			g.writeApproxComment(b, "", m.name)
		}
		b.WriteString("@error\n")
		b.WriteString("@doc(" + quote("default response") + ")\n")
		b.WriteString("model " + ident(m.name) + " {\n")
		for _, f := range m.fields {
			b.WriteString("  " + f + "\n")
		}
		b.WriteString("}\n")
	}
}

func uniqueIdent(base, fallback string, used map[string]struct{}) string {
	if base == "" {
		base = fallback
	}
	name := base
	for i := 2; ; i++ {
		if _, exists := used[name]; !exists {
			used[name] = struct{}{}
			return name
		}
		name = base + itoa(i)
	}
}

// uniqueInterfaceName returns base when free, otherwise base+"Routes",
// then base+"Routes2", and so on.
func uniqueInterfaceName(base, fallback string, used map[string]struct{}) string {
	if base == "" {
		base = fallback
	}
	if _, exists := used[base]; !exists {
		used[base] = struct{}{}
		return base
	}
	candidate := base + "Routes"
	for n := 2; ; n++ {
		if _, exists := used[candidate]; !exists {
			used[candidate] = struct{}{}
			return candidate
		}
		candidate = base + "Routes" + itoa(n)
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
