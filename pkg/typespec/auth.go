package typespec

import (
	"fmt"
	"log/slog"
	"sort"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
)

func (g *generator) writeDocumentAuth(b *strings.Builder) {
	if g.doc == nil || len(g.doc.Security) == 0 {
		return
	}
	g.writeAuthDirective(b, "", g.doc.Security)
}

func (g *generator) writeOperationAuth(b *strings.Builder, indent string, op *openapi3.Operation) {
	if op == nil || op.Security == nil {
		return
	}
	if len(*op.Security) == 0 {
		fmt.Fprintf(b, "%s@useAuth(NoAuth)\n", indent)
		return
	}
	g.writeAuthDirective(b, indent, *op.Security)
}

func (g *generator) writeAuthDirective(b *strings.Builder, indent string, reqs openapi3.SecurityRequirements) {
	expr, comments := g.authExpr(reqs)
	for _, c := range comments {
		fmt.Fprintf(b, "%s// %s\n", indent, c)
	}
	if expr == "" {
		return
	}
	fmt.Fprintf(b, "%s@useAuth(%s)\n", indent, expr)
}

func (g *generator) operationAuthUnrepresentable(op *openapi3.Operation) (reason string, comments []string, ok bool) {
	if op == nil || op.Security == nil || len(*op.Security) == 0 {
		return "", nil, false
	}
	expr, comments := g.authExpr(*op.Security)
	if expr != "" {
		return "", comments, false
	}
	return formatSecurityRequirements(*op.Security), comments, true
}

func (g *generator) documentAuthUnrepresentable() (reason string, comments []string, ok bool) {
	if g.doc == nil || len(g.doc.Security) == 0 {
		return "", nil, false
	}
	expr, comments := g.authExpr(g.doc.Security)
	if expr != "" {
		return "", comments, false
	}
	return formatSecurityRequirements(g.doc.Security), comments, true
}

func (g *generator) authExpr(reqs openapi3.SecurityRequirements) (expr string, comments []string) {
	var orParts []string
	for _, req := range reqs {
		if len(req) == 0 {
			orParts = append(orParts, "NoAuth")
			continue
		}
		keys := make([]string, 0, len(req))
		for k := range req {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var andParts []string
		ok := true
		for _, name := range keys {
			part, note, supported := g.schemeExpr(name, req[name])
			if note != "" {
				comments = append(comments, note)
			}
			if !supported {
				ok = false
				continue
			}
			andParts = append(andParts, part)
		}
		if !ok {
			comments = append(comments, "dropped security requirement "+formatSecurityRequirement(req))
			continue
		}
		switch len(andParts) {
		case 0:
		case 1:
			orParts = append(orParts, andParts[0])
		default:
			orParts = append(orParts, "["+strings.Join(andParts, ", ")+"]")
		}
	}
	return strings.Join(orParts, " | "), comments
}

func (g *generator) schemeExpr(name string, scopes []string) (expr, comment string, ok bool) {
	s := g.resolveSecurityScheme(name)
	if s == nil {
		msg := fmt.Sprintf("security scheme %s: missing or unresolved", quote(name))
		g.warnAuth(name, "missing or unresolved")
		return "", msg, false
	}
	switch strings.ToLower(s.Type) {
	case "apikey":
		loc, locOK := apiKeyLocation(s.In)
		if !locOK || s.Name == "" {
			reason := fmt.Sprintf("apiKey in=%q name=%q is not supported", s.In, s.Name)
			g.warnAuth(name, reason)
			return "", "security scheme " + quote(name) + ": " + reason, false
		}
		return fmt.Sprintf("ApiKeyAuth<ApiKeyLocation.%s, %s>", loc, quote(s.Name)), g.roleListComment(name, scopes), true
	case "http":
		switch strings.ToLower(s.Scheme) {
		case "basic":
			return "BasicAuth", g.roleListComment(name, scopes), true
		case "bearer":
			return "BearerAuth", g.roleListComment(name, scopes), true
		default:
			reason := fmt.Sprintf("http scheme %q is not supported by @typespec/http", s.Scheme)
			g.warnAuth(name, reason)
			return "", "security scheme " + quote(name) + ": " + reason, false
		}
	case "oauth2":
		flows, flowOK := oauth2FlowExprs(s.Flows, scopes)
		if !flowOK {
			reason := "oauth2 scheme has no supported flows"
			g.warnAuth(name, reason)
			return "", "security scheme " + quote(name) + ": " + reason, false
		}
		expr = "OAuth2Auth<[" + strings.Join(flows, ", ") + "]"
		if len(scopes) > 0 {
			expr += ", " + stringLiteralArray(scopes)
		}
		expr += ">"
		return expr, "", true
	case "openidconnect":
		if s.OpenIdConnectUrl == "" {
			reason := "openIdConnect scheme is missing openIdConnectUrl"
			g.warnAuth(name, reason)
			return "", "security scheme " + quote(name) + ": " + reason, false
		}
		expr = "OpenIdConnectAuth<" + quote(s.OpenIdConnectUrl)
		if len(scopes) > 0 {
			expr += ", " + stringLiteralArray(scopes)
		}
		expr += ">"
		return expr, "", true
	default:
		reason := fmt.Sprintf("type %q is not supported by @typespec/http", s.Type)
		g.warnAuth(name, reason)
		return "", "security scheme " + quote(name) + ": " + reason, false
	}
}

func (g *generator) roleListComment(name string, scopes []string) string {
	if len(scopes) == 0 {
		return ""
	}
	slog.Warn("typespec: omitting role/scope list from non-oauth2 security scheme", "scheme", name)
	return fmt.Sprintf("security scheme %s: OpenAPI role/scope list %s is not representable on this scheme and was omitted", quote(name), stringLiteralArray(scopes))
}

func (g *generator) resolveSecurityScheme(name string) *openapi3.SecurityScheme {
	return g.resolveSecuritySchemeDepth(name, 0)
}

func (g *generator) resolveSecuritySchemeDepth(name string, depth int) *openapi3.SecurityScheme {
	if name == "" || g.doc == nil || g.doc.Components == nil || depth > 16 {
		return nil
	}
	ref, ok := g.doc.Components.SecuritySchemes[name]
	if !ok || ref == nil {
		return nil
	}
	if ref.Value != nil {
		return ref.Value
	}
	if ref.Ref == "" {
		return nil
	}
	next, ok := componentName(ref.Ref, "securitySchemes")
	if !ok || next == name {
		return nil
	}
	return g.resolveSecuritySchemeDepth(next, depth+1)
}

func (g *generator) warnAuth(name, reason string) {
	if g.authWarned == nil {
		g.authWarned = map[string]struct{}{}
	}
	key := name + "\x00" + reason
	if _, seen := g.authWarned[key]; seen {
		return
	}
	g.authWarned[key] = struct{}{}
	slog.Warn("typespec: omitting security scheme from @useAuth", "scheme", name, "reason", reason)
}

func apiKeyLocation(in string) (string, bool) {
	switch strings.ToLower(in) {
	case "header":
		return "header", true
	case "query":
		return "query", true
	case "cookie":
		return "cookie", true
	default:
		return "", false
	}
}

func oauth2FlowExprs(flows *openapi3.OAuthFlows, requiredScopes []string) ([]string, bool) {
	if flows == nil {
		return nil, false
	}
	var out []string
	if f := flows.AuthorizationCode; f != nil {
		out = append(out, oauth2FlowExpr("authorizationCode", f, true, true, requiredScopes))
	}
	if f := flows.Implicit; f != nil {
		out = append(out, oauth2FlowExpr("implicit", f, true, false, requiredScopes))
	}
	if f := flows.Password; f != nil {
		out = append(out, oauth2FlowExpr("password", f, false, true, requiredScopes))
	}
	if f := flows.ClientCredentials; f != nil {
		out = append(out, oauth2FlowExpr("clientCredentials", f, false, true, requiredScopes))
	}
	return out, len(out) > 0
}

func oauth2FlowExpr(kind string, flow *openapi3.OAuthFlow, authURL, tokenURL bool, requiredScopes []string) string {
	var b strings.Builder
	b.WriteString("{ type: OAuth2FlowType.")
	b.WriteString(kind)
	b.WriteByte(';')
	if authURL && flow.AuthorizationURL != "" {
		b.WriteString(" authorizationUrl: ")
		b.WriteString(quote(flow.AuthorizationURL))
		b.WriteByte(';')
	}
	if tokenURL && flow.TokenURL != "" {
		b.WriteString(" tokenUrl: ")
		b.WriteString(quote(flow.TokenURL))
		b.WriteByte(';')
	}
	if flow.RefreshURL != "" {
		b.WriteString(" refreshUrl: ")
		b.WriteString(quote(flow.RefreshURL))
		b.WriteByte(';')
	}
	if len(requiredScopes) > 0 {
		b.WriteString(" scopes: ")
		b.WriteString(stringLiteralArray(requiredScopes))
		b.WriteByte(';')
	}
	b.WriteString(" }")
	return b.String()
}

func stringLiteralArray(values []string) string {
	parts := make([]string, len(values))
	for i, v := range values {
		parts[i] = quote(v)
	}
	return "[" + strings.Join(parts, ", ") + "]"
}

func formatSecurityRequirements(reqs openapi3.SecurityRequirements) string {
	parts := make([]string, 0, len(reqs))
	for _, req := range reqs {
		parts = append(parts, formatSecurityRequirement(req))
	}
	return strings.Join(parts, " | ")
}

func formatSecurityRequirement(req openapi3.SecurityRequirement) string {
	keys := make([]string, 0, len(req))
	for k := range req {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		if len(req[k]) > 0 {
			parts = append(parts, quote(k)+" "+stringLiteralArray(req[k]))
		} else {
			parts = append(parts, quote(k))
		}
	}
	if len(parts) == 0 {
		return "NoAuth"
	}
	if len(parts) == 1 {
		return parts[0]
	}
	return "[" + strings.Join(parts, ", ") + "]"
}
