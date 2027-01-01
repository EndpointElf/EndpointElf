package main

import (
	"net/http"
	"net/url"
)

func nested(q url.Values) {
	_ = q.Get("shared")
}

func first(q url.Values) {
	nested(q)
}

func second(q url.Values) {
	nested(q)
}

func both(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	first(q)
	second(q)
	w.WriteHeader(http.StatusNoContent)
}

func onlySecond(w http.ResponseWriter, r *http.Request) {
	second(r.URL.Query())
	w.WriteHeader(http.StatusNoContent)
}

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /both", both)
	mux.HandleFunc("GET /only-second", onlySecond)
	http.ListenAndServe(":8080", mux)
}
