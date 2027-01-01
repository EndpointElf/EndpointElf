package main

import (
	"net/http"

	"github.com/go-chi/chi/v5"
)

// Shell wraps a chi mux. Method names are unrelated to chi's API.
type Shell struct {
	mux    *chi.Mux
	prefix string
}

func NewShell() *Shell { return &Shell{mux: chi.NewRouter()} }

func idle(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) }
func made(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusCreated) }

func (s *Shell) Dual(path string, fn http.HandlerFunc) { s.mux.Get(path, fn); s.mux.Post(path, fn) }
func (s *Shell) Show(path string, fn http.HandlerFunc) { s.mux.Get(path, fn) }
func (s *Shell) Prefixed(path string, fn http.HandlerFunc) {
	s.mux.Get("/svc"+path, fn)
}
func (s *Shell) TailFirst(fn http.HandlerFunc, path string) { s.mux.Get(path, fn) }
func (s *Shell) IgnoreArg(path string, fn http.HandlerFunc) { s.mux.Get(path, made) }
func (s *Shell) Cluster(pattern string, fn func()) {
	previous := s.prefix
	s.prefix = previous + pattern
	fn()
	s.prefix = previous
}
func (s *Shell) Attach(pattern string, sub *Shell) { s.mux.Mount(pattern, sub.mux) }

func wire(s *Shell, path string, fn http.HandlerFunc) { s.Show(path, fn) }

func Assemble() *Shell {
	x := NewShell()
	x.Show("/kit", idle)
	return x
}

func main() {
	a := NewShell()
	peer := NewShell()
	a.Dual("/pair", idle)
	a.Show("/plain", idle)
	a.Prefixed("/shifted", idle)
	a.TailFirst(idle, "/tail")
	a.IgnoreArg("/swap", idle)
	a.Cluster("/bucket", func() { peer.Show("/peer", idle) })
	wire(a, "/via", idle)
	solo := Assemble()
	a.Attach("/nested", Assemble())

	root := chi.NewRouter()
	left := NewShell()
	right := NewShell()
	left.Show("/left", idle)
	right.Show("/right", idle)
	root.Mount("/one", left.mux)
	root.Mount("/two", right.mux)

	http.Handle("/", a.mux)
	http.Handle("/solo/", solo.mux)
	http.Handle("/peers/", peer.mux)
	http.Handle("/root/", root)
}
