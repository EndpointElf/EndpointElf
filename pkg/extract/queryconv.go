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

type queryReqSrc uint8

const (
	queryReqSrcOther queryReqSrc = iota
	queryReqSrcQuery
	queryReqSrcForm
)

type queryValueBind struct {
	name string
	src  queryReqSrc
}

func (in *inspector) queryValueName(expr ast.Expr) (string, bool) {
	b, ok := in.queryValueBindOf(expr)
	if !ok || b.name == "" {
		return "", false
	}
	return b.name, true
}

func (in *inspector) queryValueBindOf(expr ast.Expr) (queryValueBind, bool) {
	if expr == nil {
		return queryValueBind{}, false
	}
	expr = unparen(expr)
	if b, ok := in.queryValueIdent(expr); ok {
		return b, true
	}
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return queryValueBind{}, false
	}
	sc := in.p.resolveCall(in.pkg, call)
	if in.p.callIs(in.pkg, call, sc, pkgStrings, "TrimSpace") && len(sc.Args) >= 1 {
		return in.queryValueBindOf(sc.Args[0])
	}
	if len(sc.Args) < 1 {
		return queryValueBind{}, false
	}
	name, ok := in.queryArgString(sc.Args[0])
	if !ok || name == "" {
		return queryValueBind{}, false
	}
	if sc.Name == "Get" && in.isQueryValues(sc.RecvExpr) {
		src := queryReqSrcOther
		if in.isNetURLValuesMethod(call, sc) && !in.queryValuesMutated(sc.RecvExpr) {
			src = queryReqSrcQuery
		}
		return queryValueBind{name: name, src: src}, true
	}
	if sc.Name == "FormValue" && in.isRequestIdent(sc.RecvExpr) {
		return queryValueBind{name: name, src: queryReqSrcForm}, true
	}
	if sc.Name == "PostFormValue" && in.isRequestIdent(sc.RecvExpr) {
		return queryValueBind{name: name, src: queryReqSrcOther}, true
	}
	if (sc.Name == "Query" || sc.Name == "GetQuery") && in.isGinContext(sc.RecvExpr) {
		return queryValueBind{name: name, src: queryReqSrcQuery}, true
	}
	if sc.Name == "DefaultQuery" && in.isGinContext(sc.RecvExpr) {
		src := queryReqSrcOther
		if len(sc.Args) >= 2 {
			if def, ok := in.stringValue(sc.Args[1]); ok && def == "" {
				src = queryReqSrcQuery
			}
		}
		return queryValueBind{name: name, src: src}, true
	}
	return queryValueBind{}, false
}

func (in *inspector) queryValueIdent(expr ast.Expr) (queryValueBind, bool) {
	ident, ok := unparen(expr).(*ast.Ident)
	if !ok || ident.Name == "" || ident.Name == "_" {
		return queryValueBind{}, false
	}
	if in.queryValueVars == nil || in.pkg == nil || in.pkg.TypesInfo == nil {
		return queryValueBind{}, false
	}
	obj := in.pkg.TypesInfo.ObjectOf(ident)
	if obj == nil {
		return queryValueBind{}, false
	}
	b, ok := in.queryValueVars[obj]
	if !ok || b.name == "" {
		return queryValueBind{}, false
	}
	return b, true
}

type queryValueVarUpdate struct {
	obj  types.Object
	ok   bool
	bind queryValueBind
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
	if b, ok := in.queryValueBindOf(rhs); ok {
		return queryValueVarUpdate{obj: obj, ok: true, bind: b}, true
	}
	return queryValueVarUpdate{obj: obj}, true
}

func (in *inspector) applyQueryValueVar(u queryValueVarUpdate) {
	if u.obj == nil {
		return
	}
	if in.queryValueVars == nil {
		if !u.ok || u.bind.name == "" {
			return
		}
		in.queryValueVars = map[types.Object]queryValueBind{}
	}
	if !u.ok || u.bind.name == "" {
		delete(in.queryValueVars, u.obj)
		return
	}
	in.queryValueVars[u.obj] = u.bind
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

func (in *inspector) invalidateCapturedQueryValues(lit *ast.FuncLit) {
	if lit == nil || lit.Body == nil {
		return
	}
	ast.Inspect(lit.Body, func(n ast.Node) bool {
		if n == nil {
			return false
		}
		switch e := n.(type) {
		case *ast.AssignStmt:
			for _, lhs := range e.Lhs {
				in.invalidateQueryValueVar(lhs)
				in.noteQueryIndexMutation(lhs)
			}
		case *ast.UnaryExpr:
			if e.Op == token.AND {
				in.invalidateQueryValueVar(e.X)
			}
		case *ast.CallExpr:
			if in.p == nil {
				break
			}
			sc := in.p.resolveCall(in.pkg, e)
			if (sc.Name == "Set" || sc.Name == "Add" || sc.Name == "Del") && in.isQueryValues(sc.RecvExpr) {
				in.noteQueryValuesMutation(sc.RecvExpr)
			}
		}
		return true
	})
}

func (in *inspector) invalidateCapturedQueryCall(call *ast.CallExpr) {
	if call == nil {
		return
	}
	fun := unparen(call.Fun)
	if lit, ok := fun.(*ast.FuncLit); ok {
		in.invalidateCapturedQueryValues(lit)
		return
	}
	id, ok := fun.(*ast.Ident)
	if !ok || in.pkg == nil || in.pkg.TypesInfo == nil || in.p == nil {
		return
	}
	lit := in.p.uniqueLocalFuncLit(in.pkg, in.pkg.TypesInfo.ObjectOf(id))
	if lit != nil {
		in.invalidateCapturedQueryValues(lit)
	}
}

func (in *inspector) markQueryValuesDirty() {
	in.queryValuesDirty = true
}

func (in *inspector) queryValuesMutated(expr ast.Expr) bool {
	if !in.queryValuesDirty {
		return false
	}
	return !in.isRequestQuery(expr)
}

func (in *inspector) noteQueryValuesMutation(expr ast.Expr) {
	if expr == nil || in.isRequestQuery(expr) || !in.isQueryValues(expr) {
		return
	}
	in.markQueryValuesDirty()
}

func (in *inspector) seedQueryValuesDirty(child *inspector, expr ast.Expr) {
	if child == nil || !in.queryValuesMutated(expr) {
		return
	}
	child.queryValuesDirty = true
}

func (in *inspector) noteQueryIndexMutation(lhs ast.Expr) {
	idx, ok := unparen(lhs).(*ast.IndexExpr)
	if !ok {
		return
	}
	in.noteQueryValuesMutation(idx.X)
}

func joinQueryValueVars(a, b map[types.Object]queryValueBind) map[types.Object]queryValueBind {
	if a == nil || b == nil {
		return nil
	}
	out := map[types.Object]queryValueBind{}
	for k, va := range a {
		vb, ok := b[k]
		if !ok || va.name == "" || va.name != vb.name {
			continue
		}
		bind := va
		if va.src != vb.src {
			bind.src = queryReqSrcOther
		}
		out[k] = bind
	}
	return out
}

func cloneQueryValueVars(m map[types.Object]queryValueBind) map[types.Object]queryValueBind {
	if m == nil {
		return nil
	}
	out := make(map[types.Object]queryValueBind, len(m))
	for k, v := range m {
		if v.name == "" {
			continue
		}
		out[k] = v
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
		b, ok := in.queryValueBindOf(mapped[i])
		if !ok || b.name == "" {
			continue
		}
		if child.queryValueVars == nil {
			child.queryValueVars = map[types.Object]queryValueBind{}
		}
		child.queryValueVars[objs[i]] = b
	}
}
