package main

import (
	"net/http"
)

func showPosts(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(200)
}
