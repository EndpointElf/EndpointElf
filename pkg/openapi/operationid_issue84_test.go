package openapi

import (
	"context"
	"math/rand"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/getkin/kin-openapi/openapi3"
	"github.com/stretchr/testify/require"
)

func TestGenerate_Issue84TrailingSlashOperationIDs(t *testing.T) {
	dir := writeStdlibModule(t, `package main

import "net/http"

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/acl/auth-method", handle)
	mux.HandleFunc("POST /v1/acl/auth-method/", handle)
}

func handle(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}
`)
	doc, err := Generate([]string{dir}, extract.Options{Engine: "stdlib"}, "")
	require.NoError(t, err)
	require.NotNil(t, doc.Paths.Find("/v1/acl/auth-method"))
	require.NotNil(t, doc.Paths.Find("/v1/acl/auth-method/"))
	require.Equal(t, "postV1AclAuthMethod", doc.Paths.Find("/v1/acl/auth-method").Post.OperationID)
	require.Equal(t, "postV1AclAuthMethodSlash", doc.Paths.Find("/v1/acl/auth-method/").Post.OperationID)
	require.NoError(t, doc.Validate(context.Background()))
}

func TestGenerate_Issue84TrailingSlashChainedCollision(t *testing.T) {
	dir := writeStdlibModule(t, `package main

import "net/http"

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/acl/auth-method", handle)
	mux.HandleFunc("POST /v1/acl/auth-method/", handle)
	mux.HandleFunc("POST /v1/acl/auth-method/slash", handle)
	mux.HandleFunc("POST /v1/acl/auth-method-2", handle)
}

func handle(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}
`)
	doc, err := Generate([]string{dir}, extract.Options{Engine: "stdlib"}, "")
	require.NoError(t, err)
	ids := operationIDsByEndpoint(doc)
	require.Equal(t, "postV1AclAuthMethod", ids["POST /v1/acl/auth-method"])
	require.Equal(t, "postV1AclAuthMethod2", ids["POST /v1/acl/auth-method-2"])
	require.Equal(t, "postV1AclAuthMethodSlash", ids["POST /v1/acl/auth-method/slash"])
	// Slash and numeric-2 are original ids of other ops, so the trailing-slash
	// duplicate takes the next free numeric suffix.
	require.Equal(t, "postV1AclAuthMethod3", ids["POST /v1/acl/auth-method/"])
	requireUniqueNonEmptyIDs(t, doc)
	require.NoError(t, doc.Validate(context.Background()))
}

func TestFromSpec_PunctuationAndParameterCollisions(t *testing.T) {
	idParam := extract.Param{Name: "id", In: extract.InPath, Required: true, Schema: &extract.Schema{Type: "string"}}
	doc := FromSpec(&extract.Spec{
		Title:   "collide",
		Version: "1.0.0",
		Routes: []extract.Route{
			{Method: http.MethodGet, Path: "/v1/foo-bar"},
			{Method: http.MethodGet, Path: "/v1/foo_bar"},
			{Method: http.MethodGet, Path: "/v1/foo/bar"},
			{Method: http.MethodGet, Path: "/items/{id}", Params: []extract.Param{idParam}},
			{Method: http.MethodGet, Path: "/items/id"},
		},
	})
	ids := operationIDsByEndpoint(doc)
	// foo-bar sorts before foo/bar; both sanitize to getV1FooBar.
	// foo_bar sanitizes to getV1Foobar (underscore is not a word break).
	require.Equal(t, "getV1FooBar", ids["GET /v1/foo-bar"])
	require.Equal(t, "getV1FooBar2", ids["GET /v1/foo/bar"])
	require.Equal(t, "getV1Foobar", ids["GET /v1/foo_bar"])
	// /items/id sorts before /items/{id}; both sanitize to getItemsId.
	require.Equal(t, "getItemsId", ids["GET /items/id"])
	require.Equal(t, "getItemsId2", ids["GET /items/{id}"])
	requireUniqueNonEmptyIDs(t, doc)
	require.NoError(t, doc.Validate(context.Background()))
}

func TestFromSpec_RootAndMultipleTrailingSlashes(t *testing.T) {
	doc := FromSpec(&extract.Spec{
		Title:   "root",
		Version: "1.0.0",
		Routes: []extract.Route{
			{Method: http.MethodGet, Path: "/"},
			{Method: http.MethodGet, Path: "/health"},
			{Method: http.MethodPost, Path: "/foo"},
			{Method: http.MethodPost, Path: "/foo/"},
			{Method: http.MethodPost, Path: "/foo//"},
			{Method: http.MethodGet, Path: "//"},
		},
	})
	ids := operationIDsByEndpoint(doc)
	require.Equal(t, "get", ids["GET /"], "root path keeps get, not getSlash")
	require.Equal(t, "getHealth", ids["GET /health"])
	require.Equal(t, "postFoo", ids["POST /foo"])
	require.Equal(t, "postFooSlash", ids["POST /foo/"])
	require.Equal(t, "postFooSlashSlash", ids["POST /foo//"])
	// "//" is not the root; GET // collides with GET / ("get") and tries SlashSlash.
	require.Equal(t, "getSlashSlash", ids["GET //"])
	requireUniqueNonEmptyIDs(t, doc)
	require.NoError(t, doc.Validate(context.Background()))
}

func TestFromSpec_NamedRouteCollision(t *testing.T) {
	doc := FromSpec(&extract.Spec{
		Title:   "named",
		Version: "1.0.0",
		Routes: []extract.Route{
			{Method: http.MethodGet, Path: "/a", Name: "shared"},
			{Method: http.MethodPost, Path: "/b", Name: "shared"},
		},
	})
	ids := operationIDsByEndpoint(doc)
	require.Equal(t, "shared", ids["GET /a"])
	require.Equal(t, "shared2", ids["POST /b"])
	requireUniqueNonEmptyIDs(t, doc)
	require.NoError(t, doc.Validate(context.Background()))
}

func TestFromSpec_OperationIDsDeterministicAcrossShuffles(t *testing.T) {
	routes := []extract.Route{
		{Method: http.MethodPost, Path: "/v1/acl/auth-method"},
		{Method: http.MethodPost, Path: "/v1/acl/auth-method/"},
		{Method: http.MethodPost, Path: "/v1/acl/auth-method/slash"},
		{Method: http.MethodPost, Path: "/v1/acl/auth-method-2"},
		{Method: http.MethodGet, Path: "/v1/foo-bar"},
		{Method: http.MethodGet, Path: "/v1/foo_bar"},
		{Method: http.MethodGet, Path: "/v1/foo/bar"},
		{Method: http.MethodGet, Path: "/"},
		{Method: http.MethodGet, Path: "/items/{id}"},
		{Method: http.MethodGet, Path: "/items/id"},
		{Method: http.MethodGet, Path: "/z", Name: "get"},
	}
	first := operationIDsByEndpoint(FromSpec(&extract.Spec{Title: "d", Version: "1", Routes: routes}))
	rng := rand.New(rand.NewSource(42))
	for i := 0; i < 50; i++ {
		shuffled := append([]extract.Route(nil), routes...)
		rng.Shuffle(len(shuffled), func(a, b int) {
			shuffled[a], shuffled[b] = shuffled[b], shuffled[a]
		})
		got := operationIDsByEndpoint(FromSpec(&extract.Spec{Title: "d", Version: "1", Routes: shuffled}))
		require.Equal(t, first, got, "iteration %d", i)
	}
}

func TestGenerate_Issue84DeterministicHandleFuncOrder(t *testing.T) {
	srcs := []string{
		`package main
import "net/http"
func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/acl/auth-method", handle)
	mux.HandleFunc("POST /v1/acl/auth-method/", handle)
}
func handle(http.ResponseWriter, *http.Request) {}
`,
		`package main
import "net/http"
func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/acl/auth-method/", handle)
	mux.HandleFunc("POST /v1/acl/auth-method", handle)
}
func handle(http.ResponseWriter, *http.Request) {}
`,
	}
	var first map[string]string
	for i, src := range srcs {
		dir := writeStdlibModule(t, src)
		doc, err := Generate([]string{dir}, extract.Options{Engine: "stdlib"}, "")
		require.NoError(t, err)
		got := operationIDsByEndpoint(doc)
		if i == 0 {
			first = got
			continue
		}
		require.Equal(t, first, got)
	}
}

func TestMergePreserving_DoesNotMutateBaseOnlyPath(t *testing.T) {
	base := issue84Doc(map[string]*openapi3.PathItem{
		"/legacy": {Get: issue84Op("getHealth")},
	})
	generated := issue84Doc(map[string]*openapi3.PathItem{
		"/health": {Get: issue84Op("getHealth")},
	})
	baseGet := base.Paths.Value("/legacy").Get
	genGet := generated.Paths.Value("/health").Get

	merged := MergePreserving(base, generated)

	require.Equal(t, "getHealth", baseGet.OperationID)
	require.Equal(t, "getHealth", genGet.OperationID)
	require.Same(t, baseGet, base.Paths.Value("/legacy").Get)
	require.Same(t, genGet, generated.Paths.Value("/health").Get)
	require.Equal(t, "getHealth", merged.Paths.Value("/health").Get.OperationID)
	require.Equal(t, "getHealth2", merged.Paths.Value("/legacy").Get.OperationID)
	require.NotSame(t, baseGet, merged.Paths.Value("/legacy").Get)
	require.NoError(t, merged.Validate(context.Background()))
}

func TestMergePreserving_DoesNotMutateBaseOnlyMethodOnSharedPath(t *testing.T) {
	base := issue84Doc(map[string]*openapi3.PathItem{
		"/items": {
			Get:    issue84Op("getItems"),
			Delete: issue84Op("dup"),
		},
	})
	generated := issue84Doc(map[string]*openapi3.PathItem{
		"/aaa":   {Post: issue84Op("dup")},
		"/items": {Get: issue84Op("getItems")},
	})
	baseDel := base.Paths.Value("/items").Delete
	genPost := generated.Paths.Value("/aaa").Post

	merged := MergePreserving(base, generated)

	require.Equal(t, "dup", baseDel.OperationID)
	require.Equal(t, "dup", genPost.OperationID)
	require.Same(t, baseDel, base.Paths.Value("/items").Delete)
	require.Same(t, genPost, generated.Paths.Value("/aaa").Post)
	require.Equal(t, "dup", merged.Paths.Value("/aaa").Post.OperationID)
	require.Equal(t, "dup2", merged.Paths.Value("/items").Delete.OperationID)
	require.NotSame(t, baseDel, merged.Paths.Value("/items").Delete)
	require.NoError(t, merged.Validate(context.Background()))
}

func TestMergePreserving_ShortcutsDoNotMutateInputs(t *testing.T) {
	colliding := issue84Doc(map[string]*openapi3.PathItem{
		"/v1/foo":  {Post: issue84Op("postV1Foo")},
		"/v1/foo/": {Post: issue84Op("postV1Foo")},
	})
	baseIDs := operationIDsByEndpoint(colliding)
	basePost := colliding.Paths.Value("/v1/foo").Post
	baseSlash := colliding.Paths.Value("/v1/foo/").Post

	fromBase := MergePreserving(colliding, nil)
	require.Equal(t, baseIDs, operationIDsByEndpoint(colliding))
	require.Same(t, basePost, colliding.Paths.Value("/v1/foo").Post)
	require.Same(t, baseSlash, colliding.Paths.Value("/v1/foo/").Post)
	require.Equal(t, "postV1Foo", fromBase.Paths.Value("/v1/foo").Post.OperationID)
	require.Equal(t, "postV1FooSlash", fromBase.Paths.Value("/v1/foo/").Post.OperationID)
	require.NotSame(t, colliding, fromBase)
	require.NoError(t, fromBase.Validate(context.Background()))

	generated := issue84Doc(map[string]*openapi3.PathItem{
		"/v1/foo":  {Post: issue84Op("postV1Foo")},
		"/v1/foo/": {Post: issue84Op("postV1Foo")},
	})
	genIDs := operationIDsByEndpoint(generated)
	fromGen := MergePreserving(nil, generated)
	require.Equal(t, genIDs, operationIDsByEndpoint(generated))
	require.Equal(t, "postV1Foo", fromGen.Paths.Value("/v1/foo").Post.OperationID)
	require.Equal(t, "postV1FooSlash", fromGen.Paths.Value("/v1/foo/").Post.OperationID)
	require.NotSame(t, generated, fromGen)
	require.NoError(t, fromGen.Validate(context.Background()))
}

func TestMergePreserving_GeneratedCollidesWithBaseOperationID(t *testing.T) {
	generated := FromSpec(&extract.Spec{
		Title:   "gen",
		Version: "1.0.0",
		Routes: []extract.Route{
			{Method: http.MethodPost, Path: "/v1/acl/auth-method"},
		},
	})
	base := FromSpec(&extract.Spec{
		Title:   "base",
		Version: "1.0.0",
		Routes: []extract.Route{
			{Method: http.MethodPost, Path: "/legacy"},
		},
	})
	base.Paths.Find("/legacy").Post.OperationID = "postV1AclAuthMethod"

	merged := MergePreserving(base, generated)
	ids := operationIDsByEndpoint(merged)
	// /legacy sorts before /v1/... so the base-authored id is kept; generated
	// takes a numeric suffix. Priority is path/method regardless of origin.
	require.Equal(t, "postV1AclAuthMethod", ids["POST /legacy"])
	require.Equal(t, "postV1AclAuthMethod2", ids["POST /v1/acl/auth-method"])
	requireUniqueNonEmptyIDs(t, merged)
	require.NoError(t, merged.Validate(context.Background()))
}

func TestMergePreserving_TrailingSlashAfterMerge(t *testing.T) {
	generated := FromSpec(&extract.Spec{
		Title:   "gen",
		Version: "1.0.0",
		Routes: []extract.Route{
			{Method: http.MethodPost, Path: "/v1/acl/auth-method"},
			{Method: http.MethodPost, Path: "/v1/acl/auth-method/"},
		},
	})
	base := FromSpec(&extract.Spec{
		Title:   "base",
		Version: "1.0.0",
		Routes: []extract.Route{
			{Method: http.MethodGet, Path: "/health"},
		},
	})
	merged := MergePreserving(base, generated)
	ids := operationIDsByEndpoint(merged)
	require.Equal(t, "getHealth", ids["GET /health"])
	require.Equal(t, "postV1AclAuthMethod", ids["POST /v1/acl/auth-method"])
	require.Equal(t, "postV1AclAuthMethodSlash", ids["POST /v1/acl/auth-method/"])
	requireUniqueNonEmptyIDs(t, merged)
	require.NoError(t, merged.Validate(context.Background()))
}

func TestGenerateWithOptions_OpenAPI31KeepsUniqueOperationIDs(t *testing.T) {
	dir := writeStdlibModule(t, `package main

import "net/http"

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/acl/auth-method", handle)
	mux.HandleFunc("POST /v1/acl/auth-method/", handle)
}

func handle(http.ResponseWriter, *http.Request) {}
`)
	res, err := GenerateWithOptions([]string{dir}, GenerateOptions{
		Extract:        extract.Options{Engine: "stdlib"},
		OpenAPIVersion: "3.1.1",
	})
	require.NoError(t, err)
	require.Equal(t, Version311, res.Document.OpenAPI)
	require.Equal(t, "postV1AclAuthMethod", res.Document.Paths.Find("/v1/acl/auth-method").Post.OperationID)
	require.Equal(t, "postV1AclAuthMethodSlash", res.Document.Paths.Find("/v1/acl/auth-method/").Post.OperationID)
	require.NoError(t, res.Document.Validate(context.Background()))
}

func TestFromSpecWithOptions_CappedBranchUniqueifies(t *testing.T) {
	spec := &extract.Spec{
		Title:   "cap",
		Version: "1.0.0",
		Routes: []extract.Route{
			{Method: http.MethodPost, Path: "/v1/acl/auth-method"},
			{Method: http.MethodPost, Path: "/v1/acl/auth-method/"},
			{Method: http.MethodGet, Path: "/z"},
		},
	}
	res := FromSpecWithOptions(spec, 2)
	require.True(t, res.Truncated)
	require.Equal(t, 2, res.EmittedOperations)
	ids := operationIDsByEndpoint(res.Document)
	require.Equal(t, "postV1AclAuthMethod", ids["POST /v1/acl/auth-method"])
	require.Equal(t, "postV1AclAuthMethodSlash", ids["POST /v1/acl/auth-method/"])
	require.NotContains(t, ids, "GET /z")
	require.NoError(t, res.Document.Validate(context.Background()))
}

func TestEnsureUniqueOperationIDs_ConstructedDocument(t *testing.T) {
	desc := "OK"
	ok := func() *openapi3.Responses {
		return openapi3.NewResponses(
			openapi3.WithStatus(http.StatusOK, &openapi3.ResponseRef{
				Value: &openapi3.Response{Description: &desc},
			}),
		)
	}
	doc := &openapi3.T{
		OpenAPI: Version303,
		Info:    &openapi3.Info{Title: "constructed", Version: "1.0.0"},
		Paths:   openapi3.NewPaths(),
	}
	doc.Paths.Set("/v1/acl/auth-method", &openapi3.PathItem{
		Post: &openapi3.Operation{OperationID: "postV1AclAuthMethod", Responses: ok()},
	})
	doc.Paths.Set("/v1/acl/auth-method/", &openapi3.PathItem{
		Post: &openapi3.Operation{OperationID: "postV1AclAuthMethod", Responses: ok()},
	})
	doc.Paths.Set("/v1/acl/auth-method/slash", &openapi3.PathItem{
		Post: &openapi3.Operation{OperationID: "postV1AclAuthMethodSlash", Responses: ok()},
	})
	doc.Paths.Set("/keep", &openapi3.PathItem{
		Get: &openapi3.Operation{OperationID: "uniqueKeep", Responses: ok()},
	})
	doc.Paths.Set("/empty-a", &openapi3.PathItem{
		Get: &openapi3.Operation{OperationID: "", Responses: ok()},
	})
	doc.Paths.Set("/empty-b", &openapi3.PathItem{
		Get: &openapi3.Operation{OperationID: "", Responses: ok()},
	})
	doc.Paths.Set("/", &openapi3.PathItem{
		Get: &openapi3.Operation{OperationID: "get", Responses: ok()},
	})

	ensureUniqueOperationIDs(doc)

	ids := operationIDsByEndpoint(doc)
	require.Equal(t, "postV1AclAuthMethod", ids["POST /v1/acl/auth-method"])
	require.Equal(t, "postV1AclAuthMethod2", ids["POST /v1/acl/auth-method/"])
	require.Equal(t, "postV1AclAuthMethodSlash", ids["POST /v1/acl/auth-method/slash"])
	require.Equal(t, "uniqueKeep", ids["GET /keep"])
	require.Equal(t, "", ids["GET /empty-a"])
	require.Equal(t, "", ids["GET /empty-b"])
	require.Equal(t, "get", ids["GET /"])
	requireUniqueNonEmptyIDs(t, doc)
	require.NoError(t, doc.Validate(context.Background()))

	snapshot := operationIDsByEndpoint(doc)
	slashItem := doc.Paths.Value("/v1/acl/auth-method/")
	ensureUniqueOperationIDs(doc)
	require.Equal(t, snapshot, operationIDsByEndpoint(doc), "second pass must be a no-op")
	require.Same(t, slashItem, doc.Paths.Value("/v1/acl/auth-method/"), "idempotent pass must not replace PathItems")
}

func TestEnsureUniqueOperationIDs_SlashSuffixIdempotent(t *testing.T) {
	doc := issue84Doc(map[string]*openapi3.PathItem{
		"/foo":  {Post: issue84Op("postFoo")},
		"/foo/": {Post: issue84Op("postFoo")},
	})
	ensureUniqueOperationIDs(doc)
	require.Equal(t, "postFoo", doc.Paths.Value("/foo").Post.OperationID)
	require.Equal(t, "postFooSlash", doc.Paths.Value("/foo/").Post.OperationID)
	item := doc.Paths.Value("/foo/")
	ensureUniqueOperationIDs(doc)
	require.Equal(t, "postFoo", doc.Paths.Value("/foo").Post.OperationID)
	require.Equal(t, "postFooSlash", doc.Paths.Value("/foo/").Post.OperationID)
	require.Same(t, item, doc.Paths.Value("/foo/"))
}

func TestEnsureUniqueOperationIDs_NilAndEmpty(t *testing.T) {
	require.NotPanics(t, func() { ensureUniqueOperationIDs(nil) })
	require.NotPanics(t, func() { ensureUniqueOperationIDs(&openapi3.T{}) })
	require.NotPanics(t, func() {
		ensureUniqueOperationIDs(&openapi3.T{Paths: openapi3.NewPaths()})
	})

	doc := &openapi3.T{Paths: openapi3.NewPaths()}
	doc.Paths.Set("", &openapi3.PathItem{
		Get: &openapi3.Operation{OperationID: "get"},
	})
	doc.Paths.Set("/", &openapi3.PathItem{
		Get: &openapi3.Operation{OperationID: "get"},
	})
	require.NotPanics(t, func() { ensureUniqueOperationIDs(doc) })
	require.Equal(t, "get", doc.Paths.Value("").Get.OperationID)
	require.Equal(t, "get2", doc.Paths.Value("/").Get.OperationID)
}

func TestEnsureUniqueOperationIDs_PreservesUniques(t *testing.T) {
	desc := "OK"
	doc := &openapi3.T{
		OpenAPI: Version303,
		Info:    &openapi3.Info{Title: "ok", Version: "1"},
		Paths:   openapi3.NewPaths(),
	}
	doc.Paths.Set("/a", &openapi3.PathItem{
		Get: &openapi3.Operation{
			OperationID: "getA",
			Responses: openapi3.NewResponses(
				openapi3.WithStatus(http.StatusOK, &openapi3.ResponseRef{
					Value: &openapi3.Response{Description: &desc},
				}),
			),
		},
	})
	doc.Paths.Set("/b", &openapi3.PathItem{
		Post: &openapi3.Operation{
			OperationID: "postB",
			Responses: openapi3.NewResponses(
				openapi3.WithStatus(http.StatusOK, &openapi3.ResponseRef{
					Value: &openapi3.Response{Description: &desc},
				}),
			),
		},
	})
	ensureUniqueOperationIDs(doc)
	require.Equal(t, "getA", doc.Paths.Find("/a").Get.OperationID)
	require.Equal(t, "postB", doc.Paths.Find("/b").Post.OperationID)
}

func issue84Op(id string) *openapi3.Operation {
	desc := "OK"
	return &openapi3.Operation{
		OperationID: id,
		Responses: openapi3.NewResponses(
			openapi3.WithStatus(http.StatusOK, &openapi3.ResponseRef{
				Value: &openapi3.Response{Description: &desc},
			}),
		),
	}
}

func issue84Doc(paths map[string]*openapi3.PathItem) *openapi3.T {
	doc := &openapi3.T{
		OpenAPI: Version303,
		Info:    &openapi3.Info{Title: "issue84", Version: "1.0.0"},
		Paths:   openapi3.NewPaths(),
	}
	for path, item := range paths {
		doc.Paths.Set(path, item)
	}
	return doc
}

func writeStdlibModule(t *testing.T, main string) string {
	t.Helper()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/app\n\ngo 1.22\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "main.go"), []byte(main), 0o644))
	return dir
}

func operationIDsByEndpoint(doc *openapi3.T) map[string]string {
	out := make(map[string]string)
	if doc == nil || doc.Paths == nil {
		return out
	}
	for path, item := range doc.Paths.Map() {
		if item == nil {
			continue
		}
		for method, op := range item.Operations() {
			if op == nil {
				continue
			}
			out[method+" "+path] = op.OperationID
		}
	}
	return out
}

func requireUniqueNonEmptyIDs(t *testing.T, doc *openapi3.T) {
	t.Helper()
	seen := map[string]string{}
	for endpoint, id := range operationIDsByEndpoint(doc) {
		if id == "" {
			continue
		}
		if prev, ok := seen[id]; ok {
			t.Fatalf("duplicate operationId %q for %s and %s", id, prev, endpoint)
		}
		seen[id] = endpoint
	}
}
