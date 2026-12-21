package main

import (
	"encoding/json"
	"net/http"
)

type Health struct {
	Status string `json:"status"`
}

func main() {
	mux := http.NewServeMux()
	mux.Handle("/health", handle(healthHandler, true))
	mux.Handle("/switch", handle(switchHandler, false))
	http.ListenAndServe(":8080", mux)
}

func handle(h http.HandlerFunc, verbose bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if verbose {
			_ = r.Header.Get("X-Verbose")
		}
		h(w, r)
	})
}

func healthHandler(w http.ResponseWriter, req *http.Request) {
	if req.Method == http.MethodPost {
		var status int
		if err := json.NewDecoder(req.Body).Decode(&status); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusAccepted)
		return
	}
	json.NewEncoder(w).Encode(Health{Status: "ok"})
}

func switchHandler(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		w.WriteHeader(http.StatusOK)
	case http.MethodPost:
		w.WriteHeader(http.StatusCreated)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}
