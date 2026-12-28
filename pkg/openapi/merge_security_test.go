package openapi

import (
	"encoding/json"
	"net/http"
	"sort"
	"testing"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/getkin/kin-openapi/openapi3"
	"github.com/stretchr/testify/require"
)

func TestMergePreserving_IncompatibleSecuritySchemeRenamesGenerated(t *testing.T) {
	ok := []extract.Response{{Status: http.StatusOK}}
	base := FromSpec(&extract.Spec{
		Title: "api",
		Routes: []extract.Route{
			{
				Method: http.MethodGet, Path: "/base", Responses: ok,
				Security: []extract.SecurityRequirement{{"apiKeyAuth": {}}},
			},
		},
		SecuritySchemes: []extract.SecurityScheme{
			{Name: "apiKeyAuth", Type: "apiKey", In: "header", HeaderName: "X-Old"},
		},
	})
	generated := FromSpec(&extract.Spec{
		Title: "api",
		Routes: []extract.Route{
			{
				Method: http.MethodGet, Path: "/base", Responses: ok,
				Security: []extract.SecurityRequirement{{"apiKeyAuth": {}}},
			},
			{
				Method: http.MethodGet, Path: "/gen", Responses: ok,
				Security: []extract.SecurityRequirement{{"apiKeyAuth": {}}},
			},
		},
		SecuritySchemes: []extract.SecurityScheme{
			{Name: "apiKeyAuth", Type: "apiKey", In: "header", HeaderName: "X-Api-Key"},
		},
	})
	baseName := base.Components.SecuritySchemes["apiKeyAuth"].Value.Name
	genKeys := schemeNames(generated)

	merged := MergePreserving(base, generated)

	require.Equal(t, "X-Old", merged.Components.SecuritySchemes["apiKeyAuth"].Value.Name)
	require.Contains(t, merged.Components.SecuritySchemes, "apiKeyAuth2")
	require.Equal(t, "X-Api-Key", merged.Components.SecuritySchemes["apiKeyAuth2"].Value.Name)

	baseOp := merged.Paths.Find("/base").Get
	require.NotNil(t, baseOp.Security)
	require.Contains(t, (*baseOp.Security)[0], "apiKeyAuth")
	require.NotContains(t, (*baseOp.Security)[0], "apiKeyAuth2")

	genOp := merged.Paths.Find("/gen").Get
	require.NotNil(t, genOp.Security)
	require.Contains(t, (*genOp.Security)[0], "apiKeyAuth2")
	require.NotContains(t, (*genOp.Security)[0], "apiKeyAuth")

	require.Equal(t, baseName, base.Components.SecuritySchemes["apiKeyAuth"].Value.Name)
	require.Equal(t, genKeys, schemeNames(generated))
	require.NotContains(t, generated.Components.SecuritySchemes, "apiKeyAuth2")
}

func TestMergePreserving_CompatibleSecuritySchemeKeepsName(t *testing.T) {
	ok := []extract.Response{{Status: http.StatusOK}}
	spec := &extract.Spec{
		Title: "api",
		Routes: []extract.Route{
			{
				Method: http.MethodGet, Path: "/items", Responses: ok,
				Security: []extract.SecurityRequirement{{"apiKeyAuth": {}}},
			},
		},
		SecuritySchemes: []extract.SecurityScheme{
			{Name: "apiKeyAuth", Type: "apiKey", In: "header", HeaderName: "X-Api-Key"},
		},
	}
	base := FromSpec(spec)
	generated := FromSpec(spec)
	merged := MergePreserving(base, generated)
	require.Contains(t, merged.Components.SecuritySchemes, "apiKeyAuth")
	require.NotContains(t, merged.Components.SecuritySchemes, "apiKeyAuth2")
	require.Equal(t, "X-Api-Key", merged.Components.SecuritySchemes["apiKeyAuth"].Value.Name)
}

func TestMergePreserving_InheritedDocumentSecurityNotOverridden(t *testing.T) {
	ok := []extract.Response{{Status: http.StatusOK}}
	base := FromSpec(&extract.Spec{
		Title:   "api",
		Routes:  []extract.Route{{Method: http.MethodGet, Path: "/items", Responses: ok}},
		Version: "1.0.0",
	})
	base.Security = openapi3.SecurityRequirements{{"bearerAuth": []string{}}}
	base.Components.SecuritySchemes["bearerAuth"] = &openapi3.SecuritySchemeRef{
		Value: &openapi3.SecurityScheme{Type: "http", Scheme: "bearer"},
	}
	require.Nil(t, base.Paths.Find("/items").Get.Security)

	generated := FromSpec(&extract.Spec{
		Title: "api",
		Routes: []extract.Route{
			{
				Method: http.MethodGet, Path: "/items",
				Responses: []extract.Response{{Status: http.StatusOK}, {Status: http.StatusUnauthorized}},
				Security:  []extract.SecurityRequirement{{"bearerAuth": {}}},
			},
			{
				Method: http.MethodGet, Path: "/only-gen",
				Responses: []extract.Response{{Status: http.StatusOK}, {Status: http.StatusUnauthorized}},
				Security:  []extract.SecurityRequirement{{"apiKeyAuth": {}}},
			},
		},
		SecuritySchemes: []extract.SecurityScheme{
			{Name: "bearerAuth", Type: "http", Scheme: "bearer"},
			{Name: "apiKeyAuth", Type: "apiKey", In: "header", HeaderName: "X-Api-Key"},
		},
	})

	merged := MergePreserving(base, generated)
	require.Nil(t, merged.Paths.Find("/items").Get.Security, "inherited document security must stay unset on the operation")
	require.Equal(t, base.Security, merged.Security)
	onlyGen := merged.Paths.Find("/only-gen").Get
	require.Nil(t, onlyGen.Security, "new generated operations inherit non-empty base document-level security")
}

func TestMergePreserving_NoDocumentSecurityAppliesGenerated(t *testing.T) {
	ok := []extract.Response{{Status: http.StatusOK}}
	base := FromSpec(&extract.Spec{
		Title:  "api",
		Routes: []extract.Route{{Method: http.MethodGet, Path: "/items", Responses: ok}},
	})
	require.Nil(t, base.Paths.Find("/items").Get.Security)
	require.Empty(t, base.Security)

	generated := FromSpec(&extract.Spec{
		Title: "api",
		Routes: []extract.Route{
			{
				Method: http.MethodGet, Path: "/items",
				Responses: []extract.Response{{Status: http.StatusOK}, {Status: http.StatusUnauthorized}},
				Security:  []extract.SecurityRequirement{{"bearerAuth": {}}},
			},
		},
		SecuritySchemes: []extract.SecurityScheme{
			{Name: "bearerAuth", Type: "http", Scheme: "bearer"},
		},
	})

	merged := MergePreserving(base, generated)
	op := merged.Paths.Find("/items").Get
	require.NotNil(t, op.Security)
	require.Contains(t, (*op.Security)[0], "bearerAuth")
}

func TestMergePreserving_ExplicitBaseOperationSecurityWins(t *testing.T) {
	ok := []extract.Response{{Status: http.StatusOK}}
	base := FromSpec(&extract.Spec{
		Title: "api",
		Routes: []extract.Route{
			{
				Method: http.MethodGet, Path: "/items", Responses: ok,
				Security: []extract.SecurityRequirement{{"oauth2": {}}},
			},
		},
		SecuritySchemes: []extract.SecurityScheme{
			{Name: "oauth2", Type: "oauth2"},
		},
	})
	generated := FromSpec(&extract.Spec{
		Title: "api",
		Routes: []extract.Route{
			{
				Method: http.MethodGet, Path: "/items",
				Responses: []extract.Response{{Status: http.StatusOK}, {Status: http.StatusUnauthorized}},
				Security:  []extract.SecurityRequirement{{"bearerAuth": {}}},
			},
		},
		SecuritySchemes: []extract.SecurityScheme{
			{Name: "bearerAuth", Type: "http", Scheme: "bearer"},
		},
	})

	merged := MergePreserving(base, generated)
	op := merged.Paths.Find("/items").Get
	require.NotNil(t, op.Security)
	require.Contains(t, (*op.Security)[0], "oauth2")
	require.NotContains(t, (*op.Security)[0], "bearerAuth")
}

func TestMergePreserving_RepeatedIncompatibleSchemeRenameIsStable(t *testing.T) {
	ok := []extract.Response{{Status: http.StatusOK}}
	base := FromSpec(&extract.Spec{
		Title: "api",
		Routes: []extract.Route{
			{
				Method: http.MethodGet, Path: "/base", Responses: ok,
				Security: []extract.SecurityRequirement{{"apiKeyAuth": {}}},
			},
		},
		SecuritySchemes: []extract.SecurityScheme{
			{Name: "apiKeyAuth", Type: "apiKey", In: "header", HeaderName: "X-Old"},
		},
	})
	generated := FromSpec(&extract.Spec{
		Title: "api",
		Routes: []extract.Route{
			{
				Method: http.MethodGet, Path: "/base", Responses: ok,
				Security: []extract.SecurityRequirement{{"apiKeyAuth": {}}},
			},
			{
				Method: http.MethodGet, Path: "/gen", Responses: ok,
				Security: []extract.SecurityRequirement{{"apiKeyAuth": {}}},
			},
		},
		SecuritySchemes: []extract.SecurityScheme{
			{Name: "apiKeyAuth", Type: "apiKey", In: "header", HeaderName: "X-Api-Key"},
		},
	})

	merged1 := MergePreserving(base, generated)
	require.Contains(t, merged1.Components.SecuritySchemes, "apiKeyAuth2")
	require.NotContains(t, merged1.Components.SecuritySchemes, "apiKeyAuth3")

	merged2 := MergePreserving(merged1, generated)
	require.Equal(t, schemeNames(merged1), schemeNames(merged2), "repeated merge of unchanged input must be stable")
	require.Contains(t, merged2.Components.SecuritySchemes, "apiKeyAuth2")
	require.NotContains(t, merged2.Components.SecuritySchemes, "apiKeyAuth3")
	genOp := merged2.Paths.Find("/gen").Get
	require.NotNil(t, genOp.Security)
	require.Contains(t, (*genOp.Security)[0], "apiKeyAuth2")
	require.NotContains(t, (*genOp.Security)[0], "apiKeyAuth")
}

func TestMergePreserving_RewritesSecuritySchemeAliasRefsWithoutMutatingInput(t *testing.T) {
	ok := []extract.Response{{Status: http.StatusOK}}
	base := FromSpec(&extract.Spec{
		Title: "api",
		Routes: []extract.Route{
			{
				Method: http.MethodGet, Path: "/base", Responses: ok,
				Security: []extract.SecurityRequirement{{"apiKeyAuth": {}}},
			},
		},
		SecuritySchemes: []extract.SecurityScheme{
			{Name: "apiKeyAuth", Type: "apiKey", In: "header", HeaderName: "X-Old"},
		},
	})
	generated := FromSpec(&extract.Spec{
		Title: "api",
		Routes: []extract.Route{
			{
				Method: http.MethodGet, Path: "/gen", Responses: ok,
				Security: []extract.SecurityRequirement{{"apiKeyAuth": {}}},
			},
		},
		SecuritySchemes: []extract.SecurityScheme{
			{Name: "apiKeyAuth", Type: "apiKey", In: "header", HeaderName: "X-Api-Key"},
		},
	})
	alias := &openapi3.SecuritySchemeRef{Ref: "#/components/securitySchemes/apiKeyAuth"}
	generated.Components.SecuritySchemes["alias"] = alias

	merged := MergePreserving(base, generated)

	require.Equal(t, "#/components/securitySchemes/apiKeyAuth", alias.Ref, "input alias wrapper must not be mutated")
	require.Equal(t, "#/components/securitySchemes/apiKeyAuth", generated.Components.SecuritySchemes["alias"].Ref)
	got := merged.Components.SecuritySchemes["alias"]
	require.NotNil(t, got)
	require.Equal(t, "#/components/securitySchemes/apiKeyAuth2", got.Ref)
}

func TestMergePreserving_RewritesCallbackAndWebhookSecurityNames(t *testing.T) {
	ok := []extract.Response{{Status: http.StatusOK}}
	base := FromSpec(&extract.Spec{
		Title: "api",
		Routes: []extract.Route{
			{
				Method: http.MethodGet, Path: "/base", Responses: ok,
				Security: []extract.SecurityRequirement{{"apiKeyAuth": {}}},
			},
		},
		SecuritySchemes: []extract.SecurityScheme{
			{Name: "apiKeyAuth", Type: "apiKey", In: "header", HeaderName: "X-Old"},
		},
	})
	generated := FromSpec(&extract.Spec{
		Title: "api",
		Routes: []extract.Route{
			{
				Method: http.MethodGet, Path: "/gen", Responses: ok,
				Security: []extract.SecurityRequirement{{"apiKeyAuth": {}}},
			},
		},
		SecuritySchemes: []extract.SecurityScheme{
			{Name: "apiKeyAuth", Type: "apiKey", In: "header", HeaderName: "X-Api-Key"},
		},
	})

	cbOp := &openapi3.Operation{
		Responses: openapi3.NewResponses(),
		Security:  openapi3.NewSecurityRequirements().With(openapi3.SecurityRequirement{"apiKeyAuth": []string{}}),
	}
	cbItem := &openapi3.PathItem{Post: cbOp}
	cb := openapi3.NewCallback(openapi3.WithCallback("{$request.body#/url}", cbItem))
	generated.Paths.Find("/gen").Get.Callbacks = openapi3.Callbacks{
		"onEvent": &openapi3.CallbackRef{Value: cb},
	}
	// Cycle: callback path item operation points back at the same callback.
	cbOp.Callbacks = generated.Paths.Find("/gen").Get.Callbacks

	compCB := openapi3.NewCallback(openapi3.WithCallback("{$request.body#/id}", &openapi3.PathItem{
		Post: &openapi3.Operation{
			Responses: openapi3.NewResponses(),
			Security:  openapi3.NewSecurityRequirements().With(openapi3.SecurityRequirement{"apiKeyAuth": []string{}}),
		},
	}))
	generated.Components.Callbacks = openapi3.Callbacks{
		"comp": &openapi3.CallbackRef{Value: compCB},
	}
	generated.Webhooks = map[string]*openapi3.PathItem{
		"hook": {Post: &openapi3.Operation{
			Responses: openapi3.NewResponses(),
			Security:  openapi3.NewSecurityRequirements().With(openapi3.SecurityRequirement{"apiKeyAuth": []string{}}),
		}},
	}

	merged := MergePreserving(base, generated)

	cbMerged := merged.Paths.Find("/gen").Get.Callbacks["onEvent"].Value.Value("{$request.body#/url}").Post
	require.NotNil(t, cbMerged.Security)
	require.Contains(t, (*cbMerged.Security)[0], "apiKeyAuth2")
	require.NotContains(t, (*cbMerged.Security)[0], "apiKeyAuth")

	compMerged := merged.Components.Callbacks["comp"].Value.Value("{$request.body#/id}").Post
	require.NotNil(t, compMerged.Security)
	require.Contains(t, (*compMerged.Security)[0], "apiKeyAuth2")

	hook := merged.Webhooks["hook"].Post
	require.NotNil(t, hook.Security)
	require.Contains(t, (*hook.Security)[0], "apiKeyAuth2")
}

func TestMergePreserving_RestoresMatcherHeadersWhenClearingInferredSecurity(t *testing.T) {
	ok := []extract.Response{{Status: http.StatusOK}, {Status: http.StatusUnauthorized}}
	markMatcher := func(doc *openapi3.T, path, method string) {
		t.Helper()
		item := doc.Paths.Find(path)
		require.NotNil(t, item)
		op := item.GetOperation(method)
		require.NotNil(t, op)
		if op.Extensions == nil {
			op.Extensions = map[string]any{}
		}
		if op.Security != nil {
			op.Extensions[extInferredSecurity] = op.Security
		}
		op.Extensions[extMatcherHeaders] = []string{"X-Api-Key"}
	}
	requireRequiredHeader := func(t *testing.T, op *openapi3.Operation, name string) {
		t.Helper()
		found := false
		for _, p := range op.Parameters {
			if p == nil || p.Value == nil || p.Value.In != openapi3.ParameterInHeader {
				continue
			}
			if http.CanonicalHeaderKey(p.Value.Name) != http.CanonicalHeaderKey(name) {
				continue
			}
			found = true
			require.True(t, p.Value.Required, "restored matcher header must be required")
		}
		require.True(t, found, "cleared inferred security must restore matcher header %s", name)
	}

	t.Run("new path", func(t *testing.T) {
		base := FromSpec(&extract.Spec{
			Title:  "api",
			Routes: []extract.Route{{Method: http.MethodGet, Path: "/old", Responses: []extract.Response{{Status: http.StatusOK}}}},
		})
		base.Security = openapi3.SecurityRequirements{{"oauth2": []string{}}}
		base.Components.SecuritySchemes["oauth2"] = &openapi3.SecuritySchemeRef{
			Value: &openapi3.SecurityScheme{Type: "oauth2"},
		}
		generated := FromSpec(&extract.Spec{
			Title: "api",
			Routes: []extract.Route{{
				Method: http.MethodGet, Path: "/items", Responses: ok,
				Security: []extract.SecurityRequirement{{"apiKeyAuth": {}}},
			}},
			SecuritySchemes: []extract.SecurityScheme{
				{Name: "apiKeyAuth", Type: "apiKey", In: "header", HeaderName: "X-Api-Key"},
			},
		})
		markMatcher(generated, "/items", http.MethodGet)
		require.NotNil(t, generated.Paths.Find("/items").Get.Security)

		merged := MergePreserving(base, generated)
		op := merged.Paths.Find("/items").Get
		require.Nil(t, op.Security, "inferred new-path security inherits document policy")
		requireRequiredHeader(t, op, "X-Api-Key")
		require.NotNil(t, generated.Paths.Find("/items").Get.Security, "input generated must not be mutated")
	})

	t.Run("new method", func(t *testing.T) {
		base := FromSpec(&extract.Spec{
			Title:  "api",
			Routes: []extract.Route{{Method: http.MethodGet, Path: "/items", Responses: []extract.Response{{Status: http.StatusOK}}}},
		})
		base.Security = openapi3.SecurityRequirements{{"oauth2": []string{}}}
		base.Components.SecuritySchemes["oauth2"] = &openapi3.SecuritySchemeRef{
			Value: &openapi3.SecurityScheme{Type: "oauth2"},
		}
		generated := FromSpec(&extract.Spec{
			Title: "api",
			Routes: []extract.Route{
				{Method: http.MethodGet, Path: "/items", Responses: []extract.Response{{Status: http.StatusOK}}},
				{
					Method: http.MethodPost, Path: "/items", Responses: ok,
					Security: []extract.SecurityRequirement{{"apiKeyAuth": {}}},
				},
			},
			SecuritySchemes: []extract.SecurityScheme{
				{Name: "apiKeyAuth", Type: "apiKey", In: "header", HeaderName: "X-Api-Key"},
			},
		})
		markMatcher(generated, "/items", http.MethodPost)

		merged := MergePreserving(base, generated)
		post := merged.Paths.Find("/items").Post
		require.Nil(t, post.Security, "inferred new-method security inherits document policy")
		requireRequiredHeader(t, post, "X-Api-Key")
		get := merged.Paths.Find("/items").Get
		require.Nil(t, get.Security)
	})

	t.Run("existing operation", func(t *testing.T) {
		base := FromSpec(&extract.Spec{
			Title:  "api",
			Routes: []extract.Route{{Method: http.MethodGet, Path: "/items", Responses: []extract.Response{{Status: http.StatusOK}}}},
		})
		base.Security = openapi3.SecurityRequirements{{"oauth2": []string{}}}
		base.Components.SecuritySchemes["oauth2"] = &openapi3.SecuritySchemeRef{
			Value: &openapi3.SecurityScheme{Type: "oauth2"},
		}
		generated := FromSpec(&extract.Spec{
			Title: "api",
			Routes: []extract.Route{{
				Method: http.MethodGet, Path: "/items", Responses: ok,
				Security: []extract.SecurityRequirement{{"apiKeyAuth": {}}},
			}},
			SecuritySchemes: []extract.SecurityScheme{
				{Name: "apiKeyAuth", Type: "apiKey", In: "header", HeaderName: "X-Api-Key"},
			},
		})
		markMatcher(generated, "/items", http.MethodGet)

		merged := MergePreserving(base, generated)
		op := merged.Paths.Find("/items").Get
		require.Nil(t, op.Security, "inferred existing-op security inherits document policy")
		requireRequiredHeader(t, op, "X-Api-Key")
	})
}

func TestMergePreserving_DirectCallerKeepsExplicitOperationSecurity(t *testing.T) {
	ok := []extract.Response{{Status: http.StatusOK}}
	base := FromSpec(&extract.Spec{
		Title:  "api",
		Routes: []extract.Route{{Method: http.MethodGet, Path: "/old", Responses: ok}},
	})
	base.Security = openapi3.SecurityRequirements{{"oauth2": []string{}}}
	base.Components.SecuritySchemes["oauth2"] = &openapi3.SecuritySchemeRef{
		Value: &openapi3.SecurityScheme{Type: "oauth2"},
	}

	generated := FromSpec(&extract.Spec{
		Title: "api",
		Routes: []extract.Route{
			{
				Method: http.MethodGet, Path: "/public", Responses: ok,
				Security: []extract.SecurityRequirement{{"bearerAuth": {}}},
			},
			{
				Method: http.MethodGet, Path: "/secret", Responses: ok,
				Security: []extract.SecurityRequirement{{"bearerAuth": {}}},
			},
			{
				Method: http.MethodGet, Path: "/inferred", Responses: ok,
				Security: []extract.SecurityRequirement{{"apiKeyAuth": {}}},
			},
		},
		SecuritySchemes: []extract.SecurityScheme{
			{Name: "bearerAuth", Type: "http", Scheme: "bearer"},
			{Name: "apiKeyAuth", Type: "apiKey", In: "header", HeaderName: "X-Api-Key"},
		},
	})
	pub := generated.Paths.Find("/public").Get
	pub.Security = &openapi3.SecurityRequirements{}
	secret := generated.Paths.Find("/secret").Get
	delete(secret.Extensions, extInferredSecurity)

	merged := MergePreserving(base, generated)
	require.NotNil(t, merged.Paths.Find("/public").Get.Security, "explicit empty security is a public override")
	require.Empty(t, *merged.Paths.Find("/public").Get.Security)
	sec := merged.Paths.Find("/secret").Get
	require.NotNil(t, sec.Security)
	require.Contains(t, (*sec.Security)[0], "bearerAuth")
	require.Nil(t, merged.Paths.Find("/inferred").Get.Security, "FromSpec-inferred security still inherits document policy")
}

func TestMergePreserving_SkipsIncompatibleSuffixedSchemeName(t *testing.T) {
	ok := []extract.Response{{Status: http.StatusOK}}
	base := FromSpec(&extract.Spec{
		Title: "api",
		Routes: []extract.Route{
			{
				Method: http.MethodGet, Path: "/base", Responses: ok,
				Security: []extract.SecurityRequirement{{"apiKeyAuth": {}}},
			},
			{
				Method: http.MethodGet, Path: "/other", Responses: ok,
				Security: []extract.SecurityRequirement{{"apiKeyAuth2": {}}},
			},
		},
		SecuritySchemes: []extract.SecurityScheme{
			{Name: "apiKeyAuth", Type: "apiKey", In: "header", HeaderName: "X-Old"},
			{Name: "apiKeyAuth2", Type: "apiKey", In: "header", HeaderName: "X-Other"},
		},
	})
	generated := FromSpec(&extract.Spec{
		Title: "api",
		Routes: []extract.Route{
			{
				Method: http.MethodGet, Path: "/gen", Responses: ok,
				Security: []extract.SecurityRequirement{{"apiKeyAuth": {}}},
			},
		},
		SecuritySchemes: []extract.SecurityScheme{
			{Name: "apiKeyAuth", Type: "apiKey", In: "header", HeaderName: "X-Api-Key"},
		},
	})

	merged := MergePreserving(base, generated)
	require.Equal(t, "X-Old", merged.Components.SecuritySchemes["apiKeyAuth"].Value.Name)
	require.Equal(t, "X-Other", merged.Components.SecuritySchemes["apiKeyAuth2"].Value.Name)
	require.Contains(t, merged.Components.SecuritySchemes, "apiKeyAuth3")
	require.Equal(t, "X-Api-Key", merged.Components.SecuritySchemes["apiKeyAuth3"].Value.Name)
	genOp := merged.Paths.Find("/gen").Get
	require.NotNil(t, genOp.Security)
	require.Contains(t, (*genOp.Security)[0], "apiKeyAuth3")
	require.NotContains(t, (*genOp.Security)[0], "apiKeyAuth")
	require.NotContains(t, (*genOp.Security)[0], "apiKeyAuth2")
}

func TestFromSpec_DoesNotSerializeInternalExtensions(t *testing.T) {
	doc := FromSpec(&extract.Spec{
		Title: "api",
		Routes: []extract.Route{{
			Method: http.MethodGet, Path: "/items",
			Responses: []extract.Response{{Status: http.StatusOK}, {Status: http.StatusUnauthorized}},
			Security:  []extract.SecurityRequirement{{"apiKeyAuth": {}}},
		}},
		SecuritySchemes: []extract.SecurityScheme{
			{Name: "apiKeyAuth", Type: "apiKey", In: "header", HeaderName: "X-Api-Key"},
		},
	})
	op := doc.Paths.Find("/items").Get
	m, ok := op.Extensions[extInferredSecurity].(*inferredSecurityMarker)
	require.True(t, ok)
	require.Equal(t, op.Security, m.ptr)
	require.True(t, securityReqsDeepEqual(op.Security, &m.val))
	op.Extensions[extMatcherHeaders] = []string{"X-Api-Key"}

	data, err := MarshalYAML(doc)
	require.NoError(t, err)
	out := string(data)
	require.NotContains(t, out, "x-endpointelf")
	require.NotContains(t, out, extInferredSecurity)
	require.NotContains(t, out, extMatcherHeaders)
}

func TestMergePreserving_CopiedBaseSecurityIsNotTreatedAsInferred(t *testing.T) {
	ok := []extract.Response{{Status: http.StatusOK}}
	base := FromSpec(&extract.Spec{
		Title: "api",
		Routes: []extract.Route{{
			Method: http.MethodGet, Path: "/items", Responses: ok,
			Security: []extract.SecurityRequirement{{"oauth2": {}}},
		}},
		SecuritySchemes: []extract.SecurityScheme{
			{Name: "oauth2", Type: "oauth2"},
		},
	})
	generated := FromSpec(&extract.Spec{
		Title: "api",
		Routes: []extract.Route{{
			Method: http.MethodGet, Path: "/items", Responses: ok,
			Security: []extract.SecurityRequirement{{"bearerAuth": {}}},
		}},
		SecuritySchemes: []extract.SecurityScheme{
			{Name: "bearerAuth", Type: "http", Scheme: "bearer"},
		},
	})
	merged := MergePreserving(base, generated)
	op := merged.Paths.Find("/items").Get
	require.NotNil(t, op.Security)
	require.Contains(t, (*op.Security)[0], "oauth2")

	nextBase := FromSpec(&extract.Spec{
		Title:  "api",
		Routes: []extract.Route{{Method: http.MethodGet, Path: "/items", Responses: ok}},
	})
	nextBase.Security = openapi3.SecurityRequirements{{"docAuth": []string{}}}
	nextBase.Components.SecuritySchemes["docAuth"] = &openapi3.SecuritySchemeRef{
		Value: &openapi3.SecurityScheme{Type: "apiKey", In: "header", Name: "X-Doc"},
	}
	again := MergePreserving(nextBase, merged)
	againOp := again.Paths.Find("/items").Get
	require.NotNil(t, againOp.Security, "copied base security must not be cleared as inferred on re-merge")
	require.Contains(t, (*againOp.Security)[0], "oauth2")
}

func TestMergePreserving_CopiedBearerAuthSurvivesEqualPolicyRemerge(t *testing.T) {
	ok := []extract.Response{{Status: http.StatusOK}}
	spec := &extract.Spec{
		Title: "api",
		Routes: []extract.Route{{
			Method: http.MethodGet, Path: "/items", Responses: ok,
			Security: []extract.SecurityRequirement{{"bearerAuth": {}}},
		}},
		SecuritySchemes: []extract.SecurityScheme{
			{Name: "bearerAuth", Type: "http", Scheme: "bearer"},
		},
	}
	base := FromSpec(spec)
	generated := FromSpec(spec)
	merged := MergePreserving(base, generated)
	op := merged.Paths.Find("/items").Get
	require.NotNil(t, op.Security)
	require.Contains(t, (*op.Security)[0], "bearerAuth")

	nextBase := FromSpec(&extract.Spec{
		Title:  "api",
		Routes: []extract.Route{{Method: http.MethodGet, Path: "/items", Responses: ok}},
	})
	nextBase.Security = openapi3.SecurityRequirements{{"docAuth": []string{}}}
	nextBase.Components.SecuritySchemes["docAuth"] = &openapi3.SecuritySchemeRef{
		Value: &openapi3.SecurityScheme{Type: "apiKey", In: "header", Name: "X-Doc"},
	}
	again := MergePreserving(nextBase, merged)
	againOp := again.Paths.Find("/items").Get
	require.NotNil(t, againOp.Security, "copied bearerAuth must survive equal-policy re-merge")
	require.Contains(t, (*againOp.Security)[0], "bearerAuth")
}

func TestMergePreserving_SchemeRenameUpdatesInferredProvenance(t *testing.T) {
	ok := []extract.Response{{Status: http.StatusOK}}
	base := FromSpec(&extract.Spec{
		Title:  "api",
		Routes: []extract.Route{{Method: http.MethodGet, Path: "/base", Responses: ok, Security: []extract.SecurityRequirement{{"apiKeyAuth": {}}}}},
		SecuritySchemes: []extract.SecurityScheme{
			{Name: "apiKeyAuth", Type: "apiKey", In: "header", HeaderName: "X-Old"},
			{Name: "bearerAuth", Type: "http", Scheme: "bearer"},
		},
	})
	base.Security = openapi3.SecurityRequirements{{"bearerAuth": []string{}}}
	base.Paths.Find("/base").Get.Security = nil
	delete(base.Paths.Find("/base").Get.Extensions, extInferredSecurity)

	generated := FromSpec(&extract.Spec{
		Title: "api",
		Routes: []extract.Route{{
			Method: http.MethodGet, Path: "/gen", Responses: ok,
			Security: []extract.SecurityRequirement{{"apiKeyAuth": {}}},
		}},
		SecuritySchemes: []extract.SecurityScheme{
			{Name: "apiKeyAuth", Type: "apiKey", In: "header", HeaderName: "X-Api-Key"},
		},
	})
	require.True(t, isInferredOperation(generated.Paths.Find("/gen").Get))

	merged := MergePreserving(base, generated)
	require.Contains(t, merged.Components.SecuritySchemes, "apiKeyAuth2")
	genOp := merged.Paths.Find("/gen").Get
	require.Nil(t, genOp.Security, "renamed inferred security must still inherit document policy")

	explicit := FromSpec(&extract.Spec{
		Title: "api",
		Routes: []extract.Route{{
			Method: http.MethodGet, Path: "/gen", Responses: ok,
			Security: []extract.SecurityRequirement{{"apiKeyAuth": {}}},
		}},
		SecuritySchemes: []extract.SecurityScheme{
			{Name: "apiKeyAuth", Type: "apiKey", In: "header", HeaderName: "X-Api-Key"},
		},
	})
	op := explicit.Paths.Find("/gen").Get
	op.Security = cloneSecurityReqs(op.Security)
	require.False(t, isInferredOperation(op), "same-value replacement must not stay inferred")
	mergedExplicit := MergePreserving(base, explicit)
	explicitOp := mergedExplicit.Paths.Find("/gen").Get
	require.NotNil(t, explicitOp.Security, "explicit replacement stays authoritative after rename")
	require.Contains(t, (*explicitOp.Security)[0], "apiKeyAuth2")
}

func TestInferredSecurityMarker_InPlaceEditIsNotInferred(t *testing.T) {
	ok := []extract.Response{{Status: http.StatusOK}}
	generated := FromSpec(&extract.Spec{
		Title: "api",
		Routes: []extract.Route{{
			Method: http.MethodGet, Path: "/items", Responses: ok,
			Security: []extract.SecurityRequirement{{"bearerAuth": {}}},
		}},
		SecuritySchemes: []extract.SecurityScheme{
			{Name: "bearerAuth", Type: "http", Scheme: "bearer"},
			{Name: "oauth2", Type: "oauth2"},
		},
	})
	op := generated.Paths.Find("/items").Get
	require.True(t, isInferredOperation(op))
	(*op.Security)[0] = openapi3.SecurityRequirement{"oauth2": {}}
	require.False(t, isInferredOperation(op), "in-place edit of recorded value must not stay inferred")

	base := FromSpec(&extract.Spec{
		Title:  "api",
		Routes: []extract.Route{{Method: http.MethodGet, Path: "/items", Responses: ok}},
	})
	base.Security = openapi3.SecurityRequirements{{"docAuth": []string{}}}
	base.Components.SecuritySchemes["docAuth"] = &openapi3.SecuritySchemeRef{
		Value: &openapi3.SecurityScheme{Type: "apiKey", In: "header", Name: "X-Doc"},
	}
	merged := MergePreserving(base, generated)
	got := merged.Paths.Find("/items").Get
	require.NotNil(t, got.Security)
	require.Contains(t, (*got.Security)[0], "oauth2")
}

func TestInferredSecurityMarker_SameValueReplacementIsNotInferred(t *testing.T) {
	ok := []extract.Response{{Status: http.StatusOK}}
	generated := FromSpec(&extract.Spec{
		Title: "api",
		Routes: []extract.Route{{
			Method: http.MethodGet, Path: "/items", Responses: ok,
			Security: []extract.SecurityRequirement{{"bearerAuth": {}}},
		}},
		SecuritySchemes: []extract.SecurityScheme{
			{Name: "bearerAuth", Type: "http", Scheme: "bearer"},
		},
	})
	op := generated.Paths.Find("/items").Get
	op.Security = cloneSecurityReqs(op.Security)
	require.False(t, isInferredOperation(op), "new pointer with equal contents must not stay inferred")

	base := FromSpec(&extract.Spec{
		Title:  "api",
		Routes: []extract.Route{{Method: http.MethodGet, Path: "/items", Responses: ok}},
	})
	base.Security = openapi3.SecurityRequirements{{"docAuth": []string{}}}
	base.Components.SecuritySchemes["docAuth"] = &openapi3.SecuritySchemeRef{
		Value: &openapi3.SecurityScheme{Type: "apiKey", In: "header", Name: "X-Doc"},
	}
	merged := MergePreserving(base, generated)
	got := merged.Paths.Find("/items").Get
	require.NotNil(t, got.Security, "same-value replacement is explicit")
	require.Contains(t, (*got.Security)[0], "bearerAuth")
}

func TestInferredSecurityMarker_ClonePreservesInferred(t *testing.T) {
	ok := []extract.Response{{Status: http.StatusOK}}
	generated := FromSpec(&extract.Spec{
		Title: "api",
		Routes: []extract.Route{{
			Method: http.MethodGet, Path: "/items", Responses: ok,
			Security: []extract.SecurityRequirement{{"bearerAuth": {}}},
		}},
		SecuritySchemes: []extract.SecurityScheme{
			{Name: "bearerAuth", Type: "http", Scheme: "bearer"},
		},
	})
	cloned := cloneOpenAPIDoc(generated)
	require.True(t, isInferredOperation(cloned.Paths.Find("/items").Get), "internal clone must keep inferred provenance")
	require.NotSame(t, generated.Paths.Find("/items").Get.Security, cloned.Paths.Find("/items").Get.Security)

	base := FromSpec(&extract.Spec{
		Title:  "api",
		Routes: []extract.Route{{Method: http.MethodGet, Path: "/items", Responses: ok}},
	})
	base.Security = openapi3.SecurityRequirements{{"docAuth": []string{}}}
	base.Components.SecuritySchemes["docAuth"] = &openapi3.SecuritySchemeRef{
		Value: &openapi3.SecurityScheme{Type: "apiKey", In: "header", Name: "X-Doc"},
	}
	merged := MergePreserving(base, generated)
	require.Nil(t, merged.Paths.Find("/items").Get.Security, "unmodified inferred security still inherits document policy")
}

func TestMergePreserving_DoesNotCreateCyclicSecuritySchemeAlias(t *testing.T) {
	ok := []extract.Response{{Status: http.StatusOK}}
	base := FromSpec(&extract.Spec{
		Title: "api",
		Routes: []extract.Route{{
			Method: http.MethodGet, Path: "/base", Responses: ok,
			Security: []extract.SecurityRequirement{{"apiKeyAuth": {}}},
		}},
		SecuritySchemes: []extract.SecurityScheme{
			{Name: "apiKeyAuth", Type: "apiKey", In: "header", HeaderName: "X-Old"},
		},
	})
	base.Components.SecuritySchemes["apiKeyAuth2"] = &openapi3.SecuritySchemeRef{
		Value: &openapi3.SecurityScheme{Type: "apiKey", In: "header", Name: "X-Api-Key"},
	}
	generated := FromSpec(&extract.Spec{
		Title: "api",
		Routes: []extract.Route{{
			Method: http.MethodGet, Path: "/gen", Responses: ok,
			Security: []extract.SecurityRequirement{{"apiKeyAuth": {}}},
		}},
		SecuritySchemes: []extract.SecurityScheme{
			{Name: "apiKeyAuth", Type: "apiKey", In: "header", HeaderName: "X-Api-Key"},
		},
	})
	generated.Components.SecuritySchemes["apiKeyAuth2"] = &openapi3.SecuritySchemeRef{
		Ref: "#/components/securitySchemes/apiKeyAuth",
	}

	merged := MergePreserving(base, generated)
	require.False(t, securitySchemeRefHasCycle(merged.Components.SecuritySchemes), "merge must not retarget an incoming alias onto a reused suffix")
	require.Equal(t, "X-Old", merged.Components.SecuritySchemes["apiKeyAuth"].Value.Name)
	require.Equal(t, "X-Api-Key", merged.Components.SecuritySchemes["apiKeyAuth2"].Value.Name)
	require.Contains(t, merged.Components.SecuritySchemes, "apiKeyAuth3")
	require.Equal(t, "X-Api-Key", merged.Components.SecuritySchemes["apiKeyAuth3"].Value.Name)
	genOp := merged.Paths.Find("/gen").Get
	require.NotNil(t, genOp.Security)
	require.Contains(t, (*genOp.Security)[0], "apiKeyAuth3")
	require.NotContains(t, (*genOp.Security)[0], "apiKeyAuth")
	require.NotContains(t, (*genOp.Security)[0], "apiKeyAuth2")
}

func TestUnionSecurityScopes_DeterministicNonNilEmpty(t *testing.T) {
	got := unionSecurityScopes([]string{"b", "a"}, []string{"c", "a"})
	require.Equal(t, []string{"a", "b", "c"}, got)

	empty := unionSecurityScopes(nil, nil)
	require.NotNil(t, empty)
	require.Empty(t, empty)
	raw, err := json.Marshal(empty)
	require.NoError(t, err)
	require.Equal(t, "[]", string(raw), "empty scopes must serialize as [] not null")

	sec := rewriteSecurityReqsValue(openapi3.SecurityRequirements{
		{"oldA": nil, "oldB": {}},
	}, map[string]string{"oldA": "new", "oldB": "new"})
	require.NotNil(t, sec[0]["new"])
	raw, err = json.Marshal(sec[0]["new"])
	require.NoError(t, err)
	require.Equal(t, "[]", string(raw))
}

func securitySchemeRefHasCycle(schemes openapi3.SecuritySchemes) bool {
	for name := range schemes {
		seen := map[string]struct{}{}
		cur := name
		for cur != "" {
			if _, ok := seen[cur]; ok {
				return true
			}
			seen[cur] = struct{}{}
			ref, ok := schemes[cur]
			if !ok || ref == nil {
				break
			}
			cur = securitySchemeNameFromLocalRef(ref.Ref)
		}
	}
	return false
}

func TestRewriteSecurityReqs_UnionsScopesOnRenameCollision(t *testing.T) {
	sec := openapi3.SecurityRequirements{
		{"oldA": []string{"s1"}, "oldB": []string{"s2", "s1"}},
		{"oldC": []string{"t1"}},
	}
	got := rewriteSecurityReqsValue(sec, map[string]string{
		"oldA": "new",
		"oldB": "new",
		"oldC": "other",
	})
	require.Len(t, got, 2, "separate alternative requirement objects stay separate")
	sort.Strings(got[0]["new"])
	require.Equal(t, []string{"s1", "s2"}, got[0]["new"])
	require.Equal(t, []string{"t1"}, got[1]["other"])
	require.NotContains(t, got[0], "oldA")
	require.NotContains(t, got[0], "oldB")
}

func schemeNames(doc *openapi3.T) []string {
	if doc == nil || doc.Components == nil {
		return nil
	}
	var names []string
	for n := range doc.Components.SecuritySchemes {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}
