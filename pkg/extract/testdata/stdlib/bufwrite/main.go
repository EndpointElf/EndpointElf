package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
)

type pong struct {
	OK bool `json:"ok"`
}

func main() {
	http.HandleFunc("/ping", pingBytes)
	http.HandleFunc("/ping-string", pingString)
	http.HandleFunc("/ping-copy", pingCopy)
	http.HandleFunc("/ping-writeto", pingWriteTo)
	http.ListenAndServe(":8080", nil)
}

func pingBytes(w http.ResponseWriter, r *http.Request) {
	var buf bytes.Buffer
	_ = json.NewEncoder(&buf).Encode(pong{OK: true})
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(buf.Bytes())
}

func pingString(w http.ResponseWriter, r *http.Request) {
	var buf strings.Builder
	_ = json.NewEncoder(&buf).Encode(pong{OK: true})
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(buf.String()))
}

func pingCopy(w http.ResponseWriter, r *http.Request) {
	var buf bytes.Buffer
	_ = json.NewEncoder(&buf).Encode(pong{OK: true})
	w.Header().Set("Content-Type", "application/json")
	_, _ = io.Copy(w, &buf)
}

func pingWriteTo(w http.ResponseWriter, r *http.Request) {
	var buf bytes.Buffer
	_ = json.NewEncoder(&buf).Encode(pong{OK: true})
	w.Header().Set("Content-Type", "application/json")
	_, _ = buf.WriteTo(w)
}
