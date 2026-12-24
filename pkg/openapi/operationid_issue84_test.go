package openapi

import (
	"context"
	"encoding/json"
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
	require.Equal(t, "getHealth", merged.Paths.Value("/legacy").Get.OperationID)
	require.Equal(t, "getHealth2", merged.Paths.Value("/health").Get.OperationID)
	require.Same(t, baseGet, merged.Paths.Value("/legacy").Get)
	require.NotSame(t, genGet, merged.Paths.Value("/health").Get)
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
	require.Equal(t, "dup", merged.Paths.Value("/items").Delete.OperationID)
	require.Equal(t, "dup2", merged.Paths.Value("/aaa").Post.OperationID)
	require.Same(t, baseDel, merged.Paths.Value("/items").Delete)
	require.NotSame(t, genPost, merged.Paths.Value("/aaa").Post)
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
	// Base-authored /legacy keeps postV1AclAuthMethod; generated takes a
	// numeric suffix. /legacy also sorts first, so path order agrees.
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

func TestMergePreserving_PrefersBaseAuthoredOperationIDs(t *testing.T) {
	t.Run("trailing slash generated yields to base authored", func(t *testing.T) {
		// Generated already ran ensureUniqueOperationIDs: /a=getA, /a/=getASlash.
		generated := FromSpec(&extract.Spec{
			Title:   "gen",
			Version: "1.0.0",
			Routes: []extract.Route{
				{Method: http.MethodGet, Path: "/a"},
				{Method: http.MethodGet, Path: "/a/"},
			},
		})
		require.Equal(t, "getA", generated.Paths.Value("/a").Get.OperationID)
		require.Equal(t, "getASlash", generated.Paths.Value("/a/").Get.OperationID)

		base := issue84Doc(map[string]*openapi3.PathItem{
			"/a": {Get: issue84Op("fetchA")},
			"/z": {Get: issue84Op("getASlash")},
		})
		baseA := base.Paths.Value("/a").Get
		baseZ := base.Paths.Value("/z").Get
		genA := generated.Paths.Value("/a").Get
		genSlash := generated.Paths.Value("/a/").Get

		merged := MergePreserving(base, generated)
		ids := operationIDsByEndpoint(merged)
		require.Equal(t, "fetchA", ids["GET /a"])
		require.Equal(t, "getASlash", ids["GET /z"])
		// Generated /a/ is getASlash only because generated /a had getA.
		// Base overrode /a to fetchA, so natural getA is free and /a/
		// reclaims it (matching pre-dedup merge).
		require.Equal(t, "getA", ids["GET /a/"])
		requireUniqueNonEmptyIDs(t, merged)
		require.NoError(t, merged.Validate(context.Background()))

		require.Equal(t, "fetchA", baseA.OperationID)
		require.Equal(t, "getASlash", baseZ.OperationID)
		require.Equal(t, "getA", genA.OperationID)
		require.Equal(t, "getASlash", genSlash.OperationID)
		require.Same(t, baseA, base.Paths.Value("/a").Get)
		require.Same(t, baseZ, base.Paths.Value("/z").Get)
		require.Same(t, genA, generated.Paths.Value("/a").Get)
		require.Same(t, genSlash, generated.Paths.Value("/a/").Get)
	})

	t.Run("trailing slash natural id taken falls back to numeric", func(t *testing.T) {
		generated := FromSpec(&extract.Spec{
			Title:   "gen",
			Version: "1.0.0",
			Routes: []extract.Route{
				{Method: http.MethodGet, Path: "/a"},
				{Method: http.MethodGet, Path: "/a/"},
			},
		})
		require.Equal(t, "getASlash", generated.Paths.Value("/a/").Get.OperationID)

		base := issue84Doc(map[string]*openapi3.PathItem{
			"/a":    {Get: issue84Op("fetchA")},
			"/keep": {Get: issue84Op("getA")},
			"/z":    {Get: issue84Op("getASlash")},
		})
		merged := MergePreserving(base, generated)
		ids := operationIDsByEndpoint(merged)
		require.Equal(t, "fetchA", ids["GET /a"])
		require.Equal(t, "getA", ids["GET /keep"])
		require.Equal(t, "getASlash", ids["GET /z"])
		require.Equal(t, "getASlash2", ids["GET /a/"])
		require.Equal(t, "getA", base.Paths.Value("/keep").Get.OperationID)
		require.Equal(t, "getASlash", generated.Paths.Value("/a/").Get.OperationID)
		requireUniqueNonEmptyIDs(t, merged)
		require.NoError(t, merged.Validate(context.Background()))
	})

	t.Run("base-only path vs earlier generated path", func(t *testing.T) {
		base := issue84Doc(map[string]*openapi3.PathItem{
			"/z": {Get: issue84Op("shared")},
		})
		generated := issue84Doc(map[string]*openapi3.PathItem{
			"/a": {Get: issue84Op("shared")},
		})
		baseGet := base.Paths.Value("/z").Get
		genGet := generated.Paths.Value("/a").Get

		merged := MergePreserving(base, generated)
		ids := operationIDsByEndpoint(merged)
		require.Equal(t, "shared", ids["GET /z"])
		require.Equal(t, "shared2", ids["GET /a"])
		require.Same(t, baseGet, merged.Paths.Value("/z").Get)
		require.NotSame(t, genGet, merged.Paths.Value("/a").Get)
		require.Equal(t, "shared", baseGet.OperationID)
		require.Equal(t, "shared", genGet.OperationID)
		requireUniqueNonEmptyIDs(t, merged)
		require.NoError(t, merged.Validate(context.Background()))
	})

	t.Run("base-only method vs earlier generated method", func(t *testing.T) {
		base := issue84Doc(map[string]*openapi3.PathItem{
			"/items": {Delete: issue84Op("dup")},
		})
		generated := issue84Doc(map[string]*openapi3.PathItem{
			"/aaa":   {Post: issue84Op("dup")},
			"/items": {Get: issue84Op("getItems")},
		})
		baseDel := base.Paths.Value("/items").Delete
		genPost := generated.Paths.Value("/aaa").Post

		merged := MergePreserving(base, generated)
		ids := operationIDsByEndpoint(merged)
		require.Equal(t, "dup", ids["DELETE /items"])
		require.Equal(t, "dup2", ids["POST /aaa"])
		require.Same(t, baseDel, merged.Paths.Value("/items").Delete)
		require.NotSame(t, genPost, merged.Paths.Value("/aaa").Post)
		require.Equal(t, "dup", baseDel.OperationID)
		require.Equal(t, "dup", genPost.OperationID)
		requireUniqueNonEmptyIDs(t, merged)
		require.NoError(t, merged.Validate(context.Background()))
	})

	t.Run("shared operation vs earlier generated", func(t *testing.T) {
		base := issue84Doc(map[string]*openapi3.PathItem{
			"/z": {Get: issue84Op("shared")},
		})
		generated := issue84Doc(map[string]*openapi3.PathItem{
			"/a": {Get: issue84Op("shared")},
			"/z": {Get: issue84Op("getZ")},
		})
		baseGet := base.Paths.Value("/z").Get
		genA := generated.Paths.Value("/a").Get
		genZ := generated.Paths.Value("/z").Get

		merged := MergePreserving(base, generated)
		ids := operationIDsByEndpoint(merged)
		require.Equal(t, "shared", ids["GET /z"])
		require.Equal(t, "shared2", ids["GET /a"])
		require.Equal(t, "shared", baseGet.OperationID)
		require.Equal(t, "shared", genA.OperationID)
		require.Equal(t, "getZ", genZ.OperationID)
		require.Same(t, baseGet, base.Paths.Value("/z").Get)
		require.Same(t, genA, generated.Paths.Value("/a").Get)
		require.Same(t, genZ, generated.Paths.Value("/z").Get)
		requireUniqueNonEmptyIDs(t, merged)
		require.NoError(t, merged.Validate(context.Background()))
	})

	t.Run("base authored trailing slash keeps slash suffix", func(t *testing.T) {
		base := issue84Doc(map[string]*openapi3.PathItem{
			"/a":  {Get: issue84Op("dup")},
			"/b/": {Get: issue84Op("dup")},
		})
		generated := issue84Doc(map[string]*openapi3.PathItem{
			"/x": {Get: issue84Op("getX")},
		})
		merged := MergePreserving(base, generated)
		ids := operationIDsByEndpoint(merged)
		require.Equal(t, "dup", ids["GET /a"])
		require.Equal(t, "dupSlash", ids["GET /b/"])
		require.Equal(t, "getX", ids["GET /x"])
		requireUniqueNonEmptyIDs(t, merged)
		require.NoError(t, merged.Validate(context.Background()))
	})

	t.Run("base vs base duplicate ids", func(t *testing.T) {
		base := issue84Doc(map[string]*openapi3.PathItem{
			"/a": {Get: issue84Op("dup")},
			"/z": {Get: issue84Op("dup")},
		})
		generated := issue84Doc(map[string]*openapi3.PathItem{
			"/m": {Get: issue84Op("dup")},
		})
		baseA := base.Paths.Value("/a").Get
		baseZ := base.Paths.Value("/z").Get
		genM := generated.Paths.Value("/m").Get

		merged := MergePreserving(base, generated)
		ids := operationIDsByEndpoint(merged)
		// Base ops resolve among themselves in path/method order, then
		// generated takes the next free candidate. /m sorts between /a
		// and /z, so path-only order would have given /m=dup2, /z=dup3.
		require.Equal(t, "dup", ids["GET /a"])
		require.Equal(t, "dup2", ids["GET /z"])
		require.Equal(t, "dup3", ids["GET /m"])
		require.Equal(t, "dup", baseA.OperationID)
		require.Equal(t, "dup", baseZ.OperationID)
		require.Equal(t, "dup", genM.OperationID)
		require.Same(t, baseA, base.Paths.Value("/a").Get)
		require.Same(t, baseZ, base.Paths.Value("/z").Get)
		require.Same(t, genM, generated.Paths.Value("/m").Get)
		requireUniqueNonEmptyIDs(t, merged)
		require.NoError(t, merged.Validate(context.Background()))
	})

	t.Run("does not steal later generated original id", func(t *testing.T) {
		base := issue84Doc(map[string]*openapi3.PathItem{
			"/z": {Get: issue84Op("getAXY")},
		})
		generated := issue84Doc(map[string]*openapi3.PathItem{
			"/a/x/y":  {Get: issue84Op("getAXY")},
			"/a/x/y2": {Get: issue84Op("getAXY2")},
		})
		genY2 := generated.Paths.Value("/a/x/y2").Get

		merged := MergePreserving(base, generated)
		ids := operationIDsByEndpoint(merged)
		require.Equal(t, "getAXY", ids["GET /z"])
		require.Equal(t, "getAXY2", ids["GET /a/x/y2"])
		require.Equal(t, "getAXY3", ids["GET /a/x/y"])
		require.Equal(t, "getAXY2", genY2.OperationID)
		require.Same(t, genY2, generated.Paths.Value("/a/x/y2").Get)
		requireUniqueNonEmptyIDs(t, merged)
		require.NoError(t, merged.Validate(context.Background()))
	})

	t.Run("templated path shape", func(t *testing.T) {
		idParam := extract.Param{Name: "id", In: extract.InPath, Required: true, Schema: &extract.Schema{Type: "string"}}
		itemIDParam := extract.Param{Name: "itemId", In: extract.InPath, Required: true, Schema: &extract.Schema{Type: "string"}}
		base := FromSpec(&extract.Spec{
			Title:   "base",
			Version: "1.0.0",
			Routes: []extract.Route{
				{Method: http.MethodGet, Path: "/items/{id}", Params: []extract.Param{idParam}, Name: "shared"},
			},
		})
		generated := FromSpec(&extract.Spec{
			Title:   "gen",
			Version: "1.0.0",
			Routes: []extract.Route{
				{Method: http.MethodGet, Path: "/aaa", Name: "shared"},
				{Method: http.MethodGet, Path: "/items/{itemId}", Params: []extract.Param{itemIDParam}},
			},
		})
		baseID := base.Paths.Find("/items/{id}").Get.OperationID
		require.Equal(t, "shared", baseID)

		merged := MergePreserving(base, generated)
		ids := operationIDsByEndpoint(merged)
		require.Equal(t, "shared", ids["GET /items/{itemId}"])
		require.Equal(t, "shared2", ids["GET /aaa"])
		require.Equal(t, "shared", base.Paths.Find("/items/{id}").Get.OperationID)
		require.Equal(t, "shared", generated.Paths.Find("/aaa").Get.OperationID)
		requireUniqueNonEmptyIDs(t, merged)
		require.NoError(t, merged.Validate(context.Background()))
	})
}

func TestMergePreserving_PathItemRefClearedOnRename(t *testing.T) {
	const src = `
openapi: 3.0.3
info:
  title: refs
  version: 1.0.0
paths:
  /a:
    get:
      operationId: dup
      responses:
        '200':
          description: ok
  /z:
    $ref: '#/paths/~1a'
`
	load := func(t *testing.T) *openapi3.T {
		t.Helper()
		doc, err := openapi3.NewLoader().LoadFromData([]byte(src))
		require.NoError(t, err)
		require.Equal(t, "#/paths/~1a", doc.Paths.Value("/z").Ref)
		require.Equal(t, "dup", doc.Paths.Value("/a").Get.OperationID)
		require.Equal(t, "dup", doc.Paths.Value("/z").Get.OperationID)
		return doc
	}

	assertRoundTrip := func(t *testing.T, merged *openapi3.T) {
		t.Helper()
		require.Empty(t, merged.Paths.Value("/z").Ref)
		require.Equal(t, "dup", merged.Paths.Value("/a").Get.OperationID)
		require.Equal(t, "dup2", merged.Paths.Value("/z").Get.OperationID)
		requireUniqueNonEmptyIDs(t, merged)
		require.NoError(t, merged.Validate(context.Background()))

		raw, err := json.Marshal(merged)
		require.NoError(t, err)
		loaded, err := openapi3.NewLoader().LoadFromData(raw)
		require.NoError(t, err)
		require.NoError(t, loaded.Validate(context.Background()))
		require.Equal(t, "dup", loaded.Paths.Value("/a").Get.OperationID)
		require.Equal(t, "dup2", loaded.Paths.Value("/z").Get.OperationID)
		require.Empty(t, loaded.Paths.Value("/z").Ref)
		requireUniqueNonEmptyIDs(t, loaded)
	}

	t.Run("uniqueDocument generated shortcut", func(t *testing.T) {
		doc := load(t)
		z := doc.Paths.Value("/z")
		zGet := z.Get
		merged := MergePreserving(nil, doc)
		require.Equal(t, "#/paths/~1a", doc.Paths.Value("/z").Ref)
		require.Equal(t, "dup", zGet.OperationID)
		require.Same(t, z, doc.Paths.Value("/z"))
		require.Same(t, zGet, doc.Paths.Value("/z").Get)
		require.NotSame(t, z, merged.Paths.Value("/z"))
		assertRoundTrip(t, merged)
	})

	t.Run("uniqueDocument base shortcut", func(t *testing.T) {
		doc := load(t)
		z := doc.Paths.Value("/z")
		merged := MergePreserving(doc, nil)
		require.Equal(t, "#/paths/~1a", doc.Paths.Value("/z").Ref)
		require.Same(t, z, doc.Paths.Value("/z"))
		require.NotSame(t, z, merged.Paths.Value("/z"))
		assertRoundTrip(t, merged)
	})

	t.Run("merge overlay", func(t *testing.T) {
		doc := load(t)
		base := issue84Doc(map[string]*openapi3.PathItem{
			"/health": {Get: issue84Op("getHealth")},
		})
		z := doc.Paths.Value("/z")
		merged := MergePreserving(base, doc)
		require.Equal(t, "#/paths/~1a", doc.Paths.Value("/z").Ref)
		require.Same(t, z, doc.Paths.Value("/z"))
		require.Equal(t, "getHealth", merged.Paths.Value("/health").Get.OperationID)
		assertRoundTrip(t, merged)
	})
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

func TestGenerateWithOptions_MergeBasePrioritySurvives311PostPass(t *testing.T) {
	generated := FromSpec(&extract.Spec{
		Title:   "gen",
		Version: "1.0.0",
		Routes: []extract.Route{
			{Method: http.MethodGet, Path: "/a"},
			{Method: http.MethodGet, Path: "/a/"},
		},
	})
	base := issue84Doc(map[string]*openapi3.PathItem{
		"/a": {Get: issue84Op("fetchA")},
		"/z": {Get: issue84Op("getASlash")},
	})
	merged := MergePreserving(base, generated)
	want := map[string]string{
		"GET /a":  "fetchA",
		"GET /a/": "getA",
		"GET /z":  "getASlash",
	}
	require.Equal(t, want, operationIDsByEndpoint(merged))

	ensureUniqueOperationIDs(merged)
	require.Equal(t, want, operationIDsByEndpoint(merged), "path-order uniqueify must not undo base priority")

	converted := convertDocument(merged, Version311)
	require.Equal(t, Version311, converted.OpenAPI)
	require.Equal(t, want, operationIDsByEndpoint(converted))
	ensureUniqueOperationIDs(converted)
	require.Equal(t, want, operationIDsByEndpoint(converted), "3.1.1 convert post-pass must be a no-op")
	require.NoError(t, converted.Validate(context.Background()))

	dir := writeStdlibModule(t, `package main

import "net/http"

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /a", handle)
	mux.HandleFunc("GET /a/", handle)
}

func handle(http.ResponseWriter, *http.Request) {}
`)
	basePath := filepath.Join(t.TempDir(), "base.yaml")
	require.NoError(t, WriteDocument(base, basePath))
	res, err := GenerateWithOptions([]string{dir}, GenerateOptions{
		Extract:        extract.Options{Engine: "stdlib"},
		BaseFilename:   basePath,
		OpenAPIVersion: "3.1.1",
	})
	require.NoError(t, err)
	require.Equal(t, Version311, res.Document.OpenAPI)
	require.Equal(t, want, operationIDsByEndpoint(res.Document))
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

func TestMergePreserving_CallbackAndWebhookIDsReserved(t *testing.T) {
	t.Run("inline and nested callback ids are not reused", func(t *testing.T) {
		const src = `
openapi: 3.0.3
info:
  title: cbs
  version: 1.0.0
paths:
  /a:
    post:
      operationId: dup
      callbacks:
        onEvent:
          '{$request.body#/url}':
            post:
              operationId: dup2
              callbacks:
                nested:
                  '{$request.body#/nested}':
                    post:
                      operationId: nestedDup
                      responses:
                        '200':
                          description: ok
              responses:
                '200':
                  description: ok
      responses:
        '200':
          description: ok
  /b:
    post:
      operationId: dup
      responses:
        '200':
          description: ok
`
		doc, err := openapi3.NewLoader().LoadFromData([]byte(src))
		require.NoError(t, err)
		baseA := doc.Paths.Value("/a").Post
		baseB := doc.Paths.Value("/b").Post
		cb := baseA.Callbacks["onEvent"].Value.Value("{$request.body#/url}").Post
		nested := cb.Callbacks["nested"].Value.Value("{$request.body#/nested}").Post
		require.Equal(t, "dup2", cb.OperationID)
		require.Equal(t, "nestedDup", nested.OperationID)

		generated := issue84Doc(map[string]*openapi3.PathItem{
			"/a": {Post: issue84Op("postA")},
			"/b": {Post: issue84Op("postB")},
		})
		merged := MergePreserving(doc, generated)
		require.Equal(t, "dup", merged.Paths.Value("/a").Post.OperationID)
		require.Equal(t, "dup3", merged.Paths.Value("/b").Post.OperationID)
		gotCB := merged.Paths.Value("/a").Post.Callbacks["onEvent"].Value.Value("{$request.body#/url}").Post
		require.Equal(t, "dup2", gotCB.OperationID)
		require.Equal(t, "nestedDup", gotCB.Callbacks["nested"].Value.Value("{$request.body#/nested}").Post.OperationID)
		require.Equal(t, "dup", baseA.OperationID)
		require.Equal(t, "dup", baseB.OperationID)
		require.Equal(t, "dup2", cb.OperationID)
		require.Same(t, baseA, doc.Paths.Value("/a").Post)
		require.Same(t, cb, doc.Paths.Value("/a").Post.Callbacks["onEvent"].Value.Value("{$request.body#/url}").Post)
		requireDocumentWideUniqueIDs(t, merged)
		require.NoError(t, merged.Validate(context.Background()))
	})

	t.Run("components.callbacks ids are not reused", func(t *testing.T) {
		const src = `
openapi: 3.0.3
info:
  title: cbs
  version: 1.0.0
paths:
  /a:
    post:
      operationId: dup
      callbacks:
        onEvent:
          $ref: '#/components/callbacks/OnEvent'
      responses:
        '200':
          description: ok
  /b:
    post:
      operationId: dup
      responses:
        '200':
          description: ok
components:
  callbacks:
    OnEvent:
      '{$request.body#/url}':
        post:
          operationId: dup2
          responses:
            '200':
              description: ok
`
		doc, err := openapi3.NewLoader().LoadFromData([]byte(src))
		require.NoError(t, err)
		generated := issue84Doc(map[string]*openapi3.PathItem{
			"/a": {Post: issue84Op("postA")},
			"/b": {Post: issue84Op("postB")},
		})
		merged := MergePreserving(doc, generated)
		require.Equal(t, "dup", merged.Paths.Value("/a").Post.OperationID)
		require.Equal(t, "dup3", merged.Paths.Value("/b").Post.OperationID)
		require.Equal(t, "dup2", merged.Components.Callbacks["OnEvent"].Value.Value("{$request.body#/url}").Post.OperationID)
		require.Equal(t, "dup2", doc.Components.Callbacks["OnEvent"].Value.Value("{$request.body#/url}").Post.OperationID)
		requireDocumentWideUniqueIDs(t, merged)
		require.NoError(t, merged.Validate(context.Background()))
	})

	t.Run("path operation matching a callback id is renamed", func(t *testing.T) {
		const src = `
openapi: 3.0.3
info:
  title: cbs
  version: 1.0.0
paths:
  /a:
    post:
      operationId: dup2
      callbacks:
        onEvent:
          '{$request.body#/url}':
            post:
              operationId: dup2
              responses:
                '200':
                  description: ok
      responses:
        '200':
          description: ok
`
		doc, err := openapi3.NewLoader().LoadFromData([]byte(src))
		require.NoError(t, err)
		require.Equal(t, "dup2", doc.Paths.Value("/a").Post.OperationID)
		merged := MergePreserving(nil, doc)
		require.Equal(t, "dup22", merged.Paths.Value("/a").Post.OperationID)
		require.Equal(t, "dup2", merged.Paths.Value("/a").Post.Callbacks["onEvent"].Value.Value("{$request.body#/url}").Post.OperationID)
		require.Equal(t, "dup2", doc.Paths.Value("/a").Post.OperationID)
		require.NotSame(t, doc, merged)
		requireDocumentWideUniqueIDs(t, merged)
		require.NoError(t, merged.Validate(context.Background()))
	})

	t.Run("webhook ids on 3.1 docs are not reused", func(t *testing.T) {
		const src = `
openapi: 3.1.1
info:
  title: hooks
  version: 1.0.0
paths:
  /a:
    post:
      operationId: dup
      responses:
        '200':
          description: ok
  /b:
    post:
      operationId: dup
      responses:
        '200':
          description: ok
webhooks:
  onFoo:
    post:
      operationId: dup2
      responses:
        '200':
          description: ok
`
		doc, err := openapi3.NewLoader().LoadFromData([]byte(src))
		require.NoError(t, err)
		require.Equal(t, "dup2", doc.Webhooks["onFoo"].Post.OperationID)
		hook := doc.Webhooks["onFoo"].Post
		merged := MergePreserving(nil, doc)
		require.Equal(t, "dup", merged.Paths.Value("/a").Post.OperationID)
		require.Equal(t, "dup3", merged.Paths.Value("/b").Post.OperationID)
		require.Equal(t, "dup2", merged.Webhooks["onFoo"].Post.OperationID)
		require.Equal(t, "dup2", hook.OperationID)
		require.Same(t, hook, doc.Webhooks["onFoo"].Post)
		requireDocumentWideUniqueIDs(t, merged)
		require.NoError(t, merged.Validate(context.Background()))
	})
}

func TestMergePreserving_CallbackPathAliasFollowsRenamedPath(t *testing.T) {
	const src = `{
  "openapi": "3.0.3",
  "info": {"title": "cb", "version": "1.0.0"},
  "paths": {
    "/0": {
      "get": {
        "operationId": "dup",
        "responses": {"200": {"description": "ok"}}
      }
    },
    "/a": {
      "get": {
        "operationId": "dup",
        "responses": {"200": {"description": "ok"}}
      }
    },
    "/c": {
      "post": {
        "operationId": "postC",
        "callbacks": {
          "onEvent": {
            "$ref": "#/components/callbacks/shared"
          }
        },
        "responses": {"200": {"description": "ok"}}
      }
    }
  },
  "components": {
    "callbacks": {
      "shared": {
        "/hook": {
          "$ref": "#/paths/~1a"
        }
      }
    }
  }
}`
	doc, err := openapi3.NewLoader().LoadFromData([]byte(src))
	require.NoError(t, err)
	aGet := doc.Paths.Value("/a").Get
	zeroGet := doc.Paths.Value("/0").Get
	hook := doc.Components.Callbacks["shared"].Value.Value("/hook")
	require.Equal(t, "#/paths/~1a", hook.Ref)
	require.Same(t, aGet, hook.Get)
	require.Equal(t, "dup", aGet.OperationID)

	merged := MergePreserving(nil, doc)
	require.Equal(t, "dup", aGet.OperationID)
	require.Equal(t, "dup", zeroGet.OperationID)
	require.Same(t, aGet, doc.Paths.Value("/a").Get)
	require.Same(t, hook, doc.Components.Callbacks["shared"].Value.Value("/hook"))
	require.Equal(t, "dup", hook.Get.OperationID)

	require.Equal(t, "dup", merged.Paths.Value("/0").Get.OperationID)
	require.Equal(t, "dup2", merged.Paths.Value("/a").Get.OperationID)
	gotHook := merged.Components.Callbacks["shared"].Value.Value("/hook")
	require.Equal(t, "#/paths/~1a", gotHook.Ref, "callback path alias must keep $ref")
	require.Equal(t, "dup2", gotHook.Get.OperationID, "in-memory alias must follow renamed path")
	require.Equal(t, merged.Paths.Value("/a").Get.OperationID, gotHook.Get.OperationID)
	require.NoError(t, merged.Validate(context.Background()))
	requireUniqueNonEmptyIDs(t, merged)

	raw, err := json.Marshal(merged)
	require.NoError(t, err)
	var asMap map[string]any
	require.NoError(t, json.Unmarshal(raw, &asMap))
	shared := asMap["components"].(map[string]any)["callbacks"].(map[string]any)["shared"].(map[string]any)
	hookJSON := shared["/hook"].(map[string]any)
	require.Equal(t, "#/paths/~1a", hookJSON["$ref"])
	require.NotContains(t, hookJSON, "get")

	loaded, err := openapi3.NewLoader().LoadFromData(raw)
	require.NoError(t, err)
	require.NoError(t, loaded.Validate(context.Background()))
	require.Equal(t, "dup", loaded.Paths.Value("/0").Get.OperationID)
	require.Equal(t, "dup2", loaded.Paths.Value("/a").Get.OperationID)
	require.Equal(t, "dup2", loaded.Components.Callbacks["shared"].Value.Value("/hook").Get.OperationID)
	requireUniqueNonEmptyIDs(t, loaded)
}

func TestMergePreserving_InlineCallbackSharedPointerReservesID(t *testing.T) {
	shared := issue84Op("dup")
	post := issue84Op("postC")
	post.Callbacks = openapi3.Callbacks{
		"onEvent": {Value: openapi3.NewCallback(
			openapi3.WithCallback("/hook", &openapi3.PathItem{Post: shared}),
		)},
	}
	zero := issue84Op("dup")
	doc := issue84Doc(map[string]*openapi3.PathItem{
		"/0": {Get: zero},
		"/a": {Get: shared},
		"/c": {Post: post},
	})

	merged := MergePreserving(nil, doc)
	require.Equal(t, "dup", shared.OperationID)
	require.Equal(t, "dup", zero.OperationID)
	require.Same(t, shared, doc.Paths.Value("/a").Get)
	require.Same(t, shared, doc.Paths.Value("/c").Post.Callbacks["onEvent"].Value.Value("/hook").Post)

	require.Equal(t, "dup", merged.Paths.Value("/c").Post.Callbacks["onEvent"].Value.Value("/hook").Post.OperationID)
	require.NotEqual(t, "dup", merged.Paths.Value("/a").Get.OperationID, "inline callback must reserve dup so the path op is renamed")
	require.NotEqual(t, "dup", merged.Paths.Value("/0").Get.OperationID)
	require.NotEqual(t, merged.Paths.Value("/a").Get.OperationID, merged.Paths.Value("/0").Get.OperationID)
	require.NotSame(t, shared, merged.Paths.Value("/a").Get)
	requireDocumentWideUniqueIDs(t, merged)
	require.NoError(t, merged.Validate(context.Background()))

	raw, err := json.Marshal(merged)
	require.NoError(t, err)
	loaded, err := openapi3.NewLoader().LoadFromData(raw)
	require.NoError(t, err)
	require.NoError(t, loaded.Validate(context.Background()))
	require.Equal(t, "dup", loaded.Paths.Value("/c").Post.Callbacks["onEvent"].Value.Value("/hook").Post.OperationID)
	require.NotEqual(t, "dup", loaded.Paths.Value("/a").Get.OperationID)
	requireDocumentWideUniqueIDs(t, loaded)
}

func TestMergePreserving_PathItemAliasOfRenamedTarget(t *testing.T) {
	const src = `{
  "openapi": "3.0.3",
  "info": {"title": "refs", "version": "1.0.0"},
  "paths": {
    "/a": {"$ref": "#/paths/~1z"},
    "/z": {
      "get": {
        "operationId": "dup",
        "responses": {"200": {"description": "ok"}}
      }
    }
  }
}`
	load := func(t *testing.T) *openapi3.T {
		t.Helper()
		doc, err := openapi3.NewLoader().LoadFromData([]byte(src))
		require.NoError(t, err)
		require.Equal(t, "#/paths/~1z", doc.Paths.Value("/a").Ref)
		require.Equal(t, "dup", doc.Paths.Value("/a").Get.OperationID)
		require.Equal(t, "dup", doc.Paths.Value("/z").Get.OperationID)
		require.Same(t, doc.Paths.Value("/a").Get, doc.Paths.Value("/z").Get)
		return doc
	}
	assertRoundTrip := func(t *testing.T, merged *openapi3.T) {
		t.Helper()
		require.Empty(t, merged.Paths.Value("/a").Ref)
		require.Equal(t, "dup", merged.Paths.Value("/a").Get.OperationID)
		require.Equal(t, "dup2", merged.Paths.Value("/z").Get.OperationID)
		require.NotSame(t, merged.Paths.Value("/a").Get, merged.Paths.Value("/z").Get)
		requireUniqueNonEmptyIDs(t, merged)
		require.NoError(t, merged.Validate(context.Background()))

		raw, err := json.Marshal(merged)
		require.NoError(t, err)
		loaded, err := openapi3.NewLoader().LoadFromData(raw)
		require.NoError(t, err)
		require.NoError(t, loaded.Validate(context.Background()))
		require.Equal(t, "dup", loaded.Paths.Value("/a").Get.OperationID)
		require.Equal(t, "dup2", loaded.Paths.Value("/z").Get.OperationID)
		require.Empty(t, loaded.Paths.Value("/a").Ref)
		requireUniqueNonEmptyIDs(t, loaded)
	}

	t.Run("uniqueDocument generated shortcut", func(t *testing.T) {
		doc := load(t)
		a := doc.Paths.Value("/a")
		z := doc.Paths.Value("/z")
		aGet := a.Get
		merged := MergePreserving(nil, doc)
		require.Equal(t, "#/paths/~1z", doc.Paths.Value("/a").Ref)
		require.Equal(t, "dup", aGet.OperationID)
		require.Same(t, a, doc.Paths.Value("/a"))
		require.Same(t, z, doc.Paths.Value("/z"))
		require.Same(t, aGet, doc.Paths.Value("/a").Get)
		require.Same(t, aGet, doc.Paths.Value("/z").Get)
		require.NotSame(t, a, merged.Paths.Value("/a"))
		require.NotSame(t, z, merged.Paths.Value("/z"))
		assertRoundTrip(t, merged)
	})

	t.Run("uniqueDocument base shortcut", func(t *testing.T) {
		doc := load(t)
		a := doc.Paths.Value("/a")
		merged := MergePreserving(doc, nil)
		require.Equal(t, "#/paths/~1z", doc.Paths.Value("/a").Ref)
		require.Same(t, a, doc.Paths.Value("/a"))
		require.NotSame(t, a, merged.Paths.Value("/a"))
		assertRoundTrip(t, merged)
	})

	t.Run("merge overlay", func(t *testing.T) {
		doc := load(t)
		base := issue84Doc(map[string]*openapi3.PathItem{
			"/health": {Get: issue84Op("getHealth")},
		})
		a := doc.Paths.Value("/a")
		merged := MergePreserving(base, doc)
		require.Equal(t, "#/paths/~1z", doc.Paths.Value("/a").Ref)
		require.Same(t, a, doc.Paths.Value("/a"))
		require.Equal(t, "getHealth", merged.Paths.Value("/health").Get.OperationID)
		assertRoundTrip(t, merged)
	})
}

func TestMergePreserving_PathItemAliasChainOfRenamedTarget(t *testing.T) {
	const chainAZ = `{
  "openapi": "3.0.3",
  "info": {"title": "refs", "version": "1.0.0"},
  "paths": {
    "/a": {"$ref": "#/paths/~1b"},
    "/b": {"$ref": "#/paths/~1z"},
    "/z": {
      "get": {
        "operationId": "dup",
        "responses": {"200": {"description": "ok"}}
      }
    }
  }
}`
	const chainZA = `{
  "openapi": "3.0.3",
  "info": {"title": "refs", "version": "1.0.0"},
  "paths": {
    "/z": {"$ref": "#/paths/~1b"},
    "/b": {"$ref": "#/paths/~1a"},
    "/a": {
      "get": {
        "operationId": "dup",
        "responses": {"200": {"description": "ok"}}
      }
    }
  }
}`

	type chainCase struct {
		name                string
		src                 string
		aRef, bRef          string
		aGetNil             bool
		wantA, wantB, wantZ string
	}
	cases := []chainCase{
		{
			name:    "a-b-z loader chain",
			src:     chainAZ,
			aRef:    "#/paths/~1b",
			bRef:    "#/paths/~1z",
			aGetNil: true,
			wantA:   "dup",
			wantB:   "dup2",
			wantZ:   "dup3",
		},
		{
			name:    "z-b-a reverse-order keys",
			src:     chainZA,
			aRef:    "",
			bRef:    "#/paths/~1a",
			aGetNil: false,
			wantA:   "dup",
			wantB:   "dup2",
			wantZ:   "dup3",
		},
	}

	assertMergedChain := func(t *testing.T, merged *openapi3.T, wantA, wantB, wantZ string) {
		t.Helper()
		for _, path := range []string{"/a", "/b", "/z"} {
			item := merged.Paths.Value(path)
			require.NotNil(t, item, path)
			require.NotEmpty(t, item.Operations(), "%s must not marshal as empty", path)
			require.NotNil(t, item.Get, path)
			require.NotEmpty(t, item.Get.OperationID, path)
		}
		require.Empty(t, merged.Paths.Value("/a").Ref)
		require.Empty(t, merged.Paths.Value("/b").Ref)
		require.Equal(t, wantA, merged.Paths.Value("/a").Get.OperationID)
		require.Equal(t, wantB, merged.Paths.Value("/b").Get.OperationID)
		require.Equal(t, wantZ, merged.Paths.Value("/z").Get.OperationID)
		require.NotSame(t, merged.Paths.Value("/a").Get, merged.Paths.Value("/b").Get)
		require.NotSame(t, merged.Paths.Value("/a").Get, merged.Paths.Value("/z").Get)
		requireUniqueNonEmptyIDs(t, merged)
		require.NoError(t, merged.Validate(context.Background()))

		raw, err := json.Marshal(merged)
		require.NoError(t, err)
		var asMap map[string]any
		require.NoError(t, json.Unmarshal(raw, &asMap))
		paths, ok := asMap["paths"].(map[string]any)
		require.True(t, ok)
		for _, path := range []string{"/a", "/b", "/z"} {
			entry, ok := paths[path].(map[string]any)
			require.True(t, ok, path)
			require.NotEmpty(t, entry, "%s marshaled empty", path)
			_, hasRef := entry["$ref"]
			_, hasGet := entry["get"]
			require.True(t, hasRef || hasGet, "%s has neither $ref nor get: %v", path, entry)
			require.True(t, hasGet, "%s must keep resolved get, got %v", path, entry)
		}
		loaded, err := openapi3.NewLoader().LoadFromData(raw)
		require.NoError(t, err)
		require.NoError(t, loaded.Validate(context.Background()))
		require.Equal(t, wantA, loaded.Paths.Value("/a").Get.OperationID)
		require.Equal(t, wantB, loaded.Paths.Value("/b").Get.OperationID)
		require.Equal(t, wantZ, loaded.Paths.Value("/z").Get.OperationID)
		require.NotNil(t, loaded.Paths.Value("/a").Get)
		require.NotNil(t, loaded.Paths.Value("/b").Get)
		requireUniqueNonEmptyIDs(t, loaded)
	}

	assertInputUnchanged := func(t *testing.T, doc *openapi3.T, a, b, z *openapi3.PathItem, aRef, bRef string, aGet *openapi3.Operation) {
		t.Helper()
		require.Same(t, a, doc.Paths.Value("/a"))
		require.Same(t, b, doc.Paths.Value("/b"))
		require.Same(t, z, doc.Paths.Value("/z"))
		require.Equal(t, aRef, doc.Paths.Value("/a").Ref)
		require.Equal(t, bRef, doc.Paths.Value("/b").Ref)
		require.Same(t, aGet, doc.Paths.Value("/a").Get)
		if aGet != nil {
			require.Equal(t, "dup", aGet.OperationID)
		}
		if g := doc.Paths.Value("/b").Get; g != nil {
			require.Equal(t, "dup", g.OperationID)
		}
		if g := doc.Paths.Value("/z").Get; g != nil {
			require.Equal(t, "dup", g.OperationID)
		}
	}

	for _, tc := range cases {
		load := func(t *testing.T) *openapi3.T {
			t.Helper()
			doc, err := openapi3.NewLoader().LoadFromData([]byte(tc.src))
			require.NoError(t, err)
			require.Equal(t, tc.aRef, doc.Paths.Value("/a").Ref)
			require.Equal(t, tc.bRef, doc.Paths.Value("/b").Ref)
			if tc.aGetNil {
				require.Nil(t, doc.Paths.Value("/a").Get, "loader must leave /a unresolved")
				require.NotNil(t, doc.Paths.Value("/b").Get)
				require.NotNil(t, doc.Paths.Value("/z").Get)
			} else {
				require.NotNil(t, doc.Paths.Value("/a").Get)
			}
			return doc
		}

		t.Run(tc.name+"/uniqueDocument generated shortcut", func(t *testing.T) {
			doc := load(t)
			a, b, z := doc.Paths.Value("/a"), doc.Paths.Value("/b"), doc.Paths.Value("/z")
			aGet := a.Get
			merged := MergePreserving(nil, doc)
			assertInputUnchanged(t, doc, a, b, z, tc.aRef, tc.bRef, aGet)
			require.NotSame(t, a, merged.Paths.Value("/a"))
			assertMergedChain(t, merged, tc.wantA, tc.wantB, tc.wantZ)
		})

		t.Run(tc.name+"/uniqueDocument base shortcut", func(t *testing.T) {
			doc := load(t)
			a, b, z := doc.Paths.Value("/a"), doc.Paths.Value("/b"), doc.Paths.Value("/z")
			aGet := a.Get
			merged := MergePreserving(doc, nil)
			assertInputUnchanged(t, doc, a, b, z, tc.aRef, tc.bRef, aGet)
			assertMergedChain(t, merged, tc.wantA, tc.wantB, tc.wantZ)
		})

		t.Run(tc.name+"/merge overlay", func(t *testing.T) {
			doc := load(t)
			base := issue84Doc(map[string]*openapi3.PathItem{
				"/health": {Get: issue84Op("getHealth")},
			})
			baseHealth := base.Paths.Value("/health").Get
			a, b, z := doc.Paths.Value("/a"), doc.Paths.Value("/b"), doc.Paths.Value("/z")
			aGet := a.Get
			merged := MergePreserving(base, doc)
			assertInputUnchanged(t, doc, a, b, z, tc.aRef, tc.bRef, aGet)
			require.Equal(t, "getHealth", baseHealth.OperationID)
			require.Same(t, baseHealth, base.Paths.Value("/health").Get)
			require.Equal(t, "getHealth", merged.Paths.Value("/health").Get.OperationID)
			assertMergedChain(t, merged, tc.wantA, tc.wantB, tc.wantZ)
		})
	}

	t.Run("constructed fully resolved chain", func(t *testing.T) {
		orig := issue84Op("dup")
		doc := issue84Doc(map[string]*openapi3.PathItem{
			"/z": {Get: orig},
			"/b": {Ref: "#/paths/~1z", Get: orig},
			"/a": {Ref: "#/paths/~1b", Get: orig},
		})
		merged := MergePreserving(nil, doc)
		require.Equal(t, "dup", orig.OperationID)
		require.Same(t, orig, doc.Paths.Value("/a").Get)
		assertMergedChain(t, merged, "dup", "dup2", "dup3")
	})
}

func TestMergePreserving_UnresolvedAliasChainKeepsMixedMethods(t *testing.T) {
	const src = `{
  "openapi": "3.0.3",
  "info": {"title": "refs", "version": "1.0.0"},
  "paths": {
    "/0": {
      "get": {
        "operationId": "dup",
        "responses": {"200": {"description": "ok"}}
      }
    },
    "/a": {"$ref": "#/paths/~1b"},
    "/b": {"$ref": "#/paths/~1z"},
    "/z": {
      "summary": "z path",
      "servers": [{"url": "https://z.example"}],
      "parameters": [
        {"name": "q", "in": "query", "schema": {"type": "string"}}
      ],
      "get": {
        "operationId": "dup",
        "responses": {"200": {"description": "ok"}}
      },
      "post": {
        "operationId": "keep",
        "responses": {"200": {"description": "ok"}}
      }
    }
  }
}`

	load := func(t *testing.T) *openapi3.T {
		t.Helper()
		doc, err := openapi3.NewLoader().LoadFromData([]byte(src))
		require.NoError(t, err)
		require.Equal(t, "#/paths/~1b", doc.Paths.Value("/a").Ref)
		require.Nil(t, doc.Paths.Value("/a").Get, "loader must leave /a unresolved")
		require.Nil(t, doc.Paths.Value("/a").Post)
		require.NotNil(t, doc.Paths.Value("/b").Get)
		require.NotNil(t, doc.Paths.Value("/z").Post)
		require.NotEmpty(t, doc.Paths.Value("/z").Parameters)
		return doc
	}

	assertMixed := func(t *testing.T, merged *openapi3.T) {
		t.Helper()
		a := merged.Paths.Value("/a")
		require.NotNil(t, a)
		require.Empty(t, a.Ref)
		require.NotNil(t, a.Get)
		require.NotNil(t, a.Post, "POST must survive on unresolved alias /a")
		require.NotEmpty(t, a.Parameters, "path-level parameters must survive on /a")
		require.Equal(t, "q", a.Parameters[0].Value.Name)
		require.Equal(t, "query", a.Parameters[0].Value.In)
		require.Equal(t, "z path", a.Summary)
		require.NotEmpty(t, a.Servers)
		require.Equal(t, "https://z.example", a.Servers[0].URL)

		for _, path := range []string{"/b", "/z"} {
			item := merged.Paths.Value(path)
			require.NotNil(t, item.Get, path)
			require.NotNil(t, item.Post, path)
			require.NotEmpty(t, item.Parameters, path)
		}
		ids := operationIDsByEndpoint(merged)
		require.NotEmpty(t, ids["GET /a"])
		require.NotEmpty(t, ids["POST /a"])
		requireUniqueNonEmptyIDs(t, merged)
		require.NoError(t, merged.Validate(context.Background()))

		raw, err := json.Marshal(merged)
		require.NoError(t, err)
		var asMap map[string]any
		require.NoError(t, json.Unmarshal(raw, &asMap))
		entry := asMap["paths"].(map[string]any)["/a"].(map[string]any)
		require.NotContains(t, entry, "$ref")
		require.Contains(t, entry, "get")
		require.Contains(t, entry, "post")
		require.Contains(t, entry, "parameters")
		require.Contains(t, entry, "summary")
		require.Contains(t, entry, "servers")

		loaded, err := openapi3.NewLoader().LoadFromData(raw)
		require.NoError(t, err)
		require.NoError(t, loaded.Validate(context.Background()))
		require.NotNil(t, loaded.Paths.Value("/a").Post)
		require.NotEmpty(t, loaded.Paths.Value("/a").Parameters)
		require.Equal(t, "q", loaded.Paths.Value("/a").Parameters[0].Value.Name)
		require.Equal(t, "z path", loaded.Paths.Value("/a").Summary)
		requireUniqueNonEmptyIDs(t, loaded)
	}

	t.Run("MergePreserving(nil, doc)", func(t *testing.T) {
		doc := load(t)
		a, b, z := doc.Paths.Value("/a"), doc.Paths.Value("/b"), doc.Paths.Value("/z")
		merged := MergePreserving(nil, doc)
		require.Same(t, a, doc.Paths.Value("/a"))
		require.Same(t, b, doc.Paths.Value("/b"))
		require.Same(t, z, doc.Paths.Value("/z"))
		require.Equal(t, "#/paths/~1b", doc.Paths.Value("/a").Ref)
		require.Nil(t, doc.Paths.Value("/a").Get)
		require.Equal(t, "dup", doc.Paths.Value("/z").Get.OperationID)
		require.Equal(t, "keep", doc.Paths.Value("/z").Post.OperationID)
		assertMixed(t, merged)
	})

	t.Run("overlay merge", func(t *testing.T) {
		doc := load(t)
		base := issue84Doc(map[string]*openapi3.PathItem{
			"/health": {Get: issue84Op("getHealth")},
		})
		baseHealth := base.Paths.Value("/health").Get
		a := doc.Paths.Value("/a")
		merged := MergePreserving(base, doc)
		require.Same(t, a, doc.Paths.Value("/a"))
		require.Equal(t, "#/paths/~1b", doc.Paths.Value("/a").Ref)
		require.Equal(t, "getHealth", baseHealth.OperationID)
		require.Equal(t, "getHealth", merged.Paths.Value("/health").Get.OperationID)
		assertMixed(t, merged)
	})
}

func TestMergePreserving_UnresolvedAliasRefLeftInPlace(t *testing.T) {
	doc := issue84Doc(map[string]*openapi3.PathItem{
		"/a": {Ref: "#/paths/~1missing"},
		"/x": {Get: issue84Op("dup")},
		"/z": {Get: issue84Op("dup")},
	})
	a := doc.Paths.Value("/a")
	merged := MergePreserving(nil, doc)
	require.Same(t, a, doc.Paths.Value("/a"))
	require.Equal(t, "#/paths/~1missing", doc.Paths.Value("/a").Ref)
	require.Equal(t, "#/paths/~1missing", merged.Paths.Value("/a").Ref)
	require.Nil(t, merged.Paths.Value("/a").Get)
	require.Equal(t, "dup", merged.Paths.Value("/x").Get.OperationID)
	require.Equal(t, "dup2", merged.Paths.Value("/z").Get.OperationID)
	raw, err := json.Marshal(merged)
	require.NoError(t, err)
	var asMap map[string]any
	require.NoError(t, json.Unmarshal(raw, &asMap))
	entry := asMap["paths"].(map[string]any)["/a"].(map[string]any)
	require.Equal(t, "#/paths/~1missing", entry["$ref"])
	require.NotContains(t, entry, "get")
}

func TestMergePreserving_PathItemAliasJSONPointerTilde(t *testing.T) {
	const src = `{
  "openapi": "3.0.3",
  "info": {"title": "refs", "version": "1.0.0"},
  "paths": {
    "/a": {"$ref": "#/paths/~1foo~0bar"},
    "/foo~bar": {
      "get": {
        "operationId": "dup",
        "responses": {"200": {"description": "ok"}}
      }
    }
  }
}`
	doc, err := openapi3.NewLoader().LoadFromData([]byte(src))
	require.NoError(t, err)
	require.Equal(t, "#/paths/~1foo~0bar", doc.Paths.Value("/a").Ref)
	require.Equal(t, "dup", doc.Paths.Value("/foo~bar").Get.OperationID)
	a := doc.Paths.Value("/a")

	merged := MergePreserving(nil, doc)
	require.Equal(t, "#/paths/~1foo~0bar", doc.Paths.Value("/a").Ref)
	require.Same(t, a, doc.Paths.Value("/a"))
	require.Empty(t, merged.Paths.Value("/a").Ref)
	require.Equal(t, "dup", merged.Paths.Value("/a").Get.OperationID)
	require.Equal(t, "dup2", merged.Paths.Value("/foo~bar").Get.OperationID)

	raw, err := json.Marshal(merged)
	require.NoError(t, err)
	loaded, err := openapi3.NewLoader().LoadFromData(raw)
	require.NoError(t, err)
	require.NoError(t, loaded.Validate(context.Background()))
	require.Equal(t, "dup", loaded.Paths.Value("/a").Get.OperationID)
	require.Equal(t, "dup2", loaded.Paths.Value("/foo~bar").Get.OperationID)
	requireUniqueNonEmptyIDs(t, loaded)
}

func TestMergePreserving_ReclaimsNaturalIDWhenFree(t *testing.T) {
	t.Run("trailing slash reclaims natural after overlay frees it", func(t *testing.T) {
		generated := FromSpec(&extract.Spec{
			Title:   "gen",
			Version: "1.0.0",
			Routes: []extract.Route{
				{Method: http.MethodGet, Path: "/a"},
				{Method: http.MethodGet, Path: "/a/"},
			},
		})
		require.Equal(t, "getA", generated.Paths.Value("/a").Get.OperationID)
		require.Equal(t, "getASlash", generated.Paths.Value("/a/").Get.OperationID)
		genSlash := generated.Paths.Value("/a/").Get

		base := issue84Doc(map[string]*openapi3.PathItem{
			"/a": {Get: issue84Op("fetchA")},
		})
		baseA := base.Paths.Value("/a").Get

		merged := MergePreserving(base, generated)
		ids := operationIDsByEndpoint(merged)
		require.Equal(t, "fetchA", ids["GET /a"])
		require.Equal(t, "getA", ids["GET /a/"])
		require.Equal(t, "fetchA", baseA.OperationID)
		require.Equal(t, "getASlash", genSlash.OperationID)
		require.Same(t, baseA, base.Paths.Value("/a").Get)
		require.Same(t, genSlash, generated.Paths.Value("/a/").Get)
		requireUniqueNonEmptyIDs(t, merged)
		require.NoError(t, merged.Validate(context.Background()))
	})

	t.Run("does not steal natural owned by another operation", func(t *testing.T) {
		generated := FromSpec(&extract.Spec{
			Title:   "gen",
			Version: "1.0.0",
			Routes: []extract.Route{
				{Method: http.MethodGet, Path: "/a"},
				{Method: http.MethodGet, Path: "/a/"},
			},
		})
		base := issue84Doc(map[string]*openapi3.PathItem{
			"/a":    {Get: issue84Op("fetchA")},
			"/keep": {Get: issue84Op("getA")},
		})
		merged := MergePreserving(base, generated)
		ids := operationIDsByEndpoint(merged)
		require.Equal(t, "fetchA", ids["GET /a"])
		require.Equal(t, "getA", ids["GET /keep"])
		require.Equal(t, "getASlash", ids["GET /a/"])
		require.Equal(t, "getA", base.Paths.Value("/keep").Get.OperationID)
		requireUniqueNonEmptyIDs(t, merged)
		require.NoError(t, merged.Validate(context.Background()))
	})

	t.Run("does not change base-authored trailing slash id", func(t *testing.T) {
		base := issue84Doc(map[string]*openapi3.PathItem{
			"/a":  {Get: issue84Op("fetchA")},
			"/a/": {Get: issue84Op("getASlash")},
		})
		generated := issue84Doc(map[string]*openapi3.PathItem{
			"/a":  {Get: issue84Op("getA")},
			"/a/": {Get: issue84Op("getASlash")},
		})
		merged := MergePreserving(base, generated)
		ids := operationIDsByEndpoint(merged)
		require.Equal(t, "fetchA", ids["GET /a"])
		require.Equal(t, "getASlash", ids["GET /a/"])
		require.Equal(t, "getASlash", base.Paths.Value("/a/").Get.OperationID)
		requireUniqueNonEmptyIDs(t, merged)
		require.NoError(t, merged.Validate(context.Background()))
	})

	t.Run("plain generation keeps slash suffix", func(t *testing.T) {
		generated := FromSpec(&extract.Spec{
			Title:   "gen",
			Version: "1.0.0",
			Routes: []extract.Route{
				{Method: http.MethodGet, Path: "/a"},
				{Method: http.MethodGet, Path: "/a/"},
			},
		})
		require.Equal(t, "getA", generated.Paths.Value("/a").Get.OperationID)
		require.Equal(t, "getASlash", generated.Paths.Value("/a/").Get.OperationID)
		fromGen := MergePreserving(nil, generated)
		require.Equal(t, "getA", fromGen.Paths.Value("/a").Get.OperationID)
		require.Equal(t, "getASlash", fromGen.Paths.Value("/a/").Get.OperationID)
		require.Equal(t, "getASlash", generated.Paths.Value("/a/").Get.OperationID)
	})

	t.Run("round 1 base priority still holds", func(t *testing.T) {
		generated := FromSpec(&extract.Spec{
			Title:   "gen",
			Version: "1.0.0",
			Routes: []extract.Route{
				{Method: http.MethodGet, Path: "/a"},
				{Method: http.MethodGet, Path: "/a/"},
			},
		})
		base := issue84Doc(map[string]*openapi3.PathItem{
			"/a": {Get: issue84Op("fetchA")},
			"/z": {Get: issue84Op("getASlash")},
		})
		merged := MergePreserving(base, generated)
		ids := operationIDsByEndpoint(merged)
		require.Equal(t, "fetchA", ids["GET /a"])
		require.Equal(t, "getASlash", ids["GET /z"])
		require.Equal(t, "getA", ids["GET /a/"])
		require.Equal(t, "fetchA", base.Paths.Value("/a").Get.OperationID)
		require.Equal(t, "getASlash", base.Paths.Value("/z").Get.OperationID)
		requireUniqueNonEmptyIDs(t, merged)
		require.NoError(t, merged.Validate(context.Background()))
	})

	t.Run("ensureUniqueOperationIDs does not reclaim without prefer", func(t *testing.T) {
		doc := issue84Doc(map[string]*openapi3.PathItem{
			"/a":  {Get: issue84Op("fetchA")},
			"/a/": {Get: issue84Op("getASlash")},
		})
		ensureUniqueOperationIDs(doc)
		require.Equal(t, "fetchA", doc.Paths.Value("/a").Get.OperationID)
		require.Equal(t, "getASlash", doc.Paths.Value("/a/").Get.OperationID)
	})

	t.Run("literal slash segment keeps natural getASlash when getA is free", func(t *testing.T) {
		generated := FromSpec(&extract.Spec{
			Title:   "gen",
			Version: "1.0.0",
			Routes: []extract.Route{
				{Method: http.MethodGet, Path: "/a"},
				{Method: http.MethodGet, Path: "/a/slash/"},
			},
		})
		require.Equal(t, "getA", generated.Paths.Value("/a").Get.OperationID)
		require.Equal(t, "getASlash", generated.Paths.Value("/a/slash/").Get.OperationID)
		genSlash := generated.Paths.Value("/a/slash/").Get

		base := issue84Doc(map[string]*openapi3.PathItem{
			"/a":     {Get: issue84Op("fetchA")},
			"/other": {Get: issue84Op("fetchOther")},
		})
		merged := MergePreserving(base, generated)
		ids := operationIDsByEndpoint(merged)
		require.Equal(t, "fetchA", ids["GET /a"])
		require.Equal(t, "fetchOther", ids["GET /other"])
		require.Equal(t, "getASlash", ids["GET /a/slash/"], "natural id ending in Slash must not be reclaimed to getA")
		require.Equal(t, "getASlash", genSlash.OperationID)
		require.Same(t, genSlash, generated.Paths.Value("/a/slash/").Get)
		requireUniqueNonEmptyIDs(t, merged)
		require.NoError(t, merged.Validate(context.Background()))
	})

	t.Run("fromspec trailing slash and slash segment reclaim independently", func(t *testing.T) {
		generated := FromSpec(&extract.Spec{
			Title:   "gen",
			Version: "1.0.0",
			Routes: []extract.Route{
				{Method: http.MethodGet, Path: "/a"},
				{Method: http.MethodGet, Path: "/a/"},
				{Method: http.MethodGet, Path: "/a/slash/"},
			},
		})
		// Original ids are reserved before rename: /a/slash/ keeps natural
		// getASlash, so generated /a/ cannot take getASlash and becomes getA2.
		require.Equal(t, "getA", generated.Paths.Value("/a").Get.OperationID)
		require.Equal(t, "getA2", generated.Paths.Value("/a/").Get.OperationID)
		require.Equal(t, "getASlash", generated.Paths.Value("/a/slash/").Get.OperationID)

		base := issue84Doc(map[string]*openapi3.PathItem{
			"/a":     {Get: issue84Op("fetchA")},
			"/other": {Get: issue84Op("fetchOther")},
		})
		merged := MergePreserving(base, generated)
		ids := operationIDsByEndpoint(merged)
		require.Equal(t, "fetchA", ids["GET /a"])
		require.Equal(t, "getA", ids["GET /a/"])
		require.Equal(t, "getASlash", ids["GET /a/slash/"])
		require.Equal(t, "fetchOther", ids["GET /other"])
		requireUniqueNonEmptyIDs(t, merged)
		require.NoError(t, merged.Validate(context.Background()))
	})

	t.Run("numeric uniqueness suffix reclaims natural when free", func(t *testing.T) {
		generated := issue84Doc(map[string]*openapi3.PathItem{
			"/a":  {Get: issue84Op("getA")},
			"/a/": {Get: issue84Op("getA2")},
		})
		base := issue84Doc(map[string]*openapi3.PathItem{
			"/a": {Get: issue84Op("fetchA")},
		})
		merged := MergePreserving(base, generated)
		ids := operationIDsByEndpoint(merged)
		require.Equal(t, "fetchA", ids["GET /a"])
		require.Equal(t, "getA", ids["GET /a/"])
		require.Equal(t, "getA2", generated.Paths.Value("/a/").Get.OperationID)
		requireUniqueNonEmptyIDs(t, merged)
		require.NoError(t, merged.Validate(context.Background()))
	})

	t.Run("constructed slash-segment natural is not stripped when sibling has numeric suffix", func(t *testing.T) {
		generated := issue84Doc(map[string]*openapi3.PathItem{
			"/a":        {Get: issue84Op("getA")},
			"/a/":       {Get: issue84Op("getA2")},
			"/a/slash/": {Get: issue84Op("getASlash")},
		})
		base := issue84Doc(map[string]*openapi3.PathItem{
			"/a":     {Get: issue84Op("fetchA")},
			"/other": {Get: issue84Op("fetchOther")},
		})
		merged := MergePreserving(base, generated)
		ids := operationIDsByEndpoint(merged)
		require.Equal(t, "fetchA", ids["GET /a"])
		require.Equal(t, "getA", ids["GET /a/"])
		require.Equal(t, "getASlash", ids["GET /a/slash/"])
		require.Equal(t, "fetchOther", ids["GET /other"])
		requireUniqueNonEmptyIDs(t, merged)
		require.NoError(t, merged.Validate(context.Background()))
	})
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

func requireDocumentWideUniqueIDs(t *testing.T, doc *openapi3.T) {
	t.Helper()
	id, loc1, loc2 := firstDuplicateOperationID(doc)
	if id != "" {
		t.Fatalf("duplicate operationId %q for %s and %s", id, loc1, loc2)
	}
}

// firstDuplicateOperationID records every authored operation location.
// Each inline callback or path-item occurrence is recorded and nested
// callbacks are walked, including when the same *Callback or *PathItem
// pointer appears at a second field. Objects on the active walk path are
// skipped (cycles, not a second location). A $ref to components.callbacks
// is one authored callback at the target. PathItems with a non-empty $ref
// serialize as that reference only, so their resolved operations are not
// recorded.
func firstDuplicateOperationID(doc *openapi3.T) (id, loc1, loc2 string) {
	if doc == nil {
		return "", "", ""
	}
	seen := map[string]string{}
	record := func(loc, opID string) {
		if opID == "" || id != "" {
			return
		}
		if prev, ok := seen[opID]; ok {
			id, loc1, loc2 = opID, prev, loc
			return
		}
		seen[opID] = loc
	}
	walkingCB := map[*openapi3.Callback]struct{}{}
	walkingItem := map[*openapi3.PathItem]struct{}{}
	var walkOp func(loc string, op *openapi3.Operation)
	var walkItem func(loc string, item *openapi3.PathItem)
	var walkCB func(loc string, cb *openapi3.Callback)
	walkCallbackRef := func(loc string, ref *openapi3.CallbackRef) {
		if ref == nil {
			return
		}
		if ref.Ref != "" {
			// $ref (typically #/components/callbacks/...): one authored
			// callback at the target, matching serialization of only the
			// reference at this location.
			return
		}
		walkCB(loc, ref.Value)
	}
	walkOp = func(loc string, op *openapi3.Operation) {
		if op == nil {
			return
		}
		record(loc, op.OperationID)
		for name, ref := range op.Callbacks {
			walkCallbackRef(loc+"/callbacks/"+name, ref)
		}
	}
	walkItem = func(loc string, item *openapi3.PathItem) {
		if item == nil {
			return
		}
		if item.Ref != "" {
			// Serialized as {"$ref": ...} only; resolved operations are
			// recorded at the target, not at this alias.
			return
		}
		if _, loop := walkingItem[item]; loop {
			return
		}
		walkingItem[item] = struct{}{}
		for method, op := range item.Operations() {
			walkOp(loc+" "+method, op)
		}
		delete(walkingItem, item)
	}
	walkCB = func(loc string, cb *openapi3.Callback) {
		if cb == nil {
			return
		}
		if _, loop := walkingCB[cb]; loop {
			return
		}
		walkingCB[cb] = struct{}{}
		for _, k := range cb.Keys() {
			walkItem(loc+"["+k+"]", cb.Value(k))
		}
		delete(walkingCB, cb)
	}
	if doc.Paths != nil {
		for path, item := range doc.Paths.Map() {
			walkItem(path, item)
		}
	}
	if doc.Components != nil {
		for name, ref := range doc.Components.Callbacks {
			walkCallbackRef("components.callbacks."+name, ref)
		}
	}
	for name, item := range doc.Webhooks {
		walkItem("webhooks."+name, item)
	}
	return id, loc1, loc2
}

func TestRequireDocumentWideUniqueIDs_SharedPointerTwoCallbackLocations(t *testing.T) {
	shared := issue84Op("dup")
	post := issue84Op("postC")
	post.Callbacks = openapi3.Callbacks{
		"a": {Value: openapi3.NewCallback(
			openapi3.WithCallback("/h1", &openapi3.PathItem{Post: shared}),
		)},
		"b": {Value: openapi3.NewCallback(
			openapi3.WithCallback("/h2", &openapi3.PathItem{Post: shared}),
		)},
	}
	doc := issue84Doc(map[string]*openapi3.PathItem{
		"/c": {Post: post},
	})
	id, loc1, loc2 := firstDuplicateOperationID(doc)
	require.Equal(t, "dup", id)
	require.NotEmpty(t, loc1)
	require.NotEmpty(t, loc2)
	require.NotEqual(t, loc1, loc2)
}

func TestMergePreserving_ExplicitNamedRouteNotReclaimed(t *testing.T) {
	t.Run("named getA2 on /a/ stays getA2 when merged with unrelated base", func(t *testing.T) {
		generated := FromSpec(&extract.Spec{
			Title:   "gen",
			Version: "1.0.0",
			Routes: []extract.Route{
				{Method: http.MethodGet, Path: "/a/", Name: "getA2"},
			},
		})
		require.Equal(t, "getA2", generated.Paths.Value("/a/").Get.OperationID)
		genOp := generated.Paths.Value("/a/").Get

		base := issue84Doc(map[string]*openapi3.PathItem{
			"/health": {Get: issue84Op("getHealth")},
		})
		baseHealth := base.Paths.Value("/health").Get

		merged := MergePreserving(base, generated)
		require.Equal(t, "getA2", merged.Paths.Value("/a/").Get.OperationID)
		require.Equal(t, "getHealth", merged.Paths.Value("/health").Get.OperationID)
		require.Equal(t, "getA2", genOp.OperationID)
		require.Same(t, genOp, generated.Paths.Value("/a/").Get)
		require.Equal(t, "getHealth", baseHealth.OperationID)
		require.Same(t, baseHealth, base.Paths.Value("/health").Get)
		requireUniqueNonEmptyIDs(t, merged)
		requireNoInternalProvenanceLeak(t, merged)
		require.NoError(t, merged.Validate(context.Background()))
	})

	t.Run("genuine allocator getA2 on /a/ is reclaimed to getA", func(t *testing.T) {
		generated := FromSpec(&extract.Spec{
			Title:   "gen",
			Version: "1.0.0",
			Routes: []extract.Route{
				{Method: http.MethodGet, Path: "/a"},
				{Method: http.MethodGet, Path: "/a/"},
				{Method: http.MethodGet, Path: "/a/slash/"},
			},
		})
		require.Equal(t, "getA", generated.Paths.Value("/a").Get.OperationID)
		require.Equal(t, "getA2", generated.Paths.Value("/a/").Get.OperationID)
		require.Equal(t, "getASlash", generated.Paths.Value("/a/slash/").Get.OperationID)

		base := issue84Doc(map[string]*openapi3.PathItem{
			"/a": {Get: issue84Op("fetchA")},
		})
		merged := MergePreserving(base, generated)
		ids := operationIDsByEndpoint(merged)
		require.Equal(t, "fetchA", ids["GET /a"])
		require.Equal(t, "getA", ids["GET /a/"])
		require.Equal(t, "getASlash", ids["GET /a/slash/"])
		require.Equal(t, "getA2", generated.Paths.Value("/a/").Get.OperationID)
		requireUniqueNonEmptyIDs(t, merged)
		require.NoError(t, merged.Validate(context.Background()))
	})

	t.Run("named id that collides is still renamed", func(t *testing.T) {
		generated := FromSpec(&extract.Spec{
			Title:   "gen",
			Version: "1.0.0",
			Routes: []extract.Route{
				{Method: http.MethodGet, Path: "/a/", Name: "getA2"},
			},
		})
		require.Equal(t, "getA2", generated.Paths.Value("/a/").Get.OperationID)
		genOp := generated.Paths.Value("/a/").Get

		base := issue84Doc(map[string]*openapi3.PathItem{
			"/health": {Get: issue84Op("getA2")},
		})
		merged := MergePreserving(base, generated)
		require.Equal(t, "getA2", merged.Paths.Value("/health").Get.OperationID)
		require.Equal(t, "getA2Slash", merged.Paths.Value("/a/").Get.OperationID)
		require.NotEqual(t, "getA", merged.Paths.Value("/a/").Get.OperationID)
		require.Equal(t, "getA2", genOp.OperationID)
		require.Same(t, genOp, generated.Paths.Value("/a/").Get)
		requireUniqueNonEmptyIDs(t, merged)
		requireNoInternalProvenanceLeak(t, merged)
		require.NoError(t, merged.Validate(context.Background()))
	})

	t.Run("named Slash id on trailing-slash path is not reclaimed", func(t *testing.T) {
		generated := FromSpec(&extract.Spec{
			Title:   "gen",
			Version: "1.0.0",
			Routes: []extract.Route{
				{Method: http.MethodGet, Path: "/a/", Name: "getASlash"},
			},
		})
		require.Equal(t, "getASlash", generated.Paths.Value("/a/").Get.OperationID)

		base := issue84Doc(map[string]*openapi3.PathItem{
			"/health": {Get: issue84Op("getHealth")},
		})
		merged := MergePreserving(base, generated)
		require.Equal(t, "getASlash", merged.Paths.Value("/a/").Get.OperationID)
		require.Equal(t, "getHealth", merged.Paths.Value("/health").Get.OperationID)
		require.Equal(t, "getASlash", generated.Paths.Value("/a/").Get.OperationID)
		requireUniqueNonEmptyIDs(t, merged)
		require.NoError(t, merged.Validate(context.Background()))
	})

	t.Run("named numeric suffix on slash-segment path is not reclaimed", func(t *testing.T) {
		generated := FromSpec(&extract.Spec{
			Title:   "gen",
			Version: "1.0.0",
			Routes: []extract.Route{
				{Method: http.MethodGet, Path: "/a/slash/", Name: "getASlash2"},
			},
		})
		require.Equal(t, "getASlash2", generated.Paths.Value("/a/slash/").Get.OperationID)

		base := issue84Doc(map[string]*openapi3.PathItem{
			"/health": {Get: issue84Op("getHealth")},
		})
		merged := MergePreserving(base, generated)
		require.Equal(t, "getASlash2", merged.Paths.Value("/a/slash/").Get.OperationID)
		require.NotEqual(t, "getASlash", merged.Paths.Value("/a/slash/").Get.OperationID)
		requireUniqueNonEmptyIDs(t, merged)
		require.NoError(t, merged.Validate(context.Background()))
	})
}

func TestMergePreserving_CallbackAliasThroughWebhookFollowsPath(t *testing.T) {
	newDoc := func(withZero bool) (*openapi3.T, *openapi3.Operation, *openapi3.PathItem) {
		aOp := issue84Op("dup")
		host := issue84Op("host")
		hook := &openapi3.PathItem{Ref: "#/webhooks/w", Get: aOp}
		host.Callbacks = openapi3.Callbacks{
			"on": {Value: openapi3.NewCallback(openapi3.WithCallback("/hook", hook))},
		}
		w := &openapi3.PathItem{Ref: "#/paths/~1a", Get: aOp}
		paths := map[string]*openapi3.PathItem{
			"/a": {Get: aOp},
			"/c": {Post: host},
		}
		if withZero {
			paths["/0"] = &openapi3.PathItem{Get: issue84Op("dup")}
		}
		doc := issue84Doc(paths)
		doc.OpenAPI = Version311
		doc.Webhooks = map[string]*openapi3.PathItem{"w": w}
		return doc, aOp, hook
	}

	t.Run("webhook chain does not reserve so path keeps id", func(t *testing.T) {
		doc, aOp, hook := newDoc(false)
		merged := MergePreserving(nil, doc)
		require.Equal(t, "dup", aOp.OperationID)
		require.Same(t, aOp, doc.Paths.Value("/a").Get)
		require.Same(t, hook, doc.Paths.Value("/c").Post.Callbacks["on"].Value.Value("/hook"))
		require.Equal(t, "dup", hook.Get.OperationID)
		require.Equal(t, "#/webhooks/w", hook.Ref)
		require.Equal(t, "#/paths/~1a", doc.Webhooks["w"].Ref)

		require.Equal(t, "dup", merged.Paths.Value("/a").Get.OperationID)
		require.Equal(t, "dup", merged.Webhooks["w"].Get.OperationID)
		gotHook := merged.Paths.Value("/c").Post.Callbacks["on"].Value.Value("/hook")
		require.Equal(t, "#/webhooks/w", gotHook.Ref)
		require.Equal(t, "dup", gotHook.Get.OperationID)
		require.Equal(t, "#/paths/~1a", merged.Webhooks["w"].Ref)
		requireDocumentWideUniqueIDs(t, merged)
		require.NoError(t, merged.Validate(context.Background()))
	})

	t.Run("renamed path is followed through webhook to callback", func(t *testing.T) {
		doc, aOp, hook := newDoc(true)
		merged := MergePreserving(nil, doc)
		require.Equal(t, "dup", aOp.OperationID)
		require.Equal(t, "dup", hook.Get.OperationID)
		require.Same(t, hook, doc.Paths.Value("/c").Post.Callbacks["on"].Value.Value("/hook"))

		require.Equal(t, "dup", merged.Paths.Value("/0").Get.OperationID)
		require.Equal(t, "dup2", merged.Paths.Value("/a").Get.OperationID)
		require.Equal(t, "dup2", merged.Webhooks["w"].Get.OperationID)
		gotHook := merged.Paths.Value("/c").Post.Callbacks["on"].Value.Value("/hook")
		require.Equal(t, "#/webhooks/w", gotHook.Ref)
		require.Equal(t, "dup2", gotHook.Get.OperationID)
		require.Equal(t, "#/paths/~1a", merged.Webhooks["w"].Ref)
		requireDocumentWideUniqueIDs(t, merged)
		require.NoError(t, merged.Validate(context.Background()))

		raw, err := json.Marshal(merged)
		require.NoError(t, err)
		var asMap map[string]any
		require.NoError(t, json.Unmarshal(raw, &asMap))
		hookJSON := asMap["paths"].(map[string]any)["/c"].(map[string]any)["post"].(map[string]any)["callbacks"].(map[string]any)["on"].(map[string]any)["/hook"].(map[string]any)
		require.Equal(t, "#/webhooks/w", hookJSON["$ref"])
		require.NotContains(t, hookJSON, "get")
	})

	t.Run("self-ref webhook cycle does not hang", func(t *testing.T) {
		aOp := issue84Op("keep")
		w := &openapi3.PathItem{Ref: "#/webhooks/w"}
		doc := issue84Doc(map[string]*openapi3.PathItem{
			"/a": {Get: aOp},
			"/z": {Get: issue84Op("dup")},
			"/0": {Get: issue84Op("dup")},
		})
		doc.OpenAPI = Version311
		doc.Webhooks = map[string]*openapi3.PathItem{"w": w}
		merged := MergePreserving(nil, doc)
		require.Equal(t, "keep", merged.Paths.Value("/a").Get.OperationID)
		require.Equal(t, "dup", merged.Paths.Value("/0").Get.OperationID)
		require.Equal(t, "dup2", merged.Paths.Value("/z").Get.OperationID)
		require.Equal(t, "keep", aOp.OperationID)
		require.Equal(t, "#/webhooks/w", merged.Webhooks["w"].Ref)
	})
}

func TestMergePreserving_NestedCallbackAliasChainFollowsFinalOperations(t *testing.T) {
	attachAlias := func(op *openapi3.Operation, name, ref string, resolved *openapi3.Operation) {
		item := &openapi3.PathItem{Ref: ref, Get: resolved}
		op.Callbacks = openapi3.Callbacks{
			name: {Value: openapi3.NewCallback(openapi3.WithCallback("/hook", item))},
		}
	}

	t.Run("outer alias follows inner retarget of un-renamed target", func(t *testing.T) {
		zOp := issue84Op("dup")
		aOp := issue84Op("a")
		attachAlias(aOp, "toZ", "#/paths/~1z", zOp)
		bOp := issue84Op("b")
		attachAlias(bOp, "toA", "#/paths/~1a", aOp)
		zeroOp := issue84Op("dup")
		doc := issue84Doc(map[string]*openapi3.PathItem{
			"/0": {Get: zeroOp},
			"/a": {Get: aOp},
			"/b": {Get: bOp},
			"/z": {Get: zOp},
		})

		merged := MergePreserving(nil, doc)
		require.Equal(t, "dup", zOp.OperationID)
		require.Equal(t, "dup", aOp.Callbacks["toZ"].Value.Value("/hook").Get.OperationID)
		require.Same(t, aOp, doc.Paths.Value("/a").Get)
		require.Same(t, bOp, doc.Paths.Value("/b").Get)

		require.Equal(t, "dup", merged.Paths.Value("/0").Get.OperationID)
		require.Equal(t, "dup2", merged.Paths.Value("/z").Get.OperationID)
		aHook := merged.Paths.Value("/a").Get.Callbacks["toZ"].Value.Value("/hook")
		require.Equal(t, "#/paths/~1z", aHook.Ref)
		require.Equal(t, "dup2", aHook.Get.OperationID)

		bHook := merged.Paths.Value("/b").Get.Callbacks["toA"].Value.Value("/hook")
		require.Equal(t, "#/paths/~1a", bHook.Ref)
		require.Equal(t, "a", bHook.Get.OperationID)
		nested := bHook.Get.Callbacks["toZ"].Value.Value("/hook")
		require.Equal(t, "#/paths/~1z", nested.Ref)
		require.Equal(t, "dup2", nested.Get.OperationID, "outer alias must see inner callback after retarget")
		requireDocumentWideUniqueIDs(t, merged)
		require.NoError(t, merged.Validate(context.Background()))
	})

	t.Run("deeper chain processed outer-first still uses final copies", func(t *testing.T) {
		zOp := issue84Op("dup")
		yOp := issue84Op("y")
		attachAlias(yOp, "toZ", "#/paths/~1z", zOp)
		xOp := issue84Op("x")
		attachAlias(xOp, "toY", "#/paths/~1y", yOp)
		wOp := issue84Op("w")
		attachAlias(wOp, "toX", "#/paths/~1x", xOp)
		doc := issue84Doc(map[string]*openapi3.PathItem{
			"/0": {Get: issue84Op("dup")},
			"/w": {Get: wOp},
			"/x": {Get: xOp},
			"/y": {Get: yOp},
			"/z": {Get: zOp},
		})

		merged := MergePreserving(nil, doc)
		require.Equal(t, "dup", zOp.OperationID)
		require.Equal(t, "dup", merged.Paths.Value("/0").Get.OperationID)
		require.Equal(t, "dup2", merged.Paths.Value("/z").Get.OperationID)

		yHook := merged.Paths.Value("/y").Get.Callbacks["toZ"].Value.Value("/hook")
		require.Equal(t, "dup2", yHook.Get.OperationID)

		xHook := merged.Paths.Value("/x").Get.Callbacks["toY"].Value.Value("/hook")
		require.Equal(t, "y", xHook.Get.OperationID)
		require.Equal(t, "dup2", xHook.Get.Callbacks["toZ"].Value.Value("/hook").Get.OperationID)

		wHook := merged.Paths.Value("/w").Get.Callbacks["toX"].Value.Value("/hook")
		require.Equal(t, "x", wHook.Get.OperationID)
		require.Equal(t, "y", wHook.Get.Callbacks["toY"].Value.Value("/hook").Get.OperationID)
		require.Equal(t, "dup2", wHook.Get.Callbacks["toY"].Value.Value("/hook").Get.Callbacks["toZ"].Value.Value("/hook").Get.OperationID)

		require.Equal(t, "dup", doc.Paths.Value("/y").Get.Callbacks["toZ"].Value.Value("/hook").Get.OperationID)
		require.Same(t, xOp, doc.Paths.Value("/x").Get)
		requireDocumentWideUniqueIDs(t, merged)
		require.NoError(t, merged.Validate(context.Background()))
	})
}

func TestFirstDuplicateOperationID_SharedInlineCallbackPointer(t *testing.T) {
	sharedCB := openapi3.NewCallback(
		openapi3.WithCallback("/h", &openapi3.PathItem{Post: issue84Op("dup")}),
	)
	post := issue84Op("postC")
	post.Callbacks = openapi3.Callbacks{
		"a": {Value: sharedCB},
		"b": {Value: sharedCB},
	}
	doc := issue84Doc(map[string]*openapi3.PathItem{
		"/c": {Post: post},
	})
	id, loc1, loc2 := firstDuplicateOperationID(doc)
	require.Equal(t, "dup", id)
	require.NotEmpty(t, loc1)
	require.NotEmpty(t, loc2)
	require.NotEqual(t, loc1, loc2)
	require.Contains(t, loc1+loc2, "callbacks/a")
	require.Contains(t, loc1+loc2, "callbacks/b")
}

func TestFirstDuplicateOperationID_CallbackPathAliasNotRecorded(t *testing.T) {
	op := issue84Op("dup")
	host := issue84Op("host")
	host.Callbacks = openapi3.Callbacks{
		"on": {Value: openapi3.NewCallback(openapi3.WithCallback("/hook", &openapi3.PathItem{
			Ref: "#/paths/~1a",
			Get: op,
		}))},
	}
	doc := issue84Doc(map[string]*openapi3.PathItem{
		"/a": {Get: op},
		"/c": {Post: host},
	})
	id, loc1, loc2 := firstDuplicateOperationID(doc)
	require.Empty(t, id, "callback path alias must not count as a second location, got %s and %s", loc1, loc2)
}

func TestFirstDuplicateOperationID_ComponentCallbackRefIsOneLocation(t *testing.T) {
	cb := openapi3.NewCallback(
		openapi3.WithCallback("/h", &openapi3.PathItem{Post: issue84Op("dup")}),
	)
	post := issue84Op("postC")
	post.Callbacks = openapi3.Callbacks{
		"on": {Ref: "#/components/callbacks/shared", Value: cb},
	}
	doc := issue84Doc(map[string]*openapi3.PathItem{
		"/c": {Post: post},
	})
	doc.Components = &openapi3.Components{
		Callbacks: openapi3.Callbacks{
			"shared": {Value: cb},
		},
	}
	id, loc1, loc2 := firstDuplicateOperationID(doc)
	require.Empty(t, id, "component callback $ref must be one authored location, got %s and %s", loc1, loc2)
}

func TestFirstDuplicateOperationID_InlineCallbackCycleNotDuplicate(t *testing.T) {
	cyc := openapi3.NewCallback()
	cop := issue84Op("cyc")
	cop.Callbacks = openapi3.Callbacks{"self": {Value: cyc}}
	cyc.Set("/c", &openapi3.PathItem{Post: cop})
	host := issue84Op("host")
	host.Callbacks = openapi3.Callbacks{"c": {Value: cyc}}
	doc := issue84Doc(map[string]*openapi3.PathItem{
		"/h": {Post: host},
	})
	id, loc1, loc2 := firstDuplicateOperationID(doc)
	require.Empty(t, id, "self-referential inline callback must not count as a duplicate, got %s and %s", loc1, loc2)
}

func TestFirstDuplicateOperationID_NestedUnderSharedInlineCallback(t *testing.T) {
	nested := issue84Op("dup")
	parent := issue84Op("")
	parent.Callbacks = openapi3.Callbacks{
		"n": {Value: openapi3.NewCallback(
			openapi3.WithCallback("/n", &openapi3.PathItem{Post: nested}),
		)},
	}
	sharedCB := openapi3.NewCallback(
		openapi3.WithCallback("/h", &openapi3.PathItem{Post: parent}),
	)
	post := issue84Op("postC")
	post.Callbacks = openapi3.Callbacks{
		"a": {Value: sharedCB},
		"b": {Value: sharedCB},
	}
	doc := issue84Doc(map[string]*openapi3.PathItem{
		"/c": {Post: post},
	})
	id, loc1, loc2 := firstDuplicateOperationID(doc)
	require.Equal(t, "dup", id)
	require.NotEmpty(t, loc1)
	require.NotEmpty(t, loc2)
	require.NotEqual(t, loc1, loc2)
	require.Contains(t, loc1+loc2, "callbacks/a")
	require.Contains(t, loc1+loc2, "callbacks/b")
}

func TestFirstDuplicateOperationID_NestedUnderSharedCallbackPathItem(t *testing.T) {
	nested := issue84Op("dup")
	parent := issue84Op("")
	parent.Callbacks = openapi3.Callbacks{
		"n": {Value: openapi3.NewCallback(
			openapi3.WithCallback("/n", &openapi3.PathItem{Post: nested}),
		)},
	}
	sharedItem := &openapi3.PathItem{Post: parent}
	post := issue84Op("postC")
	post.Callbacks = openapi3.Callbacks{
		"a": {Value: openapi3.NewCallback(openapi3.WithCallback("/h1", sharedItem))},
		"b": {Value: openapi3.NewCallback(openapi3.WithCallback("/h2", sharedItem))},
	}
	doc := issue84Doc(map[string]*openapi3.PathItem{
		"/c": {Post: post},
	})
	id, loc1, loc2 := firstDuplicateOperationID(doc)
	require.Equal(t, "dup", id)
	require.NotEmpty(t, loc1)
	require.NotEmpty(t, loc2)
	require.NotEqual(t, loc1, loc2)
	require.Contains(t, loc1+loc2, "callbacks/a")
	require.Contains(t, loc1+loc2, "callbacks/b")
}

func requireNoInternalProvenanceLeak(t *testing.T, doc *openapi3.T) {
	t.Helper()
	raw, err := json.Marshal(doc)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "explicitNamed")
	require.NotContains(t, string(raw), "namedRoute")
	yamlRaw, err := MarshalYAML(doc)
	require.NoError(t, err)
	require.NotContains(t, string(yamlRaw), "explicitNamed")
	require.NotContains(t, string(yamlRaw), "namedRoute")
}
