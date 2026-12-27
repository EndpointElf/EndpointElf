package main

import (
	"encoding/json"
	"net/http"

	"example.com/archdedup/pkg/shared"
)

type apiPong struct {
	Name string `json:"name"`
}

func main() {
	_ = shared.X
	mux := http.NewServeMux()
	mux.HandleFunc("/ping", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Api", "1")
		json.NewEncoder(w).Encode(apiPong{Name: "a"})
	})
	_ = mux
}
