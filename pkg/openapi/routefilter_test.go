package openapi

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/getkin/kin-openapi/openapi3"
	"github.com/stretchr/testify/require"
)

func TestParseRoutePattern(t *testing.T) {
	t.Parallel()
	cases := []struct {
		in         string
		wantMethod string
		wantOK     bool
		errSubstr  string
	}{
		{in: "/users/{id}", wantMethod: "", wantOK: true},
		{in: "GET /users/{id}", wantMethod: "GET", wantOK: true},
		{in: "  get   /users/{id}  ", wantMethod: "GET", wantOK: true},
		{in: "Patch /items", wantMethod: "PATCH", wantOK: true},
		{in: "/**", wantMethod: "", wantOK: true},
		{in: "", errSubstr: "pattern is empty"},
		{in: "   ", errSubstr: "pattern is empty"},
		{in: "users", errSubstr: "path must start with /"},
		{in: "GET", errSubstr: "path must start with /"},
		{in: "GET /users extra", errSubstr: "extra tokens"},
		{in: "GET /users/{id} trailing", errSubstr: "extra tokens"},
		{in: "GET/ /users", errSubstr: "invalid HTTP method"},
		{in: "/GET /users", errSubstr: "invalid HTTP method"},
		{in: "@ /users", errSubstr: "invalid HTTP method"},
		{in: "G ET /users", errSubstr: "extra tokens"},
	}
	for _, tc := range cases {
		t.Run(tc.in, func(t *testing.T) {
			t.Parallel()
			p, err := parseRoutePattern(tc.in)
			if tc.errSubstr != "" {
				require.Error(t, err)
				require.Contains(t, err.Error(), "invalid route pattern")
				require.Contains(t, err.Error(), tc.errSubstr)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.wantMethod, p.method)
			require.NotNil(t, p.path)
		})
	}
}

func TestRoutePatternMatch(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		pattern string
		method  string
		path    string
		want    bool
	}{
		{name: "exact path", pattern: "/guides", method: "GET", path: "/guides", want: true},
		{name: "exact path trailing slash is literal", pattern: "/guides", method: "GET", path: "/guides/", want: false},
		{name: "exact path does not prefix-match", pattern: "/guides", method: "GET", path: "/guides/intro", want: false},

		{name: "star one segment", pattern: "/api/inventory/*", method: "GET", path: "/api/inventory/items", want: true},
		{name: "star csv filename", pattern: "/api/inventory/*", method: "GET", path: "/api/inventory/template.csv", want: true},
		{name: "star does not match parent", pattern: "/api/inventory/*", method: "GET", path: "/api/inventory", want: false},
		{name: "star does not cross slash", pattern: "/api/inventory/*", method: "GET", path: "/api/inventory/items/{id}", want: false},
		{name: "star suffix same segment", pattern: "/api/webhooks*", method: "GET", path: "/api/webhooks", want: true},
		{name: "star suffix variant", pattern: "/api/webhooks*", method: "GET", path: "/api/webhooks-v2", want: true},
		{name: "star suffix does not cross slash", pattern: "/api/webhooks*", method: "GET", path: "/api/webhooks/stripe", want: false},

		{name: "globstar trailing includes self", pattern: "/api/inventory/**", method: "GET", path: "/api/inventory", want: true},
		{name: "globstar trailing slash", pattern: "/api/inventory/**", method: "GET", path: "/api/inventory/", want: true},
		{name: "globstar trailing child", pattern: "/api/inventory/**", method: "GET", path: "/api/inventory/items", want: true},
		{name: "globstar trailing nested param", pattern: "/api/inventory/**", method: "GET", path: "/api/inventory/items/{id}", want: true},
		{name: "globstar trailing does not match sibling prefix", pattern: "/api/inventory/**", method: "GET", path: "/api/inventory-v2", want: false},

		{name: "globstar glued includes self", pattern: "/api/webhooks**", method: "GET", path: "/api/webhooks", want: true},
		{name: "globstar glued child", pattern: "/api/webhooks**", method: "GET", path: "/api/webhooks/stripe", want: true},
		{name: "globstar glued nested", pattern: "/api/webhooks**", method: "GET", path: "/api/webhooks/{id}/deliveries", want: true},
		{name: "globstar glued suffix variant", pattern: "/api/webhooks**", method: "GET", path: "/api/webhooks-v2", want: true},

		{name: "middle globstar zero extra", pattern: "/api/**/items", method: "GET", path: "/api/items", want: true},
		{name: "middle globstar one extra", pattern: "/api/**/items", method: "GET", path: "/api/foo/items", want: true},
		{name: "middle globstar nested extra", pattern: "/api/**/items", method: "GET", path: "/api/foo/bar/items", want: true},
		{name: "middle globstar requires items suffix", pattern: "/api/**/items", method: "GET", path: "/api/foo/items/extra", want: false},
		{name: "guides globstar matches both slash forms", pattern: "/guides/**", method: "GET", path: "/guides", want: true},
		{name: "guides globstar trailing slash", pattern: "/guides/**", method: "GET", path: "/guides/", want: true},

		{name: "param template is literal equal", pattern: "/users/{id}", method: "GET", path: "/users/{id}", want: true},
		{name: "param template is not other name", pattern: "/users/{id}", method: "GET", path: "/users/{other}", want: false},
		{name: "param template is not concrete value", pattern: "/users/{id}", method: "GET", path: "/users/123", want: false},
		{name: "param template recallID vs vin", pattern: "/recalls/{recallID}", method: "GET", path: "/recalls/{vin}", want: false},
		{name: "param template recallID equal", pattern: "/recalls/{recallID}", method: "GET", path: "/recalls/{recallID}", want: true},
		{name: "star matches literal param segment", pattern: "/users/*", method: "GET", path: "/users/{id}", want: true},

		{name: "method qualifier matches", pattern: "GET /users/{id}", method: "GET", path: "/users/{id}", want: true},
		{name: "method qualifier case insensitive", pattern: "get /users/{id}", method: "GET", path: "/users/{id}", want: true},
		{name: "method qualifier mixed case", pattern: "Get /users/{id}", method: "get", path: "/users/{id}", want: true},
		{name: "method qualifier rejects other method", pattern: "GET /users/{id}", method: "DELETE", path: "/users/{id}", want: false},
		{name: "method-less matches GET", pattern: "/users/{id}", method: "GET", path: "/users/{id}", want: true},
		{name: "method-less matches DELETE", pattern: "/users/{id}", method: "DELETE", path: "/users/{id}", want: true},
		{name: "method-less matches POST", pattern: "/users/{id}", method: "POST", path: "/users/{id}", want: true},

		{name: "empty path normalizes to slash", pattern: "/", method: "GET", path: "", want: true},
		{name: "empty path does not match other", pattern: "/health", method: "GET", path: "", want: false},
		{name: "globstar root matches empty path", pattern: "/**", method: "GET", path: "", want: true},
		{name: "globstar root matches nested", pattern: "/**", method: "GET", path: "/a/b", want: true},

		{name: "consecutive globstar trailing matches prefix", pattern: "/api/**/**", method: "GET", path: "/api", want: true},
		{name: "consecutive globstar trailing matches child", pattern: "/api/**/**", method: "GET", path: "/api/foo", want: true},
		{name: "consecutive globstar middle zero extra", pattern: "/api/**/**/items", method: "GET", path: "/api/items", want: true},
		{name: "consecutive globstar middle nested", pattern: "/api/**/**/items", method: "GET", path: "/api/foo/bar/items", want: true},
		{name: "consecutive globstar trailing slash matches slash", pattern: "/api/**/**/", method: "GET", path: "/api/", want: true},
		{name: "consecutive globstar trailing slash matches nested slash", pattern: "/api/**/**/", method: "GET", path: "/api/foo/", want: true},
		{name: "consecutive globstar trailing slash requires slash", pattern: "/api/**/**/", method: "GET", path: "/api", want: false},
		{name: "root consecutive globstar", pattern: "/**/**", method: "GET", path: "/", want: true},
		{name: "root consecutive globstar nested", pattern: "/**/**", method: "GET", path: "/a/b", want: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p, err := parseRoutePattern(tc.pattern)
			require.NoError(t, err)
			require.Equal(t, tc.want, p.match(tc.method, tc.path), "pattern %q method %q path %q", tc.pattern, tc.method, tc.path)
		})
	}
}

func TestFilterRoutes_IncludeExcludePrecedence(t *testing.T) {
	t.Parallel()
	routes := []extract.Route{
		{Method: http.MethodGet, Path: "/health"},
		{Method: http.MethodGet, Path: "/api/users"},
		{Method: http.MethodPost, Path: "/api/users"},
		{Method: http.MethodGet, Path: "/api/admin/secret"},
		{Method: http.MethodGet, Path: "/debug"},
	}

	mustCompile := func(patterns []string) []routePattern {
		t.Helper()
		out, err := compileRoutePatterns(patterns)
		require.NoError(t, err)
		return out
	}

	t.Run("empty config no change", func(t *testing.T) {
		t.Parallel()
		got := filterRoutes(routes, nil, nil, nil)
		require.Equal(t, routes, got)
		got = filterRoutes(routes, mustCompile(nil), mustCompile(nil), nil)
		require.Equal(t, routes, got)
	})

	t.Run("include only", func(t *testing.T) {
		t.Parallel()
		got := filterRoutes(routes, mustCompile([]string{"/api/**"}), nil, nil)
		require.Equal(t, []extract.Route{
			{Method: http.MethodGet, Path: "/api/users"},
			{Method: http.MethodPost, Path: "/api/users"},
			{Method: http.MethodGet, Path: "/api/admin/secret"},
		}, got)
	})

	t.Run("include method qualifier", func(t *testing.T) {
		t.Parallel()
		got := filterRoutes(routes, mustCompile([]string{"GET /api/users"}), nil, nil)
		require.Equal(t, []extract.Route{
			{Method: http.MethodGet, Path: "/api/users"},
		}, got)
	})

	t.Run("exclude only", func(t *testing.T) {
		t.Parallel()
		got := filterRoutes(routes, nil, mustCompile([]string{"/debug", "/api/admin/**"}), nil)
		require.Equal(t, []extract.Route{
			{Method: http.MethodGet, Path: "/health"},
			{Method: http.MethodGet, Path: "/api/users"},
			{Method: http.MethodPost, Path: "/api/users"},
		}, got)
	})

	t.Run("exclude wins over include", func(t *testing.T) {
		t.Parallel()
		got := filterRoutes(routes, mustCompile([]string{"/api/**"}), mustCompile([]string{"/api/admin/**"}), nil)
		require.Equal(t, []extract.Route{
			{Method: http.MethodGet, Path: "/api/users"},
			{Method: http.MethodPost, Path: "/api/users"},
		}, got)
	})

	t.Run("exclude method among included paths", func(t *testing.T) {
		t.Parallel()
		got := filterRoutes(routes, mustCompile([]string{"/api/users"}), mustCompile([]string{"POST /api/users"}), nil)
		require.Equal(t, []extract.Route{
			{Method: http.MethodGet, Path: "/api/users"},
		}, got)
	})
}

func TestFromSpec_FilterBeforeMaxOperationsAndPrune(t *testing.T) {
	t.Parallel()
	spec := &extract.Spec{
		Title: "filter-cap",
		Schemas: map[string]*extract.Schema{
			"Kept":    {Type: "object"},
			"Dropped": {Type: "object"},
			"Unused":  {Type: "object"},
		},
		Routes: []extract.Route{
			filterBodyRoute(http.MethodGet, "/a", "Dropped"),
			filterBodyRoute(http.MethodGet, "/b", "Dropped"),
			filterBodyRoute(http.MethodGet, "/c", "Dropped"),
			filterBodyRoute(http.MethodGet, "/d", "Dropped"),
			filterBodyRoute(http.MethodGet, "/e", "Dropped"),
			filterBodyRoute(http.MethodGet, "/f", "Kept"),
			filterBodyRoute(http.MethodGet, "/g", "Kept"),
			filterBodyRoute(http.MethodGet, "/h", "Kept"),
		},
	}
	exclude, err := compileRoutePatterns([]string{"/a", "/b", "/c", "/d", "/e"})
	require.NoError(t, err)

	res := fromSpec(spec, 5, nil, exclude, nil)
	require.False(t, res.Truncated)
	require.Equal(t, 3, res.TotalOperations)
	require.Equal(t, 3, res.EmittedOperations)
	require.Equal(t, 3, routeFilterCountOperations(res.Document))
	require.NotNil(t, res.Document.Paths.Find("/f"))
	require.NotNil(t, res.Document.Paths.Find("/g"))
	require.NotNil(t, res.Document.Paths.Find("/h"))
	require.Nil(t, res.Document.Paths.Find("/a"))
	require.Nil(t, res.Document.Paths.Find("/e"))
	require.NotNil(t, res.Document.Components.Schemas["Kept"])
	require.Nil(t, res.Document.Components.Schemas["Dropped"])
	require.Nil(t, res.Document.Components.Schemas["Unused"])
	require.NoError(t, res.Document.Validate(context.Background()))
}

func TestFromSpec_EmptyFiltersKeepUnusedSchemas(t *testing.T) {
	t.Parallel()
	spec := &extract.Spec{
		Title: "nofilter",
		Schemas: map[string]*extract.Schema{
			"Unused": {Type: "object"},
		},
		Routes: []extract.Route{
			{Method: http.MethodGet, Path: "/a", Responses: []extract.Response{{Status: http.StatusOK, Description: "OK"}}},
		},
	}
	res := fromSpec(spec, 0, nil, nil, nil)
	require.False(t, res.Truncated)
	require.NotNil(t, res.Document.Components.Schemas["Unused"])
	fromSpecPublic := FromSpec(spec)
	require.NotNil(t, fromSpecPublic.Components.Schemas["Unused"])
}

func TestFromSpec_FilterConfiguredButNothingRemovedKeepsUnusedSchemas(t *testing.T) {
	t.Parallel()
	spec := &extract.Spec{
		Title: "all-kept",
		Schemas: map[string]*extract.Schema{
			"Unused": {Type: "object"},
		},
		Routes: []extract.Route{
			{Method: http.MethodGet, Path: "/a", Responses: []extract.Response{{Status: http.StatusOK, Description: "OK"}}},
		},
	}
	include, err := compileRoutePatterns([]string{"/**"})
	require.NoError(t, err)
	res := fromSpec(spec, 0, include, nil, nil)
	require.False(t, res.Truncated)
	require.Equal(t, 1, res.TotalOperations)
	require.NotNil(t, res.Document.Components.Schemas["Unused"], "no routes removed so prune must not run")
}

func TestGenerateWithOptions_InvalidRoutePatternFailsBeforeExtract(t *testing.T) {
	t.Parallel()
	_, err := GenerateWithOptions([]string{"/does/not/exist"}, GenerateOptions{
		IncludeRoutes: []string{"noleadingslash"},
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "invalid route pattern")
	require.Contains(t, err.Error(), "path must start with /")
	require.NotContains(t, err.Error(), "no such file")
}

func TestGenerateWithOptions_RouteFilterE2E(t *testing.T) {
	t.Parallel()
	dir := filepath.Join("..", "extract", "testdata", "stdlib", "basic")

	t.Run("include users only prunes contact schemas", func(t *testing.T) {
		t.Parallel()
		res, err := GenerateWithOptions([]string{dir}, GenerateOptions{
			Extract:       extract.Options{Engine: "stdlib"},
			IncludeRoutes: []string{"/users/{id}"},
		})
		require.NoError(t, err)
		require.False(t, res.Truncated)
		require.Equal(t, 2, res.TotalOperations)
		require.Equal(t, 2, res.EmittedOperations)
		require.NotNil(t, res.Document.Paths.Find("/users/{id}").Get)
		require.NotNil(t, res.Document.Paths.Find("/users/{id}").Delete)
		require.Nil(t, res.Document.Paths.Find("/home"))
		require.Nil(t, res.Document.Paths.Find("/contact"))
		require.NotNil(t, res.Document.Components.Schemas["User"])
		require.Nil(t, res.Document.Components.Schemas["ContactRequest"])
		require.Nil(t, res.Document.Components.Schemas["ContactResponse"])
	})

	t.Run("exclude contact", func(t *testing.T) {
		t.Parallel()
		res, err := GenerateWithOptions([]string{dir}, GenerateOptions{
			Extract:       extract.Options{Engine: "stdlib"},
			ExcludeRoutes: []string{"POST /contact"},
		})
		require.NoError(t, err)
		require.Nil(t, res.Document.Paths.Find("/contact"))
		require.NotNil(t, res.Document.Paths.Find("/home"))
		require.NotNil(t, res.Document.Paths.Find("/users/{id}"))
		require.Nil(t, res.Document.Components.Schemas["ContactRequest"])
		require.NotNil(t, res.Document.Components.Schemas["User"])
	})

	t.Run("include plus exclude exclude wins", func(t *testing.T) {
		t.Parallel()
		res, err := GenerateWithOptions([]string{dir}, GenerateOptions{
			Extract:       extract.Options{Engine: "stdlib"},
			IncludeRoutes: []string{"/users/**"},
			ExcludeRoutes: []string{"DELETE /users/{id}"},
		})
		require.NoError(t, err)
		require.Equal(t, 1, res.TotalOperations)
		users := res.Document.Paths.Find("/users/{id}")
		require.NotNil(t, users)
		require.NotNil(t, users.Get)
		require.Nil(t, users.Delete)
	})

	t.Run("empty filters match unfiltered generate", func(t *testing.T) {
		t.Parallel()
		unfiltered, err := GenerateWithOptions([]string{dir}, GenerateOptions{
			Extract: extract.Options{Engine: "stdlib"},
		})
		require.NoError(t, err)
		explicitEmpty, err := GenerateWithOptions([]string{dir}, GenerateOptions{
			Extract:       extract.Options{Engine: "stdlib"},
			IncludeRoutes: []string{},
			ExcludeRoutes: []string{},
		})
		require.NoError(t, err)
		require.Equal(t, unfiltered.TotalOperations, explicitEmpty.TotalOperations)
		require.Equal(t, routeFilterCountOperations(unfiltered.Document), routeFilterCountOperations(explicitEmpty.Document))
		require.NotNil(t, unfiltered.Document.Components.Schemas["ContactRequest"])
		require.NotNil(t, explicitEmpty.Document.Components.Schemas["ContactRequest"])
	})
}

func TestGenerateWithOptions_FilterMergedBaseOperations(t *testing.T) {
	t.Parallel()
	src := filepath.Join("..", "extract", "testdata", "stdlib", "basic")
	basePath := writeMergeFilterBase(t)

	t.Run("unfiltered merge keeps base-only path", func(t *testing.T) {
		t.Parallel()
		res, err := GenerateWithOptions([]string{src}, GenerateOptions{
			Extract:      extract.Options{Engine: "stdlib"},
			BaseFilename: basePath,
		})
		require.NoError(t, err)
		require.NotNil(t, res.Document.Paths.Find("/legacy"))
		require.NotNil(t, res.Document.Paths.Find("/contact"))
		require.NotNil(t, res.Document.Components.Schemas["Legacy"])
		require.Equal(t, 5, res.TotalOperations)
		require.Equal(t, 6, res.DocumentOperations)
		require.Equal(t, 1, res.RetainedOperations)
		require.Equal(t, 5, res.RefreshedOperations)
	})

	t.Run("exclude drops rejected whole path from base", func(t *testing.T) {
		t.Parallel()
		res, err := GenerateWithOptions([]string{src}, GenerateOptions{
			Extract:       extract.Options{Engine: "stdlib"},
			BaseFilename:  basePath,
			ExcludeRoutes: []string{"/contact"},
		})
		require.NoError(t, err)
		require.Nil(t, res.Document.Paths.Find("/contact"))
		require.NotNil(t, res.Document.Paths.Find("/home"))
		require.NotNil(t, res.Document.Paths.Find("/legacy"))
		require.Nil(t, res.Document.Components.Schemas["ContactRequest"])
		require.Nil(t, res.Document.Components.Schemas["ContactResponse"])
		require.NotNil(t, res.Document.Components.Schemas["Legacy"])
		require.Equal(t, 4, res.TotalOperations)
		require.Equal(t, 4, res.EmittedOperations)
		require.Equal(t, 5, res.DocumentOperations)
		require.Equal(t, 1, res.RetainedOperations)
		require.Equal(t, 4, res.RefreshedOperations)
		require.Equal(t, 5, routeFilterCountOperations(res.Document))
	})

	t.Run("exclude drops rejected method and keeps preserved summary", func(t *testing.T) {
		t.Parallel()
		res, err := GenerateWithOptions([]string{src}, GenerateOptions{
			Extract:       extract.Options{Engine: "stdlib"},
			BaseFilename:  basePath,
			ExcludeRoutes: []string{"DELETE /users/{id}"},
		})
		require.NoError(t, err)
		users := res.Document.Paths.Find("/users/{id}")
		require.NotNil(t, users)
		require.NotNil(t, users.Get)
		require.Nil(t, users.Delete)
		require.Equal(t, "Kept summary", users.Get.Summary)
		require.Equal(t, "Kept description", users.Get.Description)
		require.Equal(t, 4, res.TotalOperations)
		require.Equal(t, 5, res.DocumentOperations)
		require.Equal(t, 1, res.RetainedOperations)
		require.Equal(t, 4, res.RefreshedOperations)
	})

	t.Run("include drops non-matching base paths", func(t *testing.T) {
		t.Parallel()
		res, err := GenerateWithOptions([]string{src}, GenerateOptions{
			Extract:       extract.Options{Engine: "stdlib"},
			BaseFilename:  basePath,
			IncludeRoutes: []string{"/users/{id}"},
		})
		require.NoError(t, err)
		users := res.Document.Paths.Find("/users/{id}")
		require.NotNil(t, users)
		require.NotNil(t, users.Get)
		require.NotNil(t, users.Delete)
		require.Equal(t, "Kept summary", users.Get.Summary)
		require.Nil(t, res.Document.Paths.Find("/home"))
		require.Nil(t, res.Document.Paths.Find("/about"))
		require.Nil(t, res.Document.Paths.Find("/contact"))
		require.Nil(t, res.Document.Paths.Find("/legacy"))
		require.NotNil(t, res.Document.Components.Schemas["User"])
		require.Nil(t, res.Document.Components.Schemas["ContactRequest"])
		require.Nil(t, res.Document.Components.Schemas["Legacy"])
		require.Equal(t, 2, res.TotalOperations)
		require.Equal(t, 2, res.EmittedOperations)
		require.Equal(t, 2, res.DocumentOperations)
		require.Equal(t, 0, res.RetainedOperations)
		require.Equal(t, 2, res.RefreshedOperations)
	})

	t.Run("exclude base-only path prunes its schema", func(t *testing.T) {
		t.Parallel()
		res, err := GenerateWithOptions([]string{src}, GenerateOptions{
			Extract:       extract.Options{Engine: "stdlib"},
			BaseFilename:  basePath,
			ExcludeRoutes: []string{"/legacy"},
		})
		require.NoError(t, err)
		require.Nil(t, res.Document.Paths.Find("/legacy"))
		require.Nil(t, res.Document.Components.Schemas["Legacy"])
		require.NotNil(t, res.Document.Paths.Find("/contact"))
		require.NotNil(t, res.Document.Components.Schemas["ContactRequest"])
		require.Equal(t, 5, res.TotalOperations)
		require.Equal(t, 5, res.EmittedOperations)
		require.Equal(t, 5, res.DocumentOperations)
		require.Equal(t, 0, res.RetainedOperations)
		require.Equal(t, 5, res.RefreshedOperations)
	})
}

func TestGenerateWithOptions_PreservesBaseComponentSchemasAfterExclude(t *testing.T) {
	t.Parallel()
	src := filepath.Join("..", "extract", "testdata", "stdlib", "basic")
	unlimited, err := GenerateWithOptions([]string{src}, GenerateOptions{
		Extract: extract.Options{Engine: "stdlib"},
	})
	require.NoError(t, err)
	doc := unlimited.Document
	desc := "OK"
	doc.Paths.Set("/remove", &openapi3.PathItem{
		Get: &openapi3.Operation{
			OperationID: "getRemove",
			Responses:   openapi3.NewResponses(),
		},
	})
	doc.Paths.Value("/remove").Get.Responses.Set("200", &openapi3.ResponseRef{
		Ref: "#/components/responses/SavedResponse",
	})
	if doc.Components.Responses == nil {
		doc.Components.Responses = make(openapi3.ResponseBodies)
	}
	doc.Components.Responses["SavedResponse"] = &openapi3.ResponseRef{
		Value: &openapi3.Response{
			Description: &desc,
			Content: openapi3.Content{
				"application/json": &openapi3.MediaType{
					Schema: &openapi3.SchemaRef{Ref: "#/components/schemas/SavedPayload"},
				},
			},
		},
	}
	doc.Components.Schemas["SavedPayload"] = &openapi3.SchemaRef{Value: openapi3.NewObjectSchema()}

	basePath := filepath.Join(t.TempDir(), "base.yaml")
	require.NoError(t, WriteDocument(doc, basePath))

	res, err := GenerateWithOptions([]string{src}, GenerateOptions{
		Extract:       extract.Options{Engine: "stdlib"},
		BaseFilename:  basePath,
		ExcludeRoutes: []string{"GET /remove"},
	})
	require.NoError(t, err)
	require.Nil(t, res.Document.Paths.Find("/remove"))
	require.NotNil(t, res.Document.Components.Responses["SavedResponse"])
	require.NotNil(t, res.Document.Components.Schemas["SavedPayload"])

	outPath := filepath.Join(t.TempDir(), "out.yaml")
	require.NoError(t, WriteDocument(res.Document, outPath))
	reloaded, err := OpenDocument(outPath)
	require.NoError(t, err)
	require.NotNil(t, reloaded.Components.Responses["SavedResponse"])
	require.NotNil(t, reloaded.Components.Schemas["SavedPayload"])

	res2, err := GenerateWithOptions([]string{src}, GenerateOptions{
		Extract:       extract.Options{Engine: "stdlib"},
		BaseFilename:  outPath,
		ExcludeRoutes: []string{"GET /remove"},
	})
	require.NoError(t, err)
	require.Nil(t, res2.Document.Paths.Find("/remove"))
	require.NotNil(t, res2.Document.Components.Responses["SavedResponse"])
	require.NotNil(t, res2.Document.Components.Schemas["SavedPayload"])
}

func TestGenerateWithOptions_PreservesCallbackSchemaAfterExcludeUnrelated(t *testing.T) {
	t.Parallel()
	src := filepath.Join("..", "extract", "testdata", "stdlib", "basic")
	unlimited, err := GenerateWithOptions([]string{src}, GenerateOptions{
		Extract: extract.Options{Engine: "stdlib"},
	})
	require.NoError(t, err)
	doc := unlimited.Document
	home := doc.Paths.Find("/home")
	require.NotNil(t, home)
	require.NotNil(t, home.Get)
	desc := "OK"
	home.Get.Callbacks = openapi3.Callbacks{
		"onEvent": {Value: openapi3.NewCallback(openapi3.WithCallback("{$url}", &openapi3.PathItem{
			Post: &openapi3.Operation{
				OperationID: "onHomeEvent",
				Responses:   openapi3.NewResponses(),
			},
		}))},
	}
	home.Get.Callbacks["onEvent"].Value.Value("{$url}").Post.Responses.Set("200", &openapi3.ResponseRef{
		Value: &openapi3.Response{
			Description: &desc,
			Content: openapi3.Content{
				"application/json": &openapi3.MediaType{
					Schema: &openapi3.SchemaRef{Ref: "#/components/schemas/CallbackPayload"},
				},
			},
		},
	})
	doc.Components.Schemas["CallbackPayload"] = &openapi3.SchemaRef{Value: openapi3.NewObjectSchema()}

	basePath := filepath.Join(t.TempDir(), "base.yaml")
	require.NoError(t, WriteDocument(doc, basePath))

	res, err := GenerateWithOptions([]string{src}, GenerateOptions{
		Extract:       extract.Options{Engine: "stdlib"},
		BaseFilename:  basePath,
		ExcludeRoutes: []string{"POST /contact"},
	})
	require.NoError(t, err)
	require.Nil(t, res.Document.Paths.Find("/contact"))
	require.NotNil(t, res.Document.Paths.Find("/home"))
	require.NotNil(t, res.Document.Components.Schemas["CallbackPayload"])

	outPath := filepath.Join(t.TempDir(), "out.yaml")
	require.NoError(t, WriteDocument(res.Document, outPath))
	reloaded, err := OpenDocument(outPath)
	require.NoError(t, err)
	require.NotNil(t, reloaded.Components.Schemas["CallbackPayload"])
	require.NotNil(t, reloaded.Paths.Find("/home").Get.Callbacks["onEvent"])
}

func TestGenerateWithOptions_BasePathRekeyExcludeDropsBaseOnly(t *testing.T) {
	t.Parallel()
	src := writeFilesIDSource(t)
	basePath := writeFilesRekeyBase(t, src, "PATCH only")

	res, err := GenerateWithOptions([]string{src}, GenerateOptions{
		Extract:       extract.Options{Engine: "stdlib"},
		BaseFilename:  basePath,
		ExcludeRoutes: []string{"PATCH /files/{fileID}"},
	})
	require.NoError(t, err)
	files := res.Document.Paths.Value("/files/{fileID}")
	require.NotNil(t, files)
	require.NotNil(t, files.Get)
	require.Nil(t, files.Patch)
	require.Nil(t, res.Document.Paths.Value("/files/{id}"))
	require.Equal(t, 1, res.DocumentOperations)
	require.Equal(t, 0, res.RetainedOperations)
	require.Equal(t, 1, res.RefreshedOperations)
}

func TestGenerateWithOptions_BasePathRekeyIncludeKeepsHandEditedSummary(t *testing.T) {
	t.Parallel()
	src := writeFilesIDSource(t)
	basePath := writeFilesRekeyBase(t, src, "Hand-edited summary")

	res, err := GenerateWithOptions([]string{src}, GenerateOptions{
		Extract:       extract.Options{Engine: "stdlib"},
		BaseFilename:  basePath,
		IncludeRoutes: []string{"GET /files/{id}"},
	})
	require.NoError(t, err)
	files := res.Document.Paths.Value("/files/{fileID}")
	require.NotNil(t, files)
	require.NotNil(t, files.Get)
	require.Nil(t, files.Patch)
	require.Nil(t, res.Document.Paths.Value("/files/{id}"))
	require.Equal(t, "Hand-edited summary", files.Get.Summary)
	require.Equal(t, 1, res.DocumentOperations)
	require.Equal(t, 0, res.RetainedOperations)
	require.Equal(t, 1, res.RefreshedOperations)
}

func TestGenerateWithOptions_IncludeBasePathSpellingRefreshesSource(t *testing.T) {
	t.Parallel()
	src := writeFParamSource(t, "fileID", http.MethodGet, http.MethodPost)
	basePath := writeFParamBase(t)

	t.Run("include base spelling refreshes GET and adds POST", func(t *testing.T) {
		t.Parallel()
		res, err := GenerateWithOptions([]string{src}, GenerateOptions{
			Extract:       extract.Options{Engine: "stdlib"},
			BaseFilename:  basePath,
			IncludeRoutes: []string{"/f/{id}"},
		})
		require.NoError(t, err)
		item := res.Document.Paths.Value("/f/{id}")
		require.NotNil(t, item)
		require.NotNil(t, item.Get)
		require.NotNil(t, item.Post)
		require.Nil(t, res.Document.Paths.Value("/f/{fileID}"))
		require.Equal(t, 2, res.TotalOperations)
		require.Equal(t, 2, res.EmittedOperations)
		require.Equal(t, 2, res.DocumentOperations)
		require.Equal(t, 0, res.RetainedOperations)
		require.Equal(t, 1, res.RefreshedOperations)
	})

	t.Run("exclude base spelling drops POST", func(t *testing.T) {
		t.Parallel()
		res, err := GenerateWithOptions([]string{src}, GenerateOptions{
			Extract:       extract.Options{Engine: "stdlib"},
			BaseFilename:  basePath,
			IncludeRoutes: []string{"/f/{id}"},
			ExcludeRoutes: []string{"POST /f/{id}"},
		})
		require.NoError(t, err)
		item := res.Document.Paths.Value("/f/{id}")
		require.NotNil(t, item)
		require.NotNil(t, item.Get)
		require.Nil(t, item.Post)
		require.Nil(t, res.Document.Paths.Value("/f/{fileID}"))
		require.Equal(t, 1, res.TotalOperations)
		require.Equal(t, 1, res.EmittedOperations)
		require.Equal(t, 1, res.DocumentOperations)
		require.Equal(t, 0, res.RetainedOperations)
		require.Equal(t, 1, res.RefreshedOperations)
	})

	t.Run("without base include does not match source spelling", func(t *testing.T) {
		t.Parallel()
		res, err := GenerateWithOptions([]string{src}, GenerateOptions{
			Extract:       extract.Options{Engine: "stdlib"},
			IncludeRoutes: []string{"/f/{id}"},
		})
		require.NoError(t, err)
		require.Nil(t, res.Document.Paths.Value("/f/{id}"))
		require.Nil(t, res.Document.Paths.Value("/f/{fileID}"))
		require.Equal(t, 0, res.TotalOperations)
		require.Equal(t, 0, res.EmittedOperations)
	})
}

func TestGenerateWithOptions_IncludeSourceSpellingAfterCanonicalCollapse(t *testing.T) {
	t.Parallel()
	src := writeFParamMixedSource(t)
	basePath := writeFParamBase(t)

	t.Run("include base GET and source POST both survive merge", func(t *testing.T) {
		t.Parallel()
		res, err := GenerateWithOptions([]string{src}, GenerateOptions{
			Extract:       extract.Options{Engine: "stdlib"},
			BaseFilename:  basePath,
			IncludeRoutes: []string{"GET /f/{id}", "POST /f/{key}"},
		})
		require.NoError(t, err)
		item := res.Document.Paths.Value("/f/{id}")
		require.NotNil(t, item)
		require.NotNil(t, item.Get)
		require.NotNil(t, item.Post)
		require.Nil(t, res.Document.Paths.Value("/f/{fileID}"))
		require.Nil(t, res.Document.Paths.Value("/f/{key}"))
		require.Equal(t, 2, res.TotalOperations)
		require.Equal(t, 2, res.EmittedOperations)
		require.Equal(t, 2, res.DocumentOperations)
		require.Equal(t, 0, res.RetainedOperations)
		require.Equal(t, 1, res.RefreshedOperations)
	})

	t.Run("exclude of source POST still wins", func(t *testing.T) {
		t.Parallel()
		res, err := GenerateWithOptions([]string{src}, GenerateOptions{
			Extract:       extract.Options{Engine: "stdlib"},
			BaseFilename:  basePath,
			IncludeRoutes: []string{"GET /f/{id}", "POST /f/{key}"},
			ExcludeRoutes: []string{"POST /f/{key}"},
		})
		require.NoError(t, err)
		item := res.Document.Paths.Value("/f/{id}")
		require.NotNil(t, item)
		require.NotNil(t, item.Get)
		require.Nil(t, item.Post)
		require.Nil(t, res.Document.Paths.Value("/f/{fileID}"))
		require.Nil(t, res.Document.Paths.Value("/f/{key}"))
		require.Equal(t, 1, res.TotalOperations)
		require.Equal(t, 1, res.EmittedOperations)
		require.Equal(t, 1, res.DocumentOperations)
		require.Equal(t, 0, res.RetainedOperations)
		require.Equal(t, 1, res.RefreshedOperations)
	})

	t.Run("without base collapsed POST does not match source spelling", func(t *testing.T) {
		t.Parallel()
		res, err := GenerateWithOptions([]string{src}, GenerateOptions{
			Extract:       extract.Options{Engine: "stdlib"},
			IncludeRoutes: []string{"GET /f/{fileID}", "POST /f/{key}"},
		})
		require.NoError(t, err)
		item := res.Document.Paths.Value("/f/{fileID}")
		require.NotNil(t, item)
		require.NotNil(t, item.Get)
		require.Nil(t, item.Post)
		require.Nil(t, res.Document.Paths.Value("/f/{id}"))
		require.Nil(t, res.Document.Paths.Value("/f/{key}"))
		require.Equal(t, 1, res.TotalOperations)
		require.Equal(t, 1, res.EmittedOperations)
	})
}

func TestGenerateWithOptions_FilteredBasePathKeepsKeyForGeneratedMethod(t *testing.T) {
	t.Parallel()
	src := writeFParamSource(t, "fileID", http.MethodGet, http.MethodPost)
	basePath := writeFParamBase(t)

	res, err := GenerateWithOptions([]string{src}, GenerateOptions{
		Extract:       extract.Options{Engine: "stdlib"},
		BaseFilename:  basePath,
		IncludeRoutes: []string{"/f/{id}"},
		ExcludeRoutes: []string{"GET /f/{id}"},
	})
	require.NoError(t, err)
	item := res.Document.Paths.Value("/f/{id}")
	require.NotNil(t, item)
	require.Nil(t, item.Get)
	require.NotNil(t, item.Post)
	require.NotEqual(t, "base get", item.Post.Summary)
	require.NotEqual(t, "getF", item.Post.OperationID)
	require.Nil(t, res.Document.Paths.Value("/f/{fileID}"))
	require.Equal(t, 1, res.TotalOperations)
	require.Equal(t, 1, res.EmittedOperations)
	require.Equal(t, 1, res.DocumentOperations)
	require.Equal(t, 0, res.RetainedOperations)
	require.Equal(t, 0, res.RefreshedOperations)
}

func TestFilterDocumentPathsRemapped_MatchesDroppedEquivalentKey(t *testing.T) {
	t.Parallel()
	ok := []extract.Response{{Status: http.StatusOK, Description: "OK"}}
	doc := FromSpec(&extract.Spec{
		Title:   "widgets",
		Version: "1.0.0",
		Routes: []extract.Route{
			{Method: http.MethodGet, Path: "/widgets/{widget_id}", Params: []extract.Param{widgetPathParam("widget_id")}, Responses: ok},
			{Method: http.MethodPatch, Path: "/widgets/{widget_id}", Params: []extract.Param{widgetPathParam("widget_id")}, Responses: ok},
		},
	})
	remaps := map[string]string{"/widgets/{widgetID}": "/widgets/{widget_id}"}

	include, err := compileRoutePatterns([]string{"GET /widgets/{widgetID}"})
	require.NoError(t, err)
	included := cloneOpenAPIDoc(doc)
	require.True(t, filterDocumentPathsRemapped(included, include, nil, remaps))
	item := included.Paths.Value("/widgets/{widget_id}")
	require.NotNil(t, item.Get)
	require.Nil(t, item.Patch)

	exclude, err := compileRoutePatterns([]string{"PATCH /widgets/{widgetID}"})
	require.NoError(t, err)
	excluded := cloneOpenAPIDoc(doc)
	require.True(t, filterDocumentPathsRemapped(excluded, nil, exclude, remaps))
	item = excluded.Paths.Value("/widgets/{widget_id}")
	require.NotNil(t, item.Get)
	require.Nil(t, item.Patch)
}

func TestFromSpec_CanonicalPathFilterBeforeCap(t *testing.T) {
	t.Parallel()
	spec := &extract.Spec{
		Title: "canonical-filter",
		Routes: []extract.Route{
			{Method: http.MethodGet, Path: "/files/{id}", Responses: []extract.Response{{Status: http.StatusOK, Description: "OK"}}},
			{Method: http.MethodPatch, Path: "/files/{key}", Responses: []extract.Response{{Status: http.StatusOK, Description: "OK"}}},
		},
	}
	exclude, err := compileRoutePatterns([]string{"PATCH /files/{id}"})
	require.NoError(t, err)

	res := fromSpec(spec, 1, nil, exclude, nil)
	require.False(t, res.Truncated)
	require.Equal(t, 1, res.TotalOperations)
	require.Equal(t, 1, res.EmittedOperations)
	files := res.Document.Paths.Find("/files/{id}")
	require.NotNil(t, files)
	require.NotNil(t, files.Get)
	require.Nil(t, files.Patch)
	require.Nil(t, res.Document.Paths.Value("/files/{key}"))

	unfiltered := fromSpec(spec, 1, nil, nil, nil)
	require.True(t, unfiltered.Truncated)
	require.Equal(t, 2, unfiltered.TotalOperations)
	require.Equal(t, 1, unfiltered.EmittedOperations)
}

func TestGenerateWithOptions_CallbackPathRefSurvivesExcludedLegacy(t *testing.T) {
	t.Parallel()
	src := filepath.Join("..", "extract", "testdata", "stdlib", "basic")
	unlimited, err := GenerateWithOptions([]string{src}, GenerateOptions{
		Extract: extract.Options{Engine: "stdlib"},
	})
	require.NoError(t, err)
	doc := unlimited.Document
	attachLegacyCallback(t, doc)

	basePath := filepath.Join(t.TempDir(), "base.yaml")
	require.NoError(t, WriteDocument(doc, basePath))

	res, err := GenerateWithOptions([]string{src}, GenerateOptions{
		Extract:       extract.Options{Engine: "stdlib"},
		BaseFilename:  basePath,
		ExcludeRoutes: []string{"/legacy"},
	})
	require.NoError(t, err)
	assertLegacyCallbackMaterialized(t, res.Document)

	outPath := filepath.Join(t.TempDir(), "out.yaml")
	require.NoError(t, WriteDocument(res.Document, outPath))
	reloaded, err := OpenDocument(outPath)
	require.NoError(t, err)
	assertLegacyCallbackMaterialized(t, reloaded)

	res2, err := GenerateWithOptions([]string{src}, GenerateOptions{
		Extract:       extract.Options{Engine: "stdlib"},
		BaseFilename:  outPath,
		ExcludeRoutes: []string{"/legacy"},
	})
	require.NoError(t, err)
	assertLegacyCallbackMaterialized(t, res2.Document)
}

func TestFilterDocumentPaths_CallbackPathRefSurvivesExcludedLegacy(t *testing.T) {
	t.Parallel()
	src := filepath.Join("..", "extract", "testdata", "stdlib", "basic")
	unlimited, err := GenerateWithOptions([]string{src}, GenerateOptions{
		Extract: extract.Options{Engine: "stdlib"},
	})
	require.NoError(t, err)
	doc := unlimited.Document
	attachLegacyCallback(t, doc)

	basePath := filepath.Join(t.TempDir(), "base.yaml")
	require.NoError(t, WriteDocument(doc, basePath))
	loaded, err := OpenDocument(basePath)
	require.NoError(t, err)
	require.Equal(t, "#/paths/~1legacy", loaded.Paths.Find("/home").Get.Callbacks["onLegacy"].Value.Value("{$url}").Ref)

	exclude, err := compileRoutePatterns([]string{"/legacy"})
	require.NoError(t, err)
	require.True(t, filterDocumentPaths(loaded, nil, exclude))
	assertLegacyCallbackMaterialized(t, loaded)

	outPath := filepath.Join(t.TempDir(), "out.yaml")
	require.NoError(t, WriteDocument(loaded, outPath))
	reloaded, err := OpenDocument(outPath)
	require.NoError(t, err)
	assertLegacyCallbackMaterialized(t, reloaded)

	raw, err := json.Marshal(loaded)
	require.NoError(t, err)
	fromJSON, err := openapi3.NewLoader().LoadFromData(raw)
	require.NoError(t, err)
	assertLegacyCallbackMaterialized(t, fromJSON)
}

func TestGenerateWithOptions_AliasMethodFilterClearsRef(t *testing.T) {
	t.Parallel()
	src := filepath.Join("..", "extract", "testdata", "stdlib", "basic")
	basePath := filepath.Join(t.TempDir(), "base.yaml")
	require.NoError(t, os.WriteFile(basePath, []byte(`
openapi: 3.0.3
info:
  title: alias-filter
  version: 1.0.0
paths:
  /home:
    get:
      operationId: getHome
      responses:
        "200":
          description: OK
  /keep:
    get:
      operationId: getKeep
      responses:
        "200":
          description: OK
    delete:
      operationId: deleteKeep
      responses:
        "200":
          description: OK
  /alias:
    $ref: "#/paths/~1keep"
`), 0o644))

	res, err := GenerateWithOptions([]string{src}, GenerateOptions{
		Extract:       extract.Options{Engine: "stdlib"},
		BaseFilename:  basePath,
		ExcludeRoutes: []string{"DELETE /alias"},
	})
	require.NoError(t, err)
	assertAliasMethodFiltered(t, res.Document)

	raw, err := json.Marshal(res.Document)
	require.NoError(t, err)
	fromJSON, err := openapi3.NewLoader().LoadFromData(raw)
	require.NoError(t, err)
	assertAliasMethodFiltered(t, fromJSON)

	outPath := filepath.Join(t.TempDir(), "out.yaml")
	require.NoError(t, WriteDocument(res.Document, outPath))
	reloaded, err := OpenDocument(outPath)
	require.NoError(t, err)
	assertAliasMethodFiltered(t, reloaded)
}

func TestFilterDocumentPaths_AliasMethodFilterClearsRef(t *testing.T) {
	t.Parallel()
	basePath := filepath.Join(t.TempDir(), "base.yaml")
	require.NoError(t, os.WriteFile(basePath, []byte(`
openapi: 3.0.3
info:
  title: alias-filter
  version: 1.0.0
paths:
  /keep:
    get:
      operationId: getKeep
      responses:
        "200":
          description: OK
    delete:
      operationId: deleteKeep
      responses:
        "200":
          description: OK
  /alias:
    $ref: "#/paths/~1keep"
`), 0o644))
	doc, err := OpenDocument(basePath)
	require.NoError(t, err)
	require.Equal(t, "#/paths/~1keep", doc.Paths.Value("/alias").Ref)

	exclude, err := compileRoutePatterns([]string{"DELETE /alias"})
	require.NoError(t, err)
	require.True(t, filterDocumentPaths(doc, nil, exclude))
	assertAliasMethodFiltered(t, doc)

	raw, err := json.Marshal(doc)
	require.NoError(t, err)
	fromJSON, err := openapi3.NewLoader().LoadFromData(raw)
	require.NoError(t, err)
	assertAliasMethodFiltered(t, fromJSON)
}

func TestGenerateWithOptions_URIEscapedSchemaNamePreserved(t *testing.T) {
	t.Parallel()
	src := filepath.Join("..", "extract", "testdata", "stdlib", "basic")
	unlimited, err := GenerateWithOptions([]string{src}, GenerateOptions{
		Extract: extract.Options{Engine: "stdlib"},
	})
	require.NoError(t, err)
	doc := unlimited.Document
	home := doc.Paths.Find("/home")
	require.NotNil(t, home)
	require.NotNil(t, home.Get)
	desc := "OK"
	home.Get.Callbacks = openapi3.Callbacks{
		"onPayload": {Value: openapi3.NewCallback(openapi3.WithCallback("{$url}", &openapi3.PathItem{
			Post: &openapi3.Operation{
				OperationID: "onPayload",
				Responses:   openapi3.NewResponses(),
			},
		}))},
	}
	home.Get.Callbacks["onPayload"].Value.Value("{$url}").Post.Responses.Set("200", &openapi3.ResponseRef{
		Value: &openapi3.Response{
			Description: &desc,
			Content: openapi3.Content{
				"application/json": &openapi3.MediaType{
					Schema: &openapi3.SchemaRef{Ref: "#/components/schemas/My%20Payload"},
				},
			},
		},
	})
	doc.Components.Schemas["My Payload"] = &openapi3.SchemaRef{Value: openapi3.NewObjectSchema()}

	basePath := filepath.Join(t.TempDir(), "base.yaml")
	require.NoError(t, WriteDocument(doc, basePath))

	res, err := GenerateWithOptions([]string{src}, GenerateOptions{
		Extract:       extract.Options{Engine: "stdlib"},
		BaseFilename:  basePath,
		ExcludeRoutes: []string{"POST /contact"},
	})
	require.NoError(t, err)
	require.Nil(t, res.Document.Paths.Find("/contact"))
	require.NotNil(t, res.Document.Components.Schemas["My Payload"])

	outPath := filepath.Join(t.TempDir(), "out.yaml")
	require.NoError(t, WriteDocument(res.Document, outPath))
	reloaded, err := OpenDocument(outPath)
	require.NoError(t, err)
	require.NotNil(t, reloaded.Components.Schemas["My Payload"])
}

func TestPointerInvalidatedByFilter(t *testing.T) {
	t.Parallel()
	affected := map[string]bool{"/legacy": true, "/keep": false}
	removedPaths := map[string]bool{"/legacy": true}
	removedOps := map[removedOp]struct{}{
		{path: "/legacy", method: "GET"}:  {},
		{path: "/legacy", method: "POST"}: {},
	}
	cases := []struct {
		ref  string
		want bool
	}{
		{ref: "#/paths/~1legacy", want: true},
		{ref: "#/paths/~1keep", want: false},
		{ref: "#/paths/~1legacy/get/responses/200", want: true},
		{ref: "#/paths/~1legacy/parameters/0", want: true},
		{ref: "#/paths/~1legacy/GET/requestBody", want: true},
		{ref: "#/paths/~1missing/get/responses/200", want: false},
		{ref: "#/components/schemas/Payload", want: false},
		{ref: "#/paths/~1legacy/additionalOperations/purge", want: true},
		{ref: "", want: false},
		{ref: "https://example.com/openapi.yaml#/paths/~1legacy", want: false},
	}
	for _, tc := range cases {
		t.Run(tc.ref, func(t *testing.T) {
			got := pointerInvalidatedByFilter(tc.ref, affected, removedPaths, removedOps)
			require.Equal(t, tc.want, got)
		})
	}

	methodOnlyRemoved := map[string]bool{"/legacy": false}
	methodOnlyOps := map[removedOp]struct{}{
		{path: "/legacy", method: "GET"}: {},
	}
	methodAffected := map[string]bool{"/legacy": true}
	require.True(t, pointerInvalidatedByFilter("#/paths/~1legacy", methodAffected, methodOnlyRemoved, methodOnlyOps))
	require.True(t, pointerInvalidatedByFilter("#/paths/~1legacy/get/responses/200", methodAffected, methodOnlyRemoved, methodOnlyOps))
	require.False(t, pointerInvalidatedByFilter("#/paths/~1legacy/post/responses/200", methodAffected, methodOnlyRemoved, methodOnlyOps))
	require.False(t, pointerInvalidatedByFilter("#/paths/~1legacy/parameters/0", methodAffected, methodOnlyRemoved, methodOnlyOps))
	require.True(t, pointerInvalidatedByFilter("#/paths/~1legacy/additionalOperations/get", methodAffected, methodOnlyRemoved, methodOnlyOps))
	require.False(t, pointerInvalidatedByFilter("#/paths/~1legacy/additionalOperations/purge", methodAffected, methodOnlyRemoved, methodOnlyOps))
	require.True(t, pointerInvalidatedByFilter("#/paths/~1legacy%2Fget%2Fresponses%2F200", affected, removedPaths, removedOps))
	require.True(t, pointerInvalidatedByFilter("#%2Fpaths%2F~1legacy%2Fget", affected, removedPaths, removedOps))
}

func TestFilterDocumentPaths_ResponseRefIntoExcludedPath(t *testing.T) {
	t.Parallel()
	basePath := filepath.Join(t.TempDir(), "base.yaml")
	require.NoError(t, os.WriteFile(basePath, []byte(`
openapi: 3.0.3
info:
  title: response-ref-filter
  version: 1.0.0
paths:
  /legacy:
    get:
      operationId: getLegacy
      responses:
        "200":
          description: legacy ok
          content:
            application/json:
              schema:
                type: object
                properties:
                  id:
                    type: string
  /keep:
    get:
      operationId: getKeep
      responses:
        "200":
          $ref: "#/paths/~1legacy/get/responses/200"
`), 0o644))
	doc, err := OpenDocument(basePath)
	require.NoError(t, err)
	require.Equal(t, "#/paths/~1legacy/get/responses/200", doc.Paths.Value("/keep").Get.Responses.Value("200").Ref)

	exclude, err := compileRoutePatterns([]string{"/legacy"})
	require.NoError(t, err)
	require.True(t, filterDocumentPaths(doc, nil, exclude))
	assertResponseRefMaterialized(t, doc)

	outPath := filepath.Join(t.TempDir(), "out.yaml")
	require.NoError(t, WriteDocument(doc, outPath))
	reloaded, err := OpenDocument(outPath)
	require.NoError(t, err)
	assertResponseRefMaterialized(t, reloaded)

	src := filepath.Join("..", "extract", "testdata", "stdlib", "basic")
	res, err := GenerateWithOptions([]string{src}, GenerateOptions{
		Extract:       extract.Options{Engine: "stdlib"},
		BaseFilename:  outPath,
		ExcludeRoutes: []string{"/legacy"},
	})
	require.NoError(t, err)
	assertResponseRefMaterialized(t, res.Document)
}

func TestGenerateWithOptions_ResponseRefIntoExcludedPath(t *testing.T) {
	t.Parallel()
	src := filepath.Join("..", "extract", "testdata", "stdlib", "basic")
	basePath := filepath.Join(t.TempDir(), "base.yaml")
	require.NoError(t, os.WriteFile(basePath, []byte(`
openapi: 3.0.3
info:
  title: response-ref-filter
  version: 1.0.0
paths:
  /home:
    get:
      operationId: getHome
      responses:
        "200":
          description: OK
  /legacy:
    get:
      operationId: getLegacy
      responses:
        "200":
          description: legacy ok
          content:
            application/json:
              schema:
                type: object
                properties:
                  id:
                    type: string
  /keep:
    get:
      operationId: getKeep
      responses:
        "200":
          $ref: "#/paths/~1legacy/get/responses/200"
`), 0o644))

	res, err := GenerateWithOptions([]string{src}, GenerateOptions{
		Extract:       extract.Options{Engine: "stdlib"},
		BaseFilename:  basePath,
		ExcludeRoutes: []string{"/legacy"},
	})
	require.NoError(t, err)
	assertResponseRefMaterialized(t, res.Document)

	outPath := filepath.Join(t.TempDir(), "out.yaml")
	require.NoError(t, WriteDocument(res.Document, outPath))
	reloaded, err := OpenDocument(outPath)
	require.NoError(t, err)
	assertResponseRefMaterialized(t, reloaded)

	res2, err := GenerateWithOptions([]string{src}, GenerateOptions{
		Extract:       extract.Options{Engine: "stdlib"},
		BaseFilename:  outPath,
		ExcludeRoutes: []string{"/legacy"},
	})
	require.NoError(t, err)
	assertResponseRefMaterialized(t, res2.Document)
}

func TestFilterDocumentPaths_MethodOnlyResponseRef(t *testing.T) {
	t.Parallel()
	basePath := filepath.Join(t.TempDir(), "base.yaml")
	require.NoError(t, os.WriteFile(basePath, []byte(`
openapi: 3.0.3
info:
  title: method-only-ref-filter
  version: 1.0.0
paths:
  /legacy:
    get:
      operationId: getLegacy
      responses:
        "200":
          description: legacy get
    post:
      operationId: postLegacy
      responses:
        "200":
          description: legacy post
  /keepGet:
    get:
      operationId: getKeepGet
      responses:
        "200":
          $ref: "#/paths/~1legacy/get/responses/200"
  /keepPost:
    get:
      operationId: getKeepPost
      responses:
        "200":
          $ref: "#/paths/~1legacy/post/responses/200"
`), 0o644))
	doc, err := OpenDocument(basePath)
	require.NoError(t, err)

	exclude, err := compileRoutePatterns([]string{"GET /legacy"})
	require.NoError(t, err)
	require.True(t, filterDocumentPaths(doc, nil, exclude))

	legacy := doc.Paths.Value("/legacy")
	require.NotNil(t, legacy)
	require.Nil(t, legacy.Get)
	require.NotNil(t, legacy.Post)

	keepGet := doc.Paths.Value("/keepGet").Get.Responses.Value("200")
	require.NotNil(t, keepGet)
	require.Empty(t, keepGet.Ref)
	require.NotNil(t, keepGet.Value)
	require.NotNil(t, keepGet.Value.Description)
	require.Equal(t, "legacy get", *keepGet.Value.Description)

	keepPost := doc.Paths.Value("/keepPost").Get.Responses.Value("200")
	require.NotNil(t, keepPost)
	require.Equal(t, "#/paths/~1legacy/post/responses/200", keepPost.Ref)

	outPath := filepath.Join(t.TempDir(), "out.yaml")
	require.NoError(t, WriteDocument(doc, outPath))
	reloaded, err := OpenDocument(outPath)
	require.NoError(t, err)
	require.Nil(t, reloaded.Paths.Value("/legacy").Get)
	require.NotNil(t, reloaded.Paths.Value("/legacy").Post)
	require.Empty(t, reloaded.Paths.Value("/keepGet").Get.Responses.Value("200").Ref)
	require.Equal(t, "#/paths/~1legacy/post/responses/200", reloaded.Paths.Value("/keepPost").Get.Responses.Value("200").Ref)
}

func TestFilterDocumentPaths_ChainedPathRefsPreserveComponentSchema(t *testing.T) {
	t.Parallel()
	basePath := filepath.Join(t.TempDir(), "base.yaml")
	require.NoError(t, os.WriteFile(basePath, []byte(`
openapi: 3.0.3
info:
  title: chained-ref-filter
  version: 1.0.0
paths:
  /legacy:
    get:
      operationId: getLegacy
      requestBody:
        required: true
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/Payload"
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                $ref: "#/paths/~1legacy/get/requestBody/content/application~1json/schema"
  /keep:
    get:
      operationId: getKeep
      responses:
        "200":
          $ref: "#/paths/~1legacy/get/responses/200"
components:
  schemas:
    Payload:
      type: object
      properties:
        id:
          type: string
`), 0o644))
	doc, err := OpenDocument(basePath)
	require.NoError(t, err)

	exclude, err := compileRoutePatterns([]string{"/legacy"})
	require.NoError(t, err)
	require.True(t, filterDocumentPaths(doc, nil, exclude))
	pruneUnusedSchemas(doc)
	assertChainedPathRefsMaterialized(t, doc)

	outPath := filepath.Join(t.TempDir(), "out.yaml")
	require.NoError(t, WriteDocument(doc, outPath))
	reloaded, err := OpenDocument(outPath)
	require.NoError(t, err)
	assertChainedPathRefsMaterialized(t, reloaded)

	src := filepath.Join("..", "extract", "testdata", "stdlib", "basic")
	res, err := GenerateWithOptions([]string{src}, GenerateOptions{
		Extract:       extract.Options{Engine: "stdlib"},
		BaseFilename:  outPath,
		ExcludeRoutes: []string{"/legacy"},
	})
	require.NoError(t, err)
	assertChainedPathRefsMaterialized(t, res.Document)
}

func TestFilterDocumentPaths_ComponentRefsIntoExcludedPathAndCyclicSchema(t *testing.T) {
	t.Parallel()
	basePath := filepath.Join(t.TempDir(), "base.yaml")
	require.NoError(t, os.WriteFile(basePath, []byte(`
openapi: 3.0.3
info:
  title: component-path-ref-filter
  version: 1.0.0
paths:
  /legacy:
    parameters:
      - name: x-legacy
        in: header
        schema:
          type: string
    get:
      operationId: getLegacy
      responses:
        "200":
          description: cyclic
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Node"
  /keep:
    get:
      operationId: getKeep
      parameters:
        - $ref: "#/components/parameters/LegacyHeader"
      responses:
        "200":
          $ref: "#/components/responses/LegacyOk"
components:
  parameters:
    LegacyHeader:
      $ref: "#/paths/~1legacy/parameters/0"
  responses:
    LegacyOk:
      $ref: "#/paths/~1legacy/get/responses/200"
  schemas:
    Node:
      type: object
      properties:
        child:
          $ref: "#/components/schemas/Node"
`), 0o644))
	doc, err := OpenDocument(basePath)
	require.NoError(t, err)

	exclude, err := compileRoutePatterns([]string{"/legacy"})
	require.NoError(t, err)
	require.True(t, filterDocumentPaths(doc, nil, exclude))
	pruneUnusedSchemas(doc)
	assertComponentPathRefsMaterialized(t, doc)

	outPath := filepath.Join(t.TempDir(), "out.yaml")
	require.NoError(t, WriteDocument(doc, outPath))
	reloaded, err := OpenDocument(outPath)
	require.NoError(t, err)
	assertComponentPathRefsMaterialized(t, reloaded)
}

func TestFilterDocumentPaths_EncodedJSONPointerFragments(t *testing.T) {
	t.Parallel()
	basePath := filepath.Join(t.TempDir(), "base.yaml")
	require.NoError(t, os.WriteFile(basePath, []byte(`
openapi: 3.0.3
info:
  title: encoded-pointer-filter
  version: 1.0.0
paths:
  /legacy:
    get:
      operationId: getLegacy
      responses:
        "200":
          description: legacy ok
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Payload"
  /keep:
    get:
      operationId: getKeep
      responses:
        "200":
          $ref: "#/paths/~1legacy%2Fget%2Fresponses%2F200"
  /keep2:
    get:
      operationId: getKeep2
      responses:
        "200":
          $ref: "#%2Fpaths%2F~1legacy%2Fget%2Fresponses%2F200"
components:
  schemas:
    Payload:
      type: object
      properties:
        id:
          type: string
    Nested:
      $ref: "#/components/schemas/Payload%2Fproperties%2Fid"
    Encoded:
      $ref: "#%2Fcomponents%2Fschemas%2FPayload"
`), 0o644))
	doc, err := OpenDocument(basePath)
	require.NoError(t, err)
	require.Equal(t, "Payload", schemaNameFromRef("#/components/schemas/Payload%2Fproperties%2Fid"))
	require.Equal(t, "Payload", schemaNameFromRef("#%2Fcomponents%2Fschemas%2FPayload"))

	exclude, err := compileRoutePatterns([]string{"/legacy"})
	require.NoError(t, err)
	require.True(t, filterDocumentPaths(doc, nil, exclude))
	pruneUnusedSchemas(doc)

	require.Nil(t, doc.Paths.Value("/legacy"))
	keep := doc.Paths.Value("/keep")
	require.NotNil(t, keep)
	require.NotNil(t, keep.Get)
	require.Empty(t, keep.Get.Responses.Value("200").Ref)
	keep2 := doc.Paths.Value("/keep2")
	require.NotNil(t, keep2)
	require.Empty(t, keep2.Get.Responses.Value("200").Ref)
	require.NotNil(t, doc.Components.Schemas["Payload"])

	outPath := filepath.Join(t.TempDir(), "out.yaml")
	require.NoError(t, WriteDocument(doc, outPath))
	reloaded, err := OpenDocument(outPath)
	require.NoError(t, err)
	require.Nil(t, reloaded.Paths.Value("/legacy"))
	require.Empty(t, reloaded.Paths.Value("/keep").Get.Responses.Value("200").Ref)
	require.Empty(t, reloaded.Paths.Value("/keep2").Get.Responses.Value("200").Ref)
	require.NotNil(t, reloaded.Components.Schemas["Payload"])
}

func TestFilterDocumentPaths_RecursiveSchemaHoistedFromRemovedPath(t *testing.T) {
	t.Parallel()
	basePath := filepath.Join(t.TempDir(), "base.yaml")
	require.NoError(t, os.WriteFile(basePath, []byte(`
openapi: 3.0.3
info:
  title: recursive-schema-filter
  version: 1.0.0
paths:
  /legacy:
    get:
      operationId: getLegacy
      responses:
        "200":
          description: recursive
          content:
            application/json:
              schema:
                type: object
                properties:
                  child:
                    $ref: "#/paths/~1legacy/get/responses/200/content/application~1json/schema"
  /keep:
    get:
      operationId: getKeep
      responses:
        "200":
          $ref: "#/paths/~1legacy/get/responses/200"
`), 0o644))
	doc, err := OpenDocument(basePath)
	require.NoError(t, err)

	exclude, err := compileRoutePatterns([]string{"/legacy"})
	require.NoError(t, err)
	require.True(t, filterDocumentPaths(doc, nil, exclude))
	pruneUnusedSchemas(doc)
	assertRecursiveSchemaHoisted(t, doc)

	outPath := filepath.Join(t.TempDir(), "out.yaml")
	require.NoError(t, WriteDocument(doc, outPath))
	reloaded, err := OpenDocument(outPath)
	require.NoError(t, err)
	assertRecursiveSchemaHoisted(t, reloaded)

	src := filepath.Join("..", "extract", "testdata", "stdlib", "basic")
	res, err := GenerateWithOptions([]string{src}, GenerateOptions{
		Extract:       extract.Options{Engine: "stdlib"},
		BaseFilename:  outPath,
		ExcludeRoutes: []string{"/legacy"},
	})
	require.NoError(t, err)
	assertRecursiveSchemaHoisted(t, res.Document)
}

func TestFilterDocumentPaths_CallbackCycleHoistedFromRemovedPath(t *testing.T) {
	t.Parallel()
	t.Run("direct", func(t *testing.T) {
		t.Parallel()
		assertCallbackCycleHoisted(t, `
openapi: 3.0.3
info:
  title: callback-cycle-filter
  version: 1.0.0
paths:
  /legacy:
    get:
      operationId: getLegacy
      callbacks:
        onSelf:
          '{$url}':
            $ref: "#/paths/~1legacy"
      responses:
        "200":
          description: legacy
  /keep:
    get:
      operationId: getKeep
      callbacks:
        onLegacy:
          '{$url}':
            $ref: "#/paths/~1legacy"
      responses:
        "200":
          description: keep
`)
	})
	t.Run("component", func(t *testing.T) {
		t.Parallel()
		assertCallbackCycleHoisted(t, `
openapi: 3.0.3
info:
  title: callback-cycle-component-filter
  version: 1.0.0
paths:
  /legacy:
    get:
      operationId: getLegacy
      callbacks:
        onSelf:
          $ref: "#/components/callbacks/OnLegacy"
      responses:
        "200":
          description: legacy
  /keep:
    get:
      operationId: getKeep
      callbacks:
        onLegacy:
          $ref: "#/components/callbacks/OnLegacy"
      responses:
        "200":
          description: keep
components:
  callbacks:
    OnLegacy:
      '{$url}':
        $ref: "#/paths/~1legacy"
`)
	})
}

func TestFilterDocumentPaths_HoistedSchemaNamesAreDeterministic(t *testing.T) {
	t.Parallel()
	basePath := filepath.Join(t.TempDir(), "base.yaml")
	require.NoError(t, os.WriteFile(basePath, []byte(`
openapi: 3.0.3
info:
  title: deterministic-hoist
  version: 1.0.0
paths:
  /legacy:
    get:
      operationId: getLegacy
      responses:
        "200":
          description: first
          content:
            application/json:
              schema:
                type: object
                properties:
                  child:
                    $ref: "#/paths/~1legacy/get/responses/200/content/application~1json/schema"
        "201":
          description: second
          content:
            application/json:
              schema:
                type: object
                properties:
                  child:
                    $ref: "#/paths/~1legacy/get/responses/201/content/application~1json/schema"
  /keep:
    get:
      operationId: getKeep
      responses:
        "200":
          $ref: "#/paths/~1legacy/get/responses/200"
        "201":
          $ref: "#/paths/~1legacy/get/responses/201"
`), 0o644))

	exclude, err := compileRoutePatterns([]string{"/legacy"})
	require.NoError(t, err)
	var prev [2]string
	for i := 0; i < 15; i++ {
		doc, err := OpenDocument(basePath)
		require.NoError(t, err)
		require.True(t, filterDocumentPaths(doc, nil, exclude))
		keep := doc.Paths.Value("/keep")
		require.NotNil(t, keep)
		ref200 := keep.Get.Responses.Value("200").Value.Content["application/json"].Schema.Ref
		ref201 := keep.Get.Responses.Value("201").Value.Content["application/json"].Schema.Ref
		if i == 0 {
			require.Equal(t, "#/components/schemas/FilteredSchema1", ref200)
			require.Equal(t, "#/components/schemas/FilteredSchema2", ref201)
			prev = [2]string{ref200, ref201}
			continue
		}
		require.Equal(t, prev[0], ref200)
		require.Equal(t, prev[1], ref201)
	}
}

func TestFilterDocumentPaths_KeepsExternallyOwnedLinkToRemovedOp(t *testing.T) {
	t.Parallel()
	basePath := filepath.Join(t.TempDir(), "base.yaml")
	require.NoError(t, os.WriteFile(basePath, []byte(`
openapi: 3.0.3
info:
  title: external-link-filter
  version: 1.0.0
paths:
  /legacy:
    get:
      operationId: getLegacy
      responses:
        "200":
          description: legacy
  /keep:
    get:
      operationId: getKeep
      responses:
        "200":
          description: keep
          links:
            local:
              operationRef: "#/paths/~1legacy/get"
`), 0o644))
	doc, err := OpenDocument(basePath)
	require.NoError(t, err)

	if doc.Components == nil {
		doc.Components = &openapi3.Components{}
	}
	if doc.Components.Links == nil {
		doc.Components.Links = make(openapi3.Links)
	}
	external := &openapi3.LinkRef{
		Ref:   "https://example.com/openapi.yaml#/components/links/ToLegacy",
		Value: &openapi3.Link{OperationRef: "#/paths/~1legacy/get"},
	}
	doc.Components.Links["External"] = external
	doc.Components.Links["Alias"] = &openapi3.LinkRef{
		Ref:   "#/components/links/External",
		Value: &openapi3.Link{OperationRef: "#/paths/~1legacy/get"},
	}
	keepLinks := doc.Paths.Value("/keep").Get.Responses.Value("200").Value.Links
	if keepLinks == nil {
		keepLinks = make(openapi3.Links)
		doc.Paths.Value("/keep").Get.Responses.Value("200").Value.Links = keepLinks
	}
	keepLinks["external"] = &openapi3.LinkRef{
		Ref:   "https://example.com/openapi.yaml#/components/links/ToLegacy",
		Value: &openapi3.Link{OperationRef: "#/paths/~1legacy/get"},
	}
	keepLinks["alias"] = &openapi3.LinkRef{
		Ref:   "#/components/links/Alias",
		Value: &openapi3.Link{OperationRef: "#/paths/~1legacy/get"},
	}

	exclude, err := compileRoutePatterns([]string{"/legacy"})
	require.NoError(t, err)
	require.True(t, filterDocumentPaths(doc, nil, exclude))

	require.Nil(t, doc.Paths.Value("/legacy"))
	links := doc.Paths.Value("/keep").Get.Responses.Value("200").Value.Links
	require.NotContains(t, links, "local")
	require.Contains(t, links, "external")
	require.Equal(t, "https://example.com/openapi.yaml#/components/links/ToLegacy", links["external"].Ref)
	require.Equal(t, "#/paths/~1legacy/get", links["external"].Value.OperationRef)
	require.Contains(t, links, "alias")
	require.Contains(t, doc.Components.Links, "External")
	require.Contains(t, doc.Components.Links, "Alias")
}

func TestFilterDocumentPaths_DanglingLinksRemoved(t *testing.T) {
	t.Parallel()
	basePath := filepath.Join(t.TempDir(), "base.yaml")
	require.NoError(t, os.WriteFile(basePath, []byte(`
openapi: 3.0.3
info:
  title: dangling-link-filter
  version: 1.0.0
paths:
  /legacy:
    get:
      operationId: getLegacy
      responses:
        "200":
          description: legacy
  /keep:
    get:
      operationId: getKeep
      responses:
        "200":
          description: keep
          links:
            byRef:
              operationRef: "#/paths/~1legacy/get"
            byId:
              operationId: getLegacy
            byComponent:
              $ref: "#/components/links/ToLegacy"
            stay:
              operationId: getKeep
components:
  links:
    ToLegacy:
      operationId: getLegacy
    ToLegacyRef:
      operationRef: "#/paths/~1legacy/get"
    Stay:
      operationId: getKeep
`), 0o644))
	doc, err := OpenDocument(basePath)
	require.NoError(t, err)

	exclude, err := compileRoutePatterns([]string{"/legacy"})
	require.NoError(t, err)
	require.True(t, filterDocumentPaths(doc, nil, exclude))

	require.Nil(t, doc.Paths.Value("/legacy"))
	links := doc.Paths.Value("/keep").Get.Responses.Value("200").Value.Links
	require.NotContains(t, links, "byRef")
	require.NotContains(t, links, "byId")
	require.NotContains(t, links, "byComponent")
	require.Contains(t, links, "stay")
	require.NotContains(t, doc.Components.Links, "ToLegacy")
	require.NotContains(t, doc.Components.Links, "ToLegacyRef")
	require.Contains(t, doc.Components.Links, "Stay")

	outPath := filepath.Join(t.TempDir(), "out.yaml")
	require.NoError(t, WriteDocument(doc, outPath))
	reloaded, err := OpenDocument(outPath)
	require.NoError(t, err)
	relLinks := reloaded.Paths.Value("/keep").Get.Responses.Value("200").Value.Links
	require.NotContains(t, relLinks, "byRef")
	require.NotContains(t, relLinks, "byId")
	require.NotContains(t, relLinks, "byComponent")
	require.Contains(t, relLinks, "stay")
	require.Contains(t, reloaded.Components.Links, "Stay")
}

func TestFilterDocumentPaths_PrunesUnusedSecuritySchemes(t *testing.T) {
	t.Parallel()
	basePath := filepath.Join(t.TempDir(), "base.yaml")
	require.NoError(t, os.WriteFile(basePath, []byte(`
openapi: 3.0.3
info:
  title: security-filter
  version: 1.0.0
paths:
  /legacy:
    get:
      operationId: getLegacy
      security:
        - legacyAuth: []
      responses:
        "200":
          description: legacy
  /keep:
    get:
      operationId: getKeep
      security:
        - keepAuth: []
      responses:
        "200":
          description: keep
components:
  securitySchemes:
    keepAuth:
      type: http
      scheme: bearer
    legacyAuth:
      type: apiKey
      in: header
      name: X-Legacy
    unusedAuth:
      type: apiKey
      in: query
      name: k
`), 0o644))
	doc, err := OpenDocument(basePath)
	require.NoError(t, err)

	exclude, err := compileRoutePatterns([]string{"/legacy"})
	require.NoError(t, err)
	require.True(t, filterDocumentPaths(doc, nil, exclude))
	pruneUnusedSchemas(doc)
	require.Contains(t, doc.Components.SecuritySchemes, "keepAuth")
	require.NotContains(t, doc.Components.SecuritySchemes, "legacyAuth")
	require.NotContains(t, doc.Components.SecuritySchemes, "unusedAuth")
}

func assertCallbackCycleHoisted(t *testing.T, spec string) {
	t.Helper()
	basePath := filepath.Join(t.TempDir(), "base.yaml")
	require.NoError(t, os.WriteFile(basePath, []byte(spec), 0o644))
	doc, err := OpenDocument(basePath)
	require.NoError(t, err)

	exclude, err := compileRoutePatterns([]string{"/legacy"})
	require.NoError(t, err)
	require.True(t, filterDocumentPaths(doc, nil, exclude))
	assertCallbackCycleBroken(t, doc)

	outPath := filepath.Join(t.TempDir(), "out.yaml")
	require.NoError(t, WriteDocument(doc, outPath))
	reloaded, err := OpenDocument(outPath)
	require.NoError(t, err)
	assertCallbackCycleBroken(t, reloaded)
}

func assertCallbackCycleBroken(t *testing.T, doc *openapi3.T) {
	t.Helper()
	require.Nil(t, doc.Paths.Value("/legacy"))
	keep := doc.Paths.Value("/keep")
	require.NotNil(t, keep)
	require.NotNil(t, keep.Get)
	onLegacy := keep.Get.Callbacks["onLegacy"]
	require.NotNil(t, onLegacy)
	require.NotNil(t, onLegacy.Value)

	var closing *openapi3.CallbackRef
	item := onLegacy.Value.Value("{$url}")
	if item != nil && item.Get != nil {
		closing = item.Get.Callbacks["onSelf"]
	}
	if closing == nil {
		closing = onLegacy
	}
	require.NotNil(t, closing)
	require.True(t, strings.HasPrefix(closing.Ref, "#/components/callbacks/"))
	name := strings.TrimPrefix(closing.Ref, "#/components/callbacks/")
	require.NotEmpty(t, name)
	require.NotNil(t, doc.Components)
	hoisted := doc.Components.Callbacks[name]
	require.NotNil(t, hoisted)
	require.Empty(t, hoisted.Ref)
	require.NotNil(t, hoisted.Value)
	require.NotNil(t, hoisted.Value.Value("{$url}"))
}

func assertRecursiveSchemaHoisted(t *testing.T, doc *openapi3.T) {
	t.Helper()
	require.Nil(t, doc.Paths.Value("/legacy"))
	keep := doc.Paths.Value("/keep")
	require.NotNil(t, keep)
	require.NotNil(t, keep.Get)
	resp := keep.Get.Responses.Value("200")
	require.NotNil(t, resp)
	require.Empty(t, resp.Ref)
	require.NotNil(t, resp.Value)
	schema := resp.Value.Content["application/json"].Schema
	require.NotNil(t, schema)
	require.True(t, strings.HasPrefix(schema.Ref, "#/components/schemas/"))
	name := schemaNameFromRef(schema.Ref)
	require.NotEmpty(t, name)
	require.NotNil(t, doc.Components.Schemas[name])
	hoisted := doc.Components.Schemas[name]
	require.Empty(t, hoisted.Ref)
	require.NotNil(t, hoisted.Value)
	child := hoisted.Value.Properties["child"]
	require.NotNil(t, child)
	require.Equal(t, schema.Ref, child.Ref)
}

func assertResponseRefMaterialized(t *testing.T, doc *openapi3.T) {
	t.Helper()
	require.Nil(t, doc.Paths.Value("/legacy"))
	keep := doc.Paths.Value("/keep")
	require.NotNil(t, keep)
	require.NotNil(t, keep.Get)
	resp := keep.Get.Responses.Value("200")
	require.NotNil(t, resp)
	require.Empty(t, resp.Ref)
	require.NotNil(t, resp.Value)
	require.NotNil(t, resp.Value.Description)
	require.Equal(t, "legacy ok", *resp.Value.Description)
	require.NotNil(t, resp.Value.Content["application/json"])
	require.NotNil(t, resp.Value.Content["application/json"].Schema)
}

func assertChainedPathRefsMaterialized(t *testing.T, doc *openapi3.T) {
	t.Helper()
	require.Nil(t, doc.Paths.Value("/legacy"))
	keep := doc.Paths.Value("/keep")
	require.NotNil(t, keep)
	require.NotNil(t, keep.Get)
	resp := keep.Get.Responses.Value("200")
	require.NotNil(t, resp)
	require.Empty(t, resp.Ref)
	require.NotNil(t, resp.Value)
	require.NotNil(t, resp.Value.Content["application/json"])
	schema := resp.Value.Content["application/json"].Schema
	require.NotNil(t, schema)
	require.Equal(t, "#/components/schemas/Payload", schema.Ref)
	require.NotNil(t, doc.Components)
	require.NotNil(t, doc.Components.Schemas["Payload"])
}

func assertComponentPathRefsMaterialized(t *testing.T, doc *openapi3.T) {
	t.Helper()
	require.Nil(t, doc.Paths.Value("/legacy"))
	require.NotNil(t, doc.Components)
	param := doc.Components.Parameters["LegacyHeader"]
	require.NotNil(t, param)
	require.Empty(t, param.Ref)
	require.NotNil(t, param.Value)
	require.Equal(t, "x-legacy", param.Value.Name)
	resp := doc.Components.Responses["LegacyOk"]
	require.NotNil(t, resp)
	require.Empty(t, resp.Ref)
	require.NotNil(t, resp.Value)
	require.NotNil(t, resp.Value.Content["application/json"])
	schema := resp.Value.Content["application/json"].Schema
	require.NotNil(t, schema)
	require.Equal(t, "#/components/schemas/Node", schema.Ref)
	require.NotNil(t, doc.Components.Schemas["Node"])
	keep := doc.Paths.Value("/keep")
	require.NotNil(t, keep)
	require.NotNil(t, keep.Get)
	require.Equal(t, "#/components/parameters/LegacyHeader", keep.Get.Parameters[0].Ref)
	require.Equal(t, "#/components/responses/LegacyOk", keep.Get.Responses.Value("200").Ref)
}

func attachLegacyCallback(t *testing.T, doc *openapi3.T) {
	t.Helper()
	home := doc.Paths.Find("/home")
	require.NotNil(t, home)
	require.NotNil(t, home.Get)
	desc := "OK"
	legacy := &openapi3.PathItem{
		Get: &openapi3.Operation{
			OperationID: "getLegacy",
			Responses:   openapi3.NewResponses(),
		},
	}
	legacy.Get.Responses.Set("200", &openapi3.ResponseRef{
		Value: &openapi3.Response{Description: &desc},
	})
	doc.Paths.Set("/legacy", legacy)
	home.Get.Callbacks = openapi3.Callbacks{
		"onLegacy": {Value: openapi3.NewCallback(openapi3.WithCallback("{$url}", &openapi3.PathItem{
			Ref: "#/paths/~1legacy",
		}))},
	}
}

func assertLegacyCallbackMaterialized(t *testing.T, doc *openapi3.T) {
	t.Helper()
	require.Nil(t, doc.Paths.Value("/legacy"))
	home := doc.Paths.Find("/home")
	require.NotNil(t, home)
	require.NotNil(t, home.Get)
	require.NotNil(t, home.Get.Callbacks["onLegacy"])
	cbItem := home.Get.Callbacks["onLegacy"].Value.Value("{$url}")
	require.NotNil(t, cbItem)
	require.Empty(t, cbItem.Ref)
	require.NotNil(t, cbItem.Get)
	require.Equal(t, "getLegacy", cbItem.Get.OperationID)
}

func assertAliasMethodFiltered(t *testing.T, doc *openapi3.T) {
	t.Helper()
	alias := doc.Paths.Value("/alias")
	require.NotNil(t, alias)
	require.Empty(t, alias.Ref)
	require.NotNil(t, alias.Get)
	require.Nil(t, alias.Delete)
	keep := doc.Paths.Value("/keep")
	require.NotNil(t, keep)
	require.NotNil(t, keep.Get)
	require.NotNil(t, keep.Delete)
}

func writeFParamMixedSource(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/fparam\n\ngo 1.22\n"), 0o644))
	src := `package main

import "net/http"

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /f/{fileID}", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("POST /f/{key}", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	http.ListenAndServe(":8080", mux)
}
`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "main.go"), []byte(src), 0o644))
	return dir
}

func writeFParamSource(t *testing.T, param string, methods ...string) string {
	t.Helper()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/fparam\n\ngo 1.22\n"), 0o644))
	var b strings.Builder
	b.WriteString("package main\n\nimport \"net/http\"\n\nfunc main() {\n\tmux := http.NewServeMux()\n")
	for _, method := range methods {
		pattern := method + " /f/{" + param + "}"
		b.WriteString("\tmux.HandleFunc(\"" + pattern + "\", func(w http.ResponseWriter, r *http.Request) {\n\t\tw.WriteHeader(http.StatusOK)\n\t})\n")
	}
	b.WriteString("\thttp.ListenAndServe(\":8080\", mux)\n}\n")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "main.go"), []byte(b.String()), 0o644))
	return dir
}

func writeFParamBase(t *testing.T) string {
	t.Helper()
	const yaml = `openapi: 3.0.3
info:
  title: f
  version: 1.0.0
paths:
  /f/{id}:
    get:
      operationId: getF
      summary: base get
      parameters:
        - name: id
          in: path
          required: true
          schema:
            type: string
      responses:
        "200":
          description: OK
`
	path := filepath.Join(t.TempDir(), "base.yaml")
	require.NoError(t, os.WriteFile(path, []byte(yaml), 0o644))
	return path
}

func writeFilesIDSource(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/filesid\n\ngo 1.22\n"), 0o644))
	src := `package main

import "net/http"

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /files/{id}", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	http.ListenAndServe(":8080", mux)
}
`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "main.go"), []byte(src), 0o644))
	return dir
}

func writeFilesRekeyBase(t *testing.T, src, getSummary string) string {
	t.Helper()
	unlimited, err := GenerateWithOptions([]string{src}, GenerateOptions{
		Extract: extract.Options{Engine: "stdlib"},
	})
	require.NoError(t, err)
	doc := unlimited.Document
	item := doc.Paths.Find("/files/{id}")
	require.NotNil(t, item)
	require.NotNil(t, item.Get)
	item.Get.Summary = getSummary
	for _, p := range item.Get.Parameters {
		if p != nil && p.Value != nil && p.Value.Name == "id" {
			p.Value.Name = "fileID"
		}
	}
	desc := "OK"
	item.Patch = &openapi3.Operation{
		OperationID: "patchFilesFileID",
		Parameters: openapi3.Parameters{
			{
				Value: &openapi3.Parameter{
					Name:     "fileID",
					In:       openapi3.ParameterInPath,
					Required: true,
					Schema:   &openapi3.SchemaRef{Value: openapi3.NewStringSchema()},
				},
			},
		},
		Responses: openapi3.NewResponses(),
	}
	item.Patch.Responses.Set("200", &openapi3.ResponseRef{
		Value: &openapi3.Response{Description: &desc},
	})
	doc.Paths.Delete("/files/{id}")
	doc.Paths.Set("/files/{fileID}", item)

	path := filepath.Join(t.TempDir(), "base.yaml")
	require.NoError(t, WriteDocument(doc, path))
	return path
}

func writeMergeFilterBase(t *testing.T) string {
	t.Helper()
	unlimited, err := GenerateWithOptions([]string{filepath.Join("..", "extract", "testdata", "stdlib", "basic")}, GenerateOptions{
		Extract: extract.Options{Engine: "stdlib"},
	})
	require.NoError(t, err)
	doc := unlimited.Document
	users := doc.Paths.Find("/users/{id}")
	require.NotNil(t, users)
	require.NotNil(t, users.Get)
	users.Get.Summary = "Kept summary"
	users.Get.Description = "Kept description"

	desc := "OK"
	doc.Paths.Set("/legacy", &openapi3.PathItem{
		Get: &openapi3.Operation{
			OperationID: "getLegacy",
			Summary:     "Base only",
			Responses:   openapi3.NewResponses(),
		},
	})
	doc.Paths.Value("/legacy").Get.Responses.Set("200", &openapi3.ResponseRef{
		Value: &openapi3.Response{
			Description: &desc,
			Content: openapi3.Content{
				"application/json": &openapi3.MediaType{
					Schema: &openapi3.SchemaRef{Ref: "#/components/schemas/Legacy"},
				},
			},
		},
	})
	if doc.Components == nil {
		doc.Components = &openapi3.Components{}
	}
	if doc.Components.Schemas == nil {
		doc.Components.Schemas = make(openapi3.Schemas)
	}
	doc.Components.Schemas["Legacy"] = &openapi3.SchemaRef{Value: openapi3.NewObjectSchema()}

	path := filepath.Join(t.TempDir(), "base.yaml")
	require.NoError(t, WriteDocument(doc, path))
	return path
}

func filterBodyRoute(method, path, schema string) extract.Route {
	return extract.Route{
		Method: method,
		Path:   path,
		Responses: []extract.Response{{
			Status:      http.StatusOK,
			Description: "OK",
			Body: &extract.Body{
				ContentType: "application/json",
				Schema:      &extract.Schema{Ref: schema},
			},
		}},
	}
}

func routeFilterCountOperations(doc *openapi3.T) int {
	if doc == nil || doc.Paths == nil {
		return 0
	}
	n := 0
	for _, item := range doc.Paths.Map() {
		n += len(item.Operations())
	}
	return n
}
