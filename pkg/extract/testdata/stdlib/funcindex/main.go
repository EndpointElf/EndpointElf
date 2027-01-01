package main

import "net/http"

func noteOK(w http.ResponseWriter) {
	w.WriteHeader(http.StatusNoContent)
}

func ping(w http.ResponseWriter, r *http.Request) {
	noteOK(w)
}

func pong(w http.ResponseWriter, r *http.Request) {
	noteOK(w)
}

func created(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusCreated)
}

type Box struct{}

func (b *Box) Put(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusCreated)
}

type Slot[T any] struct{}

func (s Slot[T]) Store(v T) {}

func main() {
	Slot[string]{}.Store("ok")
	mux := http.NewServeMux()
	mux.HandleFunc("GET /ping", ping)
	mux.HandleFunc("GET /pong", pong)
	h := ping
	mux.HandleFunc("GET /alias-a", h)
	h = created
	mux.HandleFunc("GET /alias-b", h)
	mux.HandleFunc("POST /box", (&Box{}).Put)
	http.ListenAndServe(":8080", mux)
}
