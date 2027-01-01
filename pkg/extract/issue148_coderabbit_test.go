package extract_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

const issue148CodeRabbitSrc = `package main

import (
	"encoding/json"
	"net/http"
)

type Rec struct {
	Next *Rec
}

func (r *Rec) MarshalJSON() ([]byte, error) {
	return json.Marshal([]*Rec{r.Next})
}

type Stamp struct{ Value string }

func (s Stamp) MarshalJSON() ([]byte, error) { return json.Marshal(s.Value) }

type Bag struct{ Inner Stamp }

func (b Bag) MarshalJSON() ([]byte, error) {
	type wrap struct{ Stamp }
	return json.Marshal(wrap{Stamp: b.Inner})
}

type Dict map[string]int

func (d Dict) MarshalJSON() ([]byte, error) {
	return json.Marshal(map[string]any{"n": len(d)})
}

type BoxDict struct{}

func (BoxDict) MarshalJSON() ([]byte, error) {
	return json.Marshal(Dict{"a": 1})
}

type Wrap[T any] struct{ Value T }

func (w Wrap[T]) MarshalJSON() ([]byte, error) {
	return json.Marshal(map[string]any{"value": w.Value})
}

type Mut struct{ Flag bool }

func (m Mut) MarshalJSON() ([]byte, error) {
	v := map[string]any{"value": "start"}
	v["value"] = 123
	return json.Marshal(v)
}

type NilMap struct{}

func (NilMap) MarshalJSON() ([]byte, error) {
	return json.Marshal(map[string]any{"x": nil})
}

type Dyn struct{ Key string }

func (d Dyn) MarshalJSON() ([]byte, error) {
	return json.Marshal(map[string]any{"x": "s", d.Key: 123})
}

type Num struct{ Alt bool }

func (n Num) MarshalJSON() ([]byte, error) {
	if n.Alt {
		return json.Marshal(1)
	}
	return json.Marshal(1.5)
}

type Simple struct {
	Name string ` + "`json:\"name\"`" + `
}

func (s Simple) MarshalJSON() (out []byte, err error) {
	out, err = json.Marshal(map[string]any{"display": s.Name})
	return out, err
}

type Inspected struct {
	Name string ` + "`json:\"name\"`" + `
}

func inspectJSON([]byte) {}

func (s Inspected) MarshalJSON() ([]byte, error) {
	b, err := json.Marshal(map[string]any{"display": s.Name})
	inspectJSON(b)
	return b, err
}

type Mix struct {
	Flag bool
	Name string
}

func (m Mix) MarshalJSON() ([]byte, error) {
	if m.Flag {
		return json.Marshal(map[string]any{"name": m.Name})
	}
	return json.Marshal(map[string]any{})
}

func rec(w http.ResponseWriter, r *http.Request) {
	json.NewEncoder(w).Encode(&Rec{})
}

func bag(w http.ResponseWriter, r *http.Request) {
	json.NewEncoder(w).Encode(Bag{})
}

func dict(w http.ResponseWriter, r *http.Request) {
	json.NewEncoder(w).Encode(Dict{"a": 1})
}

func boxDict(w http.ResponseWriter, r *http.Request) {
	json.NewEncoder(w).Encode(BoxDict{})
}

func wrap(w http.ResponseWriter, r *http.Request) {
	json.NewEncoder(w).Encode(Wrap[string]{Value: "hi"})
}

func mut(w http.ResponseWriter, r *http.Request) {
	json.NewEncoder(w).Encode(Mut{})
}

func nilmap(w http.ResponseWriter, r *http.Request) {
	json.NewEncoder(w).Encode(NilMap{})
}

func dyn(w http.ResponseWriter, r *http.Request) {
	json.NewEncoder(w).Encode(Dyn{Key: "x"})
}

func num(w http.ResponseWriter, r *http.Request) {
	json.NewEncoder(w).Encode(Num{})
}

func mix(w http.ResponseWriter, r *http.Request) {
	json.NewEncoder(w).Encode(Mix{})
}

func simple(w http.ResponseWriter, r *http.Request) {
	json.NewEncoder(w).Encode(Simple{Name: "a"})
}

func inspected(w http.ResponseWriter, r *http.Request) {
	json.NewEncoder(w).Encode(Inspected{Name: "a"})
}

func fileMap(w http.ResponseWriter, r *http.Request) {
	json.NewEncoder(w).Encode(map[string]PtrOut{})
}

type PtrOut struct {
	N int ` + "`json:\"n\"`" + `
}

func (p *PtrOut) MarshalJSON() ([]byte, error) {
	return json.Marshal(map[string]any{"count": p.N})
}

func main() {
	m := http.NewServeMux()
	m.HandleFunc("GET /rec", rec)
	m.HandleFunc("GET /bag", bag)
	m.HandleFunc("GET /dict", dict)
	m.HandleFunc("GET /boxdict", boxDict)
	m.HandleFunc("GET /wrap", wrap)
	m.HandleFunc("GET /mut", mut)
	m.HandleFunc("GET /nilmap", nilmap)
	m.HandleFunc("GET /dyn", dyn)
	m.HandleFunc("GET /num", num)
	m.HandleFunc("GET /mix", mix)
	m.HandleFunc("GET /simple", simple)
	m.HandleFunc("GET /inspected", inspected)
	m.HandleFunc("GET /filemap", fileMap)
	http.ListenAndServe(":8080", m)
}
`

func TestExtract_Issue148CodeRabbitFixes(t *testing.T) {
	spec := extractStdlibSrc(t, issue148CodeRabbitSrc)
	got := indexRoutes(spec)

	recOK := responseByStatus(got["GET /rec"], http.StatusOK)
	recSch := bodySchema(spec, recOK.Body)
	require.NotNil(t, recSch)
	require.Equal(t, "array", recSch.Type)
	require.NotNil(t, recSch.Items)
	require.NotEmpty(t, recSch.Items.Ref, "recursive array must keep the Rec component")
	require.Contains(t, spec.Schemas, recSch.Items.Ref)
	require.Equal(t, "array", spec.Schemas[recSch.Items.Ref].Type)

	bagOK := responseByStatus(got["GET /bag"], http.StatusOK)
	bagSch := bodySchema(spec, bagOK.Body)
	require.Equal(t, "string", bagSch.Type, "local type embedding Stamp uses promoted MarshalJSON")

	dictOK := responseByStatus(got["GET /dict"], http.StatusOK)
	dictSch := bodySchema(spec, dictOK.Body)
	require.True(t, hasProp(dictSch, "n"), "named map MarshalJSON, not literal keys")
	require.False(t, hasProp(dictSch, "a"))
	boxDictOK := responseByStatus(got["GET /boxdict"], http.StatusOK)
	boxDictSch := bodySchema(spec, boxDictOK.Body)
	require.True(t, hasProp(boxDictSch, "n"), "json.Marshal of a named map uses its MarshalJSON")
	require.False(t, hasProp(boxDictSch, "a"))

	wrapOK := responseByStatus(got["GET /wrap"], http.StatusOK)
	wrapSch := bodySchema(spec, wrapOK.Body)
	require.Equal(t, "string", propType(wrapSch, "value"), "generic receiver substitutes T")

	mutOK := responseByStatus(got["GET /mut"], http.StatusOK)
	mutSch := bodySchema(spec, mutOK.Body)
	require.NotNil(t, mutSch)
	if hasProp(mutSch, "value") {
		require.NotEqual(t, "string", propType(mutSch, "value"), "mutated map must not keep the initializer")
	} else {
		require.NotNil(t, mutSch.Additional, "mutated map falls back to the declared map schema")
	}

	nilOK := responseByStatus(got["GET /nilmap"], http.StatusOK)
	nilSch := bodySchema(spec, nilOK.Body)
	x := resolveSchema(spec, propSchema(nilSch, "x"))
	require.NotNil(t, x)
	require.True(t, x.Nullable, "literal nil must accept JSON null")

	dynOK := responseByStatus(got["GET /dyn"], http.StatusOK)
	dynSch := bodySchema(spec, dynOK.Body)
	require.NotNil(t, dynSch.Additional, "unresolved map keys use the general map schema")

	numOK := responseByStatus(got["GET /num"], http.StatusOK)
	numSch := bodySchema(spec, numOK.Body)
	require.GreaterOrEqual(t, len(numSch.AnyOf), 2, "overlapping numeric alternatives use AnyOf")
	require.Empty(t, numSch.OneOf)

	mixOK := responseByStatus(got["GET /mix"], http.StatusOK)
	mixSch := bodySchema(spec, mixOK.Body)
	require.GreaterOrEqual(t, len(mixSch.AnyOf), 2, "object vs additional map stays AnyOf")
	var sawAdditional bool
	for _, alt := range mixSch.AnyOf {
		alt = resolveSchema(spec, alt)
		if alt != nil && alt.Additional != nil {
			sawAdditional = true
		}
	}
	require.True(t, sawAdditional, "map additional properties must not be dropped")

	simpleOK := responseByStatus(got["GET /simple"], http.StatusOK)
	simpleSch := bodySchema(spec, simpleOK.Body)
	require.NotEqual(t, "byte", simpleSch.Format, "named []byte result is encoded JSON, not base64")
	require.True(t, hasProp(simpleSch, "display"), "named result follows json.Marshal assignment")
	require.False(t, hasProp(simpleSch, "name"))

	inspectedOK := responseByStatus(got["GET /inspected"], http.StatusOK)
	inspectedSch := bodySchema(spec, inspectedOK.Body)
	require.NotEqual(t, "byte", inspectedSch.Format, "[]byte passed to a helper is still encoded JSON")
	require.True(t, hasProp(inspectedSch, "display"))
	require.False(t, hasProp(inspectedSch, "name"))

	fmOK := responseByStatus(got["GET /filemap"], http.StatusOK)
	fmSch := bodySchema(spec, fmOK.Body)
	require.NotNil(t, fmSch.Additional)
	add := resolveSchema(spec, fmSch.Additional)
	require.True(t, hasProp(add, "n"), "map values are not addressable for pointer MarshalJSON")
	require.False(t, hasProp(add, "count"))
}
