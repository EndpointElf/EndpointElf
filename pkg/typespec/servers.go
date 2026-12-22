package typespec

import (
	"fmt"
	"log/slog"
	"sort"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
)

func (g *generator) writeServers(b *strings.Builder) {
	if g.doc == nil {
		return
	}
	for _, srv := range g.doc.Servers {
		if srv == nil {
			continue
		}
		if strings.TrimSpace(srv.URL) == "" {
			slog.Warn("typespec: omitting OpenAPI server with empty URL")
			continue
		}
		g.writeServer(b, srv)
	}
}

func (g *generator) writeServer(b *strings.Builder, srv *openapi3.Server) {
	params := serverParamModel(srv.URL, srv.Variables)
	if params == "" {
		if srv.Description != "" {
			fmt.Fprintf(b, "@server(%s, %s)\n", quote(srv.URL), quote(srv.Description))
			return
		}
		fmt.Fprintf(b, "@server(%s)\n", quote(srv.URL))
		return
	}
	fmt.Fprintf(b, "@server(%s, %s, %s)\n", quote(srv.URL), quote(srv.Description), params)
}

func (g *generator) writeNestedServerComment(b *strings.Builder) {
	if !g.splitServers {
		return
	}
	b.WriteString("// operations with distinct path-level or operation-level servers are grouped in nested namespaces by effective server; document-level @server is not applied to the service\n")
	slog.Warn("typespec: grouping operations into nested namespaces by effective server; omitting document-level @server on the service")
}

func (g *generator) operationsNeedServerSplit() bool {
	if g.doc == nil {
		return false
	}
	docKey := serversKey(g.doc.Servers)
	for _, po := range g.collectOps() {
		if !g.opEmitted(po) {
			continue
		}
		if serversKey(effectiveOpServers(g.doc.Servers, po)) != docKey {
			return true
		}
	}
	return false
}

func (g *generator) opEmitted(po pathOp) bool {
	if _, ok := httpVerbDecorator(po.method); !ok {
		return false
	}
	op := po.op
	if op == nil {
		return false
	}
	if _, _, unrepresentable := g.operationAuthUnrepresentable(op); unrepresentable {
		return false
	}
	if op.Security == nil {
		if _, _, unrepresentable := g.documentAuthUnrepresentable(); unrepresentable {
			return false
		}
	}
	return true
}

func effectiveOpServers(docServers openapi3.Servers, po pathOp) openapi3.Servers {
	if po.op != nil && po.op.Servers != nil {
		return usableServers(*po.op.Servers)
	}
	if po.item != nil && len(po.item.Servers) > 0 {
		return usableServers(po.item.Servers)
	}
	return usableServers(docServers)
}

func usableServers(srvs openapi3.Servers) openapi3.Servers {
	var out openapi3.Servers
	for _, s := range srvs {
		if s == nil || strings.TrimSpace(s.URL) == "" {
			continue
		}
		out = append(out, s)
	}
	return out
}

func serversKey(srvs openapi3.Servers) string {
	srvs = usableServers(srvs)
	var b strings.Builder
	for i, s := range srvs {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(s.URL)
		b.WriteByte(0)
		b.WriteString(s.Description)
		b.WriteByte(0)
		if len(s.Variables) == 0 {
			continue
		}
		keys := make([]string, 0, len(s.Variables))
		for k := range s.Variables {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			b.WriteString(k)
			b.WriteByte(0)
			v := s.Variables[k]
			if v == nil {
				continue
			}
			b.WriteString(v.Default)
			b.WriteByte(0)
			b.WriteString(v.Description)
			b.WriteByte(0)
			for _, e := range v.Enum {
				b.WriteString(e)
				b.WriteByte(1)
			}
		}
	}
	return b.String()
}

func serverNamespaceName(srvs openapi3.Servers, used map[string]struct{}) string {
	srvs = usableServers(srvs)
	base := "Server"
	if len(srvs) > 0 {
		if p := toPascal(srvs[0].URL); p != "" {
			base = p
		}
	}
	return uniqueIdent(base, "Server", used)
}

func serverParamModel(url string, vars map[string]*openapi3.ServerVariable) string {
	names := map[string]struct{}{}
	for n := range vars {
		if n != "" {
			names[n] = struct{}{}
		}
	}
	for _, n := range serverURLParamNames(url) {
		names[n] = struct{}{}
	}
	if len(names) == 0 {
		return ""
	}
	keys := make([]string, 0, len(names))
	for n := range names {
		keys = append(keys, n)
	}
	sort.Strings(keys)

	fields := make([]string, 0, len(keys))
	multiline := false
	for _, n := range keys {
		field, hasDoc := serverVarField(n, vars[n])
		if hasDoc {
			multiline = true
		}
		fields = append(fields, field)
	}
	if len(fields) > 1 {
		multiline = true
	}
	if !multiline {
		return "{ " + strings.TrimSuffix(fields[0], ";") + " }"
	}
	var b strings.Builder
	b.WriteString("{\n")
	for _, f := range fields {
		for _, line := range strings.Split(f, "\n") {
			b.WriteString("  " + line + "\n")
		}
	}
	b.WriteString("}")
	return b.String()
}

func serverVarField(name string, v *openapi3.ServerVariable) (field string, hasDoc bool) {
	typ := "string"
	def := ""
	desc := ""
	if v != nil {
		if len(v.Enum) > 0 {
			lits := make([]string, len(v.Enum))
			for i, e := range v.Enum {
				lits[i] = quote(e)
			}
			typ = joinUnion(lits)
		}
		def = v.Default
		desc = v.Description
	}
	var b strings.Builder
	if desc != "" {
		b.WriteString("@doc(" + quote(desc) + ")\n")
		hasDoc = true
	}
	b.WriteString(ident(name) + ": " + typ)
	// A present ServerVariable always has a default (OpenAPI requires it);
	// empty string is a valid default. URL placeholders with no variables
	// entry (v == nil) stay unassigned. A default that is not a member of
	// the variable's enum is omitted so the TypeSpec still compiles.
	if v != nil && serverDefaultAssignable(v) {
		b.WriteString(" = " + quote(def))
	}
	b.WriteByte(';')
	return b.String(), hasDoc
}

func serverDefaultAssignable(v *openapi3.ServerVariable) bool {
	if v == nil {
		return false
	}
	if len(v.Enum) == 0 {
		return true
	}
	for _, e := range v.Enum {
		if e == v.Default {
			return true
		}
	}
	return false
}

func serverURLParamNames(url string) []string {
	var out []string
	seen := map[string]struct{}{}
	for i := 0; i < len(url); i++ {
		if url[i] != '{' {
			continue
		}
		j := i + 1
		for j < len(url) && url[j] != '}' {
			j++
		}
		if j >= len(url) {
			break
		}
		if j > i+1 {
			name := url[i+1 : j]
			if _, ok := seen[name]; !ok {
				seen[name] = struct{}{}
				out = append(out, name)
			}
		}
		i = j
	}
	return out
}
