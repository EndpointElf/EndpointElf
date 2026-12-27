package main

import (
	"net/http"

	"example.com/rpcserve/pkg/rpc"
	"example.com/rpcserve/pkg/shared"
)

var srv http.Server

func main() {
	_ = shared.Name
	s := rpc.New()
	_ = s.Serve()
	srv.Handler = http.HandlerFunc(root)
}

func root(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/rpcping" {
		w.WriteHeader(http.StatusOK)
		return
	}
	w.WriteHeader(http.StatusNotFound)
}
