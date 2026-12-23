package main

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/EndpointElf/EndpointElf/pkg/extract/testdata/stdlib/querywrap/api"
)

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /repro", repro)
	mux.HandleFunc("GET /embed", embedValue)
	mux.HandleFunc("GET /embed-val", embedValRecv)
	mux.HandleFunc("GET /embed-ptr", embedPtr)
	mux.HandleFunc("GET /defined", definedType)
	mux.HandleFunc("GET /helpers", wrapperHelpers)
	mux.HandleFunc("GET /passed", passedHelper)
	mux.HandleFunc("GET /composite", compositeLit)
	mux.HandleFunc("GET /lit-reads", litReads)
	mux.HandleFunc("GET /chain", chainRecv)
	mux.HandleFunc("GET /mixed-str", mixedStr)
	mux.HandleFunc("GET /lit-func", litFunc)
	mux.HandleFunc("GET /ctor-err", ctorErr)
	mux.HandleFunc("GET /ctor-req", ctorReq)
	mux.HandleFunc("GET /ctor-method", ctorMethod)
	mux.HandleFunc("GET /values-field", valuesField)
	mux.HandleFunc("GET /alias", aliasWrap)
	mux.HandleFunc("GET /overwrite", overwrite)
	mux.HandleFunc("GET /map-query", mapQuery)
	mux.HandleFunc("GET /neg-map", negMap)
	mux.HandleFunc("GET /neg-map-query", negMapQuery)
	mux.HandleFunc("GET /neg-struct", negStruct)
	mux.HandleFunc("GET /neg-header", negHeader)
	mux.HandleFunc("GET /neg-config", negConfig)
	http.ListenAndServe(":8080", mux)
}

func helper(u *url.URL) string { return u.Query().Get("direct") }

func repro(w http.ResponseWriter, r *http.Request) {
	qp := api.NewQueryParams(r.URL)
	_ = qp.Get("wrapped")
	q := r.URL.Query()
	_ = q.Get("assigned")
	_ = helper(r.URL)
	_ = r.URL.Query().Get("inline")
	w.WriteHeader(http.StatusOK)
}

type QueryParams struct{ url.Values }

func NewLocal(u *url.URL) *QueryParams {
	return &QueryParams{Values: u.Query()}
}

func (q *QueryParams) Get(name string) string { return q.Values.Get(name) }

func embedValue(w http.ResponseWriter, r *http.Request) {
	qp := NewLocal(r.URL)
	_ = qp.Get("local")
	w.WriteHeader(http.StatusOK)
}

type ValParams struct{ url.Values }

func NewVal(u *url.URL) ValParams { return ValParams{Values: u.Query()} }

func (q ValParams) Get(name string) string { return q.Values.Get(name) }

func embedValRecv(w http.ResponseWriter, r *http.Request) {
	qp := NewVal(r.URL)
	_ = qp.Get("valRecv")
	w.WriteHeader(http.StatusOK)
}

type PtrParams struct{ *url.Values }

func NewPtr(u *url.URL) *PtrParams {
	v := u.Query()
	return &PtrParams{Values: &v}
}

func (q *PtrParams) Get(name string) string {
	return q.Values.Get(name)
}

func embedPtr(w http.ResponseWriter, r *http.Request) {
	qp := NewPtr(r.URL)
	_ = qp.Get("ptrGet")
	_ = qp.Values.Get("ptrValuesGet")
	_ = (*qp.Values)["ptrIndex"]
	w.WriteHeader(http.StatusOK)
}

type MyQuery url.Values

func (q MyQuery) Get(name string) string { return url.Values(q).Get(name) }

func (q MyQuery) Has(name string) bool {
	_, ok := url.Values(q)[name]
	return ok
}

func definedType(w http.ResponseWriter, r *http.Request) {
	q := MyQuery(r.URL.Query())
	_ = q.Get("definedGet")
	_ = q.Has("definedHas")
	_ = q["definedIndex"]
	_ = url.Values(q).Get("definedConv")
	w.WriteHeader(http.StatusOK)
}

func wrapperHelpers(w http.ResponseWriter, r *http.Request) {
	qp := api.NewQueryParams(r.URL)
	_ = qp.GetAll("titles")
	_ = qp.Limit()
	_ = qp.One("custom")
	w.WriteHeader(http.StatusOK)
}

func passedHelper(w http.ResponseWriter, r *http.Request) {
	qp := api.NewQueryParams(r.URL)
	api.ReadSearch(qp)
	w.WriteHeader(http.StatusOK)
}

func compositeLit(w http.ResponseWriter, r *http.Request) {
	qp := &api.QueryParams{Values: r.URL.Query()}
	_ = qp.Get("composite")
	_ = qp.Values["compositeIndex"]
	w.WriteHeader(http.StatusOK)
}

type searchOpts struct {
	RequestID string
	DebugIDs  []string
}

type person struct {
	AltNames  []string
	Titles    []string
	Gender    string
	BirthDate string
}

func litReads(w http.ResponseWriter, r *http.Request) {
	qp := api.NewQueryParams(r.URL)
	opts := searchOpts{
		RequestID: qp.Get("requestID"),
		DebugIDs:  strings.Split(qp.Get("debugSourceIDs"), ","),
	}
	p := person{
		AltNames: qp.GetAll("altNames"),
		Gender:   qp.Get("gender"),
	}
	ptr := &person{
		Titles:    qp.GetAll("titles"),
		BirthDate: qp.Get("birthDate"),
	}
	_ = opts
	_ = p
	_ = ptr
	w.WriteHeader(http.StatusOK)
}

type logChain struct{}

func (logChain) With(v string) logChain { return logChain{} }

func (logChain) Msg(v string) {}

func chainRecv(w http.ResponseWriter, r *http.Request) {
	qp := api.NewQueryParams(r.URL)
	logChain{}.With(qp.Get("chain")).Msg("ok")
	w.WriteHeader(http.StatusOK)
}

func mixedStr(w http.ResponseWriter, r *http.Request) {
	qp := api.NewQueryParams(r.URL)
	takeBoth(r, qp, "X-Not-Query")
	w.WriteHeader(http.StatusOK)
}

func takeBoth(r *http.Request, q *api.QueryParams, name string) {
	_ = r.Header.Get(name)
	_ = q.Get("mixedReal")
}

func litFunc(w http.ResponseWriter, r *http.Request) {
	qp := api.NewQueryParams(r.URL)
	_ = struct {
		Name string
		Hook func(http.ResponseWriter, *http.Request)
	}{
		Name: qp.Get("litHookQuery"),
		Hook: func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusCreated)
		},
	}
	w.WriteHeader(http.StatusOK)
}

func ctorErr(w http.ResponseWriter, r *http.Request) {
	qp, err := api.NewQueryParamsErr(r.URL)
	_ = err
	_ = qp.Get("fromErr")
	w.WriteHeader(http.StatusOK)
}

func ctorReq(w http.ResponseWriter, r *http.Request) {
	qp := api.NewQueryParamsReq(r)
	_ = qp.Get("fromReq")
	w.WriteHeader(http.StatusOK)
}

type factory struct{}

func (factory) New(u *url.URL) *api.QueryParams { return api.NewQueryParams(u) }

func ctorMethod(w http.ResponseWriter, r *http.Request) {
	qp := factory{}.New(r.URL)
	_ = qp.Get("fromMethod")
	w.WriteHeader(http.StatusOK)
}

func valuesField(w http.ResponseWriter, r *http.Request) {
	qp := api.NewQueryParams(r.URL)
	_ = qp.Values.Get("viaValues")
	_ = qp.Values["viaValuesIndex"]
	w.WriteHeader(http.StatusOK)
}

func aliasWrap(w http.ResponseWriter, r *http.Request) {
	qp := api.NewQueryParams(r.URL)
	alias := qp
	_ = alias.Get("aliased")
	w.WriteHeader(http.StatusOK)
}

func overwrite(w http.ResponseWriter, r *http.Request) {
	qp := api.NewQueryParams(r.URL)
	_ = qp.Get("kept")
	other, _ := url.Parse("https://example.com?dropped=1")
	qp = api.NewFromConfig(other)
	_ = qp.Get("dropped")
	w.WriteHeader(http.StatusOK)
}

type MapQuery map[string][]string

func (q MapQuery) Get(name string) string {
	if vs := q[name]; len(vs) > 0 {
		return vs[0]
	}
	return ""
}

func (q MapQuery) Has(name string) bool {
	_, ok := q[name]
	return ok
}

func mapQuery(w http.ResponseWriter, r *http.Request) {
	// Distinct named types are not assignable; go through the underlying map
	// so a defined map type still stays query-tracked after assignment.
	var raw map[string][]string = r.URL.Query()
	var mq MapQuery = raw
	_ = mq["mapDefined"]
	_ = mq.Get("mapGet")
	_ = mq.Has("mapHas")
	var mq2 MapQuery = MapQuery(r.URL.Query())
	_ = mq2["mapConv"]
	_ = mq2.Get("mapConvGet")
	q := r.URL.Query()
	_ = q.Get("plain")
	w.WriteHeader(http.StatusOK)
}

func negMap(w http.ResponseWriter, r *http.Request) {
	m := map[string][]string{"nope": {"1"}}
	_ = m["nope"]
	w.WriteHeader(http.StatusOK)
}

func negMapQuery(w http.ResponseWriter, r *http.Request) {
	var mq MapQuery = MapQuery{"ghost": {"1"}}
	_ = mq["ghost"]
	_ = mq.Get("ghostGet")
	_ = mq.Has("ghostHas")
	w.WriteHeader(http.StatusOK)
}

type bag struct{ m map[string]string }

func (b bag) Get(name string) string { return b.m[name] }

func (b bag) Has(name string) bool { _, ok := b.m[name]; return ok }

func negStruct(w http.ResponseWriter, r *http.Request) {
	_ = bag{m: map[string]string{"fake": "1"}}.Get("fake")
	_ = bag{}.Has("alsoFake")
	w.WriteHeader(http.StatusOK)
}

func negHeader(w http.ResponseWriter, r *http.Request) {
	_ = r.Header.Get("X-Request-Id")
	qp := api.NewQueryParams(r.URL)
	_ = qp.Get("realQuery")
	w.WriteHeader(http.StatusOK)
}

func negConfig(w http.ResponseWriter, r *http.Request) {
	u, _ := url.Parse("https://example.com?ghost=1")
	qp := api.NewFromConfig(u)
	_ = qp.Get("ghost")
	w.WriteHeader(http.StatusOK)
}
