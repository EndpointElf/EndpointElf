package main

import "net/http"

func main() {
	public := http.NewServeMux()
	protected := http.NewServeMux()

	public.HandleFunc("GET /items", publicItems)
	protected.HandleFunc("GET /items", bearerItems)

	protected.HandleFunc("GET /other", bearerItems)
	public.HandleFunc("GET /other", publicItems)

	http.ListenAndServe(":8080", public)
}

func publicItems(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}

func bearerItems(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") == "" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	w.WriteHeader(http.StatusOK)
}
