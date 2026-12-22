package cascade

import (
	"encoding/json"
	"net/http"
)

type ollamaEmbedRequest struct {
	Prompt string `json:"prompt"`
}

func init() {
	http.HandleFunc("/cascade", handle)
}

func handle(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(ollamaEmbedRequest{Prompt: "hello"})
}
