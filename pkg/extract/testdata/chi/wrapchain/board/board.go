package board

import (
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
)

// Board wraps a chi mux and prepends a mutable prefix to registrations.
type Board struct {
	mux    *chi.Mux
	prefix string
}

func New() *Board { return &Board{mux: chi.NewRouter()} }

func passthrough(next http.Handler) http.Handler { return next }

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

func (b *Board) join(pattern string) string {
	return b.prefix + pattern
}

func (b *Board) Methods(method, pattern string, handlers ...any) {
	full := b.join(pattern)
	h := lastHandler(handlers...)
	if strings.Contains(method, ",") {
		for _, m := range strings.Split(method, ",") {
			b.mux.With(passthrough).Method(strings.TrimSpace(m), full, h)
		}
		return
	}
	b.mux.With(passthrough).Method(method, full, h)
}

func (b *Board) Get(pattern string, handlers ...any) {
	b.Methods("GET", pattern, handlers...)
}

func (b *Board) Post(pattern string, handlers ...any) {
	b.Methods("POST", pattern, handlers...)
}

func (b *Board) Group(pattern string, fn func()) {
	previous := b.prefix
	b.prefix += pattern
	fn()
	b.prefix = previous
}

func (b *Board) Mount(pattern string, sub *Board) {
	b.mux.With(passthrough).Mount(b.join(pattern), sub.mux)
}

func (b *Board) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b.mux.ServeHTTP(w, r)
}
