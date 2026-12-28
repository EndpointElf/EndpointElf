package main

import (
	"net/http"
	"strings"

	"github.com/gorilla/mux"
)

func ok(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") == "" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func either(w http.ResponseWriter, r *http.Request) {
	auth := r.Header.Get("Authorization")
	if strings.HasPrefix(auth, "Bearer ") {
		w.WriteHeader(http.StatusOK)
		return
	}
	if _, _, ok := r.BasicAuth(); ok {
		w.WriteHeader(http.StatusOK)
		return
	}
	w.WriteHeader(http.StatusUnauthorized)
}

func main() {
	r := mux.NewRouter()
	r.Path("/bearer").HeadersRegexp("Authorization", "^Bearer ").Methods("GET").HandlerFunc(ok)
	r.Path("/either").Headers("Authorization", "").Methods("GET").HandlerFunc(either)
	http.ListenAndServe(":8080", r)
}
