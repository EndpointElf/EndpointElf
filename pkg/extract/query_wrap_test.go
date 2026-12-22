package extract

import (
	"go/types"
	"testing"
)

func urlValuesNamed() *types.Named {
	pkg := types.NewPackage("net/url", "url")
	m := types.NewMap(types.Typ[types.String], types.NewSlice(types.Typ[types.String]))
	named := types.NewNamed(types.NewTypeName(0, pkg, "Values", nil), m, nil)
	return named
}

func TestIsURLValuesType(t *testing.T) {
	v := urlValuesNamed()
	if !isURLValuesType(v) {
		t.Fatal("url.Values")
	}
	if !isURLValuesType(types.NewPointer(v)) {
		t.Fatal("*url.Values")
	}
	if isURLValuesType(types.Typ[types.String]) {
		t.Fatal("string")
	}
}

func TestStructEmbedsURLValues(t *testing.T) {
	v := urlValuesNamed()
	embedded := types.NewStruct([]*types.Var{types.NewField(0, nil, "Values", v, true)}, nil)
	if !structEmbedsURLValues(embedded) {
		t.Fatal("embed url.Values")
	}
	ptrEmbed := types.NewStruct([]*types.Var{types.NewField(0, nil, "Values", types.NewPointer(v), true)}, nil)
	if !structEmbedsURLValues(ptrEmbed) {
		t.Fatal("embed *url.Values")
	}
	namedField := types.NewStruct([]*types.Var{types.NewField(0, nil, "Values", v, false)}, nil)
	if structEmbedsURLValues(namedField) {
		t.Fatal("non-embedded Values field")
	}
}

func TestIsQueryWrapperType_Embed(t *testing.T) {
	v := urlValuesNamed()
	pkg := types.NewPackage("example.com/api", "api")
	st := types.NewStruct([]*types.Var{types.NewField(0, pkg, "Values", v, true)}, nil)
	named := types.NewNamed(types.NewTypeName(0, pkg, "QueryParams", nil), st, nil)
	if !isQueryWrapperType(named) {
		t.Fatal("struct embedding url.Values")
	}
	if !isQueryWrapperType(types.NewPointer(named)) {
		t.Fatal("*struct embedding url.Values")
	}
	if isQueryWrapperType(v) {
		t.Fatal("plain url.Values is not a wrapper")
	}
}

func TestIsQueryWrapperType_DefinedMap(t *testing.T) {
	pkg := types.NewPackage("example.com/api", "api")
	m := types.NewMap(types.Typ[types.String], types.NewSlice(types.Typ[types.String]))
	myQuery := types.NewNamed(types.NewTypeName(0, pkg, "MyQuery", nil), m, nil)
	if !isQueryWrapperType(myQuery) {
		t.Fatal("type MyQuery map[string][]string (fallback without TypeSpec)")
	}

	httpPkg := types.NewPackage("net/http", "http")
	header := types.NewNamed(types.NewTypeName(0, httpPkg, "Header", nil), m, nil)
	if isQueryWrapperType(header) {
		t.Fatal("http.Header must not be a query wrapper")
	}
}

func TestIsQueryValueHolderType_DefinedMap(t *testing.T) {
	pkg := types.NewPackage("example.com/api", "api")
	m := types.NewMap(types.Typ[types.String], types.NewSlice(types.Typ[types.String]))
	myQuery := types.NewNamed(types.NewTypeName(0, pkg, "MyQuery", nil), m, nil)
	p := &Program{}
	if !p.isQueryValueHolderType(myQuery) {
		t.Fatal("defined map[string][]string is a query value holder")
	}
	if !p.isQueryValueHolderType(types.NewPointer(myQuery)) {
		t.Fatal("*defined map[string][]string is a query value holder")
	}

	httpPkg := types.NewPackage("net/http", "http")
	header := types.NewNamed(types.NewTypeName(0, httpPkg, "Header", nil), m, nil)
	if p.isQueryValueHolderType(header) {
		t.Fatal("http.Header must not be a query value holder")
	}
	if p.isQueryValueHolderType(types.Typ[types.String]) {
		t.Fatal("string is not a query value holder")
	}
	errType := types.Universe.Lookup("error").Type()
	if p.isQueryValueHolderType(errType) {
		t.Fatal("error is not a query value holder")
	}
}

func TestIsMapStringStringSlice(t *testing.T) {
	m := types.NewMap(types.Typ[types.String], types.NewSlice(types.Typ[types.String]))
	if !isMapStringStringSlice(m) {
		t.Fatal("map[string][]string")
	}
	if isMapStringStringSlice(types.NewMap(types.Typ[types.String], types.Typ[types.String])) {
		t.Fatal("map[string]string")
	}
}

func TestCallReturnsQueryWrapper_Tuple(t *testing.T) {
	v := urlValuesNamed()
	pkg := types.NewPackage("example.com/api", "api")
	st := types.NewStruct([]*types.Var{types.NewField(0, pkg, "Values", v, true)}, nil)
	named := types.NewNamed(types.NewTypeName(0, pkg, "QueryParams", nil), st, nil)
	tuple := types.NewTuple(
		types.NewVar(0, pkg, "", types.NewPointer(named)),
		types.NewVar(0, pkg, "", types.Universe.Lookup("error").Type()),
	)
	p := &Program{}
	if !callReturnsQueryWrapper(p, tuple) {
		t.Fatal("(*QueryParams, error)")
	}
	if callReturnsQueryWrapper(p, types.Universe.Lookup("error").Type()) {
		t.Fatal("error")
	}
}
