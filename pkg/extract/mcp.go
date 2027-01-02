package extract

import (
	"go/ast"
	"go/token"
	"go/types"
	"net/http"
	"strings"

	"golang.org/x/tools/go/packages"
)

const (
	mcpJSONRPCRequestName  = "JSONRPCRequest"
	mcpJSONRPCResponseName = "JSONRPCResponse"
	mcpJSONRPCVersion      = "2.0"
)

func (p *Program) applyMCPStreamableHTTP(pkg *packages.Package, expr ast.Expr, info *handlerInfo, filterMethod string, schemas map[string]*Schema) {
	if info == nil || !p.reachesMCPStreamableHTTP(pkg, expr, 0, nil) {
		return
	}
	if filterMethod == http.MethodPost {
		info.body = mcpJSONRPCRequestBody(schemas)
		applyMCPJSONRPCSuccess(info, schemas)
		return
	}
	if filterMethod == http.MethodDelete {
		applyMCPDeleteSuccess(info)
	}
}

func mcpJSONRPCRequestBody(schemas map[string]*Schema) *Body {
	return &Body{
		ContentType: "application/json",
		Schema:      mcpNamedSchema(schemas, mcpJSONRPCRequestName, mcpJSONRPCRequestSchema()),
		Required:    true,
	}
}

func mcpJSONRPCResponseBody(schemas map[string]*Schema) *Body {
	sch := mcpNamedSchema(schemas, mcpJSONRPCResponseName, mcpJSONRPCResponseSchema())
	return &Body{
		ContentType: "application/json",
		Schema:      sch,
		Required:    true,
		Alternates: []*Body{{
			ContentType: "text/event-stream",
			Schema:      sch,
			Required:    true,
		}},
	}
}

func mcpJSONRPCRequestSchema() *Schema {
	return &Schema{
		Name: mcpJSONRPCRequestName,
		Type: "object",
		Properties: []Prop{
			{Name: "jsonrpc", Schema: &Schema{Type: "string", Example: mcpJSONRPCVersion}},
			{Name: "method", Schema: &Schema{Type: "string"}},
			{Name: "id", Schema: mcpJSONRPCIDSchema()},
			{Name: "params", Schema: &Schema{Type: "object"}},
		},
		Required: []string{"jsonrpc", "method"},
	}
}

func mcpJSONRPCResponseSchema() *Schema {
	return &Schema{
		Name: mcpJSONRPCResponseName,
		Type: "object",
		Properties: []Prop{
			{Name: "jsonrpc", Schema: &Schema{Type: "string", Example: mcpJSONRPCVersion}},
			{Name: "id", Schema: mcpJSONRPCIDSchema()},
			{Name: "result", Schema: &Schema{Type: "object"}},
			{Name: "error", Schema: &Schema{Type: "object"}},
		},
	}
}

func mcpJSONRPCIDSchema() *Schema {
	// OpenAPI 3.0 oneOf does not admit null when paired with nullable: true,
	// so null is a sibling alternative via anyOf of nullable string/number.
	return &Schema{
		AnyOf: []*Schema{
			{Type: "string", Nullable: true},
			{Type: "number", Nullable: true},
		},
	}
}

func mcpNamedSchema(schemas map[string]*Schema, name string, def *Schema) *Schema {
	if schemas == nil {
		return def
	}
	if existing, ok := schemas[name]; ok && existing != nil {
		if schemasStructurallyEqual(existing, def, schemas, nil) {
			return &Schema{Ref: name}
		}
		return def
	}
	if def != nil {
		def.Name = name
	}
	schemas[name] = def
	return &Schema{Ref: name}
}

func applyMCPJSONRPCSuccess(info *handlerInfo, schemas map[string]*Schema) {
	body := mcpJSONRPCResponseBody(schemas)
	for i := range info.responses {
		if info.responses[i].Status != http.StatusOK {
			continue
		}
		info.responses[i].Body = body
		info.responses[i].Headers = dropHTMLContentTypeHeaders(info.responses[i].Headers)
		return
	}
	info.responses = append(info.responses, Response{
		Status:      http.StatusOK,
		Description: statusText(http.StatusOK),
		Body:        body,
	})
}

func applyMCPDeleteSuccess(info *handlerInfo) {
	for i := range info.responses {
		if info.responses[i].Status != http.StatusOK {
			continue
		}
		info.responses[i].Headers = dropHTMLContentTypeHeaders(info.responses[i].Headers)
		info.responses[i].Body = dropHTMLBody(info.responses[i].Body)
		return
	}
	info.responses = append(info.responses, Response{
		Status:      http.StatusOK,
		Description: statusText(http.StatusOK),
	})
}

func dropHTMLContentTypeHeaders(hs []Header) []Header {
	if len(hs) == 0 {
		return hs
	}
	out := hs[:0]
	for _, h := range hs {
		if strings.EqualFold(h.Name, "Content-Type") && strings.Contains(strings.ToLower(h.Description), "text/html") {
			continue
		}
		out = append(out, h)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func dropHTMLBody(b *Body) *Body {
	if b == nil {
		return nil
	}
	if htmlContentType(b.ContentType) {
		return nil
	}
	var alts []*Body
	for _, a := range b.Alternates {
		if a == nil || htmlContentType(a.ContentType) {
			continue
		}
		alts = append(alts, a)
	}
	if len(alts) == len(b.Alternates) {
		return b
	}
	out := *b
	out.Alternates = alts
	return &out
}

func htmlContentType(ct string) bool {
	return strings.Contains(strings.ToLower(ct), "text/html")
}

func (p *Program) isMCPStreamableHTTPCall(pkg *packages.Package, call *ast.CallExpr) bool {
	if call == nil {
		return false
	}
	sc := p.resolveCall(pkg, call)
	if sc.Name != "NewStreamableHTTPHandler" {
		return false
	}
	if sc.PkgPath == pkgMCP {
		return true
	}
	sel, ok := unparen(call.Fun).(*ast.SelectorExpr)
	return ok && p.isPkgName(pkg, sel.X, pkgMCP)
}

func (p *Program) reachesMCPStreamableHTTP(pkg *packages.Package, expr ast.Expr, depth int, seen map[token.Pos]bool) bool {
	if pkg == nil || expr == nil || depth > maxHandlerDepth {
		return false
	}
	if seen == nil {
		seen = map[token.Pos]bool{}
	}
	expr = unparen(expr)
	if expr.Pos().IsValid() {
		if seen[expr.Pos()] {
			return false
		}
		seen[expr.Pos()] = true
	}
	switch e := expr.(type) {
	case *ast.CallExpr:
		if p.isMCPStreamableHTTPCall(pkg, e) {
			return true
		}
		if bodyPkg, body, _, _ := p.constructorCallBody(pkg, e); body != nil {
			if p.bodyReachesMCPStreamableHTTP(bodyPkg, body, depth+1, seen) {
				return true
			}
		}
		for i, a := range e.Args {
			if !p.shouldFollowHandlerArg(pkg, e, i) {
				continue
			}
			if p.reachesMCPStreamableHTTP(pkg, a, depth+1, seen) {
				return true
			}
		}
		return p.reachesMCPStreamableHTTP(pkg, e.Fun, depth+1, seen)
	case *ast.Ident:
		obj := p.objectOf(pkg, e)
		for _, init := range p.varInits[obj] {
			if p.reachesMCPStreamableHTTP(pkg, init.expr, depth+1, seen) {
				return true
			}
		}
		if init := p.findObjAssign(pkg, obj, e); init != nil && p.reachesMCPStreamableHTTP(pkg, init, depth+1, seen) {
			return true
		}
	case *ast.SelectorExpr:
		for _, init := range p.handlerFieldInits(pkg, e) {
			initPkg := init.pkg
			if initPkg == nil {
				initPkg = pkg
			}
			if p.reachesMCPStreamableHTTP(initPkg, init.expr, depth+1, seen) {
				return true
			}
		}
		if t := p.typeOf(pkg, e.X); t != nil && e.Sel != nil {
			if fn := lookupMethod(t, e.Sel.Name); fn != nil {
				if pkg2, decl := p.findFuncDecl(fn); decl != nil && decl.Body != nil {
					if pkg2 == nil {
						pkg2 = pkg
					}
					if p.bodyReachesMCPStreamableHTTP(pkg2, decl.Body, depth+1, seen) {
						return true
					}
				}
			}
		}
	case *ast.FuncLit:
		return p.bodyReachesMCPStreamableHTTP(pkg, e.Body, depth+1, seen)
	case *ast.UnaryExpr:
		return p.reachesMCPStreamableHTTP(pkg, e.X, depth+1, seen)
	case *ast.ParenExpr:
		return p.reachesMCPStreamableHTTP(pkg, e.X, depth, seen)
	}
	for _, h := range p.resolveHandler(pkg, expr, depth) {
		if h.body == nil {
			continue
		}
		hPkg := h.pkg
		if hPkg == nil {
			hPkg = pkg
		}
		if p.bodyReachesMCPStreamableHTTP(hPkg, h.body, depth+1, seen) {
			return true
		}
	}
	return false
}

func (p *Program) bodyReachesMCPStreamableHTTP(pkg *packages.Package, body *ast.BlockStmt, depth int, seen map[token.Pos]bool) bool {
	if pkg == nil || body == nil || depth > maxHandlerDepth {
		return false
	}
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		if found || n == nil {
			return false
		}
		if _, isLit := n.(*ast.FuncLit); isLit {
			return false
		}
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		if p.isMCPStreamableHTTPCall(pkg, call) {
			found = true
			return false
		}
		sc := p.resolveCall(pkg, call)
		if sc.Name == "ServeHTTP" && sc.RecvExpr != nil {
			if p.reachesMCPStreamableHTTP(pkg, sc.RecvExpr, depth+1, seen) {
				found = true
				return false
			}
		}
		for i, a := range call.Args {
			if !p.shouldFollowHandlerArg(pkg, call, i) {
				continue
			}
			if p.reachesMCPStreamableHTTP(pkg, a, depth+1, seen) {
				found = true
				return false
			}
		}
		return true
	})
	return found
}

func (p *Program) handlerFieldInits(pkg *packages.Package, sel *ast.SelectorExpr) []fieldInit {
	if sel == nil || sel.Sel == nil {
		return nil
	}
	if inits, ok := p.instanceFieldInits(pkg, sel); ok {
		return inits
	}
	var out []fieldInit
	seenType := map[string]bool{}
	var typesToScan []types.Type
	if t := p.typeOf(pkg, sel.X); t != nil {
		typesToScan = append(typesToScan, t)
	}
	typesToScan = append(typesToScan, p.concreteRecvTypes(pkg, sel.X, 0)...)
	for _, t := range typesToScan {
		if t == nil {
			continue
		}
		u := deref(types.Unalias(t))
		if u == nil {
			continue
		}
		key := u.String()
		if seenType[key] {
			continue
		}
		seenType[key] = true
		out = append(out, p.fieldInitsOf(t, sel.Sel.Name)...)
	}
	return out
}
