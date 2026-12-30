package extract

import (
	"go/ast"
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

func TestGinSchemaTag(t *testing.T) {
	t.Parallel()
	require.Equal(t, "form", ginSchemaTag("Form"))
	require.Equal(t, "form", ginSchemaTag("FormPost"))
	require.Equal(t, "form", ginSchemaTag("FormMultipart"))
	require.Equal(t, "xml", ginSchemaTag("XML"))
	require.Equal(t, "json", ginSchemaTag("JSON"))
	require.Equal(t, "json", ginSchemaTag("YAML"))
	require.Equal(t, "json", ginSchemaTag("TOML"))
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
