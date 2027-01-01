package extract_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/stretchr/testify/require"
)

func TestExtract_ChiFieldWrap(t *testing.T) {
	for _, engine := range []string{"auto", "chi"} {
		t.Run(engine, func(t *testing.T) {
			spec := mustExtract(t, "chi/fieldwrap", extract.Options{Engine: engine})
			got := indexRoutes(spec)

			require.Contains(t, got, "GET /direct")
			require.Contains(t, got, "GET /ready")
			require.Contains(t, got, "GET /status")
			require.Contains(t, got, "GET /v1/notes/")
			require.Contains(t, got, "POST /v1/notes/")
			require.Contains(t, got, "GET /inline/ping")
			require.Contains(t, got, "GET /pipe")

			require.NotContains(t, got, "GET /not-a-route")
			require.NotContains(t, got, "POST /also-nope")
			require.NotContains(t, got, "GET /nope/also-nope")
			require.NotContains(t, got, "POST /nope/also-nope")
			require.NotContains(t, got, "GET /ping")
			require.NotContains(t, got, "GET /notes/")
			require.NotContains(t, got, "POST /notes/")

			require.False(t, got["GET /ready"].MethodDefaulted)
			require.False(t, got["POST /v1/notes/"].MethodDefaulted)
			require.True(t, hasStatus(got["GET /ready"], http.StatusNoContent))
			require.True(t, hasStatus(got["GET /status"], http.StatusNoContent))
			require.True(t, hasStatus(got["POST /v1/notes/"], http.StatusCreated))
			require.True(t, hasStatus(got["GET /v1/notes/"], http.StatusOK))
			require.Contains(t, spec.Schemas, "Item")
			ok := responseByStatus(got["GET /v1/notes/"], http.StatusOK)
			require.NotNil(t, ok)
			require.NotNil(t, ok.Body)
			require.NotNil(t, ok.Body.Schema)
			hasItem := schemaIncludesRef(ok.Body.Schema, "Item") || schemaRef(ok.Body) == "Item"
			if items := ok.Body.Schema.Items; items != nil && items.Ref == "Item" {
				hasItem = true
			}
			require.True(t, hasItem, "GET /v1/notes/ 200 body must document Item")

			joined := strings.Join(spec.Warnings, "\n")
			require.NotContains(t, joined, "could not resolve route path")
			assertRouteOrder(t, spec)
		})
	}
}

func TestExtract_ChiWrapChain(t *testing.T) {
	for _, engine := range []string{"auto", "chi"} {
		t.Run(engine, func(t *testing.T) {
			spec := mustExtract(t, "chi/wrapchain", extract.Options{Engine: engine})
			got := indexRoutes(spec)

			require.Contains(t, got, "GET /ready")
			require.Contains(t, got, "GET /blob")
			require.Contains(t, got, "HEAD /blob")
			require.Contains(t, got, "GET /status")
			require.Contains(t, got, "GET /v1/ping")
			require.Contains(t, got, "GET /leaf/ok")
			require.Contains(t, got, "GET /g/catalog/records")
			require.Contains(t, got, "POST /g/catalog/records")

			require.NotContains(t, got, "GET /ok")
			require.NotContains(t, got, "GET /records")
			require.NotContains(t, got, "POST /records")
			require.NotContains(t, got, "GET /catalog/records")
			require.NotContains(t, got, "GET /not-a-route")
			require.NotContains(t, got, "POST /also-nope")
			require.NotContains(t, got, "GET /skip")
			require.NotContains(t, got, "POST /nope/also-nope")

			require.False(t, got["GET /ready"].MethodDefaulted)
			require.False(t, got["HEAD /blob"].MethodDefaulted)
			require.True(t, hasStatus(got["GET /ready"], http.StatusNoContent))
			require.True(t, hasStatus(got["GET /status"], http.StatusNoContent))
			require.True(t, hasStatus(got["POST /g/catalog/records"], http.StatusCreated))
			require.Contains(t, spec.Schemas, "Record")
			ok := responseByStatus(got["GET /g/catalog/records"], http.StatusOK)
			require.NotNil(t, ok)
			require.NotNil(t, ok.Body)
			require.NotNil(t, ok.Body.Schema)
			hasRecord := schemaIncludesRef(ok.Body.Schema, "Record") || schemaRef(ok.Body) == "Record"
			if items := ok.Body.Schema.Items; items != nil && items.Ref == "Record" {
				hasRecord = true
			}
			require.True(t, hasRecord, "GET /g/catalog/records 200 body must document Record")

			joined := strings.Join(spec.Warnings, "\n")
			require.NotContains(t, joined, "could not resolve route path")
			assertRouteOrder(t, spec)
		})
	}
}
