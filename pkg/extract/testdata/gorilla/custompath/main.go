package main

import (
	"net/http"
	"os"

	"github.com/gorilla/mux"
)

type factory struct{}

func (factory) Path(_ string) *mux.Router {
	return mux.NewRouter()
}

func main() {
	var maker factory
	maker.Path(os.Getenv("CONFIG")).HandleFunc("/ok", h).Methods("GET")

	r := maker.Path(os.Getenv("CONFIG"))
	r.HandleFunc("/assigned", h).Methods("GET")
}

func h(http.ResponseWriter, *http.Request) {}
