package main

import "net/http"

func main() {
	start := func(h http.Handler) {
		http.ListenAndServe(":8080", h)
	}
	start(http.HandlerFunc(root))
}

func root(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/ping" {
		w.WriteHeader(http.StatusOK)
		return
	}
	w.WriteHeader(http.StatusNotFound)
}
