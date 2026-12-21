package extract_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/stretchr/testify/require"

	_ "github.com/julienschmidt/httprouter"
)

func TestExtract_HttpRouterBasic(t *testing.T) {
	spec := mustExtract(t, "httprouter/basic", extract.Options{Engine: "httprouter"})
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /ping")
	require.Contains(t, got, "GET /users/{id}")
	require.Contains(t, got, "POST /users")
	require.Contains(t, got, "PUT /users/{id}")
	require.Contains(t, got, "PATCH /users/{id}")
	require.Contains(t, got, "DELETE /users/{id}")
	require.Contains(t, got, "HEAD /users/{id}")
	require.Contains(t, got, "OPTIONS /users")
	require.Contains(t, got, "GET /handle")
	require.Contains(t, got, "PUT /handler")
	require.Contains(t, got, "PATCH /handler-func")
	require.Contains(t, got, "GET /static/{filepath}")
	require.Contains(t, got, "GET /files/{filepath}")
	require.Contains(t, got, "GET /fromctx/{name}")
	require.Contains(t, got, "GET /value")
	require.Contains(t, got, "GET /ptr")
	require.Contains(t, got, "GET /new")
	require.NotContains(t, got, "GET /users/:id")
	require.NotContains(t, got, "GET /files/*filepath")
	require.NotContains(t, got, "GET /static/*filepath")

	user := got["GET /users/{id}"]
	require.Equal(t, extract.FrameworkHttpRouter, user.Framework)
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

	files := got["GET /files/{filepath}"]
	require.True(t, hasParam(files, extract.InPath, "filepath"))
	static := got["GET /static/{filepath}"]
	require.True(t, hasParam(static, extract.InPath, "filepath"))
	require.True(t, hasStatus(static, http.StatusOK))

	from := got["GET /fromctx/{name}"]
	require.True(t, hasParam(from, extract.InPath, "name"))

	require.True(t, hasStatus(got["PUT /handler"], http.StatusNoContent))
	require.True(t, hasStatus(got["PATCH /handler-func"], http.StatusAccepted))
	assertRouteOrder(t, spec)
}

func TestExtract_HttpRouterComputed(t *testing.T) {
	spec := mustExtract(t, "httprouter/computed", extract.Options{Engine: "httprouter"})
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /api/users")
	require.Contains(t, got, "GET /api/health")
	require.Contains(t, got, "POST /fmt/items")
	require.Contains(t, got, "GET /api/fp")
	require.Contains(t, got, "GET /trim")
	require.Contains(t, got, "GET /ok")
	require.NotContains(t, got, "GET /users")
	require.NotContains(t, got, "GET /x")
	require.NotEmpty(t, spec.Warnings)
	joined := strings.Join(spec.Warnings, "\n")
	require.Contains(t, joined, "warning: could not resolve route path at")
	assertRouteOrder(t, spec)
}

func TestExtract_HttpRouterHelpers(t *testing.T) {
	for _, engine := range []string{"auto", "httprouter"} {
		t.Run(engine, func(t *testing.T) {
			spec := mustExtract(t, "httprouter/helpers", extract.Options{Engine: engine})
			got := indexRoutes(spec)

			require.Contains(t, got, "GET /registered")
			require.Contains(t, got, "GET /factory")
			require.Contains(t, got, "GET /as-handler")
			require.Contains(t, got, "GET /alias")
			require.Contains(t, got, "GET /dot")
			require.Contains(t, got, "GET /pkg")
			require.Contains(t, got, "GET /cross")
			require.Contains(t, got, "GET /wrapped")
			require.Contains(t, got, "GET /nested")
			require.Contains(t, got, "GET /plain")

			wrapped := got["GET /wrapped"]
			require.Equal(t, extract.FrameworkHttpRouter, wrapped.Framework)
			require.True(t, hasStatus(wrapped, http.StatusOK))
			ok := responseByStatus(wrapped, http.StatusOK)
			require.NotNil(t, ok.Body)
			require.Equal(t, "application/json", ok.Body.ContentType)

			nested := got["GET /nested"]
			require.True(t, hasParam(nested, extract.InHeader, "Authorization"))
			require.True(t, hasStatus(nested, http.StatusUnauthorized))
			require.True(t, hasStatus(nested, http.StatusOK))

			plain := got["GET /plain"]
			require.True(t, hasStatus(plain, http.StatusNoContent))
			assertRouteOrder(t, spec)
		})
	}
}

func TestExtract_HttpRouterFactoryInstances(t *testing.T) {
	for _, engine := range []string{"auto", "httprouter"} {
		t.Run(engine, func(t *testing.T) {
			spec := mustExtract(t, "httprouter/factoryinst", extract.Options{Engine: engine})
			got := indexRoutes(spec)

			require.Contains(t, got, "GET /ping")
			require.Contains(t, got, "GET /one")
			require.Contains(t, got, "GET /two")
			require.Contains(t, got, "GET /ready")
			require.Contains(t, got, "GET /onlyp")
			require.Contains(t, got, "GET /shared")

			require.True(t, hasStatus(got["GET /one"], http.StatusCreated))
			require.True(t, hasStatus(got["GET /two"], http.StatusAccepted))
			require.False(t, hasStatus(got["GET /one"], http.StatusAccepted))
			require.False(t, hasStatus(got["GET /two"], http.StatusCreated))
			assertRouteOrder(t, spec)
		})
	}
}

func TestExtract_HttpRouterFakeTypesIgnored(t *testing.T) {
	spec := mustExtract(t, "httprouter/faketypes", extract.Options{Engine: "httprouter"})
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /real")
	require.NotContains(t, got, "GET /fake")
	require.NotContains(t, got, "POST /fake")
	require.NotContains(t, got, "PUT /fake")
	require.Equal(t, extract.FrameworkHttpRouter, got["GET /real"].Framework)
	require.True(t, hasStatus(got["GET /real"], http.StatusOK))
	require.False(t, hasStatus(got["GET /real"], http.StatusTeapot))
	assertRouteOrder(t, spec)
}

func TestExtract_HttpRouterAutoEngine(t *testing.T) {
	spec := mustExtract(t, "httprouter/basic", extract.Options{})
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /ping")
	require.Equal(t, extract.FrameworkHttpRouter, got["GET /ping"].Framework)
	for _, r := range spec.Routes {
		require.Equal(t, extract.FrameworkHttpRouter, r.Framework, "%s %s", r.Method, r.Path)
	}
}

func TestExtract_HttpRouterEngineExplicit(t *testing.T) {
	spec := mustExtract(t, "httprouter/basic", extract.Options{Engine: "httprouter"})
	require.NotEmpty(t, spec.Routes)
	require.Equal(t, extract.FrameworkHttpRouter, spec.Routes[0].Framework)
}

func TestExtract_HttpRouterEngineOnNonImporting(t *testing.T) {
	spec := mustExtract(t, "stdlib/basic", extract.Options{Engine: "httprouter"})
	for _, r := range spec.Routes {
		require.NotEqual(t, extract.FrameworkStdlib, r.Framework, "%s %s", r.Method, r.Path)
		require.Equal(t, extract.FrameworkHttpRouter, r.Framework)
	}
	got := indexRoutes(spec)
	require.NotContains(t, got, "GET /home")
	require.NotContains(t, got, "POST /contact")
}

func TestExtract_HttpRouterAutoSkipsWhenAbsent(t *testing.T) {
	spec := mustExtract(t, "stdlib/basic", extract.Options{})
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /home")
	for _, r := range spec.Routes {
		require.NotEqual(t, extract.FrameworkHttpRouter, r.Framework, "%s %s", r.Method, r.Path)
	}
}

func TestExtract_HttpRouterDeterministic(t *testing.T) {
	a := mustExtract(t, "httprouter/basic", extract.Options{Engine: "httprouter"})
	b := mustExtract(t, "httprouter/basic", extract.Options{Engine: "httprouter"})
	require.Equal(t, routeKeys(a), routeKeys(b))
	require.Equal(t, paramNames(a), paramNames(b))
}

func TestExtract_HttpRouterMethodExpr(t *testing.T) {
	spec := mustExtract(t, "httprouter/methodexpr", extract.Options{Engine: "httprouter"})
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /ping")
	require.Contains(t, got, "GET /handle")
	require.Contains(t, got, "PUT /handler")
	require.Contains(t, got, "PATCH /handler-func")
	require.Contains(t, got, "GET /static/{filepath}")
	require.Contains(t, got, "GET /value")

	static := got["GET /static/{filepath}"]
	require.Equal(t, extract.FrameworkHttpRouter, static.Framework)
	require.True(t, hasParam(static, extract.InPath, "filepath"))
	require.True(t, paramRequired(static, extract.InPath, "filepath"))
	require.True(t, hasStatus(static, http.StatusOK))

	require.Equal(t, extract.FrameworkHttpRouter, got["GET /ping"].Framework)
	require.True(t, hasStatus(got["PUT /handler"], http.StatusNoContent))
	require.True(t, hasStatus(got["PATCH /handler-func"], http.StatusAccepted))

	for _, w := range spec.Warnings {
		require.NotContains(t, w, "could not resolve route path")
	}
	assertRouteOrder(t, spec)
}

func TestExtract_HttpRouterSharedHandlerPathParams(t *testing.T) {
	spec := mustExtract(t, "httprouter/sharedhandler", extract.Options{Engine: "httprouter"})
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /users")
	require.Contains(t, got, "GET /users/{id}")
	require.Contains(t, got, "GET /files")
	require.Contains(t, got, "GET /files/{filepath}")

	users := got["GET /users"]
	require.False(t, hasParam(users, extract.InPath, "id"))
	require.False(t, hasParam(users, extract.InPath, "filepath"))
	require.True(t, hasParam(users, extract.InQuery, "expand"))
	require.True(t, hasParam(users, extract.InHeader, "X-Request-Id"))

	user := got["GET /users/{id}"]
	require.True(t, hasParam(user, extract.InPath, "id"))
	require.True(t, paramRequired(user, extract.InPath, "id"))
	require.False(t, hasParam(user, extract.InPath, "filepath"))
	require.True(t, hasParam(user, extract.InQuery, "expand"))
	require.True(t, hasParam(user, extract.InHeader, "X-Request-Id"))

	files := got["GET /files"]
	require.False(t, hasParam(files, extract.InPath, "id"))
	require.False(t, hasParam(files, extract.InPath, "filepath"))
	require.True(t, hasParam(files, extract.InQuery, "expand"))
	require.True(t, hasParam(files, extract.InHeader, "X-Request-Id"))

	file := got["GET /files/{filepath}"]
	require.True(t, hasParam(file, extract.InPath, "filepath"))
	require.True(t, paramRequired(file, extract.InPath, "filepath"))
	require.False(t, hasParam(file, extract.InPath, "id"))
	require.True(t, hasParam(file, extract.InQuery, "expand"))
	require.True(t, hasParam(file, extract.InHeader, "X-Request-Id"))

	assertRouteOrder(t, spec)
}
