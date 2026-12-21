package routes

import (
	"net/http"

	"github.com/julienschmidt/httprouter"
)

var Router = httprouter.New()

func init() {
	Router.GET("/pkg", ok)
}

func Register(r *httprouter.Router) {
	r.GET("/cross", ok)
}

func ok(w http.ResponseWriter, r *http.Request, _ httprouter.Params) {
	w.WriteHeader(http.StatusOK)
}
