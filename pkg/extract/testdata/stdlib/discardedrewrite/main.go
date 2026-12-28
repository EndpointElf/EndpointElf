package main

import "net/http"

func rewriteClosure(r *http.Request) func() {
	return func() {
		r.Method = http.MethodGet
	}
}

func created(w http.ResponseWriter, r *http.Request) {
	_ = rewriteClosure(r)
	if r.Method == http.MethodPost {
		w.WriteHeader(http.StatusCreated)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /created", created)
	http.ListenAndServe(":8080", mux)
}
