package extract

import (
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gorilla/mux"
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

func TestTemplateOfState(t *testing.T) {
	t.Parallel()
	require.Equal(t, "", templateOfState(objectState{}))
	require.Equal(t, "/widgets/", templateOfState(objectState{path: "/widgets/"}))
	require.Equal(t, "/direct/", templateOfState(objectState{prefix: "/direct/"}))
	require.Equal(t, "/stack/leaf/", templateOfState(objectState{prefix: "/stack", path: "/leaf/"}))
	require.Equal(t, "/api/users", templateOfState(objectState{prefix: "/api/", path: "/users"}))
	require.Equal(t, "/chi/", templateOfState(objectState{kind: kindChi, prefix: "/chi/"}))
}

func TestGorillaPathAfterPrefix(t *testing.T) {
	t.Parallel()
	require.Equal(t, "/reassign", gorillaPathAfterPrefix("/api", "/api/reassign"))
	require.Equal(t, "/second/", gorillaPathAfterPrefix("/layers/", "/layers/second/"))
	require.Equal(t, "", gorillaPathAfterPrefix("/trim/", "/trim"))
	require.Equal(t, "", gorillaPathAfterPrefix("/api", "/api"))
	require.Equal(t, "/leaf/", gorillaPathAfterPrefix("", "/leaf/"))
}

func TestGorillaSlashOnlyDiff(t *testing.T) {
	t.Parallel()
	require.False(t, gorillaSlashOnlyDiff("/second/mid", "/second/mid"))
	require.True(t, gorillaSlashOnlyDiff("/second/mid/", "/second/mid"))
	require.True(t, gorillaSlashOnlyDiff("/third/mid", "/third/mid/"))
	require.False(t, gorillaSlashOnlyDiff("/second/mid", "/second/mid/mid"))
	require.False(t, gorillaSlashOnlyDiff("/plain", "/api"))
}

func TestGorillaPreservesRoute(t *testing.T) {
	t.Parallel()
	require.True(t, gorillaPreservesRoute("Path"))
	require.True(t, gorillaPreservesRoute("PathPrefix"))
	require.True(t, gorillaPreservesRoute("Methods"))
	require.True(t, gorillaPreservesRoute("HandlerFunc"))
	require.False(t, gorillaPreservesRoute("Subrouter"))
	require.False(t, gorillaPreservesRoute("NewRoute"))
}

func TestApplyGorillaJoinedPath(t *testing.T) {
	t.Parallel()
	cur := objectState{path: "/trim/"}
	require.True(t, applyGorillaJoinedPath(&cur, joinGorillaPaths("/trim/", "")))
	require.Equal(t, "/trim", cur.path)

	cur = objectState{path: "/layers/"}
	require.True(t, applyGorillaJoinedPath(&cur, joinGorillaPaths("/layers/", "/leaf/")))
	require.Equal(t, "/layers/leaf/", cur.path)

	cur = objectState{prefix: "/grp", path: ""}
	require.True(t, applyGorillaJoinedPath(&cur, joinGorillaPaths("/grp", "/item/")))
	require.Equal(t, "/grp", cur.prefix)
	require.Equal(t, "/item/", cur.path)
	require.Equal(t, "/grp/item/", templateOfState(cur))

	cur = objectState{kind: kindRoute, prefix: "/grp/", path: ""}
	require.True(t, applyGorillaJoinedPath(&cur, joinGorillaPaths("/grp/", "")))
	require.Equal(t, "/grp", cur.prefix)
	require.Equal(t, "", cur.path)
	require.Equal(t, "/grp", templateOfState(cur))
	require.True(t, cur.hasPath)
	require.True(t, gorillaRouteHasOwnPath(cur))

	cur = objectState{kind: kindRoute, prefix: "/api"}
	require.True(t, applyGorillaJoinedPath(&cur, joinGorillaPaths("/api", "/")))
	require.True(t, applyGorillaJoinedPath(&cur, joinGorillaPaths(templateOfState(cur), "")))
	require.Equal(t, "/api", templateOfState(cur))
	require.Equal(t, "", cur.path)
	require.True(t, cur.hasPath)
	require.True(t, gorillaRouteHasOwnPath(cur))
}

func TestSameRouterStateHasPath(t *testing.T) {
	t.Parallel()
	base := objectState{kind: kindRoute, prefix: "/api", routerID: "r"}
	withPath := base
	withPath.hasPath = true
	require.False(t, sameRouterState(base, withPath))
	require.True(t, sameRouterState(withPath, withPath))
	require.True(t, sameRouterState(base, base))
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

func TestJoinGorillaPaths(t *testing.T) {
	t.Parallel()
	cases := []struct {
		prefix, path, want string
	}{
		{"/catalog/items", "", "/catalog/items"},
		{"/catalog/items", "/", "/catalog/items/"},
		{"/catalog/items/", "", "/catalog/items"},
		{"/catalog/items/", "/", "/catalog/items/"},
		{"/api/", "/users", "/api/users"},
		{"/api", "/users", "/api/users"},
		{"", "/users", "/users"},
		{"", "", ""},
		{"/v1", "/admin", "/v1/admin"},
		{"/catalog", "/widgets/", "/catalog/widgets/"},
		{"/files/", "/meta", "/files/meta"},
		{"/api", "users", "/api/users"},
		{"/hooks", "", "/hooks"},
		{"/hooks", "/ping", "/hooks/ping"},
	}
	for _, tc := range cases {
		got := joinGorillaPaths(tc.prefix, tc.path)
		require.Equal(t, tc.want, got, "joinGorillaPaths(%q, %q)", tc.prefix, tc.path)
	}
}

func TestJoinGorillaPathsMatchesMux(t *testing.T) {
	t.Parallel()
	nop := func(http.ResponseWriter, *http.Request) {}
	cases := []struct {
		name  string
		setup func(*mux.Router)
		want  string
	}{
		{
			name: "PathPrefix plus empty Handle",
			setup: func(r *mux.Router) {
				r.PathPrefix("/catalog/items").Subrouter().HandleFunc("", nop).Methods("GET")
			},
			want: "/catalog/items",
		},
		{
			name: "PathPrefix plus slash Handle",
			setup: func(r *mux.Router) {
				r.PathPrefix("/catalog/tags").Subrouter().HandleFunc("/", nop).Methods("GET")
			},
			want: "/catalog/tags/",
		},
		{
			name: "nested prefixes",
			setup: func(r *mux.Router) {
				v1 := r.PathPrefix("/v1").Subrouter()
				v1.PathPrefix("/admin").Subrouter().HandleFunc("/stats", nop).Methods("GET")
			},
			want: "/v1/admin/stats",
		},
		{
			name: "StrictSlash empty Handle",
			setup: func(r *mux.Router) {
				r.PathPrefix("/hooks").Subrouter().StrictSlash(true).HandleFunc("", nop).Methods("PUT")
			},
			want: "/hooks",
		},
		{
			name: "trailing-slash prefixes",
			setup: func(r *mux.Router) {
				r.PathPrefix("/a/").Subrouter().PathPrefix("/b/").Subrouter().HandleFunc("/c", nop).Methods("GET")
			},
			want: "/a/b/c",
		},
		{
			name: "split Path then HandlerFunc keeps slash",
			setup: func(r *mux.Router) {
				rt := r.Path("/widgets/")
				rt.HandlerFunc(nop).Methods("GET")
			},
			want: "/widgets/",
		},
		{
			name: "helper Path then HandlerFunc keeps slash",
			setup: func(r *mux.Router) {
				register := func(rt *mux.Route) { rt.HandlerFunc(nop).Methods("GET") }
				register(r.Path("/accounts/"))
			},
			want: "/accounts/",
		},
		{
			name: "chained PathPrefix then HandlerFunc keeps slash",
			setup: func(r *mux.Router) {
				q := r.PathPrefix("/stack").PathPrefix("/leaf/")
				q.HandlerFunc(nop).Methods("PUT")
			},
			want: "/stack/leaf/",
		},
		{
			name: "split Path then empty Path trims slash",
			setup: func(r *mux.Router) {
				rt := r.Path("/trim/")
				rt.Path("")
				rt.HandlerFunc(nop).Methods("GET")
			},
			want: "/trim",
		},
		{
			name: "split PathPrefix then Path joins slash",
			setup: func(r *mux.Router) {
				x := r.PathPrefix("/layers/")
				x.Path("/leaf/")
				x.HandlerFunc(nop).Methods("GET")
			},
			want: "/layers/leaf/",
		},
		{
			name: "Path mutation in handler chain does not double-join",
			setup: func(r *mux.Router) {
				x := r.PathPrefix("/combo/")
				x.Path("/tail/").HandlerFunc(nop).Methods("PATCH")
			},
			want: "/combo/tail/",
		},
		{
			name: "Path assigned to another variable mutates original",
			setup: func(r *mux.Router) {
				rt := r.NewRoute()
				alias := rt.Path("/alias")
				_ = alias
				rt.HandlerFunc(nop).Methods("POST")
			},
			want: "/alias",
		},
		{
			name: "PathPrefix then Path assigned to another variable mutates original",
			setup: func(r *mux.Router) {
				a := r.PathPrefix("/other")
				b := a.Path("/tail/")
				_ = b
				a.HandlerFunc(nop).Methods("GET")
			},
			want: "/other/tail/",
		},
		{
			name: "chained PathPrefix Path assigned to another variable mutates original",
			setup: func(r *mux.Router) {
				c := r.PathPrefix("/link")
				d := c.PathPrefix("/mid").Path("/end")
				_ = d
				c.HandlerFunc(nop).Methods("PUT")
			},
			want: "/link/mid/end",
		},
		{
			name: "var declaration Path mutates original",
			setup: func(r *mux.Router) {
				var rt = r.NewRoute()
				var alias = rt.Path("/decl/")
				_ = alias
				rt.HandlerFunc(nop).Methods("DELETE")
			},
			want: "/decl/",
		},
		{
			name: "Path passed to function mutates original",
			setup: func(r *mux.Router) {
				hold := func(rt *mux.Route) { _ = rt }
				rt := r.NewRoute()
				hold(rt.Path("/via-arg"))
				rt.HandlerFunc(nop).Methods("PATCH")
			},
			want: "/via-arg",
		},
		{
			name: "self-assigned Path is applied once",
			setup: func(r *mux.Router) {
				rt := r.PathPrefix("/base")
				rt = rt.Path("/tail")
				rt.HandlerFunc(nop).Methods("GET")
			},
			want: "/base/tail",
		},
		{
			name: "assigned Path then HandlerFunc keeps slash",
			setup: func(r *mux.Router) {
				rt := r.Path("/separate/")
				rt.HandlerFunc(nop).Methods("GET")
			},
			want: "/separate/",
		},
		{
			name: "helper Path keeps slash",
			setup: func(r *mux.Router) {
				register := func(rt *mux.Route) { rt.HandlerFunc(nop).Methods("GET") }
				register(r.Path("/helper/"))
			},
			want: "/helper/",
		},
		{
			name: "PathPrefix subrouter empty Path",
			setup: func(r *mux.Router) {
				s := r.PathPrefix("/prefix/").Subrouter()
				s.Path("").HandlerFunc(nop).Methods("GET")
			},
			want: "/prefix",
		},
		{
			name: "empty PathPrefix subrouter Handle child",
			setup: func(r *mux.Router) {
				z := r.PathPrefix("/zero/").Subrouter()
				z.PathPrefix("").Subrouter().HandleFunc("/child", nop).Methods("GET")
			},
			want: "/zero/child",
		},
		{
			name: "root PathPrefix child Handle",
			setup: func(r *mux.Router) {
				root := r.PathPrefix("/").Subrouter()
				root.HandleFunc("/rootchild/", nop).Methods("GET")
			},
			want: "/rootchild/",
		},
		{
			name: "Subrouter Path does not mutate parent route",
			setup: func(r *mux.Router) {
				rt := r.PathPrefix("/base")
				rt.Subrouter().Path("/child").HandlerFunc(nop).Methods("GET")
			},
			want: "/base/child",
		},
		{
			name: "PathPrefix then empty Path trims slash once",
			setup: func(r *mux.Router) {
				rt := r.PathPrefix("/second")
				rt.PathPrefix("/mid/").Path("").HandlerFunc(nop).Methods("GET")
			},
			want: "/second/mid",
		},
		{
			name: "PathPrefix then Path slash keeps one slash",
			setup: func(r *mux.Router) {
				rt := r.PathPrefix("/third")
				rt.PathPrefix("/mid").Path("/").HandlerFunc(nop).Methods("PUT")
			},
			want: "/third/mid/",
		},
		{
			name: "NewRoute PathPrefix empty keeps inherited prefix",
			setup: func(r *mux.Router) {
				sub := r.PathPrefix("/plain").Subrouter()
				rt := sub.NewRoute()
				rt.PathPrefix("")
				rt.HandlerFunc(nop).Methods("GET")
			},
			want: "/plain",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := mux.NewRouter()
			tc.setup(r)
			var got string
			err := r.Walk(func(route *mux.Route, _ *mux.Router, _ []*mux.Route) error {
				if route.GetHandler() == nil {
					return nil
				}
				tpl, err := route.GetPathTemplate()
				if err != nil {
					return err
				}
				got = tpl
				return nil
			})
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}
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
