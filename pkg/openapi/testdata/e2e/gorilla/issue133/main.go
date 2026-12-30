package main

import (
	"net/http"

	"github.com/gorilla/mux"
)

func main() {
	r := mux.NewRouter()
	r.Use(loadRepo)
	r.HandleFunc("/badges/{owner}", badge).Methods("GET")
	r.HandleFunc("/badges/{owner}/{repo_name}", badge).Methods("GET")
	r.HandleFunc("/badges/{owner}/stars", star).Methods("POST")
	r.HandleFunc("/files/{filepath:.*}", shared).Methods("GET")
	r.HandleFunc("/users/{id}", shared).Methods("GET")
}

func loadRepo(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		vars := mux.Vars(r)
		_ = vars["owner"]
		_ = vars["repo_name"]
		next.ServeHTTP(w, r)
	})
}

func badge(w http.ResponseWriter, r *http.Request) {
	_ = r.URL.Query().Get("format")
	if r.Header.Get("X-Request-Id") == "" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	vars := mux.Vars(r)
	if vars["repo_name"] != "" {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(vars["owner"] + "/" + vars["repo_name"]))
		return
	}
	w.WriteHeader(http.StatusOK)
	w.Write([]byte(vars["owner"]))
}

func star(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	_ = vars["owner"]
	_ = vars["repo_name"]
	w.WriteHeader(http.StatusNoContent)
}

func shared(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	_ = vars["id"]
	_ = vars["filepath"]
	w.WriteHeader(http.StatusOK)
}
