package extract_test

import (
	"testing"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/stretchr/testify/require"
)

func TestExtract_Issue133GinSharedPathParams(t *testing.T) {
	spec := mustExtract(t, "gin/issue133", extract.Options{Engine: "gin"})
	assertIssue133SharedPathParams(t, spec, "/files/{filepath}", "filepath")
}

func TestExtract_Issue133StdlibSharedPathParams(t *testing.T) {
	spec := mustExtract(t, "stdlib/issue133", extract.Options{Engine: "stdlib"})
	assertIssue133SharedPathParams(t, spec, "/files/{filepath}", "filepath")
}

func TestExtract_Issue133ChiSharedPathParams(t *testing.T) {
	spec := mustExtract(t, "chi/issue133", extract.Options{Engine: "chi"})
	assertIssue133SharedPathParams(t, spec, "/files/{*}", "*")
}

func TestExtract_Issue133GorillaSharedPathParams(t *testing.T) {
	spec := mustExtract(t, "gorilla/issue133", extract.Options{Engine: "gorilla"})
	assertIssue133SharedPathParams(t, spec, "/files/{filepath}", "filepath")
}

func TestExtract_Issue133HttpRouterSharedPathParams(t *testing.T) {
	spec := mustExtract(t, "httprouter/issue133", extract.Options{Engine: "httprouter"})
	assertIssue133SharedPathParams(t, spec, "/files/{filepath}", "filepath")
}

func assertIssue133SharedPathParams(t *testing.T, spec *extract.Spec, filesPath, filesParam string) {
	t.Helper()
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /badges/{owner}")
	require.Contains(t, got, "GET /badges/{owner}/{repo_name}")
	require.Contains(t, got, "GET "+filesPath)
	require.Contains(t, got, "GET /users/{id}")

	owner := got["GET /badges/{owner}"]
	require.True(t, hasParam(owner, extract.InPath, "owner"))
	require.True(t, paramRequired(owner, extract.InPath, "owner"))
	require.False(t, hasParam(owner, extract.InPath, "repo_name"))
	require.True(t, hasParam(owner, extract.InQuery, "format"))
	require.True(t, hasParam(owner, extract.InHeader, "X-Request-Id"))

	both := got["GET /badges/{owner}/{repo_name}"]
	require.True(t, hasParam(both, extract.InPath, "owner"))
	require.True(t, hasParam(both, extract.InPath, "repo_name"))
	require.True(t, paramRequired(both, extract.InPath, "owner"))
	require.True(t, paramRequired(both, extract.InPath, "repo_name"))
	require.True(t, hasParam(both, extract.InQuery, "format"))
	require.True(t, hasParam(both, extract.InHeader, "X-Request-Id"))

	files := got["GET "+filesPath]
	require.True(t, hasParam(files, extract.InPath, filesParam))
	require.True(t, paramRequired(files, extract.InPath, filesParam))
	require.False(t, hasParam(files, extract.InPath, "id"))
	require.False(t, hasParam(files, extract.InPath, "owner"))
	require.False(t, hasParam(files, extract.InPath, "repo_name"))

	users := got["GET /users/{id}"]
	require.True(t, hasParam(users, extract.InPath, "id"))
	require.True(t, paramRequired(users, extract.InPath, "id"))
	require.False(t, hasParam(users, extract.InPath, filesParam))
	require.False(t, hasParam(users, extract.InPath, "owner"))
	require.False(t, hasParam(users, extract.InPath, "repo_name"))

	assertOpenAPIValid(t, spec)
	assertRouteOrder(t, spec)
}
