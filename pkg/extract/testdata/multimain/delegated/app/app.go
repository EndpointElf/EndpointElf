package app

import (
	"net/http"

	"example.com/delegated/pkg/api"
)

func Run() {
	http.HandleFunc("/search", api.Search)
	http.ListenAndServe(":8080", nil)
}
