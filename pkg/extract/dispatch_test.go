package extract_test

import (
	"net/http"
	"testing"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/stretchr/testify/require"
)

func TestExtract_Issue18(t *testing.T) {
	spec := mustExtract(t, "stdlib/issue18", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /health")
	require.Contains(t, got, "POST /health")
	require.Contains(t, got, "GET /v1/health")
	require.Contains(t, got, "POST /v1/users")
	require.NotContains(t, got, "GET /")
	require.NotContains(t, got, "POST /")

	getHealth := got["GET /health"]
	require.True(t, hasStatus(getHealth, http.StatusOK))
	require.False(t, hasStatus(getHealth, http.StatusBadRequest))
	require.False(t, hasStatus(getHealth, http.StatusAccepted))
	require.Nil(t, getHealth.RequestBody)
	ok := responseByStatus(getHealth, http.StatusOK)
	require.NotNil(t, ok)
	require.NotNil(t, ok.Body)
	require.Equal(t, "application/json", ok.Body.ContentType)
	require.Equal(t, "Health", ok.Body.Schema.Ref)

	postHealth := got["POST /health"]
	require.NotNil(t, postHealth.RequestBody)
	require.Equal(t, "application/json", postHealth.RequestBody.ContentType)
	require.True(t, hasStatus(postHealth, http.StatusBadRequest))
	require.True(t, hasStatus(postHealth, http.StatusAccepted))
	require.False(t, hasStatus(postHealth, http.StatusOK))

	v1 := got["GET /v1/health"]
	require.True(t, hasStatus(v1, http.StatusOK))
	require.False(t, hasStatus(v1, http.StatusCreated))
	require.False(t, v1.MethodDefaulted)

	users := got["POST /v1/users"]
	require.True(t, hasStatus(users, http.StatusCreated))
	require.False(t, hasStatus(users, http.StatusOK))
	require.False(t, users.MethodDefaulted)

	assertRouteOrder(t, spec)
}

func TestExtract_DispatchNtfy(t *testing.T) {
	spec := mustExtract(t, "stdlib/dispatchntfy", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /v1/health")
	require.Contains(t, got, "GET /")
	require.Contains(t, got, "GET /v1/ready")
	require.Contains(t, got, "HEAD /v1/ready")
	require.Contains(t, got, "POST /v1/account")
	require.Contains(t, got, "GET /v1/files/{path}")
	require.NotContains(t, got, "POST /")
	require.NotContains(t, got, "GET /v1/account")

	health := got["GET /v1/health"]
	require.True(t, hasStatus(health, http.StatusOK))
	require.False(t, hasStatus(health, http.StatusCreated))
	require.False(t, hasStatus(health, http.StatusNotFound))
	require.Nil(t, health.RequestBody)
	ok := responseByStatus(health, http.StatusOK)
	require.NotNil(t, ok)
	require.NotNil(t, ok.Body)
	require.Equal(t, "Health", ok.Body.Schema.Ref)

	home := got["GET /"]
	require.True(t, hasStatus(home, http.StatusOK))
	require.False(t, hasStatus(home, http.StatusNotFound))
	require.False(t, hasStatus(home, http.StatusCreated))

	ready := got["GET /v1/ready"]
	require.True(t, hasStatus(ready, http.StatusNoContent))
	require.False(t, hasStatus(ready, http.StatusOK))
	require.True(t, hasStatus(got["HEAD /v1/ready"], http.StatusNoContent))

	acct := got["POST /v1/account"]
	require.NotNil(t, acct.RequestBody)
	require.Equal(t, "application/json", acct.RequestBody.ContentType)
	require.True(t, hasStatus(acct, http.StatusBadRequest))
	require.True(t, hasStatus(acct, http.StatusCreated))
	require.False(t, hasStatus(acct, http.StatusOK))

	files := got["GET /v1/files/{path}"]
	require.True(t, hasParam(files, extract.InPath, "path"))
	require.True(t, hasStatus(files, http.StatusOK))
	require.True(t, files.MethodDefaulted)

	assertRouteOrder(t, spec)
}

func TestExtract_DispatchSwitch(t *testing.T) {
	spec := mustExtract(t, "stdlib/dispatchswitch", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /sw/health")
	require.Contains(t, got, "POST /sw/health")
	require.Contains(t, got, "GET /sw/users")
	require.Contains(t, got, "GET /tl/health")
	require.Contains(t, got, "POST /tl/users")
	require.NotContains(t, got, "GET /")
	require.NotContains(t, got, "POST /")

	getH := got["GET /sw/health"]
	require.True(t, hasStatus(getH, http.StatusOK))
	require.False(t, hasStatus(getH, http.StatusAccepted))
	require.False(t, hasStatus(getH, http.StatusNotFound))

	postH := got["POST /sw/health"]
	require.True(t, hasStatus(postH, http.StatusAccepted))
	require.False(t, hasStatus(postH, http.StatusOK))

	users := got["GET /sw/users"]
	require.True(t, hasStatus(users, http.StatusCreated))
	require.True(t, users.MethodDefaulted)

	tlH := got["GET /tl/health"]
	require.True(t, hasStatus(tlH, http.StatusOK))
	require.False(t, hasStatus(tlH, http.StatusCreated))
	require.False(t, tlH.MethodDefaulted)

	tlU := got["POST /tl/users"]
	require.True(t, hasStatus(tlU, http.StatusCreated))
	require.False(t, hasStatus(tlU, http.StatusOK))

	assertRouteOrder(t, spec)
}

func TestExtract_DispatchWhoami(t *testing.T) {
	spec := mustExtract(t, "stdlib/dispatchwhoami", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /health")
	require.Contains(t, got, "POST /health")
	require.Contains(t, got, "GET /switch")
	require.Contains(t, got, "POST /switch")
	require.NotContains(t, got, "PUT /switch")

	getHealth := got["GET /health"]
	require.True(t, hasStatus(getHealth, http.StatusOK))
	require.False(t, hasStatus(getHealth, http.StatusBadRequest))
	require.False(t, hasStatus(getHealth, http.StatusAccepted))
	require.Nil(t, getHealth.RequestBody)
	ok := responseByStatus(getHealth, http.StatusOK)
	require.NotNil(t, ok)
	require.NotNil(t, ok.Body)
	require.Equal(t, "Health", ok.Body.Schema.Ref)
	require.True(t, hasParam(getHealth, extract.InHeader, "X-Verbose"))

	postHealth := got["POST /health"]
	require.NotNil(t, postHealth.RequestBody)
	require.True(t, hasStatus(postHealth, http.StatusBadRequest))
	require.True(t, hasStatus(postHealth, http.StatusAccepted))
	require.False(t, hasStatus(postHealth, http.StatusOK))

	getSw := got["GET /switch"]
	require.True(t, hasStatus(getSw, http.StatusOK))
	require.False(t, hasStatus(getSw, http.StatusCreated))
	require.False(t, hasStatus(getSw, http.StatusMethodNotAllowed))

	postSw := got["POST /switch"]
	require.True(t, hasStatus(postSw, http.StatusCreated))
	require.False(t, hasStatus(postSw, http.StatusOK))
	require.False(t, hasStatus(postSw, http.StatusMethodNotAllowed))

	assertRouteOrder(t, spec)
}

func TestExtract_DispatchAlias(t *testing.T) {
	spec := mustExtract(t, "stdlib/dispatchalias", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /v1/health")
	require.Contains(t, got, "POST /v1/users")
	require.NotContains(t, got, "GET /")
	require.NotContains(t, got, "POST /")

	require.True(t, hasStatus(got["GET /v1/health"], http.StatusOK))
	require.False(t, hasStatus(got["GET /v1/health"], http.StatusCreated))
	require.True(t, hasStatus(got["POST /v1/users"], http.StatusCreated))
	require.False(t, hasStatus(got["POST /v1/users"], http.StatusOK))

	assertRouteOrder(t, spec)
}

func TestExtract_DispatchFallback(t *testing.T) {
	spec := mustExtract(t, "stdlib/dispatchfallback", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /drop/ping")
	require.NotContains(t, got, "GET /drop/")
	require.True(t, hasStatus(got["GET /drop/ping"], http.StatusOK))
	require.False(t, hasStatus(got["GET /drop/ping"], http.StatusNotFound))
	require.True(t, got["GET /drop/ping"].MethodDefaulted)

	require.Contains(t, got, "GET /keep/ping")
	require.Contains(t, got, "GET /keep/")
	require.True(t, hasStatus(got["GET /keep/ping"], http.StatusNoContent))
	require.False(t, hasStatus(got["GET /keep/ping"], http.StatusOK))
	keep := got["GET /keep/"]
	require.True(t, hasStatus(keep, http.StatusOK))
	require.False(t, hasStatus(keep, http.StatusNoContent))

	assertRouteOrder(t, spec)
}

func TestExtract_GorillaDispatch(t *testing.T) {
	spec := mustExtract(t, "gorilla/dispatch", extract.Options{Engine: "gorilla"})
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /v1/health")
	require.Contains(t, got, "POST /v1/users")
	require.NotContains(t, got, "GET /")
	require.NotContains(t, got, "POST /")

	health := got["GET /v1/health"]
	require.Equal(t, extract.FrameworkGorilla, health.Framework)
	require.True(t, hasStatus(health, http.StatusOK))
	require.False(t, hasStatus(health, http.StatusCreated))
	require.False(t, health.MethodDefaulted)

	users := got["POST /v1/users"]
	require.Equal(t, extract.FrameworkGorilla, users.Framework)
	require.True(t, hasStatus(users, http.StatusCreated))
	require.False(t, hasStatus(users, http.StatusOK))

	assertRouteOrder(t, spec)
}

func TestExtract_GorillaDispatchMatcherHeaders(t *testing.T) {
	spec := mustExtract(t, "gorilla/dispatchheaders", extract.Options{Engine: "gorilla"})
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /api/denied")
	require.Contains(t, got, "GET /api/checked")
	require.Contains(t, got, "GET /api/inside")
	require.Contains(t, got, "GET /traced/ok")

	denied := got["GET /api/denied"]
	requireAPIKeyAuth(t, denied)
	require.True(t, hasStatus(denied, http.StatusUnauthorized))
	require.False(t, hasParam(denied, extract.InHeader, "X-Api-Key"))
	require.False(t, hasParam(denied, extract.InHeader, "X-API-Key"))

	checked := got["GET /api/checked"]
	requireAPIKeyAuth(t, checked)
	require.True(t, hasStatus(checked, http.StatusUnauthorized))
	require.True(t, hasStatus(checked, http.StatusOK))
	require.False(t, hasParam(checked, extract.InHeader, "X-Api-Key"))

	inside := got["GET /api/inside"]
	require.True(t, hasStatus(inside, http.StatusOK))
	require.False(t, hasStatus(inside, http.StatusUnauthorized))
	require.Empty(t, inside.Security)
	require.True(t, hasParam(inside, extract.InHeader, "X-Api-Key"), "matcher header that is not a security scheme must remain a param")

	traced := got["GET /traced/ok"]
	require.True(t, hasParam(traced, extract.InHeader, "X-Request-Id"))
	require.Equal(t, "^[0-9a-f]+$", paramPattern(traced, extract.InHeader, "X-Request-Id"))
	require.Empty(t, traced.Security)
}

func TestExtract_GorillaDispatchExactHandleFuncDoesNotExpand(t *testing.T) {
	spec := mustExtract(t, "gorilla/dispatchexact", extract.Options{Engine: "gorilla"})
	got := indexRoutes(spec)

	require.NotContains(t, got, "GET /v1/health")
	require.NotContains(t, got, "POST /v1/users")
	require.Contains(t, got, "GET /")
}

func TestExtract_WhoamiReal(t *testing.T) {
	spec := mustExtract(t, "stdlib/whoamireal", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /health")
	require.Contains(t, got, "POST /health")

	getHealth := got["GET /health"]
	require.False(t, getHealth.MethodDefaulted)
	require.Nil(t, getHealth.RequestBody)
	require.False(t, hasStatus(getHealth, http.StatusBadRequest))
	require.True(t, hasStatus(getHealth, http.StatusOK))

	postHealth := got["POST /health"]
	require.False(t, postHealth.MethodDefaulted)
	require.NotNil(t, postHealth.RequestBody)
	require.Equal(t, "application/json", postHealth.RequestBody.ContentType)
	require.NotNil(t, postHealth.RequestBody.Schema)
	require.Equal(t, "integer", postHealth.RequestBody.Schema.Type)
	require.True(t, hasStatus(postHealth, http.StatusBadRequest))
	require.False(t, hasStatus(postHealth, http.StatusOK))

	assertRouteOrder(t, spec)
}

func TestExtract_NtfyReal(t *testing.T) {
	spec := mustExtract(t, "stdlib/ntfyreal", extract.Options{Engine: "stdlib"})
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /")
	require.Contains(t, got, "GET /v1/health")
	require.Contains(t, got, "GET /v1/users")
	require.Contains(t, got, "POST /v1/users")
	require.Contains(t, got, "DELETE /v1/account")
	require.NotContains(t, got, "POST /")
	require.NotContains(t, got, "GET /v1/account")

	home := got["GET /"]
	require.True(t, hasStatus(home, http.StatusOK))
	require.False(t, hasStatus(home, http.StatusCreated))
	require.False(t, hasStatus(home, http.StatusUnauthorized))
	require.False(t, hasStatus(home, http.StatusNotFound))
	require.False(t, home.MethodDefaulted)
	require.Nil(t, home.RequestBody)

	health := got["GET /v1/health"]
	require.True(t, hasStatus(health, http.StatusOK))
	require.False(t, hasStatus(health, http.StatusCreated))
	require.False(t, hasStatus(health, http.StatusNotFound))
	require.False(t, health.MethodDefaulted)
	require.Nil(t, health.RequestBody)
	ok := responseByStatus(health, http.StatusOK)
	require.NotNil(t, ok)
	require.NotNil(t, ok.Body)
	require.Equal(t, "Health", ok.Body.Schema.Ref)

	usersGet := got["GET /v1/users"]
	require.True(t, hasStatus(usersGet, http.StatusOK))
	require.True(t, hasStatus(usersGet, http.StatusUnauthorized))
	require.False(t, hasStatus(usersGet, http.StatusCreated))
	require.False(t, hasStatus(usersGet, http.StatusNoContent))
	require.True(t, hasParam(usersGet, extract.InQuery, "username"))
	require.False(t, usersGet.MethodDefaulted)

	usersPost := got["POST /v1/users"]
	require.NotNil(t, usersPost.RequestBody)
	require.Equal(t, "application/json", usersPost.RequestBody.ContentType)
	require.True(t, hasStatus(usersPost, http.StatusCreated))
	require.True(t, hasStatus(usersPost, http.StatusBadRequest))
	require.True(t, hasStatus(usersPost, http.StatusUnauthorized))
	require.False(t, hasStatus(usersPost, http.StatusOK))
	require.False(t, hasStatus(usersPost, http.StatusNoContent))
	require.False(t, usersPost.MethodDefaulted)

	acct := got["DELETE /v1/account"]
	require.True(t, hasStatus(acct, http.StatusNoContent))
	require.True(t, hasStatus(acct, http.StatusForbidden))
	require.False(t, hasStatus(acct, http.StatusOK))
	require.False(t, hasStatus(acct, http.StatusCreated))
	require.False(t, hasStatus(acct, http.StatusUnauthorized))
	require.False(t, acct.MethodDefaulted)

	require.Contains(t, got, "GET /{topic}")
	topic := got["GET /{topic}"]
	require.True(t, hasParam(topic, extract.InPath, "topic"))
	require.Equal(t, `[-0-9A-Z_a-z]{1,64}`, paramPattern(topic, extract.InPath, "topic"))
	require.True(t, hasStatus(topic, http.StatusOK))
	require.False(t, topic.MethodDefaulted)

	assertRouteOrder(t, spec)
}
