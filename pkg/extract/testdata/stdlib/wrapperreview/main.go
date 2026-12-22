package main

import (
	"net/http"
	"strings"

	"github.com/EndpointElf/EndpointElf/pkg/extract/testdata/stdlib/wrapperreview/routes"
)

func ok(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}

func created(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusCreated)
}

func rejected(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusForbidden)
}

func getOnly(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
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

func wrapPath(mux *http.ServeMux, path string, h http.HandlerFunc) {
	full := "/v1" + path
	mux.HandleFunc(full, h)
}

func wrapIndependent(mux *http.ServeMux, path string, h http.HandlerFunc) {
	mux.HandleFunc(path, rejected)
}

func wrapShadow(mux *http.ServeMux, path string, h http.HandlerFunc) {
	{
		h := rejected
		mux.HandleFunc(path, h)
	}
}

func wrapMount(mux *http.ServeMux, pattern string, h http.Handler) {
	mux.Handle(pattern, h)
}

// wrapBoulder matches letsencrypt/boulder wfe.HandleFunc: a local handler
// variable wraps the parameter in a closure, then is conditionally reassigned
// with http.StripPrefix before registration.
func wrapBoulder(mux *http.ServeMux, pattern string, h http.HandlerFunc, methods ...string) {
	allowed := make(map[string]bool, len(methods))
	for _, m := range methods {
		allowed[m] = true
	}
	var handler http.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !allowed[r.Method] {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		h(w, r)
	})
	if !strings.Contains(pattern, "{") {
		handler = http.StripPrefix(pattern, handler)
	}
	mux.Handle(pattern, handler)
}

func handleDefault(pattern string, h http.Handler) {
	http.Handle(pattern, h)
}

func inner(mux *http.ServeMux, path string, h http.HandlerFunc) {
	mux.HandleFunc(path, h)
}

func outer(mux *http.ServeMux, path string, h http.HandlerFunc) {
	mux.HandleFunc(path, h)
	inner(mux, "/health-nested", h)
}

func wrapA(mux *http.ServeMux, path string, h http.HandlerFunc) {
	mux.HandleFunc("/a"+path, h)
	wrapB(mux, path, h)
}

func wrapB(mux *http.ServeMux, path string, h http.HandlerFunc) {
	mux.HandleFunc("/b"+path, h)
	wrapA(mux, path, h)
}

func labeled(mux *http.ServeMux, path string, h http.HandlerFunc, label string) {
	mux.Handle(path, h)
}

func w0(mux *http.ServeMux, path string, h http.HandlerFunc) { w1(mux, path, h) }
func w1(mux *http.ServeMux, path string, h http.HandlerFunc) { w2(mux, path, h) }
func w2(mux *http.ServeMux, path string, h http.HandlerFunc) { w3(mux, path, h) }
func w3(mux *http.ServeMux, path string, h http.HandlerFunc) { w4(mux, path, h) }
func w4(mux *http.ServeMux, path string, h http.HandlerFunc) { w5(mux, path, h) }
func w5(mux *http.ServeMux, path string, h http.HandlerFunc) { w6(mux, path, h) }
func w6(mux *http.ServeMux, path string, h http.HandlerFunc) { w7(mux, path, h) }
func w7(mux *http.ServeMux, path string, h http.HandlerFunc) { w8(mux, path, h) }
func w8(mux *http.ServeMux, path string, h http.HandlerFunc) { w9(mux, path, h) }
func w9(mux *http.ServeMux, path string, h http.HandlerFunc) {
	mux.HandleFunc(path, h)
}

func main() {
	m := http.NewServeMux()

	methods := []string{"GET"}
	methods = append(methods, "POST")
	register(m, "/items", ok, methods...)

	wrapPath(m, "/items", ok)
	wrapIndependent(m, "/rejected", created)
	wrapShadow(m, "/shadow", created)
	wrapBoulder(m, "/boulder", created, "POST")
	outer(m, "/outer", ok)
	wrapA(m, "/cycle", ok)
	labeled(m, "/label", getOnly, "POST")
	w0(m, "/deep", ok)
	routes.Register(m, "/pkg-local")

	child := http.NewServeMux()
	child.HandleFunc("GET /health", ok)
	wrapMount(m, "/api/", http.StripPrefix("/api", child))

	other := http.NewServeMux()
	other.HandleFunc("GET /ready", ok)
	routes.Dual(m, other, "/v2/")

	handleDefault("/default-health", http.HandlerFunc(ok))
	root := http.NewServeMux()
	root.Handle("/mounted/", http.StripPrefix("/mounted", http.DefaultServeMux))

	http.ListenAndServe(":8080", m)
	http.ListenAndServe(":8082", root)
}
