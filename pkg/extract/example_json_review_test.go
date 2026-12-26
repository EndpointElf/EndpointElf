package extract

import (
	"go/ast"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/tools/go/packages"
)

func TestJSONVarInitRejectsInstanceFields(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/jsonvar\n\ngo 1.22\n"), 0o644))
	require.NoError(t, os.Mkdir(filepath.Join(dir, "other"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "other", "other.go"), []byte("package other\n\nvar PkgName = \"frompkg\"\n"), 0o644))
	src := `package main

import "example.com/jsonvar/other"

type Named struct{ Name string }

var pkgInst = Named{Name: "pkg"}

func f() {
	var a, b Named
	a.Name = "first"
	b.Name = "second"
	_ = Named{Name: a.Name}
	_ = Named{Name: pkgInst.Name}
	_ = Named{Name: other.PkgName}
}
`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "main.go"), []byte(src), 0o644))
	prog, err := Load([]string{dir})
	require.NoError(t, err)
	require.NotEmpty(t, prog.pkgs)
	var pkg *packages.Package
	for _, p := range prog.pkgs {
		if p.Name == "main" {
			pkg = p
			break
		}
	}
	require.NotNil(t, pkg)

	var fieldSel, instSel, pkgVarSel *ast.SelectorExpr
	for _, file := range pkg.Syntax {
		ast.Inspect(file, func(n ast.Node) bool {
			kv, ok := n.(*ast.KeyValueExpr)
			if !ok {
				return true
			}
			sel, ok := kv.Value.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			id, ok := sel.X.(*ast.Ident)
			if !ok {
				return true
			}
			switch id.Name {
			case "a":
				fieldSel = sel
			case "pkgInst":
				instSel = sel
			case "other":
				pkgVarSel = sel
			}
			return true
		})
	}
	require.NotNil(t, fieldSel)
	require.NotNil(t, instSel)
	require.NotNil(t, pkgVarSel)

	_, _, ok := jsonVarInit(prog, pkg, fieldSel)
	require.False(t, ok, "instance field selector must not resolve via shared field object")
	_, _, ok = jsonVarInit(prog, pkg, instSel)
	require.False(t, ok, "package instance field selector must not resolve")
	obj, rhs, ok := jsonVarInit(prog, pkg, pkgVarSel)
	require.True(t, ok, "package-level var selector must still resolve")
	require.NotNil(t, obj)
	require.NotNil(t, rhs)
}

func TestJSONIfaceNamedConstantNonNil(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/jsonconst\n\ngo 1.22\n"), 0o644))
	src := `package main

const zero = 0
const cfalse = false
const pkgZero = zero

func f() {
	var i any
	i = zero
	i = cfalse
	i = pkgZero
	i = 0
	i = nil
	_ = i
}
`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "main.go"), []byte(src), 0o644))
	prog, err := Load([]string{dir})
	require.NoError(t, err)
	require.NotEmpty(t, prog.pkgs)
	pkg := prog.pkgs[0]

	var zeroIdent, falseIdent, pkgZeroIdent, nilIdent *ast.Ident
	var litZero ast.Expr
	for _, file := range pkg.Syntax {
		ast.Inspect(file, func(n ast.Node) bool {
			as, ok := n.(*ast.AssignStmt)
			if !ok || len(as.Lhs) != 1 || len(as.Rhs) != 1 {
				return true
			}
			lhs, ok := as.Lhs[0].(*ast.Ident)
			if !ok || lhs.Name != "i" {
				return true
			}
			switch v := as.Rhs[0].(type) {
			case *ast.Ident:
				switch v.Name {
				case "zero":
					zeroIdent = v
				case "cfalse":
					falseIdent = v
				case "pkgZero":
					pkgZeroIdent = v
				case "nil":
					nilIdent = v
				}
			case *ast.BasicLit:
				litZero = v
			}
			return true
		})
	}
	require.NotNil(t, zeroIdent)
	require.NotNil(t, falseIdent)
	require.NotNil(t, pkgZeroIdent)
	require.NotNil(t, nilIdent)
	require.NotNil(t, litZero)

	require.True(t, jsonIfaceExprProvenNonNil(pkg, zeroIdent))
	require.True(t, jsonIfaceExprProvenNonNil(pkg, falseIdent))
	require.True(t, jsonIfaceExprProvenNonNil(pkg, pkgZeroIdent))
	require.True(t, jsonIfaceExprProvenNonNil(pkg, litZero))
	require.False(t, jsonIfaceExprProvenNonNil(pkg, nilIdent))
}

func TestJSONNilTypeEmitsJSONNull(t *testing.T) {
	t.Parallel()
	require.True(t, jsonNilTypeEmitsJSONNull(types.NewPointer(types.Typ[types.Int])))
	require.True(t, jsonNilTypeEmitsJSONNull(types.NewSlice(types.Typ[types.Int])))
	require.False(t, jsonNilTypeEmitsJSONNull(types.NewChan(types.SendRecv, types.Typ[types.Int])))
	require.False(t, jsonNilTypeEmitsJSONNull(nil))

	pkg := types.NewPackage("p", "p")
	results := jsonByteSliceAndErrorResults()
	named := types.NewNamed(types.NewTypeName(0, pkg, "S", nil), types.NewSlice(types.Typ[types.Int]), nil)
	sig := types.NewSignatureType(
		types.NewVar(token.NoPos, pkg, "", named),
		nil, nil, nil,
		types.NewTuple(
			types.NewVar(token.NoPos, nil, "", results[0]),
			types.NewVar(token.NoPos, nil, "", results[1]),
		),
		false,
	)
	named.AddMethod(types.NewFunc(token.NoPos, pkg, "MarshalJSON", sig))
	require.False(t, jsonNilTypeEmitsJSONNull(named))
}

func TestJSONConcreteVarWalksInterfaceChain(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/jsonchain\n\ngo 1.22\n"), 0o644))
	src := `package main

type S []int

func (S) MarshalJSON() ([]byte, error) { return []byte(` + "`" + `"not-null"` + "`" + `), nil }

func f() {
	var m S = nil
	var i any = m
	_ = struct{ I any }{I: i}

	var n []int = nil
	var j any = n
	_ = struct{ I any }{I: j}

	var k any = nil
	_ = struct{ I any }{I: k}

	var p *int = nil
	_ = struct{ I any }{I: p}
}
`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "main.go"), []byte(src), 0o644))
	prog, err := Load([]string{dir})
	require.NoError(t, err)
	require.NotEmpty(t, prog.pkgs)
	pkg := prog.pkgs[0]

	fieldVal := map[string]ast.Expr{}
	for _, file := range pkg.Syntax {
		ast.Inspect(file, func(n ast.Node) bool {
			kv, ok := n.(*ast.KeyValueExpr)
			if !ok {
				return true
			}
			key, ok := kv.Key.(*ast.Ident)
			if !ok || key.Name != "I" {
				return true
			}
			id, ok := kv.Value.(*ast.Ident)
			if !ok {
				return true
			}
			fieldVal[id.Name] = kv.Value
			return true
		})
	}
	require.Contains(t, fieldVal, "i")
	require.Contains(t, fieldVal, "j")
	require.Contains(t, fieldVal, "k")
	require.Contains(t, fieldVal, "p")

	v := jsonConcreteVar(prog, pkg, fieldVal["i"])
	require.NotNil(t, v)
	require.Equal(t, "m", v.Name())
	require.False(t, isInterfaceType(v.Type()))
	require.False(t, jsonNilTypeEmitsJSONNull(v.Type()), "named marshaler slice must stay unresolved")

	v = jsonConcreteVar(prog, pkg, fieldVal["j"])
	require.NotNil(t, v)
	require.Equal(t, "n", v.Name())
	require.True(t, jsonNilTypeEmitsJSONNull(v.Type()), "plain []int nil boxed in any emits JSON null")

	require.Nil(t, jsonConcreteVar(prog, pkg, fieldVal["k"]), "nil initializer from an interface var falls through")

	v = jsonConcreteVar(prog, pkg, fieldVal["p"])
	require.NotNil(t, v)
	require.Equal(t, "p", v.Name())
	require.True(t, jsonNilTypeEmitsJSONNull(v.Type()))
}
