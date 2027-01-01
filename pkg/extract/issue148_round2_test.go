package extract_test

import (
	"net/http"
	"path/filepath"
	"testing"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/stretchr/testify/require"
)

const issue148Round2Src = `package main

import (
	"encoding/json"
	"net/http"
)

type A struct {
	N int ` + "`json:\"n\"`" + `
}

type B struct {
	A A ` + "`json:\"a\"`" + `
}

func (a A) MarshalJSON() ([]byte, error) {
	if a.N > 0 {
		return json.Marshal(B{A: a})
	}
	return []byte("null"), nil
}

type Alpha struct{}

func (Alpha) MarshalJSON() ([]byte, error) {
	return json.Marshal("alpha")
}

type Beta struct{}

func (Beta) MarshalJSON() ([]byte, error) {
	return json.Marshal(1)
}

type Pair struct {
	Flag bool
}

func (p Pair) MarshalJSON() ([]byte, error) {
	if p.Flag {
		type wire struct{ Alpha }
		return json.Marshal(wire{})
	}
	type wire struct{ Beta }
	return json.Marshal(wire{})
}

type Shadow struct{}

func (Shadow) MarshalJSON() ([]byte, error) {
	nil := "ok"
	return json.Marshal(map[string]any{"v": nil})
}

func writeA(w http.ResponseWriter, r *http.Request) {
	json.NewEncoder(w).Encode(A{})
}

func writePair(w http.ResponseWriter, r *http.Request) {
	json.NewEncoder(w).Encode(Pair{})
}

func writeShadow(w http.ResponseWriter, r *http.Request) {
	json.NewEncoder(w).Encode(Shadow{})
}

func main() {
	m := http.NewServeMux()
	m.HandleFunc("GET /a", writeA)
	m.HandleFunc("GET /pair", writePair)
	m.HandleFunc("GET /shadow", writeShadow)
	http.ListenAndServe(":8080", m)
}
`

func TestExtract_Issue148Round2FallbackPlaceholder(t *testing.T) {
	spec := extractStdlibSrc(t, issue148Round2Src)
	got := indexRoutes(spec)

	aOK := responseByStatus(got["GET /a"], http.StatusOK)
	aSch := bodySchema(spec, aOK.Body)
	require.NotNil(t, aSch)
	require.True(t, hasProp(aSch, "n"), "failed inference must restore struct fields on a retained component")
	require.Equal(t, "integer", propType(aSch, "n"))
	if aOK.Body != nil && aOK.Body.Schema != nil && aOK.Body.Schema.Ref != "" {
		comp := spec.Schemas[aOK.Body.Schema.Ref]
		require.NotNil(t, comp)
		require.True(t, hasProp(comp, "n"), "placeholder must not stay an empty object")
	}
}

func TestExtract_Issue148Round2LocalWireIdentity(t *testing.T) {
	spec := extractStdlibSrc(t, issue148Round2Src)
	got := indexRoutes(spec)

	pairOK := responseByStatus(got["GET /pair"], http.StatusOK)
	pairSch := bodySchema(spec, pairOK.Body)
	require.NotNil(t, pairSch)
	require.True(t, pairHasPromotedString(spec, pairSch), "first local wire keeps Alpha MarshalJSON")
	require.True(t, pairHasPromotedInt(spec, pairSch), "second local wire keeps Beta MarshalJSON")
}

func TestExtract_Issue148Round2ShadowedNil(t *testing.T) {
	spec := extractStdlibSrc(t, issue148Round2Src)
	got := indexRoutes(spec)

	shOK := responseByStatus(got["GET /shadow"], http.StatusOK)
	shSch := bodySchema(spec, shOK.Body)
	require.NotNil(t, shSch)
	v := resolveSchema(spec, propSchema(shSch, "v"))
	require.NotNil(t, v)
	require.Equal(t, "string", v.Type, "shadowed local named nil is a string, not JSON null")
	require.False(t, v.Nullable)
}

func TestExtract_Issue148Round2GoKitPointerAddr(t *testing.T) {
	kitstub, err := filepath.Abs(filepath.Join("testdata", "gokit", "basic", "kitstub"))
	require.NoError(t, err)
	dir := writeTempModule(t, map[string]string{
		"go.mod": `module example.com/app

go 1.22

require github.com/go-kit/kit v0.0.0

replace github.com/go-kit/kit => ` + kitstub + `
`,
		"main.go": `package main

import (
	"context"
	"encoding/json"
	"net/http"

	httptransport "github.com/go-kit/kit/transport/http"
)

type CountOut struct {
	N int ` + "`json:\"n\"`" + `
}

func (c *CountOut) MarshalJSON() ([]byte, error) {
	return json.Marshal(map[string]any{"count": c.N})
}

func main() {
	mux := http.NewServeMux()
	mux.Handle("GET /ptr-count", httptransport.NewServer(ptrCountEndpoint, decodeNop, encodeJSON))
	mux.Handle("GET /val-count", httptransport.NewServer(valCountEndpoint, decodeNop, encodeJSON))
	http.ListenAndServe(":8080", mux)
}

func ptrCountEndpoint(_ context.Context, _ interface{}) (interface{}, error) {
	out := &CountOut{N: 1}
	return out, nil
}

func valCountEndpoint(_ context.Context, _ interface{}) (interface{}, error) {
	return CountOut{N: 1}, nil
}

func decodeNop(_ context.Context, _ *http.Request) (interface{}, error) {
	return nil, nil
}

func encodeJSON(_ context.Context, w http.ResponseWriter, response interface{}) error {
	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(response)
}
`,
	})
	spec, err := extract.Extract([]string{dir}, extract.Options{Engine: "auto"})
	require.NoError(t, err)
	require.NotNil(t, spec)
	got := indexRoutes(spec)

	ptr := responseByStatus(got["GET /ptr-count"], http.StatusOK)
	require.NotNil(t, ptr)
	require.NotNil(t, ptr.Body)
	require.NotNil(t, ptr.Body.Schema)
	require.False(t, ptr.Body.Schema.Nullable, "pointer endpoint JSON body is not nullable")
	ptrSch := bodySchema(spec, ptr.Body)
	require.NotNil(t, ptrSch)
	require.True(t, hasProp(ptrSch, "count"), "pointer endpoint is addressable for MarshalJSON")
	require.False(t, hasProp(ptrSch, "n"))

	val := responseByStatus(got["GET /val-count"], http.StatusOK)
	require.NotNil(t, val)
	require.NotNil(t, val.Body)
	require.NotNil(t, val.Body.Schema)
	require.False(t, val.Body.Schema.Nullable)
	valSch := bodySchema(spec, val.Body)
	require.NotNil(t, valSch)
	require.True(t, hasProp(valSch, "n"), "value-return endpoint does not call pointer MarshalJSON")
	require.False(t, hasProp(valSch, "count"))
}

func pairHasPromotedString(spec *extract.Spec, s *extract.Schema) bool {
	if s == nil {
		return false
	}
	if s.Type == "string" {
		return true
	}
	for _, alt := range append(append([]*extract.Schema{}, s.AnyOf...), s.OneOf...) {
		alt = resolveSchema(spec, alt)
		if pairHasPromotedString(spec, alt) {
			return true
		}
	}
	return false
}

const issue148Round2ArraySrc = `package main

import (
	"encoding/json"
	"net/http"
)

type PtrOut struct {
	N int ` + "`json:\"n\"`" + `
}

func (p *PtrOut) MarshalJSON() ([]byte, error) {
	return json.Marshal(map[string]any{"count": p.N})
}

func writeArr(w http.ResponseWriter, r *http.Request) {
	json.NewEncoder(w).Encode([1]PtrOut{})
}

func writeArrPtr(w http.ResponseWriter, r *http.Request) {
	json.NewEncoder(w).Encode(&[1]PtrOut{})
}

func main() {
	m := http.NewServeMux()
	m.HandleFunc("GET /arr", writeArr)
	m.HandleFunc("GET /arr-ptr", writeArrPtr)
	http.ListenAndServe(":8080", m)
}
`

func TestExtract_Issue148Round2ArrayInheritsAddr(t *testing.T) {
	spec := extractStdlibSrc(t, issue148Round2ArraySrc)
	got := indexRoutes(spec)

	arrOK := responseByStatus(got["GET /arr"], http.StatusOK)
	arrSch := bodySchema(spec, arrOK.Body)
	require.NotNil(t, arrSch)
	require.Equal(t, "array", arrSch.Type)
	arrItem := resolveSchema(spec, arrSch.Items)
	require.NotNil(t, arrItem)
	require.True(t, hasProp(arrItem, "n"), "top-level [1]PtrOut elements are not addressable")
	require.False(t, hasProp(arrItem, "count"))

	ptrOK := responseByStatus(got["GET /arr-ptr"], http.StatusOK)
	ptrSch := bodySchema(spec, ptrOK.Body)
	require.NotNil(t, ptrSch)
	require.Equal(t, "array", ptrSch.Type)
	ptrItem := resolveSchema(spec, ptrSch.Items)
	require.NotNil(t, ptrItem)
	require.True(t, hasProp(ptrItem, "count"), "*[1]PtrOut makes array elements addressable")
	require.False(t, hasProp(ptrItem, "n"))
}

func pairHasPromotedInt(spec *extract.Spec, s *extract.Schema) bool {
	if s == nil {
		return false
	}
	if s.Type == "integer" || s.Type == "number" {
		return true
	}
	for _, alt := range append(append([]*extract.Schema{}, s.AnyOf...), s.OneOf...) {
		alt = resolveSchema(spec, alt)
		if pairHasPromotedInt(spec, alt) {
			return true
		}
	}
	return false
}
