package main

import "net/http"

type config struct {
	Handler http.Handler
}

func main() {
	ignored := config{Handler: http.HandlerFunc(ignoredRoot)}
	_ = ignored
	cfg := config{Handler: http.HandlerFunc(root)}
	http.ListenAndServe(":8080", cfg.Handler)

	cfg2 := config{}
	cfg2.Handler = http.HandlerFunc(assigned)
	http.ListenAndServe(":8081", cfg2.Handler)
}

func root(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/ping" {
		w.WriteHeader(http.StatusOK)
		return
	}
	w.WriteHeader(http.StatusNotFound)
}

func assigned(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/assigned" {
		w.WriteHeader(http.StatusOK)
		return
	}
	w.WriteHeader(http.StatusNotFound)
}

func ignoredRoot(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/ignored" {
		w.WriteHeader(http.StatusOK)
		return
	}
	w.WriteHeader(http.StatusNotFound)
}
