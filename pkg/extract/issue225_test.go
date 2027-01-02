package extract_test

import (
	"net/http"
	"path/filepath"
	"testing"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/EndpointElf/EndpointElf/pkg/openapi"
	"github.com/stretchr/testify/require"
)

func TestExtract_Issue128HelperGETGuard(t *testing.T) {
	spec := extractStdlibSrc(t, `package main

import "net/http"

func wantsPage(r *http.Request) bool {
	return r.Method == http.MethodGet
}

func isPage(r *http.Request) bool {
	if r.Method != http.MethodGet {
		return false
	}
	return r.Header.Get("Accept") == "text/html"
}

func helper(w http.ResponseWriter, r *http.Request) {
	if wantsPage(r) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<html>page</html>"))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`+"`"+`{"ok":true}`+"`"+`))
}

func nested(w http.ResponseWriter, r *http.Request) {
	if isPage(r) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<html>page</html>"))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`+"`"+`{"ok":true}`+"`"+`))
}

func direct(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<html>page</html>"))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`+"`"+`{"ok":true}`+"`"+`))
}

func main() {
	http.HandleFunc("GET /helper", helper)
	http.HandleFunc("POST /helper", helper)
	http.HandleFunc("GET /nested", nested)
	http.HandleFunc("POST /nested", nested)
	http.HandleFunc("GET /direct", direct)
	http.HandleFunc("POST /direct", direct)
	http.ListenAndServe(":8080", nil)
}
`)
	got := indexRoutes(spec)
	for _, path := range []string{"/helper", "/nested", "/direct"} {
		getOK := responseByStatus(got["GET "+path], http.StatusOK)
		require.NotNil(t, getOK, "GET %s", path)
		require.NotNil(t, bodyForContentType(getOK.Body, "text/html"), "GET %s html", path)

		postOK := responseByStatus(got["POST "+path], http.StatusOK)
		require.NotNil(t, postOK, "POST %s", path)
		require.Nil(t, bodyForContentType(postOK.Body, "text/html"), "POST %s must not leak GET html", path)
		require.NotNil(t, bodyForContentType(postOK.Body, "application/json"), "POST %s json", path)
	}
}

func TestExtract_Issue225MCPStreamableHTTP(t *testing.T) {
	spec := extractMCPSrc(t, issue225MCPSrc)
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /health")
	health := got["GET /health"]
	require.True(t, hasStatus(health, http.StatusOK))
	require.Nil(t, health.RequestBody, "unrelated handler must not gain a JSON-RPC body")
	require.Empty(t, health.Security)

	requireMCPJSONRPCPost(t, spec, got["POST /direct"])
	requireMCPJSONRPCPost(t, spec, got["POST /factory"])
	requireMCPJSONRPCPost(t, spec, got["POST /rpc"])
	requireMCPJSONRPCPost(t, spec, got["POST /pay"])

	post := got["POST /rpc"]
	require.Equal(t, "JSONRPCRequest", schemaRef(post.RequestBody),
		"peek envelope must be replaced with the JSON-RPC request")
	require.True(t, hasStatus(post, http.StatusUnauthorized))
	require.NotEmpty(t, post.Security, "wrapper auth must stay on POST")
	require.True(t, hasParam(post, extract.InHeader, "Authorization") || hasSecurityScheme(post, "bearerAuth") || hasSecurityScheme(post, "apiKeyAuth"))

	pay := got["POST /pay"]
	require.True(t, hasStatus(pay, http.StatusPaymentRequired))
	require.True(t, hasParam(pay, extract.InHeader, "X-Payment"))

	getRPC := got["GET /rpc"]
	getOK := responseByStatus(getRPC, http.StatusOK)
	require.NotNil(t, getOK)
	require.NotNil(t, bodyForContentType(getOK.Body, "text/html"), "GET must keep the HTML page")
	require.Nil(t, getRPC.RequestBody, "GET must not document a JSON-RPC request body")

	del := got["DELETE /rpc"]
	delOK := responseByStatus(del, http.StatusOK)
	require.NotNil(t, delOK, "DELETE must keep a success response")
	require.Nil(t, bodyForContentType(delOK.Body, "text/html"), "DELETE 200 must not be the GET HTML page")
	require.Nil(t, del.RequestBody, "DELETE must not document a JSON-RPC request body")

	doc := openapi.FromSpec(spec)
	require.NotNil(t, doc.Components)
	reqSch := doc.Components.Schemas["JSONRPCRequest"].Value
	require.NotNil(t, reqSch)
	id := reqSch.Properties["id"].Value
	require.NotNil(t, id)
	require.False(t, id.Nullable && len(id.OneOf) > 0 && len(id.AnyOf) == 0,
		"OpenAPI 3.0 oneOf plus nullable does not admit JSON null")
	require.NotEmpty(t, id.AnyOf)
}

func requireMCPJSONRPCPost(t *testing.T, spec *extract.Spec, r extract.Route) {
	t.Helper()
	require.NotNil(t, r.RequestBody)
	require.Equal(t, "application/json", r.RequestBody.ContentType)
	require.True(t, r.RequestBody.Required)
	require.Equal(t, "JSONRPCRequest", schemaRef(r.RequestBody))
	req := bodySchema(spec, r.RequestBody)
	require.NotNil(t, req)
	require.True(t, hasProp(req, "jsonrpc"))
	require.True(t, hasProp(req, "method"))
	require.True(t, hasProp(req, "id"))
	require.True(t, hasProp(req, "params"))
	require.Equal(t, []string{"jsonrpc", "method"}, req.Required)

	ok := responseByStatus(r, http.StatusOK)
	require.NotNil(t, ok)
	require.Nil(t, bodyForContentType(ok.Body, "text/html"), "POST 200 must not be the GET HTML page")
	js := bodyForContentType(ok.Body, "application/json")
	sse := bodyForContentType(ok.Body, "text/event-stream")
	require.NotNil(t, js)
	require.NotNil(t, sse)
	require.Equal(t, "JSONRPCResponse", schemaRef(js))
	require.Equal(t, "JSONRPCResponse", schemaRef(sse))
	resp := bodySchema(spec, js)
	require.NotNil(t, resp)
	require.True(t, hasProp(resp, "jsonrpc"))
	require.True(t, hasProp(resp, "id"))
	require.True(t, hasProp(resp, "result"))
	require.True(t, hasProp(resp, "error"))
	assertJSONRPCIDAllowsNull(t, propSchema(req, "id"))
	assertJSONRPCIDAllowsNull(t, propSchema(resp, "id"))
}

func extractMCPSrc(t *testing.T, src string) *extract.Spec {
	t.Helper()
	return extractMCPFiles(t, map[string]string{"main.go": src})
}

func extractMCPFiles(t *testing.T, files map[string]string) *extract.Spec {
	t.Helper()
	stub, err := filepath.Abs(filepath.Join("testdata", "mcpstub"))
	require.NoError(t, err)
	copied := make(map[string]string, len(files)+1)
	for k, v := range files {
		copied[k] = v
	}
	if _, ok := copied["go.mod"]; !ok {
		copied["go.mod"] = `module example.com/app

go 1.22

require github.com/modelcontextprotocol/go-sdk v0.0.0

replace github.com/modelcontextprotocol/go-sdk => ` + stub + `
`
	}
	dir := writeTempModule(t, copied)
	spec, err := extract.Extract([]string{dir}, extract.Options{Engine: "stdlib"})
	require.NoError(t, err)
	require.NotNil(t, spec)
	return spec
}

const issue225MCPSrc = `package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type EnvelopePeek struct {
	Method string          ` + "`json:\"method\"`" + `
	ID     json.RawMessage ` + "`json:\"id\"`" + `
}

func peekEnvelope(r *http.Request) EnvelopePeek {
	if r == nil || r.Body == nil || r.Method != http.MethodPost {
		return EnvelopePeek{}
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	_ = r.Body.Close()
	r.Body = io.NopCloser(bytes.NewReader(body))
	if err != nil || len(body) == 0 {
		return EnvelopePeek{}
	}
	var peek EnvelopePeek
	_ = json.Unmarshal(body, &peek)
	return peek
}

func isPage(r *http.Request) bool {
	if r == nil || r.Method != http.MethodGet {
		return false
	}
	return r.Header.Get("Accept") == "text/html"
}

type gateway struct {
	h http.Handler
}

func newGateway() *gateway {
	s := mcp.NewServer(&mcp.Implementation{Name: "example", Version: "1.0"}, nil)
	h := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, &mcp.StreamableHTTPOptions{Stateless: true})
	return &gateway{h: h}
}

func newFactory() http.Handler {
	s := mcp.NewServer(&mcp.Implementation{Name: "example", Version: "1.0"}, nil)
	return mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, &mcp.StreamableHTTPOptions{Stateless: true})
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

func (g *gateway) serve(w http.ResponseWriter, r *http.Request) {
	if isPage(r) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<html>page</html>"))
		return
	}
	_ = peekEnvelope(r)
	if r.Header.Get("Authorization") == "" && r.Header.Get("X-API-Key") == "" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	g.h.ServeHTTP(w, r)
}

func (g *gateway) pay(w http.ResponseWriter, r *http.Request) {
	if isPage(r) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<html>page</html>"))
		return
	}
	payWrap(g.h).ServeHTTP(w, r)
}

func health(w http.ResponseWriter, r *http.Request) {
	_, _ = w.Write([]byte("ok"))
}

func main() {
	g := newGateway()
	s := mcp.NewServer(&mcp.Implementation{Name: "example", Version: "1.0"}, nil)
	direct := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, &mcp.StreamableHTTPOptions{Stateless: true})
	http.Handle("POST /direct", direct)
	http.Handle("POST /factory", newFactory())
	http.HandleFunc("POST /rpc", g.serve)
	http.HandleFunc("GET /rpc", g.serve)
	http.HandleFunc("DELETE /rpc", g.serve)
	http.HandleFunc("POST /pay", g.pay)
	http.HandleFunc("GET /health", health)
	http.ListenAndServe(":8080", nil)
}
`

func TestExtract_Issue225MCPGETOnlyOmitsJSONRPCComponents(t *testing.T) {
	spec := extractMCPSrc(t, `package main

import (
	"net/http"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func main() {
	s := mcp.NewServer(&mcp.Implementation{Name: "example", Version: "1.0"}, nil)
	h := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, nil)
	http.Handle("GET /mcp", h)
	http.ListenAndServe(":8080", nil)
}
`)
	require.NotContains(t, spec.Schemas, "JSONRPCRequest")
	require.NotContains(t, spec.Schemas, "JSONRPCResponse")
	got := indexRoutes(spec)
	get := got["GET /mcp"]
	require.Nil(t, get.RequestBody)
}

func TestExtract_Issue225MCPSchemaNameCollision(t *testing.T) {
	spec := extractMCPSrc(t, `package main

import (
	"encoding/json"
	"net/http"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type JSONRPCRequest struct {
	Foo string `+"`json:\"foo\"`"+`
}

type JSONRPCResponse struct {
	Bar string `+"`json:\"bar\"`"+`
}

func user(w http.ResponseWriter, r *http.Request) {
	var req JSONRPCRequest
	_ = json.NewDecoder(r.Body).Decode(&req)
	_ = json.NewEncoder(w).Encode(JSONRPCResponse{Bar: req.Foo})
}

func main() {
	s := mcp.NewServer(&mcp.Implementation{Name: "example", Version: "1.0"}, nil)
	h := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, nil)
	http.HandleFunc("POST /user", user)
	http.Handle("POST /mcp", h)
	http.ListenAndServe(":8080", nil)
}
`)
	got := indexRoutes(spec)
	userRt := got["POST /user"]
	mcpRt := got["POST /mcp"]

	userReq := bodySchema(spec, userRt.RequestBody)
	require.NotNil(t, userReq)
	require.True(t, hasProp(userReq, "foo"), "user JSONRPCRequest must keep its own shape")
	require.False(t, hasProp(userReq, "jsonrpc"))

	mcpReq := bodySchema(spec, mcpRt.RequestBody)
	require.NotNil(t, mcpReq)
	require.True(t, hasProp(mcpReq, "jsonrpc"))
	require.True(t, hasProp(mcpReq, "method"))
	require.False(t, hasProp(mcpReq, "foo"))
	if uref, mref := schemaRef(userRt.RequestBody), schemaRef(mcpRt.RequestBody); uref != "" && mref != "" {
		require.NotEqual(t, uref, mref, "MCP must not reuse the user JSONRPCRequest component")
	}

	userOK := responseByStatus(userRt, http.StatusOK)
	require.NotNil(t, userOK)
	userResp := bodySchema(spec, userOK.Body)
	require.NotNil(t, userResp)
	require.True(t, hasProp(userResp, "bar"), "user JSONRPCResponse must keep its own shape")
	require.False(t, hasProp(userResp, "result"))

	mcpOK := responseByStatus(mcpRt, http.StatusOK)
	require.NotNil(t, mcpOK)
	mcpJSON := bodyForContentType(mcpOK.Body, "application/json")
	mcpResp := bodySchema(spec, mcpJSON)
	require.NotNil(t, mcpResp)
	require.True(t, hasProp(mcpResp, "result"))
	require.False(t, hasProp(mcpResp, "bar"))
	if uref, mref := schemaRef(userOK.Body), schemaRef(mcpJSON); uref != "" && mref != "" {
		require.NotEqual(t, uref, mref, "MCP must not reuse the user JSONRPCResponse component")
	}
}

func assertJSONRPCIDAllowsNull(t *testing.T, id *extract.Schema) {
	t.Helper()
	require.NotNil(t, id)
	if id.Nullable && len(id.OneOf) > 0 {
		require.True(t, oneOfAllowsNull(id.OneOf), "OpenAPI 3.0 oneOf plus nullable does not admit null")
	}
	require.True(t, jsonrpcIDAcceptsNull(id), "JSON-RPC id must allow string, number, or null")
}

func jsonrpcIDAcceptsNull(s *extract.Schema) bool {
	if s == nil {
		return false
	}
	if s.Type == "null" {
		return true
	}
	if len(s.OneOf) == 0 && len(s.AnyOf) == 0 {
		return s.Nullable
	}
	if len(s.AnyOf) > 0 {
		return anySchemaAllowsNull(s.AnyOf)
	}
	return oneOfAllowsNull(s.OneOf)
}

func anySchemaAllowsNull(parts []*extract.Schema) bool {
	for _, p := range parts {
		if jsonrpcIDAcceptsNull(p) {
			return true
		}
	}
	return false
}

func oneOfAllowsNull(parts []*extract.Schema) bool {
	n := 0
	for _, p := range parts {
		if jsonrpcIDAcceptsNull(p) {
			n++
		}
	}
	return n == 1
}
