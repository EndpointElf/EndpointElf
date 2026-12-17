package extract

import (
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"strconv"
	"strings"

	"golang.org/x/tools/go/packages"
)

func (p *Program) stringValue(pkg *packages.Package, expr ast.Expr) (string, bool) {
	return p.stringValueEnv(pkg, expr, nil)
}

func (p *Program) stringValueEnv(pkg *packages.Package, expr ast.Expr, env map[string]string) (string, bool) {
	if expr == nil {
		return "", false
	}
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
		if env != nil {
			if s, ok := env[e.Name]; ok {
				return s, true
			}
		}
		if obj := pkg.TypesInfo.ObjectOf(e); obj != nil {
			if c, ok := obj.(*types.Const); ok && c.Val().Kind() == constant.String {
				return constant.StringVal(c.Val()), true
			}
		}
	case *ast.SelectorExpr:
		if obj := pkg.TypesInfo.ObjectOf(e.Sel); obj != nil {
			if c, ok := obj.(*types.Const); ok && c.Val().Kind() == constant.String {
				return constant.StringVal(c.Val()), true
			}
		}
	case *ast.BinaryExpr:
		if e.Op == token.ADD {
			left, ok1 := p.stringValueEnv(pkg, e.X, env)
			right, ok2 := p.stringValueEnv(pkg, e.Y, env)
			if ok1 && ok2 {
				return left + right, true
			}
		}
	case *ast.CallExpr:
		if p.isFmtSprintf(pkg, e) && len(e.Args) >= 1 {
			// Only fold sprintf when every arg after the format is a known string.
			format, ok := p.stringValueEnv(pkg, e.Args[0], env)
			if !ok || strings.Contains(format, "%") && !sprintfAllLiteral(format) {
				return "", false
			}
			if !strings.Contains(format, "%") && len(e.Args) == 1 {
				return format, true
			}
		}
	case *ast.ParenExpr:
		return p.stringValueEnv(pkg, e.X, env)
	}
	return "", false
}

func (p *Program) isFmtSprintf(pkg *packages.Package, call *ast.CallExpr) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Sprintf" {
		return false
	}
	return p.isPkgName(pkg, sel.X, "fmt")
}

func sprintfAllLiteral(format string) bool {
	return !strings.ContainsRune(format, '%')
}

func localStringEnv(fn ast.Node) map[string]string {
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

func commentBefore(file *ast.File, pos token.Pos, fset *token.FileSet) string {
	if file == nil || fset == nil || !pos.IsValid() {
		return ""
	}
	line := fset.Position(pos).Line
	var best string
	var bestLine int
	for _, cg := range file.Comments {
		end := fset.Position(cg.End()).Line
		if end >= line {
			continue
		}
		// Adjacent or immediately above the statement (allow a blank line).
		if line-end > 2 {
			continue
		}
		if end >= bestLine {
			bestLine = end
			best = strings.TrimSpace(cg.Text())
		}
	}
	return firstSentence(best)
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
