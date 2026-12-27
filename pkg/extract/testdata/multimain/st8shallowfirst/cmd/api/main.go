package main

import (
	"net/http"

	"example.com/st8shallowfirst/pkg/shared"
)

func main() {
	_ = shared.X
	mux := http.NewServeMux()
	mux.HandleFunc("/jobs", func(w http.ResponseWriter, r *http.Request) {})
	_ = mux
}
