package extract_test

import (
	"net/http"
	"net/http/httptest"
	"sort"
	"testing"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
)

func TestExtract_Issue137GorillaPrefixJoin(t *testing.T) {
	spec := mustExtract(t, "gorilla/issue137", extract.Options{Engine: "gorilla"})
	got := indexRoutes(spec)

	want := issue137GorillaWant()
	router := issue137GorillaRouter()
	live := gorillaHandlerKeys(t, router)
	sort.Strings(want)
	sort.Strings(live)
	require.Equal(t, want, live, "extracted paths must match gorilla/mux GetPathTemplate")

	for _, key := range want {
		require.Contains(t, got, key)
	}
	tenant := got["GET /tenants/{tenant}/base/tail/"]
	require.True(t, hasParam(tenant, extract.InPath, "tenant"))
	require.NotContains(t, got, "GET /catalog/items/")
	require.NotContains(t, got, "POST /catalog/items/")
	require.NotContains(t, got, "GET /catalog/tags")
	require.NotContains(t, got, "DELETE /v1/admin/")
	require.NotContains(t, got, "PUT /hooks/")
	require.NotContains(t, got, "GET /files//meta")
	require.NotContains(t, got, "GET /a//b//c")
	require.NotContains(t, got, "GET /a/b/c/")
	require.NotContains(t, got, "GET /widgets")
	require.NotContains(t, got, "GET /accounts")
	require.NotContains(t, got, "PUT /stack/leaf")
	require.NotContains(t, got, "POST /direct")
	require.NotContains(t, got, "GET /trim/")
	require.NotContains(t, got, "GET /layers/")
	require.NotContains(t, got, "GET /layers/leaf")
	require.NotContains(t, got, "PATCH /combo/")
	require.NotContains(t, got, "PATCH /combo/tail")
	require.NotContains(t, got, "GET /item/")
	require.NotContains(t, got, "GET /grp/item")
	require.NotContains(t, got, "GET /base/tail/")
	require.NotContains(t, got, "GET /tenants/{tenant}/base/tail")
	require.NotContains(t, got, "POST /split/")
	require.NotContains(t, got, "PUT /api/other/")
	require.NotContains(t, got, "GET /base/tail/tail")
	require.NotContains(t, got, "POST /initial/initial/")
	require.NotContains(t, got, "PUT /chain/mid/end/mid")
	require.NotContains(t, got, "PUT /chain/mid/end")
	require.NotContains(t, got, "POST /alias/alias")
	require.NotContains(t, got, "GET /other")
	require.NotContains(t, got, "GET /other/tail")
	require.NotContains(t, got, "PUT /link")
	require.NotContains(t, got, "PUT /link/mid")
	require.NotContains(t, got, "PUT /link/mid/end/")
	require.NotContains(t, got, "DELETE /decl")
	require.NotContains(t, got, "PATCH /via-arg/via-arg")
	require.NotContains(t, got, "GET /prefix/")
	require.NotContains(t, got, "GET /zero//child")
	require.Equal(t, 1, countRoutes(spec, "GET", "/separate/"))
	require.Equal(t, 1, countRoutes(spec, "GET", "/helper/"))
	require.Equal(t, 1, countRoutes(spec, "GET", "/prefix"))
	require.Equal(t, 1, countRoutes(spec, "GET", "/zero/child"))
	require.Equal(t, 1, countRoutes(spec, "DELETE", "/"))
	require.Equal(t, 1, countRoutes(spec, "GET", "/rootchild/"))
	require.Equal(t, 1, countRoutes(spec, "GET", "/base/tail"))
	require.Equal(t, 1, countRoutes(spec, "POST", "/initial/"))
	require.Equal(t, 1, countRoutes(spec, "PUT", "/chain/mid/end/"))
	require.Equal(t, 1, countRoutes(spec, "POST", "/alias"))
	require.Equal(t, 1, countRoutes(spec, "GET", "/other/tail/"))
	require.Equal(t, 1, countRoutes(spec, "PUT", "/link/mid/end"))
	require.Equal(t, 1, countRoutes(spec, "DELETE", "/decl/"))
	require.Equal(t, 1, countRoutes(spec, "PATCH", "/via-arg"))
	require.NotContains(t, got, "GET /base/child/child")
	require.NotContains(t, got, "GET /second/mid/mid")
	require.NotContains(t, got, "PUT /third/mid/mid")
	require.NotContains(t, got, "PUT /stored/alias")
	require.NotContains(t, got, "POST /stored/alias/alias")
	require.Equal(t, 1, countRoutes(spec, "GET", "/base/child"))
	require.Equal(t, 1, countRoutes(spec, "GET", "/second/mid"))
	require.Equal(t, 1, countRoutes(spec, "PUT", "/third/mid/"))
	require.Equal(t, 1, countRoutes(spec, "GET", "/plain"))
	require.Equal(t, 1, countRoutes(spec, "POST", "/stored/alias"))
	require.Equal(t, 1, countRoutes(spec, "PUT", "/stored"))

	require.Equal(t, http.StatusNoContent, gorillaStatus(router, "GET", "/catalog/items"))
	require.Equal(t, http.StatusNotFound, gorillaStatus(router, "GET", "/catalog/items/"))
	require.Equal(t, http.StatusNoContent, gorillaStatus(router, "GET", "/catalog/tags/"))
	require.Equal(t, http.StatusNotFound, gorillaStatus(router, "GET", "/catalog/tags"))
	require.Equal(t, http.StatusNoContent, gorillaStatus(router, "GET", "/v1/admin/stats"))
	require.Equal(t, http.StatusNoContent, gorillaStatus(router, "DELETE", "/v1/admin"))
	require.Equal(t, http.StatusNoContent, gorillaStatus(router, "GET", "/hooks/ping"))
	require.Equal(t, http.StatusMovedPermanently, gorillaStatus(router, "GET", "/hooks/ping/"))
	require.Equal(t, http.StatusNoContent, gorillaStatus(router, "PUT", "/hooks"))
	require.Equal(t, http.StatusMovedPermanently, gorillaStatus(router, "PUT", "/hooks/"))
	require.Equal(t, http.StatusNoContent, gorillaStatus(router, "GET", "/files/meta"))
	require.Equal(t, http.StatusNoContent, gorillaStatus(router, "GET", "/a/b/c"))
	require.Equal(t, http.StatusNoContent, gorillaStatus(router, "GET", "/widgets/"))
	require.Equal(t, http.StatusNotFound, gorillaStatus(router, "GET", "/widgets"))
	require.Equal(t, http.StatusNoContent, gorillaStatus(router, "GET", "/accounts/"))
	require.Equal(t, http.StatusNoContent, gorillaStatus(router, "PUT", "/stack/leaf/"))
	require.Equal(t, http.StatusNotFound, gorillaStatus(router, "PUT", "/stack/leaf"))
	require.Equal(t, http.StatusNoContent, gorillaStatus(router, "POST", "/direct/"))
	require.Equal(t, http.StatusNoContent, gorillaStatus(router, "GET", "/layers/leaf/"))
	require.Equal(t, http.StatusNotFound, gorillaStatus(router, "GET", "/layers/"))
	require.Equal(t, http.StatusNoContent, gorillaStatus(router, "PATCH", "/combo/tail/"))
	require.Equal(t, http.StatusNoContent, gorillaStatus(router, "GET", "/grp/item/"))
	require.Equal(t, http.StatusNoContent, gorillaStatus(router, "GET", "/tenants/acme/base/tail/"))
	require.Equal(t, http.StatusNoContent, gorillaStatus(router, "GET", "/api/"))
	require.Equal(t, http.StatusNoContent, gorillaStatus(router, "GET", "/api/leaf"))
	require.Equal(t, http.StatusNoContent, gorillaStatus(router, "PUT", "/api/other/"))
	require.Equal(t, http.StatusNoContent, gorillaStatus(router, "GET", "/base/tail"))
	require.Equal(t, http.StatusNoContent, gorillaStatus(router, "POST", "/initial/"))
	require.Equal(t, http.StatusNoContent, gorillaStatus(router, "PUT", "/chain/mid/end/"))
	require.Equal(t, http.StatusNoContent, gorillaStatus(router, "POST", "/alias"))
	require.Equal(t, http.StatusNoContent, gorillaStatus(router, "GET", "/other/tail/"))
	require.Equal(t, http.StatusNoContent, gorillaStatus(router, "PUT", "/link/mid/end"))
	require.Equal(t, http.StatusNoContent, gorillaStatus(router, "DELETE", "/decl/"))
	require.Equal(t, http.StatusNoContent, gorillaStatus(router, "PATCH", "/via-arg"))
	require.Equal(t, http.StatusNoContent, gorillaStatus(router, "GET", "/separate/"))
	require.Equal(t, http.StatusNoContent, gorillaStatus(router, "GET", "/helper/"))
	require.Equal(t, http.StatusNoContent, gorillaStatus(router, "GET", "/zero/child"))
	require.Equal(t, http.StatusNoContent, gorillaStatus(router, "GET", "/rootchild/"))
	require.Equal(t, http.StatusNoContent, gorillaStatus(router, "GET", "/base/child"))
	require.Equal(t, http.StatusNoContent, gorillaStatus(router, "PUT", "/third/mid/"))
	require.Equal(t, http.StatusNoContent, gorillaStatus(router, "GET", "/plain"))
}

func issue137GorillaWant() []string {
	return []string{
		"GET /catalog/items",
		"POST /catalog/items",
		"GET /catalog/tags/",
		"GET /v1/admin/stats",
		"DELETE /v1/admin",
		"GET /hooks/ping",
		"PUT /hooks",
		"GET /files/meta",
		"GET /a/b/c",
		"GET /widgets/",
		"GET /accounts/",
		"PUT /stack/leaf/",
		"POST /direct/",
		"GET /trim",
		"GET /layers/leaf/",
		"PATCH /combo/tail/",
		"GET /grp/item/",
		"GET /tenants/{tenant}/base/tail/",
		"POST /tenants/{tenant}/split",
		"GET /api",
		"PUT /api/other",
		"GET /base/tail",
		"POST /initial/",
		"PUT /chain/mid/end/",
		"POST /alias",
		"GET /other/tail/",
		"PUT /link/mid/end",
		"DELETE /decl/",
		"PATCH /via-arg",
		"GET /separate/",
		"GET /helper/",
		"GET /prefix",
		"GET /zero/child",
		"DELETE /",
		"GET /rootchild/",
		"GET /base/child",
		"GET /second/mid",
		"PUT /third/mid/",
		"GET /plain",
		"POST /stored/alias",
		"PUT /stored",
	}
}

func issue137GorillaRouter() *mux.Router {
	r := mux.NewRouter()
	ok := func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}

	catalog := r.PathPrefix("/catalog/items").Subrouter()
	catalog.Handle("", http.HandlerFunc(ok)).Methods("GET")
	catalog.Handle("", http.HandlerFunc(ok)).Methods("POST")

	tags := r.PathPrefix("/catalog/tags").Subrouter()
	tags.Handle("/", http.HandlerFunc(ok)).Methods("GET")

	v1 := r.PathPrefix("/v1").Subrouter()
	admin := v1.PathPrefix("/admin").Subrouter()
	admin.HandleFunc("/stats", ok).Methods("GET")
	admin.HandleFunc("", ok).Methods("DELETE")

	strict := r.PathPrefix("/hooks").Subrouter().StrictSlash(true)
	strict.HandleFunc("/ping", ok).Methods("GET")
	strict.HandleFunc("", ok).Methods("PUT")

	files := r.PathPrefix("/files/").Subrouter()
	files.HandleFunc("/meta", ok).Methods("GET")

	nested := r.PathPrefix("/a/").Subrouter()
	inner := nested.PathPrefix("/b/").Subrouter()
	inner.HandleFunc("/c", ok).Methods("GET")

	rt := r.Path("/widgets/")
	rt.HandlerFunc(ok).Methods("GET")

	registerIssue137(r.Path("/accounts/"), ok)

	q := r.PathPrefix("/stack").PathPrefix("/leaf/")
	q.HandlerFunc(ok).Methods("PUT")

	r.PathPrefix("/direct/").HandlerFunc(ok).Methods("POST")

	trim := r.Path("/trim/")
	trim.Path("")
	trim.HandlerFunc(ok).Methods("GET")

	layers := r.PathPrefix("/layers/")
	layers.Path("/leaf/")
	layers.HandlerFunc(ok).Methods("GET")

	combo := r.PathPrefix("/combo/")
	combo.Path("/tail/").HandlerFunc(ok).Methods("PATCH")

	grp := r.PathPrefix("/grp").Subrouter()
	item := grp.NewRoute()
	item.Path("/item/")
	item.HandlerFunc(ok).Methods("GET")

	tenants := r.PathPrefix("/tenants/{tenant}").Subrouter()
	registerIssue137Tenants(tenants, ok)

	api := r.PathPrefix("/api").Subrouter()
	slash := api.NewRoute()
	slash.PathPrefix("/")
	slash.PathPrefix("")
	slash.HandlerFunc(ok).Methods("GET")
	other := api.NewRoute()
	other.PathPrefix("/other/")
	other.PathPrefix("")
	other.HandlerFunc(ok).Methods("PUT")

	baseTail := r.PathPrefix("/base")
	baseTail = baseTail.Path("/tail")
	baseTail.HandlerFunc(ok).Methods("GET")

	initRt := r.NewRoute()
	initRt = initRt.Path("/initial/")
	initRt.HandlerFunc(ok).Methods("POST")

	chainRt := r.PathPrefix("/chain")
	chainRt = chainRt.PathPrefix("/mid").Path("/end/")
	chainRt.HandlerFunc(ok).Methods("PUT")

	aliasRt := r.NewRoute()
	alias := aliasRt.Path("/alias")
	_ = alias
	aliasRt.HandlerFunc(ok).Methods("POST")

	baseOther := r.PathPrefix("/other")
	otherTail := baseOther.Path("/tail/")
	_ = otherTail
	baseOther.HandlerFunc(ok).Methods("GET")

	linkRt := r.PathPrefix("/link")
	linkEnd := linkRt.PathPrefix("/mid").Path("/end")
	_ = linkEnd
	linkRt.HandlerFunc(ok).Methods("PUT")

	var declRt = r.NewRoute()
	var declAlias = declRt.Path("/decl/")
	_ = declAlias
	declRt.HandlerFunc(ok).Methods("DELETE")

	argRt := r.NewRoute()
	holdIssue137(argRt.Path("/via-arg"))
	argRt.HandlerFunc(ok).Methods("PATCH")

	sep := r.Path("/separate/")
	sep.HandlerFunc(ok).Methods("GET")
	registerIssue137(r.Path("/helper/"), ok)
	pref := r.PathPrefix("/prefix/").Subrouter()
	pref.Path("").HandlerFunc(ok).Methods("GET")
	zero := r.PathPrefix("/zero/").Subrouter()
	zero.PathPrefix("").Subrouter().HandleFunc("/child", ok).Methods("GET")
	rootSlash := r.PathPrefix("/").Subrouter()
	rootSlash.HandleFunc("", ok).Methods("DELETE")
	rootSlash.HandleFunc("/rootchild/", ok).Methods("GET")

	baseChild := r.PathPrefix("/base")
	baseChild.Subrouter().Path("/child").HandlerFunc(ok).Methods("GET")

	second := r.PathPrefix("/second")
	second.PathPrefix("/mid/").Path("").HandlerFunc(ok).Methods("GET")

	third := r.PathPrefix("/third")
	third.PathPrefix("/mid").Path("/").HandlerFunc(ok).Methods("PUT")

	plain := r.PathPrefix("/plain").Subrouter()
	plainRt := plain.NewRoute()
	plainRt.PathPrefix("")
	plainRt.HandlerFunc(ok).Methods("GET")

	stored := r.PathPrefix("/stored")
	stored.Subrouter().Path("/alias").HandlerFunc(ok).Methods("POST")
	stored.HandlerFunc(ok).Methods("PUT")
	return r
}

func holdIssue137(rt *mux.Route) { _ = rt }

func registerIssue137Tenants(api *mux.Router, ok func(http.ResponseWriter, *http.Request)) {
	rt := api.PathPrefix("/base/")
	rt.Path("/tail/").HandlerFunc(ok).Methods("GET")
	split := api.Path("/split/")
	split.Path("")
	split.HandlerFunc(ok).Methods("POST")
}

func registerIssue137(rt *mux.Route, ok func(http.ResponseWriter, *http.Request)) {
	rt.HandlerFunc(ok).Methods("GET")
}

func gorillaHandlerKeys(t *testing.T, r *mux.Router) []string {
	t.Helper()
	var keys []string
	err := r.Walk(func(route *mux.Route, _ *mux.Router, _ []*mux.Route) error {
		if route.GetHandler() == nil {
			return nil
		}
		tpl, err := route.GetPathTemplate()
		if err != nil {
			return err
		}
		if tpl == "" {
			tpl = "/"
		}
		methods, err := route.GetMethods()
		if err != nil || len(methods) == 0 {
			return nil
		}
		for _, m := range methods {
			keys = append(keys, m+" "+tpl)
		}
		return nil
	})
	require.NoError(t, err)
	return keys
}

func gorillaStatus(r *mux.Router, method, path string) int {
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(method, path, nil))
	return rec.Code
}

func countRoutes(spec *extract.Spec, method, path string) int {
	n := 0
	for _, r := range spec.Routes {
		if r.Method == method && r.Path == path {
			n++
		}
	}
	return n
}
