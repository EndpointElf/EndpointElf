package main

import (
	"net/http"

	"example.com/querywrapstub"
)

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /ext", ext)
	http.ListenAndServe(":8080", mux)
}

func ext(w http.ResponseWriter, r *http.Request) {
	_ = querywrapstub.NewFixedX(r.URL).Get("extGhost")
	_ = querywrapstub.NewX(r.URL).Get("extReal")
}
