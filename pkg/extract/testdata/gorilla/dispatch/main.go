package main

import (
	"net/http"

	"github.com/gorilla/mux"
)

func main() {
	r := mux.NewRouter()
	r.PathPrefix("/").HandlerFunc(dispatch)
	http.ListenAndServe(":8080", r)
}

func dispatch(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet && r.URL.Path == "/v1/health" {
		w.WriteHeader(http.StatusOK)
	} else if r.Method == http.MethodPost && r.URL.Path == "/v1/users" {
		w.WriteHeader(http.StatusCreated)
	} else {
		http.NotFound(w, r)
	}
}
