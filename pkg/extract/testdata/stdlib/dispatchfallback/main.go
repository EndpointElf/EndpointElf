package main

import (
	"net/http"
)

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("/drop/", drop404)
	mux.HandleFunc("/keep/", keep200)
	http.ListenAndServe(":8080", mux)
}

func drop404(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/drop/ping" {
		w.WriteHeader(http.StatusOK)
		return
	}
	http.NotFound(w, r)
}

func keep200(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/keep/ping" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.WriteHeader(http.StatusOK)
}
