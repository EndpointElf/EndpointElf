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

type Inner struct {
	buf bytes.Buffer
}

type promoted struct {
	Inner
}

func main() {
	http.HandleFunc("/ping", ping)
	http.HandleFunc("/ping-two", pingTwo)
	http.HandleFunc("/ping-chain", pingChain)
	http.HandleFunc("/ping-replace", pingReplace)
	http.HandleFunc("/ping-replace-inner", pingReplaceInner)
	http.HandleFunc("/ping-promoted", pingPromoted)
	http.HandleFunc("/ping-self", pingSelf)
	http.HandleFunc("/ping-self-inner", pingSelfInner)
	http.HandleFunc("/ping-par-replace", pingParReplace)
	http.HandleFunc("/ping-par-clear", pingParClear)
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

func pingReplace(w http.ResponseWriter, r *http.Request) {
	var h holder
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(&h.buf).Encode(problem{Err: "x"})
	h = holder{}
	_ = json.NewEncoder(&h.buf).Encode(pong{OK: true})
	_, _ = w.Write(h.buf.Bytes())
}

func pingReplaceInner(w http.ResponseWriter, r *http.Request) {
	var h nested
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(&h.inner.buf).Encode(problem{Err: "x"})
	h.inner = holder{}
	_ = json.NewEncoder(&h.inner.buf).Encode(pong{OK: true})
	_, _ = w.Write(h.inner.buf.Bytes())
}

func pingPromoted(w http.ResponseWriter, r *http.Request) {
	var h promoted
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(&h.buf).Encode(problem{Err: "x"})
	h.Inner.buf.Reset()
	_ = json.NewEncoder(&h.buf).Encode(pong{OK: true})
	_, _ = w.Write(h.buf.Bytes())
}

func pingSelf(w http.ResponseWriter, r *http.Request) {
	var h holder
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(&h.buf).Encode(pong{OK: true})
	h = h
	_, _ = w.Write(h.buf.Bytes())
}

func pingSelfInner(w http.ResponseWriter, r *http.Request) {
	var h nested
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(&h.inner.buf).Encode(pong{OK: true})
	h.inner = h.inner
	_, _ = w.Write(h.inner.buf.Bytes())
}

func pingParReplace(w http.ResponseWriter, r *http.Request) {
	var h holder
	var other bytes.Buffer
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(&other).Encode(pong{OK: true})
	h, h.buf = holder{}, other
	_, _ = w.Write(h.buf.Bytes())
}

func pingParClear(w http.ResponseWriter, r *http.Request) {
	var h holder
	var other bytes.Buffer
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(&other).Encode(pong{OK: true})
	h.buf, h = other, holder{}
	_, _ = w.Write(h.buf.Bytes())
}
