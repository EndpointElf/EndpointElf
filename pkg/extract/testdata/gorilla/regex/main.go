package main

import (
	"net/http"

	"github.com/gorilla/mux"
)

func setup(r *mux.Router) {
	r.HandleFunc("/users/{id:[0-9]+}", getUser).Methods("GET")
	r.HandleFunc("/files/{path:.+}", getFile).Methods("GET")
	r.Path("/posts/{slug:[a-z0-9-]+}").Methods("GET").HandlerFunc(getPost)
	r.Methods("PUT").Path("/items/{id:[0-9]+}").HandlerFunc(putItem)
}

func getUser(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	_ = id
	w.WriteHeader(http.StatusOK)
}

func getFile(w http.ResponseWriter, r *http.Request) {
	_ = mux.Vars(r)["path"]
	w.WriteHeader(http.StatusOK)
}

func getPost(w http.ResponseWriter, r *http.Request) {
	_ = mux.Vars(r)["slug"]
	w.WriteHeader(http.StatusOK)
}

func putItem(w http.ResponseWriter, r *http.Request) {
	_ = mux.Vars(r)["id"]
	w.WriteHeader(http.StatusNoContent)
}
