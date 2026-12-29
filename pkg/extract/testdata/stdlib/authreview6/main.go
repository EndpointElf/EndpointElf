package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
)

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /superseded-branch", supersededBranch)
	mux.HandleFunc("GET /reject-no-return", rejectNoReturn)
	mux.HandleFunc("GET /nested-reject", nestedReject)
	mux.HandleFunc("GET /holder-callee", holderCallee)
	mux.HandleFunc("GET /holder-ptr-callee", holderPtrCallee)
	mux.HandleFunc("GET /tuple-ptr-field", tuplePtrField)
	mux.HandleFunc("GET /struct-copy", structCopy)
	mux.HandleFunc("GET /nested-field-ptr", nestedFieldPtr)
	mux.HandleFunc("GET /returning-branch", returningBranch)
	mux.HandleFunc("GET /forward-ten", forwardTen)
	mux.HandleFunc("GET /forward-nine", forwardNine)
	mux.HandleFunc("GET /encoder-cycle", encoderCycle)
	mux.HandleFunc("GET /forward-loop", forwardLoop)
	mux.HandleFunc("GET /forward-switch", forwardSwitch)
	mux.HandleFunc("GET /forward-join-if", forwardJoinIf)
	mux.HandleFunc("GET /inner-swallow", innerSwallowRoute)
	mux.HandleFunc("GET /inner-forward", innerForwardRoute)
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

func supersededBranch(w http.ResponseWriter, r *http.Request) {
	rw := w
	if r.URL.Query().Get("buf") != "" {
		rw = httptest.NewRecorder()
	}
	rw = w
	checkAPIKey(rw, r)
	protected(w, r)
}

func rejectNoReturn(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-API-Key") == "" {
		w.WriteHeader(http.StatusUnauthorized)
	}
	w.WriteHeader(http.StatusCreated)
}

func nestedReject(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-API-Key") == "" {
		if r.URL.Query().Get("x") == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
	}
	w.WriteHeader(http.StatusCreated)
}

type holder struct{ W http.ResponseWriter }

func viaHolder(h holder, r *http.Request) {
	checkAPIKey(h.W, r)
}

func holderCallee(w http.ResponseWriter, r *http.Request) {
	var a holder
	a.W = w
	viaHolder(a, r)
	protected(w, r)
}

func viaHolderPtr(h *holder, r *http.Request) {
	checkAPIKey(h.W, r)
}

func holderPtrCallee(w http.ResponseWriter, r *http.Request) {
	var a holder
	a.W = w
	viaHolderPtr(&a, r)
	protected(w, r)
}

func tuplePtrField(w http.ResponseWriter, r *http.Request) {
	var a, b holder
	a.W = httptest.NewRecorder()
	b.W = httptest.NewRecorder()
	p := &a
	p, p.W = &b, w
	checkAPIKey(a.W, r)
	protected(w, r)
}

func structCopy(w http.ResponseWriter, r *http.Request) {
	var a holder
	a.W = w
	b := a
	checkAPIKey(b.W, r)
	protected(w, r)
}

type nest struct{ H holder }

func nestedFieldPtr(w http.ResponseWriter, r *http.Request) {
	var a nest
	a.H.W = w
	p := &a.H
	p.W = httptest.NewRecorder()
	checkAPIKey(a.H.W, r)
	protected(w, r)
}

func returningBranch(w http.ResponseWriter, r *http.Request) {
	rw := w
	if r.URL.Query().Get("buf") != "" {
		rw = httptest.NewRecorder()
		return
	}
	checkAPIKey(rw, r)
	protected(w, r)
}

type tenForwarded struct{ http.ResponseWriter }

func (c tenForwarded) WriteHeader(code int) {
	fwd1(c.ResponseWriter, code)
}

type nineForwarded struct{ http.ResponseWriter }

func (c nineForwarded) WriteHeader(code int) {
	fwd2(c.ResponseWriter, code)
}

func fwd1(w http.ResponseWriter, code int)  { fwd2(w, code) }
func fwd2(w http.ResponseWriter, code int)  { fwd3(w, code) }
func fwd3(w http.ResponseWriter, code int)  { fwd4(w, code) }
func fwd4(w http.ResponseWriter, code int)  { fwd5(w, code) }
func fwd5(w http.ResponseWriter, code int)  { fwd6(w, code) }
func fwd6(w http.ResponseWriter, code int)  { fwd7(w, code) }
func fwd7(w http.ResponseWriter, code int)  { fwd8(w, code) }
func fwd8(w http.ResponseWriter, code int)  { fwd9(w, code) }
func fwd9(w http.ResponseWriter, code int)  { fwd10(w, code) }
func fwd10(w http.ResponseWriter, code int) { w.WriteHeader(code) }

func forwardTen(w http.ResponseWriter, r *http.Request) {
	checkAPIKey(tenForwarded{w}, r)
	protected(w, r)
}

func forwardNine(w http.ResponseWriter, r *http.Request) {
	checkAPIKey(nineForwarded{w}, r)
	protected(w, r)
}

type cycleEnc struct{ http.ResponseWriter }

func (c cycleEnc) WriteHeader(code int) {
	var x, y http.ResponseWriter
	x = y
	y = x
	_ = json.NewEncoder(c.ResponseWriter).Encode(code)
}

func encoderCycle(w http.ResponseWriter, r *http.Request) {
	checkAPIKey(cycleEnc{w}, r)
	protected(w, r)
}

type loopForwarded struct{ http.ResponseWriter }

func (c loopForwarded) WriteHeader(code int) {
	for i := 0; i < 1; i++ {
		c.ResponseWriter.WriteHeader(code)
	}
}

func forwardLoop(w http.ResponseWriter, r *http.Request) {
	checkAPIKey(loopForwarded{w}, r)
	protected(w, r)
}

type switchForwarded struct{ http.ResponseWriter }

func (c switchForwarded) WriteHeader(code int) {
	switch {
	default:
		c.ResponseWriter.WriteHeader(code)
	}
}

func forwardSwitch(w http.ResponseWriter, r *http.Request) {
	checkAPIKey(switchForwarded{w}, r)
	protected(w, r)
}

type joinIfForwarded struct{ http.ResponseWriter }

func (c joinIfForwarded) WriteHeader(code int) {
	rw := c.ResponseWriter
	if code%2 == 0 {
		rw = httptest.NewRecorder()
	} else {
		rw = httptest.NewRecorder()
	}
	rw.WriteHeader(code)
}

func forwardJoinIf(w http.ResponseWriter, r *http.Request) {
	checkAPIKey(joinIfForwarded{w}, r)
	protected(w, r)
}

type innerSwallow struct{ http.ResponseWriter }

func (innerSwallow) WriteHeader(int) {}

type outerSwallow struct {
	http.ResponseWriter
	inner innerSwallow
}

func (c outerSwallow) WriteHeader(code int) {
	forwardIface(c.inner, code)
}

func forwardIface(w http.ResponseWriter, code int) {
	w.WriteHeader(code)
}

func innerSwallowRoute(w http.ResponseWriter, r *http.Request) {
	checkAPIKey(outerSwallow{w, innerSwallow{w}}, r)
	protected(w, r)
}

type innerFwd struct{ http.ResponseWriter }

func (c innerFwd) WriteHeader(code int) {
	c.ResponseWriter.WriteHeader(code)
}

type outerInnerFwd struct {
	http.ResponseWriter
	inner innerFwd
}

func (c outerInnerFwd) WriteHeader(code int) {
	forwardIface(c.inner, code)
}

func innerForwardRoute(w http.ResponseWriter, r *http.Request) {
	checkAPIKey(outerInnerFwd{w, innerFwd{w}}, r)
	protected(w, r)
}
