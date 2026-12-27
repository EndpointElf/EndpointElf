package main

import "net/http"

type M struct{ *http.ServeMux }

func main() {
	m := &M{http.NewServeMux()}
	m.HandleFunc("GET /ping", ping)
	http.ListenAndServe(":8080", m)
}

func ping(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}
