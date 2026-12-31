package extract_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestExtract_Issue155Round2_NestedIndexSelectsInner(t *testing.T) {
	spec := extractStdlibSrc(t, issue155ReviewPrelude+`
func wrap(h http.HandlerFunc) http.HandlerFunc {
	outer := [][]http.HandlerFunc{{h, b}}
	return outer[0][1]
}

func main() {
	http.HandleFunc("/", wrap(a))
}
`)
	got := indexRoutes(spec)
	r := got["GET /"]
	require.True(t, hasStatus(r, http.StatusAccepted), "outer[0][1] must select b (202)")
	require.False(t, hasStatus(r, http.StatusCreated), "unused wrapper arg a (201) must not be followed")
}

func TestExtract_Issue155Round2_SliceAliasSharedMutation(t *testing.T) {
	spec := extractStdlibSrc(t, issue155ReviewPrelude+`
func main() {
	hs := []http.HandlerFunc{a}
	alias := hs
	hs[0] = b
	http.HandleFunc("/", alias[0])
}
`)
	got := indexRoutes(spec)
	require.Contains(t, got, "GET /")
	r := got["GET /"]
	require.False(t, hasStatus(r, http.StatusCreated), "shared slice write must not keep stale a (201)")
}

func TestExtract_Issue155Round2_ArrayAliasCopy(t *testing.T) {
	spec := extractStdlibSrc(t, issue155ReviewPrelude+`
func main() {
	arr := [1]http.HandlerFunc{a}
	alias := arr
	arr[0] = b
	http.HandleFunc("/", alias[0])
}
`)
	got := indexRoutes(spec)
	r := got["GET /"]
	require.True(t, hasStatus(r, http.StatusCreated), "array copy must keep a (201)")
	require.False(t, hasStatus(r, http.StatusAccepted), "array copy must not follow later write of b (202)")
}

func TestExtract_Issue155Round2_ParamMapKey(t *testing.T) {
	spec := extractStdlibSrc(t, issue155ReviewPrelude+`
func wrap(h http.HandlerFunc, key string) http.HandlerFunc {
	selected := map[string]http.HandlerFunc{key: h}
	return selected["v1"]
}

func main() {
	http.HandleFunc("/", wrap(a, "v1"))
}
`)
	got := indexRoutes(spec)
	r := got["GET /"]
	require.True(t, hasStatus(r, http.StatusCreated), "unresolved map key must still follow h (201)")
}

func TestExtract_Issue155Round2_NegativeIntMapKey(t *testing.T) {
	spec := extractStdlibSrc(t, issue155ReviewPrelude+`
func main() {
	http.HandleFunc("/", map[int]http.HandlerFunc{-1: a, 0: b}[-1])
}
`)
	got := indexRoutes(spec)
	r := got["GET /"]
	require.True(t, hasStatus(r, http.StatusCreated), "map[-1] must select a (201)")
	require.False(t, hasStatus(r, http.StatusAccepted), "map[-1] must not keep b (202)")
}

func TestExtract_Issue155Round2_BoolMapKey(t *testing.T) {
	spec := extractStdlibSrc(t, issue155ReviewPrelude+`
func main() {
	http.HandleFunc("/", map[bool]http.HandlerFunc{true: a, false: b}[true])
}
`)
	got := indexRoutes(spec)
	r := got["GET /"]
	require.True(t, hasStatus(r, http.StatusCreated), "map[true] must select a (201)")
	require.False(t, hasStatus(r, http.StatusAccepted), "map[true] must not keep b (202)")
}

func TestExtract_Issue155Round2_BranchStringKey(t *testing.T) {
	spec := extractStdlibSrc(t, issue155ReviewPrelude+`
func wrap(h http.HandlerFunc, cond bool) http.HandlerFunc {
	m := map[string]http.HandlerFunc{"v1": h, "v2": b}
	key := "v1"
	if cond {
		key = "v2"
	}
	return func(w http.ResponseWriter, r *http.Request) {
		m[key](w, r)
	}
}

func main() {
	http.HandleFunc("/", wrap(a, false))
}
`)
	got := indexRoutes(spec)
	r := got["GET /"]
	require.True(t, hasStatus(r, http.StatusCreated), "branch key must keep h (201)")
	require.True(t, hasStatus(r, http.StatusAccepted), "branch key must keep b (202)")
}

func TestExtract_Issue155Round2_SelfIndexReassign(t *testing.T) {
	spec := extractStdlibSrc(t, issue155ReviewPrelude+`
func wrap(h http.HandlerFunc) http.HandlerFunc {
	hs := []http.HandlerFunc{h}
	hs = []http.HandlerFunc{hs[0]}
	return hs[0]
}

func main() {
	http.HandleFunc("/", wrap(a))
}
`)
	got := indexRoutes(spec)
	r := got["GET /"]
	require.True(t, hasStatus(r, http.StatusCreated), "hs = []T{hs[0]} must copy the previous element a (201)")
}
