package main

import (
	"net/http"

	"github.com/julienschmidt/httprouter"
)

func main() {
	r := httprouter.New()
	(*httprouter.Router).GET(r, "/ping", ping)
	(*httprouter.Router).Handle(r, http.MethodGet, "/handle", handleGet)
	(*httprouter.Router).Handler(r, "PUT", "/handler", http.HandlerFunc(handlerPut))
	(*httprouter.Router).HandlerFunc(r, http.MethodPatch, "/handler-func", handlerPatch)
	(*httprouter.Router).ServeFiles(r, "/static/*filepath", http.Dir("."))

	v := httprouter.Router{}
	(*httprouter.Router).GET(&v, "/value", ping)
}

func ping(w http.ResponseWriter, r *http.Request, _ httprouter.Params) {
	w.WriteHeader(http.StatusOK)
}

func handleGet(w http.ResponseWriter, r *http.Request, _ httprouter.Params) {
	w.WriteHeader(http.StatusOK)
}

func handlerPut(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}

func handlerPatch(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusAccepted)
}
