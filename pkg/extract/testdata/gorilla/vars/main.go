package main

import (
	"fmt"
	"net/http"

	"github.com/gorilla/mux"
)

func setup(r *mux.Router) {
	r.HandleFunc("/direct/{id}", direct).Methods("GET")
	r.HandleFunc("/assigned/{id}", assigned).Methods("GET")
	r.HandleFunc("/mapped/{id}", mapped).Methods("GET")
	r.HandleFunc("/multi/{id}/{slug}", multi).Methods("GET")
	r.HandleFunc("/helper/{id}", viaHelper).Methods("GET")
}

func direct(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	w.WriteHeader(http.StatusOK)
	fmt.Fprint(w, id)
}

func assigned(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	id := vars["id"]
	w.WriteHeader(http.StatusOK)
	fmt.Fprint(w, id)
}

func mapped(w http.ResponseWriter, r *http.Request) {
	m := mux.Vars(r)
	id := m["id"]
	w.WriteHeader(http.StatusOK)
	fmt.Fprint(w, id)
}

func multi(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	id := vars["id"]
	slug := vars["slug"]
	w.WriteHeader(http.StatusOK)
	fmt.Fprintf(w, "%s/%s", id, slug)
}

func viaHelper(w http.ResponseWriter, r *http.Request) {
	id := pathID(r)
	w.WriteHeader(http.StatusOK)
	fmt.Fprint(w, id)
}

func pathID(r *http.Request) string {
	return mux.Vars(r)["id"]
}
