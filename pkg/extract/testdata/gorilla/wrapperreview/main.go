package main

import (
	"net/http"

	"github.com/EndpointElf/EndpointElf/pkg/extract/testdata/gorilla/wrapperreview/dual"
	"github.com/gorilla/mux"
)

func ok(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}

func created(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusCreated)
}

func tagged(r *mux.Router, path string, h http.HandlerFunc, tags []string, methods []string) {
	r.HandleFunc(path, h).Methods(methods...)
}

func chained(r *mux.Router, path string, first, last http.HandlerFunc) {
	r.HandleFunc(path, first).Path("/{id}").HandlerFunc(last)
}

func pathThen(r *mux.Router, path string, h http.HandlerFunc) {
	r.Path(path).HandlerFunc(h)
}

func innerPrefixed(r *mux.Router, path string, h http.HandlerFunc) {
	r.PathPrefix("/inner").Subrouter().HandleFunc(path, h)
}

func main() {
	r := mux.NewRouter()

	tagged(r, "/tagged", created, []string{"admin"}, []string{"POST"})
	tagged(r, "/tagged-get-label", created, []string{"GET"}, []string{"POST"})

	chained(r, "/users", ok, created)
	pathThen(r, "/plain", ok)

	a := r.PathPrefix("/a").Subrouter()
	b := r.PathPrefix("/b").Subrouter()
	innerPrefixed(a, "/x", ok)
	innerPrefixed(b, "/y", ok)

	api := mux.NewRouter().PathPrefix("/api").Subrouter()
	v2 := mux.NewRouter().PathPrefix("/v2").Subrouter()
	dual.Dual(api, v2, "/x", ok)

	r.HandleFunc("/direct", ok).Methods("GET")
}
