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

func TestExtract_ChiWrapMix(t *testing.T) {
	for _, engine := range []string{"auto", "chi"} {
		t.Run(engine, func(t *testing.T) {
			spec := mustExtract(t, "chi/wrapmix", extract.Options{Engine: engine})
			got := indexRoutes(spec)

			require.Contains(t, got, "GET /pair")
			require.Contains(t, got, "POST /pair")
			require.Contains(t, got, "GET /plain")
			require.Contains(t, got, "GET /svc/shifted")
			require.Contains(t, got, "GET /tail")
			require.Contains(t, got, "GET /swap")
			require.Contains(t, got, "GET /peer")
			require.Contains(t, got, "GET /via")
			require.Contains(t, got, "GET /kit")
			require.Contains(t, got, "GET /nested/kit")
			require.Contains(t, got, "GET /one/left")
			require.Contains(t, got, "GET /two/right")

			require.NotContains(t, got, "GET /shifted")
			require.NotContains(t, got, "GET /bucket/peer")
			require.NotContains(t, got, "GET /left")
			require.NotContains(t, got, "GET /right")
			require.NotContains(t, got, "GET /one/right")
			require.NotContains(t, got, "GET /two/left")
			require.NotContains(t, got, "GET /one/pair")
			require.NotContains(t, got, "GET /two/pair")

			require.True(t, hasStatus(got["GET /pair"], http.StatusNoContent))
			require.True(t, hasStatus(got["POST /pair"], http.StatusNoContent))
			require.True(t, hasStatus(got["GET /swap"], http.StatusCreated))
			require.False(t, hasStatus(got["GET /swap"], http.StatusNoContent))
			require.True(t, hasStatus(got["GET /kit"], http.StatusNoContent))
			require.True(t, hasStatus(got["GET /nested/kit"], http.StatusNoContent))

			joined := strings.Join(spec.Warnings, "\n")
			require.NotContains(t, joined, "could not resolve route path")
			assertRouteOrder(t, spec)
		})
	}
}

func TestExtract_ChiWrapSameInstanceDualMount(t *testing.T) {
	for _, engine := range []string{"auto", "chi"} {
		t.Run(engine, func(t *testing.T) {
			spec := mustExtract(t, "chi/wraptwice", extract.Options{Engine: engine})
			got := indexRoutes(spec)

			require.Contains(t, got, "GET /one/item")
			require.Contains(t, got, "GET /two/item")
			require.NotContains(t, got, "GET /item")
			require.True(t, hasStatus(got["GET /one/item"], http.StatusNoContent))
			require.True(t, hasStatus(got["GET /two/item"], http.StatusNoContent))

			joined := strings.Join(spec.Warnings, "\n")
			require.NotContains(t, joined, "could not resolve route path")
			assertRouteOrder(t, spec)
		})
	}
}

func TestExtract_ChiHandlerInitCacheResetOnFilterChange(t *testing.T) {
	dir := testdata(t, "chi/initcache")
	prog, err := extract.LoadWithOptions([]string{dir}, extract.Options{})
	require.NoError(t, err)

	first, err := prog.Extract(extract.Options{Engine: "chi", ExcludePaths: []string{"sub"}})
	require.NoError(t, err)
	firstGot := indexRoutes(first)
	require.NotContains(t, firstGot, "GET /api/item")

	second, err := prog.Extract(extract.Options{Engine: "chi"})
	require.NoError(t, err)
	secondGot := indexRoutes(second)
	require.Contains(t, secondGot, "GET /api/item")
	require.NotContains(t, secondGot, "GET /item")
	require.True(t, hasStatus(secondGot["GET /api/item"], http.StatusNoContent))
}

func TestExtract_ChiGenericHandlerInstantiations(t *testing.T) {
	spec := mustExtract(t, "chi/genhandle", extract.Options{Engine: "chi"})
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /label")
	require.Contains(t, got, "GET /count")

	label := responseByStatus(got["GET /label"], http.StatusOK)
	require.NotNil(t, label)
	require.NotNil(t, label.Body)
	require.NotNil(t, label.Body.Schema)
	require.Equal(t, "string", label.Body.Schema.Type)

	count := responseByStatus(got["GET /count"], http.StatusOK)
	require.NotNil(t, count)
	require.NotNil(t, count.Body)
	require.NotNil(t, count.Body.Schema)
	require.Equal(t, "integer", count.Body.Schema.Type)
}

func TestExtract_ChiMiddlewareInspectCacheClone(t *testing.T) {
	spec := mustExtract(t, "chi/mwcache", extract.Options{Engine: "chi"})
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /both")
	require.Contains(t, got, "GET /only-a")

	both := responseByStatus(got["GET /both"], http.StatusBadRequest)
	require.NotNil(t, both)
	require.NotNil(t, both.Body)
	require.True(t, hasBodyContentType(both.Body, "text/plain"))
	require.True(t, hasBodyContentType(both.Body, "application/json"))

	onlyA := responseByStatus(got["GET /only-a"], http.StatusBadRequest)
	require.NotNil(t, onlyA)
	require.NotNil(t, onlyA.Body)
	require.Equal(t, "text/plain", onlyA.Body.ContentType)
	require.False(t, hasBodyContentType(onlyA.Body, "application/json"))
}

func TestExtract_ChiWrapDualMountHelper(t *testing.T) {
	for _, engine := range []string{"auto", "chi"} {
		t.Run(engine, func(t *testing.T) {
			spec := mustExtract(t, "chi/wrapdual", extract.Options{Engine: engine})
			got := indexRoutes(spec)

			require.Contains(t, got, "GET /item")
			require.Contains(t, got, "GET /staff/item")
			require.True(t, hasStatus(got["GET /item"], http.StatusNoContent))
			require.True(t, hasStatus(got["GET /staff/item"], http.StatusNoContent))

			joined := strings.Join(spec.Warnings, "\n")
			require.NotContains(t, joined, "could not resolve route path")
			assertRouteOrder(t, spec)
		})
	}
}
