package extract

import (
	"go/ast"
	"go/types"
	"strings"

	"golang.org/x/tools/go/packages"
)

const (
	pkgNetHTTP         = "net/http"
	pkgNetURL          = "net/url"
	pkgGorillaMux      = "github.com/gorilla/mux"
	pkgGorillaSessions = "github.com/gorilla/sessions"
	pkgGin             = "github.com/gin-gonic/gin"
	pkgGinBinding      = "github.com/gin-gonic/gin/binding"
	pkgChi             = "github.com/go-chi/chi"
	pkgChiV5           = "github.com/go-chi/chi/v5"
	pkgHttpRouter      = "github.com/julienschmidt/httprouter"
	pkgEncodingJSON    = "encoding/json"
	pkgEncodingXML     = "encoding/xml"
	pkgFmt             = "fmt"
	pkgIO              = "io"
	pkgStdPath         = "path"
	pkgFilepath        = "path/filepath"
	pkgStrings         = "strings"
	pkgFlag            = "flag"
	pkgPflag           = "github.com/spf13/pflag"
	pkgRegexp          = "regexp"
	pkgStrconv         = "strconv"
	pkgMCP             = "github.com/modelcontextprotocol/go-sdk/mcp"
)

func unparen(expr ast.Expr) ast.Expr {
	for {
		p, ok := expr.(*ast.ParenExpr)
		if !ok || p.X == nil {
			return expr
		}
		expr = p.X
	}
}

func deref(t types.Type) types.Type {
	for {
		if p, ok := t.(*types.Pointer); ok {
			t = p.Elem()
			continue
		}
		return t
	}
}

func namedOf(t types.Type) *types.Named {
	t = deref(t)
	named, _ := t.(*types.Named)
	return named
}

func typePkgPath(t types.Type) string {
	path, _ := namedTypePkgPath(t)
	return path
}

func namedTypePkgPath(t types.Type) (string, bool) {
	named := namedOf(t)
	if named == nil || named.Obj() == nil || named.Obj().Pkg() == nil {
		return "", false
	}
	return named.Obj().Pkg().Path(), true
}

func typeName(t types.Type) string {
	named := namedOf(t)
	if named == nil || named.Obj() == nil {
		return ""
	}
	return named.Obj().Name()
}

func isNamed(t types.Type, pkgPath, name string) bool {
	return typePkgPath(t) == pkgPath && typeName(t) == name
}

func isMuxRouter(t types.Type) bool {
	return isNamed(t, pkgGorillaMux, "Router")
}

func isMuxRoute(t types.Type) bool {
	return isNamed(t, pkgGorillaMux, "Route")
}

func isServeMux(t types.Type) bool {
	return isNamed(t, pkgNetHTTP, "ServeMux")
}

func isHTTPServer(t types.Type) bool {
	if t == nil {
		return false
	}
	return isNamed(types.Unalias(t), pkgNetHTTP, "Server")
}

func isGinRouter(t types.Type) bool {
	return isNamed(t, pkgGin, "Engine") ||
		isNamed(t, pkgGin, "RouterGroup") ||
		isNamed(t, pkgGin, "IRouter") ||
		isNamed(t, pkgGin, "IRoutes")
}

func isGinContextType(t types.Type) bool {
	return isNamed(t, pkgGin, "Context")
}

func isChiPkgPath(path string) bool {
	return path == pkgChi || path == pkgChiV5 ||
		strings.HasPrefix(path, pkgChi+"/") ||
		strings.HasPrefix(path, pkgChiV5+"/")
}

func isChiRouter(t types.Type) bool {
	if !isChiPkgPath(typePkgPath(t)) {
		return false
	}
	switch typeName(t) {
	case "Mux", "Router":
		return true
	default:
		return false
	}
}

func isHttpRouter(t types.Type) bool {
	return isNamed(t, pkgHttpRouter, "Router")
}

func isHTTPHandlerType(t types.Type) bool {
	return isNamed(t, pkgNetHTTP, "Handler") || isNamed(t, pkgNetHTTP, "HandlerFunc")
}

func isLiveWriterType(t types.Type) bool {
	return implementsHTTPResponseWriter(t) || isGinContextType(t)
}

// isNetHTTPHandlerFuncConversion reports whether call is a typed
// net/http.HandlerFunc conversion according to types info. Identifier
// spelling HandlerFunc with an empty PkgPath is not enough: a function-
// valued local named HandlerFunc must not be treated as the conversion.
func (p *Program) isNetHTTPHandlerFuncConversion(pkg *packages.Package, call *ast.CallExpr) bool {
	if call == nil || pkg == nil || pkg.TypesInfo == nil {
		return false
	}
	fun := unwrapGenericInstantiation(pkg, call.Fun)
	tv, ok := pkg.TypesInfo.Types[fun]
	if !ok || !tv.IsType() {
		return false
	}
	return isNamed(tv.Type, pkgNetHTTP, "HandlerFunc")
}

func isHTTPHandlerFuncType(t types.Type) bool {
	if t == nil {
		return false
	}
	if isNamed(t, pkgNetHTTP, "HandlerFunc") {
		return true
	}
	sig, ok := types.Unalias(t).Underlying().(*types.Signature)
	if !ok || sig.Recv() != nil || sig.Params().Len() != 2 || sig.Results().Len() != 0 {
		return false
	}
	return isHTTPResponseWriterType(sig.Params().At(0).Type()) && isHTTPRequestType(sig.Params().At(1).Type())
}

func isHTTPRequestType(t types.Type) bool {
	return isNamed(t, pkgNetHTTP, "Request")
}

func isHTTPResponseWriterType(t types.Type) bool {
	return isNamed(t, pkgNetHTTP, "ResponseWriter")
}

// isHTTPRelatedFunc reports whether fn is an HTTP handler, middleware, or
// helper that takes/returns net/http or gin types. Interface method bodies
// that are not HTTP-related (cluster.ForwardMessage, ServeHTTP(*Msg), etc.)
// must not be walked as handlers — they can leak unreferenced schemas from
// json.Marshal. A net/http ServeHTTP(ResponseWriter, *Request) still
// matches via its parameter types.
func isHTTPRelatedFunc(fn *types.Func) bool {
	if fn == nil {
		return false
	}
	sig, ok := fn.Type().(*types.Signature)
	if !ok {
		return false
	}
	httpish := func(t types.Type) bool {
		return isHTTPHandlerType(t) || isHTTPRequestType(t) || isHTTPResponseWriterType(t) ||
			isGinContextType(t) || isHandlerMiddlewareType(t) || isHTTPContextType(t)
	}
	for i := 0; i < sig.Params().Len(); i++ {
		if httpish(sig.Params().At(i).Type()) {
			return true
		}
	}
	for i := 0; i < sig.Results().Len(); i++ {
		if httpish(sig.Results().At(i).Type()) {
			return true
		}
	}
	return false
}

func (p *Program) isChiPkgName(pkg *packages.Package, expr ast.Expr) bool {
	ident, ok := unparen(expr).(*ast.Ident)
	if !ok {
		return false
	}
	if pkg != nil && pkg.TypesInfo != nil {
		if obj := pkg.TypesInfo.ObjectOf(ident); obj != nil {
			if pn, ok := obj.(*types.PkgName); ok {
				return pn.Imported() != nil && isChiPkgPath(pn.Imported().Path())
			}
			return false
		}
	}
	return p.fileImportsChiIdent(pkg, ident)
}

func (p *Program) fileImportsChiIdent(pkg *packages.Package, ident *ast.Ident) bool {
	file := p.fileContaining(pkg, ident.Pos())
	if file == nil {
		return false
	}
	for _, spec := range file.Imports {
		path := strings.Trim(spec.Path.Value, `"`)
		if !isChiPkgPath(path) {
			continue
		}
		if spec.Name == nil {
			return ident.Name == "chi"
		}
		if spec.Name.Name == "_" || spec.Name.Name == "." {
			continue
		}
		return spec.Name.Name == ident.Name
	}
	return false
}

func (p *Program) typeOf(pkg *packages.Package, expr ast.Expr) types.Type {
	if pkg == nil || pkg.TypesInfo == nil || expr == nil {
		return nil
	}
	if tv, ok := pkg.TypesInfo.Types[expr]; ok {
		return tv.Type
	}
	if sel, ok := expr.(*ast.SelectorExpr); ok {
		if obj := pkg.TypesInfo.ObjectOf(sel.Sel); obj != nil {
			return obj.Type()
		}
	}
	if ident, ok := expr.(*ast.Ident); ok {
		if obj := pkg.TypesInfo.ObjectOf(ident); obj != nil {
			return obj.Type()
		}
	}
	return nil
}

func (p *Program) isPkgName(pkg *packages.Package, expr ast.Expr, pkgPath string) bool {
	switch e := expr.(type) {
	case *ast.Ident:
		if pkg != nil && pkg.TypesInfo != nil {
			if obj := pkg.TypesInfo.ObjectOf(e); obj != nil {
				if pn, ok := obj.(*types.PkgName); ok {
					return pn.Imported() != nil && pn.Imported().Path() == pkgPath
				}
				// Resolved to a value, type, or function — not a package name.
				return false
			}
		}
		// Fallback when types are incomplete: match the import alias or default name.
		want := defaultPkgName(pkgPath)
		if e.Name == want {
			return p.fileImports(pkg, e, pkgPath)
		}
		return p.fileImportsAlias(pkg, e.Name, pkgPath)
	}
	return false
}

func defaultPkgName(pkgPath string) string {
	if i := strings.LastIndex(pkgPath, "/"); i >= 0 {
		return pkgPath[i+1:]
	}
	return pkgPath
}

func (p *Program) fileImports(pkg *packages.Package, ident *ast.Ident, pkgPath string) bool {
	file := p.fileContaining(pkg, ident.Pos())
	if file == nil {
		return false
	}
	for _, spec := range file.Imports {
		path := strings.Trim(spec.Path.Value, `"`)
		if path != pkgPath {
			continue
		}
		if spec.Name == nil {
			return true
		}
		return spec.Name.Name == ident.Name
	}
	return false
}

func (p *Program) fileImportsAlias(pkg *packages.Package, alias, pkgPath string) bool {
	for _, file := range pkg.Syntax {
		for _, spec := range file.Imports {
			path := strings.Trim(spec.Path.Value, `"`)
			if path != pkgPath {
				continue
			}
			if spec.Name != nil && spec.Name.Name == alias {
				return true
			}
		}
	}
	return false
}

// staticCall is a resolved function or method call.
type staticCall struct {
	PkgPath  string
	Recv     string // named receiver type, empty for package functions
	Name     string
	RecvExpr ast.Expr
	Args     []ast.Expr
	Call     *ast.CallExpr
}

func (p *Program) resolveCall(pkg *packages.Package, call *ast.CallExpr) staticCall {
	if call == nil {
		return staticCall{}
	}
	sc := staticCall{Args: call.Args, Call: call}
	fun := unwrapGenericInstantiation(pkg, call.Fun)

	// Prefer type information.
	if pkg.TypesInfo != nil {
		var obj types.Object
		switch f := fun.(type) {
		case *ast.SelectorExpr:
			sc.RecvExpr = f.X
			obj = pkg.TypesInfo.ObjectOf(f.Sel)
		case *ast.Ident:
			obj = pkg.TypesInfo.ObjectOf(f)
		}
		if fn, ok := obj.(*types.Func); ok {
			sc.Name = fn.Name()
			if fn.Pkg() != nil {
				sc.PkgPath = fn.Pkg().Path()
			}
			if sig, ok := fn.Type().(*types.Signature); ok && sig.Recv() != nil {
				sc.Recv = typeName(sig.Recv().Type())
			}
			return sc
		}
	}

	// Name-based fallback.
	switch f := fun.(type) {
	case *ast.SelectorExpr:
		sc.RecvExpr = f.X
		sc.Name = f.Sel.Name
		if ident, ok := f.X.(*ast.Ident); ok {
			if t := p.typeOf(pkg, f.X); t != nil && typeName(t) != "" {
				// Prefer a resolved non-package receiver over a package-name
				// fallback (e.g. a local variable named gin).
				sc.PkgPath = typePkgPath(t)
				sc.Recv = typeName(t)
			} else if p.isPkgName(pkg, ident, pkgNetHTTP) {
				sc.PkgPath = pkgNetHTTP
			} else if p.isPkgName(pkg, ident, pkgGorillaMux) {
				sc.PkgPath = pkgGorillaMux
			} else if p.isPkgName(pkg, ident, pkgGin) {
				sc.PkgPath = pkgGin
			} else if p.isChiPkgName(pkg, ident) {
				if path := p.chiImportPathOf(pkg, ident); path != "" {
					sc.PkgPath = path
				} else {
					sc.PkgPath = pkgChiV5
				}
			} else if p.isPkgName(pkg, ident, pkgEncodingJSON) {
				sc.PkgPath = pkgEncodingJSON
			} else if p.isPkgName(pkg, ident, pkgEncodingXML) {
				sc.PkgPath = pkgEncodingXML
			} else if p.isPkgName(pkg, ident, pkgFmt) {
				sc.PkgPath = pkgFmt
			} else {
				// Best-effort: treat selector of a local ident as a method.
				sc.Recv = ident.Name
			}
		} else if t := p.typeOf(pkg, f.X); t != nil {
			sc.PkgPath = typePkgPath(t)
			sc.Recv = typeName(t)
		} else if inner, ok := f.X.(*ast.CallExpr); ok {
			// Chained call: infer from the inner call when possible.
			innerSC := p.resolveCall(pkg, inner)
			sc.PkgPath = innerSC.PkgPath
			if innerSC.Recv != "" {
				sc.Recv = innerSC.Recv
			}
		}
	case *ast.Ident:
		sc.Name = f.Name
	}
	return sc
}

func (c staticCall) is(pkgPath, recv, name string) bool {
	if c.Name != name {
		return false
	}
	if pkgPath != "" && c.PkgPath != "" && c.PkgPath != pkgPath {
		return false
	}
	if recv != "" && c.Recv != "" && c.Recv != recv {
		return false
	}
	return true
}

func (p *Program) chiImportPathOf(pkg *packages.Package, ident *ast.Ident) string {
	file := p.fileContaining(pkg, ident.Pos())
	if file == nil {
		return ""
	}
	for _, spec := range file.Imports {
		path := strings.Trim(spec.Path.Value, `"`)
		if !isChiPkgPath(path) {
			continue
		}
		if spec.Name == nil {
			if ident.Name == "chi" {
				return path
			}
			continue
		}
		if spec.Name.Name == ident.Name {
			return path
		}
	}
	return ""
}

func (p *Program) importsPath(pkgPath string) bool {
	for _, pkg := range p.userPackages() {
		for _, file := range pkg.Syntax {
			for _, spec := range file.Imports {
				if strings.Trim(spec.Path.Value, `"`) == pkgPath {
					return true
				}
			}
		}
		if pkg.Imports != nil {
			if _, ok := pkg.Imports[pkgPath]; ok {
				return true
			}
		}
	}
	return false
}
