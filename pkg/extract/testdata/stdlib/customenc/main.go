package main

import (
	"bytes"
	"encoding/json"
	"net/http"
)

type pong struct {
	OK bool `json:"ok"`
}

func NewEncoder(buf *bytes.Buffer, w http.ResponseWriter) *json.Encoder {
	return json.NewEncoder(w)
}

func main() {
	http.HandleFunc("/ping", ping)
	http.ListenAndServe(":8080", nil)
}

func ping(w http.ResponseWriter, r *http.Request) {
	var buf bytes.Buffer
	w.Header().Set("Content-Type", "application/json")
	enc := NewEncoder(&buf, w)
	_ = enc.Encode(pong{OK: true})
}
