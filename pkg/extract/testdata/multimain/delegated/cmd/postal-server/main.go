package main

import (
	"net/http"

	"example.com/delegated/pkg/postal"
)

func main() {
	http.HandleFunc("/parse", postal.Parse)
	http.ListenAndServe(":8081", nil)
}
