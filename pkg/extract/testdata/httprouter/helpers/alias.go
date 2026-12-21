package main

import (
	hr "github.com/julienschmidt/httprouter"
)

func aliasedRouter() *hr.Router {
	r := hr.New()
	r.GET("/alias", ok)
	return r
}

func init() {
	_ = aliasedRouter()
}
