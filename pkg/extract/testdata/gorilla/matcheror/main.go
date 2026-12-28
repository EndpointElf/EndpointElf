package main

import (
	"net/http"
	"strings"

	"github.com/gorilla/mux"
)

func eitherAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		if strings.HasPrefix(auth, "Bearer ") {
			next.ServeHTTP(w, r)
			return
		}
		if _, _, ok := r.BasicAuth(); ok {
			next.ServeHTTP(w, r)
			return
		}
		w.WriteHeader(http.StatusUnauthorized)
	})
}

func ok(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}

func main() {
	r := mux.NewRouter()
	r.Use(eitherAuth)
	r.Path("/items/{id}").Headers("X-API-Key", "").Methods("GET").HandlerFunc(ok)
	http.ListenAndServe(":8080", r)
}
