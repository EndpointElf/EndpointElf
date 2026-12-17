package main

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/gorilla/mux"
)

func main() {
	handler := mux.NewRouter()
	handler.
		Methods("POST").
		Path("/comments").
		HandlerFunc(handleNewComment)
}

func handleNewComment(w http.ResponseWriter, r *http.Request) {
	userID := r.Header.Get("X-User-ID")

	var req CreateComment
	json.NewDecoder(r.Body).Decode(&req)

	if err := req.Validate(); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}

	comment, err := saveComment(userID, req)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(comment)
}

type CreateComment struct {
	Text string `json:"text"`
}

func (c CreateComment) Validate() error {
	return nil
}

func saveComment(userID string, req CreateComment) (*Comment, error) {
	return &Comment{Author: userID, Text: req.Text, CreatedAt: time.Now()}, nil
}

type Comment struct {
	Author    string    `json:"author"`
	Text      string    `json:"text"`
	CreatedAt time.Time `json:"createdAt"`
}
