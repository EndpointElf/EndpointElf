package update

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/EndpointElf/EndpointElf/internal/endpointelf"
	"github.com/EndpointElf/EndpointElf/internal/syncbuf"
	"github.com/stretchr/testify/require"
)

func TestRun_Stdlib(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "openapi.yaml")
	src := filepath.Join("..", "..", "..", "pkg", "extract", "testdata", "stdlib", "basic")

	err := Run([]string{src}, Options{
		Config: endpointelf.Config{OutputPath: out, Engine: "stdlib"},
		Logger: syncbuf.NewTestLogger(),
	})
	require.NoError(t, err)

	raw, err := os.ReadFile(out)
	require.NoError(t, err)
	text := string(raw)
	require.Contains(t, text, "/home:")
	require.Contains(t, text, "/contact:")
	require.Contains(t, text, "/users/{id}")
	require.Contains(t, text, "operationId:")
}

func TestRun_GorillaAndMerge(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "api.yaml")
	src := filepath.Join("..", "..", "..", "pkg", "extract", "testdata", "gorilla", "multifile")

	err := Run([]string{src}, Options{
		Config: endpointelf.Config{OutputPath: out, Engine: "gorilla"},
		Logger: syncbuf.NewTestLogger(),
	})
	require.NoError(t, err)

	// Hand-edit the generated document.
	raw, err := os.ReadFile(out)
	require.NoError(t, err)
	edited := strings.Replace(string(raw), "title: ", "title: Signup API\n  description: Kept by merge\n  x: \n  title: ", 1)
	// More reliably, rewrite info via a second run after patching title.
	patched := strings.Replace(string(raw), "version: 1.0.0", "version: 1.0.0\n  description: Kept by merge", 1)
	// Change title
	patched = replaceTitle(patched, "Signup API")
	require.NoError(t, os.WriteFile(out, []byte(patched), 0o644))

	err = Run([]string{src}, Options{
		Config: endpointelf.Config{OutputPath: out, Engine: "gorilla"},
		Logger: syncbuf.NewTestLogger(),
	})
	require.NoError(t, err)

	raw, err = os.ReadFile(out)
	require.NoError(t, err)
	text := string(raw)
	require.Contains(t, text, "Signup API")
	require.Contains(t, text, "Kept by merge")
	require.Contains(t, text, "/signup:")
	require.Contains(t, text, "/posts:")
	_ = edited
}

func TestRun_NoDirs(t *testing.T) {
	err := Run(nil, Options{})
	require.Error(t, err)
}

func replaceTitle(yamlText, title string) string {
	lines := strings.Split(yamlText, "\n")
	for i, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), "title:") && i < 8 {
			indent := line[:len(line)-len(strings.TrimLeft(line, " "))]
			lines[i] = indent + "title: " + title
			break
		}
	}
	return strings.Join(lines, "\n")
}
