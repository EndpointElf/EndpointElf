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
	http.HandleFunc("/ping-later", pingLater)
	http.ListenAndServe(":8080", nil)
}

func ping(w http.ResponseWriter, r *http.Request) {
	var buf bytes.Buffer
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(&buf).Encode(pong{OK: true})
	if r.URL.Query().Get("accepted") != "" {
		buf.Reset()
		w.WriteHeader(http.StatusAccepted)
	}
	_, _ = w.Write(buf.Bytes())
}

func pingLater(w http.ResponseWriter, r *http.Request) {
	var buf bytes.Buffer
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(&buf).Encode(pong{OK: true})
	w.WriteHeader(http.StatusCreated)
	_, _ = w.Write(buf.Bytes())
}
