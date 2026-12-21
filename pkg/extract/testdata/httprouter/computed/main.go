package main

import (
	"flag"
	"fmt"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/julienschmidt/httprouter"
)

var routePrefix = flag.String("web.route-prefix", "/api", "")

func main() {
	r := httprouter.New()
	r.GET(path.Join(*routePrefix, "/users"), listUsers)
	r.GET(path.Join(*routePrefix, "/health"), health)
	r.POST(fmt.Sprintf("%s/%s", "/fmt", "items"), createItem)
	r.GET(filepath.ToSlash(filepath.Join(*routePrefix, "fp")), health)
	r.GET(strings.TrimSuffix("/trim/", "/"), health)
	r.GET(path.Join(os.Getenv("PREFIX"), "/x"), health)
	r.GET("/ok", health)
}

func listUsers(w http.ResponseWriter, r *http.Request, _ httprouter.Params) {
	w.WriteHeader(http.StatusOK)
}
func health(w http.ResponseWriter, r *http.Request, _ httprouter.Params) {
	w.WriteHeader(http.StatusOK)
}
func createItem(w http.ResponseWriter, r *http.Request, _ httprouter.Params) {
	w.WriteHeader(http.StatusCreated)
}
