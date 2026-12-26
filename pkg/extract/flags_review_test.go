package extract

import (
	"go/ast"
	"go/types"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/tools/go/packages"
)

func loadReviewPkg(t *testing.T, src string) (*Program, *packages.Package) {
	t.Helper()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/flagreview\n\ngo 1.22\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "main.go"), []byte(src), 0o644))
	prog, err := Load([]string{dir})
	require.NoError(t, err)
	for _, p := range prog.pkgs {
		if p.Name == "main" {
			return prog, p
		}
	}
	t.Fatal("main package not found")
	return nil, nil
}

func blankUseIdent(t *testing.T, pkg *packages.Package, name string) *ast.Ident {
	t.Helper()
	var found *ast.Ident
	for _, file := range pkg.Syntax {
		ast.Inspect(file, func(n ast.Node) bool {
			as, ok := n.(*ast.AssignStmt)
			if !ok || len(as.Lhs) != 1 || len(as.Rhs) != 1 {
				return true
			}
			lhs, ok := as.Lhs[0].(*ast.Ident)
			if !ok || lhs.Name != "_" {
				return true
			}
			id, ok := as.Rhs[0].(*ast.Ident)
			if !ok || id.Name != name {
				return true
			}
			found = id
			return false
		})
	}
	require.NotNil(t, found, "blank use of %s", name)
	return found
}

func TestIndexCallAddrMutationsCopyDeleteClear(t *testing.T) {
	t.Parallel()
	src := `package main

func f() {
	m := map[string]string{"a": "x"}
	delete(m, "a")
	_ = m

	s := []int{1}
	copy(s, []int{2})
	_ = s

	c := map[string]int{"a": 1}
	clear(c)
	_ = c

	plain := map[string]int{"a": 1}
	_ = map[string]int(plain)
	_ = plain
}

func user() {
	delete := func(m map[string]string, k string) {}
	copy := func(dst, src []int) int { return 0 }
	clear := func(m map[string]int) {}

	dm := map[string]string{"a": "x"}
	delete(dm, "a")
	_ = dm

	cs := []int{1}
	copy(cs, []int{2})
	_ = cs

	cm := map[string]int{"a": 1}
	clear(cm)
	_ = cm
}
`
	prog, pkg := loadReviewPkg(t, src)

	assertMutated := func(name string, want bool) {
		t.Helper()
		id := blankUseIdent(t, pkg, name)
		obj := pkg.TypesInfo.ObjectOf(id)
		require.NotNil(t, obj, name)
		require.Equal(t, want, prog.aggregateMutated(obj, id.Pos()), name)
	}

	assertMutated("m", true)
	assertMutated("s", true)
	assertMutated("c", true)
	assertMutated("plain", false)
	assertMutated("dm", false)
	assertMutated("cs", false)
	assertMutated("cm", false)
}

func TestWalkMutateBranchAssignedPointer(t *testing.T) {
	t.Parallel()
	src := `package main

type T struct{ F int }

func f(c bool) {
	a := T{F: 5}
	b := T{F: 6}
	var p *T
	if c {
		p = &a
	} else {
		p = &b
	}
	p.F = 1
	_ = a
	_ = b
}
`
	prog, pkg := loadReviewPkg(t, src)

	idA := blankUseIdent(t, pkg, "a")
	objA := pkg.TypesInfo.ObjectOf(idA)
	require.NotNil(t, objA)
	require.True(t, prog.aggregateMutated(objA, idA.Pos()), "branch-assigned pointer write must invalidate a")

	idB := blankUseIdent(t, pkg, "b")
	objB := pkg.TypesInfo.ObjectOf(idB)
	require.NotNil(t, objB)
	require.True(t, prog.aggregateMutated(objB, idB.Pos()), "branch-assigned pointer write must invalidate b")

	var pObj types.Object
	var writePos ast.Node
	for _, file := range pkg.Syntax {
		ast.Inspect(file, func(n ast.Node) bool {
			as, ok := n.(*ast.AssignStmt)
			if !ok || len(as.Lhs) != 1 {
				return true
			}
			sel, ok := as.Lhs[0].(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "F" {
				return true
			}
			writePos = as
			if id, ok := sel.X.(*ast.Ident); ok {
				pObj = pkg.TypesInfo.ObjectOf(id)
			}
			return true
		})
	}
	require.NotNil(t, pObj)
	require.NotNil(t, writePos)

	latest, ok := prog.varInitAt(pObj, writePos.Pos())
	require.True(t, ok)
	un, ok := latest.(*ast.UnaryExpr)
	require.True(t, ok)
	id, ok := un.X.(*ast.Ident)
	require.True(t, ok)
	require.Equal(t, "b", id.Name, "varInitAt must still return only the latest initializer")

	inits := prog.varInitExprsBefore(pObj, writePos.Pos())
	require.Len(t, inits, 2, "mutation walking sees both branch assignments")
}
