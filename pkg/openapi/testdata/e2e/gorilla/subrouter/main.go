package main

import (
	"encoding/json"
	"net/http"

	"github.com/gorilla/mux"
)

type User struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func main() {
	r := mux.NewRouter()
	api := r.PathPrefix("/api").Subrouter()
	api.Methods("GET").Path("/users").HandlerFunc(listUsers)
	api.Methods("GET").Path("/users/{id}").HandlerFunc(getUser)

	v1 := r.PathPrefix("/v1").Subrouter()
	nested := v1.PathPrefix("/admin").Subrouter()
	nested.Methods("DELETE").Path("/users/{id}").HandlerFunc(deleteUser)
}

func listUsers(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("q")
	_ = q
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode([]User{{ID: "1", Name: "Ada"}})
}

func getUser(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(User{ID: id, Name: "Ada"})
}

func deleteUser(w http.ResponseWriter, r *http.Request) {
	_ = mux.Vars(r)["id"]
	w.WriteHeader(http.StatusNoContent)
}
