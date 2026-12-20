package main

import (
	"net/http"
	"os"
	"path"
)

func main() {
	dynamic := os.Getenv("PREFIX")
	http.HandleFunc(path.Join(dynamic, "/x"), handler)
	http.HandleFunc("/ok", handler)
}

func handler(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}
