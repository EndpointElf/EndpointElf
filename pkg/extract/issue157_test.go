package extract_test

import (
	"net/http"
	"testing"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/EndpointElf/EndpointElf/pkg/openapi"
	"github.com/stretchr/testify/require"
)

// Issue 157: mutually exclusive response branches must keep each branch's
// content type with its own schema instead of combining one type with the
// other schema.
const issue157Src = `package main

import (
	"encoding/json"
	"net/http"
)

type Reply struct {
	Result string
}

func inner(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(Reply{Result: "ok"})
}

func outer(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet && r.Header.Get("Accept") == "text/html" {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte("<p>hello</p>"))
		return
	}
	h := http.HandlerFunc(inner)
	h.ServeHTTP(w, r)
}

func either(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Accept") == "text/html" {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte("<p>hello</p>"))
	} else {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(Reply{Result: "ok"})
	}
}

func sameType(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-Alt") == "yes" {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(Reply{Result: "alt"})
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(Reply{Result: "ok"})
}

func main() {
	http.HandleFunc("GET /items", outer)
	http.HandleFunc("POST /items", outer)
	http.HandleFunc("GET /either", either)
	http.HandleFunc("GET /same", sameType)
	http.ListenAndServe(":8080", nil)
}
`

func TestExtract_Issue157ExclusiveBranchContentTypes(t *testing.T) {
	spec := extractStdlibSrc(t, issue157Src)
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /items")
	require.Contains(t, got, "POST /items")
	getOK := responseByStatus(got["GET /items"], http.StatusOK)
	requireExclusiveHTMLAndJSON(t, getOK)
	postOK := responseByStatus(got["POST /items"], http.StatusOK)
	requireJSONReplyOnly(t, postOK)

	doc := openapi.FromSpec(spec)
	get := doc.Paths.Find("/items").Get
	require.NotNil(t, get)
	get200 := get.Responses.Value("200")
	require.NotNil(t, get200)
	require.NotNil(t, get200.Value)
	require.Contains(t, get200.Value.Content, "text/html")
	require.Contains(t, get200.Value.Content, "application/json")
	htmlMT := get200.Value.Content["text/html"]
	require.NotNil(t, htmlMT.Schema)
	require.NotNil(t, htmlMT.Schema.Value)
	require.Equal(t, []string{"string"}, htmlMT.Schema.Value.Type.Slice())
	jsonMT := get200.Value.Content["application/json"]
	require.NotNil(t, jsonMT.Schema)
	require.Equal(t, "#/components/schemas/Reply", jsonMT.Schema.Ref)

	post := doc.Paths.Find("/items").Post
	require.NotNil(t, post)
	post200 := post.Responses.Value("200")
	require.NotNil(t, post200)
	require.NotNil(t, post200.Value)
	require.Contains(t, post200.Value.Content, "application/json")
	require.NotContains(t, post200.Value.Content, "text/html")
	require.Equal(t, "#/components/schemas/Reply", post200.Value.Content["application/json"].Schema.Ref)
}

func TestExtract_Issue157IfElseExclusiveContentTypes(t *testing.T) {
	spec := extractStdlibSrc(t, issue157Src)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /either")
	ok := responseByStatus(got["GET /either"], http.StatusOK)
	requireExclusiveHTMLAndJSON(t, ok)
}

func TestExtract_Issue157SameContentTypeBranches(t *testing.T) {
	spec := extractStdlibSrc(t, issue157Src)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /same")
	ok := responseByStatus(got["GET /same"], http.StatusOK)
	requireJSONReplyOnly(t, ok)
}

func requireExclusiveHTMLAndJSON(t *testing.T, resp *extract.Response) {
	t.Helper()
	require.NotNil(t, resp)
	require.NotNil(t, resp.Body)
	html := bodyForContentType(resp.Body, "text/html")
	js := bodyForContentType(resp.Body, "application/json")
	require.NotNil(t, html, "missing text/html representation")
	require.NotNil(t, js, "missing application/json representation")
	require.Equal(t, "string", schemaType(html))
	require.Empty(t, schemaRef(html), "HTML branch must not take the JSON schema")
	require.Equal(t, "Reply", schemaRef(js))
	require.NotEqual(t, "string", schemaType(js), "JSON branch must not take the HTML string schema")
}

func requireJSONReplyOnly(t *testing.T, resp *extract.Response) {
	t.Helper()
	require.NotNil(t, resp)
	require.NotNil(t, resp.Body)
	require.Equal(t, "application/json", resp.Body.ContentType)
	require.Equal(t, "Reply", schemaRef(resp.Body))
	require.Empty(t, resp.Body.Alternates)
	require.False(t, hasBodyContentType(resp.Body, "text/html"))
}
