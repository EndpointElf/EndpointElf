package extract

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRegexToGorillaPaths_NtfyShapes(t *testing.T) {
	t.Parallel()
	cases := []struct {
		pattern, varName string
		want             []string
		wantOpenAPI      []string
		wantParams       [][]string
		wantPats         [][]string
	}{
		{
			pattern:     `^/[-_A-Za-z0-9]{1,64}$`,
			varName:     "topicPathRegex",
			wantOpenAPI: []string{"/{topic}"},
			wantParams:  [][]string{{"topic"}},
		},
		{
			pattern:     `^/[-_A-Za-z0-9]{1,64}(,[-_A-Za-z0-9]{1,64})*/sse$`,
			varName:     "ssePathRegex",
			wantOpenAPI: []string{"/{topic}/sse"},
			wantParams:  [][]string{{"topic"}},
		},
		{
			pattern:     `^/[-_A-Za-z0-9]{1,64}(,[-_A-Za-z0-9]{1,64})*/json$`,
			varName:     "jsonPathRegex",
			wantOpenAPI: []string{"/{topic}/json"},
		},
		{
			pattern:     `^/[-_A-Za-z0-9]{1,64}/(publish|send|trigger)$`,
			varName:     "publishPathRegex",
			wantOpenAPI: []string{"/{topic}/publish", "/{topic}/send", "/{topic}/trigger"},
		},
		{
			pattern:     `^/[-_A-Za-z0-9]{1,64}/[-_A-Za-z0-9]{1,64}$`,
			varName:     "updatePathRegex",
			wantOpenAPI: []string{"/{topic}/{id}"},
			wantParams:  [][]string{{"topic", "id"}},
		},
		{
			pattern:     `^/[-_A-Za-z0-9]{1,64}/[-_A-Za-z0-9]{1,64}/(read|clear)$`,
			varName:     "clearPathRegex",
			wantOpenAPI: []string{"/{topic}/{id}/read", "/{topic}/{id}/clear"},
		},
		{
			pattern:     `^/[-_A-Za-z0-9]{1,64}/[-_A-Za-z0-9]{1,64}/delete$`,
			varName:     "deletePathRegex",
			wantOpenAPI: []string{"/{topic}/{id}/delete"},
		},
		{
			pattern:     `^/file/([-_A-Za-z0-9]{1,64})(?:\.[A-Za-z0-9]{1,16})?$`,
			varName:     "fileRegex",
			wantOpenAPI: []string{"/file/{id}", "/file/{id}"},
			wantParams:  [][]string{{"id"}, {"id"}},
		},
		{
			pattern:     `^/v1/devices/(d_[A-Za-z0-9]{24})$`,
			varName:     "apiDevicesSingleRegex",
			wantOpenAPI: []string{"/v1/devices/{id}"},
			wantPats:    [][]string{{`d_[0-9A-Za-z]{24}`}},
		},
		{
			pattern:     `/v1/account/reservation/([-_A-Za-z0-9]{1,64})$`,
			varName:     "apiAccountReservationSingleRegex",
			wantOpenAPI: []string{"/v1/account/reservation/{topic}"},
		},
		{
			pattern:     `/v1/account/billing/subscription/success/(.+)$`,
			varName:     "apiAccountBillingSubscriptionCheckoutSuccessRegex",
			wantOpenAPI: []string{"/v1/account/billing/subscription/success/{id}"},
		},
		{
			pattern:     `^/account/email/verify/[-_A-Za-z0-9]+$`,
			varName:     "webAppEmailVerifyRegex",
			wantOpenAPI: []string{"/account/email/verify/{token}"},
		},
		{
			pattern:     `^/account/password/reset/[-_A-Za-z0-9]+$`,
			varName:     "webAppPasswordResetRegex",
			wantOpenAPI: []string{"/account/password/reset/{token}"},
		},
		{
			pattern:     `^/[^/]+\.[^/]+/[-_A-Za-z0-9]{1,64}$`,
			varName:     "externalTopicPathRegex",
			wantOpenAPI: []string{"/{host}/{topic}"},
			wantParams:  [][]string{{"host", "topic"}},
		},
		{
			pattern:     `^/docs(|/.*)$`,
			varName:     "docsRegex",
			wantOpenAPI: []string{"/docs", "/docs/{path}"},
		},
		{
			pattern:     `^/(static/.+|app.html|sw.js|sw.js.map)$`,
			varName:     "staticRegex",
			wantOpenAPI: []string{"/static/{path}", "/{id}", "/{id}", "/{id}"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.varName, func(t *testing.T) {
			got, ok := regexToGorillaPaths(tc.pattern, tc.varName)
			require.True(t, ok, "pattern %s", tc.pattern)
			var openAPI []string
			var names [][]string
			var pats [][]string
			for _, g := range got {
				p, params := openAPIPath(g)
				openAPI = append(openAPI, p)
				var ns, ps []string
				for _, param := range params {
					ns = append(ns, param.Name)
					ps = append(ps, param.Pattern)
				}
				names = append(names, ns)
				pats = append(pats, ps)
			}
			require.Equal(t, tc.wantOpenAPI, openAPI)
			if tc.wantParams != nil {
				require.Equal(t, tc.wantParams, names)
			}
			if tc.wantPats != nil {
				require.Equal(t, tc.wantPats, pats)
			}
			for i, ps := range pats {
				for j, pat := range ps {
					if names[i][j] != "" && tc.wantOpenAPI[i] != "/docs" && tc.wantOpenAPI[i] != "/app.html" {
						_ = pat
					}
				}
			}
		})
	}
}

func TestRegexToGorillaPaths_TopicPatternEmitted(t *testing.T) {
	t.Parallel()
	got, ok := regexToGorillaPaths(`^/[-_A-Za-z0-9]{1,64}$`, "topicPathRegex")
	require.True(t, ok)
	require.Len(t, got, 1)
	_, params := openAPIPath(got[0])
	require.Len(t, params, 1)
	require.Equal(t, "topic", params[0].Name)
	require.Equal(t, `[-0-9A-Z_a-z]{1,64}`, params[0].Pattern)
	require.Equal(t, `^(?:[-0-9A-Z_a-z]{1,64})$`, params[0].Schema.Pattern)
}

func TestRegexToGorillaPaths_Unsupported(t *testing.T) {
	t.Parallel()
	cases := []string{
		`^https?://`,
		`^[-_A-Za-z0-9]{1,64}$`,
		`^[a-z]+$`,
		``,
		`(`,
	}
	for _, pat := range cases {
		_, ok := regexToGorillaPaths(pat, "re")
		require.False(t, ok, pat)
	}
}

func TestReconcileSiblingPathParams(t *testing.T) {
	t.Parallel()
	routes := []Route{
		{Method: "PUT", Path: "/{topic}/{id}", Params: []Param{{Name: "topic", In: InPath}, {Name: "id", In: InPath}}},
		{Method: "GET", Path: "/{host}/{topic}", Params: []Param{{Name: "host", In: InPath}, {Name: "topic", In: InPath}}},
		{Method: "GET", Path: "/{topic}", Params: []Param{{Name: "topic", In: InPath}}},
	}
	got := reconcileSiblingPathParams(routes)
	require.Equal(t, "/{topic}/{id}", got[0].Path)
	require.Equal(t, "/{topic}/{id}", got[1].Path)
	require.Equal(t, "topic", got[1].Params[0].Name)
	require.Equal(t, "id", got[1].Params[1].Name)
	require.Equal(t, "/{topic}", got[2].Path)
}
