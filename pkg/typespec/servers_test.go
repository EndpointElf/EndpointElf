package typespec

import (
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/stretchr/testify/require"
)

func TestMarshal_NilServers(t *testing.T) {
	t.Parallel()
	got, err := Marshal(&openapi3.T{Info: &openapi3.Info{Title: "API"}})
	require.NoError(t, err)
	require.NotContains(t, string(got), "@server")
}

func TestMarshal_EmptyServerURLOmitted(t *testing.T) {
	t.Parallel()
	doc := &openapi3.T{
		Info: &openapi3.Info{Title: "API"},
		Servers: openapi3.Servers{
			{URL: ""},
			{URL: "   "},
			nil,
			{URL: "https://kept.example.com", Description: "kept"},
		},
	}
	got, err := Marshal(doc)
	require.NoError(t, err)
	text := string(got)
	require.Contains(t, text, `@server("https://kept.example.com", "kept")`)
	require.Equal(t, 1, strings.Count(text, "@server("))
	compileTSP(t, got)
}

func TestMarshal_ServersDocumentOrder(t *testing.T) {
	t.Parallel()
	doc := &openapi3.T{
		Info: &openapi3.Info{Title: "API"},
		Servers: openapi3.Servers{
			{URL: "https://a.example.com", Description: "A"},
			{URL: "https://b.example.com", Description: "B"},
		},
	}
	got, err := Marshal(doc)
	require.NoError(t, err)
	text := string(got)
	ia := strings.Index(text, `@server("https://a.example.com", "A")`)
	ib := strings.Index(text, `@server("https://b.example.com", "B")`)
	require.GreaterOrEqual(t, ia, 0)
	require.Greater(t, ib, ia)
	require.Less(t, ib, strings.Index(text, "namespace"))
	compileTSP(t, got)
}

func TestMarshal_ServerVariables(t *testing.T) {
	t.Parallel()
	doc := serverRoundTripDoc()
	got, err := Marshal(doc)
	require.NoError(t, err)
	text := string(got)
	require.Contains(t, text, `@server("https://prod.example.com")`)
	require.Contains(t, text, `@server("https://staging.example.com", "Staging")`)
	require.Contains(t, text, `@server("https://{region}.example.com", "Regional", {`)
	require.Contains(t, text, `@doc("AWS region")`)
	require.Contains(t, text, `region: "us" | "eu" = "us";`)
	require.Contains(t, text, `@server("https://{env}.example.com", "", { env: string })`)
	require.Contains(t, text, `@server("https://example.com/{model}", "", { `+"`model`"+`: string })`)
	require.Contains(t, text, "unused: string")
	compileTSP(t, got)
}

func TestMarshal_ServerVariableNotInURL(t *testing.T) {
	t.Parallel()
	doc := &openapi3.T{
		Info: &openapi3.Info{Title: "API"},
		Servers: openapi3.Servers{
			{
				URL: "https://example.com",
				Variables: map[string]*openapi3.ServerVariable{
					"unused": {Default: "x"},
				},
			},
		},
	}
	got, err := Marshal(doc)
	require.NoError(t, err)
	text := string(got)
	require.Contains(t, text, `@server("https://example.com", "", { unused: string = "x" })`)
	compileTSP(t, got)
}

func TestMarshal_ServerURLParamSynthesized(t *testing.T) {
	t.Parallel()
	doc := &openapi3.T{
		Info: &openapi3.Info{Title: "API"},
		Servers: openapi3.Servers{
			{URL: "https://{region}.example.com"},
		},
	}
	got, err := Marshal(doc)
	require.NoError(t, err)
	require.Contains(t, string(got), `@server("https://{region}.example.com", "", { region: string })`)
	compileTSP(t, got)
}

func TestMarshal_ServerEscaping(t *testing.T) {
	t.Parallel()
	doc := &openapi3.T{
		Info: &openapi3.Info{Title: "API"},
		Servers: openapi3.Servers{
			{
				URL:         `https://example.com/"q"`,
				Description: "say \"hi\"\nnext",
				Variables: map[string]*openapi3.ServerVariable{
					"q": {
						Default:     `a"b`,
						Description: `d"e`,
						Enum:        []string{`a"b`, "c"},
					},
				},
			},
		},
	}
	got, err := Marshal(doc)
	require.NoError(t, err)
	text := string(got)
	require.Contains(t, text, `@server("https://example.com/\"q\"", "say \"hi\"\nnext"`)
	require.Contains(t, text, `@doc("d\"e")`)
	require.Contains(t, text, `= "a\"b"`)
	compileTSP(t, got)
}

func TestMarshal_NestedServersOmitted(t *testing.T) {
	t.Parallel()
	doc := &openapi3.T{
		Info:    &openapi3.Info{Title: "API"},
		Servers: openapi3.Servers{{URL: "https://doc.example.com"}},
		Paths:   openapi3.NewPaths(),
	}
	pathServers := openapi3.Servers{{URL: "https://path.example.com"}}
	opServers := openapi3.Servers{{URL: "https://op.example.com"}}
	doc.Paths.Set("/a", &openapi3.PathItem{
		Servers: pathServers,
		Get:     &openapi3.Operation{OperationID: "getA", Responses: okResponse()},
	})
	doc.Paths.Set("/b", &openapi3.PathItem{
		Post: &openapi3.Operation{
			OperationID: "postB",
			Servers:     &opServers,
			Responses:   okResponse(),
		},
	})
	got, err := Marshal(doc)
	require.NoError(t, err)
	text := string(got)
	require.Contains(t, text, `@server("https://doc.example.com")`)
	require.NotContains(t, text, "path.example.com")
	require.NotContains(t, text, "op.example.com")
	require.Contains(t, text, "// path-level and operation-level OpenAPI servers are omitted; @server only targets namespaces")
	compileTSP(t, got)
}

func TestMarshal_ServerHyphenatedVariable(t *testing.T) {
	t.Parallel()
	doc := &openapi3.T{
		Info: &openapi3.Info{Title: "API"},
		Servers: openapi3.Servers{
			{
				URL: "https://example.com/{api-version}",
				Variables: map[string]*openapi3.ServerVariable{
					"api-version": {Default: "v1"},
				},
			},
		},
	}
	got, err := Marshal(doc)
	require.NoError(t, err)
	require.Contains(t, string(got), "`api-version`: string = \"v1\"")
	compileTSP(t, got)
}

func TestServerURLParamNames(t *testing.T) {
	t.Parallel()
	require.Equal(t, []string{"region", "env"}, serverURLParamNames("https://{region}.{env}.example.com/{region}"))
	require.Nil(t, serverURLParamNames("https://example.com"))
	require.Nil(t, serverURLParamNames("https://example.com/{"))
	require.Nil(t, serverURLParamNames("https://example.com/{}"))
}

func serverRoundTripDoc() *openapi3.T {
	return &openapi3.T{
		Info:  &openapi3.Info{Title: "API"},
		Paths: openapi3.NewPaths(),
		Servers: openapi3.Servers{
			{URL: "https://prod.example.com"},
			{URL: "https://staging.example.com", Description: "Staging"},
			{
				URL:         "https://{region}.example.com",
				Description: "Regional",
				Variables: map[string]*openapi3.ServerVariable{
					"region": {
						Default:     "us",
						Description: "AWS region",
						Enum:        []string{"us", "eu"},
					},
				},
			},
			{
				URL: "https://{env}.example.com",
				Variables: map[string]*openapi3.ServerVariable{
					"env": {},
				},
			},
			{
				URL: "https://example.com/{model}",
				Variables: map[string]*openapi3.ServerVariable{
					"model": {},
				},
			},
			{
				URL: "https://example.com/{used}",
				Variables: map[string]*openapi3.ServerVariable{
					"used":   {Default: "a"},
					"unused": {Default: "b"},
				},
			},
		},
	}
}
