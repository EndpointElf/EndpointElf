package main

import "net/http"

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /shadow", shadowHandlerFunc)
	mux.HandleFunc("GET /converted", convertedHandlerFunc)
	http.ListenAndServe(":8080", mux)
}

func shadowHandlerFunc(w http.ResponseWriter, r *http.Request) {
	HandlerFunc := func(h func(http.ResponseWriter, *http.Request)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		}
	}
	f := HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
	f(w, r)
}

func convertedHandlerFunc(w http.ResponseWriter, r *http.Request) {
	f := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
	f(w, r)
}
