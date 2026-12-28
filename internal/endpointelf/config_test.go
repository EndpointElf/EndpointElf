package endpointelf

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestConfigFromFile_EmptyPath(t *testing.T) {
	isolateLicenseSources(t)
	cfg, err := ConfigFromFile("")
	require.NoError(t, err)
	require.Empty(t, cfg.OutputPath)
	require.Equal(t, LicenseFree, cfg.License.Level)
}

func TestConfigFromFile_Basic(t *testing.T) {
	isolateLicenseSources(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "endpointelf.yaml")
	require.NoError(t, os.WriteFile(path, []byte(`
baseDocument: existing.yaml
outputPath: api.yaml
engine: gorilla
`), 0o644))

	cfg, err := ConfigFromFile(path)
	require.NoError(t, err)
	require.Equal(t, "existing.yaml", cfg.BaseDocument)
	require.Equal(t, "api.yaml", cfg.OutputPath)
	require.Equal(t, "gorilla", cfg.Engine)
}

func TestConfigFromFile_OpenAPIVersion(t *testing.T) {
	isolateLicenseSources(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "endpointelf.yaml")
	require.NoError(t, os.WriteFile(path, []byte(`
outputPath: api.yaml
openapiVersion: 3.1.1
`), 0o644))

	cfg, err := ConfigFromFile(path)
	require.NoError(t, err)
	require.Equal(t, "3.1.1", cfg.OpenAPIVersion)
}

func TestConfigFromFile_ExcludeIncludePaths(t *testing.T) {
	isolateLicenseSources(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "endpointelf.yaml")
	require.NoError(t, os.WriteFile(path, []byte(`
excludePaths:
  - vendor
  - third_party
includePaths:
  - e2e/production
`), 0o644))

	cfg, err := ConfigFromFile(path)
	require.NoError(t, err)
	require.Equal(t, []string{"vendor", "third_party"}, cfg.ExcludePaths)
	require.Equal(t, []string{"e2e/production"}, cfg.IncludePaths)
}

func TestConfigFromFile_IncludeExcludeRoutes(t *testing.T) {
	isolateLicenseSources(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "endpointelf.yaml")
	require.NoError(t, os.WriteFile(path, []byte(`
includeRoutes:
  - /api/inventory/**
  - GET /health
excludeRoutes:
  - /debug
  - POST /internal/**
`), 0o644))

	cfg, err := ConfigFromFile(path)
	require.NoError(t, err)
	require.Equal(t, []string{"/api/inventory/**", "GET /health"}, cfg.IncludeRoutes)
	require.Equal(t, []string{"/debug", "POST /internal/**"}, cfg.ExcludeRoutes)
}

func TestConfigFromFile_LegacyASTEngine(t *testing.T) {
	isolateLicenseSources(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "endpointelf.yaml")
	require.NoError(t, os.WriteFile(path, []byte(`
ast:
  engine: stdlib
useAI: false
useAST: true
`), 0o644))

	cfg, err := ConfigFromFile(path)
	require.NoError(t, err)
	require.Equal(t, "stdlib", cfg.Engine)
}

func TestFindConfigFilepath(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	require.Equal(t, "", FindConfigFilepath(""))

	require.NoError(t, os.WriteFile("endpointelf.yaml", []byte("outputPath: x.yaml\n"), 0o644))
	require.Equal(t, "endpointelf.yaml", FindConfigFilepath(""))
	require.Equal(t, "custom.yaml", FindConfigFilepath("custom.yaml"))
}
