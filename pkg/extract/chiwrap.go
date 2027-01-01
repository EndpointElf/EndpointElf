package extract

import (
	"go/ast"
	"go/token"
	"go/types"
	"strings"

	"golang.org/x/tools/go/packages"
)

// chiWrap is a user struct that holds a chi router field. Methods that
// forward registration onto that field are classified by walking their
// bodies, not by matching method names.
type chiWrap struct {
	named *types.Named
	field *types.Var
}

// chiWrapReg is a wrapper method that registers a route on the inner chi router.
type chiWrapReg struct {
	fn           *types.Func
	wrap         *chiWrap
	pathIdx      int
	methodIdx    int // -1 when methods are fixed
	handlerIdx   int // -1 when the handler is not a method parameter
	fixedMethods []string
	chiName      string
	pathExpr     ast.Expr // inner chi path expression (may be "/api"+p)
	handlerExpr  ast.Expr // inner chi handler when it is not a parameter
}

// chiWrapGroup is a wrapper method that appends a prefix, calls a callback,
// and restores the previous prefix.
type chiWrapGroup struct {
	fn      *types.Func
	pathIdx int
	fnIdx   int
}

// chiWrapMount is a wrapper method that mounts another wrapper's inner chi router.
type chiWrapMount struct {
	fn      *types.Func
	pathIdx int
	subIdx  int
}

func (p *Program) ensureChiWraps() {
	if p.chiWrapsDone {
		return
	}
	p.chiWrapsDone = true
	p.chiWraps = make(map[types.Object]*chiWrap)
	p.chiWrapMeth = make(map[types.Object]*chiWrapReg)
	p.chiWrapGroup = make(map[types.Object]*chiWrapGroup)
	p.chiWrapMount = make(map[types.Object]*chiWrapMount)
	p.chiWrapMountedFns = make(map[types.Object]bool)
	p.chiWrapNonMountFns = make(map[types.Object]bool)

	type pending struct {
		pkg  *packages.Package
		file *ast.File
		decl *ast.FuncDecl
		fn   *types.Func
		wrap *chiWrap
	}
	var meths []pending
	for _, pkg := range p.userPackages() {
		if pkg == nil || pkg.TypesInfo == nil {
			continue
		}
		for _, file := range pkg.Syntax {
			for _, decl := range file.Decls {
				gd, ok := decl.(*ast.GenDecl)
				if !ok {
					continue
				}
				for _, spec := range gd.Specs {
					ts, ok := spec.(*ast.TypeSpec)
					if !ok || ts.Name == nil {
						continue
					}
					obj := pkg.TypesInfo.Defs[ts.Name]
					tn, ok := obj.(*types.TypeName)
					if !ok {
						continue
					}
					named, _ := tn.Type().(*types.Named)
					if named == nil {
						continue
					}
					field := chiRouterField(named)
					if field == nil {
						continue
					}
					p.chiWraps[tn] = &chiWrap{named: named, field: field}
				}
			}
		}
		for _, file := range pkg.Syntax {
			for _, d := range file.Decls {
				fd, ok := d.(*ast.FuncDecl)
				if !ok || fd.Body == nil || fd.Recv == nil {
					continue
				}
				obj := pkg.TypesInfo.Defs[fd.Name]
				fn, ok := obj.(*types.Func)
				if !ok {
					continue
				}
				sig, _ := fn.Type().(*types.Signature)
				if sig == nil || sig.Recv() == nil {
					continue
				}
				w := p.chiWrapOf(sig.Recv().Type())
				if w == nil {
					continue
				}
				meths = append(meths, pending{pkg: pkg, file: file, decl: fd, fn: fn, wrap: w})
			}
		}
	}
	for _, m := range meths {
		if g := p.classifyChiWrapGroup(m.pkg, m.decl, m.fn); g != nil {
			p.chiWrapGroup[m.fn] = g
		}
	}
	for {
		changed := false
		for _, m := range meths {
			if p.chiWrapMeth[m.fn] != nil || p.chiWrapGroup[m.fn] != nil {
				continue
			}
			if reg := p.classifyChiWrapReg(m.pkg, m.decl, m.fn, m.wrap); reg != nil {
				p.chiWrapMeth[m.fn] = reg
				changed = true
			}
		}
		if !changed {
			break
		}
	}
	for _, m := range meths {
		if p.chiWrapMeth[m.fn] != nil || p.chiWrapGroup[m.fn] != nil || p.chiWrapMount[m.fn] != nil {
			continue
		}
		if mt := p.classifyChiWrapMount(m.pkg, m.decl, m.fn, m.wrap); mt != nil {
			p.chiWrapMount[m.fn] = mt
		}
	}
	p.indexChiWrapMountUses()
}

func chiRouterField(named *types.Named) *types.Var {
	st := structOf(named)
	if st == nil {
		return nil
	}
	for i := 0; i < st.NumFields(); i++ {
		f := st.Field(i)
		if f != nil && isChiRouter(f.Type()) {
			return f
		}
	}
	return nil
}

func (p *Program) chiWrapOf(t types.Type) *chiWrap {
	p.ensureChiWraps()
	named := namedOf(t)
	if named == nil || named.Obj() == nil {
		return nil
	}
	return p.chiWraps[named.Obj()]
}

func (p *Program) chiWrapFieldSel(pkg *packages.Package, sel *ast.SelectorExpr) bool {
	if sel == nil {
		return false
	}
	w := p.chiWrapOf(p.typeOf(pkg, sel.X))
	if w == nil || w.field == nil {
		return false
	}
	fv := p.selectorFieldVar(pkg, sel)
	if fv != nil {
		return fv == w.field || fv.Name() == w.field.Name()
	}
	return sel.Sel != nil && sel.Sel.Name == w.field.Name()
}

func (p *Program) isChiWrapInnerReg(pkg *packages.Package, call *ast.CallExpr) bool {
	if pkg == nil || call == nil {
		return false
	}
	p.ensureChiWraps()
	if len(p.chiWrapMeth) == 0 && len(p.chiWrapMount) == 0 {
		return false
	}
	file := p.fileContaining(pkg, call.Pos())
	decl := enclosingFuncDecl(file, call.Pos())
	if decl == nil || decl.Name == nil || pkg.TypesInfo == nil {
		return false
	}
	obj := pkg.TypesInfo.Defs[decl.Name]
	return p.chiWrapMeth[obj] != nil || p.chiWrapMount[obj] != nil
}

func (p *Program) classifyChiWrapReg(pkg *packages.Package, decl *ast.FuncDecl, fn *types.Func, wrap *chiWrap) *chiWrapReg {
	if decl == nil || decl.Body == nil || fn == nil || wrap == nil {
		return nil
	}
	recvObj := methodRecvObj(pkg, decl)
	params := wrapMethodParams(fn)
	var found *chiWrapReg
	p.inspectSkipLits(decl.Body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sc := p.resolveCall(pkg, call)
		callee := p.calleeFunc(pkg, call)
		if inner := p.chiWrapMeth[callee]; inner != nil {
			if !p.exprIsRecv(pkg, sc.RecvExpr, recvObj) {
				return true
			}
			if reg := p.chiWrapDelegate(pkg, call, fn, wrap, inner, params); reg != nil {
				found = mergeChiWrapReg(found, reg)
			}
			return true
		}
		if !isChiRouteName(sc.Name) || !p.isChiCall(pkg, sc) {
			return true
		}
		if !p.exprIsWrapFieldOrChain(pkg, sc.RecvExpr, recvObj, wrap.field) {
			return true
		}
		if reg := p.chiWrapFromChiCall(pkg, sc, fn, wrap, params); reg != nil {
			found = mergeChiWrapReg(found, reg)
		}
		return true
	})
	return found
}

func mergeChiWrapReg(dst, src *chiWrapReg) *chiWrapReg {
	if dst == nil {
		return src
	}
	if src == nil {
		return dst
	}
	if dst.pathIdx != src.pathIdx {
		return dst
	}
	dst.fixedMethods = sortMethods(append(append([]string(nil), dst.fixedMethods...), src.fixedMethods...))
	if dst.methodIdx < 0 {
		dst.methodIdx = src.methodIdx
	}
	if dst.pathExpr == nil {
		dst.pathExpr = src.pathExpr
	}
	if dst.handlerIdx < 0 {
		dst.handlerIdx = src.handlerIdx
	}
	if dst.handlerExpr == nil {
		dst.handlerExpr = src.handlerExpr
	}
	return dst
}

func (p *Program) exprIsWrapFieldOrChain(pkg *packages.Package, expr ast.Expr, recv types.Object, field *types.Var) bool {
	for depth := 0; expr != nil && depth < 8; depth++ {
		expr = unparen(expr)
		if p.exprIsWrapField(pkg, expr, recv, field) {
			return true
		}
		call, ok := expr.(*ast.CallExpr)
		if !ok {
			return false
		}
		sc := p.resolveCall(pkg, call)
		switch sc.Name {
		case "With", "Group", "Route":
			if !p.isChiCall(pkg, sc) {
				return false
			}
			expr = sc.RecvExpr
		default:
			return false
		}
	}
	return false
}

func (p *Program) classifyChiWrapMount(pkg *packages.Package, decl *ast.FuncDecl, fn *types.Func, wrap *chiWrap) *chiWrapMount {
	if decl == nil || decl.Body == nil || fn == nil || wrap == nil {
		return nil
	}
	recvObj := methodRecvObj(pkg, decl)
	params := wrapMethodParams(fn)
	var found *chiWrapMount
	p.inspectSkipLits(decl.Body, func(n ast.Node) bool {
		if found != nil {
			return false
		}
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sc := p.resolveCall(pkg, call)
		if sc.Name != "Mount" || !p.isChiCall(pkg, sc) || len(sc.Args) < 2 {
			return true
		}
		if !p.exprIsWrapFieldOrChain(pkg, sc.RecvExpr, recvObj, wrap.field) {
			return true
		}
		pathIdx := p.paramIndexUsedIn(pkg, sc.Args[0], params, -1)
		subIdx := p.wrapParamIndexOfSub(pkg, sc.Args[1], params)
		if pathIdx < 0 || subIdx < 0 {
			return true
		}
		found = &chiWrapMount{fn: fn, pathIdx: pathIdx, subIdx: subIdx}
		return false
	})
	return found
}

func (p *Program) wrapParamIndexOfSub(pkg *packages.Package, expr ast.Expr, params []*types.Var) int {
	expr = unparen(expr)
	if sel, ok := expr.(*ast.SelectorExpr); ok {
		if idx := p.paramIndexOfExpr(pkg, sel.X, params); idx >= 0 && p.chiWrapOf(params[idx].Type()) != nil {
			return idx
		}
	}
	if idx := p.paramIndexOfExpr(pkg, expr, params); idx >= 0 && p.chiWrapOf(params[idx].Type()) != nil {
		return idx
	}
	return -1
}

func (p *Program) indexChiWrapMountUses() {
	if p.chiWrapMountedFns == nil {
		p.chiWrapMountedFns = make(map[types.Object]bool)
	}
	if p.chiWrapNonMountFns == nil {
		p.chiWrapNonMountFns = make(map[types.Object]bool)
	}
	if len(p.chiWrapMount) == 0 {
		return
	}
	mountedCalls := map[*ast.CallExpr]bool{}
	for _, pkg := range p.userPackages() {
		if pkg == nil || pkg.TypesInfo == nil {
			continue
		}
		for _, file := range pkg.Syntax {
			ast.Inspect(file, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				fn := p.calleeFunc(pkg, call)
				mt := p.chiWrapMount[fn]
				if mt == nil || mt.subIdx < 0 || mt.subIdx >= len(call.Args) {
					return true
				}
				p.markChiWrapMountedExpr(pkg, call.Args[mt.subIdx], mountedCalls, 0)
				return true
			})
		}
	}
	for _, pkg := range p.userPackages() {
		if pkg == nil || pkg.TypesInfo == nil {
			continue
		}
		for _, file := range pkg.Syntax {
			ast.Inspect(file, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				if mountedCalls[call] {
					return true
				}
				fn := p.calleeFunc(pkg, call)
				if fn == nil || !p.funcReturnsChiWrap(fn) {
					return true
				}
				p.chiWrapNonMountFns[fn] = true
				return true
			})
		}
	}
}

func (p *Program) markChiWrapMountedExpr(pkg *packages.Package, expr ast.Expr, mountedCalls map[*ast.CallExpr]bool, depth int) {
	if pkg == nil || expr == nil || depth > maxWrapperDepth {
		return
	}
	expr = unparen(expr)
	if unary, ok := expr.(*ast.UnaryExpr); ok && unary.Op == token.AND {
		expr = unparen(unary.X)
	}
	switch e := expr.(type) {
	case *ast.CallExpr:
		if mountedCalls != nil {
			mountedCalls[e] = true
		}
		if fn := p.calleeFunc(pkg, e); fn != nil {
			p.chiWrapMountedFns[fn] = true
		}
	case *ast.Ident, *ast.SelectorExpr:
		init, initPkg := p.chiHandlerInitExpr(pkg, expr)
		if init == nil || unparen(init) == expr {
			return
		}
		if initPkg == nil {
			initPkg = pkg
		}
		p.markChiWrapMountedExpr(initPkg, init, mountedCalls, depth+1)
	}
}

func wrapMethodParams(fn *types.Func) []*types.Var {
	if fn == nil {
		return nil
	}
	sig, _ := fn.Type().(*types.Signature)
	if sig == nil {
		return nil
	}
	var out []*types.Var
	for i := 0; i < sig.Params().Len(); i++ {
		out = append(out, sig.Params().At(i))
	}
	return out
}

func (p *Program) chiWrapFromChiCall(pkg *packages.Package, sc staticCall, fn *types.Func, wrap *chiWrap, params []*types.Var) *chiWrapReg {
	reg := &chiWrapReg{fn: fn, wrap: wrap, pathIdx: -1, methodIdx: -1, handlerIdx: -1, chiName: sc.Name}
	var handler ast.Expr
	switch sc.Name {
	case "Get", "Post", "Put", "Patch", "Delete", "Head", "Options", "Connect", "Trace":
		if len(sc.Args) < 1 {
			return nil
		}
		reg.pathExpr = sc.Args[0]
		reg.pathIdx = p.paramIndexUsedIn(pkg, sc.Args[0], params, -1)
		if m := chiMethodFromName(sc.Name); m != "" {
			reg.fixedMethods = []string{m}
		}
		if len(sc.Args) > 1 {
			handler = sc.Args[1]
		}
	case "Method", "MethodFunc":
		if len(sc.Args) < 3 {
			return nil
		}
		if m, ok := p.methodValue(pkg, sc.Args[0]); ok && isHTTPMethod(m) {
			reg.fixedMethods = []string{m}
		} else {
			reg.methodIdx = p.paramIndexOfExpr(pkg, sc.Args[0], params)
		}
		reg.pathExpr = sc.Args[1]
		reg.pathIdx = p.paramIndexUsedIn(pkg, sc.Args[1], params, reg.methodIdx)
		handler = sc.Args[2]
	case "Handle", "HandleFunc":
		if len(sc.Args) < 2 {
			return nil
		}
		reg.pathExpr = sc.Args[0]
		reg.pathIdx = p.paramIndexUsedIn(pkg, sc.Args[0], params, -1)
		handler = sc.Args[1]
	default:
		return nil
	}
	if reg.pathIdx < 0 {
		return nil
	}
	p.chiWrapCaptureHandler(reg, pkg, handler, params)
	if len(reg.fixedMethods) == 0 && reg.methodIdx < 0 && sc.Name != "Handle" && sc.Name != "HandleFunc" {
		return nil
	}
	return reg
}

func (p *Program) chiWrapCaptureHandler(reg *chiWrapReg, pkg *packages.Package, expr ast.Expr, params []*types.Var) {
	if reg == nil || expr == nil {
		return
	}
	if idx := p.paramIndexOfExpr(pkg, unparen(expr), params); idx >= 0 && idx != reg.pathIdx && idx != reg.methodIdx {
		reg.handlerIdx = idx
		return
	}
	reg.handlerExpr = expr
}

func (p *Program) chiWrapDelegate(pkg *packages.Package, call *ast.CallExpr, fn *types.Func, wrap *chiWrap, inner *chiWrapReg, params []*types.Var) *chiWrapReg {
	if inner == nil || call == nil {
		return nil
	}
	reg := &chiWrapReg{fn: fn, wrap: wrap, pathIdx: -1, methodIdx: -1, handlerIdx: -1, chiName: inner.chiName, pathExpr: inner.pathExpr, handlerExpr: inner.handlerExpr}
	if inner.pathIdx >= 0 && inner.pathIdx < len(call.Args) {
		reg.pathExpr = call.Args[inner.pathIdx]
		reg.pathIdx = p.paramIndexUsedIn(pkg, call.Args[inner.pathIdx], params, -1)
	}
	if inner.methodIdx >= 0 && inner.methodIdx < len(call.Args) {
		arg := call.Args[inner.methodIdx]
		if m, ok := p.methodValue(pkg, arg); ok && isHTTPMethod(m) {
			reg.fixedMethods = []string{m}
		} else {
			reg.methodIdx = p.paramIndexOfExpr(pkg, arg, params)
		}
	} else if len(inner.fixedMethods) > 0 {
		reg.fixedMethods = append([]string(nil), inner.fixedMethods...)
	}
	if inner.handlerIdx >= 0 && inner.handlerIdx < len(call.Args) {
		p.chiWrapCaptureHandler(reg, pkg, call.Args[inner.handlerIdx], params)
	} else if inner.handlerExpr != nil {
		reg.handlerExpr = inner.handlerExpr
	}
	if reg.pathIdx < 0 {
		return nil
	}
	if len(reg.fixedMethods) == 0 && reg.methodIdx < 0 && inner.chiName != "Handle" && inner.chiName != "HandleFunc" {
		return nil
	}
	return reg
}

func (p *Program) paramIndexOfExpr(pkg *packages.Package, expr ast.Expr, params []*types.Var) int {
	obj := p.objectOf(pkg, unparen(expr))
	for i, v := range params {
		if v != nil && v == obj {
			return i
		}
	}
	return -1
}

func (p *Program) paramIndexUsedIn(pkg *packages.Package, expr ast.Expr, params []*types.Var, skip int) int {
	if idx := p.paramIndexOfExpr(pkg, expr, params); idx >= 0 && idx != skip {
		return idx
	}
	for i, v := range params {
		if i == skip || v == nil || !isStringType(v.Type()) {
			continue
		}
		if p.exprUsesObjects(pkg, expr, map[types.Object]bool{v: true}) {
			return i
		}
	}
	return -1
}

func (p *Program) exprIsRecv(pkg *packages.Package, expr ast.Expr, recv types.Object) bool {
	if recv == nil {
		return false
	}
	expr = unparen(expr)
	if star, ok := expr.(*ast.StarExpr); ok {
		expr = unparen(star.X)
	}
	return p.objectOf(pkg, expr) == recv
}

func (p *Program) exprIsWrapField(pkg *packages.Package, expr ast.Expr, recv types.Object, field *types.Var) bool {
	sel, ok := unparen(expr).(*ast.SelectorExpr)
	if !ok || field == nil {
		return false
	}
	if !p.exprIsRecv(pkg, sel.X, recv) {
		return false
	}
	fv := p.selectorFieldVar(pkg, sel)
	if fv != nil {
		return fv == field || fv.Name() == field.Name()
	}
	return sel.Sel != nil && sel.Sel.Name == field.Name()
}

func (p *Program) classifyChiWrapGroup(pkg *packages.Package, decl *ast.FuncDecl, fn *types.Func) *chiWrapGroup {
	if decl == nil || decl.Body == nil || fn == nil {
		return nil
	}
	sig, _ := fn.Type().(*types.Signature)
	if sig == nil {
		return nil
	}
	pathIdx, fnIdx := -1, -1
	for i := 0; i < sig.Params().Len(); i++ {
		t := sig.Params().At(i).Type()
		if pathIdx < 0 && isStringType(t) {
			pathIdx = i
		}
		if fnIdx < 0 && isFuncType(t) {
			fnIdx = i
		}
	}
	if pathIdx < 0 || fnIdx < 0 {
		return nil
	}
	recvObj := methodRecvObj(pkg, decl)
	pathObj := sig.Params().At(pathIdx)
	fnObj := sig.Params().At(fnIdx)
	saved := map[types.Object]bool{}
	assigned, restored, called := false, false, false
	p.inspectSkipLits(decl.Body, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.AssignStmt:
			for i, lhs := range x.Lhs {
				var rhs ast.Expr
				if len(x.Rhs) == 1 {
					rhs = x.Rhs[0]
				} else if i < len(x.Rhs) {
					rhs = x.Rhs[i]
				} else {
					continue
				}
				if p.exprIsStringFieldOf(pkg, rhs, recvObj) {
					if obj := p.objectOf(pkg, unparen(lhs)); obj != nil {
						saved[obj] = true
					}
				}
				if !p.exprIsStringFieldOf(pkg, lhs, recvObj) {
					continue
				}
				if p.exprUsesObjects(pkg, rhs, map[types.Object]bool{pathObj: true}) {
					assigned = true
				}
				if id, ok := unparen(rhs).(*ast.Ident); ok && saved[p.objectOf(pkg, id)] {
					restored = true
				}
			}
		case *ast.CallExpr:
			if p.objectOf(pkg, unparen(x.Fun)) == fnObj {
				called = true
			}
		}
		return true
	})
	if !assigned || !called || !restored {
		return nil
	}
	return &chiWrapGroup{fn: fn, pathIdx: pathIdx, fnIdx: fnIdx}
}

func isFuncType(t types.Type) bool {
	if t == nil {
		return false
	}
	_, ok := t.Underlying().(*types.Signature)
	return ok
}

func (p *Program) exprIsStringFieldOf(pkg *packages.Package, expr ast.Expr, recv types.Object) bool {
	sel, ok := unparen(expr).(*ast.SelectorExpr)
	if !ok || !p.exprIsRecv(pkg, sel.X, recv) {
		return false
	}
	fv := p.selectorFieldVar(pkg, sel)
	if fv != nil {
		return isStringType(fv.Type())
	}
	return isStringType(p.typeOf(pkg, sel))
}

func (p *Program) inspectSkipLits(n ast.Node, fn func(ast.Node) bool) {
	if n == nil {
		return
	}
	ast.Inspect(n, func(x ast.Node) bool {
		if _, ok := x.(*ast.FuncLit); ok {
			return false
		}
		return fn(x)
	})
}

func (p *Program) chiWrapRoutes(schemas map[string]*Schema, byChild map[string][]chiMount) []Route {
	p.ensureChiWraps()
	if len(p.chiWrapMeth) == 0 {
		return nil
	}
	var routes []Route
	for _, pkg := range p.userPackages() {
		for _, file := range pkg.Syntax {
			for _, d := range file.Decls {
				fd, ok := d.(*ast.FuncDecl)
				if !ok || fd.Body == nil {
					continue
				}
				obj := pkg.TypesInfo.Defs[fd.Name]
				if p.chiWrapMeth[obj] != nil || p.chiWrapGroup[obj] != nil || p.chiWrapMount[obj] != nil {
					continue
				}
				if p.chiWrapMountedFns[obj] && !p.chiWrapNonMountFns[obj] {
					continue
				}
				bound := p.chiWrapOwnedInFunc(pkg, fd)
				if len(bound) == 0 {
					continue
				}
				routes = append(routes, p.walkChiWrapBody(pkg, file, fd.Body, "", bound, schemas, byChild, map[string]bool{}, 0)...)
			}
		}
	}
	return routes
}

func (p *Program) chiWrapOwnedInFunc(pkg *packages.Package, decl *ast.FuncDecl) map[types.Object]bool {
	bound := map[types.Object]bool{}
	if pkg == nil || decl == nil || decl.Body == nil || pkg.TypesInfo == nil {
		return bound
	}
	params := map[types.Object]bool{}
	if decl.Type != nil && decl.Type.Params != nil {
		for _, f := range decl.Type.Params.List {
			for _, n := range f.Names {
				if obj := pkg.TypesInfo.Defs[n]; obj != nil {
					params[obj] = true
				}
			}
		}
	}
	add := func(obj types.Object) {
		if obj == nil || params[obj] || p.chiWrapOf(obj.Type()) == nil {
			return
		}
		bound[obj] = true
	}
	p.inspectSkipLits(decl.Body, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.AssignStmt:
			for _, lhs := range x.Lhs {
				add(p.objectOf(pkg, unparen(lhs)))
			}
		case *ast.ValueSpec:
			for _, name := range x.Names {
				add(pkg.TypesInfo.Defs[name])
			}
		case *ast.Ident:
			obj := pkg.TypesInfo.Uses[x]
			if obj != nil && isPackageLevel(obj) {
				add(obj)
			}
		}
		return true
	})
	return bound
}

func (p *Program) walkChiWrapBody(pkg *packages.Package, file *ast.File, body ast.Node, prefix string, bound map[types.Object]bool, schemas map[string]*Schema, byChild map[string][]chiMount, visiting map[string]bool, depth int) []Route {
	if body == nil || depth > maxWrapperDepth {
		return nil
	}
	skip := p.chiWrapSkipInBody(pkg, body, bound)
	var routes []Route
	ast.Inspect(body, func(n ast.Node) bool {
		if _, ok := n.(*ast.FuncLit); ok {
			return false
		}
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		routes = append(routes, p.handleChiWrapCall(pkg, file, call, prefix, bound, skip, schemas, byChild, visiting, depth)...)
		return true
	})
	return routes
}

func (p *Program) chiWrapSkipInBody(pkg *packages.Package, body ast.Node, bound map[types.Object]bool) map[types.Object]bool {
	targets := p.chiWrapMountTargets(pkg, body)
	if len(targets) == 0 {
		return nil
	}
	skip := map[types.Object]bool{}
	for t := range targets {
		if bound[t] && len(bound) == 1 {
			continue
		}
		skip[t] = true
	}
	return skip
}

func (p *Program) chiWrapMountTargets(pkg *packages.Package, body ast.Node) map[types.Object]bool {
	out := map[types.Object]bool{}
	if pkg == nil || body == nil || len(p.chiWrapMount) == 0 {
		return out
	}
	ast.Inspect(body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		mt := p.chiWrapMount[p.calleeFunc(pkg, call)]
		if mt == nil || mt.subIdx < 0 || mt.subIdx >= len(call.Args) {
			return true
		}
		obj := p.objectOf(pkg, unparen(call.Args[mt.subIdx]))
		if obj != nil && p.chiWrapOf(obj.Type()) != nil {
			out[obj] = true
		}
		return true
	})
	return out
}

func (p *Program) handleChiWrapCall(pkg *packages.Package, file *ast.File, call *ast.CallExpr, prefix string, bound, skip map[types.Object]bool, schemas map[string]*Schema, byChild map[string][]chiMount, visiting map[string]bool, depth int) []Route {
	fn := p.calleeFunc(pkg, call)
	if fn == nil {
		return nil
	}
	if reg := p.chiWrapMeth[fn]; reg != nil {
		if !p.chiWrapRecvBound(pkg, call, bound) || p.chiWrapRecvSkipped(pkg, call, skip) {
			return nil
		}
		return p.emitChiWrapReg(pkg, file, call, reg, prefix, schemas, byChild)
	}
	if g := p.chiWrapGroup[fn]; g != nil {
		if !p.chiWrapRecvBound(pkg, call, bound) || p.chiWrapRecvSkipped(pkg, call, skip) {
			return nil
		}
		return p.walkChiWrapGroup(pkg, file, call, g, prefix, bound, schemas, byChild, visiting, depth)
	}
	if mt := p.chiWrapMount[fn]; mt != nil {
		if !p.chiWrapRecvBound(pkg, call, bound) || p.chiWrapRecvSkipped(pkg, call, skip) {
			return nil
		}
		return p.walkChiWrapMount(pkg, file, call, mt, prefix, bound, schemas, byChild, visiting, depth)
	}
	return p.walkChiWrapHelper(pkg, call, fn, prefix, bound, skip, schemas, byChild, visiting, depth)
}

func (p *Program) chiWrapRecvSkipped(pkg *packages.Package, call *ast.CallExpr, skip map[types.Object]bool) bool {
	if len(skip) == 0 {
		return false
	}
	sc := p.resolveCall(pkg, call)
	if sc.RecvExpr == nil {
		return false
	}
	obj := p.objectOf(pkg, unparen(sc.RecvExpr))
	return obj != nil && skip[obj]
}

func (p *Program) chiWrapRecvBound(pkg *packages.Package, call *ast.CallExpr, bound map[types.Object]bool) bool {
	sc := p.resolveCall(pkg, call)
	if sc.RecvExpr == nil {
		return false
	}
	obj := p.objectOf(pkg, unparen(sc.RecvExpr))
	if obj != nil {
		return bound[obj]
	}
	return p.chiWrapOf(p.typeOf(pkg, sc.RecvExpr)) != nil
}

func (p *Program) walkChiWrapGroup(pkg *packages.Package, file *ast.File, call *ast.CallExpr, g *chiWrapGroup, prefix string, bound map[types.Object]bool, schemas map[string]*Schema, byChild map[string][]chiMount, visiting map[string]bool, depth int) []Route {
	if g.pathIdx < 0 || g.pathIdx >= len(call.Args) || g.fnIdx < 0 || g.fnIdx >= len(call.Args) {
		return nil
	}
	env := localEnvAround(pkg, file, call.Pos())
	seg, ok := p.stringValueOwned(pkg, call.Args[g.pathIdx], env)
	if !ok {
		p.warnUnresolvedPath(call.Pos(), call.Args[g.pathIdx])
		return nil
	}
	recvBound := map[types.Object]bool{}
	sc := p.resolveCall(pkg, call)
	if obj := p.objectOf(pkg, unparen(sc.RecvExpr)); obj != nil {
		recvBound[obj] = true
	} else {
		recvBound = bound
	}
	return p.walkChiWrapCallback(pkg, file, call.Args[g.fnIdx], joinPaths(prefix, seg), recvBound, schemas, byChild, visiting, depth)
}

func (p *Program) walkChiWrapCallback(pkg *packages.Package, file *ast.File, expr ast.Expr, prefix string, bound map[types.Object]bool, schemas map[string]*Schema, byChild map[string][]chiMount, visiting map[string]bool, depth int) []Route {
	expr = unparen(expr)
	switch e := expr.(type) {
	case *ast.FuncLit:
		newBound := copyObjSet(bound)
		p.addWrapParamsFromFuncType(pkg, e.Type, newBound)
		return p.walkChiWrapBody(pkg, file, e.Body, prefix, newBound, schemas, byChild, visiting, depth)
	case *ast.Ident, *ast.SelectorExpr:
		obj := p.objectOf(pkg, e)
		fn, _ := obj.(*types.Func)
		if fn == nil {
			return nil
		}
		return p.walkChiWrapFn(pkg, fn, prefix, bound, schemas, byChild, visiting, depth)
	}
	return nil
}

func (p *Program) addWrapParamsFromFuncType(pkg *packages.Package, ft *ast.FuncType, bound map[types.Object]bool) {
	if pkg == nil || pkg.TypesInfo == nil || ft == nil || ft.Params == nil || bound == nil {
		return
	}
	for _, f := range ft.Params.List {
		for _, n := range f.Names {
			obj := pkg.TypesInfo.Defs[n]
			if obj != nil && p.chiWrapOf(obj.Type()) != nil {
				bound[obj] = true
			}
		}
	}
}

func (p *Program) walkChiWrapHelper(pkg *packages.Package, call *ast.CallExpr, fn *types.Func, prefix string, bound, skip map[types.Object]bool, schemas map[string]*Schema, byChild map[string][]chiMount, visiting map[string]bool, depth int) []Route {
	if fn == nil || call == nil {
		return nil
	}
	if p.chiWrapMeth[fn] != nil || p.chiWrapGroup[fn] != nil || p.chiWrapMount[fn] != nil {
		return nil
	}
	sig, _ := fn.Type().(*types.Signature)
	if sig == nil {
		return nil
	}
	passed := false
	for i := 0; i < sig.Params().Len() && i < len(call.Args); i++ {
		if p.chiWrapOf(sig.Params().At(i).Type()) == nil {
			continue
		}
		arg := call.Args[i]
		if p.chiWrapOf(p.typeOf(pkg, arg)) == nil {
			continue
		}
		if obj := p.objectOf(pkg, unparen(arg)); obj != nil {
			if !bound[obj] || skip[obj] {
				continue
			}
		}
		passed = true
		break
	}
	if !passed {
		return nil
	}
	bind := p.chiWrapBindHelperArgs(pkg, call, fn)
	p.chiWrapArgBinds = append(p.chiWrapArgBinds, bind)
	defer func() {
		p.chiWrapArgBinds = p.chiWrapArgBinds[:len(p.chiWrapArgBinds)-1]
	}()
	return p.walkChiWrapFn(pkg, fn, prefix, bound, schemas, byChild, visiting, depth)
}

func (p *Program) chiWrapBindHelperArgs(pkg *packages.Package, call *ast.CallExpr, fn *types.Func) chiWrapArgBind {
	bind := chiWrapArgBind{
		str:      map[string]string{},
		handlers: map[types.Object]ast.Expr{},
	}
	if pkg == nil || call == nil || fn == nil {
		return bind
	}
	params := wrapMethodParams(fn)
	file := p.fileContaining(pkg, call.Pos())
	env := localEnvAround(pkg, file, call.Pos())
	p.mergeChiWrapArgEnv(env)
	for i, param := range params {
		if param == nil || i >= len(call.Args) {
			continue
		}
		arg := call.Args[i]
		if isStringType(param.Type()) {
			if s, ok := p.stringValueOwned(pkg, arg, env); ok {
				if name := param.Name(); name != "" && name != "_" {
					bind.str[name] = s
				}
			}
			continue
		}
		if isHandlerLikeType(param.Type()) {
			bind.handlers[param] = p.chiWrapSubstHandler(pkg, peelAppendLast(pkg, arg))
		}
	}
	return bind
}

func (p *Program) walkChiWrapMount(pkg *packages.Package, file *ast.File, call *ast.CallExpr, mt *chiWrapMount, prefix string, bound map[types.Object]bool, schemas map[string]*Schema, byChild map[string][]chiMount, visiting map[string]bool, depth int) []Route {
	if mt == nil || call == nil || mt.pathIdx < 0 || mt.pathIdx >= len(call.Args) || mt.subIdx < 0 || mt.subIdx >= len(call.Args) {
		return nil
	}
	env := localEnvAround(pkg, file, call.Pos())
	seg, ok := p.stringValueOwned(pkg, call.Args[mt.pathIdx], env)
	if !ok {
		p.warnUnresolvedPath(call.Pos(), call.Args[mt.pathIdx])
		return nil
	}
	return p.walkChiWrapSub(pkg, file, call.Args[mt.subIdx], joinPaths(prefix, seg), bound, schemas, byChild, visiting, depth+1)
}

func (p *Program) walkChiWrapSub(pkg *packages.Package, file *ast.File, expr ast.Expr, prefix string, parentBound map[types.Object]bool, schemas map[string]*Schema, byChild map[string][]chiMount, visiting map[string]bool, depth int) []Route {
	if pkg == nil || expr == nil || depth > maxWrapperDepth {
		return nil
	}
	expr = unparen(expr)
	if unary, ok := expr.(*ast.UnaryExpr); ok && unary.Op == token.AND {
		expr = unparen(unary.X)
	}
	if call, ok := expr.(*ast.CallExpr); ok {
		fn := p.calleeFunc(pkg, call)
		if fn == nil || !p.funcReturnsChiWrap(fn) {
			return nil
		}
		return p.walkChiWrapFn(pkg, fn, prefix, parentBound, schemas, byChild, visiting, depth)
	}
	obj := p.objectOf(pkg, expr)
	if obj == nil || p.chiWrapOf(obj.Type()) == nil {
		return nil
	}
	var routes []Route
	init, initPkg := p.chiHandlerInitExpr(pkg, expr)
	if init != nil && unparen(init) != expr {
		if initPkg == nil {
			initPkg = pkg
		}
		initFile := p.fileContaining(initPkg, init.Pos())
		routes = append(routes, p.walkChiWrapSub(initPkg, initFile, init, prefix, parentBound, schemas, byChild, visiting, depth)...)
	}
	if file == nil {
		return routes
	}
	decl := enclosingFuncDecl(file, expr.Pos())
	if decl == nil || decl.Body == nil {
		return routes
	}
	childBound := map[types.Object]bool{obj: true}
	routes = append(routes, p.walkChiWrapBody(pkg, file, decl.Body, prefix, childBound, schemas, byChild, visiting, depth)...)
	return routes
}

func (p *Program) funcReturnsChiWrap(fn *types.Func) bool {
	if fn == nil {
		return false
	}
	sig, _ := fn.Type().(*types.Signature)
	if sig == nil {
		return false
	}
	for i := 0; i < sig.Results().Len(); i++ {
		if p.chiWrapOf(sig.Results().At(i).Type()) != nil {
			return true
		}
	}
	return false
}

func (p *Program) walkChiWrapFn(pkg *packages.Package, fn *types.Func, prefix string, parentBound map[types.Object]bool, schemas map[string]*Schema, byChild map[string][]chiMount, visiting map[string]bool, depth int) []Route {
	if fn == nil {
		return nil
	}
	key := fn.String() + "|" + prefix
	if visiting[key] {
		return nil
	}
	pkg2, decl := p.findFuncDecl(fn)
	if decl == nil || decl.Body == nil {
		return nil
	}
	if pkg2 == nil {
		pkg2 = pkg
	}
	file := p.fileContaining(pkg2, decl.Pos())
	newBound := map[types.Object]bool{}
	if sig, _ := fn.Type().(*types.Signature); sig != nil {
		for i := 0; i < sig.Params().Len(); i++ {
			v := sig.Params().At(i)
			if p.chiWrapOf(v.Type()) != nil {
				newBound[v] = true
			}
		}
	}
	for obj := range p.chiWrapOwnedInFunc(pkg2, decl) {
		newBound[obj] = true
	}
	if len(newBound) == 0 {
		newBound = copyObjSet(parentBound)
	}
	visiting[key] = true
	defer delete(visiting, key)
	return p.walkChiWrapBody(pkg2, file, decl.Body, prefix, newBound, schemas, byChild, visiting, depth+1)
}

func copyObjSet(in map[types.Object]bool) map[types.Object]bool {
	out := make(map[types.Object]bool, len(in))
	for k, v := range in {
		if v {
			out[k] = true
		}
	}
	return out
}

func (p *Program) emitChiWrapReg(pkg *packages.Package, file *ast.File, call *ast.CallExpr, reg *chiWrapReg, prefix string, schemas map[string]*Schema, byChild map[string][]chiMount) []Route {
	if reg == nil || call == nil || reg.pathIdx < 0 || reg.pathIdx >= len(call.Args) {
		return nil
	}
	relPath, ok := p.chiWrapRelPath(pkg, file, call, reg)
	if !ok {
		p.warnUnresolvedPath(call.Pos(), call.Args[reg.pathIdx])
		return nil
	}
	methods := append([]string(nil), reg.fixedMethods...)
	if len(methods) == 0 && reg.methodIdx >= 0 && reg.methodIdx < len(call.Args) {
		if m, ok := p.methodValueOwned(pkg, call.Args[reg.methodIdx]); ok {
			methods = parseHTTPMethods(m)
		}
	}
	handler := p.chiWrapHandlerArg(pkg, call, reg)
	if handler == nil {
		return nil
	}

	sc := p.resolveCall(pkg, call)
	sites := p.chiWrapSites(pkg, sc.RecvExpr, byChild)
	hPkg := p.exprPkg(pkg, handler)
	info := p.inspectHandler(hPkg, handler, schemas)
	if len(methods) == 0 {
		switch reg.chiName {
		case "Method", "MethodFunc":
			return nil
		default:
			if len(info.methods) > 0 {
				methods = info.methods
			} else {
				methods = append([]string(nil), chiAllMethods...)
			}
		}
	}
	if len(methods) == 0 {
		return nil
	}
	methods = sortMethods(methods)
	summary := commentBefore(file, call.Pos(), p.fset)
	src := p.position(call.Pos())

	var routes []Route
	for _, site := range sites {
		full := joinPaths(site.prefix, joinPaths(prefix, relPath))
		path, pathParams := chiOpenAPIPath(full)
		for _, method := range methods {
			scoped := p.infoForMethod(hPkg, handler, schemas, method, info)
			if len(site.mwIDs) > 0 {
				scoped = p.applyChiMiddleware(site.mwIDs, scoped, schemas, method)
			}
			params := mergeParams(pathParams, scoped.params)
			rt := finishRoute(Route{
				Method:      method,
				Path:        path,
				Summary:     summary,
				Framework:   FrameworkChi,
				Params:      append([]Param(nil), params...),
				RequestBody: scoped.body,
				Responses:   append([]Response(nil), scoped.responses...),
				Source:      src,
			}, scoped)
			rt.fromChiWrap = true
			routes = append(routes, rt)
		}
	}
	return routes
}

func (p *Program) chiWrapRelPath(pkg *packages.Package, file *ast.File, call *ast.CallExpr, reg *chiWrapReg) (string, bool) {
	if reg == nil || call == nil || reg.pathIdx < 0 || reg.pathIdx >= len(call.Args) {
		return "", false
	}
	env := localEnvAround(pkg, file, call.Pos())
	p.mergeChiWrapArgEnv(env)
	argPath, argOK := p.stringValueOwned(pkg, call.Args[reg.pathIdx], env)
	if argOK {
		params := wrapMethodParams(reg.fn)
		if reg.pathIdx < len(params) && params[reg.pathIdx] != nil {
			if name := params[reg.pathIdx].Name(); name != "" && name != "_" {
				env[name] = argPath
			}
		}
	}
	if reg.pathExpr != nil {
		wrapPkg, _ := p.findFuncDecl(reg.fn)
		if wrapPkg == nil {
			wrapPkg = pkg
		}
		if s, ok := p.stringValueEnv(wrapPkg, reg.pathExpr, env); ok {
			return s, true
		}
	}
	if argOK {
		return argPath, true
	}
	return "", false
}

func (p *Program) chiWrapHandlerArg(pkg *packages.Package, call *ast.CallExpr, reg *chiWrapReg) ast.Expr {
	if call == nil || reg == nil {
		return nil
	}
	if reg.handlerIdx >= 0 && reg.handlerIdx < len(call.Args) {
		return p.chiWrapSubstHandler(pkg, peelAppendLast(pkg, call.Args[reg.handlerIdx]))
	}
	if p.chiWrapFixedHandler(pkg, reg.handlerExpr) {
		return reg.handlerExpr
	}
	start := 0
	if reg.pathIdx+1 > start {
		start = reg.pathIdx + 1
	}
	if reg.methodIdx+1 > start {
		start = reg.methodIdx + 1
	}
	if start >= len(call.Args) {
		return nil
	}
	return p.chiWrapSubstHandler(pkg, peelAppendLast(pkg, call.Args[len(call.Args)-1]))
}

func (p *Program) mergeChiWrapArgEnv(env map[string]string) {
	if env == nil {
		return
	}
	for _, b := range p.chiWrapArgBinds {
		for k, v := range b.str {
			env[k] = v
		}
	}
}

func (p *Program) chiWrapSubstHandler(pkg *packages.Package, expr ast.Expr) ast.Expr {
	if expr == nil {
		return nil
	}
	obj := p.objectOf(pkg, unparen(expr))
	if obj == nil {
		return expr
	}
	for i := len(p.chiWrapArgBinds) - 1; i >= 0; i-- {
		if next, ok := p.chiWrapArgBinds[i].handlers[obj]; ok && next != nil {
			return next
		}
	}
	return expr
}

func (p *Program) chiWrapFixedHandler(pkg *packages.Package, expr ast.Expr) bool {
	if expr == nil {
		return false
	}
	obj := p.objectOf(pkg, unparen(expr))
	if obj == nil {
		return false
	}
	_, ok := obj.(*types.Func)
	return ok && isPackageLevel(obj)
}

func peelAppendLast(pkg *packages.Package, expr ast.Expr) ast.Expr {
	expr = unparen(expr)
	for i := 0; i < 8 && expr != nil; i++ {
		call, ok := expr.(*ast.CallExpr)
		if !ok || len(call.Args) < 2 {
			return expr
		}
		fun := unparen(call.Fun)
		id, ok := fun.(*ast.Ident)
		if !ok || id.Name != "append" {
			return expr
		}
		if pkg != nil && pkg.TypesInfo != nil {
			if obj := pkg.TypesInfo.Uses[id]; obj != nil {
				if _, ok := obj.(*types.Builtin); !ok {
					return expr
				}
			}
		}
		expr = unparen(call.Args[len(call.Args)-1])
	}
	return expr
}

func parseHTTPMethods(s string) []string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	if isHTTPMethod(s) {
		return []string{strings.ToUpper(s)}
	}
	var out []string
	seen := map[string]bool{}
	for _, part := range strings.Split(s, ",") {
		m := strings.ToUpper(strings.TrimSpace(part))
		if !isHTTPMethod(m) || seen[m] {
			continue
		}
		seen[m] = true
		out = append(out, m)
	}
	return out
}

func (p *Program) chiWrapSites(pkg *packages.Package, recv ast.Expr, byChild map[string][]chiMount) []chiSite {
	refs := p.chiWrapInnerMuxStates(pkg, recv, map[types.Object]bool{}, 0)
	if len(refs) == 0 {
		return []chiSite{{}}
	}
	var sites []chiSite
	seen := map[string]bool{}
	for _, ref := range refs {
		for _, s := range p.chiPublicSites(ref.routerID, byChild) {
			key := s.prefix + "\x00" + strings.Join(s.mwIDs, ",")
			if seen[key] {
				continue
			}
			seen[key] = true
			sites = append(sites, s)
		}
	}
	if len(sites) == 0 {
		return []chiSite{{}}
	}
	return sites
}

func (p *Program) chiRecvIsWrapMux(pkg *packages.Package, recv ast.Expr) bool {
	if recv == nil {
		return false
	}
	recv = unparen(recv)
	if p.chiWrapOf(p.typeOf(pkg, recv)) != nil {
		return true
	}
	if sel, ok := recv.(*ast.SelectorExpr); ok && p.chiWrapFieldSel(pkg, sel) {
		return true
	}
	return false
}

func (p *Program) dropChiWrapUnprefixed(routes []Route) []Route {
	if len(routes) < 2 {
		return routes
	}
	type srcKey struct {
		method string
		file   string
		line   int
	}
	newByMethodPath := map[string]bool{}
	var legacy []int
	for i, r := range routes {
		if r.Framework != FrameworkChi {
			continue
		}
		if r.fromChiWrap {
			newByMethodPath[r.Method+" "+r.Path] = true
			continue
		}
		legacy = append(legacy, i)
	}
	if len(legacy) == 0 {
		return routes
	}
	drop := make([]bool, len(routes))
	for _, i := range legacy {
		L := routes[i]
		if newByMethodPath[L.Method+" "+L.Path] {
			continue
		}
		if L.Source.File == "" || L.Source.Line == 0 {
			continue
		}
		lk := srcKey{L.Method, L.Source.File, L.Source.Line}
		for _, N := range routes {
			if !N.fromChiWrap || N.Method != L.Method {
				continue
			}
			if N.Source.File != lk.file || N.Source.Line != lk.line {
				continue
			}
			if chiPathPrefixedBy(N.Path, L.Path) {
				drop[i] = true
				break
			}
		}
	}
	out := routes[:0]
	for i, r := range routes {
		if drop[i] {
			continue
		}
		out = append(out, r)
	}
	return out
}

func chiPathPrefixedBy(long, short string) bool {
	lp := chiPathSegments(long)
	sp := chiPathSegments(short)
	if len(sp) == 0 {
		return len(lp) > 0
	}
	if len(lp) <= len(sp) {
		return false
	}
	for i := 0; i < len(sp); i++ {
		if lp[len(lp)-len(sp)+i] != sp[i] {
			return false
		}
	}
	return true
}

func chiPathSegments(path string) []string {
	path = strings.Trim(path, "/")
	if path == "" {
		return nil
	}
	return strings.Split(path, "/")
}

func (p *Program) chiWrapInnerMuxStates(pkg *packages.Package, expr ast.Expr, seen map[types.Object]bool, depth int) []objectState {
	mux := p.chiWrapMuxExpr(pkg, expr, seen, depth)
	if mux == nil {
		return nil
	}
	refs := p.routerRefsOf(pkg, mux)
	call := p.chiWrapFactoryCall(pkg, expr, nil)
	if call == nil {
		return refs
	}
	out := make([]objectState, 0, len(refs))
	for _, st := range refs {
		if st.kind != kindChi || st.routerID == "" {
			out = append(out, st)
			continue
		}
		if p.chiFactoryProto == nil {
			p.chiFactoryProto = make(map[string]bool)
		}
		p.chiFactoryProto[st.routerID] = true
		out = append(out, p.chiCallInstance(call, st))
	}
	return out
}

// chiWrapFactoryCall finds the wrap-returning CallExpr that created expr
// (left := NewShell(), or NewShell() itself). Each such call site gets its
// own inner-mux identity so mounts of left and right stay distinct. Composite
// literals and reassigned variables are left as the shared inner mux.
func (p *Program) chiWrapFactoryCall(pkg *packages.Package, expr ast.Expr, seen map[types.Object]bool) *ast.CallExpr {
	if pkg == nil || expr == nil {
		return nil
	}
	expr = unparen(expr)
	if unary, ok := expr.(*ast.UnaryExpr); ok && unary.Op == token.AND {
		expr = unparen(unary.X)
	}
	if sel, ok := expr.(*ast.SelectorExpr); ok && p.chiWrapFieldSel(pkg, sel) {
		return p.chiWrapFactoryCall(pkg, sel.X, seen)
	}
	if call, ok := expr.(*ast.CallExpr); ok {
		if p.funcReturnsChiWrap(p.calleeFunc(pkg, call)) {
			return call
		}
		return nil
	}
	obj := p.objectOf(pkg, expr)
	if obj == nil {
		return nil
	}
	if seen[obj] {
		return nil
	}
	if seen == nil {
		seen = map[types.Object]bool{}
	}
	seen[obj] = true
	if len(p.varInits[obj]) > 1 {
		return nil
	}
	init, initPkg := p.chiHandlerInitExpr(pkg, expr)
	if init == nil || unparen(init) == expr {
		return nil
	}
	if initPkg == nil {
		initPkg = pkg
	}
	return p.chiWrapFactoryCall(initPkg, init, seen)
}

func (p *Program) chiWrapMuxExpr(pkg *packages.Package, expr ast.Expr, seen map[types.Object]bool, depth int) ast.Expr {
	if pkg == nil || expr == nil || depth > maxWrapperDepth {
		return nil
	}
	expr = unparen(expr)
	if unary, ok := expr.(*ast.UnaryExpr); ok && unary.Op == token.AND {
		expr = unparen(unary.X)
	}
	if sel, ok := expr.(*ast.SelectorExpr); ok && p.chiWrapFieldSel(pkg, sel) {
		return p.chiWrapMuxExpr(pkg, sel.X, seen, depth+1)
	}
	if p.chiWrapOf(p.typeOf(pkg, expr)) == nil {
		if isChiRouter(p.typeOf(pkg, expr)) {
			return expr
		}
		return nil
	}
	switch e := expr.(type) {
	case *ast.CompositeLit:
		return p.chiWrapLitMux(pkg, e)
	case *ast.Ident, *ast.SelectorExpr:
		obj := p.objectOf(pkg, expr)
		if obj != nil {
			if seen[obj] {
				return nil
			}
			seen[obj] = true
		}
		init, initPkg := p.chiHandlerInitExpr(pkg, expr)
		if init != nil {
			if initPkg == nil {
				initPkg = pkg
			}
			return p.chiWrapMuxExpr(initPkg, init, seen, depth+1)
		}
	case *ast.CallExpr:
		fn := p.calleeFunc(pkg, e)
		if fn == nil {
			return nil
		}
		pkg2, decl := p.findFuncDecl(fn)
		if decl == nil || decl.Body == nil {
			return nil
		}
		if pkg2 == nil {
			pkg2 = pkg
		}
		var found ast.Expr
		ast.Inspect(decl.Body, func(n ast.Node) bool {
			if found != nil {
				return false
			}
			ret, ok := n.(*ast.ReturnStmt)
			if !ok {
				return true
			}
			for _, r := range ret.Results {
				if mux := p.chiWrapMuxExpr(pkg2, r, seen, depth+1); mux != nil {
					found = mux
					return false
				}
			}
			return true
		})
		return found
	}
	return nil
}

func (p *Program) chiWrapLitMux(pkg *packages.Package, lit *ast.CompositeLit) ast.Expr {
	if lit == nil {
		return nil
	}
	t := p.typeOf(pkg, lit)
	if t == nil && lit.Type != nil {
		t = p.typeOf(pkg, lit.Type)
	}
	w := p.chiWrapOf(t)
	if w == nil || w.field == nil {
		return nil
	}
	for _, elt := range lit.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		id, ok := kv.Key.(*ast.Ident)
		if ok && id.Name == w.field.Name() {
			return kv.Value
		}
	}
	st := structOf(t)
	if st == nil {
		return nil
	}
	for i, elt := range lit.Elts {
		if _, ok := elt.(*ast.KeyValueExpr); ok {
			return nil
		}
		if i < st.NumFields() && st.Field(i) == w.field {
			return elt
		}
	}
	return nil
}
