package main

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"net/http"
)

type Book struct {
	XMLName xml.Name `xml:"book"`
	ISBN    string   `json:"isbn" xml:"isbn,attr"`
	Title   string   `json:"title" xml:"title"`
	Pages   int      `json:"pages,omitempty" xml:"pages,omitempty"`
}

type CreateBook struct {
	Title string `json:"title"`
}

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /books/{id}", getBookJSON)
	mux.HandleFunc("GET /books/{id}.xml", getBookXML)
	mux.HandleFunc("GET /books/{id}/raw", getBookMarshal)
	mux.HandleFunc("GET /plain", getPlain)
	mux.HandleFunc("POST /books", createBook)
	mux.HandleFunc("GET /books/{id}/named", getNamedBook)
}

func getBookJSON(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(Book{ISBN: "978-0", Title: "Go", Pages: 200})
}

func getBookXML(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/xml")
	enc := xml.NewEncoder(w)
	enc.Encode(Book{ISBN: "978-0", Title: "Go"})
}

func getBookMarshal(w http.ResponseWriter, r *http.Request) {
	book := Book{ISBN: "978-1", Title: "Types"}
	b, err := json.Marshal(book)
	if err != nil {
		http.Error(w, "encode failed", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	w.Write(b)
}

func getNamedBook(w http.ResponseWriter, r *http.Request) {
	title := r.PathValue("id")
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(Book{ISBN: "978-3", Title: title})
}

func getPlain(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain")
	fmt.Fprint(w, "pong")
}

func createBook(w http.ResponseWriter, r *http.Request) {
	var req CreateBook
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(Book{ISBN: "978-2", Title: "New"})
}
