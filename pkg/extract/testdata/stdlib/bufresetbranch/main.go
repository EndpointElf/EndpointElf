package main

import (
	"bytes"
	"encoding/json"
	"net/http"
)

type pong struct {
	OK bool `json:"ok"`
}

type problem struct {
	Err string `json:"err"`
}

type slackPayload struct {
	Text string `json:"text"`
}

func main() {
	http.HandleFunc("/ping", ping)
	http.ListenAndServe(":8080", nil)
}

func ping(w http.ResponseWriter, r *http.Request) {
	var buf bytes.Buffer
	w.Header().Set("Content-Type", "application/json")
	if r.URL.Query().Get("bad") != "" {
		_ = json.NewEncoder(&buf).Encode(slackPayload{Text: "client"})
		buf.Reset()
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(&buf).Encode(problem{Err: "bad"})
	} else {
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(&buf).Encode(pong{OK: true})
	}
	_, _ = w.Write(buf.Bytes())
}
