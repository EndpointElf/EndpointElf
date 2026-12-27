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
	if !info.onPathAuthGate {
		return
	}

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
	hasAuthz := onPathOrMatcherHeader(*r, info, "Authorization")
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
	// Header params added outside inspection (gorilla matcher Headers)
	// still count; unused nested-literal headers do not.
	for _, name := range mergeHeaderNames(info.onPathHeaders, r.matcherHeaders) {
		if s, ok := apiKeySchemeForHeader(name); ok {
			add(s)
		}
	}
	if len(schemes) == 0 {
		return
	}

	strip := map[string]bool{}
	for _, s := range schemes {
		switch s.Type {
		case "http":
			strip[http.CanonicalHeaderKey("Authorization")] = true
		case "apiKey":
			if s.HeaderName != "" {
				strip[http.CanonicalHeaderKey(s.HeaderName)] = true
			}
		}
	}
	kept := r.Params[:0]
	for _, p := range r.Params {
		if p.In == InHeader && strip[http.CanonicalHeaderKey(p.Name)] {
			continue
		}
		kept = append(kept, p)
	}
	r.Params = kept

	sort.Slice(schemes, func(i, j int) bool {
		return schemes[i].Name < schemes[j].Name
	})

	matcherScheme := map[string]bool{}
	for _, h := range r.matcherHeaders {
		if s, ok := apiKeySchemeForHeader(h); ok {
			matcherScheme[s.Name] = true
		}
		if http.CanonicalHeaderKey(h) == "Authorization" {
			matcherScheme[schemeBearerAuth] = true
			matcherScheme[schemeBasicAuth] = true
		}
	}
	var matcher, others []SecurityScheme
	for _, s := range schemes {
		if matcherScheme[s.Name] {
			matcher = append(matcher, s)
		} else {
			others = append(others, s)
		}
	}
	andMatcher := func(extra SecurityScheme) SecurityRequirement {
		req := SecurityRequirement{}
		for _, s := range matcher {
			req[s.Name] = []string{}
		}
		if extra.Name != "" {
			req[extra.Name] = []string{}
		}
		return req
	}
	switch {
	case len(matcher) == 0:
		reqs := make([]SecurityRequirement, 0, len(others))
		for _, s := range others {
			reqs = append(reqs, SecurityRequirement{s.Name: {}})
		}
		r.Security = reqs
	case len(others) == 0:
		if len(matcher) == 1 {
			r.Security = []SecurityRequirement{{matcher[0].Name: {}}}
			return
		}
		r.Security = []SecurityRequirement{andMatcher(SecurityScheme{})}
	default:
		reqs := make([]SecurityRequirement, 0, len(others))
		for _, s := range others {
			reqs = append(reqs, andMatcher(s))
		}
		r.Security = reqs
	}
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

func onPathOrMatcherHeader(r Route, info handlerInfo, name string) bool {
	want := http.CanonicalHeaderKey(name)
	for _, n := range info.onPathHeaders {
		if n == want {
			return true
		}
	}
	for _, h := range r.matcherHeaders {
		if http.CanonicalHeaderKey(h) == want {
			return true
		}
	}
	return false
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
