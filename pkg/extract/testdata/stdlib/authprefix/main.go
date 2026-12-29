package main

import (
	"net/http"
	"strings"
)

func HasPrefix(s, prefix string) bool {
	return strings.HasPrefix(s, prefix)
}

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /decoy-with-authz", decoyWithAuthz)
	mux.HandleFunc("GET /alias-bearer", aliasBearer)
	mux.HandleFunc("GET /header-index", headerIndex)
	mux.HandleFunc("GET /case", caseHeader)
	mux.HandleFunc("GET /local-hasprefix", localHasPrefix)
	mux.HandleFunc("GET /local-alias", localAliasHasPrefix)
	mux.HandleFunc("GET /local-hasprefix-cond", localHasPrefixCond)
	http.ListenAndServe(":8080", mux)
}

func localHasPrefix(w http.ResponseWriter, r *http.Request) {
	auth := r.Header.Get("Authorization")
	_ = HasPrefix(auth, "Bearer ")
	if _, _, ok := r.BasicAuth(); !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func localAliasHasPrefix(w http.ResponseWriter, r *http.Request) {
	HasPrefix := strings.HasPrefix
	auth := r.Header.Get("Authorization")
	_ = HasPrefix(auth, "Bearer ")
	if _, _, ok := r.BasicAuth(); !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func localHasPrefixCond(w http.ResponseWriter, r *http.Request) {
	if !HasPrefix(r.Header.Get("Authorization"), "Basic ") {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	w.WriteHeader(http.StatusOK)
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
