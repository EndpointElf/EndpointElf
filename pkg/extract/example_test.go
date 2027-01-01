package extract

import (
	"encoding/json"
	"encoding/xml"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"math"
	"testing"
	"time"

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

func TestFieldNameForSchemaTagXML(t *testing.T) {
	t.Parallel()
	name, opts, skip := fieldNameForSchemaTag(`json:"json_name"`, "Name", "xml")
	require.Equal(t, "Name", name)
	require.False(t, opts.omitempty)
	require.False(t, skip)

	name, opts, skip = fieldNameForSchemaTag(`json:"json_name,omitempty" xml:"xml_title,omitempty"`, "Name", "xml")
	require.Equal(t, "xml_title", name)
	require.True(t, opts.omitempty)
	require.False(t, skip)

	name, opts, skip = fieldNameForSchemaTag(`xml:",omitempty"`, "Note", "xml")
	require.Equal(t, "Note", name)
	require.True(t, opts.omitempty)
	require.False(t, skip)

	_, _, skip = fieldNameForSchemaTag(`xml:"-"`, "Secret", "xml")
	require.True(t, skip)

	name, _, skip = fieldNameForSchemaTag(`json:"json_name"`, "Name", "json")
	require.Equal(t, "json_name", name)
	require.False(t, skip)

	name, _, skip = fieldNameForSchemaTag(`json:"json_name" yaml:"yaml_name"`, "Name", "yaml")
	require.Equal(t, "yaml_name", name)
	require.False(t, skip)

	name, _, skip = fieldNameForSchemaTag(`json:"json_name"`, "Name", "yaml")
	require.Equal(t, "json_name", name)
	require.False(t, skip)

	name, _, skip = fieldNameForSchemaTag(`json:"json_name" toml:"toml_name"`, "Name", "toml")
	require.Equal(t, "toml_name", name)
	require.False(t, skip)

	name, _, skip = fieldNameForSchemaTag(`json:"json_name"`, "Name", "toml")
	require.Equal(t, "Name", name)
	require.False(t, skip)
}

func TestFieldNameForExampleTag(t *testing.T) {
	t.Parallel()
	name, opts := fieldNameForExampleTag(`json:"renamed,omitempty"`, "Renamed", "xml")
	require.Equal(t, "Renamed", name)
	require.False(t, opts.omitempty)
	require.False(t, opts.omitzero)

	name, opts = fieldNameForExampleTag(`json:"-"`, "Skip", "xml")
	require.Equal(t, "Skip", name)
	require.False(t, opts.omitempty)

	name, opts = fieldNameForExampleTag(`xml:"-"`, "Secret", "xml")
	require.Equal(t, "-", name)
	require.False(t, opts.omitempty)

	name, opts = fieldNameForExampleTag(`json:"renamed,omitempty" xml:"xml_name,omitempty"`, "Renamed", "xml")
	require.Equal(t, "xml_name", name)
	require.True(t, opts.omitempty)

	name, opts = fieldNameForExampleTag(`json:"renamed,omitempty"`, "Renamed", "form")
	require.Equal(t, "Renamed", name)
	require.False(t, opts.omitempty)

	name, opts = fieldNameForExampleTag(`json:"-"`, "Skip", "form")
	require.Equal(t, "Skip", name)

	name, opts = fieldNameForExampleTag(`form:"-"`, "Skip", "form")
	require.Equal(t, "-", name)

	name, opts = fieldNameForExampleTag(`json:"renamed,omitempty"`, "Renamed", "json")
	require.Equal(t, "renamed", name)
	require.True(t, opts.omitempty)

	name, opts = fieldNameForExampleTag(`json:"-"`, "Skip", "json")
	require.Equal(t, "-", name)

	name, opts = fieldNameForExampleTag(`json:"-"`, "Skip", "")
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

func TestExampleMatchesTypes(t *testing.T) {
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
	alias := &Schema{Ref: "Book"}
	schemas := map[string]*Schema{
		"Book":  book,
		"Alias": alias,
	}

	tests := []struct {
		name    string
		ex      any
		schema  *Schema
		schemas map[string]*Schema
		want    bool
	}{
		{name: "nil example", ex: nil, schema: book, want: true},
		{name: "nil schema", ex: "x", schema: nil, want: true},
		{name: "string on string", ex: "pong", schema: &Schema{Type: "string"}, want: true},
		{name: "empty string on string", ex: "", schema: &Schema{Type: "string"}, want: true},
		{name: "newline on string", ex: "\n", schema: &Schema{Type: "string"}, want: true},
		{name: "string on object", ex: "bad request", schema: &Schema{Type: "object"}, want: false},
		{name: "empty string on object", ex: "", schema: &Schema{Type: "object"}, want: false},
		{name: "newline on object", ex: "\n", schema: &Schema{Type: "object"}, want: false},
		{name: "whitespace on object", ex: "  \n", schema: &Schema{Type: "object"}, want: false},
		{name: "string on $ref object", ex: "bad request", schema: &Schema{Ref: "Book"}, schemas: schemas, want: false},
		{name: "newline on $ref object", ex: "\n", schema: &Schema{Ref: "Book"}, schemas: schemas, want: false},
		{name: "string on $ref chain", ex: "x", schema: &Schema{Ref: "Alias"}, schemas: schemas, want: false},
		{name: "object on $ref chain", ex: map[string]any{"isbn": "1", "title": "Go"}, schema: &Schema{Ref: "Alias"}, schemas: schemas, want: true},
		{name: "string on unresolved $ref", ex: "bad request", schema: &Schema{Ref: "Missing"}, want: false},
		{name: "object on unresolved $ref", ex: map[string]any{"ok": true}, schema: &Schema{Ref: "Missing"}, want: true},
		{name: "int on integer", ex: 3, schema: &Schema{Type: "integer"}, want: true},
		{name: "int on number", ex: 3, schema: &Schema{Type: "number"}, want: true},
		{name: "int64 on integer", ex: int64(3), schema: &Schema{Type: "integer"}, want: true},
		{name: "float on number", ex: 1.5, schema: &Schema{Type: "number"}, want: true},
		{name: "float on integer", ex: 1.5, schema: &Schema{Type: "integer"}, want: false},
		{name: "number on string", ex: 3, schema: &Schema{Type: "string"}, want: false},
		{name: "string on integer", ex: "3", schema: &Schema{Type: "integer"}, want: false},
		{name: "bool on boolean", ex: true, schema: &Schema{Type: "boolean"}, want: true},
		{name: "bool on object", ex: false, schema: &Schema{Type: "object"}, want: false},
		{name: "bool on string", ex: true, schema: &Schema{Type: "string"}, want: false},
		{name: "object on object", ex: map[string]any{"isbn": "1", "title": "Go"}, schema: book, schemas: schemas, want: true},
		{name: "partial object", ex: map[string]any{"title": "Go"}, schema: book, schemas: schemas, want: false},
		{name: "object on array", ex: map[string]any{"isbn": "1"}, schema: &Schema{Type: "array", Items: &Schema{Type: "string"}}, want: false},
		{name: "array on array", ex: []any{"a", "b"}, schema: &Schema{Type: "array", Items: &Schema{Type: "string"}}, want: true},
		{name: "array of ints on integer items", ex: []any{1, 2}, schema: &Schema{Type: "array", Items: &Schema{Type: "integer"}}, want: true},
		{name: "array of strings on integer items", ex: []any{"1"}, schema: &Schema{Type: "array", Items: &Schema{Type: "integer"}}, want: false},
		{name: "array on object", ex: []any{"a"}, schema: &Schema{Type: "object"}, want: false},
		{name: "array on string", ex: []any{"a"}, schema: &Schema{Type: "string"}, want: false},
		{name: "string on array", ex: "a", schema: &Schema{Type: "array", Items: &Schema{Type: "string"}}, want: false},
		{name: "unconstrained schema keeps string", ex: "x", schema: &Schema{}, want: true},
		{name: "unconstrained schema keeps object", ex: map[string]any{"a": 1}, schema: &Schema{}, want: true},
		{name: "mixed values on unconstrained additional", ex: map[string]any{"error": "rate limit exceeded", "code": 429}, schema: &Schema{Type: "object", Additional: &Schema{}}, want: true},
		{name: "null on unconstrained additional", ex: map[string]any{"data": nil}, schema: &Schema{Type: "object", Additional: &Schema{}}, want: true},
		{name: "null on nullable string property", ex: map[string]any{"name": nil}, schema: &Schema{Type: "object", Properties: []Prop{{Name: "name", Schema: &Schema{Type: "string", Nullable: true}}}}, want: true},
		{name: "null on non-nullable string additional", ex: map[string]any{"data": nil}, schema: &Schema{Type: "object", Additional: &Schema{Type: "string"}}, want: false},
		{name: "null on $ref to nullable component", ex: map[string]any{"data": nil, "name": "x"}, schema: &Schema{Type: "object", Additional: &Schema{Ref: "Value"}}, schemas: map[string]*Schema{"Value": {Nullable: true}}, want: true},
		{name: "null on $ref to non-nullable component", ex: map[string]any{"data": nil}, schema: &Schema{Type: "object", Additional: &Schema{Ref: "Child"}}, schemas: map[string]*Schema{"Child": {Type: "object", Properties: []Prop{{Name: "x", Schema: &Schema{Type: "integer"}}}}}, want: false},
		{name: "null on use-site nullable $ref", ex: map[string]any{"data": nil}, schema: &Schema{Type: "object", Additional: &Schema{Ref: "Child", Nullable: true}}, schemas: map[string]*Schema{"Child": {Type: "object"}}, want: true},
		{name: "uint64 max on integer", ex: uint64(math.MaxUint64), schema: &Schema{Type: "integer"}, want: true},
		{name: "json.Number integer on integer", ex: json.Number("18446744073709551616"), schema: &Schema{Type: "integer"}, want: true},
		{name: "json.Number integer on number", ex: json.Number("18446744073709551616"), schema: &Schema{Type: "number"}, want: true},
		{name: "json.Number integer on string", ex: json.Number("18446744073709551616"), schema: &Schema{Type: "string"}, want: false},
		{name: "json.Number float on integer", ex: json.Number("1.5"), schema: &Schema{Type: "integer"}, want: false},
		{name: "json.Number float on number", ex: json.Number("1.5"), schema: &Schema{Type: "number"}, want: true},
		{name: "string on object additional", ex: map[string]any{"error": "x"}, schema: &Schema{Type: "object", Additional: &Schema{Type: "object"}}, want: false},
		{name: "string on string additional", ex: map[string]any{"error": "x"}, schema: &Schema{Type: "object", Additional: &Schema{Type: "string"}}, want: true},
		{name: "int on string additional", ex: map[string]any{"n": 1}, schema: &Schema{Type: "object", Additional: &Schema{Type: "string"}}, want: false},
		{name: "nested object on unconstrained additional", ex: map[string]any{"nested": map[string]any{"k": "v"}, "tags": []any{"a", 2}}, schema: &Schema{Type: "object", Additional: &Schema{}}, want: true},
		{name: "array items unconstrained any", ex: []any{"a", 2, true}, schema: &Schema{Type: "array", Items: &Schema{}}, want: true},
		{name: "array items object rejects string", ex: []any{"a"}, schema: &Schema{Type: "array", Items: &Schema{Type: "object"}}, want: false},
		{name: "properties imply object", ex: "x", schema: &Schema{Properties: []Prop{{Name: "a", Schema: &Schema{Type: "string"}}}}, want: false},
		{name: "items imply array", ex: "x", schema: &Schema{Items: &Schema{Type: "string"}}, want: false},
		{name: "cyclic $ref string", ex: "x", schema: &Schema{Ref: "Loop"}, schemas: map[string]*Schema{"Loop": {Ref: "Loop"}}, want: false},
		{name: "property type mismatch", ex: map[string]any{"isbn": 1, "title": "Go"}, schema: book, schemas: schemas, want: false},
		{name: "float64 whole on integer", ex: float64(3), schema: &Schema{Type: "integer"}, want: true},
		{name: "float32 whole on integer", ex: float32(3), schema: &Schema{Type: "integer"}, want: true},
		{name: "NaN on integer", ex: math.NaN(), schema: &Schema{Type: "integer"}, want: false},
		{name: "+Inf on integer", ex: math.Inf(1), schema: &Schema{Type: "integer"}, want: false},
		{name: "-Inf on integer", ex: math.Inf(-1), schema: &Schema{Type: "integer"}, want: false},
		{name: "NaN on number", ex: math.NaN(), schema: &Schema{Type: "number"}, want: false},
		{name: "+Inf on number", ex: math.Inf(1), schema: &Schema{Type: "number"}, want: false},
		{name: "-Inf on number", ex: math.Inf(-1), schema: &Schema{Type: "number"}, want: false},
		{name: "float64 whole on integer property", ex: map[string]any{"isbn": "1", "title": "Go", "pages": float64(3)}, schema: book, schemas: schemas, want: true},
		{name: "float32 whole on integer property", ex: map[string]any{"isbn": "1", "title": "Go", "pages": float32(3)}, schema: book, schemas: schemas, want: true},
		{name: "fraction on integer property", ex: map[string]any{"isbn": "1", "title": "Go", "pages": 1.5}, schema: book, schemas: schemas, want: false},
		{name: "NaN on integer property", ex: map[string]any{"isbn": "1", "title": "Go", "pages": math.NaN()}, schema: book, schemas: schemas, want: false},
		{name: "+Inf on integer property", ex: map[string]any{"isbn": "1", "title": "Go", "pages": math.Inf(1)}, schema: book, schemas: schemas, want: false},
		{name: "-Inf on integer property", ex: map[string]any{"isbn": "1", "title": "Go", "pages": math.Inf(-1)}, schema: book, schemas: schemas, want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tt.want, exampleMatches(tt.ex, tt.schema, tt.schemas))
		})
	}
}

func TestExampleMatchesRecursiveSchema(t *testing.T) {
	t.Parallel()
	node := &Schema{
		Type: "object",
		Properties: []Prop{
			{Name: "value", Schema: &Schema{Type: "integer"}},
			{Name: "next", Schema: &Schema{Ref: "Node"}},
		},
		Required: []string{"value"},
	}
	schemas := map[string]*Schema{"Node": node}
	ref := &Schema{Ref: "Node"}

	valid := map[string]any{
		"value": 1,
		"next": map[string]any{
			"value": 2,
			"next": map[string]any{
				"value": 3,
			},
		},
	}
	require.True(t, exampleMatches(valid, ref, schemas))

	invalidNestedType := map[string]any{
		"value": 1,
		"next": map[string]any{
			"value": "bad",
		},
	}
	require.False(t, exampleMatches(invalidNestedType, ref, schemas))

	missingNestedRequired := map[string]any{
		"value": 1,
		"next": map[string]any{
			"next": map[string]any{"value": 3},
		},
	}
	require.False(t, exampleMatches(missingNestedRequired, ref, schemas))

	// Each object level increments match depth by one. Nesting past
	// maxExampleMatchDepth must fail closed: both an incompatible deep
	// leaf and a fully valid deep tree are rejected rather than accepted
	// without checking the nested value.
	deep := func(levels int, leafValue any) map[string]any {
		n := map[string]any{"value": leafValue}
		for i := 1; i < levels; i++ {
			n = map[string]any{"value": 1, "next": n}
		}
		return n
	}
	overLimit := maxExampleMatchDepth + 1
	require.False(t, exampleMatches(deep(overLimit, "bad"), ref, schemas))
	require.False(t, exampleMatches(deep(overLimit, 1), ref, schemas))
}

func TestMergeBodyRechecksExample(t *testing.T) {
	t.Parallel()
	book := &Schema{
		Type:     "object",
		Required: []string{"isbn", "title"},
		Properties: []Prop{
			{Name: "isbn", Schema: &Schema{Type: "string"}},
			{Name: "title", Schema: &Schema{Type: "string"}},
		},
	}
	schemas := map[string]*Schema{"Book": book}
	objEx := map[string]any{"isbn": "1", "title": "Go"}

	t.Run("different content types keep their own schema and example", func(t *testing.T) {
		t.Parallel()
		dst := &Body{ContentType: "text/plain", Schema: &Schema{Type: "string"}, Example: "bad request"}
		src := &Body{ContentType: "application/json", Schema: &Schema{Ref: "Book"}, Example: objEx}
		got := mergeBody(dst, src, schemas)
		require.Equal(t, "text/plain", got.ContentType)
		require.Equal(t, "string", got.Schema.Type)
		require.Equal(t, "bad request", got.Example)
		require.Len(t, got.Alternates, 1)
		require.Equal(t, "application/json", got.Alternates[0].ContentType)
		require.Equal(t, "Book", got.Alternates[0].Schema.Ref)
		require.Equal(t, objEx, got.Alternates[0].Example)
	})
	t.Run("object dst keeps json schema when merging a string alternate", func(t *testing.T) {
		t.Parallel()
		dst := &Body{ContentType: "application/json", Schema: &Schema{Ref: "Book"}}
		src := &Body{ContentType: "text/plain", Schema: &Schema{Type: "string"}, Example: "\n"}
		got := mergeBody(dst, src, schemas)
		require.Equal(t, "application/json", got.ContentType)
		require.Equal(t, "Book", got.Schema.Ref)
		require.Nil(t, got.Example)
		require.Len(t, got.Alternates, 1)
		require.Equal(t, "text/plain", got.Alternates[0].ContentType)
		require.Equal(t, "string", got.Alternates[0].Schema.Type)
		require.Equal(t, "\n", got.Alternates[0].Example)
	})
	t.Run("keeps matching string example", func(t *testing.T) {
		t.Parallel()
		dst := &Body{ContentType: "text/plain", Schema: &Schema{Type: "string"}, Example: "pong"}
		src := &Body{ContentType: "text/plain", Schema: &Schema{Type: "string"}}
		got := mergeBody(dst, src, schemas)
		require.Equal(t, "pong", got.Example)
	})
	t.Run("keeps matching object example", func(t *testing.T) {
		t.Parallel()
		dst := &Body{ContentType: "application/json", Schema: &Schema{Ref: "Book"}, Example: objEx}
		src := &Body{ContentType: "text/plain", Schema: &Schema{Type: "string"}, Example: "\n"}
		got := mergeBody(dst, src, schemas)
		require.Equal(t, objEx, got.Example)
	})
	t.Run("nil dst copies src then drops mismatch", func(t *testing.T) {
		t.Parallel()
		src := &Body{ContentType: "application/json", Schema: &Schema{Type: "object"}, Example: "bad request"}
		got := mergeBody(nil, src, schemas)
		require.NotNil(t, got)
		require.Equal(t, "object", got.Schema.Type)
		require.Nil(t, got.Example)
	})
}

func TestContinueCommittedBodyKeepsExistingType(t *testing.T) {
	t.Parallel()
	book := &Schema{Type: "object", Required: []string{"isbn"}}
	schemas := map[string]*Schema{"Book": book}
	objEx := map[string]any{"isbn": "1"}
	dst := &Body{ContentType: "application/json", Schema: &Schema{Ref: "Book"}, Example: objEx}
	src := &Body{ContentType: "text/plain", Schema: &Schema{Type: "string"}, Example: "ok"}
	got := continueCommittedBody(dst, src, schemas)
	require.Equal(t, "application/json", got.ContentType)
	require.Equal(t, "Book", got.Schema.Ref)
	require.Equal(t, objEx, got.Example)
	require.Empty(t, got.Alternates)
}

func TestContinueCommittedBodyUpdatesMatchingAlternate(t *testing.T) {
	t.Parallel()
	html := &Body{ContentType: "text/html", Schema: &Schema{Type: "string"}, Example: "<p>hello</p>"}
	html.Alternates = []*Body{{
		ContentType: "application/json",
		Schema:      &Schema{Ref: "Reply"},
	}}
	src := &Body{ContentType: "application/json", Schema: &Schema{Ref: "Reply"}}
	got := continueCommittedBody(html, src, nil)
	require.Equal(t, "text/html", got.ContentType)
	require.Equal(t, "string", got.Schema.Type)
	require.Len(t, got.Alternates, 1)
	require.Equal(t, "application/json", got.Alternates[0].ContentType)
	require.Equal(t, "Reply", got.Alternates[0].Schema.Ref)
}

func TestNegateNumericExample(t *testing.T) {
	t.Parallel()
	require.Equal(t, -1, negateNumericExample(1))
	require.Equal(t, int64(-2), negateNumericExample(int64(2)))
	require.Equal(t, -1.5, negateNumericExample(1.5))
	require.Equal(t, float32(-1.5), negateNumericExample(float32(1.5)))
	require.Nil(t, negateNumericExample("1"))
	require.Nil(t, negateNumericExample(true))
	require.Nil(t, negateNumericExample(nil))
}

func TestConstantValueBigUint(t *testing.T) {
	t.Parallel()
	require.Equal(t, int(math.MaxInt64), constantValue(constant.MakeInt64(math.MaxInt64)))
	require.Equal(t, uint64(math.MaxUint64), constantValue(constant.MakeUint64(math.MaxUint64)))
	require.Equal(t, uint64(1<<63), constantValue(constant.MakeUint64(1<<63)))
	tooBig := constant.BinaryOp(constant.MakeUint64(math.MaxUint64), token.ADD, constant.MakeInt64(1))
	require.Equal(t, json.Number("18446744073709551616"), constantValue(tooBig))
}

func TestTypedConstantValueFloat32(t *testing.T) {
	t.Parallel()
	v := constant.MakeFloat64(float64(float32(0.1)))
	got := typedConstantValue(v, types.Typ[types.Float32])
	require.Equal(t, float32(0.1), got)
	require.IsType(t, float32(0), got)

	named := types.NewNamed(types.NewTypeName(0, nil, "Ratio", nil), types.Typ[types.Float32], nil)
	got = typedConstantValue(v, named)
	require.Equal(t, float32(0.1), got)

	as64 := typedConstantValue(v, types.Typ[types.Float64])
	require.Equal(t, float64(float32(0.1)), as64)
}

func TestTypeAcceptsJSONNull(t *testing.T) {
	t.Parallel()
	require.False(t, typeAcceptsJSONNull(nil))
	require.True(t, typeAcceptsJSONNull(types.NewInterfaceType(nil, nil)))
	require.True(t, typeAcceptsJSONNull(types.NewPointer(types.Typ[types.String])))
	require.False(t, typeAcceptsJSONNull(types.Typ[types.String]))
	require.False(t, typeAcceptsJSONNull(types.NewSlice(types.Typ[types.String])))
	require.False(t, typeAcceptsJSONNull(types.NewMap(types.Typ[types.String], types.Typ[types.String])))

	namedPtr := types.NewNamed(types.NewTypeName(0, nil, "StrPtr", nil), types.NewPointer(types.Typ[types.String]), nil)
	require.True(t, typeAcceptsJSONNull(namedPtr))
	namedEmpty := types.NewNamed(types.NewTypeName(0, nil, "Any", nil), types.NewInterfaceType(nil, nil), nil)
	require.True(t, typeAcceptsJSONNull(namedEmpty))
	require.True(t, typeAcceptsJSONNull(types.NewPointer(namedEmpty)))
	require.True(t, typeAcceptsJSONNull(types.NewPointer(types.NewPointer(namedEmpty))))

	child := types.NewNamed(
		types.NewTypeName(0, nil, "Child", nil),
		types.NewStruct([]*types.Var{types.NewVar(0, nil, "X", types.Typ[types.Int])}, nil),
		nil,
	)
	require.False(t, typeAcceptsJSONNull(child))
	require.False(t, typeAcceptsJSONNull(types.NewPointer(child)))
	require.False(t, typeAcceptsJSONNull(types.NewPointer(types.NewPointer(child))))
	require.False(t, typeAcceptsJSONNull(types.NewPointer(types.NewPointer(types.NewPointer(child)))))

	namedSlice := types.NewNamed(types.NewTypeName(0, nil, "Ints", nil), types.NewSlice(types.Typ[types.Int]), nil)
	require.True(t, typeAcceptsJSONNull(types.NewPointer(namedSlice)))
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

func TestZeroJSONExampleBudget(t *testing.T) {
	t.Parallel()
	start := time.Now()
	v, ok := zeroJSONExample(types.NewArray(types.Typ[types.Int], 1<<30), "json")
	require.False(t, ok)
	require.Nil(t, v)
	require.Less(t, time.Since(start), 200*time.Millisecond)

	start = time.Now()
	v, ok = zeroJSONExample(types.NewArray(types.Typ[types.Int], 1<<20), "json")
	require.False(t, ok)
	require.Nil(t, v)
	require.Less(t, time.Since(start), 200*time.Millisecond)

	nested := types.NewArray(types.NewArray(types.NewArray(types.Typ[types.Int], 100), 100), 100)
	start = time.Now()
	v, ok = zeroJSONExample(nested, "json")
	require.False(t, ok)
	require.Nil(t, v)
	require.Less(t, time.Since(start), 200*time.Millisecond)

	small, ok := zeroJSONExample(types.NewArray(types.Typ[types.Int], 4), "json")
	require.True(t, ok)
	require.Equal(t, []any{0, 0, 0, 0}, small)

	// Array container costs one node, then each int costs one: [N]int is N+1.
	// Budget 1024 → [1023]int fits, [1024]int does not.
	atCap, ok := zeroJSONExample(types.NewArray(types.Typ[types.Int], 1023), "json")
	require.True(t, ok)
	require.Len(t, atCap, 1023)

	over, ok := zeroJSONExample(types.NewArray(types.Typ[types.Int], 1024), "json")
	require.False(t, ok)
	require.Nil(t, over)
}

func TestZeroJSONExampleContainerBudget(t *testing.T) {
	t.Parallel()
	empty := types.NewStruct(nil, nil)
	nested := types.NewArray(types.NewArray(types.NewArray(types.NewArray(empty, 16), 16), 16), 16)
	start := time.Now()
	v, ok := zeroJSONExample(nested, "json")
	require.False(t, ok)
	require.Nil(t, v)
	require.Less(t, time.Since(start), 200*time.Millisecond)

	small, ok := zeroJSONExample(types.NewArray(types.NewArray(empty, 2), 2), "json")
	require.True(t, ok)
	require.Equal(t, []any{
		[]any{map[string]any{}, map[string]any{}},
		[]any{map[string]any{}, map[string]any{}},
	}, small)
}

func TestZeroJSONExampleTimeTime(t *testing.T) {
	t.Parallel()
	pkg := types.NewPackage("time", "time")
	timeNamed := types.NewNamed(types.NewTypeName(0, pkg, "Time", nil), types.NewStruct(nil, nil), nil)
	v, ok := zeroJSONExample(timeNamed, "json")
	require.True(t, ok)
	require.Equal(t, "0001-01-01T00:00:00Z", v)

	dur := types.NewNamed(types.NewTypeName(0, pkg, "Duration", nil), types.Typ[types.Int64], nil)
	v, ok = zeroJSONExample(dur, "json")
	require.True(t, ok)
	require.Equal(t, 0, v)

	field := types.NewField(0, nil, "T", timeNamed, false)
	st := types.NewStruct([]*types.Var{field}, []string{`json:"t"`})
	v, ok = zeroJSONExample(st, "json")
	require.True(t, ok)
	require.Equal(t, map[string]any{"t": "0001-01-01T00:00:00Z"}, v)
}

func TestZeroStructExampleRequiredPointer(t *testing.T) {
	t.Parallel()
	pkg := types.NewPackage("p", "p")
	child := types.NewNamed(types.NewTypeName(0, pkg, "Child", nil), types.NewStruct([]*types.Var{
		types.NewField(0, nil, "X", types.Typ[types.Int], false),
	}, []string{`json:"x"`}), nil)
	st := types.NewStruct([]*types.Var{
		types.NewField(0, nil, "Child", types.NewPointer(child), false),
		types.NewField(0, nil, "Name", types.Typ[types.String], false),
	}, []string{`json:"child"`, `json:"name"`})
	v, ok := zeroJSONExample(st, "json")
	require.False(t, ok)
	require.Nil(t, v)

	omit := types.NewStruct([]*types.Var{
		types.NewField(0, nil, "Child", types.NewPointer(child), false),
		types.NewField(0, nil, "Name", types.Typ[types.String], false),
	}, []string{`json:"child,omitempty"`, `json:"name"`})
	v, ok = zeroJSONExample(omit, "json")
	require.True(t, ok)
	require.Equal(t, map[string]any{"name": ""}, v)
}

func TestZeroStructExampleFlattenEmbed(t *testing.T) {
	t.Parallel()
	inner := types.NewNamed(types.NewTypeName(0, nil, "R2Inner", nil), types.NewStruct([]*types.Var{
		types.NewField(0, nil, "X", types.Typ[types.Int], false),
		types.NewField(0, nil, "Y", types.Typ[types.String], false),
	}, []string{`json:"x"`, `json:"y"`}), nil)
	outer := types.NewStruct([]*types.Var{
		types.NewField(0, nil, "R2Inner", inner, true),
		types.NewField(0, nil, "Z", types.Typ[types.Bool], false),
	}, []string{"", `json:"z"`})
	v, ok := zeroJSONExample(outer, "json")
	require.True(t, ok)
	require.Equal(t, map[string]any{"x": 0, "y": "", "z": false}, v)

	tagged := types.NewStruct([]*types.Var{
		types.NewField(0, nil, "R2Inner", inner, true),
		types.NewField(0, nil, "Z", types.Typ[types.Bool], false),
	}, []string{`json:"inner"`, `json:"z"`})
	v, ok = zeroJSONExample(tagged, "json")
	require.True(t, ok)
	require.Equal(t, map[string]any{"inner": map[string]any{"x": 0, "y": ""}, "z": false}, v)

	// json:"TaggedInner" equals the Go field name but is still an explicit
	// name, so encoding/json nests rather than flattening.
	sameName := types.NewStruct([]*types.Var{
		types.NewField(0, nil, "TaggedInner", inner, true),
		types.NewField(0, nil, "Y", types.Typ[types.String], false),
	}, []string{`json:"TaggedInner"`, `json:"y"`})
	v, ok = zeroJSONExample(sameName, "json")
	require.True(t, ok)
	require.Equal(t, map[string]any{
		"TaggedInner": map[string]any{"x": 0, "y": ""},
		"y":           "",
	}, v)
}

func TestZeroStructExampleNilPtrDominance(t *testing.T) {
	t.Parallel()
	a := types.NewNamed(types.NewTypeName(0, nil, "A", nil), types.NewStruct([]*types.Var{
		types.NewField(0, nil, "X", types.Typ[types.Int], false),
	}, []string{""}), nil)
	b := types.NewNamed(types.NewTypeName(0, nil, "B", nil), types.NewStruct([]*types.Var{
		types.NewField(0, nil, "X", types.Typ[types.Int], false),
	}, []string{""}), nil)
	o := types.NewStruct([]*types.Var{
		types.NewField(0, nil, "A", types.NewPointer(a), true),
		types.NewField(0, nil, "B", b, true),
	}, []string{"", ""})
	v, ok := zeroJSONExample(o, "json")
	// Same-depth X from nil *A and value B is ambiguous; omit rather than
	// emitting {"X":0} from B alone.
	require.False(t, ok)
	require.Nil(t, v)
}

func TestZeroStructExampleNilRecursiveEmbed(t *testing.T) {
	t.Parallel()
	named := types.NewNamed(types.NewTypeName(0, nil, "Node", nil), nil, nil)
	st := types.NewStruct([]*types.Var{
		types.NewField(0, nil, "Node", types.NewPointer(named), true),
	}, []string{""})
	named.SetUnderlying(st)
	start := time.Now()
	v, ok := zeroJSONExample(named, "json")
	require.True(t, ok)
	require.Equal(t, map[string]any{}, v)
	require.Less(t, time.Since(start), 200*time.Millisecond)
}

func TestZeroStructExampleXMLNamedEmbedFlattens(t *testing.T) {
	t.Parallel()
	type Inner struct {
		X int `xml:"x,omitempty"`
	}
	type Outer struct {
		Inner `xml:"Inner"`
	}
	enc, err := xml.Marshal(Outer{})
	require.NoError(t, err)
	require.Equal(t, "<Outer></Outer>", string(enc))

	inner := types.NewNamed(types.NewTypeName(0, nil, "Inner", nil), types.NewStruct([]*types.Var{
		types.NewField(0, nil, "X", types.Typ[types.Int], false),
	}, []string{`xml:"x,omitempty"`}), nil)
	outer := types.NewStruct([]*types.Var{
		types.NewField(0, nil, "Inner", inner, true),
	}, []string{`xml:"Inner"`})
	v, ok := zeroJSONExample(outer, "xml")
	require.True(t, ok)
	require.Equal(t, map[string]any{}, v)

	// JSON control: json:"Inner" equals the Go field name but is still an
	// explicit name, so encoding/json nests rather than flattening.
	type JSONInner struct {
		X int `json:"x"`
	}
	type JSONOuter struct {
		JSONInner `json:"JSONInner"`
	}
	js, err := json.Marshal(JSONOuter{})
	require.NoError(t, err)
	require.JSONEq(t, `{"JSONInner":{"x":0}}`, string(js))

	jsonInner := types.NewNamed(types.NewTypeName(0, nil, "JSONInner", nil), types.NewStruct([]*types.Var{
		types.NewField(0, nil, "X", types.Typ[types.Int], false),
	}, []string{`json:"x"`}), nil)
	jsonOuter := types.NewStruct([]*types.Var{
		types.NewField(0, nil, "JSONInner", jsonInner, true),
	}, []string{`json:"JSONInner"`})
	v, ok = zeroJSONExample(jsonOuter, "json")
	require.True(t, ok)
	require.Equal(t, map[string]any{"JSONInner": map[string]any{"x": 0}}, v)
}

func TestZeroStructExampleXMLJSONRenameDoesNotBlockFlatten(t *testing.T) {
	t.Parallel()
	// Finding 1: Inner has only json:"renamed" (no xml tag). encoding/xml
	// of Outer{} is <Outer></Outer>, so the XML example flattens to {}
	// rather than {"renamed":{}}. Schema.go likewise uses only the xml tag
	// or the Go field name.
	type Inner struct {
		X int `xml:"x,omitempty"`
	}
	type Outer struct {
		Inner `json:"renamed"`
	}
	enc, err := xml.Marshal(Outer{})
	require.NoError(t, err)
	require.Equal(t, "<Outer></Outer>", string(enc))

	inner := types.NewNamed(types.NewTypeName(0, nil, "Inner", nil), types.NewStruct([]*types.Var{
		types.NewField(0, nil, "X", types.Typ[types.Int], false),
	}, []string{`xml:"x,omitempty"`}), nil)
	outer := types.NewStruct([]*types.Var{
		types.NewField(0, nil, "Inner", inner, true),
	}, []string{`json:"renamed"`})
	v, ok := zeroJSONExample(outer, "xml")
	require.True(t, ok)
	require.Equal(t, map[string]any{}, v)

	// Form uses the same flattening rule as XML: json:"renamed" must not
	// keep the embedding nested. Inner.X has only xml:",omitempty", so form
	// falls back to the Go field name with no options and emits X.
	v, ok = zeroJSONExample(outer, "form")
	require.True(t, ok)
	require.Equal(t, map[string]any{"X": 0}, v)

	// JSON control: json:"renamed" is an explicit name and stays nested.
	type JSONInner struct {
		X int `json:"x"`
	}
	type JSONOuter struct {
		JSONInner `json:"renamed"`
	}
	js, err := json.Marshal(JSONOuter{})
	require.NoError(t, err)
	require.JSONEq(t, `{"renamed":{"x":0}}`, string(js))
	jsonInner := types.NewNamed(types.NewTypeName(0, nil, "JSONInner", nil), types.NewStruct([]*types.Var{
		types.NewField(0, nil, "X", types.Typ[types.Int], false),
	}, []string{`json:"x"`}), nil)
	jsonOuter := types.NewStruct([]*types.Var{
		types.NewField(0, nil, "JSONInner", jsonInner, true),
	}, []string{`json:"renamed"`})
	v, ok = zeroJSONExample(jsonOuter, "json")
	require.True(t, ok)
	require.Equal(t, map[string]any{"renamed": map[string]any{"x": 0}}, v)

	// xml:"Inner" on Inner still flattens (existing rule).
	xmlNamed := types.NewStruct([]*types.Var{
		types.NewField(0, nil, "Inner", inner, true),
	}, []string{`xml:"Inner"`})
	v, ok = zeroJSONExample(xmlNamed, "xml")
	require.True(t, ok)
	require.Equal(t, map[string]any{}, v)
}

func TestZeroStructExampleXMLIgnoresJSONTags(t *testing.T) {
	t.Parallel()
	// A json-only rename/omitempty and json:"-" must not apply in XML or form.
	// encoding/xml of S{} is <S><Renamed>0</Renamed><Skip>0</Skip><Plain>0</Plain></S>.
	type S struct {
		Renamed int `json:"renamed,omitempty"`
		Skip    int `json:"-"`
		Plain   int
	}
	enc, err := xml.Marshal(S{})
	require.NoError(t, err)
	require.Equal(t, "<S><Renamed>0</Renamed><Skip>0</Skip><Plain>0</Plain></S>", string(enc))

	st := types.NewStruct([]*types.Var{
		types.NewField(0, nil, "Renamed", types.Typ[types.Int], false),
		types.NewField(0, nil, "Skip", types.Typ[types.Int], false),
		types.NewField(0, nil, "Plain", types.Typ[types.Int], false),
	}, []string{`json:"renamed,omitempty"`, `json:"-"`, ""})
	wantXML := map[string]any{"Renamed": 0, "Skip": 0, "Plain": 0}
	for _, mode := range []string{"xml", "form"} {
		v, ok := zeroJSONExample(st, mode)
		require.True(t, ok, mode)
		require.Equal(t, wantXML, v, mode)
	}

	// JSON control: omitempty drops Renamed, json:"-" drops Skip.
	js, err := json.Marshal(S{})
	require.NoError(t, err)
	require.JSONEq(t, `{"Plain":0}`, string(js))
	v, ok := zeroJSONExample(st, "json")
	require.True(t, ok)
	require.Equal(t, map[string]any{"Plain": 0}, v)

	// xml:"-" still skips in XML; json:"-" does not.
	xmlSkip := types.NewStruct([]*types.Var{
		types.NewField(0, nil, "Hidden", types.Typ[types.Int], false),
		types.NewField(0, nil, "Visible", types.Typ[types.Int], false),
	}, []string{`xml:"-"`, ""})
	v, ok = zeroJSONExample(xmlSkip, "xml")
	require.True(t, ok)
	require.Equal(t, map[string]any{"Visible": 0}, v)

	// Dominance: nil *Shallow's json:"x,omitempty" must not suppress Deep.X
	// xml:"x". encoding/xml of Outer{} is <Outer><x>0</x></Outer>.
	type Shallow struct {
		X int `json:"x,omitempty"`
	}
	type Deep struct {
		X int `xml:"x"`
	}
	type Mid struct {
		Deep
	}
	type Outer struct {
		*Shallow
		Mid
	}
	enc, err = xml.Marshal(Outer{})
	require.NoError(t, err)
	require.Equal(t, "<Outer><x>0</x></Outer>", string(enc))

	shallow := types.NewNamed(types.NewTypeName(0, nil, "Shallow", nil), types.NewStruct([]*types.Var{
		types.NewField(0, nil, "X", types.Typ[types.Int], false),
	}, []string{`json:"x,omitempty"`}), nil)
	deep := types.NewNamed(types.NewTypeName(0, nil, "Deep", nil), types.NewStruct([]*types.Var{
		types.NewField(0, nil, "X", types.Typ[types.Int], false),
	}, []string{`xml:"x"`}), nil)
	mid := types.NewNamed(types.NewTypeName(0, nil, "Mid", nil), types.NewStruct([]*types.Var{
		types.NewField(0, nil, "Deep", deep, true),
	}, []string{""}), nil)
	outer := types.NewStruct([]*types.Var{
		types.NewField(0, nil, "Shallow", types.NewPointer(shallow), true),
		types.NewField(0, nil, "Mid", mid, true),
	}, []string{"", ""})
	v, ok = zeroJSONExample(outer, "xml")
	require.True(t, ok)
	require.Equal(t, map[string]any{"x": 0}, v)

	// Form ignores xml:"x", so both fields are Go name X and the nil
	// *Shallow still dominates. A form:"x" on Deep is the form analogue.
	v, ok = zeroJSONExample(outer, "form")
	require.True(t, ok)
	require.Equal(t, map[string]any{}, v)

	deepForm := types.NewNamed(types.NewTypeName(0, nil, "DeepForm", nil), types.NewStruct([]*types.Var{
		types.NewField(0, nil, "X", types.Typ[types.Int], false),
	}, []string{`form:"x"`}), nil)
	midForm := types.NewNamed(types.NewTypeName(0, nil, "MidForm", nil), types.NewStruct([]*types.Var{
		types.NewField(0, nil, "DeepForm", deepForm, true),
	}, []string{""}), nil)
	outerForm := types.NewStruct([]*types.Var{
		types.NewField(0, nil, "Shallow", types.NewPointer(shallow), true),
		types.NewField(0, nil, "MidForm", midForm, true),
	}, []string{"", ""})
	v, ok = zeroJSONExample(outerForm, "form")
	require.True(t, ok)
	require.Equal(t, map[string]any{"x": 0}, v)

	// JSON control of the same Outer: json omitempty on Shallow.X still
	// dominates Deep.X once parseFieldTag maps xml:"x" to JSON name "x".
	v, ok = zeroJSONExample(outer, "json")
	require.True(t, ok)
	require.Equal(t, map[string]any{}, v)
}

func TestExampleFromStructLitXMLIgnoresJSONTags(t *testing.T) {
	t.Parallel()
	st := types.NewStruct([]*types.Var{
		types.NewField(0, nil, "Renamed", types.Typ[types.Int], false),
		types.NewField(0, nil, "Skip", types.Typ[types.Int], false),
		types.NewField(0, nil, "Plain", types.Typ[types.Int], false),
	}, []string{`json:"renamed,omitempty"`, `json:"-"`, ""})
	p := &Program{}
	empty := &ast.CompositeLit{}
	wantXML := map[string]any{"Renamed": 0, "Skip": 0, "Plain": 0}
	for _, mode := range []string{"xml", "form"} {
		v := p.exampleFromStructLitN(nil, empty, st, mode, newExampleBudget())
		require.Equal(t, wantXML, v, mode)
	}

	// S{Skip: 1} inside a composite literal still emits Skip in XML/form.
	keyed := &ast.CompositeLit{
		Elts: []ast.Expr{
			&ast.KeyValueExpr{
				Key:   ast.NewIdent("Skip"),
				Value: &ast.BasicLit{Kind: token.INT, Value: "1"},
			},
		},
	}
	wantKeyed := map[string]any{"Renamed": 0, "Skip": 1, "Plain": 0}
	for _, mode := range []string{"xml", "form"} {
		v := p.exampleFromStructLitN(nil, keyed, st, mode, newExampleBudget())
		require.Equal(t, wantKeyed, v, mode)
	}

	// JSON control: empty S{} omits renamed and Skip; keyed Skip is json:"-"
	// and is not written.
	v := p.exampleFromStructLitN(nil, empty, st, "json", newExampleBudget())
	require.Equal(t, map[string]any{"Plain": 0}, v)
	v = p.exampleFromStructLitN(nil, keyed, st, "json", newExampleBudget())
	require.Equal(t, map[string]any{"Plain": 0}, v)

	renamed := &ast.CompositeLit{
		Elts: []ast.Expr{
			&ast.KeyValueExpr{
				Key:   ast.NewIdent("Renamed"),
				Value: &ast.BasicLit{Kind: token.INT, Value: "5"},
			},
		},
	}
	v = p.exampleFromStructLitN(nil, renamed, st, "json", newExampleBudget())
	require.Equal(t, map[string]any{"renamed": 5, "Plain": 0}, v)
	v = p.exampleFromStructLitN(nil, renamed, st, "xml", newExampleBudget())
	require.Equal(t, map[string]any{"Renamed": 5, "Skip": 0, "Plain": 0}, v)

	// notePresentJSONNames: a present json:"-" field in XML records the Go
	// name at depth 0 so a flattened inner field cannot overwrite it.
	inner := types.NewNamed(types.NewTypeName(0, nil, "Inner", nil), types.NewStruct([]*types.Var{
		types.NewField(0, nil, "Skip", types.Typ[types.Int], false),
	}, []string{`xml:"Skip"`}), nil)
	outer := types.NewStruct([]*types.Var{
		types.NewField(0, nil, "Skip", types.Typ[types.Int], false),
		types.NewField(0, nil, "Inner", inner, true),
	}, []string{`json:"-"`, ""})
	out := map[string]any{"Skip": 5}
	ok := zeroFillMissingStructFields(outer, "xml", newExampleBudget(), out, map[string]bool{"Skip": true})
	require.True(t, ok)
	require.Equal(t, map[string]any{"Skip": 5}, out)
}

func TestNonJSONEmbedFlattens(t *testing.T) {
	t.Parallel()
	require.True(t, nonJSONEmbedFlattens(`json:"renamed"`, "Inner", "xml"))
	require.True(t, nonJSONEmbedFlattens("", "Inner", "xml"))
	require.True(t, nonJSONEmbedFlattens(`xml:",omitempty"`, "Inner", "xml"))
	require.True(t, nonJSONEmbedFlattens(`xml:"Inner"`, "Inner", "xml"))
	require.False(t, nonJSONEmbedFlattens(`xml:"renamed"`, "Inner", "xml"))
	require.True(t, nonJSONEmbedFlattens(`json:"renamed"`, "Inner", "form"))
	require.False(t, nonJSONEmbedFlattens(`form:"renamed"`, "Inner", "form"))
	require.True(t, jsonEmbedFlattens(`json:",omitempty"`, "json"))
	require.False(t, jsonEmbedFlattens(`json:"Inner"`, "json"))
	require.False(t, jsonEmbedFlattens(`json:"renamed"`, "json"))
}

func TestExampleFromStructLitFlattensPresentEmbed(t *testing.T) {
	t.Parallel()
	type Inner struct {
		X int `json:"x"`
		Y int `json:"y"`
	}
	type Outer struct {
		Inner
	}
	type POuter struct {
		*Inner
	}
	type Tagged struct {
		Inner `json:"Inner"`
	}
	type XMLOuter struct {
		Inner `xml:"Inner"`
	}
	type Shadow struct {
		Inner
		X int `json:"x"`
	}
	type A struct {
		X int `json:"x"`
	}
	type B struct {
		X int `json:"x"`
	}
	type Conflict struct {
		A
		B
	}

	enc, err := json.Marshal(Outer{Inner: Inner{X: 1}})
	require.NoError(t, err)
	require.JSONEq(t, `{"x":1,"y":0}`, string(enc))
	enc, err = json.Marshal(POuter{Inner: &Inner{X: 1}})
	require.NoError(t, err)
	require.JSONEq(t, `{"x":1,"y":0}`, string(enc))
	enc, err = json.Marshal(POuter{Inner: nil})
	require.NoError(t, err)
	require.JSONEq(t, `{}`, string(enc))
	enc, err = json.Marshal(Tagged{Inner: Inner{X: 1}})
	require.NoError(t, err)
	require.JSONEq(t, `{"Inner":{"x":1,"y":0}}`, string(enc))
	enc, err = json.Marshal(Shadow{Inner: Inner{X: 1}})
	require.NoError(t, err)
	require.JSONEq(t, `{"y":0,"x":0}`, string(enc))
	enc, err = json.Marshal(Conflict{A: A{X: 1}, B: B{X: 2}})
	require.NoError(t, err)
	require.JSONEq(t, `{}`, string(enc))
	xmlEnc, err := xml.Marshal(XMLOuter{Inner: Inner{X: 1}})
	require.NoError(t, err)
	require.Equal(t, "<XMLOuter><X>1</X><Y>0</Y></XMLOuter>", string(xmlEnc))

	inner := types.NewNamed(types.NewTypeName(0, nil, "Inner", nil), types.NewStruct([]*types.Var{
		types.NewField(0, nil, "X", types.Typ[types.Int], false),
		types.NewField(0, nil, "Y", types.Typ[types.Int], false),
	}, []string{`json:"x"`, `json:"y"`}), nil)
	innerLit := &ast.CompositeLit{
		Elts: []ast.Expr{
			&ast.KeyValueExpr{
				Key:   ast.NewIdent("X"),
				Value: &ast.BasicLit{Kind: token.INT, Value: "1"},
			},
		},
	}
	p := &Program{}

	outer := types.NewStruct([]*types.Var{
		types.NewField(0, nil, "Inner", inner, true),
	}, []string{""})
	outerLit := &ast.CompositeLit{
		Elts: []ast.Expr{
			&ast.KeyValueExpr{Key: ast.NewIdent("Inner"), Value: innerLit},
		},
	}
	v := p.exampleFromStructLitN(nil, outerLit, outer, "json", newExampleBudget())
	require.Equal(t, map[string]any{"x": 1, "y": 0}, v)

	ptrOuter := types.NewStruct([]*types.Var{
		types.NewField(0, nil, "Inner", types.NewPointer(inner), true),
	}, []string{""})
	ptrLit := &ast.CompositeLit{
		Elts: []ast.Expr{
			&ast.KeyValueExpr{
				Key:   ast.NewIdent("Inner"),
				Value: &ast.UnaryExpr{Op: token.AND, X: innerLit},
			},
		},
	}
	v = p.exampleFromStructLitN(nil, ptrLit, ptrOuter, "json", newExampleBudget())
	require.Equal(t, map[string]any{"x": 1, "y": 0}, v)

	nilLit := &ast.CompositeLit{
		Elts: []ast.Expr{
			&ast.KeyValueExpr{Key: ast.NewIdent("Inner"), Value: ast.NewIdent("nil")},
		},
	}
	v = p.exampleFromStructLitN(nil, nilLit, ptrOuter, "json", newExampleBudget())
	require.Equal(t, map[string]any{}, v)

	tagged := types.NewStruct([]*types.Var{
		types.NewField(0, nil, "Inner", inner, true),
	}, []string{`json:"Inner"`})
	v = p.exampleFromStructLitN(nil, outerLit, tagged, "json", newExampleBudget())
	nested, ok := v.(map[string]any)
	require.True(t, ok)
	require.Contains(t, nested, "Inner")
	require.NotContains(t, nested, "x")

	xmlOuter := types.NewStruct([]*types.Var{
		types.NewField(0, nil, "Inner", inner, true),
	}, []string{`xml:"Inner"`})
	v = p.exampleFromStructLitN(nil, outerLit, xmlOuter, "xml", newExampleBudget())
	require.Equal(t, map[string]any{"X": 1, "Y": 0}, v)
	v = p.exampleFromStructLitN(nil, outerLit, xmlOuter, "json", newExampleBudget())
	require.Equal(t, map[string]any{"x": 1, "y": 0}, v)
	v = p.exampleFromStructLitN(nil, outerLit, xmlOuter, "form", newExampleBudget())
	require.Equal(t, map[string]any{"X": 1, "Y": 0}, v)

	shadow := types.NewStruct([]*types.Var{
		types.NewField(0, nil, "Inner", inner, true),
		types.NewField(0, nil, "X", types.Typ[types.Int], false),
	}, []string{"", `json:"x"`})
	v = p.exampleFromStructLitN(nil, outerLit, shadow, "json", newExampleBudget())
	require.Equal(t, map[string]any{"x": 0, "y": 0}, v)

	a := types.NewNamed(types.NewTypeName(0, nil, "A", nil), types.NewStruct([]*types.Var{
		types.NewField(0, nil, "X", types.Typ[types.Int], false),
	}, []string{`json:"x"`}), nil)
	b := types.NewNamed(types.NewTypeName(0, nil, "B", nil), types.NewStruct([]*types.Var{
		types.NewField(0, nil, "X", types.Typ[types.Int], false),
	}, []string{`json:"x"`}), nil)
	conflict := types.NewStruct([]*types.Var{
		types.NewField(0, nil, "A", a, true),
		types.NewField(0, nil, "B", b, true),
	}, []string{"", ""})
	conflictLit := &ast.CompositeLit{
		Elts: []ast.Expr{
			&ast.KeyValueExpr{
				Key: ast.NewIdent("A"),
				Value: &ast.CompositeLit{
					Elts: []ast.Expr{
						&ast.KeyValueExpr{
							Key:   ast.NewIdent("X"),
							Value: &ast.BasicLit{Kind: token.INT, Value: "1"},
						},
					},
				},
			},
			&ast.KeyValueExpr{
				Key: ast.NewIdent("B"),
				Value: &ast.CompositeLit{
					Elts: []ast.Expr{
						&ast.KeyValueExpr{
							Key:   ast.NewIdent("X"),
							Value: &ast.BasicLit{Kind: token.INT, Value: "2"},
						},
					},
				},
			},
		},
	}
	v = p.exampleFromStructLitN(nil, conflictLit, conflict, "json", newExampleBudget())
	require.Nil(t, v)

	// notePresentJSONNames: a flattened present embedding records promoted
	// names at depth 1, not the type name at depth 0.
	out := map[string]any{"x": 1, "y": 0}
	ok = zeroFillMissingStructFields(shadow, "json", newExampleBudget(), out, map[string]bool{"Inner": true})
	require.True(t, ok)
	require.Equal(t, map[string]any{"x": 0, "y": 0}, out)
	require.NotContains(t, out, "Inner")

	namedPtr := types.NewStruct([]*types.Var{
		types.NewField(0, nil, "Child", types.NewPointer(inner), false),
	}, []string{`json:"child"`})
	namedPtrLit := &ast.CompositeLit{
		Elts: []ast.Expr{
			&ast.KeyValueExpr{
				Key:   ast.NewIdent("Child"),
				Value: &ast.UnaryExpr{Op: token.AND, X: innerLit},
			},
		},
	}
	v = p.exampleFromStructLitN(nil, namedPtrLit, namedPtr, "json", newExampleBudget())
	named, ok := v.(map[string]any)
	require.True(t, ok)
	require.Contains(t, named, "child")
	require.NotContains(t, named, "x")

	namedNil := &ast.CompositeLit{
		Elts: []ast.Expr{
			&ast.KeyValueExpr{Key: ast.NewIdent("Child"), Value: ast.NewIdent("nil")},
		},
	}
	v = p.exampleFromStructLitN(nil, namedNil, namedPtr, "json", newExampleBudget())
	if m, isMap := v.(map[string]any); isMap {
		require.NotContains(t, m, "x")
		require.NotContains(t, m, "y")
	}
}

func TestExampleFromStructLitOuterResolvesPromotedConflict(t *testing.T) {
	t.Parallel()
	type A struct {
		X int `json:"x"`
	}
	type B struct {
		X int `json:"x"`
	}
	type Outer struct {
		A
		B
		X int `json:"x"`
	}
	type OuterNoX struct {
		A
		B
	}
	type DA struct{ A }
	type DB struct{ B }
	type Outer2 struct {
		DA
		DB
		X int `json:"x"`
	}

	enc, err := json.Marshal(Outer{A: A{}, B: B{}, X: 3})
	require.NoError(t, err)
	require.JSONEq(t, `{"x":3}`, string(enc))
	enc, err = json.Marshal(Outer{A: A{}, B: B{}})
	require.NoError(t, err)
	require.JSONEq(t, `{"x":0}`, string(enc))
	enc, err = json.Marshal(OuterNoX{A: A{}, B: B{}})
	require.NoError(t, err)
	require.JSONEq(t, `{}`, string(enc))
	enc, err = json.Marshal(Outer2{DA: DA{}, DB: DB{}})
	require.NoError(t, err)
	require.JSONEq(t, `{"x":0}`, string(enc))

	a := types.NewNamed(types.NewTypeName(0, nil, "A", nil), types.NewStruct([]*types.Var{
		types.NewField(0, nil, "X", types.Typ[types.Int], false),
	}, []string{`json:"x"`}), nil)
	b := types.NewNamed(types.NewTypeName(0, nil, "B", nil), types.NewStruct([]*types.Var{
		types.NewField(0, nil, "X", types.Typ[types.Int], false),
	}, []string{`json:"x"`}), nil)
	outer := types.NewStruct([]*types.Var{
		types.NewField(0, nil, "A", a, true),
		types.NewField(0, nil, "B", b, true),
		types.NewField(0, nil, "X", types.Typ[types.Int], false),
	}, []string{"", "", `json:"x"`})
	conflict := types.NewStruct([]*types.Var{
		types.NewField(0, nil, "A", a, true),
		types.NewField(0, nil, "B", b, true),
	}, []string{"", ""})
	da := types.NewNamed(types.NewTypeName(0, nil, "DA", nil), types.NewStruct([]*types.Var{
		types.NewField(0, nil, "A", a, true),
	}, []string{""}), nil)
	db := types.NewNamed(types.NewTypeName(0, nil, "DB", nil), types.NewStruct([]*types.Var{
		types.NewField(0, nil, "B", b, true),
	}, []string{""}), nil)
	outer2 := types.NewStruct([]*types.Var{
		types.NewField(0, nil, "DA", da, true),
		types.NewField(0, nil, "DB", db, true),
		types.NewField(0, nil, "X", types.Typ[types.Int], false),
	}, []string{"", "", `json:"x"`})

	aEmpty := &ast.CompositeLit{}
	bEmpty := &ast.CompositeLit{}
	p := &Program{}

	unresolved := &ast.CompositeLit{
		Elts: []ast.Expr{
			&ast.KeyValueExpr{Key: ast.NewIdent("A"), Value: ast.NewIdent("a")},
			&ast.KeyValueExpr{Key: ast.NewIdent("B"), Value: ast.NewIdent("b")},
			&ast.KeyValueExpr{Key: ast.NewIdent("X"), Value: &ast.BasicLit{Kind: token.INT, Value: "3"}},
		},
	}
	v := p.exampleFromStructLitN(nil, unresolved, outer, "json", newExampleBudget())
	require.Equal(t, map[string]any{"x": 3}, v)

	unresolvedXFirst := &ast.CompositeLit{
		Elts: []ast.Expr{
			&ast.KeyValueExpr{Key: ast.NewIdent("X"), Value: &ast.BasicLit{Kind: token.INT, Value: "3"}},
			&ast.KeyValueExpr{Key: ast.NewIdent("A"), Value: ast.NewIdent("a")},
			&ast.KeyValueExpr{Key: ast.NewIdent("B"), Value: ast.NewIdent("b")},
		},
	}
	v = p.exampleFromStructLitN(nil, unresolvedXFirst, outer, "json", newExampleBudget())
	require.Equal(t, map[string]any{"x": 3}, v)

	unset := &ast.CompositeLit{
		Elts: []ast.Expr{
			&ast.KeyValueExpr{Key: ast.NewIdent("A"), Value: aEmpty},
			&ast.KeyValueExpr{Key: ast.NewIdent("B"), Value: bEmpty},
		},
	}
	v = p.exampleFromStructLitN(nil, unset, outer, "json", newExampleBudget())
	require.Equal(t, map[string]any{"x": 0}, v)

	v, ok := zeroJSONExample(outer, "json")
	require.True(t, ok)
	require.Equal(t, map[string]any{"x": 0}, v)

	conflictLit := &ast.CompositeLit{
		Elts: []ast.Expr{
			&ast.KeyValueExpr{Key: ast.NewIdent("A"), Value: aEmpty},
			&ast.KeyValueExpr{Key: ast.NewIdent("B"), Value: bEmpty},
		},
	}
	v = p.exampleFromStructLitN(nil, conflictLit, conflict, "json", newExampleBudget())
	require.Nil(t, v)

	daEmpty := &ast.CompositeLit{}
	dbEmpty := &ast.CompositeLit{}
	depth2 := &ast.CompositeLit{
		Elts: []ast.Expr{
			&ast.KeyValueExpr{Key: ast.NewIdent("DA"), Value: daEmpty},
			&ast.KeyValueExpr{Key: ast.NewIdent("DB"), Value: dbEmpty},
		},
	}
	v = p.exampleFromStructLitN(nil, depth2, outer2, "json", newExampleBudget())
	require.Equal(t, map[string]any{"x": 0}, v)

	out := map[string]any{}
	ok = zeroFillMissingStructFields(outer, "json", newExampleBudget(), out, map[string]bool{"A": true, "B": true})
	require.True(t, ok)
	require.Equal(t, map[string]any{"x": 0}, out)

	out = map[string]any{}
	ok = zeroFillMissingStructFields(conflict, "json", newExampleBudget(), out, map[string]bool{"A": true, "B": true})
	require.False(t, ok)
}

func TestExampleFromStructLitOmittedWinnerDeletesPromoted(t *testing.T) {
	t.Parallel()
	type IV struct {
		X int `json:"x,omitempty"`
		Y int `json:"y"`
	}
	type OV struct {
		IV
		X int `json:"x,omitempty"`
	}
	type IZ struct {
		X int `json:"x,omitzero"`
		Y int `json:"y"`
	}
	type OZ struct {
		IZ
		X int `json:"x,omitzero"`
	}
	type IX struct {
		X *int `json:"x,omitempty"`
		Y int  `json:"y"`
	}
	type OX struct {
		IX
		X *int `json:"x,omitempty"`
	}

	enc, err := json.Marshal(OV{IV: IV{X: 1, Y: 2}, X: 0})
	require.NoError(t, err)
	require.JSONEq(t, `{"y":2}`, string(enc))
	enc, err = json.Marshal(OV{X: 0, IV: IV{X: 1, Y: 2}})
	require.NoError(t, err)
	require.JSONEq(t, `{"y":2}`, string(enc))
	enc, err = json.Marshal(OV{IV: IV{X: 1, Y: 2}, X: 5})
	require.NoError(t, err)
	require.JSONEq(t, `{"x":5,"y":2}`, string(enc))
	enc, err = json.Marshal(OZ{IZ: IZ{X: 1, Y: 2}, X: 0})
	require.NoError(t, err)
	require.JSONEq(t, `{"y":2}`, string(enc))
	one := 1
	enc, err = json.Marshal(OX{IX: IX{X: &one, Y: 2}, X: nil})
	require.NoError(t, err)
	require.JSONEq(t, `{"y":2}`, string(enc))

	iv := types.NewNamed(types.NewTypeName(0, nil, "IV", nil), types.NewStruct([]*types.Var{
		types.NewField(0, nil, "X", types.Typ[types.Int], false),
		types.NewField(0, nil, "Y", types.Typ[types.Int], false),
	}, []string{`json:"x,omitempty"`, `json:"y"`}), nil)
	ov := types.NewStruct([]*types.Var{
		types.NewField(0, nil, "IV", iv, true),
		types.NewField(0, nil, "X", types.Typ[types.Int], false),
	}, []string{"", `json:"x,omitempty"`})
	iz := types.NewNamed(types.NewTypeName(0, nil, "IZ", nil), types.NewStruct([]*types.Var{
		types.NewField(0, nil, "X", types.Typ[types.Int], false),
		types.NewField(0, nil, "Y", types.Typ[types.Int], false),
	}, []string{`json:"x,omitzero"`, `json:"y"`}), nil)
	oz := types.NewStruct([]*types.Var{
		types.NewField(0, nil, "IZ", iz, true),
		types.NewField(0, nil, "X", types.Typ[types.Int], false),
	}, []string{"", `json:"x,omitzero"`})
	ix := types.NewNamed(types.NewTypeName(0, nil, "IX", nil), types.NewStruct([]*types.Var{
		types.NewField(0, nil, "X", types.NewPointer(types.Typ[types.Int]), false),
		types.NewField(0, nil, "Y", types.Typ[types.Int], false),
	}, []string{`json:"x,omitempty"`, `json:"y"`}), nil)
	ox := types.NewStruct([]*types.Var{
		types.NewField(0, nil, "IX", ix, true),
		types.NewField(0, nil, "X", types.NewPointer(types.Typ[types.Int]), false),
	}, []string{"", `json:"x,omitempty"`})

	ivLit := &ast.CompositeLit{
		Elts: []ast.Expr{
			&ast.KeyValueExpr{Key: ast.NewIdent("X"), Value: &ast.BasicLit{Kind: token.INT, Value: "1"}},
			&ast.KeyValueExpr{Key: ast.NewIdent("Y"), Value: &ast.BasicLit{Kind: token.INT, Value: "2"}},
		},
	}
	zero := &ast.BasicLit{Kind: token.INT, Value: "0"}
	p := &Program{}

	after := &ast.CompositeLit{
		Elts: []ast.Expr{
			&ast.KeyValueExpr{Key: ast.NewIdent("IV"), Value: ivLit},
			&ast.KeyValueExpr{Key: ast.NewIdent("X"), Value: zero},
		},
	}
	v := p.exampleFromStructLitN(nil, after, ov, "json", newExampleBudget())
	require.Equal(t, map[string]any{"y": 2}, v)

	before := &ast.CompositeLit{
		Elts: []ast.Expr{
			&ast.KeyValueExpr{Key: ast.NewIdent("X"), Value: zero},
			&ast.KeyValueExpr{Key: ast.NewIdent("IV"), Value: ivLit},
		},
	}
	v = p.exampleFromStructLitN(nil, before, ov, "json", newExampleBudget())
	require.Equal(t, map[string]any{"y": 2}, v)

	nonzero := &ast.CompositeLit{
		Elts: []ast.Expr{
			&ast.KeyValueExpr{Key: ast.NewIdent("IV"), Value: ivLit},
			&ast.KeyValueExpr{Key: ast.NewIdent("X"), Value: &ast.BasicLit{Kind: token.INT, Value: "5"}},
		},
	}
	v = p.exampleFromStructLitN(nil, nonzero, ov, "json", newExampleBudget())
	require.Equal(t, map[string]any{"x": 5, "y": 2}, v)

	izLit := &ast.CompositeLit{
		Elts: []ast.Expr{
			&ast.KeyValueExpr{Key: ast.NewIdent("X"), Value: &ast.BasicLit{Kind: token.INT, Value: "1"}},
			&ast.KeyValueExpr{Key: ast.NewIdent("Y"), Value: &ast.BasicLit{Kind: token.INT, Value: "2"}},
		},
	}
	ozAfter := &ast.CompositeLit{
		Elts: []ast.Expr{
			&ast.KeyValueExpr{Key: ast.NewIdent("IZ"), Value: izLit},
			&ast.KeyValueExpr{Key: ast.NewIdent("X"), Value: zero},
		},
	}
	v = p.exampleFromStructLitN(nil, ozAfter, oz, "json", newExampleBudget())
	require.Equal(t, map[string]any{"y": 2}, v)

	ozBefore := &ast.CompositeLit{
		Elts: []ast.Expr{
			&ast.KeyValueExpr{Key: ast.NewIdent("X"), Value: zero},
			&ast.KeyValueExpr{Key: ast.NewIdent("IZ"), Value: izLit},
		},
	}
	v = p.exampleFromStructLitN(nil, ozBefore, oz, "json", newExampleBudget())
	require.Equal(t, map[string]any{"y": 2}, v)

	ixLit := &ast.CompositeLit{
		Elts: []ast.Expr{
			&ast.KeyValueExpr{
				Key: ast.NewIdent("X"),
				Value: &ast.UnaryExpr{
					Op: token.AND,
					X:  ast.NewIdent("one"),
				},
			},
			&ast.KeyValueExpr{Key: ast.NewIdent("Y"), Value: &ast.BasicLit{Kind: token.INT, Value: "2"}},
		},
	}
	oxAfter := &ast.CompositeLit{
		Elts: []ast.Expr{
			&ast.KeyValueExpr{Key: ast.NewIdent("IX"), Value: ixLit},
			&ast.KeyValueExpr{Key: ast.NewIdent("X"), Value: ast.NewIdent("nil")},
		},
	}
	v = p.exampleFromStructLitN(nil, oxAfter, ox, "json", newExampleBudget())
	require.Equal(t, map[string]any{"y": 2}, v)

	oxBefore := &ast.CompositeLit{
		Elts: []ast.Expr{
			&ast.KeyValueExpr{Key: ast.NewIdent("X"), Value: ast.NewIdent("nil")},
			&ast.KeyValueExpr{Key: ast.NewIdent("IX"), Value: ixLit},
		},
	}
	v = p.exampleFromStructLitN(nil, oxBefore, ox, "json", newExampleBudget())
	require.Equal(t, map[string]any{"y": 2}, v)
}

func TestZeroStructExampleNilEmbedPtrShadowsDeeper(t *testing.T) {
	t.Parallel()
	type Deep struct {
		X int `json:"x"`
	}
	type A struct {
		Deep
	}
	type B struct {
		X int `json:"x"`
	}
	type Outer struct {
		A
		*B
	}
	type OuterRev struct {
		*B
		A
	}

	enc, err := json.Marshal([1]Outer{})
	require.NoError(t, err)
	require.JSONEq(t, `[{}]`, string(enc))
	enc, err = json.Marshal(map[string]any{"o": Outer{}})
	require.NoError(t, err)
	require.JSONEq(t, `{"o":{}}`, string(enc))
	enc, err = json.Marshal([1]OuterRev{})
	require.NoError(t, err)
	require.JSONEq(t, `[{}]`, string(enc))

	deep := types.NewNamed(types.NewTypeName(0, nil, "Deep", nil), types.NewStruct([]*types.Var{
		types.NewField(0, nil, "X", types.Typ[types.Int], false),
	}, []string{`json:"x"`}), nil)
	a := types.NewNamed(types.NewTypeName(0, nil, "A", nil), types.NewStruct([]*types.Var{
		types.NewField(0, nil, "Deep", deep, true),
	}, []string{""}), nil)
	b := types.NewNamed(types.NewTypeName(0, nil, "B", nil), types.NewStruct([]*types.Var{
		types.NewField(0, nil, "X", types.Typ[types.Int], false),
	}, []string{`json:"x"`}), nil)
	outer := types.NewStruct([]*types.Var{
		types.NewField(0, nil, "A", a, true),
		types.NewField(0, nil, "B", types.NewPointer(b), true),
	}, []string{"", ""})
	v, ok := zeroJSONExample(outer, "json")
	require.True(t, ok)
	require.Equal(t, map[string]any{}, v)

	arr, ok := zeroJSONExample(types.NewArray(types.NewNamed(types.NewTypeName(0, nil, "Outer", nil), outer, nil), 1), "json")
	require.True(t, ok)
	require.Equal(t, []any{map[string]any{}}, arr)

	rev := types.NewStruct([]*types.Var{
		types.NewField(0, nil, "B", types.NewPointer(b), true),
		types.NewField(0, nil, "A", a, true),
	}, []string{"", ""})
	v, ok = zeroJSONExample(rev, "json")
	require.True(t, ok)
	require.Equal(t, map[string]any{}, v)

	out := map[string]any{}
	ok = zeroFillMissingStructFields(outer, "json", newExampleBudget(), out, map[string]bool{})
	require.True(t, ok)
	require.Equal(t, map[string]any{}, out)

	// A composite-literal field whose JSON name is x is recorded at depth 0
	// by notePresentJSONNames, so the nil *B at depth 1 does not delete it.
	presentSt := types.NewStruct([]*types.Var{
		types.NewField(0, nil, "Y", types.Typ[types.Int], false),
		types.NewField(0, nil, "A", a, true),
		types.NewField(0, nil, "B", types.NewPointer(b), true),
	}, []string{`json:"x"`, "", ""})
	out = map[string]any{"x": 5}
	ok = zeroFillMissingStructFields(presentSt, "json", newExampleBudget(), out, map[string]bool{"Y": true})
	require.True(t, ok)
	require.Equal(t, map[string]any{"x": 5}, out)
}

func TestZeroStructExampleOmittedNamedFieldDominance(t *testing.T) {
	t.Parallel()
	type Shallow struct {
		X int `json:"x,omitempty"`
	}
	type ShallowOZ struct {
		X int `json:"x,omitzero"`
	}
	type Deep struct {
		X int `json:"x"`
	}
	type Mid struct {
		Deep
	}
	type Outer struct {
		*Shallow
		Mid
	}
	type OuterRev struct {
		Mid
		*Shallow
	}
	type OuterVal struct {
		Shallow
		Mid
	}
	type OuterOZ struct {
		*ShallowOZ
		Mid
	}
	type OuterOZRev struct {
		Mid
		*ShallowOZ
	}

	for _, v := range []any{[1]Outer{}, [1]OuterRev{}, [1]OuterVal{}, [1]OuterOZ{}, [1]OuterOZRev{}} {
		enc, err := json.Marshal(v)
		require.NoError(t, err)
		require.JSONEq(t, `[{}]`, string(enc), "%T", v)
	}
	enc, err := json.Marshal(map[string]any{"o": Outer{}})
	require.NoError(t, err)
	require.JSONEq(t, `{"o":{}}`, string(enc))

	deep := types.NewNamed(types.NewTypeName(0, nil, "Deep", nil), types.NewStruct([]*types.Var{
		types.NewField(0, nil, "X", types.Typ[types.Int], false),
	}, []string{`json:"x"`}), nil)
	mid := types.NewNamed(types.NewTypeName(0, nil, "Mid", nil), types.NewStruct([]*types.Var{
		types.NewField(0, nil, "Deep", deep, true),
	}, []string{""}), nil)
	shallow := types.NewNamed(types.NewTypeName(0, nil, "Shallow", nil), types.NewStruct([]*types.Var{
		types.NewField(0, nil, "X", types.Typ[types.Int], false),
	}, []string{`json:"x,omitempty"`}), nil)
	shallowOZ := types.NewNamed(types.NewTypeName(0, nil, "ShallowOZ", nil), types.NewStruct([]*types.Var{
		types.NewField(0, nil, "X", types.Typ[types.Int], false),
	}, []string{`json:"x,omitzero"`}), nil)

	assertEmpty := func(st *types.Struct) {
		t.Helper()
		v, ok := zeroJSONExample(st, "json")
		require.True(t, ok)
		require.Equal(t, map[string]any{}, v)
		arr, ok := zeroJSONExample(types.NewArray(types.NewNamed(types.NewTypeName(0, nil, "O", nil), st, nil), 1), "json")
		require.True(t, ok)
		require.Equal(t, []any{map[string]any{}}, arr)
	}

	outer := types.NewStruct([]*types.Var{
		types.NewField(0, nil, "Shallow", types.NewPointer(shallow), true),
		types.NewField(0, nil, "Mid", mid, true),
	}, []string{"", ""})
	assertEmpty(outer)

	rev := types.NewStruct([]*types.Var{
		types.NewField(0, nil, "Mid", mid, true),
		types.NewField(0, nil, "Shallow", types.NewPointer(shallow), true),
	}, []string{"", ""})
	assertEmpty(rev)

	val := types.NewStruct([]*types.Var{
		types.NewField(0, nil, "Shallow", shallow, true),
		types.NewField(0, nil, "Mid", mid, true),
	}, []string{"", ""})
	assertEmpty(val)

	oz := types.NewStruct([]*types.Var{
		types.NewField(0, nil, "ShallowOZ", types.NewPointer(shallowOZ), true),
		types.NewField(0, nil, "Mid", mid, true),
	}, []string{"", ""})
	assertEmpty(oz)

	ozRev := types.NewStruct([]*types.Var{
		types.NewField(0, nil, "Mid", mid, true),
		types.NewField(0, nil, "ShallowOZ", types.NewPointer(shallowOZ), true),
	}, []string{"", ""})
	assertEmpty(ozRev)

	// json:"-" is ignored entirely and does not dominate Deep.X.
	type Dash struct {
		X int `json:"-"`
	}
	type OuterDash struct {
		Dash
		Mid
	}
	enc, err = json.Marshal(OuterDash{})
	require.NoError(t, err)
	require.JSONEq(t, `{"x":0}`, string(enc))
	dash := types.NewNamed(types.NewTypeName(0, nil, "Dash", nil), types.NewStruct([]*types.Var{
		types.NewField(0, nil, "X", types.Typ[types.Int], false),
	}, []string{`json:"-"`}), nil)
	dashOuter := types.NewStruct([]*types.Var{
		types.NewField(0, nil, "Dash", dash, true),
		types.NewField(0, nil, "Mid", mid, true),
	}, []string{"", ""})
	v, ok := zeroJSONExample(dashOuter, "json")
	require.True(t, ok)
	require.Equal(t, map[string]any{"x": 0}, v)

	// Unexported embedded Shallow still promotes X, so omitempty dominates.
	type unexportedShallow struct {
		X int `json:"x,omitempty"`
	}
	type OuterUnexported struct {
		unexportedShallow
		Mid
	}
	enc, err = json.Marshal(OuterUnexported{})
	require.NoError(t, err)
	require.JSONEq(t, `{}`, string(enc))
	unexp := types.NewNamed(types.NewTypeName(0, nil, "unexportedShallow", nil), types.NewStruct([]*types.Var{
		types.NewField(0, nil, "X", types.Typ[types.Int], false),
	}, []string{`json:"x,omitempty"`}), nil)
	unexpOuter := types.NewStruct([]*types.Var{
		types.NewField(0, nil, "unexportedShallow", unexp, true),
		types.NewField(0, nil, "Mid", mid, true),
	}, []string{"", ""})
	v, ok = zeroJSONExample(unexpOuter, "json")
	require.True(t, ok)
	require.Equal(t, map[string]any{}, v)

	// A flattening nil embedded pointer tagged omitempty has no JSON name
	// of its own; inner fields still dominate.
	type InnerX struct {
		X int `json:"x"`
	}
	type OuterNilOmit struct {
		*InnerX `json:",omitempty"`
		Mid
	}
	enc, err = json.Marshal(OuterNilOmit{})
	require.NoError(t, err)
	require.JSONEq(t, `{}`, string(enc))
	innerX := types.NewNamed(types.NewTypeName(0, nil, "InnerX", nil), types.NewStruct([]*types.Var{
		types.NewField(0, nil, "X", types.Typ[types.Int], false),
	}, []string{`json:"x"`}), nil)
	nilOmit := types.NewStruct([]*types.Var{
		types.NewField(0, nil, "InnerX", types.NewPointer(innerX), true),
		types.NewField(0, nil, "Mid", mid, true),
	}, []string{`json:",omitempty"`, ""})
	v, ok = zeroJSONExample(nilOmit, "json")
	require.True(t, ok)
	require.Equal(t, map[string]any{}, v)

	// Same-depth omitempty vs required still omits the example (ok == false).
	type A struct {
		X int `json:"x,omitempty"`
	}
	type B struct {
		X int `json:"x"`
	}
	type SameDepth struct {
		A
		B
	}
	enc, err = json.Marshal(SameDepth{})
	require.NoError(t, err)
	require.JSONEq(t, `{}`, string(enc))
	a := types.NewNamed(types.NewTypeName(0, nil, "A", nil), types.NewStruct([]*types.Var{
		types.NewField(0, nil, "X", types.Typ[types.Int], false),
	}, []string{`json:"x,omitempty"`}), nil)
	b := types.NewNamed(types.NewTypeName(0, nil, "B", nil), types.NewStruct([]*types.Var{
		types.NewField(0, nil, "X", types.Typ[types.Int], false),
	}, []string{`json:"x"`}), nil)
	same := types.NewStruct([]*types.Var{
		types.NewField(0, nil, "A", a, true),
		types.NewField(0, nil, "B", b, true),
	}, []string{"", ""})
	v, ok = zeroJSONExample(same, "json")
	require.False(t, ok)
	require.Nil(t, v)

	// Present composite-literal names at depth 0 are not deleted by an
	// omitted shallower-than-deep field at depth 1.
	presentSt := types.NewStruct([]*types.Var{
		types.NewField(0, nil, "Y", types.Typ[types.Int], false),
		types.NewField(0, nil, "Shallow", types.NewPointer(shallow), true),
		types.NewField(0, nil, "Mid", mid, true),
	}, []string{`json:"x"`, "", ""})
	out := map[string]any{"x": 5}
	ok = zeroFillMissingStructFields(presentSt, "json", newExampleBudget(), out, map[string]bool{"Y": true})
	require.True(t, ok)
	require.Equal(t, map[string]any{"x": 5}, out)
}

func TestZeroFillMissingOmitemptyStructAndArray(t *testing.T) {
	t.Parallel()
	inner := types.NewNamed(types.NewTypeName(0, nil, "InnerS", nil), types.NewStruct([]*types.Var{
		types.NewField(0, nil, "X", types.Typ[types.Int], false),
	}, []string{`json:"x"`}), nil)
	foo := types.NewStruct([]*types.Var{
		types.NewField(0, nil, "S", inner, false),
	}, []string{`json:"s,omitempty"`})
	out := map[string]any{}
	ok := zeroFillMissingStructFields(foo, "json", newExampleBudget(), out, map[string]bool{})
	require.True(t, ok)
	require.Equal(t, map[string]any{"s": map[string]any{"x": 0}}, out)

	arr := types.NewStruct([]*types.Var{
		types.NewField(0, nil, "A", types.NewArray(types.Typ[types.Int], 1), false),
	}, []string{`json:"a,omitempty"`})
	out = map[string]any{}
	ok = zeroFillMissingStructFields(arr, "json", newExampleBudget(), out, map[string]bool{})
	require.True(t, ok)
	require.Equal(t, map[string]any{"a": []any{0}}, out)
}

func TestJSONOmitemptyOmitsZero(t *testing.T) {
	t.Parallel()
	require.True(t, jsonOmitemptyOmitsZero(types.Typ[types.Int]))
	require.True(t, jsonOmitemptyOmitsZero(types.Typ[types.String]))
	require.True(t, jsonOmitemptyOmitsZero(types.Typ[types.Bool]))
	require.True(t, jsonOmitemptyOmitsZero(types.Typ[types.Float64]))
	require.True(t, jsonOmitemptyOmitsZero(types.NewSlice(types.Typ[types.Int])))
	require.True(t, jsonOmitemptyOmitsZero(types.NewMap(types.Typ[types.String], types.Typ[types.Int])))
	require.True(t, jsonOmitemptyOmitsZero(types.NewPointer(types.Typ[types.Int])))
	require.True(t, jsonOmitemptyOmitsZero(types.NewInterfaceType(nil, nil)))
	require.True(t, jsonOmitemptyOmitsZero(types.NewArray(types.Typ[types.Int], 0)))
	require.False(t, jsonOmitemptyOmitsZero(types.NewArray(types.Typ[types.Int], 1)))
	require.False(t, jsonOmitemptyOmitsZero(types.NewStruct(nil, nil)))

	pkg := types.NewPackage("p", "p")
	namedArr := types.NewNamed(types.NewTypeName(0, pkg, "NamedArr", nil), types.NewArray(types.Typ[types.Int], 1), nil)
	require.False(t, jsonOmitemptyOmitsZero(namedArr))

	namedInt := types.NewNamed(types.NewTypeName(0, pkg, "NamedInt", nil), types.Typ[types.Int], nil)
	require.True(t, jsonOmitemptyOmitsZero(namedInt))

	st := types.NewStruct([]*types.Var{types.NewField(0, pkg, "X", types.Typ[types.Int], false)}, []string{`json:"x"`})
	namedSt := types.NewNamed(types.NewTypeName(0, pkg, "Child", nil), st, nil)
	require.False(t, jsonOmitemptyOmitsZero(namedSt))
	require.False(t, jsonOmitemptyOmitsZero(types.NewArray(namedSt, 1)))
}

func TestExplicitJSONOmitsInterfaceAndPointer(t *testing.T) {
	t.Parallel()
	iface := types.NewInterfaceType(nil, nil)
	empty := types.NewNamed(types.NewTypeName(0, nil, "Empty", nil), types.NewStruct(nil, nil), nil)
	ptr := types.NewPointer(empty)
	omit := jsonOpts{omitempty: true}

	require.False(t, jsonOmitemptyOmitsValue(0, iface))
	require.False(t, jsonOmitemptyOmitsValue(false, iface))
	require.False(t, jsonOmitemptyOmitsValue("", iface))
	require.False(t, jsonOmitemptyOmitsValue(map[string]any{}, ptr))
	require.True(t, jsonOmitemptyOmitsValue(0, types.Typ[types.Int]))
	require.True(t, jsonOmitemptyOmitsValue(false, types.Typ[types.Bool]))
	require.True(t, jsonOmitemptyOmitsValue("", types.Typ[types.String]))
	require.True(t, jsonOmitemptyOmitsValue([]any{}, types.NewSlice(types.Typ[types.String])))

	require.False(t, explicitJSONOmits(nil, nil, &ast.BasicLit{Kind: token.INT, Value: "0"}, 0, iface, omit))
	require.False(t, explicitJSONOmits(nil, nil, &ast.CompositeLit{}, map[string]any{}, ptr, omit))
	require.True(t, explicitJSONOmits(nil, nil, &ast.BasicLit{Kind: token.INT, Value: "0"}, 0, types.Typ[types.Int], omit))
}

func TestExplicitJSONOmitsOmitemptyAndOmitzeroOR(t *testing.T) {
	t.Parallel()
	slice := types.NewSlice(types.Typ[types.String])
	m := types.NewMap(types.Typ[types.String], types.Typ[types.Int])
	both := jsonOpts{omitempty: true, omitzero: true}
	emptySlice := &ast.CompositeLit{Type: &ast.ArrayType{Elt: ast.NewIdent("string")}}
	emptyMap := &ast.CompositeLit{Type: &ast.MapType{Key: ast.NewIdent("string"), Value: ast.NewIdent("int")}}

	require.True(t, explicitJSONOmits(nil, nil, emptySlice, []any{}, slice, both))
	require.False(t, explicitJSONOmits(nil, nil, emptySlice, []any{}, slice, jsonOpts{omitzero: true}))
	require.True(t, explicitJSONOmits(nil, nil, emptySlice, []any{}, slice, jsonOpts{omitempty: true}))
	require.True(t, explicitJSONOmits(nil, nil, emptyMap, map[string]any{}, m, both))
	require.False(t, explicitJSONOmits(nil, nil, emptyMap, map[string]any{}, m, jsonOpts{omitzero: true}))
}

func TestJSONExprIsZeroStructCollections(t *testing.T) {
	t.Parallel()
	child := types.NewStruct([]*types.Var{
		types.NewField(0, nil, "Xs", types.NewSlice(types.Typ[types.Int]), false),
	}, []string{`json:"xs"`})
	emptySlice := &ast.CompositeLit{Type: &ast.ArrayType{Elt: ast.NewIdent("int")}}
	require.False(t, jsonExprIsZero(nil, nil, &ast.CompositeLit{
		Elts: []ast.Expr{&ast.KeyValueExpr{Key: ast.NewIdent("Xs"), Value: emptySlice}},
	}, child))
	require.True(t, jsonExprIsZero(nil, nil, &ast.CompositeLit{
		Elts: []ast.Expr{&ast.KeyValueExpr{Key: ast.NewIdent("Xs"), Value: ast.NewIdent("nil")}},
	}, child))
	require.True(t, jsonExprIsZero(nil, nil, &ast.CompositeLit{}, child))

	childM := types.NewStruct([]*types.Var{
		types.NewField(0, nil, "M", types.NewMap(types.Typ[types.String], types.Typ[types.Int]), false),
	}, []string{`json:"m"`})
	emptyMap := &ast.CompositeLit{Type: &ast.MapType{Key: ast.NewIdent("string"), Value: ast.NewIdent("int")}}
	require.False(t, jsonExprIsZero(nil, nil, &ast.CompositeLit{
		Elts: []ast.Expr{&ast.KeyValueExpr{Key: ast.NewIdent("M"), Value: emptyMap}},
	}, childM))
	require.True(t, jsonExprIsZero(nil, nil, &ast.CompositeLit{
		Elts: []ast.Expr{&ast.KeyValueExpr{Key: ast.NewIdent("M"), Value: ast.NewIdent("nil")}},
	}, childM))

	inner := types.NewNamed(types.NewTypeName(0, nil, "Inner", nil), child, nil)
	nested := types.NewStruct([]*types.Var{
		types.NewField(0, nil, "Inner", inner, false),
	}, []string{`json:"inner"`})
	require.False(t, jsonExprIsZero(nil, nil, &ast.CompositeLit{
		Elts: []ast.Expr{&ast.KeyValueExpr{
			Key: ast.NewIdent("Inner"),
			Value: &ast.CompositeLit{
				Elts: []ast.Expr{&ast.KeyValueExpr{Key: ast.NewIdent("Xs"), Value: emptySlice}},
			},
		}},
	}, nested))
	require.True(t, jsonExprIsZero(nil, nil, &ast.CompositeLit{
		Elts: []ast.Expr{&ast.KeyValueExpr{Key: ast.NewIdent("Inner"), Value: &ast.CompositeLit{}}},
	}, nested))

	empty := types.NewNamed(types.NewTypeName(0, nil, "Empty", nil), types.NewStruct(nil, nil), nil)
	childP := types.NewStruct([]*types.Var{
		types.NewField(0, nil, "P", types.NewPointer(empty), false),
	}, []string{`json:"p"`})
	require.False(t, jsonExprIsZero(nil, nil, &ast.CompositeLit{
		Elts: []ast.Expr{&ast.KeyValueExpr{
			Key:   ast.NewIdent("P"),
			Value: &ast.UnaryExpr{Op: token.AND, X: &ast.CompositeLit{}},
		}},
	}, childP))
	require.True(t, jsonExprIsZero(nil, nil, &ast.CompositeLit{
		Elts: []ast.Expr{&ast.KeyValueExpr{Key: ast.NewIdent("P"), Value: ast.NewIdent("nil")}},
	}, childP))

	childI := types.NewStruct([]*types.Var{
		types.NewField(0, nil, "I", types.NewInterfaceType(nil, nil), false),
	}, []string{`json:"i"`})
	require.False(t, jsonExprIsZero(nil, nil, &ast.CompositeLit{
		Elts: []ast.Expr{&ast.KeyValueExpr{Key: ast.NewIdent("I"), Value: &ast.BasicLit{Kind: token.INT, Value: "0"}}},
	}, childI))
	require.True(t, jsonExprIsZero(nil, nil, &ast.CompositeLit{
		Elts: []ast.Expr{&ast.KeyValueExpr{Key: ast.NewIdent("I"), Value: ast.NewIdent("nil")}},
	}, childI))

	childA := types.NewStruct([]*types.Var{
		types.NewField(0, nil, "A", types.NewArray(types.Typ[types.Int], 1), false),
	}, []string{`json:"a"`})
	require.True(t, jsonExprIsZero(nil, nil, &ast.CompositeLit{
		Elts: []ast.Expr{&ast.KeyValueExpr{Key: ast.NewIdent("A"), Value: &ast.CompositeLit{}}},
	}, childA))
	require.False(t, jsonExprIsZero(nil, nil, &ast.CompositeLit{
		Elts: []ast.Expr{&ast.KeyValueExpr{
			Key:   ast.NewIdent("A"),
			Value: &ast.CompositeLit{Elts: []ast.Expr{&ast.BasicLit{Kind: token.INT, Value: "1"}}},
		}},
	}, childA))

	timePkg := types.NewPackage("time", "time")
	timeNamed := types.NewNamed(types.NewTypeName(0, timePkg, "Time", nil), types.NewStruct(nil, nil), nil)
	childT := types.NewStruct([]*types.Var{
		types.NewField(0, nil, "T", timeNamed, false),
	}, []string{`json:"t"`})
	require.True(t, jsonExprIsZero(nil, nil, &ast.CompositeLit{
		Elts: []ast.Expr{&ast.KeyValueExpr{Key: ast.NewIdent("T"), Value: &ast.CompositeLit{}}},
	}, childT))
}

func TestExampleFromStructLitOmitemptyInterface(t *testing.T) {
	t.Parallel()
	type S struct {
		I any `json:"i,omitempty"`
		N int `json:"n"`
	}
	enc, err := json.Marshal(S{I: 0, N: 1})
	require.NoError(t, err)
	require.JSONEq(t, `{"i":0,"n":1}`, string(enc))
	enc, err = json.Marshal(S{I: nil, N: 1})
	require.NoError(t, err)
	require.JSONEq(t, `{"n":1}`, string(enc))
	enc, err = json.Marshal(struct {
		X int `json:"x,omitempty"`
		N int `json:"n"`
	}{X: 0, N: 1})
	require.NoError(t, err)
	require.JSONEq(t, `{"n":1}`, string(enc))

	iface := types.NewInterfaceType(nil, nil)
	st := types.NewStruct([]*types.Var{
		types.NewField(0, nil, "I", iface, false),
		types.NewField(0, nil, "N", types.Typ[types.Int], false),
	}, []string{`json:"i,omitempty"`, `json:"n"`})
	p := &Program{}
	v := p.exampleFromStructLitN(nil, &ast.CompositeLit{
		Elts: []ast.Expr{
			&ast.KeyValueExpr{Key: ast.NewIdent("I"), Value: &ast.BasicLit{Kind: token.INT, Value: "0"}},
			&ast.KeyValueExpr{Key: ast.NewIdent("N"), Value: &ast.BasicLit{Kind: token.INT, Value: "1"}},
		},
	}, st, "json", newExampleBudget())
	require.Equal(t, map[string]any{"i": 0, "n": 1}, v)

	v = p.exampleFromStructLitN(nil, &ast.CompositeLit{
		Elts: []ast.Expr{
			&ast.KeyValueExpr{Key: ast.NewIdent("I"), Value: ast.NewIdent("nil")},
			&ast.KeyValueExpr{Key: ast.NewIdent("N"), Value: &ast.BasicLit{Kind: token.INT, Value: "1"}},
		},
	}, st, "json", newExampleBudget())
	require.Equal(t, map[string]any{"n": 1}, v)

	scalar := types.NewStruct([]*types.Var{
		types.NewField(0, nil, "X", types.Typ[types.Int], false),
		types.NewField(0, nil, "N", types.Typ[types.Int], false),
	}, []string{`json:"x,omitempty"`, `json:"n"`})
	v = p.exampleFromStructLitN(nil, &ast.CompositeLit{
		Elts: []ast.Expr{
			&ast.KeyValueExpr{Key: ast.NewIdent("X"), Value: &ast.BasicLit{Kind: token.INT, Value: "0"}},
			&ast.KeyValueExpr{Key: ast.NewIdent("N"), Value: &ast.BasicLit{Kind: token.INT, Value: "1"}},
		},
	}, scalar, "json", newExampleBudget())
	require.Equal(t, map[string]any{"n": 1}, v)

	ptr := types.NewStruct([]*types.Var{
		types.NewField(0, nil, "P", types.NewPointer(types.Typ[types.Int]), false),
		types.NewField(0, nil, "N", types.Typ[types.Int], false),
	}, []string{`json:"p,omitempty"`, `json:"n"`})
	v = p.exampleFromStructLitN(nil, &ast.CompositeLit{
		Elts: []ast.Expr{
			&ast.KeyValueExpr{Key: ast.NewIdent("P"), Value: ast.NewIdent("nil")},
			&ast.KeyValueExpr{Key: ast.NewIdent("N"), Value: &ast.BasicLit{Kind: token.INT, Value: "1"}},
		},
	}, ptr, "json", newExampleBudget())
	require.Equal(t, map[string]any{"n": 1}, v)
}

func attachIsZeroMethod(named *types.Named, ptrRecv bool) {
	recv := types.Type(named)
	if ptrRecv {
		recv = types.NewPointer(named)
	}
	sig := types.NewSignatureType(
		types.NewVar(token.NoPos, named.Obj().Pkg(), "", recv),
		nil, nil, nil,
		types.NewTuple(types.NewVar(token.NoPos, nil, "", types.Typ[types.Bool])),
		false,
	)
	named.AddMethod(types.NewFunc(token.NoPos, named.Obj().Pkg(), "IsZero", sig))
}

func TestJSONFieldIsZeroCustomIsZeroer(t *testing.T) {
	t.Parallel()
	pkg := types.NewPackage("p", "p")
	st := types.NewStruct([]*types.Var{
		types.NewField(0, pkg, "Xs", types.NewSlice(types.Typ[types.Int]), false),
	}, []string{`json:"xs"`})
	emptySlice := &ast.CompositeLit{Type: &ast.ArrayType{Elt: ast.NewIdent("int")}}
	lit := &ast.CompositeLit{
		Elts: []ast.Expr{&ast.KeyValueExpr{Key: ast.NewIdent("Xs"), Value: emptySlice}},
	}

	valueRecv := types.NewNamed(types.NewTypeName(0, pkg, "ChildVal", nil), st, nil)
	require.False(t, jsonExprIsZero(nil, nil, lit, valueRecv))
	attachIsZeroMethod(valueRecv, false)
	require.True(t, jsonOmitZeroUsesCustomIsZero(valueRecv))
	require.True(t, jsonFieldIsZero(nil, nil, lit, map[string]any{"xs": []any{}}, valueRecv))

	ptrRecv := types.NewNamed(types.NewTypeName(0, pkg, "ChildPtr", nil), st, nil)
	attachIsZeroMethod(ptrRecv, true)
	require.True(t, jsonOmitZeroUsesCustomIsZero(ptrRecv))
	require.True(t, jsonOmitZeroUsesCustomIsZero(types.NewPointer(ptrRecv)))
	require.True(t, jsonFieldIsZero(nil, nil, lit, map[string]any{"xs": []any{}}, ptrRecv))
	require.True(t, jsonFieldIsZero(nil, nil, lit, map[string]any{"xs": []any{}}, types.NewPointer(ptrRecv)))

	wrong := types.NewNamed(types.NewTypeName(0, pkg, "WrongSig", nil), st, nil)
	wrongSig := types.NewSignatureType(
		types.NewVar(token.NoPos, pkg, "", wrong),
		nil, nil, nil,
		types.NewTuple(types.NewVar(token.NoPos, nil, "", types.Typ[types.Int])),
		false,
	)
	wrong.AddMethod(types.NewFunc(token.NoPos, pkg, "IsZero", wrongSig))
	require.False(t, jsonOmitZeroUsesCustomIsZero(wrong))

	flag := types.NewNamed(types.NewTypeName(0, pkg, "Flag", nil), types.Typ[types.Bool], nil)
	flagT := types.NewNamed(types.NewTypeName(0, pkg, "FlagT", nil), st, nil)
	flagSig := types.NewSignatureType(
		types.NewVar(token.NoPos, pkg, "", flagT),
		nil, nil, nil,
		types.NewTuple(types.NewVar(token.NoPos, nil, "", flag)),
		false,
	)
	flagT.AddMethod(types.NewFunc(token.NoPos, pkg, "IsZero", flagSig))
	require.False(t, jsonOmitZeroUsesCustomIsZero(flagT), "IsZero() Flag does not implement IsZero() bool")

	aliasBool := types.NewAlias(types.NewTypeName(0, pkg, "AliasBool", nil), types.Typ[types.Bool])
	aliasT := types.NewNamed(types.NewTypeName(0, pkg, "AliasT", nil), st, nil)
	aliasSig := types.NewSignatureType(
		types.NewVar(token.NoPos, pkg, "", aliasT),
		nil, nil, nil,
		types.NewTuple(types.NewVar(token.NoPos, nil, "", aliasBool)),
		false,
	)
	aliasT.AddMethod(types.NewFunc(token.NoPos, pkg, "IsZero", aliasSig))
	require.True(t, jsonOmitZeroUsesCustomIsZero(aliasT), "IsZero() AliasBool = bool still counts")

	iface := types.NewInterfaceType([]*types.Func{
		types.NewFunc(token.NoPos, nil, "IsZero", types.NewSignatureType(
			nil, nil, nil, nil,
			types.NewTuple(types.NewVar(token.NoPos, nil, "", types.Typ[types.Bool])),
			false,
		)),
	}, nil)
	iface.Complete()
	require.True(t, jsonOmitZeroUsesCustomIsZero(iface))
	require.False(t, jsonOmitZeroUsesCustomIsZero(types.NewInterfaceType(nil, nil)))
}

func TestJSONFieldIsZeroTimeTimeException(t *testing.T) {
	t.Parallel()
	timePkg := types.NewPackage("time", "time")
	timeNamed := types.NewNamed(types.NewTypeName(0, timePkg, "Time", nil), types.NewStruct(nil, nil), nil)
	attachIsZeroMethod(timeNamed, false)
	require.False(t, jsonOmitZeroUsesCustomIsZero(timeNamed))
	require.False(t, jsonOmitZeroUsesCustomIsZero(types.NewPointer(timeNamed)))
	require.True(t, jsonFieldIsZero(nil, nil, &ast.CompositeLit{}, "", timeNamed))
	// A time.Date call cannot be decided by the AST zero check, so omitzero
	// follows the unresolved-value policy and omits the field.
	require.True(t, jsonFieldIsZero(nil, nil, &ast.CallExpr{Fun: ast.NewIdent("Date")}, nil, timeNamed))
}

func TestJSONFieldIsZeroArray(t *testing.T) {
	t.Parallel()
	arr := types.NewArray(types.Typ[types.Int], 2)
	zeroLit := &ast.CompositeLit{}
	require.True(t, jsonFieldIsZero(nil, nil, zeroLit, []any{0, 0}, arr))
	nonzero := &ast.CompositeLit{Elts: []ast.Expr{
		&ast.BasicLit{Kind: token.INT, Value: "1"},
		&ast.BasicLit{Kind: token.INT, Value: "0"},
	}}
	require.False(t, jsonFieldIsZero(nil, nil, nonzero, []any{1, 0}, arr))

	pkg := types.NewPackage("p", "p")
	named := types.NewNamed(types.NewTypeName(0, pkg, "Arr", nil), arr, nil)
	require.True(t, jsonFieldIsZero(nil, nil, zeroLit, []any{0, 0}, named))
	require.False(t, jsonFieldIsZero(nil, nil, nonzero, []any{1, 0}, named))
}

func TestJSONExprIsZeroBlankAndUnexported(t *testing.T) {
	t.Parallel()
	blank := types.NewStruct([]*types.Var{
		types.NewField(0, nil, "X", types.Typ[types.Int], false),
		types.NewField(0, nil, "_", types.Typ[types.Int], false),
	}, []string{"", ""})
	require.True(t, jsonExprIsZero(nil, nil, &ast.CompositeLit{
		Elts: []ast.Expr{
			&ast.BasicLit{Kind: token.INT, Value: "0"},
			&ast.BasicLit{Kind: token.INT, Value: "1"},
		},
	}, blank))
	require.True(t, jsonExprIsZero(nil, nil, &ast.CompositeLit{
		Elts: []ast.Expr{
			&ast.KeyValueExpr{Key: ast.NewIdent("X"), Value: &ast.BasicLit{Kind: token.INT, Value: "0"}},
			&ast.KeyValueExpr{Key: ast.NewIdent("_"), Value: &ast.BasicLit{Kind: token.INT, Value: "1"}},
		},
	}, blank))

	unexported := types.NewStruct([]*types.Var{
		types.NewField(0, nil, "X", types.Typ[types.Int], false),
		types.NewField(0, nil, "y", types.Typ[types.Int], false),
	}, []string{"", ""})
	require.False(t, jsonExprIsZero(nil, nil, &ast.CompositeLit{
		Elts: []ast.Expr{
			&ast.KeyValueExpr{Key: ast.NewIdent("X"), Value: &ast.BasicLit{Kind: token.INT, Value: "0"}},
			&ast.KeyValueExpr{Key: ast.NewIdent("y"), Value: &ast.BasicLit{Kind: token.INT, Value: "1"}},
		},
	}, unexported))
}

func TestJSONExprIsZeroUnknownMembers(t *testing.T) {
	t.Parallel()
	empty := types.NewNamed(types.NewTypeName(0, nil, "Empty", nil), types.NewStruct(nil, nil), nil)
	childP := types.NewStruct([]*types.Var{
		types.NewField(0, nil, "P", types.NewPointer(empty), false),
		types.NewField(0, nil, "X", types.Typ[types.Int], false),
	}, []string{`json:"p"`, `json:"x"`})

	// Unresolved pointer member cannot be proven nil or non-nil: omitzero omits.
	require.True(t, jsonExprIsZero(nil, nil, &ast.CompositeLit{
		Elts: []ast.Expr{
			&ast.KeyValueExpr{Key: ast.NewIdent("P"), Value: ast.NewIdent("p")},
			&ast.KeyValueExpr{Key: ast.NewIdent("X"), Value: &ast.BasicLit{Kind: token.INT, Value: "0"}},
		},
	}, childP))
	require.True(t, jsonFieldIsZero(nil, nil, &ast.CompositeLit{
		Elts: []ast.Expr{
			&ast.KeyValueExpr{Key: ast.NewIdent("P"), Value: ast.NewIdent("p")},
			&ast.KeyValueExpr{Key: ast.NewIdent("X"), Value: &ast.BasicLit{Kind: token.INT, Value: "0"}},
		},
	}, nil, childP))

	// Proven non-nil pointer keeps the struct non-zero even with X==0.
	require.False(t, jsonExprIsZero(nil, nil, &ast.CompositeLit{
		Elts: []ast.Expr{
			&ast.KeyValueExpr{
				Key:   ast.NewIdent("P"),
				Value: &ast.UnaryExpr{Op: token.AND, X: &ast.CompositeLit{}},
			},
			&ast.KeyValueExpr{Key: ast.NewIdent("X"), Value: &ast.BasicLit{Kind: token.INT, Value: "0"}},
		},
	}, childP))
	require.False(t, jsonExprIsZero(nil, nil, &ast.CompositeLit{
		Elts: []ast.Expr{
			&ast.KeyValueExpr{
				Key:   ast.NewIdent("P"),
				Value: &ast.CallExpr{Fun: ast.NewIdent("new"), Args: []ast.Expr{ast.NewIdent("Empty")}},
			},
			&ast.KeyValueExpr{Key: ast.NewIdent("X"), Value: &ast.BasicLit{Kind: token.INT, Value: "0"}},
		},
	}, childP))

	// A proven non-zero sibling keeps the struct even if P is unresolved.
	require.False(t, jsonExprIsZero(nil, nil, &ast.CompositeLit{
		Elts: []ast.Expr{
			&ast.KeyValueExpr{Key: ast.NewIdent("P"), Value: ast.NewIdent("p")},
			&ast.KeyValueExpr{Key: ast.NewIdent("X"), Value: &ast.BasicLit{Kind: token.INT, Value: "1"}},
		},
	}, childP))

	childS := types.NewStruct([]*types.Var{
		types.NewField(0, nil, "Xs", types.NewSlice(types.Typ[types.Int]), false),
	}, []string{`json:"xs"`})
	require.True(t, jsonExprIsZero(nil, nil, &ast.CompositeLit{
		Elts: []ast.Expr{&ast.KeyValueExpr{Key: ast.NewIdent("Xs"), Value: ast.NewIdent("xs")}},
	}, childS))
	require.False(t, jsonExprIsZero(nil, nil, &ast.CompositeLit{
		Elts: []ast.Expr{&ast.KeyValueExpr{
			Key:   ast.NewIdent("Xs"),
			Value: &ast.CompositeLit{Type: &ast.ArrayType{Elt: ast.NewIdent("int")}},
		}},
	}, childS))

	childX := types.NewStruct([]*types.Var{
		types.NewField(0, nil, "X", types.Typ[types.Int], false),
	}, []string{`json:"x"`})
	// Unresolved scalar members follow the same unknown rule.
	require.True(t, jsonExprIsZero(nil, nil, &ast.CompositeLit{
		Elts: []ast.Expr{&ast.KeyValueExpr{Key: ast.NewIdent("X"), Value: ast.NewIdent("n")}},
	}, childX))
	require.False(t, jsonExprIsZero(nil, nil, &ast.CompositeLit{
		Elts: []ast.Expr{&ast.KeyValueExpr{Key: ast.NewIdent("X"), Value: &ast.BasicLit{Kind: token.INT, Value: "1"}}},
	}, childX))
}

func TestJSONTypeHasValueMarshaler(t *testing.T) {
	t.Parallel()
	pkg := types.NewPackage("p", "p")
	results := jsonByteSliceAndErrorResults()
	slice := types.NewSlice(types.Typ[types.Int])
	named := types.NewNamed(types.NewTypeName(0, pkg, "S", nil), slice, nil)
	require.False(t, jsonTypeHasValueMarshaler(named))

	sig := types.NewSignatureType(
		types.NewVar(token.NoPos, pkg, "", named),
		nil, nil, nil,
		types.NewTuple(
			types.NewVar(token.NoPos, nil, "", results[0]),
			types.NewVar(token.NoPos, nil, "", results[1]),
		),
		false,
	)
	named.AddMethod(types.NewFunc(token.NoPos, pkg, "MarshalJSON", sig))
	require.True(t, jsonTypeHasValueMarshaler(named))
	require.False(t, jsonTypeHasValueMarshaler(slice), "unnamed []int has no methods")

	ptrOnly := types.NewNamed(types.NewTypeName(0, pkg, "PtrS", nil), slice, nil)
	ptrSig := types.NewSignatureType(
		types.NewVar(token.NoPos, pkg, "", types.NewPointer(ptrOnly)),
		nil, nil, nil,
		types.NewTuple(
			types.NewVar(token.NoPos, nil, "", results[0]),
			types.NewVar(token.NoPos, nil, "", results[1]),
		),
		false,
	)
	ptrOnly.AddMethod(types.NewFunc(token.NoPos, pkg, "MarshalJSON", ptrSig))
	require.False(t, jsonTypeHasValueMarshaler(ptrOnly), "pointer-receiver MarshalJSON is not a value method")
	require.True(t, jsonMethodSetHasResults(types.NewPointer(ptrOnly), "MarshalJSON", results...))
}

func TestExampleFromStructLitPositionalUnexported(t *testing.T) {
	t.Parallel()
	type T struct {
		y    int
		Name string `json:"name,omitzero"`
	}
	enc, err := json.Marshal(T{1, ""})
	require.NoError(t, err)
	require.JSONEq(t, `{}`, string(enc))
	enc, err = json.Marshal(T{y: 1, Name: "x"})
	require.NoError(t, err)
	require.JSONEq(t, `{"name":"x"}`, string(enc))

	pkg := types.NewPackage("p", "p")
	st := types.NewStruct([]*types.Var{
		types.NewField(0, pkg, "y", types.Typ[types.Int], false),
		types.NewField(0, pkg, "Name", types.Typ[types.String], false),
	}, []string{"", `json:"name,omitzero"`})
	p := &Program{}
	v := p.exampleFromStructLitN(nil, &ast.CompositeLit{
		Elts: []ast.Expr{
			&ast.BasicLit{Kind: token.INT, Value: "1"},
			&ast.BasicLit{Kind: token.STRING, Value: `""`},
		},
	}, st, "json", newExampleBudget())
	require.Equal(t, map[string]any{}, v)

	v = p.exampleFromStructLitN(nil, &ast.CompositeLit{
		Elts: []ast.Expr{
			&ast.KeyValueExpr{Key: ast.NewIdent("y"), Value: &ast.BasicLit{Kind: token.INT, Value: "1"}},
			&ast.KeyValueExpr{Key: ast.NewIdent("Name"), Value: &ast.BasicLit{Kind: token.STRING, Value: `"x"`}},
		},
	}, st, "json", newExampleBudget())
	require.Equal(t, map[string]any{"name": "x"}, v)
}

func TestExampleFromStructLitUnexportedKeyedNotEmitted(t *testing.T) {
	t.Parallel()
	type childUnexported struct {
		X int `json:"x"`
		y int
	}
	enc, err := json.Marshal(childUnexported{X: 0, y: 1})
	require.NoError(t, err)
	require.JSONEq(t, `{"x":0}`, string(enc))

	pkg := types.NewPackage("p", "p")
	st := types.NewStruct([]*types.Var{
		types.NewField(0, pkg, "X", types.Typ[types.Int], false),
		types.NewField(0, pkg, "y", types.Typ[types.Int], false),
	}, []string{`json:"x"`, ""})
	p := &Program{}
	v := p.exampleFromStructLitN(nil, &ast.CompositeLit{
		Elts: []ast.Expr{
			&ast.KeyValueExpr{Key: ast.NewIdent("X"), Value: &ast.BasicLit{Kind: token.INT, Value: "0"}},
			&ast.KeyValueExpr{Key: ast.NewIdent("y"), Value: &ast.BasicLit{Kind: token.INT, Value: "1"}},
		},
	}, st, "json", newExampleBudget())
	require.Equal(t, map[string]any{"x": 0}, v)
	require.False(t, jsonExprIsZero(nil, nil, &ast.CompositeLit{
		Elts: []ast.Expr{
			&ast.KeyValueExpr{Key: ast.NewIdent("X"), Value: &ast.BasicLit{Kind: token.INT, Value: "0"}},
			&ast.KeyValueExpr{Key: ast.NewIdent("y"), Value: &ast.BasicLit{Kind: token.INT, Value: "1"}},
		},
	}, st))
}

func TestExampleFromStructLitUnexportedEmbedPositional(t *testing.T) {
	t.Parallel()
	type unexpEmbed struct {
		A string `json:"a"`
	}
	type EmbedT struct {
		unexpEmbed
		Name string `json:"name"`
	}
	enc, err := json.Marshal(EmbedT{unexpEmbed{A: "e"}, "x"})
	require.NoError(t, err)
	require.JSONEq(t, `{"a":"e","name":"x"}`, string(enc))

	pkg := types.NewPackage("p", "p")
	inner := types.NewNamed(types.NewTypeName(0, pkg, "unexpEmbed", nil), types.NewStruct([]*types.Var{
		types.NewField(0, pkg, "A", types.Typ[types.String], false),
	}, []string{`json:"a"`}), nil)
	st := types.NewStruct([]*types.Var{
		types.NewField(0, pkg, "unexpEmbed", inner, true),
		types.NewField(0, pkg, "Name", types.Typ[types.String], false),
	}, []string{"", `json:"name"`})
	p := &Program{}
	innerLit := &ast.CompositeLit{
		Elts: []ast.Expr{
			&ast.KeyValueExpr{Key: ast.NewIdent("A"), Value: &ast.BasicLit{Kind: token.STRING, Value: `"e"`}},
		},
	}
	v := p.exampleFromStructLitN(nil, &ast.CompositeLit{
		Elts: []ast.Expr{
			innerLit,
			&ast.BasicLit{Kind: token.STRING, Value: `"x"`},
		},
	}, st, "json", newExampleBudget())
	require.Equal(t, map[string]any{"a": "e", "name": "x"}, v)
}
