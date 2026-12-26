package main

import (
	"net/http"

	"example.com/serverworker/internal/auth"
	"example.com/serverworker/internal/notify"
	"example.com/serverworker/internal/shared"
	"example.com/serverworker/webui"
	"github.com/gorilla/mux"
)

func main() {
	_ = shared.Name
	_ = notify.Slack
	r := mux.NewRouter()
	r.Path("/api/vin/{vin}").Methods(http.MethodGet).HandlerFunc(vin)
	r.Path("/api/ping").Methods(http.MethodGet).HandlerFunc(ping)
	r.Path("/secret").Handler(auth.Required(http.HandlerFunc(secret)))
	r.PathPrefix("/guides/").Methods(http.MethodGet, http.MethodHead).Handler(webui.Guides())
	httpServer := &http.Server{Addr: ":8080", Handler: r}
	_ = httpServer.ListenAndServe()
}

func vin(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}

func ping(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}

func secret(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}
