package extract

import (
	"go/types"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

func (p *Program) schemaOf(t types.Type, schemas map[string]*Schema) *Schema {
	return p.schemaOfVisited(t, schemas, make(map[string]bool))
}

func (p *Program) schemaOfVisited(t types.Type, schemas map[string]*Schema, visiting map[string]bool) *Schema {
	if t == nil {
		return &Schema{Type: "object"}
	}
	t = types.Unalias(t)

	switch t := t.(type) {
	case *types.Pointer:
		s := p.schemaOfVisited(t.Elem(), schemas, visiting)
		if s != nil {
			cp := *s
			cp.Nullable = true
			return &cp
		}
		return &Schema{Type: "object", Nullable: true}
	case *types.Slice:
		if b, ok := t.Elem().(*types.Basic); ok && b.Kind() == types.Byte {
			return &Schema{Type: "string", Format: "byte"}
		}
		return &Schema{Type: "array", Items: p.schemaOfVisited(t.Elem(), schemas, visiting)}
	case *types.Array:
		if b, ok := t.Elem().(*types.Basic); ok && b.Kind() == types.Byte {
			return &Schema{Type: "string", Format: "byte"}
		}
		return &Schema{Type: "array", Items: p.schemaOfVisited(t.Elem(), schemas, visiting)}
	case *types.Map:
		return &Schema{Type: "object", Additional: p.schemaOfVisited(t.Elem(), schemas, visiting)}
	case *types.Basic:
		return schemaFromBasic(t)
	case *types.Interface:
		if t.Empty() {
			return &Schema{Type: "object"}
		}
		return &Schema{Type: "object"}
	case *types.Named:
		return p.schemaNamed(t, schemas, visiting)
	case *types.Struct:
		return p.schemaStruct(t, "", schemas, visiting)
	case *types.Alias:
		return p.schemaOfVisited(t.Rhs(), schemas, visiting)
	case *types.TypeParam:
		return &Schema{Type: "object"}
	case *types.Chan, *types.Signature, *types.Tuple:
		return nil
	}
	return &Schema{Type: "object"}
}

func (p *Program) schemaNamed(named *types.Named, schemas map[string]*Schema, visiting map[string]bool) *Schema {
	if named.Obj() == nil {
		return p.schemaOfVisited(named.Underlying(), schemas, visiting)
	}
	pkgPath := ""
	if named.Obj().Pkg() != nil {
		pkgPath = named.Obj().Pkg().Path()
	}
	name := named.Obj().Name()
	key := pkgPath + "." + name

	if s := wellKnownSchema(pkgPath, name); s != nil {
		return s
	}

	// Don't put basic named types (type UserID string) in components unless they're structs.
	switch u := named.Underlying().(type) {
	case *types.Basic:
		s := schemaFromBasic(u)
		s.Name = name
		return s
	case *types.Slice, *types.Array, *types.Map, *types.Pointer:
		return p.schemaOfVisited(u, schemas, visiting)
	}

	if p.schemaKeys == nil {
		p.schemaKeys = map[string]string{}
	}
	if comp, ok := p.schemaKeys[key]; ok {
		return &Schema{Ref: comp}
	}
	comp := componentName(pkgPath, name, schemas)
	p.schemaKeys[key] = comp
	if visiting[key] {
		return &Schema{Ref: comp}
	}
	if existing, ok := schemas[comp]; ok && existing != nil {
		return &Schema{Ref: comp}
	}

	visiting[key] = true
	// Placeholder so recursive fields can ref this type.
	schemas[comp] = &Schema{Name: comp, Type: "object"}

	s := p.schemaOfVisited(named.Underlying(), schemas, visiting)
	if s == nil {
		s = &Schema{Type: "object"}
	}
	s.Name = comp
	if named.Obj().Pkg() != nil {
		if doc := p.namedDoc(named); doc != "" {
			s.Description = doc
		}
	}
	schemas[comp] = s
	delete(visiting, key)
	return &Schema{Ref: comp}
}

func (p *Program) namedDoc(named *types.Named) string {
	// Best-effort: we don't always have AST for the type.
	return ""
}

func (p *Program) schemaStruct(st *types.Struct, name string, schemas map[string]*Schema, visiting map[string]bool) *Schema {
	s := &Schema{Name: name, Type: "object"}
	var required []string
	for i := 0; i < st.NumFields(); i++ {
		field := st.Field(i)
		if field.Name() == "XMLName" {
			continue
		}
		if !field.Exported() && !field.Embedded() {
			continue
		}
		tag := st.Tag(i)
		jsonName, opts := parseFieldTag(tag, field.Name(), "json")
		if jsonName == "-" {
			continue
		}
		if field.Embedded() && jsonName == field.Name() && isStructLike(field.Type()) {
			emb := p.schemaOfVisited(deref(field.Type()), schemas, visiting)
			if emb != nil && emb.Ref != "" {
				if ref, ok := schemas[emb.Ref]; ok {
					emb = ref
				}
			}
			if emb != nil && emb.Type == "object" {
				s.Properties = append(s.Properties, emb.Properties...)
				required = append(required, emb.Required...)
				continue
			}
		}
		fs := p.schemaOfVisited(field.Type(), schemas, visiting)
		if fs == nil {
			continue
		}
		s.Properties = append(s.Properties, Prop{Name: jsonName, Schema: fs})
		if !opts.omitempty && !opts.omitzero && field.Exported() {
			required = append(required, jsonName)
		}
	}
	s.Required = unique(required)
	return s
}

func isStructLike(t types.Type) bool {
	t = deref(types.Unalias(t))
	if _, ok := t.Underlying().(*types.Struct); ok {
		return true
	}
	return false
}

type jsonOpts struct {
	omitempty bool
	omitzero  bool
}

func parseFieldTag(tag, fieldName, prefer string) (string, jsonOpts) {
	order := []string{prefer}
	if prefer != "json" {
		order = append(order, "json")
	}
	if prefer != "xml" {
		order = append(order, "xml")
	}
	for _, key := range order {
		if name, opts, ok := lookupStructTag(tag, key); ok {
			if name == "" {
				name = fieldName
			}
			return name, opts
		}
	}
	return fieldName, jsonOpts{}
}

func lookupStructTag(tag, key string) (string, jsonOpts, bool) {
	prefix := key + `:"`
	i := strings.Index(tag, prefix)
	if i < 0 {
		return "", jsonOpts{}, false
	}
	rest := tag[i+len(prefix):]
	end := strings.IndexByte(rest, '"')
	if end < 0 {
		return "", jsonOpts{}, false
	}
	parts := strings.Split(rest[:end], ",")
	name := parts[0]
	var opts jsonOpts
	for _, p := range parts[1:] {
		switch p {
		case "omitempty":
			opts.omitempty = true
		case "omitzero":
			opts.omitzero = true
		}
	}
	return name, opts, true
}

func schemaFromBasic(t *types.Basic) *Schema {
	switch t.Kind() {
	case types.Bool, types.UntypedBool:
		return &Schema{Type: "boolean"}
	case types.Int, types.Int8, types.Int16, types.Int32, types.Int64,
		types.Uint, types.Uint8, types.Uint16, types.Uint32, types.Uint64, types.Uintptr,
		types.UntypedInt, types.UntypedRune:
		return &Schema{Type: "integer"}
	case types.Float32, types.Float64, types.UntypedFloat, types.Complex64, types.Complex128, types.UntypedComplex:
		return &Schema{Type: "number"}
	case types.String, types.UntypedString:
		return &Schema{Type: "string"}
	case types.UnsafePointer, types.Invalid, types.UntypedNil:
		return &Schema{Type: "object"}
	default:
		if t.Info()&types.IsInteger != 0 {
			return &Schema{Type: "integer"}
		}
		if t.Info()&types.IsFloat != 0 {
			return &Schema{Type: "number"}
		}
		if t.Info()&types.IsBoolean != 0 {
			return &Schema{Type: "boolean"}
		}
		if t.Info()&types.IsString != 0 {
			return &Schema{Type: "string"}
		}
		return &Schema{Type: "object"}
	}
}

func wellKnownSchema(pkgPath, name string) *Schema {
	switch pkgPath {
	case "time":
		if name == "Time" {
			return &Schema{Type: "string", Format: "date-time"}
		}
		if name == "Duration" {
			return &Schema{Type: "integer", Format: "int64"}
		}
	case "github.com/google/uuid", "github.com/gofrs/uuid", "github.com/gofrs/uuid/v5":
		if name == "UUID" {
			return &Schema{Type: "string", Format: "uuid"}
		}
	case "encoding/json":
		if name == "RawMessage" || name == "Number" {
			return &Schema{Type: "object"}
		}
	case "net/url":
		if name == "URL" {
			return &Schema{Type: "string", Format: "uri"}
		}
	}
	return nil
}

func componentName(pkgPath, name string, schemas map[string]*Schema) string {
	if name == "" {
		name = "Object"
	}
	if _, exists := schemas[name]; !exists {
		return name
	}
	// Collision: prefix with a PascalCase package segment and capitalize the type.
	pkg := defaultPkgName(pkgPath)
	if pkg != "" {
		alt := pascalIdent(pkg) + exportName(name)
		if alt != "" && alt != name {
			if _, exists := schemas[alt]; !exists {
				return alt
			}
		}
	}
	// Last resort: include more of the path, still PascalCase. If that name
	// is taken too, append a numeric suffix.
	base := pascalIdent(pkgPath) + exportName(name)
	if base == "" {
		base = name
	}
	if _, exists := schemas[base]; !exists {
		return base
	}
	for i := 2; i < 10000; i++ {
		n := base + strconv.Itoa(i)
		if _, exists := schemas[n]; !exists {
			return n
		}
	}
	return base
}

func exportName(s string) string {
	if s == "" {
		return s
	}
	r, size := utf8.DecodeRuneInString(s)
	return string(unicode.ToUpper(r)) + s[size:]
}

// pascalIdent converts a package path or path segment to PascalCase by
// splitting on '-', '_', '.', and '/' and capitalizing each part.
// The result contains only letters and digits so it stays within
// ^[a-zA-Z0-9._-]+$.
func pascalIdent(s string) string {
	var b strings.Builder
	start := true
	for _, r := range s {
		if r == '-' || r == '_' || r == '.' || r == '/' {
			start = true
			continue
		}
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			start = true
			continue
		}
		if start {
			b.WriteRune(unicode.ToUpper(r))
			start = false
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func unique(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(in))
	var out []string
	for _, s := range in {
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}
