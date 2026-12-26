package extract_test

import (
	"net/http"
	"path/filepath"
	"testing"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/stretchr/testify/require"
)

func TestExtract_MultiMainHTTPServerKeptWhenCoveredByWorker(t *testing.T) {
	spec := mustExtract(t, "multimain/serverworker", extract.Options{})
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /api/vin/{vin}")
	require.Contains(t, got, "GET /api/ping")
	require.NotContains(t, got, "GET /")
	require.NotContains(t, got, "HEAD /")
	require.NotContains(t, spec.Schemas, "slackPayload")

	vin := got["GET /api/vin/{vin}"]
	require.Equal(t, extract.FrameworkGorilla, vin.Framework)
	require.True(t, hasParam(vin, extract.InPath, "vin"))
	require.True(t, hasStatus(vin, http.StatusOK))

	ping := got["GET /api/ping"]
	require.True(t, hasStatus(ping, http.StatusNoContent))
}

func TestExtract_MultiMainWatchmanLikeSecondaryHTTPSkipped(t *testing.T) {
	spec := mustExtract(t, "multimain/watchman", extract.Options{})
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /search")
	require.NotContains(t, got, "GET /parse")
	require.True(t, hasStatus(got["GET /search"], http.StatusOK))
}

func TestExtract_MultiMainWatchmanLikeExplicitPostalServer(t *testing.T) {
	spec := mustExtract(t, "multimain/watchman/cmd/postal-server", extract.Options{})
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /parse")
	require.NotContains(t, got, "GET /search")
}

func TestExtract_PathCheckMiddlewareNotRoot(t *testing.T) {
	spec := mustExtract(t, "stdlib/pathcheckmw", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /ping")
	require.NotContains(t, got, "GET /")
	require.NotContains(t, got, "HEAD /")
	require.NotContains(t, got, "OPTIONS /api/sources")
	require.NotContains(t, spec.Schemas, "slackPayload")

	ping := got["GET /ping"]
	require.True(t, hasStatus(ping, http.StatusOK))
	require.True(t, hasStatus(ping, http.StatusBadRequest))
	ok := responseByStatus(ping, http.StatusOK)
	require.NotNil(t, ok)
	require.NotNil(t, ok.Body)
	require.Equal(t, "application/json", ok.Body.ContentType)
	require.Equal(t, "pong", ok.Body.Schema.Ref)
	require.Contains(t, spec.Schemas, "pong")
}

func TestExtract_PathCheckMiddlewareWebuiAloneHasNoRoot(t *testing.T) {
	dir := testdata(t, "stdlib/pathcheckmw/webui")
	spec, err := extract.Extract([]string{dir}, extract.Options{Engine: "stdlib"})
	require.NoError(t, err)
	got := indexRoutes(spec)
	require.NotContains(t, got, "GET /")
	require.NotContains(t, got, "HEAD /")
	require.NotContains(t, got, "GET /guides/")
}

func TestExtract_MultiMainExplicitServerSubpackage(t *testing.T) {
	spec := mustExtract(t, "multimain/serverworker/cmd/server", extract.Options{})
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /api/vin/{vin}")
	require.Contains(t, got, "GET /api/ping")
}

func TestExtract_MultiMainIncludePathsKeepsWorker(t *testing.T) {
	root := testdata(t, "multimain/serverworker")
	spec, err := extract.Extract([]string{root}, extract.Options{IncludePaths: []string{"cmd/worker"}})
	require.NoError(t, err)
	_ = spec
	// Worker is not HTTP-serving; IncludePaths must not drop cmd/server either.
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /api/vin/{vin}")
}

func TestExtract_BufferEncodeNotResponseBody(t *testing.T) {
	spec := mustExtract(t, "stdlib/pathcheckmw", extract.Options{Engine: "stdlib"})
	for _, r := range spec.Routes {
		for _, resp := range r.Responses {
			if resp.Body == nil || resp.Body.Schema == nil {
				continue
			}
			require.NotEqual(t, "slackPayload", resp.Body.Schema.Ref, r.Method+" "+r.Path)
			require.NotEqual(t, "slackPayload", resp.Body.Schema.Name, r.Method+" "+r.Path)
		}
	}
	require.NotContains(t, spec.Schemas, "slackPayload")
}

func TestExtract_MultiMainServerworkerAbs(t *testing.T) {
	dir, err := filepath.Abs(testdata(t, "multimain/serverworker"))
	require.NoError(t, err)
	spec, err := extract.Extract([]string{dir}, extract.Options{})
	require.NoError(t, err)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /api/vin/{vin}")
	require.NotContains(t, got, "GET /")
}
