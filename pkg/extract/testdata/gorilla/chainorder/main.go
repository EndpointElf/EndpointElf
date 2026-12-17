package main

import "net/http"

import "github.com/gorilla/mux"

func setup(r *mux.Router) {
	r.HandleFunc("/items", items).Methods("POST")

	r.HandleFunc("/items/{id}", item).Methods(http.MethodGet, http.MethodPut)

	r.HandleFunc("/secure", secure).Headers("X-Token", "").Methods("POST")

	r.HandleFunc("/search", search).Queries("q", "{q}").Methods("GET")

	api := r.PathPrefix("/api")
	api.Path("/users/{id}").Methods("DELETE").HandlerFunc(delUser)

	v1 := r.PathPrefix("/v1")
	v1.Subrouter().HandleFunc("/health", health).Methods("GET")

	accounts := r.PathPrefix("/api").Path("/accounts/{id}")
	accounts.Methods("PUT").HandlerFunc(putAccount)

	r.Path("/api").Path("/widgets").Methods("GET").HandlerFunc(widgets)

	r.Path("/left").Methods("PATCH").Path("/right").HandlerFunc(split)

	(r.HandleFunc("/wrapped", wrapped)).Methods("OPTIONS")
}

func items(w http.ResponseWriter, r *http.Request)   { w.WriteHeader(http.StatusCreated) }
func item(w http.ResponseWriter, r *http.Request)    { w.WriteHeader(http.StatusOK) }
func secure(w http.ResponseWriter, r *http.Request)  { w.WriteHeader(http.StatusOK) }
func search(w http.ResponseWriter, r *http.Request)  { w.WriteHeader(http.StatusOK) }
func delUser(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) }
func health(w http.ResponseWriter, r *http.Request)  { w.WriteHeader(http.StatusOK) }
func putAccount(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}
func widgets(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) }
func split(w http.ResponseWriter, r *http.Request)   { w.WriteHeader(http.StatusOK) }
func wrapped(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) }
