package main

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
)

// Surface wraps a chi mux and prepends a mutable prefix to registrations.
type Surface struct {
	mux    *chi.Mux
	prefix string
}

func NewSurface() *Surface { return &Surface{mux: chi.NewRouter()} }

func lastHandler(handlers ...any) http.HandlerFunc {
	h := handlers[len(handlers)-1]
	switch v := h.(type) {
	case http.HandlerFunc:
		return v
	case func(http.ResponseWriter, *http.Request):
		return v
	default:
		panic("unsupported handler")
	}
}

func (s *Surface) Methods(method, pattern string, handlers ...any) {
	h := lastHandler(handlers...)
	s.mux.Method(method, s.prefix+pattern, h)
}

func (s *Surface) Get(pattern string, handlers ...any) {
	s.Methods("GET", pattern, handlers...)
}

func (s *Surface) Post(pattern string, handlers ...any) {
	s.Methods("POST", pattern, handlers...)
}

func (s *Surface) Group(pattern string, fn func()) {
	previous := s.prefix
	s.prefix = strings.TrimSuffix(previous+pattern, "/")
	fn()
	s.prefix = previous
}

// Pipe forwards Get onto a chi.Router field.
type Pipe struct {
	r chi.Router
}

func (p *Pipe) Get(path string, h http.HandlerFunc) {
	p.r.Get(path, h)
}

// Catalog has Get/Group names but does not wrap a chi router.
type Catalog struct{}

func (c *Catalog) Get(name string, items ...any) {}

func (c *Catalog) Post(name string, items ...any) {}

func (c *Catalog) Group(name string, fn func()) { fn() }

type Item struct {
	Title string `json:"title"`
}

func listItems(w http.ResponseWriter, r *http.Request) {
	json.NewEncoder(w).Encode([]Item{})
}

func createItem(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusCreated)
}

func ready(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}

func registerStatus(s *Surface) {
	s.Get("/status", ready)
}

func main() {
	root := chi.NewRouter()
	root.Get("/direct", ready)

	s := NewSurface()
	s.Get("/ready", "mw", ready)
	registerStatus(s)
	s.Group("/v1", func() {
		s.Group("/notes", func() {
			s.Get("/", listItems)
			s.Post("/", createItem)
		})
	})

	inline := &Surface{mux: chi.NewRouter()}
	inline.Get("/ping", ready)
	root.Mount("/inline", inline.mux)

	pipe := &Pipe{r: chi.NewRouter()}
	pipe.Get("/pipe", ready)

	var cat Catalog
	cat.Get("/not-a-route", ready)
	cat.Group("/nope", func() {
		cat.Post("/also-nope", createItem)
	})

	http.ListenAndServe(":8080", root)
}
