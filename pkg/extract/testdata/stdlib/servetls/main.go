package main

import "net/http"

func main() {
	http.ServeTLS(nil, http.HandlerFunc(root), "cert.pem", "key.pem")
}

func root(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/ping" {
		w.WriteHeader(http.StatusOK)
		return
	}
	w.WriteHeader(http.StatusNotFound)
}
