package extract

import (
	"go/ast"
	"go/token"
	"go/types"
	"net/http"
	"strings"

	"golang.org/x/tools/go/packages"
)

// routeWrapper is a user-defined function or method that registers an HTTP
// route on a mux/router using a path (and possibly methods) taken from its
// parameters. Call sites are expanded as if the registration were written
// there, so constants, concatenation, and fmt.Sprintf at the caller resolve.
type routeWrapper struct {
	fn   *types.Func
	pkg  *packages.Package
	file *ast.File
	decl *ast.FuncDecl

	params       []*types.Var
	paramNames   []string
	stringParams map[types.Object]bool
	pathParams   map[types.Object]bool

	recvName  string
	recvIsMux bool

	muxParam      int // index in params, -1 if none
	handlerParams map[int]bool
	methodsParam  int // variadic ...string or []string, -1 if none

	regs   []wrapperReg
	nested []wrapperNested
}

type wrapperReg struct {
	kind           objKind
	call           *ast.CallExpr
	pathExpr       ast.Expr
	handlerExpr    ast.Expr
	muxExpr        ast.Expr
	methodExpr     ast.Expr // chi Method/MethodFunc first arg
	chiName        string
	fixedMethods   []string
	useCallMethods bool
}

type wrapperNested struct {
	call   *ast.CallExpr
	callee *routeWrapper
}

// wrapperHit is one resolved registration produced from a wrapper call site.
type wrapperHit struct {
	pkg     *packages.Package
	file    *ast.File
	call    *ast.CallExpr
	kind    objKind
	muxKey  string
	recv    ast.Expr
	pattern string
	methods []string
	handler ast.Expr
}

type wrapperBind struct {
	env        map[string]string
	muxEnv     map[string]ast.Expr
	handlerEnv map[string]ast.Expr
	methods    []string
}

const maxWrapperDepth = 8

func (p *Program) ensureWrappers() {
	if p.wrappers != nil {
		return
	}
	p.wrappers = make(map[types.Object]*routeWrapper)
	p.wrapperDecl = make(map[*ast.FuncDecl]*routeWrapper)
	p.findRouteWrappers()
}

func (p *Program) skipUnresolvedWrapperPath(pkg *packages.Package, pos token.Pos, expr ast.Expr) bool {
	p.ensureWrappers()
	w := p.wrapperAt(pkg, pos)
	if w == nil {
		return false
	}
	return p.exprUsesObjects(pkg, expr, w.stringParams)
}

func (p *Program) wrapperAt(pkg *packages.Package, pos token.Pos) *routeWrapper {
	if pkg == nil || p.wrapperDecl == nil {
		return nil
	}
	file := p.fileContaining(pkg, pos)
	if file == nil {
		return nil
	}
	decl := enclosingFuncDecl(file, pos)
	if decl == nil {
		return nil
	}
	return p.wrapperDecl[decl]
}

func enclosingFuncDecl(file *ast.File, pos token.Pos) *ast.FuncDecl {
	var found *ast.FuncDecl
	if file == nil || !pos.IsValid() {
		return nil
	}
	ast.Inspect(file, func(n ast.Node) bool {
		fn, ok := n.(*ast.FuncDecl)
		if !ok {
			return true
		}
		if fn.Pos() <= pos && pos <= fn.End() {
			found = fn
		}
		return true
	})
	return found
}

func (p *Program) findRouteWrappers() {
	type pending struct {
		pkg  *packages.Package
		file *ast.File
		decl *ast.FuncDecl
		fn   *types.Func
	}
	var fns []pending
	for _, pkg := range p.userPackages() {
		for _, file := range pkg.Syntax {
			for _, decl := range file.Decls {
				fd, ok := decl.(*ast.FuncDecl)
				if !ok || fd.Body == nil {
					continue
				}
				obj := pkg.TypesInfo.Defs[fd.Name]
				fn, ok := obj.(*types.Func)
				if !ok {
					continue
				}
				fns = append(fns, pending{pkg: pkg, file: file, decl: fd, fn: fn})
			}
		}
	}

	for _, item := range fns {
		w := p.inspectWrapperCandidate(item.pkg, item.file, item.decl, item.fn)
		if w == nil || len(w.regs) == 0 {
			continue
		}
		p.wrappers[item.fn] = w
		p.wrapperDecl[item.decl] = w
	}

	for {
		changed := false
		for _, item := range fns {
			if p.wrappers[item.fn] != nil {
				continue
			}
			w := p.inspectNestedWrapper(item.pkg, item.file, item.decl, item.fn)
			if w == nil || len(w.nested) == 0 {
				continue
			}
			p.wrappers[item.fn] = w
			p.wrapperDecl[item.decl] = w
			changed = true
		}
		if !changed {
			break
		}
	}

	// Fill nested calls on wrappers discovered in the first pass.
	for _, w := range p.wrappers {
		if w.decl == nil || w.decl.Body == nil {
			continue
		}
		ast.Inspect(w.decl.Body, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			calleeFn := p.calleeFunc(w.pkg, call)
			callee := p.wrappers[calleeFn]
			if callee == nil || callee == w {
				return true
			}
			if !p.callPassesPathParam(w.pkg, call, callee, w.stringParams) && !p.callPassesPathParam(w.pkg, call, callee, w.pathParams) {
				return true
			}
			for _, nst := range w.nested {
				if nst.call == call {
					return true
				}
			}
			w.nested = append(w.nested, wrapperNested{call: call, callee: callee})
			return true
		})
	}
}

func (p *Program) inspectWrapperCandidate(pkg *packages.Package, file *ast.File, decl *ast.FuncDecl, fn *types.Func) *routeWrapper {
	w := p.newRouteWrapper(pkg, file, decl, fn)
	if w == nil {
		return nil
	}
	ast.Inspect(decl.Body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		reg, ok := p.wrapperRegistration(pkg, call)
		if !ok {
			return true
		}
		if !p.exprUsesObjects(pkg, reg.pathExpr, w.stringParams) {
			return true
		}
		p.fillRegMethods(pkg, w, &reg)
		w.regs = append(w.regs, reg)
		p.markPathParams(pkg, w, reg.pathExpr)
		return true
	})
	if len(w.regs) == 0 {
		return nil
	}
	p.classifyMethodsParam(w)
	return w
}

func (p *Program) inspectNestedWrapper(pkg *packages.Package, file *ast.File, decl *ast.FuncDecl, fn *types.Func) *routeWrapper {
	w := p.newRouteWrapper(pkg, file, decl, fn)
	if w == nil {
		return nil
	}
	ast.Inspect(decl.Body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		calleeFn := p.calleeFunc(pkg, call)
		callee := p.wrappers[calleeFn]
		if callee == nil {
			return true
		}
		if !p.callPassesPathParam(pkg, call, callee, w.stringParams) {
			return true
		}
		w.nested = append(w.nested, wrapperNested{call: call, callee: callee})
		p.markCallPathParams(pkg, w, call, callee)
		return true
	})
	if len(w.nested) == 0 {
		return nil
	}
	p.classifyMethodsParam(w)
	return w
}

func (p *Program) newRouteWrapper(pkg *packages.Package, file *ast.File, decl *ast.FuncDecl, fn *types.Func) *routeWrapper {
	sig, ok := fn.Type().(*types.Signature)
	if !ok {
		return nil
	}
	w := &routeWrapper{
		fn:            fn,
		pkg:           pkg,
		file:          file,
		decl:          decl,
		stringParams:  map[types.Object]bool{},
		pathParams:    map[types.Object]bool{},
		handlerParams: map[int]bool{},
		muxParam:      -1,
		methodsParam:  -1,
	}
	if recv := sig.Recv(); recv != nil {
		w.recvName = recv.Name()
		w.recvIsMux = isMuxLikeType(recv.Type())
	}
	for i := 0; i < sig.Params().Len(); i++ {
		v := sig.Params().At(i)
		w.params = append(w.params, v)
		w.paramNames = append(w.paramNames, v.Name())
		t := v.Type()
		if isMuxLikeType(t) && w.muxParam < 0 {
			w.muxParam = i
		}
		if isHandlerLikeType(t) {
			w.handlerParams[i] = true
		}
		if isStringType(t) {
			w.stringParams[v] = true
		}
		if isStringSlice(t) {
			if sig.Variadic() && i == sig.Params().Len()-1 {
				w.methodsParam = i
			} else if w.methodsParam < 0 {
				w.methodsParam = i
			}
		}
	}
	return w
}

func (p *Program) classifyMethodsParam(w *routeWrapper) {
	if w.methodsParam < 0 || w.methodsParam >= len(w.params) {
		w.methodsParam = -1
		return
	}
	obj := w.params[w.methodsParam]
	if w.pathParams[obj] {
		// The []string / ...string value is used as the path, not methods.
		w.methodsParam = -1
	}
}

func (p *Program) markPathParams(pkg *packages.Package, w *routeWrapper, expr ast.Expr) {
	if expr == nil || pkg == nil || pkg.TypesInfo == nil {
		return
	}
	ast.Inspect(expr, func(n ast.Node) bool {
		id, ok := n.(*ast.Ident)
		if !ok {
			return true
		}
		obj := pkg.TypesInfo.ObjectOf(id)
		if obj != nil && w.stringParams[obj] {
			w.pathParams[obj] = true
		}
		return true
	})
}

func (p *Program) markCallPathParams(pkg *packages.Package, w *routeWrapper, call *ast.CallExpr, callee *routeWrapper) {
	for i, arg := range call.Args {
		if i >= len(callee.params) {
			break
		}
		pv := callee.params[i]
		if !callee.pathParams[pv] && !callee.stringParams[pv] {
			continue
		}
		if callee.methodsParam == i {
			continue
		}
		p.markPathParams(pkg, w, arg)
	}
}

func (p *Program) callPassesPathParam(pkg *packages.Package, call *ast.CallExpr, callee *routeWrapper, from map[types.Object]bool) bool {
	if callee == nil || call == nil {
		return false
	}
	for i, arg := range call.Args {
		if i >= len(callee.params) {
			break
		}
		pv := callee.params[i]
		if callee.methodsParam == i {
			continue
		}
		if !callee.pathParams[pv] && !callee.stringParams[pv] {
			continue
		}
		if p.exprUsesObjects(pkg, arg, from) {
			return true
		}
	}
	return false
}

func (p *Program) wrapperRegistration(pkg *packages.Package, call *ast.CallExpr) (wrapperReg, bool) {
	sc := p.resolveCall(pkg, call)
	reg := wrapperReg{call: call, muxExpr: sc.RecvExpr}

	if p.isStdlibRegistration(pkg, call) {
		if len(sc.Args) < 2 {
			return wrapperReg{}, false
		}
		reg.kind = kindServeMux
		reg.pathExpr = sc.Args[0]
		reg.handlerExpr = sc.Args[1]
		return reg, true
	}
	if p.isChiRegistration(pkg, call) {
		reg.kind = kindChi
		reg.chiName = sc.Name
		switch sc.Name {
		case "Get", "Post", "Put", "Patch", "Delete", "Head", "Options", "Connect", "Trace":
			if len(sc.Args) < 1 {
				return wrapperReg{}, false
			}
			reg.pathExpr = sc.Args[0]
			if len(sc.Args) > 1 {
				reg.handlerExpr = sc.Args[1]
			}
			if m := chiMethodFromName(sc.Name); m != "" {
				reg.fixedMethods = []string{m}
			}
			return reg, true
		case "Method", "MethodFunc":
			if len(sc.Args) < 3 {
				return wrapperReg{}, false
			}
			reg.methodExpr = sc.Args[0]
			reg.pathExpr = sc.Args[1]
			reg.handlerExpr = sc.Args[2]
			if m, ok := p.methodValue(pkg, sc.Args[0]); ok {
				reg.fixedMethods = []string{m}
			}
			return reg, true
		case "Handle", "HandleFunc":
			if len(sc.Args) < 2 {
				return wrapperReg{}, false
			}
			reg.pathExpr = sc.Args[0]
			reg.handlerExpr = sc.Args[1]
			return reg, true
		}
		return wrapperReg{}, false
	}
	if p.isMuxChainMethod(pkg, call) && (sc.Name == "Handle" || sc.Name == "HandleFunc") && len(sc.Args) >= 2 {
		reg.kind = kindRouter
		reg.pathExpr = sc.Args[0]
		reg.handlerExpr = sc.Args[1]
		return reg, true
	}
	return wrapperReg{}, false
}

func (p *Program) fillRegMethods(pkg *packages.Package, w *routeWrapper, reg *wrapperReg) {
	if reg.kind != kindRouter || w.decl == nil || w.decl.Body == nil {
		return
	}
	ast.Inspect(w.decl.Body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sc := p.resolveCall(pkg, call)
		if sc.Name != "Methods" || !p.isMuxChainMethod(pkg, call) {
			return true
		}
		if !chainContains(call, reg.call) {
			return true
		}
		for _, a := range sc.Args {
			if p.exprUsesObjects(pkg, a, w.stringParams) {
				reg.useCallMethods = true
				continue
			}
			if m, ok := p.methodValue(pkg, a); ok && isHTTPMethod(m) {
				reg.fixedMethods = append(reg.fixedMethods, m)
			}
		}
		return true
	})
}

func chainContains(outer, inner *ast.CallExpr) bool {
	for c := outer; c != nil; c = recvCallExpr(c) {
		if c == inner {
			return true
		}
	}
	return false
}

func (p *Program) calleeFunc(pkg *packages.Package, call *ast.CallExpr) *types.Func {
	if pkg == nil || pkg.TypesInfo == nil || call == nil {
		return nil
	}
	obj := p.objectOf(pkg, call.Fun)
	fn, _ := obj.(*types.Func)
	return fn
}

func (p *Program) exprUsesObjects(pkg *packages.Package, expr ast.Expr, objs map[types.Object]bool) bool {
	if expr == nil || pkg == nil || pkg.TypesInfo == nil || len(objs) == 0 {
		return false
	}
	found := false
	ast.Inspect(expr, func(n ast.Node) bool {
		id, ok := n.(*ast.Ident)
		if !ok {
			return true
		}
		obj := pkg.TypesInfo.ObjectOf(id)
		if obj != nil && objs[obj] {
			found = true
			return false
		}
		return true
	})
	return found
}

func (p *Program) wrapperHits() []wrapperHit {
	p.ensureWrappers()
	if p.wrapperHitsDone {
		return p.wrapperHitsCache
	}
	p.wrapperHitsDone = true
	var hits []wrapperHit
	for _, pkg := range p.userPackages() {
		for _, file := range pkg.Syntax {
			ast.Inspect(file, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				fn := p.calleeFunc(pkg, call)
				w := p.wrappers[fn]
				if w == nil {
					return true
				}
				if p.wrapperAt(pkg, call.Pos()) != nil {
					return true
				}
				bind := p.bindWrapperCall(pkg, file, call, w, wrapperBind{
					env:        localEnvAround(pkg, file, call.Pos()),
					muxEnv:     map[string]ast.Expr{},
					handlerEnv: map[string]ast.Expr{},
				})
				hits = append(hits, p.expandWrapper(w, wrapperHit{
					pkg:  pkg,
					file: file,
					call: call,
				}, bind, nil, 0)...)
				return true
			})
		}
	}
	p.wrapperHitsCache = hits
	return hits
}

func (p *Program) bindWrapperCall(pkg *packages.Package, file *ast.File, call *ast.CallExpr, w *routeWrapper, parent wrapperBind) wrapperBind {
	out := wrapperBind{
		env:        map[string]string{},
		muxEnv:     map[string]ast.Expr{},
		handlerEnv: map[string]ast.Expr{},
	}
	env := parent.env
	if env == nil {
		env = localEnvAround(pkg, file, call.Pos())
	}

	sc := p.resolveCall(pkg, call)
	if w.recvIsMux && w.recvName != "" && sc.RecvExpr != nil {
		out.muxEnv[w.recvName] = p.substExpr(sc.RecvExpr, parent.muxEnv)
	}

	for i, name := range w.paramNames {
		if name == "" || name == "_" {
			continue
		}
		if i >= len(call.Args) {
			if w.methodsParam == i {
				break
			}
			continue
		}
		arg := call.Args[i]
		if i == w.muxParam {
			out.muxEnv[name] = p.substExpr(arg, parent.muxEnv)
			continue
		}
		if w.handlerParams[i] {
			out.handlerEnv[name] = p.substHandlerArg(pkg, arg, parent)
			continue
		}
		if i == w.methodsParam {
			out.methods = p.evalMethodsArg(pkg, call, i, w, env)
			continue
		}
		if s, ok := p.stringValueEnv(pkg, arg, env); ok {
			out.env[name] = s
			if i != w.methodsParam && (i >= len(w.params) || !w.pathParams[w.params[i]]) && isHTTPMethod(strings.ToUpper(s)) {
				out.methods = append(out.methods, strings.ToUpper(s))
			}
			continue
		}
		if parent.handlerEnv != nil {
			if subst := p.substHandlerArg(pkg, arg, parent); subst != arg {
				out.handlerEnv[name] = subst
			}
		}
	}
	if w.methodsParam >= 0 && w.methodsParam < len(call.Args) && len(out.methods) == 0 {
		out.methods = p.evalMethodsArg(pkg, call, w.methodsParam, w, env)
	}
	if len(out.methods) == 0 && len(parent.methods) > 0 {
		out.methods = append([]string(nil), parent.methods...)
	}
	return out
}

func (p *Program) substExpr(expr ast.Expr, env map[string]ast.Expr) ast.Expr {
	if expr == nil {
		return nil
	}
	id, ok := unparen(expr).(*ast.Ident)
	if ok && env != nil {
		if next, ok := env[id.Name]; ok && next != nil {
			return next
		}
	}
	return expr
}

func (p *Program) substHandlerArg(pkg *packages.Package, arg ast.Expr, parent wrapperBind) ast.Expr {
	arg = unparen(arg)
	if id, ok := arg.(*ast.Ident); ok && parent.handlerEnv != nil {
		if next, ok := parent.handlerEnv[id.Name]; ok && next != nil {
			return next
		}
	}
	if call, ok := arg.(*ast.CallExpr); ok {
		sc := p.resolveCall(pkg, call)
		if sc.Name == "HandlerFunc" && (sc.PkgPath == pkgNetHTTP || sc.PkgPath == "") && len(sc.Args) >= 1 {
			inner := p.substHandlerArg(pkg, sc.Args[0], parent)
			if inner != sc.Args[0] {
				return inner
			}
		}
		if len(call.Args) == 1 {
			if id, ok := unparen(call.Fun).(*ast.Ident); ok && pkg.TypesInfo != nil {
				if obj := pkg.TypesInfo.ObjectOf(id); obj != nil {
					if _, isType := obj.(*types.TypeName); isType {
						return p.substHandlerArg(pkg, call.Args[0], parent)
					}
				}
			}
			if sel, ok := call.Fun.(*ast.SelectorExpr); ok && pkg.TypesInfo != nil {
				if obj := pkg.TypesInfo.ObjectOf(sel.Sel); obj != nil {
					if _, isType := obj.(*types.TypeName); isType {
						return p.substHandlerArg(pkg, call.Args[0], parent)
					}
				}
			}
		}
	}
	return arg
}

func (p *Program) evalMethodsArg(pkg *packages.Package, call *ast.CallExpr, index int, w *routeWrapper, env map[string]string) []string {
	if index < 0 || index >= len(call.Args) {
		return nil
	}
	variadic := false
	if sig, ok := w.fn.Type().(*types.Signature); ok && sig.Variadic() && index == sig.Params().Len()-1 {
		variadic = true
	}
	var out []string
	if variadic {
		for _, a := range call.Args[index:] {
			out = append(out, p.evalMethodList(pkg, a, env)...)
		}
		return uniqueMethods(out)
	}
	return uniqueMethods(p.evalMethodList(pkg, call.Args[index], env))
}

func (p *Program) evalMethodList(pkg *packages.Package, expr ast.Expr, env map[string]string) []string {
	expr = unparen(expr)
	if expr == nil {
		return nil
	}
	if m, ok := p.methodValueEnv(pkg, expr, env); ok && isHTTPMethod(m) {
		return []string{m}
	}
	switch e := expr.(type) {
	case *ast.CompositeLit:
		var out []string
		for _, elt := range e.Elts {
			out = append(out, p.evalMethodList(pkg, elt, env)...)
		}
		return out
	case *ast.Ident:
		obj := p.objectOf(pkg, e)
		if obj == nil {
			return nil
		}
		if env != nil {
			if s, ok := env[e.Name]; ok && isHTTPMethod(strings.ToUpper(s)) {
				return []string{strings.ToUpper(s)}
			}
		}
		rhs, ok := p.varInitAt(obj, e.Pos())
		if !ok {
			return nil
		}
		initPkg := pkg
		if op := p.pkgOf(obj); op != nil {
			initPkg = op
		}
		return p.evalMethodList(initPkg, rhs, nil)
	case *ast.CallExpr:
		sc := p.resolveCall(pkg, e)
		if sc.Name == "append" {
			var out []string
			for _, a := range e.Args {
				out = append(out, p.evalMethodList(pkg, a, env)...)
			}
			return out
		}
	}
	return nil
}

func uniqueMethods(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	for _, m := range in {
		m = strings.ToUpper(strings.TrimSpace(m))
		if !isHTTPMethod(m) || seen[m] {
			continue
		}
		seen[m] = true
		out = append(out, m)
	}
	return out
}

func (p *Program) methodValueEnv(pkg *packages.Package, expr ast.Expr, env map[string]string) (string, bool) {
	if s, ok := p.stringValueEnv(pkg, expr, env); ok {
		s = strings.ToUpper(strings.TrimSpace(s))
		if s != "" {
			return s, true
		}
	}
	return p.methodValue(pkg, expr)
}

func (p *Program) expandWrapper(w *routeWrapper, site wrapperHit, bind wrapperBind, visiting map[types.Object]bool, depth int) []wrapperHit {
	if w == nil || depth > maxWrapperDepth {
		return nil
	}
	if visiting == nil {
		visiting = map[types.Object]bool{}
	}
	if visiting[w.fn] {
		return nil
	}
	visiting[w.fn] = true
	defer delete(visiting, w.fn)

	var hits []wrapperHit
	for _, reg := range w.regs {
		hits = append(hits, p.expandReg(w, reg, site, bind)...)
	}
	for _, nst := range w.nested {
		childBind := p.bindWrapperCall(w.pkg, w.file, nst.call, nst.callee, bind)
		hits = append(hits, p.expandWrapper(nst.callee, site, childBind, visiting, depth+1)...)
	}
	return hits
}

func (p *Program) expandReg(w *routeWrapper, reg wrapperReg, site wrapperHit, bind wrapperBind) []wrapperHit {
	env := map[string]string{}
	for k, v := range localEnvAround(w.pkg, w.file, reg.call.Pos()) {
		env[k] = v
	}
	for k, v := range bind.env {
		env[k] = v
	}
	pattern, ok := p.stringValueEnv(w.pkg, reg.pathExpr, env)
	if !ok {
		pathArg := p.callSitePathArg(site, w)
		if pathArg == nil {
			pathArg = reg.pathExpr
		}
		p.warnUnresolvedPath(site.call.Pos(), pathArg)
		return nil
	}

	handler := p.handlerForReg(w.pkg, reg, bind)
	recv := p.muxForReg(reg, bind)
	if recv == nil && w.recvIsMux && w.recvName != "" {
		recv = bind.muxEnv[w.recvName]
	}
	if recv == nil && w.muxParam >= 0 && w.muxParam < len(w.paramNames) {
		recv = bind.muxEnv[w.paramNames[w.muxParam]]
	}

	methods := p.methodsForReg(w.pkg, reg, pattern, bind, env)
	method, path := parsePattern(pattern)
	if method != "" {
		pattern = path
		if len(methods) == 0 {
			methods = []string{method}
		}
	} else if m, path, cut := splitChiHandlePattern(pattern); cut && reg.kind == kindChi {
		pattern = path
		if len(methods) == 0 {
			methods = []string{m}
		}
	}

	muxKey := ""
	if reg.kind == kindServeMux {
		muxKey = p.wrapperMuxKey(site.pkg, recv)
	}

	return []wrapperHit{{
		pkg:     site.pkg,
		file:    site.file,
		call:    site.call,
		kind:    reg.kind,
		muxKey:  muxKey,
		recv:    recv,
		pattern: pattern,
		methods: methods,
		handler: handler,
	}}
}

func (p *Program) callSitePathArg(site wrapperHit, w *routeWrapper) ast.Expr {
	if site.call == nil || w == nil {
		return nil
	}
	for i, v := range w.params {
		if !w.pathParams[v] {
			continue
		}
		if i < len(site.call.Args) {
			return site.call.Args[i]
		}
	}
	for i, v := range w.params {
		if !w.stringParams[v] || w.methodsParam == i {
			continue
		}
		if i < len(site.call.Args) {
			return site.call.Args[i]
		}
	}
	return nil
}

func (p *Program) handlerForReg(pkg *packages.Package, reg wrapperReg, bind wrapperBind) ast.Expr {
	if expr := handlerParamIn(reg.handlerExpr, bind.handlerEnv); expr != nil {
		return expr
	}
	if len(bind.handlerEnv) == 1 {
		for _, expr := range bind.handlerEnv {
			if expr != nil {
				return expr
			}
		}
	}
	if reg.handlerExpr != nil {
		if subst := p.substHandlerArg(pkg, reg.handlerExpr, bind); subst != nil {
			return subst
		}
	}
	return reg.handlerExpr
}

func handlerParamIn(expr ast.Expr, handlerEnv map[string]ast.Expr) ast.Expr {
	if expr == nil || len(handlerEnv) == 0 {
		return nil
	}
	var found ast.Expr
	ast.Inspect(expr, func(n ast.Node) bool {
		id, ok := n.(*ast.Ident)
		if !ok {
			return true
		}
		if next, ok := handlerEnv[id.Name]; ok && next != nil {
			found = next
			return false
		}
		return true
	})
	return found
}

func (p *Program) muxForReg(reg wrapperReg, bind wrapperBind) ast.Expr {
	if reg.muxExpr == nil {
		return nil
	}
	return p.substExpr(reg.muxExpr, bind.muxEnv)
}

func (p *Program) wrapperMuxKey(pkg *packages.Package, recv ast.Expr) string {
	if recv != nil {
		if key := p.serveMuxKey(pkg, recv); key != "" {
			return key
		}
		if st, ok := p.stateFromExpr(pkg, recv); ok && st.kind == kindServeMux && st.muxID != "" {
			return st.muxID
		}
		return p.posKey(recv.Pos())
	}
	return defaultServeMuxKey
}

func (p *Program) methodsForReg(pkg *packages.Package, reg wrapperReg, pattern string, bind wrapperBind, env map[string]string) []string {
	if method, _ := parsePattern(pattern); method != "" {
		return []string{method}
	}
	if method, _, cut := splitChiHandlePattern(pattern); cut {
		return []string{method}
	}
	if m := chiMethodFromName(reg.chiName); m != "" {
		return []string{m}
	}
	if reg.methodExpr != nil && pkg != nil {
		if m, ok := p.methodValueEnv(pkg, reg.methodExpr, env); ok && isHTTPMethod(m) {
			return []string{m}
		}
	}
	var out []string
	out = append(out, reg.fixedMethods...)
	if reg.useCallMethods || len(out) == 0 {
		out = append(out, bind.methods...)
	}
	return uniqueMethods(out)
}

func (p *Program) wrapperStdlibLeaves() []stdlibLeaf {
	var leaves []stdlibLeaf
	for _, hit := range p.wrapperHits() {
		if hit.kind != kindServeMux {
			continue
		}
		pattern := hit.pattern
		if len(hit.methods) == 1 {
			if m, _ := parsePattern(pattern); m == "" && !strings.Contains(pattern, " ") {
				pattern = hit.methods[0] + " " + pattern
			}
		}
		handler := hit.handler
		if handler == nil {
			continue
		}
		mux := hit.muxKey
		if mux == "" {
			mux = defaultServeMuxKey
		}
		leaves = append(leaves, stdlibLeaf{
			pkg:     hit.pkg,
			file:    hit.file,
			call:    hit.call,
			mux:     mux,
			pattern: pattern,
			handler: handler,
			methods: hit.methods,
		})
	}
	return leaves
}

func (p *Program) wrapperGorillaRoutes(schemas map[string]*Schema) []Route {
	var routes []Route
	for _, hit := range p.wrapperHits() {
		if hit.kind != kindRouter {
			continue
		}
		routes = append(routes, p.routesFromWrapperHit(hit, schemas, FrameworkGorilla, nil)...)
	}
	return routes
}

func (p *Program) wrapperChiRoutes(schemas map[string]*Schema, byChild map[string][]chiMount) []Route {
	var routes []Route
	for _, hit := range p.wrapperHits() {
		if hit.kind != kindChi {
			continue
		}
		routes = append(routes, p.routesFromWrapperHit(hit, schemas, FrameworkChi, byChild)...)
	}
	return routes
}

func (p *Program) routesFromWrapperHit(hit wrapperHit, schemas map[string]*Schema, framework string, byChild map[string][]chiMount) []Route {
	if hit.handler == nil {
		return nil
	}
	info := p.inspectHandler(hit.pkg, hit.handler, schemas)
	summary := commentBefore(hit.file, hit.call.Pos(), p.fset)
	src := p.position(hit.call.Pos())

	methods := append([]string(nil), hit.methods...)
	if len(methods) == 0 {
		if framework == FrameworkChi {
			if len(info.methods) > 0 {
				methods = info.methods
			} else {
				methods = append([]string(nil), chiAllMethods...)
			}
		} else {
			methods = info.methods
		}
	}
	defaulted := false
	if len(methods) == 0 {
		methods = []string{http.MethodGet}
		defaulted = true
	}
	methods = sortMethods(methods)

	recv := hit.recv
	var routes []Route
	for _, ref := range p.routerRefsOf(hit.pkg, recv) {
		if ref.unresolved {
			continue
		}
		sites := []chiSite{{prefix: templateOfState(ref), mwIDs: nil}}
		if framework == FrameworkChi {
			sites = p.chiPublicSites(ref.routerID, byChild)
			if len(sites) == 0 {
				sites = []chiSite{{prefix: templateOfState(ref)}}
			} else {
				for i := range sites {
					sites[i].prefix = joinPaths(sites[i].prefix, templateOfState(ref))
				}
			}
		}
		for _, site := range sites {
			full := joinPaths(site.prefix, hit.pattern)
			if full == "" {
				full = "/"
			}
			var path string
			var pathParams []Param
			if framework == FrameworkChi {
				path, pathParams = chiOpenAPIPath(full)
			} else {
				path, pathParams = openAPIPath(full)
			}
			applyMW := func(info handlerInfo) handlerInfo {
				if framework == FrameworkGorilla {
					return p.applyRouterMiddleware(ref.routerID, info, schemas)
				}
				if framework == FrameworkChi && len(site.mwIDs) > 0 {
					return p.applyChiMiddleware(site.mwIDs, info, schemas)
				}
				return info
			}
			for _, method := range methods {
				scoped := applyMW(p.infoForMethod(hit.pkg, hit.handler, schemas, method, info))
				params := mergeParams(append([]Param(nil), pathParams...), scoped.params)
				routes = append(routes, Route{
					Method:          method,
					Path:            path,
					Summary:         summary,
					Framework:       framework,
					Params:          params,
					RequestBody:     scoped.body,
					Responses:       append([]Response(nil), scoped.responses...),
					Source:          src,
					MethodDefaulted: defaulted,
				})
			}
		}
	}
	return routes
}

func isMuxLikeType(t types.Type) bool {
	return isServeMux(t) || isMuxRouter(t) || isChiRouter(t) || isGinRouter(t) || isHttpRouter(t)
}

func isHandlerLikeType(t types.Type) bool {
	if t == nil {
		return false
	}
	if isMuxLikeType(t) || isMuxRoute(t) {
		return false
	}
	if isHTTPHandlerType(t) {
		return true
	}
	switch u := t.Underlying().(type) {
	case *types.Signature:
		return signatureHasHTTPIO(u)
	case *types.Interface:
		obj, _, _ := types.LookupFieldOrMethod(t, true, nil, "ServeHTTP")
		fn, _ := obj.(*types.Func)
		if fn == nil {
			return false
		}
		sig, _ := fn.Type().(*types.Signature)
		return signatureHasHTTPIO(sig)
	}
	return false
}

func signatureHasHTTPIO(sig *types.Signature) bool {
	if sig == nil || sig.Params() == nil {
		return false
	}
	hasW, hasR := false, false
	for i := 0; i < sig.Params().Len(); i++ {
		t := sig.Params().At(i).Type()
		if isNamed(t, pkgNetHTTP, "ResponseWriter") {
			hasW = true
		}
		if isHTTPRequestType(deref(t)) {
			hasR = true
		}
	}
	return hasW && hasR
}

func isStringSlice(t types.Type) bool {
	if t == nil {
		return false
	}
	sl, ok := t.Underlying().(*types.Slice)
	return ok && isStringType(sl.Elem())
}
