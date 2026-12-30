package main

import (
	"net/http"

	"github.com/julienschmidt/httprouter"
)

func main() {
	r := httprouter.New()
	r.GET("/badges/:owner", badge)
	r.GET("/badges/:owner/:repo_name", badge)
	r.POST("/badges/:owner/stars", star)
	r.GET("/files/*filepath", shared)
	r.GET("/users/:id", shared)
}

func badge(w http.ResponseWriter, r *http.Request, ps httprouter.Params) {
	_ = r.URL.Query().Get("format")
	if r.Header.Get("X-Request-Id") == "" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if ps.ByName("repo_name") != "" {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(ps.ByName("owner") + "/" + ps.ByName("repo_name")))
		return
	}
	w.WriteHeader(http.StatusOK)
	w.Write([]byte(ps.ByName("owner")))
}

func star(w http.ResponseWriter, r *http.Request, ps httprouter.Params) {
	_ = ps.ByName("owner")
	_ = ps.ByName("repo_name")
	w.WriteHeader(http.StatusNoContent)
}

func shared(w http.ResponseWriter, r *http.Request, ps httprouter.Params) {
	_ = ps.ByName("id")
	_ = ps.ByName("filepath")
	w.WriteHeader(http.StatusOK)
}
