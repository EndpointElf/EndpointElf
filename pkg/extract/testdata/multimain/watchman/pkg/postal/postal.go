package postal

import "net/http"

func Parse(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}
