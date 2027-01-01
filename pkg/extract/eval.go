package extract

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/printer"
	"go/token"
	"go/types"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"golang.org/x/tools/go/packages"
)

const maxStringDepth = 32

func (p *Program) stringValue(pkg *packages.Package, expr ast.Expr) (string, bool) {
	return p.stringValueEnv(pkg, expr, nil)
}

func (p *Program) stringValueEnv(pkg *packages.Package, expr ast.Expr, env map[string]string) (string, bool) {
	return p.evalString(pkg, expr, env, nil, 0)
}

func (p *Program) resolveRoutePath(pkg *packages.Package, file *ast.File, expr ast.Expr, pos token.Pos) (string, bool) {
	env := localEnvAround(pkg, file, pos)
	return p.stringValueOwned(pkg, expr, env)
}

func (p *Program) evalString(pkg *packages.Package, expr ast.Expr, env map[string]string, visiting map[types.Object]bool, depth int) (string, bool) {
	if expr == nil || pkg == nil || depth > maxStringDepth {
		return "", false
	}
	expr = unparen(expr)
	if tv, ok := pkg.TypesInfo.Types[expr]; ok && tv.Value != nil && tv.Value.Kind() == constant.String {
		return constant.StringVal(tv.Value), true
	}
	switch e := expr.(type) {
	case *ast.BasicLit:
		if e.Kind == token.STRING {
			s, err := strconv.Unquote(e.Value)
			return s, err == nil
		}
	case *ast.Ident:
		return p.evalIdentString(pkg, e, env, visiting, depth)
	case *ast.SelectorExpr:
		return p.evalObjectString(pkg, p.objectOf(pkg, e), env, visiting, depth, e.Sel.Pos())
	case *ast.BinaryExpr:
		if e.Op == token.ADD {
			left, ok1 := p.evalString(pkg, e.X, env, visiting, depth+1)
			right, ok2 := p.evalString(pkg, e.Y, env, visiting, depth+1)
			if ok1 && ok2 {
				return left + right, true
			}
		}
	case *ast.StarExpr:
		return p.evalString(pkg, e.X, env, visiting, depth+1)
	case *ast.UnaryExpr:
		if e.Op == token.MUL {
			return p.evalString(pkg, e.X, env, visiting, depth+1)
		}
	case *ast.CallExpr:
		return p.evalCallString(pkg, e, env, visiting, depth)
	case *ast.ParenExpr:
		return p.evalString(pkg, e.X, env, visiting, depth)
	}
	return "", false
}

// evalGinPath evaluates a gin route path or group prefix. Fully known strings
// are unchanged. Unresolved string struct fields in a + chain contribute the
// zero value ("") so cfg.Base+"/api/v1" yields "/api/v1". Local variables that
// hold such a chain are followed. An all-unknown chain stays unresolved.
func (p *Program) evalGinPath(pkg *packages.Package, expr ast.Expr, env map[string]string) (string, bool) {
	if expr == nil || pkg == nil {
		return "", false
	}
	evalPkg := p.exprPkg(pkg, expr)
	useEnv := env
	if evalPkg != pkg {
		useEnv = nil
	}
	if !p.ginPathSkipEvalString(evalPkg, expr) {
		if s, ok := p.evalString(evalPkg, expr, useEnv, nil, 0); ok {
			return s, true
		}
	}
	s, ok, approx := p.evalGinConcatParts(evalPkg, expr, useEnv, nil, 0)
	if !ok || (approx && (s == "" || ginHasUnnamedWildcard(s))) {
		return "", false
	}
	return s, true
}

// ginPathSkipEvalString reports whether expr is an ident whose latest
// initializer is a compound assignment. evalString follows varInitAt (latest
// RHS only), which drops the preceding value of +=.
func (p *Program) ginPathSkipEvalString(pkg *packages.Package, expr ast.Expr) bool {
	id, ok := unparen(expr).(*ast.Ident)
	if !ok || pkg == nil {
		return false
	}
	obj := p.objectOf(pkg, id)
	if obj == nil {
		return false
	}
	in, ok := p.varInitRecordAt(obj, id.Pos())
	if !ok {
		return false
	}
	return in.tok != token.ASSIGN && in.tok != token.DEFINE && in.tok != token.ILLEGAL
}

func (p *Program) evalGinConcatParts(pkg *packages.Package, expr ast.Expr, env map[string]string, visiting map[types.Object]bool, depth int) (string, bool, bool) {
	if expr == nil || pkg == nil || depth > maxStringDepth {
		return "", false, false
	}
	expr = unparen(expr)
	if bin, ok := expr.(*ast.BinaryExpr); ok && bin.Op == token.ADD {
		left, ok1, a1 := p.evalGinConcatParts(pkg, bin.X, env, visiting, depth+1)
		right, ok2, a2 := p.evalGinConcatParts(pkg, bin.Y, env, visiting, depth+1)
		if !ok1 || !ok2 {
			return "", false, false
		}
		return p.joinGinApproxParts(left, right, a1, a2)
	}
	if !p.ginPathSkipEvalString(pkg, expr) {
		if s, ok := p.evalString(pkg, expr, env, visiting, depth); ok {
			return s, true, false
		}
	}
	if p.isUnresolvedStringField(pkg, expr) {
		return "", true, true
	}
	id, ok := expr.(*ast.Ident)
	if !ok {
		return "", false, false
	}
	obj := p.objectOf(pkg, id)
	if obj == nil {
		return "", false, false
	}
	if visiting == nil {
		visiting = make(map[types.Object]bool)
	}
	if visiting[obj] {
		return "", false, false
	}
	visiting[obj] = true
	s, ok, approx := p.foldGinVarInits(pkg, obj, id.Pos(), env, visiting, depth)
	delete(visiting, obj)
	return s, ok, approx
}

func (p *Program) joinGinApproxParts(left, right string, a1, a2 bool) (string, bool, bool) {
	if ginWildcardNameEmpty(left) && (a1 || a2) && (right == "" || right[0] != '/') {
		return "", false, false
	}
	joined := left + right
	if (a1 || a2) && ginHasUnnamedWildcard(joined) {
		return "", false, false
	}
	return joined, true, a1 || a2
}

// foldGinVarInits concatenates recorded initializers of obj up to at.
// Compound += keeps the preceding value; if that value cannot be evaluated,
// the ident stays unresolved instead of using only the += RHS.
func (p *Program) foldGinVarInits(pkg *packages.Package, obj types.Object, at token.Pos, env map[string]string, visiting map[types.Object]bool, depth int) (string, bool, bool) {
	if p == nil || obj == nil {
		return "", false, false
	}
	inits := p.varInits[obj]
	if len(inits) == 0 {
		return "", false, false
	}
	initPkg := pkg
	if op := p.pkgOf(obj); op != nil {
		initPkg = op
	}
	var (
		acc    string
		have   bool
		approx bool
	)
	for _, in := range inits {
		if at.IsValid() && in.pos >= at {
			continue
		}
		s, ok, a := p.evalGinConcatParts(initPkg, in.expr, env, visiting, depth+1)
		if !ok {
			return "", false, false
		}
		if in.tok == token.ADD_ASSIGN {
			if !have {
				return "", false, false
			}
			joined, jok, ja := p.joinGinApproxParts(acc, s, approx, a)
			if !jok {
				return "", false, false
			}
			acc, approx, have = joined, ja, true
		} else if in.tok == token.ASSIGN || in.tok == token.DEFINE || in.tok == token.ILLEGAL {
			acc, approx, have = s, a, true
		} else {
			return "", false, false
		}
	}
	if !have {
		return "", false, false
	}
	return acc, true, approx
}

func (p *Program) isUnresolvedStringField(pkg *packages.Package, expr ast.Expr) bool {
	if pkg == nil || expr == nil {
		return false
	}
	sel, ok := unparen(expr).(*ast.SelectorExpr)
	if !ok {
		return false
	}
	v, ok := p.objectOf(pkg, sel).(*types.Var)
	if !ok || !v.IsField() {
		return false
	}
	return isStringType(v.Type())
}

func (p *Program) evalIdentString(pkg *packages.Package, id *ast.Ident, env map[string]string, visiting map[types.Object]bool, depth int) (string, bool) {
	if pkg == nil || pkg.TypesInfo == nil {
		if env != nil {
			if s, ok := env[id.Name]; ok {
				return s, true
			}
		}
		return "", false
	}
	obj := pkg.TypesInfo.ObjectOf(id)
	return p.evalObjectString(pkg, obj, env, visiting, depth, id.Pos())
}

func (p *Program) evalObjectString(pkg *packages.Package, obj types.Object, env map[string]string, visiting map[types.Object]bool, depth int, at token.Pos) (string, bool) {
	if obj == nil {
		return "", false
	}
	if c, ok := obj.(*types.Const); ok && c.Val().Kind() == constant.String {
		return constant.StringVal(c.Val()), true
	}
	pkgLevel := isPackageLevel(obj)
	rhs, hasInit := p.varInitAt(obj, at)
	if !hasInit {
		if s, ok := p.flagDefaults[obj]; ok {
			return s, true
		}
		if !pkgLevel && env != nil {
			if s, ok := env[obj.Name()]; ok {
				return s, true
			}
		}
		return "", false
	}
	if visiting == nil {
		visiting = make(map[types.Object]bool)
	}
	if visiting[obj] {
		return "", false
	}
	visiting[obj] = true
	initPkg := pkg
	if op := p.pkgOf(obj); op != nil {
		initPkg = op
	}
	initEnv := env
	if pkgLevel {
		initEnv = nil
	}
	s, ok := p.evalString(initPkg, rhs, initEnv, visiting, depth+1)
	delete(visiting, obj)
	return s, ok
}

func (p *Program) evalCallString(pkg *packages.Package, call *ast.CallExpr, env map[string]string, visiting map[types.Object]bool, depth int) (string, bool) {
	sc := p.resolveCall(pkg, call)
	if s, ok := p.evalKnownStringCall(pkg, call, sc, env, visiting, depth); ok {
		return s, true
	}
	if s, ok := p.evalFlagStringCall(pkg, call, sc, env, visiting, depth); ok {
		return s, true
	}
	if s, ok := p.evalKingpinStringCall(pkg, call, sc, env, visiting, depth); ok {
		return s, true
	}
	return p.evalHelperStringCall(pkg, call, env, visiting, depth)
}

func (p *Program) evalKnownStringCall(pkg *packages.Package, call *ast.CallExpr, sc staticCall, env map[string]string, visiting map[types.Object]bool, depth int) (string, bool) {
	switch {
	case p.callIs(pkg, call, sc, pkgStdPath, "Join") || p.callIs(pkg, call, sc, pkgFilepath, "Join"):
		parts := make([]string, 0, len(call.Args))
		for _, a := range call.Args {
			s, ok := p.evalString(pkg, a, env, visiting, depth+1)
			if !ok {
				return "", false
			}
			parts = append(parts, s)
		}
		return path.Join(parts...), true
	case p.callIs(pkg, call, sc, pkgFilepath, "ToSlash"):
		if len(call.Args) != 1 {
			return "", false
		}
		s, ok := p.evalString(pkg, call.Args[0], env, visiting, depth+1)
		if !ok {
			return "", false
		}
		return filepath.ToSlash(s), true
	case p.callIs(pkg, call, sc, pkgStrings, "TrimRight") ||
		p.callIs(pkg, call, sc, pkgStrings, "TrimLeft") ||
		p.callIs(pkg, call, sc, pkgStrings, "Trim") ||
		p.callIs(pkg, call, sc, pkgStrings, "TrimSuffix") ||
		p.callIs(pkg, call, sc, pkgStrings, "TrimPrefix"):
		if len(call.Args) < 2 {
			return "", false
		}
		s, ok1 := p.evalString(pkg, call.Args[0], env, visiting, depth+1)
		cut, ok2 := p.evalString(pkg, call.Args[1], env, visiting, depth+1)
		if !ok1 || !ok2 {
			return "", false
		}
		switch sc.Name {
		case "TrimRight":
			return strings.TrimRight(s, cut), true
		case "TrimLeft":
			return strings.TrimLeft(s, cut), true
		case "Trim":
			return strings.Trim(s, cut), true
		case "TrimSuffix":
			return strings.TrimSuffix(s, cut), true
		case "TrimPrefix":
			return strings.TrimPrefix(s, cut), true
		}
	case p.callIs(pkg, call, sc, pkgFmt, "Sprintf"):
		return p.evalSprintf(pkg, call, env, visiting, depth)
	case p.callIs(pkg, call, sc, pkgStrconv, "Itoa"):
		if len(call.Args) != 1 {
			return "", false
		}
		n, ok := p.evalInt(pkg, call.Args[0], env, visiting, depth+1)
		if !ok {
			return "", false
		}
		return strconv.Itoa(n), true
	case p.callIs(pkg, call, sc, pkgStrconv, "FormatInt"):
		if len(call.Args) != 2 {
			return "", false
		}
		n, ok := p.evalInt(pkg, call.Args[0], env, visiting, depth+1)
		if !ok {
			return "", false
		}
		base, ok := p.evalInt(pkg, call.Args[1], env, visiting, depth+1)
		if !ok || base < 2 || base > 36 {
			return "", false
		}
		return strconv.FormatInt(int64(n), base), true
	}
	return "", false
}

func (p *Program) evalSprintf(pkg *packages.Package, call *ast.CallExpr, env map[string]string, visiting map[types.Object]bool, depth int) (string, bool) {
	if len(call.Args) < 1 {
		return "", false
	}
	format, ok := p.evalString(pkg, call.Args[0], env, visiting, depth+1)
	if !ok {
		return "", false
	}
	args := make([]any, 0, len(call.Args)-1)
	for _, a := range call.Args[1:] {
		if isUnsignedIntExpr(pkg, a) {
			u, ok := p.evalUint64(pkg, a, env, visiting, depth+1)
			if !ok {
				return "", false
			}
			args = append(args, u)
			continue
		}
		if tv, ok := pkg.TypesInfo.Types[a]; ok && tv.Value != nil {
			if v := constantGoValue(tv.Value); v != nil {
				args = append(args, v)
				continue
			}
		}
		if s, ok := p.evalString(pkg, a, env, visiting, depth+1); ok {
			args = append(args, s)
			continue
		}
		if n, ok := p.evalInt(pkg, a, env, visiting, depth+1); ok {
			args = append(args, n)
			continue
		}
		return "", false
	}
	return sprintfSafe(format, args)
}

func sprintfSafe(format string, args []any) (out string, ok bool) {
	defer func() {
		if recover() != nil {
			out, ok = "", false
		}
	}()
	return fmt.Sprintf(format, args...), true
}

func constantGoValue(v constant.Value) any {
	if v == nil {
		return nil
	}
	switch v.Kind() {
	case constant.String:
		return constant.StringVal(v)
	case constant.Bool:
		return constant.BoolVal(v)
	case constant.Int:
		if n, ok := constantToInt(v); ok {
			return n
		}
		if i, exact := constant.Int64Val(v); exact {
			return i
		}
	case constant.Float:
		if f, exact := constant.Float64Val(v); exact {
			return f
		}
	case constant.Unknown, constant.Complex:
		// Not usable in route paths.
	}
	return nil
}

func (p *Program) evalFlagStringCall(pkg *packages.Package, call *ast.CallExpr, sc staticCall, env map[string]string, visiting map[types.Object]bool, depth int) (string, bool) {
	if !isFlagOrPflagPkg(sc.PkgPath) && sc.PkgPath != "" {
		return "", false
	}
	if sc.Name != "String" {
		return "", false
	}
	if sc.PkgPath == "" && !p.callIs(pkg, call, sc, pkgFlag, "String") && !p.callIs(pkg, call, sc, pkgPflag, "String") {
		return "", false
	}
	if len(call.Args) < 2 {
		return "", false
	}
	return p.evalString(pkg, call.Args[1], env, visiting, depth+1)
}

func (p *Program) evalKingpinStringCall(pkg *packages.Package, call *ast.CallExpr, sc staticCall, env map[string]string, visiting map[types.Object]bool, depth int) (string, bool) {
	if sc.Name != "String" || !isKingpinPkg(sc.PkgPath) {
		return "", false
	}
	return p.kingpinDefault(pkg, call, env, visiting, depth)
}

func (p *Program) kingpinDefault(pkg *packages.Package, call *ast.CallExpr, env map[string]string, visiting map[types.Object]bool, depth int) (string, bool) {
	var (
		def         string
		seenDefault bool
		defaultOK   = true
		sawKingpin  bool
		seenObj     = map[types.Object]bool{}
	)
	for n := 0; call != nil && n < 32; n++ {
		sc := p.resolveCall(pkg, call)
		if isKingpinPkg(sc.PkgPath) {
			sawKingpin = true
		}
		if sc.Name == "Default" && !seenDefault {
			seenDefault = true
			if len(sc.Args) < 1 {
				defaultOK = false
			} else if s, ok := p.evalString(pkg, sc.Args[0], env, visiting, depth+1); ok {
				def = s
			} else {
				defaultOK = false
			}
		}
		recv := unparen(sc.RecvExpr)
		if next, ok := recv.(*ast.CallExpr); ok {
			call = next
			continue
		}
		obj := p.objectOf(pkg, recv)
		if obj == nil {
			break
		}
		if _, isPkg := obj.(*types.PkgName); isPkg {
			break
		}
		if seenObj[obj] {
			if !seenDefault {
				return "", false
			}
			break
		}
		seenObj[obj] = true
		rhs, ok := p.varInitAt(obj, recv.Pos())
		if !ok {
			if _, isVar := obj.(*types.Var); isVar && !seenDefault {
				return "", false
			}
			break
		}
		next, ok := unparen(rhs).(*ast.CallExpr)
		if !ok {
			if _, isVar := obj.(*types.Var); isVar && !seenDefault {
				return "", false
			}
			break
		}
		call = next
	}
	if !sawKingpin {
		return "", false
	}
	if seenDefault && !defaultOK {
		return "", false
	}
	return def, true
}

func (p *Program) evalHelperStringCall(pkg *packages.Package, call *ast.CallExpr, env map[string]string, visiting map[types.Object]bool, depth int) (string, bool) {
	obj := p.objectOf(pkg, call.Fun)
	fn, ok := obj.(*types.Func)
	if !ok {
		return "", false
	}
	sig, ok := fn.Type().(*types.Signature)
	if !ok || sig.Recv() != nil || sig.Results() == nil || sig.Results().Len() != 1 {
		return "", false
	}
	if !isStringType(sig.Results().At(0).Type()) {
		return "", false
	}
	if fn.Pkg() != nil {
		switch fn.Pkg().Path() {
		case pkgStdPath, pkgFilepath, pkgStrings, pkgFmt, pkgFlag, pkgPflag, pkgStrconv:
			return "", false
		}
		if isKingpinPkg(fn.Pkg().Path()) {
			return "", false
		}
	}
	if visiting == nil {
		visiting = make(map[types.Object]bool)
	}
	if visiting[fn] {
		return "", false
	}
	pkg2, decl := p.findFuncDecl(fn)
	if decl == nil || decl.Body == nil {
		return "", false
	}
	if pkg2 == nil {
		pkg2 = pkg
	}
	visiting[fn] = true
	defer delete(visiting, fn)

	newEnv := make(map[string]string)
	var names []string
	if decl.Type != nil && decl.Type.Params != nil {
		for _, field := range decl.Type.Params.List {
			for _, n := range field.Names {
				names = append(names, n.Name)
			}
		}
	}
	for i, arg := range call.Args {
		if i >= len(names) {
			break
		}
		if names[i] == "" || names[i] == "_" {
			continue
		}
		if s, ok := p.evalString(pkg, arg, env, visiting, depth+1); ok {
			newEnv[names[i]] = s
		}
	}

	var (
		result    string
		have      bool
		failed    bool
		different bool
	)
	forEachTopReturn(decl.Body, func(ret *ast.ReturnStmt) {
		if failed || different || len(ret.Results) != 1 {
			if len(ret.Results) != 1 {
				failed = true
			}
			return
		}
		s, ok := p.evalString(pkg2, ret.Results[0], newEnv, visiting, depth+1)
		if !ok {
			failed = true
			return
		}
		if !have {
			result = s
			have = true
			return
		}
		if s != result {
			different = true
		}
	})
	if failed || different || !have {
		return "", false
	}
	return result, true
}

func forEachTopReturn(body *ast.BlockStmt, fn func(*ast.ReturnStmt)) {
	if body == nil {
		return
	}
	ast.Inspect(body, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.ReturnStmt:
			fn(x)
		}
		return true
	})
}

func (p *Program) callIs(pkg *packages.Package, call *ast.CallExpr, sc staticCall, pkgPath, name string) bool {
	if sc.Name != name {
		return false
	}
	if sc.PkgPath == pkgPath {
		return true
	}
	if sc.PkgPath != "" {
		return false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	return p.isPkgName(pkg, sel.X, pkgPath)
}

func localStringEnv(fn ast.Node, before token.Pos) map[string]string {
	env := make(map[string]string)
	var body *ast.BlockStmt
	switch n := fn.(type) {
	case *ast.FuncDecl:
		body = n.Body
	case *ast.FuncLit:
		body = n.Body
	}
	if body == nil {
		return env
	}
	ast.Inspect(body, func(n ast.Node) bool {
		if n != nil && before.IsValid() && n.Pos() >= before {
			return false
		}
		switch stmt := n.(type) {
		case *ast.AssignStmt:
			for i, lhs := range stmt.Lhs {
				ident, ok := lhs.(*ast.Ident)
				if !ok || ident.Name == "_" {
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
				if lit, ok := rhs.(*ast.BasicLit); ok && lit.Kind == token.STRING {
					if s, err := strconv.Unquote(lit.Value); err == nil {
						env[ident.Name] = s
					}
				}
			}
		case *ast.ValueSpec:
			for i, name := range stmt.Names {
				if i < len(stmt.Values) {
					if lit, ok := stmt.Values[i].(*ast.BasicLit); ok && lit.Kind == token.STRING {
						if s, err := strconv.Unquote(lit.Value); err == nil {
							env[name.Name] = s
						}
					}
				}
			}
		}
		return true
	})
	return env
}

func exprString(fset *token.FileSet, expr ast.Expr) string {
	if expr == nil || fset == nil {
		return ""
	}
	var buf strings.Builder
	if err := printer.Fprint(&buf, fset, expr); err != nil {
		return ""
	}
	return strings.Join(strings.Fields(buf.String()), " ")
}

func commentBefore(file *ast.File, pos token.Pos, fset *token.FileSet) string {
	if file == nil || fset == nil || !pos.IsValid() {
		return ""
	}
	tf := fset.File(pos)
	if tf == nil || !fileContainsPos(tf, pos) {
		return ""
	}
	stmtPos := enclosingRegistrationStmtPos(file, pos)
	if !stmtPos.IsValid() || !fileContainsPos(tf, stmtPos) {
		stmtPos = pos
	}
	line := tf.Line(stmtPos)
	if line < 1 {
		return ""
	}
	var best string
	var bestLine int
	for _, cg := range file.Comments {
		if cg == nil || len(cg.List) == 0 {
			continue
		}
		// Same-file and end-line proximity on the raw group, before
		// leadingDocComments (which may walk the file per comment). Dropping
		// leading trailing-inline comments never changes a group's end.
		endPos := cg.End()
		if !endPos.IsValid() {
			continue
		}
		endFile := fset.File(endPos)
		if endFile == nil || endFile != tf || !fileContainsPos(tf, endPos) {
			continue
		}
		end := tf.Line(endPos)
		if end >= line {
			continue
		}
		// Adjacent or immediately above the statement (allow a blank line).
		if line-end > 2 {
			continue
		}
		docs := leadingDocComments(file, cg, fset)
		if docs == nil {
			continue
		}
		docEnd := docs.End()
		if !docEnd.IsValid() {
			continue
		}
		if hasCodeBetween(file, docEnd, stmtPos, fset) {
			continue
		}
		if end >= bestLine {
			bestLine = end
			best = strings.TrimSpace(docs.Text())
		}
	}
	return firstSentence(best)
}

// enclosingRegistrationStmtPos is the start of the statement that contains
// pos (AssignStmt, DeclStmt, ReturnStmt, ExprStmt). Callers pass a nested
// call position; comments sit above the statement, not the inner call.
func enclosingRegistrationStmtPos(file *ast.File, pos token.Pos) token.Pos {
	if file == nil || !pos.IsValid() {
		return pos
	}
	var found ast.Node
	ast.Inspect(file, func(n ast.Node) bool {
		if n == nil {
			return false
		}
		if n.Pos() > pos || pos > n.End() {
			return false
		}
		switch n.(type) {
		case *ast.AssignStmt, *ast.ExprStmt, *ast.ReturnStmt, *ast.DeclStmt:
			found = n
		}
		return true
	})
	if found != nil {
		return found.Pos()
	}
	return pos
}

// leadingDocComments returns the comments in cg that can document a following
// statement. Trailing inline comments (// or /* */ that share a line with
// preceding code) are dropped. Go groups a trailing comment with an own-line
// comment on the next line when there is no blank line; the own-line part may
// still document the next statement.
func leadingDocComments(file *ast.File, cg *ast.CommentGroup, fset *token.FileSet) *ast.CommentGroup {
	if cg == nil || len(cg.List) == 0 {
		return nil
	}
	start := 0
	for start < len(cg.List) {
		c := cg.List[start]
		if c == nil || !c.Pos().IsValid() {
			start++
			continue
		}
		if trailingInlineComment(file, c.Pos(), fset) {
			start++
			continue
		}
		break
	}
	if start >= len(cg.List) {
		return nil
	}
	if start == 0 {
		return cg
	}
	return &ast.CommentGroup{List: cg.List[start:]}
}

// trailingInlineComment reports whether pos is a comment that starts on a line
// that already has non-comment code before it (a trailing // or /* */).
func trailingInlineComment(file *ast.File, pos token.Pos, fset *token.FileSet) bool {
	if file == nil || fset == nil || !pos.IsValid() {
		return false
	}
	tf := fset.File(pos)
	if tf == nil || !fileContainsPos(tf, pos) {
		return false
	}
	line := tf.Line(pos)
	if line < 1 || line > tf.LineCount() {
		return false
	}
	lineStart := tf.LineStart(line)
	if !fileContainsPos(tf, lineStart) {
		return false
	}
	lineStartOff := tf.Offset(lineStart)
	commentOff := tf.Offset(pos)
	if lineStartOff < 0 || commentOff < lineStartOff || commentOff > tf.Size() {
		return false
	}
	found := false
	ast.Inspect(file, func(n ast.Node) bool {
		if found || n == nil {
			return false
		}
		switch n.(type) {
		case *ast.File, *ast.CommentGroup, *ast.Comment:
			return true
		}
		end := n.End()
		if end.IsValid() && fileContainsPos(tf, end) {
			endOff := tf.Offset(end)
			if endOff > 0 {
				lastOff := endOff - 1
				if lastOff >= lineStartOff && lastOff < commentOff {
					found = true
					return false
				}
			}
		}
		// default: in switch/select has no node ending on that line; the
		// keyword and colon are not themselves nodes.
		var colon token.Pos
		switch c := n.(type) {
		case *ast.CaseClause:
			colon = c.Colon
		case *ast.CommClause:
			colon = c.Colon
		}
		if colon.IsValid() && fileContainsPos(tf, colon) {
			off := tf.Offset(colon)
			if off >= lineStartOff && off < commentOff {
				found = true
				return false
			}
		}
		return true
	})
	return found
}

func fileContainsPos(tf *token.File, pos token.Pos) bool {
	if tf == nil || !pos.IsValid() {
		return false
	}
	off := int(pos) - tf.Base()
	return off >= 0 && off <= tf.Size()
}

// hasCodeBetween reports whether any AST node starts after afterPos and before
// beforePos, i.e. a statement sits between a comment and the documented node.
func hasCodeBetween(file *ast.File, afterPos, beforePos token.Pos, fset *token.FileSet) bool {
	if file == nil || fset == nil || !afterPos.IsValid() || !beforePos.IsValid() || afterPos >= beforePos {
		return false
	}
	tf := fset.File(beforePos)
	if tf == nil {
		return false
	}
	found := false
	ast.Inspect(file, func(n ast.Node) bool {
		if found || n == nil {
			return false
		}
		switch n.(type) {
		case *ast.File, *ast.CommentGroup, *ast.Comment:
			return true
		}
		p := n.Pos()
		if !p.IsValid() || !fileContainsPos(tf, p) {
			return true
		}
		if p > afterPos && p < beforePos {
			found = true
			return false
		}
		return true
	})
	return found
}

func firstSentence(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	// Drop build-tag / directive comments.
	if strings.HasPrefix(s, "+build") || strings.HasPrefix(s, "go:build") {
		return ""
	}
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return strings.TrimSpace(s)
}
