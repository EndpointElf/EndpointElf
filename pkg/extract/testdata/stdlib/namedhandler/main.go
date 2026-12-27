package main

import "net/http"

type Handler struct{}

func main() {
	start(Handler{})
}

func start(cfg Handler) {
	http.ListenAndServe(":8080", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ping" {
			w.WriteHeader(200)
			return
		}
		w.WriteHeader(404)
	}))
}
