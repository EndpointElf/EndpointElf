package main

import (
	"net/http"
)

func main() {
	root := http.NewServeMux()
	api := http.NewServeMux()
	alias := api

	api.HandleFunc("GET /users", listUsers)
	api.HandleFunc("GET /users/{id}", getUser)
	api.HandleFunc("POST /users", createUser)

	v1 := http.NewServeMux()
	v1.HandleFunc("GET /items", listItems)
	v1.HandleFunc("GET /items/{id}", getItem)
	api.Handle("/v1/", http.StripPrefix("/v1", v1))

	root.Handle("/api/", http.StripPrefix("/api", alias))
	root.HandleFunc("GET /health", health)

	admin := http.NewServeMux()
	admin.HandleFunc("GET /stats", stats)
	http.Handle("/admin/", http.StripPrefix("/admin", admin))

	internal := http.NewServeMux()
	internal.HandleFunc("GET /status", internalStatus)
	root.Handle("/internal/", internal)

	http.ListenAndServe(":8080", root)
}

func health(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}

func listUsers(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}

func getUser(w http.ResponseWriter, r *http.Request) {
	_ = r.PathValue("id")
	w.WriteHeader(http.StatusOK)
}

func createUser(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusCreated)
}

func listItems(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}

func getItem(w http.ResponseWriter, r *http.Request) {
	_ = r.PathValue("id")
	w.WriteHeader(http.StatusOK)
}

func stats(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}

func internalStatus(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}
