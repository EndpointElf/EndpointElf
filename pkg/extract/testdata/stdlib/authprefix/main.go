package main

import (
	"net/http"
	"strings"
)

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /decoy-with-authz", decoyWithAuthz)
	mux.HandleFunc("GET /alias-bearer", aliasBearer)
	mux.HandleFunc("GET /header-index", headerIndex)
	mux.HandleFunc("GET /case", caseHeader)
	http.ListenAndServe(":8080", mux)
}

func decoyWithAuthz(w http.ResponseWriter, r *http.Request) {
	_ = r.Header.Get("Authorization")
	if strings.HasPrefix(r.URL.Query().Get("q"), "Basic ") {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func aliasBearer(w http.ResponseWriter, r *http.Request) {
	auth := r.Header.Get("Authorization")
	hdr := auth
	if !strings.HasPrefix(hdr, "Bearer ") {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func headerIndex(w http.ResponseWriter, r *http.Request) {
	vals := r.Header["Authorization"]
	if len(vals) == 0 || !strings.HasPrefix(vals[0], "Bearer ") {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func caseHeader(w http.ResponseWriter, r *http.Request) {
	auth := r.Header.Get("authorization")
	if !strings.HasPrefix(auth, "Bearer ") {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	w.WriteHeader(http.StatusOK)
}
