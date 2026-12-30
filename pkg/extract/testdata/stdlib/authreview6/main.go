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
	mux.HandleFunc("GET /forward-seventeen", forwardSeventeen)
	mux.HandleFunc("GET /forward-sixteen", forwardSixteen)
	mux.HandleFunc("GET /cycle-ab", cycleABRoute)
	mux.HandleFunc("GET /cycle-b", cycleBRoute)
	mux.HandleFunc("GET /encoder-cycle", encoderCycle)
	mux.HandleFunc("GET /forward-loop", forwardLoop)
	mux.HandleFunc("GET /forward-switch", forwardSwitch)
	mux.HandleFunc("GET /forward-switch-assign", forwardSwitchAssign)
	mux.HandleFunc("GET /overwrite-then-branch", overwriteThenBranch)
	mux.HandleFunc("GET /forward-join-if", forwardJoinIf)
	mux.HandleFunc("GET /inner-swallow", innerSwallowRoute)
	mux.HandleFunc("GET /inner-forward", innerForwardRoute)
	mux.HandleFunc("GET /private-then-live", privateThenLive)
	mux.HandleFunc("GET /ptr-branch-both-live", ptrBranchBothLive)
	mux.HandleFunc("GET /ptr-join-write-through", ptrJoinWriteThrough)
	mux.HandleFunc("GET /ptr-join-target-overwrite", ptrJoinTargetOverwrite)
	mux.HandleFunc("GET /ptr-join-weak-live-targets", ptrJoinWeakLiveTargets)
	mux.HandleFunc("GET /ptr-join-weak-live-ptr", ptrJoinWeakLivePtr)
	mux.HandleFunc("GET /ptr-join-struct-clear", ptrJoinStructClear)
	mux.HandleFunc("GET /ptr-join-struct-recorder", ptrJoinStructRecorder)
	mux.HandleFunc("GET /overwrite-recorder-then-branch", overwriteRecorderThenBranch)
	mux.HandleFunc("GET /mixed-live-unsupported", mixedLiveUnsupported)
	mux.HandleFunc("GET /method-cycle-a", methodCycleARoute)
	mux.HandleFunc("GET /method-cycle-b", methodCycleBRoute)
	mux.HandleFunc("GET /recursive-wrapper", recursiveWrapperRoute)
	mux.HandleFunc("GET /loop-never", loopNeverRoute)
	mux.HandleFunc("GET /loop-once-recorder", loopOnceRecorderRoute)
	mux.HandleFunc("GET /loop-field-storage", loopFieldStorageRoute)
	mux.HandleFunc("GET /loop-status-shadow", loopStatusShadowRoute)
	mux.HandleFunc("GET /reassign-same-live-alias", reassignSameLiveAlias)
	mux.HandleFunc("GET /reassign-same-live-alias-no-branch", reassignSameLiveAliasNoBranch)
	mux.HandleFunc("GET /holder-self-field-assign", holderSelfFieldAssign)
	mux.HandleFunc("GET /holder-self-assign", holderSelfAssign)
	mux.HandleFunc("GET /holder-empty-replace", holderEmptyReplace)
	mux.HandleFunc("GET /ptr-join-live-then-target-live", ptrJoinLiveThenTargetLive)
	mux.HandleFunc("GET /ptr-join-live-then-target-private", ptrJoinLiveThenTargetPrivate)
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

type seventeenForwarded struct{ http.ResponseWriter }

func (c seventeenForwarded) WriteHeader(code int) {
	d1(c.ResponseWriter, code)
}

type sixteenForwarded struct{ http.ResponseWriter }

func (c sixteenForwarded) WriteHeader(code int) {
	d2(c.ResponseWriter, code)
}

func d1(w http.ResponseWriter, code int)  { d2(w, code) }
func d2(w http.ResponseWriter, code int)  { d3(w, code) }
func d3(w http.ResponseWriter, code int)  { d4(w, code) }
func d4(w http.ResponseWriter, code int)  { d5(w, code) }
func d5(w http.ResponseWriter, code int)  { d6(w, code) }
func d6(w http.ResponseWriter, code int)  { d7(w, code) }
func d7(w http.ResponseWriter, code int)  { d8(w, code) }
func d8(w http.ResponseWriter, code int)  { d9(w, code) }
func d9(w http.ResponseWriter, code int)  { d10(w, code) }
func d10(w http.ResponseWriter, code int) { d11(w, code) }
func d11(w http.ResponseWriter, code int) { d12(w, code) }
func d12(w http.ResponseWriter, code int) { d13(w, code) }
func d13(w http.ResponseWriter, code int) { d14(w, code) }
func d14(w http.ResponseWriter, code int) { d15(w, code) }
func d15(w http.ResponseWriter, code int) { d16(w, code) }
func d16(w http.ResponseWriter, code int) { d17(w, code) }
func d17(w http.ResponseWriter, code int) { w.WriteHeader(code) }

func forwardSeventeen(w http.ResponseWriter, r *http.Request) {
	checkAPIKey(seventeenForwarded{w}, r)
	protected(w, r)
}

func forwardSixteen(w http.ResponseWriter, r *http.Request) {
	checkAPIKey(sixteenForwarded{w}, r)
	protected(w, r)
}

type cycleAB struct{ http.ResponseWriter }

func (c cycleAB) WriteHeader(code int) {
	cycleA(c.ResponseWriter, code)
}

type cycleBOnly struct{ http.ResponseWriter }

func (c cycleBOnly) WriteHeader(code int) {
	cycleB(c.ResponseWriter, code)
}

func cycleA(w http.ResponseWriter, code int) {
	cycleB(w, code)
	w.WriteHeader(code)
}

func cycleB(w http.ResponseWriter, code int) {
	cycleA(w, code)
}

func cycleABRoute(w http.ResponseWriter, r *http.Request) {
	checkAPIKey(cycleAB{w}, r)
	protected(w, r)
}

func cycleBRoute(w http.ResponseWriter, r *http.Request) {
	checkAPIKey(cycleBOnly{w}, r)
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

type switchAssignForwarded struct{ http.ResponseWriter }

func (c switchAssignForwarded) WriteHeader(code int) {
	var out http.ResponseWriter
	switch {
	default:
		out = c.ResponseWriter
	}
	out.WriteHeader(code)
}

func forwardSwitchAssign(w http.ResponseWriter, r *http.Request) {
	checkAPIKey(switchAssignForwarded{w}, r)
	protected(w, r)
}

func overwriteThenBranch(w http.ResponseWriter, r *http.Request) {
	rw := w
	if r.URL.Query().Get("buf") != "" {
		rw = httptest.NewRecorder()
	}
	rw = w
	if r.URL.Query().Get("other") != "" {
		rw = w
	}
	checkAPIKey(rw, r)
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

func privateThenLive(w http.ResponseWriter, r *http.Request) {
	out := httptest.NewRecorder()
	if r.Header.Get("X-API-Key") == "shadow" {
		out.WriteHeader(http.StatusUnauthorized)
		return
	}
	if r.Header.Get("X-API-Key") == "" {
		w.WriteHeader(http.StatusUnauthorized)
	}
	w.WriteHeader(http.StatusCreated)
}

func ptrBranchBothLive(w http.ResponseWriter, r *http.Request) {
	var a, b holder
	a.W = w
	b.W = w
	p := &a
	if r.URL.Query().Get("b") != "" {
		p = &b
	}
	checkAPIKey(p.W, r)
	protected(w, r)
}

func ptrJoinWriteThrough(w http.ResponseWriter, r *http.Request) {
	var a, b holder
	a.W = w
	b.W = w
	p := &a
	if r.URL.Query().Get("b") != "" {
		p = &b
	}
	p.W = httptest.NewRecorder()
	checkAPIKey(a.W, r)
	protected(w, r)
}

func ptrJoinTargetOverwrite(w http.ResponseWriter, r *http.Request) {
	var a, b holder
	a.W = w
	b.W = w
	p := &a
	if r.URL.Query().Get("b") != "" {
		p = &b
	}
	a.W = httptest.NewRecorder()
	b.W = httptest.NewRecorder()
	checkAPIKey(p.W, r)
	protected(w, r)
}

func ptrJoinWeakLiveTargets(w http.ResponseWriter, r *http.Request) {
	var a, b holder
	a.W = httptest.NewRecorder()
	b.W = httptest.NewRecorder()
	p := &a
	if r.URL.Query().Get("b") != "" {
		p = &b
	}
	p.W = w
	checkAPIKey(a.W, r)
	protected(w, r)
}

func ptrJoinWeakLivePtr(w http.ResponseWriter, r *http.Request) {
	var a, b holder
	a.W = httptest.NewRecorder()
	b.W = httptest.NewRecorder()
	p := &a
	if r.URL.Query().Get("b") != "" {
		p = &b
	}
	p.W = w
	checkAPIKey(p.W, r)
	protected(w, r)
}

func ptrJoinStructClear(w http.ResponseWriter, r *http.Request) {
	var a, b holder
	a.W = w
	b.W = w
	p := &a
	if r.URL.Query().Get("b") != "" {
		p = &b
	}
	a = holder{}
	b = holder{}
	checkAPIKey(p.W, r)
	protected(w, r)
}

func ptrJoinStructRecorder(w http.ResponseWriter, r *http.Request) {
	var a, b holder
	a.W = w
	b.W = w
	p := &a
	if r.URL.Query().Get("b") != "" {
		p = &b
	}
	a = holder{W: httptest.NewRecorder()}
	checkAPIKey(p.W, r)
	protected(w, r)
}

func overwriteRecorderThenBranch(w http.ResponseWriter, r *http.Request) {
	rw := w
	if r.URL.Query().Get("first") != "" {
		rw = httptest.NewRecorder()
	}
	rw = httptest.NewRecorder()
	if r.URL.Query().Get("second") != "" {
		rw = w
	}
	checkAPIKey(rw, r)
	protected(w, r)
}

func mixedLiveUnsupported(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") == "" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	out := httptest.NewRecorder()
	if r.Header.Get("X-API-Key") == "shadow" {
		out.WriteHeader(http.StatusUnauthorized)
		return
	}
	if r.Header.Get("X-API-Key") == "" {
		w.WriteHeader(http.StatusUnauthorized)
	}
	w.WriteHeader(http.StatusCreated)
}

type methodCycleA struct {
	http.ResponseWriter
	inner *methodCycleB
}

func (c methodCycleA) WriteHeader(code int) {
	if c.inner != nil {
		forwardIface(c.inner, code)
	}
	c.ResponseWriter.WriteHeader(code)
}

type methodCycleB struct {
	http.ResponseWriter
	inner *methodCycleA
}

func (c methodCycleB) WriteHeader(code int) {
	forwardIface(c.inner, code)
}

func methodCycleARoute(w http.ResponseWriter, r *http.Request) {
	checkAPIKey(methodCycleA{ResponseWriter: w}, r)
	protected(w, r)
}

func methodCycleBRoute(w http.ResponseWriter, r *http.Request) {
	checkAPIKey(methodCycleB{ResponseWriter: w, inner: &methodCycleA{ResponseWriter: w}}, r)
	protected(w, r)
}

type recWrap struct {
	http.ResponseWriter
	inner *recWrap
}

func (c *recWrap) WriteHeader(code int) {
	if c.inner != nil {
		forwardIface(c.inner, code)
	} else {
		c.ResponseWriter.WriteHeader(code)
	}
}

func recursiveWrapperRoute(w http.ResponseWriter, r *http.Request) {
	checkAPIKey(&recWrap{ResponseWriter: w}, r)
	protected(w, r)
}

type loopNever struct{ http.ResponseWriter }

func (c loopNever) WriteHeader(code int) {
	for i := 0; i < 0; i++ {
		c = loopNever{httptest.NewRecorder()}
	}
	c.ResponseWriter.WriteHeader(code)
}

func loopNeverRoute(w http.ResponseWriter, r *http.Request) {
	checkAPIKey(loopNever{w}, r)
	protected(w, r)
}

type loopOnceRecorder struct{ http.ResponseWriter }

func (c loopOnceRecorder) WriteHeader(code int) {
	for i := 0; i < 1; i++ {
		c = loopOnceRecorder{httptest.NewRecorder()}
	}
	c.ResponseWriter.WriteHeader(code)
}

func loopOnceRecorderRoute(w http.ResponseWriter, r *http.Request) {
	checkAPIKey(loopOnceRecorder{w}, r)
	protected(w, r)
}

type loopFieldState struct{ N int }

type loopFields struct{ http.ResponseWriter }

func (c loopFields) WriteHeader(code int) {
	a, b := loopFieldState{}, loopFieldState{N: 1}
	for a.N = 0; b.N > 0; b.N-- {
		c = loopFields{httptest.NewRecorder()}
	}
	c.ResponseWriter.WriteHeader(code)
}

func loopFieldStorageRoute(w http.ResponseWriter, r *http.Request) {
	checkAPIKey(loopFields{w}, r)
	protected(w, r)
}

type loopShadow struct{ http.ResponseWriter }

func (c loopShadow) WriteHeader(code int) {
	StatusOK := 0
	for i := 1; i > StatusOK; i-- {
		c = loopShadow{httptest.NewRecorder()}
	}
	c.ResponseWriter.WriteHeader(code)
}

func loopStatusShadowRoute(w http.ResponseWriter, r *http.Request) {
	checkAPIKey(loopShadow{w}, r)
	protected(w, r)
}

func reassignSameLiveAlias(w http.ResponseWriter, r *http.Request) {
	out := w
	rw := out
	if r.URL.Query().Get("cond") != "" {
		rw = out
	}
	checkAPIKey(rw, r)
	protected(w, r)
}

func reassignSameLiveAliasNoBranch(w http.ResponseWriter, r *http.Request) {
	out := w
	rw := out
	checkAPIKey(rw, r)
	protected(w, r)
}

func holderSelfFieldAssign(w http.ResponseWriter, r *http.Request) {
	var a holder
	a.W = w
	a = holder{W: a.W}
	checkAPIKey(a.W, r)
	protected(w, r)
}

func holderSelfAssign(w http.ResponseWriter, r *http.Request) {
	var a holder
	a.W = w
	a = a
	checkAPIKey(a.W, r)
	protected(w, r)
}

func holderEmptyReplace(w http.ResponseWriter, r *http.Request) {
	var a holder
	a.W = w
	a = holder{}
	checkAPIKey(a.W, r)
	protected(w, r)
}

func ptrJoinLiveThenTargetLive(w http.ResponseWriter, r *http.Request) {
	var a, b holder
	a.W = httptest.NewRecorder()
	b.W = httptest.NewRecorder()
	p := &a
	if r.URL.Query().Get("b") != "" {
		p = &b
	}
	p.W = w
	a.W = w
	checkAPIKey(p.W, r)
	protected(w, r)
}

func ptrJoinLiveThenTargetPrivate(w http.ResponseWriter, r *http.Request) {
	var a, b holder
	a.W = httptest.NewRecorder()
	b.W = httptest.NewRecorder()
	p := &a
	if r.URL.Query().Get("b") != "" {
		p = &b
	}
	p.W = w
	a.W = httptest.NewRecorder()
	checkAPIKey(p.W, r)
	protected(w, r)
}
