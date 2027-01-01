package extract

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"path/filepath"
	"strings"

	"golang.org/x/tools/go/packages"
)

func isFlagPkg(path string) bool {
	return path == pkgFlag
}

func isPflagPkg(path string) bool {
	return path == pkgPflag
}

func isFlagOrPflagPkg(path string) bool {
	return isFlagPkg(path) || isPflagPkg(path)
}

func isKingpinPkg(path string) bool {
	switch path {
	case "gopkg.in/alecthomas/kingpin.v2",
		"github.com/alecthomas/kingpin",
		"github.com/alecthomas/kingpin/v2":
		return true
	}
	return strings.HasSuffix(path, "/kingpin") || strings.HasSuffix(path, "/kingpin/v2")
}

func isStringType(t types.Type) bool {
	if t == nil {
		return false
	}
	b, ok := t.Underlying().(*types.Basic)
	return ok && b.Kind() == types.String
}

func isStringOrStringPtr(t types.Type) bool {
	if t == nil {
		return false
	}
	if isStringType(t) {
		return true
	}
	ptr, ok := t.(*types.Pointer)
	return ok && isStringType(ptr.Elem())
}

func (p *Program) pkgOf(obj types.Object) *packages.Package {
	if obj == nil || obj.Pkg() == nil {
		return nil
	}
	for _, pkg := range p.pkgs {
		if pkg.Types == obj.Pkg() || pkg.PkgPath == obj.Pkg().Path() {
			return pkg
		}
	}
	return nil
}

func (p *Program) indexStringSources() {
	if p.flagDefaults == nil {
		p.flagDefaults = make(map[types.Object]string)
	}
	if p.varInits == nil {
		p.varInits = make(map[types.Object][]varInit)
	}
	if p.varMuts == nil {
		p.varMuts = make(map[types.Object][]varMut)
	}
	if p.ifaceAddrTaken == nil {
		p.ifaceAddrTaken = make(map[types.Object][]varMut)
	}
	for _, pkg := range p.pkgs {
		for _, file := range pkg.Syntax {
			ast.Inspect(file, func(n ast.Node) bool {
				switch stmt := n.(type) {
				case *ast.FuncDecl:
					if stmt.Body != nil {
						p.funcRanges = append(p.funcRanges, funcRange{start: stmt.Pos(), end: stmt.End(), fn: stmt.Pos()})
					}
				case *ast.FuncLit:
					p.funcRanges = append(p.funcRanges, funcRange{start: stmt.Pos(), end: stmt.End(), fn: stmt.Pos()})
				case *ast.ForStmt:
					if stmt.Body != nil {
						p.loopRanges = append(p.loopRanges, loopRange{
							start: stmt.Body.Pos(),
							end:   stmt.Body.End(),
							fn:    p.enclosingFunc(stmt.Pos()),
						})
					}
				case *ast.RangeStmt:
					if stmt.Body != nil {
						p.loopRanges = append(p.loopRanges, loopRange{
							start: stmt.Body.Pos(),
							end:   stmt.Body.End(),
							fn:    p.enclosingFunc(stmt.Pos()),
						})
					}
				case *ast.AssignStmt:
					p.indexStringAssign(pkg, stmt)
					p.indexAggregateAssign(pkg, stmt)
				case *ast.ValueSpec:
					p.indexStringValueSpec(pkg, stmt)
				case *ast.IncDecStmt:
					p.indexAggregateIncDec(pkg, stmt)
				}
				if call, ok := n.(*ast.CallExpr); ok {
					p.indexCallAddrMutations(pkg, call)
				}
				if unary, ok := n.(*ast.UnaryExpr); ok && unary.Op == token.AND {
					p.indexIfaceAddrTaken(pkg, unary)
				}
				return true
			})
		}
	}
	// StringVar defaults can reference package variables declared later in
	// the file. Go initializes those variables before init() runs, so index
	// every initializer before resolving flag/pflag StringVar defaults.
	for _, pkg := range p.pkgs {
		for _, file := range pkg.Syntax {
			ast.Inspect(file, func(n ast.Node) bool {
				if call, ok := n.(*ast.CallExpr); ok {
					p.indexStringVarCall(pkg, call)
				}
				return true
			})
		}
	}
}

func (p *Program) indexStringAssign(pkg *packages.Package, stmt *ast.AssignStmt) {
	for i, lhs := range stmt.Lhs {
		var rhs ast.Expr
		if len(stmt.Rhs) == 1 {
			rhs = stmt.Rhs[0]
		} else if i < len(stmt.Rhs) {
			rhs = stmt.Rhs[i]
		} else {
			continue
		}
		p.recordStringInit(pkg, lhs, rhs, stmt.Tok)
	}
}

func (p *Program) indexStringValueSpec(pkg *packages.Package, spec *ast.ValueSpec) {
	for i, name := range spec.Names {
		if i >= len(spec.Values) {
			continue
		}
		p.recordStringInit(pkg, name, spec.Values[i], token.DEFINE)
	}
}

func (p *Program) recordStringInit(pkg *packages.Package, lhs ast.Expr, rhs ast.Expr, tok token.Token) {
	obj := p.objectOf(pkg, lhs)
	if obj == nil {
		return
	}
	p.varInits[obj] = append(p.varInits[obj], varInit{expr: rhs, pos: lhs.Pos(), tok: tok})
	if !isStringOrStringPtr(obj.Type()) {
		return
	}
	if s, ok := p.flagDefaultFromExpr(pkg, rhs); ok {
		p.flagDefaults[obj] = s
	}
}

func (p *Program) varInitAt(obj types.Object, at token.Pos) (ast.Expr, bool) {
	in, ok := p.varInitRecordAtSkipping(obj, at, nil)
	if !ok {
		return nil, false
	}
	return in.expr, true
}

// varInitExprsBefore returns every recorded initializer of obj whose
// assignment position is before at. Unlike varInitAt, this includes
// earlier aliases that a later assignment may have replaced, so mutation
// walking can conservatively invalidate every possible target. String and
// flag resolution keep using varInitAt (latest initializer only).
func (p *Program) varInitExprsBefore(obj types.Object, at token.Pos) []ast.Expr {
	if p == nil || obj == nil {
		return nil
	}
	inits := p.varInits[obj]
	if len(inits) == 0 {
		return nil
	}
	var out []ast.Expr
	for _, in := range inits {
		if at.IsValid() && in.pos >= at {
			continue
		}
		out = append(out, in.expr)
	}
	return out
}

func (p *Program) varInitAtExcluding(obj types.Object, at token.Pos, skip ast.Expr) (ast.Expr, bool) {
	var skipSet map[ast.Expr]bool
	if skip != nil {
		skipSet = map[ast.Expr]bool{skip: true}
	}
	in, ok := p.varInitRecordAtSkipping(obj, at, skipSet)
	if !ok {
		return nil, false
	}
	return in.expr, true
}

func (p *Program) varInitAtSkipping(obj types.Object, at token.Pos, skip map[ast.Expr]bool) (ast.Expr, bool) {
	in, ok := p.varInitRecordAtSkipping(obj, at, skip)
	if !ok {
		return nil, false
	}
	return in.expr, true
}

func (p *Program) varInitRecordAt(obj types.Object, at token.Pos) (varInit, bool) {
	return p.varInitRecordAtSkipping(obj, at, nil)
}

func (p *Program) varInitRecordAtSkipping(obj types.Object, at token.Pos, skip map[ast.Expr]bool) (varInit, bool) {
	inits := p.varInits[obj]
	if len(inits) == 0 {
		return varInit{}, false
	}
	skipped := func(e ast.Expr) bool {
		return skip != nil && skip[e]
	}
	if !at.IsValid() {
		for i := len(inits) - 1; i >= 0; i-- {
			if !skipped(inits[i].expr) {
				return inits[i], true
			}
		}
		return varInit{}, false
	}
	var best varInit
	found := false
	for _, in := range inits {
		if skipped(in.expr) {
			continue
		}
		if in.pos < at && (!found || in.pos >= best.pos) {
			best = in
			found = true
		}
	}
	if found {
		return best, true
	}
	// Package variables are initialized before init() and main(), so a use
	// that appears earlier in the file still sees the declaration value.
	if isPackageLevel(obj) {
		for _, in := range inits {
			if !skipped(in.expr) {
				return in, true
			}
		}
	}
	return varInit{}, false
}

func isPackageLevel(obj types.Object) bool {
	if obj == nil || obj.Pkg() == nil {
		return false
	}
	return obj.Parent() == obj.Pkg().Scope()
}

func (p *Program) enclosingFunc(pos token.Pos) token.Pos {
	if !pos.IsValid() {
		return token.NoPos
	}
	var best token.Pos
	var bestSpan token.Pos
	found := false
	for _, r := range p.funcRanges {
		if pos < r.start || pos > r.end {
			continue
		}
		span := r.end - r.start
		if !found || span < bestSpan {
			best = r.fn
			bestSpan = span
			found = true
		}
	}
	if !found {
		return token.NoPos
	}
	return best
}

// aggregateMutated reports whether obj was written through a field, index,
// pointer, increment, or address-taken call after its latest full assignment
// and before use. Writes in other functions conservatively invalidate every
// use of the same object.
func (p *Program) aggregateMutated(obj types.Object, use token.Pos) bool {
	if obj == nil || p == nil || len(p.varMuts[obj]) == 0 {
		return false
	}
	initPos := token.NoPos
	if in, ok := p.varInitRecordAt(obj, use); ok {
		initPos = in.pos
	}
	useFn := p.enclosingFunc(use)
	for _, m := range p.varMuts[obj] {
		if m.fn != useFn {
			return true
		}
		if m.pos > initPos && m.pos < use {
			return true
		}
	}
	return false
}

func (p *Program) indexAggregateAssign(pkg *packages.Package, stmt *ast.AssignStmt) {
	if stmt == nil {
		return
	}
	fn := p.enclosingFunc(stmt.Pos())
	for _, lhs := range stmt.Lhs {
		lhs = unparen(lhs)
		if _, ok := lhs.(*ast.Ident); ok {
			// Whole-variable reassignment is recorded in varInits.
			continue
		}
		p.recordAggregateMutation(pkg, lhs, lhs.Pos(), fn)
	}
}

func (p *Program) indexAggregateIncDec(pkg *packages.Package, stmt *ast.IncDecStmt) {
	if stmt == nil {
		return
	}
	x := unparen(stmt.X)
	if _, ok := x.(*ast.Ident); ok {
		// Scalar ++/-- does not mutate an aggregate.
		return
	}
	p.recordAggregateMutation(pkg, x, stmt.Pos(), p.enclosingFunc(stmt.Pos()))
}

// indexCallAddrMutations records mutations from taking the address of an
// aggregate in a call argument. Type conversions are ignored. Universe
// builtins copy, delete, and clear mutate their first argument in place
// (including through pointer/slice/map aliases); other builtins are
// ignored. A user-defined function with those names is not a builtin and
// is handled like any other call.
func (p *Program) indexCallAddrMutations(pkg *packages.Package, call *ast.CallExpr) {
	if call == nil || isTypeConversion(pkg, call) {
		return
	}
	fn := p.enclosingFunc(call.Pos())
	if name, ok := universeBuiltinName(pkg, call); ok {
		switch name {
		case "copy", "delete", "clear":
			if len(call.Args) > 0 {
				p.recordAggregateMutation(pkg, call.Args[0], call.Pos(), fn)
			}
		}
		return
	}
	for _, arg := range call.Args {
		p.indexAddrMutations(pkg, arg, fn)
	}
}

func (p *Program) indexAddrMutations(pkg *packages.Package, expr ast.Expr, fn token.Pos) {
	expr = unparen(expr)
	switch e := expr.(type) {
	case *ast.UnaryExpr:
		if e.Op == token.AND {
			p.recordAggregateMutation(pkg, e.X, e.Pos(), fn)
		}
	case *ast.CompositeLit:
		for _, elt := range e.Elts {
			if kv, ok := elt.(*ast.KeyValueExpr); ok {
				p.indexAddrMutations(pkg, kv.Value, fn)
			} else {
				p.indexAddrMutations(pkg, elt, fn)
			}
		}
	}
}

// indexIfaceAddrTaken records &x of a local interface variable. io.Copy
// source analysis uses this instead of varMuts so taking the address of
// an io.Reader does not change JSON examples or route-table mutations.
func (p *Program) indexIfaceAddrTaken(pkg *packages.Package, unary *ast.UnaryExpr) {
	if unary == nil || pkg == nil || pkg.TypesInfo == nil || p.ifaceAddrTaken == nil {
		return
	}
	id, ok := unparen(unary.X).(*ast.Ident)
	if !ok {
		return
	}
	obj := pkg.TypesInfo.ObjectOf(id)
	if obj == nil {
		return
	}
	v, ok := obj.(*types.Var)
	if !ok || v.IsField() || isPackageLevel(obj) {
		return
	}
	if !types.IsInterface(types.Unalias(obj.Type())) {
		return
	}
	p.ifaceAddrTaken[obj] = append(p.ifaceAddrTaken[obj], varMut{
		pos: unary.Pos(),
		fn:  p.enclosingFunc(unary.Pos()),
	})
}

func (p *Program) recordAggregateMutation(pkg *packages.Package, expr ast.Expr, pos token.Pos, fn token.Pos) {
	p.walkMutate(pkg, expr, pos, fn, map[types.Object]bool{})
}

func (p *Program) walkMutate(pkg *packages.Package, expr ast.Expr, pos token.Pos, fn token.Pos, seen map[types.Object]bool) {
	if pkg == nil || pkg.TypesInfo == nil || expr == nil {
		return
	}
	expr = unparen(expr)
	switch e := expr.(type) {
	case *ast.Ident:
		obj := pkg.TypesInfo.ObjectOf(e)
		if obj == nil {
			return
		}
		if v, ok := obj.(*types.Var); ok && v.IsField() {
			return
		}
		p.addVarMut(obj, pos, fn)
		if seen[obj] {
			return
		}
		seen[obj] = true
		if !isRefAliasType(obj.Type()) {
			return
		}
		// Walk every alias initializer before the write, not only the
		// latest. A branch-assigned pointer (if c { p = &a } else { p = &b };
		// p.F = 1) may target any of those objects; invalidating an
		// unwritten possible target is safer than publishing stale contents.
		for _, rhs := range p.varInitExprsBefore(obj, pos) {
			p.walkMutate(pkg, rhs, pos, fn, seen)
		}
	case *ast.SelectorExpr:
		p.walkMutate(pkg, e.X, pos, fn, seen)
	case *ast.IndexExpr:
		p.walkMutate(pkg, e.X, pos, fn, seen)
	case *ast.IndexListExpr:
		p.walkMutate(pkg, e.X, pos, fn, seen)
	case *ast.SliceExpr:
		p.walkMutate(pkg, e.X, pos, fn, seen)
	case *ast.StarExpr:
		p.walkMutate(pkg, e.X, pos, fn, seen)
	case *ast.UnaryExpr:
		if e.Op == token.AND {
			p.walkMutate(pkg, e.X, pos, fn, seen)
		}
	}
}

func (p *Program) addVarMut(obj types.Object, pos token.Pos, fn token.Pos) {
	if obj == nil || p.varMuts == nil {
		return
	}
	p.varMuts[obj] = append(p.varMuts[obj], varMut{pos: pos, fn: fn})
}

func isRefAliasType(t types.Type) bool {
	switch jsonUnderlying(t).(type) {
	case *types.Pointer, *types.Slice, *types.Map:
		return true
	default:
		return false
	}
}

func universeBuiltinName(pkg *packages.Package, call *ast.CallExpr) (string, bool) {
	if call == nil {
		return "", false
	}
	fun := unparen(call.Fun)
	id, ok := fun.(*ast.Ident)
	if !ok {
		return "", false
	}
	if pkg == nil || pkg.TypesInfo == nil {
		return "", false
	}
	obj := pkg.TypesInfo.ObjectOf(id)
	if obj == nil || obj != types.Universe.Lookup(id.Name) {
		return "", false
	}
	return id.Name, true
}

func (p *Program) indexStringVarCall(pkg *packages.Package, call *ast.CallExpr) {
	sc := p.resolveCall(pkg, call)
	if sc.Name != "StringVar" {
		return
	}
	if !isFlagOrPflagPkg(sc.PkgPath) && sc.PkgPath != "" {
		return
	}
	if sc.PkgPath == "" && !p.callIs(pkg, call, sc, pkgFlag, "StringVar") && !p.callIs(pkg, call, sc, pkgPflag, "StringVar") {
		return
	}
	if len(call.Args) < 3 {
		return
	}
	obj := p.pointerBaseObject(pkg, call.Args[0])
	if obj == nil {
		return
	}
	if s, ok := p.stringValue(pkg, call.Args[2]); ok {
		p.flagDefaults[obj] = s
	}
}

func (p *Program) pointerBaseObject(pkg *packages.Package, expr ast.Expr) types.Object {
	expr = unparen(expr)
	if u, ok := expr.(*ast.UnaryExpr); ok && u.Op == token.AND {
		expr = unparen(u.X)
	}
	return p.objectOf(pkg, expr)
}

func (p *Program) flagDefaultFromExpr(pkg *packages.Package, expr ast.Expr) (string, bool) {
	expr = unparen(expr)
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return "", false
	}
	sc := p.resolveCall(pkg, call)
	if sc.Name == "String" && (isFlagOrPflagPkg(sc.PkgPath) || p.callIs(pkg, call, sc, pkgFlag, "String") || p.callIs(pkg, call, sc, pkgPflag, "String")) && len(call.Args) >= 2 {
		return p.stringValue(pkg, call.Args[1])
	}
	if sc.Name == "String" && isKingpinPkg(sc.PkgPath) {
		return p.kingpinDefault(pkg, call, nil, nil, 0)
	}
	return "", false
}

func (p *Program) warnUnresolvedPath(pos token.Pos, expr ast.Expr) {
	src := p.position(pos)
	file := p.relFile(src.File)
	text := exprString(p.fset, expr)
	if text == "" {
		text = "?"
	}
	p.warnings = append(p.warnings, fmt.Sprintf("warning: could not resolve route path at %s:%d: %s", file, src.Line, text))
}

func (p *Program) relFile(filename string) string {
	if filename == "" {
		return "?"
	}
	for _, root := range p.roots {
		rel, err := filepath.Rel(root, filename)
		if err != nil {
			continue
		}
		if rel == "." {
			return filepath.ToSlash(filepath.Base(filename))
		}
		if !strings.HasPrefix(rel, "..") {
			return filepath.ToSlash(rel)
		}
	}
	return filepath.ToSlash(filepath.Base(filename))
}
