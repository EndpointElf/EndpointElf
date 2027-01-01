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
	register(r.Path("/helper/"))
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
}

func holdIssue137(rt *mux.Route) { _ = rt }

func register(rt *mux.Route) {
	rt.HandlerFunc(ok).Methods("GET")
}
