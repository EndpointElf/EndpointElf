package main

import (
	"bytes"
	"encoding/json"
	"net/http"
)

type pong struct {
	OK bool `json:"ok"`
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
	_ = json.NewEncoder(&buf).Encode(slackPayload{Text: "client"})
	buf = bytes.Buffer{}
	_ = json.NewEncoder(&buf).Encode(pong{OK: true})
	_, _ = w.Write(buf.Bytes())
}
