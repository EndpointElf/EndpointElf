package extract_test

import (
	"net/http"
	"testing"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/stretchr/testify/require"
)

func TestExtract_GoKitEndpointResponseTypes(t *testing.T) {
	spec := mustExtract(t, "gokit/basic", extract.Options{Engine: "auto"})
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /item")
	require.Contains(t, got, "GET /ptr")
	require.Contains(t, got, "GET /anon")
	require.Contains(t, got, "GET /factory")
	require.Contains(t, got, "GET /errpath")
	require.Contains(t, got, "GET /nil")
	require.Contains(t, got, "GET /text")
	require.Contains(t, got, "GET /mapped")
	require.Contains(t, got, "GET /returned")
	require.Contains(t, got, "GET /wrapped")
	require.Contains(t, got, "GET /dual")
	require.Contains(t, got, "GET /bang")
	require.Contains(t, got, "GET /plain")
	require.Contains(t, got, "GET /gorilla-item")
	require.Contains(t, got, "GET /gorilla-wrap")

	item := responseByStatus(got["GET /item"], http.StatusOK)
	require.NotNil(t, item)
	require.NotNil(t, item.Body)
	require.Equal(t, "application/json", item.Body.ContentType)
	itemSch := resolveSchema(spec, item.Body.Schema)
	require.NotNil(t, itemSch)
	require.Equal(t, "object", itemSch.Type)
	require.True(t, hasProp(itemSch, "item"))
	require.True(t, hasProp(itemSch, "error"))
	require.Contains(t, spec.Schemas, "Item")

	ptr := responseByStatus(got["GET /ptr"], http.StatusOK)
	require.NotNil(t, ptr)
	require.NotNil(t, ptr.Body)
	ptrSch := resolveSchema(spec, ptr.Body.Schema)
	require.NotNil(t, ptrSch)
	require.True(t, hasProp(ptrSch, "id"))
	require.NotNil(t, ptr.Body.Schema)
	require.False(t, ptr.Body.Schema.Nullable)

	anon := responseByStatus(got["GET /anon"], http.StatusOK)
	require.NotNil(t, anon)
	require.NotNil(t, anon.Body)
	anonSch := resolveSchema(spec, anon.Body.Schema)
	require.NotNil(t, anonSch)
	require.Equal(t, "object", anonSch.Type)
	require.True(t, hasProp(anonSch, "ok"))

	factory := responseByStatus(got["GET /factory"], http.StatusOK)
	require.NotNil(t, factory)
	require.NotNil(t, factory.Body)
	factorySch := resolveSchema(spec, factory.Body.Schema)
	require.NotNil(t, factorySch)
	require.True(t, hasProp(factorySch, "item"))
	require.True(t, hasProp(factorySch, "error"))

	errpath := responseByStatus(got["GET /errpath"], http.StatusOK)
	require.NotNil(t, errpath)
	require.NotNil(t, errpath.Body)
	errSch := resolveSchema(spec, errpath.Body.Schema)
	require.NotNil(t, errSch)
	require.True(t, hasProp(errSch, "item"))
	require.True(t, hasProp(errSch, "error"))

	nilOK := responseByStatus(got["GET /nil"], http.StatusOK)
	require.NotNil(t, nilOK)
	if nilOK.Body != nil && nilOK.Body.Schema != nil {
		require.True(t, nilOK.Body.Schema.Ref == "" && (nilOK.Body.Schema.Type == "object" || nilOK.Body.Schema.Type == ""))
		require.Empty(t, nilOK.Body.Schema.Properties)
	}

	text := responseByStatus(got["GET /text"], http.StatusOK)
	require.NotNil(t, text)
	require.NotNil(t, text.Body)
	require.Equal(t, "text/plain", text.Body.ContentType)
	require.NotNil(t, text.Body.Schema)
	require.Equal(t, "string", text.Body.Schema.Type)
	require.True(t, hasRespHeader(text, "Content-Type"))

	mapped := responseByStatus(got["GET /mapped"], http.StatusOK)
	require.NotNil(t, mapped)
	require.NotNil(t, mapped.Body)
	mappedSch := resolveSchema(spec, mapped.Body.Schema)
	require.NotNil(t, mappedSch)
	require.True(t, hasProp(mappedSch, "item"))
	require.True(t, hasProp(mappedSch, "error"))

	plain := responseByStatus(got["GET /plain"], http.StatusOK)
	require.NotNil(t, plain)
	require.NotNil(t, plain.Body)
	require.NotNil(t, plain.Body.Schema)
	require.Equal(t, "object", plain.Body.Schema.Type)
	require.Empty(t, plain.Body.Schema.Ref)
	require.NotNil(t, plain.Body.Schema.Additional)

	returned := responseByStatus(got["GET /returned"], http.StatusOK)
	require.NotNil(t, returned)
	require.NotNil(t, returned.Body)
	returnedSch := resolveSchema(spec, returned.Body.Schema)
	require.NotNil(t, returnedSch)
	require.True(t, hasProp(returnedSch, "item"))
	require.True(t, hasProp(returnedSch, "error"))

	assertNoLeakedGoKitSchema(t, spec, got["GET /wrapped"])
	assertNoLeakedGoKitSchema(t, spec, got["GET /gorilla-wrap"])

	gorillaItem := responseByStatus(got["GET /gorilla-item"], http.StatusOK)
	require.NotNil(t, gorillaItem)
	require.NotNil(t, gorillaItem.Body)
	require.Equal(t, extract.FrameworkGorilla, got["GET /gorilla-item"].Framework)
	gorillaSch := resolveSchema(spec, gorillaItem.Body.Schema)
	require.NotNil(t, gorillaSch)
	require.True(t, hasProp(gorillaSch, "item"))
	require.True(t, hasProp(gorillaSch, "error"))

	dual := responseByStatus(got["GET /dual"], http.StatusOK)
	require.NotNil(t, dual)
	require.NotNil(t, dual.Body)
	require.NotNil(t, dual.Body.Schema)
	require.Len(t, dual.Body.Schema.OneOf, 2)
	dualNames := oneOfRefNames(dual.Body.Schema)
	require.Contains(t, dualNames, "alphaResponse")
	require.Contains(t, dualNames, "betaResponse")
	require.Contains(t, spec.Schemas, "alphaResponse")
	require.Contains(t, spec.Schemas, "betaResponse")

	bang := responseByStatus(got["GET /bang"], http.StatusOK)
	require.NotNil(t, bang)
	require.NotNil(t, bang.Body)
	bangSch := resolveSchema(spec, bang.Body.Schema)
	require.NotNil(t, bangSch)
	require.True(t, hasProp(bangSch, "ok"))
}

func assertNoLeakedGoKitSchema(t *testing.T, spec *extract.Spec, route extract.Route) {
	t.Helper()
	ok := responseByStatus(route, http.StatusOK)
	require.NotNil(t, ok)
	require.NotNil(t, ok.Body)
	sch := resolveSchema(spec, ok.Body.Schema)
	require.NotNil(t, sch)
	require.True(t, hasProp(sch, "ok"))
	require.False(t, hasProp(sch, "secret"))
	if ok.Body.Schema != nil {
		require.NotEqual(t, "leakedResponse", ok.Body.Schema.Ref)
	}
}

func oneOfRefNames(s *extract.Schema) []string {
	if s == nil {
		return nil
	}
	var names []string
	for _, o := range s.OneOf {
		if o != nil && o.Ref != "" {
			names = append(names, o.Ref)
		}
	}
	return names
}

func resolveSchema(spec *extract.Spec, s *extract.Schema) *extract.Schema {
	if s == nil {
		return nil
	}
	if s.Ref != "" {
		return spec.Schemas[s.Ref]
	}
	return s
}
