package mw

import (
	"net/http"

	"github.com/gorilla/mux"
)

func Install(r *mux.Router) {
	r.Use(auth)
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
