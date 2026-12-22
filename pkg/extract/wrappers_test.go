package extract_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/stretchr/testify/require"
)

func TestExtract_StdlibWrappers(t *testing.T) {
	spec := mustExtract(t, "stdlib/wrappers", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)

	// Minimal reproduction: wrapper HandleFunc plus a direct registration.
	require.Contains(t, got, "POST /wrapped")
	require.Contains(t, got, "GET /direct")
	require.False(t, got["POST /wrapped"].MethodDefaulted)

	// Boulder WFE2 pattern: variadic methods, path constants, concatenation.
	require.Contains(t, got, "POST /acme/new-acct")
	require.Contains(t, got, "POST /acme/acct/")
	require.Contains(t, got, "GET /directory")
	require.Contains(t, got, "POST /directory")
	require.Contains(t, got, "GET /acme/new-nonce")
	require.Contains(t, got, "POST /acme/new-nonce")
	require.Contains(t, got, "POST /acme/mtc/{acctID}/{orderID}/{mtcLogID}/{mtcSerial}")
	require.Contains(t, got, "GET /get/cert/")
	require.Contains(t, got, "GET /build")
	require.Contains(t, got, "GET /healthz")
	require.True(t, hasParam(got["POST /acme/mtc/{acctID}/{orderID}/{mtcLogID}/{mtcSerial}"], extract.InPath, "acctID"))
	require.True(t, hasStatus(got["POST /acme/new-acct"], http.StatusCreated))
	require.True(t, hasStatus(got["GET /directory"], http.StatusOK))
	// Wrapper-internal HEAD for GET must not be emitted.
	require.NotContains(t, got, "HEAD /directory")
	require.NotContains(t, got, "OPTIONS /directory")

	// Boulder SFE pattern: fmt.Sprintf method prefix, HandlerFunc conversion,
	// constants from another package, factory handler.
	require.Contains(t, got, "GET /")
	require.Contains(t, got, "GET /static/")
	require.Contains(t, got, "GET /sfe/v1/unpause")
	require.Contains(t, got, "POST /sfe/v1/do-unpause")
	require.Contains(t, got, "GET /sfe/overrides/new-orders")
	require.False(t, got["GET /sfe/v1/unpause"].MethodDefaulted)
	require.False(t, got["POST /sfe/v1/do-unpause"].MethodDefaulted)

	// Package-level function, nested wrappers, multi-method, []string, http.Method*.
	require.Contains(t, got, "GET /pkg-level")
	require.Contains(t, got, "GET /nested")
	require.Contains(t, got, "GET /multi")
	require.Contains(t, got, "POST /multi")
	require.Contains(t, got, "PUT /slice")
	require.Contains(t, got, "PATCH /slice")
	require.Contains(t, got, "GET /http-const")
	require.Contains(t, got, "DELETE /http-const")
	require.Contains(t, got, "GET /default-wrap")
	require.Contains(t, got, "GET /unused-methods")
	require.NotContains(t, got, "POST /unused-methods")
	require.NotContains(t, got, "DELETE /unused-methods")
	require.True(t, got["GET /unused-methods"].MethodDefaulted)

	// Constant-path helper still found; unused path param is not a route.
	require.Contains(t, got, "GET /fixed-helper")
	require.NotContains(t, got, "GET /should-not-appear")
	// Never-called wrapper must not invent a route.
	require.NotContains(t, got, "GET /never")

	joined := strings.Join(spec.Warnings, "\n")
	require.NotContains(t, joined, "pattern")
	require.Contains(t, joined, "could not resolve route path")
	require.Contains(t, joined, "Getenv")
}

func TestExtract_GorillaPathWrappers(t *testing.T) {
	spec := mustExtract(t, "gorilla/pathwrapper", extract.Options{Engine: "gorilla"})
	got := indexRoutes(spec)

	require.Contains(t, got, "POST /wrapped")
	require.Contains(t, got, "GET /fixed-method")
	require.Contains(t, got, "GET /pkg")
	require.Contains(t, got, "GET /v1/users")
	require.Contains(t, got, "GET /direct")
	require.False(t, got["POST /wrapped"].MethodDefaulted)
	require.Empty(t, spec.Warnings)
}

func TestExtract_ChiPathWrappers(t *testing.T) {
	spec := mustExtract(t, "chi/pathwrapper", extract.Options{Engine: "chi"})
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /wrapped")
	require.Contains(t, got, "POST /create")
	require.Contains(t, got, "GET /pkg")
	require.Contains(t, got, "GET /direct")
	require.Empty(t, spec.Warnings)
}
