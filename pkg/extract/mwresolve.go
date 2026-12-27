package extract

import (
	"go/ast"
	"go/token"
	"go/types"

	"golang.org/x/tools/go/packages"
)

type funcDeclRef struct {
	pkg  *packages.Package
	decl *ast.FuncDecl
}

// calleeFuncDecls returns the function declarations that implement call.
// A concrete method or package function is returned as-is. An interface
// method is resolved only through the concrete types that flow into this
// call's receiver, not every type that implements the interface.
func (p *Program) calleeFuncDecls(pkg *packages.Package, call *ast.CallExpr) []funcDeclRef {
	if call == nil {
		return nil
	}
	obj := p.objectOf(pkg, call.Fun)
	if fn, ok := obj.(*types.Func); ok {
		if pkg2, decl := p.findFuncDecl(fn); decl != nil {
			return []funcDeclRef{{pkg: pkg2, decl: decl}}
		}
	}
	sc := p.resolveCall(pkg, call)
	name := sc.Name
	recv := sc.RecvExpr
	if recv == nil {
		if sel, ok := unparen(call.Fun).(*ast.SelectorExpr); ok {
			recv = sel.X
			if name == "" {
				name = sel.Sel.Name
			}
		}
	}
	if recv == nil || name == "" {
		return nil
	}
	var out []funcDeclRef
	seen := map[token.Pos]bool{}
	for _, t := range p.concreteRecvTypes(pkg, recv, 0) {
		fn := lookupMethod(t, name)
		if fn == nil {
			continue
		}
		pkg2, decl := p.findFuncDecl(fn)
		if decl == nil || seen[decl.Pos()] {
			continue
		}
		seen[decl.Pos()] = true
		out = append(out, funcDeclRef{pkg: pkg2, decl: decl})
	}
	return out
}

func (p *Program) concreteRecvTypes(pkg *packages.Package, expr ast.Expr, depth int) []types.Type {
	return p.concreteRecvTypesSeen(pkg, expr, depth, nil)
}

func (p *Program) concreteRecvTypesSeen(pkg *packages.Package, expr ast.Expr, depth int, seen map[types.Object]bool) []types.Type {
	if pkg == nil || expr == nil || depth > maxHandlerDepth {
		return nil
	}
	if seen == nil {
		seen = map[types.Object]bool{}
	}
	expr = unparen(expr)
	var out []types.Type
	add := func(t types.Type) {
		if t == nil || !isConcreteStructType(t) {
			return
		}
		for _, e := range out {
			if types.Identical(deref(types.Unalias(e)), deref(types.Unalias(t))) {
				return
			}
		}
		out = append(out, t)
	}

	switch e := expr.(type) {
	case *ast.UnaryExpr:
		if e.Op == token.AND {
			return p.concreteRecvTypesSeen(pkg, e.X, depth+1, seen)
		}
	case *ast.CompositeLit:
		add(p.typeOf(pkg, e))
		return out
	case *ast.Ident:
		obj := p.objectOf(pkg, e)
		if obj == nil {
			return nil
		}
		if seen[obj] {
			return nil
		}
		seen[obj] = true
		if isConcreteStructType(obj.Type()) {
			add(obj.Type())
			return out
		}
		for _, init := range p.varInits[obj] {
			for _, t := range p.concreteRecvTypesSeen(pkg, init.expr, depth+1, seen) {
				add(t)
			}
		}
		return out
	case *ast.CallExpr:
		obj := p.objectOf(pkg, e.Fun)
		fn, _ := obj.(*types.Func)
		pkg2, decl := p.findFuncDecl(fn)
		if decl == nil || decl.Body == nil {
			return nil
		}
		if pkg2 == nil {
			pkg2 = pkg
		}
		ast.Inspect(decl.Body, func(n ast.Node) bool {
			ret, ok := n.(*ast.ReturnStmt)
			if !ok {
				return true
			}
			for _, r := range ret.Results {
				for _, t := range p.concreteRecvTypesSeen(pkg2, r, depth+1, seen) {
					add(t)
				}
			}
			return true
		})
		return out
	case *ast.SelectorExpr:
		if t := p.typeOf(pkg, e); isConcreteStructType(t) {
			add(t)
			return out
		}
		obj := p.objectOf(pkg, e)
		if obj == nil || seen[obj] {
			return nil
		}
		seen[obj] = true
		for _, init := range p.varInits[obj] {
			for _, t := range p.concreteRecvTypesSeen(pkg, init.expr, depth+1, seen) {
				add(t)
			}
		}
		return out
	case *ast.ParenExpr:
		return p.concreteRecvTypesSeen(pkg, e.X, depth, seen)
	}
	return out
}

func isConcreteStructType(t types.Type) bool {
	if t == nil {
		return false
	}
	t = deref(types.Unalias(t))
	_, ok := t.Underlying().(*types.Struct)
	return ok
}

func isHandlerMiddlewareType(t types.Type) bool {
	if t == nil {
		return false
	}
	sig, ok := types.Unalias(t).Underlying().(*types.Signature)
	if !ok || sig.Params().Len() != 1 || sig.Results().Len() != 1 {
		return false
	}
	return isHTTPHandlerType(sig.Params().At(0).Type()) && isHTTPHandlerType(sig.Results().At(0).Type())
}

type fieldInit struct {
	pkg  *packages.Package
	expr ast.Expr
}

type fieldInitKey struct {
	obj   types.Object
	field string
}

func fieldInitKeyOf(t types.Type, field string) (fieldInitKey, bool) {
	n := namedOf(t)
	if n == nil || n.Obj() == nil || field == "" {
		return fieldInitKey{}, false
	}
	return fieldInitKey{obj: n.Obj(), field: field}, true
}

// resolveFuncFieldInit follows a func(http.Handler) http.Handler struct
// field to the factory that initialized it (composite-lit key or assignment)
// and returns that factory's FuncDecl, not an unwrapped inner handler.
func (p *Program) resolveFuncFieldInit(pkg *packages.Package, sel *ast.SelectorExpr) []resolvedHandler {
	return p.resolveFuncFieldInitAt(pkg, sel, 0, nil)
}

func (p *Program) resolveFuncFieldInitAt(pkg *packages.Package, sel *ast.SelectorExpr, depth int, seen map[fieldInitKey]bool) []resolvedHandler {
	if sel == nil || sel.Sel == nil || depth > maxHandlerDepth {
		return nil
	}
	if !isHandlerMiddlewareType(p.typeOf(pkg, sel)) {
		return nil
	}
	if seen == nil {
		seen = map[fieldInitKey]bool{}
	}
	field := sel.Sel.Name
	var typesToScan []types.Type
	if t := p.typeOf(pkg, sel.X); t != nil {
		typesToScan = append(typesToScan, t)
	}
	typesToScan = append(typesToScan, p.concreteRecvTypes(pkg, sel.X, 0)...)
	var out []resolvedHandler
	seenBody := map[token.Pos]bool{}
	add := func(hs []resolvedHandler) {
		for _, h := range hs {
			if h.body == nil || seenBody[h.body.Pos()] {
				continue
			}
			seenBody[h.body.Pos()] = true
			out = append(out, h)
		}
	}
	seenType := map[string]bool{}
	for _, t := range typesToScan {
		if t == nil {
			continue
		}
		u := deref(types.Unalias(t))
		if u == nil {
			continue
		}
		typeKey := u.String()
		if seenType[typeKey] {
			continue
		}
		seenType[typeKey] = true
		fkey, ok := fieldInitKeyOf(t, field)
		if !ok || seen[fkey] {
			continue
		}
		seen[fkey] = true
		for _, init := range p.fieldInitsOf(t, field) {
			add(p.resolveMiddlewareFactoryAt(init.pkg, init.expr, depth+1, seen))
		}
	}
	return out
}

func (p *Program) fieldInitsOf(t types.Type, field string) []fieldInit {
	key, ok := fieldInitKeyOf(t, field)
	if !ok {
		return nil
	}
	p.ensureFieldInits()
	return p.fieldInits[key]
}

func (p *Program) ensureFieldInits() {
	if p.fieldInits != nil {
		return
	}
	p.fieldInits = map[fieldInitKey][]fieldInit{}
	for _, pkg := range p.pkgs {
		if pkg == nil || pkg.TypesInfo == nil {
			continue
		}
		for _, file := range pkg.Syntax {
			ast.Inspect(file, func(n ast.Node) bool {
				switch e := n.(type) {
				case *ast.CompositeLit:
					t := p.typeOf(pkg, e)
					for _, elt := range e.Elts {
						kv, ok := elt.(*ast.KeyValueExpr)
						if !ok {
							continue
						}
						ident, ok := kv.Key.(*ast.Ident)
						if !ok {
							continue
						}
						key, ok := fieldInitKeyOf(t, ident.Name)
						if !ok {
							continue
						}
						p.fieldInits[key] = append(p.fieldInits[key], fieldInit{pkg: pkg, expr: kv.Value})
					}
				case *ast.AssignStmt:
					for i, lhs := range e.Lhs {
						sel, ok := unparen(lhs).(*ast.SelectorExpr)
						if !ok || sel.Sel == nil {
							continue
						}
						key, ok := fieldInitKeyOf(p.typeOf(pkg, sel.X), sel.Sel.Name)
						if !ok {
							continue
						}
						rhs := e.Rhs[0]
						if len(e.Rhs) > 1 && i < len(e.Rhs) {
							rhs = e.Rhs[i]
						}
						p.fieldInits[key] = append(p.fieldInits[key], fieldInit{pkg: pkg, expr: rhs})
					}
				}
				return true
			})
		}
	}
}

// resolveMiddlewareFactory returns the factory FuncDecl for a
// func(http.Handler) http.Handler expression. Returned inner handlers are
// not unwrapped so constructor callbacks (WithErrorHandler) stay visible.
func (p *Program) resolveMiddlewareFactory(pkg *packages.Package, expr ast.Expr) []resolvedHandler {
	return p.resolveMiddlewareFactoryAt(pkg, expr, 0, nil)
}

func (p *Program) resolveMiddlewareFactoryAt(pkg *packages.Package, expr ast.Expr, depth int, seen map[fieldInitKey]bool) []resolvedHandler {
	if expr == nil || depth > maxHandlerDepth {
		return nil
	}
	if seen == nil {
		seen = map[fieldInitKey]bool{}
	}
	expr = unparen(expr)
	if ident, ok := expr.(*ast.Ident); ok {
		obj := p.objectOf(pkg, ident)
		if fn, ok := obj.(*types.Func); ok {
			if pkg2, decl := p.findFuncDecl(fn); decl != nil && decl.Body != nil {
				return []resolvedHandler{{
					pkg:  pkg2,
					file: p.fileContaining(pkg2, decl.Pos()),
					body: decl.Body,
					fn:   decl,
					name: decl.Name.Name,
				}}
			}
		}
		for _, init := range p.varInits[obj] {
			if hs := p.resolveMiddlewareFactoryAt(pkg, init.expr, depth+1, seen); len(hs) > 0 {
				return hs
			}
		}
		return nil
	}
	if sel, ok := expr.(*ast.SelectorExpr); ok {
		if hs := p.resolveFuncFieldInitAt(pkg, sel, depth+1, seen); len(hs) > 0 {
			return hs
		}
		obj := p.objectOf(pkg, sel)
		if fn, ok := obj.(*types.Func); ok {
			if pkg2, decl := p.findFuncDecl(fn); decl != nil && decl.Body != nil {
				return []resolvedHandler{{
					pkg:  pkg2,
					file: p.fileContaining(pkg2, decl.Pos()),
					body: decl.Body,
					fn:   decl,
					name: decl.Name.Name,
				}}
			}
		}
	}
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return nil
	}
	obj := p.objectOf(pkg, call.Fun)
	if fn, ok := obj.(*types.Func); ok {
		if pkg2, decl := p.findFuncDecl(fn); decl != nil && decl.Body != nil {
			return []resolvedHandler{{
				pkg:  pkg2,
				file: p.fileContaining(pkg2, decl.Pos()),
				body: decl.Body,
				fn:   decl,
				name: decl.Name.Name,
			}}
		}
	}
	if sel, ok := unparen(call.Fun).(*ast.SelectorExpr); ok {
		return p.resolveFuncFieldInitAt(pkg, sel, depth+1, seen)
	}
	return nil
}

func (p *Program) middlewareRecvTargets(pkg *packages.Package, recv ast.Expr, depth int) []resolvedHandler {
	if recv == nil || depth > maxHandlerDepth {
		return nil
	}
	recv = unparen(recv)
	call, ok := recv.(*ast.CallExpr)
	if !ok {
		if sel, ok := recv.(*ast.SelectorExpr); ok {
			return p.resolveFuncFieldInitAt(pkg, sel, depth, nil)
		}
		return nil
	}
	fun := unparen(call.Fun)
	if sel, ok := fun.(*ast.SelectorExpr); ok {
		if hs := p.resolveFuncFieldInitAt(pkg, sel, depth, nil); len(hs) > 0 {
			return hs
		}
	}
	return p.resolveMiddlewareFactoryAt(pkg, fun, depth, nil)
}
