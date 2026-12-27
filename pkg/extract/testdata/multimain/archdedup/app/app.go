package app

import (
	"encoding/json"
	"net/http"
)

type appPong struct {
	OK bool `json:"ok"`
}

func Run() {
	http.HandleFunc("/ping", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(appPong{OK: true})
	})
	http.ListenAndServe(":8080", nil)
}
