package main

import (
	"net/http"

	"example.com/watchmanlike/pkg/api"
	"example.com/watchmanlike/pkg/postal"
)

func main() {
	_ = postal.Parse
	http.HandleFunc("/search", api.Search)
	http.ListenAndServe(":8080", nil)
}
