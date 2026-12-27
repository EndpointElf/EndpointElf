package srv

import "net/http"

func Start(h http.Handler) {
	http.ListenAndServe(":8080", h)
}
