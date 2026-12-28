package main

import "net/http"

type Svc interface {
	Serve(w http.ResponseWriter, r *http.Request)
}

type public struct{}

func (public) Serve(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}

type secret struct{}

func (secret) Serve(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") == "" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func NewSvc() Svc {
	_ = func() Svc {
		return secret{}
	}
	return public{}
}

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /pub", NewSvc().Serve)
	http.ListenAndServe(":8080", mux)
}
