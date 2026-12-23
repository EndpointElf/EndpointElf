package foobar

import (
	"encoding/json"
	"net/http"
)

type widgetRequest struct {
	Name string `json:"name"`
}

func init() {
	http.HandleFunc("/foobar", handle)
}

func handle(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(widgetRequest{Name: "foo"})
}
