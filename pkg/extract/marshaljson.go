package extract

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"strings"

	"golang.org/x/tools/go/packages"
)

const marshalJSONEncodeKeySuffix = "#encode"

const marshalJSONValueKeySuffix = "#encode#val"

const maxMarshalJSONDepth = 24

func marshalJSONCacheSuffix(addr bool) string {
	if addr {
		return marshalJSONEncodeKeySuffix
	}
	return marshalJSONValueKeySuffix
}

// marshalJSONNamedKey is the encode cache/visiting key for a named type.
// Function-local types include declaration identity so two locals both named
// wire, with different promoted MarshalJSON methods, do not share a component.
func marshalJSONNamedKey(named *types.Named, addr bool) string {
	key, _ := namedSchemaIdentity(named)
	if isLocalNamed(named) && named.Obj() != nil {
		key += fmt.Sprintf("#local%p", named.Obj())
	}
	return key + marshalJSONCacheSuffix(addr)
}

// tryNamedMarshalJSON infers a JSON schema from T.MarshalJSON when the
// method is user-defined and its returns can be understood offline.
// A nil result means the caller should keep the struct-field schema.
func (p *Program) tryNamedMarshalJSON(named *types.Named, schemas map[string]*Schema, visiting map[string]bool, addr bool) *Schema {
	if p == nil || named == nil || named.Obj() == nil {
		return nil
	}
	if namedWellKnown(named) {
		return nil
	}
	fn := lookupMarshalJSON(named, addr)
	if fn == nil {
		return nil
	}
	_, instName := namedSchemaIdentity(named)
	encodeKey := marshalJSONNamedKey(named, addr)
	if visiting[encodeKey] {
		if p.schemaKeys != nil {
			if comp, ok := p.schemaKeys[encodeKey]; ok {
				return &Schema{Ref: comp}
			}
		}
		return &Schema{Type: "object"}
	}
	if p.schemaKeys == nil {
		p.schemaKeys = map[string]string{}
	}
	if comp, ok := p.schemaKeys[encodeKey]; ok {
		return &Schema{Ref: comp}
	}

	pkgPath := ""
	if named.Obj().Pkg() != nil {
		pkgPath = named.Obj().Pkg().Path()
	}
	name := named.Obj().Name()
	if instName != "" {
		name = instName
	}
	comp := componentName(pkgPath, name, schemas)
	p.schemaKeys[encodeKey] = comp
	visiting[encodeKey] = true
	schemas[comp] = &Schema{Name: comp, Type: "object"}

	p.marshalJSONRecv = append(p.marshalJSONRecv, named)
	defer func() {
		p.marshalJSONRecv = p.marshalJSONRecv[:len(p.marshalJSONRecv)-1]
		delete(visiting, encodeKey)
	}()
	inferred := p.inferMarshalJSONSchema(fn, named, schemas, visiting)

	selfRef := marshalJSONSelfRef(inferred, comp)
	refsInferred := inferred != nil && schemaRefsName(inferred, comp, schemas, nil)
	refsOther := schemasRefNameExcept(schemas, comp)
	if inferred == nil || selfRef {
		if !refsOther {
			delete(p.schemaKeys, encodeKey)
			delete(schemas, comp)
			return nil
		}
		// Another component already refs this placeholder (for example B
		// embedding A while A.MarshalJSON encodes B on one branch). Fill
		// the retained component with the struct-field fallback while
		// visiting so a field of this type becomes a Ref, not a recursive
		// MarshalJSON walk.
		fallback := p.schemaOfVisited(named.Underlying(), schemas, visiting, "json", true, addr, false, false)
		if fallback == nil {
			fallback = &Schema{Type: "object"}
		}
		fallback.Name = comp
		schemas[comp] = fallback
		return &Schema{Ref: comp}
	}
	if !marshalSchemaNeedsComponent(inferred) && !refsInferred && !refsOther {
		delete(p.schemaKeys, encodeKey)
		delete(schemas, comp)
		return inferred
	}
	inferred.Name = comp
	if named.Obj().Pkg() != nil {
		if doc := p.namedDoc(named); doc != "" && inferred.Description == "" {
			inferred.Description = doc
		}
	}
	schemas[comp] = inferred
	return &Schema{Ref: comp}
}

func marshalJSONSelfRef(s *Schema, comp string) bool {
	return s != nil && s.Ref == comp && len(s.Properties) == 0 && s.Items == nil && s.Additional == nil && len(s.OneOf) == 0 && len(s.AnyOf) == 0
}

func marshalSchemaNeedsComponent(s *Schema) bool {
	if s == nil || s.Ref != "" {
		return false
	}
	if len(s.Properties) > 0 || len(s.Required) > 0 {
		return true
	}
	for _, p := range s.OneOf {
		if marshalSchemaNeedsComponent(p) {
			return true
		}
	}
	for _, p := range s.AnyOf {
		if marshalSchemaNeedsComponent(p) {
			return true
		}
	}
	return false
}

func lookupMarshalJSON(t types.Type, addr bool) *types.Func {
	if t == nil {
		return nil
	}
	t = types.Unalias(t)
	results := jsonByteSliceAndErrorResults()
	if fn := marshalJSONOn(t, results); fn != nil {
		return fn
	}
	if !addr {
		return nil
	}
	return marshalJSONOn(types.NewPointer(t), results)
}

func marshalJSONOn(t types.Type, results []types.Type) *types.Func {
	if t == nil {
		return nil
	}
	sel := types.NewMethodSet(t).Lookup(nil, "MarshalJSON")
	if sel == nil {
		return nil
	}
	fn, ok := sel.Obj().(*types.Func)
	if !ok {
		return nil
	}
	if !jsonMethodSetHasResults(t, "MarshalJSON", results...) {
		return nil
	}
	return fn
}

func (p *Program) isMarshalJSONAlias(named *types.Named) bool {
	if named == nil || lookupMarshalJSON(named, true) != nil {
		return false
	}
	u := named.Underlying()
	for _, recv := range p.marshalJSONRecv {
		if recv != nil && !types.Identical(named, recv) && types.Identical(u, recv.Underlying()) {
			return true
		}
	}
	return false
}

func isLocalNamed(named *types.Named) bool {
	if named == nil || named.Obj() == nil {
		return false
	}
	obj := named.Obj()
	pkg := obj.Pkg()
	if pkg == nil {
		return false
	}
	parent := obj.Parent()
	return parent != nil && parent != pkg.Scope()
}

func namedWellKnown(named *types.Named) bool {
	if named == nil || named.Obj() == nil {
		return false
	}
	pkgPath := ""
	if named.Obj().Pkg() != nil {
		pkgPath = named.Obj().Pkg().Path()
	}
	name := named.Obj().Name()
	return wellKnownSchema(pkgPath, name) != nil || isRawJSONType(pkgPath, name)
}

func (p *Program) schemaOfLocalNamed(named *types.Named, schemas map[string]*Schema, visiting map[string]bool, tagKey string, encode, addr, bindReq, skipBind bool) *Schema {
	if named == nil {
		return &Schema{Type: "object"}
	}
	visitKey := "local\x00" + fmt.Sprintf("%p", named.Obj())
	if visiting[visitKey] {
		return &Schema{Type: "object"}
	}
	visiting[visitKey] = true
	defer delete(visiting, visitKey)
	s := p.schemaOfVisited(named.Underlying(), schemas, visiting, tagKey, encode, addr, bindReq, skipBind)
	if s == nil {
		return &Schema{Type: "object"}
	}
	return s
}

func (p *Program) localEmbedsCurrentRecv(named *types.Named) bool {
	if named == nil || len(p.marshalJSONRecv) == 0 {
		return false
	}
	st, ok := named.Underlying().(*types.Struct)
	if !ok {
		return false
	}
	for i := 0; i < st.NumFields(); i++ {
		f := st.Field(i)
		if f.Embedded() && p.isCurrentMarshalRecv(f.Type()) {
			return true
		}
	}
	return false
}

func (p *Program) isCurrentMarshalRecv(t types.Type) bool {
	if p == nil || len(p.marshalJSONRecv) == 0 || t == nil {
		return false
	}
	t = deref(types.Unalias(t))
	named, ok := types.Unalias(t).(*types.Named)
	if !ok {
		return false
	}
	recv := p.marshalJSONRecv[len(p.marshalJSONRecv)-1]
	return recv != nil && types.Identical(named, recv)
}

// typeHasCustomMarshalJSON reports whether JSON encoding of t may differ
// from its struct-field decode schema because t or a nested type has a
// user-defined MarshalJSON. Well-known types (time.Time, json.RawMessage,
// …) are skipped so a field of those types does not split components.
func (p *Program) typeHasCustomMarshalJSON(t types.Type, addr bool) bool {
	return p.typeHasCustomMarshalJSONSeen(t, map[string]bool{}, addr)
}

func (p *Program) typeHasCustomMarshalJSONSeen(t types.Type, seen map[string]bool, addr bool) bool {
	if t == nil {
		return false
	}
	t = types.Unalias(t)
	k := typeKey(t)
	if addr {
		k += "#addr"
	}
	if k != "" && seen[k] {
		return false
	}
	if k != "" {
		seen[k] = true
	}
	switch t := t.(type) {
	case *types.Pointer:
		return p.typeHasCustomMarshalJSONSeen(t.Elem(), seen, true)
	case *types.Slice:
		return p.typeHasCustomMarshalJSONSeen(t.Elem(), seen, true)
	case *types.Array:
		return p.typeHasCustomMarshalJSONSeen(t.Elem(), seen, addr)
	case *types.Map:
		return p.typeHasCustomMarshalJSONSeen(t.Elem(), seen, false)
	case *types.Named:
		if namedWellKnown(t) {
			return false
		}
		if lookupMarshalJSON(t, addr) != nil {
			return true
		}
		return p.typeHasCustomMarshalJSONSeen(t.Underlying(), seen, addr)
	case *types.Alias:
		return p.typeHasCustomMarshalJSONSeen(t.Rhs(), seen, addr)
	case *types.Struct:
		for i := 0; i < t.NumFields(); i++ {
			f := t.Field(i)
			if !f.Exported() && !f.Embedded() {
				continue
			}
			if p.typeHasCustomMarshalJSONSeen(f.Type(), seen, addr) {
				return true
			}
		}
	}
	return false
}

func (p *Program) inferMarshalJSONSchema(fn *types.Func, recv *types.Named, schemas map[string]*Schema, visiting map[string]bool) *Schema {
	pkg, decl := p.findFuncDecl(fn)
	if decl == nil || decl.Body == nil || pkg == nil {
		return nil
	}
	st := &marshalInfer{
		pkg:      pkg,
		decl:     decl,
		recv:     recv,
		schemas:  schemas,
		visiting: visiting,
		idents:   map[types.Object]bool{},
	}
	var parts []*Schema
	opaque := false
	forEachMarshalJSONReturn(decl.Body, func(ret *ast.ReturnStmt) {
		expr := marshalJSONReturnBytes(decl, ret)
		if expr == nil {
			opaque = true
			return
		}
		if isNilExpr(expr) {
			return
		}
		sch, ok := p.schemaFromMarshalJSONBytes(st, expr)
		if !ok {
			opaque = true
			return
		}
		if sch != nil {
			parts = append(parts, sch)
		}
	})
	if opaque || len(parts) == 0 {
		return nil
	}
	return combineMarshalJSONSchemas(parts, schemas)
}

func forEachMarshalJSONReturn(body *ast.BlockStmt, fn func(*ast.ReturnStmt)) {
	if body == nil {
		return
	}
	ast.Inspect(body, func(n ast.Node) bool {
		if n == nil {
			return false
		}
		if _, ok := n.(*ast.FuncLit); ok {
			return false
		}
		ret, ok := n.(*ast.ReturnStmt)
		if !ok {
			return true
		}
		fn(ret)
		return true
	})
}

func marshalJSONReturnBytes(decl *ast.FuncDecl, ret *ast.ReturnStmt) ast.Expr {
	if ret == nil {
		return nil
	}
	if len(ret.Results) > 0 {
		return ret.Results[0]
	}
	if decl == nil || decl.Type == nil || decl.Type.Results == nil {
		return nil
	}
	for _, field := range decl.Type.Results.List {
		for _, name := range field.Names {
			if name != nil && name.Name != "" && name.Name != "_" {
				return name
			}
		}
	}
	return nil
}

type marshalInfer struct {
	pkg      *packages.Package
	decl     *ast.FuncDecl
	recv     *types.Named
	schemas  map[string]*Schema
	visiting map[string]bool
	idents   map[types.Object]bool
	depth    int
}

func (p *Program) schemaFromMarshalJSONBytes(st *marshalInfer, expr ast.Expr) (*Schema, bool) {
	if st == nil || expr == nil || st.depth > maxMarshalJSONDepth {
		return nil, false
	}
	st.depth++
	defer func() { st.depth-- }()
	expr = unparen(expr)
	if isNilExpr(expr) {
		return nil, true
	}
	if call, ok := expr.(*ast.CallExpr); ok && p.isJSONMarshalCall(st.pkg, call) {
		if len(call.Args) == 0 {
			return nil, false
		}
		return p.schemaOfMarshalArg(st, call.Args[0]), true
	}
	if ident, ok := expr.(*ast.Ident); ok {
		return p.schemaFromMarshalJSONIdent(st, ident)
	}
	return nil, false
}

func (p *Program) schemaFromMarshalJSONIdent(st *marshalInfer, ident *ast.Ident) (*Schema, bool) {
	if st.pkg == nil || st.pkg.TypesInfo == nil || ident == nil {
		return nil, false
	}
	obj := st.pkg.TypesInfo.ObjectOf(ident)
	if obj == nil {
		return nil, false
	}
	if st.idents[obj] {
		return nil, false
	}
	st.idents[obj] = true
	defer delete(st.idents, obj)
	// obj is the MarshalJSON []byte result. Never schema it as base64.
	// Index/star writes make the encoded contents uncertain; fall back.
	// Whole-value assignment (named results) and passing the slice to
	// other functions still follow the Marshal initializer.
	if p.localIdentContentMutated(st, obj) {
		return nil, false
	}
	init := p.findObjAssign(st.pkg, obj, ident)
	if init == nil {
		return nil, false
	}
	return p.schemaFromMarshalJSONBytes(st, init)
}

func (p *Program) isJSONMarshalCall(pkg *packages.Package, call *ast.CallExpr) bool {
	if call == nil {
		return false
	}
	sc := p.resolveCall(pkg, call)
	return sc.Name == "Marshal" && sc.PkgPath == pkgEncodingJSON && sc.Recv == ""
}

func isPredeclaredNil(pkg *packages.Package, expr ast.Expr) bool {
	expr = unparen(expr)
	id, ok := expr.(*ast.Ident)
	if !ok || id.Name != "nil" {
		return false
	}
	if pkg == nil || pkg.TypesInfo == nil {
		return false
	}
	obj := pkg.TypesInfo.ObjectOf(id)
	if obj == nil {
		obj = pkg.TypesInfo.Uses[id]
	}
	return obj == types.Universe.Lookup("nil")
}

func (p *Program) schemaOfMarshalArg(st *marshalInfer, expr ast.Expr) *Schema {
	if st == nil || expr == nil || st.depth > maxMarshalJSONDepth {
		return &Schema{Type: "object"}
	}
	st.depth++
	defer func() { st.depth-- }()
	expr = unparen(expr)
	if isPredeclaredNil(st.pkg, expr) {
		return &Schema{Nullable: true}
	}
	if ident, ok := expr.(*ast.Ident); ok {
		if st.pkg != nil && st.pkg.TypesInfo != nil {
			obj := st.pkg.TypesInfo.ObjectOf(ident)
			if obj != nil && !st.idents[obj] {
				if p.localIdentTainted(st, obj) {
					return p.schemaOfMarshalValue(st, obj.Type(), false)
				}
				st.idents[obj] = true
				init := p.findObjAssign(st.pkg, obj, ident)
				delete(st.idents, obj)
				if init != nil {
					return p.schemaOfMarshalArg(st, init)
				}
			}
		}
	}
	if lit, ok := expr.(*ast.CompositeLit); ok {
		if sch := p.schemaFromMarshalMapLit(st, lit); sch != nil {
			return sch
		}
	}
	if call, ok := expr.(*ast.CallExpr); ok && p.callIsTypeConversion(st.pkg, call) && len(call.Args) == 1 {
		t := p.typeOf(st.pkg, expr)
		return p.schemaOfMarshalValue(st, t, false)
	}
	t := p.typeOf(st.pkg, expr)
	if t == nil {
		return &Schema{Type: "object"}
	}
	return p.schemaOfMarshalValue(st, t, false)
}

func (p *Program) callIsTypeConversion(pkg *packages.Package, call *ast.CallExpr) bool {
	if pkg == nil || pkg.TypesInfo == nil || call == nil {
		return false
	}
	tv, ok := pkg.TypesInfo.Types[call.Fun]
	return ok && tv.IsType()
}

func (p *Program) schemaOfMarshalValue(st *marshalInfer, t types.Type, addr bool) *Schema {
	if t == nil {
		return &Schema{Type: "object"}
	}
	if st == nil {
		return &Schema{Type: "object"}
	}
	t = substMarshalRecvType(t, st.recv)
	s := p.schemaOfVisited(t, st.schemas, st.visiting, "json", true, addr, false, false)
	if s == nil {
		return &Schema{Type: "object"}
	}
	return s
}

func (p *Program) schemaFromMarshalMapLit(st *marshalInfer, lit *ast.CompositeLit) *Schema {
	if lit == nil || st == nil {
		return nil
	}
	t := p.typeOf(st.pkg, lit)
	if t == nil && lit.Type != nil {
		t = p.typeOf(st.pkg, lit.Type)
	}
	if t == nil {
		return nil
	}
	t = types.Unalias(t)
	if named, ok := t.(*types.Named); ok {
		if lookupMarshalJSON(named, false) != nil {
			return p.schemaOfMarshalValue(st, named, false)
		}
		t = named.Underlying()
	}
	if ptr, ok := t.(*types.Pointer); ok {
		t = types.Unalias(ptr.Elem())
		if named, ok := t.(*types.Named); ok {
			if lookupMarshalJSON(named, true) != nil {
				return p.schemaOfMarshalValue(st, named, true)
			}
			t = named.Underlying()
		}
	}
	m, ok := t.(*types.Map)
	if !ok {
		return nil
	}
	keyType := types.Unalias(m.Key())
	if named, ok := keyType.(*types.Named); ok {
		keyType = named.Underlying()
	}
	elemSch := p.schemaOfVisited(m.Elem(), st.schemas, st.visiting, "json", true, false, false, false)
	if b, ok := keyType.(*types.Basic); !ok || (b.Kind() != types.String && b.Kind() != types.UntypedString) {
		return &Schema{Type: "object", Additional: elemSch}
	}
	unresolved := false
	var props []Prop
	var required []string
	seen := map[string]bool{}
	for _, elt := range lit.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			unresolved = true
			continue
		}
		key, ok := p.stringValue(st.pkg, kv.Key)
		if !ok || key == "" {
			unresolved = true
			continue
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		valSch := p.schemaOfMarshalArg(st, kv.Value)
		if valSch == nil {
			valSch = &Schema{Type: "object"}
		}
		props = append(props, Prop{Name: key, Schema: valSch})
		required = append(required, key)
	}
	if unresolved {
		return &Schema{Type: "object", Additional: elemSch}
	}
	if len(props) == 0 {
		return &Schema{Type: "object", Additional: elemSch}
	}
	return &Schema{Type: "object", Properties: props, Required: unique(required)}
}

func combineMarshalJSONSchemas(parts []*Schema, schemas map[string]*Schema) *Schema {
	if len(parts) == 0 {
		return nil
	}
	var uniq []*Schema
	for _, s := range parts {
		if s == nil {
			continue
		}
		dup := false
		for _, existing := range uniq {
			if schemasStructurallyEqual(existing, s, schemas, nil) {
				dup = true
				break
			}
		}
		if !dup {
			uniq = append(uniq, s)
		}
	}
	if len(uniq) == 0 {
		return nil
	}
	if len(uniq) == 1 {
		return uniq[0]
	}
	if allMarshalJSONObjects(uniq) {
		return mergeMarshalJSONObjects(uniq, schemas)
	}
	return &Schema{AnyOf: uniq}
}

func allMarshalJSONObjects(parts []*Schema) bool {
	for _, s := range parts {
		if s == nil || s.Ref != "" || s.Type != "object" || len(s.OneOf) > 0 || len(s.AnyOf) > 0 || s.Additional != nil {
			return false
		}
	}
	return true
}

func mergeMarshalJSONObjects(parts []*Schema, schemas map[string]*Schema) *Schema {
	out := &Schema{Type: "object"}
	seen := map[string]bool{}
	requiredCounts := map[string]int{}
	for _, s := range parts {
		for _, p := range s.Properties {
			if seen[p.Name] {
				continue
			}
			seen[p.Name] = true
			var variants []*Schema
			for _, other := range parts {
				for _, op := range other.Properties {
					if op.Name == p.Name {
						variants = append(variants, op.Schema)
						break
					}
				}
			}
			out.Properties = append(out.Properties, Prop{Name: p.Name, Schema: combineMarshalJSONSchemas(variants, schemas)})
		}
		reqSeen := map[string]bool{}
		for _, r := range s.Required {
			if reqSeen[r] {
				continue
			}
			reqSeen[r] = true
			requiredCounts[r]++
		}
	}
	var required []string
	for _, p := range out.Properties {
		if requiredCounts[p.Name] == len(parts) {
			required = append(required, p.Name)
		}
	}
	out.Required = unique(required)
	return out
}

func isJSONContentType(ct string) bool {
	return strings.Contains(strings.ToLower(ct), "json")
}

func schemaRefsName(s *Schema, name string, schemas map[string]*Schema, seen map[string]bool) bool {
	if s == nil || name == "" {
		return false
	}
	if s.Ref != "" {
		if s.Ref == name {
			return true
		}
		if schemas == nil {
			return false
		}
		if seen == nil {
			seen = map[string]bool{}
		}
		if seen[s.Ref] {
			return false
		}
		seen[s.Ref] = true
		return schemaRefsName(schemas[s.Ref], name, schemas, seen)
	}
	if schemaRefsName(s.Items, name, schemas, seen) || schemaRefsName(s.Additional, name, schemas, seen) {
		return true
	}
	for _, p := range s.Properties {
		if schemaRefsName(p.Schema, name, schemas, seen) {
			return true
		}
	}
	for _, o := range s.OneOf {
		if schemaRefsName(o, name, schemas, seen) {
			return true
		}
	}
	for _, o := range s.AnyOf {
		if schemaRefsName(o, name, schemas, seen) {
			return true
		}
	}
	return false
}

func schemasRefNameExcept(schemas map[string]*Schema, name string) bool {
	if schemas == nil {
		return false
	}
	for n, s := range schemas {
		if n == name {
			continue
		}
		if schemaRefsName(s, name, schemas, map[string]bool{name: true}) {
			return true
		}
	}
	return false
}

func substFromNamed(named *types.Named) *typeSubst {
	if named == nil {
		return nil
	}
	origin := named.Origin()
	if origin == nil {
		origin = named
	}
	tparams := origin.TypeParams()
	targs := named.TypeArgs()
	if tparams == nil || targs == nil || tparams.Len() == 0 || tparams.Len() != targs.Len() {
		return nil
	}
	m := make(map[*types.TypeParam]types.Type, tparams.Len())
	for i := 0; i < tparams.Len(); i++ {
		m[tparams.At(i)] = targs.At(i)
	}
	return &typeSubst{m: m}
}

func substMarshalRecvType(t types.Type, recv *types.Named) types.Type {
	if t == nil || recv == nil {
		return t
	}
	t = types.Unalias(t)
	if tp, ok := t.(*types.TypeParam); ok {
		if repl := substTypeParamFromNamed(tp, recv); repl != nil {
			return repl
		}
	}
	return substType(t, substFromNamed(recv))
}

func substTypeParamFromNamed(tp *types.TypeParam, named *types.Named) types.Type {
	if tp == nil || named == nil {
		return nil
	}
	origin := named.Origin()
	if origin == nil {
		origin = named
	}
	tparams := origin.TypeParams()
	targs := named.TypeArgs()
	if tparams == nil || targs == nil {
		return nil
	}
	n := tparams.Len()
	if targs.Len() < n {
		n = targs.Len()
	}
	for i := 0; i < n; i++ {
		p := tparams.At(i)
		if p == tp {
			return targs.At(i)
		}
		if p != nil && tp.Obj() != nil && p.Obj() != nil && p.Obj().Name() == tp.Obj().Name() && p.Index() == tp.Index() {
			return targs.At(i)
		}
	}
	return nil
}

func (p *Program) localIdentTainted(st *marshalInfer, obj types.Object) bool {
	if p == nil || st == nil || st.decl == nil || st.decl.Body == nil || obj == nil || st.pkg == nil || st.pkg.TypesInfo == nil {
		return false
	}
	tainted := false
	ast.Inspect(st.decl.Body, func(n ast.Node) bool {
		if n == nil || tainted {
			return false
		}
		if _, ok := n.(*ast.FuncLit); ok {
			return false
		}
		switch x := n.(type) {
		case *ast.AssignStmt:
			for _, lhs := range x.Lhs {
				if x.Tok == token.DEFINE && p.exprIsObj(st.pkg, lhs, obj) {
					continue
				}
				if p.exprWritesObj(st.pkg, lhs, obj) {
					tainted = true
					return false
				}
			}
		case *ast.UnaryExpr:
			if x.Op == token.AND && p.exprIsObj(st.pkg, x.X, obj) {
				tainted = true
				return false
			}
		case *ast.CallExpr:
			if p.callDeletesObj(st.pkg, x, obj) {
				tainted = true
				return false
			}
			if p.isJSONMarshalCall(st.pkg, x) {
				return true
			}
			for _, arg := range x.Args {
				if p.exprIsObj(st.pkg, arg, obj) {
					tainted = true
					return false
				}
			}
		}
		return true
	})
	return tainted
}

func (p *Program) localIdentContentMutated(st *marshalInfer, obj types.Object) bool {
	if p == nil || st == nil || st.decl == nil || st.decl.Body == nil || obj == nil || st.pkg == nil || st.pkg.TypesInfo == nil {
		return false
	}
	mutated := false
	ast.Inspect(st.decl.Body, func(n ast.Node) bool {
		if n == nil || mutated {
			return false
		}
		if _, ok := n.(*ast.FuncLit); ok {
			return false
		}
		as, ok := n.(*ast.AssignStmt)
		if !ok {
			return true
		}
		for _, lhs := range as.Lhs {
			switch l := unparen(lhs).(type) {
			case *ast.IndexExpr:
				if p.exprIsObj(st.pkg, l.X, obj) {
					mutated = true
					return false
				}
			case *ast.StarExpr:
				if p.exprIsObj(st.pkg, l.X, obj) {
					mutated = true
					return false
				}
			}
		}
		return true
	})
	return mutated
}

func (p *Program) exprIsObj(pkg *packages.Package, expr ast.Expr, obj types.Object) bool {
	if pkg == nil || pkg.TypesInfo == nil || obj == nil {
		return false
	}
	id, ok := unparen(expr).(*ast.Ident)
	if !ok {
		return false
	}
	return pkg.TypesInfo.ObjectOf(id) == obj
}

func (p *Program) exprWritesObj(pkg *packages.Package, lhs ast.Expr, obj types.Object) bool {
	lhs = unparen(lhs)
	if p.exprIsObj(pkg, lhs, obj) {
		return true
	}
	switch x := lhs.(type) {
	case *ast.IndexExpr:
		return p.exprIsObj(pkg, x.X, obj)
	case *ast.StarExpr:
		return p.exprIsObj(pkg, x.X, obj)
	}
	return false
}

func (p *Program) callDeletesObj(pkg *packages.Package, call *ast.CallExpr, obj types.Object) bool {
	if call == nil || len(call.Args) == 0 {
		return false
	}
	id, ok := unparen(call.Fun).(*ast.Ident)
	if !ok || id.Name != "delete" {
		return false
	}
	return p.exprIsObj(pkg, call.Args[0], obj)
}
