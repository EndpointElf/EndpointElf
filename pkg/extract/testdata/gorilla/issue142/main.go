package main

import (
	"encoding/json"
	"net/http"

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
	add := func(p string) { r.HandleFunc(p, h).Methods("GET") }
	add("/inferred")
	var typed func(string) = func(p string) { r.HandleFunc(p, h).Methods("GET") }
	typed("/typed")
	type pathFn func(string)
	var aliased pathFn = func(p string) { r.HandleFunc(p, h).Methods("GET") }
	aliased("/aliased")
	_ = http.ListenAndServe(":8080", r)
}
