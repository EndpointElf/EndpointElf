package extract_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/stretchr/testify/require"
)

func TestExtract_StdlibCookieAuth(t *testing.T) {
	spec := mustExtract(t, "stdlib/cookieauth", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /items")
	require.Contains(t, got, "GET /pair")
	require.Contains(t, got, "GET /keys")
	require.Contains(t, got, "GET /prefs")
	require.Contains(t, got, "GET /anon")
	require.Contains(t, got, "GET /emptyval")
	require.Contains(t, got, "GET /altcookies")
	require.Contains(t, got, "GET /eithercookie")
	require.Contains(t, got, "GET /cookieorkey")
	require.Contains(t, got, "GET /reassignboth")
	require.Contains(t, got, "GET /errfallback")
	require.Contains(t, got, "GET /nestedalt")
	require.Contains(t, got, "GET /overlap")
	require.Contains(t, got, "GET /longor")
	require.Contains(t, got, "GET /orboth")
	require.Contains(t, got, "GET /orerr")
	require.Contains(t, got, "GET /initreassign")
	require.Contains(t, got, "GET /branchreassign")
	require.Contains(t, got, "GET /nocookie")
	require.Contains(t, got, "GET /nocookieis")
	require.Contains(t, got, "GET /public")

	items := got["GET /items"]
	require.Equal(t, []extract.SecurityRequirement{{"cookieAuth": {}}}, items.Security)
	require.True(t, hasStatus(items, http.StatusUnauthorized))
	require.True(t, hasStatus(items, http.StatusOK))

	pair := got["GET /pair"]
	require.Equal(t, []extract.SecurityRequirement{
		{"cookieAuth": {}, "cookieAuth2": {}},
	}, pair.Security)
	require.True(t, hasStatus(pair, http.StatusForbidden))
	require.True(t, hasStatus(pair, http.StatusOK))

	keys := got["GET /keys"]
	requireAPIKeyAuth(t, keys)
	require.False(t, hasSecurityScheme(keys, "cookieAuth"))
	require.True(t, hasStatus(keys, http.StatusUnauthorized))

	for _, key := range []string{"GET /prefs", "GET /anon", "GET /public"} {
		r := got[key]
		require.Empty(t, r.Security, "%s must stay public", key)
		require.False(t, hasSecurityScheme(r, "cookieAuth"), key)
		require.True(t, hasStatus(r, http.StatusOK), key)
		require.False(t, hasStatus(r, http.StatusUnauthorized), key)
		require.False(t, hasStatus(r, http.StatusForbidden), key)
	}

	emptyval := got["GET /emptyval"]
	require.Empty(t, emptyval.Security, "present empty cookie reject must stay public")
	require.False(t, hasSecurityScheme(emptyval, "cookieAuth"))
	require.True(t, hasStatus(emptyval, http.StatusForbidden))
	require.True(t, hasStatus(emptyval, http.StatusOK))

	cookieAlts := []extract.SecurityRequirement{{"cookieAuth": {}}, {"cookieAuth2": {}}}
	altcookies := got["GET /altcookies"]
	require.Equal(t, cookieAlts, altcookies.Security)
	require.True(t, hasStatus(altcookies, http.StatusForbidden))
	require.True(t, hasStatus(altcookies, http.StatusOK))

	eithercookie := got["GET /eithercookie"]
	require.Equal(t, cookieAlts, eithercookie.Security)
	require.True(t, hasStatus(eithercookie, http.StatusForbidden))
	require.True(t, hasStatus(eithercookie, http.StatusOK))

	cookieorkey := got["GET /cookieorkey"]
	require.Equal(t, []extract.SecurityRequirement{
		{"apiKeyAuth": {}},
		{"cookieAuth": {}},
	}, cookieorkey.Security)
	require.True(t, hasStatus(cookieorkey, http.StatusForbidden))
	require.True(t, hasStatus(cookieorkey, http.StatusOK))

	reassignboth := got["GET /reassignboth"]
	require.Equal(t, []extract.SecurityRequirement{
		{"cookieAuth": {}, "cookieAuth2": {}},
	}, reassignboth.Security)
	require.True(t, hasStatus(reassignboth, http.StatusForbidden))
	require.True(t, hasStatus(reassignboth, http.StatusOK))

	errfallback := got["GET /errfallback"]
	require.Equal(t, cookieAlts, errfallback.Security)
	require.True(t, hasStatus(errfallback, http.StatusForbidden))
	require.True(t, hasStatus(errfallback, http.StatusOK))

	nestedalt := got["GET /nestedalt"]
	require.Equal(t, cookieAlts, nestedalt.Security)
	require.True(t, hasStatus(nestedalt, http.StatusForbidden))
	require.True(t, hasStatus(nestedalt, http.StatusOK))

	overlap := got["GET /overlap"]
	require.Equal(t, []extract.SecurityRequirement{{"cookieAuth": {}}}, overlap.Security)
	require.False(t, hasSecurityScheme(overlap, "cookieAuth2"))
	require.True(t, hasStatus(overlap, http.StatusForbidden))
	require.True(t, hasStatus(overlap, http.StatusOK))

	longor := got["GET /longor"]
	require.Empty(t, longor.Security, "path OR chain must stay public")
	require.False(t, hasSecurityScheme(longor, "cookieAuth"))
	require.True(t, hasStatus(longor, http.StatusForbidden))
	require.True(t, hasStatus(longor, http.StatusOK))

	bothCookies := []extract.SecurityRequirement{
		{"cookieAuth": {}, "cookieAuth2": {}},
	}
	for _, key := range []string{"GET /orboth", "GET /orerr", "GET /initreassign", "GET /branchreassign"} {
		r := got[key]
		require.Equal(t, bothCookies, r.Security, key)
		require.True(t, hasStatus(r, http.StatusForbidden), key)
		require.True(t, hasStatus(r, http.StatusOK), key)
	}

	for _, key := range []string{"GET /nocookie", "GET /nocookieis"} {
		r := got[key]
		require.Equal(t, []extract.SecurityRequirement{{"cookieAuth": {}}}, r.Security, key)
		require.False(t, hasSecurityScheme(r, "cookieAuth2"), key)
		require.True(t, hasStatus(r, http.StatusForbidden), key)
		require.True(t, hasStatus(r, http.StatusOK), key)
	}

	names := map[string]extract.SecurityScheme{}
	for _, s := range spec.SecuritySchemes {
		names[s.Name] = s
	}
	require.Equal(t, "apiKey", names["cookieAuth"].Type)
	require.Equal(t, "cookie", names["cookieAuth"].In)
	require.Equal(t, "session", names["cookieAuth"].HeaderName)
	require.Equal(t, "apiKey", names["cookieAuth2"].Type)
	require.Equal(t, "cookie", names["cookieAuth2"].In)
	require.Equal(t, "token", names["cookieAuth2"].HeaderName)
	require.Equal(t, "apiKey", names["apiKeyAuth"].Type)
	require.Equal(t, "header", names["apiKeyAuth"].In)
}

func TestExtract_GorillaCookieAuth(t *testing.T) {
	spec := mustExtract(t, "gorilla/cookieauth", extract.Options{Engine: "gorilla"})
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /items")
	require.Contains(t, got, "GET /accounts")
	require.Contains(t, got, "GET /held")
	require.Contains(t, got, "GET /roster")
	require.Contains(t, got, "GET /members")
	require.Contains(t, got, "GET /keys")
	require.Contains(t, got, "GET /prefs")
	require.Contains(t, got, "GET /theme")
	require.Contains(t, got, "GET /start")
	require.Contains(t, got, "GET /guest")
	require.Contains(t, got, "GET /callback")
	require.Contains(t, got, "GET /decoy")
	require.Contains(t, got, "GET /public")

	cookieReq := []extract.SecurityRequirement{{"cookieAuth": {}}}
	items := got["GET /items"]
	require.Equal(t, cookieReq, items.Security)
	require.True(t, hasStatus(items, http.StatusForbidden))
	require.True(t, hasStatus(items, http.StatusOK))

	accounts := got["GET /accounts"]
	require.Equal(t, cookieReq, accounts.Security)
	require.True(t, hasStatus(accounts, http.StatusForbidden))
	require.True(t, hasStatus(accounts, http.StatusOK))

	held := got["GET /held"]
	require.Equal(t, cookieReq, held.Security)
	require.True(t, hasStatus(held, http.StatusForbidden))
	require.True(t, hasStatus(held, http.StatusOK))

	roster := got["GET /roster"]
	require.Equal(t, cookieReq, roster.Security)
	require.True(t, hasStatus(roster, http.StatusForbidden))
	require.True(t, hasStatus(roster, http.StatusOK))

	members := got["GET /members"]
	require.Equal(t, cookieReq, members.Security)
	require.True(t, hasStatus(members, http.StatusForbidden))
	require.True(t, hasStatus(members, http.StatusOK))

	keys := got["GET /keys"]
	requireAPIKeyAuth(t, keys)
	require.False(t, hasSecurityScheme(keys, "cookieAuth"))
	require.True(t, hasStatus(keys, http.StatusForbidden))

	for _, key := range []string{"GET /prefs", "GET /theme", "GET /public"} {
		r := got[key]
		require.Empty(t, r.Security, "%s must stay public", key)
		require.False(t, hasSecurityScheme(r, "cookieAuth"), key)
		require.True(t, hasStatus(r, http.StatusOK), key)
		require.False(t, hasStatus(r, http.StatusUnauthorized), key)
		require.False(t, hasStatus(r, http.StatusForbidden), key)
	}

	for _, key := range []string{"GET /start", "GET /callback", "GET /decoy"} {
		r := got[key]
		require.Empty(t, r.Security, "%s must stay public", key)
		require.False(t, hasSecurityScheme(r, "cookieAuth"), key)
		require.False(t, hasSecurityScheme(r, "cookieAuth2"), key)
		require.True(t, hasStatus(r, http.StatusForbidden), key)
	}

	guest := got["GET /guest"]
	require.Empty(t, guest.Security, "guest-only loggedIn reject must stay public")
	require.False(t, hasSecurityScheme(guest, "cookieAuth"))
	require.True(t, hasStatus(guest, http.StatusForbidden))
	require.True(t, hasStatus(guest, http.StatusOK))
	require.True(t, hasStatus(got["GET /start"], http.StatusTemporaryRedirect))
	require.True(t, hasStatus(got["GET /callback"], http.StatusOK))
	require.True(t, hasStatus(got["GET /decoy"], http.StatusOK))

	require.Len(t, spec.SecuritySchemes, 2)
	names := map[string]extract.SecurityScheme{}
	for _, s := range spec.SecuritySchemes {
		names[s.Name] = s
	}
	require.Equal(t, "apiKey", names["cookieAuth"].Type)
	require.Equal(t, "cookie", names["cookieAuth"].In)
	require.Equal(t, "session", names["cookieAuth"].HeaderName)
	require.Equal(t, "apiKey", names["apiKeyAuth"].Type)
	require.Equal(t, "header", names["apiKeyAuth"].In)
	require.Equal(t, "X-Api-Key", names["apiKeyAuth"].HeaderName)
}

func TestExtract_StdlibAuthSecurity(t *testing.T) {
	spec := mustExtract(t, "stdlib/authsecurity", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /apikey")
	require.Contains(t, got, "GET /bearer")
	require.Contains(t, got, "GET /basic")
	require.Contains(t, got, "GET /decoy")
	require.Contains(t, got, "GET /ratelimit")
	require.Contains(t, got, "GET /payment")
	require.Contains(t, got, "GET /passthrough")
	require.Contains(t, got, "GET /headerpair")
	require.Contains(t, got, "GET /orskip")
	require.Contains(t, got, "GET /public")

	apikey := got["GET /apikey"]
	requireAPIKeyAuth(t, apikey)
	require.True(t, hasStatus(apikey, http.StatusUnauthorized))
	require.True(t, hasStatus(apikey, http.StatusOK))
	require.False(t, hasBearerAuth(apikey))

	bearer := got["GET /bearer"]
	requireBearerAuth(t, bearer)
	require.True(t, hasStatus(bearer, http.StatusUnauthorized))
	require.True(t, hasStatus(bearer, http.StatusOK))
	require.False(t, hasSecurityScheme(bearer, "apiKeyAuth"))

	basic := got["GET /basic"]
	require.True(t, hasSecurityScheme(basic, "basicAuth"))
	require.True(t, hasStatus(basic, http.StatusUnauthorized))
	require.True(t, hasStatus(basic, http.StatusOK))
	require.False(t, hasBearerAuth(basic))
	require.False(t, hasParam(basic, extract.InHeader, "Authorization"))

	decoy := got["GET /decoy"]
	require.True(t, hasStatus(decoy, http.StatusUnauthorized))
	require.True(t, hasStatus(decoy, http.StatusOK))
	require.Empty(t, decoy.Security)
	requireNoBearerAuth(t, decoy)
	require.True(t, hasParam(decoy, extract.InQuery, "q"))

	ratelimit := got["GET /ratelimit"]
	require.True(t, hasStatus(ratelimit, http.StatusTooManyRequests))
	require.True(t, hasStatus(ratelimit, http.StatusOK))
	require.Empty(t, ratelimit.Security)
	requireNoBearerAuth(t, ratelimit)

	payment := got["GET /payment"]
	require.True(t, hasStatus(payment, http.StatusPaymentRequired))
	require.True(t, hasStatus(payment, http.StatusOK))
	require.True(t, hasParam(payment, extract.InHeader, "X-Payment"))
	require.True(t, hasParam(payment, extract.InHeader, "PAYMENT-SIGNATURE"))
	require.Empty(t, payment.Security)

	passthrough := got["GET /passthrough"]
	require.True(t, hasStatus(passthrough, http.StatusOK))
	require.False(t, hasStatus(passthrough, http.StatusUnauthorized))
	require.False(t, hasStatus(passthrough, http.StatusPaymentRequired))
	require.Empty(t, passthrough.Security)
	require.Empty(t, passthrough.Params)

	public := got["GET /public"]
	require.True(t, hasStatus(public, http.StatusOK))
	require.False(t, hasStatus(public, http.StatusUnauthorized))
	require.False(t, hasStatus(public, http.StatusForbidden))
	require.False(t, hasStatus(public, http.StatusPaymentRequired))
	require.Empty(t, public.Security)
	require.Empty(t, public.Params)

	headerpair := got["GET /headerpair"]
	require.Equal(t, []extract.SecurityRequirement{
		{"apiKeyAuth": {}},
		{"xAuthToken": {}},
	}, headerpair.Security)
	require.True(t, hasStatus(headerpair, http.StatusForbidden))
	require.True(t, hasStatus(headerpair, http.StatusOK))

	orskip := got["GET /orskip"]
	requireBearerAuth(t, orskip)
	require.False(t, hasSecurityScheme(orskip, "apiKeyAuth"))
	require.False(t, hasSecurityScheme(orskip, "xAuthToken"))
	require.True(t, hasStatus(orskip, http.StatusUnauthorized))
	require.True(t, hasStatus(orskip, http.StatusOK))

	require.Len(t, spec.SecuritySchemes, 4)
	names := map[string]extract.SecurityScheme{}
	for _, s := range spec.SecuritySchemes {
		names[s.Name] = s
	}
	require.Equal(t, "http", names["bearerAuth"].Type)
	require.Equal(t, "bearer", names["bearerAuth"].Scheme)
	require.Equal(t, "http", names["basicAuth"].Type)
	require.Equal(t, "basic", names["basicAuth"].Scheme)
	require.Equal(t, "apiKey", names["apiKeyAuth"].Type)
	require.Equal(t, "header", names["apiKeyAuth"].In)
	require.Equal(t, "X-Api-Key", names["apiKeyAuth"].HeaderName)
	require.Equal(t, "apiKey", names["xAuthToken"].Type)
	require.Equal(t, "header", names["xAuthToken"].In)
	require.Equal(t, "X-Auth-Token", names["xAuthToken"].HeaderName)
}

func TestExtract_GorillaAuthSecurity(t *testing.T) {
	spec := mustExtract(t, "gorilla/authsecurity", extract.Options{Engine: "gorilla"})
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /api/sources")
	require.Contains(t, got, "GET /api/recalls/{id}")
	require.Contains(t, got, "GET /admin/users")
	require.Contains(t, got, "POST /mcp")

	sources := got["GET /api/sources"]
	require.True(t, hasStatus(sources, http.StatusUnauthorized))
	require.True(t, hasStatus(sources, http.StatusPaymentRequired))
	require.True(t, hasStatus(sources, http.StatusOK))
	require.False(t, hasStatus(sources, http.StatusNoContent), "OPTIONS preflight 204 must not attach to GET")
	requireBearerAuth(t, sources)
	requireAPIKeyAuth(t, sources)
	require.True(t, hasParam(sources, extract.InHeader, "X-Payment"))
	require.Equal(t, []extract.SecurityRequirement{
		{"apiKeyAuth": {}},
		{"bearerAuth": {}},
	}, sources.Security)

	public := got["GET /api/recalls/{id}"]
	require.True(t, hasStatus(public, http.StatusOK))
	require.False(t, hasStatus(public, http.StatusUnauthorized))
	require.False(t, hasStatus(public, http.StatusPaymentRequired))
	require.False(t, hasStatus(public, http.StatusForbidden))
	require.Empty(t, public.Security)
	require.False(t, hasParam(public, extract.InHeader, "Authorization"))
	require.False(t, hasParam(public, extract.InHeader, "X-API-Key"))
	require.False(t, hasParam(public, extract.InHeader, "X-Payment"))

	admin := got["GET /admin/users"]
	requireBearerAuth(t, admin)
	require.True(t, hasStatus(admin, http.StatusUnauthorized))
	require.False(t, hasSecurityScheme(admin, "apiKeyAuth"))

	mcp := got["POST /mcp"]
	require.True(t, hasStatus(mcp, http.StatusUnauthorized))
	require.True(t, hasStatus(mcp, http.StatusPaymentRequired))
	requireBearerAuth(t, mcp)
	requireAPIKeyAuth(t, mcp)
	require.True(t, hasParam(mcp, extract.InHeader, "X-Payment"))
}

func TestExtract_ChiAuthSecurity(t *testing.T) {
	spec := mustExtract(t, "chi/authsecurity", extract.Options{Engine: "chi"})
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /public")
	require.Contains(t, got, "GET /search/sources")
	require.Contains(t, got, "GET /secret")

	public := got["GET /public"]
	require.True(t, hasStatus(public, http.StatusNoContent))
	require.False(t, hasStatus(public, http.StatusUnauthorized))
	require.False(t, hasStatus(public, http.StatusPaymentRequired))
	require.Empty(t, public.Security)
	requireNoBearerAuth(t, public)

	sources := got["GET /search/sources"]
	require.True(t, hasStatus(sources, http.StatusUnauthorized))
	require.True(t, hasStatus(sources, http.StatusPaymentRequired))
	require.True(t, hasStatus(sources, http.StatusOK))
	require.False(t, hasStatus(sources, http.StatusNoContent), "OPTIONS preflight 204 must not attach to GET")
	requireBearerAuth(t, sources)
	requireAPIKeyAuth(t, sources)
	require.True(t, hasParam(sources, extract.InHeader, "X-Payment"))

	secret := got["GET /secret"]
	requireBearerAuth(t, secret)
	require.True(t, hasStatus(secret, http.StatusUnauthorized))
	require.False(t, hasSecurityScheme(secret, "apiKeyAuth"))
}

func TestExtract_CyclicMiddlewareFieldInit(t *testing.T) {
	spec := mustExtractWithin(t, "stdlib/cyclemw", extract.Options{Engine: "stdlib"}, 10*time.Second, "cyclic a.mw = b.mw; b.mw = a.mw must not infinite-loop")
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /cycle")
	require.True(t, hasStatus(got["GET /cycle"], http.StatusOK))
}

func TestExtract_InterfaceNonHTTPMethodDoesNotLeakSchema(t *testing.T) {
	spec := mustExtract(t, "stdlib/ifacejson", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)
	require.Contains(t, got, "POST /pub")
	require.True(t, hasStatus(got["POST /pub"], http.StatusOK))
	require.NotContains(t, spec.Schemas, "apiMessage")
	require.Empty(t, got["POST /pub"].RequestBody)
}

func TestExtract_GinInlineBasicAuth(t *testing.T) {
	spec := mustExtract(t, "gin/inlinebasic", extract.Options{Engine: "gin"})
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /secret")
	secret := got["GET /secret"]
	require.True(t, hasSecurityScheme(secret, "basicAuth"))
	require.True(t, hasStatus(secret, http.StatusUnauthorized))
	require.True(t, hasStatus(secret, http.StatusOK))
	require.False(t, hasParam(secret, extract.InHeader, "Authorization"))
	require.False(t, hasBearerAuth(secret))
}

func TestExtract_AuthPrefixRequiresAuthorizationHeader(t *testing.T) {
	spec := mustExtract(t, "stdlib/authprefix", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)

	decoy := got["GET /decoy-with-authz"]
	require.True(t, hasStatus(decoy, http.StatusUnauthorized))
	require.True(t, hasStatus(decoy, http.StatusOK))
	require.False(t, hasSecurityScheme(decoy, "basicAuth"), "query HasPrefix Basic must not set basicPrefix")
	requireBearerAuth(t, decoy)
	require.True(t, hasParam(decoy, extract.InQuery, "q"))

	for _, key := range []string{"GET /alias-bearer", "GET /header-index", "GET /case"} {
		require.Contains(t, got, key)
		requireBearerAuth(t, got[key])
		require.True(t, hasStatus(got[key], http.StatusUnauthorized), key)
		require.True(t, hasStatus(got[key], http.StatusOK), key)
	}

	for _, key := range []string{"GET /local-hasprefix", "GET /local-alias"} {
		require.Contains(t, got, key)
		r := got[key]
		require.True(t, hasSecurityScheme(r, "basicAuth"), key)
		require.False(t, hasBearerAuth(r), "%s local HasPrefix must not set bearerPrefix", key)
		require.True(t, hasStatus(r, http.StatusUnauthorized), key)
		require.True(t, hasStatus(r, http.StatusOK), key)
	}

	require.Contains(t, got, "GET /local-hasprefix-cond")
	localCond := got["GET /local-hasprefix-cond"]
	require.False(t, hasSecurityScheme(localCond, "basicAuth"), "local HasPrefix must not get strings Basic prefix semantics")
	requireBearerAuth(t, localCond)
}

func TestExtract_GinConditionalMiddlewareKeepsBearer(t *testing.T) {
	spec := mustExtract(t, "gin/conditionalmw", extract.Options{Engine: "gin"})
	got := indexRoutes(spec)
	health := got["GET /health"]
	requireBearerAuth(t, health)
	require.Equal(t, []extract.SecurityRequirement{{"bearerAuth": {}}}, health.Security)
	admin := got["GET /admin/users"]
	requireBearerAuth(t, admin)
	require.Equal(t, []extract.SecurityRequirement{{"bearerAuth": {}}}, admin.Security)
}

func TestExtract_GinAuthPrefixAliases(t *testing.T) {
	spec := mustExtract(t, "gin/authprefix", extract.Options{Engine: "gin"})
	got := indexRoutes(spec)
	for _, key := range []string{"GET /alias", "GET /getheader"} {
		require.Contains(t, got, key)
		requireBearerAuth(t, got[key])
		require.True(t, hasStatus(got[key], http.StatusUnauthorized), key)
	}
}

func TestExtract_NestedCtorFuncLitDoesNotBleedReceiver(t *testing.T) {
	spec := mustExtract(t, "stdlib/nestedctor", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /pub")
	pub := got["GET /pub"]
	require.True(t, hasStatus(pub, http.StatusOK))
	require.False(t, hasStatus(pub, http.StatusUnauthorized))
	require.Empty(t, pub.Security)
	requireNoBearerAuth(t, pub)
}

func TestExtract_GorillaIndependentAuthGatesAND(t *testing.T) {
	spec := mustExtract(t, "gorilla/andgates", extract.Options{Engine: "gorilla"})
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /both")
	both := got["GET /both"]
	require.True(t, hasStatus(both, http.StatusUnauthorized))
	require.True(t, hasStatus(both, http.StatusOK))
	require.Equal(t, []extract.SecurityRequirement{
		{"apiKeyAuth": {}, "bearerAuth": {}},
	}, both.Security, "independent Use() gates must AND")
	require.False(t, hasParam(both, extract.InHeader, "X-API-Key"))
	require.False(t, hasParam(both, extract.InHeader, "Authorization"))
}

func TestExtract_GinIndependentAuthGatesAND(t *testing.T) {
	spec := mustExtract(t, "gin/andgates", extract.Options{Engine: "gin"})
	got := indexRoutes(spec)
	andReq := []extract.SecurityRequirement{
		{"apiKeyAuth": {}, "bearerAuth": {}},
	}
	for _, key := range []string{"GET /both", "GET /inline"} {
		require.Contains(t, got, key)
		r := got[key]
		require.True(t, hasStatus(r, http.StatusUnauthorized), key)
		require.True(t, hasStatus(r, http.StatusOK), key)
		require.Equal(t, andReq, r.Security, "%s independent gates must AND", key)
		require.False(t, hasParam(r, extract.InHeader, "X-API-Key"), key)
		require.False(t, hasParam(r, extract.InHeader, "Authorization"), key)
	}
}

func TestExtract_GorillaMethodRewriteMiddleware(t *testing.T) {
	spec := mustExtract(t, "gorilla/methodrewrite", extract.Options{Engine: "gorilla"})
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /a/x")
	require.Contains(t, got, "GET /b/x")

	rewritten := got["GET /a/x"]
	require.True(t, hasStatus(rewritten, http.StatusPaymentRequired), "rewrite GET->POST must keep later POST-only 402")
	require.True(t, hasStatus(rewritten, http.StatusOK))

	control := got["GET /b/x"]
	require.True(t, hasStatus(control, http.StatusOK))
	require.False(t, hasStatus(control, http.StatusPaymentRequired), "POST-only 402 must stay filtered out on GET without rewrite")

	require.Contains(t, got, "GET /c/x")
	after := got["GET /c/x"]
	require.True(t, hasStatus(after, http.StatusOK))
	require.False(t, hasStatus(after, http.StatusPaymentRequired), "method rewrite after next.ServeHTTP must not reach later middleware")

	require.Contains(t, got, "GET /d/x")
	afterIdent := got["GET /d/x"]
	require.True(t, hasStatus(afterIdent, http.StatusOK))
	require.False(t, hasStatus(afterIdent, http.StatusPaymentRequired), "method rewrite after next(w, r) must not reach later middleware")

	require.Contains(t, got, "GET /e/x")
	afterAudit := got["GET /e/x"]
	require.True(t, hasStatus(afterAudit, http.StatusPaymentRequired), "HTTP-shaped audit helper is not delegation; rewrite still reaches later POST-only 402")
	require.True(t, hasStatus(afterAudit, http.StatusOK))
}

func TestExtract_InstanceFieldInitDoesNotMixNeighbors(t *testing.T) {
	spec := mustExtract(t, "stdlib/fieldinitinst", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /public")
	require.Contains(t, got, "GET /private")
	require.Contains(t, got, "GET /assigned")

	pub := got["GET /public"]
	require.True(t, hasStatus(pub, http.StatusOK))
	require.False(t, hasStatus(pub, http.StatusUnauthorized))
	require.Empty(t, pub.Security)
	requireNoBearerAuth(t, pub)

	priv := got["GET /private"]
	requireBearerAuth(t, priv)
	require.True(t, hasStatus(priv, http.StatusUnauthorized))
	require.True(t, hasStatus(priv, http.StatusOK))

	assigned := got["GET /assigned"]
	requireBearerAuth(t, assigned)
	require.True(t, hasStatus(assigned, http.StatusUnauthorized), "constructor field assign after composite must still resolve")
	require.True(t, hasStatus(assigned, http.StatusOK))

	require.Contains(t, got, "GET /public-assigned")
	pubAssigned := got["GET /public-assigned"]
	require.True(t, hasStatus(pubAssigned, http.StatusOK))
	require.False(t, hasStatus(pubAssigned, http.StatusUnauthorized), "constructor-assigned passThrough must not mix private bearer")
	require.Empty(t, pubAssigned.Security)
	requireNoBearerAuth(t, pubAssigned)

	require.Contains(t, got, "GET /maybe")
	maybe := got["GET /maybe"]
	requireBearerAuth(t, maybe)
	require.True(t, hasStatus(maybe, http.StatusUnauthorized), "composite-literal mw initializer must be kept alongside a later conditional assignment")
	require.True(t, hasStatus(maybe, http.StatusOK))

	require.Contains(t, got, "GET /overwritten")
	overwritten := got["GET /overwritten"]
	require.True(t, hasStatus(overwritten, http.StatusOK))
	require.False(t, hasStatus(overwritten, http.StatusUnauthorized), "unconditional field overwrite must drop the composite-literal initializer")
	require.Empty(t, overwritten.Security)
	requireNoBearerAuth(t, overwritten)

	require.Contains(t, got, "GET /early-return")
	early := got["GET /early-return"]
	requireBearerAuth(t, early)
	require.True(t, hasStatus(early, http.StatusUnauthorized), "overwrite after an early return must keep the composite-literal initializer")
	require.True(t, hasStatus(early, http.StatusOK))

	require.Contains(t, got, "GET /for-overwrite")
	forOverwrite := got["GET /for-overwrite"]
	requireBearerAuth(t, forOverwrite)
	require.True(t, hasStatus(forOverwrite, http.StatusUnauthorized), "overwrite inside a for loop must not drop the initializer")
	require.True(t, hasStatus(forOverwrite, http.StatusOK))

	require.Contains(t, got, "GET /unrelated-return")
	unrelated := got["GET /unrelated-return"]
	require.True(t, hasStatus(unrelated, http.StatusOK))
	require.False(t, hasStatus(unrelated, http.StatusUnauthorized), "return of an unrelated value must not block overwrite dominance")
	require.Empty(t, unrelated.Security)
	requireNoBearerAuth(t, unrelated)

	require.Contains(t, got, "GET /replaced")
	replaced := got["GET /replaced"]
	requireBearerAuth(t, replaced)
	require.True(t, hasStatus(replaced, http.StatusUnauthorized), "replacing the tracked instance must keep the replacement's bearer initializer")
	require.True(t, hasStatus(replaced, http.StatusOK))

	require.Contains(t, got, "GET /select-return")
	selectRet := got["GET /select-return"]
	requireBearerAuth(t, selectRet)
	require.True(t, hasStatus(selectRet, http.StatusUnauthorized), "select return of the instance must not prove overwrite dominance")
	require.True(t, hasStatus(selectRet, http.StatusOK))

	require.Contains(t, got, "GET /goto-bypass")
	gotoBypass := got["GET /goto-bypass"]
	requireBearerAuth(t, gotoBypass)
	require.True(t, hasStatus(gotoBypass, http.StatusUnauthorized), "goto past an overwrite must not prove overwrite dominance")
	require.True(t, hasStatus(gotoBypass, http.StatusOK))

	require.Contains(t, got, "GET /alias-return")
	aliasRet := got["GET /alias-return"]
	requireBearerAuth(t, aliasRet)
	require.True(t, hasStatus(aliasRet, http.StatusUnauthorized), "return of a local alias of the instance must not prove overwrite dominance")
	require.True(t, hasStatus(aliasRet, http.StatusOK))
}

func TestExtract_UnusedCallbackAuthNotMerged(t *testing.T) {
	spec := mustExtract(t, "stdlib/unusedcallback", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /public")
	pub := got["GET /public"]
	require.True(t, hasStatus(pub, http.StatusOK))
	require.False(t, hasSecurityScheme(pub, "basicAuth"), "uncalled nested BasicAuth closure must not set basicAuth")
	require.Empty(t, pub.Security)

	require.Contains(t, got, "GET /unused-apikey")
	unusedKey := got["GET /unused-apikey"]
	require.True(t, hasStatus(unusedKey, http.StatusOK))
	require.True(t, hasStatus(unusedKey, http.StatusUnauthorized), "documented 401 from unused callback is kept")
	require.False(t, hasSecurityScheme(unusedKey, "apiKeyAuth"), "uncalled nested X-API-Key closure must not infer apiKeyAuth")
	require.Empty(t, unusedKey.Security)
	require.True(t, hasParam(unusedKey, extract.InHeader, "X-API-Key"), "documented unused-callback header param is kept")

	require.Contains(t, got, "GET /unused-bearer")
	unusedBearer := got["GET /unused-bearer"]
	require.True(t, hasStatus(unusedBearer, http.StatusOK))
	require.True(t, hasStatus(unusedBearer, http.StatusUnauthorized), "documented 401 from unused callback is kept")
	require.False(t, hasBearerAuth(unusedBearer), "uncalled nested Authorization closure must not infer bearerAuth")
	require.Empty(t, unusedBearer.Security)
	require.True(t, hasParam(unusedBearer, extract.InHeader, "Authorization"), "documented unused-callback Authorization param is kept")

	require.Contains(t, got, "GET /used-apikey")
	usedKey := got["GET /used-apikey"]
	requireAPIKeyAuth(t, usedKey)
	require.True(t, hasStatus(usedKey, http.StatusUnauthorized))
	require.True(t, hasStatus(usedKey, http.StatusOK))

	require.Contains(t, got, "GET /used-bearer")
	usedBearer := got["GET /used-bearer"]
	requireBearerAuth(t, usedBearer)
	require.True(t, hasStatus(usedBearer, http.StatusUnauthorized))
	require.True(t, hasStatus(usedBearer, http.StatusOK))

	require.Contains(t, got, "GET /discarded-handlerfunc")
	discarded := got["GET /discarded-handlerfunc"]
	require.True(t, hasStatus(discarded, http.StatusOK))
	require.True(t, hasStatus(discarded, http.StatusUnauthorized), "documented 401 from discarded HandlerFunc conversion is kept")
	require.False(t, hasBearerAuth(discarded), "discarded HandlerFunc conversion must not infer bearerAuth")
	require.Empty(t, discarded.Security)
	require.True(t, hasParam(discarded, extract.InHeader, "Authorization"), "documented discarded-conversion Authorization param is kept")

	require.Contains(t, got, "GET /local-invoked")
	invoked := got["GET /local-invoked"]
	requireBearerAuth(t, invoked)
	require.True(t, hasStatus(invoked, http.StatusUnauthorized))
	require.True(t, hasStatus(invoked, http.StatusOK))

	require.Contains(t, got, "GET /local-decl-only")
	declOnly := got["GET /local-decl-only"]
	require.True(t, hasStatus(declOnly, http.StatusOK))
	require.True(t, hasStatus(declOnly, http.StatusUnauthorized), "documented 401 from declaration-only closure is kept")
	require.False(t, hasBearerAuth(declOnly), "declaration-only local closure must not infer bearerAuth")
	require.Empty(t, declOnly.Security)
	require.True(t, hasParam(declOnly, extract.InHeader, "Authorization"))

	require.Contains(t, got, "GET /local-reassigned")
	reassigned := got["GET /local-reassigned"]
	require.True(t, hasStatus(reassigned, http.StatusOK))
	require.False(t, hasBearerAuth(reassigned), "reassigned local closure must not infer bearerAuth")
	require.Empty(t, reassigned.Security)

	require.Contains(t, got, "GET /discarded-factory")
	discardedFactory := got["GET /discarded-factory"]
	require.True(t, hasStatus(discardedFactory, http.StatusOK))
	require.False(t, hasBearerAuth(discardedFactory), "discarded factory argument must not infer bearerAuth")
	require.Empty(t, discardedFactory.Security)

	require.Contains(t, got, "GET /kept-factory")
	keptFactory := got["GET /kept-factory"]
	requireBearerAuth(t, keptFactory)
	require.True(t, hasStatus(keptFactory, http.StatusUnauthorized))
	require.True(t, hasStatus(keptFactory, http.StatusOK))

	require.Contains(t, got, "GET /assigned-keep")
	assignedKeep := got["GET /assigned-keep"]
	requireBearerAuth(t, assignedKeep)
	require.True(t, hasStatus(assignedKeep, http.StatusUnauthorized), "h := keep(inner); h.ServeHTTP must follow inner")
	require.True(t, hasStatus(assignedKeep, http.StatusOK))

	require.Contains(t, got, "GET /assigned-discard")
	assignedDiscard := got["GET /assigned-discard"]
	require.True(t, hasStatus(assignedDiscard, http.StatusOK))
	require.False(t, hasBearerAuth(assignedDiscard), "h := discard(inner); h.ServeHTTP must not follow inner")
	require.Empty(t, assignedDiscard.Security)

	require.Contains(t, got, "GET /discarded-ignored")
	discardedIgnored := got["GET /discarded-ignored"]
	require.True(t, hasStatus(discardedIgnored, http.StatusOK))
	require.False(t, hasBearerAuth(discardedIgnored), "callee that ignores its handler argument must not follow the argument")
	require.Empty(t, discardedIgnored.Security)

	require.Contains(t, got, "GET /discarded-name")
	discardedName := got["GET /discarded-name"]
	require.True(t, hasStatus(discardedName, http.StatusOK))
	require.False(t, hasBearerAuth(discardedName), "local HandlerFunc name must not unwrap a discarded argument")
	require.Empty(t, discardedName.Security)
}

func TestExtract_CaptureRebindDoesNotReuseDeclAuth(t *testing.T) {
	spec := mustExtract(t, "stdlib/capturerebind", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /rebind")
	rebind := got["GET /rebind"]
	require.True(t, hasStatus(rebind, http.StatusOK))
	require.False(t, hasBearerAuth(rebind), "closure invoked after request rebind must not reuse declaration-time auth")
	require.Empty(t, rebind.Security)
}

func TestExtract_LocalHandlerFuncNameIsNotConversion(t *testing.T) {
	spec := mustExtract(t, "stdlib/localhandlerfunc", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /shadow")
	shadow := got["GET /shadow"]
	require.True(t, hasStatus(shadow, http.StatusOK))
	require.False(t, hasBearerAuth(shadow), "function-valued local named HandlerFunc must not unwrap the argument")
	require.Empty(t, shadow.Security)

	require.Contains(t, got, "GET /converted")
	converted := got["GET /converted"]
	requireBearerAuth(t, converted)
	require.True(t, hasStatus(converted, http.StatusUnauthorized))
	require.True(t, hasStatus(converted, http.StatusOK))
}

func TestExtract_GorillaAuthorizationMatcherScheme(t *testing.T) {
	spec := mustExtract(t, "gorilla/authzmatcher", extract.Options{Engine: "gorilla"})
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /bearer")
	bearer := got["GET /bearer"]
	requireBearerAuth(t, bearer)
	require.False(t, hasSecurityScheme(bearer, "basicAuth"), "Bearer matcher must not AND basicAuth")
	require.Equal(t, []extract.SecurityRequirement{{"bearerAuth": {}}}, bearer.Security)

	require.Contains(t, got, "GET /either")
	either := got["GET /either"]
	requireBearerAuth(t, either)
	require.True(t, hasSecurityScheme(either, "basicAuth"))
	require.Equal(t, []extract.SecurityRequirement{
		{"basicAuth": {}},
		{"bearerAuth": {}},
	}, either.Security)
}

func TestExtract_BodyIndependentAuthGatesAND(t *testing.T) {
	spec := mustExtract(t, "stdlib/bodyand", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /both")
	both := got["GET /both"]
	require.Equal(t, []extract.SecurityRequirement{
		{"apiKeyAuth": {}, "bearerAuth": {}},
	}, both.Security, "independent early-reject checks in one body must AND")

	require.Contains(t, got, "GET /either")
	either := got["GET /either"]
	require.Equal(t, []extract.SecurityRequirement{
		{"apiKeyAuth": {}},
		{"bearerAuth": {}},
	}, either.Security, "Authorization==\"\" && X-API-Key==\"\" must stay OR")
}

func TestExtract_DiscardedRewriteClosureDoesNotChangeCallerMethod(t *testing.T) {
	spec := mustExtract(t, "stdlib/discardedrewrite", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)
	require.Contains(t, got, "POST /created")
	created := got["POST /created"]
	require.True(t, hasStatus(created, http.StatusCreated), "discarded GET rewrite closure must not prune POST branch")
}

func TestExtract_GorillaMatcherOrHandlerSchemes(t *testing.T) {
	spec := mustExtract(t, "gorilla/matcheror", extract.Options{Engine: "gorilla"})
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /items/{id}")
	item := got["GET /items/{id}"]
	requireAPIKeyAuth(t, item)
	require.True(t, hasSecurityScheme(item, "basicAuth"))
	requireBearerAuth(t, item)
	require.Equal(t, []extract.SecurityRequirement{
		{"apiKeyAuth": {}, "basicAuth": {}},
		{"apiKeyAuth": {}, "bearerAuth": {}},
	}, item.Security)
}

func TestExtract_MergePublicAndProtected(t *testing.T) {
	spec := mustExtract(t, "stdlib/publicorauth", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)

	for _, key := range []string{"GET /items", "GET /other"} {
		require.Contains(t, got, key)
		r := got[key]
		require.True(t, hasStatus(r, http.StatusOK), key)
		require.True(t, hasStatus(r, http.StatusUnauthorized), key)
		requireBearerAuth(t, r)
		require.True(t, hasEmptySecurityRequirement(r), "%s missing public {} alternative", key)
		require.Equal(t, []extract.SecurityRequirement{
			{},
			{"bearerAuth": {}},
		}, r.Security, key)
	}
}

func TestExtract_AuthReviewRound1(t *testing.T) {
	spec := mustExtract(t, "stdlib/authreview1", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)

	andKeyBearer := []extract.SecurityRequirement{
		{"apiKeyAuth": {}, "bearerAuth": {}},
	}

	require.Contains(t, got, "GET /ping", "root wrapper{next} must keep mux routes")

	require.Contains(t, got, "GET /cross-pkg")
	require.Equal(t, andKeyBearer, got["GET /cross-pkg"].Security, "cross-package AND gates must use the handler's package")

	for _, key := range []string{
		"GET /method-expr",
		"GET /variadic",
		"GET /variadic-range",
		"GET /forward-conv",
		"GET /forward-strip",
		"GET /ntfy-forward",
		"GET /wrap-struct",
		"GET /alias-next",
		"GET /method-value",
		"GET /iife-next",
	} {
		require.Contains(t, got, key)
		requireBearerAuth(t, got[key])
		require.Equal(t, []extract.SecurityRequirement{{"bearerAuth": {}}}, got[key].Security, key)
	}

	require.Contains(t, got, "GET /dead-closure")
	dead := got["GET /dead-closure"]
	require.Empty(t, dead.Security, "next.ServeHTTP in an uncalled nested closure must not follow the argument")
	require.False(t, hasBearerAuth(dead))

	require.Contains(t, got, "GET /var-key")
	require.Equal(t, andKeyBearer, got["GET /var-key"].Security, "variable-based API-key check must AND with the later Bearer check")

	require.Contains(t, got, "GET /get-public-post-key")
	require.Contains(t, got, "POST /get-public-post-key")
	require.Empty(t, got["GET /get-public-post-key"].Security, "GET branch that returns must stay public")
	require.Equal(t, []extract.SecurityRequirement{{"apiKeyAuth": {}}}, got["POST /get-public-post-key"].Security)

	require.Contains(t, got, "GET /rewrite-method")
	require.Equal(t, []extract.SecurityRequirement{{"bearerAuth": {}}}, got["GET /rewrite-method"].Security, "active r.Method after assignment must skip the GET-only API-key check")
	require.False(t, hasSecurityScheme(got["GET /rewrite-method"], "apiKeyAuth"))

	require.Contains(t, got, "GET /iface-alts")
	iface := got["GET /iface-alts"]
	require.Equal(t, []extract.SecurityRequirement{
		{},
		{"apiKeyAuth": {}},
		{"bearerAuth": {}},
	}, iface.Security, "interface implementations are OR alternatives including public")

	require.Contains(t, got, "GET /writer-header")
	require.Equal(t, []extract.SecurityRequirement{{"bearerAuth": {}}}, got["GET /writer-header"].Security, "w.Header().Get must not count as a request header")
	require.False(t, hasSecurityScheme(got["GET /writer-header"], "apiKeyAuth"))

	require.Contains(t, got, "GET /local-header")
	require.Equal(t, []extract.SecurityRequirement{{"bearerAuth": {}}}, got["GET /local-header"].Security, "local http.Header map must not count")
	require.False(t, hasSecurityScheme(got["GET /local-header"], "apiKeyAuth"))

	require.Contains(t, got, "GET /unrelated-ok")
	require.Equal(t, []extract.SecurityRequirement{{"bearerAuth": {}}}, got["GET /unrelated-ok"].Security, "package-level ok must not qualify an API-key init")
	require.False(t, hasSecurityScheme(got["GET /unrelated-ok"], "apiKeyAuth"))

	require.Contains(t, got, "GET /discarded-factory-stmt")
	discarded := got["GET /discarded-factory-stmt"]
	require.Equal(t, []extract.SecurityRequirement{{"bearerAuth": {}}}, discarded.Security, "discarded factory construction must not AND the returned closure's API-key")
	require.False(t, hasSecurityScheme(discarded, "apiKeyAuth"))

	require.Contains(t, got, "GET /kept-factory-invoke")
	require.Equal(t, []extract.SecurityRequirement{{"apiKeyAuth": {}}}, got["GET /kept-factory-invoke"].Security, "invoked factory result must keep the wrapper's API-key")

	require.Contains(t, got, "GET /choose")
	require.Equal(t, []extract.SecurityRequirement{
		{},
		{"bearerAuth": {}},
	}, got["GET /choose"].Security, "factory returning gate and public must OR including empty")

	require.Contains(t, got, "GET /recorder-helper")
	rec := got["GET /recorder-helper"]
	require.Equal(t, []extract.SecurityRequirement{{"bearerAuth": {}}}, rec.Security, "API-key check against a private recorder must not become a route gate")
	require.False(t, hasSecurityScheme(rec, "apiKeyAuth"))
}

func hasEmptySecurityRequirement(r extract.Route) bool {
	for _, req := range r.Security {
		if len(req) == 0 {
			return true
		}
	}
	return false
}

func TestExtract_AuthFollowupRound5(t *testing.T) {
	spec := mustExtract(t, "stdlib/authfollowup", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)

	andKeyBearer := []extract.SecurityRequirement{
		{"apiKeyAuth": {}, "bearerAuth": {}},
	}

	require.Contains(t, got, "GET /method-filter")
	require.Contains(t, got, "POST /method-filter")
	getMF := got["GET /method-filter"]
	require.Equal(t, []extract.SecurityRequirement{{"bearerAuth": {}}}, getMF.Security, "GET must not inherit POST-only API-key")
	require.False(t, hasSecurityScheme(getMF, "apiKeyAuth"))
	postMF := got["POST /method-filter"]
	require.Equal(t, andKeyBearer, postMF.Security, "POST must AND API-key with the later Bearer check")

	require.Contains(t, got, "GET /public")
	pub := got["GET /public"]
	require.True(t, hasStatus(pub, http.StatusOK))
	require.Empty(t, pub.Security, "public dispatch arm must not inherit later private AND gates")
	require.False(t, hasSecurityScheme(pub, "apiKeyAuth"))
	require.False(t, hasBearerAuth(pub))

	require.Contains(t, got, "GET /private")
	priv := got["GET /private"]
	require.Equal(t, andKeyBearer, priv.Security, "private dispatch arm keeps the combined AND requirement")

	require.Contains(t, got, "GET /helper-and")
	helper := got["GET /helper-and"]
	require.Equal(t, []extract.SecurityRequirement{
		{"apiKeyAuth": {}, "bearerAuth": {}, "xAuthToken": {}},
	}, helper.Security, "inline gates plus helper must AND all three")

	require.Contains(t, got, "GET /basic-init")
	basicInit := got["GET /basic-init"]
	require.Equal(t, []extract.SecurityRequirement{
		{"apiKeyAuth": {}, "basicAuth": {}},
	}, basicInit.Security, "BasicAuth Init plus API-key must AND")

	require.Contains(t, got, "GET /http-error")
	httpErr := got["GET /http-error"]
	require.Equal(t, []extract.SecurityRequirement{{"bearerAuth": {}}}, httpErr.Security, "typed net/http.Error must count as a 401 reject")

	require.Contains(t, got, "GET /prefix-basic")
	prefix := got["GET /prefix-basic"]
	require.Equal(t, []extract.SecurityRequirement{{"basicAuth": {}}}, prefix.Security, "HasPrefix Basic must not add nested Get Bearer")
	require.False(t, hasBearerAuth(prefix))

	require.Contains(t, got, "GET /logger-writeheader")
	logger := got["GET /logger-writeheader"]
	require.NotEqual(t, andKeyBearer, logger.Security, "logger.WriteHeader must not AND API-key with Bearer")
	require.False(t, hasSecurityScheme(logger, "apiKeyAuth"))
	requireBearerAuth(t, logger)

	require.Contains(t, got, "GET /local-status")
	localStatus := got["GET /local-status"]
	require.NotEqual(t, andKeyBearer, localStatus.Security, "local StatusUnauthorized=200 must not count as 401")
	require.False(t, hasSecurityScheme(localStatus, "apiKeyAuth"))
	requireBearerAuth(t, localStatus)

	require.Contains(t, got, "GET /query-apikey")
	queryKey := got["GET /query-apikey"]
	require.NotEqual(t, andKeyBearer, queryKey.Security, "Query().Get is not a header read")
	require.False(t, hasSecurityScheme(queryKey, "apiKeyAuth"))
	requireBearerAuth(t, queryKey)

	require.Contains(t, got, "GET /exclusive-mode")
	excl := got["GET /exclusive-mode"]
	require.NotEqual(t, andKeyBearer, excl.Security, "mutually exclusive selector checks must not AND")
	require.Equal(t, []extract.SecurityRequirement{
		{"apiKeyAuth": {}},
		{"bearerAuth": {}},
	}, excl.Security, "exclusive mode checks stay OR")
}

func TestExtract_AuthReviewRound3(t *testing.T) {
	spec := mustExtractWithin(t, "stdlib/authreview3", extract.Options{Engine: "stdlib"}, 10*time.Second, "cyclic writer aliases must not overflow isLiveWriterExpr")
	got := indexRoutes(spec)

	for _, key := range []string{
		"GET /embedded-writer",
		"GET /embedded-named",
		"GET /embedded-ptr",
		"GET /embedded-direct",
	} {
		require.Contains(t, got, key)
		require.Equal(t, []extract.SecurityRequirement{{"apiKeyAuth": {}}}, got[key].Security, "%s: helper write through embedded live writer must keep apiKeyAuth", key)
	}

	require.Contains(t, got, "GET /recorder-composite")
	rec := got["GET /recorder-composite"]
	require.Equal(t, []extract.SecurityRequirement{{"bearerAuth": {}}}, rec.Security, "API-key check against a recorder wrapped in an embedded writer must not become a route gate")
	require.False(t, hasSecurityScheme(rec, "apiKeyAuth"))

	require.Contains(t, got, "GET /var-writer-alias")
	require.Equal(t, []extract.SecurityRequirement{{"apiKeyAuth": {}}}, got["GET /var-writer-alias"].Security, "var rw = w must track the live writer")

	andKeyBearer := []extract.SecurityRequirement{
		{"apiKeyAuth": {}, "bearerAuth": {}},
	}
	require.Contains(t, got, "GET /var-alias-and-bearer")
	require.Equal(t, andKeyBearer, got["GET /var-alias-and-bearer"].Security, "var rw = w; checkAPIKey(rw) must AND with the later Bearer check")
	require.Contains(t, got, "GET /short-alias-and-bearer")
	require.Equal(t, andKeyBearer, got["GET /short-alias-and-bearer"].Security, "rw := w; checkAPIKey(rw) must AND with the later Bearer check")

	require.Contains(t, got, "GET /discarded-then-assigned")
	require.Equal(t, []extract.SecurityRequirement{{"bearerAuth": {}}}, got["GET /discarded-then-assigned"].Security, "bare wrap(leaf) must not poison the later assigned wrap(leaf); h(w, r) cache")

	require.Contains(t, got, "GET /only-discarded")
	discarded := got["GET /only-discarded"]
	require.Empty(t, discarded.Security, "discarded wrap(leaf) construction must not adopt the returned handler's bearer")
	require.False(t, hasBearerAuth(discarded))

	require.Contains(t, got, "GET /only-assigned")
	require.Equal(t, []extract.SecurityRequirement{{"bearerAuth": {}}}, got["GET /only-assigned"].Security, "h := wrap(leaf); h(w, r) must keep bearer")

	require.Contains(t, got, "GET /cyclic-writer")
	cyclic := got["GET /cyclic-writer"]
	require.Equal(t, []extract.SecurityRequirement{{"bearerAuth": {}}}, cyclic.Security, "cyclic x=y; y=x writer aliases must terminate and not AND a non-live helper")
	require.False(t, hasSecurityScheme(cyclic, "apiKeyAuth"))

	require.Contains(t, got, "GET /shared-helper-factory")
	shared := got["GET /shared-helper-factory"]
	require.Equal(t, []extract.SecurityRequirement{{"bearerAuth": {}}}, shared.Security, "factory-returned handlers that share a bearer helper must all require bearer")
	require.False(t, hasEmptySecurityRequirement(shared), "second returned handler must not be treated as public because the helper was already seen")
}

func TestExtract_AuthReviewRound4(t *testing.T) {
	spec := mustExtract(t, "stdlib/authreview4", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)

	andKeyBearer := []extract.SecurityRequirement{
		{"apiKeyAuth": {}, "bearerAuth": {}},
	}
	bearerOnly := []extract.SecurityRequirement{{"bearerAuth": {}}}

	require.Contains(t, got, "GET /named")
	named := got["GET /named"]
	require.Equal(t, bearerOnly, named.Security, "bare return of named handler result must follow next")
	require.True(t, hasStatus(named, http.StatusUnauthorized))
	require.True(t, hasStatus(named, http.StatusCreated))
	require.False(t, hasStatus(named, http.StatusOK), "following next must not invent an implicit 200")

	require.Contains(t, got, "GET /explicit")
	explicit := got["GET /explicit"]
	require.Equal(t, bearerOnly, explicit.Security, "explicit return next is the control for named-result wrap")
	require.True(t, hasStatus(explicit, http.StatusUnauthorized))
	require.True(t, hasStatus(explicit, http.StatusCreated))

	require.Contains(t, got, "GET /discard-named")
	discarded := got["GET /discard-named"]
	require.Empty(t, discarded.Security, "bare return of an unrelated named result must not follow the discarded argument")
	require.False(t, hasBearerAuth(discarded))
	require.True(t, hasStatus(discarded, http.StatusOK))
	require.False(t, hasStatus(discarded, http.StatusCreated))

	require.Contains(t, got, "GET /nested-bare")
	nested := got["GET /nested-bare"]
	require.Empty(t, nested.Security, "bare return in a nested function must not be attributed to the outer wrapper")
	require.False(t, hasBearerAuth(nested))
	require.True(t, hasStatus(nested, http.StatusOK))
	require.False(t, hasStatus(nested, http.StatusCreated))

	require.Contains(t, got, "GET /reassigned")
	reassigned := got["GET /reassigned"]
	require.Equal(t, bearerOnly, reassigned.Security, "unconditional reassignment to a private writer must drop the API-key helper")
	require.False(t, hasSecurityScheme(reassigned, "apiKeyAuth"))
	require.True(t, hasStatus(reassigned, http.StatusUnauthorized))
	require.True(t, hasStatus(reassigned, http.StatusCreated))

	require.Contains(t, got, "GET /use-before-reassign")
	before := got["GET /use-before-reassign"]
	require.Equal(t, andKeyBearer, before.Security, "API-key check on a live alias before reassignment must still AND with bearer")

	require.Contains(t, got, "GET /stable-alias")
	stable := got["GET /stable-alias"]
	require.Equal(t, andKeyBearer, stable.Security, "stable declaration alias var rw = w must keep apiKeyAuth")

	require.Contains(t, got, "GET /override")
	over := got["GET /override"]
	require.Equal(t, bearerOnly, over.Security, "WriteHeader override that swallows must not AND apiKeyAuth")
	require.False(t, hasSecurityScheme(over, "apiKeyAuth"))

	require.Contains(t, got, "GET /promoted")
	prom := got["GET /promoted"]
	require.Equal(t, andKeyBearer, prom.Security, "promoted WriteHeader through embedded live writer must keep apiKeyAuth")

	require.Contains(t, got, "GET /forward")
	fwd := got["GET /forward"]
	require.Equal(t, andKeyBearer, fwd.Security, "override that forwards to c.ResponseWriter.WriteHeader must keep apiKeyAuth")

	require.Contains(t, got, "GET /ptr-override-ptr")
	ptrPtr := got["GET /ptr-override-ptr"]
	require.Equal(t, bearerOnly, ptrPtr.Security, "pointer-receiver WriteHeader override swallows the API-key reject")
	require.False(t, hasSecurityScheme(ptrPtr, "apiKeyAuth"))

	require.Contains(t, got, "GET /forward-ptr")
	fwdPtr := got["GET /forward-ptr"]
	require.Equal(t, andKeyBearer, fwdPtr.Security, "pointer-receiver override that forwards to the embedded writer must keep apiKeyAuth")
}

func TestExtract_AuthReviewRound5(t *testing.T) {
	spec := mustExtract(t, "stdlib/authreview5", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)

	andKeyBearer := []extract.SecurityRequirement{
		{"apiKeyAuth": {}, "bearerAuth": {}},
	}
	bearerOnly := []extract.SecurityRequirement{{"bearerAuth": {}}}

	t.Run("holder_field_provenance", func(t *testing.T) {
		require.Contains(t, got, "GET /holder-split")
		split := got["GET /holder-split"]
		require.Equal(t, andKeyBearer, split.Security, "assigning a private writer to b.W must not clear live tracking of a.W")
		require.True(t, hasStatus(split, http.StatusUnauthorized))
		require.True(t, hasStatus(split, http.StatusCreated))
	})

	t.Run("holder_ptr_alias_invalidates", func(t *testing.T) {
		require.Contains(t, got, "GET /holder-ptr-alias")
		ptr := got["GET /holder-ptr-alias"]
		require.Equal(t, bearerOnly, ptr.Security, "p := &a; p.W = recorder must invalidate a.W")
		require.False(t, hasSecurityScheme(ptr, "apiKeyAuth"))
	})

	t.Run("holder_nested_field", func(t *testing.T) {
		require.Contains(t, got, "GET /holder-nested")
		nested := got["GET /holder-nested"]
		require.Equal(t, andKeyBearer, nested.Security, "nested a.H.W must stay independent of b.H.W")
	})

	t.Run("holder_composite_literal", func(t *testing.T) {
		require.Contains(t, got, "GET /holder-composite")
		comp := got["GET /holder-composite"]
		require.Equal(t, andKeyBearer, comp.Security, "composite literal with embedded live writer must keep apiKeyAuth")
	})

	t.Run("holder_cond_embed_field", func(t *testing.T) {
		require.Contains(t, got, "GET /holder-cond-embed")
		cond := got["GET /holder-cond-embed"]
		require.Equal(t, bearerOnly, cond.Security, "conditional overwrite of an embedded writer field must not fall back to the live wrapper")
		require.False(t, hasSecurityScheme(cond, "apiKeyAuth"))
	})

	t.Run("holder_uncond_embed_field", func(t *testing.T) {
		require.Contains(t, got, "GET /holder-uncond-embed")
		uncond := got["GET /holder-uncond-embed"]
		require.Equal(t, bearerOnly, uncond.Security, "unconditional overwrite of an embedded writer field must stay dead across a later empty if")
		require.False(t, hasSecurityScheme(uncond, "apiKeyAuth"))
	})

	t.Run("holder_ptr_rebind_keeps_original", func(t *testing.T) {
		require.Contains(t, got, "GET /holder-ptr-rebind")
		rebind := got["GET /holder-ptr-rebind"]
		require.Equal(t, andKeyBearer, rebind.Security, "p = &other must not clear liveness of the original wrapper c")
	})

	t.Run("holder_ptr_rebind_field_follows_pointer", func(t *testing.T) {
		require.Contains(t, got, "GET /holder-ptr-rebind-field")
		field := got["GET /holder-ptr-rebind-field"]
		require.Equal(t, bearerOnly, field.Security, "p.ResponseWriter after p = &other must follow the new pointer")
		require.False(t, hasSecurityScheme(field, "apiKeyAuth"))
	})

	t.Run("forward_writeheader_alias", func(t *testing.T) {
		require.Contains(t, got, "GET /forward-alias")
		alias := got["GET /forward-alias"]
		require.Equal(t, andKeyBearer, alias.Security, "WriteHeader that forwards through a local alias of the embedded writer must keep apiKeyAuth")
	})

	t.Run("forward_writeheader_helper", func(t *testing.T) {
		require.Contains(t, got, "GET /forward-helper")
		helper := got["GET /forward-helper"]
		require.Equal(t, andKeyBearer, helper.Security, "WriteHeader that forwards through a helper call must keep apiKeyAuth")
	})

	t.Run("forward_alias_reassign_unmarks", func(t *testing.T) {
		require.Contains(t, got, "GET /forward-alias-reassign")
		re := got["GET /forward-alias-reassign"]
		require.Equal(t, bearerOnly, re.Security, "rw := live; rw = recorder; rw.WriteHeader must not count as forwarding")
		require.False(t, hasSecurityScheme(re, "apiKeyAuth"))
	})

	t.Run("forward_diamond_helpers", func(t *testing.T) {
		require.Contains(t, got, "GET /forward-diamond")
		d := got["GET /forward-diamond"]
		require.Equal(t, andKeyBearer, d.Security, "helpers that each call the next twice must still see the write and keep apiKeyAuth")
	})

	t.Run("forward_alias_private_recorder", func(t *testing.T) {
		require.Contains(t, got, "GET /forward-alias-recorder")
		rec := got["GET /forward-alias-recorder"]
		require.Equal(t, bearerOnly, rec.Security, "WriteHeader that writes only to a private recorder must drop apiKeyAuth")
		require.False(t, hasSecurityScheme(rec, "apiKeyAuth"))
	})

	t.Run("forward_helper_private_recorder", func(t *testing.T) {
		require.Contains(t, got, "GET /forward-helper-recorder")
		rec := got["GET /forward-helper-recorder"]
		require.Equal(t, bearerOnly, rec.Security, "helper that writes only to a private recorder must drop apiKeyAuth")
		require.False(t, hasSecurityScheme(rec, "apiKeyAuth"))
	})

	t.Run("forward_alias_cycle", func(t *testing.T) {
		require.Contains(t, got, "GET /forward-cycle")
		cyc := got["GET /forward-cycle"]
		require.Equal(t, andKeyBearer, cyc.Security, "cyclic writer aliases in a forwarding override must terminate and keep apiKeyAuth")
	})

	t.Run("forward_recursive_helper", func(t *testing.T) {
		require.Contains(t, got, "GET /forward-recursive")
		rec := got["GET /forward-recursive"]
		require.Equal(t, andKeyBearer, rec.Security, "recursive helper that eventually writes must terminate and keep apiKeyAuth")
	})

	t.Run("conditional_reassign", func(t *testing.T) {
		require.Contains(t, got, "GET /conditional-reassign")
		cond := got["GET /conditional-reassign"]
		require.Equal(t, bearerOnly, cond.Security, "conditional reassignment of a writer alias must conservatively drop the API-key helper")
		require.False(t, hasSecurityScheme(cond, "apiKeyAuth"))
	})

	t.Run("conditional_else", func(t *testing.T) {
		require.Contains(t, got, "GET /conditional-else")
		els := got["GET /conditional-else"]
		require.Equal(t, bearerOnly, els.Security, "else-branch reassignment of a writer alias must conservatively drop the API-key helper")
		require.False(t, hasSecurityScheme(els, "apiKeyAuth"))
	})

	t.Run("conditional_before", func(t *testing.T) {
		require.Contains(t, got, "GET /conditional-before")
		before := got["GET /conditional-before"]
		require.Equal(t, andKeyBearer, before.Security, "API-key check on a live alias before a conditional reassignment must still AND with bearer")
	})

	t.Run("unconditional_alias", func(t *testing.T) {
		require.Contains(t, got, "GET /unconditional-alias")
		stable := got["GET /unconditional-alias"]
		require.Equal(t, andKeyBearer, stable.Security, "unconditional live alias must keep apiKeyAuth")
	})

	t.Run("conditional_only_inspector_agrees", func(t *testing.T) {
		require.Contains(t, got, "GET /conditional-only")
		only := got["GET /conditional-only"]
		require.Empty(t, only.Security, "inspector must not re-introduce apiKeyAuth after sequential drops it")
		require.False(t, hasSecurityScheme(only, "apiKeyAuth"))
	})

	t.Run("forward_http_error", func(t *testing.T) {
		require.Contains(t, got, "GET /forward-http-error")
		errFwd := got["GET /forward-http-error"]
		require.Equal(t, andKeyBearer, errFwd.Security, "WriteHeader that forwards via http.Error must keep apiKeyAuth")
	})

	t.Run("forward_write", func(t *testing.T) {
		require.Contains(t, got, "GET /forward-write")
		wr := got["GET /forward-write"]
		require.Equal(t, andKeyBearer, wr.Security, "WriteHeader that forwards via Write must keep apiKeyAuth")
	})

	t.Run("forward_fprint", func(t *testing.T) {
		require.Contains(t, got, "GET /forward-fprint")
		fp := got["GET /forward-fprint"]
		require.Equal(t, andKeyBearer, fp.Security, "WriteHeader that forwards via fmt.Fprint must keep apiKeyAuth")
	})

	t.Run("forward_writestring", func(t *testing.T) {
		require.Contains(t, got, "GET /forward-writestring")
		ws := got["GET /forward-writestring"]
		require.Equal(t, andKeyBearer, ws.Security, "WriteHeader that forwards via io.WriteString must keep apiKeyAuth")
	})

	t.Run("forward_redirect", func(t *testing.T) {
		require.Contains(t, got, "GET /forward-redirect")
		rd := got["GET /forward-redirect"]
		require.Equal(t, andKeyBearer, rd.Security, "WriteHeader that forwards via http.Redirect must keep apiKeyAuth")
	})

	t.Run("forward_json", func(t *testing.T) {
		require.Contains(t, got, "GET /forward-json")
		js := got["GET /forward-json"]
		require.Equal(t, andKeyBearer, js.Security, "WriteHeader that forwards via json.Encoder must keep apiKeyAuth")
	})

	t.Run("forward_header_only", func(t *testing.T) {
		require.Contains(t, got, "GET /forward-header-only")
		hdr := got["GET /forward-header-only"]
		require.Equal(t, bearerOnly, hdr.Security, "Header-only override must not count as forwarding")
		require.False(t, hasSecurityScheme(hdr, "apiKeyAuth"))
	})
}

func TestExtract_AuthReviewRound6(t *testing.T) {
	spec := mustExtract(t, "stdlib/authreview6", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)

	andKeyBearer := []extract.SecurityRequirement{
		{"apiKeyAuth": {}, "bearerAuth": {}},
	}
	bearerOnly := []extract.SecurityRequirement{{"bearerAuth": {}}}

	t.Run("superseded_branch", func(t *testing.T) {
		require.Contains(t, got, "GET /superseded-branch")
		r := got["GET /superseded-branch"]
		require.Equal(t, andKeyBearer, r.Security, "unconditional rw = w after a branch assignment must keep apiKeyAuth")
	})

	t.Run("reject_no_return", func(t *testing.T) {
		require.Contains(t, got, "GET /reject-no-return")
		r := got["GET /reject-no-return"]
		require.True(t, hasSecurityScheme(r, "apiKeyAuth"), "live 401 without a return is not private-writer evidence")
	})

	t.Run("nested_reject", func(t *testing.T) {
		require.Contains(t, got, "GET /nested-reject")
		r := got["GET /nested-reject"]
		require.True(t, hasSecurityScheme(r, "apiKeyAuth"), "nested live 401 is not private-writer evidence")
	})

	t.Run("holder_callee", func(t *testing.T) {
		require.Contains(t, got, "GET /holder-callee")
		r := got["GET /holder-callee"]
		require.Equal(t, andKeyBearer, r.Security, "field provenance must bind to a holder value parameter")
	})

	t.Run("holder_ptr_callee", func(t *testing.T) {
		require.Contains(t, got, "GET /holder-ptr-callee")
		r := got["GET /holder-ptr-callee"]
		require.Equal(t, andKeyBearer, r.Security, "field provenance must bind to a *holder parameter")
	})

	t.Run("tuple_ptr_field", func(t *testing.T) {
		require.Contains(t, got, "GET /tuple-ptr-field")
		r := got["GET /tuple-ptr-field"]
		require.Equal(t, andKeyBearer, r.Security, "p, p.W = &b, w writes w to a.W")
	})

	t.Run("struct_copy", func(t *testing.T) {
		require.Contains(t, got, "GET /struct-copy")
		r := got["GET /struct-copy"]
		require.Equal(t, andKeyBearer, r.Security, "b := a must copy a.W field provenance")
	})

	t.Run("nested_field_ptr", func(t *testing.T) {
		require.Contains(t, got, "GET /nested-field-ptr")
		r := got["GET /nested-field-ptr"]
		require.Equal(t, bearerOnly, r.Security, "p := &a.H; p.W = recorder must invalidate a.H.W")
		require.False(t, hasSecurityScheme(r, "apiKeyAuth"))
	})

	t.Run("returning_branch", func(t *testing.T) {
		require.Contains(t, got, "GET /returning-branch")
		r := got["GET /returning-branch"]
		require.Equal(t, andKeyBearer, r.Security, "returning branch must not join into the continuing writer state")
	})

	t.Run("forward_ten", func(t *testing.T) {
		require.Contains(t, got, "GET /forward-ten")
		r := got["GET /forward-ten"]
		require.Equal(t, andKeyBearer, r.Security, "ten-helper forwarding chain must keep apiKeyAuth")
	})

	t.Run("forward_nine", func(t *testing.T) {
		require.Contains(t, got, "GET /forward-nine")
		r := got["GET /forward-nine"]
		require.Equal(t, andKeyBearer, r.Security, "nine-helper suffix chain must keep apiKeyAuth")
	})

	t.Run("forward_seventeen", func(t *testing.T) {
		require.Contains(t, got, "GET /forward-seventeen")
		r := got["GET /forward-seventeen"]
		require.Equal(t, bearerOnly, r.Security, "chain beyond the write-through depth limit must not count as forwarding")
		require.False(t, hasSecurityScheme(r, "apiKeyAuth"))
	})

	t.Run("forward_sixteen", func(t *testing.T) {
		require.Contains(t, got, "GET /forward-sixteen")
		r := got["GET /forward-sixteen"]
		require.Equal(t, andKeyBearer, r.Security, "sixteen-helper suffix chain must keep apiKeyAuth")
	})

	t.Run("cycle_ab", func(t *testing.T) {
		require.Contains(t, got, "GET /cycle-ab")
		r := got["GET /cycle-ab"]
		require.Equal(t, andKeyBearer, r.Security, "A writes after calling B")
	})

	t.Run("cycle_b", func(t *testing.T) {
		require.Contains(t, got, "GET /cycle-b")
		r := got["GET /cycle-b"]
		require.Equal(t, andKeyBearer, r.Security, "B must still forward when A was scanned first")
	})

	t.Run("encoder_cycle", func(t *testing.T) {
		require.Contains(t, got, "GET /encoder-cycle")
		r := got["GET /encoder-cycle"]
		require.Equal(t, andKeyBearer, r.Security, "cyclic encoder aliases must terminate and keep json forwarding")
	})

	t.Run("forward_loop", func(t *testing.T) {
		require.Contains(t, got, "GET /forward-loop")
		r := got["GET /forward-loop"]
		require.Equal(t, andKeyBearer, r.Security, "WriteHeader inside a one-iteration loop must count as forwarding")
	})

	t.Run("forward_switch", func(t *testing.T) {
		require.Contains(t, got, "GET /forward-switch")
		r := got["GET /forward-switch"]
		require.Equal(t, andKeyBearer, r.Security, "WriteHeader inside a default-only switch must count as forwarding")
	})

	t.Run("forward_switch_assign", func(t *testing.T) {
		require.Contains(t, got, "GET /forward-switch-assign")
		r := got["GET /forward-switch-assign"]
		require.Equal(t, andKeyBearer, r.Security, "WriteHeader after a default-only switch assignment must count as forwarding")
	})

	t.Run("overwrite_then_branch", func(t *testing.T) {
		require.Contains(t, got, "GET /overwrite-then-branch")
		r := got["GET /overwrite-then-branch"]
		require.Equal(t, andKeyBearer, r.Security, "unconditional rw = w must supersede an earlier recorder assignment")
	})

	t.Run("forward_join_if", func(t *testing.T) {
		require.Contains(t, got, "GET /forward-join-if")
		r := got["GET /forward-join-if"]
		require.Equal(t, bearerOnly, r.Security, "joined if that assigns only private recorders must drop apiKeyAuth")
		require.False(t, hasSecurityScheme(r, "apiKeyAuth"))
	})

	t.Run("inner_swallow", func(t *testing.T) {
		require.Contains(t, got, "GET /inner-swallow")
		r := got["GET /inner-swallow"]
		require.Equal(t, bearerOnly, r.Security, "helper WriteHeader on a swallowing inner wrapper must drop apiKeyAuth")
		require.False(t, hasSecurityScheme(r, "apiKeyAuth"))
	})

	t.Run("inner_forward", func(t *testing.T) {
		require.Contains(t, got, "GET /inner-forward")
		r := got["GET /inner-forward"]
		require.Equal(t, andKeyBearer, r.Security, "helper WriteHeader on an inner wrapper that forwards must keep apiKeyAuth")
	})

	t.Run("private_then_live", func(t *testing.T) {
		require.Contains(t, got, "GET /private-then-live")
		r := got["GET /private-then-live"]
		require.True(t, hasSecurityScheme(r, "apiKeyAuth"), "private 401 must not suppress a later live 401 without return")
	})

	t.Run("ptr_branch_both_live", func(t *testing.T) {
		require.Contains(t, got, "GET /ptr-branch-both-live")
		r := got["GET /ptr-branch-both-live"]
		require.Equal(t, andKeyBearer, r.Security, "p.W must stay live when both pointer targets hold the live writer")
	})

	t.Run("ptr_join_write_through", func(t *testing.T) {
		require.Contains(t, got, "GET /ptr-join-write-through")
		r := got["GET /ptr-join-write-through"]
		require.Equal(t, bearerOnly, r.Security, "write through joined pointer must invalidate a.W")
		require.False(t, hasSecurityScheme(r, "apiKeyAuth"))
	})

	t.Run("ptr_join_target_overwrite", func(t *testing.T) {
		require.Contains(t, got, "GET /ptr-join-target-overwrite")
		r := got["GET /ptr-join-target-overwrite"]
		require.Equal(t, bearerOnly, r.Security, "overwriting both joined pointer targets must drop p.W liveness")
		require.False(t, hasSecurityScheme(r, "apiKeyAuth"))
	})

	t.Run("ptr_join_weak_live_targets", func(t *testing.T) {
		require.Contains(t, got, "GET /ptr-join-weak-live-targets")
		r := got["GET /ptr-join-weak-live-targets"]
		require.Equal(t, bearerOnly, r.Security, "p.W = w through a joined pointer must not mark a.W live")
		require.False(t, hasSecurityScheme(r, "apiKeyAuth"))
	})

	t.Run("ptr_join_weak_live_ptr", func(t *testing.T) {
		require.Contains(t, got, "GET /ptr-join-weak-live-ptr")
		r := got["GET /ptr-join-weak-live-ptr"]
		require.Equal(t, andKeyBearer, r.Security, "p.W = w through a joined pointer must leave p.W live")
	})

	t.Run("ptr_join_struct_clear", func(t *testing.T) {
		require.Contains(t, got, "GET /ptr-join-struct-clear")
		r := got["GET /ptr-join-struct-clear"]
		require.Equal(t, bearerOnly, r.Security, "replacing both joined struct values must drop promoted p.W")
		require.False(t, hasSecurityScheme(r, "apiKeyAuth"))
	})

	t.Run("ptr_join_struct_recorder", func(t *testing.T) {
		require.Contains(t, got, "GET /ptr-join-struct-recorder")
		r := got["GET /ptr-join-struct-recorder"]
		require.Equal(t, bearerOnly, r.Security, "replacing a joined struct with a recorder composite must drop promoted p.W")
		require.False(t, hasSecurityScheme(r, "apiKeyAuth"))
	})

	t.Run("overwrite_recorder_then_branch", func(t *testing.T) {
		require.Contains(t, got, "GET /overwrite-recorder-then-branch")
		r := got["GET /overwrite-recorder-then-branch"]
		require.Equal(t, bearerOnly, r.Security, "unconditional recorder overwrite must reset liveness before a later live branch")
		require.False(t, hasSecurityScheme(r, "apiKeyAuth"))
	})

	t.Run("mixed_live_unsupported", func(t *testing.T) {
		require.Contains(t, got, "GET /mixed-live-unsupported")
		r := got["GET /mixed-live-unsupported"]
		require.True(t, hasSecurityScheme(r, "apiKeyAuth"), "live unsupported API-key rejection must not be dropped when a sequential bearer gate exists")
		require.True(t, hasBearerAuth(r))
	})

	t.Run("method_cycle_a", func(t *testing.T) {
		require.Contains(t, got, "GET /method-cycle-a")
		r := got["GET /method-cycle-a"]
		require.Equal(t, andKeyBearer, r.Security, "A writes through its embedded writer")
	})

	t.Run("method_cycle_b", func(t *testing.T) {
		require.Contains(t, got, "GET /method-cycle-b")
		r := got["GET /method-cycle-b"]
		require.Equal(t, andKeyBearer, r.Security, "B must still forward when A was scanned first")
	})

	t.Run("recursive_wrapper", func(t *testing.T) {
		require.Contains(t, got, "GET /recursive-wrapper")
		r := got["GET /recursive-wrapper"]
		require.Equal(t, andKeyBearer, r.Security, "recursive wrapper else-branch WriteHeader must keep apiKeyAuth")
	})

	t.Run("loop_never", func(t *testing.T) {
		require.Contains(t, got, "GET /loop-never")
		r := got["GET /loop-never"]
		require.Equal(t, andKeyBearer, r.Security, "unentered loop must not drop the live receiver")
	})

	t.Run("loop_once_recorder", func(t *testing.T) {
		require.Contains(t, got, "GET /loop-once-recorder")
		r := got["GET /loop-once-recorder"]
		require.Equal(t, bearerOnly, r.Security, "loop that replaces the receiver with a recorder must drop apiKeyAuth")
		require.False(t, hasSecurityScheme(r, "apiKeyAuth"))
	})

	t.Run("loop_field_storage", func(t *testing.T) {
		require.Contains(t, got, "GET /loop-field-storage")
		r := got["GET /loop-field-storage"]
		require.Equal(t, bearerOnly, r.Security, "distinct struct fields must not share loop-entry proof")
		require.False(t, hasSecurityScheme(r, "apiKeyAuth"))
	})

	t.Run("loop_status_shadow", func(t *testing.T) {
		require.Contains(t, got, "GET /loop-status-shadow")
		r := got["GET /loop-status-shadow"]
		require.Equal(t, bearerOnly, r.Security, "StatusOK variable must not use the http status-name fallback for loop entry")
		require.False(t, hasSecurityScheme(r, "apiKeyAuth"))
	})

	t.Run("reassign_same_live_alias", func(t *testing.T) {
		require.Contains(t, got, "GET /reassign-same-live-alias")
		r := got["GET /reassign-same-live-alias"]
		require.Equal(t, andKeyBearer, r.Security, "rw := out; if { rw = out } must keep apiKeyAuth")
	})

	t.Run("reassign_same_live_alias_no_branch", func(t *testing.T) {
		require.Contains(t, got, "GET /reassign-same-live-alias-no-branch")
		r := got["GET /reassign-same-live-alias-no-branch"]
		require.Equal(t, andKeyBearer, r.Security, "out := w; rw := out must keep apiKeyAuth")
	})

	t.Run("holder_self_field_assign", func(t *testing.T) {
		require.Contains(t, got, "GET /holder-self-field-assign")
		r := got["GET /holder-self-field-assign"]
		require.Equal(t, andKeyBearer, r.Security, "a = holder{W: a.W} must keep the live writer")
	})

	t.Run("holder_self_assign", func(t *testing.T) {
		require.Contains(t, got, "GET /holder-self-assign")
		r := got["GET /holder-self-assign"]
		require.Equal(t, andKeyBearer, r.Security, "a = a must keep field provenance")
	})

	t.Run("holder_empty_replace", func(t *testing.T) {
		require.Contains(t, got, "GET /holder-empty-replace")
		r := got["GET /holder-empty-replace"]
		require.Equal(t, bearerOnly, r.Security, "a = holder{} must drop a.W liveness")
		require.False(t, hasSecurityScheme(r, "apiKeyAuth"))
	})

	t.Run("ptr_join_live_then_target_live", func(t *testing.T) {
		require.Contains(t, got, "GET /ptr-join-live-then-target-live")
		r := got["GET /ptr-join-live-then-target-live"]
		require.Equal(t, andKeyBearer, r.Security, "a live write to a.W must not kill already-live p.W")
	})

	t.Run("ptr_join_live_then_target_private", func(t *testing.T) {
		require.Contains(t, got, "GET /ptr-join-live-then-target-private")
		r := got["GET /ptr-join-live-then-target-private"]
		require.Equal(t, bearerOnly, r.Security, "a private write to a possible target must drop p.W")
		require.False(t, hasSecurityScheme(r, "apiKeyAuth"))
	})
}

func TestExtract_AuthReviewFanoutHelpers(t *testing.T) {
	for _, rel := range []string{"stdlib/authreview6fan7", "stdlib/authreview6fan8"} {
		t.Run(rel, func(t *testing.T) {
			start := time.Now()
			spec := mustExtract(t, rel, extract.Options{Engine: "stdlib"})
			elapsed := time.Since(start)
			require.Less(t, elapsed, 2*time.Second, "completed negative helper scans must be memoized")
			got := indexRoutes(spec)
			require.Contains(t, got, "GET /fanout")
			require.False(t, hasSecurityScheme(got["GET /fanout"], "apiKeyAuth"), "Header-only helpers must not count as forwarding")
			require.True(t, hasBearerAuth(got["GET /fanout"]))
		})
	}
}

func TestExtract_AuthReviewCycleFanoutHelpers(t *testing.T) {
	for _, rel := range []string{"stdlib/authreview6cyclefan6", "stdlib/authreview6cyclefan7"} {
		t.Run(rel, func(t *testing.T) {
			start := time.Now()
			spec := mustExtract(t, rel, extract.Options{Engine: "stdlib"})
			elapsed := time.Since(start)
			t.Logf("%s extract took %s", rel, elapsed)
			require.Less(t, elapsed, 2*time.Second, "cycle-prefixed completed negative helper scans must be memoized")
			got := indexRoutes(spec)
			require.Contains(t, got, "GET /fanout")
			require.False(t, hasSecurityScheme(got["GET /fanout"], "apiKeyAuth"), "Header-only helpers after a method cycle must not count as forwarding")
			require.True(t, hasBearerAuth(got["GET /fanout"]))
		})
	}
}
