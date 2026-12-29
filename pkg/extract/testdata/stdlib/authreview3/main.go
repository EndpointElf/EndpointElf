package main

import (
	"net/http"
	"net/http/httptest"
)

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /embedded-writer", embeddedWriter)
	mux.HandleFunc("GET /embedded-named", embeddedNamed)
	mux.HandleFunc("GET /embedded-ptr", embeddedPtr)
	mux.HandleFunc("GET /embedded-direct", embeddedDirect)
	mux.HandleFunc("GET /recorder-composite", recorderComposite)
	mux.HandleFunc("GET /var-writer-alias", varWriterAlias)
	mux.HandleFunc("GET /var-alias-and-bearer", varAliasAndBearer)
	mux.HandleFunc("GET /short-alias-and-bearer", shortAliasAndBearer)
	mux.HandleFunc("GET /discarded-then-assigned", discardedThenAssigned)
	mux.HandleFunc("GET /only-discarded", onlyDiscarded)
	mux.HandleFunc("GET /only-assigned", onlyAssigned)
	mux.HandleFunc("GET /cyclic-writer", cyclicWriterAlias)
	mux.HandleFunc("GET /shared-helper-factory", sharedHelperFactory)
	http.ListenAndServe(":8080", mux)
}

type logged struct{ http.ResponseWriter }

func checkAPIKey(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-API-Key") == "" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
}

func checkBearer(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") == "" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
}

func embeddedWriter(w http.ResponseWriter, r *http.Request) {
	lw := logged{w}
	checkAPIKey(lw, r)
	w.WriteHeader(http.StatusOK)
}

func embeddedNamed(w http.ResponseWriter, r *http.Request) {
	lw := logged{ResponseWriter: w}
	checkAPIKey(lw, r)
	w.WriteHeader(http.StatusOK)
}

func embeddedPtr(w http.ResponseWriter, r *http.Request) {
	lw := &logged{w}
	checkAPIKey(lw, r)
	w.WriteHeader(http.StatusOK)
}

func embeddedDirect(w http.ResponseWriter, r *http.Request) {
	checkAPIKey(logged{w}, r)
	w.WriteHeader(http.StatusOK)
}

func recorderComposite(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") == "" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	rec := httptest.NewRecorder()
	checkAPIKey(logged{rec}, r)
	w.WriteHeader(http.StatusOK)
}

func varWriterAlias(w http.ResponseWriter, r *http.Request) {
	var rw = w
	if r.Header.Get("X-API-Key") == "" {
		rw.WriteHeader(http.StatusUnauthorized)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func varAliasAndBearer(w http.ResponseWriter, r *http.Request) {
	var rw = w
	checkAPIKey(rw, r)
	if r.Header.Get("Authorization") == "" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	w.WriteHeader(http.StatusCreated)
}

func shortAliasAndBearer(w http.ResponseWriter, r *http.Request) {
	rw := w
	checkAPIKey(rw, r)
	if r.Header.Get("Authorization") == "" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	w.WriteHeader(http.StatusCreated)
}

func wrapLeaf(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		next(w, r)
	}
}

func leafOK(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}

func discardedThenAssigned(w http.ResponseWriter, r *http.Request) {
	wrapLeaf(leafOK)
	h := wrapLeaf(leafOK)
	h(w, r)
}

func onlyDiscarded(w http.ResponseWriter, r *http.Request) {
	wrapLeaf(leafOK)
	w.WriteHeader(http.StatusOK)
}

func onlyAssigned(w http.ResponseWriter, r *http.Request) {
	h := wrapLeaf(leafOK)
	h(w, r)
}

func cyclicWriterAlias(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") == "" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	var x, y http.ResponseWriter
	x = y
	y = x
	checkAPIKey(x, r)
	w.WriteHeader(http.StatusOK)
}

var pickShared int

func bothProtected() http.Handler {
	if pickShared == 0 {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			checkBearer(w, r)
			w.WriteHeader(http.StatusOK)
		})
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		checkBearer(w, r)
		w.WriteHeader(http.StatusOK)
	})
}

func sharedHelperFactory(w http.ResponseWriter, r *http.Request) {
	bothProtected().ServeHTTP(w, r)
}
