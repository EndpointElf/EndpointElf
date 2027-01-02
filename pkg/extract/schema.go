package extract

import (
	"fmt"
	"go/types"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

func (p *Program) schemaOf(t types.Type, schemas map[string]*Schema) *Schema {
	return p.schemaOfTag(t, schemas, "json")
}

// schemaOfEncode builds the JSON schema produced by encoding t, including
// inferred user-defined MarshalJSON methods. Request/decode schemas use
// schemaOf / schemaOfTag so MarshalJSON cannot change input shapes.
func (p *Program) schemaOfEncode(t types.Type, schemas map[string]*Schema) *Schema {
	// Top-level values passed through interface{} are not addressable, so a
	// pointer-receiver MarshalJSON is not called. *T and later pointer
	// steps mark the pointed-to value as addressable.
	return p.schemaOfEncodeAddr(t, schemas, false)
}

// schemaOfEncodeAddr is schemaOfEncode with an explicit addressability flag.
// Callers that already dereferenced *T (so the schema is not nullable) pass
// addr=true when the original value was a pointer.
func (p *Program) schemaOfEncodeAddr(t types.Type, schemas map[string]*Schema, addr bool) *Schema {
	return p.schemaOfVisited(t, schemas, make(map[string]bool), "json", true, addr, false)
}

func (p *Program) schemaOfTag(t types.Type, schemas map[string]*Schema, tagKey string) *Schema {
	if tagKey == "" {
		tagKey = "json"
	}
	return p.schemaOfVisited(t, schemas, make(map[string]bool), tagKey, false, false, false)
}

// schemaOfGinRequest is schemaOfTag using Gin's binding validation for
// required properties: a field is required only when binding:"required"
// unconditionally requires it. Nested request structs use the same rule.
func (p *Program) schemaOfGinRequest(t types.Type, schemas map[string]*Schema, tagKey string) *Schema {
	if tagKey == "" {
		tagKey = "json"
	}
	return p.schemaOfVisited(t, schemas, make(map[string]bool), tagKey, false, false, true)
}

func (p *Program) schemaOfVisited(t types.Type, schemas map[string]*Schema, visiting map[string]bool, tagKey string, encode, addr, bindReq bool) *Schema {
	if t == nil {
		return &Schema{Type: "object"}
	}
	t = types.Unalias(t)

	switch t := t.(type) {
	case *types.Pointer:
		s := p.schemaOfVisited(t.Elem(), schemas, visiting, tagKey, encode, true, bindReq)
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
		return &Schema{Type: "array", Items: p.schemaOfVisited(t.Elem(), schemas, visiting, tagKey, encode, true, bindReq)}
	case *types.Array:
		if b, ok := t.Elem().(*types.Basic); ok && b.Kind() == types.Byte {
			return &Schema{Type: "string", Format: "byte"}
		}
		return &Schema{Type: "array", Items: p.schemaOfVisited(t.Elem(), schemas, visiting, tagKey, encode, addr, bindReq)}
	case *types.Map:
		return &Schema{Type: "object", Additional: p.schemaOfVisited(t.Elem(), schemas, visiting, tagKey, encode, false, bindReq)}
	case *types.Basic:
		return schemaFromBasic(t)
	case *types.Interface:
		if t.Empty() {
			// any / interface{} can hold any JSON value, including null.
			// Mapping it to {type: object} makes map[string]any (and gin.H)
			// additionalProperties reject strings and numbers. OAS 3.0
			// still requires nullable to accept JSON null.
			return &Schema{Nullable: true}
		}
		return &Schema{Type: "object"}
	case *types.Named:
		return p.schemaNamed(t, schemas, visiting, tagKey, encode, addr, bindReq)
	case *types.Struct:
		return p.schemaStruct(t, "", schemas, visiting, tagKey, encode, addr, bindReq)
	case *types.Alias:
		return p.schemaOfVisited(t.Rhs(), schemas, visiting, tagKey, encode, addr, bindReq)
	case *types.TypeParam:
		return &Schema{Type: "object"}
	case *types.Chan, *types.Signature, *types.Tuple:
		return nil
	}
	return &Schema{Type: "object"}
}

func (p *Program) schemaNamed(named *types.Named, schemas map[string]*Schema, visiting map[string]bool, tagKey string, encode, addr, bindReq bool) *Schema {
	if named.Obj() == nil {
		return p.schemaOfVisited(named.Underlying(), schemas, visiting, tagKey, encode, addr, bindReq)
	}
	pkgPath := ""
	if named.Obj().Pkg() != nil {
		pkgPath = named.Obj().Pkg().Path()
	}
	name := named.Obj().Name()
	key, instName := namedSchemaIdentity(named)
	if instName != "" {
		name = instName
	}

	if s := wellKnownSchema(pkgPath, named.Obj().Name()); s != nil {
		return s
	}

	jsonTag := tagKey == "" || tagKey == "json"
	if encode && jsonTag {
		// Local Aux embedding the receiver must expand fields instead of
		// re-entering the receiver's MarshalJSON. Other local types may use
		// a promoted MarshalJSON (json.Marshal of a local wrapper).
		if isLocalNamed(named) && p.localEmbedsCurrentRecv(named) {
			return p.schemaOfLocalNamed(named, schemas, visiting, tagKey, encode, addr, bindReq)
		}
		if s := p.tryNamedMarshalJSON(named, schemas, visiting, addr); s != nil {
			return s
		}
		if len(p.marshalJSONRecv) > 0 && isLocalNamed(named) {
			return p.schemaOfLocalNamed(named, schemas, visiting, tagKey, encode, addr, bindReq)
		}
		if p.isMarshalJSONAlias(named) {
			return p.schemaOfVisited(named.Underlying(), schemas, visiting, tagKey, encode, addr, bindReq)
		}
	}

	// Don't put basic named types (type UserID string) in components unless they're structs.
	switch u := named.Underlying().(type) {
	case *types.Basic:
		s := schemaFromBasic(u)
		s.Name = name
		return s
	case *types.Slice, *types.Array, *types.Map, *types.Pointer:
		return p.schemaOfVisited(u, schemas, visiting, tagKey, encode, addr, bindReq)
	}

	// Form/xml field names can differ from json; keep those representations
	// out of the JSON component set so correcting one cannot change the other.
	if tagKey != "" && tagKey != "json" {
		visitKey := key + "#" + tagKey
		if bindReq {
			visitKey += ginRequestCacheSuffix
		}
		if visiting[visitKey] {
			return &Schema{Type: "object"}
		}
		visiting[visitKey] = true
		s := p.schemaOfVisited(named.Underlying(), schemas, visiting, tagKey, encode, addr, bindReq)
		delete(visiting, visitKey)
		if s == nil {
			return &Schema{Type: "object"}
		}
		return s
	}

	if bindReq && jsonTag && !encode {
		return p.schemaNamedGinRequest(named, schemas, visiting, tagKey, encode, addr, key, pkgPath, name)
	}

	if p.schemaKeys == nil {
		p.schemaKeys = map[string]string{}
	}
	// Decode/struct uses key. JSON encode uses key#encode only when this
	// type transitively contains a user MarshalJSON (so Envelope{Stamp}
	// cannot reuse a request component). Types without custom marshalers
	// keep a single shared component. Pointer-only marshalers also split
	// addressable vs value encodings (#encode vs #encode#val).
	cacheKey := key
	if encode && jsonTag && p.typeHasCustomMarshalJSON(named, addr) {
		cacheKey = key + marshalJSONCacheSuffix(addr)
	}
	if comp, ok := p.schemaKeys[cacheKey]; ok {
		return &Schema{Ref: comp}
	}
	comp := componentName(pkgPath, name, schemas)
	p.schemaKeys[cacheKey] = comp
	if visiting[cacheKey] {
		return &Schema{Ref: comp}
	}
	if existing, ok := schemas[comp]; ok && existing != nil {
		return &Schema{Ref: comp}
	}

	visiting[cacheKey] = true
	// Placeholder so recursive fields can ref this type.
	schemas[comp] = &Schema{Name: comp, Type: "object"}

	s := p.schemaOfVisited(named.Underlying(), schemas, visiting, tagKey, encode, addr, bindReq)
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
	delete(visiting, cacheKey)
	return &Schema{Ref: comp}
}

const ginRequestCacheSuffix = "#ginreq"

// schemaNamedGinRequest builds a JSON component for a Gin request body.
// Binding-required properties can differ from the omitempty/omitzero
// response rule. When they do, the request uses a separate TypeRequest
// component so the shared response schema is not mutated. When they match,
// the existing component is reused.
func (p *Program) schemaNamedGinRequest(named *types.Named, schemas map[string]*Schema, visiting map[string]bool, tagKey string, encode, addr bool, key, pkgPath, name string) *Schema {
	if p.schemaKeys == nil {
		p.schemaKeys = map[string]string{}
	}
	cacheKey := key + ginRequestCacheSuffix
	if comp, ok := p.schemaKeys[cacheKey]; ok {
		return &Schema{Ref: comp}
	}

	var comp string
	if p.ginRequestRequiredDiffers(named, tagKey, map[string]bool{}) {
		comp = componentName(pkgPath, name+"Request", schemas)
		if p.ginRequestNames == nil {
			p.ginRequestNames = map[string]string{}
		}
		p.ginRequestNames[comp] = name
	} else {
		def := p.schemaNamed(named, schemas, visiting, tagKey, encode, addr, false)
		if def != nil && def.Ref != "" {
			p.schemaKeys[cacheKey] = def.Ref
			return def
		}
		comp = componentName(pkgPath, name, schemas)
	}
	p.schemaKeys[cacheKey] = comp
	if visiting[cacheKey] {
		return &Schema{Ref: comp}
	}
	if existing, ok := schemas[comp]; ok && existing != nil {
		return &Schema{Ref: comp}
	}

	visiting[cacheKey] = true
	schemas[comp] = &Schema{Name: comp, Type: "object"}

	s := p.schemaOfVisited(named.Underlying(), schemas, visiting, tagKey, encode, addr, true)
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
	delete(visiting, cacheKey)
	return &Schema{Ref: comp}
}

// reclaimGinRequestOnlySchemas renames TypeRequest back to Type when the
// type was never used as a response. Dual-use types whose required sets
// differ keep both components. Traversal order of request vs response
// does not change the final names.
func (p *Program) reclaimGinRequestOnlySchemas(schemas map[string]*Schema, routes []Route) {
	if p == nil || p.ginRequestNames == nil || len(schemas) == 0 {
		return
	}
	comps := make([]string, 0, len(p.ginRequestNames))
	for comp := range p.ginRequestNames {
		comps = append(comps, comp)
	}
	sort.Strings(comps)
	for _, comp := range comps {
		orig := p.ginRequestNames[comp]
		if orig == "" || comp != orig+"Request" {
			continue
		}
		if _, exists := schemas[orig]; exists {
			continue
		}
		sch := schemas[comp]
		if sch == nil {
			continue
		}
		sch.Name = orig
		schemas[orig] = sch
		delete(schemas, comp)
		rewriteSchemaName(schemas, routes, comp, orig)
		for k, v := range p.schemaKeys {
			if v == comp {
				p.schemaKeys[k] = orig
			}
		}
		delete(p.ginRequestNames, comp)
	}
}

func rewriteSchemaName(schemas map[string]*Schema, routes []Route, old, new string) {
	seen := map[*Schema]bool{}
	for _, s := range schemas {
		rewriteSchemaRef(s, old, new, seen)
	}
	for i := range routes {
		rewriteRouteSchemaRefs(&routes[i], old, new, seen)
	}
}

func rewriteRouteSchemaRefs(r *Route, old, new string, seen map[*Schema]bool) {
	if r == nil {
		return
	}
	rewriteBodySchemaRefs(r.RequestBody, old, new, seen)
	for i := range r.Responses {
		rewriteBodySchemaRefs(r.Responses[i].Body, old, new, seen)
	}
	for i := range r.Params {
		rewriteSchemaRef(r.Params[i].Schema, old, new, seen)
	}
}

func rewriteBodySchemaRefs(b *Body, old, new string, seen map[*Schema]bool) {
	if b == nil {
		return
	}
	rewriteSchemaRef(b.Schema, old, new, seen)
	for _, alt := range b.Alternates {
		rewriteBodySchemaRefs(alt, old, new, seen)
	}
}

func rewriteSchemaRef(s *Schema, old, new string, seen map[*Schema]bool) {
	if s == nil || seen[s] {
		return
	}
	seen[s] = true
	if s.Ref == old {
		s.Ref = new
	}
	if s.Name == old {
		s.Name = new
	}
	for i := range s.Properties {
		rewriteSchemaRef(s.Properties[i].Schema, old, new, seen)
	}
	rewriteSchemaRef(s.Items, old, new, seen)
	rewriteSchemaRef(s.Additional, old, new, seen)
	for _, o := range s.OneOf {
		rewriteSchemaRef(o, old, new, seen)
	}
	for _, a := range s.AnyOf {
		rewriteSchemaRef(a, old, new, seen)
	}
}

func (p *Program) ginRequestRequiredDiffers(t types.Type, tagKey string, seen map[string]bool) bool {
	if t == nil {
		return false
	}
	t = types.Unalias(t)
	switch t := t.(type) {
	case *types.Pointer:
		return p.ginRequestRequiredDiffers(t.Elem(), tagKey, seen)
	case *types.Slice:
		return p.ginRequestRequiredDiffers(t.Elem(), tagKey, seen)
	case *types.Array:
		return p.ginRequestRequiredDiffers(t.Elem(), tagKey, seen)
	case *types.Map:
		return p.ginRequestRequiredDiffers(t.Elem(), tagKey, seen)
	case *types.Named:
		if t.Obj() == nil {
			return p.ginRequestRequiredDiffers(t.Underlying(), tagKey, seen)
		}
		pkgPath := ""
		if t.Obj().Pkg() != nil {
			pkgPath = t.Obj().Pkg().Path()
		}
		if wellKnownSchema(pkgPath, t.Obj().Name()) != nil || isRawJSONType(pkgPath, t.Obj().Name()) {
			return false
		}
		key, _ := namedSchemaIdentity(t)
		if seen[key] {
			return false
		}
		seen[key] = true
		switch u := t.Underlying().(type) {
		case *types.Struct:
			return p.ginRequestStructRequiredDiffers(u, tagKey, seen)
		case *types.Slice, *types.Array, *types.Map, *types.Pointer:
			return p.ginRequestRequiredDiffers(u, tagKey, seen)
		}
		return false
	case *types.Struct:
		structKey := "struct:" + fmt.Sprintf("%p", t)
		if seen[structKey] {
			return false
		}
		seen[structKey] = true
		return p.ginRequestStructRequiredDiffers(t, tagKey, seen)
	case *types.Alias:
		return p.ginRequestRequiredDiffers(t.Rhs(), tagKey, seen)
	}
	return false
}

func (p *Program) ginRequestStructRequiredDiffers(st *types.Struct, tagKey string, seen map[string]bool) bool {
	for i := 0; i < st.NumFields(); i++ {
		field := st.Field(i)
		if field.Name() == "XMLName" {
			continue
		}
		if !field.Exported() && !field.Embedded() {
			continue
		}
		tag := st.Tag(i)
		jsonName, opts, skip := fieldNameForSchemaTag(tag, field.Name(), tagKey)
		if skip || jsonName == "-" {
			continue
		}
		if schemaFlattenEmbedded(field, tag, jsonName, tagKey, opts) {
			if p.ginRequestRequiredDiffers(field.Type(), tagKey, seen) {
				return true
			}
			continue
		}
		if field.Exported() {
			defReq := !opts.omitempty && !opts.omitzero
			if defReq != ginBindingRequired(tag) {
				return true
			}
		}
		if p.ginRequestRequiredDiffers(field.Type(), tagKey, seen) {
			return true
		}
	}
	return false
}

func (p *Program) namedDoc(named *types.Named) string {
	// Best-effort: we don't always have AST for the type.
	return ""
}

func (p *Program) schemaStruct(st *types.Struct, name string, schemas map[string]*Schema, visiting map[string]bool, tagKey string, encode, addr, bindReq bool) *Schema {
	if tagKey != "" && tagKey != "json" {
		structKey := tagKey + "\x00struct:" + fmt.Sprintf("%p", st)
		if bindReq {
			structKey += ginRequestCacheSuffix
		}
		if visiting[structKey] {
			return &Schema{Type: "object"}
		}
		visiting[structKey] = true
		defer delete(visiting, structKey)
	}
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
		jsonName, opts, skip := fieldNameForSchemaTag(tag, field.Name(), tagKey)
		if skip || jsonName == "-" {
			continue
		}
		if schemaFlattenEmbedded(field, tag, jsonName, tagKey, opts) {
			fieldT := deref(types.Unalias(field.Type()))
			var emb *Schema
			if encode && p.isCurrentMarshalRecv(fieldT) {
				// Aux embeds File while File.MarshalJSON is being inferred.
				// Re-entering the named type hits the empty placeholder and
				// drops File's fields; expand the receiver's underlying fields.
				if named, ok := types.Unalias(fieldT).(*types.Named); ok {
					emb = p.schemaOfVisited(named.Underlying(), schemas, visiting, tagKey, encode, addr, bindReq)
				}
			}
			if emb == nil {
				emb = p.schemaOfVisited(fieldT, schemas, visiting, tagKey, encode, addr, bindReq)
			}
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
		fs := p.schemaOfVisited(field.Type(), schemas, visiting, tagKey, encode, addr, bindReq)
		if fs == nil {
			continue
		}
		s.Properties = append(s.Properties, Prop{Name: jsonName, Schema: fs})
		if field.Exported() && fieldRequiredForSchema(tag, opts, bindReq) {
			required = append(required, jsonName)
		}
	}
	s.Required = unique(required)
	return s
}

func schemaFlattenEmbedded(field *types.Var, tag, jsonName, tagKey string, opts jsonOpts) bool {
	if field == nil || !field.Embedded() || !isStructLike(field.Type()) {
		return false
	}
	if tagKey == "" || tagKey == "json" {
		// encoding/json nests an embedded struct that has an explicit tag
		// name, even when that name equals the Go field name.
		explicit, _, hasJSON := lookupStructTag(tag, "json")
		return !hasJSON || explicit == ""
	}
	if (tagKey == "yaml" || tagKey == "bson") && opts.inline {
		// YAML/BSON `,inline` still uses the lowercase fallback name, so
		// jsonName != field.Name(). TOML's inline option is table
		// formatting, not field promotion.
		return true
	}
	return jsonName == field.Name()
}

func fieldRequiredForSchema(tag string, opts jsonOpts, bindReq bool) bool {
	if bindReq {
		return ginBindingRequired(tag)
	}
	return !opts.omitempty && !opts.omitzero
}

func fieldNameForSchemaTag(tag, fieldName, tagKey string) (string, jsonOpts, bool) {
	// encoding/xml and gin form binding use only their own tag (or the Go
	// field name). Do not fall back to json, which parseFieldTag would do.
	if tagKey == "form" || tagKey == "xml" {
		name, opts, ok := lookupStructTag(tag, tagKey)
		if ok {
			if name == "-" {
				return "", opts, true
			}
			if name == "" {
				return fieldName, opts, false
			}
			return name, opts, false
		}
		return fieldName, jsonOpts{}, false
	}
	switch tagKey {
	case "yaml":
		// goccy/go-yaml: yaml tag, then json tag, then lowercased Go name.
		return decoderFieldName(tag, fieldName, "yaml", true, true)
	case "toml":
		// pelletier/go-toml v2: toml tag, then the Go field name. No json.
		return decoderFieldName(tag, fieldName, "toml", false, false)
	case "bson":
		// mongo-driver bson.Unmarshal (Gin's BSON binding): bson tag, then
		// lowercased Go name. Gin does not enable UseJSONStructTags.
		return decoderFieldName(tag, fieldName, "bson", false, true)
	}
	if tagKey == "" {
		tagKey = "json"
	}
	name, opts := parseFieldTag(tag, fieldName, tagKey)
	if name == "-" {
		return "", opts, true
	}
	return name, opts, false
}

func decoderFieldName(tag, fieldName, tagKey string, jsonFallback, lowerDefault bool) (string, jsonOpts, bool) {
	name, opts, ok := lookupStructTag(tag, tagKey)
	if !ok && jsonFallback {
		name, opts, ok = lookupStructTag(tag, "json")
	}
	fallback := fieldName
	if lowerDefault {
		fallback = strings.ToLower(fieldName)
	}
	if !ok {
		return fallback, jsonOpts{}, false
	}
	if name == "-" {
		return "", opts, true
	}
	if name == "" {
		return fallback, opts, false
	}
	return name, opts, false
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
	inline    bool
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
		case "inline":
			opts.inline = true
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
	case "encoding/json/jsontext":
		if name == "Value" {
			return wellKnownSchema("encoding/json", "RawMessage")
		}
	case "net/url":
		if name == "URL" {
			return &Schema{Type: "string", Format: "uri"}
		}
	}
	return nil
}

// isRawJSONType reports types that encode as raw JSON bytes rather than a
// base64 string. encoding/json.RawMessage is an alias of jsontext.Value on
// recent Go, so Unalias exposes the latter.
func isRawJSONType(pkgPath, name string) bool {
	if name == "RawMessage" && pkgPath == "encoding/json" {
		return true
	}
	return name == "Value" && pkgPath == "encoding/json/jsontext"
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
	for i := 2; ; i++ {
		n := base + strconv.Itoa(i)
		if _, exists := schemas[n]; !exists {
			return n
		}
	}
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
