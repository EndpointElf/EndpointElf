package mux

import "net/http"

type Router struct{}

type Route struct{}

func NewRouter() *Router { return &Router{} }

func (r *Router) ServeHTTP(http.ResponseWriter, *http.Request) {}

func (r *Router) Handle(path string, h http.Handler) *Route { return &Route{} }

func (r *Router) HandleFunc(path string, h http.HandlerFunc) *Route { return &Route{} }

func (r *Router) Path(path string) *Route { return &Route{} }

func (r *Router) PathPrefix(path string) *Route { return &Route{} }

func (r *Router) Methods(methods ...string) *Route { return &Route{} }

func (r *Router) Handler(h http.Handler) *Route { return &Route{} }

func (r *Router) HandlerFunc(h http.HandlerFunc) *Route { return &Route{} }

func (rt *Route) Handle(path string, h http.Handler) *Route { return rt }

func (rt *Route) HandleFunc(path string, h http.HandlerFunc) *Route { return rt }

func (rt *Route) Path(path string) *Route { return rt }

func (rt *Route) PathPrefix(path string) *Route { return rt }

func (rt *Route) Methods(methods ...string) *Route { return rt }

func (rt *Route) Handler(h http.Handler) *Route { return rt }

func (rt *Route) HandlerFunc(h http.HandlerFunc) *Route { return rt }
