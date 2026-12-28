package main

import (
	"net/http"

	"github.com/go-chi/chi/v5"
)

func main() {
	r := chi.NewRouter()
	sub := http.NewServeMux()
	sub.HandleFunc("GET /ok", ok)
	r.Mount("/api", http.StripPrefix("/api", sub))

	// Unqualified function value that shares the ServeTLS name but does not
	// start a net/http server. Must not mark sub as independently served.
	ServeTLS := func(a any, h http.Handler, b, c string) {}
	ServeTLS(nil, sub, "cert.pem", "key.pem")

	http.ListenAndServe(":8080", r)
}

func ok(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}
