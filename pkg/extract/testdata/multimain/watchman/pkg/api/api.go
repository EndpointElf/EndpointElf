package api

import "net/http"

func Search(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}
