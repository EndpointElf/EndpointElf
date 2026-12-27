package auth

import (
	"net/http"

	"github.com/EndpointElf/EndpointElf/pkg/extract/testdata/stdlib/pathcheckmw/notify"
)

func Required(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodOptions && r.URL.Path == "/api/sources" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		_ = notify.Slack("auth")
		next.ServeHTTP(w, r)
	})
}
