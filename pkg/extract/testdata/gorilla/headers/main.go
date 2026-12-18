package main

import (
	"net/http"
	"time"

	"github.com/gorilla/mux"
)

func main() {
	handler := mux.NewRouter()

	handler.
		Methods("GET").
		Path("/headers").
		Headers("X-Needed", "").
		HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		})

	handler.
		Methods("GET").
		Path("/headers1").
		Headers("X-Needed", "").
		Headers("X-Needed2", "").
		HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		})

	handler.
		Methods("GET").
		Path("/headers2").
		Headers("X-Needed", "", "X-Needed2", "").
		HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			when := time.Now().Unix()
			if when%2 == 0 {
				w.Header().Set("Content-Type", "text/plain")
				w.WriteHeader(http.StatusOK)
				w.Write([]byte("Hello, world"))
			} else {
				w.WriteHeader(http.StatusNoContent)
			}
		})

	handler.
		Methods("PUT").
		Path("/header-in-block").
		HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			userID := r.Header.Get("X-User-ID")
			if userID == "" {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			w.WriteHeader(http.StatusOK)
		})
}
