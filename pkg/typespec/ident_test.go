package typespec

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestToPascal(t *testing.T) {
	t.Parallel()
	require.Equal(t, "Ntfy", toPascal("ntfy"))
	require.Equal(t, "Whoami", toPascal("whoami"))
	require.Equal(t, "MyCoolAPI", toPascal("My Cool API"))
	require.Equal(t, "CreateItem", toPascal("CreateItem"))
	require.Equal(t, "N123", toPascal("123"))
	require.Equal(t, "", toPascal(""))
	require.Equal(t, "", toPascal("---"))
}

func TestIdentReservedAndInvalid(t *testing.T) {
	t.Parallel()
	require.Equal(t, "foo", ident("foo"))
	require.Equal(t, "`model`", ident("model"))
	require.Equal(t, "`op`", ident("op"))
	require.Equal(t, "`weird-name`", ident("weird-name"))
	require.Equal(t, "`a b`", ident("a b"))
	require.Equal(t, "`x\\`y`", ident("x`y"))
	require.Equal(t, "_", ident(""))
}

func TestQuoteEscapes(t *testing.T) {
	t.Parallel()
	require.Equal(t, `"hello"`, quote("hello"))
	require.Equal(t, `"say \"hi\""`, quote(`say "hi"`))
	require.Equal(t, `"a\\b"`, quote(`a\b`))
	require.Equal(t, `"a\nb\tc"`, quote("a\nb\tc"))
	require.Equal(t, `"cost \${x}"`, quote("cost ${x}"))
	require.Equal(t, `"just $ dollars"`, quote("just $ dollars"))
	require.Equal(t, `"\u0001"`, quote("\x01"))
}

func TestPathParamName(t *testing.T) {
	t.Parallel()
	require.Equal(t, "id", pathParamName("id"))
	require.Equal(t, "id", pathParamName("id:[0-9]+"))
	require.Equal(t, "path", pathParamName("path..."))
	require.Equal(t, "filepath", pathParamName("*filepath"))
	require.Equal(t, "file", pathParamName("file*"))
	require.Equal(t, "param", pathParamName("..."))
	require.Equal(t, "param", pathParamName(""))
	require.Equal(t, "param", pathParamName("   "))
}

func TestRewritePathSanitizesTemplates(t *testing.T) {
	t.Parallel()
	formatted, params := rewritePath("/files/{path...}")
	require.Equal(t, "/files/{path}", formatted)
	require.Equal(t, []string{"path"}, params)

	formatted, params = rewritePath("/users/{id:[0-9]+}")
	require.Equal(t, "/users/{id}", formatted)
	require.Equal(t, []string{"id"}, params)

	formatted, params = rewritePath("/static/{*filepath}")
	require.Equal(t, "/static/{filepath}", formatted)
	require.Equal(t, []string{"filepath"}, params)

	formatted, params = rewritePath("/a/{x...}/{x...}")
	require.Equal(t, "/a/{x}/{x2}", formatted)
	require.Equal(t, []string{"x", "x2"}, params)
}

func TestOpNameFromID(t *testing.T) {
	t.Parallel()
	require.Equal(t, "getHealth", opNameFromID("getHealth", "get", "/health"))
	require.Equal(t, "ListPets", opNameFromID("list-pets", "get", "/pets"))
	require.Equal(t, "GetPetsId", opNameFromID("", "get", "/pets/{id}"))
	require.Equal(t, "Model", opNameFromID("model", "get", "/x"))
}
