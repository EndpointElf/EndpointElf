package extract

import (
	"net/http"
	"sort"
	"strings"
)

const (
	schemeBearerAuth = "bearerAuth"
	schemeBasicAuth  = "basicAuth"
	schemeAPIKeyAuth = "apiKeyAuth"
	schemeAPIKey     = "apiKey"
	schemeXAuthToken = "xAuthToken"
)

// authObs records auth-scheme signals observed while walking a handler or
// middleware body. Header names themselves come from params; this tracks
// Bearer/Basic prefix checks and r.BasicAuth().
type authObs struct {
	bearerPrefix bool
	basicPrefix  bool
	basicAuth    bool
}

func (a *authObs) merge(b authObs) {
	a.bearerPrefix = a.bearerPrefix || b.bearerPrefix
	a.basicPrefix = a.basicPrefix || b.basicPrefix
	a.basicAuth = a.basicAuth || b.basicAuth
}

func (info *handlerInfo) mergeSecurityProvenance(src handlerInfo) {
	if info == nil {
		return
	}
	info.onPathHeaders = mergeHeaderNames(info.onPathHeaders, src.onPathHeaders)
	info.onPathAuthGate = info.onPathAuthGate || src.onPathAuthGate
}

func finishRoute(r Route, info handlerInfo) Route {
	applyAuthSecurity(&r, info)
	return r
}

func applyAuthSecurity(r *Route, info handlerInfo) {
	if r == nil {
		return
	}
	// Security schemes come only from request-path evidence. Documented
	// params and responses still include uncalled nested literals.
	gates := info.securityGates
	if len(gates) == 0 {
		if !info.onPathAuthGate {
			return
		}
		if alts := gateAlternativesFromInfo(info); len(alts) > 0 {
			gates = [][]SecurityRequirement{alts}
		}
	}
	if m := matcherRequirement(*r); len(m) > 0 {
		gates = append(append([][]SecurityRequirement(nil), gates...), []SecurityRequirement{m})
	}
	reqs := andSecurityGates(gates)
	if len(reqs) == 0 {
		return
	}
	r.Security = reqs
	stripSecurityHeaders(r)
}

// gateAlternativesFromInfo builds one gate's OR alternatives from a single
// handler or middleware's request-path auth observations. Schemes accepted
// within one check (Bearer prefix || X-API-Key) remain alternatives.
func gateAlternativesFromInfo(info handlerInfo) []SecurityRequirement {
	if !info.onPathAuthGate {
		return nil
	}
	schemes := schemesFromInfo(info)
	if len(schemes) == 0 {
		return nil
	}
	reqs := make([]SecurityRequirement, 0, len(schemes))
	for _, s := range schemes {
		reqs = append(reqs, SecurityRequirement{s.Name: {}})
	}
	return reqs
}

func attachSecurityGate(info *handlerInfo) {
	if info == nil {
		return
	}
	alts := gateAlternativesFromInfo(*info)
	if len(alts) == 0 {
		return
	}
	info.securityGates = [][]SecurityRequirement{alts}
}

func (info *handlerInfo) appendSecurityGates(src handlerInfo) {
	if info == nil || len(src.securityGates) == 0 {
		return
	}
	info.securityGates = append(info.securityGates, src.securityGates...)
}

func schemesFromInfo(info handlerInfo) []SecurityScheme {
	var schemes []SecurityScheme
	add := func(s SecurityScheme) {
		if s.Name == "" {
			return
		}
		for _, e := range schemes {
			if e.Name == s.Name {
				return
			}
		}
		schemes = append(schemes, s)
	}

	obs := info.auth
	hasAuthz := false
	for _, n := range info.onPathHeaders {
		if n == http.CanonicalHeaderKey("Authorization") {
			hasAuthz = true
			break
		}
	}
	// r.BasicAuth() reads Authorization internally, so basicAuth does not
	// require a recorded header param. Prefix checks do: an unrelated
	// strings.HasPrefix(other, "Bearer ") on a 401/403 route must not
	// invent bearerAuth/basicAuth.
	hasBasic := obs.basicAuth || (obs.basicPrefix && hasAuthz)
	if hasBasic {
		add(basicAuthScheme())
	}
	if (obs.bearerPrefix && hasAuthz) || (hasAuthz && !hasBasic) {
		add(bearerAuthScheme())
	}
	for _, name := range info.onPathHeaders {
		if s, ok := apiKeySchemeForHeader(name); ok {
			add(s)
		}
	}
	sort.Slice(schemes, func(i, j int) bool {
		return schemes[i].Name < schemes[j].Name
	})
	return schemes
}

func matcherRequirement(r Route) SecurityRequirement {
	req := SecurityRequirement{}
	for _, h := range r.matcherHeaders {
		if s, ok := apiKeySchemeForHeader(h); ok {
			req[s.Name] = []string{}
		}
		if http.CanonicalHeaderKey(h) == "Authorization" {
			req[schemeBearerAuth] = []string{}
			req[schemeBasicAuth] = []string{}
		}
	}
	if len(req) == 0 {
		return nil
	}
	return req
}

// andSecurityGates combines independent gates with AND: the cross product of
// each gate's OR alternatives. A single gate keeps OR behavior. Empty gates
// are skipped (middleware that does not authenticate).
func andSecurityGates(gates [][]SecurityRequirement) []SecurityRequirement {
	var acc []SecurityRequirement
	first := true
	for _, g := range gates {
		if len(g) == 0 {
			continue
		}
		if first {
			acc = append([]SecurityRequirement(nil), g...)
			first = false
			continue
		}
		acc = andTwoGates(acc, g)
	}
	if first {
		return nil
	}
	return uniqueSecurityReqs(acc)
}

func andTwoGates(a, b []SecurityRequirement) []SecurityRequirement {
	out := make([]SecurityRequirement, 0, len(a)*len(b))
	for _, ra := range a {
		for _, rb := range b {
			out = append(out, unionSecurityReq(ra, rb))
		}
	}
	return out
}

func unionSecurityReq(a, b SecurityRequirement) SecurityRequirement {
	out := SecurityRequirement{}
	for k, v := range a {
		out[k] = v
	}
	for k, v := range b {
		out[k] = v
	}
	return out
}

func stripSecurityHeaders(r *Route) {
	if r == nil {
		return
	}
	strip := map[string]bool{}
	for _, req := range r.Security {
		for name := range req {
			s, ok := schemeByName(name)
			if !ok {
				continue
			}
			switch s.Type {
			case "http":
				strip[http.CanonicalHeaderKey("Authorization")] = true
			case "apiKey":
				if s.HeaderName != "" {
					strip[http.CanonicalHeaderKey(s.HeaderName)] = true
				}
			}
		}
	}
	if len(strip) == 0 {
		return
	}
	kept := r.Params[:0]
	for _, p := range r.Params {
		if p.In == InHeader && strip[http.CanonicalHeaderKey(p.Name)] {
			continue
		}
		kept = append(kept, p)
	}
	r.Params = kept
}

func headerParamNames(params []Param) []string {
	if len(params) == 0 {
		return nil
	}
	seen := map[string]bool{}
	var names []string
	for _, p := range params {
		if p.In != InHeader || p.Name == "" {
			continue
		}
		n := http.CanonicalHeaderKey(p.Name)
		if seen[n] {
			continue
		}
		seen[n] = true
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

func mergeHeaderNames(a, b []string) []string {
	if len(b) == 0 {
		return a
	}
	seen := map[string]bool{}
	var out []string
	for _, n := range a {
		n = http.CanonicalHeaderKey(n)
		if n == "" || seen[n] {
			continue
		}
		seen[n] = true
		out = append(out, n)
	}
	for _, n := range b {
		n = http.CanonicalHeaderKey(n)
		if n == "" || seen[n] {
			continue
		}
		seen[n] = true
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

func bearerAuthScheme() SecurityScheme {
	return SecurityScheme{Name: schemeBearerAuth, Type: "http", Scheme: "bearer"}
}

func basicAuthScheme() SecurityScheme {
	return SecurityScheme{Name: schemeBasicAuth, Type: "http", Scheme: "basic"}
}

func apiKeySchemeForHeader(name string) (SecurityScheme, bool) {
	switch http.CanonicalHeaderKey(name) {
	case "X-Api-Key":
		return SecurityScheme{Name: schemeAPIKeyAuth, Type: "apiKey", In: InHeader, HeaderName: "X-Api-Key"}, true
	case "Api-Key":
		return SecurityScheme{Name: schemeAPIKey, Type: "apiKey", In: InHeader, HeaderName: "Api-Key"}, true
	case "X-Auth-Token":
		return SecurityScheme{Name: schemeXAuthToken, Type: "apiKey", In: InHeader, HeaderName: "X-Auth-Token"}, true
	default:
		return SecurityScheme{}, false
	}
}

func schemeByName(name string) (SecurityScheme, bool) {
	switch name {
	case schemeBearerAuth:
		return bearerAuthScheme(), true
	case schemeBasicAuth:
		return basicAuthScheme(), true
	case schemeAPIKeyAuth:
		s, _ := apiKeySchemeForHeader("X-Api-Key")
		return s, true
	case schemeAPIKey:
		s, _ := apiKeySchemeForHeader("Api-Key")
		return s, true
	case schemeXAuthToken:
		s, _ := apiKeySchemeForHeader("X-Auth-Token")
		return s, true
	default:
		return SecurityScheme{}, false
	}
}

func collectSecuritySchemes(routes []Route) []SecurityScheme {
	seen := map[string]SecurityScheme{}
	for _, r := range routes {
		for _, req := range r.Security {
			for name := range req {
				if s, ok := schemeByName(name); ok {
					seen[name] = s
				}
			}
		}
	}
	if len(seen) == 0 {
		return nil
	}
	names := make([]string, 0, len(seen))
	for n := range seen {
		names = append(names, n)
	}
	sort.Strings(names)
	out := make([]SecurityScheme, 0, len(names))
	for _, n := range names {
		out = append(out, seen[n])
	}
	return out
}

func mergeSecurity(a, b []SecurityRequirement) []SecurityRequirement {
	aEmpty, bEmpty := len(a) == 0, len(b) == 0
	if aEmpty && bEmpty {
		return nil
	}
	var reqs []SecurityRequirement
	if aEmpty || bEmpty {
		// Public (no security) OR a protected registration of the same
		// method+path: keep an empty requirement object as an alternative.
		reqs = append(reqs, SecurityRequirement{})
		if aEmpty {
			reqs = append(reqs, b...)
		} else {
			reqs = append(reqs, a...)
		}
	} else {
		reqs = append(reqs, a...)
		reqs = append(reqs, b...)
	}
	return uniqueSecurityReqs(reqs)
}

func uniqueSecurityReqs(reqs []SecurityRequirement) []SecurityRequirement {
	seen := map[string]SecurityRequirement{}
	for _, req := range reqs {
		keys := make([]string, 0, len(req))
		for k := range req {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		id := strings.Join(keys, "\x00")
		if _, ok := seen[id]; ok {
			continue
		}
		if len(req) == 0 {
			seen[id] = SecurityRequirement{}
			continue
		}
		seen[id] = req
	}
	ids := make([]string, 0, len(seen))
	for id := range seen {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	out := make([]SecurityRequirement, 0, len(ids))
	for _, id := range ids {
		out = append(out, seen[id])
	}
	return out
}

func isAuthPrefixLiteral(s string) (bearer, basic bool) {
	s = strings.TrimSpace(s)
	low := strings.ToLower(s)
	switch {
	case low == "bearer" || strings.HasPrefix(low, "bearer"):
		return true, false
	case low == "basic" || strings.HasPrefix(low, "basic"):
		return false, true
	default:
		return false, false
	}
}
