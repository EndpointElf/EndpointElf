package main

import (
	"encoding/json"
	"net/http"

	"github.com/EndpointElf/EndpointElf/pkg/extract/testdata/httprouter/helpers/routes"
	"github.com/julienschmidt/httprouter"
)

type Secret struct {
	OK bool `json:"ok"`
}

func main() {
	r := httprouter.New()
	register(r)
	r.Handler(http.MethodGet, "/wrapped", logging(http.HandlerFunc(secret)))
	r.HandlerFunc(http.MethodGet, "/nested", logging(authMiddleware(http.HandlerFunc(secret))))
	r.Handler(http.MethodGet, "/plain", http.HandlerFunc(plain))

	_ = newAPI()
	_ = asHandler()

	routes.Register(r)
	_ = routes.Router
}

func register(r *httprouter.Router) {
	r.GET("/registered", ok)
}

func newAPI() *httprouter.Router {
	r := httprouter.New()
	r.GET("/factory", ok)
	return r
}

func asHandler() http.Handler {
	r := httprouter.New()
	r.GET("/as-handler", ok)
	return r
}

func logging(next http.Handler) http.HandlerFunc {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r)
	})
}

func authMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func secret(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(Secret{OK: true})
}

func plain(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}

func ok(w http.ResponseWriter, r *http.Request, _ httprouter.Params) {
	w.WriteHeader(http.StatusOK)
}
