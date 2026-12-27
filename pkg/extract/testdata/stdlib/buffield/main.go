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

type holder struct {
	buf bytes.Buffer
}

type nested struct {
	inner holder
}

func main() {
	http.HandleFunc("/ping", ping)
	http.HandleFunc("/ping-two", pingTwo)
	http.HandleFunc("/ping-chain", pingChain)
	http.ListenAndServe(":8080", nil)
}

func ping(w http.ResponseWriter, r *http.Request) {
	var h holder
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(&h.buf).Encode(pong{OK: true})
	_, _ = w.Write(h.buf.Bytes())
}

func pingTwo(w http.ResponseWriter, r *http.Request) {
	var h1, h2 holder
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(&h1.buf).Encode(problem{Err: "x"})
	_ = json.NewEncoder(&h2.buf).Encode(pong{OK: true})
	_, _ = w.Write(h2.buf.Bytes())
}

func pingChain(w http.ResponseWriter, r *http.Request) {
	var h nested
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(&h.inner.buf).Encode(pong{OK: true})
	_, _ = w.Write(h.inner.buf.Bytes())
}
