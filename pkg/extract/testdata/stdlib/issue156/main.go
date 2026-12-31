package main

import (
	"bytes"
	"encoding/json"
	"net/http"
)

type Book struct {
	Title string `json:"title"`
}

func main() {
	http.HandleFunc("GET /book", getBook)
	http.HandleFunc("GET /mixed", mixed)
	http.HandleFunc("GET /buffer", buffered)
	http.ListenAndServe(":8080", nil)
}

func getBook(w http.ResponseWriter, r *http.Request) {
	body := map[string]any{
		"book":  Book{Title: "Example"},
		"count": 3,
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(body)
}

func mixed(w http.ResponseWriter, r *http.Request) {
	const key = "ok"
	b, _ := json.Marshal(map[string]any{key: true, "data": nil, "method": r.Method, r.URL.Path: 1})
	w.Write(b)
}

func buffered(w http.ResponseWriter, r *http.Request) {
	var buf bytes.Buffer
	json.NewEncoder(&buf).Encode(map[string]string{"message": "hi"})
	w.Write(buf.Bytes())
}
