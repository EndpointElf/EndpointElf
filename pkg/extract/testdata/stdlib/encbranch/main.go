package main

import (
	"bytes"
	"encoding/json"
	"net/http"
)

type pong struct {
	OK bool `json:"ok"`
}

type secret struct {
	Token string `json:"token"`
}

func main() {
	http.HandleFunc("/ping", ping)
	http.HandleFunc("/ping-buf-ret", pingBufRet)
	http.ListenAndServe(":8080", nil)
}

func ping(w http.ResponseWriter, r *http.Request) {
	var buf bytes.Buffer
	enc := json.NewEncoder(w)
	if r.URL.Query().Get("buffer") != "" {
		enc = json.NewEncoder(&buf)
	}
	w.Header().Set("Content-Type", "application/json")
	_ = enc.Encode(pong{OK: true})
}

func pingBufRet(w http.ResponseWriter, r *http.Request) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	if r.URL.Query().Get("writer") != "" {
		enc = json.NewEncoder(w)
		return
	}
	_ = enc.Encode(secret{Token: "x"})
}
