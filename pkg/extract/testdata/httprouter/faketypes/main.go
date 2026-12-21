package main

import (
	"net/http"

	"github.com/julienschmidt/httprouter"
)

type Router struct{}

func (r *Router) GET(path string, h httprouter.Handle)  {}
func (r *Router) POST(path string, h httprouter.Handle) {}
func (r *Router) Handle(method, path string, h httprouter.Handle) {
}

func main() {
	fake := &Router{}
	fake.GET("/fake", ignored)
	fake.POST("/fake", ignored)
	fake.Handle("PUT", "/fake", ignored)

	real := httprouter.New()
	real.GET("/real", realH)
}

func ignored(w http.ResponseWriter, r *http.Request, _ httprouter.Params) {
	w.WriteHeader(http.StatusTeapot)
}

func realH(w http.ResponseWriter, r *http.Request, _ httprouter.Params) {
	w.WriteHeader(http.StatusOK)
}
