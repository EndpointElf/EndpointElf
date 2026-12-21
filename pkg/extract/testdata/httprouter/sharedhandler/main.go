package main

import (
	"net/http"

	"github.com/julienschmidt/httprouter"
)

func main() {
	r := httprouter.New()
	r.GET("/users", shared)
	r.GET("/users/:id", shared)
	r.GET("/files", shared)
	r.GET("/files/*filepath", shared)
}

func shared(w http.ResponseWriter, r *http.Request, ps httprouter.Params) {
	_ = ps.ByName("id")
	_ = ps.ByName("filepath")
	_ = r.URL.Query().Get("expand")
	if r.Header.Get("X-Request-Id") == "" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusOK)
}
