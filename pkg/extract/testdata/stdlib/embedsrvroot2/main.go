package main

import "net/http"

type S struct{ *http.Server }

func main() {
	s := &S{&http.Server{Addr: ":8080"}}
	s.Handler = http.HandlerFunc(root)
	s.ListenAndServe()
}

func root(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/ping" {
		w.WriteHeader(http.StatusOK)
		return
	}
	w.WriteHeader(http.StatusNotFound)
}
