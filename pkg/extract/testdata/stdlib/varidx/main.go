package main

import "net/http"

func main() {
	start(http.HandlerFunc(decoy), http.HandlerFunc(root))
}

func start(hs ...http.Handler) {
	http.ListenAndServe(":8080", choose(hs[0], hs[1]))
}

func choose(a, b http.Handler) http.Handler { return b }

func decoy(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }

func root(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/ping" {
		w.WriteHeader(200)
		return
	}
	w.WriteHeader(404)
}
