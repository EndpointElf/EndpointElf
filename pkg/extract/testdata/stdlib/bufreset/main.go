package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
)

type pong struct {
	OK bool `json:"ok"`
}

type slackPayload struct {
	Text string `json:"text"`
}

func main() {
	http.HandleFunc("/ping", pingBytes)
	http.HandleFunc("/ping-string", pingString)
	http.ListenAndServe(":8080", nil)
}

func pingBytes(w http.ResponseWriter, r *http.Request) {
	var buf bytes.Buffer
	_ = json.NewEncoder(&buf).Encode(slackPayload{Text: "client"})
	buf.Reset()
	_ = json.NewEncoder(&buf).Encode(pong{OK: true})
	_, _ = w.Write(buf.Bytes())
}

func pingString(w http.ResponseWriter, r *http.Request) {
	var buf strings.Builder
	_ = json.NewEncoder(&buf).Encode(slackPayload{Text: "client"})
	buf.Reset()
	_ = json.NewEncoder(&buf).Encode(pong{OK: true})
	_, _ = w.Write([]byte(buf.String()))
}
