package extract

import (
	"go/ast"
	"go/token"
	"go/types"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMergeRequestBody_PeekLosesToPayload(t *testing.T) {
	peek := &Body{
		ContentType: "application/json",
		Schema:      &Schema{Ref: "Options"},
		Required:    false,
		peek:        true,
	}
	payload := &Body{
		ContentType: "application/json",
		Schema:      &Schema{Ref: "Widget"},
		Required:    true,
	}
	got := mergeRequestBody(cloneRequestBody(peek), payload)
	require.Equal(t, "Widget", got.Schema.Ref)
	require.True(t, got.Required)
	require.False(t, got.peek)

	keep := mergeRequestBody(cloneRequestBody(payload), peek)
	require.Equal(t, "Widget", keep.Schema.Ref)
	require.True(t, keep.Required)
	require.False(t, keep.peek)
}

func TestMergeRequestBody_PeekLastWins(t *testing.T) {
	first := &Body{
		ContentType: "application/json",
		Schema:      &Schema{Ref: "Options"},
		peek:        true,
	}
	second := &Body{
		ContentType: "application/json",
		Schema:      &Schema{Ref: "Widget"},
		peek:        true,
	}
	got := mergeRequestBody(first, second)
	require.Equal(t, "Widget", got.Schema.Ref)
	require.True(t, got.peek)
}

func TestMergeRequestBody_PayloadFirstWins(t *testing.T) {
	first := &Body{
		ContentType: "application/json",
		Schema:      &Schema{Ref: "File"},
		Required:    true,
	}
	second := &Body{
		ContentType: "application/json",
		Schema:      &Schema{Ref: "advFileControl"},
		Required:    true,
	}
	got := mergeRequestBody(first, second)
	require.Equal(t, "File", got.Schema.Ref)
}

func TestMergeRequestBody_PeekAlternate(t *testing.T) {
	dst := &Body{
		ContentType: "application/xml",
		Schema:      &Schema{Type: "object"},
		Required:    true,
		Alternates: []*Body{{
			ContentType: "application/json",
			Schema:      &Schema{Ref: "Options"},
			peek:        true,
		}},
	}
	part := &Body{
		ContentType: "application/json",
		Schema:      &Schema{Ref: "Widget"},
		Required:    true,
	}
	got := mergeRequestBody(dst, part)
	require.Equal(t, "application/xml", got.ContentType)
	require.Len(t, got.Alternates, 1)
	require.Equal(t, "Widget", got.Alternates[0].Schema.Ref)
	require.True(t, got.Alternates[0].Required)
	require.False(t, got.Alternates[0].peek)
}

func TestMergeRequestBody_GenericDoesNotReplaceConcrete(t *testing.T) {
	dst := &Body{
		ContentType: "application/json",
		Schema:      &Schema{Ref: "Widget"},
		Required:    true,
	}
	got := mergeRequestBody(dst, &Body{
		ContentType: "application/json",
		Schema:      &Schema{Type: "object"},
		Required:    true,
	})
	require.Equal(t, "Widget", got.Schema.Ref)
}

func TestMergeRequestBody_NilAndSame(t *testing.T) {
	require.Nil(t, mergeRequestBody(nil, nil))
	src := &Body{ContentType: "application/json", Schema: &Schema{Ref: "Widget"}}
	require.Equal(t, "Widget", mergeRequestBody(nil, src).Schema.Ref)
	require.Equal(t, src, mergeRequestBody(src, src))
	require.Equal(t, src, mergeRequestBody(src, nil))
}

func TestPreferConcreteSchema_NilAndGeneric(t *testing.T) {
	widget := &Schema{Ref: "Widget"}
	require.Equal(t, widget, preferConcreteSchema(nil, widget))
	require.Equal(t, widget, preferConcreteSchema(&Schema{Type: "object"}, widget))
	require.Equal(t, widget, preferConcreteSchema(widget, &Schema{Type: "object"}))
	require.Equal(t, widget, preferConcreteSchemaLast(nil, widget, true))
	require.True(t, isGenericObjectSchema(nil))
	require.True(t, isGenericObjectSchema(&Schema{Type: "object"}))
	require.True(t, isGenericObjectSchema(&Schema{}))
	require.False(t, isGenericObjectSchema(&Schema{Ref: "Widget"}))
	require.False(t, isGenericObjectSchema(&Schema{Type: "object", Properties: []Prop{{Name: "n"}}}))
	require.False(t, isGenericObjectSchema(&Schema{Type: "object", OneOf: []*Schema{widget}}))
	require.False(t, isGenericObjectSchema(&Schema{Type: "object", AnyOf: []*Schema{widget}}))
	require.False(t, isGenericObjectSchema(&Schema{Type: "array", Items: widget}))
	require.False(t, isGenericObjectSchema(&Schema{Type: "object", Additional: widget}))
}

func TestContentTypeIsPeekAndMark(t *testing.T) {
	require.False(t, contentTypeIsPeek(nil, "application/json"))
	markBodyPeek(nil)
	body := &Body{
		ContentType: "application/json",
		Schema:      &Schema{Ref: "Options"},
		Alternates: []*Body{{
			ContentType: "text/plain",
			Schema:      &Schema{Type: "string"},
		}},
	}
	require.False(t, contentTypeIsPeek(body, "application/json"))
	require.False(t, contentTypeIsPeek(body, "text/plain"))
	require.False(t, contentTypeIsPeek(body, "application/xml"))
	markBodyPeek(body)
	require.True(t, contentTypeIsPeek(body, "application/json"))
	require.True(t, contentTypeIsPeek(body, "text/plain"))
	require.False(t, contentTypeIsPeek(body, "application/xml"))
}

func TestTypeHasReadMethod(t *testing.T) {
	require.False(t, typeHasReadMethod(nil))
	require.False(t, typeHasReadMethod(types.Typ[types.String]))
	require.False(t, checkReadMethodSet(nil))

	named := types.NewNamed(types.NewTypeName(0, nil, "Peeked", nil), types.NewStruct(nil, nil), nil)
	sig := types.NewSignatureType(
		types.NewVar(0, nil, "p", types.NewPointer(named)),
		nil, nil,
		types.NewTuple(
			types.NewVar(0, nil, "p", types.NewSlice(types.Typ[types.Byte])),
		),
		types.NewTuple(
			types.NewVar(0, nil, "n", types.Typ[types.Int]),
			types.NewVar(0, nil, "err", types.Universe.Lookup("error").Type()),
		),
		false,
	)
	named.AddMethod(types.NewFunc(0, nil, "Read", sig))
	require.True(t, typeHasReadMethod(types.NewPointer(named)))
	require.True(t, typeHasReadMethod(named))
}

func TestMarkBodyOptionalAndJSONCallAllowsEmpty(t *testing.T) {
	markBodyOptional(nil)
	body := &Body{
		Required: true,
		Alternates: []*Body{{
			Required: true,
		}},
	}
	markBodyOptional(body)
	require.False(t, body.Required)
	require.False(t, body.Alternates[0].Required)

	in := &inspector{}
	require.False(t, in.jsonCallAllowsEmpty(staticCall{Name: "ReadJSONWithLimit"}, nil))
	require.False(t, in.jsonCallAllowsEmpty(staticCall{Name: "Peek"}, &ast.CallExpr{Fun: ast.NewIdent("Peek")}))
}

func TestBoolParamAllowsEmpty(t *testing.T) {
	require.True(t, boolParamAllowsEmpty("allowEmpty"))
	require.True(t, boolParamAllowsEmpty("allow_empty"))
	require.True(t, boolParamAllowsEmpty("acceptEmpty"))
	require.True(t, boolParamAllowsEmpty("permitEmpty"))
	require.True(t, boolParamAllowsEmpty("ignoreEmpty"))
	require.False(t, boolParamAllowsEmpty("rejectEmpty"))
	require.False(t, boolParamAllowsEmpty("disallowEmpty"))
	require.False(t, boolParamAllowsEmpty("forbidEmpty"))
	require.False(t, boolParamAllowsEmpty("omitEmpty"))
	require.False(t, boolParamAllowsEmpty("empty"))
	require.False(t, boolParamAllowsEmpty("validate"))
	require.False(t, boolParamAllowsEmpty(""))
}

func TestMarkBodyDiscarded(t *testing.T) {
	markBodyDiscarded(nil)
	src := &Body{
		Required:   true,
		fromResult: true,
		Alternates: []*Body{{
			Required:   true,
			fromResult: true,
		}},
	}
	got := cloneRequestBody(src)
	markBodyDiscarded(got)
	require.False(t, got.Required)
	require.True(t, got.discarded)
	require.False(t, got.fromResult)
	require.False(t, got.Alternates[0].Required)
	require.True(t, got.Alternates[0].discarded)
	require.True(t, src.Required, "cached helper body must stay intact")
	require.True(t, src.fromResult)
}

func TestHelperResultIsDirect(t *testing.T) {
	in := &inspector{}
	require.False(t, in.helperResultIsDirect(nil, []bodyKind{bodyKindBytes}, bodyKindBytes))
	call := &ast.CallExpr{Fun: ast.NewIdent("wrap")}
	require.False(t, in.helperResultIsDirect(call, nil, bodyKindBytes))
	require.False(t, in.helperResultIsDirect(call, []bodyKind{bodyKindReader}, bodyKindBytes))
	require.False(t, in.helperResultIsDirect(call, []bodyKind{bodyKindBytes}, bodyKindBytes))
	in.helperReturnDirect = map[token.Pos][]bool{call.Pos(): {true}}
	require.True(t, in.helperResultIsDirect(call, []bodyKind{bodyKindBytes}, bodyKindBytes))
	in.helperReturnDirect[call.Pos()] = []bool{false}
	require.False(t, in.helperResultIsDirect(call, []bodyKind{bodyKindBytes}, bodyKindBytes))
	in.helperReturnDirect[call.Pos()] = []bool{true, false}
	require.True(t, in.helperResultIsDirectAt(call, []bodyKind{bodyKindBytes, bodyKindBytes}, bodyKindBytes, 0))
	require.False(t, in.helperResultIsDirectAt(call, []bodyKind{bodyKindBytes, bodyKindBytes}, bodyKindBytes, 1),
		"tuple result 1 must not reuse result 0's direct flag")
	require.False(t, in.helperResultIsDirectAt(call, []bodyKind{bodyKindBytes, bodyKindBytes}, bodyKindBytes, 2))
}

func TestDiscardedCallErrorAndReturnsOriginalBody(t *testing.T) {
	in := &inspector{}
	require.False(t, in.discardedCallError(nil))
	call := &ast.CallExpr{}
	require.False(t, in.discardedCallError(call))
	in.discardedResultCalls = map[*ast.CallExpr]bool{call: true}
	require.True(t, in.discardedCallError(call))
	require.False(t, in.discardedErrorResult(call),
		"all-results discard without an error result is not a discarded decode")
	in.discardedResultCalls = nil
	require.False(t, in.discardedErrorResult(call))
	in.discardedErrorCalls = map[*ast.CallExpr]bool{call: true}
	require.True(t, in.discardedErrorResult(call))
	require.False(t, in.discardedCallError(call), "error-blank assignment is not an all-results discard")

	require.False(t, in.returnsOriginalBody())
	in.bodyReturnKinds = []bodyKind{bodyKindNone}
	require.False(t, in.returnsOriginalBody())
	in.bodyReturnKinds = []bodyKind{bodyKindBytes}
	require.False(t, in.returnsOriginalBody(), "a byte-like return is not original content without a direct flag")
	in.bodyReturnDirect = []bool{false}
	require.False(t, in.returnsOriginalBody())
	in.bodyReturnDirect = []bool{true}
	require.True(t, in.returnsOriginalBody())
	in.bodyReturnKinds = []bodyKind{bodyKindNone, bodyKindReader}
	in.bodyReturnDirect = []bool{false, true}
	require.True(t, in.returnsOriginalBody())
	in.bodyReturnDirect = []bool{false, false}
	require.False(t, in.returnsOriginalBody())

	in.bodyReturnKinds = []bodyKind{bodyKindBytes}
	in.bodyReturnDirect = []bool{true}
	in.reqBody = &Body{ContentType: "application/json", Schema: &Schema{Ref: "Options"}}
	in.markPeekRequestBody()
	require.True(t, in.reqBody.peek)

	in.bodyReturnKinds = nil
	in.bodyReturnDirect = nil
	in.reqBody = &Body{ContentType: "application/json", Schema: &Schema{Ref: "Widget"}}
	in.markPeekRequestBody()
	require.False(t, in.reqBody.peek)
}

func TestMergeRequestBody_IgnoredThenCheckedUsesChecked(t *testing.T) {
	ignored := &Body{
		ContentType: "application/json",
		Schema:      &Schema{Ref: "Options"},
		Required:    false,
		discarded:   true,
	}
	checked := &Body{
		ContentType: "application/json",
		Schema:      &Schema{Ref: "Widget"},
		Required:    true,
	}
	got := mergeRequestBody(ignored, checked)
	require.Equal(t, "Widget", got.Schema.Ref)
	require.True(t, got.Required)
	require.False(t, got.discarded)
}

func TestSnapshotRestoreJoinBodyDirect(t *testing.T) {
	obj := types.NewVar(0, nil, "b", types.NewSlice(types.Typ[types.Byte]))
	other := types.NewVar(0, nil, "c", types.NewSlice(types.Typ[types.Byte]))
	in := &inspector{
		bodyBytesVars:  map[types.Object]bool{obj: true},
		bodyDirectVars: map[types.Object]bool{obj: true},
	}
	snap := in.snapshotTrack()
	in.bodyDirectVars[other] = true
	delete(in.bodyDirectVars, obj)
	in.restoreTrack(snap)
	require.True(t, in.bodyDirectVars[obj])
	require.False(t, in.bodyDirectVars[other])

	direct := objTrack{bodyDirect: map[types.Object]bool{obj: true}}
	wrapped := objTrack{bodyDirect: map[types.Object]bool{}}
	joined := joinTrack(direct, wrapped)
	require.False(t, joined.bodyDirect[obj], "a direct marker in one arm must not leak into the other")
	both := joinTrack(direct, objTrack{bodyDirect: map[types.Object]bool{obj: true}})
	require.True(t, both.bodyDirect[obj])
}

func TestMergeRequestBody_FromResultOutranksInternalDecode(t *testing.T) {
	aux := &Body{
		ContentType: "application/json",
		Schema:      &Schema{Ref: "Aux", Type: "object", Properties: []Prop{{Name: "validateOpts"}}},
		Required:    true,
	}
	file := &Body{
		ContentType: "application/json",
		Schema:      &Schema{Ref: "File"},
		Required:    true,
		fromResult:  true,
	}
	got := mergeRequestBody(cloneRequestBody(aux), file)
	require.Equal(t, "File", got.Schema.Ref)
	require.True(t, got.fromResult)

	keep := mergeRequestBody(cloneRequestBody(file), aux)
	require.Equal(t, "File", keep.Schema.Ref)
	require.True(t, keep.fromResult)
}

func TestMergeRequestBody_FromResultLastWins(t *testing.T) {
	opts := &Body{
		ContentType: "application/json",
		Schema:      &Schema{Ref: "Options"},
		Required:    true,
		fromResult:  true,
	}
	file := &Body{
		ContentType: "application/json",
		Schema:      &Schema{Ref: "File"},
		Required:    true,
		fromResult:  true,
	}
	got := mergeRequestBody(opts, file)
	require.Equal(t, "File", got.Schema.Ref)
	require.True(t, got.fromResult)
}

func TestBodyRankAndAssign(t *testing.T) {
	require.Equal(t, -1, bodyRank(nil))
	require.Equal(t, 0, bodyRank(&Body{peek: true}))
	require.Equal(t, 0, bodyRank(&Body{discarded: true}))
	require.Equal(t, 1, bodyRank(&Body{}))
	require.Equal(t, 2, bodyRank(&Body{fromResult: true, peek: true}))
	assignBodySchema(nil, &Body{Schema: &Schema{Ref: "File"}})
	dst := &Body{Schema: &Schema{Ref: "Aux"}, Required: true}
	assignBodySchema(dst, &Body{Schema: &Schema{Ref: "File"}, Required: true, fromResult: true, Example: "x"})
	require.Equal(t, "File", dst.Schema.Ref)
	require.True(t, dst.fromResult)
	require.Equal(t, "x", dst.Example)
}

func TestJSONDocumentAndValueResultType(t *testing.T) {
	require.False(t, isJSONDocumentType(nil))
	require.False(t, isJSONDocumentType(types.Typ[types.String]))
	require.Nil(t, valueResultType(nil))
	require.Nil(t, firstNonErrorType(nil))
	require.Nil(t, firstNonErrorType(types.Typ[types.String]))
	require.Nil(t, funcSignature(nil, nil))

	bytesSlice := types.NewSlice(types.Typ[types.Byte])
	require.False(t, isJSONDocumentType(bytesSlice))
	require.Nil(t, firstNonErrorType(bytesSlice))

	named := types.NewNamed(types.NewTypeName(0, nil, "File", nil), types.NewStruct(
		[]*types.Var{types.NewVar(0, nil, "ID", types.Typ[types.String])},
		[]string{`json:"id"`},
	), nil)
	ptr := types.NewPointer(named)
	require.True(t, isJSONDocumentType(ptr))
	require.Equal(t, ptr, firstNonErrorType(ptr))

	untagged := types.NewNamed(types.NewTypeName(0, nil, "Parts", nil), types.NewStruct(
		[]*types.Var{types.NewVar(0, nil, "Image", types.Typ[types.Bool])},
		[]string{""},
	), nil)
	require.False(t, isJSONDocumentType(untagged))
	require.False(t, isJSONDocumentType(types.NewPointer(untagged)))

	errNamed := types.NewNamed(types.NewTypeName(0, nil, "error", nil), types.NewInterfaceType(nil, nil), nil)
	tup := types.NewTuple(
		types.NewVar(0, nil, "f", ptr),
		types.NewVar(0, nil, "err", types.Universe.Lookup("error").Type()),
	)
	require.Equal(t, ptr, firstNonErrorType(tup))
	_ = errNamed

	empty := types.NewTuple()
	require.Nil(t, firstNonErrorType(empty))
	require.Nil(t, valueResultType(types.NewSignatureType(nil, nil, nil, nil, empty, false)))

	withBytes := types.NewTuple(
		types.NewVar(0, nil, "b", bytesSlice),
		types.NewVar(0, nil, "f", ptr),
	)
	require.Nil(t, valueResultType(types.NewSignatureType(nil, nil, nil, nil, withBytes, false)))
	require.Equal(t, ptr, firstNonErrorType(withBytes))
}

func TestMergeSameContentBody_Examples(t *testing.T) {
	dst := &Body{
		ContentType: "application/json",
		Schema:      &Schema{Ref: "Options"},
		peek:        true,
		Example:     "peek",
	}
	mergeSameContentBody(dst, &Body{
		ContentType: "application/json",
		Schema:      &Schema{Ref: "Widget"},
		Required:    true,
		Example:     "payload",
	})
	require.Equal(t, "Widget", dst.Schema.Ref)
	require.Equal(t, "payload", dst.Example)

	keep := &Body{
		ContentType: "application/json",
		Schema:      &Schema{Ref: "Widget"},
		Required:    true,
	}
	mergeSameContentBody(keep, &Body{
		ContentType: "application/json",
		Schema:      &Schema{Ref: "Options"},
		peek:        true,
		Example:     "later",
	})
	require.Equal(t, "Widget", keep.Schema.Ref)
	require.Equal(t, "later", keep.Example)

	mergeSameContentBody(nil, keep)
	mergeSameContentBody(keep, nil)
}

func TestMergeRequestBody_RequiredAlternateLiftsOperation(t *testing.T) {
	jsonDiscarded := &Body{
		ContentType: "application/json",
		Schema:      &Schema{Ref: "Options"},
		Required:    false,
		discarded:   true,
	}
	xmlRequired := &Body{
		ContentType: "application/xml",
		Schema:      &Schema{Ref: "Widget"},
		Required:    true,
	}
	got := mergeRequestBody(cloneRequestBody(jsonDiscarded), xmlRequired)
	require.Equal(t, "application/json", got.ContentType)
	require.True(t, got.Required, "a required XML decode must keep the operation required")
	require.Equal(t, "Options", got.Schema.Ref)
	require.Len(t, got.Alternates, 1)
	require.Equal(t, "Widget", got.Alternates[0].Schema.Ref)
	require.True(t, got.Alternates[0].Required)

	reverse := mergeRequestBody(cloneRequestBody(xmlRequired), jsonDiscarded)
	require.True(t, reverse.Required)
	require.Equal(t, "application/xml", reverse.ContentType)
}

func TestResultMatchesDirectDecode(t *testing.T) {
	widget := types.NewNamed(types.NewTypeName(0, nil, "Widget", nil), types.NewStruct(nil, nil), nil)
	receipt := types.NewNamed(types.NewTypeName(0, nil, "Receipt", nil), types.NewStruct(nil, nil), nil)
	in := &inspector{}
	require.False(t, in.resultMatchesDirectDecode(nil))
	require.False(t, in.resultMatchesDirectDecode(widget))
	in.bodyDecodeTargets = []types.Type{widget}
	require.True(t, in.resultMatchesDirectDecode(widget))
	require.True(t, in.resultMatchesDirectDecode(types.NewPointer(widget)))
	require.False(t, in.resultMatchesDirectDecode(receipt))
}

func TestCaptureAndApplyBodyDecodeDirect(t *testing.T) {
	widget := types.NewNamed(types.NewTypeName(0, nil, "Widget", nil), types.NewStruct(nil, nil), nil)
	child := &inspector{
		bodyDecoded:       true,
		bodyDecodeDirect:  true,
		bodyDecodeTargets: []types.Type{widget},
	}
	res := child.captureBodyHelperResult(resolvedHandler{})
	require.True(t, res.bodyDecodeDirect)
	require.Len(t, res.bodyDecodeTargets, 1)

	parent := &inspector{}
	parent.applyBodyHelperResult(nil, res)
	require.True(t, parent.bodyDecodeDirect)
	require.True(t, parent.resultMatchesDirectDecode(widget))

	wrapped := &inspector{}
	wrapped.applyBodyHelperResult(nil, bodyHelperResult{bodyDecoded: true})
	require.False(t, wrapped.bodyDecodeDirect)
}

func TestJSONParserFuncNameAndDistinctDecodeTargets(t *testing.T) {
	require.True(t, jsonParserFuncName("FileFromJSONWith"))
	require.True(t, jsonParserFuncName("FileFromJSON"))
	require.True(t, jsonParserFuncName("ReadJSONFile"))
	require.True(t, jsonParserFuncName("parseJSON"))
	require.False(t, jsonParserFuncName("createWidget"))
	require.False(t, jsonParserFuncName("parseMeta"))
	require.False(t, jsonParserFuncName(""))
	require.Equal(t, "FileFromJSONWith", bodyHelperFuncName(&ast.FuncDecl{Name: ast.NewIdent("FileFromJSONWith")}))
	require.Equal(t, "", bodyHelperFuncName(nil))

	widget := types.NewNamed(types.NewTypeName(0, nil, "Widget", nil), types.NewStruct(nil, nil), nil)
	file := types.NewNamed(types.NewTypeName(0, nil, "file", nil), types.NewStruct(nil, nil), nil)
	header := types.NewNamed(types.NewTypeName(0, nil, "fileHeader", nil), types.NewStruct(nil, nil), nil)
	require.Equal(t, 0, distinctDecodeTargetCount(nil))
	require.Equal(t, 1, distinctDecodeTargetCount([]types.Type{widget, types.NewPointer(widget)}))
	require.Equal(t, 3, distinctDecodeTargetCount([]types.Type{widget, file, header}))

	in := &inspector{
		bodyHelperFn:      &ast.FuncDecl{Name: ast.NewIdent("FileFromJSONWith")},
		bodyDecodeTargets: []types.Type{file, header},
	}
	idField := types.NewVar(0, nil, "ID", types.Typ[types.String])
	result := types.NewNamed(types.NewTypeName(0, nil, "File", nil), types.NewStruct([]*types.Var{idField}, []string{`json:"id"`}), nil)
	require.True(t, in.shouldPromoteReturnedSchema(result))
	in.bodyHelperFn = &ast.FuncDecl{Name: ast.NewIdent("createWidget")}
	require.False(t, in.shouldPromoteReturnedSchema(result))
	in.bodyHelperFn = &ast.FuncDecl{Name: ast.NewIdent("FileFromJSONWith")}
	in.bodyDecodeTargets = []types.Type{widget}
	require.False(t, in.shouldPromoteReturnedSchema(result))
}

func TestCheckedPayloadForContent(t *testing.T) {
	require.False(t, checkedPayloadForContent(nil, "application/json"))
	require.False(t, isCheckedPayload(nil))
	require.False(t, isCheckedPayload(&Body{Required: true, peek: true}))
	require.False(t, isCheckedPayload(&Body{Required: true, discarded: true}))
	require.True(t, isCheckedPayload(&Body{Required: true}))
	body := &Body{
		ContentType: "application/json",
		Required:    true,
		Alternates: []*Body{{
			ContentType: "application/xml",
			Required:    true,
		}},
	}
	require.True(t, checkedPayloadForContent(body, "application/json"))
	require.True(t, checkedPayloadForContent(body, "application/xml"))
	require.False(t, checkedPayloadForContent(body, "text/plain"))
}
