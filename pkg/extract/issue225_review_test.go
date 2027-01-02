package extract_test

import (
	"net/http"
	"testing"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/EndpointElf/EndpointElf/pkg/openapi"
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
	doc := openapi.FromSpec(spec)
	require.NotNil(t, doc.Paths.Value("/open").Post)
	require.Contains(t, doc.Paths.Value("/open").Post.Description, "defaulted to POST")
	require.NotContains(t, doc.Paths.Value("/open").Post.Description, "defaulted to GET")
	require.NotNil(t, doc.Paths.Value("/open").Delete)
	require.Contains(t, doc.Paths.Value("/open").Delete.Description, "defaulted to DELETE")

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

func TestExtract_Issue225MCPRound2(t *testing.T) {
	spec := extractMCPSrc(t, `package main

import (
	"encoding/json"
	"net/http"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type holder struct {
	unused http.Handler
}

func (h *holder) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}

func newSame() http.Handler {
	s := mcp.NewServer(&mcp.Implementation{Name: "example", Version: "1.0"}, nil)
	h := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, nil)
	var out http.Handler
	if true {
		out = h
	} else {
		out = h
	}
	return out
}

func isGet(r *http.Request) bool {
	return r.Method == http.MethodGet
}

func twice(w http.ResponseWriter, r *http.Request) {
	if isGet(r) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<html>page</html>"))
		return
	}
	if isGet(r) {
		s := mcp.NewServer(&mcp.Implementation{Name: "example", Version: "1.0"}, nil)
		mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, nil).ServeHTTP(w, r)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type Item struct {
	Name string `+"`json:\"name\"`"+`
}

func item(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		var in Item
		_ = json.NewDecoder(r.Body).Decode(&in)
		_ = json.NewEncoder(w).Encode(in)
		return
	}
	s := mcp.NewServer(&mcp.Implementation{Name: "example", Version: "1.0"}, nil)
	mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, nil).ServeHTTP(w, r)
}

func switched(w http.ResponseWriter, r *http.Request) {
	s := mcp.NewServer(&mcp.Implementation{Name: "example", Version: "1.0"}, nil)
	h := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, nil)
	switch r.Method {
	case http.MethodPost:
		h.ServeHTTP(w, r)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func newFromKind(kind string) http.Handler {
	s := mcp.NewServer(&mcp.Implementation{Name: "example", Version: "1.0"}, nil)
	switch kind {
	case "mcp":
		return mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, nil)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
}

func main() {
	http.Handle("POST /holder", &holder{unused: mcp.NewStreamableHTTPHandler(nil, nil)})
	http.Handle("POST /same", newSame())
	http.HandleFunc("POST /twice", twice)
	http.HandleFunc("GET /twice", twice)
	http.HandleFunc("POST /item", item)
	http.HandleFunc("POST /sw", switched)
	http.HandleFunc("GET /sw", switched)
	http.Handle("POST /kind", newFromKind("mcp"))
	http.ListenAndServe(":8080", nil)
}
`)
	got := indexRoutes(spec)

	holder := got["POST /holder"]
	require.Nil(t, holder.RequestBody, "unused MCP field must not overlay JSON-RPC")
	require.True(t, hasStatus(holder, http.StatusNoContent))
	requireNoJSONRPCSuccess(t, holder)

	requireMCPJSONRPCPost(t, spec, got["POST /same"])

	postTwice := got["POST /twice"]
	require.Nil(t, postTwice.RequestBody, "repeated GET helper must not overlay POST")
	require.True(t, hasStatus(postTwice, http.StatusNoContent))
	requireNoJSONRPCSuccess(t, postTwice)

	itemRt := got["POST /item"]
	require.NotNil(t, itemRt.RequestBody)
	require.NotEqual(t, "JSONRPCRequest", schemaRef(itemRt.RequestBody))
	itemSch := bodySchema(spec, itemRt.RequestBody)
	require.NotNil(t, itemSch)
	require.True(t, hasProp(itemSch, "name"))
	require.False(t, hasProp(itemSch, "jsonrpc"))
	itemOK := responseByStatus(itemRt, http.StatusOK)
	require.NotNil(t, itemOK)
	require.NotEqual(t, "JSONRPCResponse", schemaRef(itemOK.Body))
	itemOut := bodySchema(spec, itemOK.Body)
	require.NotNil(t, itemOut)
	require.True(t, hasProp(itemOut, "name"))

	requireMCPJSONRPCPost(t, spec, got["POST /sw"])
	require.Nil(t, got["GET /sw"].RequestBody)
	requireMCPJSONRPCPost(t, spec, got["POST /kind"])
}

func TestExtract_Issue128InterfaceHelperLiveReq(t *testing.T) {
	spec := extractStdlibSrc(t, `package main

import "net/http"

type checker interface {
	IsGet(*http.Request) bool
}

type alpha struct{}

func (alpha) IsGet(r *http.Request) bool {
	return r.Method == http.MethodGet
}

type beta struct{}

func (beta) IsGet(r *http.Request) bool {
	return r.Method == http.MethodGet
}

func pick(which bool) checker {
	if which {
		return alpha{}
	}
	return beta{}
}

func page(w http.ResponseWriter, r *http.Request) {
	c := pick(true)
	if c.IsGet(r) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<html>page</html>"))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`+"`"+`{"ok":true}`+"`"+`))
}

func main() {
	http.HandleFunc("GET /iface", page)
	http.HandleFunc("POST /iface", page)
	http.ListenAndServe(":8080", nil)
}
`)
	got := indexRoutes(spec)
	postOK := responseByStatus(got["POST /iface"], http.StatusOK)
	require.NotNil(t, postOK)
	require.Nil(t, bodyForContentType(postOK.Body, "text/html"),
		"POST must not keep GET HTML when every helper impl agrees")
	require.NotNil(t, bodyForContentType(postOK.Body, "application/json"))
}

func TestExtract_Issue225MCPRound3(t *testing.T) {
	spec := extractMCPSrc(t, `package main

import (
	"net/http"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func plain(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}

type inner struct {
	next http.Handler
}

func (i *inner) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	i.next.ServeHTTP(w, r)
	w.WriteHeader(http.StatusNoContent)
}

type outer struct {
	next http.Handler
}

func (o *outer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	o.next.ServeHTTP(w, r)
}

func broken(w http.ResponseWriter, r *http.Request) {
	s := mcp.NewServer(&mcp.Implementation{Name: "example", Version: "1.0"}, nil)
	h := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, nil)
	switch r.Method {
	case http.MethodPost, http.MethodPut:
		if r.Method == http.MethodPost {
			w.WriteHeader(http.StatusNoContent)
			break
		}
		h.ServeHTTP(w, r)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func fallen(w http.ResponseWriter, r *http.Request) {
	s := mcp.NewServer(&mcp.Implementation{Name: "example", Version: "1.0"}, nil)
	h := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, nil)
	switch r.Method {
	case http.MethodPost:
		fallthrough
	default:
		h.ServeHTTP(w, r)
	}
}

func headed(w http.ResponseWriter, r *http.Request) {
	s := mcp.NewServer(&mcp.Implementation{Name: "example", Version: "1.0"}, nil)
	h := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, nil)
	switch {
	case r.Header.Get("X-MCP") != "":
		h.ServeHTTP(w, r)
	case r.Method == http.MethodPost:
		w.WriteHeader(http.StatusNoContent)
	}
}

func unmatched(w http.ResponseWriter, r *http.Request) {
	s := mcp.NewServer(&mcp.Implementation{Name: "example", Version: "1.0"}, nil)
	h := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, nil)
	switch {
	case r.Header.Get("X-Skip") != "":
		w.WriteHeader(http.StatusNoContent)
		return
	}
	h.ServeHTTP(w, r)
}

func main() {
	s := mcp.NewServer(&mcp.Implementation{Name: "example", Version: "1.0"}, nil)
	mcpH := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, nil)
	plainH := http.HandlerFunc(plain)
	http.Handle("POST /nest", &outer{next: &inner{next: mcpH}})
	http.Handle("POST /plain", &inner{next: plainH})
	http.HandleFunc("POST /brk", broken)
	http.HandleFunc("POST /fall", fallen)
	http.HandleFunc("POST /hdr", headed)
	http.HandleFunc("POST /unmatched", unmatched)
	http.ListenAndServe(":8080", nil)
}
`)
	got := indexRoutes(spec)

	requireMCPJSONRPCPost(t, spec, got["POST /nest"])

	require.Contains(t, got, "POST /plain")
	plainRt := got["POST /plain"]
	require.True(t, hasStatus(plainRt, http.StatusNoContent), "POST /plain must keep 204")
	require.Nil(t, plainRt.RequestBody, "sibling inner instance must not mix into nested MCP lookup")
	requireNoJSONRPCSuccess(t, plainRt)

	require.Contains(t, got, "POST /brk")
	brk := got["POST /brk"]
	require.True(t, hasStatus(brk, http.StatusNoContent), "POST /brk must keep 204")
	require.Nil(t, brk.RequestBody, "POST break must not scan unreachable MCP in the same case")
	requireNoJSONRPCSuccess(t, brk)

	requireMCPJSONRPCPost(t, spec, got["POST /fall"])
	requireMCPJSONRPCPost(t, spec, got["POST /hdr"])
	requireMCPJSONRPCPost(t, spec, got["POST /unmatched"])
}

func TestExtract_Issue225MCPRound4(t *testing.T) {
	spec := extractMCPSrc(t, `package main

import (
	"net/http"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func plain(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}

type inner struct {
	next http.Handler
}

func (i *inner) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	i.next.ServeHTTP(w, r)
}

type outer struct {
	next http.Handler
}

func (o *outer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	(&inner{next: o.next}).ServeHTTP(w, r)
}

func maybeBreak(w http.ResponseWriter, r *http.Request) {
	s := mcp.NewServer(&mcp.Implementation{Name: "example", Version: "1.0"}, nil)
	h := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, nil)
	switch r.Method {
	case http.MethodPost:
		if r.Header.Get("X-Mode") == "" {
			break
		}
		w.WriteHeader(http.StatusNoContent)
		return
	default:
		w.WriteHeader(http.StatusNoContent)
		return
	}
	h.ServeHTTP(w, r)
}

func fallStop(w http.ResponseWriter, r *http.Request) {
	s := mcp.NewServer(&mcp.Implementation{Name: "example", Version: "1.0"}, nil)
	h := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, nil)
	switch r.Method {
	case http.MethodPost:
		fallthrough
	case http.MethodPut:
		w.WriteHeader(http.StatusNoContent)
		return
	}
	h.ServeHTTP(w, r)
}

func main() {
	s := mcp.NewServer(&mcp.Implementation{Name: "example", Version: "1.0"}, nil)
	mcpH := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, nil)
	plainH := http.HandlerFunc(plain)
	http.Handle("POST /via", &outer{next: mcpH})
	http.Handle("POST /plainouter", &outer{next: plainH})
	http.HandleFunc("POST /maybe", maybeBreak)
	http.HandleFunc("POST /fallstop", fallStop)
	http.ListenAndServe(":8080", nil)
}
`)
	got := indexRoutes(spec)

	requireMCPJSONRPCPost(t, spec, got["POST /via"])

	require.Contains(t, got, "POST /plainouter")
	plainOuter := got["POST /plainouter"]
	require.Nil(t, plainOuter.RequestBody, "plain outer instance must not mix into enclosing-recv MCP lookup")
	requireNoJSONRPCSuccess(t, plainOuter)

	requireMCPJSONRPCPost(t, spec, got["POST /maybe"])

	require.Contains(t, got, "POST /fallstop")
	fallStop := got["POST /fallstop"]
	require.True(t, hasStatus(fallStop, http.StatusNoContent), "POST fallthrough to return must keep 204")
	require.Nil(t, fallStop.RequestBody, "fallthrough chain that returns must not scan unreachable MCP")
	requireNoJSONRPCSuccess(t, fallStop)

	imported := extractMCPFiles(t, map[string]string{
		"api/handler.go": `package api

import "net/http"

type G struct {
	MCP http.Handler
}

func (g *G) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	g.MCP.ServeHTTP(w, r)
}
`,
		"main.go": `package main

import (
	"net/http"

	"example.com/app/api"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func main() {
	s := mcp.NewServer(&mcp.Implementation{Name: "example", Version: "1.0"}, nil)
	h := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, nil)
	http.Handle("/mcp", &api.G{MCP: h})
	http.Handle("/inline", &api.G{MCP: mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, nil)})
	http.ListenAndServe(":8080", nil)
}
`,
	})
	imp := indexRoutes(imported)
	require.Contains(t, imp, "GET /mcp")
	require.Contains(t, imp, "POST /mcp")
	require.Contains(t, imp, "DELETE /mcp")
	requireMCPJSONRPCPost(t, imported, imp["POST /mcp"])
	require.Contains(t, imp, "POST /inline")
	requireMCPJSONRPCPost(t, imported, imp["POST /inline"])
}
