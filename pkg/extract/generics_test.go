package extract_test

import (
	"net/http"
	"testing"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/stretchr/testify/require"
)

func TestExtract_GenericResponseHelpers_Issue35(t *testing.T) {
	spec := mustExtract(t, "stdlib/generics", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)

	r := got["GET /status"]
	ok := responseByStatus(r, http.StatusOK)
	require.NotNil(t, ok)
	require.NotNil(t, ok.Body)
	require.NotNil(t, ok.Body.Schema)
	require.Equal(t, "Status", ok.Body.Schema.Ref)
	require.NotEqual(t, "errorResponse", ok.Body.Schema.Ref)

	bad := responseByStatus(r, http.StatusBadRequest)
	require.NotNil(t, bad)
	require.NotNil(t, bad.Body)
	require.NotNil(t, bad.Body.Schema)
	require.Equal(t, "errorResponse", bad.Body.Schema.Ref)

	require.Contains(t, spec.Schemas, "Status")
	require.Contains(t, spec.Schemas, "errorResponse")
	require.True(t, hasProp(spec.Schemas["Status"], "state"))
	require.True(t, hasProp(spec.Schemas["errorResponse"], "error"))
}

func TestExtract_GenericResponseHelpers_NestedInstantiations(t *testing.T) {
	spec := mustExtract(t, "stdlib/generics", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)

	items := responseByStatus(got["GET /items"], http.StatusOK)
	require.NotNil(t, items)
	require.NotNil(t, items.Body)
	require.NotNil(t, items.Body.Schema)
	require.Equal(t, "array", items.Body.Schema.Type)
	require.NotNil(t, items.Body.Schema.Items)
	require.Equal(t, "Item", items.Body.Schema.Items.Ref)

	ptr := responseByStatus(got["GET /item-ptr"], http.StatusOK)
	require.NotNil(t, ptr)
	require.NotNil(t, ptr.Body)
	require.NotNil(t, ptr.Body.Schema)
	require.True(t, ptr.Body.Schema.Nullable)
	require.Equal(t, "Item", ptr.Body.Schema.Ref)

	m := responseByStatus(got["GET /item-map"], http.StatusOK)
	require.NotNil(t, m)
	require.NotNil(t, m.Body)
	require.NotNil(t, m.Body.Schema)
	require.Equal(t, "object", m.Body.Schema.Type)
	require.NotNil(t, m.Body.Schema.Additional)
	require.Equal(t, "Item", m.Body.Schema.Additional.Ref)

	env := responseByStatus(got["GET /envelope"], http.StatusOK)
	require.NotNil(t, env)
	require.NotNil(t, env.Body)
	require.NotNil(t, env.Body.Schema)
	require.Equal(t, "Envelope_Item", env.Body.Schema.Ref)
	envSch := spec.Schemas[env.Body.Schema.Ref]
	require.NotNil(t, envSch)
	require.True(t, hasProp(envSch, "data"))
	var data *extract.Schema
	for _, p := range envSch.Properties {
		if p.Name == "data" {
			data = p.Schema
		}
	}
	require.NotNil(t, data)
	require.Equal(t, "Item", data.Ref)
}

func TestExtract_GenericResponseHelpers_MultipleInstantiations(t *testing.T) {
	spec := mustExtract(t, "stdlib/generics", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)

	a := responseByStatus(got["GET /type-a"], http.StatusOK)
	require.NotNil(t, a)
	require.NotNil(t, a.Body)
	require.Equal(t, "TypeA", a.Body.Schema.Ref)

	b := responseByStatus(got["GET /type-b"], http.StatusOK)
	require.NotNil(t, b)
	require.NotNil(t, b.Body)
	require.Equal(t, "TypeB", b.Body.Schema.Ref)

	multi := got["GET /multi"]
	ok := responseByStatus(multi, http.StatusOK)
	require.NotNil(t, ok)
	require.NotNil(t, ok.Body)
	require.NotNil(t, ok.Body.Schema)
	require.Contains(t, []string{"TypeA", "TypeB"}, ok.Body.Schema.Ref)
	require.NotEqual(t, "errorResponse", ok.Body.Schema.Ref)
	require.Contains(t, spec.Schemas, "TypeA")
	require.Contains(t, spec.Schemas, "TypeB")
	bad := responseByStatus(multi, http.StatusBadRequest)
	require.NotNil(t, bad)
	require.NotNil(t, bad.Body)
	require.NotNil(t, bad.Body.Schema)
	require.Equal(t, "errorResponse", bad.Body.Schema.Ref)
}

func TestExtract_GenericResponseHelpers_ChainedAndCycle(t *testing.T) {
	spec := mustExtract(t, "stdlib/generics", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)

	wrap := responseByStatus(got["GET /wrap"], http.StatusOK)
	require.NotNil(t, wrap)
	require.NotNil(t, wrap.Body)
	require.Equal(t, "Status", wrap.Body.Schema.Ref)
	bad := responseByStatus(got["GET /wrap"], http.StatusBadRequest)
	require.NotNil(t, bad)
	require.NotNil(t, bad.Body)
	require.Equal(t, "errorResponse", bad.Body.Schema.Ref)

	// rec[T] writes via jsonResponse then calls rec[T]; visited key must
	// terminate without hanging and still emit the concrete body.
	require.Contains(t, got, "GET /rec")
	recOK := responseByStatus(got["GET /rec"], http.StatusOK)
	require.NotNil(t, recOK)
	require.NotNil(t, recOK.Body)
	require.NotNil(t, recOK.Body.Schema)
	require.Equal(t, "Status", recOK.Body.Schema.Ref)
}

func TestExtract_GenericResponseHelpers_ExplicitAndCrossPackage(t *testing.T) {
	spec := mustExtract(t, "stdlib/generics", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)

	ex := responseByStatus(got["GET /explicit"], http.StatusOK)
	require.NotNil(t, ex)
	require.NotNil(t, ex.Body)
	require.Equal(t, "Status", ex.Body.Schema.Ref)

	cross := responseByStatus(got["GET /cross"], http.StatusOK)
	require.NotNil(t, cross)
	require.NotNil(t, cross.Body)
	require.Equal(t, "Status", cross.Body.Schema.Ref)
	crossBad := responseByStatus(got["GET /cross"], http.StatusBadRequest)
	require.NotNil(t, crossBad)
	require.NotNil(t, crossBad.Body)
	require.NotNil(t, crossBad.Body.Schema)
	// api.errorResponse collides with main.errorResponse (registered first
	// by GET /status) so the component is package-prefixed PascalCase.
	require.Equal(t, "ApiErrorResponse", crossBad.Body.Schema.Ref)

	method := responseByStatus(got["GET /method"], http.StatusOK)
	require.NotNil(t, method)
	require.NotNil(t, method.Body)
	require.NotNil(t, method.Body.Schema)
	require.Equal(t, "Status", method.Body.Schema.Ref)
	require.True(t, hasProp(spec.Schemas["Status"], "state"))
	methodBad := responseByStatus(got["GET /method"], http.StatusBadRequest)
	require.NotNil(t, methodBad)
	require.NotNil(t, methodBad.Body)
	require.NotNil(t, methodBad.Body.Schema)
	require.Equal(t, "errorResponse", methodBad.Body.Schema.Ref)

	enc := responseByStatus(got["GET /encode"], http.StatusOK)
	require.NotNil(t, enc)
	require.NotNil(t, enc.Body)
	require.Equal(t, "Item", enc.Body.Schema.Ref)
}

func TestExtract_GenericResponseHelpers_MethodReceivers(t *testing.T) {
	spec := mustExtract(t, "stdlib/generics", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)

	ptr := responseByStatus(got["GET /method-ptr"], http.StatusOK)
	require.NotNil(t, ptr)
	require.NotNil(t, ptr.Body)
	require.NotNil(t, ptr.Body.Schema)
	require.Equal(t, "Item", ptr.Body.Schema.Ref)
	require.True(t, hasProp(spec.Schemas["Item"], "name"))
	ptrBad := responseByStatus(got["GET /method-ptr"], http.StatusBadRequest)
	require.NotNil(t, ptrBad)
	require.NotNil(t, ptrBad.Body)
	require.NotNil(t, ptrBad.Body.Schema)
	require.Equal(t, "errorResponse", ptrBad.Body.Schema.Ref)

	// pairHelper[Status, Item].JSON writes U; a T-only bind would emit Status.
	mapped := responseByStatus(got["GET /method-map"], http.StatusOK)
	require.NotNil(t, mapped)
	require.NotNil(t, mapped.Body)
	require.NotNil(t, mapped.Body.Schema)
	require.Equal(t, "Item", mapped.Body.Schema.Ref)

	nested := responseByStatus(got["GET /method-nested"], http.StatusOK)
	require.NotNil(t, nested)
	require.NotNil(t, nested.Body)
	require.NotNil(t, nested.Body.Schema)
	require.Equal(t, "Status", nested.Body.Schema.Ref)

	embed := responseByStatus(got["GET /method-embed"], http.StatusOK)
	require.NotNil(t, embed)
	require.NotNil(t, embed.Body)
	require.NotNil(t, embed.Body.Schema)
	require.Equal(t, "Status", embed.Body.Schema.Ref)
}

func TestExtract_GenericResponseHelpers_ActiveStatusPropagation(t *testing.T) {
	spec := mustExtract(t, "stdlib/generics", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)

	r := got["GET /inherit"]
	ok := responseByStatus(r, http.StatusOK)
	require.NotNil(t, ok)
	require.NotNil(t, ok.Body)
	require.NotNil(t, ok.Body.Schema)
	require.Equal(t, "string", ok.Body.Schema.Type)
	require.NotEqual(t, "errorResponse", ok.Body.Schema.Ref)

	bad := responseByStatus(r, http.StatusBadRequest)
	require.NotNil(t, bad)
	require.NotNil(t, bad.Body)
	require.NotNil(t, bad.Body.Schema)
	require.Equal(t, "errorResponse", bad.Body.Schema.Ref)

	if ok.Body.Schema != nil {
		require.NotEqual(t, "errorResponse", ok.Body.Schema.Ref)
	}

	// writeFail attempts 500 after 400 was committed; net/http ignores the
	// superfluous WriteHeader, so the error body belongs to 400, not 500.
	// The ignored 500 occurrence itself is still listed, matching the existing
	// behavior of keeping later WriteHeader occurrences (e.g. condition side effects).
	require.Equal(t, "errorResponse", bad.Body.Schema.Ref)
	if fail := responseByStatus(r, http.StatusInternalServerError); fail != nil {
		require.Nil(t, fail.Body, "the ignored 500 must not carry the error body")
	}
}

func TestExtract_GenericResponseHelpers_JoinDoesNotStealSuccess(t *testing.T) {
	spec := mustExtract(t, "stdlib/generics", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)

	h := got["GET /healthz"]
	ok := responseByStatus(h, http.StatusOK)
	require.NotNil(t, ok)
	require.NotNil(t, ok.Body)
	require.NotNil(t, ok.Body.Schema)
	require.Equal(t, "Status", ok.Body.Schema.Ref)
	require.True(t, hasStatus(h, http.StatusServiceUnavailable))

	lists := got["GET /lists"]
	listsOK := responseByStatus(lists, http.StatusOK)
	require.NotNil(t, listsOK)
	require.NotNil(t, listsOK.Body)
	require.NotNil(t, listsOK.Body.Schema)
	require.Equal(t, "TypeA", listsOK.Body.Schema.Ref)
	require.NotEqual(t, "errorResponse", listsOK.Body.Schema.Ref)
}

func TestExtract_GenericResponseHelpers_UnknownStatusKeepsBody(t *testing.T) {
	spec := mustExtract(t, "stdlib/generics", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)

	// refresh passes constant statuses into writeStatusResponse(w, code, status).
	// Before helper status arguments were bound (#36), code was unresolved and
	// the encoded Status body landed on an implicit 200. Now each body attaches
	// to the bound status (202 / 409) and no spurious 200 is emitted; the body
	// must still be kept on those responses.
	r := got["GET /refresh"]
	require.False(t, hasStatus(r, http.StatusOK), "helper status args are bound; 200 must not be emitted")
	for _, code := range []int{http.StatusAccepted, http.StatusConflict} {
		resp := responseByStatus(r, code)
		require.NotNil(t, resp, "status %d", code)
		require.NotNil(t, resp.Body, "status %d", code)
		require.NotNil(t, resp.Body.Schema, "status %d", code)
		require.Equal(t, "Status", resp.Body.Schema.Ref, "status %d", code)
	}
}

func TestExtract_GenericResponseHelpers_ReturnInsideSwitch(t *testing.T) {
	spec := mustExtract(t, "stdlib/generics", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)

	r := got["GET /after-switch"]
	ok := responseByStatus(r, http.StatusOK)
	require.NotNil(t, ok)
	require.NotNil(t, ok.Body)
	require.NotNil(t, ok.Body.Schema)
	require.Equal(t, "Status", ok.Body.Schema.Ref)
	bad := responseByStatus(r, http.StatusBadRequest)
	require.NotNil(t, bad)
	require.NotNil(t, bad.Body)
	require.NotNil(t, bad.Body.Schema)
	require.Equal(t, "errorResponse", bad.Body.Schema.Ref)
}

func TestExtract_GenericResponseHelpers_MergeChildStatus(t *testing.T) {
	spec := mustExtract(t, "stdlib/generics", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)

	r := got["GET /after-helper"]
	ok := responseByStatus(r, http.StatusOK)
	require.NotNil(t, ok)
	require.NotNil(t, ok.Body)
	require.NotNil(t, ok.Body.Schema)
	require.Equal(t, "string", ok.Body.Schema.Type)

	missing := responseByStatus(r, http.StatusNotFound)
	require.NotNil(t, missing)
	require.NotNil(t, missing.Body)
	require.NotNil(t, missing.Body.Schema)
	require.Equal(t, "Status", missing.Body.Schema.Ref)
	if ok.Body.Schema != nil {
		require.NotEqual(t, "Status", ok.Body.Schema.Ref)
	}
}

func TestExtract_GenericResponseHelpers_InterfaceTypeArgKeepsName(t *testing.T) {
	spec := mustExtract(t, "stdlib/generics", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)

	iface := responseByStatus(got["GET /entity-iface"], http.StatusOK)
	require.NotNil(t, iface)
	require.NotNil(t, iface.Body)
	require.NotNil(t, iface.Body.Schema)
	require.Equal(t, "Entity", iface.Body.Schema.Ref)
	require.NotContains(t, spec.Schemas, "Entity_SourceData")
	require.Contains(t, spec.Schemas, "Entity")

	item := responseByStatus(got["GET /entity-item"], http.StatusOK)
	require.NotNil(t, item)
	require.NotNil(t, item.Body)
	require.NotNil(t, item.Body.Schema)
	require.Equal(t, "Entity_Item", item.Body.Schema.Ref)
	require.Contains(t, spec.Schemas, "Entity_Item")
}
