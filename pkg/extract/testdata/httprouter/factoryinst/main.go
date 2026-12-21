package main

import (
	"net/http"

	"github.com/julienschmidt/httprouter"
)

func main() {
	r1 := newAPI()
	r1.GET("/one", one)
	r2 := newAPI()
	r2.GET("/two", two)

	_ = newHandler()
	_ = newHandler()

	p1 := getProto()
	p1.GET("/onlyp", ok)
	_ = getProto()
}

var proto = httprouter.New()

func init() {
	proto.GET("/ping", ok)
	proto.GET("/shared", ok)
}

func getProto() *httprouter.Router {
	return proto
}

func newAPI() *httprouter.Router {
	r := httprouter.New()
	r.GET("/ping", ok)
	return r
}

func newHandler() http.Handler {
	r := httprouter.New()
	r.GET("/ready", ok)
	return r
}

func ok(w http.ResponseWriter, r *http.Request, _ httprouter.Params) {
	w.WriteHeader(http.StatusOK)
}

func one(w http.ResponseWriter, r *http.Request, _ httprouter.Params) {
	w.WriteHeader(http.StatusCreated)
}

func two(w http.ResponseWriter, r *http.Request, _ httprouter.Params) {
	w.WriteHeader(http.StatusAccepted)
}
