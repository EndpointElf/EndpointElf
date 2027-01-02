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
	require.Contains(t, parentReq.Required, "child", "untagged value struct with inner required fields is required")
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

func TestExtract_GinRequestRequiredRound2(t *testing.T) {
	spec := mustExtract(t, "gin/bindrequired", extract.Options{Engine: "gin"})
	got := indexRoutes(spec)

	rec := got["POST /recurse"]
	require.NotNil(t, rec.RequestBody)
	recSch := bodySchema(spec, rec.RequestBody)
	require.NotNil(t, recSch)
	require.True(t, hasProp(recSch, "text"))
	require.Contains(t, recSch.Required, "text")

	sk := got["POST /skip-keep"]
	require.NotNil(t, sk.RequestBody)
	skSch := bodySchema(spec, sk.RequestBody)
	require.NotNil(t, skSch)
	skip := schemaProp(skSch, spec, "skip")
	require.NotNil(t, skip)
	require.NotContains(t, skip.Required, "code", "binding:\"-\" must not keep nested required")
	keep := schemaProp(skSch, spec, "keep")
	require.NotNil(t, keep)
	require.Contains(t, keep.Required, "code", "validated *Leaf after a skipped *Leaf must keep nested required")

	hold := got["POST /holder"]
	require.NotNil(t, hold.RequestBody)
	holdSch := bodySchema(spec, hold.RequestBody)
	require.NotNil(t, holdSch)
	require.NotContains(t, holdSch.Required, "inner", "structonly does not validate descendants")
	require.Contains(t, holdSch.Required, "ptr")
	inner := schemaProp(holdSch, spec, "inner")
	require.NotNil(t, inner)
	require.NotContains(t, inner.Required, "code")
	ptr := schemaProp(holdSch, spec, "ptr")
	require.NotNil(t, ptr)
	require.NotContains(t, ptr.Required, "code", "structonly stops descendant required")
	require.NotContains(t, nestedArrayElem(t, holdSch, spec, "one").Required, "code", "one dive does not reach [][] element structs")
	require.Contains(t, nestedArrayElem(t, holdSch, spec, "two").Required, "code", "two dives validate [][] element structs")
	dived := schemaProp(holdSch, spec, "dived")
	require.NotNil(t, dived)
	divedElem := schemaAdditional(dived, spec)
	require.NotNil(t, divedElem)
	require.Contains(t, divedElem.Required, "code", "dive validates map values")
	plain := schemaProp(holdSch, spec, "plain")
	require.NotNil(t, plain)
	plainElem := schemaAdditional(plain, spec)
	require.NotNil(t, plainElem)
	require.NotContains(t, plainElem.Required, "code", "map fields without dive do not validate values")

	env := got["POST /envelope"]
	require.NotNil(t, env.RequestBody)
	envSch := bodySchema(spec, env.RequestBody)
	require.NotNil(t, envSch)
	require.True(t, hasProp(envSch, "code"))
	require.True(t, hasProp(envSch, "extra"))
	require.Contains(t, envSch.Required, "extra")
	require.NotContains(t, envSch.Required, "code", "optional pointer embed does not promote descendant required")

	for _, key := range []string{"POST /map", "POST /named-map", "POST /ptr-map"} {
		r := got[key]
		require.NotNil(t, r.RequestBody, key)
		sch := bodySchema(spec, r.RequestBody)
		require.NotNil(t, sch, key)
		elem := schemaAdditional(sch, spec)
		require.NotNil(t, elem, key)
		require.NotContains(t, elem.Required, "code", "%s: Gin does not validate top-level maps", key)
	}

	sl := got["POST /slice"]
	require.NotNil(t, sl.RequestBody)
	slSch := bodySchema(spec, sl.RequestBody)
	require.NotNil(t, slSch)
	require.NotNil(t, slSch.Items)
	slElem := slSch.Items
	if slElem.Ref != "" {
		slElem = spec.Schemas[slElem.Ref]
	}
	require.NotNil(t, slElem)
	require.Contains(t, slElem.Required, "code", "top-level slices are validated")
}

func TestExtract_GinRequestRequiredRound3(t *testing.T) {
	spec := mustExtract(t, "gin/bindrequired", extract.Options{Engine: "gin"})
	got := indexRoutes(spec)

	root := got["POST /root"]
	require.NotNil(t, root.RequestBody)
	rootSch := bodySchema(spec, root.RequestBody)
	require.NotNil(t, rootSch)
	require.NotContains(t, rootSch.Required, "middle", "omitzero nested field does not make ancestors required")
	middle := schemaProp(rootSch, spec, "middle")
	require.NotNil(t, middle)
	require.NotContains(t, middle.Required, "leaf")

	dated := got["POST /dated"]
	require.NotNil(t, dated.RequestBody)
	datedSch := bodySchema(spec, dated.RequestBody)
	require.NotNil(t, datedSch)
	require.Contains(t, datedSch.Required, "day", "defined time.Time types honor binding:required")

	emb := got["POST /embed-skip"]
	require.NotNil(t, emb.RequestBody)
	embSch := bodySchema(spec, emb.RequestBody)
	require.NotNil(t, embSch)
	require.True(t, hasProp(embSch, "code"))
	require.NotContains(t, embSch.Required, "code", "binding:\"-\" on an embedded struct skips descendant required")

	dive := got["POST /dive-omit"]
	require.NotNil(t, dive.RequestBody)
	diveSch := bodySchema(spec, dive.RequestBody)
	require.NotNil(t, diveSch)
	items := schemaProp(diveSch, spec, "items")
	require.NotNil(t, items)
	require.NotNil(t, items.Items)
	itemElem := items.Items
	if itemElem.Ref != "" {
		itemElem = spec.Schemas[itemElem.Ref]
	}
	require.NotNil(t, itemElem)
	require.NotContains(t, itemElem.Required, "code", "dive,omitzero does not unconditionally require element fields")
	keep := schemaProp(diveSch, spec, "keep")
	require.NotNil(t, keep)
	require.Contains(t, keep.Required, "code", "normally validated Leaf stays required")
	if items.Items != nil && items.Items.Ref != "" && keep.Ref != "" {
		require.NotEqual(t, items.Items.Ref, keep.Ref, "conditional dive elements must not reuse the validated Leaf component")
	}

	ms := got["POST /map-slice"]
	require.NotNil(t, ms.RequestBody)
	msSch := bodySchema(spec, ms.RequestBody)
	require.NotNil(t, msSch)
	require.NotNil(t, msSch.Items)
	msMap := msSch.Items
	if msMap.Ref != "" {
		msMap = spec.Schemas[msMap.Ref]
	}
	require.NotNil(t, msMap)
	msElem := schemaAdditional(msMap, spec)
	require.NotNil(t, msElem)
	require.NotContains(t, msElem.Required, "code", "Gin does not validate maps inside top-level slices")

	cyc := got["POST /cycle-skip"]
	require.NotNil(t, cyc.RequestBody)
	cycOK := responseByStatus(cyc, 200)
	require.NotNil(t, cycOK)
	require.NotNil(t, cycOK.Body)
	require.Equal(t, "Cycle", cycOK.Body.Schema.Ref, "response keeps Cycle even if skip walked first")
	require.Contains(t, spec.Schemas["Cycle"].Required, "code")
	wrap := bodySchema(spec, cyc.RequestBody)
	require.NotNil(t, wrap)
	skip := schemaProp(wrap, spec, "skip")
	require.NotNil(t, skip)
	require.NotContains(t, skip.Required, "code")
}

func nestedArrayElem(t *testing.T, parent *extract.Schema, spec *extract.Spec, name string) *extract.Schema {
	t.Helper()
	arr := schemaProp(parent, spec, name)
	require.NotNil(t, arr, name)
	require.NotNil(t, arr.Items, name)
	inner := arr.Items
	if inner.Ref != "" {
		inner = spec.Schemas[inner.Ref]
	}
	require.NotNil(t, inner, name)
	require.NotNil(t, inner.Items, name)
	elem := inner.Items
	if elem.Ref != "" {
		elem = spec.Schemas[elem.Ref]
	}
	require.NotNil(t, elem, name)
	return elem
}

func schemaAdditional(s *extract.Schema, spec *extract.Spec) *extract.Schema {
	if s == nil || s.Additional == nil {
		return nil
	}
	if s.Additional.Ref != "" && spec != nil {
		return spec.Schemas[s.Additional.Ref]
	}
	return s.Additional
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
