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
	http.HandleFunc("/ping-both-buf", pingBothBuf)
	http.HandleFunc("/ping-mixed-write", pingMixedWrite)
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

func pingBothBuf(w http.ResponseWriter, r *http.Request) {
	var a, b bytes.Buffer
	var enc *json.Encoder
	if r.URL.Query().Get("a") != "" {
		enc = json.NewEncoder(&a)
	} else {
		enc = json.NewEncoder(&b)
	}
	w.Header().Set("Content-Type", "application/json")
	_ = enc.Encode(pong{OK: true})
	_, _ = w.Write(b.Bytes())
}

func pingMixedWrite(w http.ResponseWriter, r *http.Request) {
	var buf bytes.Buffer
	enc := json.NewEncoder(w)
	if r.URL.Query().Get("buffer") != "" {
		enc = json.NewEncoder(&buf)
	}
	w.Header().Set("Content-Type", "application/json")
	_ = enc.Encode(pong{OK: true})
	w.WriteHeader(http.StatusCreated)
	_, _ = w.Write(buf.Bytes())
}
