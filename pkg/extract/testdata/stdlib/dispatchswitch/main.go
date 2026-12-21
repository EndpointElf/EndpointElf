package main

import (
	"net/http"
)

const apiUsersPath = "/sw/users"

func main() {
	sw := http.NewServeMux()
	sw.HandleFunc("/", pathSwitch)
	tl := http.NewServeMux()
	tl.HandleFunc("/", tagless)
	_ = tl
	http.ListenAndServe(":8080", sw)
}

func pathSwitch(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/sw/health":
		if r.Method == http.MethodPost {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		w.WriteHeader(http.StatusOK)
	case apiUsersPath:
		w.WriteHeader(http.StatusCreated)
	default:
		http.NotFound(w, r)
	}
}

func tagless(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/tl/health":
		w.WriteHeader(http.StatusOK)
	case r.Method == http.MethodPost && r.URL.Path == "/tl/users":
		w.WriteHeader(http.StatusCreated)
	default:
		http.NotFound(w, r)
	}
}
