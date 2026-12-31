package main

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"

	"github.com/gorilla/mux"
)

type Widget struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

type Options struct {
	Strict bool `json:"strict"`
}

func readOpts(r *http.Request) ([]byte, Options) {
	b, _ := io.ReadAll(r.Body)
	var o Options
	json.Unmarshal(b, &o)
	q := r.URL.Query()
	strict, err := strconv.ParseBool(q.Get("strict"))
	if err == nil {
		o.Strict = strict
	}
	return b, o
}

func create(w http.ResponseWriter, r *http.Request) {
	b, o := readOpts(r)
	_ = o
	var v Widget
	json.Unmarshal(b, &v)
	json.NewEncoder(w).Encode(v)
}

func check(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	var o Options
	json.Unmarshal(b, &o)
	json.NewEncoder(w).Encode(o)
}

func main() {
	r := mux.NewRouter()
	r.Methods("POST").Path("/widgets").HandlerFunc(create)
	r.Methods("GET").Path("/widgets/check").HandlerFunc(check)
	http.ListenAndServe(":8080", r)
}
