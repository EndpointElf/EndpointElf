package main

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/gorilla/mux"
)

type OK struct {
	OK bool `json:"ok"`
}

type PayErr struct {
	Error string `json:"error"`
}

type SearchController interface {
	AppendRoutes(r *mux.Router)
}

type searchController struct{}

func NewSearchController() SearchController {
	return &searchController{}
}

func (c *searchController) AppendRoutes(r *mux.Router) {
	r.HandleFunc("/api/sources", sources).Methods("GET")
}

type API struct {
	x402HTTP func(http.Handler) http.Handler
}

func NewAPI() *API {
	return &API{x402HTTP: HTTPMiddleware()}
}

func HTTPMiddleware() func(http.Handler) http.Handler {
	onErr := func(w http.ResponseWriter, r *http.Request, err error) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusPaymentRequired)
		json.NewEncoder(w).Encode(PayErr{Error: "settlement failed"})
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("X-Payment") == "" {
				onErr(w, r, nil)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func (c *API) serveMCP(w http.ResponseWriter, r *http.Request) {
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" && r.Header.Get("X-API-Key") == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
	c.x402HTTP(inner).ServeHTTP(w, r)
}

func main() {
	public := mux.NewRouter()
	public.HandleFunc("/api/recalls/{id}", publicHandler).Methods("GET")

	searchX402 := public.NewRoute().Subrouter()
	searchX402.Use(requiredOrX402)
	NewSearchController().AppendRoutes(searchX402)

	admin := public.PathPrefix("/admin").Subrouter()
	admin.Use(bearerAuth)
	admin.HandleFunc("/users", sources).Methods("GET")

	public.HandleFunc("/mcp", NewAPI().serveMCP).Methods("POST")

	http.ListenAndServe(":8080", public)
}

func requiredOrX402(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodOptions && r.URL.Path == "/api/sources" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		auth := r.Header.Get("Authorization")
		if strings.HasPrefix(auth, "Bearer ") || r.Header.Get("X-API-Key") != "" {
			next.ServeHTTP(w, r)
			return
		}
		if r.Header.Get("X-Payment") == "" {
			w.WriteHeader(http.StatusPaymentRequired)
			return
		}
		w.WriteHeader(http.StatusUnauthorized)
	})
}

func bearerAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func sources(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(OK{OK: true})
}

func publicHandler(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}
