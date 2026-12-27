package main

import "net/http"

func main() {
	base := http.HandlerFunc(root)
	h := base
	a1 := h
	a2 := a1
	a3 := a2
	a4 := a3
	a5 := a4
	a6 := a5
	http.ListenAndServe(":8080", choose(h, a6))
}

func choose(a, b http.Handler) http.Handler {
	return b
}

func root(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/ping" {
		w.WriteHeader(http.StatusOK)
		return
	}
	w.WriteHeader(http.StatusNotFound)
}
