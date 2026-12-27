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

	http.ListenAndServe(":8080", r)
}
