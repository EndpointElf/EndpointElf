package extract_test

import (
	"net/http"
	"sort"
	"strings"
	"testing"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/stretchr/testify/require"
)

func genericsReviewSpec(t *testing.T) (*extract.Spec, map[string]extract.Route) {
	t.Helper()
	spec := mustExtract(t, "stdlib/generics", extract.Options{Engine: "stdlib"})
	return spec, indexRoutes(spec)
}

func okSchema(t *testing.T, r extract.Route, code int) *extract.Schema {
	t.Helper()
	resp := responseByStatus(r, code)
	require.NotNil(t, resp, "status %d", code)
	require.NotNil(t, resp.Body, "status %d body", code)
	require.NotNil(t, resp.Body.Schema, "status %d schema", code)
	return resp.Body.Schema
}

func TestExtract_GenericReview_PromotedReceiver(t *testing.T) {
	_, got := genericsReviewSpec(t)
	require.Equal(t, "Item", okSchema(t, got["GET /promoted"], http.StatusOK).Ref)
}

func TestExtract_GenericReview_AnonymousStruct(t *testing.T) {
	_, got := genericsReviewSpec(t)
	s := okSchema(t, got["GET /anon"], http.StatusOK)
	require.True(t, hasProp(s, "data"))
	for _, p := range s.Properties {
		if p.Name == "data" {
			require.NotNil(t, p.Schema)
			require.Equal(t, "Item", p.Schema.Ref)
		}
	}
}

func TestExtract_GenericReview_ComponentCollision(t *testing.T) {
	spec, got := genericsReviewSpec(t)
	require.Equal(t, "Wrapper_Item", okSchema(t, got["GET /wrap-pkgs"], http.StatusOK).Ref)
	var names []string
	for k := range spec.Schemas {
		if strings.Contains(k, "Wrapper_Item") {
			names = append(names, k)
		}
	}
	sort.Strings(names)
	require.GreaterOrEqual(t, len(names), 4, "each Wrapper[pkg.Item] instantiation needs its own component: %v", names)
	refs := map[string]bool{}
	for _, n := range names {
		for _, pr := range spec.Schemas[n].Properties {
			if pr.Schema != nil {
				refs[pr.Schema.Ref] = true
			}
		}
	}
	for _, want := range []string{"PaItem", "PbItem", "PcItem", "PdItem"} {
		require.True(t, refs[want], "missing Wrapper component for %s: %v", want, refs)
	}
}

func TestExtract_GenericReview_ContainerShapeIdentity(t *testing.T) {
	_, got := genericsReviewSpec(t)
	require.Equal(t, "Envelope", okSchema(t, got["GET /envelope-any"], http.StatusOK).Ref)
	require.Equal(t, "Envelope_AnyList", okSchema(t, got["GET /envelope-slice-any"], http.StatusOK).Ref)
}

func TestExtract_GenericReview_InformationalStatus(t *testing.T) {
	_, got := genericsReviewSpec(t)
	require.Equal(t, "Status", okSchema(t, got["GET /early-hints"], http.StatusOK).Ref)
}

func TestExtract_GenericReview_LoopBreakReachability(t *testing.T) {
	_, got := genericsReviewSpec(t)
	require.True(t, hasStatus(got["GET /loop-break"], http.StatusNoContent))
}

func TestExtract_GenericReview_DifferingBranchStatuses(t *testing.T) {
	_, got := genericsReviewSpec(t)
	r := got["GET /branch-differ"]
	require.False(t, hasStatus(r, http.StatusOK), "must not invent 200")
	require.Equal(t, "Status", okSchema(t, r, http.StatusBadRequest).Ref)
	require.Equal(t, "Status", okSchema(t, r, http.StatusConflict).Ref)
}

func TestExtract_GenericReview_SelectJoin(t *testing.T) {
	_, got := genericsReviewSpec(t)
	require.Equal(t, "Status", okSchema(t, got["GET /select-join"], http.StatusConflict).Ref)
	// A prior Write commits 200, so the later WriteHeader(409) calls are
	// ignored by net/http and the encoded body stays under 200.
	after := got["GET /select-join-200"]
	ok := responseByStatus(after, http.StatusOK)
	require.NotNil(t, ok)
	js := bodyForContentType(ok.Body, "application/json")
	require.NotNil(t, js, "JSON encode after Write stays under 200")
	require.Equal(t, "Status", schemaRef(js))
}

func TestExtract_GenericReview_RangeZeroIteration(t *testing.T) {
	_, got := genericsReviewSpec(t)
	r := got["GET /range-zero"]
	require.Equal(t, "Status", okSchema(t, r, http.StatusCreated).Ref)
}

func TestExtract_GenericReview_StoredCallbackStatus(t *testing.T) {
	_, got := genericsReviewSpec(t)
	require.Equal(t, "Status", okSchema(t, got["GET /callback-status"], http.StatusOK).Ref)
}

func TestExtract_GenericReview_InvokedClosureSubst(t *testing.T) {
	_, got := genericsReviewSpec(t)
	require.Equal(t, "Item", okSchema(t, got["GET /closure"], http.StatusOK).Ref)
}

func TestExtract_GenericReview_FirstCommittedStatus(t *testing.T) {
	_, got := genericsReviewSpec(t)
	require.Equal(t, "Status", okSchema(t, got["GET /double-write"], http.StatusCreated).Ref)
}

func TestExtract_GenericReview_HelperStatusChoicesCache(t *testing.T) {
	_, got := genericsReviewSpec(t)
	r := got["GET /reuse-helper"]
	require.Equal(t, "Status", okSchema(t, r, http.StatusCreated).Ref)
	require.Equal(t, "Status", okSchema(t, r, http.StatusAccepted).Ref)
	require.Equal(t, "Status", okSchema(t, r, http.StatusBadRequest).Ref)
	require.Equal(t, "Status", okSchema(t, r, http.StatusConflict).Ref)
}

func TestExtract_GenericReview_UnresolvedWriteHeaderKeepsCommitted(t *testing.T) {
	_, got := genericsReviewSpec(t)
	r := got["GET /unresolved-after-commit"]
	require.Equal(t, "Status", okSchema(t, r, http.StatusBadRequest).Ref)
	if created := responseByStatus(r, http.StatusCreated); created != nil {
		require.Nil(t, created.Body, "superfluous 201 must not carry the body")
	}
}

func TestExtract_GenericReview_RegisteredGenericHandler(t *testing.T) {
	_, got := genericsReviewSpec(t)
	require.Equal(t, "Item", okSchema(t, got["GET /registered"], http.StatusOK).Ref)
}

func TestExtract_GenericReview_HelperSelected500(t *testing.T) {
	_, got := genericsReviewSpec(t)
	require.Equal(t, "errorResponse", okSchema(t, got["GET /fail-only"], http.StatusInternalServerError).Ref)
}

func TestExtract_GenericReview_RuntimeIndexCall(t *testing.T) {
	_, got := genericsReviewSpec(t)
	r := got["GET /index-call"]
	require.False(t, hasStatus(r, http.StatusTeapot), "calling a slice element is not http.Error")
	require.True(t, hasStatus(r, http.StatusNoContent))
}
