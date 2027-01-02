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
	require.True(t, ginBindingRequired(`binding:"omitempty,required"`))
	require.True(t, ginBindingRequired(`binding:"omitzero,required"`))
	require.True(t, ginBindingRequired(`binding:"omitnil,required"`))
	require.False(t, ginBindingRequired(`binding:"-"`))
	require.False(t, ginBindingRequired(`binding:"required_if=Status open"`))
	require.False(t, ginBindingRequired(`binding:"required_unless=X y"`))
	require.False(t, ginBindingRequired(`binding:"required_with=Other"`))
	require.False(t, ginBindingRequired(`binding:"required_without=Other"`))
	require.True(t, ginBindingRequired(`binding:"dive,required"`))
	require.True(t, ginBindingRequired(`binding:"required,dive"`))
	require.True(t, ginBindingRequired(`binding:"required,dive,required"`))
	require.False(t, ginBindingRequired(`binding:"required|email"`))
	require.False(t, ginBindingRequired(`binding:"`))
	require.False(t, ginBindingRequired(`binding:"required`))
}

func TestGinBindingFieldRequired(t *testing.T) {
	t.Parallel()
	str := types.Typ[types.String]
	ptrStr := types.NewPointer(str)
	sl := types.NewSlice(str)
	require.False(t, ginBindingFieldRequired("", str))
	require.True(t, ginBindingFieldRequired(`binding:"required"`, str))
	require.True(t, ginBindingFieldRequired(`binding:"required,min=1"`, str))
	require.False(t, ginBindingFieldRequired(`binding:"omitempty,required"`, str))
	require.False(t, ginBindingFieldRequired(`binding:"omitzero,required"`, str))
	require.True(t, ginBindingFieldRequired(`binding:"omitnil,required"`, str))
	require.False(t, ginBindingFieldRequired(`binding:"omitnil,required"`, ptrStr))
	require.False(t, ginBindingFieldRequired(`binding:"omitnil,required"`, sl))
	require.False(t, ginBindingFieldRequired(`binding:"-"`, str))
	require.False(t, ginBindingFieldRequired(`binding:"dive,required"`, sl))
	require.True(t, ginBindingFieldRequired(`binding:"required,dive"`, sl))
	require.False(t, ginBindingFieldRequired(`binding:"required|email"`, str))
	require.False(t, ginBindingFieldRequired(`binding:"required_if=Status open"`, str))
	require.True(t, ginBindingSkipped(`binding:"-"`))
	require.False(t, ginBindingSkipped(`binding:"required"`))
	require.True(t, ginBindingHasDive(`binding:"dive,required"`))
	require.True(t, ginBindingHasDive(`binding:"required,dive"`))
	require.False(t, ginBindingHasDive(`binding:"required"`))
	require.True(t, ginOmitNilApplies(ptrStr))
	require.True(t, ginOmitNilApplies(sl))
	require.False(t, ginOmitNilApplies(str))
}

func TestGinBindingDiveCountAndCollectionDepth(t *testing.T) {
	t.Parallel()
	require.Equal(t, 0, ginBindingDiveCount(""))
	require.Equal(t, 0, ginBindingDiveCount(`binding:"required"`))
	require.Equal(t, 0, ginBindingDiveCount(`binding:"-"`))
	require.Equal(t, 1, ginBindingDiveCount(`binding:"dive"`))
	require.Equal(t, 1, ginBindingDiveCount(`binding:"required,dive"`))
	require.Equal(t, 2, ginBindingDiveCount(`binding:"dive,dive"`))
	require.Equal(t, 2, ginBindingDiveCount(`binding:"dive,required,dive"`))

	child := types.NewStruct([]*types.Var{
		types.NewVar(token.NoPos, nil, "Code", types.Typ[types.String]),
	}, []string{`json:"code" binding:"required"`})
	sl := types.NewSlice(child)
	sl2 := types.NewSlice(sl)
	require.Equal(t, 0, ginCollectionDepth(child))
	require.Equal(t, 1, ginCollectionDepth(sl))
	require.Equal(t, 2, ginCollectionDepth(sl2))
	require.Equal(t, 1, ginCollectionDepth(types.NewPointer(sl)))
	require.Equal(t, 1, ginCollectionDepth(types.NewMap(types.Typ[types.String], child)))
	require.Equal(t, 0, ginCollectionDepth(types.NewSlice(types.Typ[types.Byte])))
	require.Equal(t, 0, ginCollectionDepth(types.Typ[types.String]))
}

func TestGinCollectionDepthRecursiveNamedSlice(t *testing.T) {
	t.Parallel()
	pkg := types.NewPackage("p", "p")
	obj := types.NewTypeName(token.NoPos, pkg, "Tree", nil)
	named := types.NewNamed(obj, nil, nil)
	named.SetUnderlying(types.NewSlice(named))
	require.Equal(t, 1, ginCollectionDepth(named))
}

func TestGinBindingHasStructOnly(t *testing.T) {
	t.Parallel()
	require.False(t, ginBindingHasStructOnly(""))
	require.False(t, ginBindingHasStructOnly(`binding:"required"`))
	require.False(t, ginBindingHasStructOnly(`binding:"-"`))
	require.True(t, ginBindingHasStructOnly(`binding:"structonly"`))
	require.True(t, ginBindingHasStructOnly(`binding:"required,structonly"`))
	require.True(t, ginBindingHasStructOnly(`binding:"dive,structonly"`))
	require.True(t, ginBindingHasStructOnly(`binding:"nostructlevel"`))
	require.True(t, ginBindingHasStructOnly(`binding:"required,nostructlevel"`))
}

func TestGinBindingFieldRequiredUntaggedStruct(t *testing.T) {
	t.Parallel()
	child := types.NewStruct([]*types.Var{
		types.NewField(token.NoPos, nil, "Code", types.Typ[types.String], false),
	}, []string{`json:"code" binding:"required"`})
	require.True(t, ginBindingFieldRequired("", child), "untagged value struct with inner required is required")
	require.False(t, ginBindingFieldRequired("", types.NewPointer(child)), "pointer fields stay optional")
	require.False(t, ginBindingFieldRequired(`binding:"structonly"`, child))
	require.False(t, ginBindingFieldRequired(`binding:"required,structonly"`, child), "structonly does not validate value-struct descendants")
	require.True(t, ginBindingFieldRequired(`binding:"required,structonly"`, types.NewPointer(child)))
	require.False(t, ginBindingFieldRequired(`binding:"nostructlevel"`, child))
	require.False(t, ginBindingFieldRequired(`binding:"required,nostructlevel"`, child), "nostructlevel does not validate value-struct descendants")
	require.True(t, ginBindingFieldRequired(`binding:"required,nostructlevel"`, types.NewPointer(child)))
	empty := types.NewStruct([]*types.Var{
		types.NewField(token.NoPos, nil, "Meta", types.Typ[types.String], false),
	}, []string{`json:"meta"`})
	require.False(t, ginBindingFieldRequired("", empty))
}

func TestGinIsMapKind(t *testing.T) {
	t.Parallel()
	m := types.NewMap(types.Typ[types.String], types.Typ[types.String])
	require.True(t, ginIsMapKind(m))
	require.True(t, ginIsMapKind(types.NewPointer(m)))
	require.False(t, ginIsMapKind(types.NewSlice(types.Typ[types.String])))
	require.False(t, ginIsMapKind(types.Typ[types.String]))
	require.False(t, ginIsMapKind(nil))
}

func TestGinDefaultValidatorSkips(t *testing.T) {
	t.Parallel()
	m := types.NewMap(types.Typ[types.String], types.Typ[types.String])
	st := types.NewStruct(nil, nil)
	require.True(t, ginDefaultValidatorSkips(m))
	require.True(t, ginDefaultValidatorSkips(types.NewSlice(m)))
	require.True(t, ginDefaultValidatorSkips(types.NewPointer(types.NewSlice(m))))
	require.False(t, ginDefaultValidatorSkips(types.NewSlice(st)))
	require.False(t, ginDefaultValidatorSkips(st))
	require.False(t, ginIsMapKind(types.NewSlice(m)))
}

func TestGinBindingOmitsWhenEmptyAndAfterDive(t *testing.T) {
	t.Parallel()
	st := types.NewStruct(nil, nil)
	sl := types.NewSlice(st)
	ptrSl := types.NewSlice(types.NewPointer(st))
	require.True(t, ginBindingOmitsWhenEmpty(`binding:"omitzero"`, st))
	require.True(t, ginBindingOmitsWhenEmpty(`binding:"omitempty"`, st))
	require.False(t, ginBindingOmitsWhenEmpty(`binding:"required"`, st))
	require.False(t, ginBindingOmitsWhenEmpty(`binding:"dive,omitzero"`, st))
	require.True(t, ginBindingOmitAfterDive(`binding:"dive,omitzero"`, sl))
	require.True(t, ginBindingOmitAfterDive(`binding:"dive,omitempty"`, sl))
	require.False(t, ginBindingOmitAfterDive(`binding:"omitzero,dive"`, sl))
	require.False(t, ginBindingOmitAfterDive(`binding:"dive"`, sl))
	require.False(t, ginBindingOmitAfterDive(`binding:"dive,omitnil"`, sl), "omitnil does not skip non-nillable []Leaf elements")
	require.True(t, ginBindingOmitAfterDive(`binding:"dive,omitnil"`, ptrSl), "omitnil skips nil *Leaf elements")
	require.False(t, ginBindingSkipsDescendants(`binding:"dive,omitnil"`, sl))
	require.True(t, ginBindingSkipsDescendants(`binding:"dive,omitnil"`, ptrSl))
	require.True(t, ginBindingSkipsDescendants(`binding:"nostructlevel"`, st))
	nested := types.NewSlice(sl)
	require.False(t, ginBindingOmitAfterDive(`binding:"dive,dive,omitnil"`, nested), "omitnil after two dives does not apply to Leaf")
}

func TestGinStructEnforcesRequiredHonorsOmitZero(t *testing.T) {
	t.Parallel()
	leaf := types.NewStruct([]*types.Var{
		types.NewField(token.NoPos, nil, "Code", types.Typ[types.String], false),
	}, []string{`json:"code" binding:"required"`})
	middle := types.NewStruct([]*types.Var{
		types.NewField(token.NoPos, nil, "Leaf", leaf, false),
	}, []string{`json:"leaf,omitempty" binding:"omitzero"`})
	root := types.NewStruct([]*types.Var{
		types.NewField(token.NoPos, nil, "Middle", middle, false),
	}, []string{`json:"middle"`})
	require.False(t, ginBindingFieldRequired("", root))
	require.True(t, ginBindingFieldRequired("", leaf))
}

func TestGinIsTimeTypeDefinedType(t *testing.T) {
	t.Parallel()
	timePkg := types.NewPackage("time", "time")
	loc := types.NewNamed(types.NewTypeName(token.NoPos, timePkg, "Location", nil), types.NewStruct(nil, nil), nil)
	timeStruct := types.NewStruct([]*types.Var{
		types.NewField(token.NoPos, timePkg, "wall", types.Typ[types.Uint64], false),
		types.NewField(token.NoPos, timePkg, "ext", types.Typ[types.Int64], false),
		types.NewField(token.NoPos, timePkg, "loc", types.NewPointer(loc), false),
	}, nil)
	timeNamed := types.NewNamed(types.NewTypeName(token.NoPos, timePkg, "Time", nil), timeStruct, nil)
	require.True(t, ginIsTimeType(timeNamed))
	pkg := types.NewPackage("p", "p")
	date := types.NewNamed(types.NewTypeName(token.NoPos, pkg, "Date", nil), timeNamed.Underlying(), nil)
	require.True(t, ginIsTimeType(date))
	require.True(t, ginBindingFieldRequired(`binding:"required"`, date))
	require.False(t, ginIsNonPointerStruct(date))
}

func TestGinEmbedPromotesRequired(t *testing.T) {
	t.Parallel()
	child := types.NewStruct([]*types.Var{
		types.NewField(token.NoPos, nil, "Code", types.Typ[types.String], false),
	}, []string{`json:"code,omitempty" binding:"required"`})
	val := types.NewField(token.NoPos, nil, "Leaf", child, true)
	ptr := types.NewField(token.NoPos, nil, "Leaf", types.NewPointer(child), true)
	require.True(t, ginEmbedPromotesRequired(val, ""))
	require.False(t, ginEmbedPromotesRequired(ptr, ""))
	require.True(t, ginEmbedPromotesRequired(ptr, `binding:"required"`))
	require.False(t, ginEmbedPromotesRequired(nil, ""))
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
		inline := p.schemaStruct(envelope, "Envelope", map[string]*Schema{}, map[string]bool{}, tag, false, false, false, false)
		require.True(t, schemaHasProp(inline, "code"), "%s inline must flatten Stamp.Code", tag)
		require.False(t, schemaHasProp(inline, "stamp"), "%s inline must not nest under stamp", tag)
		require.False(t, schemaHasProp(inline, "Stamp"), "%s inline must not nest under Stamp", tag)
		require.Contains(t, inline.Required, "code", "%s inline required fields stay at the top level", tag)

		nested := p.schemaStruct(parcel, "Parcel", map[string]*Schema{}, map[string]bool{}, tag, false, false, false, false)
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
	sch := (&Program{}).schemaStruct(wrap, "Wrapper", map[string]*Schema{}, map[string]bool{}, "toml", false, false, false, false)
	require.True(t, schemaHasProp(sch, "stamp"), "toml inline keeps the explicit stamp name")
	require.False(t, schemaHasProp(sch, "code"), "toml inline must not promote Stamp fields")
	require.False(t, schemaHasProp(sch, "Stamp"))
}

func TestFinalizeGinRequestSchemas(t *testing.T) {
	t.Parallel()
	p := &Program{
		schemaKeys: map[string]string{
			"example.Note":          "Note",
			"example.Note#ginreq":   "NoteRequest",
			"example.Draft#ginreq":  "DraftRequest",
			"example.Orphan#ginreq": "OrphanRequest",
		},
		schemaDisplay: map[string]string{
			"example.Note": "Note",
		},
		ginRequestComps: map[string]ginRequestComp{
			"NoteRequest":   {orig: "Note", pkgPath: "example", key: "example.Note"},
			"DraftRequest":  {orig: "Draft", pkgPath: "example", key: "example.Draft"},
			"OrphanRequest": {orig: "Orphan", pkgPath: "example", key: "example.Orphan"},
		},
	}
	schemas := map[string]*Schema{
		"Note":          {Name: "Note", Type: "object", Required: []string{"text"}},
		"NoteRequest":   {Name: "NoteRequest", Type: "object"},
		"DraftRequest":  {Name: "DraftRequest", Type: "object"},
		"OrphanRequest": {Name: "OrphanRequest", Type: "object"},
		"Legacy":        {Name: "Legacy", Type: "object"},
	}
	routes := []Route{
		{
			RequestBody: &Body{Schema: &Schema{Ref: "NoteRequest"}},
			Responses:   []Response{{Body: &Body{Schema: &Schema{Ref: "Note"}}}},
		},
		{RequestBody: &Body{Schema: &Schema{Ref: "DraftRequest"}}},
	}
	p.finalizeGinRequestSchemas(schemas, routes)
	require.Contains(t, schemas, "Note")
	require.Contains(t, schemas, "NoteRequest")
	require.Contains(t, schemas, "Draft")
	require.NotContains(t, schemas, "DraftRequest")
	require.NotContains(t, schemas, "OrphanRequest")
	require.Contains(t, schemas, "Legacy")
	require.Equal(t, "NoteRequest", routes[0].RequestBody.Schema.Ref)
	require.Equal(t, "Note", routes[0].Responses[0].Body.Schema.Ref)
	require.Equal(t, "Draft", routes[1].RequestBody.Schema.Ref)
}

func TestFinalizeGinRequestSchemasPreservesRealTypeRequest(t *testing.T) {
	t.Parallel()
	p := &Program{
		schemaKeys: map[string]string{
			"example.Forced":        "Forced",
			"example.Forced#ginreq": "ForcedRequest",
			"example.ForcedRequest": "ExampleForcedRequest",
		},
		schemaDisplay: map[string]string{
			"example.Forced":        "Forced",
			"example.ForcedRequest": "ForcedRequest",
		},
		ginRequestComps: map[string]ginRequestComp{
			"ForcedRequest": {orig: "Forced", pkgPath: "example", key: "example.Forced"},
		},
	}
	schemas := map[string]*Schema{
		"Forced":               {Name: "Forced", Type: "object"},
		"ForcedRequest":        {Name: "ForcedRequest", Type: "object", Required: []string{"title"}},
		"ExampleForcedRequest": {Name: "ExampleForcedRequest", Type: "object", Required: []string{"mark"}},
	}
	routes := []Route{
		{
			RequestBody: &Body{Schema: &Schema{Ref: "ForcedRequest"}},
			Responses:   []Response{{Body: &Body{Schema: &Schema{Ref: "Forced"}}}},
		},
		{Responses: []Response{{Body: &Body{Schema: &Schema{Ref: "ExampleForcedRequest"}}}}},
	}
	p.finalizeGinRequestSchemas(schemas, routes)
	require.Contains(t, schemas, "Forced")
	require.Contains(t, schemas, "ForcedRequest")
	require.Equal(t, []string{"mark"}, schemas["ForcedRequest"].Required)
	require.Equal(t, "Forced", routes[0].Responses[0].Body.Schema.Ref)
	require.Equal(t, "ForcedRequest", routes[1].Responses[0].Body.Schema.Ref)
	require.NotEqual(t, "ForcedRequest", routes[0].RequestBody.Schema.Ref)
	require.Equal(t, []string{"title"}, schemas[routes[0].RequestBody.Schema.Ref].Required)
}

func TestFinalizeGinSkipPreservesResponseName(t *testing.T) {
	t.Parallel()
	p := &Program{
		schemaKeys: map[string]string{
			"example.Cycle":         "ExampleCycle",
			"example.Cycle#ginskip": "Cycle",
		},
		schemaDisplay: map[string]string{
			"example.Cycle": "Cycle",
		},
		ginSkipComps: map[string]ginRequestComp{
			"Cycle": {orig: "Cycle", pkgPath: "example", key: "example.Cycle"},
		},
	}
	schemas := map[string]*Schema{
		"Cycle":        {Name: "Cycle", Type: "object"},
		"ExampleCycle": {Name: "ExampleCycle", Type: "object", Required: []string{"code"}},
	}
	routes := []Route{
		{RequestBody: &Body{Schema: &Schema{Ref: "Cycle"}}},
		{Responses: []Response{{Body: &Body{Schema: &Schema{Ref: "ExampleCycle"}}}}},
	}
	p.finalizeGinRequestSchemas(schemas, routes)
	require.Contains(t, schemas, "Cycle")
	require.Equal(t, []string{"code"}, schemas["Cycle"].Required)
	require.Equal(t, "Cycle", routes[1].Responses[0].Body.Schema.Ref)
	require.NotEqual(t, "Cycle", routes[0].RequestBody.Schema.Ref)
	require.NotContains(t, schemas[routes[0].RequestBody.Schema.Ref].Required, "code")
}

func TestRewriteSchemaRefMapRewritesOnlyRef(t *testing.T) {
	t.Parallel()
	s := &Schema{Name: "Note", Ref: "NoteRequest"}
	rewriteSchemaRefMap(s, map[string]string{"NoteRequest": "Note", "Note": "NoteSkip"}, map[*Schema]bool{})
	require.Equal(t, "Note", s.Ref)
	require.Equal(t, "Note", s.Name)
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
		def := p.schemaStruct(st, "Note", map[string]*Schema{}, map[string]bool{}, tag, false, false, false, false)
		req := p.schemaStruct(st, "Note", map[string]*Schema{}, map[string]bool{}, tag, false, false, true, false)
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
		def := p.schemaStruct(envelope, "Envelope", map[string]*Schema{}, map[string]bool{}, tag, false, false, false, false)
		req := p.schemaStruct(envelope, "Envelope", map[string]*Schema{}, map[string]bool{}, tag, false, false, true, false)
		require.True(t, schemaHasProp(req, "code"), tag)
		require.True(t, schemaHasProp(req, "meta"), tag)
		require.Contains(t, def.Required, "code", tag)
		require.Contains(t, def.Required, "meta", tag)
		require.Contains(t, req.Required, "code", tag)
		require.NotContains(t, req.Required, "meta", tag)
	}
}

func TestSchemaStructGinSkipDiveAndStructRequired(t *testing.T) {
	t.Parallel()
	child := types.NewStruct([]*types.Var{
		types.NewField(token.NoPos, nil, "Code", types.Typ[types.String], false),
		types.NewField(token.NoPos, nil, "Meta", types.Typ[types.String], false),
	}, []string{
		`json:"code" binding:"required"`,
		`json:"meta"`,
	})
	childNamed := types.NewNamed(types.NewTypeName(token.NoPos, nil, "Child", nil), child, nil)
	meta := types.NewStruct([]*types.Var{
		types.NewField(token.NoPos, nil, "Note", types.Typ[types.String], false),
	}, []string{`json:"note"`})
	metaNamed := types.NewNamed(types.NewTypeName(token.NoPos, nil, "Meta", nil), meta, nil)
	st := types.NewStruct([]*types.Var{
		types.NewField(token.NoPos, nil, "Skip", childNamed, false),
		types.NewField(token.NoPos, nil, "Items", types.NewSlice(childNamed), false),
		types.NewField(token.NoPos, nil, "Dived", types.NewSlice(childNamed), false),
		types.NewField(token.NoPos, nil, "Child", childNamed, false),
		types.NewField(token.NoPos, nil, "Meta", metaNamed, false),
		types.NewField(token.NoPos, nil, "Ptr", types.NewPointer(childNamed), false),
	}, []string{
		`json:"skip" binding:"-"`,
		`json:"items"`,
		`json:"dived" binding:"dive"`,
		`json:"child" binding:"required"`,
		`json:"meta" binding:"required"`,
		`json:"ptr" binding:"required"`,
	})
	p := &Program{}
	schemas := map[string]*Schema{}
	req := p.schemaStruct(st, "Review", schemas, map[string]bool{}, "json", false, false, true, false)
	require.NotContains(t, req.Required, "skip")
	require.NotContains(t, req.Required, "items")
	require.NotContains(t, req.Required, "dived")
	require.Contains(t, req.Required, "child")
	require.NotContains(t, req.Required, "meta")
	require.Contains(t, req.Required, "ptr")
	skip := schemaPropByName(req, "skip")
	require.NotNil(t, skip)
	require.NotContains(t, skip.Required, "code")
	items := schemaPropByName(req, "items")
	require.NotNil(t, items)
	require.NotNil(t, items.Items)
	itemElem := items.Items
	if itemElem.Ref != "" {
		itemElem = schemas[itemElem.Ref]
	}
	require.NotNil(t, itemElem)
	require.NotContains(t, itemElem.Required, "code")
	dived := schemaPropByName(req, "dived")
	require.NotNil(t, dived)
	require.NotNil(t, dived.Items)
	diveElem := dived.Items
	if diveElem.Ref != "" {
		diveElem = schemas[diveElem.Ref]
	}
	require.NotNil(t, diveElem)
	require.Contains(t, diveElem.Required, "code")
}

func schemaPropByName(s *Schema, name string) *Schema {
	if s == nil {
		return nil
	}
	for _, p := range s.Properties {
		if p.Name == name {
			return p.Schema
		}
	}
	return nil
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
