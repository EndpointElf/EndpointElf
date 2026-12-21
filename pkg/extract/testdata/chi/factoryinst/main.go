package main

import (
	"net/http"

	"github.com/go-chi/chi/v5"
)

func main() {
	r1 := newAPI()
	r1.Get("/one", ok)
	r2 := newAPI()
	r2.Get("/two", ok)

	h1 := newHandler()
	h2 := newHandler()

	rt1 := newGrouped()
	rt1.Get("/one", ok)
	rt2 := newGrouped()
	rt2.Get("/two", ok)

	root := chi.NewRouter()
	// Chi panics if Use is called after a route is registered, so caller
	// middleware is applied at the mount with With (inline copy at call time).
	root.With(mw1).Mount("/a", r1)
	root.With(mw2).Mount("/b", r2)
	root.With(mw1).Mount("/ha", h1)
	root.With(mw2).Mount("/hb", h2)
	root.With(mw1).Mount("/ra", rt1)
	root.With(mw2).Mount("/rb", rt2)
	root.With(mw1).Mount("/sa", shared)
	root.With(mw2).Mount("/sb", shared)

	p1 := getProto()
	p1.Get("/onlyp", ok)
	root.With(mw1).Mount("/pa", p1)
	root.With(mw2).Mount("/pb", getProto())
}

var shared = newShared()

var proto = chi.NewRouter()

func init() {
	proto.Use(factoryMW)
	proto.Get("/ping", ok)
	proto.Get("/one", ok)
}

func getProto() chi.Router {
	return proto
}

func newAPI() chi.Router {
	r := chi.NewRouter()
	r.Use(factoryMW)
	r.Get("/ping", ok)
	return r
}

func newHandler() http.Handler {
	r := chi.NewRouter()
	r.Use(factoryMW)
	r.Get("/ping", ok)
	return r
}

func newGrouped() chi.Router {
	r := chi.NewRouter()
	return r.Group(func(s chi.Router) {
		s.Use(factoryMW)
		s.Get("/ping", ok)
	})
}

func newShared() chi.Router {
	r := chi.NewRouter()
	r.Use(factoryMW)
	r.Get("/ping", ok)
	r.Get("/one", ok)
	return r
}

func factoryMW(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Factory") == "" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func mw1(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-One") == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func mw2(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Two") == "" {
			w.WriteHeader(http.StatusTeapot)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func ok(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}
