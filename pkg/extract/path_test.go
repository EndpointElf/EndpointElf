package extract

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestParsePattern(t *testing.T) {
	t.Parallel()
	cases := []struct {
		in, method, path string
	}{
		{"GET /users/{id}", "GET", "/users/{id}"},
		{"POST /contact", "POST", "/contact"},
		{"/home", "", "/home"},
		{"GET /{$}", "GET", "/{$}"},
		{"  PUT   /x  ", "PUT", "/x"},
		{"example.com/foo", "", "/foo"},
		{"GET api.example.com/v1/items", "GET", "/v1/items"},
		{"POST api.example.com/", "POST", "/"},
		{"api.example.com/{$}", "", "/{$}"},
		{"GET /files/{path...}", "GET", "/files/{path...}"},
		{"GET /users/{id}/{$}", "GET", "/users/{id}/{$}"},
		{"DELETE /users/{id}/{$}", "DELETE", "/users/{id}/{$}"},
	}
	for _, tc := range cases {
		m, p := parsePattern(tc.in)
		require.Equal(t, tc.method, m, tc.in)
		require.Equal(t, tc.path, p, tc.in)
	}
}

func TestOpenAPIPath(t *testing.T) {
	t.Parallel()
	cases := []struct {
		in    string
		path  string
		names []string
		pats  []string
	}{
		{"/users/{id}", "/users/{id}", []string{"id"}, []string{""}},
		{"/accounts/{accountID}/bank-accounts/{bankAccountID}/verify",
			"/accounts/{accountID}/bank-accounts/{bankAccountID}/verify",
			[]string{"accountID", "bankAccountID"}, []string{"", ""}},
		{"/items/{id:[0-9]+}", "/items/{id}", []string{"id"}, []string{"[0-9]+"}},
		{"/users/{id:[0-9]{2}}", "/users/{id}", []string{"id"}, []string{"[0-9]{2}"}},
		{
			in:    "/users/{id:[0-9]{1,3}}",
			path:  "/users/{id}",
			names: []string{"id"},
			pats:  []string{"[0-9]{1,3}"},
		},
		{"/x/{id:a\\{b}", "/x/{id}", []string{"id"}, []string{`a\{b`}},
		{"/files/{path...}", "/files/{path}", []string{"path"}, []string{""}},
		{"/{$}", "/", nil, nil},
		{"/", "/", nil, nil},
		{"/users/{id}/{$}", "/users/{id}/", []string{"id"}, []string{""}},
		{"/users/{id}/files/{path...}", "/users/{id}/files/{path}", []string{"id", "path"}, []string{"", ""}},
	}
	for _, tc := range cases {
		path, params := openAPIPath(tc.in)
		require.Equal(t, tc.path, path, tc.in)
		require.Len(t, params, len(tc.names), tc.in)
		for i, name := range tc.names {
			require.Equal(t, name, params[i].Name, tc.in)
			require.Equal(t, InPath, params[i].In)
			require.True(t, params[i].Required)
			require.Equal(t, tc.pats[i], params[i].Pattern)
			if tc.pats[i] != "" {
				require.Equal(t, "^(?:"+tc.pats[i]+")$", params[i].Schema.Pattern)
			}
		}
	}
}

func TestGorillaPrefixMatch(t *testing.T) {
	t.Parallel()
	cases := []struct {
		public, tmpl, want string
		ok                 bool
	}{
		{"/apix", "/api", "/apix", true},
		{"/api/inside", "/api", "/api/inside", true},
		{"/outside", "/api", "", false},
		{"/api/acme/ping", "/api/{tenant}", "/api/{tenant}/ping", true},
		{"/api/acme/inside", "/api/{tenant}/", "/api/{tenant}/inside", true},
		{"/outside", "/api/{tenant}", "", false},
		{"/outside", "/api/{tenant}/", "", false},
		{"/api/acme/ping", "/api/{tenant:[a-z]+}", "/api/{tenant:[a-z]+}/ping", true},
		{"/api/123/ping", "/api/{tenant:[a-z]+}", "", false},
		{"/api/42/ping", "/api/{id:[0-9]+}", "/api/{id:[0-9]+}/ping", true},
		{"/api/abc/ping", "/api/{id:[0-9]+}", "", false},
		{"/api/acme/ping", "/api/{tenant:[}", "/api/{tenant:[}/ping", true},
		{"/join/acme/ping", "/join/{tenant}", "/join/{tenant}/ping", true},
		{"/api/", "/api/{tenant}", "", false},
		{"/api/acme", "/api/{tenant}", "/api/{tenant}", true},
		{"/api/acme/", "/api/{tenant}", "/api/{tenant}/", true},
		{"/ok/acme/", "/ok/{tenant}/", "/ok/{tenant}/", true},
	}
	for _, tc := range cases {
		got, ok := gorillaPrefixMatch(tc.public, tc.tmpl)
		require.Equal(t, tc.ok, ok, "%s vs %s", tc.public, tc.tmpl)
		if tc.ok {
			require.Equal(t, tc.want, got, "%s vs %s", tc.public, tc.tmpl)
		}
	}
}

func TestConvertGinWildcards(t *testing.T) {
	t.Parallel()
	cases := []struct {
		in, path string
		names    []string
	}{
		{"/users/:id", "/users/{id}", []string{"id"}},
		{"/files/*filepath", "/files/{filepath}", []string{"filepath"}},
		{"/users/:id/files/*path", "/users/{id}/files/{path}", []string{"id", "path"}},
		{"/:id", "/{id}", []string{"id"}},
		{"/api/v1", "/api/v1", nil},
		{"/users/:id/", "/users/{id}/", []string{"id"}},
		{"/download/*filepath", "/download/{filepath}", []string{"filepath"}},
		{"/a/:b/c/:d", "/a/{b}/c/{d}", []string{"b", "d"}},
		{"/v:version/users", "/v{version}/users", []string{"version"}},
		{"/users/:user-id", "/users/{user-id}", []string{"user-id"}},
		{"", "", nil},
	}
	for _, tc := range cases {
		got := convertGinWildcards(tc.in)
		require.Equal(t, tc.path, got, tc.in)
		path, params := ginOpenAPIPath(tc.in)
		if tc.path == "" {
			require.Equal(t, "/", path)
			continue
		}
		require.Equal(t, tc.path, path, tc.in)
		require.Len(t, params, len(tc.names), tc.in)
		for i, name := range tc.names {
			require.Equal(t, name, params[i].Name, tc.in)
			require.Equal(t, InPath, params[i].In)
			require.True(t, params[i].Required)
		}
	}
}

func TestFilterParamsToPathTemplate(t *testing.T) {
	t.Parallel()
	owner := Param{Name: "owner", In: InPath, Required: true, Schema: &Schema{Type: "string"}}
	repo := Param{Name: "repo_name", In: InPath, Required: true, Schema: &Schema{Type: "string"}}
	format := Param{Name: "format", In: InQuery, Schema: &Schema{Type: "string"}}
	hdr := Param{Name: "X-Request-Id", In: InHeader, Schema: &Schema{Type: "string"}}
	catchAll := Param{Name: "filepath", In: InPath, Required: true, Schema: &Schema{Type: "string"}}
	ellipsis := Param{Name: "id...", In: InPath, Required: true, Schema: &Schema{Type: "string"}}
	star := Param{Name: "*", In: InPath, Required: true, Schema: &Schema{Type: "string"}}
	hyphen := Param{Name: "user-id", In: InPath, Required: true, Schema: &Schema{Type: "string"}}

	got := filterParamsToPathTemplate([]Param{owner, repo, format, hdr}, "/badges/{owner}")
	require.Equal(t, []Param{owner, format, hdr}, got)

	got = filterParamsToPathTemplate([]Param{owner, repo, format, hdr}, "/badges/{owner}/{repo_name}")
	require.Equal(t, []Param{owner, repo, format, hdr}, got)

	got = filterParamsToPathTemplate([]Param{catchAll, repo}, "/files/{filepath}")
	require.Equal(t, []Param{catchAll}, got)

	got = filterParamsToPathTemplate([]Param{ellipsis, repo}, "/files/{id...}")
	require.Equal(t, []Param{ellipsis}, got)

	got = filterParamsToPathTemplate([]Param{star, repo}, "/files/{*}")
	require.Equal(t, []Param{star}, got)

	got = filterParamsToPathTemplate([]Param{hyphen, repo}, "/users/{user-id}")
	require.Equal(t, []Param{hyphen}, got)

	got = filterParamsToPathTemplate([]Param{owner, repo}, "/users/{id:[0-9]+}")
	require.Empty(t, got)

	idParam := Param{Name: "id", In: InPath, Required: true, Schema: &Schema{Type: "string"}}
	got = filterParamsToPathTemplate([]Param{idParam, repo}, "/users/{id:[0-9]+}")
	require.Equal(t, []Param{idParam}, got)

	space := Param{Name: " id", In: InPath, Required: true, Schema: &Schema{Type: "string"}}
	got = filterParamsToPathTemplate([]Param{space, repo}, "/users/{ id}")
	require.Equal(t, []Param{space}, got)

	unchanged := []Param{owner, format}
	got = filterParamsToPathTemplate(unchanged, "/badges/{owner}")
	require.Equal(t, unchanged, got)
}

func TestJoinPaths(t *testing.T) {
	t.Parallel()
	require.Equal(t, "/api/users", joinPaths("/api", "/users"))
	require.Equal(t, "/api/users", joinPaths("/api/", "users"))
	require.Equal(t, "/users", joinPaths("", "/users"))
	require.Equal(t, "/api", joinPaths("/api", ""))
	require.Equal(t, "/sub/resource", joinPaths("/sub", "/resource"))
	require.Equal(t, "/api/", joinPaths("/api", "/"))
	require.Equal(t, "/api/v1/items", joinPaths("/api", "/v1/items"))
}

func TestJoinGinPaths(t *testing.T) {
	t.Parallel()
	require.Equal(t, "/api/", joinGinPaths("/api/", ""))
	require.Equal(t, "/api", joinGinPaths("/api", ""))
	require.Equal(t, "/api/", joinGinPaths("/api", "/"))
	require.Equal(t, "/users", joinGinPaths("/api", "../users"))
	require.Equal(t, "/gone/x", joinGinPaths(joinGinPaths("/api", "../gone"), "/x"))
	require.Equal(t, "/api/users", joinGinPaths("/api", "/users"))
	require.Equal(t, "/api/users", joinGinPaths("", "/api/users"))
}

func TestStdlibMountPrefix(t *testing.T) {
	t.Parallel()
	require.Equal(t, "/api", stdlibMountPrefix("/api/", "/api"))
	require.Equal(t, "/api", stdlibMountPrefix("/api/", "/api/"))
	require.Equal(t, "/api", stdlibMountPrefix("/api/", ""))
	require.Equal(t, "/api", stdlibMountPrefix("/api/{path...}", ""))
	require.Equal(t, "/admin", stdlibMountPrefix("/admin/", "/admin"))
	require.Equal(t, "/internal", stdlibMountPrefix("/internal/", ""))
	require.Equal(t, "", stdlibMountPrefix("/", ""))
}

func TestPinGoCommandUsesCompiledToolchain(t *testing.T) {
	goBin := compiledGoBinary()
	if goBin == "" {
		t.Skip("compiled GOROOT has no go binary")
	}

	unsetGoToolchain(t)

	oldPath := os.Getenv("PATH")
	_, hadRoot := os.LookupEnv("GOROOT")
	_, hadTC := os.LookupEnv("GOTOOLCHAIN")

	restore, userSet := pinGoCommand()
	require.False(t, userSet)
	require.Equal(t, "local", os.Getenv("GOTOOLCHAIN"))
	require.Equal(t, compiledGOROOT(), os.Getenv("GOROOT"))
	bin := filepath.Dir(goBin)
	require.True(t, strings.HasPrefix(os.Getenv("PATH"), bin+string(os.PathListSeparator)) || os.Getenv("PATH") == bin)
	found, err := exec.LookPath("go")
	require.NoError(t, err)
	require.Equal(t, goBin, found)
	restore()

	require.Equal(t, oldPath, os.Getenv("PATH"))
	_, stillRoot := os.LookupEnv("GOROOT")
	_, stillTC := os.LookupEnv("GOTOOLCHAIN")
	require.Equal(t, hadRoot, stillRoot)
	require.Equal(t, hadTC, stillTC)
}

func TestStatusCodeFromConst(t *testing.T) {
	t.Parallel()
	require.Equal(t, 200, httpStatusByName["StatusOK"])
	require.Equal(t, 204, httpStatusByName["StatusNoContent"])
	require.Equal(t, 307, httpStatusByName["StatusTemporaryRedirect"])
	require.Equal(t, 500, httpStatusByName["StatusInternalServerError"])
}
