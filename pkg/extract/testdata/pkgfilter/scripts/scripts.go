package scripts

import "net/http"

func Register(mux *http.ServeMux) {
	mux.HandleFunc("/scripts-route", handle)
}

func handle(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}
