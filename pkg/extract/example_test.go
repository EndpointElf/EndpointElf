package extract

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestParseFieldTag(t *testing.T) {
	t.Parallel()
	name, opts := parseFieldTag(`json:"isbn" xml:"isbn,attr"`, "ISBN", "json")
	require.Equal(t, "isbn", name)
	require.False(t, opts.omitempty)

	name, opts = parseFieldTag(`json:"pages,omitempty" xml:"pages,omitempty"`, "Pages", "xml")
	require.Equal(t, "pages", name)
	require.True(t, opts.omitempty)

	name, _ = parseFieldTag(`xml:"title"`, "Title", "json")
	require.Equal(t, "title", name)

	name, _ = parseFieldTag(`json:"-"`, "Secret", "json")
	require.Equal(t, "-", name)
}

func TestExampleMatchesDropsPartialObjects(t *testing.T) {
	t.Parallel()
	book := &Schema{
		Type: "object",
		Properties: []Prop{
			{Name: "isbn", Schema: &Schema{Type: "string"}},
			{Name: "title", Schema: &Schema{Type: "string"}},
			{Name: "pages", Schema: &Schema{Type: "integer"}},
		},
		Required: []string{"isbn", "title"},
	}
	schemas := map[string]*Schema{"Book": book}
	ref := &Schema{Ref: "Book"}

	require.True(t, exampleMatches(map[string]any{"isbn": "978-0", "title": "Go", "pages": 200}, ref, schemas))
	require.True(t, exampleMatches(map[string]any{"isbn": "978-0", "title": "Go"}, ref, schemas))
	require.False(t, exampleMatches(map[string]any{"title": "Go"}, ref, schemas))
	require.True(t, exampleMatches("pong", &Schema{Type: "string"}, nil))
}

func TestGuessContentType(t *testing.T) {
	t.Parallel()
	require.Equal(t, "application/json", guessContentType(`{"ok":true}`))
	require.Equal(t, "application/json", guessContentType(`["a"]`))
	require.Equal(t, "application/xml", guessContentType(`<book></book>`))
	require.Equal(t, "text/plain", guessContentType("pong"))
	require.Equal(t, "", guessContentType("  "))
}

func TestNormalizeContentType(t *testing.T) {
	t.Parallel()
	require.Equal(t, "application/json", normalizeContentType("application/json; charset=utf-8"))
	require.Equal(t, "text/plain", normalizeContentType("text/plain; charset=utf-8"))
	require.Equal(t, "text/plain", normalizeContentType("Text/Plain"))
}
