package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/EndpointElf/EndpointElf/internal/goldentest"
	"github.com/getkin/kin-openapi/openapi3"
	"github.com/stretchr/testify/require"
)

func TestDocsExamples(t *testing.T) {
	isolateLicenseSources(t)

	root := filepath.Join("..", "..", "docs", "examples")
	var dirs []string
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && d.Name() == "api.yaml" {
			dirs = append(dirs, filepath.Dir(path))
		}
		return nil
	})
	require.NoError(t, err)
	require.NotEmpty(t, dirs, "no example specs under %s", root)

	for _, dir := range dirs {
		name, err := filepath.Rel(root, dir)
		require.NoError(t, err)
		t.Run(filepath.ToSlash(name), func(t *testing.T) {
			isolateLicenseSources(t)
			out := filepath.Join(t.TempDir(), "api.yaml")
			err := newApp().Run([]string{"endpointelf", "update", "--output", out, dir})
			require.NoError(t, err)

			got, err := os.ReadFile(out)
			require.NoError(t, err)

			loaded, err := openapi3.NewLoader().LoadFromData(got)
			require.NoError(t, err)
			require.NoError(t, loaded.Validate(context.Background()), "generated OpenAPI is invalid")

			goldentest.Compare(t, filepath.Join(dir, "api.yaml"), got)
		})
	}
}
