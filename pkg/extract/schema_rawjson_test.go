package extract

import (
	"go/token"
	"go/types"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSchemaOfEncode_JSONTextValueMatchesRawMessage(t *testing.T) {
	t.Parallel()
	p := &Program{}
	schemas := map[string]*Schema{}
	want := wellKnownSchema("encoding/json", "RawMessage")
	require.Equal(t, "object", want.Type)
	require.Empty(t, want.Format)

	value := jsontextValueNamed()
	got := p.schemaOfEncode(value, schemas)
	assertRawJSONObject(t, got)

	alias := jsonRawMessageAlias(value)
	got = p.schemaOfEncode(alias, schemas)
	assertRawJSONObject(t, got)

	// Defined encoding/json.RawMessage (pre-jsonv2) stays the existing object schema.
	raw := jsonRawMessageDefined()
	got = p.schemaOfEncode(raw, schemas)
	assertRawJSONObject(t, got)
	got = p.schemaOf(raw, schemas)
	assertRawJSONObject(t, got)
}

func assertRawJSONObject(t *testing.T, s *Schema) {
	t.Helper()
	require.NotNil(t, s)
	require.Equal(t, "object", s.Type)
	require.Empty(t, s.Format)
	require.NotEqual(t, "byte", s.Format, "raw JSON must not be base64")
}

func jsontextValueNamed() *types.Named {
	pkg := types.NewPackage("encoding/json/jsontext", "jsontext")
	obj := types.NewTypeName(token.NoPos, pkg, "Value", nil)
	return types.NewNamed(obj, types.NewSlice(types.Typ[types.Byte]), nil)
}

func jsonRawMessageAlias(rhs types.Type) *types.Alias {
	pkg := types.NewPackage("encoding/json", "json")
	obj := types.NewTypeName(token.NoPos, pkg, "RawMessage", nil)
	return types.NewAlias(obj, rhs)
}

func jsonRawMessageDefined() *types.Named {
	pkg := types.NewPackage("encoding/json", "json")
	obj := types.NewTypeName(token.NoPos, pkg, "RawMessage", nil)
	return types.NewNamed(obj, types.NewSlice(types.Typ[types.Byte]), nil)
}
