package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
)

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /holder-split", holderSplit)
	mux.HandleFunc("GET /holder-ptr-alias", holderPtrAlias)
	mux.HandleFunc("GET /holder-nested", holderNested)
	mux.HandleFunc("GET /holder-composite", holderComposite)
	mux.HandleFunc("GET /holder-cond-embed", holderCondEmbed)
	mux.HandleFunc("GET /holder-uncond-embed", holderUncondEmbed)
	mux.HandleFunc("GET /holder-ptr-rebind", holderPtrRebind)
	mux.HandleFunc("GET /holder-ptr-rebind-field", holderPtrRebindField)
	mux.HandleFunc("GET /forward-alias", forwardAlias)
	mux.HandleFunc("GET /forward-alias-reassign", forwardAliasReassign)
	mux.HandleFunc("GET /forward-diamond", forwardDiamond)
	mux.HandleFunc("GET /forward-helper", forwardHelper)
	mux.HandleFunc("GET /forward-alias-recorder", forwardAliasRecorder)
	mux.HandleFunc("GET /forward-helper-recorder", forwardHelperRecorder)
	mux.HandleFunc("GET /forward-cycle", forwardCycle)
	mux.HandleFunc("GET /forward-recursive", forwardRecursive)
	mux.HandleFunc("GET /conditional-reassign", conditionalReassign)
	mux.HandleFunc("GET /conditional-else", conditionalElse)
	mux.HandleFunc("GET /conditional-before", conditionalBefore)
	mux.HandleFunc("GET /unconditional-alias", unconditionalAlias)
	mux.HandleFunc("GET /conditional-only", conditionalOnly)
	mux.HandleFunc("GET /forward-http-error", forwardHTTPError)
	mux.HandleFunc("GET /forward-write", forwardWrite)
	mux.HandleFunc("GET /forward-fprint", forwardFprint)
	mux.HandleFunc("GET /forward-writestring", forwardWriteString)
	mux.HandleFunc("GET /forward-redirect", forwardRedirect)
	mux.HandleFunc("GET /forward-json", forwardJSON)
	mux.HandleFunc("GET /forward-header-only", forwardHeaderOnly)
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

type holder struct{ W http.ResponseWriter }

func holderSplit(w http.ResponseWriter, r *http.Request) {
	var a, b holder
	a.W = w
	b.W = httptest.NewRecorder()
	checkAPIKey(a.W, r)
	protected(w, r)
}

func holderPtrAlias(w http.ResponseWriter, r *http.Request) {
	var a holder
	a.W = w
	p := &a
	p.W = httptest.NewRecorder()
	checkAPIKey(a.W, r)
	protected(w, r)
}

type nest struct{ H holder }

func holderNested(w http.ResponseWriter, r *http.Request) {
	var a, b nest
	a.H.W = w
	b.H.W = httptest.NewRecorder()
	checkAPIKey(a.H.W, r)
	protected(w, r)
}

type logged struct{ http.ResponseWriter }

func holderComposite(w http.ResponseWriter, r *http.Request) {
	checkAPIKey(logged{w}, r)
	protected(w, r)
}

func holderCondEmbed(w http.ResponseWriter, r *http.Request) {
	c := logged{w}
	if r.URL.Query().Get("buf") != "" {
		c.ResponseWriter = httptest.NewRecorder()
	}
	checkAPIKey(c.ResponseWriter, r)
	protected(w, r)
}

func holderUncondEmbed(w http.ResponseWriter, r *http.Request) {
	c := logged{w}
	c.ResponseWriter = httptest.NewRecorder()
	if r.URL.Query().Get("trace") != "" {
		w.Header().Set("X-Trace", "1")
	}
	checkAPIKey(c.ResponseWriter, r)
	protected(w, r)
}

func holderPtrRebind(w http.ResponseWriter, r *http.Request) {
	c := logged{w}
	other := logged{httptest.NewRecorder()}
	p := &c
	p = &other
	_ = p
	checkAPIKey(c.ResponseWriter, r)
	protected(w, r)
}

func holderPtrRebindField(w http.ResponseWriter, r *http.Request) {
	c := logged{w}
	other := logged{httptest.NewRecorder()}
	p := &c
	p = &other
	checkAPIKey(p.ResponseWriter, r)
	protected(w, r)
}

type aliasForwarded struct{ http.ResponseWriter }

func (c aliasForwarded) WriteHeader(code int) {
	rw := c.ResponseWriter
	rw.WriteHeader(code)
}

func forwardAlias(w http.ResponseWriter, r *http.Request) {
	checkAPIKey(aliasForwarded{w}, r)
	protected(w, r)
}

type aliasReassign struct{ http.ResponseWriter }

func (c aliasReassign) WriteHeader(code int) {
	rw := c.ResponseWriter
	rw = httptest.NewRecorder()
	rw.WriteHeader(code)
}

func forwardAliasReassign(w http.ResponseWriter, r *http.Request) {
	checkAPIKey(aliasReassign{w}, r)
	protected(w, r)
}

type diamondForwarded struct{ http.ResponseWriter }

func (c diamondForwarded) WriteHeader(code int) {
	diamondA(c.ResponseWriter, code)
}

func diamondA(w http.ResponseWriter, code int) {
	diamondB(w, code)
	diamondB(w, code)
}

func diamondB(w http.ResponseWriter, code int) {
	diamondC(w, code)
	diamondC(w, code)
}

func diamondC(w http.ResponseWriter, code int) {
	w.WriteHeader(code)
}

func forwardDiamond(w http.ResponseWriter, r *http.Request) {
	checkAPIKey(diamondForwarded{w}, r)
	protected(w, r)
}

type helperForwarded struct{ http.ResponseWriter }

func (c helperForwarded) WriteHeader(code int) {
	forwardWriteHeader(c.ResponseWriter, code)
}

func forwardWriteHeader(w http.ResponseWriter, code int) {
	w.WriteHeader(code)
}

func forwardHelper(w http.ResponseWriter, r *http.Request) {
	checkAPIKey(helperForwarded{w}, r)
	protected(w, r)
}

type aliasRecorder struct{ http.ResponseWriter }

func (c aliasRecorder) WriteHeader(code int) {
	rw := httptest.NewRecorder()
	rw.WriteHeader(code)
}

func forwardAliasRecorder(w http.ResponseWriter, r *http.Request) {
	checkAPIKey(aliasRecorder{w}, r)
	protected(w, r)
}

type helperRecorder struct{ http.ResponseWriter }

func (c helperRecorder) WriteHeader(code int) {
	forwardWriteHeader(httptest.NewRecorder(), code)
}

func forwardHelperRecorder(w http.ResponseWriter, r *http.Request) {
	checkAPIKey(helperRecorder{w}, r)
	protected(w, r)
}

type cycleForwarded struct{ http.ResponseWriter }

func (c cycleForwarded) WriteHeader(code int) {
	rw := c.ResponseWriter
	x := rw
	rw = x
	rw.WriteHeader(code)
}

func forwardCycle(w http.ResponseWriter, r *http.Request) {
	checkAPIKey(cycleForwarded{w}, r)
	protected(w, r)
}

type recursiveForwarded struct{ http.ResponseWriter }

func (c recursiveForwarded) WriteHeader(code int) {
	forwardRecursiveWrite(c.ResponseWriter, code, 0)
}

func forwardRecursiveWrite(w http.ResponseWriter, code int, depth int) {
	if depth > 0 {
		forwardRecursiveWrite(w, code, depth-1)
		return
	}
	w.WriteHeader(code)
}

func forwardRecursive(w http.ResponseWriter, r *http.Request) {
	checkAPIKey(recursiveForwarded{w}, r)
	protected(w, r)
}

func conditionalReassign(w http.ResponseWriter, r *http.Request) {
	rw := w
	if r.URL.Query().Get("buf") != "" {
		rw = httptest.NewRecorder()
	}
	checkAPIKey(rw, r)
	protected(w, r)
}

func conditionalElse(w http.ResponseWriter, r *http.Request) {
	rw := w
	if r.URL.Query().Get("buf") == "" {
		w.Header().Set("X-Trace", "keep")
	} else {
		rw = httptest.NewRecorder()
	}
	checkAPIKey(rw, r)
	protected(w, r)
}

func conditionalBefore(w http.ResponseWriter, r *http.Request) {
	rw := w
	checkAPIKey(rw, r)
	if r.URL.Query().Get("buf") != "" {
		rw = httptest.NewRecorder()
	}
	protected(w, r)
}

func unconditionalAlias(w http.ResponseWriter, r *http.Request) {
	rw := w
	checkAPIKey(rw, r)
	protected(w, r)
}

func conditionalOnly(w http.ResponseWriter, r *http.Request) {
	rw := w
	if r.URL.Query().Get("buf") != "" {
		rw = httptest.NewRecorder()
	}
	checkAPIKey(rw, r)
	w.WriteHeader(http.StatusCreated)
}

type errorForwarded struct{ http.ResponseWriter }

func (c errorForwarded) WriteHeader(code int) {
	http.Error(c.ResponseWriter, http.StatusText(code), code)
}

func forwardHTTPError(w http.ResponseWriter, r *http.Request) {
	checkAPIKey(errorForwarded{w}, r)
	protected(w, r)
}

type writeForwarded struct{ http.ResponseWriter }

func (c writeForwarded) WriteHeader(code int) {
	c.ResponseWriter.Write([]byte(http.StatusText(code)))
}

func forwardWrite(w http.ResponseWriter, r *http.Request) {
	checkAPIKey(writeForwarded{w}, r)
	protected(w, r)
}

type fprintForwarded struct{ http.ResponseWriter }

func (c fprintForwarded) WriteHeader(code int) {
	fmt.Fprint(c.ResponseWriter, http.StatusText(code))
}

func forwardFprint(w http.ResponseWriter, r *http.Request) {
	checkAPIKey(fprintForwarded{w}, r)
	protected(w, r)
}

type writeStringForwarded struct{ http.ResponseWriter }

func (c writeStringForwarded) WriteHeader(code int) {
	io.WriteString(c.ResponseWriter, http.StatusText(code))
}

func forwardWriteString(w http.ResponseWriter, r *http.Request) {
	checkAPIKey(writeStringForwarded{w}, r)
	protected(w, r)
}

type redirectForwarded struct{ http.ResponseWriter }

func (c redirectForwarded) WriteHeader(code int) {
	http.Redirect(c.ResponseWriter, &http.Request{}, "/", code)
}

func forwardRedirect(w http.ResponseWriter, r *http.Request) {
	checkAPIKey(redirectForwarded{w}, r)
	protected(w, r)
}

type jsonForwarded struct{ http.ResponseWriter }

func (c jsonForwarded) WriteHeader(code int) {
	_ = json.NewEncoder(c.ResponseWriter).Encode(code)
}

func forwardJSON(w http.ResponseWriter, r *http.Request) {
	checkAPIKey(jsonForwarded{w}, r)
	protected(w, r)
}

type headerOnly struct{ http.ResponseWriter }

func (c headerOnly) WriteHeader(code int) {
	c.ResponseWriter.Header().Set("X-Code", http.StatusText(code))
}

func forwardHeaderOnly(w http.ResponseWriter, r *http.Request) {
	checkAPIKey(headerOnly{w}, r)
	protected(w, r)
}
