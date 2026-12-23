package benchmarks

import "net/http"

func Register(mux *http.ServeMux) {
	mux.HandleFunc("/benchmarks-route", handle)
}

func handle(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}
