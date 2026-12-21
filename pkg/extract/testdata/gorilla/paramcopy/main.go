package main

import (
	"net/http"

	"github.com/gorilla/mux"
)

func main() {
	r := mux.NewRouter()
	r.HandleFunc("/{a}/{b}/{c}", handler).Methods("GET", "POST")
	http.ListenAndServe(":8080", r)
}

func handler(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		_ = r.URL.Query().Get("fromGet")
		w.WriteHeader(http.StatusOK)
	case http.MethodPost:
		_ = r.URL.Query().Get("fromPost")
		w.WriteHeader(http.StatusCreated)
	}
}
