package openapi_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/EndpointElf/EndpointElf/internal/goldentest"
	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/EndpointElf/EndpointElf/pkg/openapi"
	"github.com/getkin/kin-openapi/openapi3"
	"github.com/stretchr/testify/require"
)

const goldenName = "openapi.golden.yaml"

type goldenCase struct {
	name   string
	dir    string
	engine string
}

func TestGoldenOpenAPI(t *testing.T) {
	for _, tc := range goldenCases(t) {
		t.Run(tc.name, func(t *testing.T) {
			got := generateGoldenYAML(t, tc)
			goldentest.Compare(t, filepath.Join(tc.dir, goldenName), got)

			again := generateGoldenYAML(t, tc)
			require.Equal(t, string(got), string(again), "OpenAPI output for %s is not deterministic", tc.name)
		})
	}
}

func goldenCases(t *testing.T) []goldenCase {
	t.Helper()
	root := filepath.Join("testdata", "e2e")
	var cases []goldenCase
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() || path == root {
			return nil
		}
		if !hasGoSource(path) {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		cases = append(cases, goldenCase{
			name:   rel,
			dir:    path,
			engine: engineForFixture(rel),
		})
		return filepath.SkipDir
	})
	require.NoError(t, err)
	require.NotEmpty(t, cases, "no e2e fixtures under %s", root)
	return cases
}

func generateGoldenYAML(t *testing.T, tc goldenCase) []byte {
	t.Helper()
	doc, err := openapi.Generate([]string{tc.dir}, extract.Options{Engine: tc.engine}, "")
	require.NoError(t, err)
	require.NotNil(t, doc)
	raw, err := openapi.MarshalYAML(doc)
	require.NoError(t, err)
	if strings.HasPrefix(tc.name, "chi/") || strings.HasPrefix(tc.name, "httprouter/") {
		loaded, err := openapi3.NewLoader().LoadFromData(raw)
		require.NoError(t, err)
		require.NoError(t, loaded.Validate(context.Background()), "OpenAPI document for %s is invalid", tc.name)
	}
	return raw
}

func hasGoSource(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".go") {
			return true
		}
	}
	return false
}

func engineForFixture(rel string) string {
	switch {
	case strings.HasPrefix(rel, "gorilla/"):
		return "gorilla"
	case strings.HasPrefix(rel, "stdlib/"):
		return "stdlib"
	case strings.HasPrefix(rel, "gin/"):
		return "gin"
	case strings.HasPrefix(rel, "chi/"):
		return "chi"
	case strings.HasPrefix(rel, "httprouter/"):
		return "httprouter"
	default:
		return "auto"
	}
}
