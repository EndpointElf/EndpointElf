package extract

import (
	"go/ast"
	"go/token"
	"go/types"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestUnwrapInstantiation(t *testing.T) {
	ident := &ast.Ident{Name: "jsonResponse"}
	require.Equal(t, ident, unwrapInstantiation(ident))

	idx := &ast.IndexExpr{X: ident, Index: &ast.Ident{Name: "Status"}}
	require.Equal(t, ident, unwrapInstantiation(idx))

	list := &ast.IndexListExpr{X: ident, Indices: []ast.Expr{&ast.Ident{Name: "A"}, &ast.Ident{Name: "B"}}}
	require.Equal(t, ident, unwrapInstantiation(list))

	paren := &ast.ParenExpr{X: idx}
	require.Equal(t, ident, unwrapInstantiation(paren))

	sel := &ast.SelectorExpr{X: &ast.Ident{Name: "api"}, Sel: &ast.Ident{Name: "JsonResponse"}}
	require.Equal(t, sel, unwrapInstantiation(&ast.IndexExpr{X: sel, Index: &ast.Ident{Name: "Status"}}))
}

func TestInspectKeySuffix(t *testing.T) {
	require.Equal(t, "", inspectKeySuffix(resolvedHandler{}))

	h := resolvedHandler{inheritedStatus: 400}
	require.Equal(t, ":s400", inspectKeySuffix(h))

	pkg := types.NewPackage("example.com/p", "p")
	tn := types.NewTypeName(token.NoPos, pkg, "T", nil)
	tp := types.NewTypeParam(tn, types.Universe.Lookup("any").Type())
	named := types.NewNamed(types.NewTypeName(token.NoPos, pkg, "Status", nil), types.NewStruct(nil, nil), nil)
	h.subst = &typeSubst{m: map[*types.TypeParam]types.Type{tp: named}}
	key := inspectKeySuffix(h)
	require.Contains(t, key, "Status")
	require.Contains(t, key, ":s400")
}

func TestInspectKeySuffix_InheritedStatuses(t *testing.T) {
	unsorted := inspectKeySuffix(resolvedHandler{inheritedStatuses: []int{409, 400}})
	require.Equal(t, ":S400,409", unsorted)
	require.Equal(t, unsorted, inspectKeySuffix(resolvedHandler{inheritedStatuses: []int{400, 409}}))

	create := inspectKeySuffix(resolvedHandler{inheritedStatuses: []int{201, 202}})
	errSet := inspectKeySuffix(resolvedHandler{inheritedStatuses: []int{400, 409}})
	require.NotEqual(t, create, errSet)

	singleChoice := inspectKeySuffix(resolvedHandler{inheritedStatuses: []int{400}})
	require.Equal(t, ":S400", singleChoice)
	require.NotEqual(t, inspectKeySuffix(resolvedHandler{inheritedStatus: 400}), singleChoice)

	both := inspectKeySuffix(resolvedHandler{inheritedStatus: 201, inheritedStatuses: []int{400, 409}})
	require.Contains(t, both, ":s201")
	require.Contains(t, both, ":S400,409")
}

func TestSubstType_TypeParamAndContainers(t *testing.T) {
	pkg := types.NewPackage("example.com/p", "p")
	tn := types.NewTypeName(token.NoPos, pkg, "T", nil)
	tp := types.NewTypeParam(tn, types.Universe.Lookup("any").Type())
	status := types.NewNamed(types.NewTypeName(token.NoPos, pkg, "Status", nil), types.NewStruct(nil, nil), nil)
	subst := &typeSubst{m: map[*types.TypeParam]types.Type{tp: status}}

	require.Equal(t, status, substType(tp, subst))
	require.Nil(t, substType(nil, subst))
	require.Equal(t, tp, substType(tp, nil))

	sl := substType(types.NewSlice(tp), subst)
	gotSlice, ok := sl.(*types.Slice)
	require.True(t, ok)
	require.Equal(t, status, gotSlice.Elem())

	ptr := substType(types.NewPointer(tp), subst)
	gotPtr, ok := ptr.(*types.Pointer)
	require.True(t, ok)
	require.Equal(t, status, gotPtr.Elem())

	mp := substType(types.NewMap(types.Typ[types.String], tp), subst)
	gotMap, ok := mp.(*types.Map)
	require.True(t, ok)
	require.Equal(t, status, gotMap.Elem())
}

func TestNamedTypeArgs_PointerReceiver(t *testing.T) {
	pkg := types.NewPackage("example.com/p", "p")
	tparam := types.NewTypeName(token.NoPos, pkg, "T", nil)
	tp := types.NewTypeParam(tparam, types.Universe.Lookup("any").Type())
	origin := types.NewNamed(types.NewTypeName(token.NoPos, pkg, "helper", nil), types.NewStruct(nil, nil), nil)
	origin.SetTypeParams([]*types.TypeParam{tp})
	status := types.NewNamed(types.NewTypeName(token.NoPos, pkg, "Status", nil), types.NewStruct(nil, nil), nil)
	inst, err := types.Instantiate(nil, origin, []types.Type{status}, false)
	require.NoError(t, err)

	args := namedTypeArgs(inst)
	require.Len(t, args, 1)
	require.Equal(t, status, args[0])

	ptrArgs := namedTypeArgs(types.NewPointer(inst))
	require.Len(t, ptrArgs, 1)
	require.Equal(t, status, ptrArgs[0])
}

func TestTypeArgComponentSuffix(t *testing.T) {
	pkg := types.NewPackage("example.com/p", "p")
	item := types.NewNamed(types.NewTypeName(token.NoPos, pkg, "Item", nil), types.NewStruct(nil, nil), nil)
	require.Equal(t, "Item", typeArgComponentSuffix(item))
	require.Equal(t, "PtrItem", typeArgComponentSuffix(types.NewPointer(item)))
	require.Equal(t, "ItemList", typeArgComponentSuffix(types.NewSlice(item)))
	require.Equal(t, "MapStringItem", typeArgComponentSuffix(types.NewMap(types.Typ[types.String], item)))
	require.Equal(t, "String", typeArgComponentSuffix(types.Typ[types.String]))
	require.True(t, typeArgAffectsSchema(item))
	require.True(t, typeArgAffectsSchema(types.Typ[types.String]))
}

func emptyIface() *types.Interface {
	iface := types.NewInterfaceType(nil, nil)
	iface.Complete()
	return iface
}

func TestTypeArgComponentSuffix_EmptyInterfaceAndAlias(t *testing.T) {
	iface := emptyIface()
	pkg := types.NewPackage("example.com/p", "p")
	alias := types.NewAlias(types.NewTypeName(token.NoPos, pkg, "any", nil), iface)
	anyT := types.Universe.Lookup("any").Type()

	for _, tpe := range []types.Type{iface, alias, anyT} {
		require.Equal(t, "Any", typeArgComponentSuffix(tpe))
		require.Equal(t, "AnyList", typeArgComponentSuffix(types.NewSlice(tpe)))
		require.Equal(t, "PtrAny", typeArgComponentSuffix(types.NewPointer(tpe)))
		require.Equal(t, "AnyArray", typeArgComponentSuffix(types.NewArray(tpe, 2)))
		require.Equal(t, "MapStringAny", typeArgComponentSuffix(types.NewMap(types.Typ[types.String], tpe)))
	}

	require.Equal(t, typeKey(iface), typeKey(alias))
	require.Equal(t, typeKey(types.NewSlice(iface)), typeKey(types.NewSlice(alias)))
	require.Equal(t, "any", typeKey(iface))
	require.Equal(t, "[]any", typeKey(types.NewSlice(iface)))

	origin := types.NewNamed(types.NewTypeName(token.NoPos, pkg, "Envelope", nil), types.NewStruct(nil, nil), nil)
	tn := types.NewTypeName(token.NoPos, pkg, "T", nil)
	tp := types.NewTypeParam(tn, anyT)
	origin.SetTypeParams([]*types.TypeParam{tp})
	instIface, err := types.Instantiate(nil, origin, []types.Type{types.NewSlice(iface)}, false)
	require.NoError(t, err)
	instAlias, err := types.Instantiate(nil, origin, []types.Type{types.NewSlice(alias)}, false)
	require.NoError(t, err)
	keyIface, displayIface := namedSchemaIdentity(instIface.(*types.Named))
	keyAlias, displayAlias := namedSchemaIdentity(instAlias.(*types.Named))
	require.Equal(t, "Envelope_AnyList", displayIface)
	require.Equal(t, displayIface, displayAlias)
	require.Equal(t, keyIface, keyAlias)
}

func TestTypeArgComponentSuffix_NonEmptyInterface(t *testing.T) {
	pkg := types.NewPackage("example.com/p", "p")
	sig := types.NewSignatureType(nil, nil, nil, nil, nil, false)
	foo := types.NewFunc(token.NoPos, pkg, "Foo", sig)
	bar := types.NewFunc(token.NoPos, pkg, "Bar", sig)
	iface := types.NewInterfaceType([]*types.Func{foo, bar}, nil)
	iface.Complete()
	got := typeArgComponentSuffix(iface)
	require.Equal(t, got, typeArgComponentSuffix(iface))
	require.NotEqual(t, "Any", got)
	require.NotContains(t, got, "interface")
	require.Equal(t, got+"List", typeArgComponentSuffix(types.NewSlice(iface)))
}

func TestNamedSchemaIdentity_Instantiated(t *testing.T) {
	pkg := types.NewPackage("example.com/p", "p")
	tparam := types.NewTypeName(token.NoPos, pkg, "T", nil)
	tp := types.NewTypeParam(tparam, types.Universe.Lookup("any").Type())
	origin := types.NewNamed(types.NewTypeName(token.NoPos, pkg, "Envelope", nil), types.NewStruct(nil, nil), nil)
	origin.SetTypeParams([]*types.TypeParam{tp})
	item := types.NewNamed(types.NewTypeName(token.NoPos, pkg, "Item", nil), types.NewStruct(nil, nil), nil)
	inst, err := types.Instantiate(nil, origin, []types.Type{item}, false)
	require.NoError(t, err)
	named := inst.(*types.Named)
	key, display := namedSchemaIdentity(named)
	require.Contains(t, key, "Envelope")
	require.Contains(t, key, "Item")
	require.Equal(t, "Envelope_Item", display)
}

func TestNamedSchemaIdentity_InterfaceTypeArgKeepsName(t *testing.T) {
	pkg := types.NewPackage("example.com/p", "p")
	tparam := types.NewTypeName(token.NoPos, pkg, "T", nil)
	tp := types.NewTypeParam(tparam, types.Universe.Lookup("any").Type())
	origin := types.NewNamed(types.NewTypeName(token.NoPos, pkg, "Entity", nil), types.NewStruct(nil, nil), nil)
	origin.SetTypeParams([]*types.TypeParam{tp})

	iface := types.NewInterfaceType(nil, nil)
	iface.Complete()
	value := types.NewNamed(types.NewTypeName(token.NoPos, pkg, "Value", nil), iface, nil)
	inst, err := types.Instantiate(nil, origin, []types.Type{value}, false)
	require.NoError(t, err)
	key, display := namedSchemaIdentity(inst.(*types.Named))
	require.Equal(t, "example.com/p.Entity", key)
	require.Equal(t, "Entity", display)
	require.False(t, typeArgAffectsSchema(value))
	require.False(t, typeArgAffectsSchema(iface))
}
