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

func TestMergePreserving_RewritesLinkAfterCompletedResponseOwnershipCheck(t *testing.T) {
	generated, base := reclaimGetASlashDocs(t)
	desc := "ok"
	target := &openapi3.Link{OperationID: "getASlash"}
	s := &openapi3.ResponseRef{Value: &openapi3.Response{
		Description: &desc,
		Links: openapi3.Links{
			"target": {Value: target},
			"first":  {Ref: "#/components/responses/R/links/target", Value: target},
		},
	}}
	r := &openapi3.ResponseRef{Ref: "#/components/responses/S", Value: s.Value}
	alias := &openapi3.LinkRef{Ref: "#/components/responses/R/links/first", Value: target}
	generated.Components.Responses = openapi3.ResponseBodies{"S": s, "R": r}
	generated.Components.Links = openapi3.Links{"Alias": alias}

	merged := MergePreserving(base, generated)
	require.Equal(t, "getA", merged.Paths.Value("/a/").Get.OperationID)

	gotTarget := merged.Components.Responses["S"].Value.Links["target"].Value
	gotFirst := merged.Components.Responses["S"].Value.Links["first"].Value
	gotAlias := merged.Components.Links["Alias"]
	require.Equal(t, "getA", gotTarget.OperationID)
	require.Equal(t, "getA", gotFirst.OperationID)
	require.Equal(t, "getA", gotAlias.Value.OperationID)
	require.Equal(t, "#/components/responses/R/links/first", gotAlias.Ref)
	require.Same(t, gotTarget, gotAlias.Value)
	require.Same(t, gotTarget, gotFirst)

	require.Equal(t, "getASlash", target.OperationID)
	require.Same(t, target, generated.Components.Links["Alias"].Value)
	require.Same(t, target, generated.Components.Responses["S"].Value.Links["target"].Value)
	require.Equal(t, "#/components/responses/R/links/first", generated.Components.Links["Alias"].Ref)
	require.Equal(t, "#/components/responses/S", generated.Components.Responses["R"].Ref)
	require.Same(t, alias, generated.Components.Links["Alias"])
	require.Same(t, s, generated.Components.Responses["S"])
	require.Same(t, r, generated.Components.Responses["R"])

	raw, err := json.Marshal(gotAlias)
	require.NoError(t, err)
	require.JSONEq(t, `{"$ref":"#/components/responses/R/links/first"}`, string(raw))
	require.NoError(t, merged.Validate(context.Background()))
}

func TestMergePreserving_RewritesLinkAfterCompletedCallbackOwnershipCheck(t *testing.T) {
	generated, base := reclaimGetASlashDocs(t)
	target := &openapi3.Link{OperationID: "getASlash"}
	mk := func() *openapi3.Operation {
		op := issue84Op("cbOp")
		op.Responses.Value("200").Value.Links = openapi3.Links{
			"target": {Value: target},
			"first":  {Ref: "#/components/callbacks/R/~1hook/post/responses/200/links/target", Value: target},
		}
		return op
	}
	s := openapi3.NewCallback(openapi3.WithCallback("/hook", &openapi3.PathItem{Post: mk()}))
	generated.Components.Callbacks = openapi3.Callbacks{
		"S": {Value: s},
		"R": {Ref: "#/components/callbacks/S", Value: s},
	}
	alias := &openapi3.LinkRef{
		Ref:   "#/components/callbacks/R/~1hook/post/responses/200/links/first",
		Value: target,
	}
	generated.Components.Links = openapi3.Links{"Alias": alias}

	merged := MergePreserving(base, generated)
	require.Equal(t, "getA", merged.Paths.Value("/a/").Get.OperationID)

	links := merged.Components.Callbacks["S"].Value.Value("/hook").Post.Responses.Value("200").Value.Links
	gotAlias := merged.Components.Links["Alias"]
	require.Equal(t, "getA", links["target"].Value.OperationID)
	require.Equal(t, "getA", links["first"].Value.OperationID)
	require.Equal(t, "getA", gotAlias.Value.OperationID)
	require.Equal(t, "#/components/callbacks/R/~1hook/post/responses/200/links/first", gotAlias.Ref)
	require.Same(t, links["target"].Value, gotAlias.Value)
	require.Same(t, links["target"].Value, links["first"].Value)

	require.Equal(t, "getASlash", target.OperationID)
	require.Same(t, target, generated.Components.Links["Alias"].Value)
	require.Equal(t, "#/components/callbacks/S", generated.Components.Callbacks["R"].Ref)
	require.Same(t, s, generated.Components.Callbacks["S"].Value)
	require.Same(t, s, generated.Components.Callbacks["R"].Value)
	require.Same(t, alias, generated.Components.Links["Alias"])

	raw, err := json.Marshal(gotAlias)
	require.NoError(t, err)
	require.JSONEq(t, `{"$ref":"#/components/callbacks/R/~1hook/post/responses/200/links/first"}`, string(raw))
	require.NoError(t, merged.Validate(context.Background()))
}

func TestMergePreserving_RetargetsLocalCallbackPathAliasParameterKeys(t *testing.T) {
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

	generated.OpenAPI = Version311
	whAlias := &openapi3.PathItem{Ref: "#/paths/~1d", Get: dOp}
	generated.Webhooks = map[string]*openapi3.PathItem{"h": whAlias}

	compAlias := &openapi3.PathItem{Ref: "#/paths/~1d", Get: dOp}
	generated.Components.Callbacks = openapi3.Callbacks{
		"On": {Value: openapi3.NewCallback(openapi3.WithCallback("/hook", compAlias))},
	}

	base := issue84Doc(map[string]*openapi3.PathItem{
		"/u/{uid}":  {Get: issue84Op("fetchU"), Parameters: openapi3.Parameters{reviewPathParam("uid")}},
		"/u/{uid}/": {Post: issue84Op("postU"), Parameters: openapi3.Parameters{reviewPathParam("uid")}},
		"/u/{id}/":  {Post: issue84Op("postU2"), Parameters: openapi3.Parameters{reviewPathParam("id")}},
	})

	merged := MergePreserving(base, generated)
	ids := operationIDsByEndpoint(merged)
	require.Equal(t, "fetchU", ids["GET /u/{uid}"])
	require.Equal(t, "getUId", ids["GET /u/{id}/"])

	wantParams := map[string]any{"id": "$request.path.uid"}
	inline := merged.Paths.Value("/d").Get.Responses.Value("200").Value.Links["next"].Value
	require.Equal(t, "getUId", inline.OperationID)
	require.Equal(t, wantParams, inline.Parameters)

	got := merged.Paths.Value("/c").Post.Callbacks["on"].Value.Value("/hook")
	require.Equal(t, "#/paths/~1d", got.Ref)
	require.Same(t, merged.Paths.Value("/d").Get, got.Get)
	aliasLink := got.Get.Responses.Value("200").Value.Links["next"].Value
	require.Equal(t, "getUId", aliasLink.OperationID)
	require.Equal(t, wantParams, aliasLink.Parameters)
	require.Same(t, inline, aliasLink)

	wh := merged.Webhooks["h"]
	require.Equal(t, "#/paths/~1d", wh.Ref)
	require.Same(t, merged.Paths.Value("/d").Get, wh.Get)
	require.Equal(t, wantParams, wh.Get.Responses.Value("200").Value.Links["next"].Value.Parameters)

	comp := merged.Components.Callbacks["On"].Value.Value("/hook")
	require.Equal(t, "#/paths/~1d", comp.Ref)
	require.Same(t, merged.Paths.Value("/d").Get, comp.Get)
	require.Equal(t, wantParams, comp.Get.Responses.Value("200").Value.Links["next"].Value.Parameters)

	raw, err := json.Marshal(got)
	require.NoError(t, err)
	var asMap map[string]any
	require.NoError(t, json.Unmarshal(raw, &asMap))
	require.Equal(t, "#/paths/~1d", asMap["$ref"])
	require.NotContains(t, asMap, "get")

	docJSON, err := merged.MarshalJSON()
	require.NoError(t, err)
	reopened, err := openapi3.NewLoader().LoadFromData(docJSON)
	require.NoError(t, err)
	reAlias := reopened.Paths.Value("/c").Post.Callbacks["on"].Value.Value("/hook")
	require.Equal(t, "#/paths/~1d", reAlias.Ref)
	reLink := reAlias.Get.Responses.Value("200").Value.Links["next"].Value
	require.Equal(t, "getUId", reLink.OperationID)
	require.Equal(t, wantParams, reLink.Parameters)

	require.Equal(t, "getUIdSlash", origLink.OperationID)
	require.Equal(t, map[string]any{"uid": "$request.path.uid"}, origLink.Parameters)
	require.Same(t, origLink, generated.Paths.Value("/d").Get.Responses.Value("200").Value.Links["next"].Value)
	require.Equal(t, "#/paths/~1d", alias.Ref)
	require.Same(t, alias, generated.Paths.Value("/c").Post.Callbacks["on"].Value.Value("/hook"))
	require.Same(t, dOp, alias.Get)
	require.Equal(t, "#/paths/~1d", whAlias.Ref)
	require.Same(t, dOp, whAlias.Get)
	require.Equal(t, "#/paths/~1d", compAlias.Ref)
	require.Same(t, dOp, compAlias.Get)
	require.Equal(t, "getUIdSlash", generated.Paths.Value("/u/{id}/").Get.OperationID)
	require.NoError(t, merged.Validate(context.Background()))
}

func TestMergePreserving_SkipsCallbackAliasToExternalPathItem(t *testing.T) {
	generated, base := reclaimGetASlashDocs(t)

	extTarget := issue84Op("extOp")
	extLink := attachResponseLink(extTarget, "next", "getASlash")
	extItem := &openapi3.PathItem{
		Ref: "https://example.com/cb.yaml#/paths/~1x",
		Get: extTarget,
	}
	generated.Paths.Set("/d", extItem)

	alias := &openapi3.PathItem{Ref: "#/paths/~1d", Get: extTarget}
	host := issue84Op("cbHost")
	host.Callbacks = openapi3.Callbacks{
		"on": {Value: openapi3.NewCallback(openapi3.WithCallback("/hook", alias))},
	}
	generated.Paths.Set("/c", &openapi3.PathItem{Post: host})

	generated.OpenAPI = Version311
	whAlias := &openapi3.PathItem{Ref: "#/paths/~1d", Get: extTarget}
	generated.Webhooks = map[string]*openapi3.PathItem{"h": whAlias}

	generated.Components.Links = openapi3.Links{
		"ViaD": {Ref: "#/paths/~1d/get/responses/200/links/next", Value: extLink},
	}

	merged := MergePreserving(base, generated)
	require.Equal(t, "getA", merged.Paths.Value("/a/").Get.OperationID)

	d := merged.Paths.Value("/d")
	require.Equal(t, "https://example.com/cb.yaml#/paths/~1x", d.Ref)
	require.Equal(t, "getASlash", d.Get.Responses.Value("200").Value.Links["next"].Value.OperationID)

	got := merged.Paths.Value("/c").Post.Callbacks["on"].Value.Value("/hook")
	require.Equal(t, "#/paths/~1d", got.Ref)
	require.Equal(t, "getASlash", got.Get.Responses.Value("200").Value.Links["next"].Value.OperationID)

	wh := merged.Webhooks["h"]
	require.Equal(t, "#/paths/~1d", wh.Ref)
	require.Equal(t, "getASlash", wh.Get.Responses.Value("200").Value.Links["next"].Value.OperationID)

	via := merged.Components.Links["ViaD"]
	require.Equal(t, "#/paths/~1d/get/responses/200/links/next", via.Ref)
	require.Equal(t, "getASlash", via.Value.OperationID)

	raw, err := json.Marshal(got)
	require.NoError(t, err)
	var asMap map[string]any
	require.NoError(t, json.Unmarshal(raw, &asMap))
	require.Equal(t, "#/paths/~1d", asMap["$ref"])
	require.NotContains(t, asMap, "get")

	raw, err = json.Marshal(d)
	require.NoError(t, err)
	require.JSONEq(t, `{"$ref":"https://example.com/cb.yaml#/paths/~1x"}`, string(raw))

	require.Equal(t, "getASlash", extLink.OperationID)
	require.Same(t, extLink, extTarget.Responses.Value("200").Value.Links["next"].Value)
	require.Same(t, extItem, generated.Paths.Value("/d"))
	require.Same(t, alias, generated.Paths.Value("/c").Post.Callbacks["on"].Value.Value("/hook"))
	require.Equal(t, "#/paths/~1d", alias.Ref)
	require.Same(t, extTarget, alias.Get)
	require.NoError(t, merged.Validate(context.Background()))
}

func TestMergePreserving_SkipsPointerWalkThroughCallbackPathAliasToExternal(t *testing.T) {
	generated, base := reclaimGetASlashDocs(t)

	extTarget := issue84Op("extOp")
	extLink := attachResponseLink(extTarget, "next", "getASlash")
	extItem := &openapi3.PathItem{
		Ref: "https://example.com/cb.yaml#/paths/~1x",
		Get: extTarget,
	}
	aliasItem := &openapi3.PathItem{Ref: "#/components/callbacks/CB/~1ext", Get: extTarget}
	generated.Components.Callbacks = openapi3.Callbacks{
		"CB": {Value: openapi3.NewCallback(
			openapi3.WithCallback("/ext", extItem),
			openapi3.WithCallback("/alias", aliasItem),
		)},
	}
	generated.Components.Links = openapi3.Links{
		"ViaAlias": {Ref: "#/components/callbacks/CB/~1alias/get/responses/200/links/next", Value: extLink},
		"ViaExt":   {Ref: "#/components/callbacks/CB/~1ext/get/responses/200/links/next", Value: extLink},
	}

	merged := MergePreserving(base, generated)
	require.Equal(t, "getA", merged.Paths.Value("/a/").Get.OperationID)

	cb := merged.Components.Callbacks["CB"].Value
	require.Equal(t, "https://example.com/cb.yaml#/paths/~1x", cb.Value("/ext").Ref)
	require.Equal(t, "getASlash", cb.Value("/ext").Get.Responses.Value("200").Value.Links["next"].Value.OperationID)
	require.Equal(t, "#/components/callbacks/CB/~1ext", cb.Value("/alias").Ref)
	require.Equal(t, "getASlash", cb.Value("/alias").Get.Responses.Value("200").Value.Links["next"].Value.OperationID)

	require.Equal(t, "getASlash", merged.Components.Links["ViaAlias"].Value.OperationID)
	require.Equal(t, "#/components/callbacks/CB/~1alias/get/responses/200/links/next", merged.Components.Links["ViaAlias"].Ref)
	require.Equal(t, "getASlash", merged.Components.Links["ViaExt"].Value.OperationID)
	require.Equal(t, "#/components/callbacks/CB/~1ext/get/responses/200/links/next", merged.Components.Links["ViaExt"].Ref)

	raw, err := json.Marshal(merged.Components.Links["ViaAlias"])
	require.NoError(t, err)
	require.JSONEq(t, `{"$ref":"#/components/callbacks/CB/~1alias/get/responses/200/links/next"}`, string(raw))
	raw, err = json.Marshal(cb.Value("/alias"))
	require.NoError(t, err)
	var asMap map[string]any
	require.NoError(t, json.Unmarshal(raw, &asMap))
	require.Equal(t, "#/components/callbacks/CB/~1ext", asMap["$ref"])
	require.NotContains(t, asMap, "get")

	require.Equal(t, "getASlash", extLink.OperationID)
	require.Same(t, extLink, generated.Components.Links["ViaAlias"].Value)
	require.Same(t, extItem, generated.Components.Callbacks["CB"].Value.Value("/ext"))
	require.Same(t, aliasItem, generated.Components.Callbacks["CB"].Value.Value("/alias"))
	require.Equal(t, "#/components/callbacks/CB/~1ext", aliasItem.Ref)
	require.Same(t, extTarget, aliasItem.Get)
	require.NoError(t, merged.Validate(context.Background()))
}
