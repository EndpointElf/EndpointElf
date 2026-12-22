package routes

import "net/http"

func Register(mux *http.ServeMux, path string) {
	mux.HandleFunc(path, local)
}

func local(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusCreated)
}

func Dual(parent, child *http.ServeMux, pattern string) {
	parent.Handle(pattern, http.StripPrefix("/v2", child))
}
