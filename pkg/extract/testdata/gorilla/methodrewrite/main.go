package main

import (
	"net/http"

	"github.com/gorilla/mux"
)

func rewrite(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Method = http.MethodPost
		next.ServeHTTP(w, r)
	})
}

func rewriteAfter(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r)
		r.Method = http.MethodPost
	})
}

func rewriteAfterIdent(next http.Handler) http.Handler {
	n := next.ServeHTTP
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n(w, r)
		r.Method = http.MethodPost
	})
}

func passthrough(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r)
	})
}

func gate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.Header.Get("X-Payment") == "" {
			w.WriteHeader(http.StatusPaymentRequired)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func audit(w http.ResponseWriter, r *http.Request) {}

func rewriteAfterAudit(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		audit(w, r)
		r.Method = http.MethodPost
		next.ServeHTTP(w, r)
	})
}

func ok(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}

func main() {
	r := mux.NewRouter()
	a := r.PathPrefix("/a").Subrouter()
	a.Use(rewrite, gate)
	a.HandleFunc("/x", ok).Methods("GET")

	b := r.PathPrefix("/b").Subrouter()
	b.Use(passthrough, gate)
	b.HandleFunc("/x", ok).Methods("GET")

	c := r.PathPrefix("/c").Subrouter()
	c.Use(rewriteAfter, gate)
	c.HandleFunc("/x", ok).Methods("GET")

	d := r.PathPrefix("/d").Subrouter()
	d.Use(rewriteAfterIdent, gate)
	d.HandleFunc("/x", ok).Methods("GET")

	e := r.PathPrefix("/e").Subrouter()
	e.Use(rewriteAfterAudit, gate)
	e.HandleFunc("/x", ok).Methods("GET")

	http.ListenAndServe(":8080", r)
}
