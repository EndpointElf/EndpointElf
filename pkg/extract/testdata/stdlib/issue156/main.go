package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/url"
	"time"
)

type Book struct {
	Title string `json:"title"`
}

func main() {
	http.HandleFunc("GET /book", getBook)
	http.HandleFunc("GET /mixed", mixed)
	http.HandleFunc("GET /buffer", buffered)
	http.HandleFunc("GET /shadow", shadow)
	http.HandleFunc("GET /write", written)
	http.HandleFunc("GET /escape", escaped)
	http.HandleFunc("GET /branch", branch)
	http.HandleFunc("GET /collision", collision)
	http.HandleFunc("GET /nil", nilValues)
	http.HandleFunc("GET /custom", custom)
	http.HandleFunc("GET /wire", wire)
	http.HandleFunc("GET /number", number)
	http.HandleFunc("GET /url", link)
	http.HandleFunc("GET /loop", loop)
	http.HandleFunc("GET /closure", closure)
	http.HandleFunc("GET /nested", nested)
	http.HandleFunc("GET /quoted", quoted)
	http.HandleFunc("GET /bytes", byteArray)
	http.HandleFunc("GET /ambiguous", ambiguous)
	http.HandleFunc("GET /alternatives", alternatives)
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
	b, _ := json.Marshal(map[string]any{key: true, "data": nil, "method": r.Method})
	w.Write(b)
}

func buffered(w http.ResponseWriter, r *http.Request) {
	var buf bytes.Buffer
	json.NewEncoder(&buf).Encode(map[string]string{"message": "hi"})
	w.Write(buf.Bytes())
}

func shadow(w http.ResponseWriter, r *http.Request) {
	body := map[string]any{"count": 3}
	{
		body := map[string]any{"count": "inner"}
		_ = body
	}
	json.NewEncoder(w).Encode(body)
}

func written(w http.ResponseWriter, r *http.Request) {
	body := map[string]any{"count": 3}
	body["count"] = "new"
	json.NewEncoder(w).Encode(body)
}

func overwrite(body map[string]any) { body["count"] = "new" }

func escaped(w http.ResponseWriter, r *http.Request) {
	body := map[string]any{"count": 3}
	overwrite(body)
	b, _ := json.Marshal(body)
	w.Write(b)
}

func branch(w http.ResponseWriter, r *http.Request) {
	body := map[string]any{"count": 3}
	if r.Method == "GET" {
		body = map[string]any{"count": "new"}
	}
	var buf bytes.Buffer
	json.NewEncoder(&buf).Encode(body)
	w.Write(buf.Bytes())
}

func collision(w http.ResponseWriter, r *http.Request) {
	json.NewEncoder(w).Encode(map[string]any{"count": 3, r.Header.Get("Key"): "new"})
}

func nilValues(w http.ResponseWriter, r *http.Request) {
	var tags []string
	var book *Book
	var err error
	json.NewEncoder(w).Encode(map[string]any{"tags": tags, "book": book, "err": err})
}

type Label struct{}

func (Label) MarshalText() ([]byte, error) { return []byte("label"), nil }

type Payload map[string]any

func (Payload) MarshalJSON() ([]byte, error) { return []byte(`{"count":"wire"}`), nil }

func custom(w http.ResponseWriter, r *http.Request) {
	json.NewEncoder(w).Encode(Payload{"count": 3})
}

func wire(w http.ResponseWriter, r *http.Request) {
	json.NewEncoder(w).Encode(map[string]any{"label": Label{}, "time": time.Now()})
}

func number(w http.ResponseWriter, r *http.Request) {
	n := json.Number(r.Header.Get("N"))
	json.NewEncoder(w).Encode(map[string]any{"n": n})
}

func link(w http.ResponseWriter, r *http.Request) {
	u := url.URL{Scheme: "https", Host: "example.org"}
	json.NewEncoder(w).Encode(map[string]any{"url": u})
}

func loop(w http.ResponseWriter, r *http.Request) {
	body := map[string]any{"count": 3}
	for i := 0; i < 2; i++ {
		if i == 1 {
			json.NewEncoder(w).Encode(body)
		}
		body["count"] = "new"
	}
}

func closure(w http.ResponseWriter, r *http.Request) {
	body := map[string]any{"count": 3}
	send := func() { json.NewEncoder(w).Encode(body) }
	body["count"] = "new"
	send()
}

func nested(w http.ResponseWriter, r *http.Request) {
	type Data struct{ Tags []string }
	var d Data
	json.NewEncoder(w).Encode(map[string]any{"data": d})
}

func quoted(w http.ResponseWriter, r *http.Request) {
	var d struct {
		Count int `json:"count,string"`
	}
	b, _ := json.Marshal(map[string]any{"data": d})
	w.Write(b)
}

func byteArray(w http.ResponseWriter, r *http.Request) {
	var data [2]byte
	var buf bytes.Buffer
	json.NewEncoder(&buf).Encode(map[string]any{"data": data})
	w.Write(buf.Bytes())
}

func ambiguous(w http.ResponseWriter, r *http.Request) {
	type A struct{ X int }
	type B struct{ X int }
	var d struct {
		A
		B
	}
	json.NewEncoder(w).Encode(map[string]any{"data": d})
}

func alternatives(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Has("text") {
		json.NewEncoder(w).Encode(map[string]any{"count": "x", "ok": true})
	} else {
		json.NewEncoder(w).Encode(map[string]any{"count": 3, "ok": false})
	}
}
