package hack

import "net/http"

func Register(mux *http.ServeMux) {
	mux.HandleFunc("/hack-route", handle)
}

func handle(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}
