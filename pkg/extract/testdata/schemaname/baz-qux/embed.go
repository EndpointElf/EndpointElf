package bazqux

import (
	"encoding/json"
	"net/http"
)

type widgetRequest struct {
	ID int `json:"id"`
}

func init() {
	http.HandleFunc("/bazqux", handle)
}

func handle(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(widgetRequest{ID: 1})
}
