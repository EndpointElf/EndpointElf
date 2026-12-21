package extract_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/EndpointElf/EndpointElf/pkg/openapi"
	"github.com/getkin/kin-openapi/openapi3"
	"github.com/stretchr/testify/require"

	_ "github.com/go-chi/chi/v5"
	_ "github.com/go-chi/chi/v5/middleware"
)

func TestExtract_ChiBasic(t *testing.T) {
	spec := mustExtract(t, "chi/basic", extract.Options{Engine: "chi"})
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /ping")
	require.Contains(t, got, "GET /users/{id}")
	require.Contains(t, got, "POST /users")
	require.Contains(t, got, "PUT /users/{id}")
	require.Contains(t, got, "PATCH /users/{id}")
	require.Contains(t, got, "DELETE /users/{id}")
	require.Contains(t, got, "HEAD /users/{id}")
	require.Contains(t, got, "OPTIONS /users")
	require.Contains(t, got, "CONNECT /tunnel")
	require.Contains(t, got, "TRACE /trace")
	require.Contains(t, got, "GET /handle")
	require.Contains(t, got, "PUT /method-func")
	require.Contains(t, got, "GET /all")
	require.Contains(t, got, "POST /all")
	require.Contains(t, got, "PUT /all")
	require.Contains(t, got, "PATCH /all")
	require.Contains(t, got, "HEAD /all")
	require.Contains(t, got, "OPTIONS /all")
	require.Contains(t, got, "DELETE /all")
	require.Contains(t, got, "CONNECT /all")
	require.Contains(t, got, "TRACE /all")
	require.Contains(t, got, "GET /branched")
	require.Contains(t, got, "POST /branched")
	require.NotContains(t, got, "PUT /branched")
	require.Contains(t, got, "POST /pattern-method")
	require.Contains(t, got, "GET /new")

	user := got["GET /users/{id}"]
	require.Equal(t, extract.FrameworkChi, user.Framework)
	require.True(t, hasParam(user, extract.InPath, "id"))
	require.True(t, paramRequired(user, extract.InPath, "id"))
	require.True(t, hasParam(user, extract.InQuery, "expand"))
	require.True(t, hasParam(user, extract.InHeader, "X-Request-Id"))
	require.True(t, hasStatus(user, http.StatusOK))
	require.True(t, hasStatus(user, http.StatusBadRequest))

	create := got["POST /users"]
	require.NotNil(t, create.RequestBody)
	require.Equal(t, "application/json", create.RequestBody.ContentType)
	require.True(t, hasStatus(create, http.StatusCreated))
	require.True(t, hasStatus(create, http.StatusBadRequest))
	require.Contains(t, spec.Schemas, "CreateUser")
	require.Contains(t, spec.Schemas, "User")

	require.True(t, hasStatus(got["GET /branched"], http.StatusOK))
	require.True(t, hasStatus(got["POST /branched"], http.StatusCreated))
	require.True(t, hasStatus(got["POST /pattern-method"], http.StatusAccepted))
	assertRouteOrder(t, spec)
}

func TestExtract_ChiNested(t *testing.T) {
	spec := mustExtract(t, "chi/nested", extract.Options{Engine: "chi"})
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /api/users")
	require.Contains(t, got, "GET /api/users/{id}")
	require.Contains(t, got, "GET /api/v2/items")
	require.Contains(t, got, "GET /grouped")
	require.Contains(t, got, "GET /admin/stats")
	require.Contains(t, got, "GET /svc/ready")
	require.Contains(t, got, "GET /registered")
	require.Contains(t, got, "GET /muxed")
	require.Contains(t, got, "GET /v1/users")
	require.Contains(t, got, "GET /v1/users/{id}")
	require.Contains(t, got, "GET /legacy/users")
	require.Contains(t, got, "GET /legacy/users/{id}")
	require.Contains(t, got, "GET /svc/status")
	require.Contains(t, got, "GET /hv1/users")

	require.NotContains(t, got, "GET /users")
	require.NotContains(t, got, "GET /stats")
	require.NotContains(t, got, "GET /ready")
	require.NotContains(t, got, "GET /status")
	require.NotContains(t, got, "GET /items")

	require.True(t, hasParam(got["GET /api/users/{id}"], extract.InPath, "id"))
	require.True(t, hasStatus(got["GET /admin/stats"], http.StatusOK))
	require.True(t, hasStatus(got["GET /svc/ready"], http.StatusNoContent))
	assertRouteOrder(t, spec)
}

func TestExtract_ChiMiddleware(t *testing.T) {
	spec := mustExtract(t, "chi/middleware", extract.Options{Engine: "chi"})
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /secret")
	require.Contains(t, got, "GET /open")
	require.Contains(t, got, "GET /inline")
	require.Contains(t, got, "GET /admin/users")
	require.Contains(t, got, "GET /dup/again")
	require.Contains(t, got, "GET /gate/ping")

	secret := got["GET /secret"]
	require.True(t, hasParam(secret, extract.InHeader, "Authorization"))
	require.True(t, hasStatus(secret, http.StatusUnauthorized))
	require.True(t, hasStatus(secret, http.StatusOK))
	ok := responseByStatus(secret, http.StatusOK)
	require.NotNil(t, ok.Body)
	require.Equal(t, "application/json", ok.Body.ContentType)
	require.Equal(t, "Secret", ok.Body.Schema.Ref)

	open := got["GET /open"]
	require.True(t, hasParam(open, extract.InHeader, "Authorization"))
	require.True(t, hasStatus(open, http.StatusUnauthorized))
	require.True(t, hasStatus(open, http.StatusNoContent))

	inline := got["GET /inline"]
	require.True(t, hasParam(inline, extract.InHeader, "Authorization"))
	require.True(t, hasStatus(inline, http.StatusUnauthorized))
	require.True(t, hasStatus(inline, http.StatusOK))

	admin := got["GET /admin/users"]
	require.True(t, hasParam(admin, extract.InHeader, "Authorization"))
	require.True(t, hasParam(admin, extract.InHeader, "X-Admin"))
	require.True(t, hasStatus(admin, http.StatusUnauthorized))
	require.True(t, hasStatus(admin, http.StatusForbidden))
	require.True(t, hasStatus(admin, http.StatusOK))

	dup := got["GET /dup/again"]
	require.True(t, hasParam(dup, extract.InHeader, "Authorization"))
	require.True(t, hasStatus(dup, http.StatusUnauthorized))
	require.True(t, hasStatus(dup, http.StatusOK))

	gate := got["GET /gate/ping"]
	require.True(t, hasParam(gate, extract.InHeader, "Authorization"))
	require.True(t, hasStatus(gate, http.StatusUnauthorized))
	require.True(t, hasStatus(gate, http.StatusNoContent))
	assertRouteOrder(t, spec)
}

func TestExtract_ChiRegex(t *testing.T) {
	spec := mustExtract(t, "chi/regex", extract.Options{Engine: "chi"})
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /users/{id}")
	require.Contains(t, got, "GET /posts/{slug}")
	require.Contains(t, got, "GET /files/{*}")
	require.Contains(t, got, "GET /fromctx/{name}")
	require.NotContains(t, got, "GET /users/{id:[0-9]+}")
	require.NotContains(t, got, "GET /files/*")

	user := got["GET /users/{id}"]
	require.True(t, hasParam(user, extract.InPath, "id"))
	require.Equal(t, "[0-9]+", paramPattern(user, extract.InPath, "id"))
	require.True(t, hasStatus(user, http.StatusOK))

	post := got["GET /posts/{slug}"]
	require.Equal(t, "[a-z0-9-]+", paramPattern(post, extract.InPath, "slug"))

	file := got["GET /files/{*}"]
	require.True(t, hasParam(file, extract.InPath, "*"))

	from := got["GET /fromctx/{name}"]
	require.True(t, hasParam(from, extract.InPath, "name"))
	assertRouteOrder(t, spec)
}

func TestExtract_ChiComputed(t *testing.T) {
	spec := mustExtract(t, "chi/computed", extract.Options{Engine: "chi"})
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /api/users")
	require.Contains(t, got, "GET /api/health")
	require.Contains(t, got, "GET /api/v1/items")
	require.NotContains(t, got, "GET /users")
	require.NotContains(t, got, "GET /items")
	assertRouteOrder(t, spec)
}

func TestExtract_ChiAutoEngine(t *testing.T) {
	spec := mustExtract(t, "chi/basic", extract.Options{})
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /ping")
	require.Equal(t, extract.FrameworkChi, got["GET /ping"].Framework)
	for _, r := range spec.Routes {
		require.Equal(t, extract.FrameworkChi, r.Framework, "%s %s", r.Method, r.Path)
	}
}

func TestExtract_ChiEngineExplicit(t *testing.T) {
	spec := mustExtract(t, "chi/basic", extract.Options{Engine: "chi"})
	require.NotEmpty(t, spec.Routes)
	require.Equal(t, extract.FrameworkChi, spec.Routes[0].Framework)
}

func TestExtract_ChiNestedDeterministic(t *testing.T) {
	a := mustExtract(t, "chi/nested", extract.Options{Engine: "chi"})
	b := mustExtract(t, "chi/nested", extract.Options{Engine: "chi"})
	require.Equal(t, routeKeys(a), routeKeys(b))
	require.Equal(t, paramNames(a), paramNames(b))
}

func TestExtract_ChiReviewFixes(t *testing.T) {
	spec := mustExtract(t, "chi/reviewfixes", extract.Options{Engine: "chi"})
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /early")
	require.Contains(t, got, "GET /admin/stats")
	require.Contains(t, got, "GET /svc/ready")
	require.Contains(t, got, "GET /fromrouter/stats")
	require.Contains(t, got, "GET /ident/ready")
	require.Contains(t, got, "GET /a/ping")
	require.Contains(t, got, "GET /b/ping")
	require.Contains(t, got, "GET /c/ping")
	require.Contains(t, got, "GET /rt/in")
	require.NotContains(t, got, "GET /stats")
	require.NotContains(t, got, "GET /ready")
	require.NotContains(t, got, "GET /ping")
	require.NotContains(t, got, "GET /in")

	early := got["GET /early"]
	require.True(t, hasParam(early, extract.InHeader, "Authorization"))
	require.True(t, hasParam(early, extract.InHeader, "X-Late"))
	require.True(t, hasStatus(early, http.StatusUnauthorized))
	require.True(t, hasStatus(early, http.StatusTeapot))
	require.True(t, hasStatus(early, http.StatusOK))

	for _, key := range []string{
		"GET /admin/stats",
		"GET /svc/ready",
		"GET /fromrouter/stats",
		"GET /ident/ready",
		"GET /a/ping",
		"GET /b/ping",
		"GET /rt/in",
	} {
		rt := got[key]
		require.True(t, hasParam(rt, extract.InHeader, "Authorization"), "%s missing Authorization", key)
		require.True(t, hasParam(rt, extract.InHeader, "X-Late"), "%s missing X-Late", key)
		require.True(t, hasStatus(rt, http.StatusUnauthorized), "%s missing 401", key)
		require.True(t, hasStatus(rt, http.StatusTeapot), "%s missing 418", key)
		require.False(t, hasParam(rt, extract.InHeader, "X-Other"), "%s leaked X-Other", key)
	}

	c := got["GET /c/ping"]
	require.True(t, hasParam(c, extract.InHeader, "X-Other"))
	require.True(t, hasStatus(c, http.StatusForbidden))
	require.False(t, hasParam(c, extract.InHeader, "Authorization"))
	require.False(t, hasParam(c, extract.InHeader, "X-Late"))
	assertRouteOrder(t, spec)
}

func TestExtract_ChiMiddlewareOnlyImport(t *testing.T) {
	spec := mustExtract(t, "chi/mwimport", extract.Options{})
	for _, r := range spec.Routes {
		require.NotEqual(t, extract.FrameworkChi, r.Framework, "%s %s", r.Method, r.Path)
	}
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /ping")
}

func TestExtract_ChiCatchAllOpenAPIValid(t *testing.T) {
	spec := mustExtract(t, "chi/regex", extract.Options{Engine: "chi"})
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /files/{*}")
	require.True(t, hasParam(got["GET /files/{*}"], extract.InPath, "*"))

	doc := openapi.FromSpec(spec)
	require.NotNil(t, doc)
	raw, err := openapi.MarshalYAML(doc)
	require.NoError(t, err)
	loaded, err := openapi3.NewLoader().LoadFromData(raw)
	require.NoError(t, err)
	require.NoError(t, loaded.Validate(context.Background()))
}

func TestExtract_ChiLegacyV1(t *testing.T) {
	spec := mustExtract(t, "chi/legacy", extract.Options{Engine: "chi"})
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /users/{id}")
	require.Contains(t, got, "GET /api/items")
	require.NotContains(t, got, "GET /users/{id:[0-9]+}")
	require.True(t, hasParam(got["GET /users/{id}"], extract.InPath, "id"))
	require.Equal(t, "[0-9]+", paramPattern(got["GET /users/{id}"], extract.InPath, "id"))
	require.Equal(t, extract.FrameworkChi, got["GET /users/{id}"].Framework)
	require.Equal(t, extract.FrameworkChi, got["GET /api/items"].Framework)
}

func TestExtract_ChiStdlibMount(t *testing.T) {
	for _, engine := range []string{"auto", "chi"} {
		t.Run(engine, func(t *testing.T) {
			spec := mustExtract(t, "chi/stdmount", extract.Options{Engine: engine})
			got := indexRoutes(spec)

			require.Contains(t, got, "GET /stdmount/std")
			require.Contains(t, got, "GET /api/std/inner")
			require.Contains(t, got, "GET /helper/ready")
			require.Contains(t, got, "GET /ident/ready")
			require.NotContains(t, got, "GET /std")
			require.NotContains(t, got, "GET /inner")
			require.NotContains(t, got, "GET /ready")

			for _, key := range []string{
				"GET /stdmount/std",
				"GET /api/std/inner",
				"GET /helper/ready",
				"GET /ident/ready",
			} {
				rt := got[key]
				require.Equal(t, extract.FrameworkStdlib, rt.Framework, "%s", key)
				require.True(t, hasParam(rt, extract.InHeader, "Authorization"), "%s missing Authorization", key)
				require.True(t, hasStatus(rt, http.StatusUnauthorized), "%s missing 401", key)
				require.True(t, hasStatus(rt, http.StatusOK), "%s missing 200", key)
			}
			assertRouteOrder(t, spec)
		})
	}
}

func TestExtract_ChiRouterUsesClearedBetweenCalls(t *testing.T) {
	dir := testdata(t, "chi/mwleak")
	prog, err := extract.LoadWithOptions([]string{dir}, extract.Options{})
	require.NoError(t, err)

	first, err := prog.Extract(extract.Options{Engine: "chi"})
	require.NoError(t, err)
	firstGot := indexRoutes(first)
	require.Contains(t, firstGot, "GET /ok")
	require.True(t, hasParam(firstGot["GET /ok"], extract.InHeader, "Authorization"))

	second, err := prog.Extract(extract.Options{Engine: "chi", ExcludePaths: []string{"mw"}})
	require.NoError(t, err)
	secondGot := indexRoutes(second)
	require.Contains(t, secondGot, "GET /ok")
	require.False(t, hasParam(secondGot["GET /ok"], extract.InHeader, "Authorization"))
}
