package typespec

import (
	"fmt"
	"log/slog"
	"sort"
	"strconv"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
)

var methodOrder = []string{"get", "put", "post", "delete", "options", "head", "patch", "trace"}

func httpVerbDecorator(method string) (string, bool) {
	switch method {
	case "get", "put", "post", "delete", "head", "patch":
		return method, true
	default:
		return "", false
	}
}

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
	if g.splitServers {
		g.assignOpNames(ops)
		return g.operationDeclsByServer(ops)
	}
	prefixes := uniquePrefixes(ops)
	ifaceNames := assignInterfaceNames(prefixes, g.used)
	g.assignOpNames(ops)
	return g.writePrefixInterfaces(ops, "", ifaceNames)
}

func (g *generator) operationDeclsByServer(ops []pathOp) string {
	type srvGroup struct {
		key  string
		srvs openapi3.Servers
		ops  []pathOp
	}
	byKey := map[string]*srvGroup{}
	var keys []string
	docServers := openapi3.Servers(nil)
	if g.doc != nil {
		docServers = g.doc.Servers
	}
	for _, op := range ops {
		srvs := effectiveOpServers(docServers, op)
		key := serversKey(srvs)
		grp, ok := byKey[key]
		if !ok {
			grp = &srvGroup{key: key, srvs: srvs}
			byKey[key] = grp
			keys = append(keys, key)
		}
		grp.ops = append(grp.ops, op)
	}
	sort.Strings(keys)

	var b strings.Builder
	for i, key := range keys {
		if i > 0 {
			b.WriteByte('\n')
		}
		grp := byKey[key]
		prefixes := uniquePrefixes(grp.ops)
		ifaceNames := assignInterfaceNames(prefixes, g.used)
		if len(grp.srvs) == 0 {
			b.WriteString(g.writePrefixInterfaces(grp.ops, "", ifaceNames))
			continue
		}
		ns := serverNamespaceName(grp.srvs, g.used)
		for _, srv := range grp.srvs {
			g.writeServer(&b, srv)
		}
		fmt.Fprintf(&b, "namespace %s {\n", ident(ns))
		inner := g.writePrefixInterfaces(grp.ops, "  ", ifaceNames)
		b.WriteString(inner)
		b.WriteString("}\n")
	}
	return b.String()
}

func uniquePrefixes(ops []pathOp) []string {
	var prefixes []string
	seenPrefix := map[string]struct{}{}
	for _, op := range ops {
		if _, ok := seenPrefix[op.prefix]; !ok {
			seenPrefix[op.prefix] = struct{}{}
			prefixes = append(prefixes, op.prefix)
		}
	}
	sort.Strings(prefixes)
	return prefixes
}

func assignInterfaceNames(prefixes []string, used map[string]struct{}) map[string]string {
	ifaceNames := make(map[string]string, len(prefixes))
	for _, prefix := range prefixes {
		ifaceNames[prefix] = uniqueInterfaceName(interfaceNameFromPrefix(prefix), "Routes", used)
	}
	return ifaceNames
}

func (g *generator) writePrefixInterfaces(ops []pathOp, indent string, ifaceNames map[string]string) string {
	prefixes := uniquePrefixes(ops)

	groups := map[string][]pathOp{}
	for _, op := range ops {
		groups[op.prefix] = append(groups[op.prefix], op)
	}

	var b strings.Builder
	for i, prefix := range prefixes {
		if i > 0 {
			b.WriteByte('\n')
		}
		fmt.Fprintf(&b, "%s@route(%s)\n%sinterface %s {\n", indent, quote(prefix), indent, ident(ifaceNames[prefix]))
		for _, op := range groups[prefix] {
			g.writeOp(&b, indent+"  ", op)
		}
		fmt.Fprintf(&b, "%s}\n", indent)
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
	if _, ok := httpVerbDecorator(po.method); !ok {
		g.stats.OmittedOperations++
		fmt.Fprintf(b, "%s// HTTP %s operation %s: omitted because @typespec/http has no verb decorator for %s.\n",
			indent, strings.ToUpper(po.method), quote(po.name), strings.ToUpper(po.method))
		return
	}
	op := po.op
	reason, authComments, unrepresentable := g.operationAuthUnrepresentable(op)
	if unrepresentable {
		g.stats.OmittedOperations++
		g.writeUnrepresentableAuthOp(b, indent, po, "explicit", reason, authComments)
		return
	}
	if op.Security == nil {
		reason, authComments, unrepresentable = g.documentAuthUnrepresentable()
		if unrepresentable {
			g.stats.OmittedOperations++
			g.writeUnrepresentableAuthOp(b, indent, po, "document", reason, authComments)
			return
		}
	}
	g.stats.EmittedOperations++
	g.writeOpDecl(b, indent, po, true)
}

func (g *generator) writeUnrepresentableAuthOp(b *strings.Builder, indent string, po pathOp, kind, reason string, comments []string) {
	fmt.Fprintf(b, "%s// operation %s omitted: %s security requirement cannot be represented by @typespec/http: %s\n",
		indent, quote(po.name), kind, reason)
	for _, c := range comments {
		fmt.Fprintf(b, "%s// %s\n", indent, c)
	}
	if kind == "explicit" {
		slog.Warn("typespec: omitting operation with unrepresentable explicit security",
			"operation", po.name, "requirement", reason)
	} else {
		slog.Warn("typespec: omitting operation that inherits unrepresentable document security",
			"operation", po.name, "requirement", reason)
	}
	var decl strings.Builder
	g.writeOpDecl(&decl, indent, po, false)
	writeCommentedLines(b, indent, decl.String())
}

func writeCommentedLines(b *strings.Builder, indent, text string) {
	text = strings.TrimSuffix(text, "\n")
	if text == "" {
		return
	}
	for _, line := range strings.Split(text, "\n") {
		rest := strings.TrimPrefix(line, indent)
		fmt.Fprintf(b, "%s// %s\n", indent, rest)
	}
}

func (g *generator) writeOpDecl(b *strings.Builder, indent string, po pathOp, withAuth bool) {
	var inner strings.Builder
	var approx bool
	prev := g.approxSink
	g.approxSink = &approx
	g.writeOpDeclBody(&inner, indent, po, withAuth)
	g.approxSink = prev
	if prev != nil && approx {
		*prev = true
	}
	if approx {
		g.writeApproxComment(b, indent, po.name)
	}
	b.WriteString(inner.String())
}

func (g *generator) writeOpDeclBody(b *strings.Builder, indent string, po pathOp, withAuth bool) {
	op := po.op
	if op.Deprecated {
		b.WriteString(indent + "#deprecated \"Deprecated.\"\n")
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
	if withAuth {
		g.writeOperationAuth(b, indent, op)
	}

	params := g.opParams(po.item, op, po.tmplParams)
	placeholders := pathPlaceholderSet(po.tmplParams)
	kept := params[:0]
	for _, p := range params {
		if queryCollidesWithPathPlaceholder(p, placeholders) {
			g.writeOmittedQueryComment(b, indent, p)
			continue
		}
		kept = append(kept, p)
	}
	params = kept

	fmt.Fprintf(b, "%s@%s", indent, po.method)
	if po.rest != "" {
		fmt.Fprintf(b, " @route(%s)", quote(po.rest))
	}
	fmt.Fprintf(b, " op %s(", ident(po.name))

	named := allocateParamNames(params)
	taken := map[string]struct{}{}
	for _, np := range named {
		taken[np.prop] = struct{}{}
	}
	bodyType, bodyReq, hasBody := g.requestBody(op.RequestBody)
	nfields := len(named)
	if hasBody {
		nfields++
	}
	if nfields == 0 {
		b.WriteString(")")
	} else if nfields == 1 {
		if len(named) == 1 {
			b.WriteString(g.paramSig(named[0]))
		} else {
			b.WriteString(bodySig(bodyType, bodyReq, taken))
		}
		b.WriteString(")")
	} else {
		b.WriteByte('\n')
		for _, np := range named {
			fmt.Fprintf(b, "%s  %s,\n", indent, g.paramSig(np))
		}
		if hasBody {
			fmt.Fprintf(b, "%s  %s,\n", indent, bodySig(bodyType, bodyReq, taken))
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

func pathPlaceholderSet(names []string) map[string]struct{} {
	m := make(map[string]struct{}, len(names))
	for _, n := range names {
		m[n] = struct{}{}
	}
	return m
}

func queryCollidesWithPathPlaceholder(p *openapi3.Parameter, placeholders map[string]struct{}) bool {
	if p == nil || p.In != openapi3.ParameterInQuery || p.Name == "" {
		return false
	}
	_, ok := placeholders[p.Name]
	return ok
}

func (g *generator) writeOmittedQueryComment(b *strings.Builder, indent string, p *openapi3.Parameter) {
	req := "optional"
	if p.Required {
		req = "required"
	}
	typ := flattenTypeForComment(g.paramType(p))
	fmt.Fprintf(b, "%s// query parameter %s (%s, %s): omitted because @typespec/http treats a query parameter whose name matches a path placeholder as the path parameter.\n",
		indent, quote(p.Name), req, typ)
}

func flattenTypeForComment(typ string) string {
	typ = strings.ReplaceAll(typ, "\n", " ")
	typ = strings.ReplaceAll(typ, "\r", " ")
	typ = strings.ReplaceAll(typ, "\t", " ")
	return strings.Join(strings.Fields(typ), " ")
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

type namedParam struct {
	p    *openapi3.Parameter
	prop string
}

func allocateParamNames(params []*openapi3.Parameter) []namedParam {
	used := map[string]struct{}{}
	out := make([]namedParam, 0, len(params))
	for _, p := range params {
		if p == nil {
			continue
		}
		out = append(out, namedParam{p: p, prop: uniqueParamProp(p.Name, p.In, used)})
	}
	return out
}

func uniqueParamProp(wire, in string, used map[string]struct{}) string {
	if wire == "" {
		wire = "param"
	}
	if _, exists := used[wire]; !exists {
		used[wire] = struct{}{}
		return wire
	}
	base := wire
	if !isValidIdent(base) || isReserved(base) {
		if p := toPascal(wire); p != "" {
			base = lowerFirst(p)
		} else {
			base = "param"
		}
	}
	return uniqueIdent(base+paramLocSuffix(in), "param", used)
}

func paramLocSuffix(in string) string {
	switch in {
	case openapi3.ParameterInPath:
		return "Path"
	case openapi3.ParameterInQuery:
		return "Query"
	case openapi3.ParameterInHeader:
		return "Header"
	case openapi3.ParameterInCookie:
		return "Cookie"
	default:
		return "Param"
	}
}

func (g *generator) paramSig(np namedParam) string {
	p := np.p
	dec := paramDecorator(p.In)
	if paramNeedsExplicitName(p.In, p.Name, np.prop) {
		dec += "(" + quote(p.Name) + ")"
	}
	opt := "?"
	if p.Required || p.In == openapi3.ParameterInPath {
		opt = ""
	}
	typ := g.paramType(p)
	return dec + " " + ident(np.prop) + opt + ": " + typ
}

func paramNeedsExplicitName(in, wire, prop string) bool {
	if in == openapi3.ParameterInHeader {
		return true
	}
	return wire != prop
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
		si, sj := statusSortKey(keys[i]), statusSortKey(keys[j])
		if si != sj {
			return si < sj
		}
		return keys[i] < keys[j]
	})
	parts := make([]string, 0, len(keys))
	for _, status := range keys {
		parts = append(parts, g.responseModel(op, op.Responses.Value(status), status))
	}
	if len(parts) == 1 {
		return parts[0]
	}
	return strings.Join(parts, " | ")
}

func (g *generator) responseModel(op *openapi3.Operation, ref *openapi3.ResponseRef, status string) string {
	r := g.resolveResponse(ref)
	if status == "default" {
		if name, ok := g.defaultModelByOp[op]; ok {
			return ident(name)
		}
		if !responseHasPayload(r) {
			return ident(g.ensureDefaultResponseName())
		}
		return ident(g.ensurePayloadDefaultModel(op, r))
	}
	var fields []string
	used := map[string]struct{}{"statusCode": {}}
	if n, err := strconv.Atoi(status); err == nil {
		fields = append(fields, fmt.Sprintf("@statusCode statusCode: %d;", n))
	} else if min, max, ok := statusRangeBounds(status); ok {
		fields = append(fields, fmt.Sprintf("@minValue(%d) @maxValue(%d) @statusCode statusCode: int32;", min, max))
	} else {
		fields = append(fields, "@doc("+quote("status "+status)+")")
	}
	fields = append(fields, g.payloadResponseFields(r, used)...)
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

func (g *generator) payloadResponseFields(r *openapi3.Response, used map[string]struct{}) []string {
	if r == nil {
		return nil
	}
	if used == nil {
		used = map[string]struct{}{"statusCode": {}}
	}
	var fields []string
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
		prop := uniqueIdent(k, "header", used)
		fields = append(fields, "@header("+quote(k)+") "+ident(prop)+opt+": "+typ+";")
	}
	if mt := preferredMedia(r.Content); mt != nil && mt.Schema != nil {
		name := uniqueIdent("body", "body", used)
		fields = append(fields, "@body "+ident(name)+": "+g.typeExpr(mt.Schema)+";")
	}
	return fields
}

func responseHasPayload(r *openapi3.Response) bool {
	if r == nil {
		return false
	}
	if len(r.Headers) > 0 {
		return true
	}
	mt := preferredMedia(r.Content)
	return mt != nil && mt.Schema != nil
}

func (g *generator) prepareDefaultResponse() {
	for _, po := range g.collectOps() {
		if po.op == nil || po.op.Responses == nil {
			continue
		}
		ref, ok := po.op.Responses.Map()["default"]
		if !ok {
			continue
		}
		r := g.resolveResponse(ref)
		if !responseHasPayload(r) {
			name := g.ensureDefaultResponseName()
			if g.defaultModelByOp == nil {
				g.defaultModelByOp = map[*openapi3.Operation]string{}
			}
			g.defaultModelByOp[po.op] = name
			continue
		}
		g.ensurePayloadDefaultModel(po.op, r)
	}
}

func (g *generator) ensureDefaultResponseName() string {
	if g.defaultResponseName == "" {
		g.defaultResponseName = uniqueIdent("DefaultResponse", "DefaultResponse", g.used)
	}
	return g.defaultResponseName
}

func (g *generator) ensurePayloadDefaultModel(op *openapi3.Operation, r *openapi3.Response) string {
	if g.defaultModelByOp == nil {
		g.defaultModelByOp = map[*openapi3.Operation]string{}
	}
	if name, ok := g.defaultModelByOp[op]; ok {
		return name
	}
	name := uniqueIdent("DefaultResponse", "DefaultResponse", g.used)
	var approx bool
	prev := g.approxSink
	g.approxSink = &approx
	fields := g.payloadResponseFields(r, map[string]struct{}{"statusCode": {}})
	g.approxSink = prev
	if prev != nil && approx {
		*prev = true
	}
	g.defaultPayloads = append(g.defaultPayloads, defaultErrorModel{
		name:   name,
		fields: fields,
		approx: approx,
	})
	g.defaultModelByOp[op] = name
	return name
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

func statusRangeBounds(s string) (min, max int, ok bool) {
	if len(s) != 3 {
		return 0, 0, false
	}
	if !isStatusX(s[1]) || !isStatusX(s[2]) {
		return 0, 0, false
	}
	if s[0] < '1' || s[0] > '5' {
		return 0, 0, false
	}
	n := int(s[0]-'0') * 100
	return n, n + 99, true
}

func isStatusX(c byte) bool {
	return c == 'X' || c == 'x'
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
		// Write the raw placeholder. TypeSpec route strings treat backticks as
		// literal characters, and @typespec/http accepts hyphenated names
		// such as {pet-id} and reserved words such as {model}.
		b.WriteString(name)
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
