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

func runtimeStatus() int {
	return http.StatusInternalServerError
}
