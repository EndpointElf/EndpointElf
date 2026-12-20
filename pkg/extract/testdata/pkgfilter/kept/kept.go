package kept

import "net/http"

func Register(mux *http.ServeMux) {
	mux.HandleFunc("/kept", handle)
}

func handle(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}
