package openapi

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/stretchr/testify/require"
)

func TestFilterSecondaryPaths(t *testing.T) {
	loader := openapi3.NewLoader()

	primary, err := loader.LoadFromFile(filepath.Join("testdata", "filter", "primary.yaml"))
	require.NoError(t, err)

	secondary, err := loader.LoadFromFile(filepath.Join("testdata", "filter", "secondary.yaml"))
	require.NoError(t, err)

	// Run the filter function
	filtered, err := FilterSecondaryPaths(primary, secondary)
	require.NoError(t, err)

	// Verify the results
	tests := []struct {
		name        string
		path        string
		shouldExist bool
	}{
		{
			name:        "should keep existing path /users",
			path:        "/users",
			shouldExist: true,
		},
		{
			name:        "should keep existing path /products",
			path:        "/products",
			shouldExist: true,
		},
		{
			name:        "should remove non-existing path /orders",
			path:        "/orders",
			shouldExist: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pathItem := filtered.Paths.Find(tt.path)
			require.Equal(t, tt.shouldExist, pathItem != nil, "path existence mismatch for %s", tt.path)
		})
	}

	// Additional verification
	t.Run("filtered should maintain secondary implementations", func(t *testing.T) {
		usersPath := filtered.Paths.Find("/users")
		require.NotNil(t, usersPath)
		require.Contains(t, usersPath.Get.Summary, "secondary",
			"should maintain secondary implementation details")
	})

	// Test error cases
	t.Run("nil documents", func(t *testing.T) {
		_, err := FilterSecondaryPaths(nil, secondary)
		require.Error(t, err, "should error with nil primary")

		_, err = FilterSecondaryPaths(primary, nil)
		require.Error(t, err, "should error with nil secondary")
	})
}

func TestSecuritySchemeDefsCompatible_IgnoresOrigin(t *testing.T) {
	yaml := []byte(`
openapi: 3.0.3
info:
  title: t
  version: "1"
paths: {}
components:
  securitySchemes:
    apiKeyAuth:
      type: apiKey
      in: header
      name: X-Api-Key
    oauth:
      type: oauth2
      flows:
        clientCredentials:
          tokenUrl: https://example.com/token
          scopes:
            read: read
`)
	loader := openapi3.NewLoader()
	loader.IncludeOrigin = true
	a, err := loader.LoadFromData(yaml)
	require.NoError(t, err)
	b, err := loader.LoadFromData(yaml)
	require.NoError(t, err)

	sa := a.Components.SecuritySchemes["apiKeyAuth"]
	sb := b.Components.SecuritySchemes["apiKeyAuth"]
	require.NotNil(t, sa.Value.Origin)
	require.NotNil(t, sb.Value.Origin)
	require.NotSame(t, sa.Value.Origin, sb.Value.Origin)
	require.True(t, securitySchemeDefsCompatible(sa, sb))

	oa := a.Components.SecuritySchemes["oauth"]
	ob := b.Components.SecuritySchemes["oauth"]
	require.NotNil(t, oa.Value.Flows.Origin)
	require.NotNil(t, ob.Value.Flows.Origin)
	require.NotSame(t, oa.Value.Flows.Origin, ob.Value.Flows.Origin)
	require.True(t, securitySchemeDefsCompatible(oa, ob))

	conflict := newSchemeDoc("apiKeyAuth", "X-Other", "/items", true)
	require.False(t, securitySchemeDefsCompatible(sa, conflict.Components.SecuritySchemes["apiKeyAuth"]))
}

func TestFilterSecondaryPaths_ConflictingSecurityScheme(t *testing.T) {
	primary := newSchemeDoc("apiKeyAuth", "X-Primary", "/items", true)
	secondary := newSchemeDoc("apiKeyAuth", "X-Secondary", "/items", true)
	_, err := FilterSecondaryPaths(primary, secondary)
	require.Error(t, err)
	require.Contains(t, err.Error(), "apiKeyAuth")

	unused := newSchemeDoc("apiKeyAuth", "X-Secondary", "/items", false)
	filtered, err := FilterSecondaryPaths(primary, unused)
	require.NoError(t, err)
	require.NotNil(t, filtered)
	if _, ok := filtered.Components.SecuritySchemes["apiKeyAuth"]; ok {
		require.Equal(t, "X-Primary", filtered.Components.SecuritySchemes["apiKeyAuth"].Value.Name)
	}

	compat := newSchemeDoc("apiKeyAuth", "X-Primary", "/items", true)
	filtered, err = FilterSecondaryPaths(primary, compat)
	require.NoError(t, err)
	require.NotNil(t, filtered.Paths.Find("/items").Get.Security)
}

func TestFilterSecondaryPaths_ConflictingAliasTarget(t *testing.T) {
	primary := &openapi3.T{
		OpenAPI: "3.0.3",
		Info:    &openapi3.Info{Title: "t", Version: "1"},
		Paths:   openapi3.NewPaths(),
		Components: &openapi3.Components{
			SecuritySchemes: openapi3.SecuritySchemes{
				"bearerAuth": {Value: &openapi3.SecurityScheme{Type: "http", Scheme: "bearer"}},
			},
		},
	}
	desc := "OK"
	primary.Paths.Set("/secret", &openapi3.PathItem{
		Get: &openapi3.Operation{Responses: openapi3.NewResponses()},
	})
	primary.Paths.Find("/secret").Get.Responses.Set("200", &openapi3.ResponseRef{Value: &openapi3.Response{Description: &desc}})

	secondary := &openapi3.T{
		OpenAPI: "3.0.3",
		Info:    &openapi3.Info{Title: "t", Version: "1"},
		Paths:   openapi3.NewPaths(),
		Components: &openapi3.Components{
			SecuritySchemes: openapi3.SecuritySchemes{
				"alias":      {Ref: "#/components/securitySchemes/bearerAuth"},
				"bearerAuth": {Value: &openapi3.SecurityScheme{Type: "http", Scheme: "basic"}},
			},
		},
	}
	sec := openapi3.SecurityRequirements{{"alias": []string{}}}
	secondary.Paths.Set("/secret", &openapi3.PathItem{
		Get: &openapi3.Operation{
			Security:  &sec,
			Responses: openapi3.NewResponses(),
		},
	})
	secondary.Paths.Find("/secret").Get.Responses.Set("200", &openapi3.ResponseRef{Value: &openapi3.Response{Description: &desc}})

	_, err := FilterSecondaryPaths(primary, secondary)
	require.Error(t, err)
	require.Contains(t, err.Error(), "bearerAuth")
}

func TestFilterSecondaryPaths_EquivalentAliasDifferentTargets(t *testing.T) {
	primary := &openapi3.T{
		OpenAPI: "3.0.3",
		Info:    &openapi3.Info{Title: "t", Version: "1"},
		Paths:   openapi3.NewPaths(),
		Components: &openapi3.Components{
			SecuritySchemes: openapi3.SecuritySchemes{
				"alias":      {Ref: "#/components/securitySchemes/bearerAuth"},
				"bearerAuth": {Value: &openapi3.SecurityScheme{Type: "http", Scheme: "bearer"}},
			},
		},
	}
	desc := "OK"
	primary.Paths.Set("/secret", &openapi3.PathItem{
		Get: &openapi3.Operation{Responses: openapi3.NewResponses()},
	})
	primary.Paths.Find("/secret").Get.Responses.Set("200", &openapi3.ResponseRef{Value: &openapi3.Response{Description: &desc}})

	sec := openapi3.SecurityRequirements{{"alias": []string{}}}
	secondary := &openapi3.T{
		OpenAPI: "3.0.3",
		Info:    &openapi3.Info{Title: "t", Version: "1"},
		Paths:   openapi3.NewPaths(),
		Components: &openapi3.Components{
			SecuritySchemes: openapi3.SecuritySchemes{
				"alias":      {Ref: "#/components/securitySchemes/tokenAuth"},
				"tokenAuth":  {Value: &openapi3.SecurityScheme{Type: "http", Scheme: "bearer"}},
				"bearerAuth": {Value: &openapi3.SecurityScheme{Type: "apiKey", In: "header", Name: "X-Other"}},
			},
		},
	}
	secondary.Paths.Set("/secret", &openapi3.PathItem{
		Get: &openapi3.Operation{
			Security:  &sec,
			Responses: openapi3.NewResponses(),
		},
	})
	secondary.Paths.Find("/secret").Get.Responses.Set("200", &openapi3.ResponseRef{Value: &openapi3.Response{Description: &desc}})
	removedSec := openapi3.SecurityRequirements{{"bearerAuth": []string{}}}
	secondary.Paths.Set("/removed", &openapi3.PathItem{
		Get: &openapi3.Operation{
			Security:  &removedSec,
			Responses: openapi3.NewResponses(),
		},
	})
	secondary.Paths.Find("/removed").Get.Responses.Set("200", &openapi3.ResponseRef{Value: &openapi3.Response{Description: &desc}})

	filtered, err := FilterSecondaryPaths(primary, secondary)
	require.NoError(t, err)
	require.NotNil(t, filtered)
	require.Contains(t, filtered.Components.SecuritySchemes, "alias")
	require.NotContains(t, filtered.Paths.Map(), "/removed")
	alias := filtered.Components.SecuritySchemes["alias"]
	require.NotNil(t, alias)
}

func TestFilterSecondaryPaths_RetainsAliasTargets(t *testing.T) {
	primary := &openapi3.T{
		OpenAPI: "3.0.3",
		Info:    &openapi3.Info{Title: "t", Version: "1"},
		Paths:   openapi3.NewPaths(),
	}
	desc := "OK"
	primary.Paths.Set("/secret", &openapi3.PathItem{
		Get: &openapi3.Operation{
			Responses: openapi3.NewResponses(),
		},
	})
	primary.Paths.Find("/secret").Get.Responses.Set("200", &openapi3.ResponseRef{Value: &openapi3.Response{Description: &desc}})

	secondary := &openapi3.T{
		OpenAPI: "3.0.3",
		Info:    &openapi3.Info{Title: "t", Version: "1"},
		Paths:   openapi3.NewPaths(),
		Components: &openapi3.Components{
			SecuritySchemes: openapi3.SecuritySchemes{
				"alias":      {Ref: "#/components/securitySchemes/bearerAuth"},
				"bearerAuth": {Value: &openapi3.SecurityScheme{Type: "http", Scheme: "bearer"}},
				"apiKeyAuth": {Value: &openapi3.SecurityScheme{Type: "apiKey", In: "header", Name: "X-Api-Key"}},
			},
		},
	}
	sec := openapi3.SecurityRequirements{{"alias": []string{}}}
	secondary.Paths.Set("/secret", &openapi3.PathItem{
		Get: &openapi3.Operation{
			Security:  &sec,
			Responses: openapi3.NewResponses(),
		},
	})
	secondary.Paths.Find("/secret").Get.Responses.Set("200", &openapi3.ResponseRef{Value: &openapi3.Response{Description: &desc}})

	filtered, err := FilterSecondaryPaths(primary, secondary)
	require.NoError(t, err)
	require.Contains(t, filtered.Components.SecuritySchemes, "alias")
	require.Contains(t, filtered.Components.SecuritySchemes, "bearerAuth", "filter prune must keep alias targets")
	require.NotContains(t, filtered.Components.SecuritySchemes, "apiKeyAuth")
}

func TestFilterSecondaryPaths_CallbackSchemeConflict(t *testing.T) {
	primary := newSchemeDoc("cbAuth", "X-Primary", "/items", false)
	desc := "OK"
	cbSec := openapi3.SecurityRequirements{{"cbAuth": []string{}}}
	cb := openapi3.NewCallback(openapi3.WithCallback("{$url}", &openapi3.PathItem{
		Post: &openapi3.Operation{Security: &cbSec, Responses: openapi3.NewResponses()},
	}))
	secondary := newSchemeDoc("cbAuth", "X-Secondary", "/items", false)
	secondary.Paths.Find("/items").Get.Callbacks = openapi3.Callbacks{
		"onEvent": {Value: cb},
	}
	secondary.Paths.Find("/items").Get.Responses.Set("200", &openapi3.ResponseRef{Value: &openapi3.Response{Description: &desc}})

	_, err := FilterSecondaryPaths(primary, secondary)
	require.Error(t, err)
	require.Contains(t, err.Error(), "cbAuth")

	dropped := newSchemeDoc("cbAuth", "X-Secondary", "/other", false)
	dropped.Paths.Find("/other").Get.Callbacks = openapi3.Callbacks{
		"onEvent": {Value: cb},
	}
	kept := newSchemeDoc("cbAuth", "X-Secondary", "/items", false)
	kept.Paths.Set("/other", dropped.Paths.Find("/other"))
	filtered, err := FilterSecondaryPaths(primary, kept)
	require.NoError(t, err)
	require.NotNil(t, filtered)
	require.NotNil(t, filtered.Paths.Find("/items"))
	require.Nil(t, filtered.Paths.Find("/other"))
}

func TestFilterSecondaryPaths_DeeperSecuritySchemePointerUsesValue(t *testing.T) {
	desc := "OK"
	primary := &openapi3.T{
		OpenAPI: "3.0.3",
		Info:    &openapi3.Info{Title: "t", Version: "1"},
		Paths:   openapi3.NewPaths(),
		Components: &openapi3.Components{
			SecuritySchemes: openapi3.SecuritySchemes{
				"container": {Value: &openapi3.SecurityScheme{Type: "http", Scheme: "bearer"}},
			},
		},
	}
	primary.Paths.Set("/secret", &openapi3.PathItem{
		Get: &openapi3.Operation{Responses: openapi3.NewResponses()},
	})
	primary.Paths.Find("/secret").Get.Responses.Set("200", &openapi3.ResponseRef{Value: &openapi3.Response{Description: &desc}})

	aliasSec := openapi3.SecurityRequirements{{"alias": []string{}}}
	secondary := &openapi3.T{
		OpenAPI: "3.0.3",
		Info:    &openapi3.Info{Title: "t", Version: "1"},
		Paths:   openapi3.NewPaths(),
		Components: &openapi3.Components{
			SecuritySchemes: openapi3.SecuritySchemes{
				"container": {Value: &openapi3.SecurityScheme{Type: "apiKey", In: "header", Name: "X-Container"}},
				"alias": {
					Ref:   "#/components/securitySchemes/container/x-auth",
					Value: &openapi3.SecurityScheme{Type: "apiKey", In: "header", Name: "X-Auth"},
				},
			},
		},
	}
	secondary.Paths.Set("/secret", &openapi3.PathItem{
		Get: &openapi3.Operation{
			Security:  &aliasSec,
			Responses: openapi3.NewResponses(),
		},
	})
	secondary.Paths.Find("/secret").Get.Responses.Set("200", &openapi3.ResponseRef{Value: &openapi3.Response{Description: &desc}})

	_, err := FilterSecondaryPaths(primary, secondary)
	require.Error(t, err, "retained nested $ref must not silently keep a different primary container")
	require.Contains(t, err.Error(), "container")

	primary.Components.SecuritySchemes["alias"] = &openapi3.SecuritySchemeRef{
		Ref:   "#/components/securitySchemes/container/x-auth",
		Value: &openapi3.SecurityScheme{Type: "http", Scheme: "bearer"},
	}
	_, err = FilterSecondaryPaths(primary, secondary)
	require.Error(t, err)
	require.Contains(t, err.Error(), "alias")
}

func TestFilterSecondaryPaths_NestedSecuritySchemePointerRoundTrip(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	primaryPath := filepath.Join(dir, "p.yaml")
	secondaryPath := filepath.Join(dir, "s.yaml")
	require.NoError(t, os.WriteFile(primaryPath, []byte(`openapi: 3.1.0
info:
  title: t
  version: "1"
paths:
  /secret:
    get:
      responses:
        "200":
          description: OK
`), 0o644))
	require.NoError(t, os.WriteFile(secondaryPath, []byte(`openapi: 3.1.0
info:
  title: t
  version: "1"
paths:
  /secret:
    get:
      security:
        - alias: []
      responses:
        "200":
          description: OK
components:
  securitySchemes:
    container:
      type: http
      scheme: bearer
      x-auth:
        type: apiKey
        in: header
        name: X-Auth
    alias:
      $ref: '#/components/securitySchemes/container/x-auth'
    unused:
      type: http
      scheme: basic
`), 0o644))

	primary, err := OpenDocument(primaryPath)
	require.NoError(t, err)
	secondary, err := OpenDocument(secondaryPath)
	require.NoError(t, err)

	filtered, err := FilterSecondaryPaths(primary, secondary)
	require.NoError(t, err)
	require.Contains(t, filtered.Components.SecuritySchemes, "alias")
	require.Contains(t, filtered.Components.SecuritySchemes, "container")
	require.NotContains(t, filtered.Components.SecuritySchemes, "unused")

	outPath := filepath.Join(dir, "o.yaml")
	require.NoError(t, WriteDocument(filtered, outPath))
	reloaded, err := OpenDocument(outPath)
	require.NoError(t, err)
	require.Contains(t, reloaded.Components.SecuritySchemes, "alias")
	require.Contains(t, reloaded.Components.SecuritySchemes, "container")
	require.NotContains(t, reloaded.Components.SecuritySchemes, "unused")
	container := reloaded.Components.SecuritySchemes["container"]
	require.NotNil(t, container)
	require.NotNil(t, container.Value)
	require.Contains(t, container.Value.Extensions, "x-auth")
	alias := reloaded.Components.SecuritySchemes["alias"]
	require.NotNil(t, alias)
	require.Equal(t, "#/components/securitySchemes/container/x-auth", alias.Ref)
	require.NotNil(t, alias.Value)
	require.Equal(t, "apiKey", alias.Value.Type)
	require.Equal(t, "header", alias.Value.In)
	require.Equal(t, "X-Auth", alias.Value.Name)
}

func TestFilterSecondaryPaths_NestedPointerRefToTargetRoundTrip(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	primaryPath := filepath.Join(dir, "p.yaml")
	secondaryPath := filepath.Join(dir, "s.yaml")
	require.NoError(t, os.WriteFile(primaryPath, []byte(`openapi: 3.1.0
info:
  title: t
  version: "1"
paths:
  /secret:
    get:
      responses:
        "200":
          description: OK
`), 0o644))
	require.NoError(t, os.WriteFile(secondaryPath, []byte(`openapi: 3.1.0
info:
  title: t
  version: "1"
paths:
  /secret:
    get:
      security:
        - alias: []
      responses:
        "200":
          description: OK
components:
  securitySchemes:
    container:
      type: http
      scheme: bearer
      x-auth:
        $ref: '#/components/securitySchemes/target'
    alias:
      $ref: '#/components/securitySchemes/container/x-auth'
    target:
      type: http
      scheme: bearer
    unused:
      type: http
      scheme: basic
`), 0o644))

	primary, err := OpenDocument(primaryPath)
	require.NoError(t, err)
	secondary, err := OpenDocument(secondaryPath)
	require.NoError(t, err)

	filtered, err := FilterSecondaryPaths(primary, secondary)
	require.NoError(t, err)
	require.Contains(t, filtered.Components.SecuritySchemes, "alias")
	require.Contains(t, filtered.Components.SecuritySchemes, "container")
	require.Contains(t, filtered.Components.SecuritySchemes, "target", "nested $ref at container/x-auth must keep target")
	require.NotContains(t, filtered.Components.SecuritySchemes, "unused")

	outPath := filepath.Join(dir, "o.yaml")
	require.NoError(t, WriteDocument(filtered, outPath))
	reloaded, err := OpenDocument(outPath)
	require.NoError(t, err)
	require.Contains(t, reloaded.Components.SecuritySchemes, "alias")
	require.Contains(t, reloaded.Components.SecuritySchemes, "container")
	require.Contains(t, reloaded.Components.SecuritySchemes, "target")
	require.NotContains(t, reloaded.Components.SecuritySchemes, "unused")
	alias := reloaded.Components.SecuritySchemes["alias"]
	require.NotNil(t, alias)
	require.Equal(t, "#/components/securitySchemes/container/x-auth", alias.Ref)
	target := reloaded.Components.SecuritySchemes["target"]
	require.NotNil(t, target)
	require.NotNil(t, target.Value)
	require.Equal(t, "http", target.Value.Type)
	require.Equal(t, "bearer", target.Value.Scheme)
}

func TestFilterSecondaryPaths_NestedPointerRefTargetConflict(t *testing.T) {
	t.Parallel()
	desc := "OK"
	primary := &openapi3.T{
		OpenAPI: "3.0.3",
		Info:    &openapi3.Info{Title: "t", Version: "1"},
		Paths:   openapi3.NewPaths(),
		Components: &openapi3.Components{
			SecuritySchemes: openapi3.SecuritySchemes{
				"target": {Value: &openapi3.SecurityScheme{Type: "http", Scheme: "basic"}},
			},
		},
	}
	primary.Paths.Set("/secret", &openapi3.PathItem{
		Get: &openapi3.Operation{Responses: openapi3.NewResponses()},
	})
	primary.Paths.Find("/secret").Get.Responses.Set("200", &openapi3.ResponseRef{Value: &openapi3.Response{Description: &desc}})

	aliasSec := openapi3.SecurityRequirements{{"alias": []string{}}}
	secondary := &openapi3.T{
		OpenAPI: "3.0.3",
		Info:    &openapi3.Info{Title: "t", Version: "1"},
		Paths:   openapi3.NewPaths(),
		Components: &openapi3.Components{
			SecuritySchemes: openapi3.SecuritySchemes{
				"container": {Value: &openapi3.SecurityScheme{
					Type:   "http",
					Scheme: "bearer",
					Extensions: map[string]any{
						"x-auth": map[string]any{"$ref": "#/components/securitySchemes/target"},
					},
				}},
				"alias":  {Ref: "#/components/securitySchemes/container/x-auth"},
				"target": {Value: &openapi3.SecurityScheme{Type: "http", Scheme: "bearer"}},
			},
		},
	}
	secondary.Paths.Set("/secret", &openapi3.PathItem{
		Get: &openapi3.Operation{
			Security:  &aliasSec,
			Responses: openapi3.NewResponses(),
		},
	})
	secondary.Paths.Find("/secret").Get.Responses.Set("200", &openapi3.ResponseRef{Value: &openapi3.Response{Description: &desc}})

	_, err := FilterSecondaryPaths(primary, secondary)
	require.Error(t, err, "nested $ref to a different primary target must conflict")
	require.Contains(t, err.Error(), "target")

	primary.Components.SecuritySchemes["target"] = &openapi3.SecuritySchemeRef{
		Value: &openapi3.SecurityScheme{Type: "http", Scheme: "bearer"},
	}
	filtered, err := FilterSecondaryPaths(primary, secondary)
	require.NoError(t, err, "compatible primary target is not a conflict")
	require.Contains(t, filtered.Components.SecuritySchemes, "target")
	require.Contains(t, filtered.Components.SecuritySchemes, "alias")
	require.Contains(t, filtered.Components.SecuritySchemes, "container")
}

func TestFilterSecondaryPaths_PrimaryContainerFragmentTargetConflict(t *testing.T) {
	t.Parallel()
	desc := "OK"
	container := func(ref string) *openapi3.SecuritySchemeRef {
		return &openapi3.SecuritySchemeRef{Value: &openapi3.SecurityScheme{
			Type:   "http",
			Scheme: "bearer",
			Extensions: map[string]any{
				"x-auth": map[string]any{"$ref": ref},
			},
		}}
	}
	primary := &openapi3.T{
		OpenAPI: "3.0.3",
		Info:    &openapi3.Info{Title: "t", Version: "1"},
		Paths:   openapi3.NewPaths(),
		Components: &openapi3.Components{
			SecuritySchemes: openapi3.SecuritySchemes{
				"container": container("#/components/securitySchemes/target"),
				"target":    {Value: &openapi3.SecurityScheme{Type: "http", Scheme: "basic"}},
			},
		},
	}
	primary.Paths.Set("/secret", &openapi3.PathItem{
		Get: &openapi3.Operation{Responses: openapi3.NewResponses()},
	})
	primary.Paths.Find("/secret").Get.Responses.Set("200", &openapi3.ResponseRef{Value: &openapi3.Response{Description: &desc}})

	aliasSec := openapi3.SecurityRequirements{{"alias": []string{}}}
	secondary := &openapi3.T{
		OpenAPI: "3.0.3",
		Info:    &openapi3.Info{Title: "t", Version: "1"},
		Paths:   openapi3.NewPaths(),
		Components: &openapi3.Components{
			SecuritySchemes: openapi3.SecuritySchemes{
				"container": container("#/components/securitySchemes/target"),
				"alias":     {Ref: "#/components/securitySchemes/container/x-auth"},
				"target":    {Value: &openapi3.SecurityScheme{Type: "http", Scheme: "bearer"}},
			},
		},
	}
	secondary.Paths.Set("/secret", &openapi3.PathItem{
		Get: &openapi3.Operation{
			Security:  &aliasSec,
			Responses: openapi3.NewResponses(),
		},
	})
	secondary.Paths.Find("/secret").Get.Responses.Set("200", &openapi3.ResponseRef{Value: &openapi3.Response{Description: &desc}})

	_, err := FilterSecondaryPaths(primary, secondary)
	require.Error(t, err, "identical primary container must not hide a conflicting fragment target")
	require.Contains(t, err.Error(), "target")

	primary.Components.SecuritySchemes["target"] = &openapi3.SecuritySchemeRef{
		Value: &openapi3.SecurityScheme{Type: "http", Scheme: "bearer"},
	}
	filtered, err := FilterSecondaryPaths(primary, secondary)
	require.NoError(t, err, "compatible primary target is not a conflict")
	require.Contains(t, filtered.Components.SecuritySchemes, "target")
	require.Contains(t, filtered.Components.SecuritySchemes, "alias")
	require.Contains(t, filtered.Components.SecuritySchemes, "container")
}

func TestFilterSecondaryPaths_UnresolvedFragmentAliasTargetConflict(t *testing.T) {
	t.Parallel()
	desc := "OK"
	container := func(ref string) *openapi3.SecuritySchemeRef {
		return &openapi3.SecuritySchemeRef{Value: &openapi3.SecurityScheme{
			Type:   "http",
			Scheme: "bearer",
			Extensions: map[string]any{
				"x-auth": map[string]any{"$ref": ref},
			},
		}}
	}
	primary := &openapi3.T{
		OpenAPI: "3.0.3",
		Info:    &openapi3.Info{Title: "t", Version: "1"},
		Paths:   openapi3.NewPaths(),
		Components: &openapi3.Components{
			SecuritySchemes: openapi3.SecuritySchemes{
				"A":         {Ref: "#/components/securitySchemes/B"},
				"B":         {Ref: "#/components/securitySchemes/container/x-auth"},
				"container": container("#/components/securitySchemes/target"),
				"target":    {Value: &openapi3.SecurityScheme{Type: "http", Scheme: "basic"}},
			},
		},
	}
	primary.Paths.Set("/secret", &openapi3.PathItem{
		Get: &openapi3.Operation{Responses: openapi3.NewResponses()},
	})
	primary.Paths.Find("/secret").Get.Responses.Set("200", &openapi3.ResponseRef{Value: &openapi3.Response{Description: &desc}})

	aliasSec := openapi3.SecurityRequirements{{"A": []string{}}}
	secondary := &openapi3.T{
		OpenAPI: "3.0.3",
		Info:    &openapi3.Info{Title: "t", Version: "1"},
		Paths:   openapi3.NewPaths(),
		Components: &openapi3.Components{
			SecuritySchemes: openapi3.SecuritySchemes{
				"A":         {Ref: "#/components/securitySchemes/B"},
				"B":         {Ref: "#/components/securitySchemes/container/x-auth"},
				"container": container("#/components/securitySchemes/target"),
				"target":    {Value: &openapi3.SecurityScheme{Type: "http", Scheme: "bearer"}},
			},
		},
	}
	secondary.Paths.Set("/secret", &openapi3.PathItem{
		Get: &openapi3.Operation{
			Security:  &aliasSec,
			Responses: openapi3.NewResponses(),
		},
	})
	secondary.Paths.Find("/secret").Get.Responses.Set("200", &openapi3.ResponseRef{Value: &openapi3.Response{Description: &desc}})

	_, err := FilterSecondaryPaths(primary, secondary)
	require.Error(t, err, "unresolved fragment alias chain must still conflict-check target")
	require.Contains(t, err.Error(), "target")

	primary.Components.SecuritySchemes["target"] = &openapi3.SecuritySchemeRef{
		Value: &openapi3.SecurityScheme{Type: "http", Scheme: "bearer"},
	}
	filtered, err := FilterSecondaryPaths(primary, secondary)
	require.NoError(t, err, "compatible primary target is not a conflict")
	require.Contains(t, filtered.Components.SecuritySchemes, "A")
	alias := filtered.Components.SecuritySchemes["A"]
	require.NotNil(t, alias)
	require.Equal(t, "#/components/securitySchemes/B", alias.Ref)
}

func TestFilterSecondaryPaths_CompatiblePrimaryAliasDropsUnusedTarget(t *testing.T) {
	t.Parallel()
	desc := "OK"
	primary := &openapi3.T{
		OpenAPI: "3.0.3",
		Info:    &openapi3.Info{Title: "t", Version: "1"},
		Paths:   openapi3.NewPaths(),
		Components: &openapi3.Components{
			SecuritySchemes: openapi3.SecuritySchemes{
				"alias":  {Value: &openapi3.SecurityScheme{Type: "http", Scheme: "bearer"}},
				"target": {Value: &openapi3.SecurityScheme{Type: "http", Scheme: "basic"}},
			},
		},
	}
	primary.Paths.Set("/secret", &openapi3.PathItem{
		Get: &openapi3.Operation{Responses: openapi3.NewResponses()},
	})
	primary.Paths.Find("/secret").Get.Responses.Set("200", &openapi3.ResponseRef{Value: &openapi3.Response{Description: &desc}})

	aliasSec := openapi3.SecurityRequirements{{"alias": []string{}}}
	secondary := &openapi3.T{
		OpenAPI: "3.0.3",
		Info:    &openapi3.Info{Title: "t", Version: "1"},
		Paths:   openapi3.NewPaths(),
		Components: &openapi3.Components{
			SecuritySchemes: openapi3.SecuritySchemes{
				"container": {Value: &openapi3.SecurityScheme{
					Type:   "http",
					Scheme: "bearer",
					Extensions: map[string]any{
						"x-auth": map[string]any{"$ref": "#/components/securitySchemes/target"},
					},
				}},
				"alias": {
					Ref:   "#/components/securitySchemes/container/x-auth",
					Value: &openapi3.SecurityScheme{Type: "http", Scheme: "bearer"},
				},
				"target": {Value: &openapi3.SecurityScheme{Type: "http", Scheme: "bearer"}},
			},
		},
	}
	secondary.Paths.Set("/secret", &openapi3.PathItem{
		Get: &openapi3.Operation{
			Security:  &aliasSec,
			Responses: openapi3.NewResponses(),
		},
	})
	secondary.Paths.Find("/secret").Get.Responses.Set("200", &openapi3.ResponseRef{Value: &openapi3.Response{Description: &desc}})

	filtered, err := FilterSecondaryPaths(primary, secondary)
	require.NoError(t, err, "primary inline Bearer alias replaces the secondary chain; unused Basic target is not a conflict")
	require.NotNil(t, filtered)
	require.Contains(t, filtered.Components.SecuritySchemes, "alias")
	alias := filtered.Components.SecuritySchemes["alias"]
	require.NotNil(t, alias)
	require.NotNil(t, alias.Value)
	require.Equal(t, "http", alias.Value.Type)
	require.Equal(t, "bearer", alias.Value.Scheme)
	require.NotContains(t, filtered.Components.SecuritySchemes, "target", "selected inline alias does not reference target")
}

func TestFilterSecondaryPaths_CompatiblePrimaryAliasRoundTrip(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	primaryPath := filepath.Join(dir, "p.yaml")
	secondaryPath := filepath.Join(dir, "s.yaml")
	require.NoError(t, os.WriteFile(primaryPath, []byte(`openapi: 3.1.0
info:
  title: t
  version: "1"
paths:
  /secret:
    get:
      responses:
        "200":
          description: OK
components:
  securitySchemes:
    alias:
      type: http
      scheme: bearer
    target:
      type: http
      scheme: basic
`), 0o644))
	require.NoError(t, os.WriteFile(secondaryPath, []byte(`openapi: 3.1.0
info:
  title: t
  version: "1"
paths:
  /secret:
    get:
      security:
        - alias: []
      responses:
        "200":
          description: OK
components:
  securitySchemes:
    container:
      type: http
      scheme: bearer
      x-auth:
        $ref: '#/components/securitySchemes/target'
    alias:
      $ref: '#/components/securitySchemes/container/x-auth'
    target:
      type: http
      scheme: bearer
`), 0o644))

	primary, err := OpenDocument(primaryPath)
	require.NoError(t, err)
	secondary, err := OpenDocument(secondaryPath)
	require.NoError(t, err)

	filtered, err := FilterSecondaryPaths(primary, secondary)
	require.NoError(t, err)
	require.Contains(t, filtered.Components.SecuritySchemes, "alias")
	require.NotContains(t, filtered.Components.SecuritySchemes, "target")
	alias := filtered.Components.SecuritySchemes["alias"]
	require.NotNil(t, alias)
	require.NotNil(t, alias.Value)
	require.Equal(t, "http", alias.Value.Type)
	require.Equal(t, "bearer", alias.Value.Scheme)

	outPath := filepath.Join(dir, "o.yaml")
	require.NoError(t, WriteDocument(filtered, outPath))
	reloaded, err := OpenDocument(outPath)
	require.NoError(t, err)
	require.Contains(t, reloaded.Components.SecuritySchemes, "alias")
	require.NotContains(t, reloaded.Components.SecuritySchemes, "target")
	reloadedAlias := reloaded.Components.SecuritySchemes["alias"]
	require.NotNil(t, reloadedAlias)
	require.NotNil(t, reloadedAlias.Value)
	require.Equal(t, "bearer", reloadedAlias.Value.Scheme)
}

func TestFilterSecondaryPaths_PrimaryBStopsTransitiveT(t *testing.T) {
	t.Parallel()
	desc := "OK"
	withPath := func() *openapi3.T {
		d := &openapi3.T{
			OpenAPI:    "3.0.3",
			Info:       &openapi3.Info{Title: "t", Version: "1"},
			Paths:      openapi3.NewPaths(),
			Components: &openapi3.Components{SecuritySchemes: openapi3.SecuritySchemes{}},
		}
		d.Paths.Set("/secret", &openapi3.PathItem{
			Get: &openapi3.Operation{Responses: openapi3.NewResponses()},
		})
		d.Paths.Find("/secret").Get.Responses.Set("200", &openapi3.ResponseRef{Value: &openapi3.Response{Description: &desc}})
		return d
	}
	secondary := withPath()
	sec := openapi3.SecurityRequirements{{"A": []string{}}}
	secondary.Paths.Find("/secret").Get.Security = &sec
	secondary.Components.SecuritySchemes["A"] = &openapi3.SecuritySchemeRef{Ref: "#/components/securitySchemes/B"}
	secondary.Components.SecuritySchemes["B"] = &openapi3.SecuritySchemeRef{Ref: "#/components/securitySchemes/T"}
	secondary.Components.SecuritySchemes["T"] = &openapi3.SecuritySchemeRef{
		Value: &openapi3.SecurityScheme{Type: "http", Scheme: "bearer"},
	}

	t.Run("compatible_primary_B_stops_T", func(t *testing.T) {
		primary := withPath()
		primary.Components.SecuritySchemes["B"] = &openapi3.SecuritySchemeRef{
			Value: &openapi3.SecurityScheme{Type: "http", Scheme: "bearer"},
		}
		primary.Components.SecuritySchemes["T"] = &openapi3.SecuritySchemeRef{
			Value: &openapi3.SecurityScheme{Type: "apiKey", In: "header", Name: "X-T"},
		}
		filtered, err := FilterSecondaryPaths(primary, secondary)
		require.NoError(t, err, "compatible primary B must not expand secondary T")
		require.Contains(t, filtered.Components.SecuritySchemes, "B")
		require.NotContains(t, filtered.Components.SecuritySchemes, "T")
		require.Contains(t, filtered.Components.SecuritySchemes, "A")
	})

	t.Run("incompatible_primary_B_conflicts", func(t *testing.T) {
		primary := withPath()
		primary.Components.SecuritySchemes["B"] = &openapi3.SecuritySchemeRef{
			Value: &openapi3.SecurityScheme{Type: "http", Scheme: "basic"},
		}
		_, err := FilterSecondaryPaths(primary, secondary)
		require.Error(t, err)
		require.Contains(t, err.Error(), "B")
	})

	t.Run("unreplaced_B_expands", func(t *testing.T) {
		primary := withPath()
		filtered, err := FilterSecondaryPaths(primary, secondary)
		require.NoError(t, err)
		require.Contains(t, filtered.Components.SecuritySchemes, "A")
		require.Contains(t, filtered.Components.SecuritySchemes, "B")
		require.Contains(t, filtered.Components.SecuritySchemes, "T")
	})
}

func TestFilterSecondaryPaths_CompatibleUnresolvedPrimaryAlias(t *testing.T) {
	t.Parallel()
	desc := "OK"
	withPath := func() *openapi3.T {
		d := &openapi3.T{
			OpenAPI:    "3.0.3",
			Info:       &openapi3.Info{Title: "t", Version: "1"},
			Paths:      openapi3.NewPaths(),
			Components: &openapi3.Components{SecuritySchemes: openapi3.SecuritySchemes{}},
		}
		d.Paths.Set("/secret", &openapi3.PathItem{
			Get: &openapi3.Operation{Responses: openapi3.NewResponses()},
		})
		d.Paths.Find("/secret").Get.Responses.Set("200", &openapi3.ResponseRef{Value: &openapi3.Response{Description: &desc}})
		return d
	}

	t.Run("primary_A_to_P_keeps_T_out", func(t *testing.T) {
		primary := withPath()
		primary.Components.SecuritySchemes["A"] = &openapi3.SecuritySchemeRef{Ref: "#/components/securitySchemes/P"}
		primary.Components.SecuritySchemes["P"] = &openapi3.SecuritySchemeRef{
			Value: &openapi3.SecurityScheme{Type: "http", Scheme: "bearer"},
		}
		primary.Components.SecuritySchemes["T"] = &openapi3.SecuritySchemeRef{
			Value: &openapi3.SecurityScheme{Type: "http", Scheme: "basic"},
		}
		secondary := withPath()
		sec := openapi3.SecurityRequirements{{"A": []string{}}}
		secondary.Paths.Find("/secret").Get.Security = &sec
		secondary.Components.SecuritySchemes["A"] = &openapi3.SecuritySchemeRef{Ref: "#/components/securitySchemes/T"}
		secondary.Components.SecuritySchemes["T"] = &openapi3.SecuritySchemeRef{
			Value: &openapi3.SecurityScheme{Type: "http", Scheme: "bearer"},
		}

		filtered, err := FilterSecondaryPaths(primary, secondary)
		require.NoError(t, err, "compatible unresolved aliases must not expand unused T")
		require.Contains(t, filtered.Components.SecuritySchemes, "A")
		alias := filtered.Components.SecuritySchemes["A"]
		require.NotNil(t, alias)
		require.Equal(t, "#/components/securitySchemes/P", alias.Ref)
		require.NotContains(t, filtered.Components.SecuritySchemes, "T")
	})

	t.Run("imported_X_to_A_keeps_T_out", func(t *testing.T) {
		primary := withPath()
		primary.Components.SecuritySchemes["A"] = &openapi3.SecuritySchemeRef{Ref: "#/components/securitySchemes/P"}
		primary.Components.SecuritySchemes["P"] = &openapi3.SecuritySchemeRef{
			Value: &openapi3.SecurityScheme{Type: "http", Scheme: "bearer"},
		}
		primary.Components.SecuritySchemes["T"] = &openapi3.SecuritySchemeRef{
			Value: &openapi3.SecurityScheme{Type: "http", Scheme: "basic"},
		}
		secondary := withPath()
		sec := openapi3.SecurityRequirements{{"X": []string{}}}
		secondary.Paths.Find("/secret").Get.Security = &sec
		secondary.Components.SecuritySchemes["X"] = &openapi3.SecuritySchemeRef{Ref: "#/components/securitySchemes/A"}
		secondary.Components.SecuritySchemes["A"] = &openapi3.SecuritySchemeRef{Ref: "#/components/securitySchemes/T"}
		secondary.Components.SecuritySchemes["T"] = &openapi3.SecuritySchemeRef{
			Value: &openapi3.SecurityScheme{Type: "http", Scheme: "bearer"},
		}

		filtered, err := FilterSecondaryPaths(primary, secondary)
		require.NoError(t, err, "compatible primary A must not expand secondary T through imported X")
		require.Contains(t, filtered.Components.SecuritySchemes, "X")
		require.Contains(t, filtered.Components.SecuritySchemes, "A")
		alias := filtered.Components.SecuritySchemes["A"]
		require.NotNil(t, alias)
		require.Equal(t, "#/components/securitySchemes/P", alias.Ref)
		require.NotContains(t, filtered.Components.SecuritySchemes, "T")
	})
}

func newSchemeDoc(name, header, path string, reference bool) *openapi3.T {
	doc := &openapi3.T{
		OpenAPI: "3.0.3",
		Info:    &openapi3.Info{Title: "t", Version: "1"},
		Paths:   openapi3.NewPaths(),
		Components: &openapi3.Components{
			SecuritySchemes: openapi3.SecuritySchemes{
				name: &openapi3.SecuritySchemeRef{
					Value: &openapi3.SecurityScheme{Type: "apiKey", In: "header", Name: header},
				},
			},
		},
	}
	op := &openapi3.Operation{
		Responses: openapi3.NewResponses(),
	}
	desc := "OK"
	op.Responses.Set("200", &openapi3.ResponseRef{Value: &openapi3.Response{Description: &desc}})
	if reference {
		op.Security = openapi3.NewSecurityRequirements().With(openapi3.SecurityRequirement{name: []string{}})
	}
	doc.Paths.Set(path, &openapi3.PathItem{Get: op})
	return doc
}

// TestFilterSecondaryPathsWithRealFiles tests the function with actual files
func TestFilterSecondaryPathsWithRealFiles(t *testing.T) {
	// Skip if files don't exist
	if _, err := os.Stat("testdata/primary.yaml"); os.IsNotExist(err) {
		t.Skip("testdata/primary.yaml not found, skipping real file test")
	}

	loader := openapi3.NewLoader()

	primary, err := loader.LoadFromFile("testdata/primary.yaml")
	require.NoError(t, err)

	secondary, err := loader.LoadFromFile("testdata/secondary.yaml")
	require.NoError(t, err)

	filtered, err := FilterSecondaryPaths(primary, secondary)
	require.NoError(t, err)

	// Verify that the number of paths in filtered is less than or equal to primary
	require.LessOrEqual(t, len(filtered.Paths.Map()), len(primary.Paths.Map()),
		"filtered should not have more paths than primary")
}
