package testserver

import "net/http"

func Register(mux *http.ServeMux) {
	mux.HandleFunc("/slow", slow)
}

func slow(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}
