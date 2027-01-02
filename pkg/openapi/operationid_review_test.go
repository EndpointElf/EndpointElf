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

func reclaimGetASlashDocs(t *testing.T) (generated, base *openapi3.T) {
	t.Helper()
	generated = FromSpec(&extract.Spec{
		Title:   "gen",
		Version: "1.0.0",
		Routes: []extract.Route{
			{Method: http.MethodGet, Path: "/a"},
			{Method: http.MethodGet, Path: "/a/"},
		},
	})
	require.Equal(t, "getA", generated.Paths.Value("/a").Get.OperationID)
	require.Equal(t, "getASlash", generated.Paths.Value("/a/").Get.OperationID)
	base = issue84Doc(map[string]*openapi3.PathItem{
		"/a": {Get: issue84Op("fetchA")},
	})
	return generated, base
}

func TestMergePreserving_SkipsExternalCallbackPathItemOnLinkRewrite(t *testing.T) {
	generated, base := reclaimGetASlashDocs(t)

	extTarget := issue84Op("extOp")
	extLink := attachResponseLink(extTarget, "next", "getASlash")
	extItem := &openapi3.PathItem{
		Ref:  "https://example.com/cb.yaml#/paths/~1x",
		Post: extTarget,
	}
	host := issue84Op("cbHost")
	host.Callbacks = openapi3.Callbacks{
		"on": {Value: openapi3.NewCallback(openapi3.WithCallback("/hook", extItem))},
	}
	generated.Paths.Set("/c", &openapi3.PathItem{Post: host})

	merged := MergePreserving(base, generated)
	require.Equal(t, "getA", merged.Paths.Value("/a/").Get.OperationID)

	got := merged.Paths.Value("/c").Post.Callbacks["on"].Value.Value("/hook")
	require.Equal(t, "https://example.com/cb.yaml#/paths/~1x", got.Ref)
	require.Equal(t, "getASlash", got.Post.Responses.Value("200").Value.Links["next"].Value.OperationID)
	require.Equal(t, "getASlash", extLink.OperationID)
	require.Same(t, extItem, generated.Paths.Value("/c").Post.Callbacks["on"].Value.Value("/hook"))
	require.Same(t, extTarget, generated.Paths.Value("/c").Post.Callbacks["on"].Value.Value("/hook").Post)
	require.Same(t, extLink, extTarget.Responses.Value("200").Value.Links["next"].Value)

	raw, err := json.Marshal(got)
	require.NoError(t, err)
	require.JSONEq(t, `{"$ref":"https://example.com/cb.yaml#/paths/~1x"}`, string(raw))
	require.NoError(t, merged.Validate(context.Background()))
}

func TestMergePreserving_RewritesLinksOnLocalCallbackPathAlias(t *testing.T) {
	generated, base := reclaimGetASlashDocs(t)

	dOp := issue84Op("getD")
	origLink := attachResponseLink(dOp, "next", "getASlash")
	generated.Paths.Set("/d", &openapi3.PathItem{Get: dOp})

	alias := &openapi3.PathItem{Ref: "#/paths/~1d", Get: dOp}
	host := issue84Op("cbHost")
	host.Callbacks = openapi3.Callbacks{
		"on": {Value: openapi3.NewCallback(openapi3.WithCallback("/hook", alias))},
	}
	generated.Paths.Set("/c", &openapi3.PathItem{Post: host})

	merged := MergePreserving(base, generated)
	require.Equal(t, "getA", merged.Paths.Value("/a/").Get.OperationID)
	require.Equal(t, "getA", merged.Paths.Value("/d").Get.Responses.Value("200").Value.Links["next"].Value.OperationID)

	got := merged.Paths.Value("/c").Post.Callbacks["on"].Value.Value("/hook")
	require.Equal(t, "#/paths/~1d", got.Ref)
	require.Equal(t, "getA", got.Get.Responses.Value("200").Value.Links["next"].Value.OperationID)

	raw, err := json.Marshal(got)
	require.NoError(t, err)
	var asMap map[string]any
	require.NoError(t, json.Unmarshal(raw, &asMap))
	require.Equal(t, "#/paths/~1d", asMap["$ref"])
	require.NotContains(t, asMap, "get")

	require.Equal(t, "getASlash", origLink.OperationID)
	require.Same(t, origLink, generated.Paths.Value("/d").Get.Responses.Value("200").Value.Links["next"].Value)
	require.Equal(t, "#/paths/~1d", alias.Ref)
	require.Same(t, alias, generated.Paths.Value("/c").Post.Callbacks["on"].Value.Value("/hook"))
	require.NoError(t, merged.Validate(context.Background()))
}

func TestMergePreserving_PreservesResponsesMetadataOnPathParamRetarget(t *testing.T) {
	idParam := extract.Param{Name: "id", In: extract.InPath, Required: true, Schema: &extract.Schema{Type: "string"}}
	generated := FromSpec(&extract.Spec{
		Title:   "gen",
		Version: "1.0.0",
		Routes: []extract.Route{
			{Method: http.MethodGet, Path: "/u/{id}", Params: []extract.Param{idParam}},
			{Method: http.MethodGet, Path: "/u/{id}/", Params: []extract.Param{idParam}},
		},
	})
	require.Equal(t, "getUId", generated.Paths.Value("/u/{id}").Get.OperationID)
	require.Equal(t, "getUIdSlash", generated.Paths.Value("/u/{id}/").Get.OperationID)

	pathParam := func(name string) *openapi3.ParameterRef {
		return &openapi3.ParameterRef{Value: &openapi3.Parameter{
			Name:     name,
			In:       openapi3.ParameterInPath,
			Required: true,
			Schema:   &openapi3.SchemaRef{Value: openapi3.NewStringSchema()},
		}}
	}
	origin := &openapi3.Origin{Key: &openapi3.Location{Line: 7, Column: 3}}
	baseOnly := issue84Op("getBase")
	baseOnly.Responses.Extensions = map[string]any{"x-foo": "bar"}
	baseOnly.Responses.Origin = origin
	origLink := &openapi3.Link{
		OperationID: "getUIdSlash",
		Parameters:  map[string]any{"uid": "$request.path.uid"},
	}
	baseOnly.Responses.Value("200").Value.Links = openapi3.Links{
		"toSlash": {Value: origLink},
	}
	base := issue84Doc(map[string]*openapi3.PathItem{
		"/u/{uid}":  {Get: issue84Op("fetchU"), Parameters: openapi3.Parameters{pathParam("uid")}},
		"/u/{uid}/": {Post: issue84Op("postU"), Parameters: openapi3.Parameters{pathParam("uid")}},
		"/u/{id}/":  {Post: issue84Op("postU2"), Parameters: openapi3.Parameters{pathParam("id")}},
		"/base":     {Get: baseOnly},
	})
	baseGet := base.Paths.Value("/base").Get
	baseResps := baseGet.Responses

	merged := MergePreserving(base, generated)
	ids := operationIDsByEndpoint(merged)
	require.Equal(t, "fetchU", ids["GET /u/{uid}"])
	require.Equal(t, "getUId", ids["GET /u/{id}/"])
	require.Equal(t, "postU2", ids["POST /u/{id}/"])

	got := merged.Paths.Value("/base").Get.Responses
	require.Equal(t, map[string]any{"x-foo": "bar"}, got.Extensions)
	require.Same(t, origin, got.Origin)
	gotLink := got.Value("200").Value.Links["toSlash"].Value
	require.Equal(t, "getUId", gotLink.OperationID)
	require.Equal(t, map[string]any{"id": "$request.path.uid"}, gotLink.Parameters)

	require.Same(t, baseGet, base.Paths.Value("/base").Get)
	require.Same(t, baseResps, base.Paths.Value("/base").Get.Responses)
	require.Equal(t, map[string]any{"x-foo": "bar"}, baseResps.Extensions)
	require.Same(t, origin, baseResps.Origin)
	require.Equal(t, "getUIdSlash", origLink.OperationID)
	require.Equal(t, map[string]any{"uid": "$request.path.uid"}, origLink.Parameters)
	require.Same(t, origLink, base.Paths.Value("/base").Get.Responses.Value("200").Value.Links["toSlash"].Value)
	require.Equal(t, "getUIdSlash", generated.Paths.Value("/u/{id}/").Get.OperationID)
	require.NoError(t, merged.Validate(context.Background()))
}

func TestMergePreserving_SkipsLocalComponentRefChainToExternalLink(t *testing.T) {
	generated, base := reclaimGetASlashDocs(t)

	extLink := &openapi3.Link{OperationID: "getASlash"}
	alias := &openapi3.LinkRef{
		Ref:   "https://example.com/links.yaml#/components/links/Ext",
		Value: extLink,
	}
	mid := &openapi3.LinkRef{
		Ref:   "#/components/links/Alias",
		Value: extLink,
	}
	site := &openapi3.LinkRef{
		Ref:   "#/components/links/Mid",
		Value: extLink,
	}
	generated.Components.Links = openapi3.Links{
		"Alias": alias,
		"Mid":   mid,
	}
	generated.Paths.Value("/a").Get.Responses.Value("200").Value.Links = openapi3.Links{
		"viaMid": site,
	}

	merged := MergePreserving(base, generated)
	require.Equal(t, "getA", merged.Paths.Value("/a/").Get.OperationID)

	gotAlias := merged.Components.Links["Alias"]
	require.Equal(t, "https://example.com/links.yaml#/components/links/Ext", gotAlias.Ref)
	require.Equal(t, "getASlash", gotAlias.Value.OperationID)
	gotMid := merged.Components.Links["Mid"]
	require.Equal(t, "#/components/links/Alias", gotMid.Ref)
	require.Equal(t, "getASlash", gotMid.Value.OperationID)
	gotSite := merged.Paths.Value("/a").Get.Responses.Value("200").Value.Links["viaMid"]
	require.Equal(t, "#/components/links/Mid", gotSite.Ref)
	require.Equal(t, "getASlash", gotSite.Value.OperationID)

	require.Equal(t, "getASlash", extLink.OperationID)
	require.Same(t, extLink, generated.Components.Links["Alias"].Value)
	require.Same(t, alias, generated.Components.Links["Alias"])
	require.Same(t, mid, generated.Components.Links["Mid"])
	require.Same(t, site, generated.Paths.Value("/a").Get.Responses.Value("200").Value.Links["viaMid"])

	raw, err := json.Marshal(gotAlias)
	require.NoError(t, err)
	require.JSONEq(t, `{"$ref":"https://example.com/links.yaml#/components/links/Ext"}`, string(raw))
	raw, err = json.Marshal(gotMid)
	require.NoError(t, err)
	require.JSONEq(t, `{"$ref":"#/components/links/Alias"}`, string(raw))
	raw, err = json.Marshal(gotSite)
	require.NoError(t, err)
	require.JSONEq(t, `{"$ref":"#/components/links/Mid"}`, string(raw))
	require.NoError(t, merged.Validate(context.Background()))
}

func TestMergePreserving_RewritesLocalComponentLinkRefChain(t *testing.T) {
	generated, base := reclaimGetASlashDocs(t)

	local := &openapi3.Link{OperationID: "getASlash"}
	generated.Components.Links = openapi3.Links{
		"Local": {Value: local},
		"Alias": {Ref: "#/components/links/Local", Value: local},
	}
	generated.Paths.Value("/a").Get.Responses.Value("200").Value.Links = openapi3.Links{
		"viaAlias": {Ref: "#/components/links/Alias", Value: local},
		"viaLocal": {Ref: "#/components/links/Local", Value: local},
	}

	merged := MergePreserving(base, generated)
	require.Equal(t, "getA", merged.Paths.Value("/a/").Get.OperationID)
	require.Equal(t, "getA", merged.Components.Links["Local"].Value.OperationID)
	require.Equal(t, "getA", merged.Components.Links["Alias"].Value.OperationID)
	require.Equal(t, "#/components/links/Local", merged.Components.Links["Alias"].Ref)
	links := merged.Paths.Value("/a").Get.Responses.Value("200").Value.Links
	require.Equal(t, "getA", links["viaAlias"].Value.OperationID)
	require.Equal(t, "#/components/links/Alias", links["viaAlias"].Ref)
	require.Equal(t, "getA", links["viaLocal"].Value.OperationID)
	require.Equal(t, "#/components/links/Local", links["viaLocal"].Ref)

	require.Equal(t, "getASlash", local.OperationID)
	require.Same(t, local, generated.Components.Links["Local"].Value)
	require.Equal(t, "#/components/links/Local", generated.Components.Links["Alias"].Ref)
	require.NoError(t, merged.Validate(context.Background()))
}

func TestMergePreserving_SkipsCyclicComponentLinkRefs(t *testing.T) {
	generated, base := reclaimGetASlashDocs(t)

	link := &openapi3.Link{OperationID: "getASlash"}
	generated.Components.Links = openapi3.Links{
		"A": {Ref: "#/components/links/B", Value: link},
		"B": {Ref: "#/components/links/A", Value: link},
	}
	generated.Paths.Value("/a").Get.Responses.Value("200").Value.Links = openapi3.Links{
		"cycle": {Ref: "#/components/links/A", Value: link},
	}

	merged := MergePreserving(base, generated)
	require.Equal(t, "getA", merged.Paths.Value("/a/").Get.OperationID)
	require.Equal(t, "getASlash", merged.Components.Links["A"].Value.OperationID)
	require.Equal(t, "getASlash", merged.Components.Links["B"].Value.OperationID)
	require.Equal(t, "getASlash", merged.Paths.Value("/a").Get.Responses.Value("200").Value.Links["cycle"].Value.OperationID)
	require.Equal(t, "#/components/links/B", merged.Components.Links["A"].Ref)
	require.Equal(t, "#/components/links/A", merged.Components.Links["B"].Ref)
	require.Equal(t, "#/components/links/A", merged.Paths.Value("/a").Get.Responses.Value("200").Value.Links["cycle"].Ref)
	require.Equal(t, "getASlash", link.OperationID)
	require.Same(t, link, generated.Components.Links["A"].Value)
	require.NoError(t, merged.Validate(context.Background()))
}

func TestMergePreserving_SkipsLocalComponentRefChainToExternalResponse(t *testing.T) {
	generated, base := reclaimGetASlashDocs(t)

	desc := "ok"
	extResp := &openapi3.Response{
		Description: &desc,
		Links: openapi3.Links{
			"next": {Value: &openapi3.Link{OperationID: "getASlash"}},
		},
	}
	generated.Components.Responses = openapi3.ResponseBodies{
		"Alias": {Ref: "https://example.com/resp.yaml#/components/responses/Ext", Value: extResp},
	}
	generated.Paths.Value("/a").Get.Responses.Set("201", &openapi3.ResponseRef{
		Ref:   "#/components/responses/Alias",
		Value: extResp,
	})

	merged := MergePreserving(base, generated)
	require.Equal(t, "getA", merged.Paths.Value("/a/").Get.OperationID)

	gotAlias := merged.Components.Responses["Alias"]
	require.Equal(t, "https://example.com/resp.yaml#/components/responses/Ext", gotAlias.Ref)
	require.Equal(t, "getASlash", gotAlias.Value.Links["next"].Value.OperationID)
	gotSite := merged.Paths.Value("/a").Get.Responses.Value("201")
	require.Equal(t, "#/components/responses/Alias", gotSite.Ref)
	require.Equal(t, "getASlash", gotSite.Value.Links["next"].Value.OperationID)

	require.Equal(t, "getASlash", extResp.Links["next"].Value.OperationID)
	require.Same(t, extResp, generated.Components.Responses["Alias"].Value)
	require.Same(t, extResp, generated.Paths.Value("/a").Get.Responses.Value("201").Value)

	raw, err := json.Marshal(gotAlias)
	require.NoError(t, err)
	require.JSONEq(t, `{"$ref":"https://example.com/resp.yaml#/components/responses/Ext"}`, string(raw))
	raw, err = json.Marshal(gotSite)
	require.NoError(t, err)
	require.JSONEq(t, `{"$ref":"#/components/responses/Alias"}`, string(raw))
	require.NoError(t, merged.Validate(context.Background()))
}

func TestMergePreserving_SkipsLocalComponentRefChainToExternalCallback(t *testing.T) {
	generated, base := reclaimGetASlashDocs(t)

	cbTarget := issue84Op("cbOp")
	cbLink := attachResponseLink(cbTarget, "next", "getASlash")
	cb := openapi3.NewCallback(openapi3.WithCallback("/hook", &openapi3.PathItem{Post: cbTarget}))
	generated.Components.Callbacks = openapi3.Callbacks{
		"Alias": {Ref: "https://example.com/cb.yaml#/components/callbacks/Ext", Value: cb},
	}
	host := issue84Op("cbHost")
	host.Callbacks = openapi3.Callbacks{
		"on": {Ref: "#/components/callbacks/Alias", Value: cb},
	}
	generated.Paths.Set("/c", &openapi3.PathItem{Post: host})

	merged := MergePreserving(base, generated)
	require.Equal(t, "getA", merged.Paths.Value("/a/").Get.OperationID)

	gotAlias := merged.Components.Callbacks["Alias"]
	require.Equal(t, "https://example.com/cb.yaml#/components/callbacks/Ext", gotAlias.Ref)
	require.Equal(t, "getASlash", gotAlias.Value.Value("/hook").Post.Responses.Value("200").Value.Links["next"].Value.OperationID)
	gotSite := merged.Paths.Value("/c").Post.Callbacks["on"]
	require.Equal(t, "#/components/callbacks/Alias", gotSite.Ref)
	require.Equal(t, "getASlash", gotSite.Value.Value("/hook").Post.Responses.Value("200").Value.Links["next"].Value.OperationID)

	require.Equal(t, "getASlash", cbLink.OperationID)
	require.Same(t, cb, generated.Components.Callbacks["Alias"].Value)
	require.Same(t, cb, generated.Paths.Value("/c").Post.Callbacks["on"].Value)

	raw, err := json.Marshal(gotAlias)
	require.NoError(t, err)
	require.JSONEq(t, `{"$ref":"https://example.com/cb.yaml#/components/callbacks/Ext"}`, string(raw))
	raw, err = json.Marshal(gotSite)
	require.NoError(t, err)
	require.JSONEq(t, `{"$ref":"#/components/callbacks/Alias"}`, string(raw))
	require.NoError(t, merged.Validate(context.Background()))
}

func TestMergePreserving_RewritesLinkViaNonComponentLocalPointer(t *testing.T) {
	generated, base := reclaimGetASlashDocs(t)

	dOp := issue84Op("getD")
	inline := attachResponseLink(dOp, "next", "getASlash")
	generated.Paths.Set("/d", &openapi3.PathItem{Get: dOp})
	generated.Components.Links = openapi3.Links{
		"Alias": {
			Ref:   "#/paths/~1d/get/responses/200/links/next",
			Value: inline,
		},
	}

	merged := MergePreserving(base, generated)
	require.Equal(t, "getA", merged.Paths.Value("/a/").Get.OperationID)

	gotInline := merged.Paths.Value("/d").Get.Responses.Value("200").Value.Links["next"]
	require.Equal(t, "getA", gotInline.Value.OperationID)
	gotAlias := merged.Components.Links["Alias"]
	require.Equal(t, "#/paths/~1d/get/responses/200/links/next", gotAlias.Ref)
	require.Equal(t, "getA", gotAlias.Value.OperationID)
	require.Same(t, gotInline.Value, gotAlias.Value)

	raw, err := json.Marshal(gotAlias)
	require.NoError(t, err)
	require.JSONEq(t, `{"$ref":"#/paths/~1d/get/responses/200/links/next"}`, string(raw))

	require.Equal(t, "getASlash", inline.OperationID)
	require.Same(t, inline, generated.Paths.Value("/d").Get.Responses.Value("200").Value.Links["next"].Value)
	require.Equal(t, "#/paths/~1d/get/responses/200/links/next", generated.Components.Links["Alias"].Ref)
	require.NoError(t, merged.Validate(context.Background()))
}

func TestMergePreserving_SkipsNonComponentLocalPointerChainToExternalLink(t *testing.T) {
	generated, base := reclaimGetASlashDocs(t)

	extLink := &openapi3.Link{OperationID: "getASlash"}
	direct := issue84Op("getD")
	direct.Responses.Value("200").Value.Links = openapi3.Links{
		"next": {
			Ref:   "https://example.com/links.yaml#/components/links/Ext",
			Value: extLink,
		},
	}
	via := issue84Op("getE")
	via.Responses.Value("200").Value.Links = openapi3.Links{
		"next": {
			Ref:   "#/components/links/Ext",
			Value: extLink,
		},
	}
	generated.Paths.Set("/d", &openapi3.PathItem{Get: direct})
	generated.Paths.Set("/e", &openapi3.PathItem{Get: via})
	generated.Components.Links = openapi3.Links{
		"Ext": {
			Ref:   "https://example.com/links.yaml#/components/links/Ext",
			Value: extLink,
		},
		"ViaDirect": {
			Ref:   "#/paths/~1d/get/responses/200/links/next",
			Value: extLink,
		},
		"ViaComponent": {
			Ref:   "#/paths/~1e/get/responses/200/links/next",
			Value: extLink,
		},
	}

	merged := MergePreserving(base, generated)
	require.Equal(t, "getA", merged.Paths.Value("/a/").Get.OperationID)

	require.Equal(t, "getASlash", merged.Paths.Value("/d").Get.Responses.Value("200").Value.Links["next"].Value.OperationID)
	require.Equal(t, "getASlash", merged.Paths.Value("/e").Get.Responses.Value("200").Value.Links["next"].Value.OperationID)
	require.Equal(t, "getASlash", merged.Components.Links["Ext"].Value.OperationID)
	require.Equal(t, "getASlash", merged.Components.Links["ViaDirect"].Value.OperationID)
	require.Equal(t, "getASlash", merged.Components.Links["ViaComponent"].Value.OperationID)
	require.Equal(t, "#/paths/~1d/get/responses/200/links/next", merged.Components.Links["ViaDirect"].Ref)
	require.Equal(t, "#/paths/~1e/get/responses/200/links/next", merged.Components.Links["ViaComponent"].Ref)
	require.Equal(t, "https://example.com/links.yaml#/components/links/Ext", merged.Components.Links["Ext"].Ref)
	require.Equal(t, "#/components/links/Ext", merged.Paths.Value("/e").Get.Responses.Value("200").Value.Links["next"].Ref)

	require.Equal(t, "getASlash", extLink.OperationID)
	require.Same(t, extLink, generated.Components.Links["Ext"].Value)
	require.Same(t, extLink, generated.Components.Links["ViaDirect"].Value)

	raw, err := json.Marshal(merged.Components.Links["ViaDirect"])
	require.NoError(t, err)
	require.JSONEq(t, `{"$ref":"#/paths/~1d/get/responses/200/links/next"}`, string(raw))
	raw, err = json.Marshal(merged.Components.Links["ViaComponent"])
	require.NoError(t, err)
	require.JSONEq(t, `{"$ref":"#/paths/~1e/get/responses/200/links/next"}`, string(raw))
	require.NoError(t, merged.Validate(context.Background()))
}

func TestMergePreserving_RewritesResponseViaNonComponentLocalPointer(t *testing.T) {
	generated, base := reclaimGetASlashDocs(t)

	dOp := issue84Op("getD")
	origLink := attachResponseLink(dOp, "next", "getASlash")
	resp := dOp.Responses.Value("200").Value
	generated.Paths.Set("/d", &openapi3.PathItem{Get: dOp})
	generated.Components.Responses = openapi3.ResponseBodies{
		"Alias": {
			Ref:   "#/paths/~1d/get/responses/200",
			Value: resp,
		},
	}

	merged := MergePreserving(base, generated)
	require.Equal(t, "getA", merged.Paths.Value("/a/").Get.OperationID)

	gotInline := merged.Paths.Value("/d").Get.Responses.Value("200")
	require.Equal(t, "getA", gotInline.Value.Links["next"].Value.OperationID)
	gotAlias := merged.Components.Responses["Alias"]
	require.Equal(t, "#/paths/~1d/get/responses/200", gotAlias.Ref)
	require.Equal(t, "getA", gotAlias.Value.Links["next"].Value.OperationID)
	require.Same(t, gotInline.Value, gotAlias.Value)
	require.Same(t, gotInline.Value.Links["next"].Value, gotAlias.Value.Links["next"].Value)

	raw, err := json.Marshal(gotAlias)
	require.NoError(t, err)
	require.JSONEq(t, `{"$ref":"#/paths/~1d/get/responses/200"}`, string(raw))

	require.Equal(t, "getASlash", origLink.OperationID)
	require.Same(t, resp, generated.Paths.Value("/d").Get.Responses.Value("200").Value)
	require.NoError(t, merged.Validate(context.Background()))
}

func TestMergePreserving_RewritesCallbackViaNonComponentLocalPointer(t *testing.T) {
	generated, base := reclaimGetASlashDocs(t)

	cbTarget := issue84Op("cbOp")
	cbLink := attachResponseLink(cbTarget, "next", "getASlash")
	cb := openapi3.NewCallback(openapi3.WithCallback("/hook", &openapi3.PathItem{Post: cbTarget}))
	host := issue84Op("cbHost")
	host.Callbacks = openapi3.Callbacks{"on": {Value: cb}}
	generated.Paths.Set("/c", &openapi3.PathItem{Post: host})
	generated.Components.Callbacks = openapi3.Callbacks{
		"Alias": {
			Ref:   "#/paths/~1c/post/callbacks/on",
			Value: cb,
		},
	}

	merged := MergePreserving(base, generated)
	require.Equal(t, "getA", merged.Paths.Value("/a/").Get.OperationID)

	gotInline := merged.Paths.Value("/c").Post.Callbacks["on"]
	require.Equal(t, "getA", gotInline.Value.Value("/hook").Post.Responses.Value("200").Value.Links["next"].Value.OperationID)
	gotAlias := merged.Components.Callbacks["Alias"]
	require.Equal(t, "#/paths/~1c/post/callbacks/on", gotAlias.Ref)
	require.Equal(t, "getA", gotAlias.Value.Value("/hook").Post.Responses.Value("200").Value.Links["next"].Value.OperationID)
	require.Same(t, gotInline.Value, gotAlias.Value)

	raw, err := json.Marshal(gotAlias)
	require.NoError(t, err)
	require.JSONEq(t, `{"$ref":"#/paths/~1c/post/callbacks/on"}`, string(raw))

	require.Equal(t, "getASlash", cbLink.OperationID)
	require.Same(t, cb, generated.Paths.Value("/c").Post.Callbacks["on"].Value)
	require.NoError(t, merged.Validate(context.Background()))
}

func reviewPathParam(name string) *openapi3.ParameterRef {
	return &openapi3.ParameterRef{Value: &openapi3.Parameter{
		Name:     name,
		In:       openapi3.ParameterInPath,
		Required: true,
		Schema:   &openapi3.SchemaRef{Value: openapi3.NewStringSchema()},
	}}
}

func TestMergePreserving_RetargetCallbackKeepsExtensionsAndOrigin(t *testing.T) {
	idParam := extract.Param{Name: "id", In: extract.InPath, Required: true, Schema: &extract.Schema{Type: "string"}}
	generated := FromSpec(&extract.Spec{
		Title:   "gen",
		Version: "1.0.0",
		Routes: []extract.Route{
			{Method: http.MethodGet, Path: "/u/{id}", Params: []extract.Param{idParam}},
		},
	})

	origin := &openapi3.Origin{Key: &openapi3.Location{Line: 11, Column: 5}}
	cb := openapi3.NewCallback(openapi3.WithCallback("{$url}", &openapi3.PathItem{
		Ref: "#/paths/~1u~1{uid}",
	}))
	cb.Extensions = map[string]any{"x-cb": "v"}
	cb.Origin = origin
	host := issue84Op("getHost")
	host.Callbacks = openapi3.Callbacks{"on": {Value: cb}}
	base := issue84Doc(map[string]*openapi3.PathItem{
		"/u/{uid}": {Get: issue84Op("fetchU"), Parameters: openapi3.Parameters{reviewPathParam("uid")}},
		"/host":    {Get: host},
	})

	merged := MergePreserving(base, generated)
	require.Equal(t, "fetchU", merged.Paths.Value("/u/{uid}").Get.OperationID)

	got := merged.Paths.Value("/host").Get.Callbacks["on"].Value
	require.Equal(t, "#/paths/~1u~1{uid}", got.Value("{$url}").Ref)
	require.Equal(t, map[string]any{"x-cb": "v"}, got.Extensions)
	require.Same(t, origin, got.Origin)

	require.Equal(t, map[string]any{"x-cb": "v"}, cb.Extensions)
	require.Same(t, origin, cb.Origin)
	require.Equal(t, "#/paths/~1u~1{uid}", cb.Value("{$url}").Ref)
	require.Same(t, host, base.Paths.Value("/host").Get)
	require.NoError(t, merged.Validate(context.Background()))
}

func TestMergePreserving_PathParamRetargetSkipsLocalRefChainToExternalLink(t *testing.T) {
	idParam := extract.Param{Name: "id", In: extract.InPath, Required: true, Schema: &extract.Schema{Type: "string"}}
	generated := FromSpec(&extract.Spec{
		Title:   "gen",
		Version: "1.0.0",
		Routes: []extract.Route{
			{Method: http.MethodGet, Path: "/u/{id}", Params: []extract.Param{idParam}},
		},
	})

	extLink := &openapi3.Link{OperationRef: "#/paths/~1u~1{uid}"}
	alias := &openapi3.LinkRef{
		Ref:   "https://example.com/links.yaml#/components/links/Ext",
		Value: extLink,
	}
	site := &openapi3.LinkRef{
		Ref:   "#/components/links/Alias",
		Value: extLink,
	}
	pathPtr := &openapi3.LinkRef{
		Ref:   "#/paths/~1host/get/responses/200/links/viaAlias",
		Value: extLink,
	}
	host := issue84Op("getHost")
	host.Responses.Value("200").Value.Links = openapi3.Links{
		"viaAlias": site,
		"viaPath":  pathPtr,
	}
	generated.Components.Links = openapi3.Links{"Alias": alias}
	generated.Paths.Set("/host", &openapi3.PathItem{Get: host})

	base := issue84Doc(map[string]*openapi3.PathItem{
		"/u/{uid}": {Get: issue84Op("fetchU"), Parameters: openapi3.Parameters{reviewPathParam("uid")}},
	})

	merged := MergePreserving(base, generated)
	require.Equal(t, "fetchU", merged.Paths.Value("/u/{uid}").Get.OperationID)

	gotAlias := merged.Components.Links["Alias"]
	require.Equal(t, "https://example.com/links.yaml#/components/links/Ext", gotAlias.Ref)
	require.Equal(t, "#/paths/~1u~1{uid}", gotAlias.Value.OperationRef)

	gotSite := merged.Paths.Value("/host").Get.Responses.Value("200").Value.Links["viaAlias"]
	require.Equal(t, "#/components/links/Alias", gotSite.Ref)
	require.Equal(t, "#/paths/~1u~1{uid}", gotSite.Value.OperationRef)

	gotPath := merged.Paths.Value("/host").Get.Responses.Value("200").Value.Links["viaPath"]
	require.Equal(t, "#/paths/~1host/get/responses/200/links/viaAlias", gotPath.Ref)
	require.Equal(t, "#/paths/~1u~1{uid}", gotPath.Value.OperationRef)

	require.Equal(t, "#/paths/~1u~1{uid}", extLink.OperationRef)
	require.Same(t, extLink, generated.Components.Links["Alias"].Value)
	require.Same(t, alias, generated.Components.Links["Alias"])
	require.Same(t, site, generated.Paths.Value("/host").Get.Responses.Value("200").Value.Links["viaAlias"])

	raw, err := json.Marshal(gotAlias)
	require.NoError(t, err)
	require.JSONEq(t, `{"$ref":"https://example.com/links.yaml#/components/links/Ext"}`, string(raw))
	raw, err = json.Marshal(gotSite)
	require.NoError(t, err)
	require.JSONEq(t, `{"$ref":"#/components/links/Alias"}`, string(raw))
	raw, err = json.Marshal(gotPath)
	require.NoError(t, err)
	require.JSONEq(t, `{"$ref":"#/paths/~1host/get/responses/200/links/viaAlias"}`, string(raw))
	require.NoError(t, merged.Validate(context.Background()))
}

func TestMergePreserving_PathParamRetargetRewritesLocalComponentLinkRefChain(t *testing.T) {
	idParam := extract.Param{Name: "id", In: extract.InPath, Required: true, Schema: &extract.Schema{Type: "string"}}
	generated := FromSpec(&extract.Spec{
		Title:   "gen",
		Version: "1.0.0",
		Routes: []extract.Route{
			{Method: http.MethodGet, Path: "/u/{id}", Params: []extract.Param{idParam}},
		},
	})

	local := &openapi3.Link{OperationRef: "#/paths/~1u~1{uid}"}
	generated.Components.Links = openapi3.Links{
		"Local": {Value: local},
		"Alias": {Ref: "#/components/links/Local", Value: local},
	}
	host := issue84Op("getHost")
	host.Responses.Value("200").Value.Links = openapi3.Links{
		"viaAlias": {Ref: "#/components/links/Alias", Value: local},
		"viaLocal": {Ref: "#/components/links/Local", Value: local},
	}
	generated.Paths.Set("/host", &openapi3.PathItem{Get: host})

	base := issue84Doc(map[string]*openapi3.PathItem{
		"/u/{uid}": {Get: issue84Op("fetchU"), Parameters: openapi3.Parameters{reviewPathParam("uid")}},
	})

	merged := MergePreserving(base, generated)
	require.Equal(t, "fetchU", merged.Paths.Value("/u/{uid}").Get.OperationID)
	require.Equal(t, "#/paths/~1u~1{uid}", merged.Components.Links["Local"].Value.OperationRef)
	require.Equal(t, "#/paths/~1u~1{uid}", merged.Components.Links["Alias"].Value.OperationRef)
	require.Equal(t, "#/components/links/Local", merged.Components.Links["Alias"].Ref)
	links := merged.Paths.Value("/host").Get.Responses.Value("200").Value.Links
	require.Equal(t, "#/paths/~1u~1{uid}", links["viaAlias"].Value.OperationRef)
	require.Equal(t, "#/components/links/Alias", links["viaAlias"].Ref)
	require.Equal(t, "#/paths/~1u~1{uid}", links["viaLocal"].Value.OperationRef)
	require.Equal(t, "#/components/links/Local", links["viaLocal"].Ref)

	require.Equal(t, "#/paths/~1u~1{uid}", local.OperationRef)
	require.Same(t, local, generated.Components.Links["Local"].Value)
	require.NoError(t, merged.Validate(context.Background()))
}

func TestMergePreserving_PathParamRetargetFollowsOwnershipHopsThroughDroppedPath(t *testing.T) {
	idParam := extract.Param{Name: "id", In: extract.InPath, Required: true, Schema: &extract.Schema{Type: "string"}}
	generated := FromSpec(&extract.Spec{
		Title:   "gen",
		Version: "1.0.0",
		Routes: []extract.Route{
			{Method: http.MethodGet, Path: "/u/{id}", Params: []extract.Param{idParam}},
		},
	})

	const oldOpRef = "#/paths/~1u~1{uid}/get"
	const newOpRef = "#/paths/~1u~1{uid}/get"
	desc := "ok"
	respLink := &openapi3.Link{OperationRef: oldOpRef}
	resp := &openapi3.Response{
		Description: &desc,
		Links:       openapi3.Links{"self": {Value: respLink}},
	}
	cbTarget := issue84Op("cbOp")
	cbLink := &openapi3.Link{OperationRef: oldOpRef}
	cbTarget.Responses.Value("200").Value.Links = openapi3.Links{"self": {Value: cbLink}}
	cb := openapi3.NewCallback(openapi3.WithCallback("/hook", &openapi3.PathItem{Post: cbTarget}))

	baseOp := issue84Op("fetchU")
	baseOp.Responses.Set("200", &openapi3.ResponseRef{Value: resp})
	baseOp.Callbacks = openapi3.Callbacks{"on": {Value: cb}}
	base := issue84Doc(map[string]*openapi3.PathItem{
		"/u/{uid}": {Get: baseOp, Parameters: openapi3.Parameters{reviewPathParam("uid")}},
	})
	base.Components = &openapi3.Components{
		Responses: openapi3.ResponseBodies{
			"B":      {Ref: "#/paths/~1u~1{uid}/get/responses/200", Value: resp},
			"A":      {Ref: "#/components/responses/B", Value: resp},
			"Ext":    {Ref: "https://example.com/resp.yaml#/Ext", Value: resp},
			"ViaExt": {Ref: "#/components/responses/Ext", Value: resp},
		},
		Links: openapi3.Links{
			"B":      {Ref: "#/paths/~1u~1{uid}/get/responses/200/links/self", Value: respLink},
			"A":      {Ref: "#/components/links/B", Value: respLink},
			"Ext":    {Ref: "https://example.com/links.yaml#/Ext", Value: respLink},
			"ViaExt": {Ref: "#/components/links/Ext", Value: respLink},
		},
		Callbacks: openapi3.Callbacks{
			"B":      {Ref: "#/paths/~1u~1{uid}/get/callbacks/on", Value: cb},
			"A":      {Ref: "#/components/callbacks/B", Value: cb},
			"Ext":    {Ref: "https://example.com/cb.yaml#/Ext", Value: cb},
			"ViaExt": {Ref: "#/components/callbacks/Ext", Value: cb},
		},
	}

	merged := MergePreserving(base, generated)
	require.Equal(t, "fetchU", merged.Paths.Value("/u/{uid}").Get.OperationID)

	gotB := merged.Components.Responses["B"]
	require.Equal(t, "#/paths/~1u~1{uid}/get/responses/200", gotB.Ref)
	require.Equal(t, newOpRef, gotB.Value.Links["self"].Value.OperationRef)
	gotA := merged.Components.Responses["A"]
	require.Equal(t, "#/components/responses/B", gotA.Ref)
	require.Equal(t, newOpRef, gotA.Value.Links["self"].Value.OperationRef)
	require.Equal(t, "https://example.com/resp.yaml#/Ext", merged.Components.Responses["Ext"].Ref)
	require.Equal(t, oldOpRef, merged.Components.Responses["Ext"].Value.Links["self"].Value.OperationRef)
	require.Equal(t, "#/components/responses/Ext", merged.Components.Responses["ViaExt"].Ref)
	require.Equal(t, oldOpRef, merged.Components.Responses["ViaExt"].Value.Links["self"].Value.OperationRef)

	gotLinkB := merged.Components.Links["B"]
	require.Equal(t, "#/paths/~1u~1{uid}/get/responses/200/links/self", gotLinkB.Ref)
	require.Equal(t, newOpRef, gotLinkB.Value.OperationRef)
	gotLinkA := merged.Components.Links["A"]
	require.Equal(t, "#/components/links/B", gotLinkA.Ref)
	require.Equal(t, newOpRef, gotLinkA.Value.OperationRef)
	require.Equal(t, oldOpRef, merged.Components.Links["ViaExt"].Value.OperationRef)
	require.Equal(t, "#/components/links/Ext", merged.Components.Links["ViaExt"].Ref)

	gotCbB := merged.Components.Callbacks["B"]
	require.Equal(t, "#/paths/~1u~1{uid}/get/callbacks/on", gotCbB.Ref)
	require.Equal(t, newOpRef, gotCbB.Value.Value("/hook").Post.Responses.Value("200").Value.Links["self"].Value.OperationRef)
	gotCbA := merged.Components.Callbacks["A"]
	require.Equal(t, "#/components/callbacks/B", gotCbA.Ref)
	require.Equal(t, newOpRef, gotCbA.Value.Value("/hook").Post.Responses.Value("200").Value.Links["self"].Value.OperationRef)
	require.Equal(t, oldOpRef, merged.Components.Callbacks["ViaExt"].Value.Value("/hook").Post.Responses.Value("200").Value.Links["self"].Value.OperationRef)
	require.Equal(t, "#/components/callbacks/Ext", merged.Components.Callbacks["ViaExt"].Ref)

	require.Equal(t, oldOpRef, respLink.OperationRef)
	require.Equal(t, oldOpRef, cbLink.OperationRef)
	require.Equal(t, "#/paths/~1u~1{uid}/get/responses/200", base.Components.Responses["B"].Ref)
	require.Equal(t, "#/components/responses/B", base.Components.Responses["A"].Ref)
	require.Same(t, resp, base.Components.Responses["A"].Value)
	require.Same(t, respLink, base.Components.Links["A"].Value)
	require.Same(t, cb, base.Components.Callbacks["A"].Value)
	require.NoError(t, merged.Validate(context.Background()))
}

func TestMergePreserving_PathParamRetargetDecodesComponentURIFragment(t *testing.T) {
	idParam := extract.Param{Name: "id", In: extract.InPath, Required: true, Schema: &extract.Schema{Type: "string"}}
	generated := FromSpec(&extract.Spec{
		Title:   "gen",
		Version: "1.0.0",
		Routes: []extract.Route{
			{Method: http.MethodGet, Path: "/u/{id}", Params: []extract.Param{idParam}},
		},
	})

	const oldOpRef = "#/paths/~1u~1{uid}/get"
	const newOpRef = "#/paths/~1u~1{uid}/get"
	desc := "ok"
	local := &openapi3.Link{OperationRef: oldOpRef}
	resp := &openapi3.Response{
		Description: &desc,
		Links:       openapi3.Links{"self": {Value: local}},
	}
	cbTarget := issue84Op("cbOp")
	cbTarget.Responses.Value("200").Value.Links = openapi3.Links{"self": {Value: local}}
	cb := openapi3.NewCallback(openapi3.WithCallback("/hook", &openapi3.PathItem{Post: cbTarget}))

	generated.Components.Links = openapi3.Links{
		"Local": {Value: local},
		"Alias": {Ref: "#/components/links/%4Cocal", Value: local},
	}
	generated.Components.Responses = openapi3.ResponseBodies{
		"Local": {Value: resp},
		"Alias": {Ref: "#/components/responses/%4Cocal", Value: resp},
	}
	generated.Components.Callbacks = openapi3.Callbacks{
		"Local": {Value: cb},
		"Alias": {Ref: "#/components/callbacks/%4Cocal", Value: cb},
	}

	base := issue84Doc(map[string]*openapi3.PathItem{
		"/u/{uid}": {Get: issue84Op("fetchU"), Parameters: openapi3.Parameters{reviewPathParam("uid")}},
	})

	merged := MergePreserving(base, generated)
	require.Equal(t, "fetchU", merged.Paths.Value("/u/{uid}").Get.OperationID)

	require.Equal(t, newOpRef, merged.Components.Links["Local"].Value.OperationRef)
	require.Equal(t, newOpRef, merged.Components.Links["Alias"].Value.OperationRef)
	require.Equal(t, "#/components/links/%4Cocal", merged.Components.Links["Alias"].Ref)

	require.Equal(t, newOpRef, merged.Components.Responses["Local"].Value.Links["self"].Value.OperationRef)
	require.Equal(t, newOpRef, merged.Components.Responses["Alias"].Value.Links["self"].Value.OperationRef)
	require.Equal(t, "#/components/responses/%4Cocal", merged.Components.Responses["Alias"].Ref)

	require.Equal(t, newOpRef, merged.Components.Callbacks["Local"].Value.Value("/hook").Post.Responses.Value("200").Value.Links["self"].Value.OperationRef)
	require.Equal(t, newOpRef, merged.Components.Callbacks["Alias"].Value.Value("/hook").Post.Responses.Value("200").Value.Links["self"].Value.OperationRef)
	require.Equal(t, "#/components/callbacks/%4Cocal", merged.Components.Callbacks["Alias"].Ref)

	require.Equal(t, oldOpRef, local.OperationRef)
	require.Same(t, local, generated.Components.Links["Local"].Value)
	require.Equal(t, "#/components/links/%4Cocal", generated.Components.Links["Alias"].Ref)
	require.Equal(t, "#/components/responses/%4Cocal", generated.Components.Responses["Alias"].Ref)
	require.Equal(t, "#/components/callbacks/%4Cocal", generated.Components.Callbacks["Alias"].Ref)
	require.NoError(t, merged.Validate(context.Background()))
}

func TestMergePreserving_SkipsLinkAliasThroughExternalResponseOrCallbackChain(t *testing.T) {
	generated, base := reclaimGetASlashDocs(t)

	desc := "ok"
	respLink := &openapi3.Link{OperationID: "getASlash"}
	resp := &openapi3.Response{
		Description: &desc,
		Links:       openapi3.Links{"l": {Value: respLink}},
	}
	cbTarget := issue84Op("cbOp")
	cbLink := attachResponseLink(cbTarget, "l", "getASlash")
	cb := openapi3.NewCallback(openapi3.WithCallback("/hook", &openapi3.PathItem{Post: cbTarget}))

	generated.Components.Responses = openapi3.ResponseBodies{
		"R":    {Ref: "./ext.yaml#/Resp", Value: resp},
		"Wrap": {Ref: "#/components/responses/R", Value: resp},
	}
	generated.Components.Callbacks = openapi3.Callbacks{
		"C":    {Ref: "./ext.yaml#/Cb", Value: cb},
		"Wrap": {Ref: "#/components/callbacks/C", Value: cb},
	}
	generated.Components.Links = openapi3.Links{
		"Alias":   {Ref: "#/components/responses/Wrap/links/l", Value: respLink},
		"CbAlias": {Ref: "#/components/callbacks/Wrap/~1hook/post/responses/200/links/l", Value: cbLink},
	}

	merged := MergePreserving(base, generated)
	require.Equal(t, "getA", merged.Paths.Value("/a/").Get.OperationID)

	require.Equal(t, "getASlash", merged.Components.Responses["R"].Value.Links["l"].Value.OperationID)
	require.Equal(t, "getASlash", merged.Components.Responses["Wrap"].Value.Links["l"].Value.OperationID)
	require.Equal(t, "getASlash", merged.Components.Links["Alias"].Value.OperationID)
	require.Equal(t, "./ext.yaml#/Resp", merged.Components.Responses["R"].Ref)
	require.Equal(t, "#/components/responses/R", merged.Components.Responses["Wrap"].Ref)
	require.Equal(t, "#/components/responses/Wrap/links/l", merged.Components.Links["Alias"].Ref)

	require.Equal(t, "getASlash", merged.Components.Callbacks["C"].Value.Value("/hook").Post.Responses.Value("200").Value.Links["l"].Value.OperationID)
	require.Equal(t, "getASlash", merged.Components.Callbacks["Wrap"].Value.Value("/hook").Post.Responses.Value("200").Value.Links["l"].Value.OperationID)
	require.Equal(t, "getASlash", merged.Components.Links["CbAlias"].Value.OperationID)
	require.Equal(t, "./ext.yaml#/Cb", merged.Components.Callbacks["C"].Ref)
	require.Equal(t, "#/components/callbacks/C", merged.Components.Callbacks["Wrap"].Ref)
	require.Equal(t, "#/components/callbacks/Wrap/~1hook/post/responses/200/links/l", merged.Components.Links["CbAlias"].Ref)

	require.Equal(t, "getASlash", respLink.OperationID)
	require.Equal(t, "getASlash", cbLink.OperationID)
	require.Same(t, resp, generated.Components.Responses["R"].Value)
	require.Same(t, cb, generated.Components.Callbacks["C"].Value)
	require.NoError(t, merged.Validate(context.Background()))
}

func TestMergePreserving_RewritesLinkAliasThroughDroppedPathKey(t *testing.T) {
	idParam := extract.Param{Name: "id", In: extract.InPath, Required: true, Schema: &extract.Schema{Type: "string"}}
	generated := FromSpec(&extract.Spec{
		Title:   "gen",
		Version: "1.0.0",
		Routes: []extract.Route{
			{Method: http.MethodGet, Path: "/a"},
			{Method: http.MethodGet, Path: "/a/"},
			{Method: http.MethodGet, Path: "/u/{id}", Params: []extract.Param{idParam}},
		},
	})
	require.Equal(t, "getA", generated.Paths.Value("/a").Get.OperationID)
	require.Equal(t, "getASlash", generated.Paths.Value("/a/").Get.OperationID)
	require.Equal(t, "getUId", generated.Paths.Value("/u/{id}").Get.OperationID)

	baseOp := issue84Op("getU")
	inline := attachResponseLink(baseOp, "next", "getASlash")
	extLink := &openapi3.Link{OperationID: "getASlash"}
	baseOp.Responses.Value("200").Value.Links["ext"] = &openapi3.LinkRef{
		Ref:   "https://example.com/links.yaml#/Ext",
		Value: extLink,
	}
	base := issue84Doc(map[string]*openapi3.PathItem{
		"/a":       {Get: issue84Op("fetchA")},
		"/u/{uid}": {Get: baseOp, Parameters: openapi3.Parameters{reviewPathParam("uid")}},
	})
	base.Components = &openapi3.Components{
		Links: openapi3.Links{
			"Alias": {
				Ref:   "#/paths/~1u~1{uid}/get/responses/200/links/next",
				Value: inline,
			},
			"ExtAlias": {
				Ref:   "#/paths/~1u~1{uid}/get/responses/200/links/ext",
				Value: extLink,
			},
		},
	}

	merged := MergePreserving(base, generated)
	require.Equal(t, "fetchA", merged.Paths.Value("/a").Get.OperationID)
	require.Equal(t, "getA", merged.Paths.Value("/a/").Get.OperationID)
	require.Equal(t, "getU", merged.Paths.Value("/u/{uid}").Get.OperationID)

	gotInline := merged.Paths.Value("/u/{uid}").Get.Responses.Value("200").Value.Links["next"]
	require.Equal(t, "getA", gotInline.Value.OperationID)
	gotAlias := merged.Components.Links["Alias"]
	require.Equal(t, "#/paths/~1u~1{uid}/get/responses/200/links/next", gotAlias.Ref)
	require.Equal(t, "getA", gotAlias.Value.OperationID)
	require.Same(t, gotInline.Value, gotAlias.Value)

	gotExt := merged.Components.Links["ExtAlias"]
	require.Equal(t, "#/paths/~1u~1{uid}/get/responses/200/links/ext", gotExt.Ref)
	require.Equal(t, "getASlash", gotExt.Value.OperationID)
	require.Equal(t, "https://example.com/links.yaml#/Ext", merged.Paths.Value("/u/{uid}").Get.Responses.Value("200").Value.Links["ext"].Ref)

	require.Equal(t, "getASlash", inline.OperationID)
	require.Equal(t, "getASlash", extLink.OperationID)
	require.Equal(t, "#/paths/~1u~1{uid}/get/responses/200/links/next", base.Components.Links["Alias"].Ref)
	require.Same(t, inline, base.Components.Links["Alias"].Value)
	require.NoError(t, merged.Validate(context.Background()))
}
