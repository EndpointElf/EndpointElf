package main

import (
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"
)

func gateA(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Gate-A") == "" {
			w.Header().Set("Content-Type", "text/plain")
			w.WriteHeader(http.StatusBadRequest)
			w.Write([]byte("missing-a"))
			return
		}
		next.ServeHTTP(w, r)
	})
}

func gateB(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Gate-B") == "" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			json.NewEncoder(w).Encode(map[string]string{"err": "missing-b"})
			return
		}
		next.ServeHTTP(w, r)
	})
}

func ok(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}

func main() {
	r := chi.NewRouter()
	r.With(gateA, gateB).Get("/both", ok)
	r.With(gateA).Get("/only-a", ok)
	http.ListenAndServe(":8080", r)
}
