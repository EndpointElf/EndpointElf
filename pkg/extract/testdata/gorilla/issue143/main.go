package main

import (
	"encoding/json"
	"net/http"

	"github.com/gorilla/mux"
)

type Widget struct {
	Name string `json:"name"`
}

type Route struct {
	Method  string
	Path    string
	Handler http.HandlerFunc
}

func get(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(Widget{})
}

func nocontent(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}

func auth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

var routes = []Route{
	{Method: http.MethodGet, Path: "/widgets", Handler: get},
	{Method: "POST", Path: "/gadgets", Handler: nocontent},
}

func main() {
	r := mux.NewRouter()
	api := r.PathPrefix("/api").Subrouter()
	api.Use(auth)
	for _, rt := range routes {
		api.HandleFunc(rt.Path, rt.Handler).Methods(rt.Method)
	}
	http.ListenAndServe(":8080", r)
}
