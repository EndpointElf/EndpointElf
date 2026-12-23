package extract

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"strings"

	"golang.org/x/tools/go/packages"
)

type regexMatchResult struct {
	found  bool
	ok     bool
	paths  []string
	reason string
	warn   string
}

func (in *inspector) pathMatchString(expr ast.Expr) regexMatchResult {
	call, ok := unparen(expr).(*ast.CallExpr)
	if !ok || len(call.Args) != 1 {
		return regexMatchResult{}
	}
	sel, ok := unparen(call.Fun).(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "MatchString" {
		return regexMatchResult{}
	}
	if !in.isRequestPath(call.Args[0]) {
		return regexMatchResult{}
	}
	if !in.looksLikeRegexp(sel.X) {
		return regexMatchResult{}
	}
	res := regexMatchResult{found: true}
	pattern, pok, approx := in.p.regexpPattern(in.pkg, sel.X)
	if !pok || pattern == "" {
		res.reason = "unresolved pattern"
		return res
	}
	varName := regexpVarName(sel.X)
	paths, cok, partial := regexToGorillaPathsDetail(pattern, varName)
	if !cok || len(paths) == 0 {
		res.reason = "unsupported regex " + strconvQuote(pattern)
		return res
	}
	res.ok = true
	res.paths = paths
	switch {
	case approx:
		res.warn = "unresolved regex operand replaced with .+"
	case partial:
		res.warn = "skipped regex alternative"
	}
	return res
}

func strconvQuote(s string) string {
	if len(s) > 80 {
		s = s[:77] + "..."
	}
	return "`" + s + "`"
}

func regexpVarName(expr ast.Expr) string {
	switch e := unparen(expr).(type) {
	case *ast.Ident:
		return e.Name
	case *ast.SelectorExpr:
		return e.Sel.Name
	}
	return ""
}

func (in *inspector) looksLikeRegexp(expr ast.Expr) bool {
	expr = unparen(expr)
	if t := in.p.typeOf(in.pkg, expr); t != nil {
		if isNamed(t, pkgRegexp, "Regexp") {
			return true
		}
	}
	if _, ok := in.p.regexpCompileArg(in.pkg, expr); ok {
		return true
	}
	obj := in.p.objectOf(in.pkg, expr)
	if obj == nil {
		return false
	}
	if t := obj.Type(); t != nil && isNamed(t, pkgRegexp, "Regexp") {
		return true
	}
	rhs, ok := in.p.varInitAt(obj, expr.Pos())
	if !ok {
		return false
	}
	initPkg := in.pkg
	if op := in.p.pkgOf(obj); op != nil {
		initPkg = op
	}
	_, ok = in.p.regexpCompileArg(initPkg, rhs)
	return ok
}

func (p *Program) regexpCompileArg(pkg *packages.Package, expr ast.Expr) (ast.Expr, bool) {
	call, ok := unparen(expr).(*ast.CallExpr)
	if !ok {
		return nil, false
	}
	sc := p.resolveCall(pkg, call)
	if sc.Name != "MustCompile" && sc.Name != "Compile" {
		return nil, false
	}
	if sc.PkgPath != pkgRegexp && sc.PkgPath != "" {
		return nil, false
	}
	if sc.PkgPath == "" && !p.callIs(pkg, call, sc, pkgRegexp, sc.Name) {
		return nil, false
	}
	if len(call.Args) < 1 {
		return nil, false
	}
	return call.Args[0], true
}

func (p *Program) regexpPattern(pkg *packages.Package, expr ast.Expr) (string, bool, bool) {
	return p.evalRegexpPattern(pkg, expr, nil, 0)
}

func (p *Program) evalRegexpPattern(pkg *packages.Package, expr ast.Expr, visiting map[types.Object]bool, depth int) (string, bool, bool) {
	if expr == nil || pkg == nil || depth > maxStringDepth {
		return "", false, false
	}
	expr = unparen(expr)
	if arg, ok := p.regexpCompileArg(pkg, expr); ok {
		return p.evalRegexPatternString(pkg, arg, visiting, depth+1)
	}
	obj := p.objectOf(pkg, expr)
	if obj == nil {
		return p.evalRegexPatternString(pkg, expr, visiting, depth)
	}
	if visiting == nil {
		visiting = make(map[types.Object]bool)
	}
	if visiting[obj] {
		return "", false, false
	}
	rhs, ok := p.varInitAt(obj, expr.Pos())
	if !ok {
		return "", false, false
	}
	visiting[obj] = true
	defer delete(visiting, obj)
	initPkg := pkg
	if op := p.pkgOf(obj); op != nil {
		initPkg = op
	}
	return p.evalRegexpPattern(initPkg, rhs, visiting, depth+1)
}

func (p *Program) evalRegexPatternString(pkg *packages.Package, expr ast.Expr, visiting map[types.Object]bool, depth int) (string, bool, bool) {
	if s, ok := p.evalString(pkg, expr, nil, visiting, depth); ok {
		return s, true, false
	}
	return p.evalRegexPatternLoose(pkg, expr, visiting, depth)
}

func (p *Program) evalRegexPatternLoose(pkg *packages.Package, expr ast.Expr, visiting map[types.Object]bool, depth int) (string, bool, bool) {
	if expr == nil || depth > maxStringDepth {
		return "", false, false
	}
	expr = unparen(expr)
	bin, ok := expr.(*ast.BinaryExpr)
	if !ok || bin.Op != token.ADD {
		return "", false, false
	}
	left, ok1, approx1 := p.evalRegexPatternString(pkg, bin.X, visiting, depth+1)
	right, ok2, approx2 := p.evalRegexPatternString(pkg, bin.Y, visiting, depth+1)
	approx := approx1 || approx2
	if ok1 && ok2 {
		return left + right, true, approx
	}
	if !ok1 && !ok2 {
		return "", false, false
	}
	if !ok1 {
		if !looksLikeRegexFragment(right) {
			return "", false, false
		}
		left = ".+"
		approx = true
	}
	if !ok2 {
		if !looksLikeRegexFragment(left) {
			return "", false, false
		}
		right = ".+"
		approx = true
	}
	return left + right, true, approx
}

func looksLikeRegexFragment(s string) bool {
	if s == "" {
		return false
	}
	return strings.ContainsAny(s, "/^$()[]{}|")
}

func (in *inspector) warnRegexDispatch(expr ast.Expr, reason string) {
	if expr == nil {
		return
	}
	src := in.p.position(expr.Pos())
	file := in.p.relFile(src.File)
	text := exprString(in.p.fset, expr)
	if text == "" {
		text = "?"
	}
	if reason == "" {
		reason = "unsupported regex"
	}
	in.p.warnings = append(in.p.warnings, fmt.Sprintf("warning: could not convert regex MatchString dispatch at %s:%d: %s (%s)", file, src.Line, text, reason))
}

func hasUnconvertedRegex(alts []condAlt) bool {
	for _, a := range alts {
		if a.regexFail && a.pathEq == "" && a.prefix == "" {
			return true
		}
	}
	return false
}
