package extract_test

import (
	"net/http"
	"testing"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/stretchr/testify/require"
)

func TestExtract_GinIssue134BindAndShouldBind(t *testing.T) {
	spec := mustExtract(t, "gin/issue134", extract.Options{Engine: "gin"})
	got := indexRoutes(spec)

	bind := got["POST /bind"]
	requireNegotiateBody(t, bind.RequestBody)
	require.Equal(t, "Agent", bind.RequestBody.Schema.Ref)
	ok := responseByStatus(bind, http.StatusOK)
	require.NotNil(t, ok)
	require.NotNil(t, ok.Body)
	require.Equal(t, "application/json", ok.Body.ContentType)
	require.Equal(t, "Agent", ok.Body.Schema.Ref)
	bad := responseByStatus(bind, http.StatusBadRequest)
	require.NotNil(t, bad)
	require.NotNil(t, bad.Body)
	require.Equal(t, "text/plain", bad.Body.ContentType)
	require.Equal(t, "string", bad.Body.Schema.Type)

	js := got["POST /json"]
	require.NotNil(t, js.RequestBody)
	require.Equal(t, "application/json", js.RequestBody.ContentType)
	require.Equal(t, "Agent", js.RequestBody.Schema.Ref)
	require.Empty(t, js.RequestBody.Alternates)
	jsonOK := responseByStatus(js, http.StatusOK)
	require.NotNil(t, jsonOK.Body)
	require.Equal(t, "Agent", jsonOK.Body.Schema.Ref)
	jsonBad := responseByStatus(js, http.StatusBadRequest)
	require.NotNil(t, jsonBad.Body)
	require.Equal(t, "text/plain", jsonBad.Body.ContentType)

	should := got["POST /should"]
	requireNegotiateBody(t, should.RequestBody)
	shouldOK := responseByStatus(should, http.StatusOK)
	require.NotNil(t, shouldOK.Body)
	require.Equal(t, "Agent", shouldOK.Body.Schema.Ref)
	require.True(t, hasStatus(should, http.StatusBadRequest), "handler writes 400 on ShouldBind error")

	for _, key := range []string{"GET /search", "HEAD /search"} {
		r := got[key]
		require.Nil(t, r.RequestBody, "%s GET/HEAD Bind maps to query parameters", key)
		require.True(t, hasParam(r, extract.InQuery, "q"), key)
		require.True(t, hasParam(r, extract.InQuery, "limit"), key)
		require.True(t, paramRequired(r, extract.InQuery, "limit"), key)
		require.False(t, paramRequired(r, extract.InQuery, "q"), key)
		require.True(t, hasStatus(r, http.StatusBadRequest), key)
		require.True(t, hasStatus(r, http.StatusOK), key)
	}

	for _, key := range []string{"PUT /agents/{id}", "PATCH /agents/{id}", "DELETE /agents/{id}", "OPTIONS /agents"} {
		r := got[key]
		requireNegotiateBody(t, r.RequestBody)
	}
	put := got["PUT /agents/{id}"]
	require.True(t, hasStatus(put, http.StatusBadRequest), "Bind aborts")
	putOK := responseByStatus(put, http.StatusOK)
	require.NotNil(t, putOK)
	require.NotNil(t, putOK.Body)
	require.Equal(t, "application/json", putOK.Body.ContentType)
	require.Equal(t, "Agent", putOK.Body.Schema.Ref)
	putBad := responseByStatus(put, http.StatusBadRequest)
	require.NotNil(t, putBad)
	require.NotNil(t, putBad.Body, "ignored Bind error still writes the later JSON under 400")
	require.Equal(t, "application/json", putBad.Body.ContentType)
	require.Equal(t, "Agent", putBad.Body.Schema.Ref)
	require.False(t, hasStatus(got["PATCH /agents/{id}"], http.StatusBadRequest), "ShouldBind does not abort")
	require.True(t, hasStatus(got["DELETE /agents/{id}"], http.StatusBadRequest))
	require.False(t, hasStatus(got["OPTIONS /agents"], http.StatusBadRequest))

	postDual := got["POST /dual"]
	requireNegotiateBody(t, postDual.RequestBody)
	require.Equal(t, "DualRepRequest", postDual.RequestBody.Schema.Ref)
	formAlt := contentTypeBody(postDual.RequestBody, "application/x-www-form-urlencoded")
	require.NotNil(t, formAlt)
	formSch := bodySchema(spec, formAlt)
	require.NotNil(t, formSch)
	require.True(t, hasProp(formSch, "form_name"))
	require.False(t, hasProp(formSch, "json_name"))
	yamlDual := contentTypeBody(postDual.RequestBody, "application/yaml")
	require.NotNil(t, yamlDual)
	yamlDualSch := bodySchema(spec, yamlDual)
	require.NotNil(t, yamlDualSch)
	require.True(t, hasProp(yamlDualSch, "json_name"), "YAML falls back to the json tag")
	require.False(t, hasProp(yamlDualSch, "JSONName"))
	tomlDual := contentTypeBody(postDual.RequestBody, "application/toml")
	require.NotNil(t, tomlDual)
	tomlDualSch := bodySchema(spec, tomlDual)
	require.NotNil(t, tomlDualSch)
	require.True(t, hasProp(tomlDualSch, "JSONName"), "TOML uses the Go field name when toml is absent")
	require.False(t, hasProp(tomlDualSch, "json_name"))

	getDual := got["GET /dual"]
	require.Nil(t, getDual.RequestBody)
	require.True(t, hasParam(getDual, extract.InQuery, "form_name"))
	require.False(t, hasExactParam(getDual, extract.InQuery, "json_name"))

	for _, method := range []string{"GET", "HEAD"} {
		r := got[method+" /any"]
		require.Nil(t, r.RequestBody, "%s /any", method)
		require.True(t, hasParam(r, extract.InQuery, "name"), method)
	}
	for _, method := range []string{"POST", "PUT", "PATCH", "DELETE"} {
		r := got[method+" /any"]
		requireNegotiateBody(t, r.RequestBody)
	}

	helper := got["POST /helper"]
	requireNegotiateBody(t, helper.RequestBody)
	require.Equal(t, "Agent", helper.RequestBody.Schema.Ref)
	require.True(t, hasStatus(helper, http.StatusCreated))
	require.True(t, hasStatus(helper, http.StatusBadRequest))
	created := responseByStatus(helper, http.StatusCreated)
	require.NotNil(t, created.Body)
	require.Equal(t, "Agent", created.Body.Schema.Ref)

	bson := got["POST /bson"]
	require.NotNil(t, bson.RequestBody)
	require.Equal(t, "application/bson", bson.RequestBody.ContentType)
	require.True(t, hasStatus(bson, http.StatusBadRequest))
	bsonSch := bodySchema(spec, bson.RequestBody)
	require.NotNil(t, bsonSch)
	require.True(t, hasProp(bsonSch, "bson_user"))
	require.True(t, hasProp(bsonSch, "onlyjson"), "BSON lowercases the Go name when bson is absent")
	require.True(t, hasProp(bsonSch, "bare"))
	require.False(t, hasProp(bsonSch, "user_name"))
	require.False(t, hasProp(bsonSch, "only_json"))

	yaml := got["POST /yaml"]
	require.NotNil(t, yaml.RequestBody)
	require.Equal(t, "application/yaml", yaml.RequestBody.ContentType)
	yamlSch := bodySchema(spec, yaml.RequestBody)
	require.NotNil(t, yamlSch)
	require.True(t, hasProp(yamlSch, "yaml_user"))
	require.True(t, hasProp(yamlSch, "only_json"), "YAML falls back to the json tag")
	require.True(t, hasProp(yamlSch, "bare"), "YAML lowercases the Go name when yaml and json are absent")
	require.False(t, hasProp(yamlSch, "user_name"))
	require.False(t, hasProp(yamlSch, "UserName"))
	require.False(t, hasProp(yamlSch, "Bare"))

	toml := got["POST /toml"]
	require.NotNil(t, toml.RequestBody)
	require.Equal(t, "application/toml", toml.RequestBody.ContentType)
	tomlSch := bodySchema(spec, toml.RequestBody)
	require.NotNil(t, tomlSch)
	require.True(t, hasProp(tomlSch, "toml_user"))
	require.True(t, hasProp(tomlSch, "OnlyJSON"), "TOML does not fall back to json")
	require.True(t, hasProp(tomlSch, "Bare"))
	require.False(t, hasProp(tomlSch, "user_name"))
	require.False(t, hasProp(tomlSch, "only_json"))

	orHelper := got["POST /json-or-helper"]
	requireNegotiateBody(t, orHelper.RequestBody)

	plain := got["POST /plain"]
	require.NotNil(t, plain.RequestBody)
	require.Equal(t, "text/plain", plain.RequestBody.ContentType)

	msg := got["POST /msgpack"]
	require.NotNil(t, msg.RequestBody)
	require.Equal(t, "application/msgpack", msg.RequestBody.ContentType)

	q := got["GET /query-shortcut"]
	require.Nil(t, q.RequestBody)
	require.True(t, hasParam(q, extract.InQuery, "q"))
	require.True(t, hasParam(q, extract.InQuery, "limit"))

	require.Contains(t, spec.Schemas, "Agent")
	require.Contains(t, spec.Schemas, "SearchFilter")
	require.Contains(t, spec.Schemas, "DualRep")
	assertRouteOrder(t, spec)
}

func requireNegotiateBody(t *testing.T, body *extract.Body) {
	t.Helper()
	require.NotNil(t, body)
	require.True(t, body.Required)
	require.Equal(t, "application/json", body.ContentType)
	cts := requestContentTypes(body)
	for _, ct := range []string{
		"application/json",
		"application/xml",
		"multipart/form-data",
		"application/x-www-form-urlencoded",
		"application/yaml",
		"application/toml",
	} {
		require.True(t, cts[ct], "missing negotiated content type %s", ct)
	}
}

func requestContentTypes(body *extract.Body) map[string]bool {
	out := map[string]bool{}
	if body == nil {
		return out
	}
	if body.ContentType != "" {
		out[body.ContentType] = true
	}
	for _, alt := range body.Alternates {
		if alt != nil && alt.ContentType != "" {
			out[alt.ContentType] = true
		}
	}
	return out
}

func contentTypeBody(body *extract.Body, ct string) *extract.Body {
	if body == nil {
		return nil
	}
	if body.ContentType == ct {
		return body
	}
	for _, alt := range body.Alternates {
		if alt != nil && alt.ContentType == ct {
			return alt
		}
	}
	return nil
}
