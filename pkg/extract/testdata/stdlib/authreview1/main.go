package main

import (
	"net/http"
	"net/http/httptest"

	"github.com/EndpointElf/EndpointElf/pkg/extract/testdata/stdlib/authreview1/handlers"
)

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /cross-pkg", handlers.Both)
	mux.HandleFunc("GET /method-expr", methodExpr)
	mux.HandleFunc("GET /variadic", variadic)
	mux.HandleFunc("GET /forward-conv", forwardConvRoute)
	mux.HandleFunc("GET /forward-strip", forwardStripRoute)
	mux.HandleFunc("GET /variadic-range", variadicRange)
	mux.HandleFunc("GET /ntfy-forward", ntfyForward)
	mux.HandleFunc("GET /wrap-struct", wrapStructRoute)
	mux.HandleFunc("GET /dead-closure", deadClosure)
	mux.HandleFunc("GET /alias-next", aliasNextRoute)
	mux.HandleFunc("GET /var-key", varKeyAndBearer)
	mux.HandleFunc("GET /get-public-post-key", getPublicPostKey)
	mux.HandleFunc("POST /get-public-post-key", getPublicPostKey)
	mux.HandleFunc("GET /rewrite-method", rewriteThenAuth)
	mux.HandleFunc("GET /iface-alts", ifaceAlts)
	mux.HandleFunc("GET /writer-header", writerHeader)
	mux.HandleFunc("GET /local-header", localHeader)
	mux.HandleFunc("GET /unrelated-ok", unrelatedOK)
	mux.HandleFunc("GET /discarded-factory-stmt", discardedFactoryStmt)
	mux.HandleFunc("GET /kept-factory-invoke", keptFactoryInvoke)
	mux.HandleFunc("GET /method-value", methodValueRoute)
	mux.HandleFunc("GET /iife-next", iifeNextRoute)
	mux.HandleFunc("GET /choose", chooseRoute)
	mux.HandleFunc("GET /recorder-helper", recorderHelper)
	mux.HandleFunc("GET /ping", ping)
	http.ListenAndServe(":8080", wrapRoot(mux))
}

func ping(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}

func gate(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") == "" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func okHandler(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}

type factory struct{}

func (factory) wrap(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.ServeHTTP(w, r)
	})
}

func methodExpr(w http.ResponseWriter, r *http.Request) {
	factory.wrap(factory{}, http.HandlerFunc(gate)).ServeHTTP(w, r)
}

func wrapMany(hs ...http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if len(hs) == 0 {
			w.WriteHeader(http.StatusOK)
			return
		}
		hs[len(hs)-1].ServeHTTP(w, r)
	})
}

func variadic(w http.ResponseWriter, r *http.Request) {
	wrapMany(http.HandlerFunc(okHandler), http.HandlerFunc(gate)).ServeHTTP(w, r)
}

func wrapRange(hs ...http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for _, h := range hs {
			h.ServeHTTP(w, r)
		}
	})
}

func variadicRange(w http.ResponseWriter, r *http.Request) {
	wrapRange(http.HandlerFunc(gate), http.HandlerFunc(okHandler)).ServeHTTP(w, r)
}

func authorizeTopicWrite(next http.Handler) http.Handler {
	return authorizeTopic(next, "write")
}

func authorizeTopic(next http.Handler, perm string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = perm
		next.ServeHTTP(w, r)
	})
}

func ntfyForward(w http.ResponseWriter, r *http.Request) {
	authorizeTopicWrite(http.HandlerFunc(gate)).ServeHTTP(w, r)
}

func forwardConv(next func(http.ResponseWriter, *http.Request)) http.Handler {
	return http.HandlerFunc(next)
}

func forwardConvRoute(w http.ResponseWriter, r *http.Request) {
	forwardConv(http.HandlerFunc(gate)).ServeHTTP(w, r)
}

func forwardStrip(next http.Handler) http.Handler {
	return http.StripPrefix("/p", next)
}

func forwardStripRoute(w http.ResponseWriter, r *http.Request) {
	forwardStrip(http.HandlerFunc(gate)).ServeHTTP(w, r)
}

type wrapper struct {
	next http.Handler
}

func (w wrapper) ServeHTTP(rw http.ResponseWriter, r *http.Request) {
	w.next.ServeHTTP(rw, r)
}

func wrapStruct(next http.Handler) http.Handler {
	return wrapper{next: next}
}

func wrapStructRoute(w http.ResponseWriter, r *http.Request) {
	wrapStruct(http.HandlerFunc(gate)).ServeHTTP(w, r)
}

func wrapRoot(next http.Handler) http.Handler {
	return wrapper{next: next}
}

func discardDead(next http.Handler) http.Handler {
	dead := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r)
	})
	_ = dead
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
}

func deadClosure(w http.ResponseWriter, r *http.Request) {
	discardDead(http.HandlerFunc(gate)).ServeHTTP(w, r)
}

func aliasNext(next http.Handler) http.Handler {
	n := next
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n.ServeHTTP(w, r)
	})
}

func aliasNextRoute(w http.ResponseWriter, r *http.Request) {
	aliasNext(http.HandlerFunc(gate)).ServeHTTP(w, r)
}

func varKeyAndBearer(w http.ResponseWriter, r *http.Request) {
	key := r.Header.Get("X-API-Key")
	if key == "" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if r.Header.Get("Authorization") == "" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func getPublicPostKey(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		w.WriteHeader(http.StatusOK)
		return
	}
	if r.Header.Get("X-API-Key") == "" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func rewriteThenAuth(w http.ResponseWriter, r *http.Request) {
	r.Method = http.MethodPost
	if r.Method == http.MethodGet {
		if r.Header.Get("X-API-Key") == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
	}
	if r.Header.Get("Authorization") == "" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	w.WriteHeader(http.StatusOK)
}

type Auth interface {
	Check(http.ResponseWriter, *http.Request)
}

type keyAuth struct{}

func (keyAuth) Check(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-API-Key") == "" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
}

type bearerChecker struct{}

func (bearerChecker) Check(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") == "" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
}

type publicAuth struct{}

func (publicAuth) Check(http.ResponseWriter, *http.Request) {}

var pick int

func ifaceAlts(w http.ResponseWriter, r *http.Request) {
	var a Auth
	switch pick {
	case 0:
		a = keyAuth{}
	case 1:
		a = bearerChecker{}
	default:
		a = publicAuth{}
	}
	a.Check(w, r)
	w.WriteHeader(http.StatusOK)
}

func writerHeader(w http.ResponseWriter, r *http.Request) {
	if w.Header().Get("X-API-Key") == "" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if r.Header.Get("Authorization") == "" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func localHeader(w http.ResponseWriter, r *http.Request) {
	h := make(http.Header)
	if h.Get("X-API-Key") == "" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if r.Header.Get("Authorization") == "" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	w.WriteHeader(http.StatusOK)
}

var ok = true

func unrelatedOK(w http.ResponseWriter, r *http.Request) {
	if token := r.Header.Get("X-API-Key"); ok {
		_ = token
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if r.Header.Get("Authorization") == "" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func makeAPIKeyHandler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func discardedFactoryStmt(w http.ResponseWriter, r *http.Request) {
	makeAPIKeyHandler(http.HandlerFunc(okHandler))
	if r.Header.Get("Authorization") == "" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func keptFactoryInvoke(w http.ResponseWriter, r *http.Request) {
	makeAPIKeyHandler(http.HandlerFunc(okHandler)).ServeHTTP(w, r)
}

func wrapMethodValue(next http.Handler) http.Handler {
	return http.HandlerFunc(next.ServeHTTP)
}

func methodValueRoute(w http.ResponseWriter, r *http.Request) {
	wrapMethodValue(http.HandlerFunc(gate)).ServeHTTP(w, r)
}

func wrapIIFE(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		func() { next.ServeHTTP(w, r) }()
	})
}

func iifeNextRoute(w http.ResponseWriter, r *http.Request) {
	wrapIIFE(http.HandlerFunc(gate)).ServeHTTP(w, r)
}

var pickChoose int

func choose() http.Handler {
	if pickChoose == 0 {
		return http.HandlerFunc(gate)
	}
	return http.HandlerFunc(okHandler)
}

func chooseRoute(w http.ResponseWriter, r *http.Request) {
	choose().ServeHTTP(w, r)
}

func checkAPIKey(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-API-Key") == "" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
}

func recorderHelper(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") == "" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	rec := httptest.NewRecorder()
	checkAPIKey(rec, r)
	w.WriteHeader(http.StatusOK)
}
