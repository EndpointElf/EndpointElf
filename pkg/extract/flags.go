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
	for _, pkg := range p.pkgs {
		for _, file := range pkg.Syntax {
			ast.Inspect(file, func(n ast.Node) bool {
				switch stmt := n.(type) {
				case *ast.AssignStmt:
					p.indexStringAssign(pkg, stmt)
				case *ast.ValueSpec:
					p.indexStringValueSpec(pkg, stmt)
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
		p.recordStringInit(pkg, lhs, rhs)
	}
}

func (p *Program) indexStringValueSpec(pkg *packages.Package, spec *ast.ValueSpec) {
	for i, name := range spec.Names {
		if i >= len(spec.Values) {
			continue
		}
		p.recordStringInit(pkg, name, spec.Values[i])
	}
}

func (p *Program) recordStringInit(pkg *packages.Package, lhs ast.Expr, rhs ast.Expr) {
	obj := p.objectOf(pkg, lhs)
	if obj == nil {
		return
	}
	p.varInits[obj] = append(p.varInits[obj], varInit{expr: rhs, pos: lhs.Pos()})
	if !isStringOrStringPtr(obj.Type()) {
		return
	}
	if s, ok := p.flagDefaultFromExpr(pkg, rhs); ok {
		p.flagDefaults[obj] = s
	}
}

func (p *Program) varInitAt(obj types.Object, at token.Pos) (ast.Expr, bool) {
	return p.varInitAtSkipping(obj, at, nil)
}

func (p *Program) varInitAtExcluding(obj types.Object, at token.Pos, skip ast.Expr) (ast.Expr, bool) {
	var skipSet map[ast.Expr]bool
	if skip != nil {
		skipSet = map[ast.Expr]bool{skip: true}
	}
	return p.varInitAtSkipping(obj, at, skipSet)
}

func (p *Program) varInitAtSkipping(obj types.Object, at token.Pos, skip map[ast.Expr]bool) (ast.Expr, bool) {
	inits := p.varInits[obj]
	if len(inits) == 0 {
		return nil, false
	}
	skipped := func(e ast.Expr) bool {
		return skip != nil && skip[e]
	}
	if !at.IsValid() {
		for i := len(inits) - 1; i >= 0; i-- {
			if !skipped(inits[i].expr) {
				return inits[i].expr, true
			}
		}
		return nil, false
	}
	var best ast.Expr
	found := false
	bestPos := token.NoPos
	for _, in := range inits {
		if skipped(in.expr) {
			continue
		}
		if in.pos < at && (!found || in.pos >= bestPos) {
			best = in.expr
			bestPos = in.pos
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
				return in.expr, true
			}
		}
	}
	return nil, false
}

func isPackageLevel(obj types.Object) bool {
	if obj == nil || obj.Pkg() == nil {
		return false
	}
	return obj.Parent() == obj.Pkg().Scope()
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
