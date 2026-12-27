package app

import "net/http"

func Run() {
	http.ListenAndServe(":8080", http.HandlerFunc(root))
}

func root(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/ping" {
		w.WriteHeader(http.StatusOK)
		return
	}
	w.WriteHeader(http.StatusNotFound)
}
