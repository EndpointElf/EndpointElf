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
	http.ListenAndServe(":8080", nil)
}

func ping(w http.ResponseWriter, r *http.Request) {
	var buf bytes.Buffer
	switch r.URL.Query().Get("bad") {
	case "1":
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(&buf).Encode(problem{Err: "bad"})
		return
	}
	_ = json.NewEncoder(&buf).Encode(pong{OK: true})
	_, _ = w.Write(buf.Bytes())
}
