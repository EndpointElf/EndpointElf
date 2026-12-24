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

const aliasOfPendingPlaceholderYAML = `
openapi: 3.0.3
info:
  title: alias-of-alias
  version: 1.0.0
paths:
  /0:
    get:
      operationId: dup
      responses:
        '200':
          description: ok
  /z:
    get:
      operationId: dup
      responses:
        '200':
          description: ok
  /a:
    get:
      operationId: a
      callbacks:
        x:
          /h:
            $ref: '#/paths/~1b'
      responses:
        '200':
          description: ok
    post:
      operationId: pa
      callbacks:
        toz:
          /h:
            $ref: '#/paths/~1z'
      responses:
        '200':
          description: ok
  /b:
    $ref: '#/paths/~1a'
`

func constructedAliasOfPendingPlaceholderDoc() *openapi3.T {
	aGet := issue84Op("a")
	aPost := issue84Op("pa")
	aGet.Callbacks = openapi3.Callbacks{
		"x": {Value: openapi3.NewCallback(openapi3.WithCallback("/h", &openapi3.PathItem{Ref: "#/paths/~1b"}))},
	}
	aPost.Callbacks = openapi3.Callbacks{
		"toz": {Value: openapi3.NewCallback(openapi3.WithCallback("/h", &openapi3.PathItem{Ref: "#/paths/~1z"}))},
	}
	return issue84Doc(map[string]*openapi3.PathItem{
		"/0": {Get: issue84Op("dup")},
		"/z": {Get: issue84Op("dup")},
		"/a": {Get: aGet, Post: aPost},
		"/b": {Ref: "#/paths/~1a"},
	})
}

func loadAliasOfPendingPlaceholderDoc(t *testing.T) *openapi3.T {
	t.Helper()
	doc, err := openapi3.NewLoader().LoadFromData([]byte(aliasOfPendingPlaceholderYAML))
	require.NoError(t, err)
	x := doc.Paths.Value("/a").Get.Callbacks["x"].Value.Value("/h")
	require.Equal(t, "#/paths/~1b", x.Ref)
	require.Equal(t, "a", x.Get.OperationID)
	require.Equal(t, "pa", x.Post.OperationID)
	return doc
}

func followCallbackH(t *testing.T, op *openapi3.Operation, name, wantRef string) *openapi3.PathItem {
	t.Helper()
	require.NotNil(t, op)
	require.Contains(t, op.Callbacks, name)
	item := op.Callbacks[name].Value.Value("/h")
	require.NotNil(t, item)
	require.Equal(t, wantRef, item.Ref)
	return item
}

func assertAliasOfPendingPlaceholderFinal(t *testing.T, merged *openapi3.T) {
	t.Helper()
	require.Equal(t, "dup", merged.Paths.Value("/0").Get.OperationID)
	require.Equal(t, "a", merged.Paths.Value("/a").Get.OperationID)
	require.Equal(t, "pa", merged.Paths.Value("/a").Post.OperationID)
	require.Equal(t, "a2", merged.Paths.Value("/b").Get.OperationID)
	require.Equal(t, "pa2", merged.Paths.Value("/b").Post.OperationID)
	require.Equal(t, "dup2", merged.Paths.Value("/z").Get.OperationID)

	x := followCallbackH(t, merged.Paths.Value("/a").Get, "x", "#/paths/~1b")
	require.Equal(t, "a2", x.Get.OperationID)
	require.Equal(t, "pa2", x.Post.OperationID)
	require.Same(t, merged.Paths.Value("/b").Get, x.Get)
	require.Same(t, merged.Paths.Value("/b").Post, x.Post)

	nested := followCallbackH(t, x.Get, "x", "#/paths/~1b")
	require.Equal(t, "a2", nested.Get.OperationID)
	require.Equal(t, "pa2", nested.Post.OperationID)
	require.Same(t, x.Get, nested.Get)
	require.Same(t, x.Post, nested.Post)

	nested2 := followCallbackH(t, nested.Get, "x", "#/paths/~1b")
	require.Equal(t, "a2", nested2.Get.OperationID)
	require.Equal(t, "pa2", nested2.Post.OperationID)
	require.Same(t, nested.Get, nested2.Get)
	require.Same(t, nested.Post, nested2.Post)

	toz := followCallbackH(t, x.Post, "toz", "#/paths/~1z")
	require.Equal(t, "dup2", toz.Get.OperationID)
	require.Same(t, merged.Paths.Value("/z").Get, toz.Get)

	raw, err := json.Marshal(merged)
	require.NoError(t, err)
	var asMap map[string]any
	require.NoError(t, json.Unmarshal(raw, &asMap))
	paths := asMap["paths"].(map[string]any)
	xJSON := paths["/a"].(map[string]any)["get"].(map[string]any)["callbacks"].(map[string]any)["x"].(map[string]any)["/h"].(map[string]any)
	require.Equal(t, "#/paths/~1b", xJSON["$ref"])
	require.NotContains(t, xJSON, "get")
	require.NotContains(t, xJSON, "post")
	bJSON := paths["/b"].(map[string]any)
	require.NotContains(t, bJSON, "$ref")
	require.Equal(t, "a2", bJSON["get"].(map[string]any)["operationId"])
	require.Equal(t, "pa2", bJSON["post"].(map[string]any)["operationId"])

	requireDocumentWideUniqueIDs(t, merged)
	require.NoError(t, merged.Validate(context.Background()))
}

func assertAliasOfPendingPlaceholderInputUnchanged(t *testing.T, doc *openapi3.T, a, b *openapi3.PathItem, aGet, aPost *openapi3.Operation) {
	t.Helper()
	require.Same(t, a, doc.Paths.Value("/a"))
	require.Same(t, b, doc.Paths.Value("/b"))
	require.Same(t, aGet, doc.Paths.Value("/a").Get)
	require.Same(t, aPost, doc.Paths.Value("/a").Post)
	require.Equal(t, "a", aGet.OperationID)
	require.Equal(t, "pa", aPost.OperationID)
	require.Equal(t, "#/paths/~1b", aGet.Callbacks["x"].Value.Value("/h").Ref)
	require.Equal(t, "#/paths/~1a", b.Ref)
}

func TestMergePreserving_AliasCopiedFromPendingPlaceholderIsFinalized(t *testing.T) {
	t.Run("constructed unresolved alias-of-alias", func(t *testing.T) {
		doc := constructedAliasOfPendingPlaceholderDoc()
		a, b := doc.Paths.Value("/a"), doc.Paths.Value("/b")
		aGet, aPost := a.Get, a.Post
		require.Nil(t, aGet.Callbacks["x"].Value.Value("/h").Get)
		require.Nil(t, aGet.Callbacks["x"].Value.Value("/h").Post)
		require.Nil(t, b.Get)
		require.Nil(t, b.Post)

		merged := MergePreserving(nil, doc)
		assertAliasOfPendingPlaceholderInputUnchanged(t, doc, a, b, aGet, aPost)
		require.Nil(t, aGet.Callbacks["x"].Value.Value("/h").Get)
		assertAliasOfPendingPlaceholderFinal(t, merged)
	})

	t.Run("loader-resolved variant", func(t *testing.T) {
		doc := loadAliasOfPendingPlaceholderDoc(t)
		a, b := doc.Paths.Value("/a"), doc.Paths.Value("/b")
		aGet, aPost := a.Get, a.Post
		merged := MergePreserving(nil, doc)
		assertAliasOfPendingPlaceholderInputUnchanged(t, doc, a, b, aGet, aPost)
		require.Equal(t, "a", aGet.Callbacks["x"].Value.Value("/h").Get.OperationID)
		require.Equal(t, "pa", aGet.Callbacks["x"].Value.Value("/h").Post.OperationID)
		assertAliasOfPendingPlaceholderFinal(t, merged)
	})
}

func TestMergePreserving_CyclicCallbackAliasLinksAreRebound(t *testing.T) {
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

	cOp := issue84Op("getC")
	origLink := attachResponseLink(cOp, "toSlash", "getASlash")
	alias := &openapi3.PathItem{Ref: "#/paths/~1c", Get: cOp}
	cOp.Callbacks = openapi3.Callbacks{
		"self": {Value: openapi3.NewCallback(openapi3.WithCallback("/h", alias))},
	}
	generated.Paths.Set("/c", &openapi3.PathItem{Get: cOp})

	base := issue84Doc(map[string]*openapi3.PathItem{
		"/a": {Get: issue84Op("fetchA")},
	})
	baseA := base.Paths.Value("/a").Get

	merged := MergePreserving(base, generated)
	require.Equal(t, "fetchA", merged.Paths.Value("/a").Get.OperationID)
	require.Equal(t, "getA", merged.Paths.Value("/a/").Get.OperationID)
	require.Equal(t, "getC", merged.Paths.Value("/c").Get.OperationID)

	require.Equal(t, "getA", merged.Paths.Value("/c").Get.Responses.Value("200").Value.Links["toSlash"].Value.OperationID)

	lap1 := followCallbackH(t, merged.Paths.Value("/c").Get, "self", "#/paths/~1c")
	require.Equal(t, "getA", lap1.Get.Responses.Value("200").Value.Links["toSlash"].Value.OperationID)

	lap2 := followCallbackH(t, lap1.Get, "self", "#/paths/~1c")
	require.Equal(t, "getA", lap2.Get.Responses.Value("200").Value.Links["toSlash"].Value.OperationID)
	require.Same(t, lap1.Get, lap2.Get)

	require.Equal(t, "getASlash", origLink.OperationID)
	require.Same(t, origLink, generated.Paths.Value("/c").Get.Responses.Value("200").Value.Links["toSlash"].Value)
	require.Equal(t, "getC", cOp.OperationID)
	require.Same(t, cOp, generated.Paths.Value("/c").Get)
	require.Equal(t, "#/paths/~1c", alias.Ref)
	require.Same(t, alias, generated.Paths.Value("/c").Get.Callbacks["self"].Value.Value("/h"))
	require.Same(t, baseA, base.Paths.Value("/a").Get)
	require.Equal(t, "fetchA", baseA.OperationID)

	raw, err := json.Marshal(merged)
	require.NoError(t, err)
	var asMap map[string]any
	require.NoError(t, json.Unmarshal(raw, &asMap))
	selfJSON := asMap["paths"].(map[string]any)["/c"].(map[string]any)["get"].(map[string]any)["callbacks"].(map[string]any)["self"].(map[string]any)["/h"].(map[string]any)
	require.Equal(t, "#/paths/~1c", selfJSON["$ref"])
	require.NotContains(t, selfJSON, "get")

	requireDocumentWideUniqueIDs(t, merged)
	require.NoError(t, merged.Validate(context.Background()))
}

func TestMergePreserving_PreservesResponsesMetadataOnLinkRewrite(t *testing.T) {
	keep := issue84Op("keepMe")
	origin := &openapi3.Origin{Key: &openapi3.Location{Line: 7, Column: 3}}
	keep.Responses.Extensions = map[string]any{"x-foo": "bar"}
	keep.Responses.Origin = origin
	origLink := attachResponseLink(keep, "toSlash", "getASlash")

	cbOrigin := &openapi3.Origin{Key: &openapi3.Location{Line: 11, Column: 5}}
	cbTarget := issue84Op("cbOp")
	cbLink := attachResponseLink(cbTarget, "toSlash", "getASlash")
	cb := openapi3.NewCallback(openapi3.WithCallback("/hook", &openapi3.PathItem{Post: cbTarget}))
	cb.Extensions = map[string]any{"x-cb": "yes"}
	cb.Origin = cbOrigin
	keep.Callbacks = openapi3.Callbacks{"on": {Value: cb}}

	base := issue84Doc(map[string]*openapi3.PathItem{
		"/a":    {Get: issue84Op("fetchA")},
		"/keep": {Get: keep},
	})

	generated := FromSpec(&extract.Spec{
		Title:   "gen",
		Version: "1.0.0",
		Routes: []extract.Route{
			{Method: http.MethodGet, Path: "/a"},
			{Method: http.MethodGet, Path: "/a/"},
		},
	})
	compOrigin := &openapi3.Origin{Key: &openapi3.Location{Line: 20, Column: 1}}
	generated.Components.Extensions = map[string]any{"x-comp": "ok"}
	generated.Components.Origin = compOrigin
	generated.Components.Links = openapi3.Links{
		"ToSlash": {Value: &openapi3.Link{OperationID: "getASlash"}},
	}
	merged := MergePreserving(base, generated)
	require.Equal(t, "fetchA", merged.Paths.Value("/a").Get.OperationID)
	require.Equal(t, "getA", merged.Paths.Value("/a/").Get.OperationID)

	got := merged.Paths.Value("/keep").Get.Responses
	require.Equal(t, map[string]any{"x-foo": "bar"}, got.Extensions)
	require.Same(t, origin, got.Origin)
	require.Equal(t, "getA", got.Value("200").Value.Links["toSlash"].Value.OperationID)

	gotCB := merged.Paths.Value("/keep").Get.Callbacks["on"].Value
	require.Equal(t, map[string]any{"x-cb": "yes"}, gotCB.Extensions)
	require.Same(t, cbOrigin, gotCB.Origin)
	require.Equal(t, "getA", gotCB.Value("/hook").Post.Responses.Value("200").Value.Links["toSlash"].Value.OperationID)

	require.Equal(t, map[string]any{"x-comp": "ok"}, merged.Components.Extensions)
	require.Same(t, compOrigin, merged.Components.Origin)
	require.Equal(t, "getA", merged.Components.Links["ToSlash"].Value.OperationID)

	require.Equal(t, "getASlash", origLink.OperationID)
	require.Equal(t, "getASlash", cbLink.OperationID)
	require.Equal(t, map[string]any{"x-foo": "bar"}, keep.Responses.Extensions)
	require.Same(t, origin, keep.Responses.Origin)
	require.Same(t, keep, base.Paths.Value("/keep").Get)
	require.NoError(t, merged.Validate(context.Background()))
}

func TestMergePreserving_SkipsExternalLinkAndResponseRefs(t *testing.T) {
	generated := FromSpec(&extract.Spec{
		Title:   "gen",
		Version: "1.0.0",
		Routes: []extract.Route{
			{Method: http.MethodGet, Path: "/a"},
			{Method: http.MethodGet, Path: "/a/"},
		},
	})
	require.Equal(t, "getASlash", generated.Paths.Value("/a/").Get.OperationID)

	extLink := &openapi3.Link{OperationID: "getASlash"}
	extLinkRef := &openapi3.LinkRef{
		Ref:   "https://example.com/openapi.yaml#/components/links/ToSlash",
		Value: extLink,
	}
	localLink := &openapi3.Link{OperationID: "getASlash"}
	localLinkRef := &openapi3.LinkRef{
		Ref:   "#/components/links/ToSlash",
		Value: localLink,
	}
	generated.Paths.Value("/a").Get.Responses.Value("200").Value.Links = openapi3.Links{
		"ext":   extLinkRef,
		"local": localLinkRef,
	}

	desc := "ok"
	extResp := &openapi3.Response{
		Description: &desc,
		Links: openapi3.Links{
			"next": {Value: &openapi3.Link{OperationID: "getASlash"}},
		},
	}
	extRespRef := &openapi3.ResponseRef{
		Ref:   "https://example.com/openapi.yaml#/components/responses/OK",
		Value: extResp,
	}
	generated.Paths.Value("/a").Get.Responses.Set("201", extRespRef)

	generated.Components.Links = openapi3.Links{
		"ToSlash": {Value: localLink},
	}

	base := issue84Doc(map[string]*openapi3.PathItem{
		"/a": {Get: issue84Op("fetchA")},
	})
	merged := MergePreserving(base, generated)

	gotExt := merged.Paths.Value("/a").Get.Responses.Value("200").Value.Links["ext"]
	require.Equal(t, "https://example.com/openapi.yaml#/components/links/ToSlash", gotExt.Ref)
	require.Equal(t, "getASlash", gotExt.Value.OperationID)
	require.Equal(t, "getASlash", extLink.OperationID)
	require.Same(t, extLink, generated.Paths.Value("/a").Get.Responses.Value("200").Value.Links["ext"].Value)

	gotLocal := merged.Paths.Value("/a").Get.Responses.Value("200").Value.Links["local"]
	require.Equal(t, "#/components/links/ToSlash", gotLocal.Ref)
	require.Equal(t, "getA", gotLocal.Value.OperationID)
	require.Equal(t, "getA", merged.Components.Links["ToSlash"].Value.OperationID)
	require.Equal(t, "getASlash", localLink.OperationID)

	gotExtResp := merged.Paths.Value("/a").Get.Responses.Value("201")
	require.Equal(t, "https://example.com/openapi.yaml#/components/responses/OK", gotExtResp.Ref)
	require.Equal(t, "getASlash", gotExtResp.Value.Links["next"].Value.OperationID)
	require.Equal(t, "getASlash", extResp.Links["next"].Value.OperationID)
	require.Same(t, extResp, generated.Paths.Value("/a").Get.Responses.Value("201").Value)

	raw, err := json.Marshal(merged.Paths.Value("/a").Get.Responses.Value("200").Value.Links["ext"])
	require.NoError(t, err)
	require.JSONEq(t, `{"$ref":"https://example.com/openapi.yaml#/components/links/ToSlash"}`, string(raw))
	raw, err = json.Marshal(merged.Paths.Value("/a").Get.Responses.Value("201"))
	require.NoError(t, err)
	require.JSONEq(t, `{"$ref":"https://example.com/openapi.yaml#/components/responses/OK"}`, string(raw))

	require.Equal(t, "getASlash", generated.Paths.Value("/a/").Get.OperationID)
	require.NoError(t, merged.Validate(context.Background()))
}
