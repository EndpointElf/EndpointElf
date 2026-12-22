package extract_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/stretchr/testify/require"
)

func TestExtract_WrapperReviewStdlib(t *testing.T) {
	spec := mustExtract(t, "stdlib/wrapperreview", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)

	// 5013654408: methods = append(methods, "POST") terminates and keeps both verbs.
	require.Contains(t, got, "GET /items")
	require.Contains(t, got, "POST /items")

	// 5013654356: full := "/v1" + path
	require.Contains(t, got, "GET /v1/items")

	// 5013654450: independent rejected handler, unused caller h.
	require.Contains(t, got, "GET /rejected")
	require.True(t, hasStatus(got["GET /rejected"], http.StatusForbidden))
	require.False(t, hasStatus(got["GET /rejected"], http.StatusCreated))

	// 5013654463: block-local h := rejected shadows parameter h.
	require.Contains(t, got, "GET /shadow")
	require.True(t, hasStatus(got["GET /shadow"], http.StatusForbidden))
	require.False(t, hasStatus(got["GET /shadow"], http.StatusCreated))

	// Self-referential handler = StripPrefix(pattern, handler) must not hide
	// the earlier initializer that captures the handler parameter (boulder wfe.HandleFunc).
	require.Contains(t, got, "POST /boulder")
	require.True(t, hasStatus(got["POST /boulder"], http.StatusCreated))
	require.False(t, hasStatus(got["POST /boulder"], http.StatusMethodNotAllowed))
	require.NotContains(t, got, "GET /boulder")

	// 5013654398: constant-path nested inner(mux, "/health-nested", h)
	require.Contains(t, got, "GET /outer")
	require.Contains(t, got, "GET /health-nested")

	// Recursive wrapper A calling B calling A.
	require.Contains(t, got, "GET /a/cycle")
	require.Contains(t, got, "GET /b/cycle")

	// A3: unrelated label "POST" must not override GET-only handler.
	require.Contains(t, got, "GET /label")
	require.NotContains(t, got, "POST /label")

	// A1: depth-limited chain still emits the inner registration and a warning.
	require.Contains(t, got, "GET /deep")
	require.True(t, strings.Contains(strings.Join(spec.Warnings, "\n"), "wrapper expansion depth exceeded"))

	// 5013654432: cross-package wrapper-local handler metadata.
	require.Contains(t, got, "GET /pkg-local")
	require.True(t, hasStatus(got["GET /pkg-local"], http.StatusCreated))

	// 5013654333: StripPrefix via wrapper is a mount.
	require.Contains(t, got, "GET /api/health")
	require.NotContains(t, got, "GET /health")

	// 5013654366-style second mux via another package (stdlib Dual).
	require.Contains(t, got, "GET /v2/ready")

	// 5013654479: package-level http.Handle uses DefaultServeMux identity.
	require.Contains(t, got, "GET /mounted/default-health")
}

func TestExtract_WrapperReviewUserAppend(t *testing.T) {
	spec := mustExtract(t, "stdlib/userappend", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)

	require.Contains(t, got, "DELETE /user-append")
	require.NotContains(t, got, "GET /user-append")
}

func TestExtract_WrapperReviewPathCheckFallback(t *testing.T) {
	spec := mustExtract(t, "stdlib/wrapperpathcheck", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /wrapped")
	require.Contains(t, got, "GET /ping")
}

func TestExtract_WrapperReviewGorilla(t *testing.T) {
	spec := mustExtract(t, "gorilla/wrapperreview", extract.Options{Engine: "gorilla"})
	got := indexRoutes(spec)

	// 5013654374: methods slice by use, not the tags slice.
	require.Contains(t, got, "POST /tagged")
	require.NotContains(t, got, "GET /tagged")
	require.Contains(t, got, "POST /tagged-get-label")
	require.NotContains(t, got, "GET /tagged-get-label")
	require.True(t, hasStatus(got["POST /tagged"], http.StatusCreated))

	// 5013654386: complete gorilla chain.
	require.Contains(t, got, "GET /users/{id}")
	require.True(t, hasStatus(got["GET /users/{id}"], http.StatusCreated))
	require.True(t, hasParam(got["GET /users/{id}"], extract.InPath, "id"))
	require.Contains(t, got, "GET /plain")

	// N1 / PathPrefix in wrapper body with two caller prefixes.
	require.Contains(t, got, "GET /a/inner/x")
	require.Contains(t, got, "GET /b/inner/y")

	// 5013654366: every mux-like parameter at a cross-package call site.
	require.Contains(t, got, "GET /api/x")
	require.Contains(t, got, "GET /v2/x")
}

func TestExtract_WrapperReviewChi(t *testing.T) {
	spec := mustExtract(t, "chi/wrapperreview", extract.Options{Engine: "chi"})
	got := indexRoutes(spec)

	require.Contains(t, got, "POST /create")
	require.True(t, hasStatus(got["POST /create"], http.StatusCreated))

	// 5013654491: unresolved MethodFunc method is not treated as Handle.
	for _, r := range spec.Routes {
		require.NotEqual(t, "/unresolved-method", r.Path)
	}

	require.Contains(t, got, "GET /any")
	require.Contains(t, got, "POST /any")
	require.Contains(t, got, "GET /direct")
}
