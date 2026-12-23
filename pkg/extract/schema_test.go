package extract

import (
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestComponentName_NoCollisionKeepsPlainName(t *testing.T) {
	t.Parallel()
	schemas := map[string]*Schema{}
	got := componentName("example.com/app/research/opensanctions-pairs", "ollamaEmbedRequest", schemas)
	require.Equal(t, "ollamaEmbedRequest", got)
}

func TestComponentName_HyphenatedPackagePascalCase(t *testing.T) {
	t.Parallel()
	schemas := map[string]*Schema{"ollamaEmbedRequest": {}}
	got := componentName("example.com/app/research/opensanctions-pairs", "ollamaEmbedRequest", schemas)
	require.Equal(t, "OpensanctionsPairsOllamaEmbedRequest", got)
	require.Regexp(t, `^[a-zA-Z0-9._-]+$`, got)
}

func TestComponentName_UnderscoredPackagePascalCase(t *testing.T) {
	t.Parallel()
	schemas := map[string]*Schema{"widgetRequest": {}}
	got := componentName("example.com/app/foo_bar", "widgetRequest", schemas)
	require.Equal(t, "FooBarWidgetRequest", got)
}

func TestComponentName_DottedPackagePascalCase(t *testing.T) {
	t.Parallel()
	schemas := map[string]*Schema{"item": {}}
	got := componentName("example.com/app/foo.bar", "item", schemas)
	require.Equal(t, "FooBarItem", got)
}

func TestComponentName_LastResortFullPathPascalCase(t *testing.T) {
	t.Parallel()
	schemas := map[string]*Schema{
		"ollamaEmbedRequest":                   {},
		"OpensanctionsPairsOllamaEmbedRequest": {},
	}
	got := componentName("github.com/moov-io/watchman/research/opensanctions-pairs", "ollamaEmbedRequest", schemas)
	require.Equal(t, "GithubComMoovIoWatchmanResearchOpensanctionsPairsOllamaEmbedRequest", got)
	require.Regexp(t, `^[a-zA-Z0-9._-]+$`, got)
}

func TestComponentName_EmptyName(t *testing.T) {
	t.Parallel()
	schemas := map[string]*Schema{}
	require.Equal(t, "Object", componentName("example.com/app", "", schemas))
}

func TestComponentName_PkgEqualsNameStillDisambiguates(t *testing.T) {
	t.Parallel()
	schemas := map[string]*Schema{"User": {}}
	got := componentName("example.com/app/User", "User", schemas)
	require.Equal(t, "UserUser", got)
}

func TestComponentName_LastResortNumericSuffix(t *testing.T) {
	t.Parallel()
	full := "GithubComAppPkgFooBar"
	schemas := map[string]*Schema{
		"Bar":    {},
		"FooBar": {},
		full:     {},
	}
	got := componentName("github.com/app/pkg/foo", "Bar", schemas)
	require.Equal(t, full+"2", got)
}

func TestComponentName_NumericSuffixExhaustion(t *testing.T) {
	t.Parallel()
	base := "ExampleComAppFooBar"
	schemas := map[string]*Schema{
		"Bar":    {},
		"FooBar": {},
		base:     {},
	}
	for i := 2; i < 10000; i++ {
		schemas[base+strconv.Itoa(i)] = &Schema{}
	}
	got := componentName("example.com/app/foo", "Bar", schemas)
	require.NotContains(t, schemas, got)
	require.Equal(t, base+"10000", got)
	got2 := componentName("example.com/app/foo", "Bar", schemas)
	require.Equal(t, got, got2)
}

func TestPascalIdent(t *testing.T) {
	t.Parallel()
	cases := []struct {
		in, want string
	}{
		{"opensanctions-pairs", "OpensanctionsPairs"},
		{"cascade-embeddings", "CascadeEmbeddings"},
		{"foo_bar", "FooBar"},
		{"foo.bar", "FooBar"},
		{"github.com/moov-io/watchman/research/opensanctions-pairs", "GithubComMoovIoWatchmanResearchOpensanctionsPairs"},
		{"", ""},
		{"already", "Already"},
		{"HTTP", "HTTP"},
		{"--hidden--", "Hidden"},
	}
	for _, tc := range cases {
		require.Equal(t, tc.want, pascalIdent(tc.in), tc.in)
	}
}

func TestExportName_CapitalizesType(t *testing.T) {
	t.Parallel()
	require.Equal(t, "OllamaEmbedRequest", exportName("ollamaEmbedRequest"))
	require.Equal(t, "User", exportName("User"))
	require.Equal(t, "", exportName(""))
}
