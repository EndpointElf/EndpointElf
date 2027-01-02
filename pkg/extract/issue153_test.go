package extract_test

import (
	"testing"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/stretchr/testify/require"
)

func TestExtract_GinYAMLBSONInlineEmbed(t *testing.T) {
	spec := mustExtract(t, "gin/inlineembed", extract.Options{Engine: "gin"})
	got := indexRoutes(spec)

	yamlInline := got["POST /yaml-inline"]
	require.NotNil(t, yamlInline.RequestBody)
	yamlSch := bodySchema(spec, yamlInline.RequestBody)
	require.NotNil(t, yamlSch)
	require.True(t, hasProp(yamlSch, "code"), "yaml-inline must flatten the inline Stamp field")
	require.False(t, hasProp(yamlSch, "stamp"), "yaml-inline must not nest under stamp")
	require.False(t, hasProp(yamlSch, "Stamp"), "yaml-inline must not nest under Stamp")
	require.NotContains(t, yamlSch.Required, "code", "YAML request required follows binding tags, not omitempty")

	bsonInline := got["POST /bson-inline"]
	require.NotNil(t, bsonInline.RequestBody)
	bsonSch := bodySchema(spec, bsonInline.RequestBody)
	require.NotNil(t, bsonSch)
	require.True(t, hasProp(bsonSch, "code"), "bson-inline must flatten the inline Stamp field")
	require.False(t, hasProp(bsonSch, "stamp"), "bson-inline must not nest under stamp")
	require.False(t, hasProp(bsonSch, "Stamp"), "bson-inline must not nest under Stamp")
	require.Contains(t, bsonSch.Required, "code", "BSON binder does not run validation, so omitempty required applies")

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
	require.NotEqual(t, "ForcedRequest", forced.RequestBody.Schema.Ref)
	forcedReq := bodySchema(spec, forced.RequestBody)
	require.Contains(t, forcedReq.Required, "title")
	forcedOK := responseByStatus(forced, 200)
	require.Equal(t, "Forced", forcedOK.Body.Schema.Ref)
	require.NotContains(t, spec.Schemas["Forced"].Required, "title")
	label := got["GET /forced-request"]
	require.NotNil(t, label)
	labelOK := responseByStatus(label, 200)
	require.Equal(t, "ForcedRequest", labelOK.Body.Schema.Ref)
	require.Contains(t, spec.Schemas, "ForcedRequest")
	require.True(t, hasProp(spec.Schemas["ForcedRequest"], "mark"))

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

	for _, key := range []string{"POST /form", "POST /xml", "POST /yaml", "POST /toml"} {
		r := got[key]
		require.NotNil(t, r.RequestBody, key)
		sch := bodySchema(spec, r.RequestBody)
		require.NotNil(t, sch, key)
		require.Empty(t, sch.Required, key)
	}

	bsonNote := got["POST /bson"]
	require.NotNil(t, bsonNote.RequestBody)
	bsonNoteSch := bodySchema(spec, bsonNote.RequestBody)
	require.NotNil(t, bsonNoteSch)
	require.Contains(t, bsonNoteSch.Required, "text")
	require.Contains(t, bsonNoteSch.Required, "hint", "BSON does not read json omitempty")

	bsonForced := got["POST /bson-forced"]
	require.NotNil(t, bsonForced.RequestBody)
	bsonForcedSch := bodySchema(spec, bsonForced.RequestBody)
	require.NotNil(t, bsonForcedSch)
	require.NotContains(t, bsonForcedSch.Required, "title", "BSON does not apply binding:required")

	draft := got["POST /draft"]
	require.NotNil(t, draft.RequestBody)
	require.Equal(t, "Draft", draft.RequestBody.Schema.Ref)
	require.NotContains(t, spec.Schemas, "DraftRequest")
	require.NotContains(t, spec.Schemas["Draft"].Required, "body")

	rev := got["POST /review"]
	require.NotNil(t, rev.RequestBody)
	revSch := bodySchema(spec, rev.RequestBody)
	require.NotNil(t, revSch)
	require.Contains(t, revSch.Required, "name", "omitnil does not skip required on a scalar string")
	require.NotContains(t, revSch.Required, "skip")
	require.NotContains(t, revSch.Required, "items")
	require.NotContains(t, revSch.Required, "dived")
	require.Contains(t, revSch.Required, "child", "value struct with inner required fields stays required")
	require.NotContains(t, revSch.Required, "meta", "leading required on a value struct with no inner required is ignored")
	require.Contains(t, revSch.Required, "ptr")
	require.Contains(t, revSch.Required, "at")
	skip := schemaProp(revSch, spec, "skip")
	require.NotNil(t, skip)
	require.True(t, hasProp(skip, "code"))
	require.NotContains(t, skip.Required, "code", "binding:\"-\" does not propagate required into descendants")
	items := schemaProp(revSch, spec, "items")
	require.NotNil(t, items)
	require.NotNil(t, items.Items)
	itemElem := items.Items
	if itemElem.Ref != "" {
		itemElem = spec.Schemas[itemElem.Ref]
	}
	require.NotNil(t, itemElem)
	require.NotContains(t, itemElem.Required, "code", "nested slices without dive do not validate elements")
	dived := schemaProp(revSch, spec, "dived")
	require.NotNil(t, dived)
	require.NotNil(t, dived.Items)
	diveElem := dived.Items
	if diveElem.Ref != "" {
		diveElem = spec.Schemas[diveElem.Ref]
	}
	require.NotNil(t, diveElem)
	require.Contains(t, diveElem.Required, "code", "dive validates collection elements")
	keep := schemaProp(revSch, spec, "child")
	require.NotNil(t, keep)
	require.Contains(t, keep.Required, "code")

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
