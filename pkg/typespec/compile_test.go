package typespec

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

func compileTSP(t *testing.T, src []byte) {
	t.Helper()
	tsp, env, modules, ok := tspToolchain()
	if !ok {
		if os.Getenv("TSP_BIN") != "" || os.Getenv("TSP_NODE_MODULES") != "" {
			t.Fatal("tsp compiler not available despite TSP_BIN/TSP_NODE_MODULES")
		}
		t.Skip("tsp compiler not available")
	}
	dir := t.TempDir()
	if err := os.Symlink(modules, filepath.Join(dir, "node_modules")); err != nil {
		t.Skipf("linking @typespec modules: %v", err)
	}
	require.NoError(t, os.WriteFile(filepath.Join(dir, "main.tsp"), src, 0o644))
	cmd := exec.Command(tsp, "compile", "main.tsp", "--pretty", "false")
	cmd.Dir = dir
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "tsp compile failed:\n%s", out)
	require.NotContains(t, string(out), " - error ", "tsp compile reported errors:\n%s", out)
}

func emitOpenAPI3(t *testing.T, src []byte) (map[string]any, bool) {
	t.Helper()
	tsp, env, modules, ok := tspToolchain()
	if !ok {
		compileTSP(t, src)
		return nil, false
	}
	if _, err := os.Stat(filepath.Join(modules, "@typespec", "openapi3")); err != nil {
		compileTSP(t, src)
		return nil, false
	}
	dir := t.TempDir()
	if err := os.Symlink(modules, filepath.Join(dir, "node_modules")); err != nil {
		t.Skipf("linking @typespec modules: %v", err)
	}
	require.NoError(t, os.WriteFile(filepath.Join(dir, "main.tsp"), src, 0o644))
	cmd := exec.Command(tsp, "compile", "main.tsp", "--emit", "@typespec/openapi3", "--pretty", "false")
	cmd.Dir = dir
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "tsp compile --emit @typespec/openapi3 failed:\n%s", out)
	require.NotContains(t, string(out), " - error ", "tsp compile reported errors:\n%s", out)

	raw, err := os.ReadFile(filepath.Join(dir, "tsp-output", "@typespec", "openapi3", "openapi.yaml"))
	require.NoError(t, err)
	var doc map[string]any
	require.NoError(t, yaml.Unmarshal(raw, &doc))
	return doc, true
}

func tspToolchain() (tsp string, env []string, modules string, ok bool) {
	tsp = os.Getenv("TSP_BIN")
	if tsp == "" {
		found, err := exec.LookPath("tsp")
		if err != nil {
			return "", nil, "", false
		}
		tsp = found
	}
	if _, err := os.Stat(tsp); err != nil {
		return "", nil, "", false
	}

	modules = os.Getenv("TSP_NODE_MODULES")
	if modules == "" {
		modules = inferNodeModules(tsp)
	}
	if modules == "" {
		return "", nil, "", false
	}
	if _, err := os.Stat(filepath.Join(modules, "@typespec", "http")); err != nil {
		return "", nil, "", false
	}

	node, err := exec.LookPath("node")
	if err != nil {
		return "", nil, "", false
	}
	// @typespec/compiler 1.19 needs Node 22+ (fs/promises.glob).
	if err := exec.Command(node, "-e", "process.exit(Number(process.versions.node.split('.')[0])>=22?0:1)").Run(); err != nil {
		return "", nil, "", false
	}
	return tsp, os.Environ(), modules, true
}

func inferNodeModules(tsp string) string {
	if m := nodeModulesFromBin(tsp); m != "" {
		return m
	}
	resolved, err := filepath.EvalSymlinks(tsp)
	if err != nil || resolved == tsp {
		return ""
	}
	return nodeModulesFromBin(resolved)
}

func nodeModulesFromBin(tsp string) string {
	dir := filepath.Dir(tsp)
	if filepath.Base(dir) != ".bin" {
		return ""
	}
	candidate := filepath.Dir(dir)
	if _, err := os.Stat(filepath.Join(candidate, "@typespec", "http")); err != nil {
		return ""
	}
	return candidate
}

func TestCompile(t *testing.T) {
	t.Run("golden", func(t *testing.T) {
		got, err := Marshal(representativeDoc())
		require.NoError(t, err)
		compileTSP(t, got)
	})
	t.Run("namedModelAlias", func(t *testing.T) {
		doc := compositionDoc(map[string]*openapi3.SchemaRef{
			"UserAlias": {Ref: "#/components/schemas/Base"},
			"Mix": {Value: &openapi3.Schema{
				AllOf: openapi3.SchemaRefs{
					{Ref: "#/components/schemas/Base"},
					{Ref: "#/components/schemas/UserAlias"},
				},
				OneOf: openapi3.SchemaRefs{
					{Ref: "#/components/schemas/Cat"},
					{Ref: "#/components/schemas/Dog"},
				},
			}},
		})
		got, err := Marshal(doc)
		require.NoError(t, err)
		compileTSP(t, got)
	})
	t.Run("overlappingProperties", func(t *testing.T) {
		cat := &openapi3.Schema{
			Type: &openapi3.Types{openapi3.TypeObject},
			Properties: openapi3.Schemas{
				"id":   &openapi3.SchemaRef{Value: openapi3.NewStringSchema()},
				"meow": &openapi3.SchemaRef{Value: &openapi3.Schema{Type: &openapi3.Types{openapi3.TypeBoolean}}},
			},
			Required: []string{"id", "meow"},
		}
		doc := compositionDoc(map[string]*openapi3.SchemaRef{
			"Cat": {Value: cat},
			"Pet": {Value: &openapi3.Schema{
				AllOf: openapi3.SchemaRefs{{Ref: "#/components/schemas/Base"}},
				OneOf: openapi3.SchemaRefs{{Ref: "#/components/schemas/Cat"}},
			}},
		})
		got, err := Marshal(doc)
		require.NoError(t, err)
		compileTSP(t, got)
	})
	t.Run("recordUnionBounded", func(t *testing.T) {
		got, err := Marshal(recordSpreadUnionBoundedDoc())
		require.NoError(t, err)
		compileTSP(t, got)
	})
	t.Run("unicodePropertyAllOf", func(t *testing.T) {
		got, err := Marshal(unicodeCafeAllOfDoc())
		require.NoError(t, err)
		compileTSP(t, got)
	})
	t.Run("unrepresentableDocumentAuth", func(t *testing.T) {
		got, err := Marshal(unrepresentableDocumentAuthDoc())
		require.NoError(t, err)
		compileTSP(t, got)
	})
	t.Run("boundedOpenAlternativeUnknown", func(t *testing.T) {
		got, err := Marshal(boundedOpenAltDoc())
		require.NoError(t, err)
		require.Contains(t, string(got), approxAllOfComment)
		compileTSP(t, got)
	})
	t.Run("boundedApproxProperty", func(t *testing.T) {
		doc := &openapi3.T{
			Info: &openapi3.Info{Title: "S"},
			Components: &openapi3.Components{
				Schemas: openapi3.Schemas{
					"Holder": {Value: &openapi3.Schema{
						Type: &openapi3.Types{openapi3.TypeObject},
						Properties: openapi3.Schemas{
							"nested": {Value: boundedOpenAltSchema()},
						},
					}},
				},
			},
		}
		got, err := Marshal(doc)
		require.NoError(t, err)
		compileTSP(t, got)
	})
	t.Run("nestedServersComment", func(t *testing.T) {
		doc := &openapi3.T{
			Info:    &openapi3.Info{Title: "API"},
			Servers: openapi3.Servers{{URL: "https://doc.example.com"}},
			Paths:   openapi3.NewPaths(),
		}
		doc.Paths.Set("/a", &openapi3.PathItem{
			Servers: openapi3.Servers{{URL: "https://path.example.com"}},
			Get:     &openapi3.Operation{OperationID: "getA", Responses: okResponse()},
		})
		got, err := Marshal(doc)
		require.NoError(t, err)
		compileTSP(t, got)
	})
	t.Run("nestedServersMatchingDocument", func(t *testing.T) {
		doc := &openapi3.T{
			Info:    &openapi3.Info{Title: "API"},
			Servers: openapi3.Servers{{URL: "https://doc.example.com"}},
			Paths:   openapi3.NewPaths(),
		}
		doc.Paths.Set("/a", &openapi3.PathItem{
			Servers: openapi3.Servers{{URL: "https://doc.example.com"}},
			Get:     &openapi3.Operation{OperationID: "getA", Responses: okResponse()},
		})
		got, err := Marshal(doc)
		require.NoError(t, err)
		compileTSP(t, got)
	})
	t.Run("boundedClosedAlternative", func(t *testing.T) {
		got, err := Marshal(schemaDoc("ClosedAlt", boundedClosedAltSchema()))
		require.NoError(t, err)
		compileTSP(t, got)
	})
	t.Run("cachedApproxIntersect", func(t *testing.T) {
		doc := &openapi3.T{
			Info: &openapi3.Info{Title: "S"},
			Components: &openapi3.Components{
				Schemas: openapi3.Schemas{
					"A": {Value: boundedOpenAltSchema()},
					"B": {Value: &openapi3.Schema{
						AllOf: openapi3.SchemaRefs{
							{Ref: "#/components/schemas/A"},
							{Value: &openapi3.Schema{
								Type:       &openapi3.Types{openapi3.TypeObject},
								Properties: openapi3.Schemas{"x": {Value: openapi3.NewIntegerSchema()}},
							}},
						},
					}},
					"C": {Value: &openapi3.Schema{
						AllOf: openapi3.SchemaRefs{
							{Ref: "#/components/schemas/A"},
							{Value: &openapi3.Schema{
								Type:       &openapi3.Types{openapi3.TypeObject},
								Properties: openapi3.Schemas{"x": {Value: openapi3.NewIntegerSchema()}},
							}},
						},
					}},
				},
			},
		}
		got, err := Marshal(doc)
		require.NoError(t, err)
		compileTSP(t, got)
	})
	t.Run("serversRoundTrip", func(t *testing.T) {
		got, err := Marshal(serverRoundTripDoc())
		require.NoError(t, err)
		compileTSP(t, got)
		oa, ok := emitOpenAPI3(t, got)
		if !ok {
			return
		}
		raw, _ := oa["servers"].([]any)
		require.Len(t, raw, 6)
		byURL := map[string]map[string]any{}
		for _, item := range raw {
			srv, _ := item.(map[string]any)
			require.NotNil(t, srv)
			url, _ := srv["url"].(string)
			byURL[url] = srv
		}
		prod := byURL["https://prod.example.com"]
		require.NotNil(t, prod)
		staging := byURL["https://staging.example.com"]
		require.NotNil(t, staging)
		require.Equal(t, "Staging", staging["description"])
		regional := byURL["https://{region}.example.com"]
		require.NotNil(t, regional)
		require.Equal(t, "Regional", regional["description"])
		vars, _ := regional["variables"].(map[string]any)
		require.NotNil(t, vars)
		region, _ := vars["region"].(map[string]any)
		require.NotNil(t, region)
		require.Equal(t, "us", region["default"])
		require.Equal(t, "AWS region", region["description"])
		enum, _ := region["enum"].([]any)
		require.ElementsMatch(t, []any{"us", "eu"}, enum)
		envSrv := byURL["https://{env}.example.com"]
		require.NotNil(t, envSrv)
		envVars, _ := envSrv["variables"].(map[string]any)
		require.NotNil(t, envVars)
		_, okEnv := envVars["env"]
		require.True(t, okEnv)
		modelSrv := byURL["https://example.com/{model}"]
		require.NotNil(t, modelSrv)
		modelVars, _ := modelSrv["variables"].(map[string]any)
		require.NotNil(t, modelVars)
		_, okModel := modelVars["model"]
		require.True(t, okModel)
		usedSrv := byURL["https://example.com/{used}"]
		require.NotNil(t, usedSrv)
		usedVars, _ := usedSrv["variables"].(map[string]any)
		require.NotNil(t, usedVars)
		usedVar, _ := usedVars["used"].(map[string]any)
		require.Equal(t, "a", usedVar["default"])
		unusedVar, _ := usedVars["unused"].(map[string]any)
		require.Equal(t, "b", unusedVar["default"])
	})
	t.Run("emittedPropertyIdentOverlap", func(t *testing.T) {
		doc := &openapi3.T{
			Info: &openapi3.Info{Title: "S"},
			Components: &openapi3.Components{
				Schemas: openapi3.Schemas{
					"EmptyName": {Value: &openapi3.Schema{
						Type: &openapi3.Types{openapi3.TypeObject},
						Properties: openapi3.Schemas{
							"": {Value: openapi3.NewStringSchema()},
						},
						Required: []string{""},
					}},
					"Underscore": {Value: &openapi3.Schema{
						Type: &openapi3.Types{openapi3.TypeObject},
						Properties: openapi3.Schemas{
							"_": {Value: openapi3.NewIntegerSchema()},
						},
						Required: []string{"_"},
					}},
					"Mix": {Value: &openapi3.Schema{
						AllOf: openapi3.SchemaRefs{
							{Ref: "#/components/schemas/EmptyName"},
							{Ref: "#/components/schemas/Underscore"},
						},
					}},
				},
			},
		}
		got, err := Marshal(doc)
		require.NoError(t, err)
		compileTSP(t, got)
	})
}

func openAPIResponseKeys(t *testing.T, doc map[string]any, path, method string) []string {
	t.Helper()
	paths, _ := doc["paths"].(map[string]any)
	require.NotNil(t, paths)
	item, _ := paths[path].(map[string]any)
	require.NotNil(t, item, "missing path %s", path)
	op, _ := item[method].(map[string]any)
	require.NotNil(t, op, "missing %s %s", method, path)
	resp, _ := op["responses"].(map[string]any)
	require.NotNil(t, resp)
	keys := make([]string, 0, len(resp))
	for k := range resp {
		keys = append(keys, k)
	}
	return keys
}

func openAPISecurityScopes(t *testing.T, doc map[string]any, path, method, scheme string) []any {
	t.Helper()
	paths, _ := doc["paths"].(map[string]any)
	require.NotNil(t, paths)
	item, _ := paths[path].(map[string]any)
	require.NotNil(t, item, "missing path %s", path)
	op, _ := item[method].(map[string]any)
	require.NotNil(t, op, "missing %s %s", method, path)
	sec, _ := op["security"].([]any)
	require.NotEmpty(t, sec)
	first, _ := sec[0].(map[string]any)
	require.NotNil(t, first)
	scopes, ok := first[scheme]
	require.True(t, ok, "missing scheme %s in %v", scheme, first)
	if scopes == nil {
		return []any{}
	}
	list, ok := scopes.([]any)
	require.True(t, ok, "scopes for %s: %T", scheme, scopes)
	return list
}

func TestInferNodeModules_BinBeforeSymlink(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	httpDir := filepath.Join(root, "@typespec", "http")
	cmdDir := filepath.Join(root, "@typespec", "compiler", "cmd")
	binDir := filepath.Join(root, ".bin")
	require.NoError(t, os.MkdirAll(httpDir, 0o755))
	require.NoError(t, os.MkdirAll(cmdDir, 0o755))
	require.NoError(t, os.MkdirAll(binDir, 0o755))
	target := filepath.Join(cmdDir, "tsp.js")
	require.NoError(t, os.WriteFile(target, []byte("#!/usr/bin/env node\n"), 0o644))
	link := filepath.Join(binDir, "tsp")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("creating tsp symlink: %v", err)
	}

	got := inferNodeModules(link)
	require.Equal(t, root, got)
}
