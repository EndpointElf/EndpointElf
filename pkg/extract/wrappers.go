package extract

import (
	"fmt"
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
	obj  types.Object // *types.Func or local *types.Var assigned a FuncLit
	pkg  *packages.Package
	file *ast.File
	decl *ast.FuncDecl
	lit  *ast.FuncLit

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
	pathParts      []ast.Expr // gorilla chain Path/Handle segments, inner-first
	handlerExpr    ast.Expr
	muxExpr        ast.Expr
	methodExpr     ast.Expr // chi Method/MethodFunc first arg
	chiName        string
	fixedMethods   []string
	useCallMethods bool
	handlers       []ast.Expr // gin: all handlers; last is the endpoint
}

type wrapperNested struct {
	call   *ast.CallExpr
	callee *routeWrapper
}

// wrapperHit is one resolved registration produced from a wrapper call site.
type wrapperHit struct {
	pkg            *packages.Package
	handlerPkg     *packages.Package
	file           *ast.File
	call           *ast.CallExpr
	kind           objKind
	muxKey         string
	recv           ast.Expr
	pattern        string
	methods        []string
	handler        ast.Expr
	chiName        string
	mountChild     string
	mountStrip     string
	handlers       []ast.Expr
	childRouterIDs []string
}

func (h wrapperHit) inspectPkg() *packages.Package {
	if h.handlerPkg != nil {
		return h.handlerPkg
	}
	return h.pkg
}

type wrapperBind struct {
	env        map[string]string
	ginEnv     map[string]string // gin-only approximated paths; not used by other engines
	muxEnv     map[string]ast.Expr
	handlerEnv map[types.Object]ast.Expr
	methods    []string
	strByObj   map[types.Object]string
	muxByObj   map[types.Object]ast.Expr
}

const maxWrapperDepth = 8
const maxMethodListDepth = 32

func (p *Program) ensureWrappers() {
	if p.wrappers != nil {
		return
	}
	p.wrappers = make(map[types.Object]*routeWrapper)
	p.wrapperDecl = make(map[*ast.FuncDecl]*routeWrapper)
	p.wrapperLit = make(map[*ast.FuncLit]*routeWrapper)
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
	if pkg == nil {
		return nil
	}
	file := p.fileContaining(pkg, pos)
	if file == nil {
		return nil
	}
	if p.wrapperLit != nil {
		for _, lit := range enclosingFuncLits(file, pos) {
			if w := p.wrapperLit[lit]; w != nil {
				return w
			}
		}
	}
	if p.wrapperDecl == nil {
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

func enclosingFuncLit(file *ast.File, pos token.Pos) *ast.FuncLit {
	lits := enclosingFuncLits(file, pos)
	if len(lits) == 0 {
		return nil
	}
	return lits[0]
}

// enclosingFuncLits returns function literals containing pos, innermost first.
func enclosingFuncLits(file *ast.File, pos token.Pos) []*ast.FuncLit {
	var all []*ast.FuncLit
	if file == nil || !pos.IsValid() {
		return nil
	}
	ast.Inspect(file, func(n ast.Node) bool {
		lit, ok := n.(*ast.FuncLit)
		if !ok {
			return true
		}
		if lit.Pos() <= pos && pos <= lit.End() {
			all = append(all, lit)
		}
		return true
	})
	for i, j := 0, len(all)-1; i < j; i, j = i+1, j-1 {
		all[i], all[j] = all[j], all[i]
	}
	return all
}

// inspectWrapperBody walks a wrapper body, including immediately invoked
// function literals. Nested function literals that are themselves route
// wrappers are skipped so those registrations are not attributed twice.
func (p *Program) inspectWrapperBody(w *routeWrapper, fn func(ast.Node) bool) {
	if w == nil {
		return
	}
	body := w.body()
	if body == nil {
		return
	}
	ast.Inspect(body, func(n ast.Node) bool {
		if lit, ok := n.(*ast.FuncLit); ok {
			if inner := p.wrapperLit[lit]; inner != nil && inner != w {
				return false
			}
		}
		return fn(n)
	})
}

func (w *routeWrapper) body() *ast.BlockStmt {
	if w == nil {
		return nil
	}
	if w.lit != nil {
		return w.lit.Body
	}
	if w.decl != nil {
		return w.decl.Body
	}
	return nil
}

func (w *routeWrapper) signature() *types.Signature {
	if w == nil {
		return nil
	}
	if w.fn != nil {
		sig, _ := w.fn.Type().(*types.Signature)
		return sig
	}
	if w.obj != nil {
		sig, _ := w.obj.Type().Underlying().(*types.Signature)
		return sig
	}
	return nil
}

type wrapperPending struct {
	pkg  *packages.Package
	file *ast.File
	decl *ast.FuncDecl
	lit  *ast.FuncLit
	fn   *types.Func
	obj  types.Object
}

func (item wrapperPending) key() types.Object {
	if item.fn != nil {
		return item.fn
	}
	return item.obj
}

func (p *Program) findRouteWrappers() {
	var named []wrapperPending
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
				named = append(named, wrapperPending{pkg: pkg, file: file, decl: fd, fn: fn, obj: fn})
			}
		}
	}
	lits := p.localClosurePendings()
	// Local closures first so named helpers can skip those FuncLits and
	// still see immediately invoked literals that are not wrappers.
	for _, item := range lits {
		w := p.inspectPendingWrapper(item)
		if w == nil || len(w.regs) == 0 {
			continue
		}
		p.storeWrapper(item, w)
	}
	for _, item := range named {
		w := p.inspectPendingWrapper(item)
		if w == nil || len(w.regs) == 0 {
			continue
		}
		p.storeWrapper(item, w)
	}
	for _, w := range p.wrappers {
		p.dropRegsInsideOtherWrappers(w)
	}
	fns := append(append([]wrapperPending{}, named...), lits...)

	for {
		changed := false
		for _, item := range fns {
			key := item.key()
			if key == nil || p.wrappers[key] != nil {
				continue
			}
			w := p.inspectPendingNested(item)
			if w == nil || len(w.nested) == 0 {
				continue
			}
			p.storeWrapper(item, w)
			changed = true
		}
		if !changed {
			break
		}
	}

	// Fill nested calls on wrappers discovered in the first pass.
	// Include constant-path calls such as inner(mux, "/health", h) so they
	// expand at the outer wrapper's call sites. Uncalled wrappers never
	// reach expandWrapper, so they cannot invent routes.
	for _, w := range p.wrappers {
		body := w.body()
		if body == nil {
			continue
		}
		p.inspectWrapperBody(w, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			callee := p.calleeWrapper(w.pkg, call)
			if callee == nil {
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

func (p *Program) dropRegsInsideOtherWrappers(w *routeWrapper) {
	if w == nil || len(w.regs) == 0 {
		return
	}
	keep := w.regs[:0]
	for _, reg := range w.regs {
		if reg.call != nil {
			if owner := p.wrapperAt(w.pkg, reg.call.Pos()); owner != nil && owner != w {
				continue
			}
		}
		keep = append(keep, reg)
	}
	w.regs = keep
}

func (p *Program) storeWrapper(item wrapperPending, w *routeWrapper) {
	if w == nil {
		return
	}
	if key := item.key(); key != nil {
		p.wrappers[key] = w
	}
	if item.decl != nil {
		p.wrapperDecl[item.decl] = w
	}
	if item.lit != nil {
		p.wrapperLit[item.lit] = w
	}
}

func (p *Program) localClosurePendings() []wrapperPending {
	var out []wrapperPending
	seen := map[types.Object]bool{}
	for _, pkg := range p.userPackages() {
		if pkg == nil || pkg.TypesInfo == nil {
			continue
		}
		for _, file := range pkg.Syntax {
			ast.Inspect(file, func(n ast.Node) bool {
				var ids []*ast.Ident
				if stmt, ok := n.(*ast.AssignStmt); ok {
					for _, lhs := range stmt.Lhs {
						id, ok := unparen(lhs).(*ast.Ident)
						if !ok {
							continue
						}
						ids = append(ids, id)
					}
				} else if spec, ok := n.(*ast.ValueSpec); ok {
					ids = spec.Names
				} else {
					return true
				}
				for _, id := range ids {
					obj := pkg.TypesInfo.Defs[id]
					if obj == nil {
						obj = pkg.TypesInfo.Uses[id]
					}
					if obj == nil || seen[obj] {
						continue
					}
					if _, isVar := obj.(*types.Var); !isVar {
						continue
					}
					lit := p.singleFuncLitInit(obj)
					if lit == nil || lit.Body == nil {
						continue
					}
					seen[obj] = true
					out = append(out, wrapperPending{pkg: pkg, file: file, lit: lit, obj: obj})
				}
				return true
			})
		}
	}
	return out
}

func (p *Program) singleFuncLitInit(obj types.Object) *ast.FuncLit {
	if obj == nil || p.varInits == nil {
		return nil
	}
	inits := p.varInits[obj]
	if len(inits) == 0 {
		return nil
	}
	var lit *ast.FuncLit
	for _, in := range inits {
		fl, ok := unparen(in.expr).(*ast.FuncLit)
		if !ok {
			return nil
		}
		if lit != nil && lit != fl {
			return nil
		}
		lit = fl
	}
	return lit
}

func (p *Program) inspectPendingWrapper(item wrapperPending) *routeWrapper {
	w := p.newPendingWrapper(item)
	if w == nil {
		return nil
	}
	p.scanWrapperRegs(w)
	if len(w.regs) == 0 {
		return nil
	}
	p.classifyMethodsParam(w)
	return w
}

func (p *Program) inspectPendingNested(item wrapperPending) *routeWrapper {
	w := p.newPendingWrapper(item)
	if w == nil {
		return nil
	}
	p.scanNestedWrappers(w)
	if len(w.nested) == 0 {
		return nil
	}
	p.classifyMethodsParam(w)
	return w
}

func (p *Program) newPendingWrapper(item wrapperPending) *routeWrapper {
	if item.lit != nil {
		return p.newLitRouteWrapper(item.pkg, item.file, item.obj, item.lit)
	}
	return p.newRouteWrapper(item.pkg, item.file, item.decl, item.fn)
}

func (p *Program) scanWrapperRegs(w *routeWrapper) {
	if w == nil {
		return
	}
	pkg := w.pkg
	inner := map[*ast.CallExpr]bool{}
	p.inspectWrapperBody(w, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		if p.isMuxChainMethod(pkg, call) {
			if recv := recvCallExpr(call); recv != nil {
				inner[recv] = true
			}
		}
		return true
	})
	p.inspectWrapperBody(w, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		var (
			reg   wrapperReg
			okreg bool
		)
		if p.isMuxChainMethod(pkg, call) {
			if inner[call] {
				return true
			}
			reg, okreg = p.wrapperGorillaReg(pkg, call)
		} else {
			reg, okreg = p.wrapperRegistration(pkg, call)
		}
		if !okreg {
			return true
		}
		if !p.regUsesPathParam(pkg, w, &reg) {
			return true
		}
		p.fillRegMethods(pkg, w, &reg)
		w.regs = append(w.regs, reg)
		p.markPathParams(pkg, w, reg.pathExpr)
		for _, part := range reg.pathParts {
			p.markPathParams(pkg, w, part)
		}
		return true
	})
}

func (p *Program) regUsesPathParam(pkg *packages.Package, w *routeWrapper, reg *wrapperReg) bool {
	if p.exprUsesObjects(pkg, reg.pathExpr, w.stringParams) {
		return true
	}
	for _, part := range reg.pathParts {
		if p.exprUsesObjects(pkg, part, w.stringParams) {
			return true
		}
	}
	return false
}

func (p *Program) scanNestedWrappers(w *routeWrapper) {
	if w == nil {
		return
	}
	pkg := w.pkg
	p.inspectWrapperBody(w, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		callee := p.calleeWrapper(pkg, call)
		if callee == nil {
			return true
		}
		if !p.callPassesPathParam(pkg, call, callee, w.stringParams) && !p.calleeCapturesParams(pkg, callee, w) {
			return true
		}
		w.nested = append(w.nested, wrapperNested{call: call, callee: callee})
		p.markCallPathParams(pkg, w, call, callee)
		p.markCapturedParams(pkg, w, callee)
		return true
	})
}

func (p *Program) calleeCapturesParams(pkg *packages.Package, callee, w *routeWrapper) bool {
	if callee == nil || w == nil {
		return false
	}
	objs := map[types.Object]bool{}
	for obj := range w.stringParams {
		objs[obj] = true
	}
	for _, v := range w.params {
		if isMuxLikeType(v.Type()) {
			objs[v] = true
		}
	}
	return p.nodeUsesObjects(pkg, callee.body(), objs)
}

func (p *Program) markCapturedParams(pkg *packages.Package, w, callee *routeWrapper) {
	if w == nil || callee == nil {
		return
	}
	body := callee.body()
	for obj := range w.stringParams {
		if p.nodeUsesObjects(pkg, body, map[types.Object]bool{obj: true}) {
			w.pathParams[obj] = true
		}
	}
}

func (p *Program) nodeUsesObjects(pkg *packages.Package, n ast.Node, objs map[types.Object]bool) bool {
	if n == nil || pkg == nil || pkg.TypesInfo == nil || len(objs) == 0 {
		return false
	}
	found := false
	ast.Inspect(n, func(x ast.Node) bool {
		id, ok := x.(*ast.Ident)
		if !ok {
			return true
		}
		obj := pkg.TypesInfo.Uses[id]
		if obj == nil {
			obj = pkg.TypesInfo.ObjectOf(id)
		}
		if objs[obj] {
			found = true
			return false
		}
		return true
	})
	return found
}

func (p *Program) newRouteWrapper(pkg *packages.Package, file *ast.File, decl *ast.FuncDecl, fn *types.Func) *routeWrapper {
	if fn == nil {
		return nil
	}
	sig, ok := fn.Type().(*types.Signature)
	if !ok {
		return nil
	}
	w := p.newRouteWrapperFromSig(pkg, file, sig)
	if w == nil {
		return nil
	}
	w.fn = fn
	w.obj = fn
	w.decl = decl
	return w
}

func (p *Program) newLitRouteWrapper(pkg *packages.Package, file *ast.File, obj types.Object, lit *ast.FuncLit) *routeWrapper {
	if obj == nil || lit == nil || lit.Body == nil {
		return nil
	}
	sig := p.funcLitSignature(pkg, lit)
	if sig == nil {
		if t := obj.Type(); t != nil {
			sig, _ = t.Underlying().(*types.Signature)
		}
	}
	if sig == nil {
		return nil
	}
	w := p.newRouteWrapperFromSig(pkg, file, sig)
	if w == nil {
		return nil
	}
	w.obj = obj
	w.lit = lit
	return w
}

func (p *Program) funcLitSignature(pkg *packages.Package, lit *ast.FuncLit) *types.Signature {
	if pkg == nil || pkg.TypesInfo == nil || lit == nil {
		return nil
	}
	var base *types.Signature
	if tv, ok := pkg.TypesInfo.Types[lit]; ok && tv.Type != nil {
		base, _ = tv.Type.Underlying().(*types.Signature)
	}
	params := p.varsFromNamedFields(pkg, lit.Type)
	if len(params) == 0 {
		return base
	}
	var results *types.Tuple
	variadic := false
	if base != nil {
		results = base.Results()
		variadic = base.Variadic()
	} else if lit.Type != nil && lit.Type.Params != nil && len(lit.Type.Params.List) > 0 {
		if _, ok := lit.Type.Params.List[len(lit.Type.Params.List)-1].Type.(*ast.Ellipsis); ok {
			variadic = true
		}
	}
	return types.NewSignatureType(nil, nil, nil, types.NewTuple(params...), results, variadic)
}

// varsFromNamedFields returns the *types.Var objects for a function literal's
// own parameter names. Variable types such as func(string) or a named function
// type have anonymous parameters; the literal's Defs still name them.
func (p *Program) varsFromNamedFields(pkg *packages.Package, ft *ast.FuncType) []*types.Var {
	if pkg == nil || pkg.TypesInfo == nil || ft == nil || ft.Params == nil {
		return nil
	}
	want := ft.Params.NumFields()
	if want == 0 {
		return nil
	}
	var out []*types.Var
	for _, field := range ft.Params.List {
		if len(field.Names) == 0 {
			return nil
		}
		for _, name := range field.Names {
			obj := pkg.TypesInfo.Defs[name]
			v, ok := obj.(*types.Var)
			if !ok {
				return nil
			}
			out = append(out, v)
		}
	}
	if len(out) != want {
		return nil
	}
	return out
}

func (p *Program) newRouteWrapperFromSig(pkg *packages.Package, file *ast.File, sig *types.Signature) *routeWrapper {
	if sig == nil {
		return nil
	}
	w := &routeWrapper{
		pkg:           pkg,
		file:          file,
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
	if w.methodsParam >= 0 && w.methodsParam < len(w.params) {
		obj := w.params[w.methodsParam]
		if w.pathParams[obj] {
			// The []string / ...string value is used as the path, not methods.
			w.methodsParam = -1
		}
	}
	if w.methodsParam >= 0 && w.methodsParam < len(w.params) {
		obj := w.params[w.methodsParam]
		if !p.wrapperParamUsed(w, obj) {
			w.methodsParam = -1
		}
	}
}

func (p *Program) wrapperParamUsed(w *routeWrapper, obj types.Object) bool {
	if w == nil || obj == nil || w.pkg == nil || w.pkg.TypesInfo == nil {
		return false
	}
	body := w.body()
	if body == nil {
		return false
	}
	used := false
	p.inspectWrapperBody(w, func(n ast.Node) bool {
		id, ok := n.(*ast.Ident)
		if !ok {
			return true
		}
		if w.pkg.TypesInfo.Uses[id] == obj || w.pkg.TypesInfo.ObjectOf(id) == obj {
			if w.pkg.TypesInfo.Defs[id] == obj {
				return true
			}
			used = true
			return false
		}
		return true
	})
	return used
}

func (w *routeWrapper) paramIndex(obj types.Object) int {
	if w == nil || obj == nil {
		return -1
	}
	for i, v := range w.params {
		if v == obj {
			return i
		}
	}
	return -1
}

func (p *Program) markPathParams(pkg *packages.Package, w *routeWrapper, expr ast.Expr) {
	if expr == nil || w == nil {
		return
	}
	for obj := range w.stringParams {
		if p.exprUsesObjects(pkg, expr, map[types.Object]bool{obj: true}) {
			w.pathParams[obj] = true
		}
	}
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
	if p.isGinRegistration(pkg, call) {
		return p.wrapperGinReg(pkg, call, sc)
	}
	return wrapperReg{}, false
}

func (p *Program) wrapperGinReg(pkg *packages.Package, call *ast.CallExpr, sc staticCall) (wrapperReg, bool) {
	reg := wrapperReg{call: call, muxExpr: sc.RecvExpr, kind: kindGin}
	name := sc.Name
	if name == "GET" || name == "POST" || name == "PUT" || name == "PATCH" || name == "DELETE" || name == "HEAD" || name == "OPTIONS" || name == "Any" {
		if len(sc.Args) < 1 {
			return wrapperReg{}, false
		}
		reg.pathExpr = sc.Args[0]
		reg.handlerExpr, reg.handlers = ginEndpointHandlers(sc.Args, 1)
		if name == "Any" {
			reg.fixedMethods = append([]string(nil), ginAnyMethods...)
		} else {
			reg.fixedMethods = []string{name}
		}
		return reg, true
	}
	if name == "Handle" {
		if len(sc.Args) < 2 {
			return wrapperReg{}, false
		}
		reg.methodExpr = sc.Args[0]
		reg.pathExpr = sc.Args[1]
		reg.handlerExpr, reg.handlers = ginEndpointHandlers(sc.Args, 2)
		if m, ok := p.methodValue(pkg, sc.Args[0]); ok {
			reg.fixedMethods = []string{m}
		} else {
			reg.useCallMethods = true
		}
		return reg, true
	}
	if name == "Match" {
		if len(sc.Args) < 2 {
			return wrapperReg{}, false
		}
		reg.pathExpr = sc.Args[1]
		reg.handlerExpr, reg.handlers = ginEndpointHandlers(sc.Args, 2)
		ms := p.ginMatchMethods(pkg, sc.Args[0])
		if len(ms) > 0 {
			reg.fixedMethods = ms
		} else {
			reg.useCallMethods = true
		}
		return reg, true
	}
	return wrapperReg{}, false
}

func ginEndpointHandlers(args []ast.Expr, start int) (ast.Expr, []ast.Expr) {
	if start >= len(args) {
		return nil, nil
	}
	hs := append([]ast.Expr(nil), args[start:]...)
	return hs[len(hs)-1], hs
}

func (p *Program) wrapperGorillaReg(pkg *packages.Package, call *ast.CallExpr) (wrapperReg, bool) {
	if !p.isMuxChainMethod(pkg, call) || !p.chainHasHandler(pkg, call) {
		return wrapperReg{}, false
	}
	reg := wrapperReg{call: call, kind: kindRouter}
	var pathParts []ast.Expr
	for c := call; c != nil; c = recvCallExpr(c) {
		sc := p.resolveCall(pkg, c)
		switch sc.Name {
		case "Path", "PathPrefix":
			if len(sc.Args) > 0 {
				pathParts = append([]ast.Expr{sc.Args[0]}, pathParts...)
			}
		case "Handle", "HandleFunc":
			if len(sc.Args) >= 2 {
				pathParts = append([]ast.Expr{sc.Args[0]}, pathParts...)
				if reg.handlerExpr == nil {
					reg.handlerExpr = sc.Args[1]
				}
			} else if len(sc.Args) == 1 && reg.handlerExpr == nil {
				reg.handlerExpr = sc.Args[0]
			}
		case "Handler", "HandlerFunc":
			if len(sc.Args) >= 1 && reg.handlerExpr == nil {
				reg.handlerExpr = sc.Args[0]
			}
		case "Methods":
			for _, a := range sc.Args {
				if m, ok := p.methodValue(pkg, a); ok && isHTTPMethod(m) {
					reg.fixedMethods = append(reg.fixedMethods, m)
				} else {
					reg.useCallMethods = true
				}
			}
		}
	}
	if reg.handlerExpr == nil || len(pathParts) == 0 {
		return wrapperReg{}, false
	}
	reg.pathParts = pathParts
	reg.pathExpr = pathParts[0]
	reg.muxExpr = p.muxChainRoot(pkg, call)
	return reg, true
}

func (p *Program) fillRegMethods(pkg *packages.Package, w *routeWrapper, reg *wrapperReg) {
	body := w.body()
	if reg.kind != kindRouter || body == nil {
		return
	}
	p.inspectWrapperBody(w, func(n ast.Node) bool {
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
			if obj := p.objectOf(pkg, a); obj != nil {
				if i := w.paramIndex(obj); i >= 0 && isStringSlice(w.params[i].Type()) {
					w.methodsParam = i
					reg.useCallMethods = true
					continue
				}
			}
			ast.Inspect(a, func(n ast.Node) bool {
				id, ok := n.(*ast.Ident)
				if !ok {
					return true
				}
				obj := pkg.TypesInfo.ObjectOf(id)
				if i := w.paramIndex(obj); i >= 0 && isStringSlice(w.params[i].Type()) {
					w.methodsParam = i
					reg.useCallMethods = true
				}
				return true
			})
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

func (p *Program) calleeWrapper(pkg *packages.Package, call *ast.CallExpr) *routeWrapper {
	if p.wrappers == nil || call == nil {
		return nil
	}
	fn := p.calleeFunc(pkg, call)
	if w := p.wrappers[fn]; w != nil {
		return w
	}
	obj := p.objectOf(pkg, unparen(call.Fun))
	if obj == nil {
		return nil
	}
	return p.wrappers[obj]
}

func (p *Program) exprUsesObjects(pkg *packages.Package, expr ast.Expr, objs map[types.Object]bool) bool {
	return p.exprUsesObjectsVisited(pkg, expr, objs, map[ast.Node]bool{}, 0)
}

func (p *Program) exprRefersToObject(pkg *packages.Package, expr ast.Expr, obj types.Object) bool {
	if expr == nil || pkg == nil || pkg.TypesInfo == nil || obj == nil {
		return false
	}
	found := false
	ast.Inspect(expr, func(n ast.Node) bool {
		id, ok := n.(*ast.Ident)
		if !ok {
			return true
		}
		o := pkg.TypesInfo.Uses[id]
		if o == nil {
			o = pkg.TypesInfo.ObjectOf(id)
		}
		if o == obj {
			found = true
			return false
		}
		return true
	})
	return found
}

func (p *Program) exprUsesObjectsVisited(pkg *packages.Package, expr ast.Expr, objs map[types.Object]bool, visiting map[ast.Node]bool, depth int) bool {
	if expr == nil || pkg == nil || pkg.TypesInfo == nil || len(objs) == 0 || depth > maxMethodListDepth {
		return false
	}
	found := false
	ast.Inspect(expr, func(n ast.Node) bool {
		id, ok := n.(*ast.Ident)
		if !ok {
			return true
		}
		obj := pkg.TypesInfo.ObjectOf(id)
		if obj == nil {
			return true
		}
		if objs[obj] {
			found = true
			return false
		}
		rhs, ok := p.varInitAt(obj, id.Pos())
		if !ok {
			return true
		}
		initPkg := pkg
		if op := p.pkgOf(obj); op != nil {
			initPkg = op
		}
		if visiting[rhs] {
			prev, ok := p.varInitAtExcluding(obj, id.Pos(), rhs)
			if !ok {
				return true
			}
			if p.exprUsesObjectsVisited(initPkg, prev, objs, visiting, depth+1) {
				found = true
				return false
			}
			return true
		}
		visiting[rhs] = true
		uses := p.exprUsesObjectsVisited(initPkg, rhs, objs, visiting, depth+1)
		delete(visiting, rhs)
		if uses {
			found = true
			return false
		}
		return true
	})
	return found
}

// varInitSkippingSelfRef returns the latest initializer of obj before at that
// is not a self-reference (RHS uses obj, e.g. x = f(x)). Self-referential
// assignments are skipped so earlier captures remain visible.
func (p *Program) varInitSkippingSelfRef(pkg *packages.Package, obj types.Object, at token.Pos, depth int) (ast.Expr, *packages.Package, bool) {
	skip := map[ast.Expr]bool{}
	for depth <= maxMethodListDepth {
		rhs, ok := p.varInitAtSkipping(obj, at, skip)
		if !ok {
			return nil, pkg, false
		}
		initPkg := pkg
		if op := p.pkgOf(obj); op != nil {
			initPkg = op
		}
		if !p.exprRefersToObject(initPkg, rhs, obj) {
			return rhs, initPkg, true
		}
		skip[rhs] = true
		depth++
	}
	return nil, pkg, false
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
				w := p.calleeWrapper(pkg, call)
				if w == nil {
					return true
				}
				if p.wrapperAt(pkg, call.Pos()) != nil {
					return true
				}
				bind := p.bindWrapperCall(pkg, file, call, w, wrapperBind{
					env:        localEnvAround(pkg, file, call.Pos()),
					muxEnv:     map[string]ast.Expr{},
					handlerEnv: map[types.Object]ast.Expr{},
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
		ginEnv:     map[string]string{},
		muxEnv:     map[string]ast.Expr{},
		handlerEnv: map[types.Object]ast.Expr{},
		strByObj:   map[types.Object]string{},
		muxByObj:   map[types.Object]ast.Expr{},
	}
	env := parent.env
	if env == nil {
		env = localEnvAround(pkg, file, call.Pos())
	}

	sc := p.resolveCall(pkg, call)
	if w.recvIsMux && w.recvName != "" && sc.RecvExpr != nil {
		out.muxEnv[w.recvName] = p.substMuxExpr(pkg, sc.RecvExpr, parent)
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
		if i < len(w.params) && isMuxLikeType(w.params[i].Type()) {
			expr := p.substMuxExpr(pkg, arg, parent)
			out.muxEnv[name] = expr
			out.muxByObj[w.params[i]] = expr
			continue
		}
		if i == w.muxParam {
			expr := p.substMuxExpr(pkg, arg, parent)
			out.muxEnv[name] = expr
			if i < len(w.params) {
				out.muxByObj[w.params[i]] = expr
			}
			continue
		}
		if w.handlerParams[i] {
			out.handlerEnv[w.params[i]] = p.substHandlerArg(pkg, arg, parent)
			continue
		}
		if i == w.methodsParam {
			out.methods = p.evalMethodsArg(pkg, call, i, w, env)
			continue
		}
		s, ok := p.stringValueEnv(pkg, arg, env)
		if ok {
			out.env[name] = s
			if i < len(w.params) {
				out.strByObj[w.params[i]] = s
			}
			continue
		}
		if p.ginWrapperPathParam(w, i) {
			if gs, gok := p.evalGinPath(pkg, arg, env); gok {
				out.ginEnv[name] = gs
				continue
			}
		}
		if parent.handlerEnv != nil {
			if subst := p.substHandlerArg(pkg, arg, parent); subst != arg {
				if i < len(w.params) {
					out.handlerEnv[w.params[i]] = subst
				}
			}
		}
	}
	if w.methodsParam >= 0 && w.methodsParam < len(call.Args) && len(out.methods) == 0 {
		out.methods = p.evalMethodsArg(pkg, call, w.methodsParam, w, env)
	}
	if len(out.methods) == 0 && len(parent.methods) > 0 {
		out.methods = append([]string(nil), parent.methods...)
	}
	p.inheritCapturedBind(&out, w, parent)
	return out
}

func (p *Program) inheritCapturedBind(out *wrapperBind, w *routeWrapper, parent wrapperBind) {
	if out == nil || w == nil || w.lit == nil {
		return
	}
	for obj := range p.funcLitCapturedObjs(w) {
		if s, ok := parent.strByObj[obj]; ok {
			if _, exists := out.strByObj[obj]; !exists {
				out.strByObj[obj] = s
				if name := obj.Name(); name != "" && name != "_" {
					if _, ok := out.env[name]; !ok {
						out.env[name] = s
					}
				}
			}
		}
		if name := obj.Name(); name != "" && name != "_" {
			if s, ok := parent.ginEnv[name]; ok {
				if out.ginEnv == nil {
					out.ginEnv = map[string]string{}
				}
				if _, exists := out.ginEnv[name]; !exists {
					out.ginEnv[name] = s
				}
			}
		}
		if e, ok := parent.muxByObj[obj]; ok && e != nil {
			if _, exists := out.muxByObj[obj]; !exists {
				out.muxByObj[obj] = e
				if name := obj.Name(); name != "" && name != "_" {
					if _, ok := out.muxEnv[name]; !ok {
						out.muxEnv[name] = e
					}
				}
			}
		}
		if e, ok := parent.handlerEnv[obj]; ok && e != nil {
			if _, exists := out.handlerEnv[obj]; !exists {
				out.handlerEnv[obj] = e
			}
		}
	}
}

func (p *Program) funcLitCapturedObjs(w *routeWrapper) map[types.Object]bool {
	out := map[types.Object]bool{}
	if w == nil || w.lit == nil || w.pkg == nil || w.pkg.TypesInfo == nil {
		return out
	}
	own := map[types.Object]bool{}
	for _, v := range w.params {
		own[v] = true
	}
	ast.Inspect(w.lit, func(n ast.Node) bool {
		id, ok := n.(*ast.Ident)
		if !ok {
			return true
		}
		obj := w.pkg.TypesInfo.Uses[id]
		if obj == nil || own[obj] {
			return true
		}
		if _, isVar := obj.(*types.Var); !isVar {
			return true
		}
		out[obj] = true
		return true
	})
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

func (p *Program) substMuxExpr(pkg *packages.Package, expr ast.Expr, bind wrapperBind) ast.Expr {
	if id, ok := unparen(expr).(*ast.Ident); ok && pkg != nil && pkg.TypesInfo != nil {
		obj := pkg.TypesInfo.Uses[id]
		if obj == nil {
			obj = p.objectOf(pkg, id)
		}
		if obj != nil {
			if next, ok := bind.muxByObj[obj]; ok && next != nil {
				return next
			}
			if _, isVar := obj.(*types.Var); isVar {
				return expr
			}
		}
	}
	return p.substExpr(expr, bind.muxEnv)
}

func (p *Program) substHandlerArg(pkg *packages.Package, arg ast.Expr, parent wrapperBind) ast.Expr {
	arg = unparen(arg)
	if id, ok := arg.(*ast.Ident); ok && parent.handlerEnv != nil && pkg != nil && pkg.TypesInfo != nil {
		obj := pkg.TypesInfo.Uses[id]
		if next, ok := parent.handlerEnv[obj]; ok && next != nil {
			return next
		}
	}
	if call, ok := arg.(*ast.CallExpr); ok {
		sc := p.resolveCall(pkg, call)
		if p.isNetHTTPHandlerFuncConversion(pkg, call) && len(sc.Args) >= 1 {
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
	if sig := w.signature(); sig != nil && sig.Variadic() && index == sig.Params().Len()-1 {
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
	return p.evalMethodListVisited(pkg, expr, env, map[ast.Node]bool{}, 0)
}

func (p *Program) evalMethodListVisited(pkg *packages.Package, expr ast.Expr, env map[string]string, visiting map[ast.Node]bool, depth int) []string {
	if depth > maxMethodListDepth {
		return nil
	}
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
			out = append(out, p.evalMethodListVisited(pkg, elt, env, visiting, depth+1)...)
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
		if visiting[rhs] {
			// Self-reference inside this assignment (methods = append(methods, ...)):
			// evaluate against the state before the assignment.
			prev, ok := p.varInitAtExcluding(obj, e.Pos(), rhs)
			if !ok {
				return nil
			}
			initPkg := pkg
			if op := p.pkgOf(obj); op != nil {
				initPkg = op
			}
			return p.evalMethodListVisited(initPkg, prev, nil, visiting, depth+1)
		}
		initPkg := pkg
		if op := p.pkgOf(obj); op != nil {
			initPkg = op
		}
		return p.evalMethodListVisited(initPkg, rhs, nil, visiting, depth+1)
	case *ast.CallExpr:
		if p.isBuiltinAppend(pkg, e) {
			if visiting[e] {
				return nil
			}
			visiting[e] = true
			var out []string
			for _, a := range e.Args {
				out = append(out, p.evalMethodListVisited(pkg, a, env, visiting, depth+1)...)
			}
			delete(visiting, e)
			return out
		}
		return p.evalMethodListFromFunc(pkg, e, env, visiting, depth)
	}
	return nil
}

func (p *Program) isBuiltinAppend(pkg *packages.Package, call *ast.CallExpr) bool {
	if pkg == nil || call == nil {
		return false
	}
	obj := p.objectOf(pkg, unparen(call.Fun))
	b, ok := obj.(*types.Builtin)
	return ok && b.Name() == "append"
}

func (p *Program) evalMethodListFromFunc(pkg *packages.Package, call *ast.CallExpr, env map[string]string, visiting map[ast.Node]bool, depth int) []string {
	fn := p.calleeFunc(pkg, call)
	if fn == nil {
		return nil
	}
	sig, ok := fn.Type().(*types.Signature)
	if !ok || sig.Results() == nil || sig.Results().Len() < 1 {
		return nil
	}
	if !isStringSlice(sig.Results().At(0).Type()) {
		return nil
	}
	pkg2, decl := p.findFuncDecl(fn)
	if decl == nil || decl.Body == nil {
		return nil
	}
	if pkg2 == nil {
		pkg2 = pkg
	}
	if visiting[decl.Body] {
		return nil
	}
	visiting[decl.Body] = true
	defer delete(visiting, decl.Body)
	var out []string
	forEachTopReturn(decl.Body, func(ret *ast.ReturnStmt) {
		if len(ret.Results) < 1 {
			return
		}
		out = append(out, p.evalMethodListVisited(pkg2, ret.Results[0], nil, visiting, depth+1)...)
	})
	return uniqueMethods(out)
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

func (p *Program) expandWrapper(w *routeWrapper, site wrapperHit, bind wrapperBind, visiting map[string]bool, depth int) []wrapperHit {
	if w == nil {
		return nil
	}
	if visiting == nil {
		visiting = map[string]bool{}
	}
	key := wrapperVisitKey(w, bind)
	if visiting[key] {
		return nil
	}
	var hits []wrapperHit
	if depth > maxWrapperDepth {
		p.warnWrapperDepth(site.call)
		for _, reg := range w.regs {
			hits = append(hits, p.expandReg(w, reg, site, bind)...)
		}
		return hits
	}
	visiting[key] = true
	defer delete(visiting, key)

	for _, reg := range w.regs {
		hits = append(hits, p.expandReg(w, reg, site, bind)...)
	}
	for _, nst := range w.nested {
		childBind := p.bindWrapperCall(w.pkg, w.file, nst.call, nst.callee, bind)
		hits = append(hits, p.expandWrapper(nst.callee, site, childBind, visiting, depth+1)...)
	}
	return hits
}

func wrapperVisitKey(w *routeWrapper, bind wrapperBind) string {
	if w == nil {
		return ""
	}
	var b strings.Builder
	if w.fn != nil {
		b.WriteString(w.fn.String())
	} else if w.lit != nil {
		b.WriteString("lit:")
		b.WriteString(fmt.Sprintf("%d", int(w.lit.Pos())))
	} else {
		return ""
	}
	for _, name := range w.paramNames {
		if s, ok := bind.env[name]; ok {
			b.WriteByte('|')
			b.WriteString(name)
			b.WriteByte('=')
			b.WriteString(s)
		}
	}
	return b.String()
}

func (p *Program) warnWrapperDepth(call *ast.CallExpr) {
	if call == nil {
		p.warnings = append(p.warnings, "warning: wrapper expansion depth exceeded")
		return
	}
	src := p.position(call.Pos())
	file := p.relFile(src.File)
	p.warnings = append(p.warnings, fmt.Sprintf("warning: wrapper expansion depth exceeded at %s:%d", file, src.Line))
}

func (p *Program) expandReg(w *routeWrapper, reg wrapperReg, site wrapperHit, bind wrapperBind) []wrapperHit {
	env := map[string]string{}
	for k, v := range localEnvAround(w.pkg, w.file, reg.call.Pos()) {
		env[k] = v
	}
	for k, v := range bind.env {
		env[k] = v
	}
	if reg.kind == kindGin {
		for k, v := range bind.ginEnv {
			env[k] = v
		}
	}
	pattern, ok := p.resolveRegPattern(w.pkg, reg, env)
	if !ok {
		p.ensureChiWraps()
		if w.fn != nil && p.chiWrapMeth[w.fn] != nil {
			return nil
		}
		pathArg := p.callSitePathArg(site, w)
		if pathArg == nil {
			pathArg = reg.pathExpr
		}
		p.warnUnresolvedPath(site.call.Pos(), pathArg)
		return nil
	}

	handler := p.handlerForReg(w.pkg, reg, bind)
	var handlers []ast.Expr
	for _, h := range reg.handlers {
		one := reg
		one.handlerExpr = h
		if subst := p.handlerForReg(w.pkg, one, bind); subst != nil {
			handlers = append(handlers, subst)
		}
	}
	if len(handlers) == 0 && handler != nil {
		handlers = []ast.Expr{handler}
	}
	if handler == nil && len(handlers) > 0 {
		handler = handlers[len(handlers)-1]
	}
	handlerPkg := w.pkg
	if p.exprFromHandlerEnv(handler, bind) {
		handlerPkg = site.pkg
	}
	mountChild, mountStrip := p.mountedServeMuxFromMuxEnv(w.pkg, site.pkg, handler, bind.muxEnv)
	if mountChild == "" {
		mountChild, mountStrip = p.mountedServeMux(handlerPkg, handler)
	}
	childRecv := p.substMuxExpr(w.pkg, reg.muxExpr, bind)
	recv, extraPrefix := p.boundMuxRecv(w.pkg, reg.muxExpr, bind, env)
	if recv == nil && w.recvIsMux && w.recvName != "" {
		recv = bind.muxEnv[w.recvName]
	}
	if recv == nil && w.muxParam >= 0 && w.muxParam < len(w.paramNames) {
		recv = bind.muxEnv[w.paramNames[w.muxParam]]
	}
	var childRouterIDs []string
	if childRecv != nil && recv != nil && childRecv != recv {
		seen := map[string]bool{}
		for _, ref := range p.routerRefsOf(w.pkg, childRecv) {
			if ref.routerID == "" || seen[ref.routerID] {
				continue
			}
			seen[ref.routerID] = true
			childRouterIDs = append(childRouterIDs, ref.routerID)
		}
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
	if extraPrefix != "" {
		if reg.kind == kindRouter || reg.kind == kindRoute {
			pattern = joinGorillaPaths(extraPrefix, pattern)
		} else if reg.kind == kindGin {
			pattern = joinGinPaths(extraPrefix, pattern)
		} else {
			pattern = joinPaths(extraPrefix, pattern)
		}
	}

	muxKey := ""
	if reg.kind == kindServeMux {
		muxKey = p.wrapperMuxKey(w.pkg, site.pkg, recv)
	}

	return []wrapperHit{{
		pkg:            site.pkg,
		handlerPkg:     handlerPkg,
		file:           site.file,
		call:           site.call,
		kind:           reg.kind,
		muxKey:         muxKey,
		recv:           recv,
		pattern:        pattern,
		methods:        methods,
		handler:        handler,
		chiName:        reg.chiName,
		handlers:       handlers,
		mountChild:     mountChild,
		mountStrip:     mountStrip,
		childRouterIDs: childRouterIDs,
	}}
}

func (p *Program) mountedServeMuxFromMuxEnv(wrapperPkg, sitePkg *packages.Package, expr ast.Expr, muxEnv map[string]ast.Expr) (string, string) {
	if expr == nil || len(muxEnv) == 0 {
		return "", ""
	}
	call, ok := unparen(expr).(*ast.CallExpr)
	if !ok {
		if id, ok := unparen(expr).(*ast.Ident); ok {
			if next, ok := muxEnv[id.Name]; ok && next != nil {
				return p.mountedServeMux(sitePkg, next)
			}
		}
		return "", ""
	}
	sc := p.resolveCall(wrapperPkg, call)
	strip := ""
	start := 0
	if sc.Name == "StripPrefix" && (sc.PkgPath == pkgNetHTTP || sc.PkgPath == "") && len(sc.Args) >= 2 {
		strip, _ = p.stringValue(wrapperPkg, sc.Args[0])
		start = 1
	}
	for i := start; i < len(call.Args); i++ {
		arg := call.Args[i]
		if id, ok := unparen(arg).(*ast.Ident); ok {
			if next, ok := muxEnv[id.Name]; ok && next != nil {
				key, inner := p.mountedServeMux(sitePkg, next)
				if key == "" {
					continue
				}
				if strip == "" {
					strip = inner
				} else if inner != "" {
					strip = joinPaths(strip, inner)
				}
				return key, strip
			}
		}
		key, inner := p.mountedServeMuxFromMuxEnv(wrapperPkg, sitePkg, arg, muxEnv)
		if key == "" {
			continue
		}
		if strip == "" {
			strip = inner
		} else if inner != "" {
			strip = joinPaths(strip, inner)
		}
		return key, strip
	}
	return "", ""
}

func (p *Program) resolveRegPattern(pkg *packages.Package, reg wrapperReg, env map[string]string) (string, bool) {
	evalPart := func(part ast.Expr) (string, bool) {
		if reg.kind == kindGin {
			return p.evalGinPath(pkg, part, env)
		}
		return p.stringValueEnv(pkg, part, env)
	}
	if len(reg.pathParts) > 0 {
		var pattern string
		for i, part := range reg.pathParts {
			s, ok := evalPart(part)
			if !ok {
				return "", false
			}
			if i == 0 {
				pattern = s
			} else if reg.kind == kindRouter || reg.kind == kindRoute {
				pattern = joinGorillaPaths(pattern, s)
			} else {
				pattern = joinPaths(pattern, s)
			}
		}
		return pattern, true
	}
	return evalPart(reg.pathExpr)
}

func (p *Program) exprFromHandlerEnv(handler ast.Expr, bind wrapperBind) bool {
	if handler == nil {
		return false
	}
	for _, e := range bind.handlerEnv {
		if e == handler {
			return true
		}
	}
	return false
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
	expr := p.followHandlerInit(pkg, reg.handlerExpr, map[types.Object]bool{}, 0)
	if subst := p.handlerParamIn(pkg, expr, bind.handlerEnv); subst != nil {
		return subst
	}
	if p.handlerDependsOnParams(pkg, expr, bind.handlerEnv, map[ast.Node]bool{}, 0) {
		if len(bind.handlerEnv) == 1 {
			for _, e := range bind.handlerEnv {
				if e != nil {
					return e
				}
			}
		}
	}
	if expr != nil {
		if subst := p.substHandlerArg(pkg, expr, bind); subst != nil {
			return subst
		}
	}
	return expr
}

func (p *Program) followHandlerInit(pkg *packages.Package, expr ast.Expr, visiting map[types.Object]bool, depth int) ast.Expr {
	if depth > maxMethodListDepth {
		return expr
	}
	expr = unparen(expr)
	id, ok := expr.(*ast.Ident)
	if !ok || pkg == nil || pkg.TypesInfo == nil {
		return expr
	}
	obj := pkg.TypesInfo.Uses[id]
	if obj == nil {
		obj = p.objectOf(pkg, id)
	}
	if obj == nil || visiting[obj] {
		return expr
	}
	visiting[obj] = true
	rhs, initPkg, ok := p.varInitSkippingSelfRef(pkg, obj, id.Pos(), depth)
	if !ok {
		return expr
	}
	return p.followHandlerInit(initPkg, rhs, visiting, depth+1)
}

func (p *Program) handlerParamIn(pkg *packages.Package, expr ast.Expr, handlerEnv map[types.Object]ast.Expr) ast.Expr {
	if expr == nil || len(handlerEnv) == 0 || pkg == nil || pkg.TypesInfo == nil {
		return nil
	}
	var found ast.Expr
	ast.Inspect(expr, func(n ast.Node) bool {
		id, ok := n.(*ast.Ident)
		if !ok {
			return true
		}
		obj := pkg.TypesInfo.Uses[id]
		if obj == nil {
			return true
		}
		if next, ok := handlerEnv[obj]; ok && next != nil {
			found = next
			return false
		}
		return true
	})
	return found
}

func (p *Program) handlerDependsOnParams(pkg *packages.Package, expr ast.Expr, handlerEnv map[types.Object]ast.Expr, visiting map[ast.Node]bool, depth int) bool {
	if expr == nil || len(handlerEnv) == 0 || pkg == nil || pkg.TypesInfo == nil || depth > maxMethodListDepth {
		return false
	}
	found := false
	ast.Inspect(expr, func(n ast.Node) bool {
		id, ok := n.(*ast.Ident)
		if !ok {
			return true
		}
		obj := pkg.TypesInfo.Uses[id]
		if obj == nil {
			obj = p.objectOf(pkg, id)
		}
		if obj == nil {
			return true
		}
		if handlerEnv[obj] != nil {
			found = true
			return false
		}
		rhs, ok := p.varInitAt(obj, id.Pos())
		if !ok {
			return true
		}
		initPkg := pkg
		if op := p.pkgOf(obj); op != nil {
			initPkg = op
		}
		if visiting[rhs] {
			prev, ok := p.varInitAtExcluding(obj, id.Pos(), rhs)
			if !ok {
				return true
			}
			if p.handlerDependsOnParams(initPkg, prev, handlerEnv, visiting, depth+1) {
				found = true
				return false
			}
			return true
		}
		visiting[rhs] = true
		dep := p.handlerDependsOnParams(initPkg, rhs, handlerEnv, visiting, depth+1)
		delete(visiting, rhs)
		if dep {
			found = true
			return false
		}
		return true
	})
	return found
}

func (p *Program) muxForReg(pkg *packages.Package, reg wrapperReg, bind wrapperBind) ast.Expr {
	if reg.muxExpr == nil {
		return nil
	}
	return p.substMuxExpr(pkg, reg.muxExpr, bind)
}

// boundMuxRecv resolves the router a registration uses under the active
// object-keyed wrapper binding. A local subrouter or gin Group created from a
// bound parameter (or captured parameter) keeps that call's prefix; a child
// local with the same name as a parent binding is followed by identity, not
// replaced by name.
func (p *Program) boundMuxRecv(pkg *packages.Package, expr ast.Expr, bind wrapperBind, env map[string]string) (ast.Expr, string) {
	base, extra, ok := p.boundMuxRecvVisited(pkg, expr, bind, env, map[types.Object]bool{}, 0)
	if !ok {
		return p.substMuxExpr(pkg, expr, bind), ""
	}
	return base, extra
}

func (p *Program) boundMuxRecvVisited(pkg *packages.Package, expr ast.Expr, bind wrapperBind, env map[string]string, visiting map[types.Object]bool, depth int) (ast.Expr, string, bool) {
	if expr == nil || depth > maxMethodListDepth {
		return nil, "", false
	}
	expr = unparen(expr)
	if id, ok := expr.(*ast.Ident); ok {
		var obj types.Object
		if pkg != nil && pkg.TypesInfo != nil {
			obj = pkg.TypesInfo.Uses[id]
			if obj == nil {
				obj = p.objectOf(pkg, id)
			}
		}
		if obj != nil {
			if next, ok := bind.muxByObj[obj]; ok && next != nil {
				return next, "", true
			}
			if _, isVar := obj.(*types.Var); isVar {
				if visiting[obj] {
					return nil, "", false
				}
				visiting[obj] = true
				init, ok := p.varInitAt(obj, id.Pos())
				if !ok {
					return nil, "", false
				}
				return p.boundMuxRecvVisited(pkg, init, bind, env, visiting, depth+1)
			}
		}
		return nil, "", false
	}
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return nil, "", false
	}
	sc := p.resolveCall(pkg, call)
	if sc.RecvExpr == nil {
		return nil, "", false
	}
	base, extra, bound := p.boundMuxRecvVisited(pkg, sc.RecvExpr, bind, env, visiting, depth+1)
	if !bound {
		return nil, "", false
	}
	switch sc.Name {
	case "Subrouter":
		return base, extra, true
	case "PathPrefix", "Path":
		if len(sc.Args) == 0 {
			return nil, "", false
		}
		seg, ok := p.stringValueEnv(pkg, sc.Args[0], env)
		if !ok {
			return nil, "", false
		}
		return base, joinGorillaPaths(extra, seg), true
	case "Group":
		if len(sc.Args) == 0 {
			return nil, "", false
		}
		seg, ok := p.evalGinPath(pkg, sc.Args[0], env)
		if !ok {
			return nil, "", false
		}
		return base, joinGinPaths(extra, seg), true
	case "Methods", "Name", "Host", "Schemes", "Headers", "HeadersRegexp",
		"Queries", "MatchFunc", "MatcherFunc", "BuildVarsFunc", "Use":
		return base, extra, true
	default:
		return nil, "", false
	}
}

func (p *Program) wrapperMuxKey(wrapperPkg, sitePkg *packages.Package, recv ast.Expr) string {
	if recv == nil {
		return defaultServeMuxKey
	}
	for _, pkg := range []*packages.Package{wrapperPkg, sitePkg} {
		if pkg != nil && p.isPkgName(pkg, recv, pkgNetHTTP) {
			return defaultServeMuxKey
		}
	}
	for _, pkg := range []*packages.Package{sitePkg, wrapperPkg} {
		if pkg == nil {
			continue
		}
		if key := p.serveMuxKey(pkg, recv); key != "" {
			return key
		}
		if st, ok := p.stateFromExpr(pkg, recv); ok && st.kind == kindServeMux && st.muxID != "" {
			return st.muxID
		}
	}
	return p.posKey(recv.Pos())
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

func (p *Program) wrapperStdlibLeavesAndMounts() ([]stdlibLeaf, []stdlibMount) {
	var leaves []stdlibLeaf
	var mounts []stdlibMount
	for _, hit := range p.wrapperHits() {
		if hit.kind != kindServeMux {
			continue
		}
		handler := hit.handler
		if handler == nil {
			continue
		}
		mux := hit.muxKey
		if mux == "" {
			mux = defaultServeMuxKey
		}
		pkg := hit.inspectPkg()
		child, strip := hit.mountChild, hit.mountStrip
		if child == "" {
			child, strip = p.mountedServeMux(pkg, handler)
		}
		if child != "" {
			mounts = append(mounts, stdlibMount{
				parent: mux,
				child:  child,
				prefix: stdlibMountPrefix(hit.pattern, strip),
				strip:  strip,
			})
			continue
		}
		pattern := hit.pattern
		if len(hit.methods) == 1 {
			if m, _ := parsePattern(pattern); m == "" && !strings.Contains(pattern, " ") {
				pattern = hit.methods[0] + " " + pattern
			}
		}
		leaves = append(leaves, stdlibLeaf{
			pkg:         pkg,
			file:        hit.file,
			call:        hit.call,
			mux:         mux,
			pattern:     pattern,
			handler:     handler,
			methods:     hit.methods,
			fromWrapper: true,
		})
	}
	return leaves, mounts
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

func (p *Program) wrapperGinRoutes(schemas map[string]*Schema) []Route {
	var routes []Route
	for _, hit := range p.wrapperHits() {
		if hit.kind != kindGin {
			continue
		}
		routes = append(routes, p.routesFromWrapperHit(hit, schemas, FrameworkGin, nil)...)
	}
	return routes
}

func (p *Program) routesFromWrapperHit(hit wrapperHit, schemas map[string]*Schema, framework string, byChild map[string][]chiMount) []Route {
	if hit.handler == nil {
		return nil
	}
	inspectPkg := hit.inspectPkg()
	info := p.inspectHandler(inspectPkg, hit.handler, schemas)
	summary := commentBefore(hit.file, hit.call.Pos(), p.fset)
	src := p.position(hit.call.Pos())

	methods := append([]string(nil), hit.methods...)
	if len(methods) == 0 {
		if framework == FrameworkChi {
			switch hit.chiName {
			case "Method", "MethodFunc":
				return nil
			default:
				if len(info.methods) > 0 {
					methods = info.methods
				} else {
					methods = append([]string(nil), chiAllMethods...)
				}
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
	refs := p.routerRefsOf(hit.pkg, recv)
	if framework == FrameworkChi && p.chiRecvIsWrapMux(hit.pkg, recv) {
		if wrapRefs := p.chiWrapInnerMuxStates(hit.pkg, recv, map[types.Object]bool{}, 0); len(wrapRefs) > 0 {
			refs = wrapRefs
		}
	}
	for _, ref := range refs {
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
		} else if framework == FrameworkGin {
			sites = []chiSite{{prefix: ginTemplateOfState(ref), mwIDs: nil}}
		}
		for _, site := range sites {
			var full string
			if framework == FrameworkGorilla {
				full = joinGorillaPaths(site.prefix, hit.pattern)
			} else if framework == FrameworkGin {
				full = joinGinPaths(site.prefix, hit.pattern)
			} else {
				full = joinPaths(site.prefix, hit.pattern)
			}
			if full == "" {
				full = "/"
			}
			var path string
			var pathParams []Param
			if framework == FrameworkChi {
				path, pathParams = chiOpenAPIPath(full)
			} else if framework == FrameworkGin {
				path, pathParams = ginOpenAPIPath(full)
			} else {
				path, pathParams = openAPIPath(full)
			}
			applyMW := func(info handlerInfo, method string) handlerInfo {
				mwPos := token.NoPos
				if framework == FrameworkGin && hit.call != nil {
					mwPos = hit.call.Pos()
				}
				childIDs := hit.childRouterIDs
				if framework == FrameworkGin && len(hit.handlers) > 0 {
					mwInfo := p.inspectRouterMiddlewareAt(ref.routerID, schemas, mwPos, method, methodKnow{})
					if len(childIDs) > 0 {
						childInfo := p.inspectRouterOwnUses(childIDs, schemas, mwPos, method, mwInfo.methodOut)
						mwInfo = overlayHandlerInfo(mwInfo, childInfo, schemas)
					}
					scoped := p.applyGinHandlersFilter(inspectPkg, hit.handlers, schemas, method, mwInfo.methodOut)
					return overlayHandlerInfo(mwInfo, scoped, schemas)
				}
				if framework == FrameworkGorilla || framework == FrameworkGin {
					if len(childIDs) > 0 {
						info = p.overlayRouterOwnUses(childIDs, info, schemas, mwPos, method)
					}
					return p.applyRouterMiddlewareAt(ref.routerID, info, schemas, mwPos, method)
				}
				if framework == FrameworkChi && len(site.mwIDs) > 0 {
					return p.applyChiMiddleware(site.mwIDs, info, schemas, method)
				}
				return info
			}
			for _, method := range methods {
				scoped := applyMW(p.infoForMethod(inspectPkg, hit.handler, schemas, method, info), method)
				params := mergeParams(append([]Param(nil), pathParams...), scoped.params)
				routes = append(routes, finishRoute(Route{
					Method:          method,
					Path:            path,
					Summary:         summary,
					Framework:       framework,
					Params:          params,
					RequestBody:     scoped.body,
					Responses:       append([]Response(nil), scoped.responses...),
					Source:          src,
					MethodDefaulted: defaulted,
				}, scoped))
			}
		}
	}
	return routes
}

func (p *Program) ginWrapperPathParam(w *routeWrapper, i int) bool {
	if w == nil || i < 0 || i >= len(w.params) {
		return false
	}
	if !w.pathParams[w.params[i]] {
		return false
	}
	for _, reg := range w.regs {
		if reg.kind == kindGin {
			return true
		}
	}
	return false
}

func isMuxLikeType(t types.Type) bool {
	return isServeMux(t) || isMuxRouter(t) || isChiRouter(t) || isGinRouter(t) || isHttpRouter(t)
}

func isBindableHandlerParam(t types.Type) bool {
	return isHandlerLikeType(t) || isPayloadCallbackType(t)
}

// isPayloadCallbackType reports whether t is a function that takes an
// *http.Request (or HTTP context) and returns a non-status payload. Wrappers
// such as wrap(h func(*http.Request) (any, error)) bind these parameters so
// the concrete value returned by the call-site handler can be recovered when
// the wrapper encodes it.
func isPayloadCallbackType(t types.Type) bool {
	sig := signatureOf(t)
	if sig == nil || payloadResultIndex(sig) < 0 {
		return false
	}
	if sig.Params() == nil {
		return false
	}
	for i := 0; i < sig.Params().Len(); i++ {
		pt := sig.Params().At(i).Type()
		if isHTTPRequestType(deref(pt)) || isHTTPContextType(pt) {
			return true
		}
	}
	return false
}

func payloadResultIndex(sig *types.Signature) int {
	if sig == nil || sig.Results() == nil {
		return -1
	}
	for i := 0; i < sig.Results().Len(); i++ {
		t := sig.Results().At(i).Type()
		if isErrorType(t) || isIntLikeType(t) {
			continue
		}
		return i
	}
	return -1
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
	if isNamed(t, pkgGin, "HandlerFunc") {
		return true
	}
	switch u := t.Underlying().(type) {
	case *types.Signature:
		if signatureHasHTTPIO(u) {
			return true
		}
		if u.Params() != nil && u.Params().Len() == 1 && isGinContextType(u.Params().At(0).Type()) {
			return true
		}
		if signatureHasHTTPContext(u) {
			return true
		}
		return false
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
