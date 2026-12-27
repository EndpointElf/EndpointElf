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

func finishRoute(r Route, info handlerInfo) Route {
	applyAuthSecurity(&r, info.auth)
	return r
}

func applyAuthSecurity(r *Route, obs authObs) {
	if r == nil {
		return
	}
	if !routeHasAuthGate(*r) {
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

	hasAuthz := hasHeaderParam(*r, "Authorization")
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
	for _, p := range r.Params {
		if p.In != InHeader {
			continue
		}
		if s, ok := apiKeySchemeForHeader(p.Name); ok {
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
	reqs := make([]SecurityRequirement, 0, len(schemes))
	for _, s := range schemes {
		reqs = append(reqs, SecurityRequirement{s.Name: {}})
	}
	r.Security = reqs
}

func routeHasAuthGate(r Route) bool {
	for _, resp := range r.Responses {
		if resp.Status == http.StatusUnauthorized || resp.Status == http.StatusForbidden {
			return true
		}
	}
	return false
}

func hasHeaderParam(r Route, name string) bool {
	want := http.CanonicalHeaderKey(name)
	for _, p := range r.Params {
		if p.In == InHeader && http.CanonicalHeaderKey(p.Name) == want {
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
	if len(a) == 0 {
		return append([]SecurityRequirement(nil), b...)
	}
	if len(b) == 0 {
		return append([]SecurityRequirement(nil), a...)
	}
	seen := map[string]SecurityRequirement{}
	add := func(reqs []SecurityRequirement) {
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
			seen[id] = req
		}
	}
	add(a)
	add(b)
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
