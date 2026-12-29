package main

import (
	"net/http"
	"net/http/httptest"
)

func main() {
	mux := http.NewServeMux()
	mux.Handle("GET /named", wrap(http.HandlerFunc(protected)))
	mux.Handle("GET /explicit", wrapExplicit(http.HandlerFunc(protected)))
	mux.Handle("GET /discard-named", wrapDiscard(http.HandlerFunc(protected)))
	mux.Handle("GET /nested-bare", wrapNested(http.HandlerFunc(protected)))
	mux.HandleFunc("GET /reassigned", reassigned)
	mux.HandleFunc("GET /use-before-reassign", useBeforeReassign)
	mux.HandleFunc("GET /stable-alias", stableAlias)
	mux.HandleFunc("GET /override", override)
	mux.HandleFunc("GET /promoted", promoted)
	mux.HandleFunc("GET /forward", forward)
	mux.HandleFunc("GET /ptr-override-ptr", ptrOverridePtr)
	mux.HandleFunc("GET /forward-ptr", forwardPtr)
	http.ListenAndServe(":8080", mux)
}

func protected(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") == "" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	w.WriteHeader(http.StatusCreated)
}

func okPublic(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}

func wrap(next http.Handler) (out http.Handler) {
	out = next
	return
}

func wrapExplicit(next http.Handler) http.Handler {
	return next
}

func wrapDiscard(next http.Handler) (out http.Handler) {
	out = http.HandlerFunc(okPublic)
	return
}

func wrapNested(next http.Handler) http.Handler {
	func() (out http.Handler) {
		out = next
		return
	}()
	return http.HandlerFunc(okPublic)
}

func checkAPIKey(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-API-Key") == "" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
}

type captured struct{ http.ResponseWriter }

func (captured) WriteHeader(int) {}

type logged struct{ http.ResponseWriter }

type forwarded struct{ http.ResponseWriter }

func (c forwarded) WriteHeader(code int) {
	c.ResponseWriter.WriteHeader(code)
}

type ptrCaptured struct{ http.ResponseWriter }

func (*ptrCaptured) WriteHeader(int) {}

type forwardedPtr struct{ http.ResponseWriter }

func (c *forwardedPtr) WriteHeader(code int) {
	c.ResponseWriter.WriteHeader(code)
}

func reassigned(w http.ResponseWriter, r *http.Request) {
	var rw http.ResponseWriter = w
	rw = httptest.NewRecorder()
	checkAPIKey(rw, r)
	protected(w, r)
}

func useBeforeReassign(w http.ResponseWriter, r *http.Request) {
	var rw http.ResponseWriter = w
	checkAPIKey(rw, r)
	rw = httptest.NewRecorder()
	protected(w, r)
}

func stableAlias(w http.ResponseWriter, r *http.Request) {
	var rw http.ResponseWriter = w
	checkAPIKey(rw, r)
	protected(w, r)
}

func override(w http.ResponseWriter, r *http.Request) {
	checkAPIKey(captured{w}, r)
	protected(w, r)
}

func promoted(w http.ResponseWriter, r *http.Request) {
	checkAPIKey(logged{w}, r)
	protected(w, r)
}

func forward(w http.ResponseWriter, r *http.Request) {
	checkAPIKey(forwarded{w}, r)
	protected(w, r)
}

func ptrOverridePtr(w http.ResponseWriter, r *http.Request) {
	checkAPIKey(&ptrCaptured{w}, r)
	protected(w, r)
}

func forwardPtr(w http.ResponseWriter, r *http.Request) {
	checkAPIKey(&forwardedPtr{w}, r)
	protected(w, r)
}
