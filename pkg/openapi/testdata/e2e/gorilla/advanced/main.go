package main

import (
	"encoding/json"
	"net/http"

	"github.com/gorilla/mux"
)

type Item struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type CreateItem struct {
	Name string `json:"name"`
}

func main() {
	r := mux.NewRouter()
	r.Use(logging)
	r.Use(auth)

	registerRoutes(r.PathPrefix("/v1").Subrouter())

	api := newAPIRouter(r)
	api.HandleFunc("/status", status).Methods("GET")

	admin := r.PathPrefix("/admin").Subrouter().StrictSlash(true)
	admin.Use(adminOnly)
	admin.HandleFunc("/stats", stats).Methods("GET")

	r.Methods("POST").Path("/items").HandlerFunc(createItem)
	r.Path("/items/{id:[0-9]+}").Queries("format", "{format}").Headers("X-API-Key", "").Methods("GET").Handler(http.HandlerFunc(getItem))
	r.Path("/traced").HeadersRegexp("X-Request-Id", "^[0-9a-f]+$").Methods("GET").HandlerFunc(traced)
	r.PathPrefix("/files").Handler(http.HandlerFunc(files))
	r.Handle("/wrapped", authMiddleware(http.HandlerFunc(secret)))
	r.Handle("/struct", &structHandler{})
}

func registerRoutes(r *mux.Router) {
	r.HandleFunc("/users", listUsers).Methods("GET")
	r.HandleFunc("/users/{id:[0-9]+}", getUser).Methods("GET")
}

func newAPIRouter(r *mux.Router) *mux.Router {
	return r.PathPrefix("/api").Subrouter()
}

func logging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r)
	})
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

func adminOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Admin") == "" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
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

func listUsers(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode([]Item{{ID: "1", Name: "Ada"}})
}

func getUser(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	id := vars["id"]
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(Item{ID: id, Name: "Ada"})
}

func status(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}

func stats(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}

func createItem(w http.ResponseWriter, r *http.Request) {
	var req CreateItem
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(Item{ID: "1", Name: req.Name})
}

func getItem(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(Item{ID: id, Name: "widget"})
}

func traced(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}

func files(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}

func secret(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(Item{ID: "0", Name: "secret"})
}

type structHandler struct{}

func (h *structHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusAccepted)
}
