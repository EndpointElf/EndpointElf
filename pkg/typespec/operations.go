package typespec

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
)

var methodOrder = []string{"get", "put", "post", "delete", "options", "head", "patch", "trace"}

type pathOp struct {
	path       string
	method     string
	prefix     string
	rest       string
	tmplParams []string
	item       *openapi3.PathItem
	op         *openapi3.Operation
	name       string
}

func (g *generator) operationDecls() string {
	ops := g.collectOps()
	if len(ops) == 0 {
		return ""
	}

	var prefixes []string
	seenPrefix := map[string]struct{}{}
	for _, op := range ops {
		if _, ok := seenPrefix[op.prefix]; !ok {
			seenPrefix[op.prefix] = struct{}{}
			prefixes = append(prefixes, op.prefix)
		}
	}
	sort.Strings(prefixes)

	ifaceNames := make(map[string]string, len(prefixes))
	for _, prefix := range prefixes {
		ifaceNames[prefix] = uniqueInterfaceName(interfaceNameFromPrefix(prefix), "Routes", g.used)
	}
	g.assignOpNames(ops)

	groups := map[string][]pathOp{}
	for _, op := range ops {
		groups[op.prefix] = append(groups[op.prefix], op)
	}

	var b strings.Builder
	for i, prefix := range prefixes {
		if i > 0 {
			b.WriteByte('\n')
		}
		fmt.Fprintf(&b, "@route(%s)\ninterface %s {\n", quote(prefix), ident(ifaceNames[prefix]))
		for _, op := range groups[prefix] {
			g.writeOp(&b, "  ", op)
		}
		b.WriteString("}\n")
	}
	return b.String()
}

func (g *generator) collectOps() []pathOp {
	if g.doc.Paths == nil {
		return nil
	}
	paths := make([]string, 0, g.doc.Paths.Len())
	for p := range g.doc.Paths.Map() {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	var out []pathOp
	for _, p := range paths {
		item := g.doc.Paths.Value(p)
		if item == nil {
			continue
		}
		path := p
		if path == "" {
			path = "/"
		}
		if !strings.HasPrefix(path, "/") {
			path = "/" + path
		}
		formatted, tmplParams := rewritePath(path)
		prefix, rest := routePrefix(formatted)
		for _, method := range methodOrder {
			op := item.GetOperation(strings.ToUpper(method))
			if op == nil {
				continue
			}
			out = append(out, pathOp{
				path:       path,
				method:     method,
				prefix:     prefix,
				rest:       rest,
				tmplParams: tmplParams,
				item:       item,
				op:         op,
			})
		}
	}
	return out
}

func (g *generator) assignOpNames(ops []pathOp) {
	for i := range ops {
		desired := opNameFromID(ops[i].op.OperationID, ops[i].method, ops[i].path)
		ops[i].name = uniqueIdent(desired, "Op", g.used)
	}
}

func (g *generator) writeOp(b *strings.Builder, indent string, po pathOp) {
	op := po.op
	if op.Deprecated {
		b.WriteString(indent + "#deprecated\n")
	}
	if op.Description != "" {
		fmt.Fprintf(b, "%s@doc(%s)\n", indent, quote(op.Description))
	}
	if op.Summary != "" {
		fmt.Fprintf(b, "%s@summary(%s)\n", indent, quote(op.Summary))
	}
	if len(op.Tags) > 0 {
		tags := make([]string, len(op.Tags))
		for i, tag := range op.Tags {
			tags[i] = strings.ReplaceAll(strings.ReplaceAll(tag, "\n", " "), "\r", " ")
		}
		fmt.Fprintf(b, "%s// tags: %s\n", indent, strings.Join(tags, ", "))
	}
	fmt.Fprintf(b, "%s@%s", indent, po.method)
	if po.rest != "" {
		fmt.Fprintf(b, " @route(%s)", quote(po.rest))
	}
	fmt.Fprintf(b, " op %s(", ident(po.name))

	params := g.opParams(po.item, op, po.tmplParams)
	bodyType, bodyReq, hasBody := g.requestBody(op.RequestBody)
	nfields := len(params)
	if hasBody {
		nfields++
	}
	if nfields == 0 {
		b.WriteString(")")
	} else if nfields == 1 {
		if len(params) == 1 {
			b.WriteString(g.paramSig(params[0]))
		} else {
			b.WriteString(bodySig(bodyType, bodyReq, paramNames(params)))
		}
		b.WriteString(")")
	} else {
		b.WriteByte('\n')
		for _, p := range params {
			fmt.Fprintf(b, "%s  %s,\n", indent, g.paramSig(p))
		}
		if hasBody {
			fmt.Fprintf(b, "%s  %s,\n", indent, bodySig(bodyType, bodyReq, paramNames(params)))
		}
		fmt.Fprintf(b, "%s)", indent)
	}

	b.WriteString(": ")
	ret := g.responseType(op)
	b.WriteString(indentMultiline(ret, indent))
	b.WriteString(";\n")
}

func indentMultiline(s, indent string) string {
	if !strings.Contains(s, "\n") {
		return s
	}
	lines := strings.Split(s, "\n")
	for i := 1; i < len(lines); i++ {
		if lines[i] != "" {
			lines[i] = indent + lines[i]
		}
	}
	return strings.Join(lines, "\n")
}

func (g *generator) opParams(item *openapi3.PathItem, op *openapi3.Operation, tmplParams []string) []*openapi3.Parameter {
	declared := g.collectParams(item, op)
	usedDecl := make([]bool, len(declared))
	out := make([]*openapi3.Parameter, 0, len(declared)+len(tmplParams))

	for _, tname := range tmplParams {
		found := -1
		for i, p := range declared {
			if usedDecl[i] || p.In != openapi3.ParameterInPath {
				continue
			}
			if p.Name == tname || pathParamName(p.Name) == tname {
				found = i
				break
			}
		}
		if found >= 0 {
			usedDecl[found] = true
			cp := *declared[found]
			cp.Name = tname
			cp.In = openapi3.ParameterInPath
			cp.Required = true
			out = append(out, &cp)
			continue
		}
		out = append(out, &openapi3.Parameter{
			Name:     tname,
			In:       openapi3.ParameterInPath,
			Required: true,
			Schema:   &openapi3.SchemaRef{Value: openapi3.NewStringSchema()},
		})
	}

	for i, p := range declared {
		if usedDecl[i] {
			continue
		}
		if p.In == openapi3.ParameterInPath {
			cp := *p
			cp.In = openapi3.ParameterInQuery
			out = append(out, &cp)
			continue
		}
		out = append(out, p)
	}
	return out
}

func (g *generator) collectParams(item *openapi3.PathItem, op *openapi3.Operation) []*openapi3.Parameter {
	type key struct{ in, name string }
	seen := map[key]int{}
	var out []*openapi3.Parameter
	add := func(ref *openapi3.ParameterRef) {
		p := g.resolveParameter(ref)
		if p == nil || p.Name == "" {
			return
		}
		k := key{in: p.In, name: p.Name}
		if i, ok := seen[k]; ok {
			out[i] = p
			return
		}
		seen[k] = len(out)
		out = append(out, p)
	}
	if item != nil {
		for _, ref := range item.Parameters {
			add(ref)
		}
	}
	if op != nil {
		for _, ref := range op.Parameters {
			add(ref)
		}
	}
	return out
}

func (g *generator) paramSig(p *openapi3.Parameter) string {
	dec := paramDecorator(p.In)
	opt := "?"
	if p.Required || p.In == openapi3.ParameterInPath {
		opt = ""
	}
	typ := g.paramType(p)
	return dec + " " + ident(p.Name) + opt + ": " + typ
}

func paramDecorator(in string) string {
	switch in {
	case openapi3.ParameterInPath:
		return "@path"
	case openapi3.ParameterInQuery:
		return "@query"
	case openapi3.ParameterInHeader:
		return "@header"
	case openapi3.ParameterInCookie:
		return "@cookie"
	default:
		return "@query"
	}
}

func (g *generator) paramType(p *openapi3.Parameter) string {
	if p.Schema != nil {
		return g.typeExpr(p.Schema)
	}
	if mt := preferredMedia(p.Content); mt != nil && mt.Schema != nil {
		return g.typeExpr(mt.Schema)
	}
	if p.In == openapi3.ParameterInPath {
		return "string"
	}
	return unknownType
}

func bodySig(typ string, required bool, taken map[string]struct{}) string {
	name := "body"
	if _, ok := taken[name]; ok {
		name = uniqueIdent("requestBody", "body", taken)
	}
	opt := "?"
	if required {
		opt = ""
	}
	return "@body " + ident(name) + opt + ": " + typ
}

func paramNames(params []*openapi3.Parameter) map[string]struct{} {
	out := map[string]struct{}{}
	for _, p := range params {
		if p != nil && p.Name != "" {
			out[p.Name] = struct{}{}
		}
	}
	return out
}

func (g *generator) requestBody(ref *openapi3.RequestBodyRef) (typ string, required bool, ok bool) {
	b := g.resolveRequestBody(ref)
	if b == nil {
		return "", false, false
	}
	mt := preferredMedia(b.Content)
	if mt == nil || mt.Schema == nil {
		if len(b.Content) == 0 && !b.Required && b.Description == "" {
			return "", false, false
		}
		return unknownType, b.Required, true
	}
	return g.typeExpr(mt.Schema), b.Required, true
}

func (g *generator) responseType(op *openapi3.Operation) string {
	if op == nil || op.Responses == nil || op.Responses.Len() == 0 {
		return "void"
	}
	keys := make([]string, 0, op.Responses.Len())
	for k := range op.Responses.Map() {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		return statusSortKey(keys[i]) < statusSortKey(keys[j])
	})
	parts := make([]string, 0, len(keys))
	for _, status := range keys {
		parts = append(parts, g.responseModel(op.Responses.Value(status), status))
	}
	if len(parts) == 1 {
		return parts[0]
	}
	return strings.Join(parts, " | ")
}

func (g *generator) responseModel(ref *openapi3.ResponseRef, status string) string {
	r := g.resolveResponse(ref)
	var fields []string
	if status == "default" {
		fields = append(fields, "@doc("+quote("default response")+")")
		fields = append(fields, "@statusCode statusCode: int32;")
	} else if n, err := strconv.Atoi(status); err == nil {
		fields = append(fields, fmt.Sprintf("@statusCode statusCode: %d;", n))
	} else {
		fields = append(fields, "@doc("+quote("status "+status)+")")
	}
	if r != nil {
		headerKeys := make([]string, 0, len(r.Headers))
		for k := range r.Headers {
			headerKeys = append(headerKeys, k)
		}
		sort.Strings(headerKeys)
		for _, k := range headerKeys {
			h := g.resolveHeader(r.Headers[k])
			typ := unknownType
			if h != nil {
				if h.Schema != nil {
					typ = g.typeExpr(h.Schema)
				} else if mt := preferredMedia(h.Content); mt != nil && mt.Schema != nil {
					typ = g.typeExpr(mt.Schema)
				}
			}
			opt := "?"
			if h != nil && h.Required {
				opt = ""
			}
			fields = append(fields, "@header "+ident(k)+opt+": "+typ+";")
		}
		if mt := preferredMedia(r.Content); mt != nil && mt.Schema != nil {
			fields = append(fields, "@body body: "+g.typeExpr(mt.Schema)+";")
		}
	}
	if len(fields) == 1 && strings.HasPrefix(fields[0], "@statusCode") {
		return "{ " + fields[0] + " }"
	}
	var b strings.Builder
	b.WriteString("{\n")
	for _, f := range fields {
		b.WriteString("  " + f + "\n")
	}
	b.WriteString("}")
	return b.String()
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

func (g *generator) resolveParameter(ref *openapi3.ParameterRef) *openapi3.Parameter {
	return g.resolveParameterDepth(ref, 0)
}

func (g *generator) resolveParameterDepth(ref *openapi3.ParameterRef, depth int) *openapi3.Parameter {
	if ref == nil || depth > 16 {
		return nil
	}
	if ref.Value != nil {
		return ref.Value
	}
	name, ok := componentName(ref.Ref, "parameters")
	if !ok || g.doc.Components == nil {
		return nil
	}
	next, exists := g.doc.Components.Parameters[name]
	if !exists || next == nil || next == ref {
		return nil
	}
	return g.resolveParameterDepth(next, depth+1)
}

func (g *generator) resolveRequestBody(ref *openapi3.RequestBodyRef) *openapi3.RequestBody {
	return g.resolveRequestBodyDepth(ref, 0)
}

func (g *generator) resolveRequestBodyDepth(ref *openapi3.RequestBodyRef, depth int) *openapi3.RequestBody {
	if ref == nil || depth > 16 {
		return nil
	}
	if ref.Value != nil {
		return ref.Value
	}
	name, ok := componentName(ref.Ref, "requestBodies")
	if !ok || g.doc.Components == nil {
		return nil
	}
	next, exists := g.doc.Components.RequestBodies[name]
	if !exists || next == nil || next == ref {
		return nil
	}
	return g.resolveRequestBodyDepth(next, depth+1)
}

func (g *generator) resolveResponse(ref *openapi3.ResponseRef) *openapi3.Response {
	return g.resolveResponseDepth(ref, 0)
}

func (g *generator) resolveResponseDepth(ref *openapi3.ResponseRef, depth int) *openapi3.Response {
	if ref == nil || depth > 16 {
		return nil
	}
	if ref.Value != nil {
		return ref.Value
	}
	name, ok := componentName(ref.Ref, "responses")
	if !ok || g.doc.Components == nil {
		return nil
	}
	next, exists := g.doc.Components.Responses[name]
	if !exists || next == nil || next == ref {
		return nil
	}
	return g.resolveResponseDepth(next, depth+1)
}

func (g *generator) resolveHeader(ref *openapi3.HeaderRef) *openapi3.Header {
	return g.resolveHeaderDepth(ref, 0)
}

func (g *generator) resolveHeaderDepth(ref *openapi3.HeaderRef, depth int) *openapi3.Header {
	if ref == nil || depth > 16 {
		return nil
	}
	if ref.Value != nil {
		return ref.Value
	}
	name, ok := componentName(ref.Ref, "headers")
	if !ok || g.doc.Components == nil {
		return nil
	}
	next, exists := g.doc.Components.Headers[name]
	if !exists || next == nil || next == ref {
		return nil
	}
	return g.resolveHeaderDepth(next, depth+1)
}

func preferredMedia(content openapi3.Content) *openapi3.MediaType {
	if len(content) == 0 {
		return nil
	}
	if mt, ok := content["application/json"]; ok {
		return mt
	}
	keys := make([]string, 0, len(content))
	for k := range content {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return content[keys[0]]
}

func routePrefix(path string) (prefix, rest string) {
	if path == "" {
		path = "/"
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	if path == "/" {
		return "/", ""
	}
	trimmed := path[1:]
	i := strings.IndexByte(trimmed, '/')
	var first, remainder string
	if i < 0 {
		first = trimmed
	} else {
		first = trimmed[:i]
		remainder = trimmed[i:]
	}
	if strings.HasPrefix(first, "{") {
		return "/", path
	}
	return "/" + first, remainder
}

func rewritePath(path string) (formatted string, params []string) {
	var b strings.Builder
	used := map[string]struct{}{}
	i := 0
	for i < len(path) {
		if path[i] != '{' {
			b.WriteByte(path[i])
			i++
			continue
		}
		end := strings.IndexByte(path[i:], '}')
		if end < 0 {
			b.WriteString(path[i:])
			break
		}
		name := uniqueIdent(pathParamName(path[i+1:i+end]), "param", used)
		params = append(params, name)
		b.WriteByte('{')
		b.WriteString(ident(name))
		b.WriteByte('}')
		i += end + 1
	}
	return b.String(), params
}

// pathParamName sanitizes an OpenAPI/gorilla/chi path placeholder to a TypeSpec
// parameter name: "{id:[0-9]+}" -> "id", "{path...}" -> "path", "{*filepath}" -> "filepath".
func pathParamName(inner string) string {
	if colon := strings.IndexByte(inner, ':'); colon >= 0 {
		inner = inner[:colon]
	}
	inner = strings.Trim(inner, ".*")
	inner = strings.TrimSpace(inner)
	if inner == "" {
		return "param"
	}
	return inner
}
