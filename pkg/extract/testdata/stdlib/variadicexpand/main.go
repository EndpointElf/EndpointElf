package main

import "net/http"

func main() {
	start(":8080", []http.Handler{http.HandlerFunc(root)}...)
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
