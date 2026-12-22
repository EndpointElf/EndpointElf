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

func TestMarshal_OAuth2RequiredScopes(t *testing.T) {
	t.Parallel()
	doc := &openapi3.T{
		Info:  &openapi3.Info{Title: "API"},
		Paths: openapi3.NewPaths(),
		Components: &openapi3.Components{
			SecuritySchemes: openapi3.SecuritySchemes{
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
	doc.Paths.Set("/subset", &openapi3.PathItem{
		Get: &openapi3.Operation{
			OperationID: "subsetOp",
			Security:    &openapi3.SecurityRequirements{{"oauth": {"read"}}},
			Responses:   okResponse(),
		},
	})
	doc.Paths.Set("/empty", &openapi3.PathItem{
		Get: &openapi3.Operation{
			OperationID: "emptyOp",
			Security:    &openapi3.SecurityRequirements{{"oauth": {}}},
			Responses:   okResponse(),
		},
	})
	got, err := Marshal(doc)
	require.NoError(t, err)
	text := string(got)
	require.Contains(t, text, `scopes: ["read"];`)
	require.Contains(t, text, `OAuth2Auth<[{ type: OAuth2FlowType.authorizationCode; authorizationUrl: "https://example.com/oauth/authorize"; tokenUrl: "https://example.com/oauth/token"; scopes: ["read"]; }], ["read"]>`)
	require.Contains(t, text, `OAuth2Auth<[{ type: OAuth2FlowType.authorizationCode; authorizationUrl: "https://example.com/oauth/authorize"; tokenUrl: "https://example.com/oauth/token"; }]>`)
	require.NotContains(t, text, `scopes: ["read", "write"]`)
	require.NotContains(t, text, `scopes: ["write", "read"]`)

	oa, ok := emitOpenAPI3(t, got)
	if !ok {
		return
	}
	require.Equal(t, []any{"read"}, openAPISecurityScopes(t, oa, "/subset", "get", "OAuth2Auth"))
	require.Equal(t, []any{}, openAPISecurityScopes(t, oa, "/empty", "get", "OAuth2Auth"))
}

func TestMarshal_UnrepresentableOperationAuthCommentedOut(t *testing.T) {
	t.Parallel()
	doc := &openapi3.T{
		Info:     &openapi3.Info{Title: "API"},
		Paths:    openapi3.NewPaths(),
		Security: openapi3.SecurityRequirements{{"bearer": {}}},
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
	doc.Paths.Set("/digest", &openapi3.PathItem{
		Get: &openapi3.Operation{
			OperationID: "digestOp",
			Security:    &openapi3.SecurityRequirements{{"digest": {}}},
			Responses:   okResponse(),
		},
	})
	doc.Paths.Set("/mixed", &openapi3.PathItem{
		Get: &openapi3.Operation{
			OperationID: "mixedOp",
			Security:    &openapi3.SecurityRequirements{{"digest": {}}, {"bearer": {}}},
			Responses:   okResponse(),
		},
	})
	got, stats, err := MarshalWithStats(doc)
	require.NoError(t, err)
	require.Equal(t, 1, stats.EmittedOperations)
	require.Equal(t, 1, stats.OmittedOperations)
	text := string(got)
	require.Contains(t, text, `@useAuth(BearerAuth)`)
	require.Contains(t, text, `// operation "digestOp" omitted: explicit security requirement cannot be represented by @typespec/http: "digest"`)
	require.Contains(t, text, `// @get op digestOp()`)
	require.NotContains(t, text, "  @get op digestOp()")
	require.Contains(t, text, `// dropped security requirement "digest"`)
	require.Contains(t, text, "op mixedOp()")
	require.NotContains(t, text, "@useAuth(NoAuth)")
	compileTSP(t, got)
}

func TestMarshal_UnrepresentableDocumentAuthOmitsInheritingOps(t *testing.T) {
	t.Parallel()
	doc := unrepresentableDocumentAuthDoc()
	got, stats, err := MarshalWithStats(doc)
	require.NoError(t, err)
	require.Equal(t, 2, stats.EmittedOperations)
	require.Equal(t, 2, stats.OmittedOperations)
	text := string(got)
	require.Contains(t, text, `// operation "inheritedOp" omitted: document security requirement cannot be represented by @typespec/http: "digest"`)
	require.Contains(t, text, `// @get op inheritedOp()`)
	require.NotContains(t, text, "  @get op inheritedOp()")
	require.Contains(t, text, "@useAuth(NoAuth)")
	require.Contains(t, text, "op publicOp()")
	require.NotContains(t, text, `// @get op publicOp()`)
	require.Contains(t, text, "@useAuth(BearerAuth)")
	require.Contains(t, text, "op bearerOp()")
	require.Contains(t, text, `// operation "digestOp" omitted: explicit security requirement cannot be represented by @typespec/http: "digest"`)
	require.Contains(t, text, `// @get op digestOp()`)
	require.NotContains(t, text, "  @get op digestOp()")
	require.NotRegexp(t, `(?m)^@useAuth\(`, text)
	compileTSP(t, got)
}

func unrepresentableDocumentAuthDoc() *openapi3.T {
	doc := &openapi3.T{
		Info:     &openapi3.Info{Title: "API"},
		Paths:    openapi3.NewPaths(),
		Security: openapi3.SecurityRequirements{{"digest": {}}},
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
	doc.Paths.Set("/inherited", &openapi3.PathItem{
		Get: &openapi3.Operation{OperationID: "inheritedOp", Responses: okResponse()},
	})
	doc.Paths.Set("/public", &openapi3.PathItem{
		Get: &openapi3.Operation{
			OperationID: "publicOp",
			Security:    &openapi3.SecurityRequirements{},
			Responses:   okResponse(),
		},
	})
	doc.Paths.Set("/bearer", &openapi3.PathItem{
		Get: &openapi3.Operation{
			OperationID: "bearerOp",
			Security:    &openapi3.SecurityRequirements{{"bearer": {}}},
			Responses:   okResponse(),
		},
	})
	doc.Paths.Set("/digest", &openapi3.PathItem{
		Get: &openapi3.Operation{
			OperationID: "digestOp",
			Security:    &openapi3.SecurityRequirements{{"digest": {}}},
			Responses:   okResponse(),
		},
	})
	return doc
}

func TestMarshal_ApiKeyAuthComponentReserved(t *testing.T) {
	t.Parallel()
	doc := &openapi3.T{
		Info:     &openapi3.Info{Title: "API"},
		Paths:    openapi3.NewPaths(),
		Security: openapi3.SecurityRequirements{{"api_key": {}}},
		Components: &openapi3.Components{
			Schemas: openapi3.Schemas{
				"ApiKeyAuth": {Value: &openapi3.Schema{
					Type: &openapi3.Types{openapi3.TypeObject},
					Properties: openapi3.Schemas{
						"id": {Value: openapi3.NewStringSchema()},
					},
				}},
			},
			SecuritySchemes: openapi3.SecuritySchemes{
				"api_key": {Value: &openapi3.SecurityScheme{
					Type: "apiKey",
					In:   "header",
					Name: "X-API-Key",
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
	require.Contains(t, text, "model ApiKeyAuth2 {")
	require.NotContains(t, text, "model ApiKeyAuth {")
	require.Contains(t, text, `@useAuth(ApiKeyAuth<ApiKeyLocation.header, "X-API-Key">)`)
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

func TestMarshal_NonOAuthRoleListCommented(t *testing.T) {
	t.Parallel()
	doc := &openapi3.T{
		Info:  &openapi3.Info{Title: "API"},
		Paths: openapi3.NewPaths(),
		Components: &openapi3.Components{
			SecuritySchemes: openapi3.SecuritySchemes{
				"basic": {Value: &openapi3.SecurityScheme{
					Type:   "http",
					Scheme: "basic",
				}},
			},
		},
	}
	doc.Paths.Set("/x", &openapi3.PathItem{
		Get: &openapi3.Operation{
			OperationID: "getX",
			Security:    &openapi3.SecurityRequirements{{"basic": {"admin"}}},
			Responses:   okResponse(),
		},
	})
	got, err := Marshal(doc)
	require.NoError(t, err)
	text := string(got)
	require.Contains(t, text, "@useAuth(BasicAuth)")
	require.Contains(t, text, `OpenAPI role/scope list ["admin"] is not representable on this scheme and was omitted`)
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
