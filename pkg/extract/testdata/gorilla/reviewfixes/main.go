package main

import (
	"net/http"

	"github.com/gorilla/mux"
)

func main() {
	r := mux.NewRouter()

	r.PathPrefix("/p1").Subrouter().
		PathPrefix("/p2").Subrouter().
		PathPrefix("/p3").Subrouter().
		PathPrefix("/p4").Subrouter().
		PathPrefix("/p5").Subrouter().
		PathPrefix("/p6").Subrouter().
		PathPrefix("/p7").Subrouter().
		PathPrefix("/p8").Subrouter().
		PathPrefix("/p9").Subrouter().
		PathPrefix("/p10").Subrouter().
		PathPrefix("/p11").Subrouter().
		PathPrefix("/p12").Subrouter().
		PathPrefix("/p13").Subrouter().
		PathPrefix("/p14").Subrouter().
		PathPrefix("/p15").Subrouter().
		PathPrefix("/p16").Subrouter().
		HandleFunc("/leaf", leaf).Methods("GET")

	rec := build(4)
	rec.HandleFunc("/ok", leaf).Methods("GET")

	sub := r.PathPrefix("/api").Subrouter()
	sub.Use(auth())
	sub.NewRoute().Path("/users").HandlerFunc(users).Methods("GET")

	r.Use(auth(), audit())
	r.HandleFunc("/both", leaf).Methods("GET")

	r.HandleFunc("/shadow/{id}", shadow).Methods("GET")
	r.HandleFunc("/reassign/{id}", reassign).Methods("GET")
	r.HandleFunc("/local", localVars).Methods("GET")

	a, b := routers(r)
	a.HandleFunc("/a", leaf).Methods("GET")
	b.HandleFunc("/b", leaf).Methods("GET")

	v1 := r.PathPrefix("/v1").Subrouter()
	legacy := r.PathPrefix("/legacy").Subrouter()
	outer(v1)
	outer(legacy)

	v1sub := r.PathPrefix("/hv1").Subrouter()
	Handle(v1sub)
}

func build(n int) *mux.Router {
	if n == 0 {
		return mux.NewRouter()
	}
	return build(n - 1).StrictSlash(true)
}

func routers(r *mux.Router) (*mux.Router, *mux.Router) {
	return r.PathPrefix("/rv1").Subrouter(), r.PathPrefix("/rv2").Subrouter()
}

func outer(r *mux.Router) {
	alias := r
	inner(alias)
}

func inner(r *mux.Router) {
	r.HandleFunc("/users", users).Methods("GET")
}

func Handle(r *mux.Router) {
	r.HandleFunc("/users", users).Methods("GET")
}

func auth() mux.MiddlewareFunc {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") == "" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func audit() mux.MiddlewareFunc {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("X-Audit") == "" {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func users(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) }
func leaf(w http.ResponseWriter, r *http.Request)  { w.WriteHeader(http.StatusNoContent) }

func shadow(w http.ResponseWriter, r *http.Request) {
	m := mux.Vars(r)
	_ = m["id"]
	{
		m := map[string]string{"leak": "x"}
		_ = m["leak"]
	}
	w.WriteHeader(http.StatusOK)
}

func reassign(w http.ResponseWriter, r *http.Request) {
	m := mux.Vars(r)
	_ = m["id"]
	m = map[string]string{"leak": "x"}
	_ = m["leak"]
	w.WriteHeader(http.StatusOK)
}

func localVars(w http.ResponseWriter, r *http.Request) {
	Vars := func(r *http.Request) map[string]string {
		return map[string]string{"fake": "x"}
	}
	_ = Vars(r)["fake"]
	w.WriteHeader(http.StatusOK)
}
