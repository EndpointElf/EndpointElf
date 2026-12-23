package pairs

import (
	"encoding/json"
	"net/http"
)

type ollamaEmbedRequest struct {
	Model string `json:"model"`
}

func init() {
	http.HandleFunc("/pairs", handle)
}

func handle(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(ollamaEmbedRequest{Model: "nomic"})
}
