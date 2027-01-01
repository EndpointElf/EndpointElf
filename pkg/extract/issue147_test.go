package extract_test

import (
	"testing"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/EndpointElf/EndpointElf/pkg/openapi"
	"github.com/getkin/kin-openapi/openapi3"
	"github.com/stretchr/testify/require"
)

const issue147Src = `package main

import (
	conv "strconv"
	"net/http"
	"net/url"
)

func list(w http.ResponseWriter, r *http.Request) {
	enabled, _ := conv.ParseBool(r.URL.Query().Get("enabled"))
	limit, _ := conv.Atoi(r.URL.Query().Get("limit"))
	_, _ = enabled, limit
	w.WriteHeader(http.StatusNoContent)
}

func extra(w http.ResponseWriter, r *http.Request) {
	id, _ := conv.ParseInt(r.URL.Query().Get("id"), 10, 64)
	n, _ := conv.ParseUint(r.FormValue("count"), 10, 64)
	ratio, _ := conv.ParseFloat(r.URL.Query().Get("ratio"), 64)
	_, _, _ = id, n, ratio
	w.WriteHeader(http.StatusNoContent)
}

func locals(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	s := q.Get("limit")
	if s != "" {
		n, err := conv.Atoi(s)
		_, _ = n, err
	}
	flag := q.Get("enabled")
	on, _ := conv.ParseBool(flag)
	_ = on
	plain := q.Get("q")
	_ = plain
	w.WriteHeader(http.StatusNoContent)
}

func reassigned(w http.ResponseWriter, r *http.Request) {
	s := r.URL.Query().Get("limit")
	s = "not-a-query"
	n, _ := conv.Atoi(s)
	_ = n
	w.WriteHeader(http.StatusNoContent)
}

func both(w http.ResponseWriter, r *http.Request) {
	_ = r.URL.Query().Get("page")
	n, _ := conv.Atoi(r.URL.Query().Get("page"))
	_ = n
	k, _ := conv.ParseInt(r.URL.Query().Get("offset"), 10, 64)
	_ = k
	_ = r.URL.Query().Get("offset")
	w.WriteHeader(http.StatusNoContent)
}

func conflict(w http.ResponseWriter, r *http.Request) {
	n, _ := conv.Atoi(r.URL.Query().Get("mixed"))
	on, _ := conv.ParseBool(r.URL.Query().Get("mixed"))
	_, _ = n, on
	w.WriteHeader(http.StatusNoContent)
}

func other(w http.ResponseWriter, r *http.Request) {
	_ = r.URL.Query().Get("enabled")
	_ = r.URL.Query().Get("limit")
	w.WriteHeader(http.StatusNoContent)
}

func fakeAtoi(s string) (int, error) { return 0, nil }

func spoofed(w http.ResponseWriter, r *http.Request) {
	n, _ := fakeAtoi(r.URL.Query().Get("spoof"))
	_ = n
	w.WriteHeader(http.StatusNoContent)
}

type QueryParams struct{ url.Values }

func NewQueryParams(u *url.URL) *QueryParams {
	return &QueryParams{Values: u.Query()}
}

func (q *QueryParams) Get(name string) string { return q.Values.Get(name) }

func (q *QueryParams) Limit() int {
	n, _ := conv.Atoi(q.Get("wrapLimit"))
	return n
}

func wrapped(w http.ResponseWriter, r *http.Request) {
	qp := NewQueryParams(r.URL)
	_ = qp.Limit()
	s := qp.Get("wrapFlag")
	on, _ := conv.ParseBool(s)
	_ = on
	w.WriteHeader(http.StatusNoContent)
}

func formPost(w http.ResponseWriter, r *http.Request) {
	n, _ := conv.Atoi(r.PostFormValue("amount"))
	_ = n
	w.WriteHeader(http.StatusNoContent)
}

func main() {
	m := http.NewServeMux()
	m.HandleFunc("GET /widgets", list)
	m.HandleFunc("GET /extra", extra)
	m.HandleFunc("GET /locals", locals)
	m.HandleFunc("GET /reassigned", reassigned)
	m.HandleFunc("GET /both", both)
	m.HandleFunc("GET /conflict", conflict)
	m.HandleFunc("GET /other", other)
	m.HandleFunc("GET /spoofed", spoofed)
	m.HandleFunc("GET /wrapped", wrapped)
	m.HandleFunc("POST /form", formPost)
	http.ListenAndServe(":8080", m)
}
`

func TestExtract_Issue147StrconvQueryTypes(t *testing.T) {
	spec := extractStdlibSrc(t, issue147Src)
	got := indexRoutes(spec)

	list := got["GET /widgets"]
	require.Equal(t, "boolean", paramSchemaType(list, extract.InQuery, "enabled"))
	require.Equal(t, "integer", paramSchemaType(list, extract.InQuery, "limit"))

	extra := got["GET /extra"]
	require.Equal(t, "integer", paramSchemaType(extra, extract.InQuery, "id"))
	require.Equal(t, "integer", paramSchemaType(extra, extract.InQuery, "count"))
	require.Equal(t, "number", paramSchemaType(extra, extract.InQuery, "ratio"))

	locals := got["GET /locals"]
	require.Equal(t, "integer", paramSchemaType(locals, extract.InQuery, "limit"))
	require.Equal(t, "boolean", paramSchemaType(locals, extract.InQuery, "enabled"))
	require.Equal(t, "string", paramSchemaType(locals, extract.InQuery, "q"))

	reassigned := got["GET /reassigned"]
	require.Equal(t, "string", paramSchemaType(reassigned, extract.InQuery, "limit"),
		"reassignment before conversion must not type the parameter")

	both := got["GET /both"]
	require.Equal(t, "integer", paramSchemaType(both, extract.InQuery, "page"))
	require.Equal(t, "integer", paramSchemaType(both, extract.InQuery, "offset"))

	conflict := got["GET /conflict"]
	require.Equal(t, "string", paramSchemaType(conflict, extract.InQuery, "mixed"),
		"conflicting conversions stay string")

	other := got["GET /other"]
	require.Equal(t, "string", paramSchemaType(other, extract.InQuery, "enabled"),
		"types must not leak across routes")
	require.Equal(t, "string", paramSchemaType(other, extract.InQuery, "limit"))

	spoofed := got["GET /spoofed"]
	require.Equal(t, "string", paramSchemaType(spoofed, extract.InQuery, "spoof"),
		"a local Atoi must not be treated as strconv")

	wrapped := got["GET /wrapped"]
	require.Equal(t, "integer", paramSchemaType(wrapped, extract.InQuery, "wrapLimit"))
	require.Equal(t, "boolean", paramSchemaType(wrapped, extract.InQuery, "wrapFlag"))

	form := got["POST /form"]
	require.Equal(t, "integer", paramSchemaType(form, extract.InQuery, "amount"))

	doc := openapi.FromSpec(spec)
	require.NotNil(t, doc)
	widgets := doc.Paths.Find("/widgets")
	require.NotNil(t, widgets)
	require.NotNil(t, widgets.Get)
	enabled := widgets.Get.Parameters.GetByInAndName(openapi3.ParameterInQuery, "enabled")
	require.NotNil(t, enabled)
	require.NotNil(t, enabled.Schema)
	require.NotNil(t, enabled.Schema.Value)
	require.True(t, enabled.Schema.Value.Type.Is(openapi3.TypeBoolean))
	limit := widgets.Get.Parameters.GetByInAndName(openapi3.ParameterInQuery, "limit")
	require.NotNil(t, limit)
	require.NotNil(t, limit.Schema)
	require.NotNil(t, limit.Schema.Value)
	require.True(t, limit.Schema.Value.Type.Is(openapi3.TypeInteger))

	otherItem := doc.Paths.Find("/other")
	require.NotNil(t, otherItem)
	otherEnabled := otherItem.Get.Parameters.GetByInAndName(openapi3.ParameterInQuery, "enabled")
	require.NotNil(t, otherEnabled)
	require.True(t, otherEnabled.Schema.Value.Type.Is(openapi3.TypeString))

	tsp := typespecFromSpec(t, spec)
	widgetsTSP := typespecRouteSection(tsp, "/widgets")
	require.Contains(t, widgetsTSP, "@query enabled?: boolean")
	require.Contains(t, widgetsTSP, "@query limit?: int32")
	otherTSP := typespecRouteSection(tsp, "/other")
	require.Contains(t, otherTSP, "@query enabled?: string")
	require.Contains(t, otherTSP, "@query limit?: string")
	extraTSP := typespecRouteSection(tsp, "/extra")
	require.Contains(t, extraTSP, "@query id?: int32")
	require.Contains(t, extraTSP, "@query count?: int32")
	require.Contains(t, extraTSP, "@query ratio?: float64")
	localsTSP := typespecRouteSection(tsp, "/locals")
	require.Contains(t, localsTSP, "@query q?: string")
	require.NotContains(t, localsTSP, "@query q?: int32")
}

func paramSchemaType(r extract.Route, in, name string) string {
	for _, p := range r.Params {
		if p.In == in && p.Name == name {
			if p.Schema == nil {
				return ""
			}
			return p.Schema.Type
		}
	}
	return ""
}

const issue147ReviewSrc = `package main

import (
	"net/http"
	"net/url"
	"strconv"
)

func parseQ(q url.Values, s string) {
	n, _ := strconv.Atoi(s)
	_ = n
}

func helpers(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	a := q.Get("alpha")
	b := q.Get("beta")
	parseQ(q, a)
	parseQ(q, b)
	w.WriteHeader(http.StatusNoContent)
}

func conflictAgain(w http.ResponseWriter, r *http.Request) {
	v := r.URL.Query().Get("mixed")
	_, _ = strconv.Atoi(v)
	_, _ = strconv.ParseBool(v)
	_, _ = strconv.Atoi(v)
	w.WriteHeader(http.StatusNoContent)
}

func rangeAssign(w http.ResponseWriter, r *http.Request) {
	s := r.URL.Query().Get("x")
	for _, s = range []string{"12"} {
		_, _ = strconv.Atoi(s)
	}
	w.WriteHeader(http.StatusNoContent)
}

func main() {
	m := http.NewServeMux()
	m.HandleFunc("GET /helpers", helpers)
	m.HandleFunc("GET /conflict", conflictAgain)
	m.HandleFunc("GET /range", rangeAssign)
	http.ListenAndServe(":8080", m)
}
`

func TestExtract_Issue147ReviewFixes(t *testing.T) {
	spec := extractStdlibSrc(t, issue147ReviewSrc)
	got := indexRoutes(spec)

	helpers := got["GET /helpers"]
	require.Equal(t, "integer", paramSchemaType(helpers, extract.InQuery, "alpha"))
	require.Equal(t, "integer", paramSchemaType(helpers, extract.InQuery, "beta"),
		"distinct query values passed to the same helper must both convert")

	conflict := got["GET /conflict"]
	require.Equal(t, "string", paramSchemaType(conflict, extract.InQuery, "mixed"),
		"Atoi then ParseBool then Atoi must stay a conversion conflict")

	rangeAssign := got["GET /range"]
	require.Equal(t, "string", paramSchemaType(rangeAssign, extract.InQuery, "x"),
		"range assignment must clear the query-value binding before the loop body")
}

func TestExtract_Issue147QueryWrapLimitIsInteger(t *testing.T) {
	spec := mustExtract(t, "stdlib/querywrap", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)
	helpers := got["GET /helpers"]
	require.True(t, hasParam(helpers, extract.InQuery, "limit"))
	require.Equal(t, "integer", paramSchemaType(helpers, extract.InQuery, "limit"))
	require.Equal(t, "string", paramSchemaType(helpers, extract.InQuery, "custom"))
}
