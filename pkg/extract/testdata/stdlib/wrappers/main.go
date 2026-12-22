package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"

	"github.com/EndpointElf/EndpointElf/pkg/extract/testdata/stdlib/wrappers/paths"
)

const (
	directoryPath = "/directory"
	newAcctPath   = "/acme/new-acct"
	newNoncePath  = "/acme/new-nonce"
	mtcPath       = "/acme/mtc/"
	getCertPath   = "/get/cert/"
	buildIDPath   = "/build"
	healthzPath   = "/healthz"
	acctPath      = "/acme/acct/"
)

type WFEHandlerFunc func(ctx context.Context, w http.ResponseWriter, r *http.Request)

type srv struct{}

func applyMethods(h http.HandlerFunc, methods []string) http.Handler {
	allowed := make(map[string]bool, len(methods))
	for _, m := range methods {
		allowed[m] = true
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !allowed[r.Method] {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		h(w, r)
	})
}

func (s *srv) HandleFunc(mux *http.ServeMux, pattern string, h http.HandlerFunc, methods ...string) {
	mux.Handle(pattern, applyMethods(h, methods))
}

func (s *srv) routes() http.Handler {
	m := http.NewServeMux()
	s.HandleFunc(m, "/wrapped", s.h, "POST")
	m.HandleFunc("GET /direct", s.h)
	return m
}

func (s *srv) h(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}

type wfe struct{}

func (w *wfe) HandleFunc(mux *http.ServeMux, pattern string, h WFEHandlerFunc, methods ...string) {
	methodsMap := make(map[string]bool)
	for _, m := range methods {
		methodsMap[m] = true
	}
	if methodsMap["GET"] && !methodsMap["HEAD"] {
		methods = append(methods, "HEAD")
		methodsMap["HEAD"] = true
	}
	var handler http.Handler = http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
		if !methodsMap[req.Method] {
			rw.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		h(req.Context(), rw, req)
	})
	if !strings.Contains(pattern, "{") {
		handler = http.StripPrefix(pattern, handler)
	}
	mux.Handle(pattern, handler)
}

func (w *wfe) NewAccount(ctx context.Context, rw http.ResponseWriter, req *http.Request) {
	rw.WriteHeader(http.StatusCreated)
}

func (w *wfe) Directory(ctx context.Context, rw http.ResponseWriter, req *http.Request) {
	rw.WriteHeader(http.StatusOK)
}

func (w *wfe) Nonce(ctx context.Context, rw http.ResponseWriter, req *http.Request) {
	rw.WriteHeader(http.StatusNoContent)
}

func (w *wfe) MerkleTreeCertificate(ctx context.Context, rw http.ResponseWriter, req *http.Request) {
	rw.WriteHeader(http.StatusOK)
}

func (w *wfe) Certificate(ctx context.Context, rw http.ResponseWriter, req *http.Request) {
	rw.WriteHeader(http.StatusOK)
}

func (w *wfe) BuildID(ctx context.Context, rw http.ResponseWriter, req *http.Request) {
	rw.WriteHeader(http.StatusOK)
}

func (w *wfe) Healthz(ctx context.Context, rw http.ResponseWriter, req *http.Request) {
	rw.WriteHeader(http.StatusOK)
}

func (w *wfe) Account(ctx context.Context, rw http.ResponseWriter, req *http.Request) {
	rw.WriteHeader(http.StatusOK)
}

func (w *wfe) Handler() http.Handler {
	m := http.NewServeMux()
	w.HandleFunc(m, newAcctPath, w.NewAccount, "POST")
	w.HandleFunc(m, acctPath, w.Account, "POST")
	w.HandleFunc(m, directoryPath, w.Directory, "GET", "POST")
	w.HandleFunc(m, newNoncePath, w.Nonce, "GET", "POST")
	w.HandleFunc(m, mtcPath+"{acctID}/{orderID}/{mtcLogID}/{mtcSerial}", w.MerkleTreeCertificate, "POST")
	w.HandleFunc(m, getCertPath, w.Certificate, "GET")
	w.HandleFunc(m, buildIDPath, w.BuildID, "GET")
	w.HandleFunc(m, healthzPath, w.Healthz, "GET")
	m.Handle("/", http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	return m
}

type sfe struct{}

func (s *sfe) wrapWithTimeout(h http.Handler) http.Handler {
	return http.TimeoutHandler(h, 0, "timeout")
}

func (s *sfe) handleGet(mux *http.ServeMux, path string, h http.Handler) {
	mux.Handle(fmt.Sprintf("%s %s", http.MethodGet, path), s.wrapWithTimeout(h))
}

func (s *sfe) handlePost(mux *http.ServeMux, path string, h http.Handler) {
	mux.Handle(fmt.Sprintf("%s %s", http.MethodPost, path), s.wrapWithTimeout(h))
}

func (s *sfe) Index(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}

func (s *sfe) UnpauseForm(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}

func (s *sfe) UnpauseSubmit(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}

func (s *sfe) makeOverrideRequestFormHandler(name string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
}

func (s *sfe) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /static/", http.NotFoundHandler())
	s.handleGet(mux, "/", http.HandlerFunc(s.Index))
	s.handleGet(mux, "/build", http.HandlerFunc(s.Index))
	s.handleGet(mux, paths.GetForm, http.HandlerFunc(s.UnpauseForm))
	s.handlePost(mux, "/sfe/v1/do-unpause", http.HandlerFunc(s.UnpauseSubmit))
	s.handleGet(mux, "/sfe/overrides/new-orders", s.makeOverrideRequestFormHandler("orders"))
	return mux
}

func register(mux *http.ServeMux, path string, h http.HandlerFunc) {
	mux.HandleFunc(path, h)
}

func handleDefault(pattern string, h http.Handler) {
	http.Handle(pattern, h)
}

func inner(mux *http.ServeMux, path string, h http.HandlerFunc) {
	mux.HandleFunc(path, h)
}

func outer(mux *http.ServeMux, path string, h http.HandlerFunc) {
	inner(mux, path, h)
}

func multi(mux *http.ServeMux, path string, h http.HandlerFunc, methods ...string) {
	mux.Handle(path, applyMethods(h, methods))
}

func sliceMethods(mux *http.ServeMux, path string, h http.HandlerFunc, methods []string) {
	mux.Handle(path, applyMethods(h, methods))
}

func constMethods(mux *http.ServeMux, path string, h http.HandlerFunc, methods ...string) {
	mux.Handle(path, applyMethods(h, methods))
}

func unusedMethods(mux *http.ServeMux, path string, h http.HandlerFunc, methods ...string) {
	mux.Handle(path, h)
}

func notARoute(mux *http.ServeMux, msg string) {
	_ = mux
	_ = msg
}

func unusedParam(mux *http.ServeMux, path string, h http.HandlerFunc) {
	mux.HandleFunc("/fixed-helper", h)
}

func neverCalled(mux *http.ServeMux, path string, h http.HandlerFunc) {
	mux.HandleFunc(path, h)
}

func unresolvedWrap(mux *http.ServeMux, path string, h http.HandlerFunc) {
	mux.HandleFunc(path, h)
}

func ok(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}

func created(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusCreated)
}

func main() {
	_ = (&srv{}).routes()
	_ = (&wfe{}).Handler()
	_ = (&sfe{}).Handler()

	m := http.NewServeMux()
	register(m, "/pkg-level", ok)
	outer(m, "/nested", ok)
	multi(m, "/multi", ok, "GET", "POST")
	sliceMethods(m, "/slice", ok, []string{"PUT", "PATCH"})
	constMethods(m, "/http-const", ok, http.MethodGet, http.MethodDelete)
	unusedMethods(m, "/unused-methods", ok, "POST", "DELETE")
	notARoute(m, "hello")
	unusedParam(m, "/should-not-appear", ok)
	unresolvedWrap(m, os.Getenv("PREFIX"), ok)
	handleDefault("/default-wrap", http.HandlerFunc(ok))
	_ = created
}
