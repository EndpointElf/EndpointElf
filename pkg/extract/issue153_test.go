package extract_test

import (
	"testing"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/stretchr/testify/require"
)

func TestExtract_GinYAMLBSONInlineEmbed(t *testing.T) {
	spec := mustExtract(t, "gin/inlineembed", extract.Options{Engine: "gin"})
	got := indexRoutes(spec)

	for _, key := range []string{"POST /yaml-inline", "POST /bson-inline"} {
		r := got[key]
		require.NotNil(t, r.RequestBody, key)
		sch := bodySchema(spec, r.RequestBody)
		require.NotNil(t, sch, key)
		require.True(t, hasProp(sch, "code"), "%s must flatten the inline Stamp field", key)
		require.False(t, hasProp(sch, "stamp"), "%s must not nest under stamp", key)
		require.False(t, hasProp(sch, "Stamp"), "%s must not nest under Stamp", key)
		require.NotContains(t, sch.Required, "code", "%s request required follows binding tags, not omitempty", key)
	}

	for _, key := range []string{"POST /yaml-nested", "POST /bson-nested"} {
		r := got[key]
		require.NotNil(t, r.RequestBody, key)
		sch := bodySchema(spec, r.RequestBody)
		require.NotNil(t, sch, key)
		require.True(t, hasProp(sch, "stamp"), "%s without inline nests under the lowercase name", key)
		require.False(t, hasProp(sch, "code"), "%s without inline must not flatten", key)
		require.False(t, hasProp(sch, "Stamp"), key)
	}
}

func TestExtract_GinRequestRequiredFromBinding(t *testing.T) {
	spec := mustExtract(t, "gin/bindrequired", extract.Options{Engine: "gin"})
	got := indexRoutes(spec)

	note := got["POST /note"]
	require.NotNil(t, note.RequestBody)
	require.Equal(t, "NoteRequest", note.RequestBody.Schema.Ref)
	noteReq := bodySchema(spec, note.RequestBody)
	require.NotNil(t, noteReq)
	require.True(t, hasProp(noteReq, "text"))
	require.True(t, hasProp(noteReq, "hint"))
	require.NotContains(t, noteReq.Required, "text")
	require.NotContains(t, noteReq.Required, "hint")
	noteOK := responseByStatus(note, 200)
	require.NotNil(t, noteOK)
	require.NotNil(t, noteOK.Body)
	require.Equal(t, "Note", noteOK.Body.Schema.Ref)
	noteResp := spec.Schemas["Note"]
	require.NotNil(t, noteResp)
	require.Contains(t, noteResp.Required, "text")
	require.NotContains(t, noteResp.Required, "hint")

	shared := got["POST /shared"]
	require.NotNil(t, shared.RequestBody)
	require.Equal(t, "Shared", shared.RequestBody.Schema.Ref)
	sharedOK := responseByStatus(shared, 200)
	require.NotNil(t, sharedOK)
	require.NotNil(t, sharedOK.Body)
	require.Equal(t, "Shared", sharedOK.Body.Schema.Ref)
	require.Contains(t, spec.Schemas["Shared"].Required, "name")
	require.NotContains(t, spec.Schemas, "SharedRequest")

	forced := got["POST /forced"]
	require.NotNil(t, forced.RequestBody)
	require.Equal(t, "ForcedRequest", forced.RequestBody.Schema.Ref)
	forcedReq := bodySchema(spec, forced.RequestBody)
	require.Contains(t, forcedReq.Required, "title")
	forcedOK := responseByStatus(forced, 200)
	require.Equal(t, "Forced", forcedOK.Body.Schema.Ref)
	require.NotContains(t, spec.Schemas["Forced"].Required, "title")

	nested := got["POST /nested"]
	require.NotNil(t, nested.RequestBody)
	parentReq := bodySchema(spec, nested.RequestBody)
	require.NotNil(t, parentReq)
	require.NotContains(t, parentReq.Required, "child")
	childReq := schemaProp(parentReq, spec, "child")
	require.NotNil(t, childReq)
	require.Contains(t, childReq.Required, "code")
	require.NotContains(t, childReq.Required, "meta")
	nestedOK := responseByStatus(nested, 200)
	parentResp := spec.Schemas[nestedOK.Body.Schema.Ref]
	require.NotNil(t, parentResp)
	require.Contains(t, parentResp.Required, "child")
	childResp := schemaProp(parentResp, spec, "child")
	require.NotNil(t, childResp)
	require.Contains(t, childResp.Required, "code")
	require.Contains(t, childResp.Required, "meta")

	node := got["POST /node"]
	require.NotNil(t, node.RequestBody)
	require.Equal(t, "Node", node.RequestBody.Schema.Ref)
	require.Equal(t, "Node", responseByStatus(node, 200).Body.Schema.Ref)
	require.Contains(t, spec.Schemas["Node"].Required, "value")
	require.NotContains(t, spec.Schemas["Node"].Required, "next")
	require.NotContains(t, spec.Schemas, "NodeRequest")

	for _, key := range []string{"POST /form", "POST /xml", "POST /yaml", "POST /toml", "POST /bson"} {
		r := got[key]
		require.NotNil(t, r.RequestBody, key)
		sch := bodySchema(spec, r.RequestBody)
		require.NotNil(t, sch, key)
		require.Empty(t, sch.Required, key)
	}

	neg := got["POST /negotiate"]
	require.NotNil(t, neg.RequestBody)
	require.Equal(t, "NoteRequest", neg.RequestBody.Schema.Ref)
	formAlt := contentTypeBody(neg.RequestBody, "application/x-www-form-urlencoded")
	require.NotNil(t, formAlt)
	require.Empty(t, bodySchema(spec, formAlt).Required)
}

func schemaProp(s *extract.Schema, spec *extract.Spec, name string) *extract.Schema {
	if s == nil {
		return nil
	}
	for _, p := range s.Properties {
		if p.Name != name {
			continue
		}
		if p.Schema == nil {
			return nil
		}
		if p.Schema.Ref != "" && spec != nil {
			return spec.Schemas[p.Schema.Ref]
		}
		return p.Schema
	}
	return nil
}
