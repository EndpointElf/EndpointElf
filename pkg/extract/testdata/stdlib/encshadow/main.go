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
	http.ListenAndServe(":8080", nil)
}

func ping(w http.ResponseWriter, r *http.Request) {
	enc := json.NewEncoder(w)
	{
		var buf bytes.Buffer
		enc := json.NewEncoder(&buf)
		_ = enc.Encode(pong{OK: false})
	}
	_ = enc.Encode(pong{OK: true})
}
