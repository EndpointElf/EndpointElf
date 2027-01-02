package extract

import (
	"go/ast"
	"go/types"
	"net/http"
	"strings"

	"golang.org/x/tools/go/packages"
)

// ginAnyMethods is github.com/gin-gonic/gin.anyMethods, in that source order.
// CONNECT is included here because Gin registers it, but OpenAPI 3.0 PathItem
// has no connect field. pkg/openapi warns and omits CONNECT when writing spec.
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
	routes = append(routes, p.wrapperGinRoutes(schemas)...)
	return routes
}

func isGinRouteName(name string) bool {
	switch name {
	case "GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS",
		"Any", "Handle", "Match", "Static", "StaticFile", "StaticFS", "StaticFileFS":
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
	var routes []Route
	for _, sub := range p.eachRangeSubst(pkg, file, call) {
		routes = append(routes, p.routesFromGinCallSubst(pkg, file, call, schemas, sub)...)
	}
	return routes
}

func (p *Program) routesFromGinCallSubst(pkg *packages.Package, file *ast.File, call *ast.CallExpr, schemas map[string]*Schema, sub rangeSubst) []Route {
	sc := p.resolveCall(pkg, call)
	origArgs := sc.Args
	sc, bad := p.applyRangeSubst(pkg, sc, sub)
	if bad != nil {
		p.warnUnresolvedPath(call.Pos(), bad)
		return nil
	}
	env := localEnvAround(pkg, file, call.Pos())

	strArg := func(i int) (string, bool) {
		if i >= len(sc.Args) {
			return "", false
		}
		return p.evalGinPath(pkg, sc.Args[i], env)
	}
	pathArg := func(i int) ast.Expr {
		if i >= len(sc.Args) {
			return nil
		}
		return sc.Args[i]
	}

	var (
		methods      []string
		relPath      string
		handlers     []ast.Expr
		handlerStart int
		ok           bool
	)

	switch sc.Name {
	case "GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS":
		relPath, ok = strArg(0)
		if !ok {
			if sub.active() || !p.skipUnresolvedWrapperPath(pkg, call.Pos(), pathArg(0)) {
				p.warnUnresolvedPath(call.Pos(), pathArg(0))
			}
			return nil
		}
		methods = []string{sc.Name}
		if len(sc.Args) > 1 {
			handlerStart = 1
			handlers = sc.Args[1:]
		}
	case "Any":
		relPath, ok = strArg(0)
		if !ok {
			if sub.active() || !p.skipUnresolvedWrapperPath(pkg, call.Pos(), pathArg(0)) {
				p.warnUnresolvedPath(call.Pos(), pathArg(0))
			}
			return nil
		}
		methods = append([]string(nil), ginAnyMethods...)
		if len(sc.Args) > 1 {
			handlerStart = 1
			handlers = sc.Args[1:]
		}
	case "Handle":
		if len(sc.Args) < 2 {
			return nil
		}
		method, mok := p.methodValueOwned(pkg, sc.Args[0])
		relPath, ok = strArg(1)
		if !ok {
			if sub.active() || !p.skipUnresolvedWrapperPath(pkg, call.Pos(), pathArg(1)) {
				p.warnUnresolvedPath(call.Pos(), pathArg(1))
			}
			return nil
		}
		if !mok || method == "" {
			if sub.active() {
				p.warnUnresolvedPath(call.Pos(), sc.Args[0])
			}
			return nil
		}
		methods = []string{method}
		if len(sc.Args) > 2 {
			handlerStart = 2
			handlers = sc.Args[2:]
		}
	case "Match":
		if len(sc.Args) < 2 {
			return nil
		}
		methods = p.ginMatchMethods(pkg, sc.Args[0])
		relPath, ok = strArg(1)
		if !ok {
			if sub.active() || !p.skipUnresolvedWrapperPath(pkg, call.Pos(), pathArg(1)) {
				p.warnUnresolvedPath(call.Pos(), pathArg(1))
			}
			return nil
		}
		if len(methods) == 0 {
			return nil
		}
		if len(sc.Args) > 2 {
			handlerStart = 2
			handlers = sc.Args[2:]
		}
	case "Static", "StaticFS":
		relPath, ok = strArg(0)
		if !ok {
			p.warnUnresolvedPath(call.Pos(), pathArg(0))
			return nil
		}
		methods = []string{http.MethodGet, http.MethodHead}
		return p.ginStaticRoutes(pkg, file, call, sc.RecvExpr, methods, relPath, true, schemas)
	case "StaticFile", "StaticFileFS":
		relPath, ok = strArg(0)
		if !ok {
			p.warnUnresolvedPath(call.Pos(), pathArg(0))
			return nil
		}
		methods = []string{http.MethodGet, http.MethodHead}
		return p.ginStaticRoutes(pkg, file, call, sc.RecvExpr, methods, relPath, false, schemas)
	default:
		return nil
	}

	if len(handlers) == 0 {
		if sub.active() {
			p.warnUnresolvedPath(call.Pos(), call)
		}
		return nil
	}
	for i, h := range handlers {
		if p.skipUnknownTableHandlerArg(pkg, origArgs, handlerStart+i, h, sub, call.Pos()) {
			return nil
		}
	}

	summary := commentBefore(file, call.Pos(), p.fset)
	src := p.position(call.Pos())
	methods = sortMethods(methods)

	var routes []Route
	for _, ref := range p.routerRefsOf(pkg, sc.RecvExpr) {
		if ref.unresolved {
			p.warnUnresolvedPath(call.Pos(), unresolvedPathExpr(ref, sc.RecvExpr))
			continue
		}
		full := joinGinPaths(ginTemplateOfState(ref), relPath)
		path, pathParams := ginOpenAPIPath(full)

		for _, method := range methods {
			mwInfo := p.inspectRouterMiddlewareAt(ref.routerID, schemas, call.Pos(), method, methodKnow{})
			scoped := p.applyGinHandlersFilter(pkg, handlers, schemas, method, mwInfo.methodOut)
			refInfo := overlayHandlerInfo(mwInfo, scoped, schemas)
			params := mergeParams(pathParams, refInfo.params)
			routes = append(routes, finishRoute(Route{
				Method:      method,
				Path:        path,
				Summary:     summary,
				Framework:   FrameworkGin,
				Params:      append([]Param(nil), params...),
				RequestBody: refInfo.body,
				Responses:   append([]Response(nil), refInfo.responses...),
				Source:      src,
			}, refInfo))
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
		if ref.unresolved {
			p.warnUnresolvedPath(call.Pos(), unresolvedPathExpr(ref, recv))
			continue
		}
		base := joinGinPaths(ginTemplateOfState(ref), relPath)
		paths := []string{base}
		if catchAll {
			paths = []string{joinGinPaths(base, "/*filepath")}
		}
		for _, raw := range paths {
			path, pathParams := ginOpenAPIPath(raw)
			for _, method := range methods {
				refInfo := p.applyRouterMiddlewareAt(ref.routerID, info, schemas, call.Pos(), method)
				params := mergeParams(pathParams, refInfo.params)
				routes = append(routes, finishRoute(Route{
					Method:      method,
					Path:        path,
					Summary:     summary,
					Framework:   FrameworkGin,
					Params:      append([]Param(nil), params...),
					RequestBody: refInfo.body,
					Responses:   append([]Response(nil), refInfo.responses...),
					Source:      src,
				}, refInfo))
			}
		}
	}
	return routes
}

func (p *Program) applyGinHandlersFilter(pkg *packages.Package, handlers []ast.Expr, schemas map[string]*Schema, filterMethod string, incoming methodKnow) handlerInfo {
	handlers = p.expandGinHandlers(pkg, handlers)
	if len(handlers) == 0 {
		return handlerInfo{methodOut: incoming}
	}

	method := incoming
	var mwInfo handlerInfo
	if len(handlers) > 1 {
		seenMW := map[string]bool{}
		for _, h := range handlers[:len(handlers)-1] {
			hPkg := p.exprPkg(pkg, h)
			key := p.middlewareKey(hPkg, h)
			if seenMW[key] {
				continue
			}
			seenMW[key] = true
			got := p.inspectHandlerRawFilterIn(hPkg, h, schemas, filterMethod, method)
			mwInfo.params = mergeParams(mwInfo.params, got.params)
			mwInfo.responses = mergeResponses(mwInfo.responses, got.responses, schemas)
			mwInfo.auth.merge(got.auth)
			mwInfo.mergeSecurityProvenance(got)
			mwInfo.appendSecurityGates(got)
			if mwInfo.body == nil {
				mwInfo.body = got.body
			}
			if filterMethod != "" {
				method = got.methodOut
			}
		}
	}
	last := handlers[len(handlers)-1]
	info := p.inspectHandlerFilterIn(p.exprPkg(pkg, last), last, schemas, filterMethod, method)
	info.params = mergeParams(mwInfo.params, info.params)
	if len(handlers) > 1 {
		info.params = clearInferredQueryRequired(info.params)
	}
	info.responses = mergeResponses(mwInfo.responses, info.responses, schemas)
	info.auth.merge(mwInfo.auth)
	info.mergeSecurityProvenance(mwInfo)
	info.securityGates = append(append([][]SecurityRequirement(nil), mwInfo.securityGates...), info.securityGates...)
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
					handlers := p.expandGinHandlers(pkg, sc.Args)
					for _, id := range p.routerIDsOf(pkg, sc.RecvExpr) {
						for _, a := range handlers {
							p.routerUses[id] = append(p.routerUses[id], gorillaMW{pkg: pkg, expr: a, pos: call.Pos()})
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
					handlers := p.expandGinHandlers(pkg, sc.Args[1:])
					ids := []string{st.routerID}
					if p.extraCallStates != nil {
						for _, extra := range p.extraCallStates[p.posKey(call.Pos())] {
							if extra.routerID != "" {
								ids = append(ids, extra.routerID)
							}
						}
					}
					for _, id := range ids {
						for _, a := range handlers {
							p.routerUses[id] = append(p.routerUses[id], gorillaMW{pkg: pkg, expr: a, pos: call.Pos()})
						}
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
		states := p.ginGroupStates(pkg, call, sc)
		if len(states) == 0 {
			return objectState{}, false
		}
		if p.extraCallStates == nil {
			p.extraCallStates = make(map[string][]objectState)
		}
		key := p.posKey(call.Pos())
		if len(states) > 1 {
			p.extraCallStates[key] = states[1:]
		} else {
			delete(p.extraCallStates, key)
		}
		return states[0], true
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

func (p *Program) ginGroupStates(pkg *packages.Package, call *ast.CallExpr, sc staticCall) []objectState {
	parents := p.routerRefsOf(pkg, sc.RecvExpr)
	if len(parents) == 1 && parents[0].kind == kindUnknown && parents[0].routerID == "" && parents[0].prefix == "" {
		parents = []objectState{{kind: kindGin}}
	}

	var (
		seg     string
		segOK   bool
		segSeen bool
	)
	if len(sc.Args) > 0 {
		segSeen = true
		file := p.fileContaining(pkg, call.Pos())
		env := localEnvAround(pkg, file, call.Pos())
		seg, segOK = p.evalGinPath(pkg, sc.Args[0], env)
	}

	var out []objectState
	seen := map[string]bool{}
	for i, parent := range parents {
		id := p.posKey(call.Pos())
		if i > 0 {
			if parent.routerID != "" {
				id = id + "#" + parent.routerID
			} else {
				id = id + "#extra"
			}
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		if parent.routerID != "" && parent.routerID != id {
			p.routerParent[id] = parent.routerID
		}
		st := objectState{kind: kindGin, routerID: id}
		if parent.unresolved || (segSeen && !segOK) {
			st.unresolved = true
			st.unresolvedExpr = parent.unresolvedExpr
			if st.unresolvedExpr == nil && segSeen && !segOK && len(sc.Args) > 0 {
				st.unresolvedExpr = sc.Args[0]
			}
			out = append(out, st)
			continue
		}
		parentPrefix := ginTemplateOfState(parent)
		if parentPrefix == "/" {
			parentPrefix = ""
		}
		if segOK {
			st.prefix = joinGinPaths(parentPrefix, seg)
		} else {
			st.prefix = parentPrefix
		}
		out = append(out, st)
	}
	return out
}

func (p *Program) ginMatchMethods(pkg *packages.Package, expr ast.Expr) []string {
	expr = unparen(expr)
	lit, ok := expr.(*ast.CompositeLit)
	if !ok {
		if m, ok := p.methodValueOwned(pkg, expr); ok {
			return []string{m}
		}
		return nil
	}
	var methods []string
	for _, elt := range lit.Elts {
		if kv, ok := elt.(*ast.KeyValueExpr); ok {
			elt = kv.Value
		}
		if m, ok := p.methodValueOwned(pkg, elt); ok {
			methods = append(methods, m)
		}
	}
	return methods
}

func (p *Program) expandGinHandlers(pkg *packages.Package, args []ast.Expr) []ast.Expr {
	if len(args) == 0 {
		return args
	}
	var out []ast.Expr
	for _, a := range args {
		out = append(out, p.expandGinHandlerArg(pkg, a)...)
	}
	return out
}

func (p *Program) expandGinHandlerArg(pkg *packages.Package, expr ast.Expr) []ast.Expr {
	expr = unparen(expr)
	lit, ok := expr.(*ast.CompositeLit)
	if !ok {
		return []ast.Expr{expr}
	}
	if !p.looksLikeGinHandlerSlice(pkg, lit) {
		return []ast.Expr{expr}
	}
	if len(lit.Elts) == 0 {
		return nil
	}
	var out []ast.Expr
	for _, elt := range lit.Elts {
		if kv, ok := elt.(*ast.KeyValueExpr); ok {
			elt = kv.Value
		}
		out = append(out, p.expandGinHandlerArg(pkg, elt)...)
	}
	return out
}

func (p *Program) looksLikeGinHandlerSlice(pkg *packages.Package, lit *ast.CompositeLit) bool {
	t := p.typeOf(pkg, lit)
	if t == nil && lit.Type != nil {
		t = p.typeOf(pkg, lit.Type)
	}
	if t == nil {
		return lit.Type != nil
	}
	sl, ok := t.Underlying().(*types.Slice)
	if !ok {
		arr, ok := t.Underlying().(*types.Array)
		if !ok {
			return false
		}
		return isNamed(arr.Elem(), pkgGin, "HandlerFunc") || typeName(arr.Elem()) == "HandlerFunc"
	}
	return isNamed(sl.Elem(), pkgGin, "HandlerFunc") || typeName(sl.Elem()) == "HandlerFunc"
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
	return openAPIPathNames(convertGinWildcards(path), false)
}

func ginTemplateOfState(st objectState) string {
	if st.prefix == "" && st.path == "" {
		return ""
	}
	return joinGinPaths(st.prefix, st.path)
}

func unresolvedPathExpr(st objectState, fallback ast.Expr) ast.Expr {
	if st.unresolvedExpr != nil {
		return st.unresolvedExpr
	}
	return fallback
}

func (in *inspector) handleGinCall(call *ast.CallExpr, sc staticCall) bool {
	if !in.isGinContext(sc.RecvExpr) && sc.PkgPath != pkgGin {
		return false
	}
	if sc.PkgPath != pkgGin && sc.PkgPath != "" && !in.isGinContext(sc.RecvExpr) {
		return false
	}

	if ct := ginRenderContentType(sc.Name); ct != "" {
		in.applyGinRender(sc, ct)
		return true
	}

	switch sc.Name {
	case "Param":
		if len(sc.Args) >= 1 {
			if key, ok := in.stringValue(sc.Args[0]); ok && key != "" {
				in.addParams([]Param{{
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
			if key, ok := in.stringValue(sc.Args[0]); ok && key != "" {
				sch := &Schema{Type: "string"}
				if sc.Name == "QueryArray" || sc.Name == "GetQueryArray" {
					sch = &Schema{Type: "array", Items: &Schema{Type: "string"}}
				}
				p := Param{Name: key, In: InQuery, Schema: sch}
				if sc.Name == "DefaultQuery" && len(sc.Args) >= 2 {
					if def, ok := in.stringValue(sc.Args[1]); ok {
						p.Example = def
					}
				}
				in.addParams([]Param{p})
			}
		}
		return true
	case "GetHeader":
		if len(sc.Args) >= 1 {
			if key, ok := in.stringValue(sc.Args[0]); ok && key != "" {
				in.addParams([]Param{{
					Name:     http.CanonicalHeaderKey(key),
					In:       InHeader,
					Required: false,
					Schema:   &Schema{Type: "string"},
				}})
			}
		}
		return true
	case "ShouldBindJSON", "BindJSON",
		"ShouldBindXML", "BindXML",
		"ShouldBindYAML", "BindYAML",
		"ShouldBindTOML", "BindTOML",
		"ShouldBindPlain", "BindPlain",
		"ShouldBindQuery", "BindQuery",
		"ShouldBindHeader", "BindHeader",
		"ShouldBindUri", "BindUri",
		"ShouldBindBodyWithJSON", "ShouldBindBodyWithXML",
		"ShouldBindBodyWithYAML", "ShouldBindBodyWithTOML",
		"ShouldBindBodyWithPlain":
		in.applyGinBind(sc, ginBindKindFromMethod(sc.Name))
		return true
	case "MustBindWith", "ShouldBindWith", "BindWith", "ShouldBindBodyWith":
		kind := ""
		if len(sc.Args) >= 2 {
			kind = in.ginBindingKind(sc.Args[1])
		}
		in.applyGinBind(sc, kind)
		return true
	case "ShouldBind", "Bind":
		// Bind/ShouldBind call binding.Default: GET (and HEAD, which has no
		// body) bind query/form fields; other methods content-negotiate a
		// request body. Bind aborts with 400 on failure; ShouldBind does not.
		in.applyGinBind(sc, ginNegotiateBindKind(in))
		return true
	case "Header":
		if len(sc.Args) >= 2 {
			key, ok := in.stringValue(sc.Args[0])
			if ok && key != "" {
				val, vok := in.stringValue(sc.Args[1])
				if vok && val == "" {
					// Gin deletes the header when the value is empty.
					return true
				}
				in.addHeader(key, val)
			}
		}
		return true
	case "String":
		if len(sc.Args) >= 1 {
			codes := in.intValues(sc.Args[0])
			if len(codes) == 0 {
				return true
			}
			var ex any
			if len(sc.Args) == 2 {
				ex = in.p.exampleFromExpr(in.pkg, sc.Args[1])
			}
			body := in.finishBody(&Body{
				ContentType: "text/plain",
				Schema:      &Schema{Type: "string"},
				Example:     ex,
			})
			wrote := false
			in.addStatusCodes(codes, body)
			for _, code := range codes {
				if code > 0 {
					wrote = true
				}
			}
			if wrote {
				in.definiteWrite()
			}
		}
		return true
	case "Data":
		if len(sc.Args) >= 1 {
			codes := in.intValues(sc.Args[0])
			if len(codes) == 0 {
				return true
			}
			ct := "application/octet-stream"
			if len(sc.Args) >= 2 {
				if s, ok := in.stringValue(sc.Args[1]); ok && s != "" {
					ct = normalizeContentType(s)
				}
			}
			wrote := false
			in.addStatusCodes(codes, &Body{ContentType: ct, Schema: &Schema{Type: "string"}})
			for _, code := range codes {
				if code > 0 {
					wrote = true
				}
			}
			if wrote {
				in.definiteWrite()
			}
		}
		return true
	case "Status", "AbortWithStatus", "AbortWithError":
		if len(sc.Args) >= 1 {
			codes := in.intValues(sc.Args[0])
			unknown := in.intUnknownOf(sc.Args[0]) || len(codes) == 0
			wrote := false
			in.addStatusCodes(codes, nil)
			for _, code := range codes {
				if code > 0 {
					wrote = true
				}
			}
			if unknown {
				in.unknownStatus = true
			}
			if wrote || unknown {
				in.definiteWrite()
			}
		}
		return true
	case "Next", "Abort":
		return true
	}
	return false
}

// applyGinRender records gin Context render helpers that take (code, obj).
func (in *inspector) applyGinRender(sc staticCall, contentType string) {
	if len(sc.Args) < 1 {
		return
	}
	codes := in.intValues(sc.Args[0])
	if len(codes) == 0 {
		return
	}
	var body *Body
	if len(sc.Args) >= 2 {
		arg := in.resolveValue(sc.Args[1])
		body = in.finishBody(&Body{
			ContentType: contentType,
			Schema:      in.schemaOfEncodedType(in.typeOfArg(sc.Args[1]), contentType),
			Example:     in.p.exampleFromExprTag(in.pkg, arg, "json"),
		})
		if sc.Name == "JSONP" && body != nil {
			// Gin JSONP writes JSON when callback is empty, javascript when set.
			body.Alternates = []*Body{{
				ContentType: "application/javascript",
				Schema:      body.Schema,
				Example:     body.Example,
			}}
		}
	}
	wrote := false
	in.addStatusCodes(codes, body)
	for _, code := range codes {
		if code > 0 {
			wrote = true
		}
	}
	if wrote {
		in.definiteWrite()
	}
}

func (in *inspector) isGinContext(expr ast.Expr) bool {
	if expr == nil {
		return false
	}
	expr = unparen(expr)
	if isGinContextType(in.p.typeOf(in.pkg, expr)) {
		return true
	}
	if ident, ok := expr.(*ast.Ident); ok && in.pkg != nil && in.pkg.TypesInfo != nil && in.ginCtxVars != nil {
		if obj := in.pkg.TypesInfo.ObjectOf(ident); obj != nil && in.ginCtxVars[obj] {
			return true
		}
	}
	if in.p.typeOf(in.pkg, expr) == nil && in.cName != "" && identName(expr) == in.cName {
		return true
	}
	return false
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

func ginBindKindFromMethod(name string) string {
	switch name {
	case "ShouldBindJSON", "BindJSON", "ShouldBindBodyWithJSON":
		return "JSON"
	case "ShouldBindXML", "BindXML", "ShouldBindBodyWithXML":
		return "XML"
	case "ShouldBindYAML", "BindYAML", "ShouldBindBodyWithYAML":
		return "YAML"
	case "ShouldBindTOML", "BindTOML", "ShouldBindBodyWithTOML":
		return "TOML"
	case "ShouldBindPlain", "BindPlain", "ShouldBindBodyWithPlain":
		return "Plain"
	case "ShouldBindQuery", "BindQuery":
		return "Query"
	case "ShouldBindHeader", "BindHeader":
		return "Header"
	case "ShouldBindUri", "BindUri":
		return "Uri"
	default:
		return ""
	}
}

func ginBindMustAbort(name string) bool {
	switch name {
	case "BindJSON", "BindXML", "BindYAML", "BindTOML", "BindPlain",
		"BindQuery", "BindHeader", "BindUri", "Bind", "MustBindWith", "BindWith":
		return true
	default:
		return false
	}
}

func ginBindingContentType(kind string) string {
	switch kind {
	case "JSON", "ProtoJSON":
		return "application/json"
	case "XML":
		return "application/xml"
	case "YAML":
		return "application/yaml"
	case "TOML":
		return "application/toml"
	case "ProtoBuf":
		return "application/x-protobuf"
	case "Form", "FormPost":
		return "application/x-www-form-urlencoded"
	case "FormMultipart":
		return "multipart/form-data"
	case "Plain":
		return "text/plain"
	case "MsgPack":
		return "application/msgpack"
	case "BSON":
		return "application/bson"
	default:
		return ""
	}
}

// ginRenderContentType is the media type gin writes for Context render helpers
// (charset parameters omitted, matching existing JSON/String recording).
func ginRenderContentType(name string) string {
	if name == "JSON" || name == "IndentedJSON" || name == "PureJSON" ||
		name == "SecureJSON" || name == "AsciiJSON" || name == "JSONP" ||
		name == "AbortWithStatusJSON" || name == "AbortWithStatusPureJSON" {
		return "application/json"
	}
	if name == "XML" {
		return "application/xml"
	}
	if name == "YAML" {
		return "application/yaml"
	}
	if name == "TOML" {
		return "application/toml"
	}
	if name == "ProtoBuf" {
		return "application/x-protobuf"
	}
	return ""
}

// ginNegotiateBodyKinds is github.com/gin-gonic/gin/binding.Default for
// non-GET methods, excluding binary engines that do not map to JSON Schema.
// JSON is first so it stays the primary content type after mergeRequestBody.
var ginNegotiateBodyKinds = []string{"JSON", "XML", "FormMultipart", "Form", "YAML", "TOML"}

func ginNegotiateBindKind(in *inspector) string {
	if in == nil {
		return "Negotiate"
	}
	method, ok := in.effectiveMethod()
	if ok && ginBindMethodUsesQuery(method) {
		return "Query"
	}
	return "Negotiate"
}

func ginBindMethodUsesQuery(method string) bool {
	switch strings.ToUpper(strings.TrimSpace(method)) {
	case http.MethodGet, http.MethodHead:
		return true
	default:
		return false
	}
}

func isGinBindingName(name string) bool {
	switch name {
	case "JSON", "XML", "YAML", "TOML", "ProtoBuf", "ProtoJSON",
		"Form", "FormPost", "FormMultipart", "Plain",
		"Query", "Header", "Uri", "MsgPack", "BSON":
		return true
	default:
		return false
	}
}

func ginBodyRank(ct string) int {
	switch ct {
	case "application/json":
		return 4
	case "application/xml", "text/xml":
		return 3
	case "multipart/form-data":
		return 2
	case "application/x-www-form-urlencoded":
		return 1
	default:
		return 0
	}
}

func (in *inspector) setGinRequestBody(body *Body) {
	if body == nil {
		return
	}
	if in.reqBody == nil {
		in.reqBody = body
		return
	}
	if ginBodyRank(body.ContentType) > ginBodyRank(in.reqBody.ContentType) {
		in.reqBody = body
	}
}

// mergeGinHelperBody keeps explicit-binder ranking from setGinRequestBody,
// and merges negotiated alternates when the primary content types tie.
func (in *inspector) mergeGinHelperBody(body *Body) {
	if body == nil {
		return
	}
	if in.reqBody != nil && ginBodyRank(body.ContentType) == ginBodyRank(in.reqBody.ContentType) {
		in.reqBody = mergeRequestBody(cloneRequestBody(in.reqBody), body)
		return
	}
	in.setGinRequestBody(body)
}

func (in *inspector) applyGinBind(sc staticCall, kind string) {
	if ginBindMustAbort(sc.Name) {
		// Binding fails only on the error path, which aborts the request.
		// Record that 400 without committing it as this path's status, so a
		// later success write (c.JSON(200, ...)) keeps its own status and body.
		in.recordResponse(http.StatusBadRequest, nil)
		if sc.Call != nil && in.discardedResultCalls[sc.Call] {
			// Gin AbortWithError commits 400 but the current handler continues.
			// Later writes still run and become the 400 body at runtime.
			in.ginBindShadow400 = true
		}
	}
	if len(sc.Args) < 1 {
		return
	}
	t := in.typeOfArg(sc.Args[0])
	if t != nil {
		t = types.Unalias(t)
	}
	if ptr, ok := t.(*types.Pointer); ok {
		t = ptr.Elem()
	}
	switch kind {
	case "Query":
		in.addGinBindParams(t, InQuery, []string{"form"})
	case "Header":
		in.addGinBindParams(t, InHeader, []string{"header"})
	case "Uri":
		in.addGinBindParams(t, InPath, []string{"uri"})
	case "Negotiate":
		in.addGinNegotiateRequestBody(t)
	case "":
		return
	default:
		ct := ginBindingContentType(kind)
		if ct == "" {
			return
		}
		tagKey := ginSchemaTag(kind)
		var sch *Schema
		if kind == "BSON" {
			// Gin's BSON binder only calls bson.Unmarshal; it does not run
			// the validator, so binding tags do not make properties required.
			sch = in.p.schemaOfTag(t, in.schemas, tagKey)
		} else {
			sch = in.p.schemaOfGinRequest(t, in.schemas, tagKey)
		}
		in.setGinRequestBody(&Body{
			ContentType: ct,
			Schema:      sch,
			Required:    true,
		})
	}
}

func (in *inspector) addGinNegotiateRequestBody(t types.Type) {
	if t == nil {
		return
	}
	for _, kind := range ginNegotiateBodyKinds {
		ct := ginBindingContentType(kind)
		if ct == "" {
			continue
		}
		in.reqBody = mergeRequestBody(in.reqBody, &Body{
			ContentType: ct,
			Schema:      in.p.schemaOfGinRequest(t, in.schemas, ginSchemaTag(kind)),
			// OpenAPI requestBody.required is the negotiated body object.
			// Form-from-query is a Gin fallback, not the JSON/XML/YAML/TOML
			// or multipart contract, and OpenAPI cannot mark one content type
			// optional while requiring the others.
			Required: true,
		})
	}
}

func ginSchemaTag(kind string) string {
	switch kind {
	case "Form", "FormPost", "FormMultipart":
		return "form"
	case "XML":
		return "xml"
	case "YAML":
		return "yaml"
	case "TOML":
		return "toml"
	case "BSON":
		return "bson"
	default:
		return "json"
	}
}

func (in *inspector) ginBindingKind(expr ast.Expr) string {
	return in.ginBindingKindSeen(expr, nil, nil)
}

func (in *inspector) ginBindingKindSeen(expr ast.Expr, seenObjs map[types.Object]bool, seenNames map[string]bool) string {
	if expr == nil {
		return ""
	}
	expr = unparen(expr)
	if ident, ok := expr.(*ast.Ident); ok {
		var obj types.Object
		if in.pkg != nil && in.pkg.TypesInfo != nil {
			obj = in.pkg.TypesInfo.ObjectOf(ident)
		}
		if obj != nil {
			if seenObjs[obj] {
				return ""
			}
		} else if seenNames[ident.Name] {
			return ""
		}
		if in.argBindKinds != nil && obj != nil {
			if k, ok := in.argBindKinds[obj]; ok {
				return k
			}
		}
		if name := in.ginBindingNameFromObj(obj); name != "" {
			return name
		}
		if obj != nil {
			if seenObjs == nil {
				seenObjs = map[types.Object]bool{}
			}
			seenObjs[obj] = true
		} else {
			if seenNames == nil {
				seenNames = map[string]bool{}
			}
			seenNames[ident.Name] = true
		}
		if in.valueVars != nil {
			if rhs, ok := in.valueVars[ident.Name]; ok && rhs != ident {
				return in.ginBindingKindSeen(rhs, seenObjs, seenNames)
			}
		}
		if obj != nil && in.p != nil {
			if init, ok := in.p.varInitAt(obj, ident.Pos()); ok {
				return in.ginBindingKindSeen(init, seenObjs, seenNames)
			}
		}
		if obj != nil {
			return ""
		}
		if isGinBindingName(ident.Name) {
			return ident.Name
		}
		return ""
	}
	if sel, ok := expr.(*ast.SelectorExpr); ok {
		obj := in.p.objectOf(in.pkg, sel)
		if name := in.ginBindingNameFromObj(obj); name != "" {
			return name
		}
		if obj != nil {
			return ""
		}
		if isGinBindingName(sel.Sel.Name) {
			return sel.Sel.Name
		}
	}
	return ""
}

func (in *inspector) ginBindingNameFromObj(obj types.Object) string {
	if obj == nil {
		return ""
	}
	name := obj.Name()
	if !isGinBindingName(name) {
		return ""
	}
	if obj.Pkg() == nil {
		return name
	}
	switch obj.Pkg().Path() {
	case pkgGinBinding, pkgGin:
		return name
	default:
		return ""
	}
}

func (in *inspector) addGinBindParams(t types.Type, loc string, tagKeys []string) {
	in.addGinBindParamsSeen(t, loc, tagKeys, nil)
}

func (in *inspector) addGinBindParamsSeen(t types.Type, loc string, tagKeys []string, seen map[*types.Struct]bool) {
	if t == nil {
		return
	}
	t = deref(t)
	st, ok := t.Underlying().(*types.Struct)
	if !ok {
		return
	}
	if seen[st] {
		return
	}
	if seen == nil {
		seen = map[*types.Struct]bool{}
	}
	seen[st] = true
	var params []Param
	for i := 0; i < st.NumFields(); i++ {
		field := st.Field(i)
		tag := st.Tag(i)
		if field.Embedded() && isStructLike(field.Type()) {
			name, skip := ginParamName(tag, field.Name(), tagKeys)
			if skip {
				continue
			}
			if name == field.Name() || name == "" {
				in.addGinBindParamsSeen(field.Type(), loc, tagKeys, seen)
				continue
			}
		}
		if !field.Exported() {
			continue
		}
		name, skip := ginParamName(tag, field.Name(), tagKeys)
		if skip || name == "" {
			continue
		}
		if loc == InHeader {
			name = http.CanonicalHeaderKey(name)
		}
		required := loc == InPath || ginBindingRequired(tag)
		sch := in.p.schemaOf(field.Type(), in.schemas)
		if sch == nil {
			sch = &Schema{Type: "string"}
		}
		params = append(params, Param{
			Name:     name,
			In:       loc,
			Required: required,
			Schema:   sch,
		})
	}
	in.addParams(params)
}

func ginParamName(tag, fieldName string, tagKeys []string) (string, bool) {
	for _, key := range tagKeys {
		if name, _, ok := lookupStructTag(tag, key); ok {
			if name == "-" {
				return "", true
			}
			if name == "" {
				return fieldName, false
			}
			return name, false
		}
	}
	return fieldName, false
}

func ginBindingTagValue(tag string) (string, bool) {
	prefix := `binding:"`
	i := strings.Index(tag, prefix)
	if i < 0 {
		return "", false
	}
	rest := tag[i+len(prefix):]
	end := strings.IndexByte(rest, '"')
	if end < 0 {
		return "", false
	}
	return rest[:end], true
}

// ginBindingRequired reports whether a query/header/path parameter is required.
// Match master's exact "required" token: comma-split, no trim, no omitempty
// short-circuit. Request bodies use ginBindingFieldRequired instead.
func ginBindingRequired(tag string) bool {
	rules, ok := ginBindingTagValue(tag)
	if !ok {
		return false
	}
	for _, p := range strings.Split(rules, ",") {
		if p == "required" {
			return true
		}
	}
	return false
}

func ginBindingSkipped(tag string) bool {
	rules, ok := ginBindingTagValue(tag)
	return ok && rules == "-"
}

func ginBindingHasDive(tag string) bool {
	return ginBindingDiveCount(tag) > 0
}

func ginBindingDiveCount(tag string) int {
	rules, ok := ginBindingTagValue(tag)
	if !ok || rules == "-" {
		return 0
	}
	n := 0
	for _, p := range strings.Split(rules, ",") {
		if p == "dive" {
			n++
		}
	}
	return n
}

func ginBindingHasStructOnly(tag string) bool {
	rules, ok := ginBindingTagValue(tag)
	if !ok || rules == "-" {
		return false
	}
	for _, p := range strings.Split(rules, ",") {
		if p == "structonly" || p == "nostructlevel" {
			return true
		}
	}
	return false
}

func ginBindingSkipsDescendants(tag string, ft types.Type) bool {
	return ginBindingSkipped(tag) || ginBindingHasStructOnly(tag) || ginCollectionDepth(ft) > ginBindingDiveCount(tag) || ginBindingOmitAfterDive(tag, ft)
}

func ginBindingOmitsWhenEmpty(tag string, ft types.Type) bool {
	rules, ok := ginBindingTagValue(tag)
	if !ok || rules == "-" {
		return false
	}
	for _, p := range strings.Split(rules, ",") {
		if p == "dive" {
			break
		}
		if p == "omitempty" || p == "omitzero" {
			return true
		}
		if p == "omitnil" && ginOmitNilApplies(ft) {
			return true
		}
	}
	return false
}

func ginBindingOmitAfterDive(tag string, ft types.Type) bool {
	rules, ok := ginBindingTagValue(tag)
	if !ok || rules == "-" {
		return false
	}
	dives := 0
	for _, p := range strings.Split(rules, ",") {
		if p == "dive" {
			dives++
			continue
		}
		if dives == 0 {
			continue
		}
		if p == "omitempty" || p == "omitzero" {
			return true
		}
		if p == "omitnil" && ginOmitNilApplies(ginCollectionElemType(ft, dives)) {
			return true
		}
	}
	return false
}

// ginBindingFieldRequired reports whether a Gin request-body field is
// unconditionally required by binding validation.
func ginBindingFieldRequired(tag string, ft types.Type) bool {
	return ginBindingFieldRequiredSeen(tag, ft, "json", nil)
}

func ginBindingFieldRequiredSeen(tag string, ft types.Type, tagKey string, seen map[string]bool) bool {
	rules, ok := ginBindingTagValue(tag)
	if ok && rules == "-" {
		return false
	}
	if tagKey == "" {
		tagKey = "json"
	}
	if !ok || rules == "" {
		if ginIsNonPointerStruct(ft) {
			return ginStructEnforcesRequired(ft, tagKey, seen)
		}
		return false
	}
	skipRest := false
	hasRequired := false
	for _, p := range strings.Split(rules, ",") {
		if p == "dive" {
			break
		}
		if skipRest {
			continue
		}
		if p == "omitempty" || p == "omitzero" {
			skipRest = true
			continue
		}
		if p == "omitnil" {
			if ginOmitNilApplies(ft) {
				skipRest = true
			}
			continue
		}
		if p == "required" {
			hasRequired = true
		}
	}
	if !hasRequired {
		return false
	}
	if ginBindingHasStructOnly(tag) && ginIsNonPointerStruct(ft) {
		return false
	}
	return ginRequiredAppliesToType(ft, tagKey, seen)
}

func ginOmitNilApplies(t types.Type) bool {
	seen := map[types.Type]bool{}
	for t != nil {
		t = types.Unalias(t)
		if t == nil || seen[t] {
			return false
		}
		seen[t] = true
		switch x := t.(type) {
		case *types.Pointer, *types.Slice, *types.Map, *types.Chan, *types.Signature:
			return true
		case *types.Interface:
			return true
		case *types.Named:
			t = x.Underlying()
		default:
			return false
		}
	}
	return false
}

func ginRequiredAppliesToType(t types.Type, tagKey string, seen map[string]bool) bool {
	if t == nil {
		return true
	}
	t = types.Unalias(t)
	if _, ok := t.(*types.Pointer); ok {
		return true
	}
	if ginIsTimeType(t) {
		return true
	}
	if ginIsNonPointerStruct(t) {
		if tagKey == "" {
			tagKey = "json"
		}
		return ginStructEnforcesRequired(t, tagKey, seen)
	}
	return true
}

func ginIsTimeType(t types.Type) bool {
	t = types.Unalias(t)
	named, ok := t.(*types.Named)
	if !ok || named.Obj() == nil {
		return false
	}
	pkgPath := ""
	if named.Obj().Pkg() != nil {
		pkgPath = named.Obj().Pkg().Path()
	}
	if pkgPath == "time" && named.Obj().Name() == "Time" {
		return true
	}
	// type Date time.Time is convertible to time.Time; validator treats it
	// as time, not as a nested struct. Underlying() is time.Time's struct.
	st, ok := named.Underlying().(*types.Struct)
	if !ok {
		return false
	}
	for i := 0; i < st.NumFields(); i++ {
		f := st.Field(i)
		if f.Name() == "wall" && f.Pkg() != nil && f.Pkg().Path() == "time" {
			return true
		}
	}
	return false
}

func ginIsNonPointerStruct(t types.Type) bool {
	t = types.Unalias(t)
	if _, ok := t.(*types.Pointer); ok {
		return false
	}
	if ginIsTimeType(t) {
		return false
	}
	_, ok := t.Underlying().(*types.Struct)
	return ok
}

func ginStructEnforcesRequired(t types.Type, tagKey string, seen map[string]bool) bool {
	if t == nil {
		return false
	}
	t = types.Unalias(t)
	if named, ok := t.(*types.Named); ok {
		if named.Obj() == nil {
			return ginStructEnforcesRequired(named.Underlying(), tagKey, seen)
		}
		key, _ := namedSchemaIdentity(named)
		if seen[key] {
			return false
		}
		if seen == nil {
			seen = map[string]bool{}
		}
		seen[key] = true
		t = named.Underlying()
	}
	st, ok := t.(*types.Struct)
	if !ok {
		return false
	}
	if tagKey == "" {
		tagKey = "json"
	}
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
		if skip || jsonName == "-" || ginBindingSkipped(tag) {
			continue
		}
		if schemaFlattenEmbedded(field, tag, jsonName, tagKey, opts) {
			if ginBindingOmitsWhenEmpty(tag, field.Type()) || ginBindingHasStructOnly(tag) {
				continue
			}
			if ginEmbedPromotesRequired(field, tag) && ginStructEnforcesRequired(field.Type(), tagKey, seen) {
				return true
			}
			continue
		}
		if !field.Exported() {
			continue
		}
		if ginBindingFieldRequiredSeen(tag, field.Type(), tagKey, seen) {
			return true
		}
		if ginBindingHasStructOnly(tag) || ginBindingOmitsWhenEmpty(tag, field.Type()) {
			continue
		}
		if ginIsNonPointerStruct(field.Type()) {
			if ginStructEnforcesRequired(field.Type(), tagKey, seen) {
				return true
			}
		}
	}
	return false
}

func ginEmbedPromotesRequired(field *types.Var, tag string) bool {
	if field == nil {
		return false
	}
	if !ginIsPointerType(field.Type()) {
		return true
	}
	return ginBindingFieldRequired(tag, field.Type())
}

func ginIsPointerType(t types.Type) bool {
	seen := map[types.Type]bool{}
	for t != nil {
		t = types.Unalias(t)
		if t == nil || seen[t] {
			return false
		}
		seen[t] = true
		switch x := t.(type) {
		case *types.Pointer:
			return true
		case *types.Named:
			t = x.Underlying()
		default:
			return false
		}
	}
	return false
}

func ginIsMapKind(t types.Type) bool {
	return ginDefaultValidatorSkipsMap(t, false)
}

// ginDefaultValidatorSkips reports types Gin's ValidateStruct does not
// validate: maps, and slices/arrays/pointers that unwrap to a map.
func ginDefaultValidatorSkips(t types.Type) bool {
	return ginDefaultValidatorSkipsMap(t, true)
}

func ginDefaultValidatorSkipsMap(t types.Type, walkCollections bool) bool {
	seen := map[types.Type]bool{}
	for t != nil {
		t = types.Unalias(t)
		if t == nil || seen[t] {
			return false
		}
		seen[t] = true
		switch x := t.(type) {
		case *types.Map:
			return true
		case *types.Pointer:
			t = x.Elem()
		case *types.Named:
			t = x.Underlying()
		case *types.Slice:
			if !walkCollections {
				return false
			}
			if b, ok := x.Elem().(*types.Basic); ok && b.Kind() == types.Byte {
				return false
			}
			t = x.Elem()
		case *types.Array:
			if !walkCollections {
				return false
			}
			if b, ok := x.Elem().(*types.Basic); ok && b.Kind() == types.Byte {
				return false
			}
			t = x.Elem()
		default:
			return false
		}
	}
	return false
}

func ginCollectionDepth(t types.Type) int {
	depth := 0
	seen := map[types.Type]bool{}
	for t != nil {
		t = types.Unalias(t)
		if t == nil || seen[t] {
			return depth
		}
		seen[t] = true
		switch x := t.(type) {
		case *types.Pointer:
			t = x.Elem()
		case *types.Named:
			t = x.Underlying()
		case *types.Slice:
			if b, ok := x.Elem().(*types.Basic); ok && b.Kind() == types.Byte {
				return depth
			}
			depth++
			t = x.Elem()
		case *types.Array:
			if b, ok := x.Elem().(*types.Basic); ok && b.Kind() == types.Byte {
				return depth
			}
			depth++
			t = x.Elem()
		case *types.Map:
			depth++
			t = x.Elem()
		default:
			return depth
		}
	}
	return depth
}

func ginCollectionElemType(t types.Type, levels int) types.Type {
	if t == nil || levels <= 0 {
		return t
	}
	seen := map[types.Type]bool{}
	depth := 0
	for t != nil {
		t = types.Unalias(t)
		if t == nil || seen[t] {
			return t
		}
		seen[t] = true
		switch x := t.(type) {
		case *types.Pointer:
			t = x.Elem()
		case *types.Named:
			t = x.Underlying()
		case *types.Slice:
			if b, ok := x.Elem().(*types.Basic); ok && b.Kind() == types.Byte {
				return t
			}
			depth++
			t = x.Elem()
			if depth >= levels {
				return t
			}
		case *types.Array:
			if b, ok := x.Elem().(*types.Basic); ok && b.Kind() == types.Byte {
				return t
			}
			depth++
			t = x.Elem()
			if depth >= levels {
				return t
			}
		case *types.Map:
			depth++
			t = x.Elem()
			if depth >= levels {
				return t
			}
		default:
			return t
		}
	}
	return t
}
