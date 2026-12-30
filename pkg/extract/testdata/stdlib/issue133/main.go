package main

import "net/http"

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /badges/{owner}", badge)
	mux.HandleFunc("GET /badges/{owner}/{repo_name}", badge)
	mux.HandleFunc("GET /files/{filepath...}", shared)
	mux.HandleFunc("GET /users/{id}", shared)
	http.ListenAndServe(":8080", mux)
}

func badge(w http.ResponseWriter, r *http.Request) {
	_ = r.URL.Query().Get("format")
	if r.Header.Get("X-Request-Id") == "" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if r.PathValue("repo_name") != "" {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(r.PathValue("owner") + "/" + r.PathValue("repo_name")))
		return
	}
	w.WriteHeader(http.StatusOK)
	w.Write([]byte(r.PathValue("owner")))
}

func shared(w http.ResponseWriter, r *http.Request) {
	_ = r.PathValue("id")
	_ = r.PathValue("filepath")
	w.WriteHeader(http.StatusOK)
}
