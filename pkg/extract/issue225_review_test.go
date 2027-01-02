package extract_test

import (
	"net/http"
	"testing"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/stretchr/testify/require"
)

func TestExtract_Issue128LoopHelperKeepsPOSTBody(t *testing.T) {
	spec := extractStdlibSrc(t, `package main

import "net/http"

var keys = []string{"a", "b"}

func allowed(r *http.Request) bool {
	for _, k := range keys {
		if r.Header.Get("X-Key") == k {
			return true
		}
	}
	return false
}

func switched(r *http.Request) bool {
	switch r.Header.Get("X-Key") {
	case "a", "b":
		return true
	}
	return false
}

func gated(w http.ResponseWriter, r *http.Request) {
	if allowed(r) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`+"`"+`{"ok":true}`+"`"+`))
		return
	}
	w.WriteHeader(http.StatusUnauthorized)
}

func sw(w http.ResponseWriter, r *http.Request) {
	if switched(r) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`+"`"+`{"ok":true}`+"`"+`))
		return
	}
	w.WriteHeader(http.StatusUnauthorized)
}

func main() {
	http.HandleFunc("POST /loop", gated)
	http.HandleFunc("POST /switch", sw)
	http.ListenAndServe(":8080", nil)
}
`)
	got := indexRoutes(spec)
	for _, key := range []string{"POST /loop", "POST /switch"} {
		rt := got[key]
		ok := responseByStatus(rt, http.StatusOK)
		require.NotNil(t, ok, key)
		require.NotNil(t, bodyForContentType(ok.Body, "application/json"), key)
	}
}

func TestExtract_Issue128NonLiveRequestHelper(t *testing.T) {
	spec := extractStdlibSrc(t, `package main

import "net/http"

func wantsPage(r *http.Request) bool {
	return r.Method == http.MethodGet
}

func probe(w http.ResponseWriter, r *http.Request) {
	dummy, _ := http.NewRequest(http.MethodGet, "/", nil)
	if wantsPage(dummy) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<html>page</html>"))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`+"`"+`{"ok":true}`+"`"+`))
}

func main() {
	http.HandleFunc("GET /probe", probe)
	http.HandleFunc("POST /probe", probe)
	http.ListenAndServe(":8080", nil)
}
`)
	got := indexRoutes(spec)
	postOK := responseByStatus(got["POST /probe"], http.StatusOK)
	require.NotNil(t, postOK)
	require.NotNil(t, bodyForContentType(postOK.Body, "text/html"),
		"helper that inspects a constructed request must not prune POST HTML")
}

func TestExtract_Issue225MCPReview(t *testing.T) {
	spec := extractMCPSrc(t, `package main

import (
	"net/http"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func unusedFactory() http.Handler {
	_ = mcp.NewStreamableHTTPHandler(nil, nil)
	return http.HandlerFunc(plain)
}

func plain(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}

func getOnly(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		s := mcp.NewServer(&mcp.Implementation{Name: "example", Version: "1.0"}, nil)
		mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, nil).ServeHTTP(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/plain")
	_, _ = w.Write([]byte("ok"))
}

type gateway struct {
	h http.Handler
}

func (g *gateway) serve(w http.ResponseWriter, r *http.Request) {
	g.h.ServeHTTP(w, r)
}

func delegate(w http.ResponseWriter, r *http.Request) {
	helper(w, r)
}

func helper(w http.ResponseWriter, r *http.Request) {
	s := mcp.NewServer(&mcp.Implementation{Name: "example", Version: "1.0"}, nil)
	h := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, nil)
	h.ServeHTTP(w, r)
}

func main() {
	s := mcp.NewServer(&mcp.Implementation{Name: "example", Version: "1.0"}, nil)
	mcpH := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, nil)
	plainH := http.HandlerFunc(plain)
	a := &gateway{h: mcpH}
	b := &gateway{h: plainH}

	h := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, nil)
	h = plainH

	http.Handle("/open", mcpH)
	http.Handle("GET /getmcp", mcpH)
	http.Handle("POST /unused", unusedFactory())
	http.HandleFunc("GET /branch", getOnly)
	http.HandleFunc("POST /branch", getOnly)
	http.HandleFunc("POST /via", delegate)
	http.HandleFunc("POST /a", a.serve)
	http.HandleFunc("POST /b", b.serve)
	http.Handle("POST /reassigned", h)
	http.ListenAndServe(":8080", nil)
}
`)
	got := indexRoutes(spec)

	requireMCPJSONRPCPost(t, spec, got["POST /open"])
	require.Contains(t, got, "GET /open")
	require.Contains(t, got, "DELETE /open")

	require.NotContains(t, got, "POST /getmcp")
	getMCP := got["GET /getmcp"]
	require.Nil(t, getMCP.RequestBody)

	unused := got["POST /unused"]
	require.Nil(t, unused.RequestBody, "unused MCP constructor must not overlay JSON-RPC")
	require.True(t, hasStatus(unused, http.StatusNoContent))
	if ok := responseByStatus(unused, http.StatusOK); ok != nil {
		require.NotEqual(t, "JSONRPCResponse", schemaRef(ok.Body))
	}

	postBranch := got["POST /branch"]
	require.Nil(t, postBranch.RequestBody, "GET-only MCP delegation must not overlay POST")
	postOK := responseByStatus(postBranch, http.StatusOK)
	require.NotNil(t, postOK)
	require.NotNil(t, bodyForContentType(postOK.Body, "text/plain"))
	require.Nil(t, bodyForContentType(postOK.Body, "application/json"))

	requireMCPJSONRPCPost(t, spec, got["POST /via"])
	requireMCPJSONRPCPost(t, spec, got["POST /a"])

	plainB := got["POST /b"]
	require.Nil(t, plainB.RequestBody, "plain receiver instance must not inherit MCP overlay")
	requireNoJSONRPCSuccess(t, plainB)

	reassigned := got["POST /reassigned"]
	require.Nil(t, reassigned.RequestBody, "reassigned handler must use the reaching assignment")
	requireNoJSONRPCSuccess(t, reassigned)
}

func requireNoJSONRPCSuccess(t *testing.T, r extract.Route) {
	t.Helper()
	if ok := responseByStatus(r, http.StatusOK); ok != nil {
		require.NotEqual(t, "JSONRPCResponse", schemaRef(ok.Body))
		require.Nil(t, bodyForContentType(ok.Body, "application/json"),
			"plain handler must not gain a JSON-RPC success body")
	}
}

func TestExtract_Issue225MCPGuardedDelegation(t *testing.T) {
	spec := extractMCPSrc(t, `package main

import (
	"net/http"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func writeCORS(w http.ResponseWriter) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
}

func wantsPage(r *http.Request) bool {
	if r == nil || r.Method != http.MethodGet {
		return false
	}
	return r.Header.Get("Accept") == "text/html"
}

func peekToken(r *http.Request) string {
	if r == nil {
		return ""
	}
	return r.Header.Get("X-Peek")
}

func newService(wrap bool) http.Handler {
	s := mcp.NewServer(&mcp.Implementation{Name: "example", Version: "1.0"}, nil)
	h := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, nil)
	var finalHandler http.Handler = h
	if wrap {
		finalHandler = h
	}
	return finalHandler
}

type gateway struct {
	primary http.Handler
	backup  http.Handler
}

func newGateway() *gateway {
	g := &gateway{}
	g.primary = newService(false)
	g.backup = newService(true)
	return g
}

func (g *gateway) wrap() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeCORS(w)
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if wantsPage(r) {
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte("<html>page</html>"))
			return
		}
		_ = peekToken(r)
		if r.Header.Get("X-Key") != "" {
			g.backup.ServeHTTP(w, r)
			return
		}
		if r.Header.Get("X-Anon") != "" {
			g.backup.ServeHTTP(w, r)
			return
		}
		payWrap(g.primary).ServeHTTP(w, r)
	})
}

func payWrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Payment") == "" {
			w.WriteHeader(http.StatusPaymentRequired)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func health(w http.ResponseWriter, r *http.Request) {
	_, _ = w.Write([]byte("ok"))
}

func main() {
	g := newGateway()
	http.Handle("GET /rpc", g.wrap())
	http.Handle("POST /rpc", g.wrap())
	http.Handle("DELETE /rpc", g.wrap())
	http.Handle("OPTIONS /rpc", g.wrap())
	http.HandleFunc("GET /health", health)
	http.ListenAndServe(":8080", nil)
}
`)
	got := indexRoutes(spec)
	requireMCPJSONRPCPost(t, spec, got["POST /rpc"])
	require.True(t, hasStatus(got["POST /rpc"], http.StatusPaymentRequired))

	getOK := responseByStatus(got["GET /rpc"], http.StatusOK)
	require.NotNil(t, getOK)
	require.NotNil(t, bodyForContentType(getOK.Body, "text/html"))
	require.Nil(t, got["GET /rpc"].RequestBody)

	healthRt := got["GET /health"]
	require.Nil(t, healthRt.RequestBody, "unrelated handler must not gain a JSON-RPC body")
}
