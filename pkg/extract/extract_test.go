package extract_test

import (
	"net/http"
	"path/filepath"
	"testing"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/stretchr/testify/require"

	_ "github.com/gorilla/mux"
)

func TestExtract_StdlibBasic(t *testing.T) {
	spec := mustExtract(t, "stdlib/basic", extract.Options{Engine: "stdlib"})

	got := indexRoutes(spec)
	require.Contains(t, got, "GET /home")
	require.Contains(t, got, "GET /about")
	require.Contains(t, got, "POST /contact")
	require.Contains(t, got, "GET /users/{id}")
	require.Contains(t, got, "DELETE /users/{id}")

	contact := got["POST /contact"]
	require.NotNil(t, contact.RequestBody)
	require.Equal(t, "application/json", contact.RequestBody.ContentType)
	require.True(t, hasStatus(contact, http.StatusBadRequest))
	require.True(t, hasStatus(contact, http.StatusCreated))

	user := got["GET /users/{id}"]
	require.True(t, hasParam(user, extract.InPath, "id"))
	require.True(t, hasParam(user, extract.InQuery, "expand"))
	require.True(t, hasStatus(user, http.StatusOK))
	require.True(t, hasStatus(user, http.StatusBadRequest))

	del := got["DELETE /users/{id}"]
	require.True(t, hasStatus(del, http.StatusNoContent))
	require.True(t, hasParam(del, extract.InPath, "id"))
}

func TestExtract_StdlibDefaultMux(t *testing.T) {
	spec := mustExtract(t, "stdlib/defaultmux", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /health")
	require.Contains(t, got, "GET /ready")

	ready := got["GET /ready"]
	require.True(t, hasParam(ready, extract.InHeader, "X-Probe"))
	require.True(t, hasStatus(ready, http.StatusForbidden))
	require.True(t, hasStatus(ready, http.StatusNoContent))
}

func TestExtract_StdlibPathCheck(t *testing.T) {
	spec := mustExtract(t, "stdlib/pathcheck", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /ping")
	ping := got["GET /ping"]
	require.True(t, hasStatus(ping, http.StatusOK))
	require.True(t, hasStatus(ping, http.StatusBadRequest))
}

func TestExtract_GorillaBasic(t *testing.T) {
	spec := mustExtract(t, "gorilla/basic", extract.Options{Engine: "gorilla"})
	require.Len(t, spec.Routes, 1)

	r := spec.Routes[0]
	require.Equal(t, "GET", r.Method)
	require.Equal(t, "/ping", r.Path)
	require.Equal(t, extract.FrameworkGorilla, r.Framework)
	require.True(t, hasStatus(r, http.StatusOK))
	require.True(t, hasStatus(r, http.StatusTemporaryRedirect))
	require.True(t, hasStatus(r, http.StatusNoContent))
}

func TestExtract_GorillaMultifile(t *testing.T) {
	spec := mustExtract(t, "gorilla/multifile", extract.Options{})
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /posts")
	require.Contains(t, got, "POST /signup")

	posts := got["GET /posts"]
	require.True(t, hasStatus(posts, http.StatusOK))

	signup := got["POST /signup"]
	require.NotNil(t, signup.RequestBody)
	require.Equal(t, "application/json", signup.RequestBody.ContentType)
	require.True(t, hasStatus(signup, http.StatusOK))
	require.True(t, hasStatus(signup, http.StatusBadRequest))
	require.Contains(t, spec.Schemas, "SignupParams")
	require.Contains(t, spec.Schemas, "SignupResponse")
}

func TestExtract_GorillaHeaders(t *testing.T) {
	spec := mustExtract(t, "gorilla/headers", extract.Options{Engine: "gorilla"})
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /headers")
	require.Contains(t, got, "GET /headers1")
	require.Contains(t, got, "GET /headers2")
	require.Contains(t, got, "PUT /header-in-block")

	h := got["GET /headers"]
	require.True(t, hasParam(h, extract.InHeader, "X-Needed"))

	h1 := got["GET /headers1"]
	require.True(t, hasParam(h1, extract.InHeader, "X-Needed"))
	require.True(t, hasParam(h1, extract.InHeader, "X-Needed2"))

	h2 := got["GET /headers2"]
	require.True(t, hasParam(h2, extract.InHeader, "X-Needed"))
	require.True(t, hasParam(h2, extract.InHeader, "X-Needed2"))
	require.True(t, hasStatus(h2, http.StatusOK))
	require.True(t, hasStatus(h2, http.StatusNoContent))

	block := got["PUT /header-in-block"]
	require.True(t, hasParam(block, extract.InHeader, "X-User-Id"))
	require.True(t, hasStatus(block, http.StatusForbidden))
	require.True(t, hasStatus(block, http.StatusOK))
}

func TestExtract_GorillaStructMethods(t *testing.T) {
	spec := mustExtract(t, "gorilla/structmethods", extract.Options{Engine: "gorilla"})
	require.Len(t, spec.Routes, 1)

	r := spec.Routes[0]
	require.Equal(t, "POST", r.Method)
	require.Equal(t, "/accounts/{accountID}/bank-accounts/{bankAccountID}/verify", r.Path)
	require.Equal(t, "instantverify.initiate", r.Name)
	require.True(t, hasParam(r, extract.InPath, "accountID"))
	require.True(t, hasParam(r, extract.InPath, "bankAccountID"))
	require.True(t, hasStatus(r, http.StatusBadRequest))
}

func TestExtract_GorillaSubrouter(t *testing.T) {
	spec := mustExtract(t, "gorilla/subrouter", extract.Options{Engine: "gorilla"})
	got := indexRoutes(spec)

	want := []string{
		"GET /",
		"GET /struct",
		"GET /json",
		"GET /query",
		"GET /user",
		"POST /submit",
		"GET /path/{id}",
		"GET /closure",
		"GET /sub/resource",
		"GET /sub/other-subresource",
		"GET /sub2/resource",
		"GET /match",
		"GET /multiple-responses",
	}
	for _, key := range want {
		require.Contains(t, got, key, "missing route %s", key)
	}

	require.True(t, hasParam(got["GET /path/{id}"], extract.InPath, "id"))
	require.True(t, hasParam(got["GET /query"], extract.InQuery, "param"))
	require.True(t, hasParam(got["GET /user"], extract.InHeader, "X-User-Id"))
	require.True(t, hasParam(got["POST /submit"], extract.InHeader, "Content-Type"))
	require.True(t, hasStatus(got["GET /user"], http.StatusCreated))
	require.True(t, hasStatus(got["POST /submit"], http.StatusAccepted))
	require.True(t, hasStatus(got["GET /sub/other-subresource"], http.StatusNoContent))
	require.True(t, hasStatus(got["GET /multiple-responses"], http.StatusOK))
	require.True(t, hasStatus(got["GET /multiple-responses"], http.StatusBadRequest))
}

func TestExtract_GorillaChainOrder(t *testing.T) {
	spec := mustExtract(t, "gorilla/chainorder", extract.Options{Engine: "gorilla"})
	got := indexRoutes(spec)

	// Methods/Headers/Queries after HandleFunc are part of the same route.
	// A reversed chain must not also emit a default GET.
	post := got["POST /items"]
	require.Equal(t, "POST", post.Method)
	require.False(t, post.MethodDefaulted)
	_, dupGET := got["GET /items"]
	require.False(t, dupGET)

	item := got["GET /items/{id}"]
	require.False(t, item.MethodDefaulted)
	require.True(t, hasParam(item, extract.InPath, "id"))
	put := got["PUT /items/{id}"]
	require.False(t, put.MethodDefaulted)
	require.True(t, hasParam(put, extract.InPath, "id"))

	secure := got["POST /secure"]
	require.False(t, secure.MethodDefaulted)
	require.True(t, hasParam(secure, extract.InHeader, "X-Token"))

	search := got["GET /search"]
	require.False(t, search.MethodDefaulted)
	require.True(t, hasParam(search, extract.InQuery, "q"))

	// Stored PathPrefix is a prefix for a later Path, and Path segments concatenate.
	require.Contains(t, got, "DELETE /api/users/{id}")
	require.True(t, hasParam(got["DELETE /api/users/{id}"], extract.InPath, "id"))
	require.Contains(t, got, "GET /v1/health")
	require.NotContains(t, got, "GET /health")
	require.Contains(t, got, "PUT /api/accounts/{id}")
	require.True(t, hasParam(got["PUT /api/accounts/{id}"], extract.InPath, "id"))
	require.Contains(t, got, "GET /api/widgets")
	require.Contains(t, got, "PATCH /left/right")

	// Parentheses around a chain still belong to one route.
	require.Contains(t, got, "OPTIONS /wrapped")
	require.NotContains(t, got, "GET /wrapped")
}

func TestExtract_GorillaComments(t *testing.T) {
	spec := mustExtract(t, "gorilla/comments", extract.Options{Engine: "gorilla"})
	require.Len(t, spec.Routes, 1)

	r := spec.Routes[0]
	require.Equal(t, "POST", r.Method)
	require.Equal(t, "/comments", r.Path)
	require.True(t, hasParam(r, extract.InHeader, "X-User-Id"))
	require.NotNil(t, r.RequestBody)
	require.Equal(t, "application/json", r.RequestBody.ContentType)
	require.NotNil(t, r.RequestBody.Schema)
	require.Equal(t, "CreateComment", r.RequestBody.Schema.Ref)
	require.True(t, hasStatus(r, http.StatusOK))
	require.True(t, hasStatus(r, http.StatusBadRequest))
	ok := responseByStatus(r, http.StatusOK)
	require.NotNil(t, ok.Body)
	require.Equal(t, "application/json", ok.Body.ContentType)
	require.Equal(t, "Comment", ok.Body.Schema.Ref)
	require.Contains(t, spec.Schemas, "CreateComment")
	require.Contains(t, spec.Schemas, "Comment")

	comment := spec.Schemas["Comment"]
	require.NotNil(t, comment)
	var createdAt *extract.Schema
	for _, p := range comment.Properties {
		if p.Name == "createdAt" {
			createdAt = p.Schema
		}
	}
	require.NotNil(t, createdAt)
	require.Equal(t, "string", createdAt.Type)
	require.Equal(t, "date-time", createdAt.Format)
}

func TestExtract_StdlibBodies(t *testing.T) {
	spec := mustExtract(t, "stdlib/bodies", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)

	jsonBook := got["GET /books/{id}"]
	ok := responseByStatus(jsonBook, http.StatusOK)
	require.NotNil(t, ok)
	require.NotNil(t, ok.Body)
	require.Equal(t, "application/json", ok.Body.ContentType)
	require.NotNil(t, ok.Body.Schema)
	require.Equal(t, "Book", ok.Body.Schema.Ref)
	require.Equal(t, map[string]any{"isbn": "978-0", "title": "Go", "pages": 200}, ok.Body.Example)
	require.Contains(t, spec.Schemas, "Book")
	book := spec.Schemas["Book"]
	require.True(t, hasProp(book, "isbn"))
	require.True(t, hasProp(book, "title"))
	require.False(t, hasProp(book, "XMLName"))

	xmlBook := got["GET /books/{id}.xml"]
	xmlOK := responseByStatus(xmlBook, http.StatusOK)
	require.NotNil(t, xmlOK)
	require.NotNil(t, xmlOK.Body)
	require.Equal(t, "application/xml", xmlOK.Body.ContentType)
	require.Equal(t, "Book", xmlOK.Body.Schema.Ref)
	require.Equal(t, map[string]any{"isbn": "978-0", "title": "Go"}, xmlOK.Body.Example)

	raw := got["GET /books/{id}/raw"]
	rawOK := responseByStatus(raw, http.StatusOK)
	require.NotNil(t, rawOK.Body)
	require.Equal(t, "application/json", rawOK.Body.ContentType)
	require.Equal(t, "Book", rawOK.Body.Schema.Ref)
	require.Equal(t, map[string]any{"isbn": "978-1", "title": "Types"}, rawOK.Body.Example)
	rawErr := responseByStatus(raw, http.StatusInternalServerError)
	require.NotNil(t, rawErr.Body)
	require.Equal(t, "text/plain", rawErr.Body.ContentType)
	require.Equal(t, "encode failed", rawErr.Body.Example)

	plain := got["GET /plain"]
	plainOK := responseByStatus(plain, http.StatusOK)
	require.NotNil(t, plainOK.Body)
	require.Equal(t, "text/plain", plainOK.Body.ContentType)
	require.Equal(t, "pong", plainOK.Body.Example)

	named := got["GET /books/{id}/named"]
	namedOK := responseByStatus(named, http.StatusOK)
	require.NotNil(t, namedOK.Body)
	require.Equal(t, "Book", namedOK.Body.Schema.Ref)
	require.Nil(t, namedOK.Body.Example)

	create := got["POST /books"]
	require.NotNil(t, create.RequestBody)
	require.Equal(t, "application/json", create.RequestBody.ContentType)
	created := responseByStatus(create, http.StatusCreated)
	require.NotNil(t, created.Body)
	require.Equal(t, "application/json", created.Body.ContentType)
	require.Equal(t, map[string]any{"isbn": "978-2", "title": "New"}, created.Body.Example)
}

func TestExtract_UnknownEngine(t *testing.T) {
	_, err := extract.Extract([]string{testdata(t, "stdlib/basic")}, extract.Options{Engine: "gin"})
	require.Error(t, err)
}

func TestExtract_MissingPath(t *testing.T) {
	_, err := extract.Extract([]string{"/does/not/exist"}, extract.Options{})
	require.Error(t, err)
}

func TestOpenAPIPath(t *testing.T) {
	t.Parallel()
	// Exported via testdata behaviour: gorilla regex and stdlib catch-alls.
	spec := mustExtract(t, "gorilla/structmethods", extract.Options{Engine: "gorilla"})
	require.Equal(t, "/accounts/{accountID}/bank-accounts/{bankAccountID}/verify", spec.Routes[0].Path)
}

func mustExtract(t *testing.T, rel string, opts extract.Options) *extract.Spec {
	t.Helper()
	spec, err := extract.Extract([]string{testdata(t, rel)}, opts)
	require.NoError(t, err)
	require.NotNil(t, spec)
	return spec
}

func testdata(t *testing.T, rel string) string {
	t.Helper()
	return filepath.Join("testdata", filepath.FromSlash(rel))
}

func indexRoutes(spec *extract.Spec) map[string]extract.Route {
	out := make(map[string]extract.Route, len(spec.Routes))
	for _, r := range spec.Routes {
		out[r.Method+" "+r.Path] = r
	}
	return out
}

func hasStatus(r extract.Route, code int) bool {
	for _, resp := range r.Responses {
		if resp.Status == code {
			return true
		}
	}
	return false
}

func responseByStatus(r extract.Route, code int) *extract.Response {
	for i := range r.Responses {
		if r.Responses[i].Status == code {
			return &r.Responses[i]
		}
	}
	return nil
}

func hasProp(s *extract.Schema, name string) bool {
	if s == nil {
		return false
	}
	for _, p := range s.Properties {
		if p.Name == name {
			return true
		}
	}
	return false
}

func hasParam(r extract.Route, in, name string) bool {
	for _, p := range r.Params {
		if p.In == in && http.CanonicalHeaderKey(p.Name) == http.CanonicalHeaderKey(name) {
			return true
		}
		if p.In == in && p.Name == name {
			return true
		}
	}
	return false
}
