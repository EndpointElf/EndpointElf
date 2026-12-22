package typespec

import (
	"bytes"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/stretchr/testify/require"
)

func TestSchemaKinds(t *testing.T) {
	t.Parallel()
	trueVal := true
	falseVal := false
	cases := []struct {
		name string
		s    *openapi3.Schema
		want string
	}{
		{"string", openapi3.NewStringSchema(), "alias S = string;"},
		{"date-time", openapi3.NewDateTimeSchema(), "alias S = utcDateTime;"},
		{"date", &openapi3.Schema{Type: &openapi3.Types{openapi3.TypeString}, Format: "date"}, "alias S = plainDate;"},
		{"byte", openapi3.NewBytesSchema(), "alias S = bytes;"},
		{"binary", &openapi3.Schema{Type: &openapi3.Types{openapi3.TypeString}, Format: "binary"}, "alias S = bytes;"},
		{"integer default", openapi3.NewIntegerSchema(), "alias S = int32;"},
		{"int32", openapi3.NewInt32Schema(), "alias S = int32;"},
		{"int64", openapi3.NewInt64Schema(), "alias S = int64;"},
		{"number", &openapi3.Schema{Type: &openapi3.Types{openapi3.TypeNumber}}, "alias S = float64;"},
		{"float", &openapi3.Schema{Type: &openapi3.Types{openapi3.TypeNumber}, Format: "float"}, "alias S = float32;"},
		{"float32", &openapi3.Schema{Type: &openapi3.Types{openapi3.TypeNumber}, Format: "float32"}, "alias S = float32;"},
		{"double", &openapi3.Schema{Type: &openapi3.Types{openapi3.TypeNumber}, Format: "double"}, "alias S = float64;"},
		{"boolean", &openapi3.Schema{Type: &openapi3.Types{openapi3.TypeBoolean}}, "alias S = boolean;"},
		{"unknown", &openapi3.Schema{}, "alias S = unknown;"},
		{"array of string", &openapi3.Schema{Type: &openapi3.Types{openapi3.TypeArray}, Items: &openapi3.SchemaRef{Value: openapi3.NewStringSchema()}}, "alias S = string[];"},
		{"enum", &openapi3.Schema{Type: &openapi3.Types{openapi3.TypeString}, Enum: []any{"a", "b"}}, `alias S = "a" | "b";`},
		{"enum mixed", &openapi3.Schema{Enum: []any{"a", 1, true, false, nil}}, `alias S = "a" | 1 | true | false | null;`},
		{"enum object array", &openapi3.Schema{Enum: []any{"a", map[string]any{"x": 1}, []any{1, 2}}}, `alias S = "a" | unknown;`},
		{"const string", &openapi3.Schema{Const: "fixed"}, `alias S = "fixed";`},
		{"const int", &openapi3.Schema{Const: 7}, "alias S = 7;"},
		{"record unknown", &openapi3.Schema{Type: &openapi3.Types{openapi3.TypeObject}, AdditionalProperties: openapi3.AdditionalProperties{Has: &trueVal}}, "alias S = Record<unknown>;"},
		{"record string", &openapi3.Schema{Type: &openapi3.Types{openapi3.TypeObject}, AdditionalProperties: openapi3.AdditionalProperties{Schema: &openapi3.SchemaRef{Value: openapi3.NewStringSchema()}}}, "alias S = Record<string>;"},
		{"empty object", openapi3.NewObjectSchema(), "model S {\n}"},
		{"closed extra false", &openapi3.Schema{Type: &openapi3.Types{openapi3.TypeObject}, AdditionalProperties: openapi3.AdditionalProperties{Has: &falseVal}}, "model S {\n}"},
		{"only null", &openapi3.Schema{Type: &openapi3.Types{openapi3.TypeNull}}, "alias S = null;"},
		{"nullable string 3.0", openapi3.NewStringSchema().WithNullable(), "alias S = string | null;"},
		{"type array with null", &openapi3.Schema{Type: &openapi3.Types{openapi3.TypeString, openapi3.TypeNull}}, "alias S = string | null;"},
		{"multi type", &openapi3.Schema{Type: &openapi3.Types{openapi3.TypeString, openapi3.TypeInteger}}, "alias S = string | int32;"},
		{"anyOf", &openapi3.Schema{AnyOf: openapi3.SchemaRefs{
			{Value: openapi3.NewStringSchema()},
			{Value: openapi3.NewIntegerSchema()},
		}}, "alias S = string | int32;"},
		{"oneOf", &openapi3.Schema{OneOf: openapi3.SchemaRefs{
			{Value: openapi3.NewStringSchema()},
			{Value: &openapi3.Schema{Type: &openapi3.Types{openapi3.TypeBoolean}}},
		}}, "alias S = string | boolean;"},
		{"allOf", &openapi3.Schema{AllOf: openapi3.SchemaRefs{
			{Ref: "#/components/schemas/A"},
			{Ref: "#/components/schemas/B"},
		}}, "alias S = A & B;"},
		{"anyOf with null branch", &openapi3.Schema{AnyOf: openapi3.SchemaRefs{
			{Value: openapi3.NewStringSchema()},
			{Value: &openapi3.Schema{Type: &openapi3.Types{openapi3.TypeNull}}},
		}}, "alias S = string | null;"},
		{"array of union", &openapi3.Schema{
			Type: &openapi3.Types{openapi3.TypeArray},
			Items: &openapi3.SchemaRef{Value: &openapi3.Schema{
				AnyOf: openapi3.SchemaRefs{
					{Value: openapi3.NewStringSchema()},
					{Value: openapi3.NewIntegerSchema()},
				},
			}},
		}, "alias S = (string | int32)[];"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			doc := &openapi3.T{
				Info: &openapi3.Info{Title: "S"},
				Components: &openapi3.Components{
					Schemas: openapi3.Schemas{
						"S": &openapi3.SchemaRef{Value: tc.s},
						"A": &openapi3.SchemaRef{Value: openapi3.NewObjectSchema()},
						"B": &openapi3.SchemaRef{Value: openapi3.NewObjectSchema()},
					},
				},
			}
			got, err := Marshal(doc)
			require.NoError(t, err)
			require.Contains(t, string(got), tc.want)
		})
	}
}

func TestSchemaObjectWithProperties(t *testing.T) {
	t.Parallel()
	s := &openapi3.Schema{
		Type: &openapi3.Types{openapi3.TypeObject},
		Properties: openapi3.Schemas{
			"id":   &openapi3.SchemaRef{Value: openapi3.NewStringSchema()},
			"name": &openapi3.SchemaRef{Value: openapi3.NewStringSchema()},
		},
		Required: []string{"id"},
	}
	doc := schemaDoc("User", s)
	got, err := Marshal(doc)
	require.NoError(t, err)
	text := string(got)
	require.Contains(t, text, "model User {")
	require.Contains(t, text, "id: string;")
	require.Contains(t, text, "name?: string;")
}

func TestSchemaObjectWithAdditionalAndProperties(t *testing.T) {
	t.Parallel()
	s := &openapi3.Schema{
		Type: &openapi3.Types{openapi3.TypeObject},
		Properties: openapi3.Schemas{
			"id": &openapi3.SchemaRef{Value: openapi3.NewStringSchema()},
		},
		Required:             []string{"id"},
		AdditionalProperties: openapi3.AdditionalProperties{Schema: &openapi3.SchemaRef{Value: openapi3.NewStringSchema()}},
	}
	got, err := Marshal(schemaDoc("User", s))
	require.NoError(t, err)
	text := string(got)
	require.Contains(t, text, "model User {")
	require.Contains(t, text, "id: string;")
	require.Contains(t, text, "...Record<string>;")
}

func TestSchemaPropertyDocAndRefAlias(t *testing.T) {
	t.Parallel()
	doc := &openapi3.T{
		Info: &openapi3.Info{Title: "P"},
		Components: &openapi3.Components{
			Schemas: openapi3.Schemas{
				"User": &openapi3.SchemaRef{Value: &openapi3.Schema{
					Type: &openapi3.Types{openapi3.TypeObject},
					Properties: openapi3.Schemas{
						"id": &openapi3.SchemaRef{Value: &openapi3.Schema{
							Type:        &openapi3.Types{openapi3.TypeString},
							Description: "the id",
						}},
					},
					Required: []string{"id"},
				}},
				"UserAlias": &openapi3.SchemaRef{Ref: "#/components/schemas/User"},
			},
		},
	}
	got, err := Marshal(doc)
	require.NoError(t, err)
	text := string(got)
	require.Contains(t, text, `@doc("the id")`)
	require.Contains(t, text, "alias UserAlias = User;")
}

func TestSchemaNullableNamedObject(t *testing.T) {
	t.Parallel()
	s := &openapi3.Schema{
		Type: &openapi3.Types{openapi3.TypeObject},
		Properties: openapi3.Schemas{
			"id": &openapi3.SchemaRef{Value: openapi3.NewStringSchema()},
		},
		Required: []string{"id"},
		Nullable: true,
	}
	got, err := Marshal(schemaDoc("User", s))
	require.NoError(t, err)
	text := string(got)
	require.Contains(t, text, "alias User = { id: string } | null;")
	require.NotContains(t, text, "model User")
}

func TestSchema31NullableProperty(t *testing.T) {
	t.Parallel()
	s := &openapi3.Schema{
		Type: &openapi3.Types{openapi3.TypeObject},
		Properties: openapi3.Schemas{
			"email": &openapi3.SchemaRef{Value: &openapi3.Schema{
				Type: &openapi3.Types{openapi3.TypeString, openapi3.TypeNull},
			}},
		},
		Required: []string{"email"},
	}
	got, err := Marshal(schemaDoc("User", s))
	require.NoError(t, err)
	require.Contains(t, string(got), "email: string | null;")
}

func TestSchemaInlineObject(t *testing.T) {
	t.Parallel()
	s := &openapi3.Schema{
		Type: &openapi3.Types{openapi3.TypeObject},
		Properties: openapi3.Schemas{
			"nested": &openapi3.SchemaRef{Value: &openapi3.Schema{
				Type: &openapi3.Types{openapi3.TypeObject},
				Properties: openapi3.Schemas{
					"a": &openapi3.SchemaRef{Value: openapi3.NewStringSchema()},
				},
				Required: []string{"a"},
			}},
		},
	}
	got, err := Marshal(schemaDoc("Wrap", s))
	require.NoError(t, err)
	require.Contains(t, string(got), "nested?: { a: string }")
}

func TestSchemaEscaping(t *testing.T) {
	t.Parallel()
	s := &openapi3.Schema{
		Type: &openapi3.Types{openapi3.TypeObject},
		Properties: openapi3.Schemas{
			"model":      &openapi3.SchemaRef{Value: openapi3.NewStringSchema()},
			"weird-name": &openapi3.SchemaRef{Value: openapi3.NewStringSchema()},
			"ok": &openapi3.SchemaRef{Value: &openapi3.Schema{
				Type:        &openapi3.Types{openapi3.TypeString},
				Description: "say \"hi\" and ${x}\n\t\\end",
			}},
		},
		Required: []string{"model"},
	}
	got, err := Marshal(schemaDoc("Esc", s))
	require.NoError(t, err)
	text := string(got)
	require.Contains(t, text, "`model`: string;")
	require.Contains(t, text, "`weird-name`?: string;")
	require.Contains(t, text, `\${`)
	require.Contains(t, text, `\"hi\"`)
	require.Contains(t, text, `\n`)
	require.Contains(t, text, `\t`)
	require.Contains(t, text, `\\end`)
}

func TestSchemaReservedOpNameAndTitleDoc(t *testing.T) {
	t.Parallel()
	doc := &openapi3.T{
		Info: &openapi3.Info{Title: "Demo", Description: `line1` + "\n" + `line2`},
	}
	got, err := Marshal(doc)
	require.NoError(t, err)
	text := string(got)
	require.Contains(t, text, `@doc("line1\nline2")`)
	require.Contains(t, text, `@service(#{ title: "Demo" })`)
}

func TestBooleanSchemaAlways(t *testing.T) {
	t.Parallel()
	yes := true
	no := false
	got, err := Marshal(schemaDoc("Any", &openapi3.Schema{Always: &yes}))
	require.NoError(t, err)
	require.Contains(t, string(got), "alias Any = unknown;")
	got, err = Marshal(schemaDoc("None", &openapi3.Schema{Always: &no}))
	require.NoError(t, err)
	require.Contains(t, string(got), "alias None = never;")
}

func TestSchemaSortedDeclarations(t *testing.T) {
	t.Parallel()
	doc := &openapi3.T{
		Info: &openapi3.Info{Title: "Z"},
		Components: &openapi3.Components{
			Schemas: openapi3.Schemas{
				"Zed":   &openapi3.SchemaRef{Value: openapi3.NewStringSchema()},
				"Alpha": &openapi3.SchemaRef{Value: openapi3.NewIntegerSchema()},
			},
		},
	}
	got, err := Marshal(doc)
	require.NoError(t, err)
	text := string(got)
	require.Less(t, strings.Index(text, "alias Alpha"), strings.Index(text, "alias Zed"))
}

func TestSchemaAllOfOneOfDistributed(t *testing.T) {
	t.Parallel()
	base := &openapi3.Schema{
		Type: &openapi3.Types{openapi3.TypeObject},
		Properties: openapi3.Schemas{
			"id": &openapi3.SchemaRef{Value: openapi3.NewStringSchema()},
		},
		Required: []string{"id"},
	}
	cat := &openapi3.Schema{
		Type: &openapi3.Types{openapi3.TypeObject},
		Properties: openapi3.Schemas{
			"meow": &openapi3.SchemaRef{Value: &openapi3.Schema{Type: &openapi3.Types{openapi3.TypeBoolean}}},
		},
		Required: []string{"meow"},
	}
	dog := &openapi3.Schema{
		Type: &openapi3.Types{openapi3.TypeObject},
		Properties: openapi3.Schemas{
			"bark": &openapi3.SchemaRef{Value: &openapi3.Schema{Type: &openapi3.Types{openapi3.TypeBoolean}}},
		},
		Required: []string{"bark"},
	}
	doc := &openapi3.T{
		Info: &openapi3.Info{Title: "Pets"},
		Components: &openapi3.Components{
			Schemas: openapi3.Schemas{
				"Base": {Value: base},
				"Cat":  {Value: cat},
				"Dog":  {Value: dog},
				"Pet": {Value: &openapi3.Schema{
					AllOf: openapi3.SchemaRefs{{Ref: "#/components/schemas/Base"}},
					OneOf: openapi3.SchemaRefs{
						{Ref: "#/components/schemas/Cat"},
						{Ref: "#/components/schemas/Dog"},
					},
				}},
				"PetAny": {Value: &openapi3.Schema{
					AllOf: openapi3.SchemaRefs{{Ref: "#/components/schemas/Base"}},
					AnyOf: openapi3.SchemaRefs{
						{Ref: "#/components/schemas/Cat"},
						{Ref: "#/components/schemas/Dog"},
					},
				}},
			},
		},
	}
	got, err := Marshal(doc)
	require.NoError(t, err)
	text := string(got)
	require.Contains(t, text, "alias Pet = (Base & Cat) | (Base & Dog);")
	require.Contains(t, text, "alias PetAny = (Base & Cat) | (Base & Dog);")
	require.NotContains(t, text, "Base | Cat | Dog")
	compileTSP(t, got)
}

func TestSchemaAllOfNonModelDropped(t *testing.T) {
	t.Parallel()
	cat := &openapi3.Schema{
		Type: &openapi3.Types{openapi3.TypeObject},
		Properties: openapi3.Schemas{
			"meow": &openapi3.SchemaRef{Value: &openapi3.Schema{Type: &openapi3.Types{openapi3.TypeBoolean}}},
		},
	}
	dog := &openapi3.Schema{
		Type: &openapi3.Types{openapi3.TypeObject},
		Properties: openapi3.Schemas{
			"bark": &openapi3.SchemaRef{Value: &openapi3.Schema{Type: &openapi3.Types{openapi3.TypeBoolean}}},
		},
	}
	doc := &openapi3.T{
		Info: &openapi3.Info{Title: "S"},
		Components: &openapi3.Components{
			Schemas: openapi3.Schemas{
				"Cat": {Value: cat},
				"Dog": {Value: dog},
				"Pet": {Value: &openapi3.Schema{
					AllOf: openapi3.SchemaRefs{{Value: openapi3.NewStringSchema()}},
					OneOf: openapi3.SchemaRefs{
						{Ref: "#/components/schemas/Cat"},
						{Ref: "#/components/schemas/Dog"},
					},
				}},
			},
		},
	}
	got, err := Marshal(doc)
	require.NoError(t, err)
	require.Contains(t, string(got), "alias Pet = Cat | Dog;")
	compileTSP(t, got)
}

func TestSchemaNamedNonModelAliasInComposition(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		extra *openapi3.Schema
	}{
		{"primitive alias", openapi3.NewIntegerSchema()},
		{"array alias", &openapi3.Schema{
			Type:  &openapi3.Types{openapi3.TypeArray},
			Items: &openapi3.SchemaRef{Value: openapi3.NewStringSchema()},
		}},
		{"enum alias", &openapi3.Schema{
			Type: &openapi3.Types{openapi3.TypeString},
			Enum: []any{"a", "b"},
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			doc := compositionDoc(map[string]*openapi3.SchemaRef{
				"Count": {Value: tc.extra},
				"Pet": {Value: &openapi3.Schema{
					AllOf: openapi3.SchemaRefs{{Ref: "#/components/schemas/Count"}},
					OneOf: openapi3.SchemaRefs{
						{Ref: "#/components/schemas/Cat"},
						{Ref: "#/components/schemas/Dog"},
					},
				}},
				"Mix": {Value: &openapi3.Schema{
					AllOf: openapi3.SchemaRefs{
						{Ref: "#/components/schemas/Base"},
						{Ref: "#/components/schemas/Count"},
					},
					OneOf: openapi3.SchemaRefs{
						{Ref: "#/components/schemas/Cat"},
						{Ref: "#/components/schemas/Dog"},
					},
				}},
				"Only": {Value: &openapi3.Schema{
					AllOf: openapi3.SchemaRefs{
						{Ref: "#/components/schemas/Base"},
						{Ref: "#/components/schemas/Count"},
					},
				}},
			})
			got, err := Marshal(doc)
			require.NoError(t, err)
			text := string(got)
			require.Contains(t, text, "alias Pet = Cat | Dog;")
			require.Contains(t, text, "alias Mix = (Base & Cat) | (Base & Dog);")
			require.Contains(t, text, "alias Only = Base;")
			require.NotContains(t, text, "Base & Count")
			require.NotContains(t, text, "Count &")
			compileTSP(t, got)
		})
	}
}

func TestSchemaNamedModelAliasInComposition(t *testing.T) {
	t.Parallel()
	doc := compositionDoc(map[string]*openapi3.SchemaRef{
		"UserAlias": {Ref: "#/components/schemas/Base"},
		"Mix": {Value: &openapi3.Schema{
			AllOf: openapi3.SchemaRefs{
				{Ref: "#/components/schemas/Base"},
				{Ref: "#/components/schemas/UserAlias"},
			},
			OneOf: openapi3.SchemaRefs{
				{Ref: "#/components/schemas/Cat"},
				{Ref: "#/components/schemas/Dog"},
			},
		}},
	})
	got, err := Marshal(doc)
	require.NoError(t, err)
	text := string(got)
	require.Contains(t, text, "alias UserAlias = Base;")
	// Base and UserAlias both declare id, so the intersection is merged.
	require.Contains(t, text, "alias Mix = { id: string; meow: boolean } | { id: string; bark: boolean };")
	compileTSP(t, got)
}

func TestSchemaAllOfOverlappingProperties(t *testing.T) {
	t.Parallel()
	cat := &openapi3.Schema{
		Type: &openapi3.Types{openapi3.TypeObject},
		Properties: openapi3.Schemas{
			"id":   &openapi3.SchemaRef{Value: openapi3.NewStringSchema()},
			"meow": &openapi3.SchemaRef{Value: &openapi3.Schema{Type: &openapi3.Types{openapi3.TypeBoolean}}},
		},
		Required: []string{"id", "meow"},
	}
	dog := &openapi3.Schema{
		Type: &openapi3.Types{openapi3.TypeObject},
		Properties: openapi3.Schemas{
			"id":   &openapi3.SchemaRef{Value: openapi3.NewIntegerSchema()},
			"bark": &openapi3.SchemaRef{Value: &openapi3.Schema{Type: &openapi3.Types{openapi3.TypeBoolean}}},
		},
		Required: []string{"bark"},
	}
	doc := compositionDoc(map[string]*openapi3.SchemaRef{
		"Cat": {Value: cat},
		"Dog": {Value: dog},
		"Pet": {Value: &openapi3.Schema{
			AllOf: openapi3.SchemaRefs{{Ref: "#/components/schemas/Base"}},
			OneOf: openapi3.SchemaRefs{
				{Ref: "#/components/schemas/Cat"},
				{Ref: "#/components/schemas/Dog"},
			},
		}},
	})
	got, err := Marshal(doc)
	require.NoError(t, err)
	text := string(got)
	require.Contains(t, text, "alias Pet = { id: string; meow: boolean } | { id: string; bark: boolean };")
	require.NotContains(t, text, "Base & Cat")
	require.NotContains(t, text, "intersect-duplicate-property")
	compileTSP(t, got)
}

func TestSchemaAllOfEmittedPropertyIdentOverlap(t *testing.T) {
	t.Parallel()
	reserved := &openapi3.Schema{
		Type: &openapi3.Types{openapi3.TypeObject},
		Properties: openapi3.Schemas{
			"model": &openapi3.SchemaRef{Value: openapi3.NewStringSchema()},
			"ok":    &openapi3.SchemaRef{Value: &openapi3.Schema{Type: &openapi3.Types{openapi3.TypeBoolean}}},
		},
		Required: []string{"model"},
	}
	hyphen := &openapi3.Schema{
		Type: &openapi3.Types{openapi3.TypeObject},
		Properties: openapi3.Schemas{
			"foo-bar": &openapi3.SchemaRef{Value: openapi3.NewStringSchema()},
			"extra":   &openapi3.SchemaRef{Value: &openapi3.Schema{Type: &openapi3.Types{openapi3.TypeBoolean}}},
		},
		Required: []string{"foo-bar", "extra"},
	}
	emptyName := &openapi3.Schema{
		Type: &openapi3.Types{openapi3.TypeObject},
		Properties: openapi3.Schemas{
			"": &openapi3.SchemaRef{Value: openapi3.NewStringSchema()},
		},
		Required: []string{""},
	}
	underscore := &openapi3.Schema{
		Type: &openapi3.Types{openapi3.TypeObject},
		Properties: openapi3.Schemas{
			"_":     &openapi3.SchemaRef{Value: openapi3.NewIntegerSchema()},
			"other": &openapi3.SchemaRef{Value: openapi3.NewStringSchema()},
		},
		Required: []string{"_"},
	}
	disjointHyphen := &openapi3.Schema{
		Type: &openapi3.Types{openapi3.TypeObject},
		Properties: openapi3.Schemas{
			"foo_bar": &openapi3.SchemaRef{Value: openapi3.NewStringSchema()},
		},
		Required: []string{"foo_bar"},
	}
	doc := &openapi3.T{
		Info: &openapi3.Info{Title: "S"},
		Components: &openapi3.Components{
			Schemas: openapi3.Schemas{
				"ReservedA": {Value: &openapi3.Schema{
					Type: &openapi3.Types{openapi3.TypeObject},
					Properties: openapi3.Schemas{
						"model": &openapi3.SchemaRef{Value: openapi3.NewStringSchema()},
					},
					Required: []string{"model"},
				}},
				"ReservedB": {Value: reserved},
				"HyphenA": {Value: &openapi3.Schema{
					Type: &openapi3.Types{openapi3.TypeObject},
					Properties: openapi3.Schemas{
						"foo-bar": &openapi3.SchemaRef{Value: openapi3.NewStringSchema()},
					},
					Required: []string{"foo-bar"},
				}},
				"HyphenB":        {Value: hyphen},
				"EmptyName":      {Value: emptyName},
				"Underscore":     {Value: underscore},
				"DisjointHyphen": {Value: disjointHyphen},
				"ReservedMix": {Value: &openapi3.Schema{
					AllOf: openapi3.SchemaRefs{
						{Ref: "#/components/schemas/ReservedA"},
						{Ref: "#/components/schemas/ReservedB"},
					},
				}},
				"HyphenMix": {Value: &openapi3.Schema{
					AllOf: openapi3.SchemaRefs{
						{Ref: "#/components/schemas/HyphenA"},
						{Ref: "#/components/schemas/HyphenB"},
					},
				}},
				"EmptyMix": {Value: &openapi3.Schema{
					AllOf: openapi3.SchemaRefs{
						{Ref: "#/components/schemas/EmptyName"},
						{Ref: "#/components/schemas/Underscore"},
					},
				}},
				"KeepAmp": {Value: &openapi3.Schema{
					AllOf: openapi3.SchemaRefs{
						{Ref: "#/components/schemas/HyphenA"},
						{Ref: "#/components/schemas/DisjointHyphen"},
					},
				}},
			},
		},
	}
	got, err := Marshal(doc)
	require.NoError(t, err)
	text := string(got)
	require.Contains(t, text, "alias ReservedMix = { `model`: string; ok?: boolean };")
	require.NotContains(t, text, "ReservedA & ReservedB")
	require.Contains(t, text, "alias HyphenMix = { `foo-bar`: string; extra: boolean };")
	require.NotContains(t, text, "HyphenA & HyphenB")
	require.Contains(t, text, "alias EmptyMix = { _: string; other?: string };")
	require.NotContains(t, text, "EmptyName & Underscore")
	require.Contains(t, text, "alias KeepAmp = HyphenA & DisjointHyphen;")
	compileTSP(t, got)
}

func TestSchemaAllOfManyUnionsBounded(t *testing.T) {
	t.Parallel()
	allOf := make(openapi3.SchemaRefs, 0, 24)
	for i := 0; i < 24; i++ {
		a := fmt.Sprintf("a%d", i)
		b := fmt.Sprintf("b%d", i)
		allOf = append(allOf, &openapi3.SchemaRef{Value: &openapi3.Schema{
			AnyOf: openapi3.SchemaRefs{
				{Value: &openapi3.Schema{
					Type: &openapi3.Types{openapi3.TypeObject},
					Properties: openapi3.Schemas{
						a: {Value: openapi3.NewStringSchema()},
					},
				}},
				{Value: &openapi3.Schema{
					Type: &openapi3.Types{openapi3.TypeObject},
					Properties: openapi3.Schemas{
						b: {Value: openapi3.NewStringSchema()},
					},
				}},
			},
		}})
	}
	doc := schemaDoc("Wide", &openapi3.Schema{AllOf: allOf})
	start := time.Now()
	got, err := Marshal(doc)
	require.NoError(t, err)
	require.Less(t, time.Since(start), 3*time.Second, "Cartesian expansion must stay bounded")
	text := string(got)
	require.Contains(t, text, "alias Wide = {")
	require.Contains(t, text, "a0?: string")
	require.Contains(t, text, "b23?: string")
	require.NotContains(t, text, "alias Wide = (")
	require.NotContains(t, text, "} | {")
	require.Contains(t, text, "// "+approxAllOfComment)
	require.Contains(t, text, "alias Wide = {")
	require.True(t, strings.Index(text, "// "+approxAllOfComment) < strings.Index(text, "alias Wide = {"),
		"approximation comment must sit next to the affected alias")
	compileTSP(t, got)
}

func TestSchemaAllOfManyRequiredUnionsOverApprox(t *testing.T) {
	t.Parallel()
	allOf := openapi3.SchemaRefs{
		{Value: &openapi3.Schema{
			Type: &openapi3.Types{openapi3.TypeObject},
			Properties: openapi3.Schemas{
				"id": {Value: openapi3.NewStringSchema()},
			},
			Required: []string{"id"},
		}},
	}
	for i := 0; i < 7; i++ {
		a := fmt.Sprintf("a%d", i)
		b := fmt.Sprintf("b%d", i)
		allOf = append(allOf, twoWayRequiredUnion(a, b, openapi3.NewStringSchema(), openapi3.NewStringSchema()))
	}
	doc := schemaDoc("WideReq", &openapi3.Schema{AllOf: allOf})
	got, err := Marshal(doc)
	require.NoError(t, err)
	text := string(got)
	require.Contains(t, text, "id: ")
	require.NotContains(t, text, "id?: ")
	for i := 0; i < 7; i++ {
		require.Contains(t, text, fmt.Sprintf("a%d?: ", i))
		require.Contains(t, text, fmt.Sprintf("b%d?: ", i))
		require.NotContains(t, text, fmt.Sprintf("a%d: ", i))
		require.NotContains(t, text, fmt.Sprintf("b%d: ", i))
	}
	compileTSP(t, got)
}

func TestSchemaAllOfManyUnionsSharedRequiredProp(t *testing.T) {
	t.Parallel()
	allOf := openapi3.SchemaRefs{
		{Value: &openapi3.Schema{
			AnyOf: openapi3.SchemaRefs{
				{Value: &openapi3.Schema{
					Type: &openapi3.Types{openapi3.TypeObject},
					Properties: openapi3.Schemas{
						"common": {Value: openapi3.NewStringSchema()},
						"left":   {Value: openapi3.NewStringSchema()},
					},
					Required: []string{"common", "left"},
				}},
				{Value: &openapi3.Schema{
					Type: &openapi3.Types{openapi3.TypeObject},
					Properties: openapi3.Schemas{
						"common": {Value: openapi3.NewStringSchema()},
						"right":  {Value: openapi3.NewStringSchema()},
					},
					Required: []string{"common", "right"},
				}},
			},
		}},
	}
	for i := 0; i < 6; i++ {
		allOf = append(allOf, twoWayRequiredUnion(
			fmt.Sprintf("a%d", i), fmt.Sprintf("b%d", i),
			openapi3.NewStringSchema(), openapi3.NewStringSchema(),
		))
	}
	doc := schemaDoc("SharedReq", &openapi3.Schema{AllOf: allOf})
	got, err := Marshal(doc)
	require.NoError(t, err)
	text := string(got)
	require.Contains(t, text, "common: ")
	require.NotContains(t, text, "common?: ")
	require.Contains(t, text, "left?: ")
	require.Contains(t, text, "right?: ")
	require.NotContains(t, text, "left: ")
	require.NotContains(t, text, "right: ")
	compileTSP(t, got)
}

func TestSchemaAllOfManyUnionsSharedPropTypeUnion(t *testing.T) {
	t.Parallel()
	allOf := openapi3.SchemaRefs{
		twoWayRequiredUnion("x", "x", openapi3.NewStringSchema(), openapi3.NewIntegerSchema()),
	}
	for i := 0; i < 6; i++ {
		allOf = append(allOf, twoWayRequiredUnion(
			fmt.Sprintf("a%d", i), fmt.Sprintf("b%d", i),
			openapi3.NewStringSchema(), openapi3.NewStringSchema(),
		))
	}
	doc := schemaDoc("TypeUnion", &openapi3.Schema{AllOf: allOf})
	got, err := Marshal(doc)
	require.NoError(t, err)
	text := string(got)
	require.Contains(t, text, "x: string | int32")
	require.NotContains(t, text, "x?: ")
	compileTSP(t, got)
}

func TestUnionMergeShapes_RecordAndUnconstrainedFallbacks(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		shapes   []modelShape
		wantTyp  string
		required bool
		records  []string
	}{
		{
			name: "record spread alternative",
			shapes: []modelShape{
				{records: []string{"string"}, ok: true},
				{props: []propDecl{{name: "x", required: true, typ: "int32"}}, ok: true},
			},
			wantTyp:  "int32 | string",
			required: false,
			records:  []string{"string"},
		},
		{
			name: "unconstrained empty object",
			shapes: []modelShape{
				{ok: true, open: true},
				{props: []propDecl{{name: "x", required: true, typ: "int32"}}, ok: true, open: true},
			},
			wantTyp:  "int32 | unknown",
			required: false,
		},
		{
			name: "unknown alternative",
			shapes: []modelShape{
				{},
				{props: []propDecl{{name: "x", required: true, typ: "int32"}}, ok: true},
			},
			wantTyp:  "int32 | unknown",
			required: false,
			records:  []string{"unknown"},
		},
		{
			name: "omitted additionalProperties fallback to unknown",
			shapes: []modelShape{
				{props: []propDecl{{name: "y", required: true, typ: "string"}}, ok: true, open: true},
				{props: []propDecl{{name: "x", required: true, typ: "int32"}}, ok: true, open: true},
			},
			wantTyp:  "int32 | unknown",
			required: false,
		},
		{
			name: "closed alternative omits property",
			shapes: []modelShape{
				{props: []propDecl{{name: "y", required: true, typ: "string"}}, ok: true, open: false},
				{props: []propDecl{{name: "x", required: true, typ: "int32"}}, ok: true, open: false},
			},
			wantTyp:  "int32",
			required: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := unionMergeShapes(tc.shapes)
			require.True(t, got.ok)
			var x *propDecl
			for i := range got.props {
				if got.props[i].name == "x" {
					x = &got.props[i]
					break
				}
			}
			require.NotNil(t, x)
			require.Equal(t, tc.wantTyp, x.typ)
			require.Equal(t, tc.required, x.required)
			require.Equal(t, compactParts(tc.records), compactParts(got.records))
		})
	}
}

func TestCloneModelShape_PreservesApproxAndOpen(t *testing.T) {
	t.Parallel()
	src := modelShape{
		ok:      true,
		approx:  true,
		open:    true,
		props:   []propDecl{{name: "x", required: true, typ: "int32"}},
		records: []string{"string"},
	}
	got := cloneModelShape(src)
	require.Equal(t, src.ok, got.ok)
	require.Equal(t, src.approx, got.approx)
	require.Equal(t, src.open, got.open)
	require.Equal(t, src.props, got.props)
	require.Equal(t, src.records, got.records)
	got.props[0].typ = "string"
	got.records[0] = "int32"
	require.Equal(t, "int32", src.props[0].typ)
	require.Equal(t, "string", src.records[0])
}

func TestMissingPropFallback_EmptyRecsUnknown(t *testing.T) {
	t.Parallel()
	require.Equal(t, unknownType, missingPropFallback(modelShape{ok: true, open: true}))
	require.Equal(t, "", missingPropFallback(modelShape{ok: true, open: false}))
	require.Equal(t, unknownType, missingPropFallback(modelShape{
		ok:    true,
		open:  true,
		props: []propDecl{{name: "y", required: true, typ: "string"}},
	}))
	require.Equal(t, "", missingPropFallback(modelShape{
		ok:    true,
		open:  false,
		props: []propDecl{{name: "y", required: true, typ: "string"}},
	}))
	require.Equal(t, "string", missingPropFallback(modelShape{
		ok:      true,
		records: []string{"string"},
	}))
	require.Equal(t, unknownType, missingPropFallback(modelShape{
		ok:      true,
		records: []string{"string", "int32"},
	}))
	require.Equal(t, unknownType, missingPropFallback(modelShape{}))
}

func TestSchemaBoundedOpenAlternativeUnknownFallback(t *testing.T) {
	t.Parallel()
	doc := boundedOpenAltDoc()
	got, err := Marshal(doc)
	require.NoError(t, err)
	text := string(got)
	require.Regexp(t, `x\?: (int32 \| unknown|unknown \| int32)`, text)
	require.Regexp(t, `y\?: (string \| unknown|unknown \| string)`, text)
	require.Contains(t, text, "// "+approxAllOfComment)
	compileTSP(t, got)
}

func TestSchemaAnyOfDisjointObjectsNotUnknown(t *testing.T) {
	t.Parallel()
	doc := schemaDoc("Alt", &openapi3.Schema{
		AnyOf: openapi3.SchemaRefs{
			{Value: &openapi3.Schema{
				Type:       &openapi3.Types{openapi3.TypeObject},
				Properties: openapi3.Schemas{"x": {Value: openapi3.NewIntegerSchema()}},
				Required:   []string{"x"},
			}},
			{Value: &openapi3.Schema{
				Type:       &openapi3.Types{openapi3.TypeObject},
				Properties: openapi3.Schemas{"y": {Value: openapi3.NewStringSchema()}},
				Required:   []string{"y"},
			}},
		},
	})
	got, err := Marshal(doc)
	require.NoError(t, err)
	text := string(got)
	require.Contains(t, text, "alias Alt = { x: int32 } | { y: string };")
	require.NotContains(t, text, "unknown")
	require.NotContains(t, text, approxAllOfComment)
	compileTSP(t, got)
}

func TestSchemaBoundedApproxCommentOnProperty(t *testing.T) {
	t.Parallel()
	doc := &openapi3.T{
		Info: &openapi3.Info{Title: "S"},
		Components: &openapi3.Components{
			Schemas: openapi3.Schemas{
				"Holder": {Value: &openapi3.Schema{
					Type: &openapi3.Types{openapi3.TypeObject},
					Properties: openapi3.Schemas{
						"nested": {Value: boundedOpenAltSchema()},
					},
				}},
			},
		},
	}
	got, err := Marshal(doc)
	require.NoError(t, err)
	text := string(got)
	require.Contains(t, text, "model Holder {")
	require.Contains(t, text, "// "+approxAllOfComment)
	holder := text[strings.Index(text, "model Holder {"):]
	require.Contains(t, holder, "nested?:")
	require.Contains(t, holder, "// "+approxAllOfComment)
	require.True(t, strings.Index(holder, "// "+approxAllOfComment) < strings.Index(holder, "nested?:"),
		"approximation comment must sit on the property, not inside the inline type")
	line := holder[strings.Index(holder, "nested?:"):]
	if n := strings.IndexByte(line, '\n'); n >= 0 {
		line = line[:n]
	}
	require.NotContains(t, line, "//")
	compileTSP(t, got)
}

func TestSchemaBoundedApproxWarns(t *testing.T) {
	prev := slog.Default()
	var buf bytes.Buffer
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelWarn})))
	t.Cleanup(func() { slog.SetDefault(prev) })

	got, err := Marshal(boundedOpenAltDoc())
	require.NoError(t, err)
	require.Contains(t, string(got), approxAllOfComment)
	require.Contains(t, buf.String(), "approximating allOf that exceeded 64 intersection combinations")
	require.Contains(t, buf.String(), "OpenAlt")
}

func TestSchemaCachedApproxCommentOnIntersect(t *testing.T) {
	t.Parallel()
	doc := &openapi3.T{
		Info: &openapi3.Info{Title: "S"},
		Components: &openapi3.Components{
			Schemas: openapi3.Schemas{
				"A": {Value: boundedOpenAltSchema()},
				"B": {Value: &openapi3.Schema{
					AllOf: openapi3.SchemaRefs{
						{Ref: "#/components/schemas/A"},
						{Value: &openapi3.Schema{
							Type:       &openapi3.Types{openapi3.TypeObject},
							Properties: openapi3.Schemas{"x": {Value: openapi3.NewIntegerSchema()}},
						}},
					},
				}},
				"C": {Value: &openapi3.Schema{
					AllOf: openapi3.SchemaRefs{
						{Ref: "#/components/schemas/A"},
						{Value: &openapi3.Schema{
							Type:       &openapi3.Types{openapi3.TypeObject},
							Properties: openapi3.Schemas{"x": {Value: openapi3.NewIntegerSchema()}},
						}},
					},
				}},
			},
		},
	}
	got, err := Marshal(doc)
	require.NoError(t, err)
	text := string(got)
	require.Contains(t, text, "// "+approxAllOfComment)
	for _, name := range []string{"A", "B", "C"} {
		idx := strings.Index(text, "alias "+name+" =")
		require.GreaterOrEqual(t, idx, 0, "missing alias %s", name)
		prefix := text[:idx]
		lastComment := strings.LastIndex(prefix, "// "+approxAllOfComment)
		require.GreaterOrEqual(t, lastComment, 0, "missing approximation comment on %s", name)
		between := prefix[lastComment:]
		require.NotContains(t, between, "alias ", "approximation comment for %s must sit next to it", name)
	}
	compileTSP(t, got)
}

func TestSchemaCachedApproxCommentOnProperty(t *testing.T) {
	t.Parallel()
	holder := func() *openapi3.Schema {
		return &openapi3.Schema{
			Type: &openapi3.Types{openapi3.TypeObject},
			Properties: openapi3.Schemas{
				"nested": {Value: &openapi3.Schema{
					AllOf: openapi3.SchemaRefs{
						{Ref: "#/components/schemas/A"},
						{Value: &openapi3.Schema{
							Type:       &openapi3.Types{openapi3.TypeObject},
							Properties: openapi3.Schemas{"z": {Value: openapi3.NewStringSchema()}},
						}},
					},
				}},
			},
		}
	}
	doc := &openapi3.T{
		Info: &openapi3.Info{Title: "S"},
		Components: &openapi3.Components{
			Schemas: openapi3.Schemas{
				"A":       {Value: boundedOpenAltSchema()},
				"HolderB": {Value: holder()},
				"HolderC": {Value: holder()},
			},
		},
	}
	got, err := Marshal(doc)
	require.NoError(t, err)
	text := string(got)
	for _, name := range []string{"HolderB", "HolderC"} {
		start := strings.Index(text, "model "+name+" {")
		require.GreaterOrEqual(t, start, 0, "missing model %s", name)
		block := text[start:]
		if end := strings.Index(block, "\n}"); end >= 0 {
			block = block[:end]
		}
		require.Contains(t, block, "// "+approxAllOfComment, "missing approximation comment in %s", name)
		require.True(t, strings.Index(block, "// "+approxAllOfComment) < strings.Index(block, "nested?:"),
			"approximation comment must sit on %s.nested", name)
	}
	compileTSP(t, got)
}

func TestSchemaCachedApproxNestedArrayViaModel(t *testing.T) {
	t.Parallel()
	doc := &openapi3.T{
		Info: &openapi3.Info{Title: "S"},
		Components: &openapi3.Components{
			Schemas: openapi3.Schemas{
				"A": {Value: boundedOpenAltSchema()},
				"M": {Value: &openapi3.Schema{
					Type: &openapi3.Types{openapi3.TypeObject},
					Properties: openapi3.Schemas{
						"list": {Value: &openapi3.Schema{
							Type: &openapi3.Types{openapi3.TypeArray},
							Items: &openapi3.SchemaRef{Value: &openapi3.Schema{
								AllOf: openapi3.SchemaRefs{
									{Ref: "#/components/schemas/A"},
									{Value: &openapi3.Schema{
										Type:       &openapi3.Types{openapi3.TypeObject},
										Properties: openapi3.Schemas{"z": {Value: openapi3.NewStringSchema()}},
									}},
								},
							}},
						}},
					},
				}},
				"HolderB": {Value: &openapi3.Schema{
					Type:       &openapi3.Types{openapi3.TypeObject},
					Properties: openapi3.Schemas{"m": {Ref: "#/components/schemas/M"}},
				}},
				"HolderC": {Value: &openapi3.Schema{
					Type:       &openapi3.Types{openapi3.TypeObject},
					Properties: openapi3.Schemas{"m": {Ref: "#/components/schemas/M"}},
				}},
			},
		},
	}
	got, err := Marshal(doc)
	require.NoError(t, err)
	text := string(got)
	requireModelPropApproxComment(t, text, "M", "list?:")
	requireModelPropApproxComment(t, text, "HolderB", "m?:")
	requireModelPropApproxComment(t, text, "HolderC", "m?:")
	compileTSP(t, got)
}

func TestSchemaCachedApproxNestedArrayRefAlias(t *testing.T) {
	t.Parallel()
	doc := &openapi3.T{
		Info: &openapi3.Info{Title: "S"},
		Components: &openapi3.Components{
			Schemas: openapi3.Schemas{
				"A": {Value: boundedOpenAltSchema()},
				"Nested": {Value: &openapi3.Schema{
					AllOf: openapi3.SchemaRefs{
						{Ref: "#/components/schemas/A"},
						{Value: &openapi3.Schema{
							Type:       &openapi3.Types{openapi3.TypeObject},
							Properties: openapi3.Schemas{"z": {Value: openapi3.NewStringSchema()}},
						}},
					},
				}},
				"M": {Value: &openapi3.Schema{
					Type: &openapi3.Types{openapi3.TypeObject},
					Properties: openapi3.Schemas{
						"list": {Value: &openapi3.Schema{
							Type:  &openapi3.Types{openapi3.TypeArray},
							Items: &openapi3.SchemaRef{Ref: "#/components/schemas/Nested"},
						}},
					},
				}},
				"HolderB": {Value: &openapi3.Schema{
					Type:       &openapi3.Types{openapi3.TypeObject},
					Properties: openapi3.Schemas{"m": {Ref: "#/components/schemas/M"}},
				}},
				"HolderC": {Value: &openapi3.Schema{
					Type:       &openapi3.Types{openapi3.TypeObject},
					Properties: openapi3.Schemas{"m": {Ref: "#/components/schemas/M"}},
				}},
			},
		},
	}
	got, err := Marshal(doc)
	require.NoError(t, err)
	text := string(got)
	require.Contains(t, text, "// "+approxAllOfComment)
	idx := strings.Index(text, "alias Nested =")
	require.GreaterOrEqual(t, idx, 0)
	prefix := text[:idx]
	require.GreaterOrEqual(t, strings.LastIndex(prefix, "// "+approxAllOfComment), 0)
	requireModelPropApproxComment(t, text, "M", "list?:")
	requireModelPropApproxComment(t, text, "HolderB", "m?:")
	requireModelPropApproxComment(t, text, "HolderC", "m?:")
	compileTSP(t, got)
}

func TestSchemaApproxRefBeforeApproximatedComponent(t *testing.T) {
	t.Parallel()
	// Holder sorts before Wide, so the referencing model is emitted first.
	doc := &openapi3.T{
		Info: &openapi3.Info{Title: "S"},
		Components: &openapi3.Components{
			Schemas: openapi3.Schemas{
				"Holder": {Value: &openapi3.Schema{
					Type: &openapi3.Types{openapi3.TypeObject},
					Properties: openapi3.Schemas{
						"list": {Value: &openapi3.Schema{
							Type:  &openapi3.Types{openapi3.TypeArray},
							Items: &openapi3.SchemaRef{Ref: "#/components/schemas/Wide"},
						}},
						"either": {Value: &openapi3.Schema{
							AnyOf: openapi3.SchemaRefs{
								{Ref: "#/components/schemas/Wide"},
								{Value: openapi3.NewStringSchema()},
							},
						}},
						"mapped": {Value: &openapi3.Schema{
							Type: &openapi3.Types{openapi3.TypeObject},
							AdditionalProperties: openapi3.AdditionalProperties{
								Schema: &openapi3.SchemaRef{Ref: "#/components/schemas/Wide"},
							},
						}},
					},
				}},
				"Wide": {Value: boundedOpenAltSchema()},
			},
		},
	}
	got, err := Marshal(doc)
	require.NoError(t, err)
	text := string(got)
	require.Less(t, strings.Index(text, "model Holder {"), strings.Index(text, "alias Wide ="))
	requireModelPropApproxComment(t, text, "Holder", "list?:")
	requireModelPropApproxComment(t, text, "Holder", "either?:")
	requireModelPropApproxComment(t, text, "Holder", "mapped?:")
	compileTSP(t, got)
}

func requireModelPropApproxComment(t *testing.T, text, model, prop string) {
	t.Helper()
	start := strings.Index(text, "model "+model+" {")
	require.GreaterOrEqual(t, start, 0, "missing model %s", model)
	block := text[start:]
	if end := strings.Index(block, "\n}"); end >= 0 {
		block = block[:end]
	}
	propIdx := strings.Index(block, prop)
	require.GreaterOrEqual(t, propIdx, 0, "missing property %s in %s", prop, model)
	lines := strings.Split(strings.TrimSpace(block[:propIdx]), "\n")
	found := false
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if line == "" || strings.HasPrefix(line, "@") || strings.HasPrefix(line, "model ") {
			continue
		}
		found = line == "// "+approxAllOfComment
		break
	}
	require.True(t, found, "approximation comment must sit immediately above %s.%s in:\n%s", model, prop, block)
}

func TestSchemaSmallAllOfNoApproxComment(t *testing.T) {
	t.Parallel()
	doc := schemaDoc("Mix", &openapi3.Schema{
		AllOf: openapi3.SchemaRefs{
			{Ref: "#/components/schemas/A"},
			{Ref: "#/components/schemas/B"},
		},
	})
	doc.Components.Schemas["A"] = &openapi3.SchemaRef{Value: openapi3.NewObjectSchema()}
	doc.Components.Schemas["B"] = &openapi3.SchemaRef{Value: openapi3.NewObjectSchema()}
	got, err := Marshal(doc)
	require.NoError(t, err)
	require.NotContains(t, string(got), approxAllOfComment)
}

func TestSchemaAllOfManyUnionsRecordSpreadFallback(t *testing.T) {
	t.Parallel()
	doc := recordSpreadUnionBoundedDoc()
	got, err := Marshal(doc)
	require.NoError(t, err)
	text := string(got)
	require.Contains(t, text, "x?: ")
	require.Contains(t, text, "int32")
	require.Contains(t, text, "string")
	require.Regexp(t, `x\?: (int32 \| string|string \| int32)`, text)
	require.Contains(t, text, "...Record<")
	require.Contains(t, text, "// "+approxAllOfComment)
	compileTSP(t, got)
}

func TestSchemaDiamondAllOfAliasChainMemoized(t *testing.T) {
	t.Parallel()
	const depth = 36
	doc := diamondAllOfChainDoc(depth)
	start := time.Now()
	got, err := Marshal(doc)
	require.NoError(t, err)
	require.Less(t, time.Since(start), 3*time.Second, "diamond allOf chain must not resolve exponentially")
	text := string(got)
	require.Contains(t, text, "model A0 {")
	require.Contains(t, text, "p0: string")
	require.Contains(t, text, fmt.Sprintf("model A%d {", depth))
	require.Contains(t, text, fmt.Sprintf("p%d: string", depth))
	require.Contains(t, text, fmt.Sprintf("alias L%d = L%d & A%d;", depth, depth-1, depth))
	require.Contains(t, text, "alias L1 = A0 & A1;")
}

func TestSchemaAllOfUnicodePropertyRetained(t *testing.T) {
	t.Parallel()
	doc := unicodeCafeAllOfDoc()
	got, err := Marshal(doc)
	require.NoError(t, err)
	text := string(got)
	require.Contains(t, text, "café: string")
	require.NotContains(t, text, "café?:")
	require.Contains(t, text, "id: string")
	require.NotContains(t, text, "id?:")
	require.NotContains(t, text, "...Record<unknown>")
	compileTSP(t, got)
}

func TestParseInlineModel_UnicodeIdentAndDecorator(t *testing.T) {
	t.Parallel()
	sh, ok := parseInlineModel("{ café: string; id: string }")
	require.True(t, ok)
	require.True(t, sh.ok)
	require.Equal(t, []propDecl{
		{name: "café", required: true, typ: "string"},
		{name: "id", required: true, typ: "string"},
	}, sh.props)

	sh, ok = parseInlineModel("{ @café(\"n\") id: string }")
	require.True(t, ok)
	require.Equal(t, []propDecl{{name: "id", required: true, typ: "string"}}, sh.props)
}

func TestSplitIdent_Unicode(t *testing.T) {
	t.Parallel()
	name, rest, ok := splitIdent("café: string")
	require.True(t, ok)
	require.Equal(t, "café", name)
	require.Equal(t, ": string", rest)
}

func TestSchemaBoundedClosedAlternativeKeepsDeclaredType(t *testing.T) {
	t.Parallel()
	doc := schemaDoc("ClosedAlt", boundedClosedAltSchema())
	got, err := Marshal(doc)
	require.NoError(t, err)
	text := string(got)
	require.Contains(t, text, "x?: int32")
	require.NotRegexp(t, `x\?: int32 \| unknown`, text)
	require.NotRegexp(t, `x\?: unknown \| int32`, text)
	require.Contains(t, text, "// "+approxAllOfComment)
	compileTSP(t, got)
}

func TestSchemaBoundedClosedEmptyAlternativeKeepsDeclaredType(t *testing.T) {
	t.Parallel()
	doc := schemaDoc("ClosedEmpty", boundedClosedEmptyAltSchema())
	got, err := Marshal(doc)
	require.NoError(t, err)
	text := string(got)
	require.Contains(t, text, "x?: int32")
	require.NotRegexp(t, `x\?: int32 \| unknown`, text)
	require.NotRegexp(t, `x\?: unknown \| int32`, text)
	require.Contains(t, text, "// "+approxAllOfComment)
	compileTSP(t, got)
}

func TestSchemaBoundedOpenAlternativeStillUnknown(t *testing.T) {
	t.Parallel()
	doc := boundedOpenAltDoc()
	got, err := Marshal(doc)
	require.NoError(t, err)
	text := string(got)
	require.Regexp(t, `x\?: (int32 \| unknown|unknown \| int32)`, text)
}

func boundedOpenAltSchema() *openapi3.Schema {
	allOf := openapi3.SchemaRefs{
		{Value: &openapi3.Schema{
			AnyOf: openapi3.SchemaRefs{
				{Value: &openapi3.Schema{
					Type:       &openapi3.Types{openapi3.TypeObject},
					Properties: openapi3.Schemas{"x": {Value: openapi3.NewIntegerSchema()}},
					Required:   []string{"x"},
				}},
				{Value: &openapi3.Schema{
					Type:       &openapi3.Types{openapi3.TypeObject},
					Properties: openapi3.Schemas{"y": {Value: openapi3.NewStringSchema()}},
					Required:   []string{"y"},
				}},
			},
		}},
	}
	for i := 0; i < 6; i++ {
		allOf = append(allOf, twoWayRequiredUnion(
			fmt.Sprintf("a%d", i), fmt.Sprintf("b%d", i),
			openapi3.NewStringSchema(), openapi3.NewStringSchema(),
		))
	}
	return &openapi3.Schema{AllOf: allOf}
}

func boundedOpenAltDoc() *openapi3.T {
	return schemaDoc("OpenAlt", boundedOpenAltSchema())
}

func additionalPropsFalse() openapi3.AdditionalProperties {
	f := false
	return openapi3.AdditionalProperties{Has: &f}
}

func closedObject(props openapi3.Schemas, required []string) *openapi3.Schema {
	return &openapi3.Schema{
		Type:                 &openapi3.Types{openapi3.TypeObject},
		Properties:           props,
		Required:             required,
		AdditionalProperties: additionalPropsFalse(),
	}
}

func boundedClosedAltSchema() *openapi3.Schema {
	allOf := openapi3.SchemaRefs{
		{Value: &openapi3.Schema{
			AnyOf: openapi3.SchemaRefs{
				{Value: closedObject(openapi3.Schemas{"x": {Value: openapi3.NewIntegerSchema()}}, []string{"x"})},
				{Value: closedObject(openapi3.Schemas{"y": {Value: openapi3.NewStringSchema()}}, []string{"y"})},
			},
		}},
	}
	for i := 0; i < 6; i++ {
		a := fmt.Sprintf("a%d", i)
		b := fmt.Sprintf("b%d", i)
		allOf = append(allOf, &openapi3.SchemaRef{Value: &openapi3.Schema{
			AnyOf: openapi3.SchemaRefs{
				{Value: closedObject(openapi3.Schemas{a: {Value: openapi3.NewStringSchema()}}, []string{a})},
				{Value: closedObject(openapi3.Schemas{b: {Value: openapi3.NewStringSchema()}}, []string{b})},
			},
		}})
	}
	return &openapi3.Schema{AllOf: allOf}
}

func boundedClosedEmptyAltSchema() *openapi3.Schema {
	allOf := openapi3.SchemaRefs{
		{Value: &openapi3.Schema{
			AnyOf: openapi3.SchemaRefs{
				{Value: closedObject(openapi3.Schemas{"x": {Value: openapi3.NewIntegerSchema()}}, []string{"x"})},
				{Value: closedObject(nil, nil)},
			},
		}},
	}
	for i := 0; i < 6; i++ {
		a := fmt.Sprintf("a%d", i)
		b := fmt.Sprintf("b%d", i)
		allOf = append(allOf, &openapi3.SchemaRef{Value: &openapi3.Schema{
			AnyOf: openapi3.SchemaRefs{
				{Value: closedObject(openapi3.Schemas{a: {Value: openapi3.NewStringSchema()}}, []string{a})},
				{Value: closedObject(openapi3.Schemas{b: {Value: openapi3.NewStringSchema()}}, []string{b})},
			},
		}})
	}
	return &openapi3.Schema{AllOf: allOf}
}

func recordSpreadUnionBoundedDoc() *openapi3.T {
	allOf := openapi3.SchemaRefs{
		{Value: &openapi3.Schema{
			AnyOf: openapi3.SchemaRefs{
				{Value: &openapi3.Schema{
					Type: &openapi3.Types{openapi3.TypeObject},
					AdditionalProperties: openapi3.AdditionalProperties{
						Schema: &openapi3.SchemaRef{Value: openapi3.NewStringSchema()},
					},
				}},
				{Value: &openapi3.Schema{
					Type: &openapi3.Types{openapi3.TypeObject},
					Properties: openapi3.Schemas{
						"x": {Value: openapi3.NewIntegerSchema()},
					},
					Required: []string{"x"},
				}},
			},
		}},
	}
	for i := 0; i < 6; i++ {
		allOf = append(allOf, twoWayRequiredUnion(
			fmt.Sprintf("a%d", i), fmt.Sprintf("b%d", i),
			openapi3.NewStringSchema(), openapi3.NewStringSchema(),
		))
	}
	return schemaDoc("WideRecord", &openapi3.Schema{AllOf: allOf})
}

func unicodeCafeAllOfDoc() *openapi3.T {
	return &openapi3.T{
		Info: &openapi3.Info{Title: "S"},
		Components: &openapi3.Components{
			Schemas: openapi3.Schemas{
				"Mix": {Value: &openapi3.Schema{
					AllOf: openapi3.SchemaRefs{
						{Value: &openapi3.Schema{
							Type: &openapi3.Types{openapi3.TypeObject},
							Properties: openapi3.Schemas{
								"café": {Value: openapi3.NewStringSchema()},
							},
							Required: []string{"café"},
						}},
						{Value: &openapi3.Schema{
							Type: &openapi3.Types{openapi3.TypeObject},
							Properties: openapi3.Schemas{
								"id": {Value: openapi3.NewStringSchema()},
							},
							Required: []string{"id"},
						}},
					},
				}},
			},
		},
	}
}

func diamondAllOfChainDoc(depth int) *openapi3.T {
	schemas := make(openapi3.Schemas, depth*2+1)
	schemas["A0"] = &openapi3.SchemaRef{Value: &openapi3.Schema{
		Type: &openapi3.Types{openapi3.TypeObject},
		Properties: openapi3.Schemas{
			"p0": {Value: openapi3.NewStringSchema()},
		},
		Required: []string{"p0"},
	}}
	prev := "A0"
	for i := 1; i <= depth; i++ {
		aName := fmt.Sprintf("A%d", i)
		lName := fmt.Sprintf("L%d", i)
		pName := fmt.Sprintf("p%d", i)
		schemas[aName] = &openapi3.SchemaRef{Value: &openapi3.Schema{
			Type: &openapi3.Types{openapi3.TypeObject},
			Properties: openapi3.Schemas{
				pName: {Value: openapi3.NewStringSchema()},
			},
			Required: []string{pName},
		}}
		schemas[lName] = &openapi3.SchemaRef{Value: &openapi3.Schema{
			AllOf: openapi3.SchemaRefs{
				{Ref: "#/components/schemas/" + prev},
				{Ref: "#/components/schemas/" + aName},
			},
		}}
		prev = lName
	}
	return &openapi3.T{
		Info:       &openapi3.Info{Title: "S"},
		Components: &openapi3.Components{Schemas: schemas},
	}
}

func twoWayRequiredUnion(a, b string, aSchema, bSchema *openapi3.Schema) *openapi3.SchemaRef {
	return &openapi3.SchemaRef{Value: &openapi3.Schema{
		AnyOf: openapi3.SchemaRefs{
			{Value: &openapi3.Schema{
				Type:       &openapi3.Types{openapi3.TypeObject},
				Properties: openapi3.Schemas{a: {Value: aSchema}},
				Required:   []string{a},
			}},
			{Value: &openapi3.Schema{
				Type:       &openapi3.Types{openapi3.TypeObject},
				Properties: openapi3.Schemas{b: {Value: bSchema}},
				Required:   []string{b},
			}},
		},
	}}
}

func TestSchemaCyclicAllOfShapeCacheRetainsRequiredOnLaterDecl(t *testing.T) {
	t.Parallel()
	obj := func(required []string, props ...string) *openapi3.Schema {
		s := &openapi3.Schema{
			Type:       &openapi3.Types{openapi3.TypeObject},
			Properties: openapi3.Schemas{},
			Required:   required,
		}
		for _, p := range props {
			s.Properties[p] = &openapi3.SchemaRef{Value: openapi3.NewStringSchema()}
		}
		return s
	}
	doc := &openapi3.T{
		Info: &openapi3.Info{Title: "S"},
		Components: &openapi3.Components{
			Schemas: openapi3.Schemas{
				"A": {Value: &openapi3.Schema{
					AllOf: openapi3.SchemaRefs{
						{Ref: "#/components/schemas/B"},
						{Value: obj([]string{"a", "b"}, "a", "b")},
					},
				}},
				"B": {Value: &openapi3.Schema{
					AllOf: openapi3.SchemaRefs{
						{Ref: "#/components/schemas/A"},
						{Value: obj([]string{"b"}, "b")},
					},
				}},
				"D": {Value: &openapi3.Schema{
					AllOf: openapi3.SchemaRefs{
						{Ref: "#/components/schemas/B"},
						{Value: obj([]string{"b"}, "b")},
					},
				}},
			},
		},
	}
	got, err := Marshal(doc)
	require.NoError(t, err)
	text := string(got)
	require.Less(t, strings.Index(text, "alias A"), strings.Index(text, "alias B"))
	require.Less(t, strings.Index(text, "alias B"), strings.Index(text, "alias D"))
	dLine := ""
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(line, "alias D = ") {
			dLine = line
			break
		}
	}
	require.NotEmpty(t, dLine, "missing alias D in:\n%s", text)
	require.Contains(t, dLine, "a: string")
	require.NotContains(t, dLine, "a?:")
}

func TestSchemaCyclicComponentRefInComposition(t *testing.T) {
	t.Parallel()
	doc := compositionDoc(map[string]*openapi3.SchemaRef{
		"Ping": {Ref: "#/components/schemas/Pong"},
		"Pong": {Ref: "#/components/schemas/Ping"},
		"LoopA": {Value: &openapi3.Schema{
			AllOf: openapi3.SchemaRefs{{Ref: "#/components/schemas/LoopB"}},
		}},
		"LoopB": {Value: &openapi3.Schema{
			AllOf: openapi3.SchemaRefs{{Ref: "#/components/schemas/LoopA"}},
		}},
		"Mix": {Value: &openapi3.Schema{
			AllOf: openapi3.SchemaRefs{
				{Ref: "#/components/schemas/Base"},
				{Ref: "#/components/schemas/Ping"},
				{Ref: "#/components/schemas/LoopA"},
			},
			OneOf: openapi3.SchemaRefs{
				{Ref: "#/components/schemas/Cat"},
				{Ref: "#/components/schemas/Dog"},
			},
		}},
	})
	got, err := Marshal(doc)
	require.NoError(t, err)
	text := string(got)
	require.Contains(t, text, "alias Mix = (Base & Cat) | (Base & Dog);")
	require.NotContains(t, text, "Base & Ping")
	require.NotContains(t, text, "Base & LoopA")
	// Circular aliases (Ping/Pong, LoopA/LoopB) are dropped from Mix; tsp
	// rejects those alias cycles, so this case does not compileTSP.
}

func schemaDoc(name string, s *openapi3.Schema) *openapi3.T {
	return &openapi3.T{
		Info: &openapi3.Info{Title: "S"},
		Components: &openapi3.Components{
			Schemas: openapi3.Schemas{
				name: &openapi3.SchemaRef{Value: s},
			},
		},
	}
}

func compositionDoc(extra openapi3.Schemas) *openapi3.T {
	base := &openapi3.Schema{
		Type: &openapi3.Types{openapi3.TypeObject},
		Properties: openapi3.Schemas{
			"id": &openapi3.SchemaRef{Value: openapi3.NewStringSchema()},
		},
		Required: []string{"id"},
	}
	cat := &openapi3.Schema{
		Type: &openapi3.Types{openapi3.TypeObject},
		Properties: openapi3.Schemas{
			"meow": &openapi3.SchemaRef{Value: &openapi3.Schema{Type: &openapi3.Types{openapi3.TypeBoolean}}},
		},
		Required: []string{"meow"},
	}
	dog := &openapi3.Schema{
		Type: &openapi3.Types{openapi3.TypeObject},
		Properties: openapi3.Schemas{
			"bark": &openapi3.SchemaRef{Value: &openapi3.Schema{Type: &openapi3.Types{openapi3.TypeBoolean}}},
		},
		Required: []string{"bark"},
	}
	schemas := openapi3.Schemas{
		"Base": {Value: base},
		"Cat":  {Value: cat},
		"Dog":  {Value: dog},
	}
	for name, ref := range extra {
		schemas[name] = ref
	}
	return &openapi3.T{
		Info:       &openapi3.Info{Title: "S"},
		Components: &openapi3.Components{Schemas: schemas},
	}
}
