package main

import (
	"net/http"
)

func ok(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}

func wrap(mux *http.ServeMux, path string, h http.HandlerFunc) {
	mux.HandleFunc(path, h)
}

func main() {
	m := http.NewServeMux()
	wrap(m, "/wrapped", ok)
	http.ListenAndServe(":8080", m)

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ping" {
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	})
	_ = &http.Server{Addr: ":8081", Handler: handler}
}
