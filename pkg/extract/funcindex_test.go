package extract

import (
	"go/ast"
	"go/types"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/tools/go/packages"
)

func TestFindFuncDecl_Index(t *testing.T) {
	prog, err := LoadWithOptions([]string{filepath.Join("testdata", "stdlib", "funcindex")}, Options{})
	require.NoError(t, err)
	require.NotEmpty(t, prog.pkgs)
	pkg := prog.pkgs[0]
	require.NotNil(t, prog.funcDeclByObj)
	require.NotNil(t, prog.funcDeclByPos)

	pingObj := pkg.Types.Scope().Lookup("ping")
	ping, ok := pingObj.(*types.Func)
	require.True(t, ok)
	gotPkg, pingDecl := prog.findFuncDecl(ping)
	require.Equal(t, pkg, gotPkg)
	require.NotNil(t, pingDecl)
	require.Equal(t, "ping", pingDecl.Name.Name)
	require.Equal(t, pingDecl, prog.funcDeclByObj[ping].decl)
	require.Equal(t, pingDecl, prog.funcDeclByPos[ping.Pos()].decl)

	boxObj := pkg.Types.Scope().Lookup("Box")
	boxTN, ok := boxObj.(*types.TypeName)
	require.True(t, ok)
	boxNamed, ok := boxTN.Type().(*types.Named)
	require.True(t, ok)
	put := lookupMethod(types.NewPointer(boxNamed), "Put")
	require.NotNil(t, put)
	_, putDecl := prog.findFuncDecl(put)
	require.NotNil(t, putDecl)
	require.Equal(t, "Put", putDecl.Name.Name)
	require.NotNil(t, putDecl.Recv)

	slotObj := pkg.Types.Scope().Lookup("Slot")
	slotTN, ok := slotObj.(*types.TypeName)
	require.True(t, ok)
	slotNamed, ok := slotTN.Type().(*types.Named)
	require.True(t, ok)
	inst, err := types.Instantiate(nil, slotNamed, []types.Type{types.Typ[types.String]}, true)
	require.NoError(t, err)
	store := lookupMethod(inst, "Store")
	require.NotNil(t, store)
	_, storeDecl := prog.findFuncDecl(store)
	require.NotNil(t, storeDecl)
	require.Equal(t, "Store", storeDecl.Name.Name)

	origin := store.Origin()
	require.NotNil(t, origin)
	if origin != store {
		require.Equal(t, storeDecl, prog.funcDeclByObj[origin].decl)
		_, originDecl := prog.findFuncDecl(origin)
		require.Equal(t, storeDecl, originDecl)
	}
	require.Equal(t, storeDecl, prog.funcDeclByPos[store.Pos()].decl)
}

func TestInspectHandler_Cache(t *testing.T) {
	prog, err := LoadWithOptions([]string{filepath.Join("testdata", "stdlib", "funcindex")}, Options{})
	require.NoError(t, err)

	pkg, ident := findIdentUse(t, prog, "ping")
	schemas := map[string]*Schema{}
	info1 := prog.inspectHandler(pkg, ident, schemas)
	require.NotEmpty(t, prog.handlerInspectCache)
	require.True(t, handlerHasStatus(info1, 204))

	info2 := prog.inspectHandler(pkg, ident, schemas)
	require.Equal(t, info1.responses, info2.responses)
	require.Equal(t, info1.params, info2.params)

	key, ok := prog.handlerInspectCacheKey(pkg, ident, "", methodKnow{})
	require.True(t, ok)
	_, hit := prog.handlerInspectCache[key]
	require.True(t, hit)

	filtered, ok := prog.handlerInspectCacheKey(pkg, ident, "GET", methodKnow{})
	require.True(t, ok)
	require.NotEqual(t, key, filtered)

	prog.statusBindStack = append(prog.statusBindStack, map[types.Object]int{})
	_, ok = prog.handlerInspectCacheKey(pkg, ident, "", methodKnow{})
	require.False(t, ok)
	prog.statusBindStack = nil

	prog.factoryStrStack = append(prog.factoryStrStack, map[types.Object]string{})
	_, ok = prog.handlerInspectCacheKey(pkg, ident, "", methodKnow{})
	require.False(t, ok)
	prog.factoryStrStack = nil

	sentinel := handlerInspectKey{filter: "SENTINEL"}
	prog.handlerInspectCache[sentinel] = handlerInfo{}
	if prog.queryHelperCache == nil {
		prog.queryHelperCache = map[string]queryHelperResult{}
	}
	prog.queryHelperCache["SENTINEL"] = queryHelperResult{}
	if prog.chiHandlerInitCache == nil {
		prog.chiHandlerInitCache = map[types.Object]chiHandlerInitHit{}
	}
	pingObj := prog.objectOf(pkg, ident)
	require.NotNil(t, pingObj)
	prog.chiHandlerInitCache[pingObj] = chiHandlerInitHit{ok: true}

	_, err = prog.Extract(Options{Engine: "stdlib"})
	require.NoError(t, err)
	_, still := prog.handlerInspectCache[sentinel]
	require.False(t, still, "Extract must drop the previous inspect cache")
	_, stillQuery := prog.queryHelperCache["SENTINEL"]
	require.False(t, stillQuery, "Extract must drop the previous query helper cache")
	_, stillInit := prog.chiHandlerInitCache[pingObj]
	require.False(t, stillInit, "Extract must drop the previous chi handler init cache")
}

func TestInspectHandler_SharedHelperCache(t *testing.T) {
	prog, err := LoadWithOptions([]string{filepath.Join("testdata", "stdlib", "funcindex")}, Options{})
	require.NoError(t, err)

	pkg, pingIdent := findIdentUse(t, prog, "ping")
	_, pongIdent := findIdentUse(t, prog, "pong")
	schemas := map[string]*Schema{}
	pingInfo := prog.inspectHandler(pkg, pingIdent, schemas)
	require.True(t, handlerHasStatus(pingInfo, 204))

	pongInfo := prog.inspectHandler(pkg, pongIdent, schemas)
	require.Equal(t, pingInfo.responses, pongInfo.responses)
	require.True(t, handlerHasStatus(pongInfo, 204))
}

func TestInspectHandler_GenericInstantiationNotCached(t *testing.T) {
	prog, err := LoadWithOptions([]string{filepath.Join("testdata", "chi", "genhandle")}, Options{})
	require.NoError(t, err)

	var pkg *packages.Package
	var insts []*ast.IndexExpr
	for _, pk := range prog.pkgs {
		if pk == nil || pk.TypesInfo == nil {
			continue
		}
		for _, file := range pk.Syntax {
			ast.Inspect(file, func(n ast.Node) bool {
				idx, ok := n.(*ast.IndexExpr)
				if !ok {
					return true
				}
				id, ok := unparen(idx.X).(*ast.Ident)
				if !ok || id.Name != "handle" {
					return true
				}
				pkg = pk
				insts = append(insts, idx)
				return true
			})
		}
	}
	require.GreaterOrEqual(t, len(insts), 2)
	_, ok1 := prog.handlerInspectCacheKey(pkg, insts[0], "", methodKnow{})
	_, ok2 := prog.handlerInspectCacheKey(pkg, insts[1], "", methodKnow{})
	require.False(t, ok1, "handle[string] must not share an inspect cache key")
	require.False(t, ok2, "handle[int] must not share an inspect cache key")

	_, okOrigin := prog.handlerInspectCacheKey(pkg, insts[0].X, "", methodKnow{})
	require.False(t, okOrigin, "unresolved generic handle must not be cached")
}

func TestInspectHandler_ReassignedVarKeys(t *testing.T) {
	prog, err := LoadWithOptions([]string{filepath.Join("testdata", "stdlib", "funcindex")}, Options{})
	require.NoError(t, err)
	var pkg *packages.Package
	var uses []*ast.Ident
	for _, pk := range prog.pkgs {
		if pk == nil || pk.TypesInfo == nil {
			continue
		}
		for _, file := range pk.Syntax {
			ast.Inspect(file, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok || len(call.Args) < 2 {
					return true
				}
				id, ok := unparen(call.Args[len(call.Args)-1]).(*ast.Ident)
				if !ok || id.Name != "h" || pk.TypesInfo.Uses[id] == nil {
					return true
				}
				pkg = pk
				uses = append(uses, id)
				return true
			})
		}
	}
	require.GreaterOrEqual(t, len(uses), 2)
	key1, ok1 := prog.handlerInspectCacheKey(pkg, uses[0], "", methodKnow{})
	key2, ok2 := prog.handlerInspectCacheKey(pkg, uses[1], "", methodKnow{})
	require.True(t, ok1)
	require.True(t, ok2)
	require.NotEqual(t, key1, key2)
}

func findIdentUse(t *testing.T, prog *Program, name string) (*packages.Package, *ast.Ident) {
	t.Helper()
	for _, pkg := range prog.pkgs {
		if pkg == nil || pkg.TypesInfo == nil {
			continue
		}
		for _, file := range pkg.Syntax {
			var found *ast.Ident
			ast.Inspect(file, func(n ast.Node) bool {
				if found != nil {
					return false
				}
				id, ok := n.(*ast.Ident)
				if !ok || id.Name != name {
					return true
				}
				if pkg.TypesInfo.Uses[id] != nil {
					found = id
					return false
				}
				return true
			})
			if found != nil {
				return pkg, found
			}
		}
	}
	t.Fatalf("no use of %s", name)
	return nil, nil
}
