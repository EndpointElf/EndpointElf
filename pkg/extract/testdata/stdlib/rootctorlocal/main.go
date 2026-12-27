package main

import "net/http"

func main() {
	go http.ListenAndServe(":8081", makeOverwriteHandler())
	http.ListenAndServe(":8080", log(makeHandler()))
}

func makeHandler() http.Handler {
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ping" {
			w.WriteHeader(http.StatusOK)
		}
	})
	return h
}

func makeOverwriteHandler() http.Handler {
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/unused" {
			w.WriteHeader(http.StatusOK)
		}
	})
	h = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/actual" {
			w.WriteHeader(http.StatusOK)
		}
	})
	return h
}

func log(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/logged" {
			w.WriteHeader(http.StatusNoContent)
		}
		next.ServeHTTP(w, r)
	})
}
