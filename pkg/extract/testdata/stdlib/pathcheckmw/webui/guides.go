package webui

import "net/http"

const guidesPathPrefix = "/guides"

func Guides() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == guidesPathPrefix+"/" {
			w.Header().Set("Location", guidesPathPrefix)
			w.WriteHeader(http.StatusMovedPermanently)
			return
		}
		w.WriteHeader(http.StatusOK)
	}
}
