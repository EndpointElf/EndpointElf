package main

import (
	"net/http"

	"github.com/gorilla/mux"
)

func ok(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}

func registerTenants(api *mux.Router) {
	rt := api.PathPrefix("/base/")
	rt.Path("/tail/").HandlerFunc(ok).Methods("GET")
	split := api.Path("/split/")
	split.Path("")
	split.HandlerFunc(ok).Methods("POST")
}

func main() {
	r := mux.NewRouter()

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

	register(r.Path("/accounts/"))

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
	registerTenants(tenants)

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
}

func register(rt *mux.Route) {
	rt.HandlerFunc(ok).Methods("GET")
}
