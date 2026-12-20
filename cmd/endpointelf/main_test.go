package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAppHelp(t *testing.T) {
	err := newApp().Run([]string{"endpointelf", "--help"})
	require.NoError(t, err)
}

func TestUpdateHelp(t *testing.T) {
	err := newApp().Run([]string{"endpointelf", "update", "--help"})
	require.NoError(t, err)
}

func TestUpdate_StdlibAndGorilla(t *testing.T) {
	isolateLicenseSources(t)
	dir := t.TempDir()
	out := filepath.Join(dir, "openapi.yaml")
	src := filepath.Join("..", "..", "pkg", "extract", "testdata", "gorilla", "comments")

	err := newApp().Run([]string{"endpointelf", "update", "--output", out, "--engine", "gorilla", src})
	require.NoError(t, err)

	raw, err := os.ReadFile(out)
	require.NoError(t, err)
	text := string(raw)
	require.Contains(t, text, "/comments:")
	require.Contains(t, text, "post:")
	require.Contains(t, text, "CreateComment")
	require.Contains(t, text, "X-User-Id")
}

func TestUpdate_MissingEngine(t *testing.T) {
	isolateLicenseSources(t)
	err := newApp().Run([]string{"endpointelf", "update", "--engine", "chi", "."})
	require.Error(t, err)
}

func isolateLicenseSources(t *testing.T) {
	t.Helper()
	origHome, err := os.UserHomeDir()
	require.NoError(t, err)
	if _, ok := os.LookupEnv("GOPATH"); !ok {
		t.Setenv("GOPATH", filepath.Join(origHome, "go"))
	}
	if _, ok := os.LookupEnv("GOMODCACHE"); !ok {
		t.Setenv("GOMODCACHE", filepath.Join(origHome, "go", "pkg", "mod"))
	}
	if _, ok := os.LookupEnv("GOCACHE"); !ok {
		t.Setenv("GOCACHE", filepath.Join(origHome, ".cache", "go-build"))
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("ENDPOINTELF_LICENSE_KEY", "")
	t.Setenv("ENDPOINTELF_LICENSE_FILE", "")
}
