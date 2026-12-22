package dual

import (
	"net/http"

	"github.com/gorilla/mux"
)

func Dual(r1, r2 *mux.Router, path string, h http.HandlerFunc) {
	r1.HandleFunc(path, h)
	r2.HandleFunc(path, h)
}
