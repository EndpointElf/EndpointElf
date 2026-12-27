package main

import "net/http"

func main() {
	http.ListenAndServe(":8080", http.HandlerFunc(root))
}

var fallback = http.NotFoundHandler()

func root(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/ping" {
		w.WriteHeader(http.StatusOK)
		return
	}
	fallback.ServeHTTP(w, r)
}
