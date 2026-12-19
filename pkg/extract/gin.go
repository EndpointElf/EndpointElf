package extract

import (
	"go/ast"
	"go/types"
	"net/http"

	"golang.org/x/tools/go/packages"
)

// ginAnyMethods is github.com/gin-gonic/gin.anyMethods, in that source order.
var ginAnyMethods = []string{
	http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch,
	http.MethodHead, http.MethodOptions, http.MethodDelete, http.MethodConnect,
	http.MethodTrace,
}

func (p *Program) detectGin(schemas map[string]*Schema) []Route {
	p.collectGinUses()

	var routes []Route
	for _, pkg := range p.userPackages() {
		for _, file := range pkg.Syntax {
			ast.Inspect(file, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok || !p.isGinRegistration(pkg, call) {
					return true
				}
				routes = append(routes, p.routesFromGinCall(pkg, file, call, schemas)...)
				return true
			})
		}
	}
	return routes
}

func isGinRouteName(name string) bool {
	switch name {
	case "GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS",
		"Any", "Handle", "Static", "StaticFile":
		return true
	default:
		return false
	}
}

func isGinStateName(name string) bool {
	switch name {
	case "New", "Default", "Group", "Use",
		"GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS",
		"Any", "Handle", "Static", "StaticFile", "StaticFS", "StaticFileFS", "Match":
		return true
	default:
		return false
	}
}

func (p *Program) isGinRegistration(pkg *packages.Package, call *ast.CallExpr) bool {
	sc := p.resolveCall(pkg, call)
	if !isGinRouteName(sc.Name) {
		return false
	}
	return p.isGinCall(pkg, sc)
}

func (p *Program) isGinCall(pkg *packages.Package, sc staticCall) bool {
	if sc.PkgPath == pkgGin {
		return true
	}
	if t := p.typeOf(pkg, sc.RecvExpr); isGinRouter(t) {
		return true
	}
	if sc.PkgPath != "" {
		return false
	}
	switch e := unparen(sc.RecvExpr).(type) {
	case *ast.Ident, *ast.SelectorExpr:
		if obj := p.objectOf(pkg, e); obj != nil {
			if st := p.objs[obj]; st != nil && st.kind == kindGin {
				return true
			}
		}
	}
	if sc.Recv == "Engine" || sc.Recv == "RouterGroup" {
		return true
	}
	if (sc.Name == "New" || sc.Name == "Default") && sc.Recv == "" && sc.RecvExpr != nil {
		return p.isPkgName(pkg, sc.RecvExpr, pkgGin)
	}
	return false
}

func (p *Program) routesFromGinCall(pkg *packages.Package, file *ast.File, call *ast.CallExpr, schemas map[string]*Schema) []Route {
	sc := p.resolveCall(pkg, call)
	env := localEnvAround(pkg, file, call.Pos())

	strArg := func(i int) (string, bool) {
		if i >= len(sc.Args) {
			return "", false
		}
		return p.stringValueEnv(pkg, sc.Args[i], env)
	}

	var (
		methods  []string
		relPath  string
		handlers []ast.Expr
		ok       bool
	)

	switch sc.Name {
	case "GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS":
		relPath, ok = strArg(0)
		if !ok {
			return nil
		}
		methods = []string{sc.Name}
		if len(sc.Args) > 1 {
			handlers = sc.Args[1:]
		}
	case "Any":
		relPath, ok = strArg(0)
		if !ok {
			return nil
		}
		methods = append([]string(nil), ginAnyMethods...)
		if len(sc.Args) > 1 {
			handlers = sc.Args[1:]
		}
	case "Handle":
		if len(sc.Args) < 2 {
			return nil
		}
		method, mok := p.methodValue(pkg, sc.Args[0])
		relPath, ok = strArg(1)
		if !mok || !ok || method == "" {
			return nil
		}
		methods = []string{method}
		if len(sc.Args) > 2 {
			handlers = sc.Args[2:]
		}
	case "Static":
		relPath, ok = strArg(0)
		if !ok {
			return nil
		}
		methods = []string{http.MethodGet, http.MethodHead}
		return p.ginStaticRoutes(pkg, file, call, sc.RecvExpr, methods, relPath, true, schemas)
	case "StaticFile":
		relPath, ok = strArg(0)
		if !ok {
			return nil
		}
		methods = []string{http.MethodGet, http.MethodHead}
		return p.ginStaticRoutes(pkg, file, call, sc.RecvExpr, methods, relPath, false, schemas)
	default:
		return nil
	}

	if len(handlers) == 0 {
		return nil
	}

	info := p.applyGinHandlers(pkg, handlers, schemas)
	summary := commentBefore(file, call.Pos(), p.fset)
	src := p.position(call.Pos())
	methods = sortMethods(methods)

	var routes []Route
	for _, ref := range p.routerRefsOf(pkg, sc.RecvExpr) {
		full := joinPaths(templateOfState(ref), relPath)
		path, pathParams := ginOpenAPIPath(full)
		refInfo := p.applyRouterMiddleware(ref.routerID, info, schemas)
		params := mergeParams(pathParams, refInfo.params)

		for _, method := range methods {
			routes = append(routes, Route{
				Method:      method,
				Path:        path,
				Summary:     summary,
				Framework:   FrameworkGin,
				Params:      append([]Param(nil), params...),
				RequestBody: refInfo.body,
				Responses:   append([]Response(nil), refInfo.responses...),
				Source:      src,
			})
		}
	}
	return routes
}

func (p *Program) ginStaticRoutes(pkg *packages.Package, file *ast.File, call *ast.CallExpr, recv ast.Expr, methods []string, relPath string, catchAll bool, schemas map[string]*Schema) []Route {
	summary := commentBefore(file, call.Pos(), p.fset)
	src := p.position(call.Pos())
	info := handlerInfo{
		responses: []Response{{Status: http.StatusOK, Description: statusText(http.StatusOK)}},
	}
	methods = sortMethods(methods)

	var routes []Route
	for _, ref := range p.routerRefsOf(pkg, recv) {
		base := joinPaths(templateOfState(ref), relPath)
		paths := []string{base}
		if catchAll {
			paths = []string{joinPaths(base, "/*filepath")}
		}
		refInfo := p.applyRouterMiddleware(ref.routerID, info, schemas)
		for _, raw := range paths {
			path, pathParams := ginOpenAPIPath(raw)
			params := mergeParams(pathParams, refInfo.params)
			for _, method := range methods {
				routes = append(routes, Route{
					Method:      method,
					Path:        path,
					Summary:     summary,
					Framework:   FrameworkGin,
					Params:      append([]Param(nil), params...),
					RequestBody: refInfo.body,
					Responses:   append([]Response(nil), refInfo.responses...),
					Source:      src,
				})
			}
		}
	}
	return routes
}

func (p *Program) applyGinHandlers(pkg *packages.Package, handlers []ast.Expr, schemas map[string]*Schema) handlerInfo {
	if len(handlers) == 0 {
		return handlerInfo{}
	}
	info := p.inspectHandler(pkg, handlers[len(handlers)-1], schemas)
	if len(handlers) == 1 {
		return info
	}

	seenMW := map[string]bool{}
	var mwInfo handlerInfo
	for _, h := range handlers[:len(handlers)-1] {
		key := p.middlewareKey(pkg, h)
		if seenMW[key] {
			continue
		}
		seenMW[key] = true
		got := p.inspectHandlerRaw(pkg, h, schemas)
		mwInfo.params = mergeParams(mwInfo.params, got.params)
		mwInfo.responses = mergeResponses(mwInfo.responses, got.responses)
		if mwInfo.body == nil {
			mwInfo.body = got.body
		}
	}
	info.params = mergeParams(mwInfo.params, info.params)
	info.responses = mergeResponses(mwInfo.responses, info.responses)
	if info.body == nil {
		info.body = mwInfo.body
	}
	return info
}

func (p *Program) collectGinUses() {
	if p.routerUses == nil {
		p.routerUses = make(map[string][]gorillaMW)
	}
	for _, pkg := range p.userPackages() {
		for _, file := range pkg.Syntax {
			ast.Inspect(file, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				sc := p.resolveCall(pkg, call)
				if !p.isGinCall(pkg, sc) {
					return true
				}
				switch sc.Name {
				case "Use":
					if len(sc.Args) == 0 || sc.RecvExpr == nil {
						return true
					}
					for _, id := range p.routerIDsOf(pkg, sc.RecvExpr) {
						for _, a := range sc.Args {
							p.routerUses[id] = append(p.routerUses[id], gorillaMW{pkg: pkg, expr: a})
						}
					}
				case "Group":
					if len(sc.Args) < 2 {
						return true
					}
					st, ok := p.stateFromGinCall(pkg, call, sc)
					if !ok || st.routerID == "" {
						return true
					}
					for _, a := range sc.Args[1:] {
						p.routerUses[st.routerID] = append(p.routerUses[st.routerID], gorillaMW{pkg: pkg, expr: a})
					}
				}
				return true
			})
		}
	}
}

// stateFromGinCall resolves gin.New/Default, Group, and IRoutes methods that
// preserve the receiver's router identity. Group prefix is taken from the
// already-stored parent state (single pass) so a long Group().Group() chain is
// linear in depth.
func (p *Program) stateFromGinCall(pkg *packages.Package, call *ast.CallExpr, sc staticCall) (objectState, bool) {
	switch sc.Name {
	case "New", "Default":
		if sc.Recv != "" {
			return objectState{}, false
		}
		if sc.PkgPath != pkgGin && !(sc.RecvExpr != nil && p.isPkgName(pkg, sc.RecvExpr, pkgGin)) {
			return objectState{}, false
		}
		return objectState{kind: kindGin, routerID: p.posKey(call.Pos())}, true
	case "Group":
		if !p.isGinCall(pkg, sc) {
			if _, ok := p.stateFromIdentGin(pkg, sc.RecvExpr); !ok {
				return objectState{}, false
			}
		}
		recv, _ := p.stateFromExpr(pkg, sc.RecvExpr)
		parent := templateOfState(recv)
		if parent == "/" {
			parent = ""
		}
		id := p.posKey(call.Pos())
		if recv.routerID != "" && recv.routerID != id {
			p.routerParent[id] = recv.routerID
		}
		prefix := parent
		if len(sc.Args) > 0 {
			if seg, ok := p.stringValue(pkg, sc.Args[0]); ok {
				prefix = joinPaths(parent, seg)
			}
		}
		return objectState{kind: kindGin, prefix: prefix, routerID: id}, true
	default:
		if !isGinStateName(sc.Name) || !p.isGinCall(pkg, sc) {
			return objectState{}, false
		}
		if st, ok := p.stateFromExpr(pkg, sc.RecvExpr); ok {
			return st, true
		}
		return objectState{kind: kindGin}, true
	}
}

func (p *Program) stateFromIdentGin(pkg *packages.Package, expr ast.Expr) (objectState, bool) {
	switch e := unparen(expr).(type) {
	case *ast.Ident, *ast.SelectorExpr:
		if obj := p.objectOf(pkg, e); obj != nil {
			if st := p.objs[obj]; st != nil && st.kind == kindGin {
				return *st, true
			}
		}
	}
	return objectState{}, false
}

func (p *Program) isGinFactoryCall(pkg *packages.Package, call *ast.CallExpr) bool {
	sc := p.resolveCall(pkg, call)
	switch sc.Name {
	case "New", "Default":
		return sc.PkgPath == pkgGin || (sc.Recv == "" && sc.RecvExpr != nil && p.isPkgName(pkg, sc.RecvExpr, pkgGin))
	case "Group", "Use":
		return sc.PkgPath == pkgGin || isGinRouter(p.typeOf(pkg, call)) || p.isGinCall(pkg, sc)
	}
	return false
}

func ginOpenAPIPath(path string) (string, []Param) {
	return openAPIPath(convertGinWildcards(path))
}

func (in *inspector) handleGinCall(call *ast.CallExpr, sc staticCall) bool {
	if !in.isGinContext(sc.RecvExpr) && sc.PkgPath != pkgGin {
		return false
	}
	if sc.PkgPath != pkgGin && sc.PkgPath != "" && !in.isGinContext(sc.RecvExpr) {
		return false
	}

	switch sc.Name {
	case "Param":
		if len(sc.Args) >= 1 {
			if key, ok := in.p.stringValue(in.pkg, sc.Args[0]); ok && key != "" {
				in.params = mergeParams(in.params, []Param{{
					Name:     key,
					In:       InPath,
					Required: true,
					Schema:   &Schema{Type: "string"},
				}})
			}
		}
		return true
	case "Query", "DefaultQuery", "GetQuery", "QueryArray", "GetQueryArray":
		if len(sc.Args) >= 1 {
			if key, ok := in.p.stringValue(in.pkg, sc.Args[0]); ok && key != "" {
				sch := &Schema{Type: "string"}
				if sc.Name == "QueryArray" || sc.Name == "GetQueryArray" {
					sch = &Schema{Type: "array", Items: &Schema{Type: "string"}}
				}
				p := Param{Name: key, In: InQuery, Schema: sch}
				if sc.Name == "DefaultQuery" && len(sc.Args) >= 2 {
					if def, ok := in.p.stringValue(in.pkg, sc.Args[1]); ok {
						p.Example = def
					}
				}
				in.params = mergeParams(in.params, []Param{p})
			}
		}
		return true
	case "GetHeader":
		if len(sc.Args) >= 1 {
			if key, ok := in.p.stringValue(in.pkg, sc.Args[0]); ok && key != "" {
				in.params = mergeParams(in.params, []Param{{
					Name:     http.CanonicalHeaderKey(key),
					In:       InHeader,
					Required: false,
					Schema:   &Schema{Type: "string"},
				}})
			}
		}
		return true
	case "ShouldBindJSON", "BindJSON", "ShouldBind", "Bind":
		if len(sc.Args) >= 1 {
			t := in.p.typeOf(in.pkg, sc.Args[0])
			if ptr, ok := t.(*types.Pointer); ok {
				t = ptr.Elem()
			}
			in.reqBody = &Body{
				ContentType: "application/json",
				Schema:      in.p.schemaOf(t, in.schemas),
				Required:    true,
			}
		}
		return true
	case "JSON", "IndentedJSON", "PureJSON", "AbortWithStatusJSON":
		if len(sc.Args) >= 1 {
			code, ok := in.p.intValue(in.pkg, sc.Args[0])
			if !ok || code <= 0 {
				return true
			}
			var body *Body
			if len(sc.Args) >= 2 {
				arg := in.resolveValue(sc.Args[1])
				body = in.finishBody(&Body{
					ContentType: "application/json",
					Schema:      in.p.schemaOf(in.p.typeOf(in.pkg, sc.Args[1]), in.schemas),
					Example:     in.p.exampleFromExprTag(in.pkg, arg, "json"),
				})
			}
			in.addResponse(code, body)
		}
		return true
	case "String":
		if len(sc.Args) >= 1 {
			code, ok := in.p.intValue(in.pkg, sc.Args[0])
			if !ok || code <= 0 {
				return true
			}
			var ex any
			if len(sc.Args) >= 2 {
				ex = in.p.exampleFromExpr(in.pkg, sc.Args[1])
			}
			in.addResponse(code, in.finishBody(&Body{
				ContentType: "text/plain",
				Schema:      &Schema{Type: "string"},
				Example:     ex,
			}))
		}
		return true
	case "Data":
		if len(sc.Args) >= 1 {
			code, ok := in.p.intValue(in.pkg, sc.Args[0])
			if !ok || code <= 0 {
				return true
			}
			ct := "application/octet-stream"
			if len(sc.Args) >= 2 {
				if s, ok := in.p.stringValue(in.pkg, sc.Args[1]); ok && s != "" {
					ct = s
				}
			}
			in.addResponse(code, &Body{ContentType: ct, Schema: &Schema{Type: "string"}})
		}
		return true
	case "Status", "AbortWithStatus":
		if len(sc.Args) >= 1 {
			if code, ok := in.p.intValue(in.pkg, sc.Args[0]); ok && code > 0 {
				in.addResponse(code, nil)
			}
		}
		return true
	case "Next", "Abort":
		return true
	}
	return false
}

func (in *inspector) isGinContext(expr ast.Expr) bool {
	if expr == nil {
		return false
	}
	expr = unparen(expr)
	if in.cName != "" && identName(expr) == in.cName {
		return true
	}
	if ident, ok := expr.(*ast.Ident); ok && in.pkg != nil && in.pkg.TypesInfo != nil && in.ginCtxVars != nil {
		if obj := in.pkg.TypesInfo.ObjectOf(ident); obj != nil && in.ginCtxVars[obj] {
			return true
		}
	}
	return isGinContextType(in.p.typeOf(in.pkg, expr))
}

func (in *inspector) recordGinContextAssign(stmt *ast.AssignStmt) {
	if in.pkg == nil || in.pkg.TypesInfo == nil {
		return
	}
	for i, lhs := range stmt.Lhs {
		ident, ok := lhs.(*ast.Ident)
		if !ok || ident.Name == "_" {
			continue
		}
		obj := in.pkg.TypesInfo.ObjectOf(ident)
		if obj == nil {
			continue
		}
		var rhs ast.Expr
		if len(stmt.Rhs) == 1 {
			rhs = stmt.Rhs[0]
		} else if i < len(stmt.Rhs) {
			rhs = stmt.Rhs[i]
		} else {
			continue
		}
		if in.isGinContext(rhs) {
			if in.ginCtxVars == nil {
				in.ginCtxVars = map[types.Object]bool{}
			}
			in.ginCtxVars[obj] = true
			continue
		}
		if in.ginCtxVars != nil {
			delete(in.ginCtxVars, obj)
		}
	}
}

func isGinContextTypeExpr(expr ast.Expr) bool {
	star, ok := unparen(expr).(*ast.StarExpr)
	if !ok {
		return false
	}
	switch t := unparen(star.X).(type) {
	case *ast.SelectorExpr:
		return t.Sel.Name == "Context"
	case *ast.Ident:
		return t.Name == "Context"
	}
	return false
}
