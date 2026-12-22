package main

import (
	"net/http"
	"net/url"

	"github.com/EndpointElf/EndpointElf/pkg/extract/testdata/stdlib/querywrap/api"
)

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /f1", f1)
	mux.HandleFunc("GET /f2", f2)
	mux.HandleFunc("GET /f3", f3)
	mux.HandleFunc("GET /f4", f4)
	mux.HandleFunc("GET /f5", f5)
	mux.HandleFunc("GET /f6", f6)
	mux.HandleFunc("GET /f7", f7)
	mux.HandleFunc("GET /f8", f8)
	mux.HandleFunc("GET /f9", f9)
	mux.HandleFunc("GET /imported", importedFixed)
	mux.HandleFunc("GET /field-swap", fieldSwap)
	mux.HandleFunc("GET /name-swap", nameSwap)
	mux.HandleFunc("GET /ident-swap", identSwap)
	http.ListenAndServe(":8080", mux)
}

type QP struct{ url.Values }

func (q QP) Get(name string) string {
	if v := q.Values.Get(name); v != "" {
		return v
	}
	return q.Values.Get("fallback")
}

func f1(w http.ResponseWriter, r *http.Request) {
	q := QP{Values: r.URL.Query()}
	_ = q.Get("primary")
}

func f2(w http.ResponseWriter, r *http.Request) {
	var q interface{ Get(string) string } = r.URL.Query()
	_ = q.Get("search")
}

func f3(w http.ResponseWriter, r *http.Request) {
	qp := QP{Values: r.URL.Query()}
	qp.Values = url.Values{"fixed3": {"1"}}
	_ = qp.Get("fixed3")

	qp2 := QP{Values: url.Values{}}
	qp2.Values = r.URL.Query()
	_ = qp2.Get("restored3")

	qp3 := QP{Values: r.URL.Query()}
	n := 0
	qp3.Values, n = url.Values{"multi3": {"1"}}, 1
	_ = n
	_ = qp3.Get("multi3")
}

func readTwo(q url.Values, a, b string) {
	_ = q.Get(a)
	_ = q.Get(b)
}

func f4(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	readTwo(q, "aS", "b")
	readTwo(q, "a", "Sb")
}

type W5 struct {
	url.Values
	Source *url.URL
}

func f5(w http.ResponseWriter, r *http.Request) {
	q := W5{Values: url.Values{"ghost5": {"1"}}, Source: r.URL}
	_ = q.Get("ghost5")
}

func newFixed(u *url.URL) *QP {
	return &QP{Values: url.Values{"ghost6": {"1"}}}
}

func f6(w http.ResponseWriter, r *http.Request) {
	qp := newFixed(r.URL)
	_ = qp.Get("ghost6")
}

type V = url.Values

type W7 struct{ V }

func f7(w http.ResponseWriter, r *http.Request) {
	q := W7{V: r.URL.Query()}
	_ = q.V["aliasIndex"]
}

func readRebind(q url.Values, name string, dynamic string) {
	name = dynamic
	_ = q.Get(name)
}

func f8(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	readRebind(q, "old", r.Method)
}

func next9(q url.Values, name string) {
	_ = q.Get(name)
}

func read9(q url.Values, name string) {
	next9(q, name)
}

func f9(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	read9(q, "search")
}

func importedFixed(w http.ResponseWriter, r *http.Request) {
	qp := api.NewFixedQueryParams(r.URL)
	_ = qp.Get("importedGhost")
	qp2 := api.NewQueryParams(r.URL)
	_ = qp2.Get("importedReal")
}

func fieldSwap(w http.ResponseWriter, r *http.Request) {
	a := QP{Values: url.Values{}}
	b := QP{Values: r.URL.Query()}
	a.Values, b.Values = b.Values, a.Values
	_ = b.Get("fixed")
	_ = a.Get("swapped")
}

func readNameSwap(q url.Values, name, other string) {
	other, name = name, other
	_ = q.Get(name)
}

func nameSwap(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	readNameSwap(q, "old", "new")
}

func identSwap(w http.ResponseWriter, r *http.Request) {
	a := QP{Values: url.Values{}}
	b := QP{Values: r.URL.Query()}
	a, b = b, a
	_ = b.Get("identFixed")
	_ = a.Get("identSwapped")
}
