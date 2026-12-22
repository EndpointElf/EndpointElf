package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
)

type SearchResult struct {
	Query string `json:"query"`
	Hits  int    `json:"hits"`
}

type ValidationResponse struct {
	Valid bool   `json:"valid"`
	Field string `json:"field"`
}

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /search", search)
	mux.HandleFunc("GET /export/{fileType}", exportFile)
	mux.HandleFunc("POST /overrides/validate-field", validateField)
	mux.HandleFunc("GET /raw-json", rawJSON)
	mux.HandleFunc("GET /plain", getPlain)
	mux.HandleFunc("GET /book", getBook)
	mux.HandleFunc("GET /writestring", writeStringOK)
	mux.HandleFunc("GET /fprint", fprintOK)
	http.ListenAndServe(":8080", mux)
}

// watchman-style: JSON-encode a typed value, then write a newline byte slice.
func writeJSONNewline(w http.ResponseWriter, v SearchResult) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	json.NewEncoder(w).Encode(v)
	w.Write([]byte("\n"))
}

func search(w http.ResponseWriter, r *http.Request) {
	out := SearchResult{Query: "ada", Hits: 3}
	writeJSONNewline(w, out)
}

func exportFile(w http.ResponseWriter, r *http.Request) {
	out := SearchResult{Query: r.PathValue("fileType"), Hits: 0}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(out)
	w.Write([]byte{'\n'})
}

func validateField(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-Bad") != "" {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusBadRequest)
	json.NewEncoder(w).Encode(ValidationResponse{Valid: false, Field: "name"})
}

func rawJSON(w http.ResponseWriter, r *http.Request) {
	w.Write([]byte(`{"ok":true}`))
}

func getPlain(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain")
	fmt.Fprint(w, "pong")
}

func getBook(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(SearchResult{Query: "go", Hits: 2})
}

func writeStringOK(w http.ResponseWriter, r *http.Request) {
	io.WriteString(w, "hello")
}

func fprintOK(w http.ResponseWriter, r *http.Request) {
	fmt.Fprint(w, "ok")
}
