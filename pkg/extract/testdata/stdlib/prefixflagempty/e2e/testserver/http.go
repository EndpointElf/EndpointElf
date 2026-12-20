package testserver

import "net/http"

func Register(mux *http.ServeMux) {
	mux.HandleFunc("/", root)
	mux.HandleFunc("/slow", slow)
}

func root(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) }
func slow(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) }
