package main

import (
	"github.com/gorilla/mux"
)

var routeHandler = mux.NewRouter()

func main() {
	routeHandler.Methods("GET").Path("/posts").HandlerFunc(showPosts)
	registerSignup()
}
