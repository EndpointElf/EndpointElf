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

func droppedUIDRemapDocs(t *testing.T) (generated, base *openapi3.T) {
	t.Helper()
	idParam := extract.Param{Name: "id", In: extract.InPath, Required: true, Schema: &extract.Schema{Type: "string"}}
	generated = FromSpec(&extract.Spec{
		Title:   "gen",
		Version: "1.0.0",
		Routes: []extract.Route{
			{Method: http.MethodGet, Path: "/u/{id}", Params: []extract.Param{idParam}},
			{Method: http.MethodGet, Path: "/u/{id}/", Params: []extract.Param{idParam}},
		},
	})
	base = issue84Doc(map[string]*openapi3.PathItem{
		"/u/{uid}":  {Get: issue84Op("fetchU"), Parameters: openapi3.Parameters{reviewPathParam("uid")}},
		"/u/{uid}/": {Post: issue84Op("postU"), Parameters: openapi3.Parameters{reviewPathParam("uid")}},
		"/u/{id}/":  {Post: issue84Op("postU2"), Parameters: openapi3.Parameters{reviewPathParam("id")}},
	})
	return generated, base
}

func TestMergePreserving_ResolvesNestedOperationCallbackPathItemPointer(t *testing.T) {
	t.Run("components callbacks nested pointer", func(t *testing.T) {
		generated, base := droppedUIDRemapDocs(t)
		innerOp := issue84Op("innerOp")
		outerOp := issue84Op("outerOp")
		outerOp.Callbacks = openapi3.Callbacks{
			"on": {Value: openapi3.NewCallback(openapi3.WithCallback("/inner", &openapi3.PathItem{Post: innerOp}))},
		}
		generated.Components.Callbacks = openapi3.Callbacks{
			"CB": {Value: openapi3.NewCallback(openapi3.WithCallback("/outer", &openapi3.PathItem{Post: outerOp}))},
		}
		const aliasRef = "#/components/callbacks/CB/~1outer/post/callbacks/on/~1inner"
		alias := &openapi3.PathItem{Ref: aliasRef, Post: innerOp}
		host := issue84Op("alHost")
		host.Callbacks = openapi3.Callbacks{
			"cb": {Value: openapi3.NewCallback(openapi3.WithCallback("/x", alias))},
		}
		generated.Paths.Set("/al", &openapi3.PathItem{Post: host})

		merged := MergePreserving(base, generated)
		ids := operationIDsByEndpoint(merged)
		require.Equal(t, "fetchU", ids["GET /u/{uid}"])
		require.Equal(t, "getUId", ids["GET /u/{id}/"])

		inner := merged.Components.Callbacks["CB"].Value.Value("/outer").Post.Callbacks["on"].Value.Value("/inner")
		got := merged.Paths.Value("/al").Post.Callbacks["cb"].Value.Value("/x")
		require.Equal(t, aliasRef, got.Ref)
		require.Equal(t, "innerOp", got.Post.OperationID)
		require.Same(t, inner.Post, got.Post)

		raw, err := json.Marshal(got)
		require.NoError(t, err)
		var asMap map[string]any
		require.NoError(t, json.Unmarshal(raw, &asMap))
		require.Equal(t, aliasRef, asMap["$ref"])
		require.NotContains(t, asMap, "post")

		require.Equal(t, aliasRef, alias.Ref)
		require.Same(t, innerOp, alias.Post)
		require.Same(t, innerOp, generated.Components.Callbacks["CB"].Value.Value("/outer").Post.Callbacks["on"].Value.Value("/inner").Post)
		require.Same(t, outerOp, generated.Components.Callbacks["CB"].Value.Value("/outer").Post)
		require.Same(t, alias, generated.Paths.Value("/al").Post.Callbacks["cb"].Value.Value("/x"))
		require.NoError(t, merged.Validate(context.Background()))
	})

	t.Run("paths nested pointer", func(t *testing.T) {
		generated, base := droppedUIDRemapDocs(t)
		innerOp := issue84Op("innerOp")
		outerOp := issue84Op("outerOp")
		outerOp.Callbacks = openapi3.Callbacks{
			"on": {Value: openapi3.NewCallback(openapi3.WithCallback("/inner", &openapi3.PathItem{Post: innerOp}))},
		}
		host := issue84Op("host")
		host.Callbacks = openapi3.Callbacks{
			"on": {Value: openapi3.NewCallback(openapi3.WithCallback("/outer", &openapi3.PathItem{Post: outerOp}))},
		}
		generated.Paths.Set("/h", &openapi3.PathItem{Post: host})
		const aliasRef = "#/paths/~1h/post/callbacks/on/~1outer/post/callbacks/on/~1inner"
		alias := &openapi3.PathItem{Ref: aliasRef, Post: innerOp}
		alHost := issue84Op("alHost")
		alHost.Callbacks = openapi3.Callbacks{
			"cb": {Value: openapi3.NewCallback(openapi3.WithCallback("/x", alias))},
		}
		generated.Paths.Set("/al", &openapi3.PathItem{Post: alHost})

		merged := MergePreserving(base, generated)
		ids := operationIDsByEndpoint(merged)
		require.Equal(t, "fetchU", ids["GET /u/{uid}"])
		require.Equal(t, "getUId", ids["GET /u/{id}/"])

		inner := merged.Paths.Value("/h").Post.Callbacks["on"].Value.Value("/outer").Post.Callbacks["on"].Value.Value("/inner")
		got := merged.Paths.Value("/al").Post.Callbacks["cb"].Value.Value("/x")
		require.Equal(t, aliasRef, got.Ref)
		require.Equal(t, "innerOp", got.Post.OperationID)
		require.Same(t, inner.Post, got.Post)

		raw, err := json.Marshal(got)
		require.NoError(t, err)
		var asMap map[string]any
		require.NoError(t, json.Unmarshal(raw, &asMap))
		require.Equal(t, aliasRef, asMap["$ref"])
		require.NotContains(t, asMap, "post")

		require.Equal(t, aliasRef, alias.Ref)
		require.Same(t, innerOp, alias.Post)
		require.Same(t, innerOp, generated.Paths.Value("/h").Post.Callbacks["on"].Value.Value("/outer").Post.Callbacks["on"].Value.Value("/inner").Post)
		require.Same(t, outerOp, generated.Paths.Value("/h").Post.Callbacks["on"].Value.Value("/outer").Post)
		require.Same(t, alias, generated.Paths.Value("/al").Post.Callbacks["cb"].Value.Value("/x"))
		require.NoError(t, merged.Validate(context.Background()))
	})
}

func TestMergePreserving_RewritesLinkThroughCallbackPathAliasInSameCallback(t *testing.T) {
	generated, base := reclaimGetASlashDocs(t)
	targetOp := issue84Op("targetOp")
	tlink := attachResponseLink(targetOp, "next", "getASlash")
	targetItem := &openapi3.PathItem{Post: targetOp}
	aliasItem := &openapi3.PathItem{Ref: "#/components/callbacks/CB/~1target", Post: targetOp}
	generated.Components.Callbacks = openapi3.Callbacks{
		"CB": {Value: openapi3.NewCallback(
			openapi3.WithCallback("/target", targetItem),
			openapi3.WithCallback("/alias", aliasItem),
		)},
	}
	generated.Components.Links = openapi3.Links{
		"ViaAlias": {Ref: "#/components/callbacks/CB/~1alias/post/responses/200/links/next", Value: tlink},
	}

	merged := MergePreserving(base, generated)
	require.Equal(t, "getA", merged.Paths.Value("/a/").Get.OperationID)

	cb := merged.Components.Callbacks["CB"].Value
	gotTarget := cb.Value("/target").Post.Responses.Value("200").Value.Links["next"].Value
	gotAlias := cb.Value("/alias").Post.Responses.Value("200").Value.Links["next"].Value
	via := merged.Components.Links["ViaAlias"]
	require.Equal(t, "getA", gotTarget.OperationID)
	require.Equal(t, "getA", gotAlias.OperationID)
	require.Equal(t, "getA", via.Value.OperationID)
	require.Equal(t, "#/components/callbacks/CB/~1alias/post/responses/200/links/next", via.Ref)
	require.Same(t, gotTarget, gotAlias)
	require.Same(t, gotTarget, via.Value)

	raw, err := json.Marshal(via)
	require.NoError(t, err)
	require.JSONEq(t, `{"$ref":"#/components/callbacks/CB/~1alias/post/responses/200/links/next"}`, string(raw))
	raw, err = json.Marshal(cb.Value("/alias"))
	require.NoError(t, err)
	var asMap map[string]any
	require.NoError(t, json.Unmarshal(raw, &asMap))
	require.Equal(t, "#/components/callbacks/CB/~1target", asMap["$ref"])
	require.NotContains(t, asMap, "post")

	require.Equal(t, "getASlash", tlink.OperationID)
	require.Same(t, tlink, generated.Components.Links["ViaAlias"].Value)
	require.Same(t, tlink, generated.Components.Callbacks["CB"].Value.Value("/target").Post.Responses.Value("200").Value.Links["next"].Value)
	require.Same(t, targetItem, generated.Components.Callbacks["CB"].Value.Value("/target"))
	require.Same(t, aliasItem, generated.Components.Callbacks["CB"].Value.Value("/alias"))
	require.Equal(t, "#/components/callbacks/CB/~1target", aliasItem.Ref)
	require.Same(t, targetOp, aliasItem.Post)
	require.NoError(t, merged.Validate(context.Background()))
}

func TestMergePreserving_RebindsPathItemAliasFromReboundTarget(t *testing.T) {
	generated, base := droppedUIDRemapDocs(t)

	dOp := issue84Op("getD")
	origLink := &openapi3.Link{OperationID: "getUIdSlash", Parameters: map[string]any{"uid": "$request.path.uid"}}
	dOp.Responses.Value("200").Value.Links = openapi3.Links{"next": {Value: origLink}}
	generated.Paths.Set("/d", &openapi3.PathItem{Get: dOp})

	alias := &openapi3.PathItem{Ref: "#/paths/~1d", Get: dOp}
	host := issue84Op("cbHost")
	host.Callbacks = openapi3.Callbacks{
		"on": {Value: openapi3.NewCallback(openapi3.WithCallback("/hook", alias))},
	}
	generated.Paths.Set("/c", &openapi3.PathItem{Post: host})

	compAlias := &openapi3.PathItem{Ref: "#/paths/~1c", Post: host}
	generated.Components.Callbacks = openapi3.Callbacks{
		"Outer": {Value: openapi3.NewCallback(openapi3.WithCallback("/hook", compAlias))},
	}

	early := issue84Op("earlyHost")
	early.Callbacks = openapi3.Callbacks{
		"on2": {Value: openapi3.NewCallback(openapi3.WithCallback("/hook", &openapi3.PathItem{Ref: "#/paths/~1c", Post: host}))},
	}
	generated.Paths.Set("/0p", &openapi3.PathItem{Post: early})

	merged := MergePreserving(base, generated)
	ids := operationIDsByEndpoint(merged)
	require.Equal(t, "fetchU", ids["GET /u/{uid}"])
	require.Equal(t, "getUId", ids["GET /u/{id}/"])

	wantParams := map[string]any{"id": "$request.path.uid"}
	innerParams := func(item *openapi3.PathItem) map[string]any {
		t.Helper()
		require.NotNil(t, item)
		require.NotNil(t, item.Post)
		hook := item.Post.Callbacks["on"].Value.Value("/hook")
		require.Equal(t, "#/paths/~1d", hook.Ref)
		return hook.Get.Responses.Value("200").Value.Links["next"].Value.Parameters
	}

	direct := merged.Paths.Value("/c")
	require.Equal(t, wantParams, innerParams(direct))

	comp := merged.Components.Callbacks["Outer"].Value.Value("/hook")
	require.Equal(t, "#/paths/~1c", comp.Ref)
	require.Equal(t, wantParams, innerParams(comp))
	require.Same(t, direct.Post, comp.Post)

	earlyGot := merged.Paths.Value("/0p").Post.Callbacks["on2"].Value.Value("/hook")
	require.Equal(t, "#/paths/~1c", earlyGot.Ref)
	require.Equal(t, wantParams, innerParams(earlyGot))
	require.Same(t, direct.Post, earlyGot.Post)

	raw, err := json.Marshal(comp)
	require.NoError(t, err)
	var asMap map[string]any
	require.NoError(t, json.Unmarshal(raw, &asMap))
	require.Equal(t, "#/paths/~1c", asMap["$ref"])
	require.NotContains(t, asMap, "post")

	require.Equal(t, "getUIdSlash", origLink.OperationID)
	require.Equal(t, map[string]any{"uid": "$request.path.uid"}, origLink.Parameters)
	require.Same(t, origLink, generated.Paths.Value("/d").Get.Responses.Value("200").Value.Links["next"].Value)
	require.Equal(t, "#/paths/~1d", alias.Ref)
	require.Same(t, alias, generated.Paths.Value("/c").Post.Callbacks["on"].Value.Value("/hook"))
	require.Same(t, dOp, alias.Get)
	require.Equal(t, "#/paths/~1c", compAlias.Ref)
	require.Same(t, host, compAlias.Post)
	require.Same(t, host, generated.Paths.Value("/0p").Post.Callbacks["on2"].Value.Value("/hook").Post)
	require.NoError(t, merged.Validate(context.Background()))
}

func TestMergePreserving_RejectsCyclicCallbackPathItemAlias(t *testing.T) {
	t.Run("self", func(t *testing.T) {
		generated, base := reclaimGetASlashDocs(t)
		op := issue84Op("loopOp")
		tlink := attachResponseLink(op, "next", "getASlash")
		aliasItem := &openapi3.PathItem{Ref: "#/components/callbacks/CB/~1alias", Post: op}
		generated.Components.Callbacks = openapi3.Callbacks{
			"CB": {Value: openapi3.NewCallback(openapi3.WithCallback("/alias", aliasItem))},
		}
		generated.Components.Links = openapi3.Links{
			"ViaAlias": {Ref: "#/components/callbacks/CB/~1alias/post/responses/200/links/next", Value: tlink},
		}

		merged := MergePreserving(base, generated)
		require.Equal(t, "getA", merged.Paths.Value("/a/").Get.OperationID)
		require.Equal(t, "getASlash", merged.Components.Links["ViaAlias"].Value.OperationID)
		require.Equal(t, "#/components/callbacks/CB/~1alias/post/responses/200/links/next", merged.Components.Links["ViaAlias"].Ref)
		require.Equal(t, "getASlash", merged.Components.Callbacks["CB"].Value.Value("/alias").Post.Responses.Value("200").Value.Links["next"].Value.OperationID)

		require.Equal(t, "getASlash", tlink.OperationID)
		require.Same(t, tlink, generated.Components.Links["ViaAlias"].Value)
		require.Same(t, aliasItem, generated.Components.Callbacks["CB"].Value.Value("/alias"))
		require.Equal(t, "#/components/callbacks/CB/~1alias", aliasItem.Ref)
		require.NoError(t, merged.Validate(context.Background()))
	})

	t.Run("two-cycle", func(t *testing.T) {
		generated, base := reclaimGetASlashDocs(t)
		op := issue84Op("loopOp")
		tlink := attachResponseLink(op, "next", "getASlash")
		aItem := &openapi3.PathItem{Ref: "#/components/callbacks/CB/~1b", Post: op}
		bItem := &openapi3.PathItem{Ref: "#/components/callbacks/CB/~1a", Post: op}
		generated.Components.Callbacks = openapi3.Callbacks{
			"CB": {Value: openapi3.NewCallback(
				openapi3.WithCallback("/a", aItem),
				openapi3.WithCallback("/b", bItem),
			)},
		}
		generated.Components.Links = openapi3.Links{
			"ViaA": {Ref: "#/components/callbacks/CB/~1a/post/responses/200/links/next", Value: tlink},
			"ViaB": {Ref: "#/components/callbacks/CB/~1b/post/responses/200/links/next", Value: tlink},
		}

		merged := MergePreserving(base, generated)
		require.Equal(t, "getA", merged.Paths.Value("/a/").Get.OperationID)
		require.Equal(t, "getASlash", merged.Components.Links["ViaA"].Value.OperationID)
		require.Equal(t, "getASlash", merged.Components.Links["ViaB"].Value.OperationID)
		require.Equal(t, "#/components/callbacks/CB/~1a/post/responses/200/links/next", merged.Components.Links["ViaA"].Ref)
		require.Equal(t, "#/components/callbacks/CB/~1b/post/responses/200/links/next", merged.Components.Links["ViaB"].Ref)

		require.Equal(t, "getASlash", tlink.OperationID)
		require.Same(t, tlink, generated.Components.Links["ViaA"].Value)
		require.Same(t, aItem, generated.Components.Callbacks["CB"].Value.Value("/a"))
		require.Same(t, bItem, generated.Components.Callbacks["CB"].Value.Value("/b"))
		require.NoError(t, merged.Validate(context.Background()))
	})
}

func TestMergePreserving_RebindsCyclicComponentCallbackAliasToPath(t *testing.T) {
	generated, base := droppedUIDRemapDocs(t)

	dOp := issue84Op("getD")
	origLink := &openapi3.Link{OperationID: "getUIdSlash", Parameters: map[string]any{"uid": "$request.path.uid"}}
	dOp.Responses.Value("200").Value.Links = openapi3.Links{"next": {Value: origLink}}
	generated.Paths.Set("/d", &openapi3.PathItem{Get: dOp})

	alias := &openapi3.PathItem{Ref: "#/paths/~1d", Get: dOp}
	host := issue84Op("cbHost")
	onEvent := openapi3.NewCallback(openapi3.WithCallback("/url", &openapi3.PathItem{Ref: "#/paths/~1c", Post: host}))
	host.Callbacks = openapi3.Callbacks{
		"on":   {Value: openapi3.NewCallback(openapi3.WithCallback("/hook", alias))},
		"back": {Ref: "#/components/callbacks/OnEvent", Value: onEvent},
	}
	generated.Paths.Set("/c", &openapi3.PathItem{Post: host})
	generated.Components.Callbacks = openapi3.Callbacks{"OnEvent": {Value: onEvent}}

	merged := MergePreserving(base, generated)
	ids := operationIDsByEndpoint(merged)
	require.Equal(t, "fetchU", ids["GET /u/{uid}"])
	require.Equal(t, "getUId", ids["GET /u/{id}/"])

	wantParams := map[string]any{"id": "$request.path.uid"}
	innerParams := func(item *openapi3.PathItem) map[string]any {
		t.Helper()
		require.NotNil(t, item)
		require.NotNil(t, item.Post)
		hook := item.Post.Callbacks["on"].Value.Value("/hook")
		require.Equal(t, "#/paths/~1d", hook.Ref)
		return hook.Get.Responses.Value("200").Value.Links["next"].Value.Parameters
	}

	direct := merged.Paths.Value("/c")
	require.Equal(t, wantParams, innerParams(direct))

	onEventGot := merged.Components.Callbacks["OnEvent"].Value
	aliasItem := onEventGot.Value("/url")
	require.Equal(t, "#/paths/~1c", aliasItem.Ref)
	require.Equal(t, wantParams, innerParams(aliasItem))
	require.Same(t, direct.Post, aliasItem.Post)

	back := direct.Post.Callbacks["back"]
	require.Equal(t, "#/components/callbacks/OnEvent", back.Ref)
	require.Same(t, onEventGot, back.Value)

	raw, err := json.Marshal(aliasItem)
	require.NoError(t, err)
	var asMap map[string]any
	require.NoError(t, json.Unmarshal(raw, &asMap))
	require.Equal(t, "#/paths/~1c", asMap["$ref"])
	require.NotContains(t, asMap, "post")

	require.Equal(t, "getUIdSlash", origLink.OperationID)
	require.Equal(t, map[string]any{"uid": "$request.path.uid"}, origLink.Parameters)
	require.Same(t, origLink, generated.Paths.Value("/d").Get.Responses.Value("200").Value.Links["next"].Value)
	require.Same(t, onEvent, generated.Components.Callbacks["OnEvent"].Value)
	require.Same(t, host, generated.Paths.Value("/c").Post)
	require.Equal(t, "#/paths/~1c", generated.Components.Callbacks["OnEvent"].Value.Value("/url").Ref)
	require.NoError(t, merged.Validate(context.Background()))
}

func TestMergePreserving_RebindsSharedPathItemAliasFromReentrantComponentCallback(t *testing.T) {
	generated, base := droppedUIDRemapDocs(t)

	dOp := issue84Op("getD")
	origLink := &openapi3.Link{OperationID: "getUIdSlash", Parameters: map[string]any{"uid": "$request.path.uid"}}
	dOp.Responses.Value("200").Value.Links = openapi3.Links{"next": {Value: origLink}}
	generated.Paths.Set("/d", &openapi3.PathItem{Get: dOp})

	alias := &openapi3.PathItem{Ref: "#/paths/~1d", Get: dOp}
	host := issue84Op("cbHost")
	host.Callbacks = openapi3.Callbacks{
		"on": {Value: openapi3.NewCallback(openapi3.WithCallback("/hook", alias))},
	}
	shared := &openapi3.PathItem{Ref: "#/paths/~1c", Post: host}
	generated.Paths.Set("/c", &openapi3.PathItem{Post: host})
	aa := openapi3.NewCallback(openapi3.WithCallback("/y", shared))
	bb := openapi3.NewCallback(openapi3.WithCallback("/y", shared))
	host.Callbacks["back"] = &openapi3.CallbackRef{Ref: "#/components/callbacks/BB", Value: bb}
	generated.Components.Callbacks = openapi3.Callbacks{"AA": {Value: aa}, "BB": {Value: bb}}

	merged := MergePreserving(base, generated)
	ids := operationIDsByEndpoint(merged)
	require.Equal(t, "fetchU", ids["GET /u/{uid}"])
	require.Equal(t, "getUId", ids["GET /u/{id}/"])

	wantParams := map[string]any{"id": "$request.path.uid"}
	innerParams := func(item *openapi3.PathItem) map[string]any {
		t.Helper()
		require.NotNil(t, item)
		require.NotNil(t, item.Post)
		hook := item.Post.Callbacks["on"].Value.Value("/hook")
		require.Equal(t, "#/paths/~1d", hook.Ref)
		return hook.Get.Responses.Value("200").Value.Links["next"].Value.Parameters
	}

	direct := merged.Paths.Value("/c")
	gotAA := merged.Components.Callbacks["AA"].Value.Value("/y")
	gotBB := merged.Components.Callbacks["BB"].Value.Value("/y")
	require.Equal(t, "#/paths/~1c", gotAA.Ref)
	require.Equal(t, "#/paths/~1c", gotBB.Ref)
	require.Equal(t, wantParams, innerParams(direct))
	require.Equal(t, wantParams, innerParams(gotAA))
	require.Equal(t, wantParams, innerParams(gotBB))
	require.Same(t, direct.Post, gotAA.Post)
	require.Same(t, direct.Post, gotBB.Post)
	require.Same(t, gotAA, gotBB)

	raw, err := json.Marshal(gotBB)
	require.NoError(t, err)
	var asMap map[string]any
	require.NoError(t, json.Unmarshal(raw, &asMap))
	require.Equal(t, "#/paths/~1c", asMap["$ref"])
	require.NotContains(t, asMap, "post")

	require.Equal(t, "getUIdSlash", origLink.OperationID)
	require.Equal(t, map[string]any{"uid": "$request.path.uid"}, origLink.Parameters)
	require.Same(t, origLink, generated.Paths.Value("/d").Get.Responses.Value("200").Value.Links["next"].Value)
	require.Same(t, shared, generated.Components.Callbacks["AA"].Value.Value("/y"))
	require.Same(t, shared, generated.Components.Callbacks["BB"].Value.Value("/y"))
	require.Same(t, host, shared.Post)
	require.Same(t, alias, generated.Paths.Value("/c").Post.Callbacks["on"].Value.Value("/hook"))
	require.Same(t, dOp, alias.Get)
	require.Same(t, host, generated.Paths.Value("/c").Post)
	require.NoError(t, merged.Validate(context.Background()))
}

func TestMergePreserving_RewritesLinkThroughCallbackPathAliasToEnclosingPath(t *testing.T) {
	generated, base := reclaimGetASlashDocs(t)
	hOp := issue84Op("hOp")
	tlink := attachResponseLink(hOp, "next", "getASlash")
	aliasItem := &openapi3.PathItem{Ref: "#/paths/~1h", Post: hOp}
	hOp.Callbacks = openapi3.Callbacks{
		"on": {Value: openapi3.NewCallback(openapi3.WithCallback("/again", aliasItem))},
	}
	generated.Paths.Set("/h", &openapi3.PathItem{Post: hOp})
	generated.Components.Links = openapi3.Links{
		"Via": {Ref: "#/paths/~1h/post/callbacks/on/~1again/post/responses/200/links/next", Value: tlink},
	}

	merged := MergePreserving(base, generated)
	require.Equal(t, "getA", merged.Paths.Value("/a/").Get.OperationID)

	gotTarget := merged.Paths.Value("/h").Post.Responses.Value("200").Value.Links["next"].Value
	gotAlias := merged.Paths.Value("/h").Post.Callbacks["on"].Value.Value("/again").Post.Responses.Value("200").Value.Links["next"].Value
	via := merged.Components.Links["Via"]
	require.Equal(t, "getA", gotTarget.OperationID)
	require.Equal(t, "getA", gotAlias.OperationID)
	require.Equal(t, "getA", via.Value.OperationID)
	require.Equal(t, "#/paths/~1h/post/callbacks/on/~1again/post/responses/200/links/next", via.Ref)
	require.Same(t, gotTarget, gotAlias)
	require.Same(t, gotTarget, via.Value)
	require.Same(t, merged.Paths.Value("/h").Post, merged.Paths.Value("/h").Post.Callbacks["on"].Value.Value("/again").Post)

	raw, err := json.Marshal(via)
	require.NoError(t, err)
	require.JSONEq(t, `{"$ref":"#/paths/~1h/post/callbacks/on/~1again/post/responses/200/links/next"}`, string(raw))
	raw, err = json.Marshal(merged.Paths.Value("/h").Post.Callbacks["on"].Value.Value("/again"))
	require.NoError(t, err)
	var asMap map[string]any
	require.NoError(t, json.Unmarshal(raw, &asMap))
	require.Equal(t, "#/paths/~1h", asMap["$ref"])
	require.NotContains(t, asMap, "post")

	require.Equal(t, "getASlash", tlink.OperationID)
	require.Same(t, tlink, generated.Components.Links["Via"].Value)
	require.Same(t, aliasItem, generated.Paths.Value("/h").Post.Callbacks["on"].Value.Value("/again"))
	require.Equal(t, "#/paths/~1h", aliasItem.Ref)
	require.Same(t, hOp, aliasItem.Post)
	require.Same(t, hOp, generated.Paths.Value("/h").Post)
	require.NoError(t, merged.Validate(context.Background()))
}

func TestMergePreserving_RebindsSecondComponentCallbackAliasOfInProgressPath(t *testing.T) {
	generated, base := droppedUIDRemapDocs(t)

	dOp := issue84Op("getD")
	origLink := &openapi3.Link{OperationID: "getUIdSlash", Parameters: map[string]any{"uid": "$request.path.uid"}}
	dOp.Responses.Value("200").Value.Links = openapi3.Links{"next": {Value: origLink}}
	generated.Paths.Set("/d", &openapi3.PathItem{Get: dOp})

	alias := &openapi3.PathItem{Ref: "#/paths/~1d", Get: dOp}
	host := issue84Op("cbHost")
	bCB := openapi3.NewCallback(openapi3.WithCallback("/b", &openapi3.PathItem{Ref: "#/paths/~1c", Post: host}))
	host.Callbacks = openapi3.Callbacks{
		"on": {Value: openapi3.NewCallback(openapi3.WithCallback("/hook", alias))},
		"b":  {Ref: "#/components/callbacks/B", Value: bCB},
	}
	generated.Paths.Set("/c", &openapi3.PathItem{Post: host})
	generated.Components.Callbacks = openapi3.Callbacks{
		"A": {Value: openapi3.NewCallback(openapi3.WithCallback("/a", &openapi3.PathItem{Ref: "#/paths/~1c", Post: host}))},
		"B": {Value: bCB},
	}

	merged := MergePreserving(base, generated)
	ids := operationIDsByEndpoint(merged)
	require.Equal(t, "fetchU", ids["GET /u/{uid}"])
	require.Equal(t, "getUId", ids["GET /u/{id}/"])

	wantParams := map[string]any{"id": "$request.path.uid"}
	innerParams := func(item *openapi3.PathItem) map[string]any {
		t.Helper()
		require.NotNil(t, item)
		require.NotNil(t, item.Post)
		hook := item.Post.Callbacks["on"].Value.Value("/hook")
		require.Equal(t, "#/paths/~1d", hook.Ref)
		return hook.Get.Responses.Value("200").Value.Links["next"].Value.Parameters
	}

	direct := merged.Paths.Value("/c")
	gotA := merged.Components.Callbacks["A"].Value.Value("/a")
	gotB := merged.Components.Callbacks["B"].Value.Value("/b")
	require.Equal(t, "#/paths/~1c", gotA.Ref)
	require.Equal(t, "#/paths/~1c", gotB.Ref)
	require.Equal(t, wantParams, innerParams(direct))
	require.Equal(t, wantParams, innerParams(gotA))
	require.Equal(t, wantParams, innerParams(gotB))
	require.Same(t, direct.Post, gotA.Post)
	require.Same(t, direct.Post, gotB.Post)

	raw, err := json.Marshal(gotB)
	require.NoError(t, err)
	var asMap map[string]any
	require.NoError(t, json.Unmarshal(raw, &asMap))
	require.Equal(t, "#/paths/~1c", asMap["$ref"])
	require.NotContains(t, asMap, "post")

	require.Equal(t, "getUIdSlash", origLink.OperationID)
	require.Equal(t, map[string]any{"uid": "$request.path.uid"}, origLink.Parameters)
	require.Same(t, origLink, generated.Paths.Value("/d").Get.Responses.Value("200").Value.Links["next"].Value)
	require.Same(t, bCB, generated.Components.Callbacks["B"].Value)
	require.Same(t, host, generated.Paths.Value("/c").Post)
	require.Same(t, alias, generated.Paths.Value("/c").Post.Callbacks["on"].Value.Value("/hook"))
	require.Same(t, dOp, alias.Get)
	require.Equal(t, "#/paths/~1c", generated.Components.Callbacks["A"].Value.Value("/a").Ref)
	require.Equal(t, "#/paths/~1c", generated.Components.Callbacks["B"].Value.Value("/b").Ref)
	require.NoError(t, merged.Validate(context.Background()))
}

func TestExternallyOwnedComponentRef_PathItemPointerWalk(t *testing.T) {
	t.Run("callback alias to enclosing path is local", func(t *testing.T) {
		op := issue84Op("hOp")
		attachResponseLink(op, "next", "getASlash")
		item := &openapi3.PathItem{Post: op}
		op.Callbacks = openapi3.Callbacks{
			"on": {Value: openapi3.NewCallback(openapi3.WithCallback("/again", &openapi3.PathItem{Ref: "#/paths/~1h", Post: op}))},
		}
		doc := &openapi3.T{Paths: openapi3.NewPaths()}
		doc.Paths.Set("/h", item)
		ref := "#/paths/~1h/post/callbacks/on/~1again/post/responses/200/links/next"
		require.False(t, externallyOwnedComponentRef(doc, ref, "links", nil))
	})

	t.Run("structural PathItem revisit is local and terminates", func(t *testing.T) {
		op := issue84Op("hOp")
		attachResponseLink(op, "next", "getASlash")
		item := &openapi3.PathItem{Post: op}
		op.Callbacks = openapi3.Callbacks{
			"on": {Value: openapi3.NewCallback(openapi3.WithCallback("/again", item))},
		}
		doc := &openapi3.T{Paths: openapi3.NewPaths()}
		doc.Paths.Set("/h", item)
		ref := "#/paths/~1h/post/callbacks/on/~1again/post/responses/200/links/next"
		require.False(t, externallyOwnedComponentRef(doc, ref, "links", nil))
	})

	t.Run("self-ref PathItem alias is a cycle", func(t *testing.T) {
		op := issue84Op("hOp")
		attachResponseLink(op, "next", "getASlash")
		alias := &openapi3.PathItem{Ref: "#/paths/~1h/post/callbacks/on/~1again", Post: op}
		op.Callbacks = openapi3.Callbacks{
			"on": {Value: openapi3.NewCallback(openapi3.WithCallback("/again", alias))},
		}
		doc := &openapi3.T{Paths: openapi3.NewPaths()}
		doc.Paths.Set("/h", &openapi3.PathItem{Post: op})
		require.True(t, externallyOwnedComponentRef(doc, "#/paths/~1h/post/callbacks/on/~1again", "pathItems", nil))
		require.True(t, externallyOwnedComponentRef(doc, "#/paths/~1h/post/callbacks/on/~1again/post/responses/200/links/next", "links", nil))
	})

	t.Run("two-cycle PathItem aliases are a cycle", func(t *testing.T) {
		op := issue84Op("hOp")
		attachResponseLink(op, "next", "getASlash")
		a := &openapi3.PathItem{Ref: "#/paths/~1h/post/callbacks/on/~1b", Post: op}
		b := &openapi3.PathItem{Ref: "#/paths/~1h/post/callbacks/on/~1a", Post: op}
		op.Callbacks = openapi3.Callbacks{
			"on": {Value: openapi3.NewCallback(
				openapi3.WithCallback("/a", a),
				openapi3.WithCallback("/b", b),
			)},
		}
		doc := &openapi3.T{Paths: openapi3.NewPaths()}
		doc.Paths.Set("/h", &openapi3.PathItem{Post: op})
		require.True(t, externallyOwnedComponentRef(doc, "#/paths/~1h/post/callbacks/on/~1a", "pathItems", nil))
		require.True(t, externallyOwnedComponentRef(doc, "#/paths/~1h/post/callbacks/on/~1b", "pathItems", nil))
		require.True(t, externallyOwnedComponentRef(doc, "#/paths/~1h/post/callbacks/on/~1a/post/responses/200/links/next", "links", nil))
	})
}
