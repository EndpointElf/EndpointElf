package main

import (
	"net/http"
	"os"

	"github.com/gorilla/mux"
)

func main() {
	r := mux.NewRouter()

	// HTTP Methods
	r.Methods("OPTIONS").Handler(http.HandlerFunc(ok)) // CORS pre-flight handler
	r.Methods("GET").Path("/ping").HandlerFunc(ok)

	r.Path("/").Methods("GET").HandlerFunc(ok)
	r.HandleFunc("/", ok).Methods("PUT")
	r.Path("/preflight").Methods("OPTIONS").HandlerFunc(ok)

	sub := r.PathPrefix("/api").Subrouter()
	sub.Methods("OPTIONS").Handler(http.HandlerFunc(ok))
	sub.Handle("/x", http.HandlerFunc(ok))
	sub.PathPrefix("/y").Handler(http.HandlerFunc(ok))
	sub.Path("/z").Methods("GET").HandlerFunc(ok)

	rt := r.Path("/split")
	rt.Methods("GET").HandlerFunc(ok)

	register(r.PathPrefix("/v1").Subrouter())

	r.PathPrefix("/chain").Subrouter().Methods("OPTIONS").Handler(http.HandlerFunc(ok))
	r.NewRoute().HandlerFunc(ok)

	api := r.PathPrefix("/prefix-route")
	api.Handler(http.HandlerFunc(ok))

	r.Path(os.Getenv("DYNAMIC")).HandlerFunc(ok)

	dyn := r.Path(os.Getenv("DYN"))
	dyn.Methods("GET").HandlerFunc(ok)

	q := r.NewRoute()
	q.PathPrefix("/q")
	q.HandlerFunc(ok)

	// Helper receives *mux.Route values that already have Path/PathPrefix.
	// The parameter has no initializer; extraRouters binds each call site.
	routeHandler(r.Path("/rh").Methods("GET"))
	routeHandler(r.PathPrefix("/rhp"))
	routeHandler(sub.Path("/rh-sub"))
	routeHandler(r.NewRoute()) // path-less extraRouter; omit PUT /

	held := r.PathPrefix("/held").Subrouter()
	attachHeld(held.NewRoute())
	heldRt := held.NewRoute()
	heldRt.PathPrefix("/")
	heldRt.PathPrefix("")
	attachHeld(heldRt)

	mut := r.NewRoute()
	mut.Path("/reassign")
	mut.Methods("POST").HandlerFunc(ok)

	var rv *mux.Route
	rv = r.Path("/varassign")
	rv.HandlerFunc(ok)

	// Path/PathPrefix in the same chain as HandlerFunc must not join twice.
	chainRt := r.NewRoute()
	chainRt.Path("/chain").HandlerFunc(ok)

	pfxRt := r.NewRoute()
	pfxRt.PathPrefix("/pfx").HandlerFunc(ok)

	savedRt := r.NewRoute()
	saved := savedRt.Path("/saved")
	saved.HandlerFunc(ok)

	aliasRt := r.NewRoute()
	alias := aliasRt.Path("/alias")
	_ = alias
	aliasRt.HandlerFunc(ok)

	bareRt := r.NewRoute()
	bareRt.Path("/bare")
	bareRt.HandlerFunc(ok)

	baseOther := r.PathPrefix("/other")
	otherTail := baseOther.Path("/tail/")
	_ = otherTail
	baseOther.HandlerFunc(ok)

	linkRt := r.PathPrefix("/link")
	linkEnd := linkRt.PathPrefix("/mid").Path("/end")
	_ = linkEnd
	linkRt.HandlerFunc(ok)

	var declRt = r.NewRoute()
	var declAlias = declRt.Path("/decl/")
	_ = declAlias
	declRt.HandlerFunc(ok)

	argRt := r.NewRoute()
	holdPathless(argRt.Path("/via-arg"))
	argRt.HandlerFunc(ok)

	subRt := sub.NewRoute()
	subRt.Path("/subchain").HandlerFunc(ok)

	r.Path("/named").Name("named-route").Methods("GET").HandlerFunc(ok)
	r.HandleFunc("/after", ok).Methods("GET")
}

func register(r *mux.Router) {
	r.Methods("OPTIONS").Handler(http.HandlerFunc(ok))
	r.HandleFunc("/users", ok).Methods("GET")
}

func routeHandler(rt *mux.Route) {
	rt.Methods("PUT").HandlerFunc(ok)
}

func attachHeld(rt *mux.Route) {
	rt.Methods("PUT").HandlerFunc(ok)
}

func holdPathless(rt *mux.Route) { _ = rt }

func ok(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}
