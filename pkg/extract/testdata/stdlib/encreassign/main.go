package main

import (
	"bytes"
	"encoding/json"
	"net/http"
)

type pong struct {
	OK bool `json:"ok"`
}

func main() {
	http.HandleFunc("/ping", ping)
	http.HandleFunc("/ping-copy", pingCopy)
	http.ListenAndServe(":8080", nil)
}

func ping(w http.ResponseWriter, r *http.Request) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc = json.NewEncoder(w)
	_ = enc.Encode(pong{OK: true})
}

func pingCopy(w http.ResponseWriter, r *http.Request) {
	other := json.NewEncoder(w)
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc = other
	_ = enc.Encode(pong{OK: true})
}
