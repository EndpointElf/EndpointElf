package extract_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/EndpointElf/EndpointElf/pkg/openapi"
	"github.com/getkin/kin-openapi/openapi3"
	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/require"

	_ "github.com/go-chi/chi/v5/middleware"
)

func TestExtract_ChiBasic(t *testing.T) {
	spec := mustExtract(t, "chi/basic", extract.Options{Engine: "chi"})
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /ping")
	require.Contains(t, got, "GET /users/{id}")
	require.Contains(t, got, "POST /users")
	require.Contains(t, got, "PUT /users/{id}")
	require.Contains(t, got, "PATCH /users/{id}")
	require.Contains(t, got, "DELETE /users/{id}")
	require.Contains(t, got, "HEAD /users/{id}")
	require.Contains(t, got, "OPTIONS /users")
	require.Contains(t, got, "CONNECT /tunnel")
	require.Contains(t, got, "TRACE /trace")
	require.Contains(t, got, "GET /handle")
	require.Contains(t, got, "PUT /method-func")
	require.Contains(t, got, "GET /all")
	require.Contains(t, got, "POST /all")
	require.Contains(t, got, "PUT /all")
	require.Contains(t, got, "PATCH /all")
	require.Contains(t, got, "HEAD /all")
	require.Contains(t, got, "OPTIONS /all")
	require.Contains(t, got, "DELETE /all")
	require.Contains(t, got, "CONNECT /all")
	require.Contains(t, got, "TRACE /all")
	require.Contains(t, got, "GET /branched")
	require.Contains(t, got, "POST /branched")
	require.NotContains(t, got, "PUT /branched")
	require.Contains(t, got, "POST /pattern-method")
	require.Contains(t, got, "GET /new")

	user := got["GET /users/{id}"]
	require.Equal(t, extract.FrameworkChi, user.Framework)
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

	require.True(t, hasStatus(got["GET /branched"], http.StatusOK))
	require.True(t, hasStatus(got["POST /branched"], http.StatusCreated))
	require.True(t, hasStatus(got["POST /pattern-method"], http.StatusAccepted))
	assertRouteOrder(t, spec)
}

func TestExtract_ChiNested(t *testing.T) {
	for _, engine := range []string{"auto", "chi"} {
		t.Run(engine, func(t *testing.T) {
			spec := mustExtract(t, "chi/nested", extract.Options{Engine: engine})
			got := indexRoutes(spec)

			require.Contains(t, got, "GET /api/users")
			require.Contains(t, got, "GET /api/users/{id}")
			require.Contains(t, got, "GET /api/v2/items")
			require.Contains(t, got, "GET /grouped")
			require.Contains(t, got, "GET /admin/stats")
			require.Contains(t, got, "GET /svc/ready")
			require.Contains(t, got, "GET /registered")
			require.Contains(t, got, "GET /muxed")
			require.Contains(t, got, "GET /v1/users")
			require.Contains(t, got, "GET /v1/users/{id}")
			require.Contains(t, got, "GET /legacy/users")
			require.Contains(t, got, "GET /legacy/users/{id}")
			require.Contains(t, got, "GET /svcwrap/status")
			require.Contains(t, got, "GET /hv1/users")

			require.NotContains(t, got, "GET /users")
			require.NotContains(t, got, "GET /stats")
			require.NotContains(t, got, "GET /ready")
			require.NotContains(t, got, "GET /status")
			require.NotContains(t, got, "GET /items")
			require.NotContains(t, got, "GET /svc/status")

			require.True(t, hasParam(got["GET /api/users/{id}"], extract.InPath, "id"))
			require.True(t, hasStatus(got["GET /admin/stats"], http.StatusOK))
			require.True(t, hasStatus(got["GET /svc/ready"], http.StatusNoContent))
			assertRouteOrder(t, spec)
		})
	}
}

func TestExtract_ChiMiddleware(t *testing.T) {
	spec := mustExtract(t, "chi/middleware", extract.Options{Engine: "chi"})
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /secret")
	require.Contains(t, got, "GET /open")
	require.Contains(t, got, "GET /inline")
	require.Contains(t, got, "GET /admin/users")
	require.Contains(t, got, "GET /dup/again")
	require.Contains(t, got, "GET /gate/ping")

	secret := got["GET /secret"]
	require.True(t, hasParam(secret, extract.InHeader, "Authorization"))
	require.True(t, hasStatus(secret, http.StatusUnauthorized))
	require.True(t, hasStatus(secret, http.StatusOK))
	ok := responseByStatus(secret, http.StatusOK)
	require.NotNil(t, ok.Body)
	require.Equal(t, "application/json", ok.Body.ContentType)
	require.Equal(t, "Secret", ok.Body.Schema.Ref)

	open := got["GET /open"]
	require.True(t, hasParam(open, extract.InHeader, "Authorization"))
	require.True(t, hasStatus(open, http.StatusUnauthorized))
	require.True(t, hasStatus(open, http.StatusNoContent))

	inline := got["GET /inline"]
	require.True(t, hasParam(inline, extract.InHeader, "Authorization"))
	require.True(t, hasStatus(inline, http.StatusUnauthorized))
	require.True(t, hasStatus(inline, http.StatusOK))

	admin := got["GET /admin/users"]
	require.True(t, hasParam(admin, extract.InHeader, "Authorization"))
	require.True(t, hasParam(admin, extract.InHeader, "X-Admin"))
	require.True(t, hasStatus(admin, http.StatusUnauthorized))
	require.True(t, hasStatus(admin, http.StatusForbidden))
	require.True(t, hasStatus(admin, http.StatusOK))

	dup := got["GET /dup/again"]
	require.True(t, hasParam(dup, extract.InHeader, "Authorization"))
	require.True(t, hasStatus(dup, http.StatusUnauthorized))
	require.True(t, hasStatus(dup, http.StatusOK))

	gate := got["GET /gate/ping"]
	require.True(t, hasParam(gate, extract.InHeader, "Authorization"))
	require.True(t, hasStatus(gate, http.StatusUnauthorized))
	require.True(t, hasStatus(gate, http.StatusNoContent))
	assertRouteOrder(t, spec)
}

func TestExtract_ChiRegex(t *testing.T) {
	for _, engine := range []string{"auto", "chi"} {
		t.Run(engine, func(t *testing.T) {
			spec := mustExtract(t, "chi/regex", extract.Options{Engine: engine})
			got := indexRoutes(spec)

			require.Contains(t, got, "GET /users/{id}")
			require.Contains(t, got, "GET /codes/{id}")
			require.Contains(t, got, "GET /posts/{slug}")
			require.Contains(t, got, "GET /files/{*}")
			require.Contains(t, got, "GET /fromctx/{name}")
			require.NotContains(t, got, "GET /users/{id:[0-9]+}")
			require.NotContains(t, got, "GET /users/{id}}")
			require.NotContains(t, got, "GET /codes/{id}}")
			require.NotContains(t, got, "GET /codes/{id:[0-9]{2}}")
			require.NotContains(t, got, "GET /files/*")

			user := got["GET /users/{id}"]
			require.True(t, hasParam(user, extract.InPath, "id"))
			require.Equal(t, "[0-9]+", paramPattern(user, extract.InPath, "id"))
			require.True(t, hasStatus(user, http.StatusOK))

			code := got["GET /codes/{id}"]
			require.True(t, hasParam(code, extract.InPath, "id"))
			require.Equal(t, "[0-9]{2}", paramPattern(code, extract.InPath, "id"))

			post := got["GET /posts/{slug}"]
			require.Equal(t, "[a-z0-9-]+", paramPattern(post, extract.InPath, "slug"))

			file := got["GET /files/{*}"]
			require.True(t, hasParam(file, extract.InPath, "*"))

			from := got["GET /fromctx/{name}"]
			require.True(t, hasParam(from, extract.InPath, "name"))
			assertRouteOrder(t, spec)
		})
	}
}

func TestExtract_ChiComputed(t *testing.T) {
	spec := mustExtract(t, "chi/computed", extract.Options{Engine: "chi"})
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /api/users")
	require.Contains(t, got, "GET /api/health")
	require.Contains(t, got, "GET /api/v1/items")
	require.NotContains(t, got, "GET /users")
	require.NotContains(t, got, "GET /items")
	assertRouteOrder(t, spec)
}

func TestExtract_ChiAutoEngine(t *testing.T) {
	spec := mustExtract(t, "chi/basic", extract.Options{})
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /ping")
	require.Equal(t, extract.FrameworkChi, got["GET /ping"].Framework)
	for _, r := range spec.Routes {
		require.Equal(t, extract.FrameworkChi, r.Framework, "%s %s", r.Method, r.Path)
	}
}

func TestExtract_ChiEngineExplicit(t *testing.T) {
	spec := mustExtract(t, "chi/basic", extract.Options{Engine: "chi"})
	require.NotEmpty(t, spec.Routes)
	require.Equal(t, extract.FrameworkChi, spec.Routes[0].Framework)
}

func TestExtract_ChiNestedDeterministic(t *testing.T) {
	a := mustExtract(t, "chi/nested", extract.Options{Engine: "chi"})
	b := mustExtract(t, "chi/nested", extract.Options{Engine: "chi"})
	require.Equal(t, routeKeys(a), routeKeys(b))
	require.Equal(t, paramNames(a), paramNames(b))
}

func TestExtract_ChiReviewFixes(t *testing.T) {
	spec := mustExtract(t, "chi/reviewfixes", extract.Options{Engine: "chi"})
	got := indexRoutes(spec)
	testExtractChiReviewFixes(t, spec, got)
	specAuto := mustExtract(t, "chi/reviewfixes", extract.Options{})
	testExtractChiReviewFixes(t, specAuto, indexRoutes(specAuto))
}

func testExtractChiReviewFixes(t *testing.T, spec *extract.Spec, got map[string]extract.Route) {
	t.Helper()

	require.Contains(t, got, "GET /early")
	require.Contains(t, got, "GET /admin/stats")
	require.Contains(t, got, "GET /svc/ready")
	require.Contains(t, got, "GET /fromrouter/stats")
	require.Contains(t, got, "GET /ident/ready")
	require.Contains(t, got, "GET /a/ping")
	require.Contains(t, got, "GET /b/ping")
	require.Contains(t, got, "GET /c/ping")
	require.Contains(t, got, "GET /rt/in")
	require.NotContains(t, got, "GET /stats")
	require.NotContains(t, got, "GET /ready")
	require.NotContains(t, got, "GET /ping")
	require.NotContains(t, got, "GET /in")

	early := got["GET /early"]
	require.True(t, hasParam(early, extract.InHeader, "Authorization"))
	require.True(t, hasParam(early, extract.InHeader, "X-Late"))
	require.True(t, hasStatus(early, http.StatusUnauthorized))
	require.True(t, hasStatus(early, http.StatusTeapot))
	require.True(t, hasStatus(early, http.StatusOK))

	for _, key := range []string{
		"GET /admin/stats",
		"GET /svc/ready",
		"GET /fromrouter/stats",
		"GET /ident/ready",
		"GET /a/ping",
		"GET /b/ping",
		"GET /rt/in",
	} {
		rt := got[key]
		require.True(t, hasParam(rt, extract.InHeader, "Authorization"), "%s missing Authorization", key)
		require.True(t, hasParam(rt, extract.InHeader, "X-Late"), "%s missing X-Late", key)
		require.True(t, hasStatus(rt, http.StatusUnauthorized), "%s missing 401", key)
		require.True(t, hasStatus(rt, http.StatusTeapot), "%s missing 418", key)
		require.False(t, hasParam(rt, extract.InHeader, "X-Other"), "%s leaked X-Other", key)
	}

	c := got["GET /c/ping"]
	require.True(t, hasParam(c, extract.InHeader, "X-Other"))
	require.True(t, hasStatus(c, http.StatusForbidden))
	require.False(t, hasParam(c, extract.InHeader, "Authorization"))
	require.False(t, hasParam(c, extract.InHeader, "X-Late"))
	assertRouteOrder(t, spec)
}

func TestExtract_ChiMiddlewareOnlyImport(t *testing.T) {
	spec := mustExtract(t, "chi/mwimport", extract.Options{})
	for _, r := range spec.Routes {
		require.NotEqual(t, extract.FrameworkChi, r.Framework, "%s %s", r.Method, r.Path)
	}
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /ping")
}

func TestExtract_ChiCatchAllOpenAPIValid(t *testing.T) {
	spec := mustExtract(t, "chi/regex", extract.Options{Engine: "chi"})
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /files/{*}")
	require.True(t, hasParam(got["GET /files/{*}"], extract.InPath, "*"))

	doc := openapi.FromSpec(spec)
	require.NotNil(t, doc)
	raw, err := openapi.MarshalYAML(doc)
	require.NoError(t, err)
	loaded, err := openapi3.NewLoader().LoadFromData(raw)
	require.NoError(t, err)
	require.NoError(t, loaded.Validate(context.Background()))
}

func TestExtract_ChiLegacyV1(t *testing.T) {
	spec := mustExtract(t, "chi/legacy", extract.Options{Engine: "chi"})
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /users/{id}")
	require.Contains(t, got, "GET /api/items")
	require.NotContains(t, got, "GET /users/{id:[0-9]+}")
	require.True(t, hasParam(got["GET /users/{id}"], extract.InPath, "id"))
	require.Equal(t, "[0-9]+", paramPattern(got["GET /users/{id}"], extract.InPath, "id"))
	require.Equal(t, extract.FrameworkChi, got["GET /users/{id}"].Framework)
	require.Equal(t, extract.FrameworkChi, got["GET /api/items"].Framework)
}

func TestExtract_ChiStdlibMount(t *testing.T) {
	for _, engine := range []string{"auto", "chi"} {
		t.Run(engine, func(t *testing.T) {
			spec := mustExtract(t, "chi/stdmount", extract.Options{Engine: engine})
			got := indexRoutes(spec)

			require.Contains(t, got, "GET /stdmount/std")
			require.Contains(t, got, "GET /api/std/inner")
			require.Contains(t, got, "GET /strip/ok")
			require.Contains(t, got, "GET /helper/ready")
			require.Contains(t, got, "GET /ident/ready")
			require.NotContains(t, got, "GET /std")
			require.NotContains(t, got, "GET /inner")
			require.NotContains(t, got, "GET /ready")
			require.NotContains(t, got, "GET /ok")
			require.NotContains(t, got, "GET /stdmount/stdmount/std")
			require.NotContains(t, got, "GET /strip/strip/ok")

			for _, key := range []string{
				"GET /stdmount/std",
				"GET /api/std/inner",
				"GET /strip/ok",
				"GET /helper/ready",
				"GET /ident/ready",
			} {
				rt := got[key]
				require.Equal(t, extract.FrameworkStdlib, rt.Framework, "%s", key)
				require.True(t, hasParam(rt, extract.InHeader, "Authorization"), "%s missing Authorization", key)
				require.True(t, hasStatus(rt, http.StatusUnauthorized), "%s missing 401", key)
				require.True(t, hasStatus(rt, http.StatusOK), "%s missing 200", key)
			}
			assertRouteOrder(t, spec)
		})
	}
}

func TestExtract_ChiRouterUsesClearedBetweenCalls(t *testing.T) {
	dir := testdata(t, "chi/mwleak")
	prog, err := extract.LoadWithOptions([]string{dir}, extract.Options{})
	require.NoError(t, err)

	first, err := prog.Extract(extract.Options{Engine: "chi"})
	require.NoError(t, err)
	firstGot := indexRoutes(first)
	require.Contains(t, firstGot, "GET /ok")
	require.True(t, hasParam(firstGot["GET /ok"], extract.InHeader, "Authorization"))

	second, err := prog.Extract(extract.Options{Engine: "chi", ExcludePaths: []string{"mw"}})
	require.NoError(t, err)
	secondGot := indexRoutes(second)
	require.Contains(t, secondGot, "GET /ok")
	require.False(t, hasParam(secondGot["GET /ok"], extract.InHeader, "Authorization"))
}

func TestExtract_ChiStdlibNestedMount(t *testing.T) {
	for _, engine := range []string{"auto", "chi", "stdlib"} {
		t.Run(engine, func(t *testing.T) {
			spec := mustExtract(t, "chi/stdnest", extract.Options{Engine: engine})
			got := indexRoutes(spec)

			require.Contains(t, got, "GET /api/sub/ok")
			require.Contains(t, got, "GET /deep/sub/inner/ok")
			require.Contains(t, got, "GET /rawapi/sub/raw")
			require.NotContains(t, got, "GET /ok")
			require.NotContains(t, got, "GET /api/sub/api/sub/raw")
			require.NotContains(t, got, "GET /rawapi/sub/api/sub/raw")
			require.NotContains(t, got, "GET /rawapi/sub/rawapi/sub/raw")
			require.NotContains(t, got, "GET /api/sub/api/sub/ok")
			require.NotContains(t, got, "GET /deep/sub/deep/sub/inner/ok")
			require.NotContains(t, got, "GET /deep/sub/inner/deep/sub/inner/ok")

			for _, key := range []string{
				"GET /api/sub/ok",
				"GET /deep/sub/inner/ok",
				"GET /rawapi/sub/raw",
			} {
				rt := got[key]
				require.Equal(t, extract.FrameworkStdlib, rt.Framework, "%s", key)
				require.True(t, hasParam(rt, extract.InHeader, "Authorization"), "%s missing Authorization", key)
				require.True(t, hasStatus(rt, http.StatusUnauthorized), "%s missing 401", key)
				require.True(t, hasStatus(rt, http.StatusOK), "%s missing 200", key)
			}
			assertNoDoubledStdlibPaths(t, got)
			assertRouteOrder(t, spec)
		})
	}
}

func TestExtract_ChiFixturesNoUnreachable(t *testing.T) {
	entries, err := os.ReadDir("testdata/chi")
	require.NoError(t, err)
	unreachable := []string{
		"GET /rawapi/sub/rawapi/sub/raw",
		"GET /stdmount/stdmount/std",
		"GET /strip/strip/ok",
		"GET /api/sub/api/sub/ok",
		"GET /api/sub/api/sub/raw",
		"GET /rawapi/sub/api/sub/raw",
		"GET /deep/sub/deep/sub/inner/ok",
		"GET /deep/sub/inner/deep/sub/inner/ok",
		"GET /v2/v1/x",
	}
	for _, ent := range entries {
		if !ent.IsDir() {
			continue
		}
		name := "chi/" + ent.Name()
		if _, err := os.Stat("testdata/" + name + "/main.go"); err != nil {
			continue
		}
		for _, engine := range []string{"auto", "chi", "stdlib"} {
			t.Run(name+"/"+engine, func(t *testing.T) {
				spec := mustExtract(t, name, extract.Options{Engine: engine})
				got := indexRoutes(spec)
				for _, key := range unreachable {
					require.NotContains(t, got, key)
				}
				assertNoDoubledStdlibPaths(t, got)
			})
		}
	}
}

func assertNoDoubledStdlibPaths(t *testing.T, got map[string]extract.Route) {
	t.Helper()
	var paths []string
	for key := range got {
		_, path, ok := strings.Cut(key, " ")
		if ok {
			paths = append(paths, path)
		}
	}
	for _, p := range paths {
		for _, q := range paths {
			if p == q || q == "/" || !strings.HasSuffix(p, q) {
				continue
			}
			prefix := strings.TrimSuffix(p, q)
			if prefix == "" || prefix == "/" {
				continue
			}
			trimmed := strings.TrimSuffix(prefix, "/")
			if strings.HasPrefix(q, prefix) || strings.HasPrefix(q, trimmed) {
				t.Errorf("unreachable doubled path %s (suffix %s)", p, q)
			}
		}
	}
}

func TestExtract_ChiTabHandle(t *testing.T) {
	for _, engine := range []string{"auto", "chi"} {
		t.Run(engine, func(t *testing.T) {
			spec := mustExtract(t, "chi/tabmethod", extract.Options{Engine: engine})
			got := indexRoutes(spec)
			require.Contains(t, got, "POST /items")
			require.Contains(t, got, "GET /tabbed")
			require.NotContains(t, got, "GET /items")
			require.Equal(t, extract.FrameworkChi, got["POST /items"].Framework)
			require.Equal(t, extract.FrameworkChi, got["GET /tabbed"].Framework)
			assertRouteOrder(t, spec)
		})
	}
}

func TestExtract_ChiPkgHandler(t *testing.T) {
	for _, engine := range []string{"auto", "chi"} {
		t.Run(engine, func(t *testing.T) {
			spec := mustExtract(t, "chi/pkghandler", extract.Options{Engine: engine})
			got := indexRoutes(spec)
			require.Contains(t, got, "GET /svc/ok")
			require.Contains(t, got, "GET /mux/ready")
			require.NotContains(t, got, "GET /ok")
			require.NotContains(t, got, "GET /ready")
			require.Equal(t, extract.FrameworkChi, got["GET /svc/ok"].Framework)
			require.Equal(t, extract.FrameworkStdlib, got["GET /mux/ready"].Framework)
			assertRouteOrder(t, spec)
		})
	}
}

func TestExtract_ChiWithCopy(t *testing.T) {
	for _, engine := range []string{"auto", "chi"} {
		t.Run(engine, func(t *testing.T) {
			spec := mustExtract(t, "chi/withcopy", extract.Options{Engine: engine})
			got := indexRoutes(spec)

			require.Contains(t, got, "GET /x")
			require.Contains(t, got, "GET /g")
			require.Contains(t, got, "GET /inline")
			require.Contains(t, got, "GET /ab")
			require.Contains(t, got, "GET /gg")
			require.Contains(t, got, "GET /g2")
			require.Contains(t, got, "GET /gc")

			x := got["GET /x"]
			require.False(t, hasParam(x, extract.InHeader, "Authorization"), "/x must not inherit later Use on inline parent")
			require.False(t, hasStatus(x, http.StatusUnauthorized))
			require.True(t, hasStatus(x, http.StatusOK))

			g := got["GET /g"]
			require.True(t, hasParam(g, extract.InHeader, "Authorization"))
			require.True(t, hasStatus(g, http.StatusUnauthorized))

			inline := got["GET /inline"]
			require.True(t, hasParam(inline, extract.InHeader, "Authorization"))
			require.True(t, hasStatus(inline, http.StatusUnauthorized))

			ab := got["GET /ab"]
			require.True(t, hasParam(ab, extract.InHeader, "Authorization"))
			require.True(t, hasParam(ab, extract.InHeader, "X-Late"))
			require.True(t, hasStatus(ab, http.StatusUnauthorized))
			require.True(t, hasStatus(ab, http.StatusTeapot))

			gg := got["GET /gg"]
			require.True(t, hasParam(gg, extract.InHeader, "Authorization"), "/gg copies With(auth) at Group time")
			require.False(t, hasParam(gg, extract.InHeader, "X-Late"), "/gg must not see later Use on inline parent")
			require.False(t, hasParam(gg, extract.InHeader, "X-Extra"))
			require.True(t, hasStatus(gg, http.StatusUnauthorized))
			require.False(t, hasStatus(gg, http.StatusTeapot))
			require.False(t, hasStatus(gg, http.StatusForbidden))

			g2 := got["GET /g2"]
			require.True(t, hasParam(g2, extract.InHeader, "Authorization"))
			require.True(t, hasParam(g2, extract.InHeader, "X-Late"))
			require.False(t, hasParam(g2, extract.InHeader, "X-Extra"))
			require.True(t, hasStatus(g2, http.StatusUnauthorized))
			require.True(t, hasStatus(g2, http.StatusTeapot))

			gc := got["GET /gc"]
			require.True(t, hasParam(gc, extract.InHeader, "Authorization"))
			require.True(t, hasParam(gc, extract.InHeader, "X-Late"), "/gc With after Use sees late")
			require.True(t, hasParam(gc, extract.InHeader, "X-Extra"))
			require.True(t, hasStatus(gc, http.StatusUnauthorized))
			require.True(t, hasStatus(gc, http.StatusTeapot))
			require.True(t, hasStatus(gc, http.StatusForbidden))
			assertRouteOrder(t, spec)
		})
	}
}

func TestExtract_ChiRouteRemount(t *testing.T) {
	for _, engine := range []string{"auto", "chi"} {
		t.Run(engine, func(t *testing.T) {
			spec := mustExtract(t, "chi/routemount", extract.Options{Engine: engine})
			got := indexRoutes(spec)
			require.Contains(t, got, "GET /v1/x")
			require.Contains(t, got, "GET /v2/x")
			require.Contains(t, got, "GET /api/v2/items")
			require.Contains(t, got, "GET /grouped")
			require.NotContains(t, got, "GET /v2/v1/x")
			require.NotContains(t, got, "GET /x")
			require.NotContains(t, got, "GET /items")
			assertRouteOrder(t, spec)
		})
	}
}

func TestExtract_ChiFakeServeTLSDoesNotMarkIndependent(t *testing.T) {
	for _, engine := range []string{"auto", "chi", "stdlib"} {
		t.Run(engine, func(t *testing.T) {
			spec := mustExtract(t, "chi/fakeservetls", extract.Options{Engine: engine})
			got := indexRoutes(spec)

			require.Contains(t, got, "GET /api/ok")
			require.NotContains(t, got, "GET /ok")
			require.True(t, hasStatus(got["GET /api/ok"], http.StatusOK))
		})
	}
}

func TestExtract_ChiIndependentlyServedMux(t *testing.T) {
	for _, engine := range []string{"auto", "stdlib"} {
		t.Run(engine, func(t *testing.T) {
			spec := mustExtract(t, "chi/served", extract.Options{Engine: engine})
			got := indexRoutes(spec)

			require.Contains(t, got, "GET /ok")
			require.Contains(t, got, "GET /api/ok")
			require.Contains(t, got, "GET /lit")
			require.Contains(t, got, "GET /assign")

			direct := got["GET /ok"]
			require.Equal(t, extract.FrameworkStdlib, direct.Framework)
			require.False(t, hasParam(direct, extract.InHeader, "Authorization"))
			require.False(t, hasStatus(direct, http.StatusUnauthorized))
			require.True(t, hasStatus(direct, http.StatusOK))

			mounted := got["GET /api/ok"]
			require.Equal(t, extract.FrameworkStdlib, mounted.Framework)
			require.True(t, hasParam(mounted, extract.InHeader, "Authorization"))
			require.True(t, hasStatus(mounted, http.StatusUnauthorized))
			require.True(t, hasStatus(mounted, http.StatusOK))

			for _, key := range []string{"GET /lit", "GET /assign"} {
				rt := got[key]
				require.Equal(t, extract.FrameworkStdlib, rt.Framework, "%s", key)
				require.False(t, hasParam(rt, extract.InHeader, "Authorization"), "%s should not have chi mw", key)
				require.False(t, hasStatus(rt, http.StatusUnauthorized), "%s", key)
				require.True(t, hasStatus(rt, http.StatusOK), "%s", key)
			}
			assertRouteOrder(t, spec)
		})
	}
}

func TestExtract_ChiFactoryInstances(t *testing.T) {
	for _, engine := range []string{"auto", "chi"} {
		t.Run(engine, func(t *testing.T) {
			spec := mustExtract(t, "chi/factoryinst", extract.Options{Engine: engine})
			got := indexRoutes(spec)

			require.Contains(t, got, "GET /a/ping")
			require.Contains(t, got, "GET /a/one")
			require.Contains(t, got, "GET /b/ping")
			require.Contains(t, got, "GET /b/two")
			require.NotContains(t, got, "GET /a/two")
			require.NotContains(t, got, "GET /b/one")
			require.NotContains(t, got, "GET /ping")
			require.NotContains(t, got, "GET /one")
			require.NotContains(t, got, "GET /two")

			require.Contains(t, got, "GET /ha/ping")
			require.Contains(t, got, "GET /hb/ping")
			require.Contains(t, got, "GET /ra/ping")
			require.Contains(t, got, "GET /ra/one")
			require.Contains(t, got, "GET /rb/ping")
			require.Contains(t, got, "GET /rb/two")
			require.NotContains(t, got, "GET /ha/one")
			require.NotContains(t, got, "GET /hb/one")
			require.NotContains(t, got, "GET /ra/two")
			require.NotContains(t, got, "GET /rb/one")

			require.Contains(t, got, "GET /sa/ping")
			require.Contains(t, got, "GET /sa/one")
			require.Contains(t, got, "GET /sb/ping")
			require.Contains(t, got, "GET /sb/one")

			require.Contains(t, got, "GET /pa/ping")
			require.Contains(t, got, "GET /pa/one")
			require.Contains(t, got, "GET /pa/onlyp")
			require.Contains(t, got, "GET /pb/ping")
			require.Contains(t, got, "GET /pb/one")
			require.Contains(t, got, "GET /pb/onlyp")

			mwA := []string{"GET /a/ping", "GET /a/one", "GET /ha/ping", "GET /ra/ping", "GET /ra/one", "GET /sa/ping", "GET /sa/one", "GET /pa/ping", "GET /pa/one", "GET /pa/onlyp"}
			mwB := []string{"GET /b/ping", "GET /b/two", "GET /hb/ping", "GET /rb/ping", "GET /rb/two", "GET /sb/ping", "GET /sb/one", "GET /pb/ping", "GET /pb/one", "GET /pb/onlyp"}
			for _, key := range mwA {
				rt := got[key]
				require.True(t, hasParam(rt, extract.InHeader, "X-Factory"), "%s missing X-Factory", key)
				require.True(t, hasParam(rt, extract.InHeader, "X-One"), "%s missing X-One", key)
				require.False(t, hasParam(rt, extract.InHeader, "X-Two"), "%s leaked X-Two", key)
				require.True(t, hasStatus(rt, http.StatusForbidden), "%s missing 403", key)
				require.True(t, hasStatus(rt, http.StatusUnauthorized), "%s missing 401", key)
			}
			for _, key := range mwB {
				rt := got[key]
				require.True(t, hasParam(rt, extract.InHeader, "X-Factory"), "%s missing X-Factory", key)
				require.True(t, hasParam(rt, extract.InHeader, "X-Two"), "%s missing X-Two", key)
				require.False(t, hasParam(rt, extract.InHeader, "X-One"), "%s leaked X-One", key)
				require.True(t, hasStatus(rt, http.StatusForbidden), "%s missing 403", key)
				require.True(t, hasStatus(rt, http.StatusTeapot), "%s missing 418", key)
			}
			assertRouteOrder(t, spec)
		})
	}
}

func TestChiRuntime_StdlibMount(t *testing.T) {
	ok := func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) }
	auth := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") == "" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			next.ServeHTTP(w, r)
		})
	}

	r := chi.NewRouter()
	r.Use(auth)
	m := http.NewServeMux()
	m.HandleFunc("GET /stdmount/std", ok)
	m.HandleFunc("GET /std", ok)
	r.Mount("/stdmount", m)
	stripped := http.NewServeMux()
	stripped.HandleFunc("GET /ok", ok)
	r.Mount("/strip", http.StripPrefix("/strip", stripped))

	require.Equal(t, http.StatusUnauthorized, chiStatus(r, "GET", "/stdmount/std", nil))
	require.Equal(t, http.StatusOK, chiStatus(r, "GET", "/stdmount/std", map[string]string{"Authorization": "x"}))
	require.Equal(t, http.StatusNotFound, chiStatus(r, "GET", "/std", map[string]string{"Authorization": "x"}))
	require.Equal(t, http.StatusNotFound, chiStatus(r, "GET", "/stdmount/stdmount/std", map[string]string{"Authorization": "x"}))
	require.Equal(t, http.StatusOK, chiStatus(r, "GET", "/strip/ok", map[string]string{"Authorization": "x"}))
	require.Equal(t, http.StatusNotFound, chiStatus(r, "GET", "/ok", map[string]string{"Authorization": "x"}))
}

func TestChiRuntime_StdlibNested(t *testing.T) {
	ok := func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) }
	r := chi.NewRouter()
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			if req.Header.Get("Authorization") == "" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			next.ServeHTTP(w, req)
		})
	})
	leaf := http.NewServeMux()
	leaf.HandleFunc("GET /ok", ok)
	outer := http.NewServeMux()
	outer.Handle("/api/sub/", http.StripPrefix("/api/sub", leaf))
	r.Mount("/api", outer)

	require.Equal(t, http.StatusUnauthorized, chiStatus(r, "GET", "/api/sub/ok", nil))
	require.Equal(t, http.StatusOK, chiStatus(r, "GET", "/api/sub/ok", map[string]string{"Authorization": "x"}))

	rawLeaf := http.NewServeMux()
	rawLeaf.HandleFunc("GET /rawapi/sub/raw", ok)
	rawOuter := http.NewServeMux()
	rawOuter.Handle("/rawapi/sub/", rawLeaf)
	r.Mount("/rawapi", rawOuter)
	require.Equal(t, http.StatusOK, chiStatus(r, "GET", "/rawapi/sub/raw", map[string]string{"Authorization": "x"}))
	require.Equal(t, http.StatusNotFound, chiStatus(r, "GET", "/rawapi/sub/rawapi/sub/raw", map[string]string{"Authorization": "x"}))
}

func TestChiRuntime_WithCopy(t *testing.T) {
	ok := func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) }
	r := chi.NewRouter()
	g := r.With()
	child := g.With()
	g.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			w.Header().Set("X-Auth", "1")
			next.ServeHTTP(w, req)
		})
	})
	child.Get("/x", ok)
	g.Get("/g", ok)

	rr := httptest.NewRecorder()
	r.ServeHTTP(rr, httptest.NewRequest("GET", "/x", nil))
	require.Equal(t, http.StatusOK, rr.Code)
	require.Empty(t, rr.Header().Get("X-Auth"))

	rr = httptest.NewRecorder()
	r.ServeHTTP(rr, httptest.NewRequest("GET", "/g", nil))
	require.Equal(t, http.StatusOK, rr.Code)
	require.Equal(t, "1", rr.Header().Get("X-Auth"))

	mark := func(name string) func(http.Handler) http.Handler {
		return func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				w.Header().Add("X-MW", name)
				next.ServeHTTP(w, req)
			})
		}
	}
	g2 := r.With(mark("a"))
	g2.Group(func(s chi.Router) {
		s.Get("/gg", ok)
	})
	g2.Use(mark("late"))
	g2.Get("/g2", ok)
	g2.With(mark("c")).Get("/gc", ok)

	rr = httptest.NewRecorder()
	r.ServeHTTP(rr, httptest.NewRequest("GET", "/gg", nil))
	require.Equal(t, http.StatusOK, rr.Code)
	require.Equal(t, []string{"a"}, rr.Header().Values("X-MW"))

	rr = httptest.NewRecorder()
	r.ServeHTTP(rr, httptest.NewRequest("GET", "/g2", nil))
	require.Equal(t, http.StatusOK, rr.Code)
	require.Equal(t, []string{"a", "late"}, rr.Header().Values("X-MW"))

	rr = httptest.NewRecorder()
	r.ServeHTTP(rr, httptest.NewRequest("GET", "/gc", nil))
	require.Equal(t, http.StatusOK, rr.Code)
	require.Equal(t, []string{"a", "late", "c"}, rr.Header().Values("X-MW"))
}

func TestChiRuntime_RouteRemount(t *testing.T) {
	ok := func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) }
	r := chi.NewRouter()
	sub := r.Route("/v1", func(s chi.Router) {
		s.Get("/x", ok)
	})
	r.Mount("/v2", sub)
	require.Equal(t, http.StatusOK, chiStatus(r, "GET", "/v1/x", nil))
	require.Equal(t, http.StatusOK, chiStatus(r, "GET", "/v2/x", nil))
	require.Equal(t, http.StatusNotFound, chiStatus(r, "GET", "/v2/v1/x", nil))
}

func TestChiRuntime_FactoryInstances(t *testing.T) {
	ok := func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) }
	newAPI := func() chi.Router {
		r := chi.NewRouter()
		r.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				w.Header().Add("X-MW", "factory")
				next.ServeHTTP(w, req)
			})
		})
		r.Get("/ping", ok)
		return r
	}
	mw := func(name string) func(http.Handler) http.Handler {
		return func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				w.Header().Add("X-MW", name)
				next.ServeHTTP(w, req)
			})
		}
	}
	r1 := newAPI()
	r1.Get("/one", ok)
	r2 := newAPI()
	r2.Get("/two", ok)
	root := chi.NewRouter()
	root.With(mw("mw1")).Mount("/a", r1)
	root.With(mw("mw2")).Mount("/b", r2)

	rr := httptest.NewRecorder()
	root.ServeHTTP(rr, httptest.NewRequest("GET", "/a/ping", nil))
	require.Equal(t, http.StatusOK, rr.Code)
	require.Equal(t, []string{"mw1", "factory"}, rr.Header().Values("X-MW"))

	rr = httptest.NewRecorder()
	root.ServeHTTP(rr, httptest.NewRequest("GET", "/a/one", nil))
	require.Equal(t, http.StatusOK, rr.Code)
	require.Equal(t, []string{"mw1", "factory"}, rr.Header().Values("X-MW"))

	rr = httptest.NewRecorder()
	root.ServeHTTP(rr, httptest.NewRequest("GET", "/a/two", nil))
	require.Equal(t, http.StatusNotFound, rr.Code)

	rr = httptest.NewRecorder()
	root.ServeHTTP(rr, httptest.NewRequest("GET", "/b/two", nil))
	require.Equal(t, http.StatusOK, rr.Code)
	require.Equal(t, []string{"mw2", "factory"}, rr.Header().Values("X-MW"))

	newH := func() http.Handler {
		r := chi.NewRouter()
		r.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				w.Header().Add("X-MW", "factory")
				next.ServeHTTP(w, req)
			})
		})
		r.Get("/ping", ok)
		return r
	}
	root.With(mw("mw1")).Mount("/ha", newH())
	root.With(mw("mw2")).Mount("/hb", newH())

	rr = httptest.NewRecorder()
	root.ServeHTTP(rr, httptest.NewRequest("GET", "/ha/ping", nil))
	require.Equal(t, http.StatusOK, rr.Code)
	require.Equal(t, []string{"mw1", "factory"}, rr.Header().Values("X-MW"))

	rr = httptest.NewRecorder()
	root.ServeHTTP(rr, httptest.NewRequest("GET", "/hb/ping", nil))
	require.Equal(t, http.StatusOK, rr.Code)
	require.Equal(t, []string{"mw2", "factory"}, rr.Header().Values("X-MW"))
}

func TestChiRuntime_RegexBraces(t *testing.T) {
	ok := func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) }
	r := chi.NewRouter()
	r.Get("/users/{id:[0-9]{2}}", ok)
	require.Equal(t, http.StatusOK, chiStatus(r, "GET", "/users/12", nil))
	require.Equal(t, http.StatusNotFound, chiStatus(r, "GET", "/users/1", nil))
	require.Equal(t, http.StatusNotFound, chiStatus(r, "GET", "/users/123", nil))
}

func chiStatus(h http.Handler, method, path string, headers map[string]string) int {
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(method, path, nil)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	h.ServeHTTP(rr, req)
	return rr.Code
}
