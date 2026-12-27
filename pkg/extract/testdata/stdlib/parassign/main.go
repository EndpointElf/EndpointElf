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

func main() {
	http.HandleFunc("/ping", ping)
	http.HandleFunc("/ping-swap", pingSwap)
	http.HandleFunc("/ping-self", pingSelf)
	http.ListenAndServe(":8080", nil)
}

func ping(w http.ResponseWriter, r *http.Request) {
	a, b := new(bytes.Buffer), new(bytes.Buffer)
	_ = json.NewEncoder(a).Encode(pong{OK: true})
	_ = json.NewEncoder(b).Encode(pong{OK: true})
	a, b = new(bytes.Buffer), a
	_, _ = w.Write(b.Bytes())
}

func pingSwap(w http.ResponseWriter, r *http.Request) {
	a, b := new(bytes.Buffer), new(bytes.Buffer)
	_ = json.NewEncoder(a).Encode(pong{OK: true})
	_ = json.NewEncoder(b).Encode(problem{Err: "x"})
	a, b = b, a
	_, _ = w.Write(b.Bytes())
}

func pingSelf(w http.ResponseWriter, r *http.Request) {
	a := new(bytes.Buffer)
	_ = json.NewEncoder(a).Encode(pong{OK: true})
	a = a
	_, _ = w.Write(a.Bytes())
}
