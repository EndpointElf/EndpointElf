package main

import (
	"net/http"
	"os"
	"time"

	"github.com/gorilla/mux"
)

func main() {
	handler := mux.NewRouter()
	handler.Methods("GET").Path("/ping").HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		when := time.Now().Unix()
		if when%2 == 0 {
			w.Header().Set("Content-Type", "text/plain")
			w.WriteHeader(http.StatusOK)
			w.Write([]byte("Hello, world"))
		} else if os.Getenv("OTEHR_RESPONSE") != "" {
			w.Header().Set("Location", "https://other.com")
			w.WriteHeader(http.StatusTemporaryRedirect)
		} else {
			w.WriteHeader(204)
		}
	})
}
