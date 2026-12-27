package main

import "net/http"

func main() {
	hs := []http.Handler{http.HandlerFunc(root)}
	start(":8080", hs...)
}

func start(addr string, hs ...http.Handler) {
	http.ListenAndServe(addr, hs[0])
}

func root(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/ping" {
		w.WriteHeader(http.StatusOK)
		return
	}
	w.WriteHeader(http.StatusNotFound)
}
