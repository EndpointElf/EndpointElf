package extract

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestApplyAuthSecurity_OnPathProvenance(t *testing.T) {
	keyParam := Param{Name: "X-API-Key", In: InHeader, Schema: &Schema{Type: "string"}}
	authzParam := Param{Name: "Authorization", In: InHeader, Schema: &Schema{Type: "string"}}
	resps := []Response{{Status: http.StatusUnauthorized}, {Status: http.StatusOK}}

	unusedKey := Route{
		Params:    []Param{keyParam},
		Responses: resps,
	}
	applyAuthSecurity(&unusedKey, handlerInfo{
		params:    unusedKey.Params,
		responses: resps,
	})
	require.Empty(t, unusedKey.Security, "off-path X-API-Key + 401 must not infer security")
	require.Len(t, unusedKey.Params, 1, "documented header param stays")

	unusedAuthz := Route{
		Params:    []Param{authzParam},
		Responses: resps,
	}
	applyAuthSecurity(&unusedAuthz, handlerInfo{
		params:    unusedAuthz.Params,
		responses: resps,
	})
	require.Empty(t, unusedAuthz.Security, "off-path Authorization + 401 must not infer bearerAuth")
	require.Len(t, unusedAuthz.Params, 1)

	onPathKey := Route{
		Params:    []Param{keyParam},
		Responses: resps,
	}
	applyAuthSecurity(&onPathKey, handlerInfo{
		params:         onPathKey.Params,
		responses:      resps,
		onPathHeaders:  []string{"X-Api-Key"},
		onPathAuthGate: true,
	})
	require.Equal(t, []SecurityRequirement{{schemeAPIKeyAuth: {}}}, onPathKey.Security)
	require.Empty(t, onPathKey.Params, "on-path API key header is stripped into the scheme")

	onPathAuthz := Route{
		Params:    []Param{authzParam},
		Responses: resps,
	}
	applyAuthSecurity(&onPathAuthz, handlerInfo{
		params:         onPathAuthz.Params,
		responses:      resps,
		onPathHeaders:  []string{"Authorization"},
		onPathAuthGate: true,
	})
	require.Equal(t, []SecurityRequirement{{schemeBearerAuth: {}}}, onPathAuthz.Security)
	require.Empty(t, onPathAuthz.Params)

	matcher := Route{
		Params:         []Param{keyParam},
		Responses:      resps,
		matcherHeaders: []string{"X-Api-Key"},
	}
	applyAuthSecurity(&matcher, handlerInfo{
		params:         matcher.Params,
		responses:      resps,
		onPathAuthGate: true,
	})
	require.Equal(t, []SecurityRequirement{{schemeAPIKeyAuth: {}}}, matcher.Security)

	gateOnly := Route{
		Params:    []Param{keyParam},
		Responses: resps,
	}
	applyAuthSecurity(&gateOnly, handlerInfo{
		params:         gateOnly.Params,
		responses:      resps,
		onPathHeaders:  []string{"X-Api-Key"},
		onPathAuthGate: false,
	})
	require.Empty(t, gateOnly.Security, "header without on-path 401/403 must not infer security")
	require.Len(t, gateOnly.Params, 1)

	seqEmpty := Route{
		Params:    []Param{keyParam, authzParam},
		Responses: resps,
	}
	applyAuthSecurity(&seqEmpty, handlerInfo{
		params:         seqEmpty.Params,
		responses:      resps,
		onPathHeaders:  []string{"X-Api-Key", "Authorization"},
		onPathAuthGate: true,
		sequentialAuth: true,
	})
	require.Empty(t, seqEmpty.Security, "sequentialAuth with empty gates must not fall back to inspector OR")
}

func TestMergeSecurityProvenance_SequentialAuth(t *testing.T) {
	var info handlerInfo
	info.mergeSecurityProvenance(handlerInfo{
		onPathAuthGate: true,
		sequentialAuth: true,
	})
	require.True(t, info.sequentialAuth)
	require.True(t, info.onPathAuthGate)

	info.mergeSecurityProvenance(handlerInfo{})
	require.True(t, info.sequentialAuth, "sequentialAuth must survive a later merge without the flag")
}

func TestApplyAuthSecurity_IndependentGatesAND(t *testing.T) {
	resps := []Response{{Status: http.StatusUnauthorized}, {Status: http.StatusOK}}
	r := Route{Responses: resps}
	applyAuthSecurity(&r, handlerInfo{
		responses:      resps,
		onPathAuthGate: true,
		securityGates: [][]SecurityRequirement{
			{{schemeAPIKeyAuth: {}}},
			{{schemeBearerAuth: {}}},
		},
	})
	require.Equal(t, []SecurityRequirement{
		{schemeAPIKeyAuth: {}, schemeBearerAuth: {}},
	}, r.Security)

	single := Route{Responses: resps}
	applyAuthSecurity(&single, handlerInfo{
		responses:      resps,
		onPathAuthGate: true,
		securityGates: [][]SecurityRequirement{
			{{schemeAPIKeyAuth: {}}, {schemeBearerAuth: {}}},
		},
	})
	require.Equal(t, []SecurityRequirement{
		{schemeAPIKeyAuth: {}},
		{schemeBearerAuth: {}},
	}, single.Security, "a single gate keeps OR alternatives")

	orAnd := Route{Responses: resps}
	applyAuthSecurity(&orAnd, handlerInfo{
		responses:      resps,
		onPathAuthGate: true,
		securityGates: [][]SecurityRequirement{
			{{schemeAPIKeyAuth: {}}, {schemeBearerAuth: {}}},
			{{schemeBasicAuth: {}}},
		},
	})
	require.Equal(t, []SecurityRequirement{
		{schemeAPIKeyAuth: {}, schemeBasicAuth: {}},
		{schemeBasicAuth: {}, schemeBearerAuth: {}},
	}, orAnd.Security)
}

func TestCollectSecuritySchemes_CookieNames(t *testing.T) {
	routes := []Route{
		{Security: []SecurityRequirement{{cookieSchemeKey("session"): {}}}},
		{Security: []SecurityRequirement{{cookieSchemeKey("token"): {}, schemeAPIKeyAuth: {}}}},
	}
	got := collectSecuritySchemes(routes)
	require.Equal(t, []SecurityScheme{
		{Name: schemeAPIKeyAuth, Type: "apiKey", In: InHeader, HeaderName: "X-Api-Key"},
		{Name: schemeCookieAuth, Type: "apiKey", In: InCookie, HeaderName: "session"},
		{Name: schemeCookieAuth + "2", Type: "apiKey", In: InCookie, HeaderName: "token"},
	}, got)
	require.Equal(t, []SecurityRequirement{{schemeCookieAuth: {}}}, routes[0].Security)
	require.Equal(t, []SecurityRequirement{{schemeAPIKeyAuth: {}, schemeCookieAuth + "2": {}}}, routes[1].Security)
}

func TestMergeSecurity_PublicOrProtected(t *testing.T) {
	protected := []SecurityRequirement{{"bearerAuth": {}}}
	empty := []SecurityRequirement(nil)

	got := mergeSecurity(empty, protected)
	require.Equal(t, []SecurityRequirement{{}, {"bearerAuth": {}}}, got)

	got = mergeSecurity(protected, empty)
	require.Equal(t, []SecurityRequirement{{}, {"bearerAuth": {}}}, got)

	already := []SecurityRequirement{{}, {"bearerAuth": {}}}
	got = mergeSecurity(empty, already)
	require.Equal(t, []SecurityRequirement{{}, {"bearerAuth": {}}}, got)

	got = mergeSecurity(already, empty)
	require.Equal(t, []SecurityRequirement{{}, {"bearerAuth": {}}}, got)

	got = mergeSecurity(nil, nil)
	require.Nil(t, got)

	got = mergeSecurity(empty, empty)
	require.Nil(t, got)

	got = mergeSecurity(protected, protected)
	require.Equal(t, protected, got)
}

func TestAndSecurityGates_DedupsAfterEachProduct(t *testing.T) {
	dupA := []SecurityRequirement{
		{schemeAPIKeyAuth: {}},
		{schemeAPIKeyAuth: {}},
		{schemeBearerAuth: {}},
	}
	dupB := []SecurityRequirement{
		{schemeBasicAuth: {}},
		{schemeBasicAuth: {}},
	}
	got := andSecurityGates([][]SecurityRequirement{dupA, dupB})
	require.Equal(t, []SecurityRequirement{
		{schemeAPIKeyAuth: {}, schemeBasicAuth: {}},
		{schemeBasicAuth: {}, schemeBearerAuth: {}},
	}, got)
}

func TestMatcherGate_AuthorizationPatternSelectsBearerOnly(t *testing.T) {
	r := Route{
		matcherHeaders: []string{"Authorization"},
		Params: []Param{{
			Name:    "Authorization",
			In:      InHeader,
			Pattern: "^Bearer ",
			Schema:  &Schema{Type: "string", Pattern: "^Bearer "},
		}},
	}
	got := matcherGate(r)
	require.Equal(t, []SecurityRequirement{{schemeBearerAuth: {}}}, got)

	noPattern := Route{
		matcherHeaders: []string{"Authorization"},
		Params: []Param{{
			Name:   "Authorization",
			In:     InHeader,
			Schema: &Schema{Type: "string"},
		}},
	}
	require.Empty(t, matcherGate(noPattern), "Authorization matcher without scheme pattern must not add a gate")
}
