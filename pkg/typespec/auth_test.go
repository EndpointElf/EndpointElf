package typespec

import (
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/stretchr/testify/require"
)

func TestMarshal_DocumentAndOperationAuth(t *testing.T) {
	t.Parallel()
	doc := &openapi3.T{
		Info:     &openapi3.Info{Title: "API"},
		Paths:    openapi3.NewPaths(),
		Security: openapi3.SecurityRequirements{{"api_key": {}}, {"bearer": {}}},
		Components: &openapi3.Components{
			SecuritySchemes: openapi3.SecuritySchemes{
				"api_key": {Value: &openapi3.SecurityScheme{
					Type: "apiKey",
					In:   "header",
					Name: "X-API-Key",
				}},
				"bearer": {Value: &openapi3.SecurityScheme{
					Type:         "http",
					Scheme:       "bearer",
					BearerFormat: "JWT",
				}},
				"basic": {Value: &openapi3.SecurityScheme{
					Type:   "http",
					Scheme: "basic",
				}},
				"oauth": {Value: &openapi3.SecurityScheme{
					Type: "oauth2",
					Flows: &openapi3.OAuthFlows{
						AuthorizationCode: &openapi3.OAuthFlow{
							AuthorizationURL: "https://example.com/oauth/authorize",
							TokenURL:         "https://example.com/oauth/token",
							Scopes:           map[string]string{"read": "Read", "write": "Write"},
						},
					},
				}},
			},
		},
	}
	doc.Paths.Set("/public", &openapi3.PathItem{
		Get: &openapi3.Operation{
			OperationID: "publicOp",
			Security:    &openapi3.SecurityRequirements{},
			Responses:   okResponse(),
		},
	})
	doc.Paths.Set("/basic", &openapi3.PathItem{
		Get: &openapi3.Operation{
			OperationID: "basicOp",
			Security:    &openapi3.SecurityRequirements{{"basic": {}}},
			Responses:   okResponse(),
		},
	})
	doc.Paths.Set("/both", &openapi3.PathItem{
		Get: &openapi3.Operation{
			OperationID: "bothOp",
			Security:    &openapi3.SecurityRequirements{{"api_key": {}, "bearer": {}}},
			Responses:   okResponse(),
		},
	})
	doc.Paths.Set("/oauth", &openapi3.PathItem{
		Get: &openapi3.Operation{
			OperationID: "oauthOp",
			Security:    &openapi3.SecurityRequirements{{"oauth": {"read", "write"}}},
			Responses:   okResponse(),
		},
	})
	got, err := Marshal(doc)
	require.NoError(t, err)
	text := string(got)
	require.Contains(t, text, `@useAuth(ApiKeyAuth<ApiKeyLocation.header, "X-API-Key"> | BearerAuth)`)
	require.Contains(t, text, "@useAuth(NoAuth)")
	require.Contains(t, text, "@useAuth(BasicAuth)")
	require.Contains(t, text, `@useAuth([ApiKeyAuth<ApiKeyLocation.header, "X-API-Key">, BearerAuth])`)
	require.Contains(t, text, "OAuth2Auth<[{ type: OAuth2FlowType.authorizationCode;")
	require.Contains(t, text, `authorizationUrl: "https://example.com/oauth/authorize";`)
	require.Contains(t, text, `["read", "write"]`)
	compileTSP(t, got)
}

func TestMarshal_UnsupportedAuthCommentedAndWarned(t *testing.T) {
	t.Parallel()
	doc := &openapi3.T{
		Info:     &openapi3.Info{Title: "API"},
		Paths:    openapi3.NewPaths(),
		Security: openapi3.SecurityRequirements{{"digest": {}}, {"bearer": {}}},
		Components: &openapi3.Components{
			SecuritySchemes: openapi3.SecuritySchemes{
				"digest": {Value: &openapi3.SecurityScheme{
					Type:   "http",
					Scheme: "digest",
				}},
				"bearer": {Value: &openapi3.SecurityScheme{
					Type:   "http",
					Scheme: "bearer",
				}},
			},
		},
	}
	doc.Paths.Set("/x", &openapi3.PathItem{
		Get: &openapi3.Operation{OperationID: "getX", Responses: okResponse()},
	})
	got, err := Marshal(doc)
	require.NoError(t, err)
	text := string(got)
	require.Contains(t, text, `// security scheme "digest": http scheme "digest" is not supported by @typespec/http`)
	require.Contains(t, text, "@useAuth(BearerAuth)")
	compileTSP(t, got)
}

func TestMarshal_OpenIDConnectAuth(t *testing.T) {
	t.Parallel()
	doc := &openapi3.T{
		Info:     &openapi3.Info{Title: "API"},
		Security: openapi3.SecurityRequirements{{"oidc": {"openid"}}},
		Components: &openapi3.Components{
			SecuritySchemes: openapi3.SecuritySchemes{
				"oidc": {Value: &openapi3.SecurityScheme{
					Type:             "openIdConnect",
					OpenIdConnectUrl: "https://example.com/.well-known/openid-configuration",
				}},
			},
		},
	}
	got, err := Marshal(doc)
	require.NoError(t, err)
	require.Contains(t, string(got), `OpenIdConnectAuth<"https://example.com/.well-known/openid-configuration", ["openid"]>`)
	compileTSP(t, got)
}
