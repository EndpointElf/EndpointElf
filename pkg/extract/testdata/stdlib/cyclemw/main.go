package main

import "net/http"

type A struct {
	mw func(http.Handler) http.Handler
}

type B struct {
	mw func(http.Handler) http.Handler
}

type server struct {
	a *A
}

func (s *server) handle(w http.ResponseWriter, r *http.Request) {
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	s.a.mw(inner).ServeHTTP(w, r)
}

func main() {
	a := &A{}
	b := &B{}
	a.mw = b.mw
	b.mw = a.mw
	s := &server{a: a}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /cycle", s.handle)
	http.ListenAndServe(":8080", mux)
}
