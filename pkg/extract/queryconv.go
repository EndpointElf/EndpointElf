package extract

import (
	"go/ast"
	"go/token"
	"go/types"
)

const (
	queryTypeBoolean = "boolean"
	queryTypeInteger = "integer"
	queryTypeNumber  = "number"
	queryTypeString  = "string"
)

func isConvertedQueryType(t string) bool {
	return t == queryTypeBoolean || t == queryTypeInteger || t == queryTypeNumber
}

func queryScalarType(s *Schema) string {
	if s == nil || s.Type == "" {
		return ""
	}
	if s.Ref != "" || s.Items != nil || len(s.Properties) > 0 || len(s.OneOf) > 0 || len(s.AnyOf) > 0 {
		return ""
	}
	return s.Type
}

// mergeQueryParamSchema prefers a strconv-converted scalar over string for
// simple query schemas. The destination schema is copied and its Type updated
// so Pattern and other metadata are kept. A missing destination Pattern is
// filled from the source. Conflicting converted types stay string.
func mergeQueryParamSchema(dst, src *Schema) *Schema {
	if dst == nil {
		return src
	}
	if src == nil {
		return dst
	}
	sch := *dst
	dt := queryScalarType(dst)
	st := queryScalarType(src)
	if dt != "" && st != "" {
		if dst.queryConvConflict || src.queryConvConflict {
			sch.Type = queryTypeString
			sch.queryConvConflict = true
		} else {
			typ, conflict := mergedQueryScalarType(dt, st)
			sch.Type = typ
			sch.queryConvConflict = conflict
		}
	}
	if sch.Pattern == "" && src.Pattern != "" {
		sch.Pattern = src.Pattern
	}
	return &sch
}

func mergedQueryScalarType(dt, st string) (string, bool) {
	if dt == st {
		return dt, false
	}
	if dt == queryTypeString && isConvertedQueryType(st) {
		return st, false
	}
	if st == queryTypeString && isConvertedQueryType(dt) {
		return dt, false
	}
	if isConvertedQueryType(dt) && isConvertedQueryType(st) {
		return queryTypeString, true
	}
	return dt, false
}

func (in *inspector) noteStrconvQueryConv(call *ast.CallExpr) {
	if call == nil || len(call.Args) < 1 {
		return
	}
	typ := in.strconvQueryConvType(call)
	if typ == "" {
		return
	}
	name, ok := in.queryValueName(call.Args[0])
	if !ok || name == "" {
		return
	}
	in.noteQueryParamConv(name, typ)
}

func (in *inspector) strconvQueryConvType(call *ast.CallExpr) string {
	if in.pkg == nil || in.pkg.TypesInfo == nil {
		return ""
	}
	fn := in.selectedFunc(call)
	if fn == nil || fn.Pkg() == nil || fn.Pkg().Path() != pkgStrconv {
		return ""
	}
	name := fn.Name()
	if name == "ParseBool" {
		return queryTypeBoolean
	}
	if name == "Atoi" || name == "ParseInt" || name == "ParseUint" {
		return queryTypeInteger
	}
	if name == "ParseFloat" {
		return queryTypeNumber
	}
	return ""
}

func (in *inspector) noteQueryParamConv(name, typ string) {
	if name == "" || typ == "" {
		return
	}
	found := false
	for i := range in.params {
		if in.params[i].In != InQuery || in.params[i].Name != name {
			continue
		}
		found = true
		if in.params[i].Schema != nil && queryScalarType(in.params[i].Schema) == "" {
			continue
		}
		in.params[i].Schema = mergeQueryParamSchema(in.params[i].Schema, &Schema{Type: typ})
	}
	if !found {
		in.addParams([]Param{{
			Name:   name,
			In:     InQuery,
			Schema: &Schema{Type: typ},
		}})
	}
}

func (in *inspector) queryValueName(expr ast.Expr) (string, bool) {
	if expr == nil {
		return "", false
	}
	expr = unparen(expr)
	if name, ok := in.queryValueIdent(expr); ok {
		return name, true
	}
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return "", false
	}
	sc := in.p.resolveCall(in.pkg, call)
	if in.p.callIs(in.pkg, call, sc, pkgStrings, "TrimSpace") && len(sc.Args) >= 1 {
		return in.queryValueName(sc.Args[0])
	}
	if len(sc.Args) < 1 {
		return "", false
	}
	name, ok := in.queryArgString(sc.Args[0])
	if !ok || name == "" {
		return "", false
	}
	if sc.Name == "Get" && in.isQueryValues(sc.RecvExpr) {
		return name, true
	}
	if (sc.Name == "FormValue" || sc.Name == "PostFormValue") && in.isRequestIdent(sc.RecvExpr) {
		return name, true
	}
	if (sc.Name == "Query" || sc.Name == "DefaultQuery" || sc.Name == "GetQuery") && in.isGinContext(sc.RecvExpr) {
		return name, true
	}
	return "", false
}

func (in *inspector) queryValueIdent(expr ast.Expr) (string, bool) {
	ident, ok := unparen(expr).(*ast.Ident)
	if !ok || ident.Name == "" || ident.Name == "_" {
		return "", false
	}
	if in.queryValueVars == nil || in.pkg == nil || in.pkg.TypesInfo == nil {
		return "", false
	}
	obj := in.pkg.TypesInfo.ObjectOf(ident)
	if obj == nil {
		return "", false
	}
	name, ok := in.queryValueVars[obj]
	if !ok || name == "" {
		return "", false
	}
	return name, true
}

type queryValueVarUpdate struct {
	obj  types.Object
	ok   bool
	name string
}

func (in *inspector) classifyQueryValueVar(ident *ast.Ident, rhs ast.Expr, op token.Token) (queryValueVarUpdate, bool) {
	if ident == nil || ident.Name == "" || ident.Name == "_" || in.pkg == nil || in.pkg.TypesInfo == nil {
		return queryValueVarUpdate{}, false
	}
	obj := in.pkg.TypesInfo.ObjectOf(ident)
	if obj == nil {
		return queryValueVarUpdate{}, false
	}
	if op != token.ASSIGN && op != token.DEFINE {
		return queryValueVarUpdate{obj: obj}, true
	}
	if name, ok := in.queryValueName(rhs); ok {
		return queryValueVarUpdate{obj: obj, ok: true, name: name}, true
	}
	return queryValueVarUpdate{obj: obj}, true
}

func (in *inspector) applyQueryValueVar(obj types.Object, ok bool, name string) {
	if obj == nil {
		return
	}
	if in.queryValueVars == nil {
		if !ok || name == "" {
			return
		}
		in.queryValueVars = map[types.Object]string{}
	}
	if !ok || name == "" {
		delete(in.queryValueVars, obj)
		return
	}
	in.queryValueVars[obj] = name
}

func (in *inspector) invalidateQueryValueVar(expr ast.Expr) {
	ident, ok := unparen(expr).(*ast.Ident)
	if !ok || ident.Name == "" || ident.Name == "_" || in.queryValueVars == nil || in.pkg == nil || in.pkg.TypesInfo == nil {
		return
	}
	obj := in.pkg.TypesInfo.ObjectOf(ident)
	if obj == nil {
		return
	}
	delete(in.queryValueVars, obj)
}

func joinQueryValueVars(a, b map[types.Object]string) map[types.Object]string {
	if a == nil || b == nil {
		return nil
	}
	out := map[types.Object]string{}
	for k, va := range a {
		vb, ok := b[k]
		if !ok || va == "" || va != vb {
			continue
		}
		out[k] = va
	}
	return out
}

func (in *inspector) seedQueryValueArgs(child *inspector, h resolvedHandler, call *ast.CallExpr, sc staticCall) {
	if child == nil {
		return
	}
	offset := in.methodExprArgOffset(call)
	objs := funcParamObjects(h.pkg, h.fn)
	mapped := sc.Args
	if offset > 0 && offset <= len(sc.Args) {
		mapped = sc.Args[offset:]
	}
	n := len(objs)
	if len(mapped) < n {
		n = len(mapped)
	}
	for i := 0; i < n; i++ {
		if objs[i] == nil || mapped[i] == nil {
			continue
		}
		name, ok := in.queryValueName(mapped[i])
		if !ok || name == "" {
			continue
		}
		if child.queryValueVars == nil {
			child.queryValueVars = map[types.Object]string{}
		}
		child.queryValueVars[objs[i]] = name
	}
}
