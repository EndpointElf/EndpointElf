package extract

import (
	"go/ast"
	"go/token"
	"go/types"
	"strings"

	"golang.org/x/tools/go/packages"
)

const maxHTTPContextDepth = 4

// isHTTPContextType reports whether t is a user struct that exposes both an
// *http.Request and an http.ResponseWriter, via embedding, named fields, or
// no-arg accessor methods. Known framework context types are excluded so gin,
// chi, gorilla, echo, and similar engines keep their dedicated handling.
// Callers with a Program should use Program.isHTTPContextType, which caches
// per extraction. This uncached form is for signature matching before a
// Program is available (isHandlerLikeType).
func isHTTPContextType(t types.Type) bool {
	t = deref(unaliasType(t))
	if t == nil {
		return false
	}
	return httpContextTypeUncached(t)
}

func httpContextTypeUncached(t types.Type) bool {
	named, ok := t.(*types.Named)
	if !ok || named.Obj() == nil || named.Obj().Pkg() == nil {
		return false
	}
	if isFrameworkHTTPPkg(named.Obj().Pkg().Path()) {
		return false
	}
	if _, ok := t.Underlying().(*types.Struct); !ok {
		return false
	}
	hasReq, hasW := httpContextIO(t, 0)
	return hasReq && hasW
}

func (p *Program) isHTTPContextType(t types.Type) bool {
	t = deref(unaliasType(t))
	if t == nil {
		return false
	}
	if p == nil {
		return httpContextTypeUncached(t)
	}
	if v, ok := p.httpCtxCache.Load(t); ok {
		if cached, isBool := v.(bool); isBool {
			return cached
		}
	}
	v := httpContextTypeUncached(t)
	p.httpCtxCache.Store(t, v)
	return v
}

func isFrameworkHTTPPkg(path string) bool {
	if path == pkgNetHTTP || path == pkgGin || path == pkgGorillaMux || path == pkgHttpRouter {
		return true
	}
	if isChiPkgPath(path) {
		return true
	}
	if strings.HasPrefix(path, "github.com/labstack/echo") {
		return true
	}
	if strings.HasPrefix(path, "github.com/gofiber/fiber") {
		return true
	}
	if strings.HasPrefix(path, "github.com/kataras/iris") {
		return true
	}
	return false
}

func httpContextIO(t types.Type, depth int) (hasReq, hasW bool) {
	if t == nil || depth > maxHTTPContextDepth {
		return false, false
	}
	t = deref(unaliasType(t))
	if isHTTPRequestType(t) {
		return true, false
	}
	if isHTTPResponseWriterType(t) {
		return false, true
	}
	st, ok := t.Underlying().(*types.Struct)
	if !ok {
		return false, false
	}
	for i := 0; i < st.NumFields(); i++ {
		f := st.Field(i)
		if f == nil {
			continue
		}
		ft := f.Type()
		if isHTTPRequestType(deref(unaliasType(ft))) {
			hasReq = true
		}
		if isHTTPWriterType(ft) {
			hasW = true
		}
		if hasReq && hasW {
			return true, true
		}
		if f.Embedded() && !isHTTPRequestType(deref(unaliasType(ft))) && !isHTTPWriterType(ft) {
			r, w := httpContextIO(ft, depth+1)
			hasReq = hasReq || r
			hasW = hasW || w
			if hasReq && hasW {
				return true, true
			}
		}
	}
	addHTTPContextAccessors(t, &hasReq, &hasW)
	return hasReq, hasW
}

func addHTTPContextAccessors(t types.Type, hasReq, hasW *bool) {
	if t == nil || hasReq == nil || hasW == nil || (*hasReq && *hasW) {
		return
	}
	t = deref(unaliasType(t))
	switch n := t.(type) {
	case *types.Named:
		for i := 0; i < n.NumMethods(); i++ {
			addHTTPContextAccessor(n.Method(i), hasReq, hasW)
			if *hasReq && *hasW {
				return
			}
		}
	case *types.Interface:
		for i := 0; i < n.NumExplicitMethods(); i++ {
			addHTTPContextAccessor(n.ExplicitMethod(i), hasReq, hasW)
			if *hasReq && *hasW {
				return
			}
		}
	}
}

func addHTTPContextAccessor(fn *types.Func, hasReq, hasW *bool) {
	if fn == nil || hasReq == nil || hasW == nil {
		return
	}
	if !*hasReq && isHTTPRequestAccessor(fn) {
		*hasReq = true
	}
	if !*hasW && isHTTPWriterAccessor(fn) {
		*hasW = true
	}
}

func isHTTPWriterType(t types.Type) bool {
	t = unaliasType(t)
	if isHTTPResponseWriterType(t) {
		return true
	}
	return implementsHTTPResponseWriter(t)
}

func isHTTPRequestAccessor(fn *types.Func) bool {
	return accessorResultIs(fn, isHTTPRequestType)
}

func isHTTPWriterAccessor(fn *types.Func) bool {
	return accessorResultIs(fn, isHTTPWriterType)
}

func accessorResultIs(fn *types.Func, ok func(types.Type) bool) bool {
	if fn == nil || ok == nil {
		return false
	}
	sig, isSig := fn.Type().(*types.Signature)
	if !isSig || sig.Params() == nil || sig.Results() == nil {
		return false
	}
	if sig.Params().Len() != 0 || sig.Results().Len() == 0 {
		return false
	}
	return ok(sig.Results().At(0).Type())
}

func signatureHasHTTPContext(sig *types.Signature) bool {
	if sig == nil || sig.Params() == nil {
		return false
	}
	for i := 0; i < sig.Params().Len(); i++ {
		if isHTTPContextType(sig.Params().At(i).Type()) {
			return true
		}
	}
	return false
}

func httpContextEmbedsRequest(t types.Type) bool {
	return httpContextEmbeds(t, func(ft types.Type) bool {
		return isHTTPRequestType(deref(unaliasType(ft)))
	}, 0)
}

func httpContextEmbedsWriter(t types.Type) bool {
	return httpContextEmbeds(t, isHTTPWriterType, 0)
}

func httpContextEmbeds(t types.Type, match func(types.Type) bool, depth int) bool {
	if t == nil || match == nil || depth > maxHTTPContextDepth {
		return false
	}
	t = deref(unaliasType(t))
	st, ok := t.Underlying().(*types.Struct)
	if !ok {
		return false
	}
	for i := 0; i < st.NumFields(); i++ {
		f := st.Field(i)
		if f == nil || !f.Embedded() {
			continue
		}
		if match(f.Type()) {
			return true
		}
		if httpContextEmbeds(f.Type(), match, depth+1) {
			return true
		}
	}
	return false
}

func (in *inspector) isHTTPContextExpr(expr ast.Expr) bool {
	if in == nil || expr == nil {
		return false
	}
	t := in.p.typeOf(in.pkg, unparen(expr))
	if in.p != nil {
		return in.p.isHTTPContextType(t)
	}
	return isHTTPContextType(t)
}

func (in *inspector) isHTTPContextRequestExpr(expr ast.Expr) bool {
	if in == nil || expr == nil {
		return false
	}
	expr = unparen(expr)
	if star, ok := expr.(*ast.StarExpr); ok {
		return in.isHTTPContextRequestExpr(star.X)
	}
	if unary, ok := expr.(*ast.UnaryExpr); ok && (unary.Op == token.AND || unary.Op == token.MUL) {
		return in.isHTTPContextRequestExpr(unary.X)
	}
	if call, ok := expr.(*ast.CallExpr); ok {
		return in.httpContextCallResult(call, func(t types.Type) bool {
			return isHTTPRequestType(t)
		})
	}
	if sel, ok := expr.(*ast.SelectorExpr); ok {
		if !in.isHTTPContextExpr(sel.X) {
			return false
		}
		f := in.selectedStructField(sel)
		if f == nil {
			return false
		}
		return isHTTPRequestType(deref(unaliasType(f.Type())))
	}
	if !in.isHTTPContextExpr(expr) {
		return false
	}
	return httpContextEmbedsRequest(in.p.typeOf(in.pkg, expr))
}

func (in *inspector) isHTTPContextWriterExpr(expr ast.Expr) bool {
	if in == nil || expr == nil {
		return false
	}
	expr = unparen(expr)
	if star, ok := expr.(*ast.StarExpr); ok {
		return in.isHTTPContextWriterExpr(star.X)
	}
	if unary, ok := expr.(*ast.UnaryExpr); ok && (unary.Op == token.AND || unary.Op == token.MUL) {
		return in.isHTTPContextWriterExpr(unary.X)
	}
	if call, ok := expr.(*ast.CallExpr); ok {
		return in.httpContextCallResult(call, isHTTPWriterType)
	}
	if sel, ok := expr.(*ast.SelectorExpr); ok {
		if !in.isHTTPContextExpr(sel.X) {
			return false
		}
		f := in.selectedStructField(sel)
		if f == nil {
			return false
		}
		return isHTTPWriterType(f.Type())
	}
	if !in.isHTTPContextExpr(expr) {
		return false
	}
	t := in.p.typeOf(in.pkg, expr)
	return httpContextEmbedsWriter(t) || isHTTPWriterType(t)
}

func (in *inspector) httpContextCallResult(call *ast.CallExpr, match func(types.Type) bool) bool {
	if call == nil || match == nil || in.p == nil {
		return false
	}
	sel, ok := unparen(call.Fun).(*ast.SelectorExpr)
	if !ok || !in.isHTTPContextExpr(sel.X) {
		return false
	}
	return match(in.p.typeOf(in.pkg, call))
}

func isHTTPContextParam(pkg *packages.Package, typ ast.Expr) bool {
	if pkg == nil || pkg.TypesInfo == nil || typ == nil {
		return false
	}
	tv, ok := pkg.TypesInfo.Types[typ]
	if !ok {
		return false
	}
	return isHTTPContextType(tv.Type)
}
