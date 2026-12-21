package main

import (
	. "github.com/julienschmidt/httprouter"
)

func dottedRouter() *Router {
	r := New()
	r.GET("/dot", ok)
	return r
}

func init() {
	_ = dottedRouter()
}
