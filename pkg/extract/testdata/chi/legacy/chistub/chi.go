package chi

import "net/http"

type Mux struct{}

func NewRouter() *Mux { return &Mux{} }

func NewMux() *Mux { return &Mux{} }

type Router interface {
	http.Handler
	Use(middlewares ...func(http.Handler) http.Handler)
	With(middlewares ...func(http.Handler) http.Handler) Router
	Group(fn func(r Router)) Router
	Route(pattern string, fn func(r Router)) Router
	Mount(pattern string, h http.Handler)
	Get(pattern string, h http.HandlerFunc)
	Post(pattern string, h http.HandlerFunc)
}

var _ Router = (*Mux)(nil)

func (m *Mux) ServeHTTP(http.ResponseWriter, *http.Request) {}

func (m *Mux) Use(middlewares ...func(http.Handler) http.Handler) {}

func (m *Mux) With(middlewares ...func(http.Handler) http.Handler) Router { return m }

func (m *Mux) Group(fn func(r Router)) Router {
	if fn != nil {
		fn(m)
	}
	return m
}

func (m *Mux) Route(pattern string, fn func(r Router)) Router {
	if fn != nil {
		fn(m)
	}
	return m
}

func (m *Mux) Mount(pattern string, h http.Handler) {}

func (m *Mux) Get(pattern string, h http.HandlerFunc) {}

func (m *Mux) Post(pattern string, h http.HandlerFunc) {}

func URLParam(r *http.Request, key string) string { return "" }
