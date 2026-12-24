package openapi

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/getkin/kin-openapi/openapi3"
	"github.com/stretchr/testify/require"
)

const cyclicCallbackAliasYAML = `
openapi: 3.0.3
info:
  title: cycle
  version: 1.0.0
paths:
  /0:
    get:
      operationId: dup
      responses:
        '200':
          description: ok
  /a:
    get:
      operationId: dup
      responses:
        '200':
          description: ok
    post:
      operationId: postA
      callbacks:
        toB:
          /hook:
            $ref: '#/paths/~1b'
      responses:
        '200':
          description: ok
  /b:
    get:
      operationId: b
      callbacks:
        toA:
          /hook:
            $ref: '#/paths/~1a'
      responses:
        '200':
          description: ok
`

func loadCyclicCallbackAliasDoc(t *testing.T) *openapi3.T {
	t.Helper()
	doc, err := openapi3.NewLoader().LoadFromData([]byte(cyclicCallbackAliasYAML))
	require.NoError(t, err)
	require.Equal(t, "dup", doc.Paths.Value("/0").Get.OperationID)
	require.Equal(t, "dup", doc.Paths.Value("/a").Get.OperationID)
	require.Equal(t, "postA", doc.Paths.Value("/a").Post.OperationID)
	require.Equal(t, "b", doc.Paths.Value("/b").Get.OperationID)
	toB := doc.Paths.Value("/a").Post.Callbacks["toB"].Value.Value("/hook")
	require.Equal(t, "#/paths/~1b", toB.Ref)
	toA := doc.Paths.Value("/b").Get.Callbacks["toA"].Value.Value("/hook")
	require.Equal(t, "#/paths/~1a", toA.Ref)
	require.Same(t, doc.Paths.Value("/a").Get, toA.Get)
	require.Same(t, doc.Paths.Value("/a").Post, toA.Post)
	return doc
}

func followCallbackPathAlias(t *testing.T, op *openapi3.Operation, name, wantRef string) *openapi3.PathItem {
	t.Helper()
	require.NotNil(t, op)
	require.Contains(t, op.Callbacks, name)
	item := op.Callbacks[name].Value.Value("/hook")
	require.NotNil(t, item)
	require.Equal(t, wantRef, item.Ref)
	return item
}

func followCycleToAliasA(t *testing.T, aItem *openapi3.PathItem) *openapi3.PathItem {
	t.Helper()
	aliasB := followCallbackPathAlias(t, aItem.Post, "toB", "#/paths/~1b")
	require.NotNil(t, aliasB.Get)
	return followCallbackPathAlias(t, aliasB.Get, "toA", "#/paths/~1a")
}

func assertCyclicCallbackAliasesFinal(t *testing.T, merged *openapi3.T) {
	t.Helper()
	topA := merged.Paths.Value("/a")
	topB := merged.Paths.Value("/b")
	require.Equal(t, "dup", merged.Paths.Value("/0").Get.OperationID)
	require.Equal(t, "dup2", topA.Get.OperationID)
	require.Equal(t, "postA", topA.Post.OperationID)
	require.Equal(t, "b", topB.Get.OperationID)

	aliasA := followCycleToAliasA(t, topA)
	require.NotNil(t, aliasA.Get)
	require.NotNil(t, aliasA.Post)
	require.Equal(t, "dup2", aliasA.Get.OperationID)
	require.Equal(t, "postA", aliasA.Post.OperationID)
	require.Same(t, topA.Get, aliasA.Get)
	require.Same(t, topA.Post, aliasA.Post)

	aliasB := followCallbackPathAlias(t, topA.Post, "toB", "#/paths/~1b")
	require.Same(t, topB.Get, aliasB.Get)

	aliasA2 := followCycleToAliasA(t, aliasA)
	require.Same(t, aliasA.Get, aliasA2.Get)
	require.Same(t, aliasA.Post, aliasA2.Post)
	require.Equal(t, "dup2", aliasA2.Get.OperationID)
	require.Equal(t, "postA", aliasA2.Post.OperationID)
	require.Same(t, topA.Get, aliasA2.Get)
	require.Same(t, topA.Post, aliasA2.Post)

	aliasB2 := followCallbackPathAlias(t, aliasA2.Post, "toB", "#/paths/~1b")
	require.Same(t, topB.Get, aliasB2.Get)
	require.Equal(t, "b", aliasB2.Get.OperationID)

	raw, err := json.Marshal(merged)
	require.NoError(t, err)
	var asMap map[string]any
	require.NoError(t, json.Unmarshal(raw, &asMap))
	paths := asMap["paths"].(map[string]any)
	toBJSON := paths["/a"].(map[string]any)["post"].(map[string]any)["callbacks"].(map[string]any)["toB"].(map[string]any)["/hook"].(map[string]any)
	require.Equal(t, "#/paths/~1b", toBJSON["$ref"])
	require.NotContains(t, toBJSON, "get")
	require.NotContains(t, toBJSON, "post")
	toAJSON := paths["/b"].(map[string]any)["get"].(map[string]any)["callbacks"].(map[string]any)["toA"].(map[string]any)["/hook"].(map[string]any)
	require.Equal(t, "#/paths/~1a", toAJSON["$ref"])
	require.NotContains(t, toAJSON, "get")
	require.NotContains(t, toAJSON, "post")

	requireDocumentWideUniqueIDs(t, merged)
	require.NoError(t, merged.Validate(context.Background()))
}

func assertCyclicCallbackAliasInputUnchanged(t *testing.T, doc *openapi3.T, a, b *openapi3.PathItem, aGet, aPost, bGet *openapi3.Operation) {
	t.Helper()
	require.Same(t, a, doc.Paths.Value("/a"))
	require.Same(t, b, doc.Paths.Value("/b"))
	require.Same(t, aGet, doc.Paths.Value("/a").Get)
	require.Same(t, aPost, doc.Paths.Value("/a").Post)
	require.Same(t, bGet, doc.Paths.Value("/b").Get)
	require.Equal(t, "dup", aGet.OperationID)
	require.Equal(t, "postA", aPost.OperationID)
	require.Equal(t, "b", bGet.OperationID)
	require.Equal(t, "#/paths/~1b", aPost.Callbacks["toB"].Value.Value("/hook").Ref)
	require.Equal(t, "#/paths/~1a", bGet.Callbacks["toA"].Value.Value("/hook").Ref)
	require.Equal(t, "dup", aPost.Callbacks["toB"].Value.Value("/hook").Get.Callbacks["toA"].Value.Value("/hook").Get.OperationID)
}

func TestMergePreserving_CyclicCallbackAliasFollowsFinalOperations(t *testing.T) {
	t.Run("MergePreserving(nil, doc)", func(t *testing.T) {
		doc := loadCyclicCallbackAliasDoc(t)
		a, b := doc.Paths.Value("/a"), doc.Paths.Value("/b")
		aGet, aPost, bGet := a.Get, a.Post, b.Get
		merged := MergePreserving(nil, doc)
		assertCyclicCallbackAliasInputUnchanged(t, doc, a, b, aGet, aPost, bGet)
		assertCyclicCallbackAliasesFinal(t, merged)
	})

	t.Run("overlay merge", func(t *testing.T) {
		doc := loadCyclicCallbackAliasDoc(t)
		a, b := doc.Paths.Value("/a"), doc.Paths.Value("/b")
		aGet, aPost, bGet := a.Get, a.Post, b.Get
		base := issue84Doc(map[string]*openapi3.PathItem{
			"/health": {Get: issue84Op("getHealth")},
		})
		baseHealth := base.Paths.Value("/health").Get
		merged := MergePreserving(base, doc)
		assertCyclicCallbackAliasInputUnchanged(t, doc, a, b, aGet, aPost, bGet)
		require.Equal(t, "getHealth", baseHealth.OperationID)
		require.Same(t, baseHealth, base.Paths.Value("/health").Get)
		require.Equal(t, "getHealth", merged.Paths.Value("/health").Get.OperationID)
		assertCyclicCallbackAliasesFinal(t, merged)
	})
}

func attachResponseLink(op *openapi3.Operation, name, operationID string) *openapi3.Link {
	link := &openapi3.Link{OperationID: operationID}
	resp := op.Responses.Value("200")
	if resp.Value.Links == nil {
		resp.Value.Links = openapi3.Links{}
	}
	resp.Value.Links[name] = &openapi3.LinkRef{Value: link}
	return link
}

func TestMergePreserving_RewritesStaleLinkOperationIDs(t *testing.T) {
	t.Run("reclaimed Slash suffix getASlash follows to getA", func(t *testing.T) {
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
		pathLink := attachResponseLink(generated.Paths.Value("/a").Get, "next", "getASlash")
		refLink := &openapi3.Link{OperationRef: "#/paths/~1a~1"}
		generated.Paths.Value("/a").Get.Responses.Value("200").Value.Links["byRef"] = &openapi3.LinkRef{Value: refLink}

		desc := "ok"
		cbOp := issue84Op("cbHost")
		cbTarget := issue84Op("cbOp")
		cbLink := attachResponseLink(cbTarget, "next", "getASlash")
		cbOp.Callbacks = openapi3.Callbacks{
			"on": {Value: openapi3.NewCallback(openapi3.WithCallback("/hook", &openapi3.PathItem{Post: cbTarget}))},
		}
		generated.Paths.Set("/c", &openapi3.PathItem{Post: cbOp})

		compLink := &openapi3.Link{OperationID: "getASlash"}
		compRespLink := &openapi3.Link{OperationID: "getASlash"}
		generated.Components.Links = openapi3.Links{
			"ToSlash": {Value: compLink},
		}
		generated.Components.Responses = openapi3.ResponseBodies{
			"OK": {Value: &openapi3.Response{
				Description: &desc,
				Links:       openapi3.Links{"next": {Value: compRespLink}},
			}},
		}

		whOp := issue84Op("hookOp")
		whLink := attachResponseLink(whOp, "next", "getASlash")
		generated.OpenAPI = Version311
		generated.Webhooks = map[string]*openapi3.PathItem{"h": {Post: whOp}}

		base := issue84Doc(map[string]*openapi3.PathItem{
			"/a": {Get: issue84Op("fetchA")},
		})
		baseA := base.Paths.Value("/a").Get

		merged := MergePreserving(base, generated)
		ids := operationIDsByEndpoint(merged)
		require.Equal(t, "fetchA", ids["GET /a"])
		require.Equal(t, "getA", ids["GET /a/"])

		gotPath := merged.Paths.Value("/a").Get.Responses.Value("200").Value.Links["next"].Value
		require.Equal(t, "getA", gotPath.OperationID)
		require.Empty(t, gotPath.OperationRef)
		gotRef := merged.Paths.Value("/a").Get.Responses.Value("200").Value.Links["byRef"].Value
		require.Equal(t, "#/paths/~1a~1", gotRef.OperationRef)
		require.Empty(t, gotRef.OperationID)
		require.Equal(t, "getA", merged.Components.Links["ToSlash"].Value.OperationID)
		require.Equal(t, "getA", merged.Components.Responses["OK"].Value.Links["next"].Value.OperationID)
		gotCB := merged.Paths.Value("/c").Post.Callbacks["on"].Value.Value("/hook").Post.Responses.Value("200").Value.Links["next"].Value
		require.Equal(t, "getA", gotCB.OperationID)
		require.Equal(t, "getA", merged.Webhooks["h"].Post.Responses.Value("200").Value.Links["next"].Value.OperationID)

		require.Equal(t, "getASlash", pathLink.OperationID)
		require.Empty(t, pathLink.OperationRef)
		require.Same(t, pathLink, generated.Paths.Value("/a").Get.Responses.Value("200").Value.Links["next"].Value)
		require.Equal(t, "#/paths/~1a~1", refLink.OperationRef)
		require.Same(t, refLink, generated.Paths.Value("/a").Get.Responses.Value("200").Value.Links["byRef"].Value)
		require.Equal(t, "getASlash", cbLink.OperationID)
		require.Equal(t, "getASlash", compLink.OperationID)
		require.Equal(t, "getASlash", compRespLink.OperationID)
		require.Equal(t, "getASlash", whLink.OperationID)
		require.Same(t, baseA, base.Paths.Value("/a").Get)
		require.Equal(t, "fetchA", baseA.OperationID)
		require.Equal(t, "getASlash", generated.Paths.Value("/a/").Get.OperationID)
		require.NoError(t, merged.Validate(context.Background()))
	})

	t.Run("numeric-suffix reclaim getA2 follows to getA", func(t *testing.T) {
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
		orig := attachResponseLink(generated.Paths.Value("/a").Get, "next", "getA2")

		base := issue84Doc(map[string]*openapi3.PathItem{
			"/a": {Get: issue84Op("fetchA")},
		})
		merged := MergePreserving(base, generated)
		ids := operationIDsByEndpoint(merged)
		require.Equal(t, "fetchA", ids["GET /a"])
		require.Equal(t, "getA", ids["GET /a/"])
		require.Equal(t, "getASlash", ids["GET /a/slash/"])
		require.Equal(t, "getA", merged.Paths.Value("/a").Get.Responses.Value("200").Value.Links["next"].Value.OperationID)
		require.Equal(t, "getA2", orig.OperationID)
		require.Same(t, orig, generated.Paths.Value("/a").Get.Responses.Value("200").Value.Links["next"].Value)
		require.NoError(t, merged.Validate(context.Background()))
	})

	t.Run("link whose target id did not change stays unchanged", func(t *testing.T) {
		generated := FromSpec(&extract.Spec{
			Title:   "gen",
			Version: "1.0.0",
			Routes: []extract.Route{
				{Method: http.MethodGet, Path: "/a"},
				{Method: http.MethodGet, Path: "/a/"},
				{Method: http.MethodGet, Path: "/b"},
			},
		})
		require.Equal(t, "getB", generated.Paths.Value("/b").Get.OperationID)
		orig := attachResponseLink(generated.Paths.Value("/a").Get, "toB", "getB")

		base := issue84Doc(map[string]*openapi3.PathItem{
			"/a": {Get: issue84Op("fetchA")},
		})
		merged := MergePreserving(base, generated)
		require.Equal(t, "getA", merged.Paths.Value("/a/").Get.OperationID)
		require.Equal(t, "getB", merged.Paths.Value("/b").Get.OperationID)
		got := merged.Paths.Value("/a").Get.Responses.Value("200").Value.Links["toB"].Value
		require.Equal(t, "getB", got.OperationID)
		require.Equal(t, "getB", orig.OperationID)
		require.Same(t, orig, generated.Paths.Value("/a").Get.Responses.Value("200").Value.Links["toB"].Value)
		require.NoError(t, merged.Validate(context.Background()))
	})

	t.Run("link to a base-authored id stays unchanged", func(t *testing.T) {
		baseA := issue84Op("fetchA")
		baseLink := attachResponseLink(baseA, "toZ", "customZ")
		base := issue84Doc(map[string]*openapi3.PathItem{
			"/a": {Get: baseA},
			"/z": {Get: issue84Op("customZ")},
		})
		generated := FromSpec(&extract.Spec{
			Title:   "gen",
			Version: "1.0.0",
			Routes: []extract.Route{
				{Method: http.MethodGet, Path: "/a"},
				{Method: http.MethodGet, Path: "/a/"},
			},
		})
		merged := MergePreserving(base, generated)
		require.Equal(t, "fetchA", merged.Paths.Value("/a").Get.OperationID)
		require.Equal(t, "getA", merged.Paths.Value("/a/").Get.OperationID)
		require.Equal(t, "customZ", merged.Paths.Value("/z").Get.OperationID)
		got := merged.Paths.Value("/a").Get.Responses.Value("200").Value.Links["toZ"].Value
		require.Equal(t, "customZ", got.OperationID)
		require.Equal(t, "customZ", baseLink.OperationID)
		require.Same(t, baseLink, base.Paths.Value("/a").Get.Responses.Value("200").Value.Links["toZ"].Value)
		require.Same(t, baseA, base.Paths.Value("/a").Get)
		require.NoError(t, merged.Validate(context.Background()))
	})
}
