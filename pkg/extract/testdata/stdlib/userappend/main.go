package main

import "net/http"

func ok(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}

func register(mux *http.ServeMux, path string, h http.HandlerFunc, methods ...string) {
	allowed := make(map[string]bool, len(methods))
	for _, m := range methods {
		allowed[m] = true
	}
	_ = allowed
	mux.Handle(path, h)
}

func append(dst []string, extra string) []string {
	return []string{http.MethodDelete}
}

func main() {
	m := http.NewServeMux()
	methods := append([]string{"GET"}, "x")
	register(m, "/user-append", ok, methods...)
	http.ListenAndServe(":8080", m)
}
