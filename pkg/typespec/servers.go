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
	if !g.hasNestedServers() {
		return
	}
	b.WriteString("// path-level and operation-level OpenAPI servers are omitted; @server only targets namespaces\n")
	slog.Warn("typespec: omitting path-level and operation-level OpenAPI servers")
}

func (g *generator) hasNestedServers() bool {
	if g.doc == nil || g.doc.Paths == nil {
		return false
	}
	for _, item := range g.doc.Paths.Map() {
		if item == nil {
			continue
		}
		if len(item.Servers) > 0 {
			return true
		}
		for _, op := range item.Operations() {
			if op != nil && op.Servers != nil && len(*op.Servers) > 0 {
				return true
			}
		}
	}
	return false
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
	if def != "" {
		b.WriteString(" = " + quote(def))
	}
	b.WriteByte(';')
	return b.String(), hasDoc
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
