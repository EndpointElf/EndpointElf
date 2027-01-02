package extract

import (
	"go/ast"
	"go/token"
	"go/types"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/tools/go/packages"
)

func TestGinBindKindFromMethod(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"ShouldBindJSON":          "JSON",
		"BindJSON":                "JSON",
		"ShouldBindBodyWithJSON":  "JSON",
		"ShouldBindXML":           "XML",
		"BindXML":                 "XML",
		"ShouldBindBodyWithXML":   "XML",
		"ShouldBindYAML":          "YAML",
		"BindYAML":                "YAML",
		"ShouldBindBodyWithYAML":  "YAML",
		"ShouldBindTOML":          "TOML",
		"BindTOML":                "TOML",
		"ShouldBindBodyWithTOML":  "TOML",
		"ShouldBindPlain":         "Plain",
		"BindPlain":               "Plain",
		"ShouldBindBodyWithPlain": "Plain",
		"ShouldBindQuery":         "Query",
		"BindQuery":               "Query",
		"ShouldBindHeader":        "Header",
		"BindHeader":              "Header",
		"ShouldBindUri":           "Uri",
		"BindUri":                 "Uri",
		"Bind":                    "",
		"ShouldBind":              "",
		"":                        "",
	}
	for name, want := range cases {
		require.Equal(t, want, ginBindKindFromMethod(name), name)
	}
}

func TestGinBindMustAbort(t *testing.T) {
	t.Parallel()
	abort := []string{
		"BindJSON", "BindXML", "BindYAML", "BindTOML", "BindPlain",
		"BindQuery", "BindHeader", "BindUri", "Bind", "MustBindWith", "BindWith",
	}
	for _, name := range abort {
		require.True(t, ginBindMustAbort(name), name)
	}
	for _, name := range []string{"ShouldBind", "ShouldBindJSON", "ShouldBindWith", "ShouldBindQuery", ""} {
		require.False(t, ginBindMustAbort(name), name)
	}
}

func TestGinBindingContentType(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"JSON":          "application/json",
		"ProtoJSON":     "application/json",
		"XML":           "application/xml",
		"YAML":          "application/yaml",
		"TOML":          "application/toml",
		"ProtoBuf":      "application/x-protobuf",
		"Form":          "application/x-www-form-urlencoded",
		"FormPost":      "application/x-www-form-urlencoded",
		"FormMultipart": "multipart/form-data",
		"Plain":         "text/plain",
		"MsgPack":       "application/msgpack",
		"BSON":          "application/bson",
		"":              "",
		"Query":         "",
		"Header":        "",
		"Uri":           "",
		"Negotiate":     "",
		"not-a-binding": "",
	}
	for kind, want := range cases {
		require.Equal(t, want, ginBindingContentType(kind), kind)
	}
}

func TestIsGinBindingName(t *testing.T) {
	t.Parallel()
	yes := []string{
		"JSON", "XML", "YAML", "TOML", "ProtoBuf", "ProtoJSON",
		"Form", "FormPost", "FormMultipart", "Plain",
		"Query", "Header", "Uri", "MsgPack", "BSON",
	}
	for _, name := range yes {
		require.True(t, isGinBindingName(name), name)
	}
	for _, name := range []string{"", "Negotiate", "Bind", "json"} {
		require.False(t, isGinBindingName(name), name)
	}
}

func TestGinBodyRank(t *testing.T) {
	t.Parallel()
	require.Greater(t, ginBodyRank("application/json"), ginBodyRank("application/xml"))
	require.Greater(t, ginBodyRank("application/xml"), ginBodyRank("multipart/form-data"))
	require.Greater(t, ginBodyRank("text/xml"), ginBodyRank("multipart/form-data"))
	require.Greater(t, ginBodyRank("multipart/form-data"), ginBodyRank("application/x-www-form-urlencoded"))
	require.Equal(t, 0, ginBodyRank("application/yaml"))
	require.Equal(t, 0, ginBodyRank(""))
	require.Equal(t, 4, ginBodyRank("application/json"))
}

func TestGinRenderContentType(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"JSON":                    "application/json",
		"IndentedJSON":            "application/json",
		"PureJSON":                "application/json",
		"SecureJSON":              "application/json",
		"AsciiJSON":               "application/json",
		"AbortWithStatusJSON":     "application/json",
		"AbortWithStatusPureJSON": "application/json",
		"JSONP":                   "application/json",
		"XML":                     "application/xml",
		"YAML":                    "application/yaml",
		"TOML":                    "application/toml",
		"ProtoBuf":                "application/x-protobuf",
		"String":                  "",
		"Data":                    "",
		"BSON":                    "",
		"":                        "",
	}
	for name, want := range cases {
		require.Equal(t, want, ginRenderContentType(name), name)
	}
}

func TestGinSchemaTag(t *testing.T) {
	t.Parallel()
	require.Equal(t, "form", ginSchemaTag("Form"))
	require.Equal(t, "form", ginSchemaTag("FormPost"))
	require.Equal(t, "form", ginSchemaTag("FormMultipart"))
	require.Equal(t, "xml", ginSchemaTag("XML"))
	require.Equal(t, "json", ginSchemaTag("JSON"))
	require.Equal(t, "yaml", ginSchemaTag("YAML"))
	require.Equal(t, "toml", ginSchemaTag("TOML"))
	require.Equal(t, "bson", ginSchemaTag("BSON"))
	require.Equal(t, "json", ginSchemaTag(""))
}

func TestGinBindMethodUsesQuery(t *testing.T) {
	t.Parallel()
	require.True(t, ginBindMethodUsesQuery(http.MethodGet))
	require.True(t, ginBindMethodUsesQuery("get"))
	require.True(t, ginBindMethodUsesQuery(" HEAD "))
	require.False(t, ginBindMethodUsesQuery(http.MethodPost))
	require.False(t, ginBindMethodUsesQuery(http.MethodPut))
	require.False(t, ginBindMethodUsesQuery(http.MethodPatch))
	require.False(t, ginBindMethodUsesQuery(http.MethodDelete))
	require.False(t, ginBindMethodUsesQuery(http.MethodOptions))
	require.False(t, ginBindMethodUsesQuery(""))
	require.False(t, ginBindMethodUsesQuery("TRACE"))
}

func TestGinNegotiateBindKind(t *testing.T) {
	t.Parallel()
	require.Equal(t, "Negotiate", ginNegotiateBindKind(nil))
	require.Equal(t, "Negotiate", ginNegotiateBindKind(&inspector{}))
	require.Equal(t, "Query", ginNegotiateBindKind(&inspector{filterMethod: http.MethodGet}))
	require.Equal(t, "Query", ginNegotiateBindKind(&inspector{filterMethod: http.MethodHead}))
	require.Equal(t, "Negotiate", ginNegotiateBindKind(&inspector{filterMethod: http.MethodPost}))
	require.Equal(t, "Negotiate", ginNegotiateBindKind(&inspector{filterMethod: http.MethodDelete}))
	require.Equal(t, "Query", ginNegotiateBindKind(&inspector{methodKnown: true, knownMethod: http.MethodGet}))
	require.Equal(t, "Negotiate", ginNegotiateBindKind(&inspector{
		methodKnown:   true,
		knownMethod:   http.MethodGet,
		methodInvalid: true,
		filterMethod:  http.MethodGet,
	}))
}

func TestGinNegotiateBodyKinds(t *testing.T) {
	t.Parallel()
	require.Equal(t, "JSON", ginNegotiateBodyKinds[0])
	seen := map[string]bool{}
	for _, kind := range ginNegotiateBodyKinds {
		ct := ginBindingContentType(kind)
		require.NotEmpty(t, ct, kind)
		require.False(t, seen[ct], "duplicate content type %s", ct)
		seen[ct] = true
	}
	require.True(t, seen["application/json"])
	require.True(t, seen["application/x-www-form-urlencoded"])
	require.True(t, seen["multipart/form-data"])
	require.True(t, seen["application/xml"])
}

func TestGinParamName(t *testing.T) {
	t.Parallel()
	name, skip := ginParamName(`form:"q"`, "Q", []string{"form"})
	require.Equal(t, "q", name)
	require.False(t, skip)

	name, skip = ginParamName(`form:"-"`, "Q", []string{"form"})
	require.Equal(t, "", name)
	require.True(t, skip)

	name, skip = ginParamName(`form:""`, "Q", []string{"form"})
	require.Equal(t, "Q", name)
	require.False(t, skip)

	name, skip = ginParamName(`json:"q"`, "Q", []string{"form"})
	require.Equal(t, "Q", name)
	require.False(t, skip)

	name, skip = ginParamName("", "Limit", []string{"form"})
	require.Equal(t, "Limit", name)
	require.False(t, skip)
}

func TestGinBindingRequired(t *testing.T) {
	t.Parallel()
	require.False(t, ginBindingRequired(""))
	require.False(t, ginBindingRequired(`json:"name"`))
	require.False(t, ginBindingRequired(`binding:"omitempty"`))
	require.True(t, ginBindingRequired(`json:"name" binding:"required"`))
	require.True(t, ginBindingRequired(`form:"limit" binding:"required,min=1"`))
	require.True(t, ginBindingRequired(`binding:"required,omitempty"`))
	require.False(t, ginBindingRequired(`binding:"omitempty,required"`))
	require.False(t, ginBindingRequired(`binding:"omitzero,required"`))
	require.False(t, ginBindingRequired(`binding:"omitnil,required"`))
	require.False(t, ginBindingRequired(`binding:"-"`))
	require.False(t, ginBindingRequired(`binding:"required_if=Status open"`))
	require.False(t, ginBindingRequired(`binding:"required_unless=X y"`))
	require.False(t, ginBindingRequired(`binding:"required_with=Other"`))
	require.False(t, ginBindingRequired(`binding:"required_without=Other"`))
	require.False(t, ginBindingRequired(`binding:"dive,required"`))
	require.True(t, ginBindingRequired(`binding:"required,dive"`))
	require.True(t, ginBindingRequired(`binding:"required,dive,required"`))
	require.False(t, ginBindingRequired(`binding:"required|email"`))
	require.False(t, ginBindingRequired(`binding:"`))
	require.False(t, ginBindingRequired(`binding:"required`))
}

func TestIsGinContextTypeExpr(t *testing.T) {
	t.Parallel()
	require.False(t, isGinContextTypeExpr(nil))
	require.False(t, isGinContextTypeExpr(ast.NewIdent("Context")))
	require.True(t, isGinContextTypeExpr(&ast.StarExpr{X: ast.NewIdent("Context")}))
	require.True(t, isGinContextTypeExpr(&ast.StarExpr{X: &ast.SelectorExpr{X: ast.NewIdent("gin"), Sel: ast.NewIdent("Context")}}))
	require.False(t, isGinContextTypeExpr(&ast.StarExpr{X: ast.NewIdent("Request")}))
	require.False(t, isGinContextTypeExpr(&ast.StarExpr{X: &ast.SelectorExpr{X: ast.NewIdent("http"), Sel: ast.NewIdent("Request")}}))
	require.False(t, isGinContextTypeExpr(&ast.ParenExpr{X: ast.NewIdent("Context")}))
}

func TestIsGinRouteAndStateName(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS", "Any", "Handle", "Match", "Static", "StaticFile", "StaticFS", "StaticFileFS"} {
		require.True(t, isGinRouteName(name), name)
		require.True(t, isGinStateName(name), name)
	}
	for _, name := range []string{"New", "Default", "Group", "Use"} {
		require.False(t, isGinRouteName(name), name)
		require.True(t, isGinStateName(name), name)
	}
	require.False(t, isGinRouteName("Bind"))
	require.False(t, isGinStateName("Bind"))
	require.False(t, isGinRouteName(""))
	require.False(t, isGinStateName(""))
}

func TestGinBindingNameFromObjNil(t *testing.T) {
	t.Parallel()
	in := &inspector{}
	require.Equal(t, "", in.ginBindingNameFromObj(nil))
}

func TestAddGinNegotiateRequestBodyNil(t *testing.T) {
	t.Parallel()
	in := &inspector{}
	in.addGinNegotiateRequestBody(nil)
	require.Nil(t, in.reqBody)
}

func TestApplyGinBindEmptyArgsAndKinds(t *testing.T) {
	t.Parallel()
	p := &Program{}
	in := &inspector{p: p, schemas: map[string]*Schema{}}
	in.applyGinBind(staticCall{Name: "Bind"}, "Negotiate")
	require.Equal(t, 1, len(in.responses))
	require.Equal(t, http.StatusBadRequest, in.responses[0].Status)

	in2 := &inspector{p: p, schemas: map[string]*Schema{}}
	in2.applyGinBind(staticCall{Name: "ShouldBind", Args: []ast.Expr{ast.NewIdent("x")}}, "")
	require.Empty(t, in2.responses)
	require.Nil(t, in2.reqBody)

	in3 := &inspector{p: p, schemas: map[string]*Schema{}}
	in3.applyGinBind(staticCall{Name: "BindJSON", Args: []ast.Expr{ast.NewIdent("x")}}, "UnknownKind")
	require.Equal(t, 1, len(in3.responses))
	require.Nil(t, in3.reqBody)

	in4 := &inspector{p: p, schemas: map[string]*Schema{}}
	in4.applyGinBind(staticCall{Name: "BindQuery", Args: []ast.Expr{ast.NewIdent("x")}}, "Query")
	require.Equal(t, 1, len(in4.responses))
	in4.applyGinBind(staticCall{Name: "ShouldBindHeader", Args: []ast.Expr{ast.NewIdent("x")}}, "Header")
	in4.applyGinBind(staticCall{Name: "BindUri", Args: []ast.Expr{ast.NewIdent("x")}}, "Uri")
	in4.applyGinBind(staticCall{Name: "ShouldBind", Args: []ast.Expr{ast.NewIdent("x")}}, "Negotiate")
}

func TestLooksLikeGinHandlerSliceNilType(t *testing.T) {
	t.Parallel()
	p := &Program{}
	require.False(t, p.looksLikeGinHandlerSlice(&packages.Package{}, &ast.CompositeLit{}))
	require.True(t, p.looksLikeGinHandlerSlice(&packages.Package{}, &ast.CompositeLit{Type: ast.NewIdent("HandlerFunc")}))
}

func TestGinMatchMethodsEmpty(t *testing.T) {
	t.Parallel()
	p := &Program{}
	require.Nil(t, p.ginMatchMethods(&packages.Package{}, &ast.CompositeLit{}))
}

func TestIsGinFactoryCallNames(t *testing.T) {
	t.Parallel()
	require.True(t, isGinStateName("New"))
	require.True(t, isGinStateName("Default"))
	require.True(t, isGinStateName("Group"))
	require.True(t, isGinStateName("Use"))
	require.False(t, isGinStateName("Run"))
}

func TestSetGinRequestBodyRank(t *testing.T) {
	t.Parallel()
	in := &inspector{}
	in.setGinRequestBody(nil)
	require.Nil(t, in.reqBody)
	in.setGinRequestBody(&Body{ContentType: "application/x-www-form-urlencoded"})
	require.Equal(t, "application/x-www-form-urlencoded", in.reqBody.ContentType)
	in.setGinRequestBody(&Body{ContentType: "application/json"})
	require.Equal(t, "application/json", in.reqBody.ContentType)
	in.setGinRequestBody(&Body{ContentType: "text/plain"})
	require.Equal(t, "application/json", in.reqBody.ContentType)
}

func TestMergeGinHelperBodyEqualJSONRankKeepsAlternates(t *testing.T) {
	t.Parallel()
	in := &inspector{}
	in.setGinRequestBody(&Body{ContentType: "application/json"})
	in.mergeGinHelperBody(&Body{
		ContentType: "application/json",
		Alternates: []*Body{
			{ContentType: "application/xml"},
			{ContentType: "application/yaml"},
			{ContentType: "application/toml"},
			{ContentType: "application/x-www-form-urlencoded"},
			{ContentType: "multipart/form-data"},
		},
	})
	require.Equal(t, "application/json", in.reqBody.ContentType)
	cts := map[string]bool{in.reqBody.ContentType: true}
	for _, alt := range in.reqBody.Alternates {
		if alt != nil {
			cts[alt.ContentType] = true
		}
	}
	for _, ct := range []string{
		"application/xml", "application/yaml", "application/toml",
		"application/x-www-form-urlencoded", "multipart/form-data",
	} {
		require.True(t, cts[ct], "missing alternate %s", ct)
	}
}

func TestMergeGinHelperBodyHigherRankReplaces(t *testing.T) {
	t.Parallel()
	in := &inspector{}
	in.mergeGinHelperBody(&Body{ContentType: "application/x-www-form-urlencoded"})
	in.mergeGinHelperBody(&Body{ContentType: "application/json"})
	require.Equal(t, "application/json", in.reqBody.ContentType)
	require.Empty(t, in.reqBody.Alternates)
}

func TestApplyGinBindDiscardedSetsShadow(t *testing.T) {
	t.Parallel()
	call := &ast.CallExpr{}
	in := &inspector{
		p:                    &Program{},
		schemas:              map[string]*Schema{},
		discardedResultCalls: map[*ast.CallExpr]bool{call: true},
	}
	in.applyGinBind(staticCall{Name: "Bind", Call: call}, "Negotiate")
	require.True(t, in.ginBindShadow400)

	in2 := &inspector{p: &Program{}, schemas: map[string]*Schema{}}
	in2.applyGinBind(staticCall{Name: "Bind", Call: call}, "Negotiate")
	require.False(t, in2.ginBindShadow400)
}

func TestGinBindShadowAttachesLaterBody(t *testing.T) {
	t.Parallel()
	in := &inspector{p: &Program{}, schemas: map[string]*Schema{}, ginBindShadow400: true}
	in.recordResponse(http.StatusBadRequest, nil)
	in.addStatusCodes([]int{http.StatusOK}, &Body{
		ContentType: "application/json",
		Schema:      &Schema{Ref: "Agent"},
	})
	require.Equal(t, http.StatusOK, in.activeStatus)
	var bad, ok *Response
	for i := range in.responses {
		switch in.responses[i].Status {
		case http.StatusBadRequest:
			bad = &in.responses[i]
		case http.StatusOK:
			ok = &in.responses[i]
		}
	}
	require.NotNil(t, ok)
	require.NotNil(t, ok.Body)
	require.Equal(t, "Agent", ok.Body.Schema.Ref)
	require.NotNil(t, bad)
	require.NotNil(t, bad.Body)
	require.Equal(t, "application/json", bad.Body.ContentType)
	require.Equal(t, "Agent", bad.Body.Schema.Ref)
}

func TestAssignDiscardsResults(t *testing.T) {
	t.Parallel()
	require.False(t, assignDiscardsResults(nil))
	require.False(t, assignDiscardsResults(&ast.AssignStmt{}))
	require.True(t, assignDiscardsResults(&ast.AssignStmt{
		Lhs: []ast.Expr{ast.NewIdent("_")},
	}))
	require.False(t, assignDiscardsResults(&ast.AssignStmt{
		Lhs: []ast.Expr{ast.NewIdent("err")},
	}))
	require.False(t, assignDiscardsResults(&ast.AssignStmt{
		Lhs: []ast.Expr{ast.NewIdent("err"), ast.NewIdent("_")},
	}))
}

func TestFieldNameForSchemaTagYAMLTOMLBSON(t *testing.T) {
	t.Parallel()
	tag := `json:"user_name" yaml:"yaml_user" toml:"toml_user" bson:"bson_user"`
	name, _, skip := fieldNameForSchemaTag(tag, "UserName", "yaml")
	require.Equal(t, "yaml_user", name)
	require.False(t, skip)
	name, _, skip = fieldNameForSchemaTag(tag, "UserName", "toml")
	require.Equal(t, "toml_user", name)
	require.False(t, skip)
	name, _, skip = fieldNameForSchemaTag(tag, "UserName", "bson")
	require.Equal(t, "bson_user", name)
	require.False(t, skip)
	name, _, skip = fieldNameForSchemaTag(tag, "UserName", "json")
	require.Equal(t, "user_name", name)
	require.False(t, skip)

	jsonOnly := `json:"only_json"`
	name, _, skip = fieldNameForSchemaTag(jsonOnly, "OnlyJSON", "yaml")
	require.Equal(t, "only_json", name)
	require.False(t, skip)
	name, _, skip = fieldNameForSchemaTag(jsonOnly, "OnlyJSON", "toml")
	require.Equal(t, "OnlyJSON", name)
	require.False(t, skip)
	name, _, skip = fieldNameForSchemaTag(jsonOnly, "OnlyJSON", "bson")
	require.Equal(t, "onlyjson", name)
	require.False(t, skip)

	name, _, skip = fieldNameForSchemaTag("", "Bare", "yaml")
	require.Equal(t, "bare", name)
	require.False(t, skip)
	name, _, skip = fieldNameForSchemaTag("", "Bare", "toml")
	require.Equal(t, "Bare", name)
	require.False(t, skip)
	name, _, skip = fieldNameForSchemaTag("", "Bare", "bson")
	require.Equal(t, "bare", name)
	require.False(t, skip)

	_, _, skip = fieldNameForSchemaTag(`yaml:"-"`, "Secret", "yaml")
	require.True(t, skip)
	_, _, skip = fieldNameForSchemaTag(`toml:"-"`, "Secret", "toml")
	require.True(t, skip)
	_, _, skip = fieldNameForSchemaTag(`bson:"-"`, "Secret", "bson")
	require.True(t, skip)
	_, _, skip = fieldNameForSchemaTag(`json:"-"`, "Secret", "yaml")
	require.True(t, skip)
	name, _, skip = fieldNameForSchemaTag(`json:"-"`, "Secret", "toml")
	require.Equal(t, "Secret", name)
	require.False(t, skip)

	name, opts, skip := fieldNameForSchemaTag(`yaml:",inline"`, "Embedded", "yaml")
	require.Equal(t, "embedded", name, "inline still uses the lowercase YAML default")
	require.True(t, opts.inline)
	require.False(t, skip)
	name, opts, skip = fieldNameForSchemaTag(`bson:",inline"`, "Embedded", "bson")
	require.Equal(t, "embedded", name, "inline still uses the lowercase BSON default")
	require.True(t, opts.inline)
	require.False(t, skip)
	name, opts, skip = fieldNameForSchemaTag("", "Embedded", "yaml")
	require.Equal(t, "embedded", name)
	require.False(t, opts.inline)
	require.False(t, skip)
	name, opts, skip = fieldNameForSchemaTag("", "Embedded", "bson")
	require.Equal(t, "embedded", name)
	require.False(t, opts.inline)
	require.False(t, skip)
}

func TestSchemaStructYAMLBSONInlineFlattens(t *testing.T) {
	t.Parallel()
	stamp := types.NewNamed(types.NewTypeName(token.NoPos, nil, "Stamp", nil), types.NewStruct([]*types.Var{
		types.NewField(token.NoPos, nil, "Code", types.Typ[types.String], false),
	}, []string{`json:"code" yaml:"code" bson:"code"`}), nil)
	envelope := types.NewStruct([]*types.Var{
		types.NewField(token.NoPos, nil, "Stamp", stamp, true),
	}, []string{`yaml:",inline" bson:",inline"`})
	parcel := types.NewStruct([]*types.Var{
		types.NewField(token.NoPos, nil, "Stamp", stamp, true),
	}, []string{""})

	p := &Program{}
	for _, tag := range []string{"yaml", "bson"} {
		inline := p.schemaStruct(envelope, "Envelope", map[string]*Schema{}, map[string]bool{}, tag, false, false, false)
		require.True(t, schemaHasProp(inline, "code"), "%s inline must flatten Stamp.Code", tag)
		require.False(t, schemaHasProp(inline, "stamp"), "%s inline must not nest under stamp", tag)
		require.False(t, schemaHasProp(inline, "Stamp"), "%s inline must not nest under Stamp", tag)
		require.Contains(t, inline.Required, "code", "%s inline required fields stay at the top level", tag)

		nested := p.schemaStruct(parcel, "Parcel", map[string]*Schema{}, map[string]bool{}, tag, false, false, false)
		require.True(t, schemaHasProp(nested, "stamp"), "%s without inline nests under the lowercase name", tag)
		require.False(t, schemaHasProp(nested, "code"), "%s without inline must not flatten", tag)
		require.False(t, schemaHasProp(nested, "Stamp"))
	}
}

func TestSchemaStructTOMLInlineStaysNested(t *testing.T) {
	t.Parallel()
	stamp := types.NewNamed(types.NewTypeName(token.NoPos, nil, "Stamp", nil), types.NewStruct([]*types.Var{
		types.NewField(token.NoPos, nil, "Code", types.Typ[types.String], false),
	}, []string{`toml:"code"`}), nil)
	wrap := types.NewStruct([]*types.Var{
		types.NewField(token.NoPos, nil, "Stamp", stamp, true),
	}, []string{`toml:"stamp,inline"`})
	sch := (&Program{}).schemaStruct(wrap, "Wrapper", map[string]*Schema{}, map[string]bool{}, "toml", false, false, false)
	require.True(t, schemaHasProp(sch, "stamp"), "toml inline keeps the explicit stamp name")
	require.False(t, schemaHasProp(sch, "code"), "toml inline must not promote Stamp fields")
	require.False(t, schemaHasProp(sch, "Stamp"))
}

func TestReclaimGinRequestOnlySchemas(t *testing.T) {
	t.Parallel()
	p := &Program{ginRequestNames: map[string]string{
		"NoteRequest":       "Note",
		"CreateUserRequest": "CreateUser",
	}}
	schemas := map[string]*Schema{
		"Note":              {Name: "Note", Type: "object", Required: []string{"text"}},
		"NoteRequest":       {Name: "NoteRequest", Type: "object"},
		"CreateUserRequest": {Name: "CreateUserRequest", Type: "object"},
	}
	routes := []Route{
		{
			RequestBody: &Body{Schema: &Schema{Ref: "NoteRequest"}},
			Responses:   []Response{{Body: &Body{Schema: &Schema{Ref: "Note"}}}},
		},
		{RequestBody: &Body{Schema: &Schema{Ref: "CreateUserRequest"}}},
	}
	p.reclaimGinRequestOnlySchemas(schemas, routes)
	require.Contains(t, schemas, "Note")
	require.Contains(t, schemas, "NoteRequest")
	require.Contains(t, schemas, "CreateUser")
	require.NotContains(t, schemas, "CreateUserRequest")
	require.Equal(t, "NoteRequest", routes[0].RequestBody.Schema.Ref)
	require.Equal(t, "Note", routes[0].Responses[0].Body.Schema.Ref)
	require.Equal(t, "CreateUser", routes[1].RequestBody.Schema.Ref)
}

func TestSchemaStructGinRequestRequiredFromBinding(t *testing.T) {
	t.Parallel()
	st := types.NewStruct([]*types.Var{
		types.NewField(token.NoPos, nil, "Name", types.Typ[types.String], false),
		types.NewField(token.NoPos, nil, "Hint", types.Typ[types.String], false),
		types.NewField(token.NoPos, nil, "Title", types.Typ[types.String], false),
	}, []string{
		`json:"name" form:"name" xml:"name" yaml:"name" binding:"required"`,
		`json:"hint" form:"hint" xml:"hint" yaml:"hint"`,
		`json:"title,omitempty" form:"title,omitempty" xml:"title,omitempty" yaml:"title,omitempty" binding:"required"`,
	})
	p := &Program{}
	for _, tag := range []string{"json", "form", "xml", "yaml"} {
		def := p.schemaStruct(st, "Note", map[string]*Schema{}, map[string]bool{}, tag, false, false, false)
		req := p.schemaStruct(st, "Note", map[string]*Schema{}, map[string]bool{}, tag, false, false, true)
		require.ElementsMatch(t, []string{"name", "hint"}, def.Required, tag)
		require.ElementsMatch(t, []string{"name", "title"}, req.Required, tag)
	}
}

func TestSchemaStructGinRequestEmbeddedBinding(t *testing.T) {
	t.Parallel()
	inner := types.NewStruct([]*types.Var{
		types.NewField(token.NoPos, nil, "Code", types.Typ[types.String], false),
		types.NewField(token.NoPos, nil, "Meta", types.Typ[types.String], false),
	}, []string{
		`json:"code" yaml:"code" bson:"code" binding:"required"`,
		`json:"meta" yaml:"meta" bson:"meta"`,
	})
	envelope := types.NewStruct([]*types.Var{
		types.NewField(token.NoPos, nil, "Stamp", types.NewNamed(types.NewTypeName(token.NoPos, nil, "Stamp", nil), inner, nil), true),
	}, []string{`yaml:",inline" bson:",inline"`})

	p := &Program{}
	for _, tag := range []string{"yaml", "bson"} {
		def := p.schemaStruct(envelope, "Envelope", map[string]*Schema{}, map[string]bool{}, tag, false, false, false)
		req := p.schemaStruct(envelope, "Envelope", map[string]*Schema{}, map[string]bool{}, tag, false, false, true)
		require.True(t, schemaHasProp(req, "code"), tag)
		require.True(t, schemaHasProp(req, "meta"), tag)
		require.Contains(t, def.Required, "code", tag)
		require.Contains(t, def.Required, "meta", tag)
		require.Contains(t, req.Required, "code", tag)
		require.NotContains(t, req.Required, "meta", tag)
	}
}

func schemaHasProp(s *Schema, name string) bool {
	if s == nil {
		return false
	}
	for _, p := range s.Properties {
		if p.Name == name {
			return true
		}
	}
	return false
}
