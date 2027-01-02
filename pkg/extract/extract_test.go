package extract_test

import (
	"go/token"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/stretchr/testify/require"
	"golang.org/x/tools/go/packages"

	_ "github.com/alecthomas/kingpin/v2"
	_ "github.com/gin-gonic/gin"
	_ "github.com/gorilla/mux"
	_ "github.com/spf13/pflag"
)

func TestExtract_StdlibBasic(t *testing.T) {
	spec := mustExtract(t, "stdlib/basic", extract.Options{Engine: "stdlib"})

	got := indexRoutes(spec)
	require.Contains(t, got, "GET /home")
	require.Equal(t, "Welcome page", got["GET /home"].Summary)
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

	ok := responseByStatus(r, http.StatusOK)
	redir := responseByStatus(r, http.StatusTemporaryRedirect)
	noc := responseByStatus(r, http.StatusNoContent)
	require.True(t, hasRespHeader(ok, "Content-Type"))
	require.False(t, hasRespHeader(ok, "Location"))
	require.True(t, hasRespHeader(redir, "Location"))
	require.False(t, hasRespHeader(redir, "Content-Type"))
	require.False(t, hasRespHeader(noc, "Location"))
	require.False(t, hasRespHeader(noc, "Content-Type"))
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

func TestExtract_GorillaPathless(t *testing.T) {
	spec := mustExtract(t, "gorilla/pathless", extract.Options{Engine: "gorilla"})
	got := indexRoutes(spec)

	require.NotContains(t, got, "OPTIONS /")
	require.NotContains(t, got, "OPTIONS /api")
	require.NotContains(t, got, "OPTIONS /v1")
	require.NotContains(t, got, "OPTIONS /chain")

	require.Contains(t, got, "GET /")
	require.Contains(t, got, "PUT /")
	require.Contains(t, got, "OPTIONS /preflight")

	require.Contains(t, got, "GET /ping")
	require.NotEqual(t, "CORS pre-flight handler", got["GET /ping"].Summary)
	require.Equal(t, "", got["GET /ping"].Summary)

	require.Contains(t, got, "GET /api/x")
	require.Contains(t, got, "GET /api/y")
	require.Contains(t, got, "GET /api/z")
	require.Contains(t, got, "GET /split")
	require.Contains(t, got, "GET /v1/users")
	require.Contains(t, got, "GET /prefix-route")

	require.Contains(t, got, "PUT /rh")
	require.Contains(t, got, "PUT /rhp")
	require.Contains(t, got, "PUT /api/rh-sub")
	require.Contains(t, got, "PUT /held")
	require.NotContains(t, got, "PUT /held/")
	require.NotContains(t, got, "PUT /held/rh")
	heldN := 0
	for _, r := range spec.Routes {
		if r.Method == "PUT" && r.Path == "/held" {
			heldN++
		}
	}
	require.Equal(t, 1, heldN)
	require.Contains(t, got, "POST /reassign")
	require.Contains(t, got, "GET /varassign")
	require.Contains(t, got, "GET /named")
	require.Contains(t, got, "GET /after")
	require.Contains(t, got, "GET /q")

	require.Contains(t, got, "GET /chain")
	require.NotContains(t, got, "GET /chain/chain")
	require.Contains(t, got, "GET /pfx")
	require.NotContains(t, got, "GET /pfx/pfx")
	require.Contains(t, got, "GET /saved")
	require.NotContains(t, got, "GET /saved/saved")
	require.Contains(t, got, "GET /alias")
	require.NotContains(t, got, "GET /alias/alias")
	require.Contains(t, got, "GET /other/tail/")
	require.NotContains(t, got, "GET /other")
	require.Contains(t, got, "GET /link/mid/end")
	require.NotContains(t, got, "GET /link")
	require.Contains(t, got, "GET /decl/")
	require.Contains(t, got, "GET /via-arg")
	require.Contains(t, got, "GET /bare")
	require.Contains(t, got, "GET /api/subchain")
	require.NotContains(t, got, "GET /api/subchain/subchain")
	require.NotContains(t, got, "GET /api/api/subchain")
	require.NotContains(t, got, "GET /api/api/subchain/subchain")
	subchain := 0
	for _, r := range spec.Routes {
		if r.Path == "/api/subchain" {
			subchain++
		}
	}
	require.Equal(t, 1, subchain)

	putRoot := 0
	getRoot := 0
	for _, r := range spec.Routes {
		if r.Path == "/" {
			switch r.Method {
			case "PUT":
				putRoot++
			case "GET":
				getRoot++
			}
		}
	}
	require.Equal(t, 1, putRoot)
	require.Equal(t, 1, getRoot)

	require.NotContains(t, got, "GET /users")
	require.NotContains(t, got, "POST /")
	for _, r := range spec.Routes {
		require.NotEqual(t, "/users", r.Path)
	}

	joined := strings.Join(spec.Warnings, "\n")
	require.Contains(t, joined, "could not resolve route path")
	require.Contains(t, joined, `os.Getenv("DYNAMIC")`)
	unresolved := 0
	for _, w := range spec.Warnings {
		if strings.Contains(w, "could not resolve route path") {
			unresolved++
		}
	}
	require.GreaterOrEqual(t, unresolved, 2)
}

func TestExtract_GorillaDocComments(t *testing.T) {
	spec := mustExtract(t, "gorilla/doccomments", extract.Options{Engine: "gorilla"})
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /prev")
	require.Contains(t, got, "GET /next")
	require.NotEqual(t, "trailing inline must not document /next", got["GET /next"].Summary)
	require.Equal(t, "", got["GET /next"].Summary)

	require.Equal(t, "Standalone doc for /docs", got["GET /docs"].Summary)
	require.Equal(t, "First line of a multi-line group", got["GET /multiline"].Summary)

	require.NotEqual(t, "trailing block", got["GET /block-next"].Summary)
	require.Equal(t, "", got["GET /block-next"].Summary)
	require.Equal(t, "Standalone block documents /block-docs", got["GET /block-docs"].Summary)

	require.Equal(t, "own-line part may document /mixed", got["GET /mixed"].Summary)
	require.Equal(t, "Allowed one blank line above the route", got["GET /blank"].Summary)
}

func TestExtract_StdlibComments(t *testing.T) {
	spec := mustExtract(t, "stdlib/comments", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /next")
	require.Equal(t, "", got["GET /next"].Summary)
	require.Equal(t, "Welcome page", got["GET /home"].Summary)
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

func TestExtract_StdlibPatterns(t *testing.T) {
	spec := mustExtract(t, "stdlib/patterns", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /")
	require.Contains(t, got, "GET /users/{id}")
	require.Contains(t, got, "POST /users")
	require.Contains(t, got, "PUT /users/{id}")
	require.Contains(t, got, "DELETE /users/{id}/")
	require.Contains(t, got, "GET /files/{path}")
	require.Contains(t, got, "GET /v1/items")
	require.Contains(t, got, "GET /v1/ping")
	require.Contains(t, got, "GET /health")
	require.Contains(t, got, "GET /ready")

	require.NotContains(t, got, "GET api.example.com/v1/items")
	require.NotContains(t, got, "GET /users/{id}/{$}")
	require.NotContains(t, got, "GET /files/{path...}")

	user := got["GET /users/{id}"]
	require.True(t, hasParam(user, extract.InPath, "id"))
	require.True(t, hasParam(user, extract.InQuery, "expand"))
	require.True(t, hasStatus(user, http.StatusOK))
	require.True(t, hasStatus(user, http.StatusBadRequest))

	file := got["GET /files/{path}"]
	require.True(t, hasParam(file, extract.InPath, "path"))

	del := got["DELETE /users/{id}/"]
	require.True(t, hasParam(del, extract.InPath, "id"))
	require.True(t, hasStatus(del, http.StatusNoContent))

	require.Equal(t, extract.FrameworkStdlib, user.Framework)
	assertRouteOrder(t, spec)
}

func TestExtract_StdlibMount(t *testing.T) {
	spec := mustExtract(t, "stdlib/mount", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /health")
	require.Contains(t, got, "GET /api/users")
	require.Contains(t, got, "GET /api/users/{id}")
	require.Contains(t, got, "POST /api/users")
	require.Contains(t, got, "GET /api/v1/items")
	require.Contains(t, got, "GET /api/v1/items/{id}")
	require.Contains(t, got, "GET /admin/stats")
	require.Contains(t, got, "GET /internal/status")

	require.NotContains(t, got, "GET /users")
	require.NotContains(t, got, "GET /users/{id}")
	require.NotContains(t, got, "POST /users")
	require.NotContains(t, got, "GET /items")
	require.NotContains(t, got, "GET /v1/items")
	require.NotContains(t, got, "GET /api/")
	require.NotContains(t, got, "GET /admin/")
	require.NotContains(t, got, "GET /internal/")
	require.NotContains(t, got, "GET /stats")
	require.NotContains(t, got, "GET /status")

	user := got["GET /api/users/{id}"]
	require.True(t, hasParam(user, extract.InPath, "id"))
	require.True(t, hasStatus(user, http.StatusOK))

	create := got["POST /api/users"]
	require.True(t, hasStatus(create, http.StatusCreated))
	require.False(t, create.MethodDefaulted)

	item := got["GET /api/v1/items/{id}"]
	require.True(t, hasParam(item, extract.InPath, "id"))

	assertRouteOrder(t, spec)
}

func TestExtract_StdlibMiddleware(t *testing.T) {
	spec := mustExtract(t, "stdlib/middleware", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /secret")
	require.Contains(t, got, "GET /logged")
	require.Contains(t, got, "GET /timeout")
	require.Contains(t, got, "GET /nested")

	secret := got["GET /secret"]
	requireBearerAuth(t, secret)
	require.True(t, hasStatus(secret, http.StatusUnauthorized))
	require.True(t, hasStatus(secret, http.StatusOK))
	ok := responseByStatus(secret, http.StatusOK)
	require.NotNil(t, ok)
	require.NotNil(t, ok.Body)
	require.Equal(t, "application/json", ok.Body.ContentType)
	require.Equal(t, "Secret", ok.Body.Schema.Ref)

	logged := got["GET /logged"]
	require.True(t, hasStatus(logged, http.StatusNoContent))

	timeout := got["GET /timeout"]
	require.True(t, hasStatus(timeout, http.StatusOK))

	nested := got["GET /nested"]
	requireBearerAuth(t, nested)
	require.True(t, hasStatus(nested, http.StatusUnauthorized))
	require.True(t, hasStatus(nested, http.StatusOK))
}

func TestExtract_StdlibMethodDispatch(t *testing.T) {
	spec := mustExtract(t, "stdlib/methods", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /items")
	require.Contains(t, got, "POST /items")
	require.Contains(t, got, "PUT /items")
	require.NotContains(t, got, "DELETE /items")

	require.Contains(t, got, "GET /login")
	require.Contains(t, got, "POST /login")

	require.Contains(t, got, "DELETE /alt")
	require.Contains(t, got, "PATCH /alt")

	require.Contains(t, got, "OPTIONS /assigned")
	require.Contains(t, got, "HEAD /assigned")

	for _, key := range []string{"GET /items", "POST /items", "PUT /items"} {
		require.False(t, got[key].MethodDefaulted, key)
	}

	itemsGET := got["GET /items"]
	require.True(t, hasStatus(itemsGET, http.StatusOK))
	require.False(t, hasStatus(itemsGET, http.StatusCreated))
	require.False(t, hasStatus(itemsGET, http.StatusNoContent))
	require.False(t, hasStatus(itemsGET, http.StatusMethodNotAllowed))

	itemsPOST := got["POST /items"]
	require.True(t, hasStatus(itemsPOST, http.StatusCreated))
	require.False(t, hasStatus(itemsPOST, http.StatusOK))
	require.False(t, hasStatus(itemsPOST, http.StatusMethodNotAllowed))

	itemsPUT := got["PUT /items"]
	require.True(t, hasStatus(itemsPUT, http.StatusNoContent))
	require.False(t, hasStatus(itemsPUT, http.StatusOK))
	require.False(t, hasStatus(itemsPUT, http.StatusMethodNotAllowed))

	assertRouteOrder(t, spec)
}

func TestExtract_StdlibQueryParams(t *testing.T) {
	spec := mustExtract(t, "stdlib/query", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)

	whoami := got["GET /whoami"]
	require.True(t, hasParam(whoami, extract.InQuery, "size"))
	require.True(t, hasParam(whoami, extract.InQuery, "debug"))
	require.True(t, hasParam(whoami, extract.InQuery, "foo"))

	stored := got["GET /stored-url"]
	require.True(t, hasParam(stored, extract.InQuery, "x"))
	require.True(t, hasParam(stored, extract.InQuery, "y"))

	reassign := got["GET /reassign"]
	require.True(t, hasParam(reassign, extract.InQuery, "kept"))
	require.True(t, hasParam(reassign, extract.InQuery, "urlKept"))
	require.False(t, hasParam(reassign, extract.InQuery, "dropped"))
	require.False(t, hasParam(reassign, extract.InQuery, "urlDropped"))

	fed := got["GET /fed"]
	require.True(t, hasParam(fed, extract.InQuery, "name"))

	values := got["GET /values"]
	require.True(t, hasParam(values, extract.InQuery, "routingNumber"))
	require.True(t, hasParam(values, extract.InQuery, "limit"))
	require.True(t, hasParam(values, extract.InQuery, "offset"))

	req := got["GET /req"]
	require.True(t, hasParam(req, extract.InQuery, "fromHelper"))

	method := got["GET /method"]
	require.True(t, hasParam(method, extract.InQuery, "viaMethod"))

	cycle := got["GET /cycle"]
	require.True(t, hasParam(cycle, extract.InQuery, "loop"))

	inline := got["GET /inline-index"]
	require.True(t, hasParam(inline, extract.InQuery, "inline"))
	require.True(t, hasParam(inline, extract.InQuery, "flag"))

	varDecl := got["GET /var-decl"]
	require.True(t, hasParam(varDecl, extract.InQuery, "varSize"))
	require.True(t, hasParam(varDecl, extract.InQuery, "varURL"))
	require.True(t, hasParam(varDecl, extract.InQuery, "varReq"))

	swap := got["GET /swap"]
	require.True(t, hasParam(swap, extract.InQuery, "swapped"))
	require.False(t, hasParam(swap, extract.InQuery, "notQuery"))

	branch := got["GET /branch"]
	require.True(t, hasParam(branch, extract.InQuery, "size"))

	sw := got["GET /switch-reassign"]
	require.True(t, hasParam(sw, extract.InQuery, "swSize"))

	sel := got["GET /select-reassign"]
	require.True(t, hasParam(sel, extract.InQuery, "selSize"))

	reassignReq := got["GET /reassign-req"]
	require.False(t, hasParam(reassignReq, extract.InQuery, "ghost"))

	shadow := got["GET /shadow-req"]
	require.True(t, hasParam(shadow, extract.InQuery, "real"))
	require.False(t, hasParam(shadow, extract.InQuery, "shadow"))

	dual := got["GET /dual-helper"]
	require.True(t, hasParam(dual, extract.InQuery, "first"))
	require.True(t, hasParam(dual, extract.InQuery, "second"))

	expr := got["GET /method-expr"]
	require.True(t, hasParam(expr, extract.InQuery, "viaExpr"))

	assertRouteOrder(t, spec)
}

func TestExtract_StdlibQueryWrapper(t *testing.T) {
	spec := mustExtract(t, "stdlib/querywrap", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)

	repro := got["GET /repro"]
	require.True(t, hasParam(repro, extract.InQuery, "wrapped"))
	require.True(t, hasParam(repro, extract.InQuery, "assigned"))
	require.True(t, hasParam(repro, extract.InQuery, "direct"))
	require.True(t, hasParam(repro, extract.InQuery, "inline"))

	embed := got["GET /embed"]
	require.True(t, hasParam(embed, extract.InQuery, "local"))

	valRecv := got["GET /embed-val"]
	require.True(t, hasParam(valRecv, extract.InQuery, "valRecv"))

	ptr := got["GET /embed-ptr"]
	require.True(t, hasParam(ptr, extract.InQuery, "ptrGet"))
	require.True(t, hasParam(ptr, extract.InQuery, "ptrValuesGet"))
	require.True(t, hasParam(ptr, extract.InQuery, "ptrIndex"))

	defined := got["GET /defined"]
	require.True(t, hasParam(defined, extract.InQuery, "definedGet"))
	require.True(t, hasParam(defined, extract.InQuery, "definedHas"))
	require.True(t, hasParam(defined, extract.InQuery, "definedIndex"))
	require.True(t, hasParam(defined, extract.InQuery, "definedConv"))

	helpers := got["GET /helpers"]
	require.True(t, hasParam(helpers, extract.InQuery, "titles"))
	require.True(t, hasParam(helpers, extract.InQuery, "limit"))
	require.True(t, hasParam(helpers, extract.InQuery, "custom"))

	passed := got["GET /passed"]
	require.True(t, hasParam(passed, extract.InQuery, "name"))
	require.True(t, hasParam(passed, extract.InQuery, "altNames"))

	composite := got["GET /composite"]
	require.True(t, hasParam(composite, extract.InQuery, "composite"))
	require.True(t, hasParam(composite, extract.InQuery, "compositeIndex"))

	litReads := got["GET /lit-reads"]
	require.True(t, hasParam(litReads, extract.InQuery, "requestID"))
	require.True(t, hasParam(litReads, extract.InQuery, "debugSourceIDs"))
	require.True(t, hasParam(litReads, extract.InQuery, "altNames"))
	require.True(t, hasParam(litReads, extract.InQuery, "gender"))
	require.True(t, hasParam(litReads, extract.InQuery, "titles"))
	require.True(t, hasParam(litReads, extract.InQuery, "birthDate"))

	chain := got["GET /chain"]
	require.True(t, hasParam(chain, extract.InQuery, "chain"))

	mixed := got["GET /mixed-str"]
	require.True(t, hasParam(mixed, extract.InQuery, "mixedReal"))
	require.False(t, hasParam(mixed, extract.InQuery, "X-Not-Query"))
	require.False(t, hasParam(mixed, extract.InHeader, "X-Not-Query"))

	litFunc := got["GET /lit-func"]
	require.True(t, hasParam(litFunc, extract.InQuery, "litHookQuery"))
	require.True(t, hasStatus(litFunc, http.StatusOK))
	require.False(t, hasStatus(litFunc, http.StatusCreated))

	ctorErr := got["GET /ctor-err"]
	require.True(t, hasParam(ctorErr, extract.InQuery, "fromErr"))

	ctorReq := got["GET /ctor-req"]
	require.True(t, hasParam(ctorReq, extract.InQuery, "fromReq"))

	ctorMethod := got["GET /ctor-method"]
	require.True(t, hasParam(ctorMethod, extract.InQuery, "fromMethod"))

	valuesField := got["GET /values-field"]
	require.True(t, hasParam(valuesField, extract.InQuery, "viaValues"))
	require.True(t, hasParam(valuesField, extract.InQuery, "viaValuesIndex"))

	alias := got["GET /alias"]
	require.True(t, hasParam(alias, extract.InQuery, "aliased"))

	overwrite := got["GET /overwrite"]
	require.True(t, hasParam(overwrite, extract.InQuery, "kept"))
	require.False(t, hasParam(overwrite, extract.InQuery, "dropped"))

	mapQuery := got["GET /map-query"]
	require.True(t, hasParam(mapQuery, extract.InQuery, "mapDefined"))
	require.True(t, hasParam(mapQuery, extract.InQuery, "mapGet"))
	require.True(t, hasParam(mapQuery, extract.InQuery, "mapHas"))
	require.True(t, hasParam(mapQuery, extract.InQuery, "mapConv"))
	require.True(t, hasParam(mapQuery, extract.InQuery, "mapConvGet"))
	require.True(t, hasParam(mapQuery, extract.InQuery, "plain"))

	negMap := got["GET /neg-map"]
	require.False(t, hasParam(negMap, extract.InQuery, "nope"))

	negMapQuery := got["GET /neg-map-query"]
	require.False(t, hasParam(negMapQuery, extract.InQuery, "ghost"))
	require.False(t, hasParam(negMapQuery, extract.InQuery, "ghostGet"))
	require.False(t, hasParam(negMapQuery, extract.InQuery, "ghostHas"))

	negStruct := got["GET /neg-struct"]
	require.False(t, hasParam(negStruct, extract.InQuery, "fake"))
	require.False(t, hasParam(negStruct, extract.InQuery, "alsoFake"))

	negHeader := got["GET /neg-header"]
	require.True(t, hasParam(negHeader, extract.InHeader, "X-Request-Id"))
	require.False(t, hasParam(negHeader, extract.InQuery, "X-Request-Id"))
	require.True(t, hasParam(negHeader, extract.InQuery, "realQuery"))

	negConfig := got["GET /neg-config"]
	require.False(t, hasParam(negConfig, extract.InQuery, "ghost"))

	assertRouteOrder(t, spec)
}

func TestExtract_StdlibMethodBranching(t *testing.T) {
	spec := mustExtract(t, "stdlib/methodbranch", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /health")
	require.Contains(t, got, "POST /health")
	require.False(t, got["GET /health"].MethodDefaulted)
	require.False(t, got["POST /health"].MethodDefaulted)

	require.Contains(t, got, "GET /health2")
	require.Contains(t, got, "POST /health2")
	require.False(t, got["GET /health2"].MethodDefaulted)

	require.Contains(t, got, "GET /switchok")
	require.Contains(t, got, "POST /switchok")
	require.False(t, got["GET /switchok"].MethodDefaulted)

	require.Contains(t, got, "PUT /switch405")
	require.Contains(t, got, "PATCH /switch405")
	require.NotContains(t, got, "GET /switch405")
	require.NotContains(t, got, "POST /switch405")

	require.Contains(t, got, "POST /onlypost")
	require.NotContains(t, got, "GET /onlypost")
	require.False(t, got["POST /onlypost"].MethodDefaulted)

	require.Contains(t, got, "POST /neqelse")
	require.NotContains(t, got, "GET /neqelse")
	require.False(t, got["POST /neqelse"].MethodDefaulted)

	require.Contains(t, got, "GET /queryget")
	require.Contains(t, got, "POST /queryget")
	require.False(t, got["GET /queryget"].MethodDefaulted)
	require.False(t, got["POST /queryget"].MethodDefaulted)
	require.True(t, hasParam(got["GET /queryget"], extract.InQuery, "q"))
	require.True(t, hasStatus(got["GET /queryget"], http.StatusOK))
	require.True(t, hasStatus(got["GET /queryget"], http.StatusBadRequest))
	require.False(t, hasStatus(got["GET /queryget"], http.StatusCreated))
	require.False(t, hasParam(got["POST /queryget"], extract.InQuery, "q"))
	require.True(t, hasStatus(got["POST /queryget"], http.StatusCreated))
	require.False(t, hasStatus(got["POST /queryget"], http.StatusOK))
	require.False(t, hasStatus(got["POST /queryget"], http.StatusBadRequest))

	require.True(t, hasStatus(got["GET /health"], http.StatusOK))
	require.False(t, hasStatus(got["GET /health"], http.StatusAccepted))
	require.True(t, hasStatus(got["POST /health"], http.StatusAccepted))
	require.False(t, hasStatus(got["POST /health"], http.StatusOK))

	require.True(t, hasStatus(got["POST /onlypost"], http.StatusCreated))
	require.False(t, hasStatus(got["POST /onlypost"], http.StatusMethodNotAllowed))

	require.Contains(t, got, "POST /nested")
	require.Contains(t, got, "PUT /nested")
	require.NotContains(t, got, "GET /nested")
	require.False(t, got["POST /nested"].MethodDefaulted)
	require.False(t, got["PUT /nested"].MethodDefaulted)

	require.Contains(t, got, "POST /write405")
	require.NotContains(t, got, "GET /write405")
	require.False(t, got["POST /write405"].MethodDefaulted)

	require.Contains(t, got, "POST /helper405")
	require.NotContains(t, got, "GET /helper405")
	require.False(t, got["POST /helper405"].MethodDefaulted)

	assertRouteOrder(t, spec)
}

func TestExtract_StdlibPatternsDeterministic(t *testing.T) {
	a := mustExtract(t, "stdlib/patterns", extract.Options{Engine: "stdlib"})
	b := mustExtract(t, "stdlib/patterns", extract.Options{Engine: "stdlib"})
	require.Equal(t, routeKeys(a), routeKeys(b))
	require.Equal(t, paramNames(a), paramNames(b))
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

func TestExtract_GorillaRegex(t *testing.T) {
	spec := mustExtract(t, "gorilla/regex", extract.Options{Engine: "gorilla"})
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /users/{id}")
	require.Contains(t, got, "GET /files/{path}")
	require.Contains(t, got, "GET /posts/{slug}")
	require.Contains(t, got, "PUT /items/{id}")
	require.NotContains(t, got, "GET /users/{id:[0-9]+}")

	user := got["GET /users/{id}"]
	require.True(t, hasParam(user, extract.InPath, "id"))
	require.Equal(t, "[0-9]+", paramPattern(user, extract.InPath, "id"))
	require.True(t, hasStatus(user, http.StatusOK))

	file := got["GET /files/{path}"]
	require.Equal(t, ".+", paramPattern(file, extract.InPath, "path"))

	post := got["GET /posts/{slug}"]
	require.Equal(t, "[a-z0-9-]+", paramPattern(post, extract.InPath, "slug"))

	item := got["PUT /items/{id}"]
	require.Equal(t, "[0-9]+", paramPattern(item, extract.InPath, "id"))
	require.True(t, hasStatus(item, http.StatusNoContent))
	assertRouteOrder(t, spec)
}

func TestExtract_GorillaHelpers(t *testing.T) {
	spec := mustExtract(t, "gorilla/helpers", extract.Options{Engine: "gorilla"})
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /v1/users")
	require.Contains(t, got, "GET /v1/users/{id}")
	require.Contains(t, got, "GET /legacy/users")
	require.Contains(t, got, "GET /legacy/users/{id}")
	require.Contains(t, got, "GET /api/status")
	require.Contains(t, got, "GET /v2/admin/stats")
	require.Contains(t, got, "GET /strict/ping")

	require.NotContains(t, got, "GET /users")
	require.NotContains(t, got, "GET /status")
	require.NotContains(t, got, "GET /stats")
	require.NotContains(t, got, "GET /ping")

	require.True(t, hasParam(got["GET /v1/users/{id}"], extract.InPath, "id"))
	require.True(t, hasStatus(got["GET /strict/ping"], http.StatusNoContent))
	assertRouteOrder(t, spec)
}

func TestExtract_GorillaMatchers(t *testing.T) {
	spec := mustExtract(t, "gorilla/matchers", extract.Options{Engine: "gorilla"})
	got := indexRoutes(spec)

	require.Contains(t, got, "POST /items")
	require.Contains(t, got, "GET /items/{id}")
	require.Contains(t, got, "GET /search")
	require.Contains(t, got, "GET /traced")
	require.Contains(t, got, "GET /files")
	require.Contains(t, got, "GET /hooks")
	require.Contains(t, got, "GET /healthz")

	_, dupGET := got["GET /items"]
	require.False(t, dupGET)
	require.False(t, got["POST /items"].MethodDefaulted)
	require.True(t, hasStatus(got["POST /items"], http.StatusCreated))

	item := got["GET /items/{id}"]
	require.False(t, item.MethodDefaulted)
	require.True(t, hasParam(item, extract.InPath, "id"))
	require.True(t, hasParam(item, extract.InQuery, "format"))
	require.True(t, hasParam(item, extract.InHeader, "X-Api-Key"))

	search := got["GET /search"]
	require.Equal(t, "search", search.Name)
	require.True(t, hasParam(search, extract.InQuery, "q"))
	require.Equal(t, "[a-z]+", paramPattern(search, extract.InQuery, "q"))

	traced := got["GET /traced"]
	require.True(t, hasParam(traced, extract.InHeader, "X-Request-Id"))
	require.Equal(t, "^[0-9a-f]+$", paramPattern(traced, extract.InHeader, "X-Request-Id"))

	require.True(t, hasStatus(got["GET /hooks"], http.StatusAccepted))
	require.Equal(t, "health", got["GET /healthz"].Name)
	require.True(t, got["GET /files"].MethodDefaulted)
	assertRouteOrder(t, spec)
}

func TestExtract_GorillaVars(t *testing.T) {
	spec := mustExtract(t, "gorilla/vars", extract.Options{Engine: "gorilla"})
	got := indexRoutes(spec)

	for _, key := range []string{"GET /direct/{id}", "GET /assigned/{id}", "GET /mapped/{id}", "GET /helper/{id}"} {
		require.Contains(t, got, key)
		require.True(t, hasParam(got[key], extract.InPath, "id"), key)
	}

	multi := got["GET /multi/{id}/{slug}"]
	require.True(t, hasParam(multi, extract.InPath, "id"))
	require.True(t, hasParam(multi, extract.InPath, "slug"))
	assertRouteOrder(t, spec)
}

func TestExtract_GorillaMiddleware(t *testing.T) {
	spec := mustExtract(t, "gorilla/middleware", extract.Options{Engine: "gorilla"})
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /secret")
	require.Contains(t, got, "GET /open")
	require.Contains(t, got, "GET /admin/users")
	require.Contains(t, got, "GET /dup/again")

	secret := got["GET /secret"]
	requireBearerAuth(t, secret)
	require.True(t, hasStatus(secret, http.StatusUnauthorized))
	require.True(t, hasStatus(secret, http.StatusOK))
	ok := responseByStatus(secret, http.StatusOK)
	require.NotNil(t, ok.Body)
	require.Equal(t, "application/json", ok.Body.ContentType)
	require.Equal(t, "Secret", ok.Body.Schema.Ref)

	open := got["GET /open"]
	requireBearerAuth(t, open)
	require.True(t, hasStatus(open, http.StatusUnauthorized))
	require.True(t, hasStatus(open, http.StatusNoContent))

	admin := got["GET /admin/users"]
	requireBearerAuth(t, admin)
	require.True(t, hasParam(admin, extract.InHeader, "X-Admin"))
	require.True(t, hasStatus(admin, http.StatusUnauthorized))
	require.True(t, hasStatus(admin, http.StatusForbidden))
	require.True(t, hasStatus(admin, http.StatusOK))

	dup := got["GET /dup/again"]
	requireBearerAuth(t, dup)
	require.True(t, hasStatus(dup, http.StatusUnauthorized))
	require.True(t, hasStatus(dup, http.StatusOK))
	assertRouteOrder(t, spec)
}

func TestExtract_GorillaWrappers(t *testing.T) {
	spec := mustExtract(t, "gorilla/wrappers", extract.Options{Engine: "gorilla"})
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /secret")
	require.Contains(t, got, "GET /plain")
	require.Contains(t, got, "GET /struct")
	require.Contains(t, got, "GET /value")
	require.Contains(t, got, "GET /nested")
	require.Contains(t, got, "GET /fn")

	secret := got["GET /secret"]
	requireBearerAuth(t, secret)
	require.True(t, hasStatus(secret, http.StatusUnauthorized))
	require.True(t, hasStatus(secret, http.StatusOK))

	nested := got["GET /nested"]
	requireBearerAuth(t, nested)
	require.True(t, hasStatus(nested, http.StatusUnauthorized))
	require.True(t, hasStatus(nested, http.StatusOK))

	require.True(t, hasStatus(got["GET /plain"], http.StatusNoContent))
	require.True(t, hasStatus(got["GET /struct"], http.StatusOK))
	require.True(t, hasStatus(got["GET /value"], http.StatusAccepted))
	require.True(t, hasStatus(got["GET /fn"], http.StatusNoContent))
	assertRouteOrder(t, spec)
}

func TestExtract_GorillaHelpersDeterministic(t *testing.T) {
	a := mustExtract(t, "gorilla/helpers", extract.Options{Engine: "gorilla"})
	b := mustExtract(t, "gorilla/helpers", extract.Options{Engine: "gorilla"})
	require.Equal(t, routeKeys(a), routeKeys(b))
	require.Equal(t, paramNames(a), paramNames(b))
}

func TestExtract_GorillaReviewFixes(t *testing.T) {
	start := time.Now()
	spec := mustExtract(t, "gorilla/reviewfixes", extract.Options{Engine: "gorilla"})
	require.Less(t, time.Since(start), 10*time.Second, "deep PathPrefix.Subrouter chain did not finish quickly")
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /p1/p2/p3/p4/p5/p6/p7/p8/p9/p10/p11/p12/p13/p14/p15/p16/leaf")
	require.Contains(t, got, "GET /ok")

	apiUsers := got["GET /api/users"]
	requireBearerAuth(t, apiUsers)
	require.True(t, hasStatus(apiUsers, http.StatusUnauthorized))

	both := got["GET /both"]
	requireBearerAuth(t, both)
	require.True(t, hasParam(both, extract.InHeader, "X-Audit"))
	require.True(t, hasStatus(both, http.StatusUnauthorized))
	require.True(t, hasStatus(both, http.StatusForbidden))

	shadow := got["GET /shadow/{id}"]
	require.True(t, hasParam(shadow, extract.InPath, "id"))
	require.False(t, hasParam(shadow, extract.InPath, "leak"))

	reassign := got["GET /reassign/{id}"]
	require.True(t, hasParam(reassign, extract.InPath, "id"))
	require.False(t, hasParam(reassign, extract.InPath, "leak"))

	local := got["GET /local"]
	require.False(t, hasParam(local, extract.InPath, "fake"))

	require.Contains(t, got, "GET /rv1/a")
	require.Contains(t, got, "GET /rv2/b")
	require.NotContains(t, got, "GET /rv1/b")
	require.NotContains(t, got, "GET /rv2/a")

	require.Contains(t, got, "GET /v1/users")
	require.Contains(t, got, "GET /legacy/users")
	require.NotContains(t, got, "GET /users")

	require.Contains(t, got, "GET /hv1/users")
	assertRouteOrder(t, spec)
}

func TestGorillaHeadersRegexpFixturesTypeCheck(t *testing.T) {
	paths := []string{
		testdata(t, "gorilla/matchers"),
		filepath.Join("..", "openapi", "testdata", "e2e", "gorilla", "advanced"),
	}
	cfg := &packages.Config{
		Mode: packages.NeedName | packages.NeedTypes | packages.NeedTypesInfo | packages.NeedSyntax,
		Fset: token.NewFileSet(),
	}
	pkgs, err := packages.Load(cfg, paths...)
	require.NoError(t, err)
	require.NotEmpty(t, pkgs)
	for _, pkg := range pkgs {
		var typeErrs []packages.Error
		for _, e := range pkg.Errors {
			if e.Kind == packages.TypeError {
				typeErrs = append(typeErrs, e)
			}
		}
		require.Empty(t, typeErrs, "type errors in %s", pkg.PkgPath)
	}
}

func TestExtract_GinBasic(t *testing.T) {
	spec := mustExtract(t, "gin/basic", extract.Options{Engine: "gin"})
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /ping")
	require.Contains(t, got, "GET /users/{id}")
	require.Contains(t, got, "POST /users")
	require.Contains(t, got, "PUT /users/{id}")
	require.Contains(t, got, "PATCH /users/{id}")
	require.Contains(t, got, "DELETE /users/{id}")
	require.Contains(t, got, "HEAD /users/{id}")
	require.Contains(t, got, "OPTIONS /users")
	require.Contains(t, got, "GET /any")
	require.Contains(t, got, "POST /any")
	require.Contains(t, got, "PUT /any")
	require.Contains(t, got, "PATCH /any")
	require.Contains(t, got, "HEAD /any")
	require.Contains(t, got, "OPTIONS /any")
	require.Contains(t, got, "DELETE /any")
	require.Contains(t, got, "CONNECT /any")
	require.Contains(t, got, "TRACE /any")
	require.Contains(t, got, "GET /handle")
	require.Contains(t, got, "GET /files/{filepath}")
	require.Contains(t, got, "GET /assets/{filepath}")
	require.Contains(t, got, "HEAD /assets/{filepath}")
	require.Contains(t, got, "GET /favicon.ico")
	require.Contains(t, got, "HEAD /favicon.ico")
	require.Contains(t, got, "GET /new")

	require.NotContains(t, got, "GET /users/:id")
	require.NotContains(t, got, "GET /files/*filepath")

	user := got["GET /users/{id}"]
	require.Equal(t, extract.FrameworkGin, user.Framework)
	require.True(t, hasParam(user, extract.InPath, "id"))
	require.True(t, paramRequired(user, extract.InPath, "id"))
	require.True(t, hasParam(user, extract.InQuery, "expand"))
	require.True(t, hasParam(user, extract.InHeader, "X-Request-Id"))
	require.True(t, hasStatus(user, http.StatusOK))
	require.True(t, hasStatus(user, http.StatusBadRequest))

	create := got["POST /users"]
	require.NotNil(t, create.RequestBody)
	require.Equal(t, "application/json", create.RequestBody.ContentType)
	require.True(t, hasStatus(create, http.StatusCreated))
	require.True(t, hasStatus(create, http.StatusBadRequest))
	require.Contains(t, spec.Schemas, "CreateUser")
	require.Contains(t, spec.Schemas, "User")

	file := got["GET /files/{filepath}"]
	require.True(t, hasParam(file, extract.InPath, "filepath"))
	require.True(t, paramRequired(file, extract.InPath, "filepath"))

	asset := got["GET /assets/{filepath}"]
	require.True(t, hasParam(asset, extract.InPath, "filepath"))
	assertRouteOrder(t, spec)
}

func TestExtract_GinGroups(t *testing.T) {
	start := time.Now()
	spec := mustExtract(t, "gin/groups", extract.Options{Engine: "gin"})
	require.Less(t, time.Since(start), 10*time.Second, "deep Group chain did not finish quickly")
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /p1/p2/p3/p4/p5/p6/p7/p8/p9/p10/p11/p12/p13/p14/p15/p16/leaf")
	require.Contains(t, got, "GET /ok")
	require.Contains(t, got, "GET /api/v1/users")
	require.Contains(t, got, "GET /api/v1/users/{id}")
	require.Contains(t, got, "GET /v1/users")
	require.Contains(t, got, "GET /v1/users/{id}")
	require.Contains(t, got, "GET /legacy/users")
	require.Contains(t, got, "GET /legacy/users/{id}")
	require.Contains(t, got, "GET /svc/status")
	require.Contains(t, got, "GET /admin/stats")
	require.Contains(t, got, "GET /rv1/a")
	require.Contains(t, got, "GET /rv2/b")
	require.Contains(t, got, "GET /hv1/users")
	require.Contains(t, got, "GET /okg/built")

	require.NotContains(t, got, "GET /users")
	require.NotContains(t, got, "GET /status")
	require.NotContains(t, got, "GET /rv1/b")
	require.NotContains(t, got, "GET /rv2/a")

	require.True(t, hasParam(got["GET /api/v1/users/{id}"], extract.InPath, "id"))
	require.True(t, hasStatus(got["GET /p1/p2/p3/p4/p5/p6/p7/p8/p9/p10/p11/p12/p13/p14/p15/p16/leaf"], http.StatusNoContent))
	assertRouteOrder(t, spec)
}

func TestExtract_GinBindings(t *testing.T) {
	spec := mustExtract(t, "gin/bindings", extract.Options{Engine: "gin"})
	got := indexRoutes(spec)

	for _, key := range []string{
		"POST /bind-json", "POST /should-bind", "POST /bind", "POST /should-bind-json",
		"GET /indented/{id}", "GET /pure/{id}", "GET /string", "GET /data",
		"GET /abort-status", "GET /abort-json", "GET /query", "GET /closure",
		"GET /struct/{id}", "GET /helper/{id}", "GET /alias/{id}",
	} {
		require.Contains(t, got, key, "missing route %s", key)
	}

	for _, key := range []string{"POST /bind-json", "POST /should-bind-json"} {
		require.NotNil(t, got[key].RequestBody, key)
		require.Equal(t, "application/json", got[key].RequestBody.ContentType, key)
		require.True(t, hasStatus(got[key], http.StatusBadRequest), key)
	}
	requireNegotiateBody(t, got["POST /bind"].RequestBody)
	requireNegotiateBody(t, got["POST /should-bind"].RequestBody)
	require.True(t, hasStatus(got["POST /bind"], http.StatusBadRequest))
	require.True(t, hasStatus(got["POST /should-bind"], http.StatusBadRequest))
	require.True(t, hasStatus(got["POST /bind-json"], http.StatusCreated))
	require.True(t, hasStatus(got["POST /should-bind"], http.StatusAccepted))
	bindCreated := responseByStatus(got["POST /bind"], http.StatusCreated)
	require.NotNil(t, bindCreated)
	require.NotNil(t, bindCreated.Body)
	require.Equal(t, "application/json", bindCreated.Body.ContentType)
	require.Equal(t, "Item", bindCreated.Body.Schema.Ref)
	bindBad := responseByStatus(got["POST /bind"], http.StatusBadRequest)
	require.NotNil(t, bindBad)
	require.NotNil(t, bindBad.Body)
	require.Equal(t, "application/json", bindBad.Body.ContentType)
	require.NotEqual(t, "CreateItem", schemaRef(bindBad.Body))
	shouldAccepted := responseByStatus(got["POST /should-bind"], http.StatusAccepted)
	require.NotNil(t, shouldAccepted)
	require.NotNil(t, shouldAccepted.Body)
	require.Equal(t, "Item", shouldAccepted.Body.Schema.Ref)
	require.Contains(t, spec.Schemas, "CreateItem")
	require.Contains(t, spec.Schemas, "Item")
	require.NotContains(t, spec.Schemas["CreateItem"].Required, "name")

	indented := got["GET /indented/{id}"]
	require.True(t, hasParam(indented, extract.InPath, "id"))
	ok := responseByStatus(indented, http.StatusOK)
	require.NotNil(t, ok)
	require.NotNil(t, ok.Body)
	require.Equal(t, "application/json", ok.Body.ContentType)

	strOK := responseByStatus(got["GET /string"], http.StatusOK)
	require.NotNil(t, strOK.Body)
	require.Equal(t, "text/plain", strOK.Body.ContentType)
	require.Equal(t, "hello", strOK.Body.Example)

	dataOK := responseByStatus(got["GET /data"], http.StatusOK)
	require.NotNil(t, dataOK.Body)
	require.Equal(t, "application/octet-stream", dataOK.Body.ContentType)

	require.True(t, hasStatus(got["GET /abort-status"], http.StatusTeapot))
	require.False(t, hasStatus(got["GET /abort-status"], http.StatusOK), "AbortWithStatus-only must not gain implicit 200")
	require.True(t, hasStatus(got["GET /abort-json"], http.StatusConflict))

	q := got["GET /query"]
	require.True(t, hasParam(q, extract.InQuery, "page"))
	require.True(t, hasParam(q, extract.InQuery, "q"))
	require.True(t, hasParam(q, extract.InQuery, "tag"))
	require.True(t, hasParam(q, extract.InQuery, "extra"))
	require.True(t, hasParam(q, extract.InHeader, "User-Agent"))
	require.Equal(t, "1", paramExample(q, extract.InQuery, "page"))

	require.True(t, hasParam(got["GET /helper/{id}"], extract.InPath, "id"))
	require.True(t, hasStatus(got["GET /helper/{id}"], http.StatusOK))
	require.True(t, hasParam(got["GET /alias/{id}"], extract.InPath, "id"))
	require.True(t, hasParam(got["GET /struct/{id}"], extract.InPath, "id"))
	assertRouteOrder(t, spec)
}

func TestExtract_GinIssue37(t *testing.T) {
	spec := mustExtract(t, "gin/issue37", extract.Options{Engine: "gin"})
	got := indexRoutes(spec)

	create := got["POST /application"]
	require.NotNil(t, create.RequestBody, "bind() helper must yield a requestBody")
	require.Equal(t, "application/json", create.RequestBody.ContentType)
	require.NotNil(t, create.RequestBody.Schema)
	require.Equal(t, "CreateAppRequestRequest", create.RequestBody.Schema.Ref)
	require.Contains(t, spec.Schemas, "CreateAppRequest")
	require.Contains(t, spec.Schemas, "CreateAppRequestRequest")
	require.Equal(t, []string{"name"}, spec.Schemas["CreateAppRequestRequest"].Required)
	require.Contains(t, spec.Schemas["CreateAppRequest"].Required, "name")
	require.Contains(t, spec.Schemas["CreateAppRequest"].Required, "description")
	require.True(t, hasStatus(create, http.StatusBadRequest), "MustBindWith aborts with 400")
	require.True(t, hasStatus(create, http.StatusOK))

	del := got["DELETE /application/{id}"]
	require.True(t, hasParam(del, extract.InPath, "id"))
	require.True(t, hasStatus(del, http.StatusNotFound), "AbortWithError(404) from handler")
	require.True(t, hasStatus(del, 400), "AbortWithError(400) from withID helper")
	require.True(t, hasStatus(del, http.StatusOK), "success path writes nothing; Gin replies 200")
	notFound := responseByStatus(del, http.StatusNotFound)
	require.NotNil(t, notFound)
	require.Nil(t, notFound.Body, "AbortWithError records the status without a body")

	mustJSON := got["POST /must-json"]
	require.NotNil(t, mustJSON.RequestBody)
	require.Equal(t, "application/json", mustJSON.RequestBody.ContentType)
	require.Equal(t, "CreateAppRequestRequest", mustJSON.RequestBody.Schema.Ref)
	require.True(t, hasStatus(mustJSON, http.StatusBadRequest))
	require.True(t, hasStatus(mustJSON, http.StatusCreated))

	shouldJSON := got["POST /should-json"]
	require.NotNil(t, shouldJSON.RequestBody)
	require.Equal(t, "application/json", shouldJSON.RequestBody.ContentType)
	require.True(t, hasStatus(shouldJSON, http.StatusOK))
	require.False(t, hasStatus(shouldJSON, http.StatusBadRequest), "ShouldBindWith does not abort")

	mustForm := got["POST /must-form"]
	require.NotNil(t, mustForm.RequestBody)
	require.Equal(t, "application/x-www-form-urlencoded", mustForm.RequestBody.ContentType)
	require.True(t, hasStatus(mustForm, http.StatusBadRequest))

	for _, key := range []string{"GET /must-query", "GET /should-query", "GET /bind-query", "GET /query-shortcut"} {
		r := got[key]
		require.Nil(t, r.RequestBody, "%s Query binding is not a request body", key)
		require.True(t, hasParam(r, extract.InQuery, "limit"), key)
		require.True(t, hasParam(r, extract.InQuery, "since"), key)
	}
	require.True(t, hasStatus(got["GET /must-query"], http.StatusBadRequest))
	require.True(t, hasStatus(got["GET /bind-query"], http.StatusBadRequest))
	require.False(t, hasStatus(got["GET /should-query"], http.StatusBadRequest))

	hdr := got["GET /headers"]
	require.True(t, hasParam(hdr, extract.InHeader, "X-Token"))
	require.Nil(t, hdr.RequestBody)

	uri := got["GET /uri/{id}"]
	require.True(t, hasParam(uri, extract.InPath, "id"))
	require.True(t, paramRequired(uri, extract.InPath, "id"))
	require.True(t, hasStatus(uri, http.StatusBadRequest), "BindUri aborts with 400")

	bindWith := got["POST /bind-with"]
	require.NotNil(t, bindWith.RequestBody)
	require.Equal(t, "application/json", bindWith.RequestBody.ContentType)
	require.True(t, hasStatus(bindWith, http.StatusBadRequest))

	abort := got["GET /abort-error"]
	require.True(t, hasStatus(abort, http.StatusNotFound))
	require.False(t, hasStatus(abort, http.StatusOK), "abort-only handler must not gain implicit 200")
	require.Nil(t, responseByStatus(abort, http.StatusNotFound).Body)

	pw := got["POST /password"]
	require.NotNil(t, pw.RequestBody)
	require.True(t, hasStatus(pw, http.StatusOK), "ChangePassword-style success writes nothing")
	require.True(t, hasStatus(pw, http.StatusBadRequest))
	require.True(t, hasStatus(pw, http.StatusInternalServerError))

	ptr := got["POST /ptr-bind"]
	require.NotNil(t, ptr.RequestBody)
	require.Equal(t, "application/json", ptr.RequestBody.ContentType)
	require.Equal(t, "CreateAppRequestRequest", ptr.RequestBody.Schema.Ref)

	star := got["POST /star-bind"]
	require.NotNil(t, star.RequestBody)
	require.Equal(t, "application/json", star.RequestBody.ContentType)
	require.Equal(t, "CreateAppRequestRequest", star.RequestBody.Schema.Ref)

	leakA := got["POST /leak-a"]
	require.NotNil(t, leakA.RequestBody)
	require.Equal(t, "CreateAppRequestRequest", leakA.RequestBody.Schema.Ref)
	leakB := got["POST /leak-b"]
	require.NotNil(t, leakB.RequestBody)
	require.Equal(t, "NoteReq", leakB.RequestBody.Schema.Ref)
	require.NotEqual(t, leakA.RequestBody.Schema.Ref, leakB.RequestBody.Schema.Ref)

	helper := got["GET /abort-helper"]
	require.True(t, hasStatus(helper, http.StatusBadRequest), "successOrAbort(ctx, 400, ...)")
	require.True(t, hasStatus(helper, http.StatusInternalServerError), "successOrAbort(ctx, 500, ...)")
	require.True(t, hasStatus(helper, http.StatusOK))

	pure := got["GET /abort-pure"]
	require.True(t, hasStatus(pure, http.StatusConflict))
	conflict := responseByStatus(pure, http.StatusConflict)
	require.NotNil(t, conflict.Body)
	require.Equal(t, "application/json", conflict.Body.ContentType)

	xml := got["POST /bind-xml"]
	require.NotNil(t, xml.RequestBody)
	require.Equal(t, "application/xml", xml.RequestBody.ContentType)
	require.True(t, hasStatus(xml, http.StatusBadRequest))

	yaml := got["POST /should-yaml"]
	require.NotNil(t, yaml.RequestBody)
	require.Equal(t, "application/yaml", yaml.RequestBody.ContentType)
	require.False(t, hasStatus(yaml, http.StatusBadRequest))

	assertRouteOrder(t, spec)
}

func TestExtract_GinIssue37Review(t *testing.T) {
	start := time.Now()
	spec := mustExtract(t, "gin/issue37review", extract.Options{Engine: "gin"})
	require.Less(t, time.Since(start), 10*time.Second, "alias cycles and recursive embeds must terminate")
	got := indexRoutes(spec)

	query := got["GET /query-json-tag"]
	require.True(t, hasExactParam(query, extract.InQuery, "Name"), "query binding uses the Go field name when form tag is absent")
	require.False(t, hasExactParam(query, extract.InQuery, "name"), "query binding must not fall back to the json tag")

	form := got["POST /must-form-title"]
	require.NotNil(t, form.RequestBody)
	require.Equal(t, "application/x-www-form-urlencoded", form.RequestBody.ContentType)
	formSch := bodySchema(spec, form.RequestBody)
	require.NotNil(t, formSch)
	require.True(t, hasProp(formSch, "title"), "form-encoded body uses the form tag")
	require.False(t, hasProp(formSch, "Title"))

	dualJSON := got["POST /dual-json"]
	require.NotNil(t, dualJSON.RequestBody)
	require.Equal(t, "application/json", dualJSON.RequestBody.ContentType)
	jsonSch := bodySchema(spec, dualJSON.RequestBody)
	require.NotNil(t, jsonSch)
	require.True(t, hasProp(jsonSch, "json_name"))
	require.False(t, hasProp(jsonSch, "form_name"))

	dualForm := got["POST /dual-form"]
	require.NotNil(t, dualForm.RequestBody)
	require.Equal(t, "application/x-www-form-urlencoded", dualForm.RequestBody.ContentType)
	dualFormSch := bodySchema(spec, dualForm.RequestBody)
	require.NotNil(t, dualFormSch)
	require.True(t, hasProp(dualFormSch, "form_name"))
	require.False(t, hasProp(dualFormSch, "json_name"))
	if dualJSON.RequestBody.Schema != nil && dualForm.RequestBody.Schema != nil {
		require.NotEqual(t, dualJSON.RequestBody.Schema.Ref, dualForm.RequestBody.Schema.Ref,
			"JSON and form representations of the same Go type must stay distinct")
	}

	require.Contains(t, got, "POST /bind-cycle")

	local := got["POST /local-json-name"]
	if local.RequestBody != nil {
		require.NotEqual(t, "application/json", local.RequestBody.ContentType,
			"a local object named JSON must not be treated as binding.JSON")
		require.Equal(t, "application/xml", local.RequestBody.ContentType)
	}

	ignored := got["GET /ignored-embed"]
	require.True(t, hasParam(ignored, extract.InQuery, "limit"))
	require.Contains(t, got, "GET /recurse-embed")
	require.True(t, hasParam(got["GET /recurse-embed"], extract.InQuery, "limit"))

	repeat := got["GET /repeat-helper"]
	require.True(t, hasStatus(repeat, http.StatusNotFound))
	require.False(t, hasStatus(repeat, http.StatusOK), "repeated helper abort must keep the write and not gain implicit 200")

	sw := got["GET /switch-abort"]
	require.True(t, hasStatus(sw, http.StatusNotFound))
	require.True(t, hasStatus(sw, http.StatusOK), "switch case that may not run keeps implicit 200")

	tagless := got["GET /tagless-switch-abort"]
	require.True(t, hasStatus(tagless, http.StatusNotFound))
	require.True(t, hasStatus(tagless, http.StatusOK), "tagless switch case that may not run keeps implicit 200")

	taglessDef := got["GET /tagless-switch-default"]
	require.True(t, hasStatus(taglessDef, http.StatusNotFound))
	require.True(t, hasStatus(taglessDef, http.StatusInternalServerError), "tagless switch default is a reachable write")
	require.False(t, hasStatus(taglessDef, http.StatusOK), "tagless switch with default always writes")

	rg := got["GET /range-abort"]
	require.True(t, hasStatus(rg, http.StatusNotFound))
	require.True(t, hasStatus(rg, http.StatusOK), "range that may be empty keeps implicit 200")

	loop := got["GET /for-abort"]
	require.True(t, hasStatus(loop, http.StatusNotFound))
	require.True(t, hasStatus(loop, http.StatusOK), "conditional for that may not run keeps implicit 200")

	httpErr := got["GET /http-error"]
	require.True(t, hasStatus(httpErr, http.StatusInternalServerError))
	require.False(t, hasStatus(httpErr, http.StatusOK), "http.Error in a Gin handler is a write")

	cb := got["GET /maybe-callback"]
	require.True(t, hasStatus(cb, http.StatusNotFound))
	require.True(t, hasStatus(cb, http.StatusOK), "conditional callback argument is not an unconditional write")

	helperBody := got["POST /helper-body-order"]
	require.NotNil(t, helperBody.RequestBody)
	require.Equal(t, "application/json", helperBody.RequestBody.ContentType, "JSON preference applies across helper merges")

	reassign := got["GET /reassign-code"]
	require.True(t, hasStatus(reassign, http.StatusInternalServerError), "helper reassignment of a bound code is 500")
	require.False(t, hasStatus(reassign, http.StatusNotFound), "stale call-site 404 must not survive reassignment")

	swap := got["GET /swap-code"]
	require.True(t, hasStatus(swap, http.StatusInternalServerError), "simultaneous assignment a, b = b, a updates the binding")
	require.False(t, hasStatus(swap, http.StatusNotFound))

	branch := got["GET /branch-rebind"]
	require.True(t, hasStatus(branch, http.StatusBadRequest), "false path keeps a=400")
	require.True(t, hasStatus(branch, http.StatusInternalServerError), "true path rebinds a=500")

	branchUnk := got["GET /branch-rebind-unknown"]
	require.True(t, hasStatus(branchUnk, http.StatusBadRequest), "false path keeps a=400 when the true path is unresolved")
	require.False(t, hasStatus(branchUnk, http.StatusOK), "AbortWithStatus is a write even when one branch is unresolved")

	formRec := got["POST /form-recursive"]
	require.NotNil(t, formRec.RequestBody)
	require.Equal(t, "application/x-www-form-urlencoded", formRec.RequestBody.ContentType)
	formRecSch := bodySchema(spec, formRec.RequestBody)
	require.NotNil(t, formRecSch)
	require.True(t, hasProp(formRecSch, "name"))
	require.True(t, hasProp(formRecSch, "child"))
	require.True(t, hasProp(formRecSch, "kids"))

	formAnon := got["POST /form-anon-recursive"]
	require.NotNil(t, formAnon.RequestBody)
	formAnonSch := bodySchema(spec, formAnon.RequestBody)
	require.NotNil(t, formAnonSch)
	require.True(t, hasProp(formAnonSch, "title"))
	require.True(t, hasProp(formAnonSch, "Nested") || hasProp(formAnonSch, "nested"))

	formInline := got["POST /form-anon-inline"]
	require.NotNil(t, formInline.RequestBody)
	formInlineSch := bodySchema(spec, formInline.RequestBody)
	require.NotNil(t, formInlineSch)
	require.True(t, hasProp(formInlineSch, "title"))
	require.True(t, hasProp(formInlineSch, "child"))

	xmlRec := got["POST /xml-recursive"]
	require.NotNil(t, xmlRec.RequestBody)
	require.Equal(t, "application/xml", xmlRec.RequestBody.ContentType)
	xmlRecSch := bodySchema(spec, xmlRec.RequestBody)
	require.NotNil(t, xmlRecSch)
	require.True(t, hasProp(xmlRecSch, "name") || hasProp(xmlRecSch, "Name"))

	xmlJSON := got["POST /xml-json-tag"]
	require.NotNil(t, xmlJSON.RequestBody)
	require.Equal(t, "application/xml", xmlJSON.RequestBody.ContentType)
	xmlJSONSch := bodySchema(spec, xmlJSON.RequestBody)
	require.NotNil(t, xmlJSONSch)
	require.True(t, hasProp(xmlJSONSch, "Name"), "XML schema uses the Go field name when the xml tag is absent")
	require.False(t, hasProp(xmlJSONSch, "json_name"), "XML schema must not fall back to the json tag")
	require.True(t, hasProp(xmlJSONSch, "xml_title"), "explicit xml tag still names the property")

	reentry := got["GET /method-helper-reentry"]
	require.True(t, hasStatus(reentry, http.StatusOK), "first helper call sees GET")
	require.True(t, hasStatus(reentry, http.StatusTeapot), "second helper call after method rewrite must not reuse the GET cache entry")

	assertRouteOrder(t, spec)
}

func TestExtract_GinMiddleware(t *testing.T) {
	spec := mustExtract(t, "gin/middleware", extract.Options{Engine: "gin"})
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /secret")
	require.Contains(t, got, "GET /open")
	require.Contains(t, got, "GET /inline")
	require.Contains(t, got, "GET /admin/users")
	require.Contains(t, got, "GET /gate/ping")
	require.Contains(t, got, "GET /dup/again")
	require.Contains(t, got, "GET /factory")

	secret := got["GET /secret"]
	requireBearerAuth(t, secret)
	require.True(t, hasStatus(secret, http.StatusUnauthorized))
	require.True(t, hasStatus(secret, http.StatusOK))
	ok := responseByStatus(secret, http.StatusOK)
	require.NotNil(t, ok.Body)
	require.Equal(t, "application/json", ok.Body.ContentType)
	require.Equal(t, "Secret", ok.Body.Schema.Ref)

	open := got["GET /open"]
	requireBearerAuth(t, open)
	require.True(t, hasStatus(open, http.StatusUnauthorized))
	require.True(t, hasStatus(open, http.StatusNoContent))

	inline := got["GET /inline"]
	requireBearerAuth(t, inline)
	require.True(t, hasStatus(inline, http.StatusUnauthorized))
	require.True(t, hasStatus(inline, http.StatusOK))

	admin := got["GET /admin/users"]
	requireBearerAuth(t, admin)
	require.True(t, hasParam(admin, extract.InHeader, "X-Admin"))
	require.True(t, hasStatus(admin, http.StatusUnauthorized))
	require.True(t, hasStatus(admin, http.StatusForbidden))
	require.True(t, hasStatus(admin, http.StatusOK))

	gate := got["GET /gate/ping"]
	requireBearerAuth(t, gate)
	require.True(t, hasStatus(gate, http.StatusUnauthorized))
	require.True(t, hasStatus(gate, http.StatusNoContent))

	dup := got["GET /dup/again"]
	requireBearerAuth(t, dup)
	require.True(t, hasStatus(dup, http.StatusUnauthorized))
	require.True(t, hasStatus(dup, http.StatusOK))

	factory := got["GET /factory"]
	requireBearerAuth(t, factory)
	require.True(t, hasParam(factory, extract.InHeader, "X-Factory"))
	require.True(t, hasStatus(factory, http.StatusUnauthorized))
	assertRouteOrder(t, spec)
}

func TestExtract_GinReviewFixes(t *testing.T) {
	spec := mustExtract(t, "gin/reviewfixes", extract.Options{Engine: "gin"})
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /items")
	require.Contains(t, got, "POST /items")
	require.NotContains(t, got, "PUT /items")

	require.Contains(t, got, "GET /public/{filepath}")
	require.Contains(t, got, "HEAD /public/{filepath}")
	require.Contains(t, got, "GET /robots.txt")
	require.Contains(t, got, "HEAD /robots.txt")

	require.Contains(t, got, "GET /api/")
	require.Contains(t, got, "GET /gone/x")
	require.NotContains(t, got, "GET /api/../gone/x")

	slice := got["GET /slice"]
	requireBearerAuth(t, slice)
	require.True(t, hasStatus(slice, http.StatusUnauthorized))

	gslice := got["GET /gslice/in"]
	requireBearerAuth(t, gslice)

	early := got["GET /early"]
	requireNoBearerAuth(t, early)
	late := got["GET /late"]
	requireBearerAuth(t, late)
	require.True(t, hasStatus(late, http.StatusUnauthorized))

	require.Contains(t, got, "GET /local/users")
	require.NotContains(t, got, "GET /dynamic")
	require.NotContains(t, got, "GET /nope/dynamic")

	require.Contains(t, got, "GET /v1/api/users")
	require.Contains(t, got, "GET /legacy/api/users")
	require.NotContains(t, got, "GET /api/users")

	require.Contains(t, got, "GET /factory/wrapped")
	require.NotContains(t, got, "GET /wrapped")

	ver := got["GET /v{version}/users"]
	require.True(t, hasParam(ver, extract.InPath, "version"))
	user := got["GET /users/{user-id}"]
	require.True(t, hasParam(user, extract.InPath, "user-id"))
	require.False(t, hasParam(user, extract.InPath, "userid"))

	require.Contains(t, got, "GET /named")

	bindGet := got["GET /bind-get"]
	require.Nil(t, bindGet.RequestBody)
	require.True(t, hasParam(bindGet, extract.InQuery, "name"))
	require.True(t, hasStatus(bindGet, http.StatusBadRequest))
	require.True(t, hasStatus(bindGet, http.StatusOK))

	bindPost := got["POST /bind-post"]
	requireNegotiateBody(t, bindPost.RequestBody)
	require.True(t, hasStatus(bindPost, http.StatusBadRequest))
	bindPostOK := responseByStatus(bindPost, http.StatusOK)
	require.NotNil(t, bindPostOK)
	require.Nil(t, bindPostOK.Body, "Bind must not attach the dest type to the success response")

	bindJSON := got["POST /bindjson-silent"]
	require.NotNil(t, bindJSON.RequestBody)
	require.Equal(t, "application/json", bindJSON.RequestBody.ContentType)
	require.True(t, hasStatus(bindJSON, http.StatusBadRequest))
	require.True(t, hasStatus(bindJSON, http.StatusCreated))

	shouldJSON := got["POST /shouldbindjson-silent"]
	require.NotNil(t, shouldJSON.RequestBody)
	require.Equal(t, "application/json", shouldJSON.RequestBody.ContentType)
	require.True(t, hasStatus(shouldJSON, http.StatusCreated))
	require.False(t, hasStatus(shouldJSON, http.StatusBadRequest))

	fmtOK := responseByStatus(got["GET /fmt"], http.StatusOK)
	require.NotNil(t, fmtOK.Body)
	require.Equal(t, "text/plain", fmtOK.Body.ContentType)
	require.Nil(t, fmtOK.Body.Example)

	plainOK := responseByStatus(got["GET /plain"], http.StatusOK)
	require.NotNil(t, plainOK.Body)
	require.Equal(t, "hello", plainOK.Body.Example)

	hdr := responseByStatus(got["GET /hdr"], http.StatusOK)
	require.True(t, hasRespHeader(hdr, "X-Request-Id"))
	require.False(t, hasRespHeader(hdr, "X-Deleted"))

	typed := responseByStatus(got["GET /typed"], http.StatusOK)
	require.True(t, hasRespHeader(typed, "X-Typed"))

	assertRouteOrder(t, spec)
}

func TestExtract_GinConditionalMiddleware(t *testing.T) {
	spec := mustExtract(t, "gin/conditionalmw", extract.Options{Engine: "gin"})
	got := indexRoutes(spec)

	getHead := []string{
		"GET /health", "HEAD /health", "GET /version", "GET /plain",
		"GET /any", "HEAD /any", "GET /admin/users", "GET /inline",
		"GET /or/x", "GET /sw/x", "GET /maybe/x",
	}
	for _, key := range getHead {
		require.Contains(t, got, key, "missing %s", key)
		r := got[key]
		require.False(t, hasStatus(r, http.StatusBadRequest), "%s must not get method-guarded middleware 400", key)
		require.True(t, hasStatus(r, http.StatusUnauthorized), "%s keeps auth 401", key)
	}

	require.True(t, hasStatus(got["GET /health"], http.StatusOK))
	require.True(t, hasStatus(got["HEAD /health"], http.StatusOK))
	require.True(t, hasStatus(got["GET /version"], http.StatusOK))
	require.True(t, hasStatus(got["GET /plain"], http.StatusOK))

	plainOK := responseByStatus(got["GET /plain"], http.StatusOK)
	require.NotNil(t, plainOK)
	require.NotNil(t, plainOK.Body)
	require.Equal(t, "text/plain", plainOK.Body.ContentType)
	require.Equal(t, "text/plain", contentTypeHeaderDesc(plainOK))

	mutating := []string{
		"POST /items", "PUT /items", "POST /any", "PUT /any",
		"PATCH /any", "DELETE /any", "POST /admin/users", "POST /inline",
	}
	for _, key := range mutating {
		require.Contains(t, got, key, "missing %s", key)
		r := got[key]
		require.True(t, hasStatus(r, http.StatusBadRequest), "%s keeps method-guarded middleware 400", key)
		require.True(t, hasStatus(r, http.StatusUnauthorized), "%s keeps auth 401", key)
		bad := responseByStatus(r, http.StatusBadRequest)
		require.NotNil(t, bad, key)
		if bad.Body != nil {
			require.NotContains(t, bad.Body.ContentType, ";", "%s media type must drop parameters", key)
			require.Equal(t, "text/plain", bad.Body.ContentType, key)
			require.Equal(t, "text/plain", contentTypeHeaderDesc(bad), key)
		}
	}

	postItems := got["POST /items"]
	require.True(t, hasStatus(postItems, http.StatusCreated))
	require.NotNil(t, postItems.RequestBody)
	require.Equal(t, "application/json", postItems.RequestBody.ContentType)

	adminGET := got["GET /admin/users"]
	requireBearerAuth(t, adminGET)
	require.True(t, hasParam(adminGET, extract.InHeader, "X-Admin"))
	require.True(t, hasStatus(adminGET, http.StatusForbidden))
	require.True(t, hasStatus(adminGET, http.StatusOK))
	require.False(t, hasStatus(adminGET, http.StatusBadRequest))

	adminPOST := got["POST /admin/users"]
	require.True(t, hasStatus(adminPOST, http.StatusForbidden))
	require.True(t, hasStatus(adminPOST, http.StatusCreated))
	require.True(t, hasStatus(adminPOST, http.StatusBadRequest))
	admin400 := responseByStatus(adminPOST, http.StatusBadRequest)
	require.NotNil(t, admin400)
	require.NotNil(t, admin400.Body)
	require.Equal(t, "text/plain", admin400.Body.ContentType)
	require.Equal(t, "text/plain", contentTypeHeaderDesc(admin400))

	// || combination: 409 only on POST/PUT.
	require.False(t, hasStatus(got["GET /or/x"], http.StatusConflict))
	require.True(t, hasStatus(got["POST /or/x"], http.StatusConflict))
	require.True(t, hasStatus(got["PUT /or/x"], http.StatusConflict))
	require.True(t, hasStatus(got["GET /or/x"], http.StatusUnauthorized))

	// Method switch: 415 only on POST.
	require.False(t, hasStatus(got["GET /sw/x"], http.StatusUnsupportedMediaType))
	require.True(t, hasStatus(got["POST /sw/x"], http.StatusUnsupportedMediaType))

	// Unknown non-method condition: keep 418 on every method.
	require.True(t, hasStatus(got["GET /maybe/x"], http.StatusTeapot))
	require.True(t, hasStatus(got["POST /maybe/x"], http.StatusTeapot))

	// Post-c.Next() error handler: 400 is kept (unknown Errors condition).
	after := got["GET /after/ping"]
	require.True(t, hasStatus(after, http.StatusNoContent))
	require.True(t, hasStatus(after, http.StatusBadRequest))
	require.True(t, hasStatus(after, http.StatusUnauthorized))

	assertRouteOrder(t, spec)
}

func TestExtract_GinMethodState(t *testing.T) {
	spec := mustExtract(t, "gin/methodstate", extract.Options{Engine: "gin"})
	got := indexRoutes(spec)

	// Finding 1: unlabeled break in a condition-less loop keeps trailing 404.
	loopBreak := got["GET /loop-break"]
	require.True(t, hasStatus(loopBreak, http.StatusOK))
	require.True(t, hasStatus(loopBreak, http.StatusNotFound), "reachable break must keep trailing 404")

	// Unlabeled break inside nested loop / nested switch does not exit the
	// outer loop; trailing 404 is dropped because the body always returns.
	loopNested := got["GET /loop-nested"]
	require.True(t, hasStatus(loopNested, http.StatusOK))
	require.False(t, hasStatus(loopNested, http.StatusNotFound), "nested unlabeled break must not keep trailing 404")

	loopSwitch := got["GET /loop-switch"]
	require.True(t, hasStatus(loopSwitch, http.StatusOK))
	require.False(t, hasStatus(loopSwitch, http.StatusNotFound), "nested switch break must not keep trailing 404")

	// Labeled break targeting the outer loop keeps trailing 404.
	loopLabel := got["GET /loop-label"]
	require.True(t, hasStatus(loopLabel, http.StatusNotFound), "labeled break from nested switch must keep trailing 404")
	loopLabelFor := got["GET /loop-label-for"]
	require.True(t, hasStatus(loopLabelFor, http.StatusNotFound), "labeled break from nested loop must keep trailing 404")

	// Finding 2: rewriting c.Request.Method then branching on it keeps 418.
	require.True(t, hasStatus(got["GET /rewrite-handler"], http.StatusTeapot))
	require.True(t, hasStatus(got["GET /helper-rewrite"], http.StatusTeapot))

	// Finding 3: method state carries through middleware in execution order.
	require.True(t, hasStatus(got["GET /global-rewrite"], http.StatusTeapot), "global MW rewrite GET->POST then POST 418")
	require.True(t, hasStatus(got["GET /inline-rewrite"], http.StatusTeapot), "inline MW rewrite then handler branch")
	require.Contains(t, got, "GET /after-next")
	require.False(t, hasStatus(got["GET /after-next"], http.StatusTeapot), "method rewrite after c.Next() must not reach later handler")
	require.True(t, hasStatus(got["GET /after-next"], http.StatusOK))
	require.True(t, hasStatus(got["GET /unknown-rewrite"], http.StatusTeapot), "unknown method rewrite must not prune later 418")

	public := got["GET /public/{filepath}"]
	require.True(t, hasStatus(public, http.StatusTeapot), "static-route MW must inherit rewritten method")
	require.True(t, hasStatus(got["GET /g/x"], http.StatusTeapot), "group router MW rewrite then later MW 418")
	require.True(t, hasStatus(got["GET /g/assets/{filepath}"], http.StatusTeapot), "group static-route MW")

	assertRouteOrder(t, spec)
}

func TestExtract_GinAutoEngine(t *testing.T) {
	spec := mustExtract(t, "gin/basic", extract.Options{})
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /ping")
	require.Equal(t, extract.FrameworkGin, got["GET /ping"].Framework)
}

func TestExtract_GinGroupsDeterministic(t *testing.T) {
	a := mustExtract(t, "gin/groups", extract.Options{Engine: "gin"})
	b := mustExtract(t, "gin/groups", extract.Options{Engine: "gin"})
	require.Equal(t, routeKeys(a), routeKeys(b))
	require.Equal(t, paramNames(a), paramNames(b))
}

func TestExtract_UnknownEngine(t *testing.T) {
	_, err := extract.Extract([]string{testdata(t, "stdlib/basic")}, extract.Options{Engine: "echo"})
	require.Error(t, err)
	require.Contains(t, err.Error(), "unknown engine")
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

func schemaRef(body *extract.Body) string {
	if body == nil || body.Schema == nil {
		return ""
	}
	return body.Schema.Ref
}

func bodySchema(spec *extract.Spec, body *extract.Body) *extract.Schema {
	if body == nil || body.Schema == nil {
		return nil
	}
	if body.Schema.Ref != "" && spec != nil {
		if s, ok := spec.Schemas[body.Schema.Ref]; ok {
			return s
		}
	}
	return body.Schema
}

func hasExactParam(r extract.Route, in, name string) bool {
	for _, p := range r.Params {
		if p.In == in && p.Name == name {
			return true
		}
	}
	return false
}

func paramRequired(r extract.Route, in, name string) bool {
	for _, p := range r.Params {
		if p.In == in && (p.Name == name || http.CanonicalHeaderKey(p.Name) == http.CanonicalHeaderKey(name)) {
			return p.Required
		}
	}
	return false
}

func paramExample(r extract.Route, in, name string) string {
	for _, p := range r.Params {
		if p.In == in && p.Name == name {
			return p.Example
		}
	}
	return ""
}

func paramPattern(r extract.Route, in, name string) string {
	for _, p := range r.Params {
		if p.In == in && p.Name == name {
			return p.Pattern
		}
		if p.In == in && http.CanonicalHeaderKey(p.Name) == http.CanonicalHeaderKey(name) {
			return p.Pattern
		}
	}
	return ""
}

func hasRespHeader(resp *extract.Response, name string) bool {
	if resp == nil {
		return false
	}
	for _, h := range resp.Headers {
		if http.CanonicalHeaderKey(h.Name) == http.CanonicalHeaderKey(name) {
			return true
		}
	}
	return false
}

func contentTypeHeaderDesc(resp *extract.Response) string {
	if resp == nil {
		return ""
	}
	for _, h := range resp.Headers {
		if http.CanonicalHeaderKey(h.Name) == "Content-Type" {
			return h.Description
		}
	}
	return ""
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

func hasSecurityScheme(r extract.Route, name string) bool {
	for _, req := range r.Security {
		if _, ok := req[name]; ok {
			return true
		}
	}
	return false
}

func hasBearerAuth(r extract.Route) bool {
	return hasSecurityScheme(r, "bearerAuth")
}

func requireBearerAuth(t *testing.T, r extract.Route) {
	t.Helper()
	require.True(t, hasBearerAuth(r), "%s %s missing bearerAuth", r.Method, r.Path)
	require.False(t, hasParam(r, extract.InHeader, "Authorization"), "%s %s Authorization should be a security scheme", r.Method, r.Path)
}

func requireNoBearerAuth(t *testing.T, r extract.Route) {
	t.Helper()
	require.False(t, hasBearerAuth(r), "%s %s unexpected bearerAuth", r.Method, r.Path)
	require.False(t, hasParam(r, extract.InHeader, "Authorization"), "%s %s unexpected Authorization param", r.Method, r.Path)
}

func requireAPIKeyAuth(t *testing.T, r extract.Route) {
	t.Helper()
	require.True(t, hasSecurityScheme(r, "apiKeyAuth"), "%s %s missing apiKeyAuth", r.Method, r.Path)
	require.False(t, hasParam(r, extract.InHeader, "X-API-Key"), "%s %s X-API-Key should be a security scheme", r.Method, r.Path)
	require.False(t, hasParam(r, extract.InHeader, "X-Api-Key"), "%s %s X-Api-Key should be a security scheme", r.Method, r.Path)
}

func assertRouteOrder(t *testing.T, spec *extract.Spec) {
	t.Helper()
	for i := 1; i < len(spec.Routes); i++ {
		prev, cur := spec.Routes[i-1], spec.Routes[i]
		if prev.Path == cur.Path {
			require.LessOrEqual(t, methodRank(prev.Method), methodRank(cur.Method), "%s %s before %s %s", prev.Method, prev.Path, cur.Method, cur.Path)
			continue
		}
		require.Less(t, prev.Path, cur.Path, "%s before %s", prev.Path, cur.Path)
	}
	for _, r := range spec.Routes {
		for i := 1; i < len(r.Params); i++ {
			prev, cur := r.Params[i-1], r.Params[i]
			if prev.In == cur.In {
				require.LessOrEqual(t, prev.Name, cur.Name, "params on %s %s", r.Method, r.Path)
				continue
			}
			require.LessOrEqual(t, paramRank(prev.In), paramRank(cur.In), "params on %s %s", r.Method, r.Path)
		}
		for i := 1; i < len(r.Responses); i++ {
			require.LessOrEqual(t, r.Responses[i-1].Status, r.Responses[i].Status, "responses on %s %s", r.Method, r.Path)
		}
	}
}

func methodRank(m string) int {
	switch m {
	case "GET":
		return 1
	case "HEAD":
		return 2
	case "POST":
		return 3
	case "PUT":
		return 4
	case "PATCH":
		return 5
	case "DELETE":
		return 6
	case "OPTIONS":
		return 7
	case "TRACE":
		return 8
	case "CONNECT":
		return 9
	default:
		return 50
	}
}

func paramRank(in string) int {
	switch in {
	case extract.InPath:
		return 1
	case extract.InQuery:
		return 2
	case extract.InHeader:
		return 3
	default:
		return 9
	}
}

func routeKeys(spec *extract.Spec) []string {
	out := make([]string, 0, len(spec.Routes))
	for _, r := range spec.Routes {
		out = append(out, r.Method+" "+r.Path)
	}
	return out
}

func paramNames(spec *extract.Spec) []string {
	var out []string
	for _, r := range spec.Routes {
		for _, p := range r.Params {
			out = append(out, r.Method+" "+r.Path+" "+p.In+":"+p.Name)
		}
	}
	return out
}
