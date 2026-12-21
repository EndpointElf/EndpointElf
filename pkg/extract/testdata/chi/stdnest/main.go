package main

import (
	"net/http"

	"github.com/go-chi/chi/v5"
)

func main() {
	r := chi.NewRouter()
	r.Use(auth)

	leaf := http.NewServeMux()
	leaf.HandleFunc("GET /ok", ok)
	outer := http.NewServeMux()
	outer.Handle("/api/sub/", http.StripPrefix("/api/sub", leaf))
	r.Mount("/api", outer)

	deepLeaf := http.NewServeMux()
	deepLeaf.HandleFunc("GET /ok", ok)
	mid := http.NewServeMux()
	mid.Handle("/inner/", http.StripPrefix("/inner", deepLeaf))
	deepOuter := http.NewServeMux()
	deepOuter.Handle("/deep/sub/", http.StripPrefix("/deep/sub", mid))
	r.Mount("/deep", deepOuter)

	rawLeaf := http.NewServeMux()
	rawLeaf.HandleFunc("GET /rawapi/sub/raw", ok)
	rawOuter := http.NewServeMux()
	rawOuter.Handle("/rawapi/sub/", rawLeaf)
	r.Mount("/rawapi", rawOuter)
}

func auth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func ok(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}
