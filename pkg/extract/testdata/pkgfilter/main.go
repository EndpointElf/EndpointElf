package main

import "net/http"

func main() {
	http.HandleFunc("/app", app)
}

func app(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}
