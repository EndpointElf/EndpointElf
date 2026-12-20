package third

import "net/http"

func Register(mux *http.ServeMux) {
	mux.HandleFunc("/third", handle)
}

func handle(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}
