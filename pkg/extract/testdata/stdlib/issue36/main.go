package main

import (
	"encoding/json"
	"net/http"
)

type Status struct {
	State string `json:"state"`
}

type statusCode int

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /refresh", refresh)
	mux.HandleFunc("GET /chain", chained)
	mux.HandleFunc("GET /method", (&svc{}).handle)
	mux.HandleFunc("GET /multi", multiName)
	mux.HandleFunc("GET /httperror", errorHelper)
	mux.HandleFunc("GET /reassign", reassignHelper)
	mux.HandleFunc("GET /shadow", shadowHelper)
	mux.HandleFunc("GET /cycle", cycleHelper)
	mux.HandleFunc("GET /variable", variableHelper)
	mux.HandleFunc("GET /named", namedIntHelper)
	mux.HandleFunc("GET /limit", limitHelper)
	mux.HandleFunc("GET /addr", addrHelper)
	mux.HandleFunc("GET /calladdr", callAddrHelper)
	mux.HandleFunc("GET /earlyaddr", earlyAddrHelper)
	mux.HandleFunc("GET /passvalue", passValueHelper)
	mux.HandleFunc("GET /iife", iifeHelper)
	mux.HandleFunc("GET /iifeparam", iifeParamHelper)
	mux.HandleFunc("GET /compositeaddr", compositeAddrHelper)
	mux.HandleFunc("GET /mapaddr", mapAddrHelper)
	mux.HandleFunc("GET /structaddr", structAddrHelper)
	mux.HandleFunc("GET /maybe", maybeThenWrite)
	mux.HandleFunc("GET /alwayswrite", alwaysThenWrite)
	mux.HandleFunc("GET /maybeswitch", maybeSwitchThenWrite)
	mux.HandleFunc("GET /maybemethodswitch", maybeMethodSwitchThenWrite)
	mux.HandleFunc("GET /allswitch", allSwitchThenWrite)
	mux.HandleFunc("GET /narrow", narrowHelper)
	mux.HandleFunc("GET /normalize", normalizeHelper)
	mux.HandleFunc("GET /chainnorm", chainNormalizeHelper)
	mux.HandleFunc("GET /methodexpr", methodExprHelper)
	mux.HandleFunc("GET /methodval", methodValueHelper)
}

func refresh(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-Busy") != "" {
		writeStatus(w, http.StatusConflict, Status{State: "busy"})
		return
	}
	writeStatus(w, http.StatusAccepted, Status{State: "started"})
}

func writeStatus(w http.ResponseWriter, code int, status Status) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(status)
}

func chained(w http.ResponseWriter, r *http.Request) {
	writeVia(w, http.StatusCreated)
}

func writeVia(w http.ResponseWriter, code int) {
	writeHeaderOnly(w, code)
}

func writeHeaderOnly(w http.ResponseWriter, code int) {
	w.WriteHeader(code)
}

type svc struct{}

func (s *svc) handle(w http.ResponseWriter, r *http.Request) {
	s.writeStatus(w, http.StatusNoContent)
}

func (s *svc) writeStatus(w http.ResponseWriter, code int) {
	w.WriteHeader(code)
}

func multiName(w http.ResponseWriter, r *http.Request) {
	writeAB(w, http.StatusTeapot, 3)
}

func writeAB(w http.ResponseWriter, a, b int) {
	_ = b
	w.WriteHeader(a)
}

func errorHelper(w http.ResponseWriter, r *http.Request) {
	writeErr(w, "nope", http.StatusForbidden)
}

func writeErr(w http.ResponseWriter, msg string, code int) {
	http.Error(w, msg, code)
}

func reassignHelper(w http.ResponseWriter, r *http.Request) {
	writeReassign(w, http.StatusCreated)
}

func writeReassign(w http.ResponseWriter, code int) {
	code = runtimeStatus()
	w.WriteHeader(code)
}

func shadowHelper(w http.ResponseWriter, r *http.Request) {
	writeShadow(w, http.StatusAccepted)
}

func writeShadow(w http.ResponseWriter, code int) {
	code := runtimeStatus()
	w.WriteHeader(code)
}

func cycleHelper(w http.ResponseWriter, r *http.Request) {
	rec(w, http.StatusOK)
}

func rec(w http.ResponseWriter, code int) {
	rec(w, code)
	w.WriteHeader(code)
}

var dynamic = http.StatusNoContent

func variableHelper(w http.ResponseWriter, r *http.Request) {
	writeStatus(w, dynamic, Status{State: "x"})
}

func namedIntHelper(w http.ResponseWriter, r *http.Request) {
	writeNamed(w, statusCode(http.StatusBadRequest))
}

func writeNamed(w http.ResponseWriter, code statusCode) {
	w.WriteHeader(int(code))
}

func limitHelper(w http.ResponseWriter, r *http.Request) {
	writeWithLimit(w, http.StatusCreated, 10)
}

func writeWithLimit(w http.ResponseWriter, code int, limit int) {
	_ = limit
	w.WriteHeader(code)
}

func addrHelper(w http.ResponseWriter, r *http.Request) {
	writeAddr(w, http.StatusCreated)
}

func writeAddr(w http.ResponseWriter, code int) {
	p := &code
	*p = runtimeStatus()
	w.WriteHeader(code)
}

func callAddrHelper(w http.ResponseWriter, r *http.Request) {
	writeCallAddr(w, http.StatusCreated)
}

func writeCallAddr(w http.ResponseWriter, code int) {
	overwrite(&code)
	w.WriteHeader(code)
}

func overwrite(p *int) {
	*p = runtimeStatus()
}

func earlyAddrHelper(w http.ResponseWriter, r *http.Request) {
	writeEarlyAddr(w, http.StatusCreated)
}

func writeEarlyAddr(w http.ResponseWriter, code int) {
	w.Header().Set("X-Dummy", takeAddr(&code))
	w.WriteHeader(code)
}

func takeAddr(p *int) string {
	*p = runtimeStatus()
	return "x"
}

func passValueHelper(w http.ResponseWriter, r *http.Request) {
	writePassValue(w, http.StatusCreated)
}

func writePassValue(w http.ResponseWriter, code int) {
	ignore(code)
	w.WriteHeader(code)
}

func ignore(int) {}

func compositeAddrHelper(w http.ResponseWriter, r *http.Request) {
	writeCompositeAddr(w, http.StatusCreated)
}

func writeCompositeAddr(w http.ResponseWriter, code int) {
	overwriteAll([]*int{&code})
	w.WriteHeader(code)
}

func overwriteAll(ps []*int) {
	for _, p := range ps {
		*p = runtimeStatus()
	}
}

func mapAddrHelper(w http.ResponseWriter, r *http.Request) {
	writeMapAddr(w, http.StatusCreated)
}

func writeMapAddr(w http.ResponseWriter, code int) {
	overwriteMap(map[string]*int{"c": &code})
	w.WriteHeader(code)
}

func overwriteMap(m map[string]*int) {
	for _, p := range m {
		*p = runtimeStatus()
	}
}

type addrHolder struct {
	p *int
}

func structAddrHelper(w http.ResponseWriter, r *http.Request) {
	writeStructAddr(w, http.StatusCreated)
}

func writeStructAddr(w http.ResponseWriter, code int) {
	overwriteStruct(addrHolder{p: &code})
	w.WriteHeader(code)
}

func overwriteStruct(h addrHolder) {
	*h.p = runtimeStatus()
}

func iifeHelper(w http.ResponseWriter, r *http.Request) {
	writeIIFE(w, http.StatusCreated)
}

func writeIIFE(w http.ResponseWriter, code int) {
	func() { code = runtimeStatus() }()
	w.WriteHeader(code)
}

func iifeParamHelper(w http.ResponseWriter, r *http.Request) {
	writeIIFEParam(w, http.StatusCreated)
}

func writeIIFEParam(w http.ResponseWriter, code int) {
	func(code int) {
		code = runtimeStatus()
		_ = code
	}(http.StatusTeapot)
	w.WriteHeader(code)
}

func maybeThenWrite(w http.ResponseWriter, r *http.Request) {
	maybe(w, r, http.StatusAccepted)
	_, _ = w.Write([]byte("ok"))
}

func maybe(w http.ResponseWriter, r *http.Request, code int) {
	if r.Header.Get("X-Maybe") != "" {
		w.WriteHeader(code)
	}
}

func alwaysThenWrite(w http.ResponseWriter, r *http.Request) {
	writeHeaderOnly(w, http.StatusAccepted)
	_, _ = w.Write([]byte("ok"))
}

func maybeSwitchThenWrite(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		maybeSwitch(w, r, http.StatusAccepted)
		_, _ = w.Write([]byte("ok"))
	}
}

func maybeSwitch(w http.ResponseWriter, r *http.Request, code int) {
	switch {
	case r.Header.Get("X-Maybe") != "":
		w.WriteHeader(code)
	default:
	}
}

func maybeMethodSwitchThenWrite(w http.ResponseWriter, r *http.Request) {
	maybeMethodSwitch(w, r, http.StatusAccepted)
	_, _ = w.Write([]byte("ok"))
}

func maybeMethodSwitch(w http.ResponseWriter, r *http.Request, code int) {
	switch r.Method {
	case http.MethodGet:
		if r.Header.Get("X-Maybe") != "" {
			w.WriteHeader(code)
		}
	default:
	}
}

func allSwitchThenWrite(w http.ResponseWriter, r *http.Request) {
	allSwitch(w, r, http.StatusAccepted)
	_, _ = w.Write([]byte("ok"))
}

func allSwitch(w http.ResponseWriter, r *http.Request, code int) {
	switch {
	case r.Header.Get("X-A") != "":
		w.WriteHeader(code)
	default:
		w.WriteHeader(code)
	}
}

func narrowHelper(w http.ResponseWriter, r *http.Request) {
	writeNarrow(w, 456)
}

func writeNarrow(w http.ResponseWriter, code int) {
	w.WriteHeader(int(uint8(code)))
}

func normalizeHelper(w http.ResponseWriter, r *http.Request) {
	writeNormalized(w, http.StatusCreated)
}

func writeNormalized(w http.ResponseWriter, code int) {
	w.WriteHeader(normalize(code))
}

func chainNormalizeHelper(w http.ResponseWriter, r *http.Request) {
	writeHeaderOnly(w, normalize(http.StatusCreated))
}

func normalize(code int) int {
	return http.StatusConflict
}

type sender int

func (s sender) send(code int, w http.ResponseWriter) {
	w.WriteHeader(code)
}

func methodExprHelper(w http.ResponseWriter, r *http.Request) {
	sender.send(http.StatusCreated, http.StatusConflict, w)
}

func methodValueHelper(w http.ResponseWriter, r *http.Request) {
	var s sender
	s.send(http.StatusNoContent, w)
}

func runtimeStatus() int {
	return http.StatusInternalServerError
}
