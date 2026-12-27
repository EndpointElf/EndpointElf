package auth

import (
	"net/http"

	"example.com/serverworker/internal/notify"
)

func Required(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodOptions && r.URL.Path == "/api/sources" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		go func() { _ = notify.Slack("auth") }()
		if r.Header.Get("Authorization") == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}
