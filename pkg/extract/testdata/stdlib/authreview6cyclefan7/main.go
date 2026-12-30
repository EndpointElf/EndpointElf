package main

import (
	"net/http"
)

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /fanout", fanout)
	http.ListenAndServe(":8080", mux)
}

func checkAPIKey(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-API-Key") == "" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
}

func protected(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") == "" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	w.WriteHeader(http.StatusCreated)
}

type cycleOnlyA struct {
	http.ResponseWriter
	inner *cycleOnlyB
}

func (c cycleOnlyA) WriteHeader(code int) {
	forwardIface(c.inner, code)
}

type cycleOnlyB struct {
	http.ResponseWriter
	inner *cycleOnlyA
}

func (c cycleOnlyB) WriteHeader(code int) {
	forwardIface(c.inner, code)
}

func forwardIface(w http.ResponseWriter, code int) {
	if w != nil {
		w.WriteHeader(code)
	}
}

type fan7 struct{ http.ResponseWriter }

func (c fan7) WriteHeader(code int) {
	cycleOnlyB{c.ResponseWriter, &cycleOnlyA{c.ResponseWriter, &cycleOnlyB{}}}.WriteHeader(code)
	h1(c.ResponseWriter, code)
}

func fanout(w http.ResponseWriter, r *http.Request) {
	checkAPIKey(fan7{w}, r)
	protected(w, r)
}

func h1(w http.ResponseWriter, code int) {
	h2(w, code)
	h2(w, code)
	h2(w, code)
	h2(w, code)
	h2(w, code)
	h2(w, code)
	h2(w, code)
	h2(w, code)
}

func h2(w http.ResponseWriter, code int) {
	h3(w, code)
	h3(w, code)
	h3(w, code)
	h3(w, code)
	h3(w, code)
	h3(w, code)
	h3(w, code)
	h3(w, code)
}

func h3(w http.ResponseWriter, code int) {
	h4(w, code)
	h4(w, code)
	h4(w, code)
	h4(w, code)
	h4(w, code)
	h4(w, code)
	h4(w, code)
	h4(w, code)
}

func h4(w http.ResponseWriter, code int) {
	h5(w, code)
	h5(w, code)
	h5(w, code)
	h5(w, code)
	h5(w, code)
	h5(w, code)
	h5(w, code)
	h5(w, code)
}

func h5(w http.ResponseWriter, code int) {
	h6(w, code)
	h6(w, code)
	h6(w, code)
	h6(w, code)
	h6(w, code)
	h6(w, code)
	h6(w, code)
	h6(w, code)
}

func h6(w http.ResponseWriter, code int) {
	h7(w, code)
	h7(w, code)
	h7(w, code)
	h7(w, code)
	h7(w, code)
	h7(w, code)
	h7(w, code)
	h7(w, code)
}

func h7(w http.ResponseWriter, code int) {
	w.Header().Set("X-Code", http.StatusText(code))
}
