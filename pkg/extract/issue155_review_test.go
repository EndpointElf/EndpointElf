package extract_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

const issue155ReviewPrelude = `package main

import (
	"net/http"
)

func a(w http.ResponseWriter, r *http.Request) { w.WriteHeader(201) }
func b(w http.ResponseWriter, r *http.Request) { w.WriteHeader(202) }
func c(w http.ResponseWriter, r *http.Request) { w.WriteHeader(203) }
`

func TestExtract_Issue155Review_GenericSubstDedup(t *testing.T) {
	spec := extractStdlibSrc(t, `package main

import (
	"encoding/json"
	"net/http"
)

type Alpha struct {
	A string `+"`json:\"a\"`"+`
}
type Beta struct {
	B string `+"`json:\"b\"`"+`
}

func generic[T any](w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	var v T
	json.NewEncoder(w).Encode(v)
}

func main() {
	i := 0
	m := http.NewServeMux()
	m.HandleFunc("GET /both", []http.HandlerFunc{generic[Alpha], generic[Beta]}[i])
	http.ListenAndServe(":8080", m)
}
`)
	require.Contains(t, spec.Schemas, "Alpha")
	require.Contains(t, spec.Schemas, "Beta", "generic[Beta] must survive body-position dedup")
}

func TestExtract_Issue155Review_GenericConstIndex(t *testing.T) {
	spec := extractStdlibSrc(t, `package main

import (
	"encoding/json"
	"net/http"
)

type Alpha struct {
	A string `+"`json:\"a\"`"+`
}
type Beta struct {
	B string `+"`json:\"b\"`"+`
}

func generic[T any](w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	var v T
	json.NewEncoder(w).Encode(v)
}

func main() {
	m := http.NewServeMux()
	m.HandleFunc("GET /alpha", []http.HandlerFunc{generic[Alpha], generic[Beta]}[0])
	m.HandleFunc("GET /beta", []http.HandlerFunc{generic[Alpha], generic[Beta]}[1])
	http.ListenAndServe(":8080", m)
}
`)
	got := indexRoutes(spec)
	alpha := responseByStatus(got["GET /alpha"], http.StatusOK)
	require.NotNil(t, alpha)
	require.Equal(t, "Alpha", schemaRef(alpha.Body))
	beta := responseByStatus(got["GET /beta"], http.StatusOK)
	require.NotNil(t, beta)
	require.Equal(t, "Beta", schemaRef(beta.Body))
}

func TestExtract_Issue155Review_NonIndexedAssignment(t *testing.T) {
	spec := extractStdlibSrc(t, issue155ReviewPrelude+`
func main() {
	hs := []http.HandlerFunc{a}
	chosen := hs[0]
	chosen = b
	http.HandleFunc("/", chosen)
}
`)
	got := indexRoutes(spec)
	r := got["GET /"]
	require.True(t, hasStatus(r, http.StatusAccepted), "reassigned handler b (202) must be kept")
}

func TestExtract_Issue155Review_CollectionReassign(t *testing.T) {
	spec := extractStdlibSrc(t, issue155ReviewPrelude+`
func main() {
	hs := []http.HandlerFunc{a}
	hs = []http.HandlerFunc{b}
	http.HandleFunc("/", hs[0])
}
`)
	got := indexRoutes(spec)
	r := got["GET /"]
	require.False(t, hasStatus(r, http.StatusCreated), "must not keep stale a (201)")
	require.True(t, hasStatus(r, http.StatusAccepted), "reassigned literal b (202)")
}

func TestExtract_Issue155Review_CollectionElementWrite(t *testing.T) {
	spec := extractStdlibSrc(t, issue155ReviewPrelude+`
func main() {
	hs := []http.HandlerFunc{a}
	hs[0] = b
	http.HandleFunc("/", hs[0])
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /")
	r := got["GET /"]
	require.False(t, hasStatus(r, http.StatusCreated), "must not keep stale a (201) after element write")
}

func TestExtract_Issue155Review_CollectionAppend(t *testing.T) {
	spec := extractStdlibSrc(t, issue155ReviewPrelude+`
func main() {
	hs := []http.HandlerFunc{a}
	hs = append(hs, b)
	http.HandleFunc("/", hs[1])
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /")
	r := got["GET /"]
	require.False(t, hasStatus(r, http.StatusCreated), "known missing index must not fall back to a (201)")
}

func TestExtract_Issue155Review_MapKeyWrite(t *testing.T) {
	spec := extractStdlibSrc(t, issue155ReviewPrelude+`
func main() {
	m := map[string]http.HandlerFunc{"a": a}
	m["b"] = b
	http.HandleFunc("/", m["b"])
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /")
	r := got["GET /"]
	require.False(t, hasStatus(r, http.StatusCreated), "known missing key must not fall back to a (201)")
}

func TestExtract_Issue155Review_KeyedImplicitIndex(t *testing.T) {
	spec := extractStdlibSrc(t, issue155ReviewPrelude+`
func main() {
	m := http.NewServeMux()
	m.HandleFunc("/keyed", []http.HandlerFunc{0: a, b, c}[1])
	m.HandleFunc("/plain", []http.HandlerFunc{a, b, c}[1])
	http.ListenAndServe(":8080", m)
}
`)
	got := indexRoutes(spec)
	for _, key := range []string{"GET /keyed", "GET /plain"} {
		r := got[key]
		require.True(t, hasStatus(r, http.StatusAccepted), "%s must select b (202)", key)
		require.False(t, hasStatus(r, http.StatusNonAuthoritativeInfo), "%s must not select c (203)", key)
	}
}

func TestExtract_Issue155Review_ElementAlias(t *testing.T) {
	spec := extractStdlibSrc(t, issue155ReviewPrelude+`
func wrap(h http.HandlerFunc) http.HandlerFunc {
	selected := []http.HandlerFunc{h, b}
	return selected[1]
}

func main() {
	http.HandleFunc("/", wrap(a))
}
`)
	got := indexRoutes(spec)
	r := got["GET /"]
	require.True(t, hasStatus(r, http.StatusAccepted), "selected[1] is b (202)")
	require.False(t, hasStatus(r, http.StatusCreated), "unused wrapper arg a (201) must not be followed")
}

func TestExtract_Issue155Review_VariadicIndex(t *testing.T) {
	spec := extractStdlibSrc(t, issue155ReviewPrelude+`
func wrap(hs ...http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { hs[0](w, r) }
}

func main() {
	http.HandleFunc("/", wrap(a))
}
`)
	got := indexRoutes(spec)
	r := got["GET /"]
	require.True(t, hasStatus(r, http.StatusCreated), "variadic hs[0] must follow a (201)")
}

func TestExtract_Issue155Review_NestedComposite(t *testing.T) {
	spec := extractStdlibSrc(t, issue155ReviewPrelude+`
func wrap(h http.HandlerFunc) http.HandlerFunc {
	outer := [][]http.HandlerFunc{{h}}
	return func(w http.ResponseWriter, r *http.Request) { outer[0][0](w, r) }
}

func main() {
	http.HandleFunc("/", wrap(a))
}
`)
	got := indexRoutes(spec)
	r := got["GET /"]
	require.True(t, hasStatus(r, http.StatusCreated), "nested [][]{{h}} must follow a (201)")
}

func TestExtract_Issue155Review_SimpleRuntimeIndex(t *testing.T) {
	spec := extractStdlibSrc(t, issue155ReviewPrelude+`
func main() {
	i := 0
	http.HandleFunc("/", []http.HandlerFunc{a, b}[i])
}
`)
	got := indexRoutes(spec)
	r := got["GET /"]
	require.True(t, hasStatus(r, http.StatusCreated), "unknown index keeps a (201)")
	require.True(t, hasStatus(r, http.StatusAccepted), "unknown index keeps b (202)")
}
