package main

import (
	"net/http"

	"github.com/EndpointElf/EndpointElf/pkg/extract/testdata/gorilla/mwleak/mw"
	"github.com/gorilla/mux"
)

func main() {
	r := mux.NewRouter()
	mw.Install(r)
	r.HandleFunc("/ok", h).Methods("GET")
}

func h(http.ResponseWriter, *http.Request) {}
