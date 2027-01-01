package sub

import (
	"net/http"

	"github.com/go-chi/chi/v5"
)

func idle(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) }

func NewBox() http.Handler {
	r := chi.NewRouter()
	r.Get("/item", idle)
	return r
}

var H = NewBox()
