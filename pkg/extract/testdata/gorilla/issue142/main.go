package main

import (
	"encoding/json"
	"net/http"
	"os"

	"github.com/gorilla/mux"
)

type Widget struct{ Name string }

func h(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(Widget{})
}

func named(m *mux.Router, p string) {
	func() { m.HandleFunc(p, h).Methods("GET") }()
}

func named2(m *mux.Router, p string) {
	inner := func() { m.HandleFunc(p, h).Methods("POST") }
	inner()
}

func outer(m *mux.Router, prefix string) {
	add := func(p string) { m.HandleFunc(prefix+p, h).Methods("GET") }
	add("/outer")
}

func collideOuter(other *mux.Router, p string) { collideInner(other, p) }

func collideInner(m *mux.Router, p string) {
	other := m.PathPrefix("/inner").Subrouter()
	other.HandleFunc(p, h).Methods("GET")
}

func namedSub(m *mux.Router, p string) {
	sub := m.PathPrefix("/namedsub").Subrouter()
	sub.HandleFunc(p, h).Methods("GET")
}

func childMW(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Child") == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func namedChildMW(m *mux.Router, p string) {
	sub := m.PathPrefix("/namedmw").Subrouter()
	sub.Use(childMW)
	sub.HandleFunc(p, h).Methods("GET")
}

func main() {
	r := mux.NewRouter()
	a := r.PathPrefix("/a").Subrouter()
	b := r.PathPrefix("/b").Subrouter()
	captured := func(p string) { a.HandleFunc(p, h).Methods("GET") }
	captured("/captured")
	pass := func(m *mux.Router, p string, fn http.HandlerFunc) { m.HandleFunc(p, fn).Methods("PUT") }
	pass(a, "/param", h)
	pass(b, "/param", h)
	named(r, "/named")
	named2(r, "/named2")
	outer(b, "/prefix")
	nested := func(p string) { captured(p) }
	nested("/nested")
	collideOuter(r, "/x")
	addSub := func(m *mux.Router, p string) {
		sub := m.PathPrefix("/inner").Subrouter()
		sub.HandleFunc(p, h).Methods("GET")
	}
	addSub(a, "/x")
	addSub(b, "/y")
	namedSub(a, "/n")
	namedSub(b, "/n")
	namedChildMW(a, "/x")
	addMW := func(m *mux.Router, p string) {
		sub := m.PathPrefix("/closuremw").Subrouter()
		sub.Use(childMW)
		sub.HandleFunc(p, h).Methods("GET")
	}
	addMW(a, "/y")
	addMW(b, "/y")
	outerCap := func(m *mux.Router) {
		add := func(p string) {
			sub := m.PathPrefix("/cap").Subrouter()
			sub.HandleFunc(p, h).Methods("GET")
		}
		add("/z")
	}
	outerCap(a)
	dyn := func(m *mux.Router, p string) {
		m.PathPrefix("/chain").Subrouter().HandleFunc(p, h).Methods("GET")
		sub := m.PathPrefix(os.Getenv("PREFIX")).Subrouter()
		sub.HandleFunc(p+"-dynamic", h).Methods("GET")
		sub2 := sub.PathPrefix("/deep").Subrouter()
		sub2.HandleFunc(p, h).Methods("POST")
	}
	dyn(a, "/one")
	dyn(r.PathPrefix("/b").Subrouter(), "/two")
	add := func(p string) { r.HandleFunc(p, h).Methods("GET") }
	add("/inferred")
	var typed func(string) = func(p string) { r.HandleFunc(p, h).Methods("GET") }
	typed("/typed")
	type pathFn func(string)
	var aliased pathFn = func(p string) { r.HandleFunc(p, h).Methods("GET") }
	aliased("/aliased")
	_ = http.ListenAndServe(":8080", r)
}
