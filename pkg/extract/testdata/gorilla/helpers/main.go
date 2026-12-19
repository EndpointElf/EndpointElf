package main

import (
	"net/http"

	"github.com/gorilla/mux"
)

func main() {
	r := mux.NewRouter()
	r.StrictSlash(true)

	registerRoutes(r.PathPrefix("/v1").Subrouter())
	registerRoutes(r.PathPrefix("/legacy").Subrouter())

	api := newAPIRouter(r)
	api.HandleFunc("/status", status).Methods("GET")

	v2 := r.PathPrefix("/v2").Subrouter().StrictSlash(true)
	nested := v2.PathPrefix("/admin").Subrouter()
	nested.HandleFunc("/stats", stats).Methods("GET")

	strict := r.PathPrefix("/strict").Subrouter().StrictSlash(true)
	strict.HandleFunc("/ping", ping).Methods("GET")
}

func registerRoutes(r *mux.Router) {
	r.HandleFunc("/users", listUsers).Methods("GET")
	r.HandleFunc("/users/{id}", getUser).Methods("GET")
}

func newAPIRouter(r *mux.Router) *mux.Router {
	return r.PathPrefix("/api").Subrouter()
}

func listUsers(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) }
func getUser(w http.ResponseWriter, r *http.Request)   { w.WriteHeader(http.StatusOK) }
func status(w http.ResponseWriter, r *http.Request)    { w.WriteHeader(http.StatusOK) }
func stats(w http.ResponseWriter, r *http.Request)     { w.WriteHeader(http.StatusOK) }
func ping(w http.ResponseWriter, r *http.Request)      { w.WriteHeader(http.StatusNoContent) }
