package main

import (
	"net/http"

	"github.com/go-chi/chi/v5/middleware"
)

func main() {
	mux := http.NewServeMux()
	mux.Handle("/logged", middleware.Logger(http.HandlerFunc(logged)))
	http.HandleFunc("/ping", ping)
}

func logged(http.ResponseWriter, *http.Request) {}

func ping(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}
